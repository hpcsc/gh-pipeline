//go:build unit

package server_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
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
	})

	t.Run("pushes", func(t *testing.T) {
		t.Run("lists the pushes to the default branch newest first, each with the short SHA, the subject and the time in UTC of its newest commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: time.Date(2026, 11, 20, 20, 16, 40, 0, time.FixedZone("AEDT", 11*60*60)), Parents: []string{addRetry.SHA}}
			merge := pipeline.Commit{SHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Subject: "Merge pull request #54 from octo-org/retry", CommittedAt: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), Parents: []string{logRetry.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(),
				"7a8b9c0", "2026-11-20 12:00 UTC", "Merge pull request #54 from octo-org/retry",
				"2c3d4e5", "2026-11-20 09:16 UTC", "Log the retry of the payment client",
				"3f2a1c9", "2026-11-20 09:14 UTC", "Add a retry to the payment client",
			)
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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, bumpGo, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, fixTypo, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, first, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}))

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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, bumpGo, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, inTheDays, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, beforeTheDays, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Bump the Go version", "+1 in push", "Start the payment client")
			require.Equal(t, 1, strings.Count(page.Body.String(), "in push"))
		})

		t.Run("a row has one icon for each run of the pipeline of its newest commit, with the name of the workflow and the state as its text, and the other runs on the SHA and the runs of its older commits get no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433704, "Review", "pull_request", "completed", "failure")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{
				runOf(30433701, "CI", "push", "completed", "success"),
				runOf(30433702, "Deploy", "workflow_run", "queued", ""),
				runOf(30433703, "Nightly", "schedule", "completed", "failure"),
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "+1 in push")
			require.Equal(t, []string{"CI: success", "Deploy: queued"}, iconTexts(page.Body.String()))
			require.NotContains(t, page.Body.String(), "Nightly")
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
			}))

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
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "No runs")
		})

		t.Run("a row whose commit has only other runs, such as a schedule run, shows that it has only other runs, and no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "Nightly", "schedule", "completed", "failure")}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "Only other runs on this SHA")
			require.NotContains(t, page.Body.String(), "No runs")
			require.Empty(t, iconTexts(page.Body.String()))
		})

		t.Run("each subject and workflow name shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			markup := addRetry
			markup.Subject = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, markup, []pipeline.Run{runOf(30433701, "<b>CI</b>", "push", "completed", "success")}))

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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			execute(t, asOperator(t, dataFolder), `ALTER TABLE jobs RENAME TO jobs_aside`)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository")
			require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
			requireLogged(t, log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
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
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "pull_request", "completed", "success")}))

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
			}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "PR #58", "Retry the refund client on a timeout")
			require.Equal(t, map[string]string{"CI: failure": "✗", "Lint: in progress": "●"}, iconsByText(page.Body.String()))
		})

		t.Run("a row whose head commit has no run shows that it has no runs, and a row whose head commit has only other runs shows that", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433703, "Review", "pull_request_review", "completed", "success")}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "PR #58", "No runs", "PR #56", "Only other runs on this SHA")
			require.Empty(t, iconTexts(page.Body.String()))
		})

		t.Run("the head commit of a pull request does not show as a push, and the pushes stay as they are without it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "Pushes to the default branch", "Add a retry to the payment client", "Start the payment client", "Open pull requests", "PR #58")
			require.NotContains(t, page.Body.String(), "Retry on a timeout")
		})

		t.Run("a repository whose pull requests are all merged shows no section of pull requests, and no merged pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetry.SHA}}))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Add a retry to the payment client")
			require.NotContains(t, page.Body.String(), "Open pull requests")
			require.NotContains(t, page.Body.String(), "PR #54")
			require.NotContains(t, page.Body.String(), "Add the first retry")
		})

		t.Run("a repository with open pull requests and no commit of the default branch shows that it holds no commit, and lists the pull requests", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			requireInOrder(t, page.Body.String(), "The board holds no commit of this repository yet", "Open pull requests", "PR #58")
		})

		t.Run("each title shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, viewer := boardWithPayments(t, dataFolder)
			markup := refundRetry
			markup.Title = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, markup, refundRetryHead, nil))

			page := getAs(board, "/repositories/octo-org/payments", viewer)

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.NotContains(t, page.Body.String(), "<script>")
		})

		failures := []struct {
			name   string
			change string
		}{
			{name: "the pull requests of the repository", change: `ALTER TABLE pull_requests RENAME TO pull_requests_aside`},
			{name: "the runs of a head commit", change: `ALTER TABLE jobs RENAME TO jobs_aside`},
		}
		for _, failure := range failures {
			t.Run("a store that cannot read "+failure.name+" shows a message and writes the error to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", paymentsOnly)
				board := boardAfterSetupWith(t, dataFolder, gitHub, log)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}))
				execute(t, asOperator(t, dataFolder), failure.change)

				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the pull requests of this repository")
				require.NotContains(t, page.Body.String(), "Retry the refund client on a timeout")
				requireLogged(t, log, `level=ERROR msg="the board cannot read the pull requests of a repository" repository=octo-org/payments`)
			})
		}
	})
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
