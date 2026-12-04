//go:build unit

package server_test

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestCommitFinder(t *testing.T) {
	const repositoryPath = "/repositories/octo-org/payments"
	retryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: fakeClockStart.Add(-2 * time.Hour)}
	modes := []struct {
		name      string
		token     string
		linksFrom string
		gitHub    func() *fakeGitHub
		board     func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard
	}{
		{
			name:      "with a GitHub App",
			token:     tokenOfOctoOrg,
			linksFrom: "https://board.example.com",
			gitHub:    gitHubOfPayments,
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
	findPath := func(input string) string {
		return repositoryPath + "?" + url.Values{"commit": {input}}.Encode()
	}
	holdRelease := func(t *testing.T, dataFolder string) {
		opened := storeIn(t, dataFolder)
		require.NoError(t, opened.KeepDefaultBranch(context.Background(), paymentsOfOctoOrg.ID, "main"))
		require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))
	}

	t.Run("open", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name+", the full SHA of a commit that the store holds, in upper case and with spaces at its ends, opens the page of that commit with no request to GitHub for the repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub()
					board := mode.board(t, dataFolder, gitHub)

					page := board.get(findPath("  " + strings.ToUpper(addRetryToPayments.SHA) + " "))

					require.Equal(t, http.StatusSeeOther, page.Code)
					require.Equal(t, mode.linksFrom+repositoryPath+"/commits/"+addRetryToPayments.SHA, page.Header().Get("Location"))
					require.Empty(t, requestsOf(gitHub, "/repos/"))
				})
			})

		}

		t.Run("a store that cannot read the commit of a full SHA shows a message in the form, and writes the error to the log", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHubOfPayments()}, log, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retryHead.SHA}, retryHead, nil, nil))
				execute(t, asOperator(t, dataFolder), `ALTER TABLE branch_commits RENAME TO branch_commits_aside`)
				viewer := signIn(t, board, "a1b2c3")

				page := getAs(board, findPath(retryHead.SHA), viewer)

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, `The board cannot open "`+retryHead.SHA+`": the board cannot read the commits of this repository from its store.`, commitFormMessageOf(t, page.Body.String()))
				requireLogged(t, log, `level=ERROR msg="the board cannot read a commit of a repository" repository=octo-org/payments sha=`+retryHead.SHA)
			})
		})
	})

	t.Run("find", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name+", a short SHA, a full SHA that the store does not hold, a tag and a branch name each read the commit of the input from GitHub once with the token of the repository, and open the page of the commit that GitHub gives with the shown branch, and the store keeps nothing of it", func(t *testing.T) {
				cases := []struct {
					input string
					ref   string
				}{
					{input: "3f2a1c9", ref: "3f2a1c9"},
					{input: " " + strings.ToUpper(retryHead.SHA) + " ", ref: retryHead.SHA},
					{input: "v1.2.3", ref: "v1.2.3"},
					{input: "release/1.2", ref: "release/1.2"},
					{input: "Release-2026-12-04-Hotfix-Of-The-Payment", ref: "Release-2026-12-04-Hotfix-Of-The-Payment"},
				}
				for _, c := range cases {
					t.Run(c.input, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							dataFolder := t.TempDir()
							gitHub := mode.gitHub().answerCommitOfRef(paymentsOfOctoOrg, mode.token, c.ref, retryHead)
							board := mode.board(t, dataFolder, gitHub)
							holdRelease(t, dataFolder)

							page := board.get(findPath(c.input) + "&branch=release%2F1.2")

							require.Equal(t, http.StatusSeeOther, page.Code, c.input)
							require.Equal(t, mode.linksFrom+repositoryPath+"/commits/"+retryHead.SHA+"?branch=release%2F1.2", page.Header().Get("Location"), c.input)
							require.Equal(t, []string{commitOfRefRequest(paymentsOfOctoOrg, c.ref)}, requestsOf(gitHub, "/repos/"), c.input)
							_, held, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, retryHead.SHA)
							require.NoError(t, err)
							require.False(t, held, c.input)
						})
					})
				}
			})

			t.Run(mode.name+", an input that GitHub does not find shows the page with a message that names the input, and a short SHA of 4 to 39 hexadecimal characters also asks for more characters", func(t *testing.T) {
				moreCharacters := ", and a short SHA that matches more than one commit needs more characters."
				cases := []struct {
					input   string
					message string
				}{
					{input: "9171", message: `The board cannot open "9171": GitHub finds no commit with this SHA in this repository` + moreCharacters},
					{input: "9171E63E5B0A8C2D4F6E8A0C2E4D6F8A0B2C4D6", message: `The board cannot open "9171E63E5B0A8C2D4F6E8A0C2E4D6F8A0B2C4D6": GitHub finds no commit with this SHA in this repository` + moreCharacters},
					{input: "917", message: `The board cannot open "917": GitHub finds no commit, tag or branch with this name in this repository.`},
					{input: "v9.9.9", message: `The board cannot open "v9.9.9": GitHub finds no commit, tag or branch with this name in this repository.`},
					{input: "release-2026-12-04-hotfix-of-the-payment", message: `The board cannot open "release-2026-12-04-hotfix-of-the-payment": GitHub finds no commit, tag or branch with this name in this repository.`},
					{input: retryHead.SHA, message: `The board cannot open "` + retryHead.SHA + `": GitHub finds no commit with this SHA in this repository.`},
				}
				for _, c := range cases {
					t.Run(c.input, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							dataFolder := t.TempDir()
							gitHub := mode.gitHub().answerNoCommitOfRef(paymentsOfOctoOrg, mode.token, c.input)
							board := mode.board(t, dataFolder, gitHub)

							page := board.get(findPath(c.input))

							require.Equal(t, http.StatusOK, page.Code, c.input)
							require.Equal(t, c.message, commitFormMessageOf(t, page.Body.String()), c.input)
							require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Add a retry to the payment client", c.input)
						})
					})
				}
			})

			t.Run(mode.name+", an input of spaces only and an input of more than 255 characters show a message and read nothing from GitHub, and an input of 255 characters reads GitHub", func(t *testing.T) {
				cases := []struct {
					name    string
					input   string
					message string
					reads   int
				}{
					{name: "no input", input: "", message: `The board cannot open "": the form needs a SHA, a pull request number such as #482, or a tag.`},
					{name: "spaces only", input: "   ", message: `The board cannot open " ": the form needs a SHA, a pull request number such as #482, or a tag.`},
					{name: "256 characters", input: strings.Repeat("é", 256), message: `The board cannot open "` + strings.Repeat("é", 256) + `": the form takes at most 255 characters.`},
					{name: "255 characters with a space at each end", input: " " + strings.Repeat("é", 255) + " ", message: `The board cannot open " ` + strings.Repeat("é", 255) + ` ": GitHub finds no commit, tag or branch with this name in this repository.`, reads: 1},
				}
				for _, c := range cases {
					t.Run(c.name, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							dataFolder := t.TempDir()
							gitHub := mode.gitHub().answerNoCommitOfRef(paymentsOfOctoOrg, mode.token, strings.Repeat("é", 255))
							board := mode.board(t, dataFolder, gitHub)

							page := board.get(findPath(c.input))

							require.Equal(t, http.StatusOK, page.Code)
							require.Equal(t, c.message, commitFormMessageOf(t, page.Body.String()))
							require.Len(t, requestsOf(gitHub, "/repos/"), c.reads)
						})
					})
				}
			})

			t.Run(mode.name+", an input of one dot, or one that holds two dots, which git gives no tag or branch, shows a message and reads nothing from GitHub", func(t *testing.T) {
				for _, input := range []string{".", "..", "v1..2", "../commits"} {
					t.Run(input, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							dataFolder := t.TempDir()
							gitHub := mode.gitHub()
							board := mode.board(t, dataFolder, gitHub)

							page := board.get(findPath(input))

							require.Equal(t, http.StatusOK, page.Code)
							require.Equal(t, `The board cannot open "`+input+`": git gives the name . and a name with two dots to no tag or branch.`, commitFormMessageOf(t, page.Body.String()))
							require.Empty(t, requestsOf(gitHub, "/repos/"))
						})
					})
				}
			})

			t.Run(mode.name+", a read that GitHub refuses shows the page with a message that gives the answer of GitHub, and the page answers 200 with its data", func(t *testing.T) {
				cases := []struct {
					name   string
					status int
					body   string
					cause  string
				}{
					{name: "a repository that the token cannot read", status: http.StatusNotFound, body: `{"message":"Not Found"}`, cause: "the repository octo-org/payments on github.com does not exist, or the token cannot read it"},
					{name: "a refused token", status: http.StatusUnauthorized, body: `{"message":"Bad credentials"}`, cause: "Bad credentials"},
					{name: "an error of GitHub", status: http.StatusInternalServerError, body: `{"message":"Server Error"}`, cause: "github.com answered 500: Server Error"},
				}
				for _, c := range cases {
					t.Run(c.name, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							dataFolder := t.TempDir()
							gitHub := mode.gitHub().answer(commitOfRefRequest(paymentsOfOctoOrg, "v1.2.3")+" Bearer "+mode.token, c.status, c.body)
							board := mode.board(t, dataFolder, gitHub)

							page := board.get(findPath("v1.2.3"))

							require.Equal(t, http.StatusOK, page.Code, c.name)
							require.Contains(t, commitFormMessageOf(t, page.Body.String()), `The board cannot open "v1.2.3": `, c.name)
							require.Contains(t, commitFormMessageOf(t, page.Body.String()), c.cause, c.name)
							require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Add a retry to the payment client", c.name)
						})
					})
				}
			})

			t.Run(mode.name+", a read that GitHub does not answer shows, after the call timeout of 10 seconds, a message with the cause, and the page answers 200 with its data", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					board := mode.board(t, dataFolder, gitHubThatHoldsFinds{gitHub: mode.gitHub()})
					start := time.Now()

					page := board.get(findPath("v1.2.3"))

					require.Equal(t, 10*time.Second, time.Since(start))
					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, `The board cannot open "v1.2.3": GitHub gave no answer within 10s.`, commitFormMessageOf(t, page.Body.String()))
					require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Add a retry to the payment client")
				})
			})

			t.Run(mode.name+", a find that fails shows no note of failed reads on the next page, and marks no repository to backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().answer(commitOfRefRequest(paymentsOfOctoOrg, "v1.2.3")+" Bearer "+mode.token, http.StatusBadGateway, `{"message":"Bad Gateway"}`)
					board := mode.board(t, dataFolder, gitHub)
					toBackfillBefore := repositoriesToBackfillIn(t, dataFolder)
					failed := board.get(findPath("v1.2.3"))
					require.Contains(t, commitFormMessageOf(t, failed.Body.String()), "answered 502: Bad Gateway")

					page := board.get(repositoryPath)

					require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page.Body.String()))
					require.Equal(t, toBackfillBefore, repositoriesToBackfillIn(t, dataFolder))
				})
			})

			t.Run(mode.name+", two finds at the same time each open the page of their commit", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().
						answerCommitOfRef(paymentsOfOctoOrg, mode.token, "v1.2.3", retryHead).
						answerCommitOfRef(paymentsOfOctoOrg, mode.token, "v1.2.2", addRetryToPayments)
					board := mode.board(t, dataFolder, gitHub)
					pages := make([]*httptest.ResponseRecorder, 2)

					var both sync.WaitGroup
					for n, input := range []string{"v1.2.3", "v1.2.2"} {
						both.Go(func() { pages[n] = board.get(findPath(input)) })
					}
					both.Wait()

					require.Equal(t, mode.linksFrom+repositoryPath+"/commits/"+retryHead.SHA, pages[0].Header().Get("Location"))
					require.Equal(t, mode.linksFrom+repositoryPath+"/commits/"+addRetryToPayments.SHA, pages[1].Header().Get("Location"))
				})
			})
		}

		t.Run("with a GitHub App whose private key does not parse, a find shows a message with the error of the key, reads nothing from GitHub, and the page answers 200 with its data", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerCommitOfRef(paymentsOfOctoOrg, tokenOfOctoOrg, "v1.2.3", retryHead)
				board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")

				page := getAs(board, findPath("v1.2.3"), viewer)

				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, commitFormMessageOf(t, page.Body.String()), `The board cannot open "v1.2.3": the private key of the App`)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Add a retry to the payment client")
				require.Empty(t, requestsOf(gitHub, "/repos/"))
			})
		})

		t.Run("with a GitHub App, a find that succeeds while the reads of the board fail does not move the time of the data in the note of failed reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments().answerCommitOfRef(paymentsOfOctoOrg, tokenOfOctoOrg, "v1.2.3", retryHead))
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				require.Equal(t, http.StatusOK, getAs(board, repositoryPath, viewer).Code)
				run(t, board)
				gitHub.stopAnswering()
				time.Sleep(90 * time.Second)
				synctest.Wait()
				gitHub.answerAgain()
				noteBefore := readProblemNoteOf(t, getAs(board, repositoryPath, viewer).Body.String())
				require.False(t, noteBefore.hidden)

				page := getAs(board, findPath("v1.2.3"), viewer)

				require.Equal(t, http.StatusSeeOther, page.Code)
				require.Equal(t, noteBefore, readProblemNoteOf(t, getAs(board, repositoryPath, viewer).Body.String()))
			})
		})
	})
}

func commitFormMessageOf(t *testing.T, page string) string {
	message := regexp.MustCompile(`(?s)<p [^>]*>.*?</p>`).FindString(partOf(t, page, "commit-form"))
	return strings.Join(strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(message, ""))), " ")
}

type gitHubThatHoldsFinds struct {
	gitHub http.RoundTripper
}

func (g gitHubThatHoldsFinds) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/commits/") {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	return g.gitHub.RoundTrip(r)
}
