//go:build unit

package server_test

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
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
		linksFrom string
		gitHub    func() *fakeGitHub
		board     func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard
	}{
		{
			name:      "with a GitHub App",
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
			gitHub: gitHubOfLocalPayments,
			board: func(t *testing.T, dataFolder string, gitHub http.RoundTripper) comparedBoard {
				return comparedBoard{board: localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)}
			},
		},
	}
	findPath := func(input string) string {
		return repositoryPath + "?" + url.Values{"commit": {input}}.Encode()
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

			t.Run(mode.name+", the full SHA of a commit that the store does not hold, and the short SHA of a commit that it holds, show the page of the repository with a message that names the input, and the page answers 200", func(t *testing.T) {
				for _, input := range []string{retryHead.SHA, "3f2a1c9"} {
					synctest.Test(t, func(t *testing.T) {
						dataFolder := t.TempDir()
						board := mode.board(t, dataFolder, mode.gitHub())

						page := board.get(findPath(input))

						require.Equal(t, http.StatusOK, page.Code, input)
						require.Equal(t, `The board cannot open "`+input+`": the board holds no commit with this SHA in this repository.`, commitFormMessageOf(t, page.Body.String()), input)
						require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Add a retry to the payment client", input)
					})
				}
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
}

func commitFormMessageOf(t *testing.T, page string) string {
	message := regexp.MustCompile(`(?s)<p [^>]*>.*?</p>`).FindString(partOf(t, page, "commit-form"))
	return strings.Join(strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(message, ""))), " ")
}
