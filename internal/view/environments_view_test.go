//go:build unit

package view_test

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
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
	logDeclined := pipeline.Commit{SHA: "c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3", Subject: "Log each declined card", Author: "Grace Hopper"}
	readScheme := pipeline.Commit{SHA: "b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2", Subject: "Read the card scheme from the token", Author: "Mona Lisa"}
	liveOn := func(id int64, environment, branch string) pipeline.Deployment {
		live := deployed(id, environment, releaseFix, "success", morning)
		live.Ref = branch
		return live
	}
	keepCommitsBehind := func(t *testing.T, dataFolder string, repository github.Repository, deploymentID int64, behind pipeline.CommitsBehind) {
		require.NoError(t, storeIn(t, dataFolder).KeepCommitsBehind(context.Background(), repository.ID, deploymentID, behind))
	}
	hundredNewest := func() []pipeline.Commit {
		var newest []pipeline.Commit
		for n := 300; n > 200; n-- {
			newest = append(newest, pipeline.Commit{SHA: fmt.Sprintf("%040x", n), Subject: fmt.Sprintf("Change %d", n), Author: "Grace Hopper"})
		}
		return newest
	}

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
			keepDeployments(t, dataFolder, payments,
				liveOn(1805, "eu", "main"),
				liveOn(1804, "qa", "release/1.2"),
				liveOn(1803, "staging", "trunk"),
				liveOn(1802, "uat", "hotfix/refund"),
				liveOn(1801, "us", "main"),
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
				"https://board.example.com/repositories/octo-org/payments/environments?history=production",
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://board.example.com/repositories/octo-org/payments/environments?history=staging",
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
				"https://board.example.com/repositories/octo-org/payments/environments?history=production",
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
				"https://board.example.com/repositories/octo-org/payments/environments?history=production",
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://github.com/octo-org/payments/commit/" + releaseFix,
			}, linkAddresses(partOf(t, page.Body.String(), "environments")))
		})

		t.Run("the count 1 commit behind or N commits behind of a row links to the environments page with the query value behind that names the row, and Up to date and Not on the branch are not links", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				liveOn(1805, "eu", "main"),
				liveOn(1804, "qa", "release/1.2"),
				liveOn(1803, "staging", "trunk"),
				liveOn(1802, "uat", "hotfix/refund"),
			)
			keepCommitsBehind(t, dataFolder, payments, 1805, pipeline.CommitsBehind{Count: 0, OnBranch: true})
			keepCommitsBehind(t, dataFolder, payments, 1804, pipeline.CommitsBehind{Count: 1, OnBranch: true})
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 12, OnBranch: true})
			keepCommitsBehind(t, dataFolder, payments, 1802, pipeline.CommitsBehind{Count: 2, OnBranch: false})

			page := get(pages, environmentsPath)

			liveCommit := "https://github.com/octo-org/payments/commit/" + releaseFix
			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/environments?history=eu", liveCommit,
				"https://board.example.com/repositories/octo-org/payments/environments?history=qa", liveCommit, "https://board.example.com/repositories/octo-org/payments/environments?behind=qa",
				"https://board.example.com/repositories/octo-org/payments/environments?history=staging", liveCommit, "https://board.example.com/repositories/octo-org/payments/environments?behind=staging",
				"https://board.example.com/repositories/octo-org/payments/environments?history=uat", liveCommit,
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
			require.Equal(t, []string{"/repositories/octo-org/payments/environments?history=production", "https://github.com/octo-org/payments/commit/" + releaseFix, "/repositories/octo-org/payments/commits/" + addRetry.SHA}, linkAddresses(partOf(t, body, "environments")))
			require.Contains(t, linkAddresses(body), "/repositories/octo-org/payments")
		})

		t.Run("a commit that the store does not hold links to the commit on the host of GitHub that the pages get", func(t *testing.T) {
			pages := localPagesWithDeployments(t, t.TempDir(), "ghe.example.com")

			page := get(pages, environmentsPath)

			require.Contains(t, linkAddresses(partOf(t, page.Body.String(), "environments")), "https://ghe.example.com/octo-org/payments/commit/"+releaseFix)
		})

		t.Run("the count of a row and its list link to paths from the root of the board, and a commit of the list that the store does not hold links to the commit on the host of GitHub that the pages get", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := localPagesWithDeployments(t, dataFolder, "ghe.example.com")
			keepCommitsBehind(t, dataFolder, paymentsOfOctoOrg, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, addRetry}})

			page := get(pages, environmentsPath)
			list := get(pages, environmentsPath+"?behind=production")

			require.Contains(t, linkAddresses(partOf(t, page.Body.String(), "environments")), "/repositories/octo-org/payments/environments?behind=production")
			require.Equal(t, []string{
				"/repositories/octo-org/payments/environments",
				"https://ghe.example.com/octo-org/payments/commit/" + logDeclined.SHA,
				"/repositories/octo-org/payments/commits/" + addRetry.SHA,
			}, linkAddresses(partOf(t, list.Body.String(), "commits-behind")))
		})

		t.Run("the comparison of a list of more than 100 commits links to the host of GitHub that the pages get", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := localPagesWithDeployments(t, dataFolder, "ghe.example.com")
			keepCommitsBehind(t, dataFolder, paymentsOfOctoOrg, 1803, pipeline.CommitsBehind{Count: 250, OnBranch: true, NewestCommits: hundredNewest()})

			page := get(pages, environmentsPath+"?behind=production")

			require.Contains(t, linkAddresses(partOf(t, page.Body.String(), "commits-behind")), "https://ghe.example.com/octo-org/payments/compare/"+releaseFix+"...main")
		})

		t.Run("the run of a deploy that the store holds links to a path from the root of the board, and a run that the store does not hold links to the run on the host of GitHub that the pages get", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{{ID: 30434043, Attempt: 1, WorkflowName: "Deploy", Event: "push", Status: "completed", Conclusion: "success", URL: "https://ghe.example.com/octo-org/payments/actions/runs/30434043", CreatedAt: morning}}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{
				byDeployJob(deployed(1804, "production", releaseFix, "success", morning.Add(time.Hour))),
				byDeployJob(deployed(1803, "production", releaseFix, "success", morning)),
			}))
			keepDeployJobOfRun(t, opened, paymentsOfOctoOrg, 1804, 30434043)
			keepDeployJobOfRun(t, opened, paymentsOfOctoOrg, 1803, 30434041)
			pages := newPages(t, dataFolder, viewersOf(paymentsOfOctoOrg), inLocalMode, func(config *view.Config) { config.GitHubHost = "ghe.example.com" })

			page := get(pages, environmentsPath+"?history=production")

			require.Equal(t, []string{
				"/repositories/octo-org/payments/environments",
				"https://ghe.example.com/octo-org/payments/commit/" + releaseFix,
				"/repositories/octo-org/payments/commits/" + addRetry.SHA + "/runs/30434043",
				"https://ghe.example.com/octo-org/payments/commit/" + releaseFix,
				"https://ghe.example.com/octo-org/payments/actions/runs/30434041",
			}, linkAddresses(partOf(t, page.Body.String(), "deploy-history")))
		})

		t.Run("the links of the deploy history into the board are paths from the root of the board, and a commit of the history that the store does not hold links to the commit on the host of GitHub that the pages get", func(t *testing.T) {
			pages := localPagesWithDeployments(t, t.TempDir(), "ghe.example.com")

			page := get(pages, environmentsPath+"?history=production")

			require.Equal(t, []string{
				"/repositories/octo-org/payments/environments",
				"/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://ghe.example.com/octo-org/payments/commit/" + releaseFix,
			}, linkAddresses(partOf(t, page.Body.String(), "deploy-history")))
		})
	})

	t.Run("commits behind", func(t *testing.T) {
		const listOfProduction = environmentsPath + "?behind=production"

		t.Run("the page whose address names a row with commits behind shows, in the part of the environments, the newest commits behind of its live deployment newest first, each with its short SHA, its subject and its author, under a heading that names the row, the count and the branch, and not the commits behind of another row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "release/1.2"), liveOn(1802, "staging", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme, addRetry}})
			keepCommitsBehind(t, dataFolder, payments, 1802, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{refundRetryHead}})

			page := get(pages, listOfProduction)

			require.Equal(t, http.StatusOK, page.Code)
			environments := partOf(t, page.Body.String(), "environments")
			require.Contains(t, textOf(environments), "production 9e8d7c6 2026-11-20 09:36 UTC release/1.2 3 commits behind –")
			require.Equal(t, "production: 3 commits behind release/1.2 Close the list Commit Subject Author Pull request "+
				"c4d5e6f Log each declined card Grace Hopper – "+
				"b3c4d5e Read the card scheme from the token Mona Lisa – "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace –", textOf(partOf(t, environments, "commits-behind")))
		})

		t.Run("the heading of a row 1 commit behind names 1 commit", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined}})

			page := get(pages, listOfProduction)

			require.Contains(t, textOf(partOf(t, page.Body.String(), "commits-behind")), "production: 1 commit behind main")
		})

		t.Run("the short SHA of a commit of the list that the store holds links to the page of that commit on the board, one that the store does not hold links to the commit on github.com, and a link goes to the page with no list", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, addRetry}})

			page := get(pages, listOfProduction)

			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/environments",
				"https://github.com/octo-org/payments/commit/" + logDeclined.SHA,
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
			}, linkAddresses(partOf(t, page.Body.String(), "commits-behind")))
		})

		t.Run("a row of matrix values has its own list, and the count of the row links to the address that names the environment and the matrix values as the row does", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning.Add(time.Hour))),
				byDeployJob(deployed(1801, "workers", addRetry.SHA, "success", morning)),
			)
			keepDeployJob(t, opened, payments, 1802, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy emails to workers")
			keepCommitsBehind(t, dataFolder, payments, 1802, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined}})
			keepCommitsBehind(t, dataFolder, payments, 1801, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme}})
			listOfInvoices := "https://board.example.com/repositories/octo-org/payments/environments?behind=workers+%C2%B7+invoices"

			page := get(pages, environmentsPath)
			list := get(pages, strings.TrimPrefix(listOfInvoices, "https://board.example.com"))

			require.Contains(t, linkAddresses(partOf(t, page.Body.String(), "environments")), listOfInvoices)
			require.Equal(t, "workers · invoices: 1 commit behind main Close the list Commit Subject Author Pull request c4d5e6f Log each declined card Grace Hopper –", textOf(partOf(t, list.Body.String(), "commits-behind")))
		})

		t.Run("a commit of the list that is the merge commit of a merged pull request of the store shows # and the number of that pull request, which links to its address with its title as the title of the link", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme, addRetry}})
			require.NoError(t, storeIn(t, dataFolder).KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{
				{Number: 61, Title: "Log the declined cards", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: logDeclined.SHA},
				{Number: 57, Title: "Retry the payment client", URL: "https://github.com/octo-org/payments/pull/57", HeadSHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", MergeCommitSHA: addRetry.SHA},
			}))

			page := get(pages, listOfProduction)

			list := partOf(t, page.Body.String(), "commits-behind")
			require.Equal(t, "production: 3 commits behind main Close the list Commit Subject Author Pull request "+
				"c4d5e6f Log each declined card Grace Hopper #61 "+
				"b3c4d5e Read the card scheme from the token Mona Lisa – "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace #57", textOf(list))
			var pullRequestLinks [][]string
			for _, link := range regexp.MustCompile(`<a href="([^"]*)" title="([^"]*)">#`).FindAllStringSubmatch(list, -1) {
				pullRequestLinks = append(pullRequestLinks, link[1:])
			}
			require.Equal(t, [][]string{
				{"https://github.com/octo-org/payments/pull/61", "Log the declined cards"},
				{"https://github.com/octo-org/payments/pull/57", "Retry the payment client"},
			}, pullRequestLinks)
		})

		t.Run("a commit of the list that is the head commit of an open pull request, or the head commit of a merged pull request with another merge commit, or that no pull request of the store merged, shows no pull request", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme, addRetry}})
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, pipeline.PullRequest{Number: 62, Title: "Read the card scheme", URL: "https://github.com/octo-org/payments/pull/62", HeadSHA: readScheme.SHA}, readScheme, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{
				{Number: 57, Title: "Retry the payment client", URL: "https://github.com/octo-org/payments/pull/57", HeadSHA: addRetry.SHA, MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"},
			}))

			page := get(pages, listOfProduction)

			list := partOf(t, page.Body.String(), "commits-behind")
			require.Equal(t, "production: 3 commits behind main Close the list Commit Subject Author Pull request "+
				"c4d5e6f Log each declined card Grace Hopper – "+
				"b3c4d5e Read the card scheme from the token Mona Lisa – "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace –", textOf(list))
			require.NotContains(t, linkAddresses(list), "https://github.com/octo-org/payments/pull/62")
			require.NotContains(t, linkAddresses(list), "https://github.com/octo-org/payments/pull/57")
		})

		t.Run("a row 101 or more commits behind shows the 100 newest commits, says that they are the 100 newest of the count of the row, and links to the comparison of its live commit with its branch on github.com, with the slash of the branch kept", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "release/1.2"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 101, OnBranch: true, NewestCommits: hundredNewest()})

			page := get(pages, listOfProduction)

			environments := partOf(t, page.Body.String(), "environments")
			list := partOf(t, environments, "commits-behind")
			require.Contains(t, textOf(environments), "production 9e8d7c6 2026-11-20 09:36 UTC release/1.2 101 commits behind –")
			requireInOrder(t, textOf(list), "Change 300", "Change 201", "The list shows the 100 newest of the 101 commits behind. See the comparison on GitHub")
			links := []string{"https://board.example.com/repositories/octo-org/payments/environments"}
			for _, commit := range hundredNewest() {
				links = append(links, "https://github.com/octo-org/payments/commit/"+commit.SHA)
			}
			links = append(links, "https://github.com/octo-org/payments/compare/"+releaseFix+"...release/1.2")
			require.Equal(t, links, linkAddresses(list))
		})

		t.Run("a row 100 commits behind shows its 100 commits with no sentence about the newest and no link to the comparison", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "release/1.2"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 100, OnBranch: true, NewestCommits: hundredNewest()})

			page := get(pages, listOfProduction)

			list := partOf(t, page.Body.String(), "commits-behind")
			links := []string{"https://board.example.com/repositories/octo-org/payments/environments"}
			for _, commit := range hundredNewest() {
				links = append(links, "https://github.com/octo-org/payments/commit/"+commit.SHA)
			}
			require.Equal(t, links, linkAddresses(list))
			require.NotContains(t, textOf(list), "The list shows")
		})

		noList := []struct {
			name   string
			behind string
			keep   func(t *testing.T, dataFolder string)
			text   string
		}{
			{
				name:   "a name that no row has",
				behind: "Production",
				keep:   func(t *testing.T, dataFolder string) {},
				text:   "The board holds no list of commits behind for Production.",
			},
			{
				name:   "a row with no live deployment",
				behind: "staging",
				keep: func(t *testing.T, dataFolder string) {
					keepDeployments(t, dataFolder, payments, deployed(1804, "staging", releaseFix, "failure", morning))
				},
				text: "The board holds no list of commits behind for staging.",
			},
			{
				name:   "a row whose live deployment has a ref that is not a branch",
				behind: "production",
				keep: func(t *testing.T, dataFolder string) {
					keepDeployments(t, dataFolder, payments, liveOn(1804, "production", "refs/tags/v1.2.0"))
					keepCommitsBehind(t, dataFolder, payments, 1804, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined}})
				},
				text: "The board holds no list of commits behind for production.",
			},
			{
				name:   "a row whose commits behind the board did not read",
				behind: "production",
				keep:   func(t *testing.T, dataFolder string) {},
				text:   "The board holds no list of commits behind for production.",
			},
			{
				name:   "a row whose live commit is not on its branch, also when the store holds commits behind for it",
				behind: "production",
				keep: func(t *testing.T, dataFolder string) {
					keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 1, OnBranch: false, NewestCommits: []pipeline.Commit{logDeclined}})
				},
				text: "The board holds no list of commits behind for production.",
			},
			{
				name:   "a row that is up to date",
				behind: "production",
				keep: func(t *testing.T, dataFolder string) {
					keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 0, OnBranch: true})
				},
				text: "production has each commit of release/1.2.",
			},
		}
		for _, missing := range noList {
			t.Run("an address that names "+missing.name+" says so in place of the list, with the rows and a link to the page with no list", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "release/1.2"))
				missing.keep(t, dataFolder)

				page := get(pages, environmentsPath+"?behind="+url.QueryEscape(missing.behind))

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, missing.text+" Close the list", textOf(partOf(t, page.Body.String(), "commits-behind")))
				require.Equal(t, []string{"https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(partOf(t, page.Body.String(), "commits-behind")))
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production")
			})
		}

		t.Run("a page whose address names no row shows no list", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined}})

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, page.Body.String(), `id="commits-behind"`)
			require.NotContains(t, page.Body.String(), "Log each declined card")
		})

		failedReads := map[string]func(t *testing.T, dataFolder string){
			"the newest commits behind": func(t *testing.T, dataFolder string) {
				execute(t, asOperator(t, dataFolder), `ALTER TABLE newest_commits_behind RENAME TO newest_commits_behind_aside`)
			},
			"the pull requests": func(t *testing.T, dataFolder string) {
				execute(t, asOperator(t, dataFolder), `ALTER TABLE pull_requests RENAME TO pull_requests_aside`)
			},
			"a commit of the list": func(t *testing.T, dataFolder string) {
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
				execute(t, asOperator(t, dataFolder), `UPDATE commits SET committed_at = 'the morning of the commit'`)
			},
		}
		for failed, fail := range failedReads {
			t.Run("a store that cannot read "+failed+" shows a message, answers 500 and writes the error to the log with the repository", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments, liveOn(1803, "production", "main"))
				keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, addRetry}})
				fail(t, dataFolder)

				page := get(pages, listOfProduction)

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the commits behind of this environment from its store.")
				require.NotContains(t, page.Body.String(), "Log each declined card")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the newest commits behind of a repository" repository=octo-org/payments`)
			})
		}
	})

	t.Run("comparison", func(t *testing.T) {
		const comparisonOfStagingWithProduction = environmentsPath + "?first=staging&second=production"
		keepStagingAndProduction := func(t *testing.T, dataFolder string, repository github.Repository) {
			keepDeployments(t, dataFolder, repository,
				deployed(1804, "staging", addRetry.SHA, "success", morning.Add(time.Hour)),
				deployed(1803, "production", releaseFix, "success", morning),
			)
		}
		stagingHas := func(behind pipeline.CommitsBehind) *fakeComparisons {
			return comparisonsThatAnswer(map[string]pipeline.CommitsBehind{releaseFix + "..." + addRetry.SHA: behind, addRetry.SHA + "..." + releaseFix: {}})
		}
		comparedPages := func(t *testing.T, dataFolder string, comparisons *fakeComparisons) *pages {
			installRepositories(t, storeIn(t, dataFolder), payments)
			keepStagingAndProduction(t, dataFolder, payments)
			return newPages(t, dataFolder, viewersOf(payments), comparisons.inConfig)
		}

		t.Run("a page whose address names two rows with two different live commits shows, in the part of the environments, under a heading that names both rows, the commits that the live commit of the first row has and the live commit of the second row does not have, newest first, each with its short SHA, its subject and its author", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), stagingHas(pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry, logDeclined, readScheme}}))

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, http.StatusOK, page.Code)
			environments := partOf(t, page.Body.String(), "environments")
			requireInOrder(t, textOf(environments), "production 9e8d7c6 2026-11-20 09:36 UTC main –", "staging 3f2a1c9 2026-11-20 10:36 UTC main –")
			require.Equal(t, "staging has 3 commits that production does not have Close the comparison Commit Subject Author Pull request "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace – "+
				"c4d5e6f Log each declined card Grace Hopper – "+
				"b3c4d5e Read the card scheme from the token Mona Lisa –", textOf(partOf(t, environments, "comparison")))
		})

		t.Run("the short SHA of a commit of the comparison that the store holds links to the page of that commit on the board, one that the store does not hold links to the commit on github.com, a commit that a merged pull request of the store merged shows # and the number of that pull request with a link to it, and a link goes to the page with no comparison", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := comparedPages(t, dataFolder, stagingHas(pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry, logDeclined}}))
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{
				{Number: 61, Title: "Log the declined cards", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: logDeclined.SHA},
			}))

			page := get(pages, comparisonOfStagingWithProduction)

			comparison := partOf(t, page.Body.String(), "comparison")
			require.Equal(t, "staging has 2 commits that production does not have Close the comparison Commit Subject Author Pull request "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace – "+
				"c4d5e6f Log each declined card Grace Hopper #61", textOf(comparison))
			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/environments",
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://github.com/octo-org/payments/commit/" + logDeclined.SHA,
				"https://github.com/octo-org/payments/pull/61",
			}, linkAddresses(comparison))
		})

		t.Run("a comparison of more than 100 commits shows the 100 newest, says that they are the 100 newest of the count, and links to the compare of the live commit of the second row with the live commit of the first row on github.com", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), stagingHas(pipeline.CommitsBehind{Count: 250, OnBranch: true, NewestCommits: hundredNewest()}))

			page := get(pages, comparisonOfStagingWithProduction)

			comparison := partOf(t, page.Body.String(), "comparison")
			requireInOrder(t, textOf(comparison), "staging has 250 commits that production does not have", "Change 300", "Change 201", "The list shows the 100 newest of the 250 commits behind. See the comparison on GitHub")
			links := []string{"https://board.example.com/repositories/octo-org/payments/environments"}
			for _, commit := range hundredNewest() {
				links = append(links, "https://github.com/octo-org/payments/commit/"+commit.SHA)
			}
			links = append(links, "https://github.com/octo-org/payments/compare/"+releaseFix+"..."+addRetry.SHA)
			require.Equal(t, links, linkAddresses(comparison))
		})

		t.Run("in the local mode, the links of the comparison into the board are paths from the root of the board, and its other links go to the host of GitHub that the pages get", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, nil, nil))
			keepStagingAndProduction(t, dataFolder, paymentsOfOctoOrg)
			newest := append([]pipeline.Commit{addRetry}, hundredNewest()[:99]...)
			comparisons := stagingHas(pipeline.CommitsBehind{Count: 101, OnBranch: true, NewestCommits: newest})
			pages := newPages(t, dataFolder, viewersOf(paymentsOfOctoOrg), inLocalMode, func(config *view.Config) { config.GitHubHost = "ghe.example.com" }, comparisons.inConfig)

			page := get(pages, comparisonOfStagingWithProduction)

			links := []string{"/repositories/octo-org/payments/environments", "/repositories/octo-org/payments/commits/" + addRetry.SHA}
			for _, commit := range newest[1:] {
				links = append(links, "https://ghe.example.com/octo-org/payments/commit/"+commit.SHA)
			}
			links = append(links, "https://ghe.example.com/octo-org/payments/compare/"+releaseFix+"..."+addRetry.SHA)
			require.Equal(t, links, linkAddresses(partOf(t, page.Body.String(), "comparison")))
		})

		t.Run("the page has one form of two rows, outside the parts that an update swaps, which sends the first row and the second row with a GET to the environments page, and lists the rows with a live commit by the names that the page shows, with the rows that the address names chosen", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := comparedPages(t, dataFolder, stagingHas(pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}}))
			keepDeployments(t, dataFolder, payments, deployed(1805, "qa", refundRetryHead.SHA, "failure", morning))

			page := get(pages, comparisonOfStagingWithProduction).Body.String()

			require.Equal(t, []rowForm{{method: "get", action: "https://board.example.com/repositories/octo-org/payments/environments", lists: []rowList{
				{label: "First row", name: "first", rows: []string{"production", "staging"}, shown: []string{"production", "staging"}, chosen: "staging"},
				{label: "Second row", name: "second", rows: []string{"production", "staging"}, shown: []string{"production", "staging"}, chosen: "production"},
			}}}, rowFormsOf(page))
			for _, part := range []string{"token-problem", "read-problem", "environments", "follow"} {
				require.NotContains(t, partOf(t, page, part), "<form", part)
			}
		})

		t.Run("with a list and a comparison open, the link that closes each keeps the other, the count of a row keeps the comparison, and the form keeps the list", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := comparedPages(t, dataFolder, stagingHas(pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}}))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme}})

			page := get(pages, environmentsPath+"?behind=production&first=staging&second=production").Body.String()

			require.Equal(t, "https://board.example.com/repositories/octo-org/payments/environments?first=staging&second=production", linkAddresses(partOf(t, page, "commits-behind"))[0])
			require.Equal(t, "https://board.example.com/repositories/octo-org/payments/environments?behind=production", linkAddresses(partOf(t, page, "comparison"))[0])
			require.Contains(t, linkAddresses(partOf(t, page, "environments")), "https://board.example.com/repositories/octo-org/payments/environments?behind=production&first=staging&second=production")
			require.Equal(t, []string{"behind=production"}, rowFormsOf(page)[0].hidden)
		})

		t.Run("a page whose address names no row has the form of two rows with no row chosen", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(nil))

			page := get(pages, environmentsPath).Body.String()

			require.Equal(t, []rowForm{{method: "get", action: "https://board.example.com/repositories/octo-org/payments/environments", lists: []rowList{
				{label: "First row", name: "first", rows: []string{"production", "staging"}, shown: []string{"production", "staging"}},
				{label: "Second row", name: "second", rows: []string{"production", "staging"}, shown: []string{"production", "staging"}},
			}}}, rowFormsOf(page))
		})

		t.Run("a repository with fewer than two rows with a live commit has no form of two rows", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1804, "staging", addRetry.SHA, "failure", morning), deployed(1803, "production", releaseFix, "success", morning))

			page := get(pages, environmentsPath).Body.String()

			require.Empty(t, rowFormsOf(page))
			require.Contains(t, textOf(partOf(t, page, "environments")), "production 9e8d7c6")
		})

		t.Run("the address that the updates of a page fetch keeps the row of the list, the first row and the second row", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), stagingHas(pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}}))

			page := get(pages, environmentsPath+"?behind=production&first=staging&second=production").Body.String()

			require.Equal(t, environmentsPath+"?behind=production&first=staging&second=production", followOf(t, page).fetch)
		})

		t.Run("a fetch after a deploy that changes the live commit of the first row shows the commits of the new pair of live commits", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := comparedPages(t, dataFolder, comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA:        {Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}},
				addRetry.SHA + "..." + releaseFix:        {},
				releaseFix + "..." + refundRetryHead.SHA: {Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{refundRetryHead, addRetry}},
				refundRetryHead.SHA + "..." + releaseFix: {},
			}))
			page := get(pages, comparisonOfStagingWithProduction).Body.String()
			keepDeployments(t, dataFolder, payments, deployed(1805, "staging", refundRetryHead.SHA, "success", morning.Add(2*time.Hour)))

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Equal(t, "staging has 2 commits that production does not have Close the comparison Commit Subject Author Pull request "+
				"4a5b6c7 Retry the refund client on a timeout Mona Lisa – "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace –", textOf(partOf(t, fetched, "comparison")))
		})

		readsNothing := []struct {
			name  string
			query string
		}{
			{name: "names no row", query: ""},
			{name: "names only the row of a list", query: "?behind=staging"},
		}
		for _, address := range readsNothing {
			t.Run("a page whose address "+address.name+" reads nothing from GitHub and shows its rows", func(t *testing.T) {
				dataFolder := t.TempDir()
				comparisons := comparisonsThatAnswer(nil)
				pages := comparedPages(t, dataFolder, comparisons)
				keepDeployments(t, dataFolder, payments,
					deployed(1806, "qa", addRetry.SHA, "success", morning),
					deployed(1805, "uat", refundRetryHead.SHA, "failure", morning),
				)

				page := get(pages, environmentsPath+address.query)

				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "staging 3f2a1c9")
				require.Empty(t, comparisons.reads())
			})
		}

		t.Run("two live commits that diverged show the commits that the first row has and the second does not have, and under a heading that names the second row and the first row, the commits that the second row has and the first does not have", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA: {Count: 2, NewestCommits: []pipeline.Commit{addRetry, logDeclined}},
				addRetry.SHA + "..." + releaseFix: {Count: 1, NewestCommits: []pipeline.Commit{readScheme}},
			}))

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, "staging has 2 commits that production does not have Close the comparison Commit Subject Author Pull request "+
				"3f2a1c9 Add a retry to the payment client Ada Lovelace – "+
				"c4d5e6f Log each declined card Grace Hopper – "+
				"production has 1 commit that staging does not have Commit Subject Author Pull request "+
				"b3c4d5e Read the card scheme from the token Mona Lisa –", textOf(partOf(t, page.Body.String(), "comparison")))
		})

		t.Run("when the live commit of the second row holds the live commit of the first row, the page says that the first row has no commit that the second does not have, and lists the commits that the second row has", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA: {},
				addRetry.SHA + "..." + releaseFix: {Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{readScheme}},
			}))

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, "staging has no commit that production does not have Close the comparison "+
				"production has 1 commit that staging does not have Commit Subject Author Pull request "+
				"b3c4d5e Read the card scheme from the token Mona Lisa –", textOf(partOf(t, page.Body.String(), "comparison")))
		})

		t.Run("a list of the commits that the second row has of more than 100 commits shows the 100 newest and links to the compare of the live commit of the first row with the live commit of the second row on github.com", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA: {Count: 1, NewestCommits: []pipeline.Commit{addRetry}},
				addRetry.SHA + "..." + releaseFix: {Count: 101, NewestCommits: hundredNewest()},
			}))

			page := get(pages, comparisonOfStagingWithProduction)

			comparison := partOf(t, page.Body.String(), "comparison")
			requireInOrder(t, textOf(comparison), "production has 101 commits that staging does not have", "Change 300", "Change 201", "The list shows the 100 newest of the 101 commits behind. See the comparison on GitHub")
			links := linkAddresses(comparison)
			require.Equal(t, "https://github.com/octo-org/payments/compare/"+addRetry.SHA+"..."+releaseFix, links[len(links)-1])
			require.NotContains(t, links, "https://github.com/octo-org/payments/compare/"+releaseFix+"..."+addRetry.SHA)
		})

		messages := []struct {
			name  string
			query string
			text  string
		}{
			{name: "names one row twice", query: "?first=staging&second=staging", text: "Choose two rows to compare."},
			{name: "names only the first row", query: "?first=staging", text: "Choose two rows to compare."},
			{name: "names only the second row", query: "?second=production", text: "Choose two rows to compare."},
			{name: "names two rows with the same live commit", query: "?first=staging&second=qa", text: "staging and qa run the same live commit 3f2a1c9."},
			{name: "names a first row with no live commit", query: "?first=uat&second=staging", text: "uat has no live commit."},
			{name: "names a second row that the page does not have", query: "?first=staging&second=Production", text: "Production has no live commit."},
			{name: "names two rows with no live commit", query: "?first=uat&second=Production", text: "uat and Production have no live commit."},
		}
		for _, address := range messages {
			t.Run("a page whose address "+address.name+" says so in the place of the comparison, with a link to the page with no comparison, and reads nothing from GitHub", func(t *testing.T) {
				dataFolder := t.TempDir()
				comparisons := comparisonsThatAnswer(nil)
				pages := comparedPages(t, dataFolder, comparisons)
				keepDeployments(t, dataFolder, payments,
					deployed(1806, "qa", addRetry.SHA, "success", morning),
					deployed(1805, "uat", refundRetryHead.SHA, "failure", morning),
				)

				page := get(pages, environmentsPath+address.query)

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, address.text+" Close the comparison", textOf(partOf(t, page.Body.String(), "comparison")))
				require.Equal(t, []string{"https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(partOf(t, page.Body.String(), "comparison")))
				require.Empty(t, comparisons.reads())
			})
		}

		for _, failed := range []struct {
			direction string
			answers   map[string]pipeline.CommitsBehind
		}{
			{direction: "the commits that the first row has", answers: map[string]pipeline.CommitsBehind{addRetry.SHA + "..." + releaseFix: {Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{readScheme}}}},
			{direction: "the commits that the second row has", answers: map[string]pipeline.CommitsBehind{releaseFix + "..." + addRetry.SHA: {Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}}}},
		} {
			t.Run("a read of "+failed.direction+" that fails shows the message of a failed read in the place of the comparison, also when the other read gives commits", func(t *testing.T) {
				pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(failed.answers))

				page := get(pages, comparisonOfStagingWithProduction)

				comparison := textOf(partOf(t, page.Body.String(), "comparison"))
				require.Contains(t, comparison, "The board cannot read the comparison of staging and production from GitHub: the test gives no compare of")
				require.NotContains(t, comparison, "Commit Subject Author")
			})
		}

		t.Run("two live commits for which both reads give no commit and neither holds the other say that GitHub finds no common ancestor of the two live commits", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA: {},
				addRetry.SHA + "..." + releaseFix: {},
			}))

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, "GitHub finds no common ancestor of the live commits of staging and production. Close the comparison", textOf(partOf(t, page.Body.String(), "comparison")))
		})

		t.Run("a refusal for the rate limit names the time when the board reads from GitHub again, in UTC, and gives that time to the script of the board", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatFail(&github.RateLimitRefusal{Until: time.Date(2026, 12, 2, 15, 0, 0, 0, time.FixedZone("AEDT", 11*60*60))}))

			page := get(pages, comparisonOfStagingWithProduction)

			comparison := partOf(t, page.Body.String(), "comparison")
			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "A rate limit stops the reads of the board from GitHub for this comparison until 2026-12-02 04:00 UTC . Close the comparison", textOf(comparison))
			require.Equal(t, []shownTime{{datetime: "2026-12-02T04:00:00Z", text: "2026-12-02 04:00 UTC"}}, shownTimesOf(comparison))
		})

		t.Run("a read that fails shows, in the place of the comparison, a message with its cause and a link to the page with no comparison, and the page answers 200 with its rows", func(t *testing.T) {
			pages := comparedPages(t, t.TempDir(), comparisonsThatFail(errors.New("github.com answered 502: Bad Gateway")))

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, "The board cannot read the comparison of staging and production from GitHub: github.com answered 502: Bad Gateway. Close the comparison", textOf(partOf(t, page.Body.String(), "comparison")))
			require.Equal(t, []string{"https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(partOf(t, page.Body.String(), "comparison")))
			require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6")
		})

		t.Run("a store that cannot read a commit of the list of the second row shows a message, answers 500 and writes the error to the log with the repository", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := comparedPages(t, dataFolder, comparisonsThatAnswer(map[string]pipeline.CommitsBehind{
				releaseFix + "..." + addRetry.SHA: {Count: 1, NewestCommits: []pipeline.Commit{addRetry}},
				addRetry.SHA + "..." + releaseFix: {Count: 1, NewestCommits: []pipeline.Commit{readScheme}},
			}))
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, readScheme, nil, nil))
			execute(t, asOperator(t, dataFolder), `UPDATE commits SET committed_at = 'the morning of the commit'`)

			page := get(pages, comparisonOfStagingWithProduction)

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the commits of this comparison from its store.")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the commits of a comparison" repository=octo-org/payments`)
		})

		t.Run("when the viewer leaves the page while the board reads the comparison, the board writes no error of the store to the log", func(t *testing.T) {
			viewing, leave := context.WithCancel(context.Background())
			comparisons := stagingHas(pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}})
			comparisons.whileReading = leave
			pages := comparedPages(t, t.TempDir(), comparisons)

			pages.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(viewing, http.MethodGet, comparisonOfStagingWithProduction, nil))

			require.Equal(t, []string{"octo-org/payments " + addRetry.SHA + "..." + releaseFix, "octo-org/payments " + releaseFix + "..." + addRetry.SHA}, sortedCopy(comparisons.reads()))
			require.NotContains(t, pages.log.String(), "the board cannot read the commits of a comparison")
		})

		failedReads := map[string]func(t *testing.T, dataFolder string){
			"the pull requests": func(t *testing.T, dataFolder string) {
				execute(t, asOperator(t, dataFolder), `ALTER TABLE pull_requests RENAME TO pull_requests_aside`)
			},
			"a commit of the comparison": func(t *testing.T, dataFolder string) {
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, logDeclined, nil, nil))
				execute(t, asOperator(t, dataFolder), `UPDATE commits SET committed_at = 'the morning of the commit'`)
			},
		}
		for failed, fail := range failedReads {
			t.Run("a store that cannot read "+failed+" shows a message, answers 500 and writes the error to the log with the repository", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := comparedPages(t, dataFolder, stagingHas(pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry, logDeclined}}))
				fail(t, dataFolder)

				page := get(pages, comparisonOfStagingWithProduction)

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read the commits of this comparison from its store.")
				require.NotContains(t, page.Body.String(), "Log each declined card")
				requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the commits of a comparison" repository=octo-org/payments`)
			})
		}
	})

	t.Run("deploy history", func(t *testing.T) {
		const historyOfProduction = environmentsPath + "?history=production"

		t.Run("the name of each row links to the environments page with the query value history and the exact name of the row, also for a row of matrix values", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning)),
				deployed(1801, "production", addRetry.SHA, "success", morning),
			)
			keepDeployJob(t, storeIn(t, dataFolder), payments, 1802, "Deploy invoices to workers")

			page := get(pages, environmentsPath)

			links := linkAddresses(partOf(t, page.Body.String(), "environments"))
			require.Contains(t, links, "https://board.example.com/repositories/octo-org/payments/environments?history=production")
			require.Contains(t, links, "https://board.example.com/repositories/octo-org/payments/environments?history=workers+%C2%B7+invoices")
		})

		t.Run("the page whose address names a row shows, in the part of the environments below the table, a heading that names the row and each deploy of the row newest first, with its time, the short SHA of its commit, the subject when the store holds the commit, its result and the chips Live and Live before, and no deploy of another row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments,
				deployed(1801, "production", addRetry.SHA, "success", morning),
				deployed(1802, "production", releaseFix, "failure", morning.Add(3*time.Hour)),
				deployed(1803, "production", refundRetryHead.SHA, "success", morning.Add(2*time.Hour)),
				pipeline.Deployment{ID: 1804, Environment: "production", SHA: logDeclined.SHA, Ref: "main", CreatedAt: morning.Add(4 * time.Hour)},
				deployed(1805, "production", readScheme.SHA, "success", morning.Add(5*time.Hour)),
				deployed(1806, "production", releaseFix, "in_progress", morning.Add(6*time.Hour)),
				deployed(1807, "staging", "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", "success", morning),
			)

			page := get(pages, historyOfProduction)

			require.Equal(t, http.StatusOK, page.Code)
			environments := partOf(t, page.Body.String(), "environments")
			requireInOrder(t, textOf(environments), "production b3c4d5e", "staging 5e6f7a8", "Deploy history of production")
			require.Equal(t, "Deploy history of production Close the history Deployed Commit Result Run "+
				"2026-11-20 15:36 UTC 9e8d7c6 In progress – "+
				"2026-11-20 14:36 UTC b3c4d5e Succeeded Live – "+
				"2026-11-20 13:36 UTC c4d5e6f No status – "+
				"2026-11-20 11:36 UTC 4a5b6c7 Succeeded Live before – "+
				"2026-11-20 12:36 UTC 9e8d7c6 Failed – "+
				"2026-11-20 09:36 UTC 3f2a1c9 Add a retry to the payment client Succeeded – "+
				"The oldest deploy that the board holds for production is from 2026-11-20 09:36 UTC .", textOf(partOf(t, environments, "deploy-history")))
		})

		t.Run("each deploy gives the script of the board the time of its deploy in UTC in RFC 3339 form, also for a time that has another zone, with that time in UTC in the layout of the board as its text, and the sentence below the deploys gives the time of the oldest deploy", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				deployed(1802, "production", releaseFix, "success", morning),
				deployed(1801, "production", addRetry.SHA, "success", morning.In(time.FixedZone("AEDT", 11*60*60)).Add(-2*time.Hour)),
			)

			page := get(pages, historyOfProduction)

			require.Equal(t, []shownTime{
				{datetime: "2026-11-20T09:36:12Z", text: "2026-11-20 09:36 UTC"},
				{datetime: "2026-11-20T07:36:12Z", text: "2026-11-20 07:36 UTC"},
				{datetime: "2026-11-20T07:36:12Z", text: "2026-11-20 07:36 UTC"},
			}, shownTimesOf(partOf(t, page.Body.String(), "deploy-history")))
		})

		t.Run("the sentence below the deploys gives the earliest time of the deploys of the history, also when an older deploy by ID has a later time", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				deployed(1802, "production", addRetry.SHA, "success", morning.Add(time.Hour)),
				deployed(1801, "production", releaseFix, "failure", morning.Add(3*time.Hour)),
			)

			page := get(pages, historyOfProduction)

			requireInOrder(t, textOf(partOf(t, page.Body.String(), "deploy-history")),
				"2026-11-20 10:36 UTC 3f2a1c9 Succeeded Live –",
				"2026-11-20 12:36 UTC 9e8d7c6 Failed –",
				"The oldest deploy that the board holds for production is from 2026-11-20 10:36 UTC .",
			)
		})

		for _, result := range []struct {
			status string
			shown  string
		}{
			{status: "success", shown: "Succeeded"},
			{status: "inactive", shown: "Succeeded"},
			{status: "failure", shown: "Failed"},
			{status: "error", shown: "Failed"},
			{status: "in_progress", shown: "In progress"},
			{status: "queued", shown: "In progress"},
			{status: "waiting", shown: "In progress"},
			{status: "", shown: "No status"},
			{status: "archived", shown: "No status"},
		} {
			t.Run("a deploy with the status "+result.status+" shows the result "+result.shown, func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments, deployed(1802, "production", addRetry.SHA, result.status, morning.Add(time.Hour)), deployed(1801, "production", releaseFix, "failure", morning))

				page := get(pages, historyOfProduction)

				requireInOrder(t, textOf(partOf(t, page.Body.String(), "deploy-history")), "3f2a1c9 "+result.shown, "9e8d7c6 Failed –")
			})
		}

		t.Run("a row with no live deployment shows no chip Live and no chip Live before, also with an inactive deploy", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1802, "production", addRetry.SHA, "failure", morning.Add(time.Hour)), deployed(1801, "production", releaseFix, "inactive", morning))

			page := get(pages, historyOfProduction)

			history := textOf(partOf(t, page.Body.String(), "deploy-history"))
			require.Contains(t, history, "3f2a1c9 Failed – 2026-11-20 09:31 UTC 9e8d7c6 Succeeded –")
			require.NotContains(t, history, "Live")
		})

		t.Run("the short SHA of a deploy whose commit the store holds links to the page of that commit on the board, one that the store does not hold links to the commit on github.com, and a link goes to the page with no history", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments, deployed(1802, "production", addRetry.SHA, "success", morning.Add(time.Hour)), deployed(1801, "production", releaseFix, "success", morning))

			page := get(pages, historyOfProduction)

			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/environments",
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA,
				"https://github.com/octo-org/payments/commit/" + releaseFix,
			}, linkAddresses(partOf(t, page.Body.String(), "deploy-history")))
		})

		t.Run("a row of matrix values has its own history, which the address names by the environment and the matrix values as the row does", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1803, "workers", refundRetryHead.SHA, "failure", morning.Add(2*time.Hour))),
				byDeployJob(deployed(1802, "workers", releaseFix, "success", morning.Add(time.Hour))),
				byDeployJob(deployed(1801, "workers", addRetry.SHA, "success", morning)),
			)
			keepDeployJob(t, opened, payments, 1803, "Deploy invoices to workers")
			keepDeployJob(t, opened, payments, 1802, "Deploy emails to workers")
			keepDeployJob(t, opened, payments, 1801, "Deploy invoices to workers")

			page := get(pages, environmentsPath+"?history=workers+%C2%B7+invoices")

			require.Equal(t, "Deploy history of workers · invoices Close the history Deployed Commit Result Run "+
				"2026-11-20 11:36 UTC 4a5b6c7 Failed Run on GitHub "+
				"2026-11-20 09:36 UTC 3f2a1c9 Succeeded Live Run on GitHub "+
				"The oldest deploy that the board holds for workers · invoices is from 2026-11-20 09:36 UTC .", textOf(partOf(t, page.Body.String(), "deploy-history")))
		})

		for _, missing := range []struct {
			name    string
			history string
		}{
			{name: "a name that no row has", history: "uat"},
			{name: "a name that differs from the name of a row in case", history: "Production"},
		} {
			t.Run("an address that names "+missing.name+" says that the board holds no deploy history for it, with the rows and a link to the page with no history", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))

				page := get(pages, environmentsPath+"?history="+url.QueryEscape(missing.history))

				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, "The board holds no deploy history for "+missing.history+". Close the history", textOf(partOf(t, page.Body.String(), "deploy-history")))
				require.Equal(t, []string{"https://board.example.com/repositories/octo-org/payments/environments"}, linkAddresses(partOf(t, page.Body.String(), "deploy-history")))
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main –")
			})
		}

		t.Run("a page whose address names no history shows no history", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))

			page := get(pages, environmentsPath)

			require.Equal(t, http.StatusOK, page.Code)
			require.NotContains(t, page.Body.String(), `id="deploy-history"`)
			require.NotContains(t, page.Body.String(), "Deploy history of")
		})

		t.Run("with a history, a list and a comparison open, the link that closes each keeps the other two, the name and the count of a row keep the list and the comparison, and the form keeps the list and the history", func(t *testing.T) {
			dataFolder := t.TempDir()
			installRepositories(t, storeIn(t, dataFolder), payments)
			keepDeployments(t, dataFolder, payments,
				deployed(1804, "staging", addRetry.SHA, "success", morning.Add(time.Hour)),
				deployed(1803, "production", releaseFix, "success", morning),
			)
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme}})
			comparisons := comparisonsThatAnswer(map[string]pipeline.CommitsBehind{releaseFix + "..." + addRetry.SHA: {Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{addRetry}}, addRetry.SHA + "..." + releaseFix: {}})
			pages := newPages(t, dataFolder, viewersOf(payments), comparisons.inConfig)

			page := get(pages, environmentsPath+"?behind=production&first=staging&history=staging&second=production").Body.String()

			const environments = "https://board.example.com/repositories/octo-org/payments/environments"
			require.Equal(t, environments+"?behind=production&first=staging&second=production", linkAddresses(partOf(t, page, "deploy-history"))[0])
			require.Equal(t, environments+"?first=staging&history=staging&second=production", linkAddresses(partOf(t, page, "commits-behind"))[0])
			require.Equal(t, environments+"?behind=production&history=staging", linkAddresses(partOf(t, page, "comparison"))[0])
			require.Equal(t, []string{
				environments + "?behind=production&first=staging&history=production&second=production",
				"https://github.com/octo-org/payments/commit/" + releaseFix,
				environments + "?behind=production&first=staging&history=staging&second=production",
				environments + "?behind=production&first=staging&history=staging&second=production",
				"https://github.com/octo-org/payments/commit/" + addRetry.SHA,
			}, linkAddresses(partOf(t, page, "environments"))[:5])
			require.Equal(t, []string{"behind=production", "history=staging"}, rowFormsOf(page)[0].hidden)
		})

		heldRun := func(id int64, workflowName, event string) pipeline.Run {
			return pipeline.Run{ID: id, Attempt: 1, WorkflowName: workflowName, Event: event, Status: "completed", Conclusion: "success", URL: fmt.Sprintf("https://github.com/octo-org/payments/actions/runs/%d", id), CreatedAt: morning}
		}

		t.Run("a deploy whose run the store holds shows the workflow name of the run, which links to the run on the page of the head commit of the run, also a run of another commit than the deploy, and a deploy with no run shows –", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{heldRun(30434043, "Deploy", "push")}, nil))
			keepDeployments(t, dataFolder, payments,
				byDeployJob(deployed(1802, "production", releaseFix, "success", morning.Add(time.Hour))),
				deployed(1801, "production", releaseFix, "success", morning),
			)
			keepDeployJobOfRun(t, opened, payments, 1802, 30434043)

			page := get(pages, historyOfProduction)

			history := partOf(t, page.Body.String(), "deploy-history")
			requireInOrder(t, textOf(history), "9e8d7c6 Succeeded Live Deploy", "9e8d7c6 Succeeded Live before –")
			require.Equal(t, []string{
				"https://board.example.com/repositories/octo-org/payments/environments",
				"https://github.com/octo-org/payments/commit/" + releaseFix,
				"https://board.example.com/repositories/octo-org/payments/commits/" + addRetry.SHA + "/runs/30434043",
				"https://github.com/octo-org/payments/commit/" + releaseFix,
			}, linkAddresses(history))
		})

		for _, event := range []string{"schedule", "issue_comment"} {
			t.Run("a deploy whose run the store holds with the event "+event+" of the other runs shows the workflow name of the run, which links to the run on GitHub", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, addRetry, []pipeline.Run{heldRun(30434042, "Nightly deploy", event)}, nil))
				keepDeployments(t, dataFolder, payments, byDeployJob(deployed(1802, "production", addRetry.SHA, "success", morning)))
				keepDeployJobOfRun(t, opened, payments, 1802, 30434042)

				page := get(pages, historyOfProduction)

				history := partOf(t, page.Body.String(), "deploy-history")
				require.Contains(t, textOf(history), "3f2a1c9 Add a retry to the payment client Succeeded Live Nightly deploy")
				require.Equal(t, "https://github.com/octo-org/payments/actions/runs/30434042", linkAddresses(history)[2])
			})
		}

		t.Run("a deploy whose deploy job names a run that the store does not hold shows Run on GitHub, which links to the run on github.com", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, byDeployJob(deployed(1802, "production", releaseFix, "success", morning)))
			keepDeployJobOfRun(t, storeIn(t, dataFolder), payments, 1802, 30434041)

			page := get(pages, historyOfProduction)

			history := partOf(t, page.Body.String(), "deploy-history")
			require.Contains(t, textOf(history), "9e8d7c6 Succeeded Live Run on GitHub")
			require.Equal(t, "https://github.com/octo-org/payments/actions/runs/30434041", linkAddresses(history)[2])
		})

		t.Run("a store that cannot read the runs of the deployments shows a message, answers 500 and writes the error to the log with the repository", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, byDeployJob(deployed(1802, "production", releaseFix, "success", morning)))
			keepDeployJobOfRun(t, storeIn(t, dataFolder), payments, 1802, 30434041)
			execute(t, asOperator(t, dataFolder), `UPDATE deployments SET run_id = 'the run of the deploy'`)

			page := get(pages, historyOfProduction)

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the deploy history of this environment from its store.")
			require.NotContains(t, page.Body.String(), "Deploy history of")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the deploy history of a repository" repository=octo-org/payments error=`)
		})

		for _, address := range []struct {
			name  string
			query string
		}{
			{name: "names no history", query: ""},
			{name: "names a history of a row that the page does not have", query: "?history=uat"},
		} {
			t.Run("a page whose address "+address.name+" reads no run of the deployments and answers 200", func(t *testing.T) {
				dataFolder := t.TempDir()
				pages := pagesOfPayments(t, dataFolder)
				keepDeployments(t, dataFolder, payments, byDeployJob(deployed(1802, "production", releaseFix, "success", morning)))
				keepDeployJobOfRun(t, storeIn(t, dataFolder), payments, 1802, 30434041)
				execute(t, asOperator(t, dataFolder), `UPDATE deployments SET run_id = 'the run of the deploy'`)

				page := get(pages, environmentsPath+address.query)

				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-20 09:36 UTC main –")
			})
		}

		t.Run("a store that cannot read the commit of a deploy of the history shows a message, answers 500 and writes the error to the log with the repository", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), payments.ID, addRetry, nil, nil))
			keepDeployments(t, dataFolder, payments, deployed(1804, "production", releaseFix, "success", morning.Add(time.Hour)), deployed(1803, "production", addRetry.SHA, "success", morning))
			execute(t, asOperator(t, dataFolder), `UPDATE commits SET committed_at = 'the morning of the commit'`)

			page := get(pages, historyOfProduction)

			require.Equal(t, http.StatusInternalServerError, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read the deploy history of this environment from its store.")
			require.NotContains(t, page.Body.String(), "Deploy history of")
			requireLogged(t, pages.log, `level=ERROR msg="the board cannot read the deploy history of a repository" repository=octo-org/payments error=`)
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

		t.Run("the address that the updates of a page with a list fetch keeps the query value that names the row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "workers", releaseFix, "success", morning))

			page := get(pages, environmentsPath+"?behind=workers+%C2%B7+invoices").Body.String()

			require.Equal(t, environmentsPath+"?behind=workers+%C2%B7+invoices", followOf(t, page).fetch)
		})

		t.Run("the address that the updates of a page with a history fetch keeps the query value that names the row", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "workers", releaseFix, "success", morning))

			page := get(pages, environmentsPath+"?history=workers+%C2%B7+invoices").Body.String()

			require.Equal(t, environmentsPath+"?history=workers+%C2%B7+invoices", followOf(t, page).fetch)
		})

		t.Run("a fetch after a new deployment of the row with the status in_progress shows it first with In progress, and a fetch after its status success shows Succeeded with the chip Live, and the chip Live before on the deploy that was live before it", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))
			page := get(pages, environmentsPath+"?history=production").Body.String()
			keepDeployments(t, dataFolder, payments, deployed(1804, "production", addRetry.SHA, "in_progress", morning.Add(time.Hour)))

			started := get(pages, followOf(t, page).fetch).Body.String()
			succeeded := deployed(1804, "production", addRetry.SHA, "success", morning.Add(time.Hour+10*time.Minute))
			succeeded.StatusID = 52009804
			keepDeployments(t, dataFolder, payments, succeeded)
			ended := get(pages, followOf(t, page).fetch).Body.String()

			require.Equal(t, "Deploy history of production Close the history Deployed Commit Result Run "+
				"2026-11-20 10:36 UTC 3f2a1c9 In progress – "+
				"2026-11-20 09:36 UTC 9e8d7c6 Succeeded Live – "+
				"The oldest deploy that the board holds for production is from 2026-11-20 09:36 UTC .", textOf(partOf(t, started, "deploy-history")))
			require.Equal(t, "Deploy history of production Close the history Deployed Commit Result Run "+
				"2026-11-20 10:46 UTC 3f2a1c9 Succeeded Live – "+
				"2026-11-20 09:36 UTC 9e8d7c6 Succeeded Live before – "+
				"The oldest deploy that the board holds for production is from 2026-11-20 09:36 UTC .", textOf(partOf(t, ended, "deploy-history")))
		})

		t.Run("a fetch after a push to the branch shows the newest commits behind that the store holds after the push", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{readScheme}})
			page := get(pages, environmentsPath+"?behind=production").Body.String()
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme}})

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Equal(t, "production: 2 commits behind main Close the list Commit Subject Author Pull request c4d5e6f Log each declined card Grace Hopper – b3c4d5e Read the card scheme from the token Mona Lisa –", textOf(partOf(t, fetched, "commits-behind")))
		})

		t.Run("a fetch after a deploy of a new live commit of the row shows the list of the new live commit once the board read its commits behind", func(t *testing.T) {
			dataFolder := t.TempDir()
			pages := pagesOfPayments(t, dataFolder)
			keepDeployments(t, dataFolder, payments, deployed(1803, "production", releaseFix, "success", morning))
			keepCommitsBehind(t, dataFolder, payments, 1803, pipeline.CommitsBehind{Count: 2, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined, readScheme}})
			page := get(pages, environmentsPath+"?behind=production").Body.String()
			keepDeployments(t, dataFolder, payments, deployed(1804, "production", addRetry.SHA, "success", morning.Add(time.Hour)))
			keepCommitsBehind(t, dataFolder, payments, 1804, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: []pipeline.Commit{logDeclined}})

			fetched := get(pages, followOf(t, page).fetch).Body.String()

			require.Equal(t, "production: 1 commit behind main Close the list Commit Subject Author Pull request c4d5e6f Log each declined card Grace Hopper –", textOf(partOf(t, fetched, "commits-behind")))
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

type fakeComparisons struct {
	answers      map[string]pipeline.CommitsBehind
	err          error
	whileReading func()

	mu   sync.Mutex
	read []string
}

func comparisonsThatAnswer(answers map[string]pipeline.CommitsBehind) *fakeComparisons {
	return &fakeComparisons{answers: answers}
}

func comparisonsThatFail(err error) *fakeComparisons {
	return &fakeComparisons{err: err}
}

func (f *fakeComparisons) inConfig(config *view.Config) {
	config.CommitsBehind = f.commitsBehind
}

func (f *fakeComparisons) commitsBehind(_ context.Context, repository github.Repository, base, head string) (pipeline.CommitsBehind, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read = append(f.read, repository.FullName()+" "+base+"..."+head)
	if f.whileReading != nil {
		f.whileReading()
	}
	if f.err != nil {
		return pipeline.CommitsBehind{}, f.err
	}
	behind, found := f.answers[base+"..."+head]
	if !found {
		return pipeline.CommitsBehind{}, fmt.Errorf("the test gives no compare of %s...%s", base, head)
	}
	return behind, nil
}

func (f *fakeComparisons) reads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.read...)
}

type rowForm struct {
	method string
	action string
	hidden []string
	lists  []rowList
}

func sortedCopy(values []string) []string {
	sorted := append([]string{}, values...)
	slices.Sort(sorted)
	return sorted
}

type rowList struct {
	label  string
	name   string
	rows   []string
	shown  []string
	chosen string
}

func rowFormsOf(page string) []rowForm {
	attribute := func(tag, name string) string {
		found := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag)
		if found == nil {
			return ""
		}
		return html.UnescapeString(found[1])
	}
	var forms []rowForm
	for _, form := range regexp.MustCompile(`(?s)<form ([^>]*)>(.*?)</form>`).FindAllStringSubmatch(page, -1) {
		lists := regexp.MustCompile(`(?s)<label[^>]*>([^<]*)<select ([^>]*)>(.*?)</select>`).FindAllStringSubmatch(form[2], -1)
		if len(lists) == 0 {
			continue
		}
		found := rowForm{method: attribute(" "+form[1], "method"), action: attribute(" "+form[1], "action")}
		for _, input := range regexp.MustCompile(`<input ([^>]*type="hidden"[^>]*)>`).FindAllStringSubmatch(form[2], -1) {
			found.hidden = append(found.hidden, attribute(" "+input[1], "name")+"="+attribute(" "+input[1], "value"))
		}
		for _, list := range lists {
			listed := rowList{label: strings.TrimSpace(list[1]), name: attribute(" "+list[2], "name")}
			for _, option := range regexp.MustCompile(`<option ([^>]*)>([^<]*)</option>`).FindAllStringSubmatch(list[3], -1) {
				value := attribute(" "+option[1], "value")
				listed.rows = append(listed.rows, value)
				listed.shown = append(listed.shown, html.UnescapeString(option[2]))
				if regexp.MustCompile(`(^| )selected( |$)`).MatchString(option[1]) {
					listed.chosen = value
				}
			}
			found.lists = append(found.lists, listed)
		}
		forms = append(forms, found)
	}
	return forms
}

func byDeployJob(deployment pipeline.Deployment) pipeline.Deployment {
	deployment.JobID = 86201400 + deployment.ID
	return deployment
}

func keepDeployJobOfRun(t *testing.T, opened *store.Store, repository github.Repository, deploymentID, runID int64) {
	t.Helper()
	job := github.JobChange{RunID: runID, RunAttempt: 1, Job: pipeline.Job{ID: 86201400 + deploymentID, Name: "deploy", Status: "completed", Conclusion: "success"}}
	require.NoError(t, opened.KeepDeployJob(context.Background(), repository.ID, deploymentID, job, ".github/workflows/deploy.yml", github.WorkflowFile{}))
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
