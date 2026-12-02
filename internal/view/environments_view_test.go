//go:build unit

package view_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/hpcsc/gh-pipeline/internal/view"
	"github.com/stretchr/testify/require"
)

func TestEnvironmentsView(t *testing.T) {
	const environmentsPath = "/repositories/octo-org/payments/environments"
	addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", Author: "Ada Lovelace", CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)}
	const releaseFix = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"
	refundRetryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry the refund client on a timeout", Author: "Mona Lisa", CommittedAt: time.Date(2026, 11, 21, 4, 44, 0, 0, time.UTC)}
	deployed := func(id int64, environment, sha, status string, statusAt time.Time) pipeline.Deployment {
		return pipeline.Deployment{ID: id, Environment: environment, SHA: sha, Ref: "main", CreatedAt: statusAt.Add(-5 * time.Minute), Status: status, StatusID: 52004000 + id, StatusAt: statusAt}
	}
	keepDeployments := func(t *testing.T, dataFolder string, repository github.Repository, deployments ...pipeline.Deployment) {
		require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), repository.ID, deployments))
	}
	morning := time.Date(2026, 11, 20, 9, 36, 12, 0, time.UTC)

	t.Run("open", func(t *testing.T) {
		t.Run("a viewer whose list holds the repository gets the environments page of the repository, which names it", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, regexp.MustCompile(`<span class="repo">[^<]*</span>`).FindString(page.Body.String()), "octo-org/payments")
			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "Environments")
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no data of it, also when the store holds deployments of it, and a repository that does not exist gets the same answer", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ledger := github.Repository{ID: 718302588, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}
			installRepositories(t, storeIn(t, dataFolder), ledger)
			keepDeployments(t, dataFolder, ledger, deployed(1901, "ledger-production", releaseFix, "success", morning))

			unreadable := get(pages, "/repositories/octo-org/ledger/environments")
			missing := get(pages, "/repositories/octo-org/nosuch/environments")

			require.Equal(t, http.StatusNotFound, unreadable.Code)
			require.Contains(t, unreadable.Body.String(), "The board has no repository with this name that you can read")
			require.NotContains(t, unreadable.Body.String(), "ledger")
			require.NotContains(t, unreadable.Body.String(), "9e8d7c6")
			require.Equal(t, http.StatusNotFound, missing.Code)
			require.Equal(t, unreadable.Body.String(), missing.Body.String())
		})

		t.Run("a message of the viewers shows with the answer 502, and no data of the repository", func(t *testing.T) {
			dataFolder := t.TempDir()
			installRepositories(t, storeIn(t, dataFolder), payments)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", addRetry.SHA, "success", morning))
			viewers := viewersOf(payments)
			viewers.message = "The board cannot read your repositories from GitHub: github.com answered 500: Server Error"
			pages := newPages(t, dataFolder, viewers)

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
			require.NotContains(t, page.Body.String(), "production")
		})

		t.Run("when the viewers answer the request themselves, the page adds nothing to their answer", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.answers = true
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "/signin", page.Header().Get("Location"))
			require.Equal(t, "asked to sign in", page.Body.String())
		})

		t.Run("the page shows the login of the viewer and a button that signs out", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.header = view.ViewerHeader{Login: "octocat", SignOutAddress: "https://board.example.com/signout"}
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, environmentsPath)

			require.Contains(t, textOf(page.Body.String()), "octocat Sign out")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
		})

		t.Run("with a problem of the reads from GitHub, the page shows the note that the board cannot reach GitHub, with the time of the last successful read, and the deployments that the store holds", func(t *testing.T) {
			dataFolder := t.TempDir()
			installRepositories(t, storeIn(t, dataFolder), payments)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))
			pages := newPages(t, dataFolder, viewersOf(payments), withReadProblem(github.ReadProblem{
				LastSuccessAt:  time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC),
				BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
			}))

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, readProblemNote{
				text:  "The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.",
				times: []shownTime{{datetime: "2026-12-02T14:05:00Z", text: "2026-12-02 14:05 UTC"}},
			}, readProblemNoteOf(t, page.Body.String()))
			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main")
		})

		t.Run("with a problem and no successful read since the start of the board, the note gives the time of the start of the board", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}))

			page := get(pages, environmentsPath)

			require.Equal(t, readProblemNote{
				text:  "The board cannot reach GitHub. The data is from before the start of the board at 2026-12-02 09:00 UTC.",
				times: []shownTime{{datetime: "2026-12-02T09:00:00Z", text: "2026-12-02 09:00 UTC"}},
			}, readProblemNoteOf(t, page.Body.String()))
		})

		t.Run("with a refusal of the rate limit, the page shows the note that a rate limit stops the reads until the time of the refusal, with the time of the last successful read", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{
				LastSuccessAt:  time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC),
				BoardStartedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
				Refusal:        &github.RateLimitRefusal{Until: time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)},
			}))

			page := get(pages, environmentsPath)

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

			page := get(pages, environmentsPath)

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

				page := get(pages, environmentsPath)

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page.Body.String()))
			})
		}

		t.Run("a page with a message shows the note too", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}))

			page := get(pages, "/repositories/octo-org/nosuch/environments")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository with this name that you can read")
			require.Equal(t, "The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.", readProblemNoteOf(t, page.Body.String()).text)
		})
	})

	t.Run("rows", func(t *testing.T) {
		t.Run("each environment has one row, in the order of its name with no regard to case, with the short SHA and the subject of its live commit, also a commit that the store keeps only for its deployment, and the time of its status success in UTC", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments,
				deployed(1804, "qa", releaseFix, "success", morning),
				deployed(1803, "staging", addRetry.SHA, "success", morning.Add(-time.Hour)),
				deployed(1802, "Production", addRetry.SHA, "success", morning),
				deployed(1801, "dev", addRetry.SHA, "success", morning.In(time.FixedZone("AEDT", 11*60*60)).Add(-2*time.Hour)),
			)
			kept, err := storeIn(t, dataFolder).KeepDeployedCommit(context.Background(), payments.ID, 1804, pipeline.Commit{SHA: releaseFix, Subject: "Release 1.2 with the payment retry"}, nil, nil)
			require.NoError(t, err)
			require.True(t, kept)

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			rows := textOf(partOf(t, page.Body.String(), "environments"))
			requireInOrder(t, rows,
				"dev 3f2a1c9 Add a retry to the payment client 2026-11-20 07:36 UTC",
				"Production 3f2a1c9 Add a retry to the payment client 2026-11-20 09:36 UTC",
				"qa 9e8d7c6 Release 1.2 with the payment retry 2026-11-20 09:36 UTC",
				"staging 3f2a1c9 Add a retry to the payment client 2026-11-20 08:36 UTC",
			)
		})

		t.Run("each row with a live commit gives the script of the board the time of its deploy in UTC in RFC 3339 form, also for a time that has another zone, with that time in UTC in the layout of the board as its text, and a row with no live commit gives no time", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				deployed(1803, "staging", addRetry.SHA, "failure", morning.Add(time.Hour)),
				deployed(1802, "production", addRetry.SHA, "success", morning),
				deployed(1801, "dev", addRetry.SHA, "success", morning.In(time.FixedZone("AEDT", 11*60*60)).Add(-2*time.Hour)),
			)

			page := get(pages, environmentsPath)

			require.Equal(t, []shownTime{
				{datetime: "2026-11-20T07:36:12Z", text: "2026-11-20 07:36 UTC"},
				{datetime: "2026-11-20T09:36:12Z", text: "2026-11-20 09:36 UTC"},
			}, shownTimesOf(partOf(t, page.Body.String(), "environments")))
			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "staging No successful deploy found")
		})

		t.Run("each set of matrix values of a deploy job has its own row, named by the environment and the matrix values as the name rule gives them, with the short SHA, the subject, the time, the branch and the count of its own live commit, and its own newer deploy", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1805, "workers", releaseFix, "success", morning.Add(4*time.Hour))),
				byDeployJob(deployed(1804, "workers", refundRetryHead.SHA, "in_progress", morning.Add(3*time.Hour))),
				byDeployJob(deployed(1803, "workers", releaseFix, "failure", morning.Add(2*time.Hour))),
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning.Add(time.Hour))),
				byDeployJob(deployed(1801, "workers", addRetry.SHA, "success", morning)),
			)
			keepDeployJob(t, opened, payments, 1805, "regions (invoices, eu)")
			keepDeployJob(t, opened, payments, 1804, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1803, "Deploy emails to workers")
			keepDeployJob(t, opened, payments, 1802, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy emails to workers")
			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, 1802, pipeline.Commit{SHA: releaseFix, Subject: "Release 1.2 with the payment retry"}, nil, nil)
			require.NoError(t, err)
			require.True(t, kept)
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1801, pipeline.CommitsBehind{Count: 1, OnBranch: true}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1802, pipeline.CommitsBehind{Count: 0, OnBranch: true}))

			page := get(pages, environmentsPath)

			requireInOrder(t, textOf(partOf(t, page.Body.String(), "environments")),
				"workers · emails 3f2a1c9 Add a retry to the payment client 2026-11-20 09:36 UTC main 1 commit behind Failed 9e8d7c6",
				"workers · invoices 9e8d7c6 Release 1.2 with the payment retry 2026-11-20 10:36 UTC main Up to date In progress 4a5b6c7",
				"workers · invoices, eu 9e8d7c6 Release 1.2 with the payment retry 2026-11-20 13:36 UTC main –",
			)
		})

		t.Run("a row with no matrix values shows the name of the environment alone, also beside a row of matrix values of the same environment, and comes before it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning)),
				deployed(1801, "workers", addRetry.SHA, "success", morning.Add(-time.Hour)),
			)
			keepDeployJob(t, storeIn(t, dataFolder), payments, 1802, "Deploy invoices to workers")

			page := get(pages, environmentsPath)

			requireInOrder(t, textOf(partOf(t, page.Body.String(), "environments")),
				"workers 3f2a1c9 2026-11-20 08:36 UTC main –",
				"workers · invoices 9e8d7c6 2026-11-20 09:36 UTC main –",
			)
		})

		t.Run("a row whose live deployment has the status inactive shows the time when GitHub created that deployment, not the time of the deploy of another row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			emailsInactive := byDeployJob(deployed(1801, "workers", addRetry.SHA, "inactive", morning.Add(5*time.Hour)))
			emailsInactive.CreatedAt = morning
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning.Add(5*time.Hour))),
				emailsInactive,
			)
			opened := storeIn(t, dataFolder)
			keepDeployJob(t, opened, payments, 1802, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy emails to workers")

			page := get(pages, environmentsPath)

			requireInOrder(t, textOf(partOf(t, page.Body.String(), "environments")),
				"workers · emails 3f2a1c9 2026-11-20 09:36 UTC main –",
				"workers · invoices 9e8d7c6 2026-11-20 14:36 UTC main –",
			)
		})

		t.Run("a live commit that the store does not hold shows its short SHA with no subject", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))

			page := get(pages, environmentsPath)

			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main –")
		})

		t.Run("each row names the branch of its live deployment, with Up to date, 1 commit behind, N commits behind or Not on the branch, and with no count when the board read none", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ofBranch := func(id int64, environment, branch string) pipeline.Deployment {
				live := deployed(id, environment, releaseFix, "success", morning)
				live.Ref = branch
				return live
			}
			keepDeployments(t, dataFolder, payments,
				ofBranch(1805, "eu", "main"),
				ofBranch(1804, "qa", "release/1.2"),
				ofBranch(1803, "staging", "trunk"),
				ofBranch(1802, "uat", "hotfix/refund"),
				ofBranch(1801, "us", "main"),
			)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1805, pipeline.CommitsBehind{Count: 0, OnBranch: true}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1804, pipeline.CommitsBehind{Count: 1, OnBranch: true}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1803, pipeline.CommitsBehind{Count: 12, OnBranch: true}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, 1802, pipeline.CommitsBehind{OnBranch: false}))

			page := get(pages, environmentsPath)

			requireInOrder(t, textOf(partOf(t, page.Body.String(), "environments")),
				"eu 9e8d7c6 2026-11-20 09:36 UTC main Up to date –",
				"qa 9e8d7c6 2026-11-20 09:36 UTC release/1.2 1 commit behind –",
				"staging 9e8d7c6 2026-11-20 09:36 UTC trunk 12 commits behind –",
				"uat 9e8d7c6 2026-11-20 09:36 UTC hotfix/refund Not on the branch –",
				"us 9e8d7c6 2026-11-20 09:36 UTC main –",
			)
		})

		t.Run("a row whose live deployment has a ref that is not a branch, such as a tag, a pull request or a SHA, shows the ref with no count", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			ofRef := func(id int64, environment, ref string) pipeline.Deployment {
				live := deployed(id, environment, releaseFix, "success", morning)
				live.Ref = ref
				return live
			}
			keepDeployments(t, dataFolder, payments,
				ofRef(1803, "preview", "refs/pull/58/merge"),
				ofRef(1802, "production", "refs/tags/v1.2.0"),
				ofRef(1801, "staging", releaseFix),
			)
			opened := storeIn(t, dataFolder)
			for _, id := range []int64{1801, 1802, 1803} {
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, id, pipeline.CommitsBehind{Count: 0, OnBranch: true}))
			}

			page := get(pages, environmentsPath)

			rows := textOf(partOf(t, page.Body.String(), "environments"))
			requireInOrder(t, rows,
				"preview 9e8d7c6 2026-11-20 09:36 UTC refs/pull/58/merge –",
				"production 9e8d7c6 2026-11-20 09:36 UTC refs/tags/v1.2.0 –",
				"staging 9e8d7c6 2026-11-20 09:36 UTC "+releaseFix+" –",
			)
			require.NotContains(t, rows, "Up to date")
		})

		t.Run("a row with no live deployment says that no successful deploy was found", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "inactive", morning))

			page := get(pages, environmentsPath)

			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production No successful deploy found – – –")
		})

		for _, newer := range []struct {
			status string
			shown  string
		}{
			{status: "queued", shown: "In progress"},
			{status: "in_progress", shown: "In progress"},
			{status: "failure", shown: "Failed"},
		} {
			t.Run("a newer deployment with the status "+newer.status+" shows "+newer.shown+" with its short SHA", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments,
					deployed(1804, "production", refundRetryHead.SHA, newer.status, morning.Add(time.Hour)),
					deployed(1803, "production", releaseFix, "success", morning),
				)

				page := get(pages, environmentsPath)

				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main "+newer.shown+" 4a5b6c7")
			})
		}

		t.Run("a newer deployment of an environment with no live deployment shows with the row that says no successful deploy was found", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1804, "production", refundRetryHead.SHA, "failure", morning))

			page := get(pages, environmentsPath)

			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production No successful deploy found – – Failed 4a5b6c7")
		})

		t.Run("a repository with no deployment in the store shows that the board holds no deployment of it", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "The board holds no deployment of this repository.")
		})

		t.Run("a store that cannot read the deployments of the repository shows a message, answers 500 and writes the error to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE deployments RENAME TO deployments_aside`)

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the deployments of this repository from its store.")
			require.NotContains(t, page.Body.String(), "The board holds no deployment of this repository")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the deployments of a repository" repository=octo-org/payments`)
		})

		for _, held := range []struct {
			deployment  string
			newestFirst func() []pipeline.Deployment
		}{
			{deployment: "the live deployment", newestFirst: func() []pipeline.Deployment {
				return []pipeline.Deployment{deployed(1803, "production", addRetry.SHA, "success", morning)}
			}},
			{deployment: "the newer deployment", newestFirst: func() []pipeline.Deployment {
				return []pipeline.Deployment{deployed(1804, "production", addRetry.SHA, "in_progress", morning.Add(time.Hour)), deployed(1803, "production", releaseFix, "success", morning)}
			}},
		} {
			t.Run("a store that cannot read the commit of "+held.deployment+" shows a message, answers 500 and writes the error to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
				keepDeployments(t, dataFolder, payments, held.newestFirst()...)
				execute(t, asOperator(t, dataFolder), `UPDATE commits SET committed_at = 'the morning of the commit'`)

				page := get(pages, environmentsPath)

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the deployments of this repository from its store.")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the deployments of a repository" repository=octo-org/payments`)
			})
		}
	})

	t.Run("links", func(t *testing.T) {
		t.Run("the short SHA of a live commit that the store holds, as a commit of the default branch or only for its deployment, links to the page of that commit on the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments,
				deployed(1804, "staging", releaseFix, "success", morning),
				deployed(1803, "production", addRetry.SHA, "success", morning),
			)
			kept, err := storeIn(t, dataFolder).KeepDeployedCommit(context.Background(), payments.ID, 1804, pipeline.Commit{SHA: releaseFix, Subject: "Release 1.2 with the payment retry"}, nil, nil)
			require.NoError(t, err)
			require.True(t, kept)

			page := get(pages, environmentsPath)

			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://board.example.com/repositories/octo-org/payments/commits/" + releaseFix,
			}, linkAddresses(partOf(t, page.Body.String(), "environments")))
		})

		t.Run("the short SHA of a newer deployment whose commit the store holds as the head commit of a pull request links to the page of that commit on the board, and a live commit that the store does not hold links to the commit on github.com", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: refundRetryHead.SHA}
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			keepDeployments(t, dataFolder, payments,
				deployed(1804, "production", refundRetryHead.SHA, "in_progress", morning.Add(time.Hour)),
				deployed(1803, "production", releaseFix, "success", morning),
			)

			page := get(pages, environmentsPath)

			require.Equal(t, []string{
				"https://github.com/octo-org/payments/commit/" + releaseFix,
				"https://board.example.com/repositories/octo-org/payments/commits/" + refundRetryHead.SHA,
			}, linkAddresses(partOf(t, page.Body.String(), "environments")))
		})

		t.Run("the short SHA of a newer deployment whose commit the store does not hold links to the commit on github.com", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments,
				deployed(1804, "production", releaseFix, "failure", morning.Add(time.Hour)),
				deployed(1803, "production", addRetry.SHA, "success", morning),
			)

			page := get(pages, environmentsPath)

			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://github.com/octo-org/payments/commit/" + releaseFix,
			}, linkAddresses(partOf(t, page.Body.String(), "environments")))
		})

		t.Run("the bar of the page names the repository, links to the list of repositories, and has the tabs Commits and Environments, shown", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, environmentsPath).Body.String()

			bar := regexp.MustCompile(`(?s)<header class="bar">.*?</header>`).FindString(page)
			require.Equal(t, []string{"/", "https://board.example.com/repositories/octo-org/payments", "https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(bar))
			require.Equal(t, "gh-pipeline octo-org/payments Commits Environments", textOf(bar))
			require.Contains(t, bar, `<a class="tab" href="https://board.example.com/repositories/octo-org/payments">Commits</a>`)
			require.Contains(t, bar, `<a class="tab" href="https://board.example.com/repositories/octo-org/payments/environments" aria-current="page">Environments</a>`)
		})
	})

	t.Run("local mode", func(t *testing.T) {
		localPagesWithDeployments := func(t *testing.T, dataFolder, host string) *pages {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{
				deployed(1804, "production", addRetry.SHA, "in_progress", morning.Add(time.Hour)),
				deployed(1803, "production", releaseFix, "success", morning),
			}))
			return newPages(t, dataFolder, viewersOf(paymentsOfOctoOrg), inLocalMode, func(config *view.Config) { config.GitHubHost = host })
		}

		t.Run("the links of the page into the board are paths from the root of the board", func(t *testing.T) {
			pages := localPagesWithDeployments(t, t.TempDir(), "github.com")

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			body := page.Body.String()
			require.Contains(t, textOf(partOf(t, body, "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main In progress 3f2a1c9")
			require.Equal(t, []string{"https://github.com/octo-org/payments/commit/" + releaseFix, "/repositories/octo-org/payments/commits/" + addRetry.SHA}, linkAddresses(partOf(t, body, "environments")))
			require.Contains(t, linkAddresses(body), "/repositories/octo-org/payments")
		})

		t.Run("a commit that the store does not hold links to the commit on the host of GitHub that the pages get", func(t *testing.T) {
			pages := localPagesWithDeployments(t, t.TempDir(), "ghe.example.com")

			page := get(pages, environmentsPath)

			require.Contains(t, linkAddresses(partOf(t, page.Body.String(), "environments")), "https://ghe.example.com/octo-org/payments/commit/"+releaseFix)
		})
	})

	t.Run("updates", func(t *testing.T) {
		t.Run("the page follows the updates of its repository, and on each update fetches its own path, in place of a fetch in progress, and swaps the token problem of gh, the note of failed reads from GitHub, the environments and the follow, which the fetched page holds once each", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))

			page := get(pages, environmentsPath).Body.String()

			require.Equal(t, follow{extension: "sse", stream: "/repositories/octo-org/payments/updates", fetch: environmentsPath, trigger: "sse:update", sync: "this:replace", swap: "none", parts: "#token-problem,#read-problem,#environments,#follow"}, followOf(t, page))
			fetched := get(pages, followOf(t, page).fetch)
			require.Equal(t, http.StatusOK, fetched.Code)
			for _, part := range []string{"token-problem", "read-problem", "environments", "follow"} {
				require.Equal(t, 1, strings.Count(page, `id="`+part+`"`), part)
				require.Equal(t, 1, strings.Count(fetched.Body.String(), `id="`+part+`"`), part)
			}
		})

		t.Run("a fetch after a new deployment in the store shows it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))
			page := get(pages, environmentsPath).Body.String()
			keepDeployments(t, dataFolder, payments, deployed(1804, "production", refundRetryHead.SHA, "in_progress", morning.Add(time.Hour)))

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Contains(t, textOf(partOf(t, fetched, "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main In progress 4a5b6c7")
		})

		t.Run("a page with a message follows no updates", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, "/repositories/octo-org/nosuch/environments")

			require.Equal(t, http.StatusNotFound, page.Code)
			require.NotContains(t, page.Body.String(), "sse-connect")
			require.NotContains(t, page.Body.String(), "hx-get")
		})

		t.Run("the page loads htmx, its SSE extension and the script of the board, in that order, has no inline script, and gets the policy that allows only the scripts of the board's own address and connections to it", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			page := get(pages, environmentsPath)

			body := page.Body.String()
			var names []string
			for _, found := range regexp.MustCompile(`<script src="/assets/[0-9a-f]+/([^"]+)" defer></script>`).FindAllStringSubmatch(body, -1) {
				names = append(names, found[1])
			}
			require.Equal(t, []string{"htmx.min.js", "htmx-ext-sse.min.js", "board.js"}, names)
			require.Equal(t, scriptElementCount(body), len(names))
			require.Equal(t, []string{"base-uri 'none'", "connect-src 'self'", "default-src 'none'", "font-src 'self'", "frame-ancestors 'none'", "script-src 'self'", "style-src 'self' 'unsafe-inline'"}, directivesOf(page.Header().Get("Content-Security-Policy")))
		})
	})
}

func byDeployJob(deployment pipeline.Deployment) pipeline.Deployment {
	deployment.JobID = 86201400 + deployment.ID
	return deployment
}

func keepDeployJob(t *testing.T, opened *store.Store, repository github.Repository, deploymentID int64, jobName string) {
	t.Helper()
	deployFile := github.WorkflowFile{
		BlobSHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b",
		Content: "name: Deploy\non: push\njobs:\n  workers:\n    name: Deploy ${{ matrix.service }} to workers\n    strategy:\n      matrix:\n        service: [emails, invoices]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n" +
			"  regions:\n    strategy:\n      matrix:\n        service: [invoices]\n        region: [eu]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n",
	}
	job := github.JobChange{RunID: 30434040, RunAttempt: 1, Job: pipeline.Job{ID: 86201400 + deploymentID, Name: jobName, Status: "completed", Conclusion: "success"}}
	require.NoError(t, opened.KeepDeployJob(context.Background(), repository.ID, deploymentID, job, ".github/workflows/deploy.yml", deployFile))
}
