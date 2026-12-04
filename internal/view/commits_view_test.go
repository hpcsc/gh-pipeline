//go:build unit

package view_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/hpcsc/gh-pipeline/internal/view"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommitsView(t *testing.T) {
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
		t.Run("a viewer whose list holds the repository gets the page of the repository, which names it", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of it, also when the store holds commits of it, and a repository that does not exist gets the same answer", func(t *testing.T) {
			dataFolder := t.TempDir()
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", CommittedAt: addRetry.CommittedAt}, nil, nil))
			pages := newPages(t, dataFolder, viewersOf(payments))

			unreadable := get(pages, "/repositories/octo-org/ledger")
			missing := get(pages, "/repositories/octo-org/nosuch")

			require.Equal(t, http.StatusNotFound, unreadable.Code)
			require.Contains(t, unreadable.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, unreadable.Body.String(), "ledger")
			require.NotContains(t, unreadable.Body.String(), "Add the ledger of refunds")
			require.Equal(t, http.StatusNotFound, missing.Code)
			require.Equal(t, unreadable.Body.String(), missing.Body.String())
		})

		t.Run("a viewer who can read several repositories gets the page of the repository in the path, and not of another repository of the list", func(t *testing.T) {
			dataFolder := t.TempDir()
			api := github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "api"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, api, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), api.ID, addRetry, nil, nil))
			pages := newPages(t, dataFolder, viewersOf(api, payments))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
			require.Contains(t, page.Body.String(), "The board holds no commit of this repository yet")
			require.NotContains(t, page.Body.String(), "octo-org/api")
		})

		t.Run("a repository whose name is in the list under another owner gets 404", func(t *testing.T) {
			dotfiles := github.Repository{ID: 5123459000, InstallationID: 51234590, Owner: "octocat", Name: "dotfiles"}
			pages := newPages(t, t.TempDir(), viewersOf(payments, dotfiles))

			page := get(pages, "/repositories/octocat/payments")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
		})

		t.Run("the owner and the name match the list with no regard to case, and the page names the repository as the list does", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments))

			page := get(pages, "/repositories/Octo-Org/PAYMENTS")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
			require.NotContains(t, page.Body.String(), "PAYMENTS")
		})

		t.Run("a repository that changed its name on GitHub opens under its new name with the commits that the store keeps under its old name, because the page reads them by the ID in the viewer's list", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, github.Repository{ID: payments.ID, InstallationID: payments.InstallationID, Owner: "octo-org", Name: "payments-api"})
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			pages := newPages(t, dataFolder, viewersOf(payments))

			renamed := get(pages, "/repositories/octo-org/payments")
			oldName := get(pages, "/repositories/octo-org/payments-api")

			require.Equal(t, http.StatusOK, renamed.Code)
			require.Contains(t, renamed.Body.String(), "octo-org/payments")
			require.Contains(t, renamed.Body.String(), "Add a retry to the payment client")
			require.Equal(t, http.StatusNotFound, oldName.Code)
		})

		t.Run("a repository with no commit in the store shows that the board holds no commit of it yet", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "The board holds no commit of this repository yet")
		})

		t.Run("the page shows the login of the viewer and a button that signs out", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.header = view.ViewerHeader{Login: "octocat", SignOutAddress: "https://board.example.com/signout"}
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, page.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
			require.Contains(t, page.Body.String(), "Sign out")
		})

		t.Run("when the viewers answer the request themselves, the page adds nothing to their answer", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.answers = true
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "/signin", page.Header().Get("Location"))
			require.Equal(t, "asked to sign in", page.Body.String())
		})

		t.Run("a message of the viewers shows with the answer 502", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.message = "The board cannot read your repositories from GitHub: github.com answered 500: Server Error"
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
			require.NotContains(t, page.Body.String(), "The board holds no commit of this repository yet")
		})

		t.Run("a store that cannot read the commits of the repository shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			execute(t, asOperator(t, dataFolder), `ALTER TABLE commits RENAME TO commits_aside`)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository")
			require.NotContains(t, page.Body.String(), "The board holds no commit of this repository yet")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
		})

		for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments/commits/" + addRetry.SHA} {
			t.Run("the bar of the page "+path+" names the repository, links to the list of repositories, and has the tabs Commits, shown, and Environments", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

				page := get(pages, path).Body.String()

				bar := regexp.MustCompile(`(?s)<header class="bar">.*?</header>`).FindString(page)
				require.Equal(t, []string{"/", "https://board.example.com/repositories/octo-org/payments", "https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(bar))
				require.Equal(t, "gh-pipeline octo-org/payments Commits Environments", textOf(bar))
				require.Contains(t, bar, `<a class="tab" href="https://board.example.com/repositories/octo-org/payments" aria-current="page">Commits</a>`)
				require.Contains(t, bar, `<a class="tab" href="https://board.example.com/repositories/octo-org/payments/environments">Environments</a>`)
			})
		}

		for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments/commits/" + addRetry.SHA} {
			t.Run("with a problem of the reads from GitHub, the page "+path+" shows the note that the board cannot reach GitHub, with the time of the last successful read", func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), payments)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
				pages := newPages(t, dataFolder, viewersOf(payments), withReadProblem(github.ReadProblem{
					LastSuccessAt:  time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC),
					BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
				}))

				page := get(pages, path)

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, readProblemNote{
					text:  "The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.",
					times: []shownTime{{datetime: "2026-12-02T14:05:00Z", text: "2026-12-02 14:05 UTC"}},
				}, readProblemNoteOf(t, page.Body.String()))
			})
		}

		t.Run("with a problem and no successful read since the start of the board, the note gives the time of the start of the board", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, readProblemNote{
				text:  "The board cannot reach GitHub. The data is from before the start of the board at 2026-12-02 09:00 UTC.",
				times: []shownTime{{datetime: "2026-12-02T09:00:00Z", text: "2026-12-02 09:00 UTC"}},
			}, readProblemNoteOf(t, page.Body.String()))
		})

		t.Run("with a refusal of the rate limit, the page of a repository shows the note that a rate limit stops the reads until the time of the refusal, with the time of the last successful read", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{
				LastSuccessAt:  time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC),
				BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
				Refusal:        &github.RateLimitRefusal{Until: time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, readProblemNote{
				text:  "A rate limit stops the reads of the board from GitHub until 2026-12-02 15:00 UTC. The data is from 2026-12-02 14:05 UTC.",
				times: []shownTime{{datetime: "2026-12-02T15:00:00Z", text: "2026-12-02 15:00 UTC"}, {datetime: "2026-12-02T14:05:00Z", text: "2026-12-02 14:05 UTC"}},
			}, readProblemNoteOf(t, page.Body.String()))
		})

		t.Run("with a refusal of the rate limit and no successful read since the start of the board, the note of the refusal gives the time of the start of the board", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{
				BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
				Refusal:        &github.RateLimitRefusal{Until: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, readProblemNote{
				text:  "A rate limit stops the reads of the board from GitHub until 2026-12-02 10:00 UTC. The data is from before the start of the board at 2026-12-02 09:00 UTC.",
				times: []shownTime{{datetime: "2026-12-02T10:00:00Z", text: "2026-12-02 10:00 UTC"}, {datetime: "2026-12-02T09:00:00Z", text: "2026-12-02 09:00 UTC"}},
			}, readProblemNoteOf(t, page.Body.String()))
		})

		noProblem := map[string]func(*view.Config){
			"with no problem of the reads": func(config *view.Config) {
				config.ReadProblem = func() (github.ReadProblem, bool) { return github.ReadProblem{}, false }
			},
			"with a config that gives no problem of the reads": func(config *view.Config) { config.ReadProblem = nil },
		}
		for name, change := range noProblem {
			t.Run(name+", the page holds the note empty and hidden, so that an update can show it", func(t *testing.T) {
				pages := newPages(t, t.TempDir(), viewersOf(payments), change)

				page := get(pages, "/repositories/octo-org/payments")

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page.Body.String()))
			})
		}

		t.Run("a page with a message shows the note too, as it shows the token problem of gh", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.header = view.ViewerHeader{TokenProblem: "gh holds no token for github.com: run gh auth login --hostname github.com"}
			pages := newPages(t, t.TempDir(), viewers, withReadProblem(github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}))

			page := get(pages, "/repositories/octo-org/payments/commits/"+addRetry.SHA)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board holds no commit with this SHA in this repository.")
			require.Contains(t, textOf(partOf(t, page.Body.String(), "token-problem")), "gh holds no token for github.com")
			require.Equal(t, "The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.", readProblemNoteOf(t, page.Body.String()).text)
		})

		t.Run("with a problem, the page of a commit shows its runs and jobs at the state that the store holds, and differs from the page with no problem only in the note", func(t *testing.T) {
			dataFolder := t.TempDir()
			installRepositories(t, storeIn(t, dataFolder), payments)
			ci := runOf(30433701, "CI", "push", "completed", "failure")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = addRetry.CommittedAt, addRetry.CommittedAt.Add(5*time.Second), addRetry.CommittedAt.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: addRetry.CommittedAt.Add(3 * time.Minute)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: ci.StartedAt, EndedAt: ci.EndedAt},
			}
			deploy := runOf(30433702, "Deploy", "push", "completed", "skipped")
			deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = addRetry.CommittedAt.Add(10*time.Second), addRetry.CommittedAt.Add(15*time.Second), addRetry.CommittedAt.Add(20*time.Second)
			deploy.Jobs = []pipeline.Job{{ID: 86201103, Name: "production", Status: "completed", Conclusion: "skipped", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci, deploy}, nil))
			withProblem := newPages(t, dataFolder, viewersOf(payments), withReadProblem(github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}))
			withNoProblem := newPages(t, dataFolder, viewersOf(payments))

			shown := get(withProblem, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"/runs/30433701").Body.String()
			usual := get(withNoProblem, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"/runs/30433701").Body.String()

			requireInOrder(t, textOf(partOf(t, shown, "details")), "[failure] CI", "failure")
			requireInOrder(t, textOf(partOf(t, shown, "graph")), "build", "test", "production")
			require.Contains(t, textOf(partOf(t, shown, "commit-header")), "2 Runs 3 Jobs")
			require.Equal(t, strings.Replace(usual, partOf(t, usual, "read-problem"), "", 1), strings.Replace(shown, partOf(t, shown, "read-problem"), "", 1))
		})
	})

	t.Run("pushes", func(t *testing.T) {
		t.Run("lists the pushes to the default branch newest first, each with the short SHA, the subject and the time in UTC of its newest commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: time.Date(2026, 11, 20, 20, 16, 40, 0, time.FixedZone("AEDT", 11*60*60)), Parents: []string{addRetry.SHA}}
			merge := pipeline.Commit{SHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Subject: "Merge pull request #54 from octo-org/retry", CommittedAt: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), Parents: []string{logRetry.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, textOf(page.Body.String()),
				"7a8b9c0", "2026-11-20 12:00 UTC", "Merge pull request #54 from octo-org/retry",
				"2c3d4e5", "2026-11-20 09:16 UTC", "Log the retry of the payment client",
				"3f2a1c9", "2026-11-20 09:14 UTC", "Add a retry to the payment client",
			)
		})

		t.Run("each push gives the script of the board the time of its newest commit in UTC in RFC 3339 form, also for a commit whose time has another zone, with that time in UTC in the layout of the board as its text", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: time.Date(2026, 11, 20, 20, 16, 40, 0, time.FixedZone("AEDT", 11*60*60)), Parents: []string{addRetry.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []shownTime{
				{datetime: "2026-11-20T09:16:40Z", text: "2026-11-20 09:16 UTC"},
				{datetime: "2026-11-20T09:14:03Z", text: "2026-11-20 09:14 UTC"},
			}, shownTimesOf(rowsOf(page.Body.String())))
		})

		t.Run("a row shows +N in push when N older commits came in the push, and lists no row for them, and a push with no older commit shows no such mark", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Bump the Go version", "+2 in push", "Start the payment client")
			require.Equal(t, 1, strings.Count(page.Body.String(), "in push"))
			require.NotContains(t, page.Body.String(), "Fix a typo in the README")
			require.NotContains(t, page.Body.String(), "Log the retry of the payment client")
		})

		t.Run("a commit with no run from before the days to keep runs is a row of its own, because the server can have deleted its runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			now := time.Now().UTC()
			beforeTheDays := pipeline.Commit{SHA: "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", Subject: "Start the payment client", CommittedAt: now.Add(-91 * 24 * time.Hour)}
			inTheDays := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", CommittedAt: now.Add(-89 * 24 * time.Hour), Parents: []string{beforeTheDays.SHA}}
			bumpGo := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Bump the Go version", CommittedAt: now.Add(-time.Hour), Parents: []string{inTheDays.SHA}}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, bumpGo, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, inTheDays, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, beforeTheDays, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Bump the Go version", "+1 in push", "Start the payment client")
			require.Equal(t, 1, strings.Count(page.Body.String(), "in push"))
		})

		t.Run("a row has one icon for each run of the pipeline of its newest commit, with the name of the workflow and the state as its text, and the other runs on the SHA and the runs of its older commits get no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433704, "Review", "pull_request", "completed", "failure")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{
				runOf(30433701, "CI", "push", "completed", "success"),
				runOf(30433702, "Deploy", "workflow_run", "queued", ""),
				runOf(30433703, "Nightly", "schedule", "completed", "failure"),
			}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "+1 in push")
			require.Equal(t, []string{"CI: success", "Deploy: queued"}, iconTexts(rowsOf(page.Body.String())))
			require.NotContains(t, rowsOf(page.Body.String()), "Nightly")
		})

		t.Run("the icons of a row count each run of the pipeline, a run downstream of another run included, and no other run on the SHA, also no run downstream of one", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{"CI: success", "Deploy: success"}, iconTexts(rowsOf(page.Body.String())))
		})

		t.Run("the icons tell success, failure, cancelled, skipped, in progress and queued apart, and a run that has not completed is in progress when it or one of its jobs started", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, map[string]string{
				"Build: success":       "success",
				"Lint: failure":        "failure",
				"Scan: failure":        "failure",
				"Docs: cancelled":      "cancelled",
				"Release: skipped":     "skipped",
				"Audit: skipped":       "skipped",
				"Deploy: in progress":  "in-progress",
				"Approve: in progress": "in-progress",
				"Notify: queued":       "queued",
			}, iconsByText(rowsOf(page.Body.String())))
		})

		t.Run("each icon on the page draws a symbol that the page holds", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{
				runOf(30433701, "Build", "push", "completed", "success"),
				runOf(30433702, "Lint", "push", "completed", "failure"),
				runOf(30433704, "Docs", "push", "completed", "cancelled"),
				runOf(30433705, "Release", "push", "completed", "skipped"),
				runOf(30433709, "Deploy", "push", "in_progress", ""),
				runOf(30433708, "Notify", "push", "queued", ""),
			}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, map[string]string{
				"ic-success":     "held",
				"ic-failure":     "held",
				"ic-cancelled":   "held",
				"ic-skipped":     "held",
				"ic-in-progress": "held",
				"ic-queued":      "held",
			}, symbolsOfIcons(page.Body.String()))
		})

		t.Run("a row with no run shows that the commit has no runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "No runs")
		})

		t.Run("a row whose commit has only other runs, such as a schedule run, shows that it has only other runs, and no icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433703, "Nightly", "schedule", "completed", "failure")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Add a retry to the payment client", "Only other runs on this SHA")
			require.NotContains(t, page.Body.String(), "No runs")
			require.Empty(t, iconTexts(rowsOf(page.Body.String())))
		})

		t.Run("each subject and workflow name shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			markup := addRetry
			markup.Subject = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, markup, []pipeline.Run{runOf(30433701, "<b>CI</b>", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.NotContains(t, page.Body.String(), "<script>")
			require.Contains(t, page.Body.String(), "&lt;b&gt;CI&lt;/b&gt;: success")
			require.NotContains(t, page.Body.String(), "<b>CI</b>")
		})

		t.Run("a store that cannot read the runs of a commit shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			execute(t, asOperator(t, dataFolder), `ALTER TABLE jobs RENAME TO jobs_aside`)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository")
			require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
		})

		t.Run("a repository with more than 50 commits of the default branch in the store lists the pushes of its 50 newest", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepNumberedCommits(t, storeIn(t, dataFolder), payments, 51)

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "staging", merge.SHA, "success"), deployed(1803, "Production", merge.SHA, "success"), deployed(1802, "development", addRetry.SHA, "success"))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{"Live: Production, staging", "", "Live: development"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a row whose commit is the live commit of three or more environments shows Live in N environments, and the names of all of them in the title of the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "staging", merge.SHA, "success"), deployed(1803, "production", merge.SHA, "success"), deployed(1802, "development", merge.SHA, "success"))

			page := get(pages, "/repositories/octo-org/payments")

			rows := partOf(t, page.Body.String(), "commits")
			require.Equal(t, []string{"Live in 3 environments", "", ""}, liveChipsOf(rows))
			require.Contains(t, rows, `title="Live in development, production, staging"`)
		})

		t.Run("the chip of a push whose commit is live in one or two rows of the environments page names each of those rows by its environment and its matrix values", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{"Live: staging, workers · invoices", "Live: workers", "Live: workers · emails"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("the chip of a push whose commit is live in three or more rows of the environments page shows Live in N environments, where N counts those rows, and its title names each of them", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened,
				byDeployJob(deployed(1803, "workers", merge.SHA, "success")),
				deployed(1802, "workers", merge.SHA, "success"),
				byDeployJob(deployed(1801, "workers", merge.SHA, "success")),
			)
			keepDeployJob(t, opened, payments, 1803, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy emails to workers")

			page := get(pages, "/repositories/octo-org/payments")

			rows := partOf(t, page.Body.String(), "commits")
			require.Equal(t, []string{"Live in 3 environments", "", ""}, liveChipsOf(rows))
			require.Contains(t, rows, `title="Live in workers, workers · emails, workers · invoices"`)
		})

		t.Run("the commit of a newer deployment that is in progress or failed gets no chip, and the live commit of its environment keeps the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened,
				deployed(1807, "staging", logRetry.SHA, "failure"), deployed(1806, "staging", addRetry.SHA, "success"),
				deployed(1805, "production", merge.SHA, "in_progress"), deployed(1804, "production", addRetry.SHA, "success"),
			)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{"", "", "Live: production, staging"}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a deploy that makes a new live commit moves the chip at the next fetch of the list that each update swaps", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", addRetry.SHA, "success"))
			before := get(pages, "/repositories/octo-org/payments")
			require.Equal(t, []string{"", "", "Live: production"}, liveChipsOf(partOf(t, before.Body.String(), "commits")))

			keepDeployments(t, opened, deployed(1805, "production", merge.SHA, "success"))

			page := get(pages, "/repositories/octo-org/payments")
			require.Equal(t, []string{"Live: production", "", ""}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("in the local mode, the chips show as with a GitHub App", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", merge.SHA, "success"))
			pages := newPages(t, dataFolder, viewersOf(payments), inLocalMode)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Live: production", "", ""}, liveChipsOf(partOf(t, page.Body.String(), "commits")))
		})

		t.Run("a store that cannot read the deployments shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepThreePushes(t, opened)
			keepDeployments(t, opened, deployed(1804, "production", merge.SHA, "success"))
			execute(t, asOperator(t, dataFolder), `UPDATE deployments SET status_at = 'the morning of the deploy'`)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the deployments of this repository")
			require.NotContains(t, page.Body.String(), "Merge pull request #54 from octo-org/retry")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the deployments of a repository" repository=octo-org/payments`)
		})
	})

	t.Run("open pull requests", func(t *testing.T) {
		refundRetryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		refundLedgerHead := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Add the refunds to the ledger", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(30 * time.Minute), Parents: []string{addRetry.SHA}}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: refundRetryHead.SHA}
		refundLedger := pipeline.PullRequest{Number: 56, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: refundLedgerHead.SHA}

		t.Run("lists the open pull requests under the pushes, newest number first, each with the short SHA of its head commit, its title, and its number in place of the time", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "pull_request", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{
				runOf(30433701, "CI", "pull_request", "completed", "failure"),
				runOf(30433702, "Lint", "pull_request", "in_progress", ""),
				runOf(30433703, "Review", "pull_request_review", "completed", "success"),
			}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "PR #58", "Retry the refund client on a timeout")
			require.Equal(t, map[string]string{"CI: failure": "failure", "Lint: in progress": "in-progress"}, iconsByText(rowsOf(page.Body.String())))
		})

		t.Run("a row whose head commit has no run shows that it has no runs, and a row whose head commit has only other runs shows that", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433703, "Review", "pull_request_review", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "PR #58", "No runs", "PR #56", "Only other runs on this SHA")
			require.Empty(t, iconTexts(page.Body.String()))
		})

		t.Run("the head commit of a pull request does not show as a push, and the pushes stay as they are without it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433703, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "Pushes to the default branch", "Add a retry to the payment client", "Start the payment client", "Open pull requests", "PR #58")
			require.NotContains(t, page.Body.String(), "Retry on a timeout")
		})

		t.Run("a repository whose pull requests are all merged shows no section of pull requests, and no merged pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetry.Parents[0]}}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, page.Body.String(), "Add a retry to the payment client")
			require.NotContains(t, page.Body.String(), "Open pull requests")
			require.NotContains(t, page.Body.String(), "PR #54")
			require.NotContains(t, page.Body.String(), "Add the first retry")
		})

		t.Run("a repository with open pull requests and no commit of the default branch shows that it holds no commit, and lists the pull requests", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			requireInOrder(t, page.Body.String(), "The board holds no commit of this repository yet", "Open pull requests", "PR #58")
		})

		t.Run("each title shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			markup := refundRetry
			markup.Title = "Show <script>alert(1)</script> as text"
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, markup, refundRetryHead, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, page.Body.String(), "Show &lt;script&gt;alert(1)&lt;/script&gt; as text")
			require.NotContains(t, page.Body.String(), "<script>")
		})

		t.Run("a row whose head commit is the live commit of an environment shows the chip", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, refundLedgerHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "success")}, nil))
			keepDeployments(t, opened, deployed(1804, "preview-58", refundRetryHead.SHA, "success"))

			page := get(pages, "/repositories/octo-org/payments")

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
				pages := newPages(t, dataFolder, viewersOf(payments))
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
				execute(t, asOperator(t, dataFolder), failure.change)

				page := get(pages, "/repositories/octo-org/payments")

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the pull requests of this repository")
				require.NotContains(t, page.Body.String(), "Retry the refund client on a timeout")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the pull requests of a repository" repository=octo-org/payments`)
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
		parts := []string{"token-problem", "read-problem", "commits", "commit-header", "graph", "timeline", "details", "other-runs", "follow"}

		t.Run("the selector names the shown branch and lists the default branch first, then each branch with a run in the 30 days before the page, the newest run first, each a link to the page of the repository with that branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepBranches(t, storeIn(t, dataFolder), hotfix, stale, release)

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch main", entries: []selectorEntry{
				{name: "main", address: paymentsAddress, shown: true},
				{name: "release/1.2", address: paymentsAddress + "?branch=release%2F1.2"},
				{name: "hotfix", address: paymentsAddress + "?branch=hotfix"},
			}}, branchSelectorOf(t, page.Body.String()))
		})

		t.Run("the selector lists at most 100 branches after the default branch, those with the newest runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			var branches []pipeline.Branch
			expected := []string{"main"}
			for n := 1; n <= 101; n++ {
				branches = append(branches, pipeline.Branch{Name: fmt.Sprintf("feature-%03d", n), NewestRunAt: now.Add(-time.Duration(n) * time.Minute)})
				if n <= 100 {
					expected = append(expected, fmt.Sprintf("feature-%03d", n))
				}
			}
			keepBranches(t, storeIn(t, dataFolder), branches...)

			page := get(pages, "/repositories/octo-org/payments")

			var names []string
			for _, entry := range branchSelectorOf(t, page.Body.String()).entries {
				names = append(names, entry.name)
			}
			require.Equal(t, expected, names)
		})

		t.Run("a name with a slash, a hash, a plus sign, a percent sign or an ampersand links to the page of that branch, which shows it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			odd := pipeline.Branch{Name: "fix/a#b+c%d&e", NewestRunAt: now.Add(-2 * time.Hour)}
			keepBranches(t, storeIn(t, dataFolder), release, odd)
			entries := branchSelectorOf(t, get(pages, "/repositories/octo-org/payments").Body.String()).entries
			require.Equal(t, selectorEntry{name: "fix/a#b+c%d&e", address: paymentsAddress + "?branch=fix%2Fa%23b%2Bc%25d%26e"}, entries[2])

			page := get(pages, strings.TrimPrefix(entries[2].address, "https://board.example.com"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "Branch fix/a#b+c%d&e", branchSelectorOf(t, page.Body.String()).shown)
			require.Contains(t, textOf(partOf(t, page.Body.String(), "commits")), "Pushes to fix/a#b+c%d&e")
		})

		t.Run("the page of a repository with another branch in the address shows that branch: the selector marks its entry, the heading of the list names it, the list shows no push and says that the board reads the commits of the branch, and the page selects no commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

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
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)

			page := get(pages, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2")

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
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					keepBranches(t, opened, release)

					page := get(pages, path)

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
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
					keepBranches(t, opened, release, stale)

					for _, path := range []string{"/repositories/octo-org/payments", "/repositories/octo-org/payments/commits/" + addRetry.SHA} {
						page := get(pages, path+"?"+url.Values{"branch": {name}}.Encode())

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
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))
			keepBranches(t, opened, release)

			onRelease := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2").Body.String()
			onMain := get(pages, "/repositories/octo-org/payments").Body.String()

			requireInOrder(t, partOf(t, onRelease, "commits"), "Pushes to release/1.2", "The board reads the last 50 commits of this branch from GitHub", "Open pull requests", "PR #58", "Retry the refund client on a timeout")
			require.Equal(t, []string{paymentsAddress + "/commits/" + retryHead.SHA + "?branch=release%2F1.2"}, linkAddresses(partOf(t, onRelease, "commits")))
			requireInOrder(t, partOf(t, onMain, "commits"), "The board holds no commit of this repository yet.", "Open pull requests", "PR #58")
			require.Equal(t, []string{paymentsAddress + "/commits/" + retryHead.SHA}, linkAddresses(partOf(t, onMain, "commits")))
		})

		t.Run("on each update, the page of a repository fetches its address with the branch, and the page of a commit fetches the page of that commit with the branch, so an update keeps the shown branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))
			keepBranches(t, opened, release)

			ofRepository := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2").Body.String()
			ofCommit := get(pages, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2").Body.String()

			require.Equal(t, "/repositories/octo-org/payments?branch=release%2F1.2", followOf(t, ofRepository).fetch)
			require.Equal(t, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"?branch=release%2F1.2", followOf(t, ofCommit).fetch)
			fetched := get(pages, followOf(t, ofCommit).fetch).Body.String()
			require.Equal(t, "Pushes to release/1.2 The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends.", textOf(partOf(t, fetched, "commits")))
			require.Equal(t, followOf(t, ofCommit).fetch, followOf(t, fetched).fetch)
		})

		t.Run("the selector is a disclosure with no script, outside the parts that an update swaps, so an open selector stays open", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))
			keepBranches(t, opened, release)

			page := get(pages, "/repositories/octo-org/payments").Body.String()

			require.Contains(t, rowsOf(page), `<details class="branch-selector" id="branch-selector"><summary>`)
			require.Equal(t, 1, strings.Count(page, "<details"))
			for _, part := range parts {
				require.NotContains(t, partOf(t, page, part), "branch-selector", part)
			}
			require.NotContains(t, followOf(t, page).parts, "branch-selector")
		})

		t.Run("a long name wraps inside the selector, so the page does not get wider", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepBranches(t, storeIn(t, dataFolder), release)

			styles := stylesheetOf(t, pages, get(pages, "/repositories/octo-org/payments").Body.String())

			require.Regexp(t, `\.branch-selector summary \{[^}]*overflow-wrap: anywhere;`, styles)
			require.Regexp(t, `\.branch-selector a \{[^}]*overflow-wrap: anywhere;`, styles)
		})

		t.Run("a repository whose store holds no default branch yet shows no selector, its list keeps the heading Pushes to the default branch, and a branch in its address gets 404", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release}))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, body, `id="branch-selector"`)
			requireInOrder(t, partOf(t, body, "commits"), "Pushes to the default branch", "Add a retry to the payment client")
			require.Equal(t, http.StatusNotFound, get(pages, "/repositories/octo-org/payments?branch=release%2F1.2").Code)
		})

		t.Run("in the local mode, the page shows the selector, with links from the root of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepBranches(t, opened, release)
			pages := newPages(t, dataFolder, viewersOf(payments), inLocalMode)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch release/1.2", entries: []selectorEntry{
				{name: "main", address: "/repositories/octo-org/payments"},
				{name: "release/1.2", address: "/repositories/octo-org/payments?branch=release%2F1.2", shown: true},
			}}, branchSelectorOf(t, page.Body.String()))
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
				pages := newPages(t, dataFolder, viewersOf(payments))
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
				keepBranches(t, opened, release)
				execute(t, asOperator(t, dataFolder), failure.change)

				page := get(pages, "/repositories/octo-org/payments")

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the branches of this repository from its store.")
				require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the branches of a repository" repository=octo-org/payments`)
			})
		}
	})

	t.Run("commit form", func(t *testing.T) {
		const paymentsPath = "/repositories/octo-org/payments"
		retryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		release := pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}
		parts := []string{"token-problem", "read-problem", "commits", "commit-header", "graph", "timeline", "details", "other-runs", "follow"}
		holdCommitOnTwoBranches := func(t *testing.T, dataFolder string) {
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			ci := runOf(30433701, "CI", "push", "completed", "failure")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = addRetry.CommittedAt, addRetry.CommittedAt.Add(5*time.Second), addRetry.CommittedAt.Add(6*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: ci.StartedAt, EndedAt: addRetry.CommittedAt.Add(3 * time.Minute)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: ci.StartedAt, EndedAt: ci.EndedAt},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release}))
		}

		t.Run("the page of a repository, of a commit, of a run and of a box of jobs show the form with a button outside the parts that an update swaps, and its form names no address, so a browser sends the input as the query value commit with a GET to the address that the page shows, also after the script selects a run or a job", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			pages := newPages(t, dataFolder, viewersOf(payments))

			for _, path := range []string{paymentsPath, paymentsPath + "/commits/" + addRetry.SHA, paymentsPath + "/commits/" + addRetry.SHA + "/runs/30433701", paymentsPath + "/commits/" + addRetry.SHA + "/jobs/86201101"} {
				page := get(pages, path)

				body := page.Body.String()
				require.Equal(t, http.StatusOK, page.Code, path)
				require.Equal(t, shownCommitForm{method: "get", fields: []string{"commit="}, button: "Open"}, commitFormOf(t, body), path)
				for _, part := range parts {
					require.NotContains(t, partOf(t, body, part), "commit-form", path)
				}
				require.NotContains(t, followOf(t, body).parts, "commit-form", path)
			}
		})

		t.Run("on a branch other than the default branch, the form also sends that branch, and on the default branch it sends no branch; the form stands in the card of the list above the branch selector", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			pages := newPages(t, dataFolder, viewersOf(payments))

			onRelease := get(pages, paymentsPath+"/commits/"+addRetry.SHA+"?branch=release%2F1.2").Body.String()
			onMain := get(pages, paymentsPath+"?branch=main").Body.String()

			require.Equal(t, shownCommitForm{method: "get", fields: []string{"branch=release/1.2", "commit="}, button: "Open"}, commitFormOf(t, onRelease))
			require.Equal(t, shownCommitForm{method: "get", fields: []string{"commit="}, button: "Open"}, commitFormOf(t, onMain))
			requireInOrder(t, rowsOf(onRelease), `id="commit-form"`, `id="branch-selector"`, `id="commits"`)
		})

		t.Run("a find that gives a commit answers 303 to the page of that commit with the shown branch, and the find gets the repository and the input as the form sent it", func(t *testing.T) {
			cases := []struct {
				name     string
				path     string
				change   func(*view.Config)
				location string
			}{
				{name: "from the page of a run on another branch", path: paymentsPath + "/commits/" + addRetry.SHA + "/runs/30433701?branch=release%2F1.2&commit=+%23482+", change: func(*view.Config) {}, location: "https://board.example.com/repositories/octo-org/payments/commits/" + retryHead.SHA + "?branch=release%2F1.2"},
				{name: "from the page of the repository on the default branch", path: paymentsPath + "?commit=+%23482+", change: func(*view.Config) {}, location: "https://board.example.com/repositories/octo-org/payments/commits/" + retryHead.SHA},
				{name: "in the local mode", path: paymentsPath + "?commit=+%23482+", change: inLocalMode, location: "/repositories/octo-org/payments/commits/" + retryHead.SHA},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					holdCommitOnTwoBranches(t, dataFolder)
					finds := &fakeFinds{commit: retryHead}
					pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig, c.change)

					page := get(pages, c.path)

					require.Equal(t, http.StatusSeeOther, page.Code)
					require.Equal(t, c.location, page.Header().Get("Location"))
					require.Equal(t, []askedFind{{repository: payments, input: " #482 "}}, finds.askedSoFar())
				})
			}
		})

		t.Run("a find that gives a commit that the store does not hold keeps it as an opened commit that waits for its backfill, with the subject, the author, the time and the parents that the find read, and answers 303 to the page of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: retryHead}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"?commit=%23482")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/repositories/octo-org/payments/commits/"+retryHead.SHA, page.Header().Get("Location"))
			require.Equal(t, store.HeldCommit{Commit: retryHead, ToBackfill: true}, heldCommitIn(t, storeIn(t, dataFolder), payments, retryHead.SHA))
		})

		t.Run("a keep of the found commit that the store refuses shows a message in place of the data of the page, which answers 500, and the log names the repository, the SHA and the cause", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: retryHead}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig, func(config *view.Config) {
				config.KeepOpenedCommit = func(ctx context.Context, repositoryID int64, commit pipeline.Commit) error {
					return errors.New("the store refuses the keep")
				}
			})

			page := get(pages, paymentsPath+"?commit=%23482")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot keep this commit in its store.")
			require.NotContains(t, page.Body.String(), `id="commit-form"`)
			require.Contains(t, pages.log.String(), `level=ERROR msg="the board cannot keep an opened commit" repository=octo-org/payments sha=4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b error="the store refuses the keep"`)
		})

		t.Run("a find from another site of a commit that the store does not hold, or from another origin of the same site, keeps nothing, and shows the page that the address names with the input in the form and a message that asks to open it with the form, and the page answers 200", func(t *testing.T) {
			for _, site := range []string{"cross-site", "same-site"} {
				t.Run(site, func(t *testing.T) {
					dataFolder := t.TempDir()
					holdCommitOnTwoBranches(t, dataFolder)
					finds := &fakeFinds{commit: retryHead}
					pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

					page := getFromSite(pages, paymentsPath+"?commit=%23482", site)

					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, shownCommitForm{method: "get", fields: []string{"commit=#482"}, button: "Open", message: `The board cannot open "#482": a request from another site cannot keep a commit in the store. Select Open to keep it and read its runs from GitHub.`}, commitFormOf(t, page.Body.String()))
					require.Empty(t, pages.commitsAskedToKeep())
					_, held, err := storeIn(t, dataFolder).Commit(context.Background(), payments.ID, retryHead.SHA)
					require.NoError(t, err)
					require.False(t, held)
				})
			}
		})

		t.Run("a find from another site of a commit that the store holds answers 303 to the page of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: addRetry}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := getFromSite(pages, paymentsPath+"?commit=3f2a1c9", "cross-site")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/repositories/octo-org/payments/commits/"+addRetry.SHA, page.Header().Get("Location"))
		})

		t.Run("a find that a page of the board sends, that comes from an address that the viewer typed, or that comes with no header Sec-Fetch-Site keeps the opened commit", func(t *testing.T) {
			for _, site := range []string{"same-origin", "none", ""} {
				t.Run(site, func(t *testing.T) {
					dataFolder := t.TempDir()
					holdCommitOnTwoBranches(t, dataFolder)
					finds := &fakeFinds{commit: retryHead}
					pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

					page := getFromSite(pages, paymentsPath+"?commit=%23482", site)

					require.Equal(t, http.StatusSeeOther, page.Code)
					require.Equal(t, store.HeldCommit{Commit: retryHead, ToBackfill: true}, heldCommitIn(t, storeIn(t, dataFolder), payments, retryHead.SHA))
				})
			}
		})

		t.Run("a find from another site whose store cannot read whether it holds the found commit shows the same message as a refused keep, answers 500, and keeps nothing", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: retryHead}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE opened_commits RENAME TO opened_commits_aside`)

			page := getFromSite(pages, paymentsPath+"?commit=%23482", "cross-site")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot keep this commit in its store.")
			require.Empty(t, pages.commitsAskedToKeep())
			require.Contains(t, pages.log.String(), `level=ERROR msg="the board cannot keep an opened commit" repository=octo-org/payments sha=4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b`)
		})

		t.Run("a find whose viewer leaves after the find ends still keeps the opened commit, and the page writes no error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			viewerLeaves, leave := context.WithCancel(context.Background())
			pages := newPages(t, dataFolder, viewersOf(payments), func(config *view.Config) {
				config.FindCommit = func(ctx context.Context, repository github.Repository, input string) (pipeline.Commit, error) {
					leave()
					return retryHead, nil
				}
			})

			pages.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, paymentsPath+"?commit=%23482", nil).WithContext(viewerLeaves))

			require.Equal(t, store.HeldCommit{Commit: retryHead, ToBackfill: true}, heldCommitIn(t, storeIn(t, dataFolder), payments, retryHead.SHA))
			require.NotContains(t, pages.log.String(), "level=ERROR")
		})

		t.Run("a find that fails shows the page that the address names as it shows with no commit value, with a message beside the form that names the input and the cause, and the input in the form, and the page answers 200", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{err: errors.New("GitHub finds no commit with this ref")}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)
			runPath := paymentsPath + "/commits/" + addRetry.SHA + "/runs/30433701"
			usual := get(pages, runPath+"?branch=release%2F1.2").Body.String()

			failed := get(pages, runPath+"?branch=release%2F1.2&commit=v1.2.3")

			body := failed.Body.String()
			require.Equal(t, http.StatusOK, failed.Code)
			require.Equal(t, shownCommitForm{method: "get", fields: []string{"branch=release/1.2", "commit=v1.2.3"}, button: "Open", message: `The board cannot open "v1.2.3": GitHub finds no commit with this ref.`}, commitFormOf(t, body))
			require.Equal(t, strings.Replace(usual, partOf(t, usual, "commit-form"), "", 1), strings.Replace(body, partOf(t, body, "commit-form"), "", 1))
		})

		t.Run("a find whose viewer leaves before it ends gets no page, and the page writes no error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			viewerLeaves, leave := context.WithCancel(context.Background())
			pages := newPages(t, dataFolder, viewersOf(payments), func(config *view.Config) {
				config.FindCommit = func(ctx context.Context, repository github.Repository, input string) (pipeline.Commit, error) {
					leave()
					return pipeline.Commit{}, ctx.Err()
				}
			})
			response := httptest.NewRecorder()

			pages.ServeHTTP(response, httptest.NewRequest(http.MethodGet, paymentsPath+"?commit=v1.2.3", nil).WithContext(viewerLeaves))

			require.Empty(t, response.Body.String())
			require.NotContains(t, pages.log.String(), "level=ERROR")
		})

		t.Run("a refusal of the rate limit shows the time when the board reads from GitHub again, which a browser that runs no script shows in UTC", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{err: fmt.Errorf("the board stops its reads: %w", &github.RateLimitRefusal{Until: time.Date(2026, 12, 4, 10, 15, 0, 0, time.UTC)})}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"?commit=3f2a1c9").Body.String()

			require.Equal(t, `The board cannot open "3f2a1c9" now: a rate limit stops its reads from GitHub. The board reads from GitHub again at 2026-12-04 10:15 UTC.`, commitFormOf(t, page).message)
			require.Equal(t, []shownTime{{datetime: "2026-12-04T10:15:00Z", text: "2026-12-04 10:15 UTC"}}, shownTimesOf(partOf(t, page, "commit-form")))
		})

		t.Run("the message of a find that fails is not the note of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{err: errors.New("GitHub finds no commit with this ref")}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"?commit=v1.2.3").Body.String()

			messageTag := regexp.MustCompile(`<p [^>]*>The board cannot open`).FindString(page)
			require.NotEmpty(t, messageTag)
			require.NotContains(t, strings.Fields(attributeOf(messageTag, "class")), "message")
		})

		t.Run("a long input wraps inside the message of the form, so the page does not get wider", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{err: errors.New("GitHub finds no commit with this ref")}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"?commit="+strings.Repeat("a1b2c3d4e5", 20)).Body.String()

			messageTag := regexp.MustCompile(`<p [^>]*>The board cannot open`).FindString(page)
			require.Contains(t, strings.Fields(attributeOf(messageTag, "class")), "commit-form-message")
			require.Regexp(t, `\.commit-form-message \{[^}]*overflow-wrap: anywhere;`, stylesheetOf(t, pages, page))
		})

		t.Run("a viewer who cannot read the repository gets 404 with no data of it, and the page asks for no find", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: retryHead}
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			pages := newPages(t, dataFolder, viewersOf(ledger), finds.inConfig)

			page := get(pages, paymentsPath+"?commit="+retryHead.SHA)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add a retry to the payment client")
			require.NotContains(t, page.Body.String(), `id="commit-form"`)
			require.Empty(t, finds.askedSoFar())
		})

		t.Run("a branch that the board does not list gets 404, and the page asks for no find", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{commit: retryHead}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"?branch=nosuch&commit="+retryHead.SHA)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board lists no branch with this name in this repository.")
			require.Empty(t, finds.askedSoFar())
		})

		t.Run("a page whose message takes the place of its data shows no form, also after a find that fails", func(t *testing.T) {
			dataFolder := t.TempDir()
			holdCommitOnTwoBranches(t, dataFolder)
			finds := &fakeFinds{err: errors.New("GitHub finds no commit with this ref")}
			pages := newPages(t, dataFolder, viewersOf(payments), finds.inConfig)

			page := get(pages, paymentsPath+"/commits/"+retryHead.SHA+"?commit=v1.2.3")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board holds no commit with this SHA in this repository.")
			require.NotContains(t, page.Body.String(), `id="commit-form"`)
			require.NotContains(t, page.Body.String(), "v1.2.3")
		})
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
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
					keepBranches(t, opened, release, hotfix)

					page := get(pages, path)

					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, "Pushes to release/1.2 "+readsNote, textOf(partOf(t, page.Body.String(), "commits")))
					require.Equal(t, []store.HeldBranch{{ToBackfill: true}, {}}, []store.HeldBranch{branchIn(t, opened, payments, release.Name), branchIn(t, opened, payments, hotfix.Name)})
				})
			}
		})

		t.Run("the page of a selected run with a branch of the selector that is neither backfilled nor waiting marks the branch to backfill, and with a backfilled branch it marks the row of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBackfilledRelease(t, opened)
			keepBranches(t, opened, hotfix)

			onHotfix := get(pages, "/repositories/octo-org/payments/commits/"+addRetry.SHA+"/runs/30433701?branch=hotfix")
			onRelease := get(pages, "/repositories/octo-org/payments/commits/"+cut.SHA+"/runs/30600001?branch=release%2F1.2")

			require.Equal(t, []int{http.StatusOK, http.StatusOK}, []int{onHotfix.Code, onRelease.Code})
			require.Equal(t, "Pushes to hotfix "+readsNote, textOf(partOf(t, onHotfix.Body.String(), "commits")))
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments, hotfix.Name))
			require.Equal(t, []string{"9c0d1e2"}, markedRows(onRelease.Body.String()))
		})

		t.Run("a page of a branch that waits for its backfill marks nothing again, so the branch keeps its place among the branches that wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepBranches(t, opened, release, hotfix)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, release.Name))
				time.Sleep(time.Second)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, hotfix.Name))
				time.Sleep(time.Second)

				page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

				require.Equal(t, "Pushes to release/1.2 "+readsNote, textOf(partOf(t, page.Body.String(), "commits")))
				branches, err := opened.BranchesToBackfill(context.Background())
				require.NoError(t, err)
				require.Equal(t, []string{release.Name, hotfix.Name}, []string{branches[0].Branch, branches[1].Branch})
			})
		})

		t.Run("the list of a backfilled branch shows the pushes of its commits newest first by the rule of the pushes over its first-parent chain, each row with the short SHA, the time, the subject, an icon for each run, +N in push and the Live chip, and the page marks nothing to backfill", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepBackfilledRelease(t, opened)
			keepDeployments(t, opened, deployed(1801, "production", cut.SHA, "success"))

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			rows := rowsOf(page.Body.String())
			require.Equal(t, 50, strings.Count(rows, `<span class="sha">`))
			requireInOrder(t, rows, "Change 51", "Change 02")
			require.NotContains(t, rows, "Change 01")
		})

		t.Run("the page of a backfilled branch selects its newest push, each row links to the page of its commit with the branch in the address, and the page of a commit with the branch marks its row and fetches its page with the branch on each update", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepBackfilledRelease(t, storeIn(t, dataFolder))

			ofBranch := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2").Body.String()
			ofCut := get(pages, "/repositories/octo-org/payments/commits/"+cut.SHA+"?branch=release%2F1.2").Body.String()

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
			pages := pagesOfPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: now.Add(-time.Hour), Parents: []string{addRetry.SHA}}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)
			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, release.Name, head.SHA)
			require.NoError(t, err)
			require.True(t, kept)
			markBranchBackfilled(t, opened, release, head.SHA)

			page := get(pages, "/repositories/octo-org/payments/commits/"+head.SHA+"?branch=release%2F1.2")

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 4a5b6c7 Retry on a timeout "), visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("the list of a backfilled branch of which GitHub held no branch says so", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			tag := pipeline.Branch{Name: "v1.2.0", NewestRunAt: now.Add(-time.Hour)}
			keepBranches(t, opened, tag)
			markBranchBackfilled(t, opened, tag)

			page := get(pages, "/repositories/octo-org/payments?branch=v1.2.0")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "Pushes to v1.2.0 GitHub held no branch with this name when the board read it.", textOf(partOf(t, page.Body.String(), "commits")))
			require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments, tag.Name))
		})

		t.Run("a backfilled branch whose newest run is older than the 30 days still opens by its address with its list, and the selector leaves it out", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			stale := pipeline.Branch{Name: "release/1.0", NewestRunAt: now.Add(-31 * 24 * time.Hour)}
			keepBranches(t, opened, stale)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, stale.Name, cut, []pipeline.Run{runOf(30600001, "CI", "push", "completed", "failure")}, nil))
			markBranchBackfilled(t, opened, stale, cut.SHA)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.0")

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, branchSelector{shown: "Branch release/1.0", entries: []selectorEntry{{name: "main", address: paymentsAddress}}}, branchSelectorOf(t, body))
			requireInOrder(t, textOf(partOf(t, body, "commits")), "Pushes to release/1.0", "9c0d1e2", "Cut release 1.2")
		})

		t.Run("a commit that the branch shares with the default branch shows in the list of each", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepBranches(t, opened, release)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, release.Name, cut, []pipeline.Run{runOf(30600001, "CI", "push", "completed", "failure")}, nil))
			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, release.Name, addRetry.SHA)
			require.NoError(t, err)
			require.True(t, kept)
			markBranchBackfilled(t, opened, release, cut.SHA, addRetry.SHA)

			onRelease := partOf(t, get(pages, "/repositories/octo-org/payments?branch=release%2F1.2").Body.String(), "commits")
			onMain := partOf(t, get(pages, "/repositories/octo-org/payments").Body.String(), "commits")

			requireInOrder(t, textOf(onRelease), "Cut release 1.2", "Add a retry to the payment client")
			require.Contains(t, textOf(onMain), "Add a retry to the payment client")
			require.NotContains(t, textOf(onMain), "Cut release 1.2")
		})

		t.Run("a store that cannot read the shown branch shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, release)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE branches RENAME TO branches_aside; CREATE VIEW branches AS SELECT repository_id, name, default_branch, newest_run_at FROM branches_aside`)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the branches of this repository from its store.")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the branches of a repository" repository=octo-org/payments error="the server cannot read the branch release/1.2 of the repository 5123456700`)
		})

		t.Run("a store that cannot read the commits of a backfilled branch shows a message and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBackfilledRelease(t, opened)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE branch_commits RENAME TO branch_commits_aside`)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this repository from its store.")
			require.NotContains(t, page.Body.String(), "GitHub held no branch")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments error="the server cannot read the commits of the branch release/1.2 of the repository 5123456700`)
		})

		t.Run("a page of the default branch marks no branch to backfill, also while a branch waits for its backfill", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
			keepBranches(t, opened, release)
			require.NoError(t, opened.MarkBranchToBackfill(context.Background(), payments.ID, release.Name))
			pages := newPages(t, dataFolder, viewersOf(payments))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Empty(t, pages.markedBranches())
		})

		t.Run("a store that refuses the mark to backfill gives the page an answer 500 with a message, and the log names the repository and the branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, release)
			execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`)

			page := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot ask for the commits of this branch in its store.")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot mark a branch to backfill" repository=octo-org/payments branch=release/1.2 error="the server cannot mark the branch release/1.2 of the repository 5123456700 to backfill`)
		})

		t.Run("in the local mode, the first page of a branch marks it to backfill, and the list of a backfilled branch links each row to the page of its commit with the branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepBackfilledRelease(t, opened)
			keepBranches(t, opened, hotfix)
			pages := newPages(t, dataFolder, viewersOf(payments), inLocalMode)

			onHotfix := get(pages, "/repositories/octo-org/payments?branch=hotfix")
			onRelease := get(pages, "/repositories/octo-org/payments?branch=release%2F1.2")

			require.Equal(t, http.StatusOK, onHotfix.Code)
			require.Equal(t, "Pushes to hotfix "+readsNote, textOf(partOf(t, onHotfix.Body.String(), "commits")))
			require.Equal(t, []string{"hotfix"}, pages.markedBranches())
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
			pages := pagesOfPayments(t, dataFolder)
			oldest := keepNumberedCommits(t, storeIn(t, dataFolder), payments, 51)[0]

			page := get(pages, "/repositories/octo-org/payments/commits/"+oldest.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, textOf(page.Body.String()), "Change 01")
			require.Empty(t, markedRows(page.Body.String()))
		})

		older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
		retryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retryHead.SHA}
		roundRefunds := pipeline.Commit{SHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Subject: "Round each refund to the cent", Author: "Margaret Hamilton", CommittedAt: addRetry.CommittedAt.Add(-120 * 24 * time.Hour)}
		const readsRunsNote = "The board reads the runs of this commit from GitHub, and shows them when the read ends."

		t.Run("the page of an opened commit that waits for its backfill shows its SHA, subject and author, and in its header the note that the board reads its runs from GitHub in place of the stats, also when a delivery kept a run of it; its graph, timeline and details show no run, and it marks no row of the list", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			keepOpenedCommit(t, opened, payments, roundRefunds)
			delivered := runOf(30433703, "CI", "push", "completed", "failure")
			delivered.Jobs = []pipeline.Job{{ID: 86201301, Name: "build", Status: "completed", Conclusion: "failure"}}
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, roundRefunds.SHA, delivered, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+roundRefunds.SHA)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, roundRefunds.SHA+" Round each refund to the cent Margaret Hamilton "+readsRunsNote, textOf(partOf(t, body, "commit-header")))
			require.Equal(t, []string{"", "", ""}, []string{textOf(partOf(t, body, "graph")), textOf(partOf(t, body, "timeline")), textOf(partOf(t, body, "details"))})
			require.Empty(t, markedRows(body))
		})

		t.Run("the page of an opened commit that waits for its backfill names the open pull request whose head commit it is", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepOpenedCommit(t, opened, payments, roundRefunds)
			roundingPullRequest := pipeline.PullRequest{Number: 61, Title: "Round refunds", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: roundRefunds.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, roundingPullRequest, roundRefunds, nil, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+roundRefunds.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, roundRefunds.SHA+" Round each refund to the cent Margaret Hamilton PR #61 Round refunds "+readsRunsNote, textOf(partOf(t, page.Body.String(), "commit-header")))
		})

		t.Run("the page of an opened commit whose backfill ended shows the stats of its runs, its graph and its timeline, and no note", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepOpenedCommit(t, opened, payments, roundRefunds)
			read := runOf(30433703, "CI", "push", "completed", "failure")
			read.CreatedAt, read.StartedAt, read.EndedAt = roundRefunds.CommittedAt, roundRefunds.CommittedAt.Add(5*time.Second), roundRefunds.CommittedAt.Add(4*time.Minute)
			read.Jobs = []pipeline.Job{{ID: 86201301, Name: "build", Status: "completed", Conclusion: "failure", StartedAt: read.StartedAt, EndedAt: read.EndedAt}}
			require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, roundRefunds.SHA, []pipeline.Run{read}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+roundRefunds.SHA)

			body := page.Body.String()
			require.Equal(t, http.StatusOK, page.Code)
			header := textOf(partOf(t, body, "commit-header"))
			require.Contains(t, header, "1 Run 1 Job")
			require.NotContains(t, header, readsRunsNote)
			require.Equal(t, "Push 0a1b2c3 Round each refund to … [failure] CI 3m 55s [failure] build 3m 55s", visibleTextOf(graphOf(body)))
			require.Contains(t, textOf(partOf(t, body, "timeline")), "CI")
		})

		t.Run("each row of the pushes and of the open pull requests links to the page of its commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Subset(t, linkAddresses(page.Body.String()), []string{
				"https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
				"https://board.example.com/repositories/octo-org/payments/commits/4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
			})
		})

		t.Run("the page of a repository selects its newest push, marks its row and shows its SHA, subject and author in the header", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"3f2a1c9"}, markedRows(page.Body.String()))
			require.Contains(t, textOf(page.Body.String()), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b Add a retry to the payment client Ada Lovelace")
		})

		t.Run("the page of a commit selects that commit, also the head commit of an open pull request, and marks its row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "failure")}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+retryHead.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"4a5b6c7"}, markedRows(page.Body.String()))
			require.Contains(t, textOf(page.Body.String()), "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b Retry on a timeout Mona Lisa")
			require.NotContains(t, textOf(page.Body.String()), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})

		t.Run("a repository with no commit of the default branch selects no commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "PR #58")
			require.Empty(t, markedRows(page.Body.String()))
			require.NotContains(t, textOf(page.Body.String()), retryHead.SHA)
			require.NotContains(t, page.Body.String(), "GitHub has no workflow run for this commit")
		})

		t.Run("the page of a commit that the store keeps only for a deployment opens with its runs, also a run created before the days to keep runs, and its graph with the start point Push, and selects no row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments/commits/"+release.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			text := textOf(page.Body.String())
			require.Contains(t, text, release.SHA+" Release 1.2 Grace Hopper")
			require.Contains(t, text, "1 Run 1 Job")
			require.Empty(t, markedRows(page.Body.String()))
			require.Equal(t, "Push 9e8d7c6 Release 1.2 [success] Deploy 3m 55s [success] production 3m 55s", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("the header shows the overall state, the number of runs and of jobs, and the time from the first queued run to the last end of a run or a job", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			text := textOf(page.Body.String())
			require.Contains(t, text, "[success] success")
			require.Contains(t, text, "6m 30s First queued run to last job")
			require.Contains(t, text, "2 Runs")
			require.Contains(t, text, "3 Jobs")
		})

		t.Run("the header shows a queued, cancelled or skipped pipeline with the icon and the word of its overall state", func(t *testing.T) {
			states := map[string]pipeline.Run{
				"[queued] queued":       runOf(30433701, "CI", "push", "queued", ""),
				"[cancelled] cancelled": runOf(30433701, "CI", "push", "completed", "cancelled"),
				"[skipped] skipped":     runOf(30433701, "CI", "push", "completed", "skipped"),
			}
			for shown, run := range states {
				t.Run(shown, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{run}, nil))

					page := get(pages, "/repositories/octo-org/payments")

					require.Contains(t, textOf(page.Body.String()), shown+" ")
				})
			}
		})

		t.Run("while a run of the pipeline has not completed, the header shows how long the pipeline has run for", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.CreatedAt, deploy.StartedAt = time.Now().Add(-5*time.Minute), time.Now().Add(-4*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "in_progress", StartedAt: deploy.StartedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			text := textOf(page.Body.String())
			require.Contains(t, text, "[in-progress] in progress")
			require.Regexp(t, `5m 0\ds Running for`, text)
			require.Contains(t, text, "1 Run 1 Job")
		})

		t.Run("the header shows Live after and each environment that a deploy job of the pipeline deployed to with success, with its matrix values after · and its time from the first queued run, in the order of that time, as neutral chips and not as Live chips", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			header := partOf(t, page.Body.String(), "commit-header")
			require.Contains(t, textOf(header), "Live after staging 8m 14s workers · invoices 10m 00s production 12m 09s")
			require.NotContains(t, header, `class="chip live`)
		})

		t.Run("a deploy job that failed, was cancelled, was skipped or has not ended gives no entry, also when its deployment has the status success", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after development 2m 30s")
			for _, environment := range []string{"production", "canary", "preview", "staging"} {
				require.NotContains(t, header, environment)
			}
		})

		t.Run("a commit whose deploy jobs reached no environment shows no line Live after", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", addRetry.CommittedAt, addRetry.CommittedAt, addRetry.CommittedAt.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "completed", Conclusion: "failure", StartedAt: deploy.StartedAt, EndedAt: deploy.EndedAt}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "[failure] failure")
			require.NotContains(t, header, "Live after")
		})

		t.Run("a deploy job of a run under another run gives an entry, and a deploy job of another run on the SHA gives none", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after production 5m 00s")
			require.NotContains(t, header, "reports")
		})

		t.Run("a job whose stored workflow file names no environment and whose deployment the store does not hold gives no entry", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			header := textOf(partOf(t, page.Body.String(), "commit-header"))
			require.Contains(t, header, "Live after staging 2m 00s")
			require.NotContains(t, header, "production")
		})

		t.Run("each environment from a workflow file or a deployment shows in the header as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			header := partOf(t, page.Body.String(), "commit-header")
			require.Contains(t, textOf(header), "Live after <u>staging</u> 2m 00s <b>production</b> 3m 00s")
			require.NotContains(t, header, "<u>")
			require.NotContains(t, header, "<b>production")
		})

		t.Run("the header names the open pull request whose head commit the commit is, with a link to it, and no other pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
			ledgerHead := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Add the refunds to the ledger", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(2 * time.Hour)}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pipeline.PullRequest{Number: 60, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/60", HeadSHA: ledgerHead.SHA}, ledgerHead, nil, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+retryHead.SHA)

			require.Contains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/58")
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/60")
			requireInOrder(t, textOf(page.Body.String()), "Mona Lisa", "PR #58 Retry the refund client on a timeout")
		})

		t.Run("the header names the merged pull request whose merge commit the commit is, with a link to it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: addRetry.SHA}}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/54")
			requireInOrder(t, textOf(page.Body.String()), "Ada Lovelace", "PR #54 Add the first retry")
		})

		t.Run("a commit that is neither the head commit of an open pull request nor the merge commit of a merged one names no pull request, also when it is the head commit of a merged one", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: addRetry.SHA, MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"}}))

			page := get(pages, "/repositories/octo-org/payments/commits/"+addRetry.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/54")
			require.NotContains(t, linkAddresses(page.Body.String()), "https://github.com/octo-org/payments/pull/58")
		})

		t.Run("a commit with no run shows that GitHub has no workflow run for it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+older.SHA)

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, textOf(page.Body.String()), "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c Start the payment client Grace Hopper", "GitHub has no workflow run for this commit")
			require.Empty(t, markedRows(page.Body.String()))
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := newPages(t, dataFolder, viewersOf(payments))
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/ledger/commits/"+refunds.SHA)

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "Grace Hopper")
		})

		t.Run("a SHA that is not a commit of the repository in the path gets 404 and no data of the commit, also when the store holds it for another repository that the viewer can read", func(t *testing.T) {
			dataFolder := t.TempDir()
			api := github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "api"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, api, payments)
			ofAPI := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), api.ID, ofAPI, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433702, "CI", "push", "completed", "success")}, nil))
			pages := newPages(t, dataFolder, viewersOf(api, payments))

			ofAnother := get(pages, "/repositories/octo-org/payments/commits/"+ofAPI.SHA)
			unknown := get(pages, "/repositories/octo-org/payments/commits/0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c")

			require.Equal(t, http.StatusNotFound, ofAnother.Code)
			require.Contains(t, ofAnother.Body.String(), "The board holds no commit with this SHA in this repository")
			require.NotContains(t, ofAnother.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, ofAnother.Body.String(), "Grace Hopper")
			require.Equal(t, http.StatusNotFound, unknown.Code)
			require.Equal(t, ofAnother.Body.String(), unknown.Body.String())
		})

		t.Run("each subject, author and title in the header shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			markup := retryHead
			markup.Subject = "Show <script>alert(1)</script> as text"
			markup.Author = "<b>Mona</b>"
			titled := refundRetry
			titled.Title = "<i>Retry</i> the refund client"
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, titled, markup, nil, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+retryHead.SHA)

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
				pages := newPages(t, dataFolder, viewersOf(payments))
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, retryHead, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))
				execute(t, asOperator(t, dataFolder), failure.change)

				page := get(pages, "/repositories/octo-org/payments/commits/"+retryHead.SHA)

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read this commit from its store")
				require.NotContains(t, page.Body.String(), "Retry on a timeout")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the selected commit of a repository" repository=octo-org/payments sha=4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b`)
			})
		}
	})

	t.Run("graph", func(t *testing.T) {
		retry := pipeline.Commit{SHA: addRetry.SHA, Subject: "Retry payments", Author: "Ada Lovelace", CommittedAt: addRetry.CommittedAt}
		started := retry.CommittedAt

		t.Run("the start point of a commit of the default branch reads Push, with the short SHA and the subject", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the start point of the merge commit of a merged pull request reads Push", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: retry.SHA}}))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, textOf(page.Body.String()), "PR #54 Add the first retry")
			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the start point of the merge commit of a merged pull request reads Push, also when the commit is older than the 50 newest commits of the default branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			merge := keepNumberedCommits(t, opened, payments, 51)[0]
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, merge, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{{Number: 54, Title: "Add the first retry", URL: "https://github.com/octo-org/payments/pull/54", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: merge.SHA}}))

			page := get(pages, "/repositories/octo-org/payments/commits/"+merge.SHA)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push "+merge.ShortSHA()+" Change 01 "))
		})

		t.Run("the start point of a commit of the default branch that an open pull request has as its head commit reads Push, also when the commit is older than the 50 newest commits of the default branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			oldest := keepNumberedCommits(t, opened, payments, 51)[0]
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, oldest, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Release the first change", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: oldest.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, oldest, nil, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+oldest.SHA)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push "+oldest.ShortSHA()+" Change 01 "))
		})

		t.Run("the start point of a commit of the default branch reads Push, also when an open pull request has it as its head commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: retry.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, retry, []pipeline.Run{runOf(30433702, "CI", "pull_request", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+retry.SHA)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Push 3f2a1c9 Retry payments "))
		})

		t.Run("the page draws each box inside the graph, each box of a job inside the box of its run, no two boxes over each other, and a line from the side of the start point to the side of the box of each run", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"}, {ID: 86201102, Name: "test", Status: "completed", Conclusion: "success"}}
			deploy := runOf(30433702, "Deploy", "push", "completed", "success")
			deploy.CreatedAt = started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201103, Name: "production", Status: "completed", Conclusion: "success"}}
			codeQL := runOf(30433703, "CodeQL", "push", "completed", "success")
			codeQL.CreatedAt = started.Add(2 * time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy, codeQL}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments [success] CI 6m 00s [success] Deploy 0s", visibleTextOf(graph))
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, dashed"}, drawn.lineEnds())
			require.Greater(t, drawn.runs[1].box.x, drawn.runs[0].box.x+drawn.runs[0].box.width)
			require.Regexp(t, `\.graph \.dashed \{[^}]*stroke-dasharray`, stylesheetOf(t, pages, page.Body.String()))
		})

		t.Run("each line curves from the box that it leaves to the box that it enters, level at both ends, and ends in an arrowhead", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath = ".github/workflows/ci.yml"
			ci.Jobs = []pipeline.Job{
				{ID: 86201001, Name: "build", Status: "completed", Conclusion: "success"},
				{ID: 86201002, Name: "test", Status: "completed", Conclusion: "success"},
			}
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.WorkflowPath = ".github/workflows/deploy.yml"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, github.WorkflowFiles{
				".github/workflows/ci.yml":     {BlobSHA: "7e2b1a0f9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  test:\n    needs: build\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"},
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, dashed", "run 0 job 0 to run 0 job 1, solid"}, drawingOf(t, graph).lineEnds())
			require.Equal(t, []string{
				"level at both ends, bends halfway, ends in an arrowhead",
				"level at both ends, bends halfway, ends in an arrowhead",
				"level at both ends, bends halfway, ends in an arrowhead",
			}, lineShapesOf(t, graph))
		})

		t.Run("the page links a workflow_run run under the run that its run name names, in the next column level with that run, with a solid line from it, where the derived rule picks the run that ended last", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(5*time.Minute)
			lint := runOf(30433703, "Lint", "push", "completed", "success")
			lint.WorkflowPath, lint.CreatedAt, lint.StartedAt, lint.EndedAt = ".github/workflows/lint.yml", started.Add(time.Second), started.Add(time.Second), started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, lint, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI, Lint]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments [success] CI 5m 00s [success] Lint 5m 59s [success] Deploy 0s", visibleTextOf(graph))
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 0 to run 1, solid", "run 0 to run 2, solid"}, drawn.lineEnds())
			require.Greater(t, drawn.runs[2].box.x, drawn.runs[0].box.x+drawn.runs[0].box.width)
			require.Equal(t, drawn.runs[0].box.y, drawn.runs[2].box.y)
		})

		t.Run("the page links a workflow_run run whose workflow file the store does not hold under the run that its run name names, with a solid line from it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Equal(t, "Push 3f2a1c9 Retry payments [success] CI 6m 00s [success] Deploy 0s", visibleTextOf(graph))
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
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, stored))

					page := get(pages, "/repositories/octo-org/payments")

					require.Equal(t, http.StatusOK, page.Code)
					graph := graphOf(page.Body.String())
					require.Equal(t, "Push 3f2a1c9 Retry payments [success] CI 6m 00s [success] Deploy 0s upstream run not found", visibleTextOf(graph))
					require.Contains(t, titlesOf(graph), "Deploy: success, upstream run not found")
					require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 0 to run 1, solid"}, drawingOf(t, graph).lineEnds())
				})
			}
		})

		t.Run("the start point of a manual run says that a person started the run, with the login of that person, below the start point of the commit, with a solid line to the run", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt = started
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release, ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Equal(t, "Push 3f2a1c9 Retry payments Manual run by hubot 3f2a1c9 Retry payments [success] CI 0s [success] Release 0s", visibleTextOf(graph))
			require.Contains(t, titlesOf(graph), "Manual run by hubot: 3f2a1c9 Retry payments")
			require.Len(t, drawn.starts, 2)
			require.Greater(t, drawn.starts[1].y, drawn.starts[0].y+drawn.starts[0].height)
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "start 1 to run 1, solid"}, drawn.lineEnds())
		})

		t.Run("a manual run on the head commit of an open pull request gets the start point Manual run, and the start point of the commit reads Pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			ci := runOf(30433701, "CI", "pull_request", "completed", "success")
			ci.CreatedAt = started
			smoke := runOf(30433705, "Smoke test", "workflow_dispatch", "completed", "success")
			smoke.Actor, smoke.CreatedAt = "hubot", started.Add(time.Hour)
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{smoke, ci}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+head.SHA)

			require.Equal(t, "Pull request #58 Retry refunds 4a5b6c7 Retry on a timeout Manual run by hubot 4a5b6c7 Retry on a timeout [success] CI 0s [success] Smoke test 0s", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("a login too long for the start point of a manual run is cut to fit, and the whole login shows in the title of the start point", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
			release.Actor = "a-very-long-login-of-the-release-team"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{release}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "Manual run by a-very-long-login-… 3f2a1c9")
			require.Contains(t, titlesOf(graph), "Manual run by a-very-long-login-of-the-release-team: 3f2a1c9 Retry payments")
		})

		t.Run("under the graph, the timeline and the details, the list of other runs on the SHA shows each other run and each run downstream of one, with its status icon, its workflow name, its event and a link to the run on GitHub", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			others := otherRunsOf(body)
			details := partOf(t, body, "details")
			require.NotEmpty(t, timelineRowsOf(t, body))
			requireInOrder(t, body, `id="timeline"`, `id="details"`, `id="other-runs"`)
			require.True(t, strings.HasPrefix(textOf(body[strings.Index(body, details)+len(details):]), "Other runs on this SHA"))
			require.Equal(t, []string{"Nightly: failure", "Nightly report: in progress", "Triage: success"}, iconTexts(others))
			require.Contains(t, textOf(others), "[failure] Nightly schedule")
			require.Contains(t, textOf(others), "[in-progress] Nightly report workflow_run")
			require.Contains(t, textOf(others), "[success] Triage issue_comment")
			require.Equal(t, []string{
				"https://github.com/octo-org/payments/actions/runs/30433703",
				"https://github.com/octo-org/payments/actions/runs/30433704",
				"https://github.com/octo-org/payments/actions/runs/30433706",
			}, linkAddresses(others))
			require.NotContains(t, graphOf(page.Body.String()), "Nightly")
		})

		t.Run("a commit with no other run on the SHA shows no list of other runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.NotEmpty(t, graphOf(page.Body.String()))
			require.NotContains(t, page.Body.String(), "Other runs on this SHA")
		})

		t.Run("a commit with only other runs on the SHA draws no graph and lists the other runs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433703, "Nightly", "schedule", "completed", "failure")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Empty(t, graphOf(page.Body.String()))
			require.Equal(t, []string{"Nightly: failure"}, iconTexts(otherRunsOf(page.Body.String())))
		})

		t.Run("the start point of the head commit of an open pull request reads Pull request with its number and title, with the short SHA and the subject", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry refunds", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433700, "CI", "push", "completed", "success")}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+head.SHA)

			require.True(t, strings.HasPrefix(visibleTextOf(graphOf(page.Body.String())), "Pull request #58 Retry refunds 4a5b6c7 Retry on a timeout "))
		})

		t.Run("each box of a run shows its status icon, the name of its workflow and its run time, or its status before it starts, and each box of a job its status icon, its name and its run time, in the order of the run", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, "Push 3f2a1c9 Retry payments [failure] CI 6m 30s [success] build 2m 05s [failure] test 4m 00s [skipped] docs skipped [queued] Deploy waiting [queued] production Waits for approval", visibleTextOf(graphOf(page.Body.String())))
		})

		t.Run("the box of one job shows Waits for approval in place of its status while it waits for approval, the word of its state in place of a run time when it ended with no approval, and its status or its run time otherwise, with the icon and the state word of its title to match", func(t *testing.T) {
			productionFile := github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}
			noReview := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}
			for _, box := range []struct {
				name      string
				job       pipeline.Job
				approvals []pipeline.Approval
				text      string
				title     string
			}{
				{
					name:      "waits for approval",
					job:       pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting", CreatedAt: started, StartedAt: started},
					approvals: []pipeline.Approval{noReview},
					text:      "[queued] deploy Waits for approval",
					title:     "deploy: waits for approval",
				},
				{
					name:  "waits for approval, with no approval that the board read",
					job:   pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting", CreatedAt: started, StartedAt: started},
					text:  "[queued] deploy Waits for approval",
					title: "deploy: waits for approval",
				},
				{
					name:      "ended with no approval",
					job:       pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(41 * time.Minute)},
					approvals: []pipeline.Approval{noReview},
					text:      "[cancelled] deploy cancelled",
					title:     "deploy: cancelled",
				},
				{
					name:  "cancelled at its creation with no approval",
					job:   pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(41 * time.Minute)},
					text:  "[cancelled] deploy 41m 00s",
					title: "deploy: cancelled",
				},
				{
					name:      "ran after its approval",
					job:       pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(7 * time.Minute), EndedAt: started.Add(10 * time.Minute)},
					approvals: []pipeline.Approval{{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(7 * time.Minute)}}},
					text:      "[success] deploy 3m 00s",
					title:     "deploy: success",
				},
				{
					name:      "queued after its approval",
					job:       pipeline.Job{ID: 86201101, Name: "deploy", Status: "queued", CreatedAt: started, StartedAt: started},
					approvals: []pipeline.Approval{{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(time.Minute)}}},
					text:      "[queued] deploy queued",
					title:     "deploy: queued",
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", "waiting", "")
					deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
					deploy.Jobs = []pipeline.Job{box.job}
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, productionFile))
					require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, box.approvals))

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					require.Equal(t, []string{box.text}, jobBoxTextsWithSwitchOff(graph))
					require.Contains(t, titlesOf(graph), box.title)
				})
			}
		})

		t.Run("in a box of more than one job, the icon of a job that waits for approval has the icon of a queued job and the title waits for approval, and a queued job keeps queued", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "waiting", "")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "deploy (1)", Status: "waiting", CreatedAt: started, StartedAt: started},
				{ID: 86201102, Name: "deploy (2)", Status: "queued", CreatedAt: started, StartedAt: started},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      max-parallel: 1\n      matrix:\n        shard: [1, 2]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			var icons []string
			for _, icon := range regexp.MustCompile(`(?s)<g class="job-icon[^"]*".*?</g>`).FindAllString(graphOf(page.Body.String()), -1) {
				icons = append(icons, textOf(icon))
			}
			require.Equal(t, []string{"deploy (1) · 1: waits for approval [queued]", "deploy (2) · 2: queued [queued]"}, icons)
		})

		keepHolder := func(t *testing.T, opened *store.Store, key string) {
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			release := runOf(30433690, "Release", "push", "in_progress", "")
			release.WorkflowPath, release.CreatedAt, release.StartedAt = ".github/workflows/release.yml", started.Add(-time.Hour), started.Add(-time.Hour)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{release}, github.WorkflowFiles{
				".github/workflows/release.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Release\non: push\n" + key + "jobs:\n  release:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./release\n"},
			}))
		}

		t.Run("the box of a pending run shows Waits for and the name of its concurrency group in place of its status, cut to fit, when the board finds the run that holds the group, or Waits for a concurrency group when its group has no name, it has none or no run holds it, and its title gives the whole text with the word of its state", func(t *testing.T) {
			for _, box := range []struct {
				name       string
				status     string
				headBranch string
				key        string
				holderKey  string
				text       string
				titles     []string
			}{
				{
					name:      "a name that fits",
					status:    "pending",
					key:       "concurrency: deploy-${{ github.event_name }}\n",
					holderKey: "concurrency: deploy-push\n",
					text:      "[queued] Deploy Waits for deploy-push",
					titles:    []string{"Deploy: queued", "Waits for deploy-push", "Open Deploy on GitHub"},
				},
				{
					name:      "a name from the repository and the commit",
					status:    "pending",
					key:       "concurrency: ${{ github.repository }}@${{ github.sha }}\n",
					holderKey: "concurrency: octo-org/payments@3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b\n",
					text:      "[queued] Deploy Waits for octo-org/p…",
					titles:    []string{"Deploy: queued", "Waits for octo-org/payments@3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "Open Deploy on GitHub"},
				},
				{
					name:       "a name from the head branch of the run",
					status:     "pending",
					headBranch: "main",
					key:        "concurrency: ${{ github.workflow }}-${{ github.head_ref || github.ref }}\n",
					holderKey:  "concurrency: Deploy-refs/heads/main\n",
					text:       "[queued] Deploy Waits for Deploy-ref…",
					titles:     []string{"Deploy: queued", "Waits for Deploy-refs/heads/main", "Open Deploy on GitHub"},
				},
				{
					name:      "a name too long for the box",
					status:    "pending",
					key:       "concurrency:\n  group: deploy-production\n",
					holderKey: "concurrency: deploy-production\n",
					text:      "[queued] Deploy Waits for deploy-pro…",
					titles:    []string{"Deploy: queued", "Waits for deploy-production", "Open Deploy on GitHub"},
				},
				{
					name:      "a name that no run holds",
					status:    "pending",
					key:       "concurrency: deploy-production\n",
					holderKey: "concurrency: deploy-staging\n",
					text:      "[queued] Deploy Waits for a concurre…",
					titles:    []string{"Deploy: queued", "Waits for a concurrency group", "Open Deploy on GitHub"},
				},
				{
					name:   "a group with no name",
					status: "pending",
					key:    "concurrency: deploy-${{ vars.REGION }}\n",
					text:   "[queued] Deploy Waits for a concurre…",
					titles: []string{"Deploy: queued", "Waits for a concurrency group", "Open Deploy on GitHub"},
				},
				{
					name:   "no group",
					status: "pending",
					text:   "[queued] Deploy Waits for a concurre…",
					titles: []string{"Deploy: queued", "Waits for a concurrency group", "Open Deploy on GitHub"},
				},
				{
					name:   "a queued run with a group",
					status: "queued",
					key:    "concurrency: deploy-production\n",
					text:   "[queued] Deploy queued",
					titles: []string{"Deploy: queued", "Open Deploy on GitHub"},
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", box.status, "")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.HeadBranch = ".github/workflows/deploy.yml", started, box.headBranch
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\n" + box.key + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					if box.holderKey != "" {
						keepHolder(t, storeIn(t, dataFolder), box.holderKey)
					}

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					require.Equal(t, "Push 3f2a1c9 Retry payments "+box.text, visibleTextOf(graph))
					require.Equal(t, append([]string{"The runs and jobs of this commit", "Push: 3f2a1c9 Retry payments"}, box.titles...), titlesOf(graph))
				})
			}
		})

		t.Run("the box of one pending job shows Waits for and the name of the concurrency group of its YAML job in place of its status when the board finds the run or the job that holds the group, or Waits for a concurrency group when the group has no name, the job has none or no run holds it, and a job that waits for approval still shows Waits for approval", func(t *testing.T) {
			for _, box := range []struct {
				name      string
				status    string
				key       string
				holderKey string
				text      string
				titles    []string
			}{
				{
					name:      "a name too long for the box",
					status:    "pending",
					key:       "    concurrency: ${{ github.job }}-production\n",
					holderKey: "concurrency: deploy-production\n",
					text:      "[queued] deploy Waits for deploy-pro…",
					titles:    []string{"deploy: queued", "Waits for deploy-production", "jobs.deploy"},
				},
				{
					name:      "a name that fits",
					status:    "pending",
					key:       "    concurrency: production\n",
					holderKey: "concurrency: production\n",
					text:      "[queued] deploy Waits for production",
					titles:    []string{"deploy: queued", "Waits for production", "jobs.deploy"},
				},
				{
					name:      "a name that no run holds",
					status:    "pending",
					key:       "    concurrency: production\n",
					holderKey: "concurrency: staging\n",
					text:      "[queued] deploy Waits for a concurre…",
					titles:    []string{"deploy: queued", "Waits for a concurrency group", "jobs.deploy"},
				},
				{
					name:   "a group with no name",
					status: "pending",
					key:    "    concurrency: deploy-${{ matrix.region }}\n",
					text:   "[queued] deploy Waits for a concurre…",
					titles: []string{"deploy: queued", "Waits for a concurrency group", "jobs.deploy"},
				},
				{
					name:   "no group",
					status: "pending",
					text:   "[queued] deploy Waits for a concurre…",
					titles: []string{"deploy: queued", "Waits for a concurrency group", "jobs.deploy"},
				},
				{
					name:   "a job that waits for approval",
					status: "waiting",
					key:    "    concurrency: production\n",
					text:   "[queued] deploy Waits for approval",
					titles: []string{"deploy: waits for approval", "jobs.deploy"},
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
					deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: box.status, CreatedAt: started, StartedAt: started}}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\nconcurrency: whole-workflow\njobs:\n  deploy:\n" + box.key + "    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					if box.holderKey != "" {
						keepHolder(t, storeIn(t, dataFolder), box.holderKey)
					}

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					require.Equal(t, []string{box.text}, jobBoxTextsWithSwitchOff(graph))
					require.Equal(t, box.titles, titlesOf(regexp.MustCompile(`(?s)<g class="job[ "].*?</g>`).FindString(graph)))
				})
			}
		})

		t.Run("a run and a job that wait for their concurrency group keep the word of the state queued in a box of more than one job, the timeline and the rows of the details show their status as before, and the name of a group shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "in_progress", "")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt = ".github/workflows/ci.yml", started, started
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "test (1)", Status: "pending", CreatedAt: started, StartedAt: started},
				{ID: 86201102, Name: "test (2)", Status: "in_progress", CreatedAt: started, StartedAt: started},
			}
			deploy := runOf(30433702, "Deploy", "push", "pending", "")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, github.WorkflowFiles{
				".github/workflows/ci.yml":     {BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: CI\non: push\njobs:\n  test:\n    strategy:\n      matrix:\n        shard: [1, 2]\n    concurrency: test-${{ matrix.shard }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"},
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\nconcurrency: <b>deploy</b>\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))
			keepHolder(t, storeIn(t, dataFolder), "concurrency: <b>deploy</b>\n")

			page := get(pages, "/repositories/octo-org/payments").Body.String()
			details := partOf(t, get(pages, "/repositories/octo-org/payments/commits/"+retry.SHA+"/jobs/86201101").Body.String(), "details")

			graph := graphOf(page)
			var icons []string
			for _, icon := range regexp.MustCompile(`(?s)<g class="job-icon[^"]*".*?</g>`).FindAllString(graph, -1) {
				icons = append(icons, textOf(icon))
			}
			require.Equal(t, []string{"test (1) · 1: queued [queued]", "test (2) · 2: in progress [in-progress]"}, icons)
			require.Contains(t, rowTextsOf(timelineRowsOf(t, page)), "run: [queued] Deploy pending")
			require.Contains(t, rowTextsOf(timelineRowsOf(t, page)), "job: [queued] test (1) pending")
			require.Contains(t, jobRowsOf(details)[0], "pending")
			require.Contains(t, titlesOf(graph), "Waits for <b>deploy</b>")
			require.NotContains(t, graph, "<b>")
		})

		t.Run("the box of a run that a newer run of its concurrency group replaced shows Replaced by a newer run in place of its run time, cut to fit, with the icon and the word of its state cancelled and the whole text in its title, a cancelled run with no replacement shows its run time, and the timeline shows the run time of both", func(t *testing.T) {
			for _, box := range []struct {
				name     string
				jobs     []pipeline.Job
				key      string
				newerKey string
				text     string
				titles   []string
			}{
				{
					name:     "a newer run of the group, with no regard to the case of its name",
					key:      "concurrency: deploy-production\n",
					newerKey: "concurrency: Deploy-Production\n",
					text:     "[cancelled] Deploy Replaced by a newer …",
					titles:   []string{"Deploy: cancelled", "Replaced by a newer run"},
				},
				{
					name:     "a newer run of another group",
					key:      "concurrency: deploy-production\n",
					newerKey: "concurrency: deploy-staging\n",
					text:     "[cancelled] Deploy 12s",
					titles:   []string{"Deploy: cancelled"},
				},
				{
					name:     "a run that a newer run cancelled after GitHub created its job",
					jobs:     []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started.Add(2 * time.Second), EndedAt: started.Add(12 * time.Second)}},
					key:      "concurrency: deploy-production\n",
					newerKey: "concurrency: deploy-production\n",
					text:     "[cancelled] Deploy 12s",
					titles:   []string{"Deploy: cancelled"},
				},
				{
					name:     "a group with no name",
					key:      "concurrency: deploy-${{ vars.REGION }}\n",
					newerKey: "concurrency: deploy-production\n",
					text:     "[cancelled] Deploy 12s",
					titles:   []string{"Deploy: cancelled"},
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", "completed", "cancelled")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt, deploy.Jobs = ".github/workflows/deploy.yml", started, started, started.Add(12*time.Second), box.jobs
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\n" + box.key + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
					newer := runOf(30433710, "Deploy", "push", "pending", "")
					newer.WorkflowPath, newer.CreatedAt = ".github/workflows/deploy.yml", started.Add(10*time.Second)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{newer}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Deploy\non: push\n" + box.newerKey + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))

					page := get(pages, "/repositories/octo-org/payments").Body.String()

					runBox := regexp.MustCompile(`(?s)<g class="run[ "].*?</g>`).FindString(graphOf(page))
					require.Equal(t, box.text, visibleTextOf(runBox))
					require.Equal(t, box.titles, titlesOf(runBox))
					require.Contains(t, rowTextsOf(timelineRowsOf(t, page)), "run: [cancelled] Deploy 12s")
				})
			}
		})

		t.Run("each run of the commit that a newer run of its group replaced shows Replaced by a newer run, when their spans overlap, when a run created first waited longest, and when GitHub cancelled one minutes later with 100 more runs created in its span", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			files := github.WorkflowFiles{}
			var replaced, newer []pipeline.Run
			for i, run := range []struct {
				name      string
				createdAt time.Duration
				wait      time.Duration
			}{
				{name: "Deploy", wait: 10 * time.Minute},
				{name: "Build", createdAt: time.Second, wait: 12 * time.Second},
				{name: "Migrate", createdAt: 2 * time.Second, wait: 38 * time.Second},
				{name: "Release", createdAt: 5 * time.Minute, wait: 12 * time.Second},
			} {
				path := ".github/workflows/" + strings.ToLower(run.name) + ".yml"
				files[path] = github.WorkflowFile{BlobSHA: fmt.Sprintf("6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5%d", i), Content: "name: " + run.name + "\non: push\nconcurrency: " + strings.ToLower(run.name) + "-production\njobs:\n  run:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./run\n"}
				cancelled := runOf(30433701+int64(i), run.name, "push", "completed", "cancelled")
				createdAt := started.Add(run.createdAt)
				cancelled.WorkflowPath, cancelled.CreatedAt, cancelled.StartedAt, cancelled.EndedAt = path, createdAt, createdAt, createdAt.Add(run.wait)
				replaced = append(replaced, cancelled)
				newerRun := runOf(30433710+int64(i), run.name, "push", "pending", "")
				newerRun.WorkflowPath, newerRun.CreatedAt = path, createdAt.Add(run.wait-2*time.Second)
				newer = append(newer, newerRun)
			}
			for k := range 100 {
				lint := runOf(30434000+int64(k), "Lint", "push", "completed", "success")
				lint.WorkflowPath, lint.CreatedAt = ".github/workflows/lint.yml", started.Add(5*time.Minute+time.Second+time.Duration(k)*10*time.Millisecond)
				newer = append(newer, lint)
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, replaced, files))
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, newer, files))

			page := get(pages, "/repositories/octo-org/payments").Body.String()

			var boxes []string
			for _, runBox := range regexp.MustCompile(`(?s)<g class="run[ "].*?</g>`).FindAllString(graphOf(page), -1) {
				boxes = append(boxes, visibleTextOf(runBox))
			}
			require.Equal(t, []string{"[cancelled] Deploy Replaced by a newer …", "[cancelled] Build Replaced by a newer …", "[cancelled] Migrate Replaced by a newer …", "[cancelled] Release Replaced by a newer …"}, boxes)
		})

		t.Run("a run deeper in the pipeline that a newer run of its group replaced shows Replaced by a newer run, such as a workflow_run run after its upstream run", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			files := github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\nconcurrency: deploy-production\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}
			ci := runOf(30433700, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(4*time.Minute)
			deploy := runOf(30433701, "Deploy", "workflow_run", "completed", "cancelled")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started.Add(4*time.Minute+5*time.Second), started.Add(4*time.Minute+5*time.Second), started.Add(4*time.Minute+17*time.Second)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, files))
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			newerDeploy := runOf(30433710, "Deploy", "workflow_run", "pending", "")
			newerDeploy.WorkflowPath, newerDeploy.CreatedAt = ".github/workflows/deploy.yml", started.Add(4*time.Minute+15*time.Second)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{newerDeploy}, files))

			page := get(pages, "/repositories/octo-org/payments").Body.String()

			var boxes []string
			for _, runBox := range regexp.MustCompile(`(?s)<g class="run[ "].*?</g>`).FindAllString(graphOf(page), -1) {
				boxes = append(boxes, visibleTextOf(runBox))
			}
			require.Equal(t, []string{"[success] CI 4m 00s", "[cancelled] Deploy Replaced by a newer …"}, boxes)
		})

		t.Run("each box of a run links to its details and its link ↗ to the address of its run on GitHub, each box of one job links to its details, and the other runs on the SHA get no box", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			size := regexp.MustCompile(`<svg class="graph" viewBox="0 0 (\d+) (\d+)" width="(\d+)" height="(\d+)"`).FindStringSubmatch(page.Body.String())
			require.Len(t, size, 5)
			require.Equal(t, []string{size[1], size[2]}, []string{size[3], size[4]})
			require.Regexp(t, `\.graph \{[^}]*max-width: 100%;[^}]*height: auto;`, stylesheetOf(t, pages, page.Body.String()))
		})

		t.Run("a name too long for its box is cut to fit, and the whole name shows as the title of the box", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy the payment service to production", "push", "completed", "success")
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "Migrate the database of the ledger", Status: "completed", Conclusion: "success"}}
			long := retry
			long.Subject = "Add a retry to the payment client and log each retry"
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, long, []pipeline.Run{deploy}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Equal(t, "Push 3f2a1c9 Add a retry to the pa… [success] Deploy the payment s… 0s [success] Migrate the database… 0s", visibleTextOf(graph))
			require.Subset(t, titlesOf(graph), []string{
				"Push: 3f2a1c9 Add a retry to the payment client and log each retry",
				"Deploy the payment service to production: success",
				"Migrate the database of the ledger: success",
			})
		})

		t.Run("a title of a pull request too long for the start point is cut to fit, and the whole title shows as the title of the start point", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			head := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry on a timeout", Author: "Mona Lisa", CommittedAt: retry.CommittedAt}
			pullRequest := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: head.SHA}
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, pullRequest, head, []pipeline.Run{runOf(30433701, "CI", "pull_request", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments/commits/"+head.SHA)

			graph := graphOf(page.Body.String())
			require.True(t, strings.HasPrefix(visibleTextOf(graph), "Pull request #58 Retry the refund clie… 4a5b6c7 Retry on a timeout "))
			require.Contains(t, titlesOf(graph), "Pull request #58 Retry the refund client on a timeout: 4a5b6c7 Retry on a timeout")
		})

		t.Run("a name that just fits its box shows whole", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "Deploy the production", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, visibleTextOf(graphOf(page.Body.String())), "[success] Deploy the production 0s")
		})

		t.Run("a commit with no run draws no graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Contains(t, page.Body.String(), "GitHub has no workflow run for this commit")
			require.Empty(t, graphOf(page.Body.String()))
		})

		t.Run("each text from GitHub in the graph shows as text, never as markup, and a run address that is not a web address gives no link to it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.URL = "javascript:alert(1)"
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>build</i>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, graph, "&lt;b&gt;CI&lt;/b&gt;")
			require.Contains(t, graph, "&lt;i&gt;build&lt;/i&gt;")
			require.NotContains(t, graph, "<b>CI</b>")
			require.NotContains(t, graph, "<i>build</i>")
			require.NotContains(t, graph, "javascript:")
		})

		t.Run("the page gives each job its YAML job from the stored workflow file of its run, and draws each box of jobs in the column of its needs, with a solid line for each need", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "[success] build 1m 00s Test 2 jobs [success] [failure] analyze 2 jobs [success] [in-progress]")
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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "[success] Lint vet 0s [success] release / Publish 0s")
			require.Subset(t, titlesOf(graph), []string{"Lint vet: success", "release / Publish: success"})
		})

		t.Run("a name of a YAML job too long for its box is cut to fit, and the whole name shows as the title of the box", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "Deploy api to production", Status: "completed", Conclusion: "success"},
				{ID: 86201102, Name: "Deploy web to production", Status: "completed", Conclusion: "success"},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  production:\n    name: Deploy ${{ matrix.service }} to production\n    strategy:\n      matrix:\n        service: [api, web]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "Deploy to prod… 2 jobs [success] [success]")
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
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
						{ID: 86201102, Name: "Test 1.26", Status: "completed", Conclusion: "success"},
						{ID: 86201103, Name: "Test 1.27", Status: "completed", Conclusion: "success"},
					}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, stored))

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					drawn := drawingOf(t, graph)
					require.Contains(t, visibleTextOf(graph), "[success] build 0s [success] Test 1.26 0s [success] Test 1.27 0s")
					require.Equal(t, []int{0, 0, 0}, drawn.runs[0].jobColumns())
					require.Equal(t, []string{"start 0 to run 0, solid"}, drawn.lineEnds())
				})
			}
		})

		t.Run("a downstream run gets the YAML jobs of its own workflow file, so the jobs of its matrix share one box and its boxes stand in the columns of their needs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			drawn := drawingOf(t, graph)
			require.Contains(t, visibleTextOf(graph), "[success] Deploy 0s Deploy 2 jobs [success] [success] [success] Smoke test 0s")
			require.Equal(t, []int{0, 1}, drawn.runs[1].jobColumns())
			require.ElementsMatch(t, []string{"start 0 to run 0, solid", "run 0 to run 1, dashed", "run 1 job 0 to run 1 job 1, solid"}, drawn.lineEnds())
		})

		t.Run("each text from a workflow file and from GitHub in a box of many jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{
				{ID: 86201102, Name: "<b>Test</b> <i>1.26</i>", Status: "completed", Conclusion: "success"},
				{ID: 86201103, Name: "<b>Test</b> <i>1.27</i>", Status: "completed", Conclusion: "success"},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  test:\n    name: <b>Test</b> ${{ matrix.go }}\n    strategy:\n      matrix:\n        go: [\"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, visibleTextOf(graph), "<b>Test</b> 2 jobs [success] [success]")
			require.Contains(t, titlesOf(graph), "<b>Test</b> <i>1.26</i> · <i>1.26</i>: success")
			require.NotContains(t, graph, "<b>")
			require.NotContains(t, graph, "<i>")
		})

		t.Run("controls above the graph set the zoom to fit or to 100 % of its natural size, and the graph opens fitted", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			var shown []string
			for _, control := range radioControlsOf(body, "zoom") {
				text := control.label
				if control.on {
					text += " (on)"
				}
				shown = append(shown, text)
			}
			require.Equal(t, []string{"Fit (on)", "100 %"}, shown)
			require.Less(t, strings.Index(body, `name="zoom"`), strings.Index(body, `<svg class="graph"`))
		})

		t.Run("each zoom sets the width of the graph to its share of the natural width of the graph, and fit shrinks a wider graph to its frame and keeps a narrower one at its natural size", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			size := regexp.MustCompile(`<svg class="graph" viewBox="0 0 (\d+) \d+" width="\d+" height="\d+" style="--width: (\d+)px"`).FindStringSubmatch(body)
			require.Len(t, size, 3)
			require.Equal(t, size[1], size[2])
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `\.graph \{[^}]*max-width: 100%;[^}]*height: auto;`, styles)
			require.Regexp(t, `(?s)<div class="graph-controls">.*?<fieldset class="seg zoom">.*?</fieldset>.*?</div>\s*</div>\s*<div class="frame"><div id="graph"><svg class="graph".*?</svg></div></div>`, body)
			controls := radioControlsOf(body, "zoom")
			require.Len(t, controls, 2)
			for _, control := range controls[1:] {
				percent, err := strconv.Atoi(strings.TrimSuffix(control.label, " %"))
				require.NoError(t, err)
				share := strconv.FormatFloat(float64(percent)/100, 'f', -1, 64)
				require.Regexp(t, `\.graph-or-timeline:has\(#`+regexp.QuoteMeta(control.id)+`:checked\) \.graph \{ max-width: none; width: calc\(var\(--width\) \* `+regexp.QuoteMeta(share)+`\); \}`, styles)
			}
		})

		t.Run("with no zoom control on, the graph takes the share of its natural width that the script of the board sets as the free zoom", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Regexp(t, `\.graph-or-timeline:not\(:has\(input\[name="zoom"\]:checked\)\) \.graph \{ max-width: none; width: calc\(var\(--width\) \* var\(--zoom, 1\)\); \}`, stylesheetOf(t, pages, page.Body.String()))
		})

		t.Run("the controls Zoom end with a hidden place for the value of the zoom, which the script of the board fills, outside the parts that an update swaps", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			zoom := elementOf(t, page.Body.String(), `class="seg zoom"`)
			require.True(t, strings.HasSuffix(zoom, `<label for="zoom-100">100 %</label><output class="zoom-level" id="zoom-level" hidden></output></fieldset>`), zoom)
			require.NotContains(t, elementOf(t, page.Body.String(), `id="graph"`), "zoom-level")
		})

		t.Run("the graph stands in a frame that scrolls in both directions, so a graph larger than the frame does not move the page around it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			require.Regexp(t, `<div class="frame"><div id="graph"><svg class="graph"`, body)
			require.Regexp(t, `\.frame \{[^}]*overflow: auto;[^}]*max-height: \d+vh;`, stylesheetOf(t, pages, body))
		})

		t.Run("the toolbar of the graph has a legend: a solid line is recorded, from YAML or exact, and a dashed line is derived", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments").Body.String()

			legend := elementOf(t, page, `class="legend"`)
			require.Equal(t, "Recorded, from YAML or exact Derived", textOf(legend))
			require.Regexp(t, `<span class="dashed">.*Derived</span>`, legend)
			require.Contains(t, elementOf(t, page, `class="toolbar"`), legend)
		})

		t.Run("the switch Show how links are found stands beside the zoom controls above the graph, and is off when the page opens", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			id := switchesOf(body)[0].id
			require.Equal(t, []string{"start 0 to run 0, solid: recorded"}, drawingOf(t, graphOf(body)).labeledLineEnds())
			require.Equal(t, "Push 3f2a1c9 Retry payments [success] CI 0s", visibleTextOf(graphOf(body)))
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `\.graph \.link-label \{[^}]*display: none;`, styles)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.link-label \{ display: inline; \}`, styles)
			require.Regexp(t, `(?s)<div class="graph-or-timeline">.*?<input type="checkbox" id="`+regexp.QuoteMeta(id)+`">.*?<div class="frame"><div id="graph"><svg class="graph".*?</svg></div></div>`, body)
		})

		t.Run("with the switch on, a line from the start point of a commit or of a manual run shows recorded, a line of a need shows from YAML, and a line to a run whose run name names its upstream run shows exact, with no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid: recorded",
				"run 0 job 0 to run 0 job 1, solid: from YAML",
				"run 0 to run 1, solid: exact",
				"start 1 to run 2, solid: recorded",
			}, drawingOf(t, graphOf(page.Body.String())).labeledLineEnds())
		})

		t.Run("with the switch on, a line to a run of the rule ended last shows derived and wait with the time from the end of the upstream run to the creation of the run, in the format of a run time, also when its run name names no run of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 99", ".github/workflows/deploy.yml", started.Add(7*time.Minute+5*time.Second)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			require.ElementsMatch(t, []string{
				"start 0 to run 0, solid: recorded",
				"run 0 to run 1, dashed: derived wait 1m 05s",
			}, drawingOf(t, graphOf(page.Body.String())).labeledLineEnds())
		})

		t.Run("with the switch on, a line to a run of the rule earlier attempt shows derived and earlier attempt, with no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.Attempt, ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = 2, ".github/workflows/ci.yml", started, started.Add(20*time.Minute), started.Add(26*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy, ci}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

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
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt, ci.StartedAt, ci.EndedAt = ".github/workflows/ci.yml", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 99", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, stored))

					page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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

		t.Run("the switch stands in the toolbar that hides with the zoom controls while there is no graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			require.Empty(t, graphOf(body))
			switches := switchesOf(body)
			require.Len(t, switches, 1)
			require.False(t, switches[0].on)
			require.Contains(t, stylesheetOf(t, pages, body), `.graph-or-timeline:not(:has(.graph)) .toolbar, .graph-or-timeline:not(:has(.graph)) .frame { display: none; }`)
			require.Regexp(t, `(?s)<div class="toolbar">.*?<input type="checkbox" id="`+regexp.QuoteMeta(switches[0].id)+`">.*?<fieldset class="seg zoom">.*?</fieldset>.*?</div>\s*</div>\s*<div class="frame">`, body)
		})

		t.Run("with the switch on, a box of one job shows its key line in place of its run time, a box of more than one job shows it in place of its name, and with the switch off each box shows what it showed before", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			graph := graphOf(body)
			id := switchesOf(body)[0].id
			require.Equal(t, []string{"[success] build 1m 00s", "[success] lint 20s", "Test 2 jobs", "[success] Package the app 2m 00s"}, jobBoxTextsWithSwitchOff(graph))
			require.Equal(t, []string{"[success] build jobs.build", "[success] lint jobs.lint", "jobs.test · need… 2 jobs", "[success] Package the app jobs.package · needs tes…"}, jobBoxTextsWithSwitchOn(graph))
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `\.graph \.key-line \{[^}]*display: none;`, styles)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.key-line \{ display: inline; \}`, styles)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+regexp.QuoteMeta(id)+`:checked\) \.graph \.switch-off \{ display: none; \}`, styles)
			require.Contains(t, visibleTextOf(graph), "[success] build 1m 00s [success] lint 20s Test 2 jobs")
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
					pages := pagesOfPayments(t, dataFolder)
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

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					require.Equal(t, []string{"[success] lint jobs.lint", "[success] report jobs.report · needs lint…"}, jobBoxTextsWithSwitchOn(graph))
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
					keyLines: []string{"[success] build jobs.build", "[success] Publish docs no YAML key found", "[success] test jobs.test · needs build"},
					lines:    []string{"start 0 to run 0, solid", "run 0 job 0 to run 0 job 2, solid"},
				},
				"no stored file": {
					stored:   github.WorkflowFiles{},
					keyLines: []string{"[success] build no YAML key found", "[success] Publish docs no YAML key found", "[success] test no YAML key found"},
					lines:    []string{"start 0 to run 0, solid"},
				},
				"a stored file that is not YAML": {
					stored:   github.WorkflowFiles{".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: [push\njobs: {"}},
					keyLines: []string{"[success] build no YAML key found", "[success] Publish docs no YAML key found", "[success] test no YAML key found"},
					lines:    []string{"start 0 to run 0, solid"},
				},
			}
			for name, file := range files {
				t.Run(name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
					ci.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"},
						{ID: 86201102, Name: "Publish docs", Status: "completed", Conclusion: "success"},
						{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success"},
					}
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, file.stored))

					page := get(pages, "/repositories/octo-org/payments")

					graph := graphOf(page.Body.String())
					require.ElementsMatch(t, file.keyLines, jobBoxTextsWithSwitchOn(graph))
					require.ElementsMatch(t, file.lines, drawingOf(t, graph).lineEnds())
				})
			}
		})

		t.Run("each key and each need from a workflow file shows as text in the key line and the title, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  deploy:\n    needs: [\"<b>\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			graph := graphOf(page.Body.String())
			require.Contains(t, titlesOf(graph), "jobs.deploy · needs <b>")
			require.Equal(t, []string{"[success] deploy jobs.deploy · needs <b>"}, jobBoxTextsWithSwitchOn(graph))
			require.NotContains(t, graph, "<b>")
		})
	})

	t.Run("timeline", func(t *testing.T) {
		started := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)

		t.Run("a row stands for each run of the pipeline at every depth in the order of creation, with the icon of its state and the name of its workflow, and under it a row for each of its jobs in the order of the run, with the run time or the status at the right, and the other runs on the SHA get no row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{
				"run: [failure] CI 6m 30s",
				"job: [success] build 2m 05s",
				"job: [failure] test 4m 00s",
				"job: [skipped] docs skipped",
				"run: [success] CodeQL 2m 00s",
				"job: [success] analyze 2m 00s",
				"run: [success] Deploy 3m 00s",
				"job: [success] production 3m 30s",
			}, rowTextsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("the start of the axis shows the creation of the first run as a time of the board, and each other tick reads the minutes after the start at its place on the axis", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(10*time.Second), started.Add(13*time.Minute+10*time.Second)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
				pages := pagesOfPayments(t, dataFolder)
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

				page := get(pages, "/repositories/octo-org/payments")

				body := page.Body.String()
				rows := timelineRowsOf(t, body)
				styles := stylesheetOf(t, pages, body)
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
						require.Regexp(t, `\.timeline \.run-part\.`+row.runPart.class+`[^{]*\{[^}]*background: [^;]+;`, styles, row.title)
					}
				}
			})
		})

		t.Run("the column at the right shows the run time or the status of each row as the boxes of the graph do, and the run time of a run or a job in progress carries its seconds, so it counts up", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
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

				page := get(pages, "/repositories/octo-org/payments")

				body := page.Body.String()
				require.Equal(t, []string{
					"run: [success] CI 1m 00s",
					"job: [success] build 45s",
					"run: [in-progress] Deploy 3m 07s",
					"job: [in-progress] production 2m 05s",
					"job: [queued] smoke queued",
					"job: [skipped] docs skipped",
				}, rowTextsOf(timelineRowsOf(t, body)))
				require.Equal(t, []countedDuration{{seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}}, countedDurationsOf(t, partOf(t, body, "timeline")))
			})
		})

		t.Run("the row of a job that waits for approval shows Waits for approval in the column of the run time and waits for approval as the label of its icon, a job that ended with no approval shows the word of its state there, and a queued job its status", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "waiting", "")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(41 * time.Minute)},
				{ID: 86201102, Name: "production", Status: "waiting", CreatedAt: started, StartedAt: started},
				{ID: 86201103, Name: "test", Status: "queued", CreatedAt: started, StartedAt: started},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\njobs:\n  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./test\n"},
			}))
			require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
				{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
				{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			rows := timelineRowsOf(t, page.Body.String())
			require.Equal(t, []string{
				"job: [cancelled] staging cancelled",
				"job: [queued] production Waits for approval",
				"job: [queued] test queued",
			}, rowTextsOf(rows)[1:])
			require.Equal(t, map[string]string{"in progress": "in-progress", "cancelled": "cancelled", "waits for approval": "queued", "queued": "queued"}, iconsByText(partOf(t, page.Body.String(), "timeline")))
		})

		t.Run("the title of a run part gives the run time of its run or job", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(5*time.Second), started.Add(6*time.Minute+35*time.Second)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(2*time.Minute + 10*time.Second)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			var titles []string
			for _, row := range timelineRowsOf(t, page.Body.String()) {
				titles = append(titles, row.runPart.title)
			}
			require.Equal(t, []string{"run time 6m 30s", "run time 2m 05s"}, titles)
		})

		t.Run("a name too long for its column shows cut with …, and the whole name shows as the title of the row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy the payment service to production", "push", "completed", "success")
			deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = started, started, started.Add(time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "Migrate the database of the ledger", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			var namesAndTitles []string
			for _, row := range timelineRowsOf(t, body) {
				namesAndTitles = append(namesAndTitles, row.name+" | "+row.title)
			}
			require.Equal(t, []string{
				"Deploy the payment service to production | Deploy the payment service to production",
				"Migrate the database of the ledger | Migrate the database of the ledger",
			}, namesAndTitles)
			require.Regexp(t, `\.timeline \.name \{[^}]*overflow: hidden;[^}]*text-overflow: ellipsis;[^}]*white-space: nowrap;`, stylesheetOf(t, pages, body))
		})

		t.Run("each name from GitHub shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>build</i>", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			timeline := partOf(t, page.Body.String(), "timeline")
			require.Equal(t, []string{"run: [success] <b>CI</b> 1m 00s", "job: [success] <i>build</i> 1m 00s"}, rowTextsOf(timelineRowsOf(t, page.Body.String())))
			require.NotContains(t, timeline, "<b>")
			require.NotContains(t, timeline, "<i>")
		})

		t.Run("a commit with no run shows no timeline", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			require.Contains(t, body, "GitHub has no workflow run for this commit")
			require.Equal(t, `<div id="timeline"></div>`, partOf(t, body, "timeline"))
		})

		t.Run("the bar of a job that waited for a runner shows a wait part from its creation to its start, where its run part starts, with the title waited and the wait in the format of a run time", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started.Add(30*time.Second), started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(3 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "success", CreatedAt: started.Add(5 * time.Minute), StartedAt: started.Add(5*time.Minute + 45*time.Second), EndedAt: started.Add(9 * time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
				pages := pagesOfPayments(t, dataFolder)
				now := time.Now()
				deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = now.Add(-10*time.Minute), now.Add(-10*time.Minute)
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "staging", Status: "in_progress", CreatedAt: now.Add(-10 * time.Minute), StartedAt: now.Add(-9 * time.Minute)},
					{ID: 86201102, Name: "production", Status: "queued", CreatedAt: now.Add(-2 * time.Minute)},
				}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := get(pages, "/repositories/octo-org/payments")

				rows := timelineRowsOf(t, page.Body.String())
				require.Equal(t, []string{"Deploy: no wait part", "staging: 0.0–10.0, waited 1m 00s for a runner", "production: 80.0–100.0, waited 2m 00s for a runner"}, waitPartsOf(rows))
				require.Equal(t, []string{"Deploy: in-progress 0.0–100.0", "staging: in-progress 10.0–100.0", "production: no run part"}, runPartsOf(rows))
			})
		})

		t.Run("a job that the store kept with no creation time and a skipped job show no wait part", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", StartedAt: started.Add(time.Minute), EndedAt: started.Add(4 * time.Minute)},
				{ID: 86201102, Name: "docs", Status: "completed", Conclusion: "skipped", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(5 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
				{ID: 86201103, Name: "test", Status: "completed", Conclusion: "success", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(6 * time.Minute), EndedAt: started.Add(10 * time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			require.Equal(t, []string{"CI: no wait part", "build: no wait part", "docs: no wait part", "test: 40.0–60.0, waited 2m 00s for a runner"}, waitPartsOf(timelineRowsOf(t, page.Body.String())))
		})

		t.Run("the bar of a job with an approving review draws its approval part from its creation to the review, with the title waited, the wait for approval in the format of a run time and for approval, and then its wait part from the review to its start, whose title gives the wait for a runner after the approval", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started.Add(30*time.Second), started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "staging", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(2 * time.Minute), EndedAt: started.Add(3 * time.Minute)},
				{ID: 86201102, Name: "production", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(4 * time.Minute), EndedAt: started.Add(5 * time.Minute)},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: Deploy\non: push\njobs:\n  staging:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}))
			require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
				{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(3 * time.Minute)}},
			}))

			page := get(pages, "/repositories/octo-org/payments")

			rows := timelineRowsOf(t, page.Body.String())
			require.Equal(t, []string{"Deploy: no approval part", "staging: no approval part", "production: 10.0–30.0, waited 2m 00s for approval"}, approvalPartsOf(rows))
			require.Equal(t, []string{"Deploy: no wait part", "staging: 10.0–20.0, waited 1m 00s for a runner", "production: 30.0–40.0, waited 1m 00s for a runner"}, waitPartsOf(rows))
			require.Equal(t, []string{"Deploy: success 5.0–100.0", "staging: success 20.0–30.0", "production: success 40.0–50.0"}, runPartsOf(rows))
		})

		t.Run("the approval part of a job that waits for approval ends at the end of the axis, and the job has no wait part and no run part, also when the board read no approval for it", func(t *testing.T) {
			for name, approvals := range map[string][]pipeline.Approval{
				"approval":    {{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}},
				"no approval": nil,
			} {
				t.Run(name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						dataFolder := t.TempDir()
						pages := pagesOfPayments(t, dataFolder)
						opened := storeIn(t, dataFolder)
						now := time.Now()
						deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
						deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", now.Add(-10*time.Minute), now.Add(-10*time.Minute)
						deploy.Jobs = []pipeline.Job{
							{ID: 86201101, Name: "staging", Status: "in_progress", CreatedAt: now.Add(-10 * time.Minute), StartedAt: now.Add(-9 * time.Minute)},
							{ID: 86201102, Name: "production", Status: "waiting", CreatedAt: now.Add(-2 * time.Minute), StartedAt: now.Add(-2 * time.Minute)},
						}
						require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: Deploy\non: push\njobs:\n  staging:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}))
						require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, approvals))

						page := get(pages, "/repositories/octo-org/payments")

						rows := timelineRowsOf(t, page.Body.String())
						require.Equal(t, []string{"Deploy: no approval part", "staging: no approval part", "production: 80.0–100.0, waited 2m 00s for approval"}, approvalPartsOf(rows))
						require.Equal(t, []string{"Deploy: no wait part", "staging: 0.0–10.0, waited 1m 00s for a runner", "production: no wait part"}, waitPartsOf(rows))
						require.Equal(t, []string{"Deploy: in-progress 0.0–100.0", "staging: in-progress 10.0–100.0", "production: no run part"}, runPartsOf(rows))
					})
				})
			}
		})

		t.Run("a job that ended with no approval shows its approval part from its creation to its end, no wait part and no run part, and the word of its state at the right", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "cancelled")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started.Add(30*time.Second), started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201102, Name: "production", Status: "completed", Conclusion: "cancelled", CreatedAt: started.Add(2 * time.Minute), StartedAt: started.Add(2 * time.Minute), EndedAt: started.Add(6 * time.Minute)},
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: Deploy\non: push\njobs:\n  staging:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}))
			require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))

			page := get(pages, "/repositories/octo-org/payments")

			rows := timelineRowsOf(t, page.Body.String())
			require.Equal(t, []string{"Deploy: no approval part", "production: 20.0–60.0, waited 4m 00s for approval"}, approvalPartsOf(rows))
			require.Equal(t, []string{"Deploy: no wait part", "production: no wait part"}, waitPartsOf(rows))
			require.Equal(t, []string{"Deploy: cancelled 5.0–100.0", "production: no run part"}, runPartsOf(rows))
			require.Equal(t, "job: [cancelled] production cancelled", rowTextsOf(rows)[1])
		})

		t.Run("a review that the board keeps after the page loaded splits the bar of its job on the timeline that the next update swaps", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started.Add(30*time.Second), started.Add(10*time.Minute)
			deploy.Jobs = []pipeline.Job{{ID: 86201102, Name: "production", Status: "waiting", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(time.Minute)}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: Deploy\non: push\njobs:\n  staging:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}))
			require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			loaded := get(pages, "/repositories/octo-org/payments").Body.String()
			_, err := opened.KeepJob(context.Background(), deploy.ID, deploy.Attempt, pipeline.Job{ID: 86201102, Name: "production", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(7*time.Minute + 2*time.Second), EndedAt: started.Add(9 * time.Minute)})
			require.NoError(t, err)
			require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
				{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: started.Add(7 * time.Minute)}},
			}))

			follow := followOf(t, loaded)
			fetched := get(pages, follow.fetch).Body.String()

			require.Contains(t, strings.Split(follow.parts, ","), "#timeline")
			rows := timelineRowsOf(t, fetched)
			require.Equal(t, []string{"Deploy: no approval part", "production: 10.0–70.0, waited 6m 00s for approval"}, approvalPartsOf(rows))
			require.Equal(t, []string{"Deploy: no wait part", "production: 70.0–70.3, waited 2s for a runner"}, waitPartsOf(rows))
		})

		t.Run("the wait part has a hatched pattern and the approval part a dotted pattern that no other part and no class of a state has, and a note under the timeline says that the dotted part is the wait for approval, the hatched part the wait for a runner and the solid part the run time", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.CreatedAt, ci.StartedAt, ci.EndedAt = started, started, started.Add(10*time.Minute)
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(time.Minute), EndedAt: started.Add(4 * time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `\.timeline \.wait-part \{[^}]*background: repeating-linear-gradient\(`, styles)
			require.Regexp(t, `\.timeline \.approval-part \{[^}]*background: radial-gradient\(`, styles)
			require.NotRegexp(t, `\.timeline \.approval-part[^{]*\{[^}]*repeating-linear-gradient`, styles)
			require.NotRegexp(t, `\.timeline \.run-part[^{]*\{[^}]*(repeating-linear|radial)-gradient`, styles)
			require.NotRegexp(t, `\.timeline \.wait-part[^{]*\{[^}]*radial-gradient`, styles)
			require.NotRegexp(t, `\.(wait|approval)-part\.`, styles)
			timeline := partOf(t, body, "timeline")
			require.Contains(t, timeline, `<span class="wait-part" `)
			require.True(t, strings.HasSuffix(textOf(timeline), "The dotted part of the bar of a job is the wait for approval, the hatched part the wait for a runner, and the solid part the run time."), textOf(timeline))
		})

		t.Run("above the graph, the controls Show have Graph on and Timeline off, each a radio button with its label", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			ids := map[string]string{}
			for _, control := range radioControlsOf(body, "show") {
				ids[control.label] = regexp.QuoteMeta(control.id)
			}
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+ids["Timeline"]+`:checked\) \.graph-controls, \.graph-or-timeline:has\(#`+ids["Timeline"]+`:checked\) \.frame \{ display: none; \}`, styles)
			require.Regexp(t, `\.graph-or-timeline:has\(#`+ids["Graph"]+`:checked\) \.timeline-frame \{ display: none; \}`, styles)
			require.NotRegexp(t, `(?m)^\s*\.timeline-frame \{[^}]*display: none`, styles)
			wrapper := elementOf(t, body, `class="graph-or-timeline"`)
			require.Regexp(t, `(?s)<input type="radio" name="show" id="`+ids["Graph"]+`".*?<input type="radio" name="show" id="`+ids["Timeline"]+`"`, wrapper)
			require.Regexp(t, `(?s)<div class="graph-controls">.*?id="show-links".*?id="zoom-fit".*?</div>\s*</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, wrapper)
			require.Contains(t, wrapper, `<div class="timeline-frame"><div id="timeline"><div class="timeline">`)
		})

		t.Run("the controls Show stand outside the row of the graph controls and the frame of the graph, so they stay on the page with Timeline on", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			require.Len(t, radioControlsOf(body, "show"), 2)
			require.Empty(t, radioControlsOf(elementOf(t, body, `class="graph-controls"`), "show"))
			require.Empty(t, radioControlsOf(elementOf(t, body, `class="frame"`), "show"))
			require.NotRegexp(t, `:checked\)[^{]*\.show[ ,{]`, stylesheetOf(t, pages, body))
		})

		t.Run("the timeline stands under the graph in a frame that scrolls it sideways, and it fits the width of the page down to its least width", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/payments")

			body := page.Body.String()
			styles := stylesheetOf(t, pages, body)
			require.Regexp(t, `(?s)<svg class="graph".*?</svg></div></div>\s*<div class="timeline-frame"><div id="timeline"><div class="timeline">`, body)
			require.Regexp(t, `\.timeline-frame \{[^}]*overflow-x: auto;`, styles)
			require.Regexp(t, `\.timeline \{[^}]*min-width: \d+px;`, styles)
			require.Regexp(t, `\.timeline \.row \{[^}]*grid-template-columns: [^;]*minmax\(0, 1fr\)`, styles)
		})

		t.Run("the bar of each deploy job whose state is success has the chip <environment> live with its matrix values after ·, also a job of a reusable workflow whose environment its deployment gives and each of two jobs that deployed to one environment, and a job with no environment has none", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, "/repositories/octo-org/payments")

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
				pages := pagesOfPayments(t, dataFolder)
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

				page := get(pages, "/repositories/octo-org/payments")

				body := page.Body.String()
				require.Equal(t, []countedDuration{{seconds: 600, text: "10m 00s"}, {seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}, {seconds: 187, text: "3m 07s"}, {seconds: 125, text: "2m 05s"}}, countedDurationsOf(t, body))
				require.Contains(t, textOf(body), "10m 00s Running for")
				require.Contains(t, visibleTextOf(graphOf(body)), "[success] CI 1m 00s [success] build 45s [in-progress] Deploy 3m 07s [in-progress] production 2m 05s [queued] smoke queued [skipped] docs skipped")
			})
		})

		t.Run("a queued pipeline counts up how long it has run for, and its queued run shows its status, which does not count", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "queued", "")
				deploy.CreatedAt = time.Now().Add(-50 * time.Second)
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "queued"}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := get(pages, "/repositories/octo-org/payments")

				body := page.Body.String()
				require.Equal(t, []countedDuration{{seconds: 50, text: "50s"}}, countedDurationsOf(t, body))
				require.Contains(t, visibleTextOf(graphOf(body)), "[queued] Deploy queued [queued] production queued")
			})
		})

		t.Run("a job that GitHub started after the time of the board counts up from 0 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
				deploy.CreatedAt, deploy.StartedAt = time.Now().Add(-30*time.Second), time.Now().Add(-20*time.Second)
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "production", Status: "in_progress", StartedAt: time.Now().Add(5 * time.Second)}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

				page := get(pages, "/repositories/octo-org/payments")

				require.Equal(t, []countedDuration{{seconds: 30, text: "30s"}, {seconds: 20, text: "20s"}, {seconds: 0, text: "0s"}, {seconds: 20, text: "20s"}, {seconds: 0, text: "0s"}}, countedDurationsOf(t, page.Body.String()))
			})
		})

		t.Run("a pipeline that has completed counts up no duration", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				now := time.Now()
				ci := runOf(30433701, "CI", "push", "completed", "failure")
				ci.CreatedAt, ci.StartedAt, ci.EndedAt = now.Add(-time.Hour), now.Add(-time.Hour), now.Add(-(time.Hour - 4*time.Minute))
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", StartedAt: ci.StartedAt, EndedAt: ci.EndedAt}}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{ci}, nil))

				page := get(pages, "/repositories/octo-org/payments")

				body := page.Body.String()
				require.Contains(t, textOf(body), "4m 00s First queued run to last job")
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
					pages := pagesOfPayments(t, dataFolder)
					keepRetry(t, storeIn(t, dataFolder))

					page := get(pages, commitPath+"/runs/"+id)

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
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{runOf(30433690, "CI", "push", "completed", "success")}, nil))

			var answers []string
			for _, id := range []string{"deploy", "30433703", "30433690", "30433799"} {
				page := get(pages, commitPath+"/runs/"+id)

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
			pages := newPages(t, dataFolder, viewersOf(payments))
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{runOf(30433701, "Ledger CI", "push", "completed", "success")}, nil))

			page := get(pages, "/repositories/octo-org/ledger/commits/"+refunds.SHA+"/runs/30433701")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "Grace Hopper")
			require.NotContains(t, page.Body.String(), "Ledger CI")
		})

		t.Run("in the local mode, the box of each run links to its details at a path from the root of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepRetry(t, opened)
			pages := newPages(t, dataFolder, viewersOf(payments), inLocalMode)

			page := get(pages, commitPath+"/runs/30433702")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Deploy: failure"}, markedBoxes(graphOf(page.Body.String())))
			require.Equal(t, []string{commitPath + "/runs/30433701", commitPath + "/runs/30433702"}, runBoxAddresses(graphOf(page.Body.String())))
		})

		t.Run("the box of each run links to the address of its details, from the address of the board, with the shown branch when the page names one", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := get(pages, "/repositories/octo-org/payments").Body.String()
			onRelease := get(pages, commitPath+"?branch=release%2F1.2").Body.String()

			require.Equal(t, []string{"https://board.example.com" + commitPath + "/runs/30433701", "https://board.example.com" + commitPath + "/runs/30433702"}, runBoxAddresses(graphOf(onMain)))
			require.Equal(t, []string{"https://board.example.com" + commitPath + "/runs/30433701?branch=release%2F1.2", "https://board.example.com" + commitPath + "/runs/30433702?branch=release%2F1.2"}, runBoxAddresses(graphOf(onRelease)))
		})

		t.Run("a link ↗ in the graph at the top right of the box of each run opens the run on GitHub, so it scales with the graph at every zoom", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := get(pages, commitPath)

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
			pages := pagesOfPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := get(pages, commitPath+"/runs/30433702")

			body := page.Body.String()
			details := partOf(t, body, "details")
			requireInOrder(t, body, `id="graph"`, `id="timeline"`, `id="details"`, `id="other-runs"`)
			requireInOrder(t, textOf(details), "[failure] Deploy", "failure", "Open on GitHub")
			require.Contains(t, linksOf(details), "Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702")
		})

		t.Run("the details stand outside the wrapper of the graph and the timeline, whose rules hide the graph or the timeline, so no control of the drawing hides them", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := get(pages, commitPath+"/runs/30433702")

			body := page.Body.String()
			drawingParts := elementOf(t, body, `class="graph-or-timeline"`)
			require.Contains(t, drawingParts, `id="graph"`)
			require.Contains(t, drawingParts, `id="timeline"`)
			require.NotContains(t, drawingParts, `id="details"`)
			require.Contains(t, textOf(partOf(t, body, "details")), "Deploy")
		})

		t.Run("a page of a commit with a graph and no selection shows a hint to select the box of a run or a job in its details, and a commit with no run or with only other runs on the SHA shows no details", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, nil, nil))
			scheduled := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Run the nightly report", Author: "Mona Lisa", CommittedAt: addRetry.CommittedAt.Add(-2 * time.Hour)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, scheduled, []pipeline.Run{runOf(30433680, "Nightly", "schedule", "completed", "success")}, nil))

			withGraph := get(pages, commitPath).Body.String()
			withNoRun := get(pages, "/repositories/octo-org/payments/commits/"+older.SHA).Body.String()
			withOtherRuns := get(pages, "/repositories/octo-org/payments/commits/"+scheduled.SHA).Body.String()

			require.Equal(t, "Select the box of a run or a job in the graph to see its details.", textOf(partOf(t, withGraph, "details")))
			require.Empty(t, textOf(partOf(t, withNoRun, "details")))
			require.Empty(t, textOf(partOf(t, withOtherRuns, "details")))
		})

		t.Run("the details are a part that an update swaps, and on each update the page fetches the address of the selected run, with the shown branch, whose page holds the part once", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepRetry(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := get(pages, commitPath+"/runs/30433702").Body.String()
			onRelease := get(pages, commitPath+"/runs/30433702?branch=release%2F1.2").Body.String()

			require.Contains(t, strings.Split(followOf(t, onMain).parts, ","), "#details")
			require.Equal(t, commitPath+"/runs/30433702", followOf(t, onMain).fetch)
			require.Equal(t, commitPath+"/runs/30433702?branch=release%2F1.2", followOf(t, onRelease).fetch)
			fetched := get(pages, followOf(t, onMain).fetch).Body.String()
			require.Equal(t, 1, strings.Count(fetched, `id="details"`))
			require.Contains(t, textOf(partOf(t, fetched, "details")), "Deploy")
		})

		t.Run("each name from GitHub in the details shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{runOf(30433701, "<b>CI</b>", "push", "completed", "success")}, nil))

			page := get(pages, commitPath+"/runs/30433701")

			details := partOf(t, page.Body.String(), "details")
			require.Contains(t, details, "&lt;b&gt;CI&lt;/b&gt;")
			require.NotContains(t, details, "<b>CI</b>")
		})

		t.Run("the details of a run with an upstream run tell why it started: the name of the workflow of the upstream run and run with its ID as a link to its details, its state, the time of the board when it ended, the wait after it in the format of a run time, and the marks of the link", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepRetry(t, storeIn(t, dataFolder))

			page := get(pages, commitPath+"/runs/30433702")

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, "Why this run started The upstream run CI run 30433701 [success] success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run derived", textOf(elementOf(t, details, `class="why"`)))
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
				{name: "exact", runName: "Deploy after run 30433701", ciAttempt: 1, ciRunTime: 6 * time.Minute, why: "Why this run started The upstream run CI run 30433701 [success] success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run exact"},
				{name: "derived, with a run name that names no run", runName: "Deploy", ciAttempt: 1, ciRunTime: 6 * time.Minute, why: "Why this run started The upstream run CI run 30433701 [success] success, ended 2026-11-20 09:20 UTC Wait after the upstream run 1m 00s Link to the upstream run derived"},
				{name: "derived, with a run name that names no run of the commit", runName: "Deploy after run 30433799", ciAttempt: 1, ciRunTime: 5 * time.Minute, why: "Why this run started The upstream run CI run 30433701 [success] success, ended 2026-11-20 09:19 UTC Wait after the upstream run 2m 00s Link to the upstream run derived"},
				{name: "earlier attempt", runName: "Deploy", ciAttempt: 2, ciRunTime: 20 * time.Minute, why: "Why this run started The upstream run CI run 30433701 attempt 2 [success] success, ended 2026-11-20 09:34 UTC Link to the upstream run derived earlier attempt"},
			}
			for _, link := range links {
				t.Run(link.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.Attempt, ci.CreatedAt, ci.StartedAt, ci.EndedAt = link.ciAttempt, started, started, started.Add(link.ciRunTime)
					deploy := runOf(30433702, "Deploy", "workflow_run", "queued", "")
					deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = link.runName, ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, deployFile))

					page := get(pages, commitPath+"/runs/30433702")

					require.Equal(t, link.why, textOf(elementOf(t, partOf(t, page.Body.String(), "details"), `class="why"`)))
				})
			}
		})

		t.Run("an upstream run that has not completed shows its state, and no end and no wait", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "in_progress", "")
			ci.Attempt, ci.CreatedAt, ci.StartedAt = 2, started, started.Add(10*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.WorkflowPath, deploy.CreatedAt = "Deploy after run 30433701", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, deployFile))

			page := get(pages, commitPath+"/runs/30433702")

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, "Why this run started The upstream run CI run 30433701 attempt 2 [in-progress] in progress Link to the upstream run exact", textOf(elementOf(t, details, `class="why"`)))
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
					pages := pagesOfPayments(t, dataFolder)
					ci := runOf(30433701, "CI", "push", "completed", "success")
					ci.Actor, ci.CreatedAt, ci.StartedAt, ci.EndedAt = "ada-lovelace", started, started, started.Add(6*time.Minute)
					deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
					deploy.Actor, deploy.WorkflowPath, deploy.CreatedAt = "grace-hopper", ".github/workflows/deploy.yml", started.Add(7*time.Minute)
					release := runOf(30433705, "Release", "workflow_dispatch", "completed", "success")
					release.Actor, release.CreatedAt = "hubot", started.Add(time.Hour)
					require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy, release}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on:\n  workflow_run:\n    workflows: [Build]\n    types: [completed]\njobs: {}\n"},
					}))

					page := get(pages, commitPath+"/runs/"+id)

					details := partOf(t, page.Body.String(), "details")
					require.Equal(t, expected, textOf(elementOf(t, details, `class="why"`)))
					require.Equal(t, []string{"Open on GitHub → https://github.com/octo-org/payments/actions/runs/" + id}, linksOf(details))
				})
			}
		})

		t.Run("each name, event and login from GitHub in why the run started shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "<s>push</s>", "completed", "success")
			ci.Actor, ci.CreatedAt, ci.StartedAt, ci.EndedAt = "<i>ada</i>", started, started, started.Add(6*time.Minute)
			deploy := runOf(30433702, "Deploy", "workflow_run", "completed", "success")
			deploy.RunName, deploy.CreatedAt = "Deploy after run 30433701", started.Add(7*time.Minute)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, deploy}, nil))

			ofDeploy := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")
			ofCI := partOf(t, get(pages, commitPath+"/runs/30433701").Body.String(), "details")

			require.Contains(t, ofDeploy, "&lt;b&gt;CI&lt;/b&gt; run 30433701")
			require.Contains(t, ofCI, "&lt;s&gt;push&lt;/s&gt;")
			require.Contains(t, ofCI, "&lt;i&gt;ada&lt;/i&gt;")
			require.NotContains(t, ofDeploy+ofCI, "<b>CI</b>")
			require.NotContains(t, ofCI, "<s>push</s>")
			require.NotContains(t, ofCI, "<i>ada</i>")
		})

		deployWithKey := func(key string) github.WorkflowFiles {
			return github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\n" + key + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}
		}
		waitingDeploy := func() pipeline.Run {
			deploy := runOf(30433702, "Deploy", "push", "pending", "")
			deploy.Actor, deploy.HeadBranch, deploy.WorkflowPath, deploy.CreatedAt = "ada-lovelace", "main", ".github/workflows/deploy.yml", started.Add(time.Minute)
			return deploy
		}
		release := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Release 1.2", Author: "Grace Hopper", CommittedAt: started.Add(-time.Hour)}
		keepReleaseDeploy := func(t *testing.T, opened *store.Store, workflowName, headBranch, key string) {
			releaseDeploy := runOf(30433690, workflowName, "push", "in_progress", "")
			releaseDeploy.HeadBranch, releaseDeploy.WorkflowPath, releaseDeploy.CreatedAt, releaseDeploy.StartedAt = headBranch, ".github/workflows/release.yml", started.Add(-time.Hour), started.Add(-time.Hour)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, "release/1.2", release, []pipeline.Run{releaseDeploy}, github.WorkflowFiles{
				".github/workflows/release.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Release deploy\non: push\n" + key + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))
		}

		t.Run("the details of a run that waits for its concurrency group name the group and the run that holds it, with the name of its workflow and run with its ID as a link to its details on the page of its commit with the shown branch, its state, the short SHA of its commit and its head branch, also on a commit of another branch, and of two runs that hold the group, the one that GitHub created last", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			olderDeploy := runOf(30433680, "Deploy", "push", "in_progress", "")
			olderDeploy.HeadBranch, olderDeploy.WorkflowPath, olderDeploy.CreatedAt, olderDeploy.StartedAt = "main", ".github/workflows/deploy.yml", started.Add(-2*time.Hour), started.Add(-2*time.Hour)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{olderDeploy, waitingDeploy()}, deployWithKey("concurrency: deploy-production\n")))
			keepReleaseDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: Deploy-Production\n")

			onMain := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")
			onRelease := partOf(t, get(pages, commitPath+"/runs/30433702?branch=release%2F1.2").Body.String(), "details")

			require.Equal(t, "Why this run started The event push by ada-lovelace Waits for the concurrency group deploy-production Held by Release deploy run 30433690 [in-progress] in progress · commit 9e8d7c6 · head branch release/1.2", textOf(elementOf(t, onMain, `class="why"`)))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"Release deploy run 30433690 → https://board.example.com/repositories/octo-org/payments/commits/" + release.SHA + "/runs/30433690",
			}, linksOf(onMain))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"Release deploy run 30433690 → https://board.example.com/repositories/octo-org/payments/commits/" + release.SHA + "/runs/30433690?branch=release%2F1.2",
			}, linksOf(onRelease))
		})

		t.Run("a job that holds the group shows its name too and links to the details of its box, and a holder on the same commit links to the same page", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "in_progress", "")
			ci.HeadBranch, ci.WorkflowPath, ci.CreatedAt, ci.StartedAt = "main", ".github/workflows/ci.yml", started, started
			ci.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started, EndedAt: started.Add(time.Minute)},
				{ID: 86201102, Name: "deploy", Status: "queued", CreatedAt: started.Add(time.Minute)},
			}
			files := deployWithKey("concurrency: deploy-production\n")
			files[".github/workflows/ci.yml"] = github.WorkflowFile{BlobSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  deploy:\n    needs: build\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci, waitingDeploy()}, files))

			details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

			require.Equal(t, "Why this run started The event push by ada-lovelace Waits for the concurrency group deploy-production Held by the job deploy of CI run 30433701 [queued] queued · commit 3f2a1c9 · head branch main", textOf(elementOf(t, details, `class="why"`)))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"deploy of CI run 30433701 → https://board.example.com" + commitPath + "/jobs/86201102",
			}, linksOf(details))
		})

		t.Run("a holder among the other runs on its SHA, such as a scheduled run, links to its run on GitHub, and a job of such a run to its job on GitHub, because the board shows no details of such a run", func(t *testing.T) {
			for _, holder := range []struct {
				name  string
				jobs  []pipeline.Job
				key   string
				why   string
				links []string
			}{
				{
					name:  "a run",
					key:   "concurrency: deploy-production\n",
					why:   "Held by Nightly deploy run 30433690 [in-progress] in progress · commit 9e8d7c6 · head branch main",
					links: []string{"Nightly deploy run 30433690 → https://github.com/octo-org/payments/actions/runs/30433690"},
				},
				{
					name:  "a job",
					jobs:  []pipeline.Job{{ID: 86201190, Name: "roll-out", Status: "in_progress", CreatedAt: started.Add(-time.Hour), StartedAt: started.Add(-time.Hour)}},
					key:   "",
					why:   "Held by the job roll-out of Nightly deploy run 30433690 [in-progress] in progress · commit 9e8d7c6 · head branch main",
					links: []string{"roll-out of Nightly deploy run 30433690 → https://github.com/octo-org/payments/actions/runs/30433690/job/86201190"},
				},
			} {
				t.Run(holder.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{waitingDeploy()}, deployWithKey("concurrency: deploy-production\n")))
					nightly := runOf(30433690, "Nightly deploy", "schedule", "in_progress", "")
					nightly.HeadBranch, nightly.WorkflowPath, nightly.CreatedAt, nightly.StartedAt, nightly.Jobs = "main", ".github/workflows/nightly.yml", started.Add(-time.Hour), started.Add(-time.Hour), holder.jobs
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, release, []pipeline.Run{nightly}, github.WorkflowFiles{
						".github/workflows/nightly.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Nightly deploy\non:\n  schedule:\n    - cron: '0 2 * * *'\n" + holder.key + "jobs:\n  roll-out:\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))

					details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

					require.True(t, strings.HasSuffix(textOf(elementOf(t, details, `class="why"`)), holder.why), textOf(elementOf(t, details, `class="why"`)))
					require.Equal(t, append([]string{"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702"}, holder.links...), linksOf(details))
				})
			}
		})

		t.Run("a run whose group has no name shows Waits for a concurrency group in its box and its details name the value of the key that the board does not know, a run with no group tells that the board holds no workflow file of the run or finds no concurrency key in it, and a group that no run holds shows its name and that the board finds no run that holds it, with no link to another run", func(t *testing.T) {
			for _, wait := range []struct {
				name  string
				files github.WorkflowFiles
				why   string
			}{
				{
					name:  "a value that the board does not know",
					files: deployWithKey("concurrency: deploy-${{ vars.REGION }}\n"),
					why:   "Why this run started The event push by ada-lovelace Waits for the concurrency group The board does not know the value vars.region in the concurrency key, so it cannot name the group.",
				},
				{
					name:  "a name that the key does not give",
					files: deployWithKey("concurrency: ${{ '' }}\n"),
					why:   "Why this run started The event push by ada-lovelace Waits for the concurrency group The board cannot name the group from the concurrency key.",
				},
				{
					name: "no workflow file",
					why:  "Why this run started The event push by ada-lovelace Waits for the concurrency group The board holds no workflow file of this run that it can read.",
				},
				{
					name:  "a workflow file that is not YAML",
					files: github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "on: [push\nconcurrency: deploy-production\njobs: {"}},
					why:   "Why this run started The event push by ada-lovelace Waits for the concurrency group The board holds no workflow file of this run that it can read.",
				},
				{
					name:  "no concurrency key",
					files: deployWithKey(""),
					why:   "Why this run started The event push by ada-lovelace Waits for the concurrency group The board finds no concurrency key in the workflow file of this run.",
				},
				{
					name:  "no run that holds the group",
					files: deployWithKey("concurrency: deploy-production\n"),
					why:   "Why this run started The event push by ada-lovelace Waits for the concurrency group deploy-production The board finds no run that holds the group.",
				},
			} {
				t.Run(wait.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{waitingDeploy()}, wait.files))
					keepReleaseDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: deploy-staging\n")

					page := get(pages, commitPath+"/runs/30433702").Body.String()

					details := partOf(t, page, "details")
					require.Equal(t, "Push 3f2a1c9 Retry payments [queued] Deploy Waits for a concurre…", visibleTextOf(graphOf(page)))
					require.Contains(t, titlesOf(graphOf(page)), "Waits for a concurrency group")
					require.Equal(t, wait.why, textOf(elementOf(t, details, `class="why"`)))
					require.Equal(t, []string{"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702"}, linksOf(details))
				})
			}
		})

		t.Run("a page whose selected commit has no run or job that waits for its concurrency group reads no runs of other commits and its details show no concurrency group, and a page whose selected commit has a run or a job that waits reads them", func(t *testing.T) {
			for _, commit := range []struct {
				name   string
				status string
				job    string
				code   int
			}{
				{name: "no wait", status: "queued", job: "queued", code: http.StatusOK},
				{name: "a run that waits", status: "pending", code: http.StatusInternalServerError},
				{name: "a job that waits", status: "in_progress", job: "pending", code: http.StatusInternalServerError},
			} {
				t.Run(commit.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433702, "Deploy", "push", commit.status, "")
					deploy.Actor, deploy.WorkflowPath, deploy.CreatedAt = "mona", ".github/workflows/deploy.yml", started
					if commit.job != "" {
						deploy.Jobs = []pipeline.Job{{ID: 86201102, Name: "deploy", Status: commit.job, CreatedAt: started}}
					}
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					keepReleaseDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: deploy-production\n")
					execute(t, asOperator(t, dataFolder), `UPDATE runs SET created_at = 'yesterday' WHERE id = 30433690`)

					page := get(pages, commitPath+"/runs/30433702")

					require.Equal(t, commit.code, page.Code)
					if commit.code == http.StatusOK {
						require.Equal(t, "Why this run started The event push by mona", textOf(elementOf(t, partOf(t, page.Body.String(), "details"), `class="why"`)))
						return
					}
					require.Contains(t, page.Body.String(), "The board cannot read this commit from its store.")
				})
			}
		})

		t.Run("each name and branch from GitHub or from a workflow file in the wait for a concurrency group shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{waitingDeploy()}, deployWithKey("concurrency: <b>deploy</b>\n")))
			keepReleaseDeploy(t, opened, "<i>Release</i>", "<s>release</s>", "concurrency: <b>deploy</b>\n")

			details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

			require.Contains(t, details, "&lt;b&gt;deploy&lt;/b&gt;")
			require.Contains(t, details, "&lt;i&gt;Release&lt;/i&gt; run 30433690")
			require.Contains(t, details, "&lt;s&gt;release&lt;/s&gt;")
			require.NotContains(t, details, "<b>")
			require.NotContains(t, details, "<i>")
			require.NotContains(t, details, "<s>")
		})

		replacedDeploy := func() pipeline.Run {
			deploy := runOf(30433702, "Deploy", "push", "completed", "cancelled")
			deploy.Actor, deploy.HeadBranch, deploy.WorkflowPath = "ada-lovelace", "main", ".github/workflows/deploy.yml"
			deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = started.Add(time.Minute), started.Add(time.Minute), started.Add(time.Minute+12*time.Second)
			return deploy
		}
		keepNewerDeploy := func(t *testing.T, opened *store.Store, workflowName, headBranch, key string) {
			newerDeploy := runOf(30433710, workflowName, "push", "pending", "")
			newerDeploy.HeadBranch, newerDeploy.WorkflowPath, newerDeploy.CreatedAt = headBranch, ".github/workflows/release.yml", started.Add(time.Minute+10*time.Second)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, "release/1.2", release, []pipeline.Run{newerDeploy}, github.WorkflowFiles{
				".github/workflows/release.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Release deploy\non: push\n" + key + "jobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))
		}

		t.Run("the details of a run that a newer run of its concurrency group replaced name the group and the newer run, with the name of its workflow and run with its ID as a link to its details on the page of its commit with the shown branch, its state, the short SHA of its commit and its head branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{replacedDeploy()}, deployWithKey("concurrency: deploy-production\n")))
			keepNewerDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: Deploy-Production\n")

			onMain := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")
			onRelease := partOf(t, get(pages, commitPath+"/runs/30433702?branch=release%2F1.2").Body.String(), "details")

			require.Equal(t, "Why this run started The event push by ada-lovelace Waited for the concurrency group deploy-production Replaced by Release deploy run 30433710 [queued] queued · commit 9e8d7c6 · head branch release/1.2", textOf(elementOf(t, onMain, `class="why"`)))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"Release deploy run 30433710 → https://board.example.com/repositories/octo-org/payments/commits/" + release.SHA + "/runs/30433710",
			}, linksOf(onMain))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"Release deploy run 30433710 → https://board.example.com/repositories/octo-org/payments/commits/" + release.SHA + "/runs/30433710?branch=release%2F1.2",
			}, linksOf(onRelease))
		})

		t.Run("a newer run among the other runs on its SHA, such as a scheduled run, links to its run on GitHub, because the board shows no details of such a run, and its group comes from its head branch", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{replacedDeploy()}, deployWithKey("concurrency: deploy-${{ github.ref }}\n")))
			nightly := runOf(30433710, "Nightly deploy", "schedule", "pending", "")
			nightly.HeadBranch, nightly.WorkflowPath, nightly.CreatedAt = "main", ".github/workflows/nightly.yml", started.Add(time.Minute+10*time.Second)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, release, []pipeline.Run{nightly}, github.WorkflowFiles{
				".github/workflows/nightly.yml": {BlobSHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Content: "name: Nightly deploy\non:\n  schedule:\n    - cron: '0 2 * * *'\nconcurrency: deploy-${{ github.ref }}\njobs:\n  roll-out:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

			require.Equal(t, "Why this run started The event push by ada-lovelace Waited for the concurrency group deploy-refs/heads/main Replaced by Nightly deploy run 30433710 [queued] queued · commit 9e8d7c6 · head branch main", textOf(elementOf(t, details, `class="why"`)))
			require.Equal(t, []string{
				"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702",
				"Nightly deploy run 30433710 → https://github.com/octo-org/payments/actions/runs/30433710",
			}, linksOf(details))
		})

		t.Run("a cancelled run with no newer run of its group, with a job, or whose group has no name shows no concurrency group in its details", func(t *testing.T) {
			for _, run := range []struct {
				name     string
				jobs     []pipeline.Job
				key      string
				newerKey string
			}{
				{name: "no newer run of the group", key: "concurrency: deploy-production\n", newerKey: "concurrency: deploy-staging\n"},
				{name: "a job", jobs: []pipeline.Job{{ID: 86201102, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started.Add(time.Minute)}}, key: "concurrency: deploy-production\n", newerKey: "concurrency: deploy-production\n"},
				{name: "a group with no name", key: "concurrency: deploy-${{ vars.REGION }}\n", newerKey: "concurrency: deploy-production\n"},
			} {
				t.Run(run.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := replacedDeploy()
					deploy.Jobs = run.jobs
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, deployWithKey(run.key)))
					keepNewerDeploy(t, opened, "Release deploy", "release/1.2", run.newerKey)

					details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

					require.Equal(t, "Why this run started The event push by ada-lovelace", textOf(elementOf(t, details, `class="why"`)))
					require.Equal(t, []string{"Open on GitHub → https://github.com/octo-org/payments/actions/runs/30433702"}, linksOf(details))
				})
			}
		})

		t.Run("a page whose selected commit has no run that completed cancelled with no job reads no runs created in a span, and a page whose selected commit has one reads them", func(t *testing.T) {
			for _, commit := range []struct {
				name       string
				conclusion string
				jobs       []pipeline.Job
				code       int
			}{
				{name: "a run that failed with no job", conclusion: "failure", code: http.StatusOK},
				{name: "a cancelled run with a job", conclusion: "cancelled", jobs: []pipeline.Job{{ID: 86201102, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started.Add(time.Minute)}}, code: http.StatusOK},
				{name: "a cancelled run with no job", conclusion: "cancelled", code: http.StatusInternalServerError},
			} {
				t.Run(commit.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := replacedDeploy()
					deploy.Conclusion, deploy.Jobs = commit.conclusion, commit.jobs
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, deployWithKey("concurrency: deploy-production\n")))
					keepNewerDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: deploy-production\n")
					execute(t, asOperator(t, dataFolder), `UPDATE runs SET started_at = 'yesterday' WHERE id = 30433710`)

					page := get(pages, commitPath+"/runs/30433702")

					require.Equal(t, commit.code, page.Code)
					if commit.code == http.StatusOK {
						require.Equal(t, "Why this run started The event push by ada-lovelace", textOf(elementOf(t, partOf(t, page.Body.String(), "details"), `class="why"`)))
						return
					}
					require.Contains(t, page.Body.String(), "The board cannot read this commit from its store.")
				})
			}
		})

		t.Run("each name and branch from GitHub or from a workflow file in the replacement shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{replacedDeploy()}, deployWithKey("concurrency: <b>deploy</b>\n")))
			keepNewerDeploy(t, opened, "<i>Release</i>", "<s>release</s>", "concurrency: <b>deploy</b>\n")

			details := partOf(t, get(pages, commitPath+"/runs/30433702").Body.String(), "details")

			require.Contains(t, details, "&lt;b&gt;deploy&lt;/b&gt;")
			require.Contains(t, details, "&lt;i&gt;Release&lt;/i&gt; run 30433710")
			require.Contains(t, details, "&lt;s&gt;release&lt;/s&gt;")
			require.NotContains(t, details, "<b>")
			require.NotContains(t, details, "<i>")
			require.NotContains(t, details, "<s>")
		})

		t.Run("the address of the commit with jobs/ and the ID of a job of a run of its pipeline at every depth shows the page of that commit, and marks the box that holds the job and no other box, also when the job is not the first of a box of more than one job", func(t *testing.T) {
			marked := map[string]string{"86201101": "build: success", "86201103": "Test: 2 jobs", "86201104": "Test: 2 jobs", "86201102": "deploy: failure"}
			for id, box := range marked {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					keepMatrix(t, storeIn(t, dataFolder))

					page := get(pages, commitPath+"/jobs/"+id)

					body := page.Body.String()
					require.Equal(t, http.StatusOK, page.Code)
					require.Contains(t, textOf(partOf(t, body, "commit-header")), retry.SHA+" Retry payments Ada Lovelace")
					require.Equal(t, []string{box}, markedBoxes(graphOf(body)))
				})
			}
		})

		t.Run("an ID that is not a number, the ID of a job of an other run on the SHA, of a job of another commit, or of no job gets 404 with the message that the board holds no job with this ID on this commit, and no data of the commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			older := pipeline.Commit{SHA: addRetry.Parents[0], Subject: "Start the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(-time.Hour)}
			olderCI := runOf(30433690, "CI", "push", "completed", "success")
			olderCI.Jobs = []pipeline.Job{{ID: 86201190, Name: "build", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, older, []pipeline.Run{olderCI}, nil))

			var answers []string
			for _, id := range []string{"build", "86201106", "86201190", "86201199"} {
				page := get(pages, commitPath+"/jobs/"+id)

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
			pages := newPages(t, dataFolder, viewersOf(payments))
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledger)
			refunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt}
			ledgerCI := runOf(30433701, "Ledger CI", "push", "completed", "success")
			ledgerCI.Jobs = []pipeline.Job{{ID: 86201101, Name: "reconcile", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, refunds, []pipeline.Run{ledgerCI}, nil))

			page := get(pages, "/repositories/octo-org/ledger/commits/"+refunds.SHA+"/jobs/86201101")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, page.Body.String(), "Add the ledger of refunds")
			require.NotContains(t, page.Body.String(), "reconcile")
		})

		t.Run("in the local mode, each box of jobs links to its details at a path from the root of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{payments}))
			keepMatrix(t, opened)
			pages := newPages(t, dataFolder, viewersOf(payments), inLocalMode)

			page := get(pages, commitPath+"/jobs/86201103")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"Test: 2 jobs"}, markedBoxes(graphOf(page.Body.String())))
			require.Subset(t, linkAddresses(graphOf(page.Body.String())), []string{commitPath + "/jobs/86201101", commitPath + "/jobs/86201103", commitPath + "/jobs/86201102"})
		})

		t.Run("the box of one job links to the details of its job, the name and the count of a box of more than one job link to the details of the box through its first job, and each icon keeps its link to its job on GitHub, each link with the shown branch when the page names one", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))
			commitAddress := "https://board.example.com" + commitPath

			onMain := graphOf(get(pages, commitPath).Body.String())
			onRelease := graphOf(get(pages, commitPath+"?branch=release%2F1.2").Body.String())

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
				"86201101": "[success] build Run CI YAML key jobs.build Needs none",
				"86201104": "Test Run CI YAML key jobs.test Needs build",
				"86201102": "[failure] deploy Run Deploy YAML key jobs.deploy Needs none",
			}
			runs := map[string]string{"86201101": "CI → https://board.example.com" + commitPath + "/runs/30433701", "86201104": "CI → https://board.example.com" + commitPath + "/runs/30433701", "86201102": "Deploy → https://board.example.com" + commitPath + "/runs/30433702"}
			for id, expected := range details {
				t.Run(id, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					keepMatrix(t, storeIn(t, dataFolder))

					page := get(pages, commitPath+"/jobs/"+id)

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
					pages := pagesOfPayments(t, dataFolder)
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

					page := get(pages, commitPath+"/jobs/86201102")

					require.Contains(t, textOf(partOf(t, page.Body.String(), "details")), "YAML key jobs.report "+expected)
				})
			}
		})

		t.Run("a box with no YAML key shows no YAML key found, and no needs", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "CI", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, nil))

			page := get(pages, commitPath+"/jobs/86201101")

			shown := textOf(partOf(t, page.Body.String(), "details"))
			require.Contains(t, shown, "YAML key no YAML key found")
			require.NotContains(t, shown, "Needs")
		})

		t.Run("the details of a box with jobs that wait for their concurrency group show the group and its holder above the table of the jobs as the details of a run do, and two jobs of the box that wait for one group show it once", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
			deploy.HeadBranch, deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = "main", ".github/workflows/deploy.yml", started, started
			deploy.Jobs = []pipeline.Job{
				{ID: 86201201, Name: "deploy (east)", Status: "pending", CreatedAt: started.Add(time.Minute)},
				{ID: 86201202, Name: "deploy (west)", Status: "pending", CreatedAt: started.Add(time.Minute)},
				{ID: 86201203, Name: "deploy (north)", Status: "in_progress", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(time.Minute)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      matrix:\n        region: [east, west, north]\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			details := partOf(t, get(pages, commitPath+"/jobs/86201201").Body.String(), "details")

			require.Equal(t, "Run Deploy YAML key jobs.deploy Needs none Waits for the concurrency group deploy-production Held by the job deploy (north) of Deploy run 30433702 [in-progress] in progress · commit 3f2a1c9 · head branch main", textOf(elementOf(t, details, `class="yaml"`)))
			requireInOrder(t, details, "Waits for the concurrency group", "<table>")
			require.Contains(t, linksOf(details), "deploy (north) of Deploy run 30433702 → https://board.example.com"+commitPath+"/jobs/86201203")
		})

		t.Run("the box of one job that waits shows Waits for a concurrency group when the board finds no name or no holder, and the details of the box say what the board cannot find, with no link to another run", func(t *testing.T) {
			for _, wait := range []struct {
				name string
				file string
				why  string
			}{
				{
					name: "a value that the board does not know",
					file: "name: Deploy\non: push\njobs:\n  deploy:\n    concurrency: deploy-${{ vars.REGION }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n",
					why:  "Waits for the concurrency group The board does not know the value vars.region in the concurrency key, so it cannot name the group.",
				},
				{
					name: "no workflow file",
					why:  "Waits for the concurrency group The board holds no workflow file of the run that it can read.",
				},
				{
					name: "a YAML job with no concurrency key",
					file: "name: Deploy\non: push\nconcurrency: whole-workflow\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n",
					why:  "Waits for the concurrency group The board knows no concurrency group of the job from the workflow file of the run.",
				},
				{
					name: "no run that holds the group",
					file: "name: Deploy\non: push\njobs:\n  deploy:\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n",
					why:  "Waits for the concurrency group deploy-production The board finds no run that holds the group.",
				},
			} {
				t.Run(wait.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
					deploy.Jobs = []pipeline.Job{{ID: 86201201, Name: "deploy", Status: "pending", CreatedAt: started.Add(time.Minute)}}
					var files github.WorkflowFiles
					if wait.file != "" {
						files = github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: wait.file}}
					}
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, files))
					keepReleaseDeploy(t, opened, "Release deploy", "release/1.2", "concurrency: deploy-staging\n")

					page := get(pages, commitPath+"/jobs/86201201").Body.String()

					details := partOf(t, page, "details")
					require.Equal(t, []string{"[queued] deploy Waits for a concurre…"}, jobBoxTextsWithSwitchOff(graphOf(page)))
					require.True(t, strings.HasSuffix(textOf(elementOf(t, details, `class="yaml"`)), wait.why), textOf(elementOf(t, details, `class="yaml"`)))
					require.Equal(t, []string{"Deploy → https://board.example.com" + commitPath + "/runs/30433702"}, linksOf(elementOf(t, details, `class="yaml"`)))
				})
			}
		})

		t.Run("the details of a box of jobs with no job that waits for its concurrency group show no concurrency group", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433702, "Deploy", "push", "in_progress", "")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
			deploy.Jobs = []pipeline.Job{{ID: 86201201, Name: "deploy", Status: "queued", CreatedAt: started.Add(time.Minute)}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    concurrency: deploy-production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			details := partOf(t, get(pages, commitPath+"/jobs/86201201").Body.String(), "details")

			require.Equal(t, "Run Deploy YAML key jobs.deploy Needs none", textOf(elementOf(t, details, `class="yaml"`)))
		})

		t.Run("on each update the page fetches the address of the selected job, with the shown branch, whose page holds the details once", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepMatrix(t, opened)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}}))

			onMain := get(pages, commitPath+"/jobs/86201104").Body.String()
			onRelease := get(pages, commitPath+"/jobs/86201104?branch=release%2F1.2").Body.String()

			require.Equal(t, commitPath+"/jobs/86201104", followOf(t, onMain).fetch)
			require.Equal(t, commitPath+"/jobs/86201104?branch=release%2F1.2", followOf(t, onRelease).fetch)
			fetched := get(pages, followOf(t, onMain).fetch).Body.String()
			require.Equal(t, 1, strings.Count(fetched, `id="details"`))
			require.Contains(t, textOf(partOf(t, fetched, "details")), "YAML key jobs.test")
		})

		t.Run("each name, key and need in the details of a box of jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ci := runOf(30433701, "<b>CI</b>", "push", "completed", "success")
			ci.WorkflowPath, ci.CreatedAt = ".github/workflows/ci.yml", started
			ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>deploy</i>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
				".github/workflows/ci.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "on: push\njobs:\n  \"<u>deploy</u>\":\n    name: \"<i>deploy</i>\"\n    needs: [\"<s>\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, commitPath+"/jobs/86201101")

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
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
			deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(6*time.Minute)
			deploy.Jobs = []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(5 * time.Second), EndedAt: started.Add(time.Minute)},
				{ID: 86201103, Name: "deploy (us)", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(2*time.Minute + 40*time.Second), EndedAt: started.Add(5*time.Minute + 40*time.Second)},
				{ID: 86201102, Name: "deploy (eu)", Status: "completed", Conclusion: "success", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(time.Minute + 20*time.Second), EndedAt: started.Add(3*time.Minute + 20*time.Second)},
			}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, deployMatrixFile("eu", "us")))

			page := get(pages, commitPath+"/jobs/86201102")

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, []string{
				"[failure] deploy (us) ↗ us production 2026-11-20 09:16 UTC 1m 40s 3m 00s",
				"[success] deploy (eu) ↗ eu production 2026-11-20 09:15 UTC 20s 2m 00s",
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
				pages := pagesOfPayments(t, dataFolder)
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

				ofBuild := partOf(t, get(pages, commitPath+"/jobs/86201101").Body.String(), "details")
				ofDeploy := partOf(t, get(pages, commitPath+"/jobs/86201102").Body.String(), "details")

				require.Equal(t, []string{"[success] build ↗ – – 1999-12-31 23:51 UTC 1m 00s 1m 00s"}, jobRowsOf(ofBuild))
				require.Equal(t, []string{
					"[queued] deploy (a) ↗ a production – 40s queued",
					"[skipped] deploy (b) ↗ b production – – skipped",
					"[success] deploy (c) ↗ c production 1999-12-31 23:54 UTC – 1m 00s",
					"[success] deploy (d) ↗ d production 1999-12-31 23:55 UTC – 2m 00s",
					"[in-progress] deploy (e) ↗ e production 1999-12-31 23:59 UTC 20s 30s",
					"[cancelled] deploy (f) ↗ f production – – 0s",
				}, jobRowsOf(ofDeploy))
				require.Equal(t, []countedDuration{{seconds: 40, text: "40s"}, {seconds: 30, text: "30s"}}, countedDurationsOf(t, ofDeploy))
				require.Empty(t, countedDurationsOf(t, ofBuild))
			})
		})

		t.Run("each name, matrix value and environment in the rows of the jobs shows as text, never as markup", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "completed", "success")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "<i>deploy</i> <b>eu</b>", Status: "completed", Conclusion: "success"}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c", Content: "on: push\njobs:\n  deploy:\n    name: \"<i>deploy</i> ${{ matrix.region }}\"\n    strategy:\n      matrix:\n        region: [\"<b>eu</b>\"]\n    environment: \"<u>prod</u>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, commitPath+"/jobs/86201101")

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, []string{"[success] <i>deploy</i> <b>eu</b> ↗ <b>eu</b> <u>prod</u> – – 0s"}, jobRowsOf(details))
			for _, markup := range []string{"<i>deploy</i>", "<b>eu</b>", "<u>prod</u>"} {
				require.NotContains(t, details, markup)
			}
		})

		t.Run("a job whose workflow file names no environment shows the environment of its deployment in its row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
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

			page := get(pages, commitPath+"/jobs/86201101")

			require.Equal(t, []string{"[success] call-deploy / netlify-deploy ↗ – production – – 0s"}, jobRowsOf(partOf(t, page.Body.String(), "details")))
		})

		t.Run("the row of a job that waits for approval shows Waits for approval in the column of the run time and waits for approval as the label of its icon, and a job that ended with no approval shows the word of its state there", func(t *testing.T) {
			productionFile := github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}
			for _, box := range []struct {
				name  string
				job   pipeline.Job
				row   string
				icons map[string]string
			}{
				{
					name:  "waits for approval",
					job:   pipeline.Job{ID: 86201101, Name: "deploy", Status: "waiting"},
					row:   "[queued] deploy ↗ – production – – Waits for approval",
					icons: map[string]string{"waits for approval": "queued"},
				},
				{
					name:  "ended with no approval",
					job:   pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(41 * time.Minute)},
					row:   "[cancelled] deploy ↗ – production " + started.UTC().Format("2006-01-02 15:04 UTC") + " – cancelled",
					icons: map[string]string{"cancelled": "cancelled"},
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", "waiting", "")
					deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
					deploy.Jobs = []pipeline.Job{box.job}
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, productionFile))
					require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))

					page := get(pages, commitPath+"/jobs/86201101")

					details := partOf(t, page.Body.String(), "details")
					require.Equal(t, []string{box.row}, jobRowsOf(details))
					require.Equal(t, box.icons, iconsByText(regexp.MustCompile(`(?s)<tbody>.*?</tbody>`).FindString(details)))
				})
			}
		})

		t.Run("a job that waits for approval shows – for its wait, also when the board read no approval for it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			deploy := runOf(30433701, "Deploy", "push", "waiting", "")
			deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "waiting", CreatedAt: started, StartedAt: started}}
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
			}))

			page := get(pages, commitPath+"/jobs/86201101")

			details := partOf(t, page.Body.String(), "details")
			require.Equal(t, []string{"[queued] deploy ↗ – production – – Waits for approval"}, jobRowsOf(details))
			require.Empty(t, approvalsOf(details))
		})

		t.Run("approval", func(t *testing.T) {
			productionFile := github.WorkflowFiles{".github/workflows/deploy.yml": {BlobSHA: "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}}
			keepDeployWith := func(t *testing.T, opened *store.Store, status, conclusion string, approvals ...pipeline.Approval) {
				deploy := runOf(30433701, "Deploy", "push", status, conclusion)
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: status, Conclusion: conclusion, CreatedAt: started, StartedAt: started}}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, productionFile))
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, approvals))
			}
			reviewedAt := time.Date(2026, 11, 20, 9, 20, 41, 0, time.UTC)

			shown := []struct {
				name       string
				status     string
				conclusion string
				approval   pipeline.Approval
				text       string
			}{
				{
					name:   "an approval with no review of a job that has not completed shows that the job waits for approval and who can approve it, each person by login, then each team by name, in the order of GitHub",
					status: "waiting",
					approval: pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{
						{Name: "octocat"}, {Name: "Release Managers", Team: true}, {Name: "hubot"}, {Name: "SRE", Team: true},
					}},
					text: "Approval of production Waits for approval. Can approve: octocat, hubot, the team Release Managers, the team SRE. Open the run on GitHub ↗",
				},
				{
					name:     "an approval that only teams can give names each team",
					status:   "waiting",
					approval: pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "Release Managers", Team: true}, {Name: "SRE", Team: true}}},
					text:     "Approval of production Waits for approval. Can approve: the team Release Managers, the team SRE. Open the run on GitHub ↗",
				},
				{
					name:     "an approval with no reviewer says that GitHub names no reviewer that the board can read",
					status:   "waiting",
					approval: pipeline.Approval{Environment: "production"},
					text:     "Approval of production Waits for approval. GitHub names no reviewer that the board can read. Open the run on GitHub ↗",
				},
				{
					name:   "an approved review shows Approved by with the login of the reviewer, the time of the review as a time of the board and the comment",
					status: "in_progress",
					approval: pipeline.Approval{
						Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}},
						Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Ship it", ReviewedAt: reviewedAt},
					},
					text: "Approval of production Approved by hubot at 2026-11-20 09:20 UTC : Ship it Open the run on GitHub ↗",
				},
				{
					name:       "a rejected review with no comment and no time shows Rejected by with the login of the reviewer, and no comment and no time",
					status:     "completed",
					conclusion: "failure",
					approval:   pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: false, ReviewedBy: "hubot"}},
					text:       "Approval of production Rejected by hubot Open the run on GitHub ↗",
				},
				{
					name:   "a job that waits while its approval holds the review of an earlier wait of its environment shows that it waits, and who can approve it",
					status: "waiting",
					approval: pipeline.Approval{
						Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}},
						Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Ship it", ReviewedAt: reviewedAt},
					},
					text: "Approval of production Waits for approval. Can approve: mona. Open the run on GitHub ↗",
				},
				{
					name:     "a job that left its wait while its approval has no review shows that its wait ended with no review",
					status:   "in_progress",
					approval: pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
					text:     "Approval of production The wait ended with no review. Open the run on GitHub ↗",
				},
				{
					name:       "a completed job whose approval has no review shows that its wait ended with no review",
					status:     "completed",
					conclusion: "cancelled",
					approval:   pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
					text:       "Approval of production The wait ended with no review. Open the run on GitHub ↗",
				},
			}
			for _, box := range shown {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					keepDeployWith(t, storeIn(t, dataFolder), box.status, box.conclusion, box.approval)

					page := get(pages, commitPath+"/jobs/86201101")

					approvals := approvalsOf(partOf(t, page.Body.String(), "details"))
					require.Equal(t, box.text, textOf(approvals))
					require.Equal(t, []string{"Open the run on GitHub ↗ → https://github.com/octo-org/payments/actions/runs/30433701"}, linksOf(approvals))
				})
			}

			t.Run("the time of a review is a time of the board, which the page shows in the time zone of the viewer", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployWith(t, storeIn(t, dataFolder), "in_progress", "", pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: reviewedAt}})

				page := get(pages, commitPath+"/jobs/86201101")

				require.Equal(t, []shownTime{{datetime: "2026-11-20T09:20:41Z", text: "2026-11-20 09:20 UTC"}}, shownTimesOf(approvalsOf(partOf(t, page.Body.String(), "details"))))
			})

			t.Run("a review that the board keeps after the page loaded shows in the details that the next update swaps", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepDeployWith(t, opened, "waiting", "", pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}})
				loaded := get(pages, commitPath+"/jobs/86201101").Body.String()
				_, err := opened.KeepJob(context.Background(), 30433701, 1, pipeline.Job{ID: 86201101, Name: "deploy", Status: "in_progress", CreatedAt: started, StartedAt: reviewedAt.Add(2 * time.Second)})
				require.NoError(t, err)
				require.NoError(t, opened.KeepApprovals(context.Background(), 30433701, 1, []pipeline.Approval{
					{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: reviewedAt}},
				}))

				follow := followOf(t, loaded)
				fetched := get(pages, follow.fetch).Body.String()

				require.Contains(t, strings.Split(follow.parts, ","), "#details")
				require.Equal(t, "Approval of production Approved by octocat at 2026-11-20 09:20 UTC : Ship it Open the run on GitHub ↗", textOf(approvalsOf(partOf(t, fetched, "details"))))
			})

			t.Run("a box of more than one job shows each approval of its jobs once, in the order of the jobs, and two jobs of one environment show it once", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "waiting", "")
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "deploy (staging)", Status: "waiting", CreatedAt: started, StartedAt: started},
					{ID: 86201102, Name: "deploy (production)", Status: "waiting", CreatedAt: started, StartedAt: started},
					{ID: 86201103, Name: "deploy (Staging)", Status: "waiting", CreatedAt: started, StartedAt: started},
				}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
					".github/workflows/deploy.yml": {BlobSHA: "3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      matrix:\n        env: [staging, production, Staging]\n    environment: ${{ matrix.env }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
				}))
				var deployments []pipeline.Deployment
				for i, environment := range []string{"staging", "production", "Staging"} {
					deployment := deployed(int64(1801+i), environment, retry.SHA, "waiting")
					deployment.JobID = int64(86201101 + i)
					deployments = append(deployments, deployment)
				}
				keepDeployments(t, opened, deployments...)
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
					{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
					{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}},
				}))

				page := get(pages, commitPath+"/jobs/86201101")

				require.Equal(t, "Approval of staging Waits for approval. Can approve: hubot. Open the run on GitHub ↗ Approval of production Waits for approval. Can approve: octocat. Open the run on GitHub ↗", textOf(approvalsOf(partOf(t, page.Body.String(), "details"))))
			})

			for _, box := range []struct {
				name string
				jobs []pipeline.Job
			}{
				{
					name: "a box whose later job of an environment waits, while an earlier job of that environment ended after a review, shows that the environment waits and who can approve it",
					jobs: []pipeline.Job{
						{ID: 86201101, Name: "deploy (1)", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(2 * time.Minute), EndedAt: started.Add(4 * time.Minute)},
						{ID: 86201102, Name: "deploy (2)", Status: "waiting", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(4 * time.Minute)},
					},
				},
				{
					name: "a box whose first job of an environment waits, while a later job of that environment is queued, shows that the environment waits and who can approve it",
					jobs: []pipeline.Job{
						{ID: 86201101, Name: "deploy (1)", Status: "waiting", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(4 * time.Minute)},
						{ID: 86201102, Name: "deploy (2)", Status: "queued", CreatedAt: started.Add(4 * time.Minute), StartedAt: started.Add(4 * time.Minute)},
					},
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					deploy := runOf(30433701, "Deploy", "push", "waiting", "")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
					deploy.Jobs = box.jobs
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      max-parallel: 1\n      matrix:\n        shard: [1, 2]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
						{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Ship it", ReviewedAt: reviewedAt}},
					}))
					require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
						{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}},
					}))

					page := get(pages, commitPath+"/jobs/86201101")

					require.Equal(t, "Approval of production Waits for approval. Can approve: mona. Open the run on GitHub ↗", textOf(approvalsOf(partOf(t, page.Body.String(), "details"))))
				})
			}

			t.Run("a box whose jobs have no approval shows no approval", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepRetry(t, opened)
				require.NoError(t, opened.KeepApprovals(context.Background(), 30433702, 1, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))

				page := get(pages, commitPath+"/jobs/86201102")

				details := partOf(t, page.Body.String(), "details")
				require.Contains(t, textOf(details), "deploy")
				require.Empty(t, approvalsOf(details))
			})

			t.Run("each environment, login, team name and comment of an approval shows as text, never as markup", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "waiting", "")
				deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "deploy", Status: "waiting", CreatedAt: started, StartedAt: started},
					{ID: 86201102, Name: "release", Status: "in_progress", CreatedAt: started, StartedAt: started},
				}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
					".github/workflows/deploy.yml": {BlobSHA: "4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: \"<u>prod</u>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  release:\n    environment: \"<s>live</s>\"\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./release\n"},
				}))
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
					{Environment: "<u>prod</u>", Reviewers: []pipeline.Reviewer{{Name: "<b>octocat</b>"}, {Name: "<i>Release</i>", Team: true}}},
					{Environment: "<s>live</s>", Review: &pipeline.Review{Approved: true, ReviewedBy: "<em>hubot</em>", Comment: "<script>alert(1)</script>"}},
				}))

				deployDetails := partOf(t, get(pages, commitPath+"/jobs/86201101").Body.String(), "details")
				releaseDetails := partOf(t, get(pages, commitPath+"/jobs/86201102").Body.String(), "details")

				require.Equal(t, "Approval of <u>prod</u> Waits for approval. Can approve: <b>octocat</b>, the team <i>Release</i>. Open the run on GitHub ↗", textOf(approvalsOf(deployDetails)))
				require.Equal(t, "Approval of <s>live</s> Approved by <em>hubot</em>: <script>alert(1)</script> Open the run on GitHub ↗", textOf(approvalsOf(releaseDetails)))
				for _, markup := range []string{"<u>prod</u>", "<b>octocat</b>", "<i>Release</i>", "<s>live</s>", "<em>hubot</em>", "<script>alert(1)</script>"} {
					require.NotContains(t, deployDetails+releaseDetails, markup)
				}
			})

			t.Run("the wait of a job with a wait for approval is its wait for a runner after the approval, and the approval gives the wait for approval in the format of a run time", func(t *testing.T) {
				for _, box := range []struct {
					name     string
					job      pipeline.Job
					approval pipeline.Approval
					row      string
					wait     string
				}{
					{
						name:     "approved",
						job:      pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(6*time.Minute + 25*time.Second), EndedAt: started.Add(9 * time.Minute)},
						approval: pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(6*time.Minute + 22*time.Second)}},
						row:      "[success] deploy ↗ – production " + started.Add(6*time.Minute+25*time.Second).UTC().Format("2006-01-02 15:04 UTC") + " 3s 2m 35s",
						wait:     "Wait for approval 6m 22s",
					},
					{
						name:     "ended with no approval",
						job:      pipeline.Job{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(41 * time.Minute)},
						approval: pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
						row:      "[cancelled] deploy ↗ – production " + started.UTC().Format("2006-01-02 15:04 UTC") + " – cancelled",
						wait:     "Wait for approval 41m 00s",
					},
				} {
					t.Run(box.name, func(t *testing.T) {
						dataFolder := t.TempDir()
						pages := pagesOfPayments(t, dataFolder)
						opened := storeIn(t, dataFolder)
						deploy := runOf(30433701, "Deploy", "push", box.job.Status, box.job.Conclusion)
						deploy.WorkflowPath, deploy.CreatedAt = ".github/workflows/deploy.yml", started
						deploy.Jobs = []pipeline.Job{box.job}
						require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, productionFile))
						require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{box.approval}))

						page := get(pages, commitPath+"/jobs/86201101")

						details := partOf(t, page.Body.String(), "details")
						require.Equal(t, []string{box.row}, jobRowsOf(details))
						require.Equal(t, []string{box.wait}, approvalWaitsOf(details))
						require.Empty(t, countedDurationsOf(t, details))
					})
				}
			})

			t.Run("in a box where no job waits, the approval gives the wait for approval of the first job that has one", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "deploy (1)", Status: "completed", Conclusion: "cancelled", CreatedAt: started, StartedAt: started, EndedAt: started.Add(7 * time.Minute)},
					{ID: 86201102, Name: "deploy (2)", Status: "completed", Conclusion: "failure", CreatedAt: started.Add(time.Minute), StartedAt: started.Add(6*time.Minute + 25*time.Second), EndedAt: started.Add(9 * time.Minute)},
					{ID: 86201103, Name: "deploy (3)", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(6*time.Minute + 30*time.Second), EndedAt: started.Add(9 * time.Minute)},
				}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
					".github/workflows/deploy.yml": {BlobSHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      matrix:\n        shard: [1, 2, 3]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
				}))
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
					{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(6*time.Minute + 22*time.Second)}},
				}))

				page := get(pages, commitPath+"/jobs/86201101")

				require.Equal(t, []string{"Wait for approval 5m 22s"}, approvalWaitsOf(partOf(t, page.Body.String(), "details")))
			})

			t.Run("in a box where a job waits, the approval gives the wait for approval of that job, and none when that job has no creation time, also when a later job of the environment has a wait", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "waiting", "")
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", started, started
				deploy.Jobs = []pipeline.Job{
					{ID: 86201101, Name: "deploy (1)", Status: "waiting"},
					{ID: 86201102, Name: "deploy (2)", Status: "completed", Conclusion: "success", CreatedAt: started, StartedAt: started.Add(6*time.Minute + 25*time.Second), EndedAt: started.Add(9 * time.Minute)},
				}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
					".github/workflows/deploy.yml": {BlobSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      max-parallel: 1\n      matrix:\n        shard: [1, 2]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
				}))
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
					{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}, Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: started.Add(6*time.Minute + 22*time.Second)}},
				}))

				page := get(pages, commitPath+"/jobs/86201101")

				details := partOf(t, page.Body.String(), "details")
				require.Equal(t, "Approval of production Waits for approval. Can approve: mona. Open the run on GitHub ↗", textOf(approvalsWithWaitsOf(details)))
				require.Empty(t, approvalWaitsOf(details))
			})

			t.Run("an approval whose jobs give no wait for approval shows no wait for approval", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployWith(t, storeIn(t, dataFolder), "in_progress", "", pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: reviewedAt}})

				page := get(pages, commitPath+"/jobs/86201101")

				details := partOf(t, page.Body.String(), "details")
				require.Equal(t, "Approval of production Approved by hubot at 2026-11-20 09:20 UTC Open the run on GitHub ↗", textOf(approvalsWithWaitsOf(details)))
				require.Empty(t, approvalWaitsOf(details))
			})

			t.Run("while a job waits for approval, it has no wait for a runner, and the wait for approval of its approval counts up, also when an earlier job of its environment in the box waited", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					opened := storeIn(t, dataFolder)
					now := time.Now()
					deploy := runOf(30433701, "Deploy", "push", "waiting", "")
					deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt = ".github/workflows/deploy.yml", now.Add(-10*time.Minute), now.Add(-10*time.Minute)
					deploy.Jobs = []pipeline.Job{
						{ID: 86201101, Name: "deploy (1)", Status: "completed", Conclusion: "success", CreatedAt: now.Add(-10 * time.Minute), StartedAt: now.Add(-7 * time.Minute), EndedAt: now.Add(-5 * time.Minute)},
						{ID: 86201102, Name: "deploy (2)", Status: "waiting", CreatedAt: now.Add(-(6*time.Minute + 22*time.Second)), StartedAt: now.Add(-(6*time.Minute + 22*time.Second))},
					}
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
						".github/workflows/deploy.yml": {BlobSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    strategy:\n      max-parallel: 1\n      matrix:\n        shard: [1, 2]\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
					}))
					require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{
						{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}, Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: now.Add(-8 * time.Minute)}},
					}))

					page := get(pages, commitPath+"/jobs/86201101")

					details := partOf(t, page.Body.String(), "details")
					rows := jobRowsOf(details)
					require.Len(t, rows, 2)
					require.Equal(t, "[queued] deploy (2) ↗ 2 production – – Waits for approval", rows[1])
					require.Equal(t, []string{"Wait for approval 6m 22s"}, approvalWaitsOf(details))
					require.Equal(t, []countedDuration{{seconds: 382, text: "6m 22s"}}, countedDurationsOf(t, approvalsWithWaitsOf(details)))
				})
			})
		})

		t.Run("failed step", func(t *testing.T) {
			keepCIWith := func(t *testing.T, opened *store.Store, status, conclusion string, jobs ...pipeline.Job) {
				ci := runOf(30433642, "CI", "push", status, conclusion)
				ci.WorkflowPath, ci.CreatedAt, ci.StartedAt = ".github/workflows/ci.yml", started, started
				ci.Jobs = jobs
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
					".github/workflows/ci.yml": {BlobSHA: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b", Content: "name: CI\non: push\njobs:\n  test:\n    name: Test ${{ matrix.go }}\n    strategy:\n      matrix:\n        go: [\"1.25\", \"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"},
				}))
			}

			for _, box := range []struct {
				name  string
				job   pipeline.Job
				text  string
				links []string
			}{
				{
					name:  "a failed job with a failed step shows the number and the name of the step as a link to the log of the job on GitHub at that step",
					job:   pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Minute), FailedStep: pipeline.Step{Number: 5, Name: "Run unit and integration tests"}, StepCount: 7},
					text:  "Test 1.27 Step 5: Run unit and integration tests ↗ The board holds no error annotations of this job.",
					links: []string{"Step 5: Run unit and integration tests ↗ → https://github.com/octo-org/payments/actions/runs/30433642/job/86200950#step:5:1"},
				},
				{
					name: "a failed job that GitHub gave no step says that it failed before its first step",
					job:  pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Second), StepCount: 0},
					text: "Test 1.27 The job failed before its first step. The board holds no error annotations of this job.",
				},
				{
					name: "a failed job with steps and no failed step, such as a job that a time limit stopped, says that GitHub names no step of the job that failed",
					job:  pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "timed_out", StartedAt: started, EndedAt: started.Add(6 * time.Hour), StepCount: 4},
					text: "Test 1.27 GitHub names no step of the job that failed. The board holds no error annotations of this job.",
				},
				{
					name: "a job that GitHub cancelled says so, and names no step, also when GitHub names a failed step of it",
					job:  pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(2 * time.Minute), FailedStep: pipeline.Step{Number: 3, Name: "Run go vet"}, StepCount: 4},
					text: "Test 1.27 GitHub cancelled the job.",
				},
			} {
				t.Run(box.name, func(t *testing.T) {
					dataFolder := t.TempDir()
					pages := pagesOfPayments(t, dataFolder)
					keepCIWith(t, storeIn(t, dataFolder), "completed", box.job.Conclusion, box.job)

					page := get(pages, commitPath+"/jobs/86200950")

					failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, page.Body.String(), "details"))
					require.Equal(t, box.text, textOf(failedOrCancelledJobs))
					require.Equal(t, box.links, linksOf(failedOrCancelledJobs))
				})
			}

			t.Run("a box of more than one job shows one entry for each job that failed or that GitHub cancelled, in the order of the jobs, and none for a job of another state", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepCIWith(t, storeIn(t, dataFolder), "completed", "failure",
					pipeline.Job{ID: 86200948, Name: "Test 1.25", Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(2 * time.Minute), StepCount: 4},
					pipeline.Job{ID: 86200949, Name: "Test 1.26", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(3 * time.Minute), StepCount: 7},
					pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Minute), FailedStep: pipeline.Step{Number: 5, Name: "Run unit and integration tests"}, StepCount: 7},
				)

				page := get(pages, commitPath+"/jobs/86200949")

				require.Equal(t, "Test 1.25 GitHub cancelled the job. Test 1.27 Step 5: Run unit and integration tests ↗ The board holds no error annotations of this job.", textOf(failedOrCancelledJobsOf(partOf(t, page.Body.String(), "details"))))
			})

			t.Run("a box whose jobs neither failed nor were cancelled shows its rows and no entry", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepCIWith(t, storeIn(t, dataFolder), "in_progress", "",
					pipeline.Job{ID: 86200948, Name: "Test 1.25", Status: "completed", Conclusion: "success", StartedAt: started, EndedAt: started.Add(2 * time.Minute), StepCount: 7},
					pipeline.Job{ID: 86200949, Name: "Test 1.26", Status: "completed", Conclusion: "skipped", StepCount: 0},
					pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "in_progress", StartedAt: started},
				)

				details := partOf(t, get(pages, commitPath+"/jobs/86200948").Body.String(), "details")

				require.Len(t, jobRowsOf(details), 3)
				require.Empty(t, failedOrCancelledJobsOf(details))
			})

			t.Run("the entries stand between the rows of the jobs and the approvals, so a failed deploy job with a rejected review shows both", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				deploy := runOf(30433701, "Deploy", "push", "completed", "failure")
				deploy.WorkflowPath, deploy.CreatedAt, deploy.StartedAt, deploy.EndedAt = ".github/workflows/deploy.yml", started, started, started.Add(3*time.Minute)
				deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "failure", CreatedAt: started, StartedAt: started, EndedAt: started.Add(3 * time.Minute), StepCount: 0}}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{deploy}, github.WorkflowFiles{
					".github/workflows/deploy.yml": {BlobSHA: "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"},
				}))
				require.NoError(t, opened.KeepApprovals(context.Background(), deploy.ID, deploy.Attempt, []pipeline.Approval{{Environment: "production", Review: &pipeline.Review{Approved: false, ReviewedBy: "hubot"}}}))

				details := partOf(t, get(pages, commitPath+"/jobs/86201101").Body.String(), "details")

				require.Regexp(t, regexp.QuoteMeta("[failure] deploy ↗")+".* "+regexp.QuoteMeta("deploy The job failed before its first step. The board holds no error annotations of this job. Approval of production Rejected by hubot Open the run on GitHub ↗"), textOf(details))
			})

			t.Run("each name of a job and of a step from GitHub shows as text, never as markup", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepCIWith(t, storeIn(t, dataFolder), "completed", "failure",
					pipeline.Job{ID: 86200950, Name: "<i>Test 1.27</i>", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Minute), FailedStep: pipeline.Step{Number: 5, Name: "<script>alert(1)</script>"}, StepCount: 7},
				)

				details := partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details")

				require.Equal(t, "<i>Test 1.27</i> Step 5: <script>alert(1)</script> ↗ The board holds no error annotations of this job.", textOf(failedOrCancelledJobsOf(details)))
				for _, markup := range []string{"<i>Test 1.27</i>", "<script>alert(1)</script>"} {
					require.NotContains(t, details, markup)
				}
			})

			t.Run("a job that fails after the page loaded shows its entry in the details that the next update swaps", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, "in_progress", "", pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "in_progress", StartedAt: started})
				loaded := get(pages, commitPath+"/jobs/86200950").Body.String()
				_, err := opened.KeepJob(context.Background(), 30433642, 1, pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Minute), FailedStep: pipeline.Step{Number: 5, Name: "Run unit and integration tests"}, StepCount: 7})
				require.NoError(t, err)

				follow := followOf(t, loaded)
				fetched := get(pages, follow.fetch).Body.String()

				require.Empty(t, failedOrCancelledJobsOf(partOf(t, loaded, "details")))
				require.Contains(t, strings.Split(follow.parts, ","), "#details")
				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ The board holds no error annotations of this job.", textOf(failedOrCancelledJobsOf(partOf(t, fetched, "details"))))
			})
		})

		t.Run("error annotations", func(t *testing.T) {
			const jobAddress = "https://github.com/octo-org/payments/actions/runs/30433642/job/86200950"
			const stepLink = "Step 5: Run unit and integration tests ↗ → " + jobAddress + "#step:5:1"
			failedTest := pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(4 * time.Minute), FailedStep: pipeline.Step{Number: 5, Name: "Run unit and integration tests"}, StepCount: 7}
			keepCIWith := func(t *testing.T, opened *store.Store, jobs ...pipeline.Job) {
				ci := runOf(30433642, "CI", "push", "completed", "failure")
				ci.WorkflowPath, ci.CreatedAt, ci.StartedAt = ".github/workflows/ci.yml", started, started
				ci.Jobs = jobs
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retry, []pipeline.Run{ci}, github.WorkflowFiles{
					".github/workflows/ci.yml": {BlobSHA: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b", Content: "name: CI\non: push\njobs:\n  test:\n    name: Test ${{ matrix.go }}\n    strategy:\n      matrix:\n        go: [\"1.25\", \"1.26\", \"1.27\"]\n    runs-on: ubuntu-latest\n    steps:\n      - run: go test ./...\n"},
				}))
			}

			t.Run("a failed job lists its error annotations under its failed step in the order of GitHub, each that names a file with its path and its line, as a link to that line of the file on GitHub, and no count of others when GitHub gives none", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{
					{Message: "undefined: depguardSettings", Path: "pkg/golinters/depguard/depguard.go", Line: 118, URL: "https://github.com/octo-org/payments/blob/5f9c1e2a/pkg/golinters/depguard/depguard.go#L118"},
					{Message: "import 'github.com/pkg/errors' is not allowed from list 'Main'", Path: "internal/client/retry.go", Line: 43, URL: "https://github.com/octo-org/payments/blob/5f9c1e2a/internal/client/retry.go#L43"},
				}}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details"))

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ pkg/golinters/depguard/depguard.go:118 undefined: depguardSettings ↗ internal/client/retry.go:43 import 'github.com/pkg/errors' is not allowed from list 'Main' ↗", textOf(failedOrCancelledJobs))
				require.Equal(t, []string{
					stepLink,
					"pkg/golinters/depguard/depguard.go:118 undefined: depguardSettings ↗ → https://github.com/octo-org/payments/blob/5f9c1e2a/pkg/golinters/depguard/depguard.go#L118",
					"internal/client/retry.go:43 import 'github.com/pkg/errors' is not allowed from list 'Main' ↗ → https://github.com/octo-org/payments/blob/5f9c1e2a/internal/client/retry.go#L43",
				}, linksOf(failedOrCancelledJobs))
			})

			t.Run("an error annotation that names no file shows its message, with no path and no line, as a link to the job on GitHub", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details"))

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ Process completed with exit code 1. ↗", textOf(failedOrCancelledJobs))
				require.Equal(t, []string{stepLink, "Process completed with exit code 1. ↗ → " + jobAddress}, linksOf(failedOrCancelledJobs))
			})

			t.Run("a failed job whose run holds 10 of its error annotations lists the 10, then the count of the others", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				var annotations []pipeline.Annotation
				var shown []string
				for n := 1; n <= 10; n++ {
					message := fmt.Sprintf("--- FAIL: TestRetry/case_%02d", n)
					annotations = append(annotations, pipeline.Annotation{Message: message})
					shown = append(shown, message+" ↗")
				}
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: annotations, More: 3}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details"))

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ "+strings.Join(shown, " ")+" and 3 more", textOf(failedOrCancelledJobs))
			})

			t.Run("a failed job whose read gave no error annotation says that GitHub gives none", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details"))

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ GitHub gives no error annotation for this job.", textOf(failedOrCancelledJobs))
				require.Equal(t, []string{stepLink}, linksOf(failedOrCancelledJobs))
			})

			t.Run("a job that GitHub cancelled shows no annotation and no sentence about annotations, also when the store holds annotations of it", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, pipeline.Job{ID: 86200950, Name: "Test 1.27", Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(2 * time.Minute), StepCount: 4})
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "The operation was canceled."}}}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details"))

				require.Equal(t, "Test 1.27 GitHub cancelled the job.", textOf(failedOrCancelledJobs))
				require.Empty(t, linksOf(failedOrCancelledJobs))
			})

			t.Run("a box of more than one job lists the error annotations of each failed job under its own entry", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened,
					pipeline.Job{ID: 86200948, Name: "Test 1.25", Status: "completed", Conclusion: "failure", StartedAt: started, EndedAt: started.Add(2 * time.Minute), FailedStep: pipeline.Step{Number: 3, Name: "Run go vet"}, StepCount: 7},
					pipeline.Job{ID: 86200949, Name: "Test 1.26", Status: "completed", Conclusion: "cancelled", StartedAt: started, EndedAt: started.Add(3 * time.Minute), StepCount: 7},
					failedTest,
				)
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200948, Annotations: []pipeline.Annotation{
					{Message: "printf: fmt.Sprintf format %d has arg name of wrong type string", Path: "internal/client/retry.go", Line: 61, URL: "https://github.com/octo-org/payments/blob/5f9c1e2a/internal/client/retry.go#L61"},
				}}))
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}))

				failedOrCancelledJobs := failedOrCancelledJobsOf(partOf(t, get(pages, commitPath+"/jobs/86200949").Body.String(), "details"))

				require.Equal(t, "Test 1.25 Step 3: Run go vet ↗ internal/client/retry.go:61 printf: fmt.Sprintf format %d has arg name of wrong type string ↗ Test 1.26 GitHub cancelled the job. Test 1.27 Step 5: Run unit and integration tests ↗ Process completed with exit code 1. ↗", textOf(failedOrCancelledJobs))
			})

			t.Run("a message keeps its line breaks on the page, and a long message or path wraps inside the details", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				message := "--- FAIL: TestRetry (0.00s)\n    retry_test.go:88: expected 3 tries, got 1"
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: message}}}))
				page := get(pages, commitPath+"/jobs/86200950").Body.String()

				styles := stylesheetOf(t, pages, page)

				require.Regexp(t, `<ul class="annotations">\s*<li>.*<span class="annotation-message">`+regexp.QuoteMeta(message)+`</span>`, failedOrCancelledJobsOf(partOf(t, page, "details")))
				require.Regexp(t, `\.details \.annotations \.annotation-message \{[^}]*white-space: pre-wrap;`, styles)
				require.Regexp(t, `\.details dd \{[^}]*min-width: 0;[^}]*overflow-wrap: anywhere;`, styles)
			})

			t.Run("each message and path from GitHub shows as text, never as markup", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{
					{Message: "<script>alert(1)</script>", Path: "<i>pkg</i>/depguard.go", Line: 43, URL: "https://github.com/octo-org/payments/blob/5f9c1e2a/pkg/depguard.go#L43"},
				}}))

				details := partOf(t, get(pages, commitPath+"/jobs/86200950").Body.String(), "details")

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ <i>pkg</i>/depguard.go:43 <script>alert(1)</script> ↗", textOf(failedOrCancelledJobsOf(details)))
				for _, markup := range []string{"<i>pkg</i>", "<script>alert(1)</script>"} {
					require.NotContains(t, details, markup)
				}
			})

			t.Run("error annotations that the board keeps after the page loaded show in the details that the next update swaps", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				keepCIWith(t, opened, failedTest)
				loaded := get(pages, commitPath+"/jobs/86200950").Body.String()
				require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}))

				follow := followOf(t, loaded)
				fetched := get(pages, follow.fetch).Body.String()

				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ The board holds no error annotations of this job.", textOf(failedOrCancelledJobsOf(partOf(t, loaded, "details"))))
				require.Contains(t, strings.Split(follow.parts, ","), "#details")
				require.Equal(t, "Test 1.27 Step 5: Run unit and integration tests ↗ Process completed with exit code 1. ↗", textOf(failedOrCancelledJobsOf(partOf(t, fetched, "details"))))
			})
		})
	})

	t.Run("updates", func(t *testing.T) {
		const paymentsPath = "/repositories/octo-org/payments"
		parts := []string{"token-problem", "read-problem", "commits", "commit-header", "graph", "timeline", "details", "other-runs", "follow"}
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Grace Hopper", CommittedAt: addRetry.CommittedAt.Add(time.Hour), Parents: []string{addRetry.SHA}}

		t.Run("the page of a commit follows the updates of its repository, and on each update fetches the page of that commit, in place of a fetch in progress, and swaps the token problem of gh, the note of failed reads from GitHub, the list, the header, the graph, the timeline, the details, the other runs and the follow, which the fetched page holds once each", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := get(pages, paymentsPath+"/commits/"+addRetry.SHA).Body.String()

			require.Equal(t, follow{extension: "sse", stream: paymentsPath + "/updates", fetch: paymentsPath + "/commits/" + addRetry.SHA, trigger: "sse:update", sync: "this:replace", swap: "none", parts: "#token-problem,#read-problem,#commits,#commit-header,#graph,#timeline,#details,#other-runs,#follow"}, followOf(t, page))
			fetched := get(pages, followOf(t, page).fetch)
			require.Equal(t, http.StatusOK, fetched.Code)
			for _, part := range parts {
				require.Equal(t, 1, strings.Count(page, `id="`+part+`"`), part)
				require.Equal(t, 1, strings.Count(fetched.Body.String(), `id="`+part+`"`), part)
			}
		})

		t.Run("the page of a repository fetches the page of the commit that it selects, so a new push shows at the top of the list and the selected commit and its marked row stay", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "completed", "success")}, nil))
			page := get(pages, paymentsPath).Body.String()
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runOf(30433702, "CI", "push", "queued", "")}, nil))

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Equal(t, paymentsPath+"/commits/"+addRetry.SHA, followOf(t, page).fetch)
			requireInOrder(t, partOf(t, fetched, "commits"), "Log the retry of the payment client", "Add a retry to the payment client")
			require.Equal(t, []string{"3f2a1c9"}, markedRows(fetched))
			require.Contains(t, textOf(partOf(t, fetched, "commit-header")), "Add a retry to the payment client")
		})

		t.Run("the header that each update swaps lists the environment of a deploy job that ended with success after the page loaded", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			started := addRetry.CommittedAt
			deploy := runOf(30433701, "Deploy", "push", "in_progress", "")
			deploy.CreatedAt, deploy.StartedAt = started, started.Add(10*time.Second)
			deploy.Jobs = []pipeline.Job{{ID: 86201101, Name: "call-deploy / netlify-deploy", Status: "in_progress", StartedAt: deploy.StartedAt}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))
			ofReusableJob := deployed(1801, "production", addRetry.SHA, "in_progress")
			ofReusableJob.JobID = 86201101
			keepDeployments(t, opened, ofReusableJob)
			page := get(pages, paymentsPath+"/commits/"+addRetry.SHA).Body.String()
			require.NotContains(t, textOf(partOf(t, page, "commit-header")), "Live after")

			deploy.Status, deploy.Conclusion, deploy.EndedAt = "completed", "success", started.Add(4*time.Minute+10*time.Second)
			deploy.Jobs[0].Status, deploy.Jobs[0].Conclusion, deploy.Jobs[0].EndedAt = "completed", "success", deploy.EndedAt
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{deploy}, nil))

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Contains(t, followOf(t, page).parts, "#commit-header")
			require.Contains(t, textOf(partOf(t, fetched, "commit-header")), "Live after production 4m 10s")
		})

		t.Run("the page of a repository with no commit fetches the page of the repository, so the first push shows selected, and the follow that comes with it fetches the page of that commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			page := get(pages, paymentsPath).Body.String()
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "queued", "")}, nil))

			fetched := get(pages, followOf(t, page).fetch).Body.String()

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
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := get(pages, paymentsPath).Body.String()

			require.Regexp(t, `(?s)<div class="graph-controls">.*?<fieldset class="seg zoom">.*?</fieldset>.*?</div>\s*</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, page)
			for _, part := range parts {
				require.NotContains(t, partOf(t, page, part), `name="zoom"`, part)
				require.NotContains(t, partOf(t, page, part), `class="frame"`, part)
			}
			require.NotEmpty(t, graphOf(partOf(t, page, "graph")))
		})

		t.Run("the switch Show how links are found stands outside the parts that an update swaps, so an update keeps it on", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := get(pages, paymentsPath).Body.String()

			switches := switchesOf(page)
			require.Len(t, switches, 1)
			require.Regexp(t, `(?s)<div class="graph-controls"><span class="switch"><input type="checkbox" id="`+regexp.QuoteMeta(switches[0].id)+`">.*?</div>\s*</div>\s*<div class="frame"><div id="graph"><svg class="graph"`, page)
			for _, part := range parts {
				require.Empty(t, switchesOf(partOf(t, page, part)), part)
				require.NotContains(t, partOf(t, page, part), `id="`+switches[0].id+`"`, part)
			}
		})

		t.Run("a selected commit with no run has the zoom controls and the frame on the page with fit on, hidden while there is no graph, so its first run shows its graph fitted", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := get(pages, paymentsPath).Body.String()

			require.Contains(t, textOf(partOf(t, page, "commit-header")), "GitHub has no workflow run for this commit.")
			require.Empty(t, graphOf(page))
			require.Equal(t, radioControl{id: "zoom-fit", label: "Fit", on: true}, radioControlsOf(page, "zoom")[0])
			require.Contains(t, stylesheetOf(t, pages, page), `.graph-or-timeline:not(:has(.graph)) .toolbar, .graph-or-timeline:not(:has(.graph)) .frame { display: none; }`)
		})

		t.Run("the controls Show stand outside the parts that an update swaps, so an update keeps the choice of the graph or the timeline", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

			page := get(pages, paymentsPath).Body.String()

			require.Len(t, radioControlsOf(page, "show"), 2)
			for _, part := range parts {
				require.Empty(t, radioControlsOf(partOf(t, page, part), "show"), part)
			}
			require.NotEmpty(t, timelineRowsOf(t, partOf(t, page, "timeline")))
		})

		t.Run("a selected commit with no run has the controls Show on the page with Graph on, hidden while there is no graph, so its first run shows the graph", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))

			page := get(pages, paymentsPath).Body.String()

			require.Empty(t, graphOf(page))
			require.Equal(t, radioControl{id: "show-graph", label: "Graph", on: true}, radioControlsOf(page, "show")[0])
			require.Contains(t, stylesheetOf(t, pages, page), `.graph-or-timeline:not(:has(.graph)) .toolbar, .graph-or-timeline:not(:has(.graph)) .frame { display: none; }`)
		})

		t.Run("htmx runs no expression of an attribute and no script of a swapped part, sends requests only to the board, keeps no copy of the page in the storage of the browser, and swaps only an answer of 200", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, paymentsPath).Body.String()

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
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, paymentsPath).Body.String()

			var names []string
			for _, found := range regexp.MustCompile(`<script src="/assets/[0-9a-f]+/([^"]+)" defer></script>`).FindAllStringSubmatch(page, -1) {
				names = append(names, found[1])
			}
			require.Equal(t, []string{"htmx.min.js", "htmx-ext-sse.min.js", "board.js"}, names)
		})

		t.Run("the page has a note of a lost connection, hidden until the connection drops, that asks the viewer to reload the page, and tells a viewer with a login that a reload after a restart of the board signs them in again", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.header = view.ViewerHeader{Login: "octocat", SignOutAddress: "https://board.example.com/signout"}
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, paymentsPath).Body.String()

			note := regexp.MustCompile(`<p id="connection-lost"[^>]*>([^<]*)</p>`).FindStringSubmatch(page)
			require.Len(t, note, 2)
			require.Contains(t, note[0], " hidden")
			require.Contains(t, note[1], "reload the page: after a restart of the board, a reload signs you in again")
		})

		t.Run("the note of a lost connection asks a viewer with no login only to reload the page", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, paymentsPath).Body.String()

			note := regexp.MustCompile(`<p id="connection-lost"[^>]*>([^<]*)</p>`).FindStringSubmatch(page)
			require.Len(t, note, 2)
			require.Equal(t, "The board lost the connection to this page and connects again. If this note stays, reload the page.", note[1])
		})

		t.Run("with a problem of the reads, the note of a lost connection keeps its words and stays hidden, and the note of failed reads names GitHub under its own id", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}))

			page := get(pages, paymentsPath).Body.String()

			lost := regexp.MustCompile(`<p id="connection-lost"[^>]*>([^<]*)</p>`).FindStringSubmatch(page)
			require.Len(t, lost, 2)
			require.Contains(t, lost[0], " hidden")
			require.Equal(t, "The board lost the connection to this page and connects again. If this note stays, reload the page.", lost[1])
			require.False(t, readProblemNoteOf(t, page).hidden)
			require.Contains(t, readProblemNoteOf(t, page).text, "GitHub")
		})

		t.Run("a fetch after a problem of the reads starts shows the note, and a fetch after it ends hides it", func(t *testing.T) {
			var problem *github.ReadProblem
			pages := newPages(t, t.TempDir(), viewersOf(payments), func(config *view.Config) {
				config.ReadProblem = func() (github.ReadProblem, bool) {
					if problem == nil {
						return github.ReadProblem{}, false
					}
					return *problem, true
				}
			})
			page := get(pages, paymentsPath).Body.String()

			problem = &github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}
			duringProblem := get(pages, followOf(t, page).fetch).Body.String()
			problem = nil
			afterProblem := get(pages, followOf(t, page).fetch).Body.String()

			require.True(t, readProblemNoteOf(t, page).hidden)
			require.Equal(t, readProblemNote{
				text:  "The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.",
				times: []shownTime{{datetime: "2026-12-02T14:05:00Z", text: "2026-12-02 14:05 UTC"}},
			}, readProblemNoteOf(t, duringProblem))
			require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, afterProblem))
		})

		t.Run("a page with a message follows no updates", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, paymentsPath+"/commits/"+addRetry.SHA)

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
				pages := pagesOfPayments(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{runOf(30433701, "CI", "push", "in_progress", "")}, nil))

				page := get(pages, path)

				body := page.Body.String()
				require.Equal(t, http.StatusOK, page.Code)
				require.Regexp(t, `^/assets/[0-9a-f]+/board\.js$`, scriptPathOf(t, body, "board.js"))
				require.Equal(t, scriptElementCount(body), boardScriptCount(body))
				require.Equal(t, []string{"base-uri 'none'", "connect-src 'self'", "default-src 'none'", "font-src 'self'", "frame-ancestors 'none'", "script-src 'self'", "style-src 'self' 'unsafe-inline'"}, directivesOf(page.Header().Get("Content-Security-Policy")))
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

type readProblemNote struct {
	hidden bool
	text   string
	times  []shownTime
}

func readProblemNoteOf(t *testing.T, page string) readProblemNote {
	part := partOf(t, page, "read-problem")
	openTag := regexp.MustCompile(`^<[^>]*>`).FindString(part)
	words := strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(part, "")))
	return readProblemNote{hidden: regexp.MustCompile(` hidden[ >]`).MatchString(openTag), text: strings.Join(words, " "), times: shownTimesOf(part)}
}

func withReadProblem(problem github.ReadProblem) func(*view.Config) {
	return func(config *view.Config) {
		config.ReadProblem = func() (github.ReadProblem, bool) { return problem, true }
	}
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
	return len(regexp.MustCompile(`<script src="/assets/[^"]+" defer></script>`).FindAllString(page, -1))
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

func iconTexts(page string) []string {
	var texts []string
	for _, shown := range regexp.MustCompile(`role="img" aria-label="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		texts = append(texts, shown[1])
	}
	return texts
}

func symbolsOfIcons(page string) map[string]string {
	symbols := map[string]string{}
	for _, icon := range regexp.MustCompile(`<use [^>]*href="#([^"]+)"`).FindAllStringSubmatch(page, -1) {
		symbols[icon[1]] = "missing"
		if strings.Contains(page, `<symbol id="`+icon[1]+`"`) {
			symbols[icon[1]] = "held"
		}
	}
	return symbols
}

func iconsByText(page string) map[string]string {
	icons := map[string]string{}
	for _, shown := range regexp.MustCompile(`aria-label="([^"]*)"[^>]*><svg [^>]*><use href="#ic-([a-z-]+)"/>`).FindAllStringSubmatch(page, -1) {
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

type shownCommitForm struct {
	method  string
	action  string
	fields  []string
	button  string
	message string
}

func commitFormOf(t *testing.T, page string) shownCommitForm {
	part := partOf(t, page, "commit-form")
	form := regexp.MustCompile(`^<form [^>]*>`).FindString(part)
	shown := shownCommitForm{method: attributeOf(form, "method"), action: attributeOf(form, "action"), button: textOf(regexp.MustCompile(`(?s)<button[^>]*>.*?</button>`).FindString(part))}
	for _, input := range regexp.MustCompile(`<input [^>]*>`).FindAllString(part, -1) {
		shown.fields = append(shown.fields, attributeOf(input, "name")+"="+attributeOf(input, "value"))
	}
	message := regexp.MustCompile(`(?s)<p [^>]*>.*?</p>`).FindString(part)
	shown.message = strings.Join(strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(message, ""))), " ")
	return shown
}

func attributeOf(tag, name string) string {
	found := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag)
	if found == nil {
		return ""
	}
	return html.UnescapeString(found[1])
}

type askedFind struct {
	repository github.Repository
	input      string
}

type fakeFinds struct {
	commit pipeline.Commit
	err    error

	mu    sync.Mutex
	asked []askedFind
}

func (f *fakeFinds) inConfig(config *view.Config) {
	config.FindCommit = func(ctx context.Context, repository github.Repository, input string) (pipeline.Commit, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, askedFind{repository: repository, input: input})
		return f.commit, f.err
	}
}

func (f *fakeFinds) askedSoFar() []askedFind {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]askedFind(nil), f.asked...)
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
	for _, link := range regexp.MustCompile(`<a [^>]*href="([^"]*)"`).FindAllStringSubmatch(page, -1) {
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

var approvalWait = regexp.MustCompile(`(?s)<dt>Wait for approval</dt>\s*<dd>.*?</dd>`)

func approvalsOf(details string) string {
	return approvalWait.ReplaceAllString(approvalsWithWaitsOf(details), "")
}

func approvalsWithWaitsOf(details string) string {
	return regexp.MustCompile(`(?s)<dl class="approvals">.*?</dl>`).FindString(details)
}

func approvalWaitsOf(details string) []string {
	var waits []string
	for _, wait := range approvalWait.FindAllString(approvalsWithWaitsOf(details), -1) {
		waits = append(waits, textOf(wait))
	}
	return waits
}

func failedOrCancelledJobsOf(details string) string {
	return regexp.MustCompile(`(?s)<dl class="failed-or-cancelled-jobs">.*?</dl>`).FindString(details)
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
	withIconNames := regexp.MustCompile(`<use [^>]*href="#ic-([a-z-]+)"[^>]*/>`).ReplaceAllString(withoutStyle, " [$1] ")
	withoutTags := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(withIconNames, " ")
	return strings.Join(strings.Fields(html.UnescapeString(withoutTags)), " ")
}

func rowsOf(page string) string {
	rows := regexp.MustCompile(`(?s)<aside class="commits"[^>]*>(.*?)</aside>`).FindStringSubmatch(page)
	if rows == nil {
		return ""
	}
	return rows[1]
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
		for _, part := range regexp.MustCompile(`(?s)<text class="([^"]*)"[^>]*>.*?</text>|<use class="icon" [^>]*/>`).FindAllStringSubmatch(box, -1) {
			if slices.Contains(strings.Fields(part[1]), hiddenClass) {
				continue
			}
			texts = append(texts, textOf(part[0]))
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

func lineShapesOf(t *testing.T, graph string) []string {
	t.Helper()
	arrowhead := regexp.MustCompile(`<marker id="arrow" [^>]*orient="auto"><path class="arrowhead" d="[^"]+"/></marker>`).MatchString(graph)
	var shapes []string
	for _, line := range regexp.MustCompile(`<path class="line[^"]*" d="M(\d+) (\d+) C(\d+) (\d+) (\d+) (\d+) (\d+) (\d+)" marker-end="([^"]*)"/>`).FindAllStringSubmatch(graph, -1) {
		var n [8]int
		for i := range n {
			value, err := strconv.Atoi(line[i+1])
			require.NoError(t, err)
			n[i] = value
		}
		fromX, fromY, bendX1, bendY1, bendX2, bendY2, toX, toY := n[0], n[1], n[2], n[3], n[4], n[5], n[6], n[7]
		var shape []string
		if bendY1 == fromY && bendY2 == toY {
			shape = append(shape, "level at both ends")
		}
		if bendX1 == (fromX+toX)/2 && bendX2 == bendX1 {
			shape = append(shape, "bends halfway")
		}
		if arrowhead && line[9] == "url(#arrow)" {
			shape = append(shape, "ends in an arrowhead")
		}
		shapes = append(shapes, strings.Join(shape, ", "))
	}
	return shapes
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
	for _, line := range regexp.MustCompile(`<path class="line( dashed)?" d="M(\d+) (\d+) C\d+ \d+ \d+ \d+ (\d+) (\d+)"[^>]*/>(?:<text class="link-label" x="(\d+)" y="(\d+)"[^>]*>(.*?)</text>)?`).FindAllStringSubmatch(graph, -1) {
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
	kind         string
	title        string
	name         string
	text         string
	approvalPart *timelinePart
	waitPart     *timelinePart
	runPart      *timelinePart
	reachedChip  *timelineChip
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
		if name := regexp.MustCompile(`<span class="name"><span [^>]*><svg [^>]*><use [^>]*/></svg></span> ([^<]*)</span>`).FindStringSubmatch(row[3]); name != nil {
			shown.name = html.UnescapeString(name[1])
		}
		if part := regexp.MustCompile(`<span class="approval-part" style="left: ([0-9.]+)%; width: ([0-9.]+)%" title="([^"]*)"></span>`).FindStringSubmatch(row[3]); part != nil {
			shown.approvalPart = &timelinePart{left: percentIn(t, part[1]), width: percentIn(t, part[2]), title: html.UnescapeString(part[3])}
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

func approvalPartsOf(rows []timelineRow) []string {
	var parts []string
	for _, row := range rows {
		if row.approvalPart == nil {
			parts = append(parts, row.title+": no approval part")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %.1f–%.1f, %s", row.title, row.approvalPart.left, row.approvalPart.left+row.approvalPart.width, row.approvalPart.title))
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

var formAction = regexp.MustCompile(`<form [^>]*action="([^"]*)"`)

func formAddresses(page string) []string {
	var addresses []string
	for _, found := range formAction.FindAllStringSubmatch(page, -1) {
		addresses = append(addresses, html.UnescapeString(found[1]))
	}
	return addresses
}

func asOperator(t *testing.T, dataFolder string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dataFolder, "board.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

var paymentsOfOctoOrg = github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}

type runningLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *runningLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *runningLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func execute(t *testing.T, operator *sql.DB, statement string) {
	_, err := operator.Exec(statement)
	require.NoError(t, err)
}

func storeIn(t *testing.T, dataFolder string) *store.Store {
	opened, err := store.Open(context.Background(), filepath.Join(dataFolder, "board.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}

func requireLogged(t *testing.T, log *runningLog, line string) {
	assert.Eventually(t, func() bool { return strings.Contains(log.String(), line) }, 5*time.Second, 10*time.Millisecond)
	require.Contains(t, log.String(), line)
}

func getFromSite(pages http.Handler, target, site string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if site != "" {
		request.Header.Set("Sec-Fetch-Site", site)
	}
	response := httptest.NewRecorder()
	pages.ServeHTTP(response, request)
	return response
}

func keepOpenedCommit(t *testing.T, opened *store.Store, repository github.Repository, commit pipeline.Commit) {
	kept, err := opened.KeepOpenedCommit(context.Background(), repository.ID, commit)
	require.NoError(t, err)
	require.True(t, kept)
}

func heldCommitIn(t *testing.T, opened *store.Store, repository github.Repository, sha string) store.HeldCommit {
	held, found, err := opened.Commit(context.Background(), repository.ID, sha)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func branchIn(t *testing.T, opened *store.Store, repository github.Repository, name string) store.HeldBranch {
	held, found, err := opened.Branch(context.Background(), repository.ID, name)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func installRepositories(t *testing.T, opened *store.Store, repositories ...github.Repository) {
	id := fmt.Sprintf("installed-%d", repositories[0].ID)
	require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "installation", Payload: []byte(`{}`)}, time.Now()))
	require.NoError(t, opened.MarkWorkedWith(context.Background(), id, github.InstallationChange{InstallationID: repositories[0].InstallationID, Account: repositories[0].Owner, Added: repositories}))
}
