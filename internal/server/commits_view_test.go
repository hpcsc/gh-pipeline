//go:build unit

package server_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestCommitsView(t *testing.T) {
	payments := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}
	paymentsOnly := installation{id: 51234567, repositories: []string{"octo-org/payments"}}
	addRetry := pipeline.Commit{
		SHA:         "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
		Subject:     "Add a retry to the payment client",
		Author:      "Ada Lovelace",
		CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC),
		Parents:     []string{"1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"},
	}

	t.Run("open", func(t *testing.T) {
		t.Run("a viewer whose list from GitHub holds the repository gets the page of the repository, which names it", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of it, also when the store holds commits of it, and a repository that does not exist gets the same answer", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", CommittedAt: addRetry.CommittedAt}, nil))
			viewer := signIn(t, board, "a1b2c3")

			unreadable := getAs(board, "/repositories/octo-org/ledger", viewer)
			missing := getAs(board, "/repositories/octo-org/nosuch", viewer)

			require.Equal(t, http.StatusNotFound, unreadable.Code)
			require.Contains(t, unreadable.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, unreadable.Body.String(), "ledger")
			require.NotContains(t, unreadable.Body.String(), "Add the ledger of refunds")
			require.Equal(t, http.StatusNotFound, missing.Code)
			require.Equal(t, unreadable.Body.String(), missing.Body.String())
		})

		t.Run("a viewer who can read several repositories gets the page of the repository in the path, and not of another repository of the list", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/api", "octo-org/payments"}})
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			api := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "api"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, api, github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "payments"})
			require.NoError(t, opened.KeepCommit(context.Background(), api.ID, addRetry, nil))

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
			require.Contains(t, page.Body.String(), "The board holds no commit of this repository yet")
			require.NotContains(t, page.Body.String(), "octo-org/api")
		})

		t.Run("a repository whose name is in the list under another owner gets 404", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", paymentsOnly, installation{id: 51234590, repositories: []string{"octocat/dotfiles"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/octocat/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
		})

		t.Run("the owner and the name match the list with no regard to case, and the page names the repository as the list does", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/Octo-Org/PAYMENTS", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
			require.NotContains(t, page.Body.String(), "PAYMENTS")
		})

		t.Run("a repository that changed its name on GitHub opens under its new name with the commits that the store keeps under its old name, because the page reads them by the ID in the viewer's list", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, github.Repository{ID: payments.ID, InstallationID: payments.InstallationID, Owner: "octo-org", Name: "payments-api"})
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil))
			viewer := signIn(t, board, "a1b2c3")

			renamed := getAs(board, "/repositories/octo-org/payments", viewer)
			oldName := getAs(board, "/repositories/octo-org/payments-api", viewer)

			require.Equal(t, http.StatusOK, renamed.Code)
			require.Contains(t, renamed.Body.String(), "octo-org/payments")
			require.NotContains(t, renamed.Body.String(), "The board holds no commit of this repository yet")
			require.Equal(t, http.StatusNotFound, oldName.Code)
		})

		t.Run("a repository with no commit in the store shows that the board holds no commit of it yet", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "The board holds no commit of this repository yet")
		})

		t.Run("a GET with no sign-in goes to /signin, which keeps the path of the page", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			page := get(board, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments", page.Header().Get("Location"))
		})

		t.Run("a browser with no sign-in comes back to the page after GitHub signs it in", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			browser := newBrowser(t)

			toSignIn, err := url.Parse(browser.get(board, "/repositories/octo-org/payments").Header().Get("Location"))
			require.NoError(t, err)
			state := authorizeState(t, browser.get(board, toSignIn.RequestURI()))
			signedIn := browser.get(board, "/signin/done?"+url.Values{"code": {"a1b2c3"}, "state": {state}}.Encode())
			page := browser.get(board, path(t, signedIn.Header().Get("Location")))

			require.Equal(t, "https://board.example.com/repositories/octo-org/payments", signedIn.Header().Get("Location"))
			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
		})

		t.Run("the page shows the login of the viewer and a button that signs out", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Contains(t, page.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
			require.Contains(t, page.Body.String(), "Sign out")
		})

		t.Run("the page uses the list that the sign-in keeps, with no call to GitHub in the 10 minutes after the page / read it", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")
			getAs(board, "/", viewer)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, 1, requestCount(gitHub, "GET https://api.github.com/user/installations?per_page=100"))
		})

		t.Run("a GitHub that does not answer shows a message after 10 seconds, half of the grace of a stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				gitHub.hang = true
				started := time.Now()

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				require.Equal(t, 10*time.Second, time.Since(started))
				require.Equal(t, http.StatusBadGateway, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub")
			})
		})

		t.Run("when GitHub refuses the user token of a sign-in, the sign-in ends, and the browser goes to /signin, which keeps the path of the page, with no page in the answer", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments", page.Header().Get("Location"))
			require.NotContains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.Equal(t, -1, cookieNamed(t, page, "gh_pipeline_signin").MaxAge)
			require.Equal(t, http.StatusSeeOther, getAs(board, "/", viewer).Code)
		})

		t.Run("another refusal of GitHub shows the message that the page / shows", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
			require.NotContains(t, page.Body.String(), "The board holds no commit of this repository yet")
		})

		t.Run("a store that cannot read the commits of the repository shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE commits RENAME TO commits_aside`)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository")
			require.NotContains(t, page.Body.String(), "The board holds no commit of this repository yet")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
		})
	})
}
