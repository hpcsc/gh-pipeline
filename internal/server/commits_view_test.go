//go:build unit

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/hpcsc/gh-pipeline/internal/store"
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
	deployed := func(id int64, environment, sha, status string) pipeline.Deployment {
		at := addRetry.CommittedAt.Add(time.Duration(id-1800) * time.Minute)
		return pipeline.Deployment{ID: id, Environment: environment, SHA: sha, Ref: "main", CreatedAt: at, Status: status, StatusID: 52004000 + id, StatusAt: at.Add(2 * time.Minute)}
	}
	keepDeployments := func(t *testing.T, opened *store.Store, deployments ...pipeline.Deployment) {
		require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, deployments))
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
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", CommittedAt: addRetry.CommittedAt}, nil, nil))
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
			require.NoError(t, opened.KeepCommit(context.Background(), api.ID, addRetry, nil, nil))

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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			viewer := signIn(t, board, "a1b2c3")

			renamed := getAs(board, "/repositories/octo-org/payments", viewer)
			oldName := getAs(board, "/repositories/octo-org/payments-api", viewer)

			require.Equal(t, http.StatusOK, renamed.Code)
			require.Contains(t, renamed.Body.String(), "octo-org/payments")
			require.Contains(t, renamed.Body.String(), "Add a retry to the payment client")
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

		for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments/commits/" + addRetry.SHA} {
			t.Run("the page "+path+" links to the list of repositories and to the environments page of the repository", func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

				page := getAs(board, path, viewer).Body.String()

				back := regexp.MustCompile(`(?s)<p class="back">.*?</p>`).FindString(page)
				require.Equal(t, []string{"/", "https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(back))
				require.Equal(t, "All repositories · Environments of octo-org/payments", textOf(back))
			})
		}
	})

	t.Run("pushes", func(t *testing.T) {
		t.Run("lists the pushes to the default branch newest first, each with the short SHA, the subject and the time in UTC of its newest commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: time.Date(2026, 11, 20, 20, 16, 40, 0, time.FixedZone("AEDT", 11*60*60)), Parents: []string{addRetry.SHA}}
			merge := pipeline.Commit{SHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Subject: "Merge pull request #54 from octo-org/retry", CommittedAt: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), Parents: []string{logRetry.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, textOf(page.Body.String()),
				"7a8b9c0", "2026-11-20 12:00 UTC", "Merge pull request #54 from octo-org/retry",
				"2c3d4e5", "2026-11-20 09:16 UTC", "Log the retry of the payment client",
				"3f2a1c9", "2026-11-20 09:14 UTC", "Add a retry to the payment client",
			)
		})

		t.Run("each push gives the script of the board the time of its newest commit in UTC in RFC 3339 form, also for a commit whose time has another zone, with that time in UTC in the layout of the board as its text", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: time.Date(2026, 11, 20, 20, 16, 40, 0, time.FixedZone("AEDT", 11*60*60)), Parents: []string{addRetry.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []shownTime{
				{datetime: "2026-11-20T09:16:40Z", text: "2026-11-20 09:16 UTC"},
				{datetime: "2026-11-20T09:14:03Z", text: "2026-11-20 09:14 UTC"},
			}, shownTimesOf(rowsOf(page.Body.String())))
		})

		t.Run("a row shows +N in push when N older commits came in the push, and lists no row for them, and a push with no older commit shows no such mark", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			now := time.Now().UTC()
			first := pipeline.Commit{SHA: "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", Subject: "Start the payment client", CommittedAt: now.Add(-4 * time.Hour)}
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: now.Add(-3 * time.Hour), Parents: []string{first.SHA}}
			fixTypo := pipeline.Commit{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix a typo in the README", CommittedAt: now.Add(-2 * time.Hour), Parents: []string{logRetry.SHA}}
			bumpGo := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Bump the Go version", CommittedAt: now.Add(-time.Hour), Parents: []string{fixTypo.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, bumpGo, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, fixTypo, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, first, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Bump the Go version", "+2 in push", "Start the payment client")
			require.Equal(t, 1, strings.Count(page.Body.String(), "in push"))
			require.NotContains(t, page.Body.String(), "Fix a typo in the README")
			require.NotContains(t, page.Body.String(), "Log the retry of the payment client")
		})

		t.Run("a commit with no run from before the days to keep runs is a row of its own, because the server can have deleted its runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			now := time.Now().UTC()
			beforeTheDays := pipeline.Commit{SHA: "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", Subject: "Start the payment client", CommittedAt: now.Add(-91 * 24 * time.Hour)}
			inTheDays := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: now.Add(-89 * 24 * time.Hour), Parents: []string{beforeTheDays.SHA}}
			bumpGo := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Bump the Go version", CommittedAt: now.Add(-time.Hour), Parents: []string{inTheDays.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, bumpGo, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, inTheDays, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, beforeTheDays, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Bump the Go version", "+1 in push", "Start the payment client")
			require.Equal(t, 1, strings.Count(page.Body.String(), "in push"))
		})

		t.Run("a row has one icon for each run of the pipeline of its newest commit, with the name of the workflow and the state as its text, and the other runs on the SHA and the runs of its older commits get no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433704, "Review", "pull_request", "completed", "failure")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{
				runOf(30433701, "CI", "push", "completed", "success"),
				runOf(30433702, "Deploy", "workflow_run", "queued", ""),
				runOf(30433703, "Nightly", "schedule", "completed", "failure"),
			}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "+1 in push")
			require.Equal(t, []string{"CI: success", "Deploy: queued"}, iconTexts(rowsOf(page.Body.String())))
			require.NotContains(t, rowsOf(page.Body.String()), "Nightly")
		})

		t.Run("the icons of a row count each run of the pipeline, a run downstream of another run included, and no other run on the SHA, also no run downstream of one", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.EndedAt = ".github/workflows/ci.yml", addRetry.CommittedAt, addRetry.CommittedAt.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", addRetry.CommittedAt.Add(7*time.Minute)
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "failure")
			nightly.WorkflowPath, nightly.CreatedAt, nightly.EndedAt = ".github/workflows/nightly.yml", addRetry.CommittedAt.Add(time.Hour), addRetry.CommittedAt.Add(time.Hour+time.Minute)
			report := runOf(30433704, "Nightly report", "workflow_run", "completed", "success")
			report.WorkflowPath, report.CreatedAt = ".github/workflows/report.yml", addRetry.CommittedAt.Add(time.Hour+2*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, deploy, nightly, report}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs: {}\n"},
				".github/workflows/report.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "on:\n  workflow_run:\n    workflows: [Nightly]\n    types: [completed]\njobs: {}\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"CI: success", "Deploy: success"}, iconTexts(rowsOf(page.Body.String())))
		})

		t.Run("the icons tell success, failure, cancelled, skipped, in progress and queued apart with the icons of gh pipeline, and a run that has not completed is in progress when it or one of its jobs started", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			approval := runOf(30433707, "Approve", "push", "waiting", "")
			approval.Jobs = []pipeline.Job{{ID: 86201101, Name: "gate", Status: "in_progress", StartedAt: addRetry.CommittedAt}}
			notify := runOf(30433708, "Notify", "push", "queued", "")
			notify.Jobs = []pipeline.Job{{ID: 86201102, Name: "notify", Status: "queued"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{
				runOf(30433701, "Build", "push", "completed", "success"),
				runOf(30433702, "Lint", "push", "completed", "failure"),
				runOf(30433703, "Scan", "push", "completed", "timed_out"),
				runOf(30433704, "Docs", "push", "completed", "cancelled"),
				runOf(30433705, "Release", "push", "completed", "skipped"),
				runOf(30433706, "Audit", "push", "completed", "neutral"),
				runOf(30433709, "Deploy", "push", "in_progress", ""),
				approval,
				notify,
			}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, map[string]string{
				"Build: success":       "✓",
				"Lint: failure":        "✗",
				"Scan: failure":        "✗",
				"Docs: cancelled":      "⊘",
				"Release: skipped":     "–",
				"Audit: skipped":       "–",
				"Deploy: in progress":  "●",
				"Approve: in progress": "●",
				"Notify: queued":       "○",
			}, iconsByText(page.Body.String()))
		})

		t.Run("a row with no run shows that the commit has no runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "No runs")
		})

		t.Run("a row whose commit has only other runs, such as a schedule run, shows that it has only other runs, and no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "Nightly", "schedule", "completed", "failure")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "Only other runs on this SHA")
			require.NotContains(t, page.Body.String(), "No runs")
			require.Empty(t, iconTexts(rowsOf(page.Body.String())))
		})

		t.Run("each subject and workflow name shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			markup := addRetry
			markup.Subject = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, markup, []pipeline.Run{runOf(30433701, "<b>CI</b>", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.NotContains(t, page.Body.String(), "<script>")
			require.Contains(t, page.Body.String(), "&lt;b&gt;CI&lt;/b&gt;: success")
			require.NotContains(t, page.Body.String(), "<b>CI</b>")
		})

		t.Run("the page makes no call to GitHub other than the read of the viewer's list", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			viewer := signIn(t, board, "a1b2c3")
			before := len(gitHub.requests())

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Add a retry to the payment client")
			require.Equal(t, []string{
				"GET https://api.github.com/user/installations?per_page=100",
				"GET https://api.github.com/user/installations/51234567/repositories?per_page=100",
			}, gitHub.requests()[before:])
		})

		t.Run("a store that cannot read the runs of a commit shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			execute(t, asOperator(t, dataFolder), `ALTER TABLE jobs RENAME TO jobs_aside`)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository")
			require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
		})

		t.Run("a repository with more than 50 commits of the default branch in the store lists the pushes of its 50 newest", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepNumberedCommits(t, storeIn(t, dataFolder), payments, 51)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			rows := rowsOf(page.Body.String())
			require.Equal(t, 50, strings.Count(rows, `<span class="sha">`))
			requireInOrder(t, rows, "Change 51", "Change 02")
			require.NotContains(t, rows, "Change 01")
		})

		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: addRetry.CommittedAt.Add(2 * time.Hour), Parents: []string{addRetry.SHA}}
		merge := pipeline.Commit{SHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Subject: "Merge pull request #54 from octo-org/retry", CommittedAt: addRetry.CommittedAt.Add(3 * time.Hour), Parents: []string{logRetry.SHA}}
		keepThreePushes := func(t *testing.T, opened *store.Store) {
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}, nil))
		}

		t.Run("a row whose commit is the live commit of one or two environments shows Live: and their names in the order of the environments, and a row that is live in no environment shows no chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "staging", merge.SHA, "success"), deployed(1803, "Production", merge.SHA, "success"), deployed(1802, "development", addRetry.SHA, "success"))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"Live: Production, staging", "", "Live: development"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a row whose commit is the live commit of three or more environments shows Live in N environments, and the names of all of them in the title of the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "staging", merge.SHA, "success"), deployed(1803, "production", merge.SHA, "success"), deployed(1802, "development", merge.SHA, "success"))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			rows := partOf(t, page.Body.String(), "commits")
			require.Equal(t, []string{"Live in 3 environments", "", ""}, liveChipsOf(rows))
			require.Contains(t, rows, `title="Live in development, production, staging"`)
		})

		t.Run("the chip of a push whose commit is live in one or two rows of the environments page names each of those rows by its environment and its matrix values", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened,
				deployed(1804, "workers", logRetry.SHA, "success"),
				byDeployJob(deployed(1803, "workers", addRetry.SHA, "success")),
				deployed(1802, "staging", merge.SHA, "success"),
				byDeployJob(deployed(1801, "workers", merge.SHA, "success")),
			)
			keepDeployJob(t, opened, payments, 1803, "Deploy emails to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy invoices to workers")

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"Live: staging, workers · invoices", "Live: workers", "Live: workers · emails"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("the chip of a push whose commit is live in three or more rows of the environments page shows Live in N environments, where N counts those rows, and its title names each of them", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened,
				byDeployJob(deployed(1803, "workers", merge.SHA, "success")),
				deployed(1802, "workers", merge.SHA, "success"),
				byDeployJob(deployed(1801, "workers", merge.SHA, "success")),
			)
			keepDeployJob(t, opened, payments, 1803, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy emails to workers")

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			rows := partOf(t, page.Body.String(), "commits")
			require.Equal(t, []string{"Live in 3 environments", "", ""}, liveChipsOf(rows))
			require.Contains(t, rows, `title="Live in workers, workers · emails, workers · invoices"`)
		})

		t.Run("the commit of a newer deployment that is in progress or failed gets no chip, and the live commit of its environment keeps the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened,
				deployed(1807, "staging", logRetry.SHA, "failure"), deployed(1806, "staging", addRetry.SHA, "success"),
				deployed(1805, "production", merge.SHA, "in_progress"), deployed(1804, "production", addRetry.SHA, "success"),
			)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"", "", "Live: production, staging"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a deploy that makes a new live commit moves the chip at the next fetch of the list that each update swaps", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", addRetry.SHA, "success"))
			before := getAs(board, "/repositories/octo-org/payments", viewer)
			require.Equal(t, []string{"", "", "Live: production"}, liveChipsOf(partOf(t, before.Body.String(), "commits")))

			keepDeployments(t, opened, deployed(1805, "production", merge.SHA, "success"))

			page := getAs(board, "/repositories/octo-org/payments", viewer)
			require.Equal(t, []string{"Live: production", "", ""}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("in the local mode, the chips show as with a GitHub App", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", merge.SHA, "success"))
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{payments}
			board, err := newBoard(t, config)
			require.NoError(t, err)

			page := get(board, atLoopback+"/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Live: production", "", ""}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a store that cannot read the deployments shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", merge.SHA, "success"))
			execute(t, asOperator(t, dataFolder), `UPDATE deployments SET status_at = 'the morning of the deploy'`)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the deployments of this repository")
			require.NotContains(t, page.Body.String(), "Merge pull request #54 from octo-org/retry")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the deployments of a repository" repository=octo-org/payments`)
		})
	})

	t.Run("open pull requests", func(t *testing.T) {
		refundRetryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		refundLedgerHead := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Add the refunds to the ledger", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(30 * time.Minute), Parents: []string{addRetry.SHA}}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: refundRetryHead.SHA}
		refundLedger := pipeline.PullRequest{Number: 56, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: refundLedgerHead.SHA}

		t.Run("lists the open pull requests under the pushes, newest number first, each with the short SHA of its head commit, its title, and its number in place of the time", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "pull_request", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(),
				"Pushes to the default branch", "3f2a1c9", "Add a retry to the payment client",
				"Open pull requests",
				"4a5b6c7", "PR #58", "Retry the refund client on a timeout",
				"6a7b8c9", "PR #56", "Show refunds in the ledger",
			)
		})

		t.Run("a row has one icon for each run of the pipeline of the head commit, with the name of the workflow and the state as its text, and the other runs on the SHA get no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{
				runOf(30433701, "CI", "pull_request", "completed", "failure"),
				runOf(30433702, "Lint", "pull_request", "in_progress", ""),
				runOf(30433703, "Review", "pull_request_review", "completed", "success"),
			}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "PR #58", "Retry the refund client on a timeout")
			require.Equal(t, map[string]string{"CI: failure": "✗", "Lint: in progress": "●"}, iconsByText(page.Body.String()))
		})

		t.Run("a row whose head commit has no run shows that it has no runs, and a row whose head commit has only other runs shows that", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433703, "Review", "pull_request_review", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "PR #58", "No runs", "PR #56", "Only other runs on this SHA")
			require.Empty(t, iconTexts(page.Body.String()))
		})

		t.Run("the head commit of a pull request does not show as a push, and the pushes stay as they are without it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Pushes to the default branch", "Add a retry to the payment client", "Start the payment client", "Open pull requests", "PR #58")
			require.NotContains(t, page.Body.String(), "Retry on a timeout")
		})

		t.Run("a repository whose pull requests are all merged shows no section of pull requests, and no merged pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetry.Parents[0]}}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Add a retry to the payment client")
			require.NotContains(t, page.Body.String(), "Open pull requests")
			require.NotContains(t, page.Body.String(), "PR #54")
			require.NotContains(t, page.Body.String(), "Add the first retry")
		})

		t.Run("a repository with open pull requests and no commit of the default branch shows that it holds no commit, and lists the pull requests", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "The board holds no commit of this repository yet", "Open pull requests", "PR #58")
		})

		t.Run("each title shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			markup := refundRetry
			markup.Title = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, markup, refundRetryHead, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.NotContains(t, page.Body.String(), "<script>")
		})

		t.Run("a row whose head commit is the live commit of an environment shows the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "success")}, nil))
			keepDeployments(t, opened, deployed(1804, "preview-58", refundRetryHead.SHA, "success"))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"Live: preview-58", ""}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		failures := []struct {
			name   string
			change string
		}{
			{name: "the pull requests of the repository", change: `ALTER TABLE pull_requests RENAME TO pull_requests_aside`},
			{name: "the runs of a head commit", change: `ALTER TABLE jobs RENAME TO jobs_aside`},
			{name: "the workflow files of a head commit", change: `ALTER TABLE runs RENAME COLUMN workflow_blob_sha TO workflow_blob_sha_aside`},
		}
		for _, failure := range failures {
			t.Run("a store that cannot read "+failure.name+" shows a message and writes the error to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
				board := boardAfterSetupWith(t, dataFolder, gitHub, log)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
				execute(t, asOperator(t, dataFolder), failure.change)

				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the pull requests of this repository")
				require.NotContains(t, page.Body.String(), "Retry the refund client on a timeout")
				requireLogged(t, log, `level=ERROR msg="the board cannot read the pull requests of a repository" repository=octo-org/payments`)
			})
		}
	})

	t.Run("branch selector", func(t *testing.T) {
		const paymentsAddress = "https://board.example.com/repositories/octo-org/payments"
		now := time.Now().UTC().Truncate(time.Second)
		release := pipeline.Branch{Name: "release/1.2", NewestRunAt: now.Add(-time.Hour)}
		hotfix := pipeline.Branch{Name: "hotfix", NewestRunAt: now.Add(-48 * time.Hour)}
		stale := pipeline.Branch{Name: "release/1.0", NewestRunAt: now.Add(-31 * 24 * time.Hour)}
		retryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retryHead.SHA}
		keepBranches := func(t *testing.T, opened *store.Store, branches ...pipeline.Branch) {
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, branches))
		}
		parts := []string{"token-problem", "commits", "commit-header", "graph", "timeline", "details", "other-runs", "follow"}

		t.Run("the selector names the shown branch and lists the default branch first, then each branch with a run in the 30 days before the page, the newest run first, each a link to the page of the repository with that branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepBranches(t, storeIn(t, dataFolder), hotfix, stale, release)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch main", entries: []selectorEntry{
				{name: "main", address: paymentsAddress, shown: true},
				{name: "release/1.2", address: paymentsAddress + "?branch=release%2F1.2"},
				{name: "hotfix", address: paymentsAddress + "?branch=hotfix"},
			}}, branchSelectorOf(t, page.Body.String()))
		})

		t.Run("the selector lists at most 100 branches after the default branch, those with the newest runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			var branches []pipeline.Branch
			expected := []string{"main"}
			for n := 1; n <= 101; n++ {
				branches = append(branches, pipeline.Branch{Name: fmt.Sprintf("feature-%03d", n), NewestRunAt: now.Add(-time.Duration(n) * time.Minute)})
				if n <= 100 {
					expected = append(expected, fmt.Sprintf("feature-%03d", n))
				}
			}
			keepBranches(t, storeIn(t, dataFolder), branches...)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			var names []string
			for _, entry := range branchSelectorOf(t, page.Body.String()).entries {
				names = append(names, entry.name)
			}
			require.Equal(t, expected, names)
		})

		t.Run("a name with a slash, a hash, a plus sign, a percent sign or an ampersand links to the page of that branch, which shows it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			odd := pipeline.Branch{Name: "fix/a#b+c%d&e", NewestRunAt: now.Add(-2 * time.Hour)}
			keepBranches(t, storeIn(t, dataFolder), release, odd)
			entries := branchSelectorOf(t, getAs(board, "/repositories/octo-org/payments", viewer).Body.String()).entries
			require.Equal(t, selectorEntry{name: "fix/a#b+c%d&e", address: paymentsAddress + "?branch=fix%2Fa%23b%2Bc%25d%26e"}, entries[2])

			page := getAs(board, strings.TrimPrefix(entries[2].address, "https://board.example.com"), viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "Branch fix/a#b+c%d&e", branchSelectorOf(t, page.Body.String()).shown)
			require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Pushes to fix/a#b+c%d&e")
		})

		t.Run("the page of a repository with another branch in the address shows that branch: the selector marks its entry, the heading of the list names it, the list shows no push and says that the board reads the commits of the branch, and the page selects no commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch release/1.2", entries: []selectorEntry{
				{name: "main", address: paymentsAddress},
				{name: "release/1.2", address: paymentsAddress + "?branch=release%2F1.2", shown: true},
			}}, branchSelectorOf(t, body))
			require.Equal(t, "Pushes to release/1.2 The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends.", textOf(partOf(t, body, "commits")))
			require.Empty(t, textOf(partOf(t, body, "commit-header")))
			require.Empty(t, graphOf(body))
		})

		t.Run("the page of a commit with another branch in the address shows that commit, and the selector and the heading show that branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)

			page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2", viewer)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "Branch release/1.2", branchSelectorOf(t, body).shown)
			require.Equal(t, "Pushes to release/1.2 The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends.", textOf(partOf(t, body, "commits")))
			require.Contains(t, textOf(partOf(t, body, "commit-header")), "Add a retry to the payment client Ada Lovelace")
			require.NotEmpty(t, graphOf(body))
		})

		t.Run("with no branch in the address, or with the name of the default branch, the page shows the default branch: the selector marks it, the heading of the list names it, and the page selects its newest push", func(t *testing.T) {
			for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments?branch=main"} {
				t.Run(path, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					keepBranches(t, opened, release)

					page := getAs(board, path, viewer)

					body := page.Body.String()
					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "Branch main", branchSelectorOf(t, body).shown)
					require.True(t, branchSelectorOf(t, body).entries[0].shown)
					requireInOrder(t, partOf(t, body, "commits"), "Pushes to main", "Add a retry to the payment client")
					require.Equal(t, []string{"3f2a1c9"}, markedRows(body))
					require.Equal(t, "/repositories/octo-org/payments/commits/"+addRetry.SHA, followOf(t, body).fetch)
					require.Contains(t, linkAddresses(partOf(t, body, "commits")), paymentsAddress+"/commits/"+addRetry.SHA)
				})
			}
		})

		t.Run("a name that is neither the default branch nor a branch of the selector, also a name of the selector or the default branch in another case, and a branch whose newest run is older than the 30 days, gets 404 with no data of the repository", func(t *testing.T) {
			for _, name := range []string{"nosuch", "Release/1.2", "Main", "release/1.0"} {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
					keepBranches(t, opened, release, stale)

					for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments/commits/" + addRetry.SHA} {
						page := getAs(board, path+"?"+url.Values{"branch": {name}}.Encode(), viewer)

						body := page.Body.String()
						require.Equal(t, http.StatusNotFound, page.Code, path)
						require.Contains(t, body, "The board lists no branch with this name in this repository.", path)
						require.NotContains(t, body, "Add a retry to the payment client", path)
						require.NotContains(t, body, "Retry the refund client on a timeout", path)
						require.NotContains(t, body, `id="branch-selector"`, path)
						require.NotContains(t, body, "release/1.2", path)
					}
				})
			}
		})

		t.Run("the open pull requests show under the list for every branch, and each row links to the page of its head commit with the shown branch in the address", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))
			keepBranches(t, opened, release)

			onRelease := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String()
			onMain := getAs(board, "/repositories/octo-org/payments", viewer).Body.String()

			requireInOrder(t, partOf(t, onRelease, "commits"), "Pushes to release/1.2", "The board reads the last 50 commits of this branch from GitHub", "Open pull requests", "PR #58", "Retry the refund client on a timeout")
			require.Equal(t, []string{paymentsAddress + "/commits/" + retryHead.SHA + "?branch=release%2F1.2"}, linkAddresses(partOf(t, onRelease, "commits")))
			requireInOrder(t, partOf(t, onMain, "commits"), "The board holds no commit of this repository yet.", "Open pull requests", "PR #58")
			require.Equal(t, []string{paymentsAddress + "/commits/" + retryHead.SHA}, linkAddresses(partOf(t, onMain, "commits")))
		})

		t.Run("on each update, the page of a repository fetches its address with the branch, and the page of a commit fetches the page of that commit with the branch, so an update keeps the shown branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))
			keepBranches(t, opened, release)

			ofRepository := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String()
			ofCommit := getAs(board, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2", viewer).Body.String()

			require.Equal(t, "/repositories/octo-org/payments?branch=release%2F1.2", followOf(t, ofRepository).fetch)
			require.Equal(t, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2", followOf(t, ofCommit).fetch)
			fetched := getAs(board, followOf(t, ofCommit).fetch, viewer).Body.String()
			require.Equal(t, "Pushes to release/1.2 The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends.", textOf(partOf(t, fetched, "commits")))
			require.Equal(t, followOf(t, ofCommit).fetch, followOf(t, fetched).fetch)
		})

		t.Run("the selector is a disclosure with no script, outside the parts that an update swaps, so an open selector stays open", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))
			keepBranches(t, opened, release)

			page := getAs(board, "/repositories/octo-org/payments", viewer).Body.String()

			require.Regexp(t, `<section class="commits">\s*<details class="branch-selector" id="branch-selector"><summary>`, page)
			require.Equal(t, 1, strings.Count(page, "<details"))
			for _, part := range parts {
				require.NotContains(t, partOf(t, page, part), "branch-selector", part)
			}
			require.NotContains(t, followOf(t, page).parts, "branch-selector")
		})

		t.Run("a long name wraps inside the selector, so the page does not get wider", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepBranches(t, storeIn(t, dataFolder), release)

			page := getAs(board, "/repositories/octo-org/payments", viewer).Body.String()

			require.Regexp(t, `\.branch-selector summary \{[^}]*overflow-wrap: anywhere;`, page)
			require.Regexp(t, `\.branch-selector a \{[^}]*overflow-wrap: anywhere;`, page)
		})

		t.Run("a repository whose store holds no default branch yet shows no selector, its list keeps the heading Pushes to the default branch, and a branch in its address gets 404", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, body, `id="branch-selector"`)
			requireInOrder(t, partOf(t, body, "commits"), "Pushes to the default branch", "Add a retry to the payment client")
			require.Equal(t, http.StatusNotFound, getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Code)
		})

		t.Run("the page reads nothing from GitHub for the selector, with a public address", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, release)
			viewer := signIn(t, board, "a1b2c3")
			before := len(gitHub.requests())

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer)

			require.Equal(t, "Branch release/1.2", branchSelectorOf(t, page.Body.String()).shown)
			require.Equal(t, []string{
				"GET https://api.github.com/user/installations?per_page=100",
				"GET https://api.github.com/user/installations/51234567/repositories?per_page=100",
			}, gitHub.requests()[before:])
		})

		t.Run("in the local mode, the page shows the selector and reads nothing from GitHub", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepBranches(t, opened, release)
			gitHub := newFakeGitHub()
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{payments}
			config.HTTPClient = gitHub.httpClient()
			board, err := newBoard(t, config)
			require.NoError(t, err)

			page := get(board, atLoopback+"/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch release/1.2", entries: []selectorEntry{
				{name: "main", address: "/repositories/octo-org/payments"},
				{name: "release/1.2", address: "/repositories/octo-org/payments?branch=release%2F1.2", shown: true},
			}}, branchSelectorOf(t, page.Body.String()))
			require.Empty(t, gitHub.requests())
		})

		failures := []struct {
			name   string
			change string
		}{
			{name: "the default branch", change: `ALTER TABLE branches RENAME TO branches_aside`},
			{name: "the branches with runs", change: `ALTER TABLE branches RENAME TO branches_aside; CREATE VIEW branches AS SELECT repository_id, name, default_branch FROM branches_aside`},
		}
		for _, failure := range failures {
			t.Run("a store that cannot read "+failure.name+" shows a message and writes the error to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
				board := boardAfterSetupWith(t, dataFolder, gitHub, log)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
				keepBranches(t, opened, release)
				execute(t, asOperator(t, dataFolder), failure.change)

				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the branches of this repository from its store.")
				require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
				requireLogged(t, log, `level=ERROR msg="the board cannot read the branches of a repository" repository=octo-org/payments`)
			})
		}
	})

	t.Run("backfill of a branch", func(t *testing.T) {
		const paymentsAddress = "https://board.example.com/repositories/octo-org/payments"
		const readsNote = "The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends."
		now := time.Now().UTC().Truncate(time.Second)
		release := pipeline.Branch{Name: "release/1.2", NewestRunAt: now.Add(-time.Hour)}
		hotfix := pipeline.Branch{Name: "hotfix", NewestRunAt: now.Add(-2 * time.Hour)}
		cut := pipeline.Commit{SHA: "9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d", Subject: "Cut release 1.2", Author: "Grace Hopper", CommittedAt: now.Add(-3 * time.Hour), Parents: []string{addRetry.SHA}}
		changelog := pipeline.Commit{SHA: "0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e", Subject: "Note release 1.2 in the changelog", Author: "Grace Hopper", CommittedAt: now.Add(-2 * time.Hour), Parents: []string{cut.SHA}}
		fix := pipeline.Commit{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix the refund of release 1.2", Author: "Mona Lisa", CommittedAt: now.Add(-time.Hour), Parents: []string{changelog.SHA}}
		keepBranches := func(t *testing.T, opened *store.Store, branches ...pipeline.Branch) {
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, branches))
		}
		markBranchBackfilled := func(t *testing.T, opened *store.Store, branch pipeline.Branch, keptSHAs ...string) {
			require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, branch.Name))
			require.NoError(t, opened.MarkBranchBackfilled(context.Background(), payments.ID, branch.Name, time.Now(), keptSHAs))
		}
		keepBackfilledRelease := func(t *testing.T, opened *store.Store) {
			keepBranches(t, opened, release)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, fix, []pipeline.Run{runOf(30600003, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, changelog, nil, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, cut, []pipeline.Run{runOf(30600001, "CI", "push", "completed", "failure")}, nil))
			markBranchBackfilled(t, opened, release, fix.SHA, changelog.SHA, cut.SHA)
		}

		t.Run("the first page of a branch of the selector that is neither backfilled nor waiting, the page of the repository or of a commit, marks the branch to backfill and says that the board reads its last 50 commits from GitHub", func(t *testing.T) {
			for _, path := range []string{"/repositories/octo-org/payments?branch=release%2F1.2", "/repositories/octo-org/payments/commits/" + addRetry.SHA + "?branch=release%2F1.2"} {
				t.Run(path, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					keepBranches(t, opened, release, hotfix)

					page := getAs(board, path, viewer)

					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "Pushes to release/1.2 "+readsNote, textOf(partOf(t, page.Body.String(), "commits")))
					require.Equal(t, []store.HeldBranch{{ToBackfill: true}, {}}, []store.HeldBranch{branchIn(t, opened, payments, release.Name), branchIn(t, opened, payments, hotfix.Name)})
				})
			}
		})

		t.Run("the page of a selected run with a branch of the selector that is neither backfilled nor waiting marks the branch to backfill, and with a backfilled branch it marks the row of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBackfilledRelease(t, opened)
			keepBranches(t, opened, hotfix)

			onHotfix := getAs(board, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"/runs/30433701?branch=hotfix", viewer)
			onRelease := getAs(board, "/repositories/octo-org/payments/commits/"+cut.SHA+"/runs/30600001?branch=release%2F1.2", viewer)

			require.Equal(t, []int{http.StatusOK, http.StatusOK}, []int{onHotfix.Code, onRelease.Code})
			require.Equal(t, "Pushes to hotfix "+readsNote, textOf(partOf(t, onHotfix.Body.String(), "commits")))
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments, hotfix.Name))
			require.Equal(t, []string{"9c0d1e2"}, markedRows(onRelease.Body.String()))
		})

		t.Run("a page of a branch that waits for its backfill marks nothing again, so the branch keeps its place among the branches that wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepBranches(t, opened, release, hotfix)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, release.Name))
				time.Sleep(time.Second)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, hotfix.Name))
				time.Sleep(time.Second)

				page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer)

				require.Equal(t, "Pushes to release/1.2 "+readsNote, textOf(partOf(t, page.Body.String(), "commits")))
				branches, err := opened.BranchesToBackfill(context.Background())
				require.NoError(t, err)
				require.Equal(t, []string{release.Name, hotfix.Name}, []string{branches[0].Branch, branches[1].Branch})
			})
		})

		t.Run("the list of a backfilled branch shows the pushes of its commits newest first by the rule of the pushes over its first-parent chain, each row with the short SHA, the time, the subject, an icon for each run, +N in push and the Live chip, and the page marks nothing to backfill", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepBackfilledRelease(t, opened)
			keepDeployments(t, opened, deployed(1801, "production", cut.SHA, "success"))

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer)

			commits := partOf(t, page.Body.String(), "commits")
			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, textOf(commits),
				"Pushes to release/1.2",
				"8b9c0d1", fix.CommittedAt.Format("2006-01-02 15:04 UTC"), "Fix the refund of release 1.2", "+1 in push",
				"9c0d1e2", cut.CommittedAt.Format("2006-01-02 15:04 UTC"), "Cut release 1.2",
			)
			require.NotContains(t, commits, changelog.Subject)
			require.NotContains(t, commits, readsNote)
			require.Equal(t, []string{"CI: success", "CI: failure"}, iconTexts(commits))
			require.Equal(t, []string{"", "Live: production"}, liveChipsOf(commits))
			require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments, release.Name))
		})

		t.Run("the list of a backfilled branch with more than 50 commits in the store shows the pushes of its 50 newest", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepBranches(t, opened, release)
			firstAt := time.Now().UTC().Truncate(time.Minute).Add(-time.Hour)
			var keptSHAs []string
			for n := 1; n <= 51; n++ {
				commit := pipeline.Commit{SHA: fmt.Sprintf("%07x%033d", n, n), Subject: fmt.Sprintf("Change %02d", n), CommittedAt: firstAt.Add(time.Duration(n) * time.Minute)}
				if n > 1 {
					commit.Parents = []string{keptSHAs[n-2]}
				}
				require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, commit, nil, nil))
				keptSHAs = append(keptSHAs, commit.SHA)
			}
			markBranchBackfilled(t, opened, release, keptSHAs...)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer)

			rows := rowsOf(page.Body.String())
			require.Equal(t, 50, strings.Count(rows, `<span class="sha">`))
			requireInOrder(t, rows, "Change 51", "Change 02")
			require.NotContains(t, rows, "Change 01")
		})

		t.Run("the page of a backfilled branch selects its newest push, each row links to the page of its commit with the branch in the address, and the page of a commit with the branch marks its row and fetches its page with the branch on each update", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepBackfilledRelease(t, storeIn(t, dataFolder))

			ofBranch := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String()
			ofCut := getAs(board, "/repositories/octo-org/payments/commits/"+cut.SHA+"?branch=release%2F1.2", viewer).Body.String()

			require.Equal(t, []string{"8b9c0d1"}, markedRows(ofBranch))
			require.Contains(t, textOf(partOf(t, ofBranch, "commit-header")), "Fix the refund of release 1.2 Mona Lisa")
			require.Equal(t, []string{
				paymentsAddress + "/commits/" + fix.SHA + "?branch=release%2F1.2",
				paymentsAddress + "/commits/" + cut.SHA + "?branch=release%2F1.2",
			}, linkAddresses(partOf(t, ofBranch, "commits")))
			require.Equal(t, "/repositories/octo-org/payments/commits/"+fix.SHA+"?branch=release%2F1.2", followOf(t, ofBranch).fetch)
			require.Equal(t, []string{"9c0d1e2"}, markedRows(ofCut))
			require.Equal(t, "/repositories/octo-org/payments/commits/"+cut.SHA+"?branch=release%2F1.2", followOf(t, ofCut).fetch)
		})

		t.Run("the start point of the graph of a commit of a backfilled branch reads Push, also when an open pull request has it as its head commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: now.Add(-time.Hour), Parents: []string{addRetry.SHA}}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)
			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, release.Name, head.SHA)
			require.NoError(t, err)
			require.True(t, kept)
			markBranchBackfilled(t, opened, release, head.SHA)

			page := getAs(board, "/repositories/octo-org/payments/commits/"+head.SHA+"?branch=release%2F1.2", viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 4a5b6c7 Retry on a timeout "), visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("the list of a backfilled branch of which GitHub held no branch says so", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			tag := pipeline.Branch{Name: "v1.2.0", NewestRunAt: now.Add(-time.Hour)}
			keepBranches(t, opened, tag)
			markBranchBackfilled(t, opened, tag)

			page := getAs(board, "/repositories/octo-org/payments?branch=v1.2.0", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "Pushes to v1.2.0 GitHub held no branch with this name when the board read it.", textOf(partOf(t, page.Body.String(), "commits")))
			require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments, tag.Name))
		})

		t.Run("a backfilled branch whose newest run is older than the 30 days still opens by its address with its list, and the selector leaves it out", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			stale := pipeline.Branch{Name: "release/1.0", NewestRunAt: now.Add(-31 * 24 * time.Hour)}
			keepBranches(t, opened, stale)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, stale.Name, cut, []pipeline.Run{runOf(30600001, "CI", "push", "completed", "failure")}, nil))
			markBranchBackfilled(t, opened, stale, cut.SHA)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.0", viewer)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch release/1.0", entries: []selectorEntry{{name: "main", address: paymentsAddress}}}, branchSelectorOf(t, body))
			requireInOrder(t, textOf(partOf(t, body, "commits")), "Pushes to release/1.0", "9c0d1e2", "Cut release 1.2")
		})

		t.Run("a commit that the branch shares with the default branch shows in the list of each", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, cut, []pipeline.Run{runOf(30600001, "CI", "push", "completed", "failure")}, nil))
			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, release.Name, addRetry.SHA)
			require.NoError(t, err)
			require.True(t, kept)
			markBranchBackfilled(t, opened, release, cut.SHA, addRetry.SHA)

			onRelease := partOf(t, getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String(), "commits")
			onMain := partOf(t, getAs(board, "/repositories/octo-org/payments", viewer).Body.String(), "commits")

			requireInOrder(t, textOf(onRelease), "Cut release 1.2", "Add a retry to the payment client")
			require.Contains(t, textOf(onMain), "Add a retry to the payment client")
			require.NotContains(t, textOf(onMain), "Cut release 1.2")
		})

		t.Run("a store that cannot read the shown branch shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, release)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE branches RENAME TO branches_aside; CREATE VIEW branches AS SELECT repository_id, name, default_branch, newest_run_at FROM branches_aside`)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the branches of this repository from its store.")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the branches of a repository" repository=octo-org/payments error="the server cannot read the branch release/1.2 of the repository 5123456700`)
		})

		t.Run("a store that cannot read the commits of a backfilled branch shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBackfilledRelease(t, opened)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE branch_commits RENAME TO branch_commits_aside`)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository from its store.")
			require.NotContains(t, page.Body.String(), "GitHub held no branch")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments error="the server cannot read the commits of the branch release/1.2 of the repository 5123456700`)
		})

		t.Run("a page of the default branch starts no pass of the backfiller, so a backfill of a branch that stopped does not start again at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				newestOfRelease := strings.TrimSuffix(newestCommitOfBranchRequest(payments, tokenOfOctoOrg, release.Name), " Bearer "+tokenOfOctoOrg)
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answerInstallations("ghu_octocat", paymentsOnly).
					answerInstallationToken(51234567, tokenOfOctoOrg).
					answer(newestCommitOfBranchRequest(payments, tokenOfOctoOrg, release.Name), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
				keepBranches(t, opened, release)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, release.Name))
				run(t, board)
				requireLogged(t, log, `msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2`)
				viewer := signIn(t, board, "a1b2c3")
				reads := requestCount(gitHub, newestOfRelease)

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				require.Equal(t, http.StatusOK, page.Code)
				time.Sleep(time.Minute)
				synctest.Wait()
				require.Equal(t, 1, reads)
				require.Equal(t, reads, requestCount(gitHub, newestOfRelease))
			})
		})

		t.Run("a store that refuses the mark to backfill gives the page an answer 500 with a message, and the log names the repository and the branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, release)
			execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`)

			page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot ask for the commits of this branch in its store.")
			requireLogged(t, log, `level=ERROR msg="the board cannot mark a branch to backfill" repository=octo-org/payments branch=release/1.2 error="the server cannot mark the branch release/1.2 of the repository 5123456700 to backfill`)
		})

		t.Run("the first page of a branch starts its backfill at once, and when the backfill ends the open page gets an update whose fetch shows the pushes with no reload", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answerInstallations("ghu_octocat", paymentsOnly).
					answerInstallationToken(51234567, tokenOfOctoOrg).
					answerNewestCommitOfBranch(payments, tokenOfOctoOrg, release.Name, fix.SHA).
					answerCommits(payments, tokenOfOctoOrg, fix.SHA, fix).
					answerRuns(payments, tokenOfOctoOrg, fix.SHA, ciRunAt(30600003, time.Now().Add(-time.Hour)))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
				keepBranches(t, opened, release)
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				openedAt := time.Now()

				page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String()

				require.Equal(t, "Pushes to release/1.2 "+readsNote, textOf(partOf(t, page, "commits")))
				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=1 runs=1`)
				requireUpdateWithin(t, stream, openedAt, time.Second)
				fetched := getAs(board, followOf(t, page).fetch, viewer).Body.String()
				requireInOrder(t, textOf(partOf(t, fetched, "commits")), "Pushes to release/1.2", "8b9c0d1", "Fix the refund of release 1.2")
				require.Equal(t, []string{"8b9c0d1"}, markedRows(fetched))
			})
		})

		t.Run("in the local mode, the first page of a branch marks it to backfill, and the list of a backfilled branch links each row to the page of its commit with the branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepBackfilledRelease(t, opened)
			keepBranches(t, opened, hotfix)
			gitHub := newFakeGitHub()
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{payments}
			config.HTTPClient = gitHub.httpClient()
			board, err := newBoard(t, config)
			require.NoError(t, err)

			onHotfix := get(board, atLoopback+"/repositories/octo-org/payments?branch=hotfix")
			onRelease := get(board, atLoopback+"/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusOK, onHotfix.Code)
			require.Equal(t, "Pushes to hotfix "+readsNote, textOf(partOf(t, onHotfix.Body.String(), "commits")))
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments, hotfix.Name))
			require.Equal(t, []string{
				"/repositories/octo-org/payments/commits/" + fix.SHA + "?branch=release%2F1.2",
				"/repositories/octo-org/payments/commits/" + cut.SHA + "?branch=release%2F1.2",
			}, linkAddresses(partOf(t, onRelease.Body.String(), "commits")))
		})
	})

	t.Run("selected commit", func(t *testing.T) {
		t.Run("the page of a commit older than the 50 newest commits of the default branch still opens by its address", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			oldest := keepNumberedCommits(t, storeIn(t, dataFolder), payments, 51)[0]

			page := getAs(board, "/repositories/octo-org/payments/commits/"+oldest.SHA, viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, textOf(page.Body.String()), "Change 01")
			require.Empty(t, markedRows(page.Body.String()))
		})

		older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
		retryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retryHead.SHA}

		t.Run("each row of the pushes and of the open pull requests links to the page of its commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Subset(t, linkAddresses(page.Body.String()), []string{
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
				"https://board.example.com/repositories/octo-org/payments/commits/4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
			})
		})

		t.Run("the page of a repository selects its newest push, marks its row and shows its SHA, subject and author in the header", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"3f2a1c9"}, markedRows(page.Body.String()))
			require.Contains(t, textOf(page.Body.String()), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b Add a retry to the payment client Ada Lovelace")
		})

		t.Run("the page of a commit selects that commit, also the head commit of an open pull request, and marks its row", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+retryHead.SHA, viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"4a5b6c7"}, markedRows(page.Body.String()))
			require.Contains(t, textOf(page.Body.String()), "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b Retry on a timeout Mona Lisa")
			require.NotContains(t, textOf(page.Body.String()), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})

		t.Run("a repository with no commit of the default branch selects no commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "PR #58")
			require.Empty(t, markedRows(page.Body.String()))
			require.NotContains(t, textOf(page.Body.String()), retryHead.SHA)
			require.NotContains(t, page.Body.String(), "GitHub has no workflow run for this commit")
		})

		t.Run("the page of a commit that the store keeps only for a deployment opens with its runs, also a run created before the days to keep runs, and its graph with the start point Push, and selects no row", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			release := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Release 1.2", Author: "Grace Hopper", CommittedAt: time.Now().Add(-200 * 24 * time.Hour)}
			released := runOf(30433650, "Deploy", "push", "completed", "success")
			released.CreatedAt, released.StartedAt, released.EndedAt = release.CommittedAt, release.CommittedAt.Add(5*time.Second), release.CommittedAt.Add(4*time.Minute)
			released.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "completed", Conclusion: "success", StartedAt: released.StartedAt, EndedAt: released.EndedAt}}
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{{ID: 1806, Environment: "production", SHA: release.SHA, Ref: "release/1.2", CreatedAt: released.EndedAt, Status: "success", StatusID: 52005806, StatusAt: released.EndedAt}}))
			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, 1806, release, []pipeline.Run{released}, nil)
			require.NoError(t, err)
			require.True(t, kept)

			page := getAs(board, "/repositories/octo-org/payments/commits/"+release.SHA, viewer)

			require.Equal(t, http.StatusOK, page.Code)
			text := textOf(page.Body.String())
			require.Contains(t, text, release.SHA+" Release 1.2 Grace Hopper")
			require.Contains(t, text, "1 run 1 job")
			require.Empty(t, markedRows(page.Body.String()))
			require.Equal(t, "Push 9e8d7c6 Release 1.2 ✓ Deploy 3m 55s ✓ production 3m 55s", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("the header shows the overall state, the number of runs and of jobs, and the time from the first queued run to the last end of a run or a job", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = addRetry.CommittedAt, addRetry.CommittedAt.Add(5*time.Second), addRetry.CommittedAt.Add(6*time.Minute+30*time.Second)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: addRetry.CommittedAt.Add(3 * time.Minute)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: addRetry.CommittedAt.Add(6*time.Minute + 20*time.Second)},
			}
			lint := runOf(30433702, "Lint", "push", "completed", "skipped")
			lint.CreatedAt, lint.StartedAt, lint.EndedAt = addRetry.CommittedAt.Add(10*time.Second), addRetry.CommittedAt.Add(15*time.Second), addRetry.CommittedAt.Add(2*time.Minute)
			lint.Jobs = []pipeline.Job{{ID: 86201103, Name: "lint", Status: "completed", Conclusion: "skipped", StartedAt: lint.StartedAt, EndedAt: lint.EndedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, lint}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			text := textOf(page.Body.String())
			require.Contains(t, text, "✓ success")
			require.Contains(t, text, "First queued run to last job: 6m 30s")
			require.Contains(t, text, "2 runs")
			require.Contains(t, text, "3 jobs")
		})

		t.Run("the header shows a queued, cancelled or skipped pipeline with the icon and the word of its overall state", func(t *testing.T) {
			states := map[string]pipeline.Run{
				"○ queued":    runOf(30433701, "CI", "push", "queued", ""),
				"⊘ cancelled": runOf(30433701, "CI", "push", "completed", "cancelled"),
				"– skipped":   runOf(30433701, "CI", "push", "completed", "skipped"),
			}
			for shown, run := range states {
				t.Run(shown, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{run}, nil))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					require.Contains(t, textOf(page.Body.String()), shown+" ")
				})
			}
		})

		t.Run("while a run of the pipeline has not completed, the header shows how long the pipeline has run for", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.CreatedAt, deploy.StartedAt = time.Now().Add(-5*time.Minute), time.Now().Add(-4*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "in_progress", StartedAt: deploy.StartedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			text := textOf(page.Body.String())
			require.Contains(t, text, "● in progress")
			require.Regexp(t, `Running for 5m 0\ds`, text)
			require.Contains(t, text, "1 run 1 job")
		})

		t.Run("the header shows Live after and each environment that a deploy job of the pipeline deployed to with success, with its matrix values after · and its time from the first queued run, in the order of that time, as text and not as chips", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			started := addRetry.CommittedAt
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(5*time.Second), started.Add(3*time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: ci.EndedAt}}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started.Add(4*time.Minute), started.Add(4*time.Minute), started.Add(12*time.Minute+9*time.Second)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201102, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: started.Add(8*time.Minute + 14*time.Second)},
				{ID: 86201103, Name: "workers (invoices)", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: started.Add(10 * time.Minute)},
				{ID: 86201104, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n" +
					"  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy staging\n" +
					"  workers:\n    strategy:\n      matrix:\n        service: [invoices]\n    environment: workers\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy workers\n" +
					"  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n    with:\n      environment: production\n"},
			}))
			ofReusableJob := deployed(1805, "production", addRetry.SHA, "inactive")
			ofReusableJob.JobID = 86201104
			keepDeployments(t, opened, ofReusableJob)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := partOf(t, page.Body.String(), "commit-header")
			require.Contains(t, textOf(header), "Live after staging 8m 14s workers · invoices 10m 00s production 12m 09s")
			require.NotContains(t, header, `class="chip`)
		})

		t.Run("a deploy job that failed, was cancelled, was skipped or has not ended gives no entry, also when its deployment has the status success", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			started := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Minute)
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.CreatedAt, deploy.StartedAt = started, started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "deploy to production", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201102, Name: "deploy to canary", Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201103, Name: "deploy to preview", Status: "completed", Conclusion: "skipped", StartedAt: started, EndedAt: started},
				{ID: 86201104, Name: "deploy to staging", Status: "in_progress", StartedAt: started},
				{ID: 86201105, Name: "deploy to development", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2*time.Minute + 30*time.Second)},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))
			var deployments []pipeline.Deployment
			for i, environment := range []string{"production", "canary", "preview", "staging", "development"} {
				deployment := deployed(int64(1801+i), environment, addRetry.SHA, "success")
				deployment.JobID = int64(86201101 + i)
				deployments = append(deployments, deployment)
			}
			keepDeployments(t, opened, deployments...)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after development 2m 30s")
			for _, environment := range []string{"production", "canary", "preview", "staging"} {
				require.NotContains(t, header, environment)
			}
		})

		t.Run("a commit whose deploy jobs reached no environment shows no line Live after", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", addRetry.CommittedAt, addRetry.CommittedAt, addRetry.CommittedAt.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "completed", Conclusion: "failure", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "✗ failure")
			require.NotContains(t, header, "Live after")
		})

		t.Run("a deploy job of a run under another run gives an entry, and a deploy job of another run on the SHA gives none", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			started := addRetry.CommittedAt
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(2*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = "Deploy after run 30433701", started.Add(3*time.Minute), started.Add(3*time.Minute), started.Add(5*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201102, Name: "production", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt}}
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "success")
			nightly.CreatedAt, nightly.StartedAt, nightly.EndedAt = started.Add(time.Minute), started.Add(time.Minute), started.Add(4*time.Minute)
			nightly.Jobs = []pipeline.Job{{ID: 86201103, Name: "reports", Status: "completed", Conclusion: "success", StartedAt: nightly.StartedAt, EndedAt: nightly.EndedAt}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{nightly, deploy, ci}, nil))
			ofDeploy, ofNightly := deployed(1801, "production", addRetry.SHA, "success"), deployed(1802, "reports", addRetry.SHA, "success")
			ofDeploy.JobID, ofNightly.JobID = 86201102, 86201103
			keepDeployments(t, opened, ofDeploy, ofNightly)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after production 5m 00s")
			require.NotContains(t, header, "reports")
		})

		t.Run("a job whose stored workflow file names no environment and whose deployment the store does not hold gives no entry", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", addRetry.CommittedAt, addRetry.CommittedAt, addRetry.CommittedAt.Add(3*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: addRetry.CommittedAt.Add(2 * time.Minute)},
				{ID: 86201102, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					"  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n" +
					"  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n    with:\n      environment: production\n"},
			}))
			ofJobOfAnotherCommit := deployed(1801, "production", "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", "success")
			ofJobOfAnotherCommit.JobID = 86209999
			keepDeployments(t, opened, ofJobOfAnotherCommit)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after staging 2m 00s")
			require.NotContains(t, header, "production")
		})

		t.Run("each environment from a workflow file or a deployment shows in the header as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", addRetry.CommittedAt, addRetry.CommittedAt, addRetry.CommittedAt.Add(3*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: addRetry.CommittedAt.Add(2 * time.Minute)},
				{ID: 86201102, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					"  staging:\n    environment: \"<u>staging</u>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n" +
					"  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n"},
			}))
			ofReusableJob := deployed(1801, "<b>production</b>", addRetry.SHA, "success")
			ofReusableJob.JobID = 86201102
			keepDeployments(t, opened, ofReusableJob)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			header := partOf(t, page.Body.String(), "commit-header")
			require.Contains(t, textOf(header), "Live after <u>staging</u> 2m 00s <b>production</b> 3m 00s")
			require.NotContains(t, header, "<u>")
			require.NotContains(t, header, "<b>production")
		})

		t.Run("the header names the open pull request whose head commit the commit is, with a link to it, and no other pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
			ledgerHead := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Add the refunds to the ledger", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(2 * time.Hour)}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pipeline.PullRequest{Number: 60, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/60", HeadSHA: ledgerHead.SHA}, ledgerHead, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+retryHead.SHA, viewer)

			require.Contains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/58")
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/60")
			requireInOrder(t, textOf(page.Body.String()), "Mona Lisa", "PR #58 Retry the refund client on a timeout")
		})

		t.Run("the header names the merged pull request whose merge commit the commit is, with a link to it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: addRetry.SHA}}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/54")
			requireInOrder(t, textOf(page.Body.String()), "Ada Lovelace", "PR #54 Add the first retry")
		})

		t.Run("a commit that is neither the head commit of an open pull request nor the merge commit of a merged one names no pull request, also when it is the head commit of a merged one", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: addRetry.SHA, MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"}}))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetry.SHA, viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/54")
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/58")
		})

		t.Run("a commit with no run shows that GitHub has no workflow run for it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+older.SHA, viewer)

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, textOf(page.Body.String()), "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c Start the payment client Grace Hopper", "GitHub has no workflow run for this commit")
			require.Empty(t, markedRows(page.Body.String()))
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			viewer := signIn(t, board, "a1b2c3")
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/ledger/commits/"+refunds.SHA, viewer)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "Grace Hopper")
		})

		t.Run("a SHA that is not a commit of the repository in the path gets 404 and no data of the commit, also when the store holds it for another repository that the viewer can read", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/api", "octo-org/payments"}})
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			api := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "api"}
			paymentsOfList := github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, api, paymentsOfList)
			ofAPI := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), api.ID, ofAPI, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfList.ID, addRetry, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			viewer := signIn(t, board, "a1b2c3")

			ofAnother := getAs(board, "/repositories/octo-org/payments/commits/"+ofAPI.SHA, viewer)
			unknown := getAs(board, "/repositories/octo-org/payments/commits/0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c", viewer)

			require.Equal(t, http.StatusNotFound, ofAnother.Code)
			require.Contains(t, ofAnother.Body.String(), "The board holds no commit with this SHA in this repository")
			require.NotContains(t, ofAnother.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, ofAnother.Body.String(), "Grace Hopper")
			require.Equal(t, http.StatusNotFound, unknown.Code)
			require.Equal(t, ofAnother.Body.String(), unknown.Body.String())
		})

		t.Run("a GET of the page of a commit with no sign-in goes to /signin, which keeps the path of the page", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			page := get(board, "/repositories/octo-org/payments/commits/"+addRetry.SHA)

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments%2Fcommits%2F3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", page.Header().Get("Location"))
		})

		t.Run("a browser with no sign-in comes back to the page of the commit after GitHub signs it in, and the page asks the browser to keep no copy of it", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			browser := newBrowser(t)

			toSignIn, err := url.Parse(browser.get(board, "/repositories/octo-org/payments/commits/"+older.SHA).Header().Get("Location"))
			require.NoError(t, err)
			state := authorizeState(t, browser.get(board, toSignIn.RequestURI()))
			signedIn := browser.get(board, "/signin/done?"+url.Values{"code": {"a1b2c3"}, "state": {state}}.Encode())
			page := browser.get(board, path(t, signedIn.Header().Get("Location")))

			require.Equal(t, "https://board.example.com/repositories/octo-org/payments/commits/1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", signedIn.Header().Get("Location"))
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "no-store", page.Header().Get("Cache-Control"))
			require.Contains(t, textOf(page.Body.String()), "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c Start the payment client")
		})

		t.Run("each subject, author and title in the header shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			markup := retryHead
			markup.Subject = "Show <script>alert(1)</script> as text"
			markup.Author = "<b>Mona</b>"
			titled := refundRetry
			titled.Title = "<i>Retry</i> the refund client"
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, titled, markup, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+retryHead.SHA, viewer)

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.Contains(t, page.Body.String(), "&lt;b&gt;Mona&lt;/b&gt;")
			require.Contains(t, page.Body.String(), "&lt;i&gt;Retry&lt;/i&gt; the refund client")
			require.NotContains(t, page.Body.String(), "<script>")
			require.NotContains(t, page.Body.String(), "<b>Mona</b>")
			require.NotContains(t, page.Body.String(), "<i>Retry</i>")
		})

		failures := []struct {
			name   string
			change string
		}{
			{name: "the selected commit", change: `UPDATE commits SET committed_at = 'yesterday' WHERE on_default_branch = 0`},
			{name: "the runs of the selected commit", change: `ALTER TABLE jobs RENAME TO jobs_aside`},
			{name: "the workflow files of the selected commit", change: `ALTER TABLE runs RENAME COLUMN workflow_blob_sha TO workflow_blob_sha_aside`},
		}
		for _, failure := range failures {
			t.Run("a store that cannot read "+failure.name+" shows a message and writes the error to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
				board := boardAfterSetupWith(t, dataFolder, gitHub, log)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
				execute(t, asOperator(t, dataFolder), failure.change)

				page := getAs(board, "/repositories/octo-org/payments/commits/"+retryHead.SHA, signIn(t, board, "a1b2c3"))

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read this commit from its store")
				require.NotContains(t, page.Body.String(), "Retry on a timeout")
				requireLogged(t, log, `level=ERROR msg="the board cannot read the selected commit of a repository" repository=octo-org/payments sha=4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b`)
			})
		}
	})

	t.Run("graph", func(t *testing.T) {
		retry := pipeline.Commit{SHA: addRetry.SHA, Subject: "Retry payments", Author: "Ada Lovelace", CommittedAt: addRetry.CommittedAt}
		started := retry.CommittedAt

		t.Run("the start point of a commit of the default branch reads Push, with the short SHA and the subject", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the start point of the merge commit of a merged pull request reads Push", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: retry.SHA}}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, textOf(page.Body.String()), "PR #54 Add the first retry")
			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the start point of the merge commit of a merged pull request reads Push, also when the commit is older than the 50 newest commits of the default branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			merge := keepNumberedCommits(t, opened, payments, 51)[0]
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: merge.SHA}}))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+merge.SHA, viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push "+merge.ShortSHA()+" Change 01 "))
		})

		t.Run("the start point of a commit of the default branch that an open pull request has as its head commit reads Push, also when the commit is older than the 50 newest commits of the default branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			oldest := keepNumberedCommits(t, opened, payments, 51)[0]
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, oldest, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Release the first change", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: oldest.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, oldest, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+oldest.SHA, viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push "+oldest.ShortSHA()+" Change 01 "))
		})

		t.Run("the start point of a commit of the default branch reads Push, also when an open pull request has it as its head commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retry.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, retry, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+retry.SHA, viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the page draws each box inside the graph, each box of a job inside the box of its run, no two boxes over each other, and a line from the side of the start point to the side of the box of each run", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"}, {ID: 86201102, Name: "test", Status: "completed", Conclusion: "success"}}
			deploy := runOf(30433702, "Deploy", "push", "completed", "success")
			deploy.CreatedAt = started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201103, Name: "production", Status: "completed", Conclusion: "success"}}
			codeQL := runOf(30433703, "CodeQL", "push", "completed", "success")
			codeQL.CreatedAt = started.Add(2 * time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy, codeQL}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			drawn := drawingOf(t, graphOf(page.Body.String()))
			require.Len(t, drawn.runs, 3)
			require.Equal(t, []int{2, 1, 0}, []int{len(drawn.runs[0].jobs), len(drawn.runs[1].jobs), len(drawn.runs[2].jobs)})
			size := drawnBox{x: 0, y: 0, width: drawn.width, height: drawn.height}
			require.Len(t, drawn.starts, 1)
			boxes := []drawnBox{drawn.starts[0]}
			for _, run := range drawn.runs {
				boxes = append(boxes, run.box)
				for _, job := range run.jobs {
					require.True(t, job.width > 0 && job.height > 0, "%+v has no size", job)
					require.True(t, job.inside(run.box), "%+v is not inside the box of its run %+v", job, run.box)
				}
			}
			for i, box := range boxes {
				require.True(t, box.width > 0 && box.height > 0, "%+v has no size", box)
				require.True(t, box.inside(size), "%+v is not inside the graph %+v", box, size)
				for _, other := range boxes[i+1:] {
					require.True(t, box.apart(other), "%+v stands over %+v", box, other)
				}
			}
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 0 to run 1, solid", "start 0 to run 2, solid"}, drawn.lineEnds())
		})

		t.Run("the page links each workflow_run run under its upstream run from the stored workflow file of its run, in the next column, with a dashed line from the upstream run and a solid line from the start point", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments ✓ CI 6m 00s ✓ Deploy 0s", visibleTextOf(graph))
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, dashed"}, drawn.lineEnds())
			require.Greater(t, drawn.runs[1].box.x, drawn.runs[0].box.x+drawn.runs[0].box.width)
			require.Regexp(t, `\.graph \.dashed \{[^}]*stroke-dasharray`, page.Body.String())
		})

		t.Run("the page links a workflow_run run under the run that its run name names, in the next column level with that run, with a solid line from it, where the derived rule picks the run that ended last", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(5*time.Minute)
			lint := runOf(30433703, "Lint", "push", "completed", "success")
			lint.WorkflowPath, lint.CreatedAt, lint.StartedAt, lint.EndedAt = ".github/workflows/lint.yml", started.Add(time.Second), started.Add(time.Second), started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, lint, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI, Lint]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments ✓ CI 5m 00s ✓ Lint 5m 59s ✓ Deploy 0s", visibleTextOf(graph))
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 0 to run 1, solid", "run 0 to run 2, solid"}, drawn.lineEnds())
			require.Greater(t, drawn.runs[2].box.x, drawn.runs[0].box.x+drawn.runs[0].box.width)
			require.Equal(t, drawn.runs[0].box.y, drawn.runs[2].box.y)
		})

		t.Run("the page links a workflow_run run whose workflow file the store does not hold under the run that its run name names, with a solid line from it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Equal(t, "Push 3f2a1c9 Retry payments ✓ CI 6m 00s ✓ Deploy 0s", visibleTextOf(graph))
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, solid"}, drawingOf(t, graph).lineEnds())
		})

		t.Run("a workflow_run run with no upstream run on the commit starts from the start point of the commit, with the label upstream run not found", func(t *testing.T) {
			files := map[string]github.WorkflowFiles{
				"a stored file whose upstream workflow has no run on the commit": {".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on:\n  workflow_run:\n    workflows: [Build]\n    types: [completed]\njobs: {}\n"}},
				"no stored file":                 {},
				"a stored file that is not YAML": {".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [workflow_run\njobs: {"}},
			}
			for name, stored := range files {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, stored))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					require.Equal(t, http.StatusOK, page.Code)
					graph := graphOf(page.Body.String())
					require.Equal(t, "Push 3f2a1c9 Retry payments ✓ CI 6m 00s ✓ Deploy 0s upstream run not found", visibleTextOf(graph))
					require.Contains(t, titlesOf(graph), "Deploy: success, upstream run not found")
					require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 0 to run 1, solid"}, drawingOf(t, graph).lineEnds())
				})
			}
		})

		t.Run("the start point of a manual run says that a person started the run, with the login of that person, below the start point of the commit, with a solid line to the run", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments Manual run by hubot 3f2a1c9 Retry payments ✓ CI 0s ✓ Release 0s", visibleTextOf(graph))
			require.Contains(t, titlesOf(graph), "Manual run by hubot: 3f2a1c9 Retry payments")
			require.Len(t, drawn.starts, 2)
			require.Greater(t, drawn.starts[1].y, drawn.starts[0].y+drawn.starts[0].height)
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 1 to run 1, solid"}, drawn.lineEnds())
		})

		t.Run("a manual run on the head commit of an open pull request gets the start point Manual run, and the start point of the commit reads Pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			ci := runOf(30433701, "CI", "pull_request", "completed", "success")
			ci.CreatedAt = started
			smoke := runOf(30433705, "Smoke test", "workflow_dispatch", "completed", "success")
			smoke.Actor, smoke.CreatedAt = "hubot", started.Add(time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{smoke, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+head.SHA, viewer)

			require.Equal(t, "Pull request #58 Retry refunds 4a5b6c7 Retry on a timeout Manual run by hubot 4a5b6c7 Retry on a timeout ✓ CI 0s ✓ Smoke test 0s", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("a login too long for the start point of a manual run is cut to fit, and the whole login shows in the title of the start point", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor = "a-very-long-login-of-the-release-team"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "Manual run by a-very-long-login-… 3f2a1c9")
			require.Contains(t, titlesOf(graph), "Manual run by a-very-long-login-of-the-release-team: 3f2a1c9 Retry payments")
		})

		t.Run("under the graph, the timeline and the details, the list of other runs on the SHA shows each other run and each run downstream of one, with its status icon, its workflow name, its event and a link to the run on GitHub", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "failure")
			nightly.WorkflowPath, nightly.CreatedAt, nightly.EndedAt = ".github/workflows/nightly.yml", started.Add(time.Hour), started.Add(time.Hour+time.Minute)
			report := runOf(30433704, "Nightly report", "workflow_run", "in_progress", "")
			report.WorkflowPath, report.CreatedAt = ".github/workflows/report.yml", started.Add(time.Hour+2*time.Minute)
			triage := runOf(30433706, "Triage", "issue_comment", "completed", "success")
			triage.CreatedAt = started.Add(2 * time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{triage, report, nightly, ci}, github.WorkflowFiles{
				".github/workflows/report.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "on:\n  workflow_run:\n    workflows: [Nightly]\n    types: [completed]\njobs: {}\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			others := otherRunsOf(body)
			details := partOf(t, body, "details")
			require.NotEmpty(t, timelineRowsOf(t, body))
			requireInOrder(t, body, `id="timeline"`, `id="details"`, `id="other-runs"`)
			require.True(t, strings.HasPrefix(textOf(body[strings.Index(body, details)+len(details):]), "Other runs on this SHA"))
			require.Equal(t, []string{"Nightly: failure", "Nightly report: in progress", "Triage: success"}, iconTexts(others))
			require.Contains(t, textOf(others), "✗ Nightly schedule")
			require.Contains(t, textOf(others), "● Nightly report workflow_run")
			require.Contains(t, textOf(others), "✓ Triage issue_comment")
			require.Equal(t, []string{
				"https://github.com/octo-org/payments/actions/runs/30433703",
				"https://github.com/octo-org/payments/actions/runs/30433704",
				"https://github.com/octo-org/payments/actions/runs/30433706",
			}, linkAddresses(others))
			require.NotContains(t, graphOf(page.Body.String()), "Nightly")
		})

		t.Run("a commit with no other run on the SHA shows no list of other runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.NotEmpty(t, graphOf(page.Body.String()))
			require.NotContains(t, page.Body.String(), "Other runs on this SHA")
		})

		t.Run("a commit with only other runs on the SHA draws no graph and lists the other runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433703, "Nightly", "schedule", "completed", "failure")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Empty(t, graphOf(page.Body.String()))
			require.Equal(t, []string{"Nightly: failure"}, iconTexts(otherRunsOf(page.Body.String())))
		})

		t.Run("the start point of the head commit of an open pull request reads Pull request with its number and title, with the short SHA and the subject", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433700, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+head.SHA, viewer)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Pull request #58 Retry refunds 4a5b6c7 Retry on a timeout "))
		})

		t.Run("each box of a run shows its status icon, the name of its workflow and its run time, or its status before it starts, and each box of a job its status icon, its name and its run time, in the order of the run", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "failure")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(5*time.Second), started.Add(6*time.Minute+35*time.Second)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(2*time.Minute + 10*time.Second)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started.Add(2*time.Minute + 30*time.Second), EndedAt: started.Add(6*time.Minute + 30*time.Second)},
				{ID: 86201103, Name: "docs", Status: "completed", Conclusion: "skipped", StartedAt: started.Add(6 * time.Minute), EndedAt: started.Add(6 * time.Minute)},
			}
			deploy := runOf(30433702, "Deploy", "push", "waiting", "")
			deploy.CreatedAt = started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201104, Name: "production", Status: "waiting"}}
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "success")
			nightly.CreatedAt = started.Add(time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, nightly, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, "Push 3f2a1c9 Retry payments ✗ CI 6m 30s ✓ build 2m 05s ✗ test 4m 00s – docs skipped ○ Deploy waiting ○ production waiting", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("each box of a run links to its details and its link ↗ to the address of its run on GitHub, each box of one job links to its details, and the other runs on the SHA get no box", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"}, {ID: 86201102, Name: "test", Status: "completed", Conclusion: "success"}}
			deploy := runOf(30433702, "Deploy", "push", "completed", "success")
			deploy.CreatedAt = started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201103, Name: "production", Status: "completed", Conclusion: "success"}}
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "success")
			nightly.CreatedAt = started.Add(time.Hour)
			nightly.Jobs = []pipeline.Job{{ID: 86201104, Name: "report", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{nightly, deploy, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/runs/30433701",
				"https://github.com/octo-org/payments/actions/runs/30433701",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201101",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201102",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/runs/30433702",
				"https://github.com/octo-org/payments/actions/runs/30433702",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201103",
			}, linkAddresses(graphOf(page.Body.String())))
			require.NotContains(t, graphOf(page.Body.String()), "Nightly")
		})

		t.Run("the graph gives its size as its view box, so that the browser can shrink a graph wider than the page to its width and keeps a narrower one at its size", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			size := regexp.MustCompile(`<svg class="graph" viewBox="0 0 (\d+) (\d+)" width="(\d+)" height="(\d+)"`).FindStringSubmatch(page.Body.String())
			require.Len(t, size, 5)
			require.Equal(t, []string{size[1], size[2]}, []string{size[3], size[4]})
			require.Regexp(t, `\.graph \{[^}]*max-width: 100%;[^}]*height: auto;`, page.Body.String())
		})

		t.Run("a name too long for its box is cut to fit, and the whole name shows as the title of the box", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy the payment service to production", "push", "completed", "success")
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "Migrate the database of the ledger", Status: "completed", Conclusion: "success"}}
			long := retry
			long.Subject = "Add a retry to the payment client and log each retry"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, long, []pipeline.Run{deploy}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Equal(t, "Push 3f2a1c9 Add a retry to the pa… ✓ Deploy the payment s… 0s ✓ Migrate the database… 0s", visibleTextOf(graph))
			require.Subset(t, titlesOf(graph), []string{
				"Push: 3f2a1c9 Add a retry to the payment client and log each retry",
				"Deploy the payment service to production: success",
				"Migrate the database of the ledger: success",
			})
		})

		t.Run("a title of a pull request too long for the start point is cut to fit, and the whole title shows as the title of the start point", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments/commits/"+head.SHA, viewer)

			graph := graphOf(page.Body.String())
			require.True(t, strings.HasPrefix(visibleTextOf(graph), "Pull request #58 Retry the refund clie… 4a5b6c7 Retry on a timeout "))
			require.Contains(t, titlesOf(graph), "Pull request #58 Retry the refund client on a timeout: 4a5b6c7 Retry on a timeout")
		})

		t.Run("a name that just fits its box shows whole", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "Deploy the production", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, visibleTextOf(graphOf(page.Body.String())), "✓ Deploy the production 0s")
		})

		t.Run("a commit with no run draws no graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "GitHub has no workflow run for this commit")
			require.Empty(t, graphOf(page.Body.String()))
		})

		t.Run("each text from GitHub in the graph shows as text, never as markup, and a run address that is not a web address gives no link to it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.URL = "javascript:alert(1)"
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>build</i>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, graph, "&lt;b&gt;CI&lt;/b&gt;")
			require.Contains(t, graph, "&lt;i&gt;build&lt;/i&gt;")
			require.NotContains(t, graph, "<b>CI</b>")
			require.NotContains(t, graph, "<i>build</i>")
			require.NotContains(t, graph, "javascript:")
		})

		t.Run("the page gives each job its YAML job from the stored workflow file of its run, and draws each box of jobs in the column of its needs, with a solid line for each need", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "lint", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success"},
				{ID: 86201104, Name: "Package the app", Status: "completed", Conclusion: "success"},
			}
			ciFile := `name: CI
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  test:
    needs: build
    runs-on: ubuntu-latest
    steps:
      - run: make test
  lint:
    runs-on: ubuntu-latest
    steps:
      - run: make lint
  package:
    name: Package the app
    needs: [test, lint]
    runs-on: ubuntu-latest
    steps:
      - run: make package
`
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			drawn := drawingOf(t, graphOf(page.Body.String()))
			require.Equal(t, []int{0, 0, 1, 2}, drawn.runs[0].jobColumns())
			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid",
				"run 0 job 0 to run 0 job 2, solid",
				"run 0 job 2 to run 0 job 3, solid",
				"run 0 job 1 to run 0 job 3, solid",
			}, drawn.lineEnds())
		})

		t.Run("a box with more than one job shows the name of its YAML job, the number of its jobs and a status icon for each, and each icon links to its job on GitHub with the name and the matrix values of the job as its text", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "in_progress", "")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt = ".github/workflows/ci.yml", started, started
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201102, Name: "Test 1.26", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "Test 1.27", Status: "completed", Conclusion: "failure"},
				{ID: 86201105, Name: "analyze (go)", Status: "completed", Conclusion: "success"},
				{ID: 86201106, Name: "analyze (javascript)", Status: "in_progress"},
			}
			ciFile := `name: CI
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  test:
    name: Test ${{ matrix.go }}
    needs: build
    strategy:
      matrix:
        go: ["1.26", "1.27"]
    runs-on: ubuntu-latest
    steps:
      - run: go test ./...
  analyze:
    strategy:
      matrix:
        language: [go, javascript]
    runs-on: ubuntu-latest
    steps:
      - run: codeql analyze
`
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "✓ build 1m 00s Test 2 jobs ✓ ✗ analyze 2 jobs ✓ ●")
			require.Subset(t, titlesOf(graph), []string{
				"Test: 2 jobs",
				"Test 1.26 · 1.26: success",
				"Test 1.27 · 1.27: failure",
				"analyze: 2 jobs",
				"analyze (go) · go: success",
				"analyze (javascript) · javascript: in progress",
			})
			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/runs/30433701",
				"https://github.com/octo-org/payments/actions/runs/30433701",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201101",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201102",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201102",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201103",
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/jobs/86201105",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201105",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201106",
			}, linkAddresses(graph))
			drawn := drawingOf(t, graph)
			require.Len(t, drawn.runs[0].jobs, 3)
			require.Equal(t, []int{0, 1, 0}, drawn.runs[0].jobColumns())
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 job 0 to run 0 job 1, solid"}, drawn.lineEnds())
			var iconCounts []int
			for j, job := range drawn.runs[0].jobs {
				icons := drawn.runs[0].icons[j]
				iconCounts = append(iconCounts, len(icons))
				for i, icon := range icons {
					require.True(t, icon.width > 0 && icon.height > 0, "%+v has no size", icon)
					require.True(t, icon.inside(job), "%+v is not inside the box of its jobs %+v", icon, job)
					for _, other := range icons[i+1:] {
						require.True(t, icon.apart(other), "%+v stands over %+v", icon, other)
					}
				}
			}
			require.Equal(t, []int{0, 2, 2}, iconCounts)
		})

		t.Run("a box of one job shows the name that GitHub gives the job, also when the name of its YAML job differs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "Lint vet", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "release / Publish", Status: "completed", Conclusion: "success"},
			}
			ciFile := `name: CI
on: push
jobs:
  lint:
    name: Lint ${{ matrix.linter }}
    strategy:
      matrix:
        linter: [vet]
    runs-on: ubuntu-latest
    steps:
      - run: make lint
  release:
    uses: octo-org/workflows/.github/workflows/release.yml@v1
`
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "✓ Lint vet 0s ✓ release / Publish 0s")
			require.Subset(t, titlesOf(graph), []string{"Lint vet: success", "release / Publish: success"})
		})

		t.Run("a name of a YAML job too long for its box is cut to fit, and the whole name shows as the title of the box", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "Deploy api to production", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "Deploy web to production", Status: "completed", Conclusion: "success"},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  production:\n    name: Deploy ${{ matrix.service }} to production\n    strategy:\n      matrix:\n        service: [api, web]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "Deploy to prod… 2 jobs ✓ ✓")
			require.Contains(t, titlesOf(graph), "Deploy to production: 2 jobs")
		})

		t.Run("a run whose workflow file the store does not hold, or whose file is not YAML, shows each of its jobs in a box of its own in the first column", func(t *testing.T) {
			files := map[string]github.WorkflowFiles{
				"no stored file":                 {},
				"a stored file that is not YAML": {".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\njobs: {"}},
			}
			for name, stored := range files {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
						{ID: 86201102, Name: "Test 1.26", Status: "completed", Conclusion: "success"},
						{ID: 86201103, Name: "Test 1.27", Status: "completed", Conclusion: "success"},
					}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, stored))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					graph := graphOf(page.Body.String())
					drawn := drawingOf(t, graph)
					require.Contains(t, visibleTextOf(graph), "✓ build 0s ✓ Test 1.26 0s ✓ Test 1.27 0s")
					require.Equal(t, []int{0, 0, 0}, drawn.runs[0].jobColumns())
					require.Equal(t, []string{"start 0 to run 0, solid"}, drawn.lineEnds())
				})
			}
		})

		t.Run("a downstream run gets the YAML jobs of its own workflow file, so the jobs of its matrix share one box and its boxes stand in the columns of their needs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "Deploy api", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "Deploy web", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "Smoke test", Status: "completed", Conclusion: "success"},
			}
			deployFile := `name: Deploy
on:
  workflow_run:
    workflows: [CI]
    types: [completed]
jobs:
  deploy:
    name: Deploy ${{ matrix.service }}
    strategy:
      matrix:
        service: [api, web]
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  smoke:
    name: Smoke test
    needs: deploy
    runs-on: ubuntu-latest
    steps:
      - run: ./smoke
`
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: deployFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Contains(t, visibleTextOf(graph), "✓ Deploy 0s Deploy 2 jobs ✓ ✓ ✓ Smoke test 0s")
			require.Equal(t, []int{0, 1}, drawn.runs[1].jobColumns())
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, dashed", "run 1 job 0 to run 1 job 1, solid"}, drawn.lineEnds())
		})

		t.Run("each text from a workflow file and from GitHub in a box of many jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{
				{ID: 86201102, Name: "<b>Test</b> <i>1.26</i>", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "<b>Test</b> <i>1.27</i>", Status: "completed", Conclusion: "success"},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  test:\n    name: <b>Test</b> ${{ matrix.go }}\n    strategy:\n      matrix:\n        go: [\"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "<b>Test</b> 2 jobs ✓ ✓")
			require.Contains(t, titlesOf(graph), "<b>Test</b> <i>1.26</i> · <i>1.26</i>: success")
			require.NotContains(t, graph, "<b>")
			require.NotContains(t, graph, "<i>")
		})

		t.Run("controls above the graph set the zoom to fit or to 50 %, 75 %, 100 %, 150 % or 200 % of its natural size, and the graph opens fitted", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			var shown []string
			for _, control := range radioControlsOf(body, "zoom") {
				text := control.label
				if control.on {
					text += " (on)"
				}
				shown = append(shown, text)
			}
			require.Equal(t, []string{"Fit (on)", "50 %", "75 %", "100 %", "150 %", "200 %"}, shown)
			require.Less(t, strings.Index(body, `name="zoom"`), strings.Index(body, `<svg class="graph"`))
		})

		t.Run("each zoom sets the width of the graph to its share of the natural width of the graph, and fit shrinks a wider graph to its frame and keeps a narrower one at its natural size", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			size := regexp.MustCompile(`<svg class="graph" viewBox="0 0 (\d+) \d+" width="\d+" height="\d+" style="--width: (\d+)px"`).FindStringSubmatch(body)
			require.Len(t, size, 3)
			require.Equal(t, size[1], size[2])
			require.Regexp(t, `\.graph \{[^}]*max-width: 100%;[^}]*height: auto;`, body)
			require.Regexp(t, `(?s)<div class="zoomable">\s*<div class="graph-controls"><fieldset class="zoom">.*?</fieldset>.*?</div>\s*<div class="frame"><div id="graph"><svg class="graph".*?</svg></div></div>\s*</div>`, body)
			controls := radioControlsOf(body, "zoom")
			require.Len(t, controls, 6)
			for _, control := range controls[1:] {
				percent, err := strconv.Atoi(strings.TrimSuffix(control.label, " %"))
				require.NoError(t, err)
				share := strconv.FormatFloat(float64(percent)/100, 'f', -1, 64)
				require.Regexp(t, `\.zoomable:has\(#`+regexp.QuoteMeta(control.id)+`:checked\) \.graph \{ max-width: none; width: calc\(var\(--width\) \* `+regexp.QuoteMeta(share)+`\); \}`, body)
			}
		})

		t.Run("the graph stands in a frame that scrolls in both directions, so a graph larger than the frame does not move the page around it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Regexp(t, `<div class="frame"><div id="graph"><svg class="graph"`, body)
			require.Regexp(t, `\.frame \{[^}]*overflow: auto;[^}]*max-height: \d+vh;`, body)
		})

		t.Run("the switch Show how links are found stands beside the zoom controls above the graph, and is off when the page opens", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			var shown []string
			for _, control := range switchesOf(body) {
				text := control.label
				if control.on {
					text += " (on)"
				}
				shown = append(shown, text)
			}
			require.Equal(t, []string{"Show how links are found"}, shown)
			id := switchesOf(body)[0].id
			require.Less(t, strings.Index(body, `</fieldset>`), strings.Index(body, `id="`+id+`"`))
			require.Less(t, strings.Index(body, `id="`+id+`"`), strings.Index(body, `<svg class="graph"`))
		})

		t.Run("the label of each line stays hidden while the switch is off, and the rule of the id of the switch shows it while the switch is on, in the wrapper of the switch and the graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			id := switchesOf(body)[0].id
			require.Equal(t, []string{"start 0 to run 0, solid: recorded"}, drawingOf(t, graphOf(body)).labeledLineEnds())
			require.Equal(t, "Push 3f2a1c9 Retry payments ✓ CI 0s", visibleTextOf(graphOf(body)))
			require.Regexp(t, `\.graph \.link-label \{[^}]*display: none;`, body)
			require.Regexp(t, `\.zoomable:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.link-label \{ display: inline; \}`, body)
			require.Regexp(t, `(?s)<div class="zoomable">\s*<div class="graph-controls">.*?<input type="checkbox" id="`+regexp.QuoteMeta(id)+`">.*?</div>\s*<div class="frame"><div id="graph"><svg class="graph".*?</svg></div></div>\s*</div>`, body)
		})

		t.Run("with the switch on, a line from the start point of a commit or of a manual run shows recorded, a line of a need shows from YAML, and a line to a run whose run name names its upstream run shows exact, with no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "success"},
			}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
			ciFile := "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  test:\n    needs: build\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release, deploy, ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid: recorded",
				"run 0 job 0 to run 0 job 1, solid: from YAML",
				"run 0 to run 1, solid: exact",
				"start 1 to run 2, solid: recorded",
			}, drawingOf(t, graphOf(page.Body.String())).labeledLineEnds())
		})

		t.Run("with the switch on, a line to a run of the rule ended last shows derived and wait with the time from the end of the upstream run to the creation of the run, in the format of a run time, also when its run name names no run of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 99", ".github/workflows/deploy.yml", started.Add(7*time.Minute+5*time.Second)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid: recorded",
				"run 0 to run 1, dashed: derived wait 1m 05s",
			}, drawingOf(t, graphOf(page.Body.String())).labeledLineEnds())
		})

		t.Run("with the switch on, a line to a run of the rule earlier attempt shows derived and earlier attempt, with no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.Attempt, ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = 2, ".github/workflows/ci.yml", started, started.Add(20*time.Minute), started.Add(26*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid: recorded",
				"run 0 to run 1, dashed: derived earlier attempt",
			}, drawingOf(t, graphOf(page.Body.String())).labeledLineEnds())
		})

		t.Run("with the switch on, the line from the start point of the commit to a workflow_run run with no upstream run on the commit shows upstream run not found, not recorded, in lines no longer than earlier attempt, which the gap holds", func(t *testing.T) {
			files := map[string]github.WorkflowFiles{
				"a stored file whose upstream workflow has no run on the commit": {".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on:\n  workflow_run:\n    workflows: [Build]\n    types: [completed]\njobs: {}\n"}},
				"no stored file": {},
			}
			for name, stored := range files {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 99", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, stored))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					drawn := drawingOf(t, graphOf(page.Body.String()))
					require.ElementsMatch(t, []string{
						"start 0 to run 0, solid: recorded",
						"start 0 to run 1, solid: upstream run not found",
					}, drawn.labeledLineEnds())
					for _, line := range drawn.lines {
						for _, labelLine := range line.labelLines {
							require.LessOrEqual(t, utf8.RuneCountInString(labelLine), utf8.RuneCountInString("earlier attempt"), labelLine)
						}
					}
				})
			}
		})

		t.Run("each label stands on its line, between the two ends of the line, and outside every start point, box of a run and box of a job", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "lint", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success"},
			}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
			ciFile := "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  lint:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make lint\n  test:\n    needs: [build, lint]\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release, deploy, ci}, github.WorkflowFiles{
				".github/workflows/ci.yml":     {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
				".github/workflows/deploy.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs: {}\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			drawn := drawingOf(t, graphOf(page.Body.String()))
			require.Len(t, drawn.lines, 5)
			for _, line := range drawn.lines {
				require.NotEmpty(t, line.label)
				require.Greater(t, line.labelX, line.fromX)
				require.Less(t, line.labelX, line.toX)
				onTheLine := float64(line.fromY) + float64(line.toY-line.fromY)*float64(line.labelX-line.fromX)/float64(line.toX-line.fromX)
				require.InDelta(t, onTheLine, float64(line.labelY), 1, "the label %q is not on its line", line.label)
				label := drawnBox{x: line.labelX, y: line.labelY, width: 1, height: 1}
				if line.label == "from YAML" {
					require.True(t, label.inside(drawn.runs[0].box), "the label of a need stands outside the box of its run %+v", drawn.runs[0].box)
				} else {
					for _, box := range drawn.boxes() {
						require.True(t, label.apart(box), "the label %q stands inside %+v", line.label, box)
					}
				}
				for _, run := range drawn.runs {
					for _, job := range run.jobs {
						require.True(t, label.apart(job), "the label %q stands inside the box of a job %+v", line.label, job)
					}
				}
			}
		})

		t.Run("the switch stands in the wrapper that hides the zoom controls while there is no graph, so it hides with them", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Empty(t, graphOf(body))
			switches := switchesOf(body)
			require.Len(t, switches, 1)
			require.False(t, switches[0].on)
			require.Contains(t, body, `.zoomable:not(:has(.graph)) { display: none; }`)
			require.Regexp(t, `(?s)<div class="zoomable">\s*<div class="graph-controls"><fieldset class="zoom">.*?</fieldset>.*?<input type="checkbox" id="`+regexp.QuoteMeta(switches[0].id)+`">.*?</div>\s*<div class="frame">`, body)
		})

		t.Run("with the switch on, a box of one job shows its key line in place of its run time, a box of more than one job shows it in place of its name, and with the switch off each box shows what it showed before", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201102, Name: "lint", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(20 * time.Second)},
				{ID: 86201103, Name: "Test 1.26", Status: "completed", Conclusion: "success"},
				{ID: 86201104, Name: "Test 1.27", Status: "completed", Conclusion: "success"},
				{ID: 86201105, Name: "Package the app", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2 * time.Minute)},
			}
			ciFile := `name: CI
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  lint:
    runs-on: ubuntu-latest
    steps:
      - run: make lint
  test:
    name: Test ${{ matrix.go }}
    needs: build
    strategy:
      matrix:
        go: ["1.26", "1.27"]
    runs-on: ubuntu-latest
    steps:
      - run: go test ./...
  package:
    name: Package the app
    needs: [test, lint, build]
    runs-on: ubuntu-latest
    steps:
      - run: make package
`
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			graph := graphOf(body)
			id := switchesOf(body)[0].id
			require.Equal(t, []string{"✓ build 1m 00s", "✓ lint 20s", "Test 2 jobs", "✓ Package the app 2m 00s"}, jobBoxTextsWithSwitchOff(graph))
			require.Equal(t, []string{"✓ build jobs.build", "✓ lint jobs.lint", "jobs.test · need… 2 jobs", "✓ Package the app jobs.package · needs tes…"}, jobBoxTextsWithSwitchOn(graph))
			require.Regexp(t, `\.graph \.key-line \{[^}]*display: none;`, body)
			require.Regexp(t, `\.zoomable:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.key-line \{ display: inline; \}`, body)
			require.Regexp(t, `\.zoomable:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.switch-off \{ display: none; \}`, body)
			require.Contains(t, visibleTextOf(graph), "✓ build 1m 00s ✓ lint 20s Test 2 jobs")
			require.Subset(t, titlesOf(graph), []string{"Test: 2 jobs", "jobs.test · needs build", "Package the app: success", "jobs.package · needs test, lint, build"})
		})

		t.Run("a key line shows jobs and the YAML key, then the needs in the order of the YAML job, at most 10 of them and then and N more, cut with … to fit its box, and the whole key line shows in the title of the box", func(t *testing.T) {
			needed := []string{"lint", "build", "test", "docs", "e2e", "audit", "scan", "bench", "pack", "sign", "notify", "zip"}
			keyLines := map[int]string{
				10: "jobs.report · needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign",
				11: "jobs.report · needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign and 1 more",
				12: "jobs.report · needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign and 2 more",
			}
			for count, keyLine := range keyLines {
				t.Run(fmt.Sprintf("%d needs", count), func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					var ciFile strings.Builder
					ciFile.WriteString("name: CI\non: push\njobs:\n")
					for _, key := range needed {
						ciFile.WriteString("  " + key + ":\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n")
					}
					ciFile.WriteString("  report:\n    needs: [" + strings.Join(needed[:count], ", ") + "]\n    runs-on: ubuntu-latest\n    steps:\n      - run: make report\n")
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "lint", Status: "completed", Conclusion: "success"},
						{ID: 86201102, Name: "report", Status: "completed", Conclusion: "success"},
					}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
						".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile.String()},
					}))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					graph := graphOf(page.Body.String())
					require.Equal(t, []string{"✓ lint jobs.lint", "✓ report jobs.report · needs lint…"}, jobBoxTextsWithSwitchOn(graph))
					require.Subset(t, titlesOf(graph), []string{"jobs.lint", keyLine})
				})
			}
		})

		t.Run("a job whose name matches no key in the YAML shows no YAML key found, with no line to or from its box, and so does each job of a run whose workflow file the store does not hold or is not YAML", func(t *testing.T) {
			files := map[string]struct {
				stored   github.WorkflowFiles
				keyLines []string
				lines    []string
			}{
				"a stored file that names no job Publish docs": {
					stored:   github.WorkflowFiles{".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  test:\n    needs: build\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}},
					keyLines: []string{"✓ build jobs.build", "✓ Publish docs no YAML key found", "✓ test jobs.test · needs build"},
					lines:    []string{"start 0 to run 0, solid", "run 0 job 0 to run 0 job 2, solid"},
				},
				"no stored file": {
					stored:   github.WorkflowFiles{},
					keyLines: []string{"✓ build no YAML key found", "✓ Publish docs no YAML key found", "✓ test no YAML key found"},
					lines:    []string{"start 0 to run 0, solid"},
				},
				"a stored file that is not YAML": {
					stored:   github.WorkflowFiles{".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\njobs: {"}},
					keyLines: []string{"✓ build no YAML key found", "✓ Publish docs no YAML key found", "✓ test no YAML key found"},
					lines:    []string{"start 0 to run 0, solid"},
				},
			}
			for name, file := range files {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
						{ID: 86201102, Name: "Publish docs", Status: "completed", Conclusion: "success"},
						{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success"},
					}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, file.stored))

					page := getAs(board, "/repositories/octo-org/payments", viewer)

					graph := graphOf(page.Body.String())
					require.ElementsMatch(t, file.keyLines, jobBoxTextsWithSwitchOn(graph))
					require.ElementsMatch(t, file.lines, drawingOf(t, graph).lineEnds())
				})
			}
		})

		t.Run("each key and each need from a workflow file shows as text in the key line and the title, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  deploy:\n    needs: [\"<b>\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			graph := graphOf(page.Body.String())
			require.Contains(t, titlesOf(graph), "jobs.deploy · needs <b>")
			require.Equal(t, []string{"✓ deploy jobs.deploy · needs <b>"}, jobBoxTextsWithSwitchOn(graph))
			require.NotContains(t, graph, "<b>")
		})
	})

	t.Run("timeline", func(t *testing.T) {
		started := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)

		t.Run("a row stands for each run of the pipeline at every depth in the order of creation, with the icon of its state and the name of its workflow, and under it a row for each of its jobs in the order of the run, with the run time or the status at the right, and the other runs on the SHA get no row", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "failure")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(5*time.Second), started.Add(6*time.Minute+35*time.Second)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(2*time.Minute + 10*time.Second)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: started.Add(2*time.Minute + 30*time.Second), EndedAt: started.Add(6*time.Minute + 30*time.Second)},
				{ID: 86201103, Name: "docs", Status: "completed", Conclusion: "skipped", StartedAt: started.Add(6 * time.Minute), EndedAt: started.Add(6 * time.Minute)},
			}
			codeQL := runOf(30433703, "CodeQL", "push", "completed", "success")
			codeQL.CreatedAt, codeQL.StartedAt, codeQL.EndedAt = started.Add(time.Minute), started.Add(time.Minute), started.Add(3*time.Minute)
			codeQL.Jobs = []pipeline.Job{{ID: 86201104, Name: "analyze", Status: "completed", Conclusion: "success", StartedAt: started.Add(time.Minute), EndedAt: started.Add(3 * time.Minute)}}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName = "Deploy after run 30433701"
			deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = started.Add(7*time.Minute), started.Add(7*time.Minute), started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201105, Name: "production", Status: "completed", Conclusion: "success", StartedAt: started.Add(7 * time.Minute), EndedAt: started.Add(10*time.Minute + 30*time.Second)}}
			nightly := runOf(30433704, "Nightly", "schedule", "completed", "success")
			nightly.CreatedAt = started.Add(2 * time.Minute)
			nightly.Jobs = []pipeline.Job{{ID: 86201106, Name: "report", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy, nightly, codeQL, ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{
				"run: ✗ CI 6m 30s",
				"job: ✓ build 2m 05s",
				"job: ✗ test 4m 00s",
				"job: – docs skipped",
				"run: ✓ CodeQL 2m 00s",
				"job: ✓ analyze 2m 00s",
				"run: ✓ Deploy 3m 00s",
				"job: ✓ production 3m 30s",
			}, rowTextsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("the start of the axis shows the creation of the first run as a time of the board, and each other tick reads the minutes after the start at its place on the axis", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(10*time.Second), started.Add(13*time.Minute+10*time.Second)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			timeline := partOf(t, page.Body.String(), "timeline")
			require.Equal(t, []shownTime{{datetime: started.Format(time.RFC3339), text: started.Format("2006-01-02 15:04 UTC")}}, shownTimesOf(timeline))
			ticks := ticksOf(t, timeline)
			var texts []string
			for _, tick := range ticks {
				texts = append(texts, tick.text)
			}
			require.Equal(t, []string{"+2m", "+4m", "+6m", "+8m", "+10m", "+12m"}, texts)
			axis := 13*time.Minute + 10*time.Second
			for i, tick := range ticks {
				require.InDelta(t, float64(time.Duration(2*(i+1))*time.Minute)/float64(axis)*100, tick.left, 0.01, tick.text)
			}
		})

		t.Run("each run part has the class of the state of its run or job that the graph uses and goes from its start to its end, the run part of a run or a job in progress ends at the end of the axis, and a queued or a skipped job has none", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				ci := runOf(30433701, "CI", "push", "completed", "success")
				ci.CreatedAt, ci.StartedAt, ci.EndedAt = now.Add(-10*time.Minute), now.Add(-10*time.Minute), now.Add(-9*time.Minute)
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "failure", StartedAt: ci.StartedAt, EndedAt: ci.StartedAt.Add(45 * time.Second)}}
				deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = now.Add(-4*time.Minute), now.Add(-(3*time.Minute + 7*time.Second))
				deploy.Jobs = []pipeline.Job{
					{ID: 86201102, Name: "production", Status: "in_progress", StartedAt: now.Add(-(2*time.Minute + 5*time.Second))},
					{ID: 86201103, Name: "smoke", Status: "queued"},
					{ID: 86201104, Name: "docs", Status: "completed", Conclusion: "skipped", StartedAt: deploy.StartedAt, EndedAt: deploy.StartedAt},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				body := page.Body.String()
				rows := timelineRowsOf(t, body)
				require.Equal(t, []string{
					"CI: success 0.0–10.0",
					"build: failure 0.0–7.5",
					"Deploy: in-progress 68.8–100.0",
					"production: in-progress 79.2–100.0",
					"smoke: no run part",
					"docs: no run part",
				}, runPartsOf(rows))
				for _, row := range rows {
					if row.runPart != nil {
						require.Regexp(t, `\.timeline \.run-part\.`+row.runPart.class+`[^{]*\{[^}]*background: [^;]+;`, body, row.title)
					}
				}
			})
		})

		t.Run("the column at the right shows the run time or the status of each row as the boxes of the graph do, and the run time of a run or a job in progress carries its seconds, so it counts up", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				ci := runOf(30433701, "CI", "push", "completed", "success")
				ci.CreatedAt, ci.StartedAt, ci.EndedAt = now.Add(-10*time.Minute), now.Add(-10*time.Minute), now.Add(-9*time.Minute)
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: ci.StartedAt.Add(45 * time.Second)}}
				deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = now.Add(-4*time.Minute), now.Add(-(3*time.Minute + 7*time.Second))
				deploy.Jobs = []pipeline.Job{
					{ID: 86201102, Name: "production", Status: "in_progress", StartedAt: now.Add(-(2*time.Minute + 5*time.Second))},
					{ID: 86201103, Name: "smoke", Status: "queued"},
					{ID: 86201104, Name: "docs", Status: "completed", Conclusion: "skipped", StartedAt: deploy.StartedAt, EndedAt: deploy.StartedAt},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				body := page.Body.String()
				require.Equal(t, []string{
					"run: ✓ CI 1m 00s",
					"job: ✓ build 45s",
					"run: ● Deploy 3m 07s",
					"job: ● production 2m 05s",
					"job: ○ smoke queued",
					"job: – docs skipped",
				}, rowTextsOf(timelineRowsOf(t, body)))
				require.Equal(t, []countedDuration{{seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}}, countedDurationsOf(t, partOf(t, body, "timeline")))
			})
		})

		t.Run("the title of a run part gives the run time of its run or job", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(5*time.Second), started.Add(6*time.Minute+35*time.Second)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(2*time.Minute + 10*time.Second)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			var titles []string
			for _, row := range timelineRowsOf(t, page.Body.String()) {
				titles = append(titles, row.runPart.title)
			}
			require.Equal(t, []string{"run time 6m 30s", "run time 2m 05s"}, titles)
		})

		t.Run("a name too long for its column shows cut with …, and the whole name shows as the title of the row", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy the payment service to production", "push", "completed", "success")
			deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = started, started, started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "Migrate the database of the ledger", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			var namesAndTitles []string
			for _, row := range timelineRowsOf(t, body) {
				namesAndTitles = append(namesAndTitles, row.name+" | "+row.title)
			}
			require.Equal(t, []string{
				"Deploy the payment service to production | Deploy the payment service to production",
				"Migrate the database of the ledger | Migrate the database of the ledger",
			}, namesAndTitles)
			require.Regexp(t, `\.timeline \.name \{[^}]*overflow: hidden;[^}]*text-overflow: ellipsis;[^}]*white-space: nowrap;`, body)
		})

		t.Run("each name from GitHub shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>build</i>", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			timeline := partOf(t, page.Body.String(), "timeline")
			require.Equal(t, []string{"run: ✓ <b>CI</b> 1m 00s", "job: ✓ <i>build</i> 1m 00s"}, rowTextsOf(timelineRowsOf(t, page.Body.String())))
			require.NotContains(t, timeline, "<b>")
			require.NotContains(t, timeline, "<i>")
		})

		t.Run("a commit with no run shows no timeline", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Contains(t, body, "GitHub has no workflow run for this commit")
			require.Equal(t, `<div id="timeline"></div>`, partOf(t, body, "timeline"))
		})

		t.Run("the bar of a job that waited for a runner shows a wait part from its creation to its start, where its run part starts, with the title waited and the wait in the format of a run time", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(30*time.Second), started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(3 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "success", CreatedAt: started.Add(5 * time.Minute), StartedAt: started.Add(5*time.Minute + 45*time.Second), EndedAt: started.Add(9 * time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			rows := timelineRowsOf(t, page.Body.String())
			require.Equal(t, []string{
				"CI: no wait part",
				"build: 10.0–30.0, waited 2m 00s for a runner",
				"test: 50.0–57.5, waited 45s for a runner",
			}, waitPartsOf(rows))
			require.Equal(t, []string{"CI: success 5.0–100.0", "build: success 30.0–50.0", "test: success 57.5–90.0"}, runPartsOf(rows))
		})

		t.Run("a queued job shows only its wait part, which ends at the end of the axis", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = now.Add(-10*time.Minute), now.Add(-10*time.Minute)
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "staging", Status: "in_progress", CreatedAt: now.Add(-10 * time.Minute), StartedAt: now.Add(-9 * time.Minute)},
					{ID: 86201102, Name: "production", Status: "queued", CreatedAt: now.Add(-2 * time.Minute)},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				rows := timelineRowsOf(t, page.Body.String())
				require.Equal(t, []string{"Deploy: no wait part", "staging: 0.0–10.0, waited 1m 00s for a runner", "production: 80.0–100.0, waited 2m 00s for a runner"}, waitPartsOf(rows))
				require.Equal(t, []string{"Deploy: in-progress 0.0–100.0", "staging: in-progress 10.0–100.0", "production: no run part"}, runPartsOf(rows))
			})
		})

		t.Run("a job that the store kept with no creation time and a skipped job show no wait part", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(time.Minute), EndedAt: started.Add(4 * time.Minute)},
				{ID: 86201102, Name: "docs", Status: "completed", Conclusion: "skipped", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(5 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
				{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(6 * time.Minute), EndedAt: started.Add(10 * time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{"CI: no wait part", "build: no wait part", "docs: no wait part", "test: 40.0–60.0, waited 2m 00s for a runner"}, waitPartsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("the wait part has a hatched pattern that no class of a state has, and a note under the timeline says that the hatched part is the wait for a runner and the solid part is the run time", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(time.Minute), EndedAt: started.Add(4 * time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Regexp(t, `\.timeline \.wait-part \{[^}]*background: repeating-linear-gradient\(`, body)
			require.NotRegexp(t, `\.timeline \.run-part[^{]*\{[^}]*repeating-linear-gradient`, body)
			require.NotRegexp(t, `\.wait-part\.`, body)
			timeline := partOf(t, body, "timeline")
			require.Contains(t, timeline, `<span class="wait-part" `)
			require.True(t, strings.HasSuffix(textOf(timeline), "The hatched part of the bar of a job is the wait for a runner, and the solid part is the run time."), textOf(timeline))
		})

		t.Run("above the graph, the controls Show have Graph on and Timeline off, each a radio button with its label", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			var shown []string
			for _, control := range radioControlsOf(body, "show") {
				text := control.label
				if control.on {
					text += " (on)"
				}
				shown = append(shown, text)
			}
			require.Equal(t, []string{"Graph (on)", "Timeline"}, shown)
			require.Less(t, strings.Index(body, `name="show"`), strings.Index(body, `<svg class="graph"`))
		})

		t.Run("with Timeline on, the rule of its id hides the row of the graph controls, with the zoom and the switch, and the frame of the graph, and with Graph on, the rule of its id hides the timeline, in the wrapper of the controls, the graph and the timeline", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			ids := map[string]string{}
			for _, control := range radioControlsOf(body, "show") {
				ids[control.label] = regexp.QuoteMeta(control.id)
			}
			require.Regexp(t, `\.graph-or-timeline:has\(#`+ids["Timeline"]+`:checked\) \.graph-controls, \.graph-or-timeline:has\(#`+ids["Timeline"]+`:checked\) \.frame \{ display: none; \}`, body)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+ids["Graph"]+`:checked\) \.timeline-frame \{ display: none; \}`, body)
			require.NotRegexp(t, `(?m)^\s*\.timeline-frame \{[^}]*display: none`, body)
			wrapper := elementOf(t, body, `class="graph-or-timeline"`)
			require.Regexp(t, `(?s)<input type="radio" name="show" id="`+ids["Graph"]+`".*?<input type="radio" name="show" id="`+ids["Timeline"]+`"`, wrapper)
			require.Regexp(t, `(?s)<div class="graph-controls">.*?id="zoom-fit".*?id="show-links".*?</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, wrapper)
			require.Contains(t, wrapper, `<div class="timeline-frame"><div id="timeline"><div class="timeline">`)
		})

		t.Run("the controls Show stand outside the row of the graph controls and the frame of the graph, so they stay on the page with Timeline on", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Len(t, radioControlsOf(body, "show"), 2)
			require.Empty(t, radioControlsOf(elementOf(t, body, `class="graph-controls"`), "show"))
			require.Empty(t, radioControlsOf(elementOf(t, body, `class="frame"`), "show"))
			require.NotRegexp(t, `:checked\)[^{]*\.show[ ,{]`, body)
		})

		t.Run("the timeline stands under the graph in a frame that scrolls it sideways, and it fits the width of the page down to its least width", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			require.Regexp(t, `(?s)<svg class="graph".*?</svg></div></div>\s*</div>\s*<div class="timeline-frame"><div id="timeline"><div class="timeline">`, body)
			require.Regexp(t, `\.timeline-frame \{[^}]*overflow-x: auto;`, body)
			require.Regexp(t, `\.timeline \{[^}]*min-width: \d+px;`, body)
			require.Regexp(t, `\.timeline \.row \{[^}]*grid-template-columns: [^;]*minmax\(0, 1fr\)`, body)
		})

		t.Run("the bar of each deploy job whose state is success has the chip <environment> live with its matrix values after ·, also a job of a reusable workflow whose environment its deployment gives and each of two jobs that deployed to one environment, and a job with no environment has none", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201102, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started.Add(time.Minute), EndedAt: started.Add(3 * time.Minute)},
				{ID: 86201103, Name: "migrate", Status: "completed", Conclusion: "success", StartedAt: started.Add(3 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
				{ID: 86201104, Name: "production", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Minute), EndedAt: started.Add(8 * time.Minute)},
				{ID: 86201105, Name: "workers (invoices)", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Minute), EndedAt: started.Add(7 * time.Minute)},
				{ID: 86201106, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success", StartedAt: started.Add(8 * time.Minute), EndedAt: started.Add(10 * time.Minute)},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					"  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n" +
					"  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy staging\n" +
					"  migrate:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./migrate\n" +
					"  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy production\n" +
					"  workers:\n    strategy:\n      matrix:\n        service: [invoices]\n    environment: workers\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy workers\n" +
					"  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n    with:\n      environment: production\n"},
			}))
			ofReusableJob := deployed(1801, "Production", addRetry.SHA, "inactive")
			ofReusableJob.JobID = 86201106
			keepDeployments(t, opened, ofReusableJob)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{
				"Deploy: no chip",
				"build: no chip",
				"staging: staging live",
				"migrate: production live",
				"production: production live",
				"workers (invoices): workers · invoices live",
				"call-deploy / netlify-deploy: Production live",
			}, reachedChipsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("a deploy job that failed, was cancelled, was skipped or has not ended has no chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			now := time.Now().UTC().Truncate(time.Second)
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", now.Add(-10*time.Minute), now.Add(-10*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "production", Status: "completed", Conclusion: "failure", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-9 * time.Minute)},
				{ID: 86201102, Name: "canary", Status: "completed", Conclusion: "cancelled", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-9 * time.Minute)},
				{ID: 86201103, Name: "preview", Status: "completed", Conclusion: "skipped", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-10 * time.Minute)},
				{ID: 86201104, Name: "staging", Status: "in_progress", StartedAt: now.Add(-5 * time.Minute)},
				{ID: 86201105, Name: "smoke", Status: "queued"},
				{ID: 86201106, Name: "development", Status: "completed", Conclusion: "success", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-8 * time.Minute)},
			}
			environmentJob := func(key string) string {
				return "  " + key + ":\n    environment: " + key + "\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					environmentJob("production") + environmentJob("canary") + environmentJob("preview") + environmentJob("staging") + environmentJob("smoke") + environmentJob("development")},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{
				"Deploy: no chip",
				"production: no chip",
				"canary: no chip",
				"preview: no chip",
				"staging: no chip",
				"smoke: no chip",
				"development: development live",
			}, reachedChipsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("each environment on a chip of a bar, from a workflow file or a deployment, shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(3*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2 * time.Minute)},
				{ID: 86201102, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success", StartedAt: started.Add(2 * time.Minute), EndedAt: started.Add(3 * time.Minute)},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					"  staging:\n    environment: \"<u>staging</u>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n" +
					"  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n"},
			}))
			ofReusableJob := deployed(1801, "<b>production</b>", addRetry.SHA, "success")
			ofReusableJob.JobID = 86201102
			keepDeployments(t, opened, ofReusableJob)

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, []string{
				"Deploy: no chip",
				"staging: <u>staging</u> live",
				"call-deploy / netlify-deploy: <b>production</b> live",
			}, reachedChipsOf(timelineRowsOf(t, page.Body.String())))
			timeline := partOf(t, page.Body.String(), "timeline")
			require.NotContains(t, timeline, "<u>")
			require.NotContains(t, timeline, "<b>")
		})

		t.Run("a chip stands at the end of the run part of its job: after it when the run part ends in the first half of the axis, and before it when the run part ends later, and it is no wider than the axis on that side of the end, so it stays inside the axis", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(3 * time.Minute)},
				{ID: 86201102, Name: "production", Status: "completed", Conclusion: "success", StartedAt: started.Add(3 * time.Minute), EndedAt: started.Add(10 * time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n" +
					"  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n" +
					"  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			body := page.Body.String()
			var places []string
			for _, row := range timelineRowsOf(t, body) {
				if row.reachedChip != nil {
					places = append(places, fmt.Sprintf("%s: before the end %t, at %.1f, at most %.1f wide", row.reachedChip.text, row.reachedChip.beforeEnd, row.reachedChip.left, row.reachedChip.maxWidth))
				}
			}
			require.Equal(t, []string{"staging live: before the end false, at 30.0, at most 70.0 wide", "production live: before the end true, at 100.0, at most 100.0 wide"}, places)
		})
	})

	t.Run("durations that count up", func(t *testing.T) {
		t.Run("a run and a job in progress and a pipeline that has not completed carry their whole seconds at the time of the page, and a completed, queued or skipped run time carries none", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				ci := runOf(30433701, "CI", "push", "completed", "success")
				ci.CreatedAt, ci.StartedAt, ci.EndedAt = now.Add(-10*time.Minute), now.Add(-10*time.Minute), now.Add(-9*time.Minute)
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: ci.StartedAt.Add(45 * time.Second)}}
				deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = now.Add(-4*time.Minute), now.Add(-(3*time.Minute + 7*time.Second))
				deploy.Jobs = []pipeline.Job{
					{ID: 86201102, Name: "production", Status: "in_progress", StartedAt: now.Add(-(2*time.Minute + 5*time.Second))},
					{ID: 86201103, Name: "smoke", Status: "queued"},
					{ID: 86201104, Name: "docs", Status: "completed", Conclusion: "skipped", StartedAt: deploy.StartedAt, EndedAt: deploy.StartedAt},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				body := page.Body.String()
				require.Equal(t, []countedDuration{{seconds: 600, text: "10m 00s"}, {seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}, {seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}}, countedDurationsOf(t, body))
				require.Contains(t, textOf(body), "Running for 10m 00s")
				require.Contains(t, visibleTextOf(graphOf(body)), "✓ CI 1m 00s ✓ build 45s ● Deploy 3m 07s ● production 2m 05s ○ smoke queued – docs skipped")
			})
		})

		t.Run("a queued pipeline counts up how long it has run for, and its queued run shows its status, which does not count", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "queued", "")
				deploy.CreatedAt = time.Now().Add(-50 * time.Second)
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "queued"}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				body := page.Body.String()
				require.Equal(t, []countedDuration{{seconds: 50, text: "50s"}}, countedDurationsOf(t, body))
				require.Contains(t, visibleTextOf(graphOf(body)), "○ Deploy queued ○ production queued")
			})
		})

		t.Run("a job that GitHub started after the time of the board counts up from 0 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = time.Now().Add(-30*time.Second), time.Now().Add(-20*time.Second)
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "in_progress", StartedAt: time.Now().Add(5 * time.Second)}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				require.Equal(t, []countedDuration{{seconds: 30, text: "30s"}, {seconds: 20, text: "20s"}, {seconds: 0, text: "0s"}, {seconds: 20, text: "20s"}, {seconds: 0, text: "0s"}}, countedDurationsOf(t, page.Body.String()))
			})
		})

		t.Run("a pipeline that has completed counts up no duration", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				ci := runOf(30433701, "CI", "push", "completed", "failure")
				ci.CreatedAt, ci.StartedAt, ci.EndedAt = now.Add(-time.Hour), now.Add(-time.Hour), now.Add(-(time.Hour - 4*time.Minute))
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: ci.StartedAt, EndedAt: ci.EndedAt}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

				page := getAs(board, "/repositories/octo-org/payments", viewer)

				body := page.Body.String()
				require.Contains(t, textOf(body), "First queued run to last job: 4m 00s")
				require.Empty(t, countedDurationsOf(t, body))
			})
		})
	})

	t.Run("details", func(t *testing.T) {
		retry := pipeline.Commit{SHA: addRetry.SHA, Subject: "Retry payments", Author: "Ada Lovelace", CommittedAt: addRetry.CommittedAt}
		started := retry.CommittedAt
		commitPath := "/repositories/octo-org/payments/commits/" + retry.SHA
		deployFile := github.WorkflowFiles{
			".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
		}
		runsOfRetry := func() []pipeline.Run {
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(6 * time.Minute)}}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "failure")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute), started.Add(7*time.Minute), started.Add(9*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201102, Name: "deploy", Status: "completed", Conclusion: "failure", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt}}
			nightly := runOf(30433703, "Nightly", "schedule", "completed", "success")
			nightly.CreatedAt = started.Add(time.Hour)
			return []pipeline.Run{ci, deploy, nightly}
		}
		keepRetry := func(t *testing.T, opened *store.Store) {
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, runsOfRetry(), deployFile))
		}
		keepMatrix := func(t *testing.T, opened *store.Store) {
			runs := runsOfRetry()
			runs[0].Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201103, Name: "Test 1.26", Status: "completed", Conclusion: "success", StartedAt: started.Add(time.Minute), EndedAt: started.Add(4 * time.Minute)},
				{ID: 86201104, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started.Add(time.Minute), EndedAt: started.Add(6 * time.Minute)},
			}
			runs[2].Jobs = []pipeline.Job{{ID: 86201106, Name: "report", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, runs, github.WorkflowFiles{
				".github/workflows/deploy.yml": deployFile[".github/workflows/deploy.yml"],
				".github/workflows/ci.yml":     {BlobSHA: "7e2b1a0f9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  test:\n    name: Test ${{ matrix.go }}\n    needs: build\n    strategy:\n      matrix:\n        go: [\"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"},
			}))
		}

		t.Run("the address of the commit with runs/ and the ID of a run of its pipeline at every depth shows the page of that commit and marks the box of that run and no other box", func(t *testing.T) {
			marked := map[string]string{"30433701": "CI: success", "30433702": "Deploy: failure"}
			for id, box := range marked {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					keepRetry(t, storeIn(t, dataFolder))

					page := getAs(board, commitPath+"/runs/"+id, viewer)

					body := page.Body.String()
					require.Equal(t, http.StatusOK, page.Code)
					require.Contains(t, textOf(partOf(t, body, "commit-header")), retry.SHA+" Retry payments Ada Lovelace")
					require.Equal(t, []string{"3f2a1c9"}, markedRows(body))
					require.Equal(t, []string{box}, markedBoxes(graphOf(body)))
				})
			}
		})

		t.Run("an ID that is not a number, the ID of an other run on the SHA, of a run of another commit, or of no run gets 404 with the message that the board holds no run with this ID on this commit, and no data of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433690, "CI", "push", "completed", "success")}, nil))

			var answers []string
			for _, id := range []string{"deploy", "30433703", "30433690", "30433799"} {
				page := getAs(board, commitPath+"/runs/"+id, viewer)

				body := page.Body.String()
				require.Equal(t, http.StatusNotFound, page.Code, id)
				require.Contains(t, body, "The board holds no run with this ID on this commit.", id)
				require.NotContains(t, body, "Retry payments", id)
				require.NotContains(t, body, "Ada Lovelace", id)
				require.Empty(t, graphOf(body), id)
				answers = append(answers, body)
			}
			require.Equal(t, []string{answers[0], answers[0], answers[0], answers[0]}, answers)
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of the commit at the address of one of its runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{runOf(30433701, "Ledger CI", "push", "completed", "success")}, nil))

			page := getAs(board, "/repositories/octo-org/ledger/commits/"+refunds.SHA+"/runs/30433701", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "Grace Hopper")
			require.NotContains(t, page.Body.String(), "Ledger CI")
		})

		t.Run("a GET of the address of a run with no sign-in goes to /signin, which keeps the path with the run", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			page := get(board, commitPath+"/runs/30433702")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments%2Fcommits%2F3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b%2Fruns%2F30433702", page.Header().Get("Location"))
		})

		t.Run("a browser with no sign-in comes back to the address of the run after GitHub signs it in, and the page asks the browser to keep no copy of it", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepRetry(t, opened)
			browser := newBrowser(t)

			toSignIn, err := url.Parse(browser.get(board, commitPath+"/runs/30433702").Header().Get("Location"))
			require.NoError(t, err)
			state := authorizeState(t, browser.get(board, toSignIn.RequestURI()))
			signedIn := browser.get(board, "/signin/done?"+url.Values{"code": {"a1b2c3"}, "state": {state}}.Encode())
			page := browser.get(board, path(t, signedIn.Header().Get("Location")))

			require.Equal(t, "https://board.example.com"+commitPath+"/runs/30433702", signedIn.Header().Get("Location"))
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "no-store", page.Header().Get("Cache-Control"))
			require.Equal(t, []string{"Deploy: failure"}, markedBoxes(graphOf(page.Body.String())))
		})

		t.Run("in the local mode, the address of a run of a repository that the start gives opens with no sign-in, and the box of each run links to its details at a path from the root of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepRetry(t, opened)
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{payments}
			board, err := newBoard(t, config)
			require.NoError(t, err)

			page := get(board, atLoopback+commitPath+"/runs/30433702")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Deploy: failure"}, markedBoxes(graphOf(page.Body.String())))
			require.Equal(t, []string{commitPath + "/runs/30433701", commitPath + "/runs/30433702"}, runBoxAddresses(graphOf(page.Body.String())))
		})

		t.Run("the box of each run links to the address of its details, from the address of the board, with the shown branch when the page names one", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := getAs(board, "/repositories/octo-org/payments", viewer).Body.String()
			onRelease := getAs(board, commitPath+"?branch=release%2F1.2", viewer).Body.String()

			require.Equal(t, []string{"https://board.example.com" + commitPath + "/runs/30433701", "https://board.example.com" + commitPath + "/runs/30433702"}, runBoxAddresses(graphOf(onMain)))
			require.Equal(t, []string{"https://board.example.com" + commitPath + "/runs/30433701?branch=release%2F1.2", "https://board.example.com" + commitPath + "/runs/30433702?branch=release%2F1.2"}, runBoxAddresses(graphOf(onRelease)))
		})

		t.Run("a link ↗ in the graph at the top right of the box of each run opens the run on GitHub, so it scales with the graph at every zoom", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := getAs(board, commitPath, viewer)

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			links := gitHubLinksOf(t, graph)
			var named []string
			for _, link := range links {
				named = append(named, link.title+": "+link.address)
			}
			require.Equal(t, []string{
				"Open CI on GitHub: https://github.com/octo-org/payments/actions/runs/30433701",
				"Open Deploy on GitHub: https://github.com/octo-org/payments/actions/runs/30433702",
			}, named)
			for i, link := range links {
				run := drawn.runs[i]
				require.True(t, link.box.inside(run.box), "%+v is not inside the box of its run %+v", link.box, run.box)
				require.Greater(t, link.box.x, run.box.x+run.box.width/2)
				require.NotEmpty(t, run.jobs)
				for _, job := range run.jobs {
					require.LessOrEqual(t, link.box.y+link.box.height, job.y)
				}
			}
		})

		t.Run("under the drawing and above the other runs on the SHA, the details show the icon and the name of the selected run, its state, and the link Open on GitHub to the run", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := getAs(board, commitPath+"/runs/30433702", viewer)

			body := page.Body.String()
			details := partOf(t, body, "details")
			requireInOrder(t, body, `id="graph"`, `id="timeline"`, `id="details"`, `id="other-runs"`)
			requireInOrder(t, textOf(details), "✗ Deploy", "failure", "Open on GitHub")
			require.Contains(t, linksOf(details), "Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702")
		})

		t.Run("the details stand outside the wrapper of the graph and the timeline, whose rules hide the graph or the timeline, so no control of the drawing hides them", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := getAs(board, commitPath+"/runs/30433702", viewer)

			body := page.Body.String()
			drawingParts := elementOf(t, body, `class="graph-or-timeline"`)
			require.Contains(t, drawingParts, `id="graph"`)
			require.Contains(t, drawingParts, `id="timeline"`)
			require.NotContains(t, drawingParts, `id="details"`)
			require.Contains(t, textOf(partOf(t, body, "details")), "Deploy")
		})

		t.Run("a page of a commit with a graph and no selection shows a hint to select the box of a run or a job in its details, and a commit with no run or with only other runs on the SHA shows no details", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, nil, nil))
			scheduled := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Run the nightly report", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(-2 * time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, scheduled, []pipeline.Run{runOf(30433680, "Nightly", "schedule", "completed", "success")}, nil))

			withGraph := getAs(board, commitPath, viewer).Body.String()
			withNoRun := getAs(board, "/repositories/octo-org/payments/commits/"+older.SHA, viewer).Body.String()
			withOtherRuns := getAs(board, "/repositories/octo-org/payments/commits/"+scheduled.SHA, viewer).Body.String()

			require.Equal(t, "Select the box of a run or a job in the graph to see its details.", textOf(partOf(t, withGraph, "details")))
			require.Empty(t, textOf(partOf(t, withNoRun, "details")))
			require.Empty(t, textOf(partOf(t, withOtherRuns, "details")))
		})

		t.Run("the details are a part that an update swaps, and on each update the page fetches the address of the selected run, with the shown branch, whose page holds the part once", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := getAs(board, commitPath+"/runs/30433702", viewer).Body.String()
			onRelease := getAs(board, commitPath+"/runs/30433702?branch=release%2F1.2", viewer).Body.String()

			require.Contains(t, strings.Split(followOf(t, onMain).parts, ","), "#details")
			require.Equal(t, commitPath+"/runs/30433702", followOf(t, onMain).fetch)
			require.Equal(t, commitPath+"/runs/30433702?branch=release%2F1.2", followOf(t, onRelease).fetch)
			fetched := getAs(board, followOf(t, onMain).fetch, viewer).Body.String()
			require.Equal(t, 1, strings.Count(fetched, `id="details"`))
			require.Contains(t, textOf(partOf(t, fetched, "details")), "Deploy")
		})

		t.Run("the page of a run makes no call to GitHub other than the read of the viewer's list", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepRetry(t, opened)
			viewer := signIn(t, board, "a1b2c3")
			before := len(gitHub.requests())

			page := getAs(board, commitPath+"/runs/30433702", viewer)

			require.Contains(t, textOf(partOf(t, page.Body.String(), "details")), "Deploy")
			require.Equal(t, []string{
				"GET https://api.github.com/user/installations?per_page=100",
				"GET https://api.github.com/user/installations/51234567/repositories?per_page=100",
			}, gitHub.requests()[before:])
		})

		t.Run("each name from GitHub in the details shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "<b>CI</b>", "push", "completed", "success")}, nil))

			page := getAs(board, commitPath+"/runs/30433701", viewer)

			details := partOf(t, page.Body.String(), "details")
			require.Contains(t, details, "&lt;b&gt;CI&lt;/b&gt;")
			require.NotContains(t, details, "<b>CI</b>")
		})

		t.Run("the details of a run with an upstream run tell why it started: the name of the workflow of the upstream run and run with its ID as a link to its details, its state, the time of the board when it ended, the wait after it in the format of a run time, and the marks of the link", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := getAs(board, commitPath+"/runs/30433702", viewer)

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, "Why this run started The upstream run CI run 30433701 ✓ success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run derived", textOf(elementOf(t, details, `class="why"`)))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"CI run 30433701 → https://board.example.com" + commitPath + "/runs/30433701",
			}, linksOf(details))
			require.Equal(t, []shownTime{{datetime: "2026-11-20T09:20:03Z", text: "2026-11-20 09:20 UTC"}}, shownTimesOf(details))
		})

		t.Run("the marks of the link are those that gh pipeline prints: exact for a run whose run name names its upstream run, derived for the rule ended last, also when the run name names no run of the commit, and derived and earlier attempt, with no wait, for the rule earlier attempt", func(t *testing.T) {
			links := []struct {
				name      string
				runName   string
				ciAttempt int
				ciRunTime time.Duration
				why       string
			}{
				{name: "exact", runName: "Deploy after run 30433701", ciAttempt: 1, ciRunTime: 6 * time.Minute, why: "Why this run started The upstream run CI run 30433701 ✓ success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run exact"},
				{name: "derived, with a run name that names no run", runName: "Deploy", ciAttempt: 1, ciRunTime: 6 * time.Minute, why: "Why this run started The upstream run CI run 30433701 ✓ success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run derived"},
				{name: "derived, with a run name that names no run of the commit", runName: "Deploy after run 30433799", ciAttempt: 1, ciRunTime: 5 * time.Minute, why: "Why this run started The upstream run CI run 30433701 ✓ success, ended 2026-11-20 09:19 UTC Wait after the upstream run 2m 00s Link to the upstream run derived"},
				{name: "earlier attempt", runName: "Deploy", ciAttempt: 2, ciRunTime: 20 * time.Minute, why: "Why this run started The upstream run CI run 30433701 attempt 2 ✓ success, ended 2026-11-20 09:34 UTC Link to the upstream run derived earlier attempt"},
			}
			for _, link := range links {
				t.Run(link.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.Attempt, ci.CreatedAt, ci.StartedAt, ci.EndedAt = link.ciAttempt, started, started, started.Add(link.ciRunTime)
					deploy := runOf(30433702, "Deploy", "workflow_run", "queued", "")
					deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = link.runName, ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, deployFile))

					page := getAs(board, commitPath+"/runs/30433702", viewer)

					require.Equal(t, link.why, textOf(elementOf(t, partOf(t, page.Body.String(), "details"), `class="why"`)))
				})
			}
		})

		t.Run("an upstream run that has not completed shows its state, and no end and no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "in_progress", "")
			ci.Attempt, ci.CreatedAt, ci.StartedAt = 2, started, started.Add(10*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, deployFile))

			page := getAs(board, commitPath+"/runs/30433702", viewer)

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, "Why this run started The upstream run CI run 30433701 attempt 2 ● in progress Link to the upstream run exact", textOf(elementOf(t, details, `class="why"`)))
			require.Empty(t, shownTimesOf(details))
		})

		t.Run("the details of a run with no upstream run tell its event and the login of the person who started it, and a workflow_run run with no upstream run on the commit also shows the mark upstream run not found", func(t *testing.T) {
			why := map[string]string{
				"30433701": "Why this run started The event push by ada-lovelace",
				"30433702": "Why this run started The event workflow_run by grace-hopper Link to the upstream run upstream run not found",
				"30433705": "Why this run started The event workflow_dispatch by hubot",
			}
			for id, expected := range why {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.Actor, ci.CreatedAt, ci.StartedAt, ci.EndedAt = "ada-lovelace", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.Actor, deploy.WorkflowPath, deploy.CreatedAt = "grace-hopper", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
					release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy, release}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on:\n  workflow_run:\n    workflows: [Build]\n    types: [completed]\njobs: {}\n"},
					}))

					page := getAs(board, commitPath+"/runs/"+id, viewer)

					details := partOf(t, page.Body.String(), "details")
					require.Equal(t, expected, textOf(elementOf(t, details, `class="why"`)))
					require.Equal(t, []string{"Open on GitHub → https://github.com/octo-org/payments/actions/runs/" + id}, linksOf(details))
				})
			}
		})

		t.Run("each name, event and login from GitHub in why the run started shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "<s>push</s>", "completed", "success")
			ci.Actor, ci.CreatedAt, ci.StartedAt, ci.EndedAt = "<i>ada</i>", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.CreatedAt = "Deploy after run 30433701", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, nil))

			ofDeploy := partOf(t, getAs(board, commitPath+"/runs/30433702", viewer).Body.String(), "details")
			ofCI := partOf(t, getAs(board, commitPath+"/runs/30433701", viewer).Body.String(), "details")

			require.Contains(t, ofDeploy, "&lt;b&gt;CI&lt;/b&gt; run 30433701")
			require.Contains(t, ofCI, "&lt;s&gt;push&lt;/s&gt;")
			require.Contains(t, ofCI, "&lt;i&gt;ada&lt;/i&gt;")
			require.NotContains(t, ofDeploy+ofCI, "<b>CI</b>")
			require.NotContains(t, ofCI, "<s>push</s>")
			require.NotContains(t, ofCI, "<i>ada</i>")
		})

		t.Run("the address of the commit with jobs/ and the ID of a job of a run of its pipeline at every depth shows the page of that commit, which the browser keeps no copy of, and marks the box that holds the job and no other box, also when the job is not the first of a box of more than one job", func(t *testing.T) {
			marked := map[string]string{"86201101": "build: success", "86201103": "Test: 2 jobs", "86201104": "Test: 2 jobs", "86201102": "deploy: failure"}
			for id, box := range marked {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					keepMatrix(t, storeIn(t, dataFolder))

					page := getAs(board, commitPath+"/jobs/"+id, viewer)

					body := page.Body.String()
					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "no-store", page.Header().Get("Cache-Control"))
					require.Contains(t, textOf(partOf(t, body, "commit-header")), retry.SHA+" Retry payments Ada Lovelace")
					require.Equal(t, []string{box}, markedBoxes(graphOf(body)))
				})
			}
		})

		t.Run("an ID that is not a number, the ID of a job of an other run on the SHA, of a job of another commit, or of no job gets 404 with the message that the board holds no job with this ID on this commit, and no data of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			olderCI := runOf(30433690, "CI", "push", "completed", "success")
			olderCI.Jobs = []pipeline.Job{{ID: 86201190, Name: "build", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{olderCI}, nil))

			var answers []string
			for _, id := range []string{"build", "86201106", "86201190", "86201199"} {
				page := getAs(board, commitPath+"/jobs/"+id, viewer)

				body := page.Body.String()
				require.Equal(t, http.StatusNotFound, page.Code, id)
				require.Contains(t, body, "The board holds no job with this ID on this commit.", id)
				require.NotContains(t, body, "Retry payments", id)
				require.NotContains(t, body, "Ada Lovelace", id)
				require.Empty(t, graphOf(body), id)
				answers = append(answers, body)
			}
			require.Equal(t, []string{answers[0], answers[0], answers[0], answers[0]}, answers)
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of the commit at the address of one of its jobs", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
			board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			ledgerCI := runOf(30433701, "Ledger CI", "push", "completed", "success")
			ledgerCI.Jobs = []pipeline.Job{{ID: 86201101, Name: "reconcile", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{ledgerCI}, nil))

			page := getAs(board, "/repositories/octo-org/ledger/commits/"+refunds.SHA+"/jobs/86201101", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "reconcile")
		})

		t.Run("a GET of the address of a job with no sign-in goes to /signin, which keeps the path with the job", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			page := get(board, commitPath+"/jobs/86201103")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments%2Fcommits%2F3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b%2Fjobs%2F86201103", page.Header().Get("Location"))
		})

		t.Run("in the local mode, the address of a job of a repository that the start gives opens with no sign-in, and each box of jobs links to its details at a path from the root of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepMatrix(t, opened)
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{payments}
			board, err := newBoard(t, config)
			require.NoError(t, err)

			page := get(board, atLoopback+commitPath+"/jobs/86201103")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Test: 2 jobs"}, markedBoxes(graphOf(page.Body.String())))
			require.Subset(t, linkAddresses(graphOf(page.Body.String())), []string{commitPath + "/jobs/86201101", commitPath + "/jobs/86201103", commitPath + "/jobs/86201102"})
		})

		t.Run("the box of one job links to the details of its job, the name and the count of a box of more than one job link to the details of the box through its first job, and each icon keeps its link to its job on GitHub, each link with the shown branch when the page names one", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))
			commitAddress := "https://board.example.com" + commitPath

			onMain := graphOf(getAs(board, commitPath, viewer).Body.String())
			onRelease := graphOf(getAs(board, commitPath+"?branch=release%2F1.2", viewer).Body.String())

			require.Equal(t, []string{
				commitAddress + "/runs/30433701",
				"https://github.com/octo-org/payments/actions/runs/30433701",
				commitAddress + "/jobs/86201101",
				commitAddress + "/jobs/86201103",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201103",
				"https://github.com/octo-org/payments/actions/runs/30433701/job/86201104",
				commitAddress + "/runs/30433702",
				"https://github.com/octo-org/payments/actions/runs/30433702",
				commitAddress + "/jobs/86201102",
			}, linkAddresses(onMain))
			require.Contains(t, linksOf(onMain), "Test jobs.test · need… 2 jobs → "+commitAddress+"/jobs/86201103")
			require.Subset(t, linkAddresses(onRelease), []string{commitAddress + "/jobs/86201101?branch=release%2F1.2", commitAddress + "/jobs/86201103?branch=release%2F1.2"})
		})

		t.Run("the details of a box of jobs show the icon and the name of the box, the name of the workflow of its run as a link to the details of the run, the YAML key as jobs and the key, and the needs of the YAML job, or none", func(t *testing.T) {
			details := map[string]string{
				"86201101": "✓ build Run CI YAML key jobs.build Needs none",
				"86201104": "Test Run CI YAML key jobs.test Needs build",
				"86201102": "✗ deploy Run Deploy YAML key jobs.deploy Needs none",
			}
			runs := map[string]string{"86201101": "CI → https://board.example.com" + commitPath + "/runs/30433701", "86201104": "CI → https://board.example.com" + commitPath + "/runs/30433701", "86201102": "Deploy → https://board.example.com" + commitPath + "/runs/30433702"}
			for id, expected := range details {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					keepMatrix(t, storeIn(t, dataFolder))

					page := getAs(board, commitPath+"/jobs/"+id, viewer)

					shown := partOf(t, page.Body.String(), "details")
					require.True(t, strings.HasPrefix(textOf(shown), expected), textOf(shown))
					require.Contains(t, linksOf(shown), runs[id])
				})
			}
		})

		t.Run("the needs show at most 10 needed keys in the order of the YAML job and then and N more, the bound of the key line of the box", func(t *testing.T) {
			needed := []string{"lint", "build", "test", "docs", "e2e", "audit", "scan", "bench", "pack", "sign", "notify", "zip"}
			needs := map[int]string{
				10: "Needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign",
				11: "Needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign and 1 more",
				12: "Needs lint, build, test, docs, e2e, audit, scan, bench, pack, sign and 2 more",
			}
			for count, expected := range needs {
				t.Run(fmt.Sprintf("%d needs", count), func(t *testing.T) {
					dataFolder := t.TempDir()
					board, viewer := boardWithPayments(t, dataFolder)
					var ciFile strings.Builder
					ciFile.WriteString("name: CI\non: push\njobs:\n")
					for _, key := range needed {
						ciFile.WriteString("  " + key + ":\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n")
					}
					ciFile.WriteString("  report:\n    needs: [" + strings.Join(needed[:count], ", ") + "]\n    runs-on: ubuntu-latest\n    steps:\n      - run: make report\n")
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "lint", Status: "completed", Conclusion: "success"}, {ID: 86201102, Name: "report", Status: "completed", Conclusion: "success"}}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
						".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: ciFile.String()},
					}))

					page := getAs(board, commitPath+"/jobs/86201102", viewer)

					require.Contains(t, textOf(partOf(t, page.Body.String(), "details")), "YAML key jobs.report "+expected)
				})
			}
		})

		t.Run("a box with no YAML key shows no YAML key found, and no needs", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, nil))

			page := getAs(board, commitPath+"/jobs/86201101", viewer)

			shown := textOf(partOf(t, page.Body.String(), "details"))
			require.Contains(t, shown, "YAML key no YAML key found")
			require.NotContains(t, shown, "Needs")
		})

		t.Run("on each update the page fetches the address of the selected job, with the shown branch, whose page holds the details once", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := getAs(board, commitPath+"/jobs/86201104", viewer).Body.String()
			onRelease := getAs(board, commitPath+"/jobs/86201104?branch=release%2F1.2", viewer).Body.String()

			require.Equal(t, commitPath+"/jobs/86201104", followOf(t, onMain).fetch)
			require.Equal(t, commitPath+"/jobs/86201104?branch=release%2F1.2", followOf(t, onRelease).fetch)
			fetched := getAs(board, followOf(t, onMain).fetch, viewer).Body.String()
			require.Equal(t, 1, strings.Count(fetched, `id="details"`))
			require.Contains(t, textOf(partOf(t, fetched, "details")), "YAML key jobs.test")
		})

		t.Run("each name, key and need in the details of a box of jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>deploy</i>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  \"<u>deploy</u>\":\n    name: \"<i>deploy</i>\"\n    needs: [\"<s>\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, commitPath+"/jobs/86201101", viewer)

			shown := partOf(t, page.Body.String(), "details")
			require.Contains(t, textOf(shown), "<i>deploy</i> Run <b>CI</b> YAML key jobs.<u>deploy</u> Needs <s>")
			for _, markup := range []string{"<i>deploy</i>", "<b>CI</b>", "<u>deploy</u>", "<s>"} {
				require.NotContains(t, shown, markup)
			}
		})

		deployMatrixFile := func(regions ...string) github.WorkflowFiles {
			return github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c", Content: "name: Deploy\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  deploy:\n    needs: build\n    strategy:\n      matrix:\n        region: [" + strings.Join(regions, ", ") + "]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}
		}

		t.Run("the details of a box of jobs have one row for each of its jobs in the order of the run, with the icon of its state, its name as a link to the job on GitHub, its matrix values, its environment, its start as a time of the board, its wait for a runner from the creation time that the store keeps, and its run time", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(6*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(time.Minute)},
				{ID: 86201103, Name: "deploy (us)", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(2*time.Minute + 40*time.Second), EndedAt: started.Add(5*time.Minute + 40*time.Second)},
				{ID: 86201102, Name: "deploy (eu)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(time.Minute + 20*time.Second), EndedAt: started.Add(3*time.Minute + 20*time.Second)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, deployMatrixFile("eu", "us")))

			page := getAs(board, commitPath+"/jobs/86201102", viewer)

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, []string{
				"✗ deploy (us) ↗ us production 2026-11-20 09:16 UTC 1m 40s 3m 00s",
				"✓ deploy (eu) ↗ eu production 2026-11-20 09:15 UTC 20s 2m 00s",
			}, jobRowsOf(details))
			require.Equal(t, []shownTime{
				{datetime: "2026-11-20T09:16:43Z", text: "2026-11-20 09:16 UTC"},
				{datetime: "2026-11-20T09:15:23Z", text: "2026-11-20 09:15 UTC"},
			}, shownTimesOf(details))
			require.Subset(t, linksOf(details), []string{
				"deploy (us) ↗ → https://github.com/octo-org/payments/actions/runs/30433701/job/86201103",
				"deploy (eu) ↗ → https://github.com/octo-org/payments/actions/runs/30433701/job/86201102",
			})
		})

		t.Run("a job with no matrix values or no environment shows – there, a job that has not started, a skipped job and a job with no start time show – for the start, a skipped job, a job with no creation time and a job that started before its creation show – for the wait, and the wait of a queued job and the run time of a job in progress count up", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				now := time.Now()
				deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", now.Add(-10*time.Minute), now.Add(-10*time.Minute)
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: now.Add(-10 * time.Minute), StartedAt: now.Add(-9 * time.Minute), EndedAt: now.Add(-8 * time.Minute)},
					{ID: 86201102, Name: "deploy (a)", Status: "queued", CreatedAt: now.Add(-40 * time.Second), StartedAt: now.Add(-40 * time.Second)},
					{ID: 86201103, Name: "deploy (b)", Status: "completed", Conclusion: "skipped", CreatedAt: now.Add(-7 * time.Minute), StartedAt: now.Add(-7 * time.Minute), EndedAt: now.Add(-7 * time.Minute)},
					{ID: 86201104, Name: "deploy (c)", Status: "completed", Conclusion: "success", StartedAt: now.Add(-6 * time.Minute), EndedAt: now.Add(-5 * time.Minute)},
					{ID: 86201105, Name: "deploy (d)", Status: "completed", Conclusion: "success", CreatedAt: now.Add(-4 * time.Minute), StartedAt: now.Add(-5 * time.Minute), EndedAt: now.Add(-3 * time.Minute)},
					{ID: 86201106, Name: "deploy (e)", Status: "in_progress", CreatedAt: now.Add(-50 * time.Second), StartedAt: now.Add(-30 * time.Second)},
					{ID: 86201107, Name: "deploy (f)", Status: "completed", Conclusion: "cancelled", CreatedAt: now.Add(-2 * time.Minute)},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, deployMatrixFile("a", "b", "c", "d", "e", "f")))

				ofBuild := partOf(t, getAs(board, commitPath+"/jobs/86201101", viewer).Body.String(), "details")
				ofDeploy := partOf(t, getAs(board, commitPath+"/jobs/86201102", viewer).Body.String(), "details")

				require.Equal(t, []string{"✓ build ↗ – – 1999-12-31 23:51 UTC 1m 00s 1m 00s"}, jobRowsOf(ofBuild))
				require.Equal(t, []string{
					"○ deploy (a) ↗ a production – 40s queued",
					"– deploy (b) ↗ b production – – skipped",
					"✓ deploy (c) ↗ c production 1999-12-31 23:54 UTC – 1m 00s",
					"✓ deploy (d) ↗ d production 1999-12-31 23:55 UTC – 2m 00s",
					"● deploy (e) ↗ e production 1999-12-31 23:59 UTC 20s 30s",
					"⊘ deploy (f) ↗ f production – – 0s",
				}, jobRowsOf(ofDeploy))
				require.Equal(t, []countedDuration{{seconds: 40, text: "40s"}, {seconds: 30, text: "30s"}}, countedDurationsOf(t, ofDeploy))
				require.Empty(t, countedDurationsOf(t, ofBuild))
			})
		})

		t.Run("each name, matrix value and environment in the rows of the jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>deploy</i> <b>eu</b>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c", Content: "on: push\njobs:\n  deploy:\n    name: \"<i>deploy</i> ${{ matrix.region }}\"\n    strategy:\n      matrix:\n        region: [\"<b>eu</b>\"]\n    environment: \"<u>prod</u>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := getAs(board, commitPath+"/jobs/86201101", viewer)

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, []string{"✓ <i>deploy</i> <b>eu</b> ↗ <b>eu</b> <u>prod</u> – – 0s"}, jobRowsOf(details))
			for _, markup := range []string{"<i>deploy</i>", "<b>eu</b>", "<u>prod</u>"} {
				require.NotContains(t, details, markup)
			}
		})

		t.Run("a job whose workflow file names no environment shows the environment of its deployment in its row", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "call-deploy / netlify-deploy", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c", Content: "on: push\njobs:\n  call-deploy:\n    uses: ./.github/workflows/netlify.yml\n    with:\n      environment: production\n"},
			}))
			ofReusableJob := deployed(1801, "production", retry.SHA, "inactive")
			ofReusableJob.JobID = 86201101
			keepDeployments(t, opened, ofReusableJob)

			page := getAs(board, commitPath+"/jobs/86201101", viewer)

			require.Equal(t, []string{"✓ call-deploy / netlify-deploy ↗ – production – – 0s"}, jobRowsOf(partOf(t, page.Body.String(), "details")))
		})
	})

	t.Run("updates", func(t *testing.T) {
		const paymentsPath = "/repositories/octo-org/payments"
		parts := []string{"token-problem", "commits", "commit-header", "graph", "timeline", "details", "other-runs", "follow"}
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}

		t.Run("the page of a commit follows the updates of its repository, and on each update fetches the page of that commit, in place of a fetch in progress, and swaps the token problem of gh, the list, the header, the graph, the timeline, the details, the other runs and the follow, which the fetched page holds once each", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := getAs(board, paymentsPath+"/commits/"+addRetry.SHA, viewer).Body.String()

			require.Equal(t, follow{extension: "sse", stream: paymentsPath + "/updates", fetch: paymentsPath + "/commits/" + addRetry.SHA, trigger: "sse:update", sync: "this:replace", swap: "none", parts: "#token-problem,#commits,#commit-header,#graph,#timeline,#details,#other-runs,#follow"}, followOf(t, page))
			fetched := getAs(board, followOf(t, page).fetch, viewer)
			require.Equal(t, http.StatusOK, fetched.Code)
			for _, part := range parts {
				require.Equal(t, 1, strings.Count(page, `id="`+part+`"`), part)
				require.Equal(t, 1, strings.Count(fetched.Body.String(), `id="`+part+`"`), part)
			}
		})

		t.Run("the page of a repository fetches the page of the commit that it selects, so a new push shows at the top of the list and the selected commit and its marked row stay", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			page := getAs(board, paymentsPath, viewer).Body.String()
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433702, "CI", "push", "queued", "")}, nil))

			fetched := getAs(board, followOf(t, page).fetch, viewer).Body.String()

			require.Equal(t, paymentsPath+"/commits/"+addRetry.SHA, followOf(t, page).fetch)
			requireInOrder(t, partOf(t, fetched, "commits"), "Log the retry of the payment client", "Add a retry to the payment client")
			require.Equal(t, []string{"3f2a1c9"}, markedRows(fetched))
			require.Contains(t, textOf(partOf(t, fetched, "commit-header")), "Add a retry to the payment client")
		})

		t.Run("the header that each update swaps lists the environment of a deploy job that ended with success after the page loaded", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			started := addRetry.CommittedAt
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.CreatedAt, deploy.StartedAt = started, started.Add(10*time.Second)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "call-deploy / netlify-deploy", Status: "in_progress", StartedAt: deploy.StartedAt}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))
			ofReusableJob := deployed(1801, "production", addRetry.SHA, "in_progress")
			ofReusableJob.JobID = 86201101
			keepDeployments(t, opened, ofReusableJob)
			page := getAs(board, paymentsPath+"/commits/"+addRetry.SHA, viewer).Body.String()
			require.NotContains(t, textOf(partOf(t, page, "commit-header")), "Live after")

			deploy.Status, deploy.Conclusion, deploy.EndedAt = "completed", "success", started.Add(4*time.Minute+10*time.Second)
			deploy.Jobs[0].Status, deploy.Jobs[0].Conclusion, deploy.Jobs[0].EndedAt = "completed", "success", deploy.EndedAt
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			fetched := getAs(board, followOf(t, page).fetch, viewer).Body.String()

			require.Contains(t, followOf(t, page).parts, "#commit-header")
			require.Contains(t, textOf(partOf(t, fetched, "commit-header")), "Live after production 4m 10s")
		})

		t.Run("the page of a repository with no commit fetches the page of the repository, so the first push shows selected, and the follow that comes with it fetches the page of that commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			page := getAs(board, paymentsPath, viewer).Body.String()
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "queued", "")}, nil))

			fetched := getAs(board, followOf(t, page).fetch, viewer).Body.String()

			require.Equal(t, paymentsPath, followOf(t, page).fetch)
			require.Equal(t, []string{"3f2a1c9"}, markedRows(fetched))
			require.Contains(t, textOf(partOf(t, fetched, "commit-header")), "Add a retry to the payment client")
			require.NotEmpty(t, graphOf(partOf(t, fetched, "graph")))
			require.Equal(t, paymentsPath+"/commits/"+addRetry.SHA, followOf(t, fetched).fetch)
			for _, part := range parts {
				require.Equal(t, 1, strings.Count(page, `id="`+part+`"`), part)
			}
		})

		t.Run("the zoom controls and the frame stand outside the parts that an update swaps, so the zoom and the scroll of the graph stay", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := getAs(board, paymentsPath, viewer).Body.String()

			require.Regexp(t, `(?s)<div class="zoomable">\s*<div class="graph-controls"><fieldset class="zoom">.*?</fieldset>.*?</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, page)
			for _, part := range parts {
				require.NotContains(t, partOf(t, page, part), `name="zoom"`, part)
				require.NotContains(t, partOf(t, page, part), `class="frame"`, part)
			}
			require.NotEmpty(t, graphOf(partOf(t, page, "graph")))
		})

		t.Run("the switch Show how links are found stands outside the parts that an update swaps, so an update keeps it on", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := getAs(board, paymentsPath, viewer).Body.String()

			switches := switchesOf(page)
			require.Len(t, switches, 1)
			require.Regexp(t, `(?s)<div class="zoomable">\s*<div class="graph-controls">.*?<input type="checkbox" id="`+regexp.QuoteMeta(switches[0].id)+`">.*?</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, page)
			for _, part := range parts {
				require.Empty(t, switchesOf(partOf(t, page, part)), part)
				require.NotContains(t, partOf(t, page, part), `id="`+switches[0].id+`"`, part)
			}
		})

		t.Run("a selected commit with no run has the zoom controls and the frame on the page with fit on, hidden while there is no graph, so its first run shows its graph fitted", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := getAs(board, paymentsPath, viewer).Body.String()

			require.Contains(t, textOf(partOf(t, page, "commit-header")), "GitHub has no workflow run for this commit.")
			require.Empty(t, graphOf(page))
			require.Equal(t, radioControl{id: "zoom-fit", label: "Fit", on: true}, radioControlsOf(page, "zoom")[0])
			require.Contains(t, page, `.zoomable:not(:has(.graph)) { display: none; }`)
		})

		t.Run("the controls Show stand outside the parts that an update swaps, so an update keeps the choice of the graph or the timeline", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := getAs(board, paymentsPath, viewer).Body.String()

			require.Len(t, radioControlsOf(page, "show"), 2)
			for _, part := range parts {
				require.Empty(t, radioControlsOf(partOf(t, page, part), "show"), part)
			}
			require.NotEmpty(t, timelineRowsOf(t, partOf(t, page, "timeline")))
		})

		t.Run("a selected commit with no run has the controls Show on the page with Graph on, hidden while there is no graph, so its first run shows the graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := getAs(board, paymentsPath, viewer).Body.String()

			require.Empty(t, graphOf(page))
			require.Equal(t, radioControl{id: "show-graph", label: "Graph", on: true}, radioControlsOf(page, "show")[0])
			require.Contains(t, page, `.graph-or-timeline:not(:has(.graph)) .show { display: none; }`)
		})

		t.Run("htmx runs no expression of an attribute and no script of a swapped part, sends requests only to the board, keeps no copy of the page in the storage of the browser, and swaps only an answer of 200", func(t *testing.T) {
			board, viewer := boardWithPayments(t, t.TempDir())

			page := getAs(board, paymentsPath, viewer).Body.String()

			found := regexp.MustCompile(`<meta name="htmx-config" content='([^']*)'>`).FindStringSubmatch(page)
			require.Len(t, found, 2)
			var settings map[string]any
			require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(found[1])), &settings))
			require.Equal(t, map[string]any{
				"allowEval":              false,
				"allowScriptTags":        false,
				"selfRequestsOnly":       true,
				"historyEnabled":         false,
				"historyCacheSize":       float64(0),
				"refreshOnHistoryMiss":   false,
				"includeIndicatorStyles": false,
				"responseHandling":       []any{map[string]any{"code": "200", "swap": true}, map[string]any{"code": ".*", "swap": false}},
			}, settings)
		})

		t.Run("the page loads htmx, its SSE extension and the script of the board, in that order", func(t *testing.T) {
			board, viewer := boardWithPayments(t, t.TempDir())

			page := getAs(board, paymentsPath, viewer).Body.String()

			var names []string
			for _, found := range regexp.MustCompile(`<script src="/scripts/[0-9a-f]+/([^"]+)" defer></script>`).FindAllStringSubmatch(page, -1) {
				names = append(names, found[1])
			}
			require.Equal(t, []string{"htmx.min.js", "htmx-ext-sse.min.js", "board.js"}, names)
		})

		t.Run("the page has a note of a lost connection, hidden until the connection drops, that asks the viewer to reload the page", func(t *testing.T) {
			board, viewer := boardWithPayments(t, t.TempDir())

			page := getAs(board, paymentsPath, viewer).Body.String()

			note := regexp.MustCompile(`<p id="connection-lost"[^>]*>([^<]*)</p>`).FindStringSubmatch(page)
			require.Len(t, note, 2)
			require.Contains(t, note[0], " hidden")
			require.Contains(t, note[1], "reload the page: after a restart of the board, a reload signs you in again")
		})

		t.Run("a page with a message follows no updates", func(t *testing.T) {
			board, viewer := boardWithPayments(t, t.TempDir())

			page := getAs(board, paymentsPath+"/commits/"+addRetry.SHA, viewer)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.NotContains(t, page.Body.String(), "sse-connect")
			require.NotContains(t, page.Body.String(), "hx-get")
		})
	})

	t.Run("scripts", func(t *testing.T) {
		pages := map[string]string{
			"the page of a repository": "/repositories/octo-org/payments",
			"the page of a commit":     "/repositories/octo-org/payments/commits/" + addRetry.SHA,
		}
		for name, path := range pages {
			t.Run(name+" loads the script of the board from the board's own address, has no inline script, and gets the policy that allows only the scripts of the board's own address and connections to it", func(t *testing.T) {
				dataFolder := t.TempDir()
				board, viewer := boardWithPayments(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

				page := getAs(board, path, viewer)

				body := page.Body.String()
				require.Equal(t, http.StatusOK, page.Code)
				require.Regexp(t, `^/scripts/[0-9a-f]+/board\.js$`, scriptPathOf(t, body, "board.js"))
				require.Equal(t, scriptElementCount(body), boardScriptCount(body))
				require.Equal(t, []string{"base-uri 'none'", "connect-src 'self'", "default-src 'none'", "frame-ancestors 'none'", "script-src 'self'", "style-src 'unsafe-inline'"}, directivesOf(page.Header().Get("Content-Security-Policy")))
			})
		}
	})
}

type follow struct {
	extension string
	stream    string
	fetch     string
	trigger   string
	sync      string
	swap      string
	parts     string
}

func followOf(t *testing.T, page string) follow {
	attributes := func(tag string) map[string]string {
		found := map[string]string{}
		for _, attribute := range regexp.MustCompile(`([a-z-]+)="([^"]*)"`).FindAllStringSubmatch(tag, -1) {
			found[attribute[1]] = html.UnescapeString(attribute[2])
		}
		return found
	}
	stream := regexp.MustCompile(`<[a-z]+ [^>]*sse-connect="[^"]*"[^>]*>`).FindString(page)
	fetch := regexp.MustCompile(`<[a-z]+ [^>]*hx-get="[^"]*"[^>]*>`).FindString(page)
	require.NotEmpty(t, stream, "the page follows no stream")
	require.NotEmpty(t, fetch, "the page fetches nothing")
	return follow{
		extension: attributes(stream)["hx-ext"],
		stream:    attributes(stream)["sse-connect"],
		fetch:     attributes(fetch)["hx-get"],
		trigger:   attributes(fetch)["hx-trigger"],
		sync:      attributes(fetch)["hx-sync"],
		swap:      attributes(fetch)["hx-swap"],
		parts:     attributes(fetch)["hx-select-oob"],
	}
}

func partOf(t *testing.T, page, id string) string {
	start := regexp.MustCompile(`<([a-z]+) [^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindStringSubmatchIndex(page)
	require.NotNil(t, start, "the page has no part "+id)
	tag := page[start[2]:start[3]]
	depth := 0
	for _, found := range regexp.MustCompile(`</?`+tag+`[ >]`).FindAllStringIndex(page[start[0]:], -1) {
		if page[start[0]+found[0]+1] == '/' {
			depth--
		} else {
			depth++
		}
		if depth == 0 {
			return page[start[0] : start[0]+found[1]]
		}
	}
	require.Fail(t, "the part "+id+" does not end")
	return ""
}

type countedDuration struct {
	seconds int
	text    string
}

func countedDurationsOf(t *testing.T, page string) []countedDuration {
	var counted []countedDuration
	for _, found := range regexp.MustCompile(`<[^>]* data-seconds="(\d+)"[^>]*>([^<]*)<`).FindAllStringSubmatch(page, -1) {
		seconds, err := strconv.Atoi(found[1])
		require.NoError(t, err)
		counted = append(counted, countedDuration{seconds: seconds, text: found[2]})
	}
	return counted
}

type shownTime struct {
	datetime string
	text     string
}

func shownTimesOf(page string) []shownTime {
	var times []shownTime
	for _, found := range regexp.MustCompile(`<time[^>]* datetime="([^"]*)"[^>]*>([^<]*)</time>`).FindAllStringSubmatch(page, -1) {
		times = append(times, shownTime{datetime: found[1], text: found[2]})
	}
	return times
}

func scriptPathOf(t *testing.T, page, file string) string {
	for _, found := range regexp.MustCompile(`<script src="([^"]*)" defer></script>`).FindAllStringSubmatch(page, -1) {
		if strings.HasSuffix(found[1], "/"+file) {
			return found[1]
		}
	}
	require.Fail(t, "the page loads no script "+file, page)
	return ""
}

func scriptElementCount(page string) int {
	return strings.Count(page, "<script")
}

func boardScriptCount(page string) int {
	return len(regexp.MustCompile(`<script src="/scripts/[^"]+" defer></script>`).FindAllString(page, -1))
}

func directivesOf(policy string) []string {
	var directives []string
	for directive := range strings.SplitSeq(policy, ";") {
		directives = append(directives, strings.TrimSpace(directive))
	}
	slices.Sort(directives)
	return directives
}

func keepNumberedCommits(t *testing.T, opened *store.Store, repository github.Repository, count int) []pipeline.Commit {
	var commits []pipeline.Commit
	firstAt := time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(count+10) * time.Minute)
	for n := 1; n <= count; n++ {
		commit := pipeline.Commit{SHA: fmt.Sprintf("%07x%033d", n, n), Subject: fmt.Sprintf("Change %02d", n), CommittedAt: firstAt.Add(time.Duration(n) * time.Minute)}
		if n > 1 {
			commit.Parents = []string{commits[n-2].SHA}
		}
		require.NoError(t, opened.KeepCommit(context.Background(), repository.ID, commit, nil, nil))
		commits = append(commits, commit)
	}
	return commits
}

func boardWithPayments(t *testing.T, dataFolder string) (*server.Server, *http.Cookie) {
	gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
	board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
	installRepositories(t, storeIn(t, dataFolder), github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"})
	return board, signIn(t, board, "a1b2c3")
}

func iconTexts(page string) []string {
	var texts []string
	for _, shown := range regexp.MustCompile(`aria-label="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		texts = append(texts, shown[1])
	}
	return texts
}

func iconsByText(page string) map[string]string {
	icons := map[string]string{}
	for _, shown := range regexp.MustCompile(`aria-label="([^"]*)"[^>]*>([^<]*)<`).FindAllStringSubmatch(page, -1) {
		icons[shown[1]] = shown[2]
	}
	return icons
}

func runOf(id int64, workflowName, event, status, conclusion string) pipeline.Run {
	return pipeline.Run{ID: id, WorkflowName: workflowName, Event: event, Status: status, Conclusion: conclusion, Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/" + strconv.FormatInt(id, 10)}
}

type radioControl struct {
	id    string
	label string
	on    bool
}

func radioControlsOf(page, name string) []radioControl {
	var controls []radioControl
	for _, control := range regexp.MustCompile(`<input type="radio" name="`+regexp.QuoteMeta(name)+`" id="([^"]+)"( checked)?><label for="([^"]+)">([^<]*)</label>`).FindAllStringSubmatch(page, -1) {
		if control[1] != control[3] {
			continue
		}
		controls = append(controls, radioControl{id: control[1], label: html.UnescapeString(control[4]), on: control[2] != ""})
	}
	return controls
}

func elementOf(t *testing.T, page, attribute string) string {
	start := regexp.MustCompile(`<([a-z]+) [^>]*` + regexp.QuoteMeta(attribute) + `[^>]*>`).FindStringSubmatchIndex(page)
	require.NotNil(t, start, "the page has no element with "+attribute)
	tag := page[start[2]:start[3]]
	depth := 0
	for _, found := range regexp.MustCompile(`</?`+tag+`[ >]`).FindAllStringIndex(page[start[0]:], -1) {
		if page[start[0]+found[0]+1] == '/' {
			depth--
		} else {
			depth++
		}
		if depth == 0 {
			return page[start[0] : start[0]+found[1]]
		}
	}
	require.Fail(t, "the element with "+attribute+" does not end")
	return ""
}

type selectorEntry struct {
	name    string
	address string
	shown   bool
}

type branchSelector struct {
	shown   string
	entries []selectorEntry
}

func branchSelectorOf(t *testing.T, page string) branchSelector {
	part := partOf(t, page, "branch-selector")
	summary := regexp.MustCompile(`(?s)<summary>(.*?)</summary>`).FindStringSubmatch(part)
	require.Len(t, summary, 2)
	selector := branchSelector{shown: textOf(summary[1])}
	for _, found := range regexp.MustCompile(`<a href="([^"]*)"( aria-current="true")?>([^<]*)</a>`).FindAllStringSubmatch(part, -1) {
		selector.entries = append(selector.entries, selectorEntry{name: html.UnescapeString(found[3]), address: html.UnescapeString(found[1]), shown: found[2] != ""})
	}
	return selector
}

func linkAddresses(page string) []string {
	var addresses []string
	for _, link := range regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		addresses = append(addresses, html.UnescapeString(link[1]))
	}
	return addresses
}

func markedRows(page string) []string {
	var shortSHAs []string
	for _, row := range regexp.MustCompile(`<li[^>]*aria-current="true"[^>]*>\s*<div class="top"><span class="sha">([^<]*)<`).FindAllStringSubmatch(page, -1) {
		shortSHAs = append(shortSHAs, row[1])
	}
	return shortSHAs
}

func markedBoxes(graph string) []string {
	var titles []string
	for _, box := range regexp.MustCompile(`(<a [^>]*>)?<g class="(?:run|job)[^"]*" transform="[^"]*"><title>([^<]*)</title><rect class="box"[^>]*/>(<a [^>]*>)?`).FindAllStringSubmatch(graph, -1) {
		if strings.Contains(box[1]+box[3], `aria-current="true"`) {
			titles = append(titles, strings.Split(html.UnescapeString(box[2]), "\n")[0])
		}
	}
	return titles
}

func runBoxAddresses(graph string) []string {
	var addresses []string
	for _, box := range regexp.MustCompile(`<a href="([^"]*)"[^>]*><g class="run `).FindAllStringSubmatch(graph, -1) {
		addresses = append(addresses, html.UnescapeString(box[1]))
	}
	return addresses
}

type gitHubLink struct {
	address string
	title   string
	box     drawnBox
}

func gitHubLinksOf(t *testing.T, graph string) []gitHubLink {
	number := func(text string) int {
		value, err := strconv.Atoi(text)
		require.NoError(t, err)
		return value
	}
	var links []gitHubLink
	for _, link := range regexp.MustCompile(`<a class="github-link" href="([^"]*)"><title>([^<]*)</title><g transform="translate\((\d+),(\d+)\) translate\((\d+),0\)"><rect class="hit" x="(-?\d+)" y="(-?\d+)" width="(\d+)" height="(\d+)"`).FindAllStringSubmatch(graph, -1) {
		links = append(links, gitHubLink{
			address: html.UnescapeString(link[1]),
			title:   html.UnescapeString(link[2]),
			box:     drawnBox{x: number(link[3]) + number(link[5]) + number(link[6]), y: number(link[4]) + number(link[7]), width: number(link[8]), height: number(link[9])},
		})
	}
	return links
}

func jobRowsOf(details string) []string {
	var rows []string
	for _, row := range regexp.MustCompile(`(?s)<tr>(.*?)</tr>`).FindAllStringSubmatch(regexp.MustCompile(`(?s)<tbody>.*?</tbody>`).FindString(details), -1) {
		rows = append(rows, textOf(row[1]))
	}
	return rows
}

func linksOf(part string) []string {
	var links []string
	for _, link := range regexp.MustCompile(`(?s)<a [^>]*href="([^"]*)"[^>]*>(.*?)</a>`).FindAllStringSubmatch(part, -1) {
		links = append(links, textOf(link[2])+" → "+html.UnescapeString(link[1]))
	}
	return links
}

func liveChipsOf(rows string) []string {
	var chips []string
	for _, row := range regexp.MustCompile(`(?s)<li.*?</li>`).FindAllString(rows, -1) {
		chip := regexp.MustCompile(`>(Live[^<]*)<`).FindStringSubmatch(row)
		if chip == nil {
			chips = append(chips, "")
			continue
		}
		chips = append(chips, chip[1])
	}
	return chips
}

func textOf(page string) string {
	withoutStyle := regexp.MustCompile(`(?s)<style>.*?</style>`).ReplaceAllString(page, " ")
	withoutTags := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(withoutStyle, " ")
	return strings.Join(strings.Fields(html.UnescapeString(withoutTags)), " ")
}

func rowsOf(page string) string {
	return regexp.MustCompile(`(?s)<section class="commits"[^>]*>.*?</section>`).FindString(page)
}

func otherRunsOf(page string) string {
	return regexp.MustCompile(`(?s)<ul class="other-runs">.*?</ul>`).FindString(page)
}

func graphOf(page string) string {
	return regexp.MustCompile(`(?s)<svg class="graph".*?</svg>`).FindString(page)
}

func visibleTextOf(part string) string {
	withoutSwitchOnTexts := regexp.MustCompile(`(?s)<text class="(?:link-label|key-line)".*?</text>`).ReplaceAllString(part, " ")
	return textOf(regexp.MustCompile(`(?s)<title>.*?</title>`).ReplaceAllString(withoutSwitchOnTexts, " "))
}

func jobBoxTextsWithSwitchOn(graph string) []string {
	return jobBoxTextsWithout(graph, "switch-off")
}

func jobBoxTextsWithSwitchOff(graph string) []string {
	return jobBoxTextsWithout(graph, "key-line")
}

func jobBoxTextsWithout(graph, hiddenClass string) []string {
	var boxes []string
	for _, box := range regexp.MustCompile(`(?s)<g class="job[ "].*?</g>`).FindAllString(graph, -1) {
		var texts []string
		for _, text := range regexp.MustCompile(`(?s)<text class="([^"]*)"[^>]*>(.*?)</text>`).FindAllStringSubmatch(box, -1) {
			classes := strings.Fields(text[1])
			if slices.Contains(classes, hiddenClass) {
				continue
			}
			texts = append(texts, textOf(text[2]))
		}
		boxes = append(boxes, strings.Join(texts, " "))
	}
	return boxes
}

type switchControl struct {
	id    string
	label string
	on    bool
}

func switchesOf(page string) []switchControl {
	var switches []switchControl
	for _, control := range regexp.MustCompile(`<input type="checkbox" id="([^"]+)"( checked)?><label for="([^"]+)">([^<]*)</label>`).FindAllStringSubmatch(page, -1) {
		if control[1] != control[3] {
			continue
		}
		switches = append(switches, switchControl{id: control[1], label: html.UnescapeString(control[4]), on: control[2] != ""})
	}
	return switches
}

func titlesOf(part string) []string {
	var titles []string
	for _, title := range regexp.MustCompile(`<title>([^<]*)</title>`).FindAllStringSubmatch(part, -1) {
		titles = append(titles, strings.Split(html.UnescapeString(title[1]), "\n")...)
	}
	return titles
}

type drawnBox struct {
	x, y, width, height int
}

func (b drawnBox) inside(outer drawnBox) bool {
	return b.x >= outer.x && b.y >= outer.y && b.x+b.width <= outer.x+outer.width && b.y+b.height <= outer.y+outer.height
}

func (b drawnBox) apart(other drawnBox) bool {
	return b.x+b.width <= other.x || other.x+other.width <= b.x || b.y+b.height <= other.y || other.y+other.height <= b.y
}

type drawnRun struct {
	box   drawnBox
	jobs  []drawnBox
	icons [][]drawnBox
}

func (r drawnRun) jobColumns() []int {
	var xs []int
	for _, job := range r.jobs {
		if !slices.Contains(xs, job.x) {
			xs = append(xs, job.x)
		}
	}
	slices.Sort(xs)
	var columns []int
	for _, job := range r.jobs {
		columns = append(columns, slices.Index(xs, job.x))
	}
	return columns
}

type drawnLine struct {
	fromX, fromY, toX, toY int
	dashed                 bool
	label                  string
	labelLines             []string
	labelX, labelY         int
}

type drawing struct {
	width, height int
	starts        []drawnBox
	runs          []drawnRun
	lines         []drawnLine
}

func (d drawing) labeledLineEnds() []string {
	var labeled []string
	for i, ends := range d.lineEnds() {
		labeled = append(labeled, ends+": "+d.lines[i].label)
	}
	return labeled
}

func (d drawing) boxes() []drawnBox {
	boxes := slices.Clone(d.starts)
	for _, run := range d.runs {
		boxes = append(boxes, run.box)
	}
	return boxes
}

func (d drawing) lineEnds() []string {
	var ends []string
	for _, line := range d.lines {
		from, to := "nothing", "nothing"
		for i, start := range d.starts {
			if line.fromX == start.x+start.width && line.fromY > start.y && line.fromY < start.y+start.height {
				from = fmt.Sprintf("start %d", i)
			}
		}
		for i, run := range d.runs {
			if line.fromX == run.box.x+run.box.width && line.fromY > run.box.y && line.fromY < run.box.y+run.box.height {
				from = fmt.Sprintf("run %d", i)
			}
			if line.toX == run.box.x && line.toY > run.box.y && line.toY < run.box.y+run.box.height {
				to = fmt.Sprintf("run %d", i)
			}
			for j, job := range run.jobs {
				if line.fromX == job.x+job.width && line.fromY > job.y && line.fromY < job.y+job.height {
					from = fmt.Sprintf("run %d job %d", i, j)
				}
				if line.toX == job.x && line.toY > job.y && line.toY < job.y+job.height {
					to = fmt.Sprintf("run %d job %d", i, j)
				}
			}
		}
		kind := "solid"
		if line.dashed {
			kind = "dashed"
		}
		ends = append(ends, from+" to "+to+", "+kind)
	}
	return ends
}

func drawingOf(t *testing.T, graph string) drawing {
	t.Helper()
	number := func(text string) int {
		value, err := strconv.Atoi(text)
		require.NoError(t, err)
		return value
	}
	var drawn drawing
	size := regexp.MustCompile(`viewBox="0 0 (\d+) (\d+)"`).FindStringSubmatch(graph)
	require.Len(t, size, 3)
	drawn.width, drawn.height = number(size[1]), number(size[2])
	for _, box := range regexp.MustCompile(`<g class="([a-z-]+)[^"]*" transform="translate\((\d+),(\d+)\)"><title>[^<]*</title><rect class="(?:box|hit)" width="(\d+)" height="(\d+)"`).FindAllStringSubmatch(graph, -1) {
		place := drawnBox{x: number(box[2]), y: number(box[3]), width: number(box[4]), height: number(box[5])}
		switch box[1] {
		case "start":
			drawn.starts = append(drawn.starts, place)
		case "run":
			drawn.runs = append(drawn.runs, drawnRun{box: place})
		case "job":
			run := &drawn.runs[len(drawn.runs)-1]
			run.jobs = append(run.jobs, place)
			run.icons = append(run.icons, nil)
		case "job-icon":
			run := &drawn.runs[len(drawn.runs)-1]
			run.icons[len(run.icons)-1] = append(run.icons[len(run.icons)-1], place)
		}
	}
	for _, line := range regexp.MustCompile(`<line class="line( dashed)?" x1="(\d+)" y1="(\d+)" x2="(\d+)" y2="(\d+)"/>(?:<text class="link-label" x="(\d+)" y="(\d+)"[^>]*>(.*?)</text>)?`).FindAllStringSubmatch(graph, -1) {
		drawnLine := drawnLine{fromX: number(line[2]), fromY: number(line[3]), toX: number(line[4]), toY: number(line[5]), dashed: line[1] != ""}
		if line[6] != "" {
			drawnLine.label, drawnLine.labelX, drawnLine.labelY = textOf(line[8]), number(line[6]), number(line[7])
			for _, labelLine := range regexp.MustCompile(`<tspan[^>]*>([^<]*)</tspan>`).FindAllStringSubmatch(line[8], -1) {
				drawnLine.labelLines = append(drawnLine.labelLines, html.UnescapeString(labelLine[1]))
			}
		}
		drawn.lines = append(drawn.lines, drawnLine)
	}
	return drawn
}

type timelineRow struct {
	kind        string
	title       string
	name        string
	text        string
	waitPart    *timelinePart
	runPart     *timelinePart
	reachedChip *timelineChip
}

type timelinePart struct {
	class string
	left  float64
	width float64
	title string
}

type timelineChip struct {
	text      string
	left      float64
	maxWidth  float64
	beforeEnd bool
}

func timelineRowsOf(t *testing.T, page string) []timelineRow {
	var rows []timelineRow
	for _, row := range regexp.MustCompile(`(?s)<div class="row (run|job)-row" title="([^"]*)">(.*?)</div>`).FindAllStringSubmatch(partOf(t, page, "timeline"), -1) {
		shown := timelineRow{kind: row[1], title: html.UnescapeString(row[2]), text: textOf(row[3])}
		if name := regexp.MustCompile(`<span class="name"><span class="[a-z-]+">[^<]*</span> ([^<]*)</span>`).FindStringSubmatch(row[3]); name != nil {
			shown.name = html.UnescapeString(name[1])
		}
		if part := regexp.MustCompile(`<span class="wait-part" style="left: ([0-9.]+)%; width: ([0-9.]+)%" title="([^"]*)"></span>`).FindStringSubmatch(row[3]); part != nil {
			shown.waitPart = &timelinePart{left: percentIn(t, part[1]), width: percentIn(t, part[2]), title: html.UnescapeString(part[3])}
		}
		if part := regexp.MustCompile(`<span class="run-part ([a-z-]+)" style="left: ([0-9.]+)%; width: ([0-9.]+)%" title="([^"]*)"></span>`).FindStringSubmatch(row[3]); part != nil {
			shown.runPart = &timelinePart{class: part[1], left: percentIn(t, part[2]), width: percentIn(t, part[3]), title: html.UnescapeString(part[4])}
		}
		if chip := regexp.MustCompile(`<span class="chip live( before-end)?" style="left: ([0-9.]+)%; max-width: calc\(([0-9.]+)% - 6px\)" title="[^"]*">([^<]*)</span>`).FindStringSubmatch(row[3]); chip != nil {
			shown.reachedChip = &timelineChip{text: html.UnescapeString(chip[4]), left: percentIn(t, chip[2]), maxWidth: percentIn(t, chip[3]), beforeEnd: chip[1] != ""}
		}
		rows = append(rows, shown)
	}
	return rows
}

func reachedChipsOf(rows []timelineRow) []string {
	var chips []string
	for _, row := range rows {
		if row.reachedChip == nil {
			chips = append(chips, row.title+": no chip")
			continue
		}
		chips = append(chips, row.title+": "+row.reachedChip.text)
	}
	return chips
}

func rowTextsOf(rows []timelineRow) []string {
	var texts []string
	for _, row := range rows {
		texts = append(texts, row.kind+": "+row.text)
	}
	return texts
}

func runPartsOf(rows []timelineRow) []string {
	var parts []string
	for _, row := range rows {
		if row.runPart == nil {
			parts = append(parts, row.title+": no run part")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s %.1f–%.1f", row.title, row.runPart.class, row.runPart.left, row.runPart.left+row.runPart.width))
	}
	return parts
}

func waitPartsOf(rows []timelineRow) []string {
	var parts []string
	for _, row := range rows {
		if row.waitPart == nil {
			parts = append(parts, row.title+": no wait part")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %.1f–%.1f, %s", row.title, row.waitPart.left, row.waitPart.left+row.waitPart.width, row.waitPart.title))
	}
	return parts
}

type timelineTick struct {
	text string
	left float64
}

func ticksOf(t *testing.T, timeline string) []timelineTick {
	var ticks []timelineTick
	for _, tick := range regexp.MustCompile(`<span class="tick" style="left: ([0-9.]+)%">([^<]*)</span>`).FindAllStringSubmatch(timeline, -1) {
		ticks = append(ticks, timelineTick{text: html.UnescapeString(tick[2]), left: percentIn(t, tick[1])})
	}
	return ticks
}

func percentIn(t *testing.T, text string) float64 {
	percent, err := strconv.ParseFloat(text, 64)
	require.NoError(t, err)
	return percent
}
