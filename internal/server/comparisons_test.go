//go:build unit

package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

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
				gitHub := gitHubOfPayments().
					answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, addRetryToPayments.SHA, "ahead", 2, addRetryToPayments, logDeclined)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				holdStagingAndProduction(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				run(t, board)
				time.Sleep(time.Minute)
				synctest.Wait()
				noteBefore := readProblemNoteOf(t, getAs(board, environmentsPath, viewer).Body.String())
				require.Equal(t, readProblemNote{text: "The board cannot reach GitHub. The data is from 2000-01-01 00:01 UTC.", datetime: "2000-01-01T00:01:00Z"}, noteBefore)
				time.Sleep(30 * time.Second)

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
}

type gitHubThatHoldsCompares struct {
	gitHub http.RoundTripper
}

func (g gitHubThatHoldsCompares) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/compare/") {
		<-r.Context().Done()
		return nil, r.Context().Err()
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
