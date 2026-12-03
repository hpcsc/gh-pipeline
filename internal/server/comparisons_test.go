//go:build unit

package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestComparisons(t *testing.T) {
	const (
		environmentsPath = "/repositories/octo-org/payments/environments"
		comparisonPath   = environmentsPath + "?first=staging&second=production"
		releaseFix       = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"
	)
	logDeclined := pipeline.Commit{SHA: "c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3", Subject: "Log each declined card", Author: "Grace Hopper"}
	readScheme := pipeline.Commit{SHA: "b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2", Subject: "Read the card scheme from the token", Author: "Mona Lisa"}
	stagingHasTwoCommits := "staging has 2 commits that production does not have Close the comparison Commit Subject Author Pull request " +
		"3f2a1c9 Add a retry to the payment client Mona Lisa – " +
		"c4d5e6f Log each declined card Grace Hopper –"
	compareRequest := "GET https://api.github.com/repos/octo-org/payments/compare/" + releaseFix + "..." + addRetryToPayments.SHA
	compareTheOtherWayRequest := "GET https://api.github.com/repos/octo-org/payments/compare/" + addRetryToPayments.SHA + "..." + releaseFix
	holdStagingAndProduction := func(t *testing.T, dataFolder string) {
		deployedAt := fakeClockStart.Add(-time.Hour)
		require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{
			{ID: 1804, Environment: "staging", SHA: addRetryToPayments.SHA, Ref: "main", CreatedAt: deployedAt, Status: "success", StatusID: 52005804, StatusAt: deployedAt},
			{ID: 1803, Environment: "production", SHA: releaseFix, Ref: "main", CreatedAt: deployedAt.Add(-time.Hour), Status: "success", StatusID: 52005803, StatusAt: deployedAt.Add(-time.Hour)},
		}))
	}
	shaOfRow := func(row int) string { return fmt.Sprintf("%040x", 0xa000+row) }
	holdFifteenRows := func(t *testing.T, dataFolder string) (rowPairs [][2]int) {
		var deployments []pipeline.Deployment
		for row := range 15 {
			deployedAt := fakeClockStart.Add(-time.Duration(row+1) * time.Hour)
			deployments = append(deployments, pipeline.Deployment{ID: int64(1800 + row), Environment: fmt.Sprintf("env-%02d", row), SHA: shaOfRow(row), Ref: "main", CreatedAt: deployedAt, Status: "success", StatusID: int64(52005800 + row), StatusAt: deployedAt})
			for second := row + 1; second < 15; second++ {
				rowPairs = append(rowPairs, [2]int{row, second})
			}
		}
		require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, deployments))
		return rowPairs
	}
	compareRows := func(t *testing.T, board *server.Server, first, second int) {
		page := get(board, atLoopback+fmt.Sprintf("%s?first=env-%02d&second=env-%02d", environmentsPath, first, second))
		require.Equal(t, http.StatusOK, page.Code)
	}
	readsOfRows := func(gitHub *fakeGitHub, first, second int) []int {
		return []int{
			requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/compare/"+shaOfRow(second)+"..."+shaOfRow(first)),
			requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/compare/"+shaOfRow(first)+"..."+shaOfRow(second)),
		}
	}
	modes := []struct {
		name   string
		token  string
		gitHub func() *fakeGitHub
		board  func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard
	}{
		{
			name:   "with a GitHub App",
			token:  tokenOfOctoOrg,
			gitHub: gitHubOfPayments,
			board: func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard {
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				return comparedBoard{board: board, viewer: signIn(t, board, "a1b2c3")}
			},
		},
		{
			name:   "in the local mode",
			token:  tokenOfTheSession,
			gitHub: gitHubOfLocalPayments,
			board: func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard {
				return comparedBoard{board: localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)}
			},
		},
	}

	t.Run("read", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name+", the environments page of two rows shows the commits that each live commit has and the other does not have, from one compare of the two live commits in each direction, with the token of the board for the repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().
						answerCommitsBehind(paymentsOfOctoOrg, mode.token, releaseFix, addRetryToPayments.SHA, "diverged", 2, addRetryToPayments, logDeclined).
						answerCommitsBehind(paymentsOfOctoOrg, mode.token, addRetryToPayments.SHA, releaseFix, "diverged", 1, readScheme)
					board := mode.board(t, dataFolder, gitHub)
					holdStagingAndProduction(t, dataFolder)

					page := board.get(comparisonPath)

					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, stagingHasTwoCommits+" production has 1 commit that staging does not have Commit Subject Author Pull request b3c4d5e Read the card scheme from the token Mona Lisa –", textOf(partOf(t, page.Body.String(), "comparison")))
					require.ElementsMatch(t, []string{compareRequest, compareTheOtherWayRequest}, requestsOf(gitHub, "/compare/"))
				})
			})

			t.Run(mode.name+", compares that GitHub does not answer show, after the call timeout of 10 seconds for both, a message with the cause in the place of the comparison, and the page answers 200 with its rows", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					board := mode.board(t, dataFolder, gitHubThatHoldsCompares{gitHub: mode.gitHub()})
					holdStagingAndProduction(t, dataFolder)
					start := time.Now()

					page := board.get(comparisonPath)

					require.Equal(t, 10*time.Second, time.Since(start))
					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "The board cannot read the comparison of staging and production from GitHub: GitHub gave no answer within 10s. Close the comparison", textOf(partOf(t, page.Body.String(), "comparison")))
					require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6")
				})
			})

			t.Run(mode.name+", a compare that GitHub refuses shows a message with the answer of GitHub in the place of the comparison, and the page answers 200 with its rows", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().answer(compareRequest+" Bearer "+mode.token, http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
					board := mode.board(t, dataFolder, gitHub)
					holdStagingAndProduction(t, dataFolder)

					page := board.get(comparisonPath)

					require.Equal(t, http.StatusOK, page.Code)
					require.Contains(t, textOf(partOf(t, page.Body.String(), "comparison")), "The board cannot read the comparison of staging and production from GitHub:")
					require.Contains(t, textOf(partOf(t, page.Body.String(), "comparison")), "answered 403: Resource not accessible by integration")
					require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6")
				})
			})

			t.Run(mode.name+", a compare that fails does not show the note of failed reads from GitHub on the next page", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().answer(compareRequest+" Bearer "+mode.token, http.StatusBadGateway, `{"message":"Bad Gateway"}`)
					board := mode.board(t, dataFolder, gitHub)
					holdStagingAndProduction(t, dataFolder)
					failed := board.get(comparisonPath)
					require.Contains(t, textOf(partOf(t, failed.Body.String(), "comparison")), "answered 502: Bad Gateway")

					page := board.get(environmentsPath)

					require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page.Body.String()))
				})
			})
		}

		t.Run("with a GitHub App, a compare that succeeds while the reads of the board fail does not move the time of the data in the note of failed reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments().
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined))
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				holdStagingAndProduction(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				require.Equal(t, http.StatusOK, getAs(board, environmentsPath, viewer).Code)
				run(t, board)
				gitHub.stopAnswering()
				time.Sleep(90 * time.Second)
				synctest.Wait()
				gitHub.answerAgain()
				noteBefore := readProblemNoteOf(t, getAs(board, environmentsPath, viewer).Body.String())
				require.False(t, noteBefore.hidden)

				page := getAs(board, comparisonPath, viewer)

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				require.Equal(t, noteBefore, readProblemNoteOf(t, getAs(board, environmentsPath, viewer).Body.String()))
			})
		})

		t.Run("with a GitHub App whose private key does not parse, the comparison shows a message with the error of the key, and the page answers 200 with its rows", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
				holdCommit(t, dataFolder)
				holdStagingAndProduction(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")

				page := getAs(board, comparisonPath, viewer)

				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "comparison")), "The board cannot read the comparison of staging and production from GitHub: the private key of the App")
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6")
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("with a GitHub App, two pages that compare at the same time each show the comparison", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				pages := make([]*httptest.ResponseRecorder, 2)

				var both sync.WaitGroup
				for n := range pages {
					both.Go(func() { pages[n] = getAs(board, comparisonPath, viewer) })
				}
				both.Wait()

				for _, page := range pages {
					require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				}
			})
		})
	})

	t.Run("keep", func(t *testing.T) {
		t.Run("with a GitHub App, a second page of the same pair, also of another viewer, and the update that it fetches read no compare from GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerSignIn("d4e5f6", "ghu_hubot", "hubot").
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_hubot", http.StatusOK, `{"total_count":1,"installations":[{"id":52817394}]}`).
					answer("GET https://api.github.com/user/installations/52817394/repositories?per_page=100 Bearer ghu_hubot", http.StatusOK, `{"total_count":1,"repositories":[{"id":718302541,"name":"payments","full_name":"octo-org/payments","owner":{"login":"octo-org"}}]}`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, releaseFix, "behind", 0)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				octocat := signIn(t, board, "a1b2c3")
				hubot := signIn(t, board, "d4e5f6")
				first := getAs(board, comparisonPath, octocat)

				pages := []*httptest.ResponseRecorder{getAs(board, comparisonPath, hubot), getAs(board, followOf(t, first.Body.String()).fetch, octocat)}

				for _, page := range append(pages, first) {
					require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				}
				require.Equal(t, 1, requestCount(gitHub, compareRequest))
				require.Equal(t, 1, requestCount(gitHub, compareTheOtherWayRequest))
			})
		})

		t.Run("in the local mode, the board keeps 100 pairs of live commits, and a new pair beyond them drops the pair that it kept first, whose next page reads it again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments()
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				rowPairs := holdFifteenRows(t, dataFolder)
				for _, rowPair := range rowPairs[:100] {
					compareRows(t, board, rowPair[0], rowPair[1])
				}
				compareRows(t, board, 0, 1)
				require.Equal(t, []int{1, 1}, readsOfRows(gitHub, 0, 1), "the board keeps the pairs of 100 pages")

				compareRows(t, board, rowPairs[100][0], rowPairs[100][1])
				compareRows(t, board, 0, 2)
				compareRows(t, board, 0, 1)

				require.Equal(t, []int{1, 1}, readsOfRows(gitHub, 0, 2), "the board keeps the pairs that it kept after the dropped pair")
				require.Equal(t, []int{2, 2}, readsOfRows(gitHub, 0, 1), "the board drops the pair that it kept first")
			})
		})

		t.Run("in the local mode, two pages that read one pair at the same time keep it once, so that the board still keeps 100 different pairs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments()
				gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				rowPairs := holdFifteenRows(t, dataFolder)
				var both sync.WaitGroup
				for range 2 {
					both.Go(func() { compareRows(t, board, 0, 1) })
				}
				for range 4 {
					<-gitHub.arrived
				}
				releaseEveryRequest(t, gitHub)
				both.Wait()
				require.Equal(t, []int{2, 2}, readsOfRows(gitHub, 0, 1))
				for _, rowPair := range rowPairs[1:100] {
					compareRows(t, board, rowPair[0], rowPair[1])
				}

				compareRows(t, board, 0, 1)

				require.Equal(t, []int{2, 2}, readsOfRows(gitHub, 0, 1))
			})
		})

		t.Run("in the local mode, a page of another repository whose live commits are the same pair reads the compare of its own repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, releaseFix, "behind", 0).
					answerCommitsBehind(ledgerOfOctoOrg, tokenOfTheSession, releaseFix, addRetryToPayments.SHA, "ahead", 1, logDeclined).
					answerCommitsBehind(ledgerOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, releaseFix, "behind", 0)
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard, ledgerOfOctoOrg)
				holdStagingAndProduction(t, dataFolder)
				deployedAt := fakeClockStart.Add(-time.Hour)
				require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), ledgerOfOctoOrg.ID, []pipeline.Deployment{
					{ID: 1904, Environment: "staging", SHA: addRetryToPayments.SHA, Ref: "main", CreatedAt: deployedAt, Status: "success", StatusID: 52005904, StatusAt: deployedAt},
					{ID: 1903, Environment: "production", SHA: releaseFix, Ref: "main", CreatedAt: deployedAt.Add(-time.Hour), Status: "success", StatusID: 52005903, StatusAt: deployedAt.Add(-time.Hour)},
				}))
				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, get(board, atLoopback+comparisonPath).Body.String(), "comparison")))

				page := get(board, atLoopback+"/repositories/octo-org/ledger/environments?first=staging&second=production")

				require.Equal(t, "staging has 1 commit that production does not have Close the comparison Commit Subject Author Pull request c4d5e6f Log each declined card Grace Hopper –", textOf(partOf(t, page.Body.String(), "comparison")))
				require.Len(t, requestsOf(gitHub, "/repos/octo-org/ledger/compare/"), 2)
			})
		})

		t.Run("with a GitHub App, a compare that fails is not kept, and the next page of the pair reads it again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answer(compareRequest+" Bearer "+tokenOfOctoOrg, http.StatusBadGateway, `{"message":"Bad Gateway"}`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, releaseFix, "behind", 0)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				failed := getAs(board, comparisonPath, viewer)
				require.Contains(t, textOf(partOf(t, failed.Body.String(), "comparison")), "answered 502: Bad Gateway")
				gitHub.answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)

				page := getAs(board, comparisonPath, viewer)

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				require.Equal(t, 2, requestCount(gitHub, compareRequest))
			})
		})

		t.Run("in the local mode, a compare that GitHub holds does not stop the page of another pair", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, releaseFix, "behind", 0).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, logDeclined.SHA, addRetryToPayments.SHA, "ahead", 1, addRetryToPayments).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, logDeclined.SHA, "behind", 0)
				held := &holdingGitHub{gitHub: gitHub, held: "/compare/" + releaseFix, arrived: make(chan struct{}), release: make(chan struct{})}
				board := localBoardOfLogin(t, dataFolder, held, &ghLogin{token: tokenOfTheSession}, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{
					{ID: 1805, Environment: "qa", SHA: logDeclined.SHA, Ref: "main", CreatedAt: fakeClockStart.Add(-3 * time.Hour), Status: "success", StatusID: 52005805, StatusAt: fakeClockStart.Add(-3 * time.Hour)},
				}))
				heldPage := make(chan *httptest.ResponseRecorder, 1)
				go func() { heldPage <- get(board, atLoopback+comparisonPath) }()
				<-held.arrived

				other := get(board, atLoopback+environmentsPath+"?first=staging&second=qa")

				require.Equal(t, "staging has 1 commit that qa does not have Close the comparison Commit Subject Author Pull request 3f2a1c9 Add a retry to the payment client Mona Lisa –", textOf(partOf(t, other.Body.String(), "comparison")))
				close(held.release)
				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, (<-heldPage).Body.String(), "comparison")))
			})
		})

		t.Run("in the local mode, a compare whose page the viewer leaves before GitHub answers is kept, and the next page of the pair reads no compare", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, releaseFix, "behind", 0)
				held := &holdingGitHub{gitHub: gitHub, held: "/compare/" + releaseFix, arrived: make(chan struct{}), release: make(chan struct{})}
				board := localBoardOfLogin(t, dataFolder, held, &ghLogin{token: tokenOfTheSession}, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				viewing, leave := context.WithCancel(context.Background())
				left := make(chan struct{})
				go func() {
					board.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(viewing, http.MethodGet, atLoopback+comparisonPath, nil))
					close(left)
				}()
				<-held.arrived
				leave()
				synctest.Wait()
				close(held.release)
				<-left
				require.Equal(t, 1, requestCount(gitHub, compareRequest))

				page := get(board, atLoopback+comparisonPath)

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				require.Equal(t, 1, requestCount(gitHub, compareRequest))
			})
		})
	})

	t.Run("rate limit", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name+", before a compare that it does not hold, the board reads the rate limit, and when fewer than one half of the calls are left, the page shows the refusal with the time of the reset and the board reads no compare", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().
						answerRateLimit(mode.token, 5000, 2499, fakeClockStart.Add(30*time.Minute)).
						answerCommitsBehind(paymentsOfOctoOrg, mode.token, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
					board := mode.board(t, dataFolder, gitHub)
					holdStagingAndProduction(t, dataFolder)

					page := board.get(comparisonPath)

					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "A rate limit stops the reads of the board from GitHub for this comparison until 2000-01-01 00:30 UTC . Close the comparison", textOf(partOf(t, page.Body.String(), "comparison")))
					require.Empty(t, requestsOf(gitHub, "/compare/"))
					require.Len(t, gitHub.rateLimitReads(), 2)
				})
			})

			t.Run(mode.name+", with the two calls of a pair left above one half of the rate limit, the board reads both compares", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().
						answerRateLimit(mode.token, 5000, 2502, fakeClockStart.Add(30*time.Minute)).
						answerCommitsBehind(paymentsOfOctoOrg, mode.token, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
					board := mode.board(t, dataFolder, gitHub)
					holdStagingAndProduction(t, dataFolder)

					page := board.get(comparisonPath)

					require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
					require.Equal(t, 1, requestCount(gitHub, compareRequest))
				})
			})
		}

		t.Run("in the local mode, pages of new pairs at the same time count the compares that GitHub has not answered as calls used, so they send no more compares than the calls left above one half, and the next page reads again after they end", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().answerRateLimit(tokenOfTheSession, 5000, 2502, fakeClockStart.Add(30*time.Minute))
				held := gitHubThatHoldsCompares{gitHub: gitHub, release: make(chan struct{})}
				board := localBoardOfLogin(t, dataFolder, held, &ghLogin{token: tokenOfTheSession}, io.Discard)
				rowPairs := holdFifteenRows(t, dataFolder)
				var pages sync.WaitGroup
				for _, rowPair := range rowPairs[:5] {
					pages.Go(func() { compareRows(t, board, rowPair[0], rowPair[1]) })
				}
				synctest.Wait()
				close(held.release)
				pages.Wait()
				require.Len(t, requestsOf(gitHub, "/compare/"), 2)

				compareRows(t, board, rowPairs[5][0], rowPairs[5][1])

				require.Len(t, requestsOf(gitHub, "/compare/"), 4)
			})
		})

		t.Run("with a GitHub App, a compare that GitHub has not answered counts only against the rate limit of its own installation", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				dotfiles := github.Repository{ID: 802144967, InstallationID: 49120386, Owner: "octocat", Name: "dotfiles"}
				const tokenOfOctocat = "ghs_29D4f61B3a8c7E5d9F0b2A4c6E8d0F1a3B5c"
				gitHub := gitHubOfPayments().
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":2,"installations":[{"id":52817394},{"id":49120386}]}`).
					answer("GET https://api.github.com/user/installations/49120386/repositories?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"repositories":[{"id":802144967,"name":"dotfiles","full_name":"octocat/dotfiles","owner":{"login":"octocat"}}]}`).
					answerInstallationToken(49120386, tokenOfOctocat).
					answerRateLimit(tokenOfOctocat, 5000, 2502, fakeClockStart.Add(30*time.Minute)).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, releaseFix, "behind", 0).
					answerCommitsBehind(dotfiles, tokenOfOctocat, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined).
					answerCommitsBehind(dotfiles, tokenOfOctocat, addRetryToPayments.SHA, releaseFix, "behind", 0)
				held := gitHubThatHoldsCompares{gitHub: gitHub, release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				installRepositories(t, storeIn(t, dataFolder), dotfiles)
				holdStagingAndProduction(t, dataFolder)
				deployedAt := fakeClockStart.Add(-time.Hour)
				require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), dotfiles.ID, []pipeline.Deployment{
					{ID: 2804, Environment: "staging", SHA: addRetryToPayments.SHA, Ref: "main", CreatedAt: deployedAt, Status: "success", StatusID: 52006804, StatusAt: deployedAt},
					{ID: 2803, Environment: "production", SHA: releaseFix, Ref: "main", CreatedAt: deployedAt.Add(-time.Hour), Status: "success", StatusID: 52006803, StatusAt: deployedAt.Add(-time.Hour)},
				}))
				viewer := signIn(t, board, "a1b2c3")
				paymentsPage, dotfilesPage := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
				go func() { paymentsPage <- getAs(board, comparisonPath, viewer) }()
				synctest.Wait()

				go func() {
					dotfilesPage <- getAs(board, "/repositories/octocat/dotfiles/environments?first=staging&second=production", viewer)
				}()
				synctest.Wait()
				close(held.release)

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, (<-dotfilesPage).Body.String(), "comparison")))
				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, (<-paymentsPage).Body.String(), "comparison")))
			})
		})

		t.Run("with a GitHub App, the answers of the compares give the calls left of the installation to the metrics", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				header := http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4321"}, "X-Ratelimit-Reset": {"946688400"}}
				gitHub := gitHubOfPayments().
					answerWithHeader(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA), http.StatusOK, `{"status":"ahead","ahead_by":0,"commits":[]}`, header).
					answerWithHeader(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, releaseFix), http.StatusOK, `{"status":"behind","ahead_by":0,"commits":[]}`, header)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				require.Equal(t, http.StatusOK, getAs(board, comparisonPath, signIn(t, board, "a1b2c3")).Code)

				metrics := get(board, "/metrics").Body.String()

				require.Equal(t, "4321", metricOf(t, metrics, `gh_pipeline_rate_limit_remaining{installation="52817394"}`))
			})
		})

		t.Run("with a GitHub App, a GitHub Enterprise Server that answers the read of the rate limit with 404 reads the compare", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Rate limiting is not enabled.","status":"404"}`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)

				page := getAs(board, comparisonPath, signIn(t, board, "a1b2c3"))

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
			})
		})

		t.Run("with a GitHub App, a read of the rate limit that GitHub refuses shows its message in the place of the comparison, and the board reads no compare", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)

				page := getAs(board, comparisonPath, signIn(t, board, "a1b2c3"))

				require.Contains(t, textOf(partOf(t, page.Body.String(), "comparison")), "answered 500: Server Error")
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("in the local mode, a page of a pair that the board holds reads no rate limit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				get(board, atLoopback+comparisonPath)
				readsBefore := len(gitHub.rateLimitReads())

				page := get(board, atLoopback+comparisonPath)

				require.Equal(t, stagingHasTwoCommits, textOf(partOf(t, page.Body.String(), "comparison")))
				require.Equal(t, 2, readsBefore)
				require.Len(t, gitHub.rateLimitReads(), readsBefore)
			})
		})

		t.Run("in the local mode, a read of the rate limit and a compare that GitHub holds end together within the call timeout of 10 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := localBoardOfLogin(t, dataFolder, gitHubThatHoldsCompares{gitHub: gitHubOfLocalPayments(), rateLimitTakes: 6 * time.Second}, &ghLogin{token: tokenOfTheSession}, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				start := time.Now()

				page := get(board, atLoopback+comparisonPath)

				require.Equal(t, 10*time.Second, time.Since(start))
				require.Contains(t, textOf(partOf(t, page.Body.String(), "comparison")), "GitHub gave no answer within 10s")
			})
		})
	})
}

type gitHubThatHoldsCompares struct {
	gitHub         http.RoundTripper
	rateLimitTakes time.Duration
	release        chan struct{}
}

func (g gitHubThatHoldsCompares) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/rate_limit" {
		time.Sleep(g.rateLimitTakes)
	}
	if strings.Contains(r.URL.Path, "/compare/") {
		select {
		case <-g.release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return g.gitHub.RoundTrip(r)
}

type comparedBoard struct {
	board  *server.Server
	viewer *http.Cookie
}

func (b comparedBoard) get(path string) *httptest.ResponseRecorder {
	if b.viewer == nil {
		return get(b.board, atLoopback+path)
	}
	return getAs(b.board, path, b.viewer)
}
