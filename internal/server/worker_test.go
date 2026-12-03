//go:build unit

package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"bufio"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const refuseInstallations = `CREATE TRIGGER refuse_installations BEFORE INSERT ON installations BEGIN SELECT RAISE(ABORT, 'the store refuses installations'); END`

var (
	paymentsOfOctoOrg = github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
	ledgerOfOctoOrg   = github.Repository{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"}
	invoicesOfOctoOrg = github.Repository{ID: 718302612, InstallationID: 52817394, Owner: "octo-org", Name: "invoices"}
)

func TestWorker(t *testing.T) {
	t.Run("installation", func(t *testing.T) {
		t.Run("an installation delivery with the action created keeps each repository of the installation, with its ID and its full name", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
			})
		})

		t.Run("an installation delivery with the action deleted removes the repositories of the installation", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

				postRecorded(t, board, "delivery-2", "installation", "installation_deleted.json")

				requireRepositories(t, dataFolder, nil)
			})
		})

		t.Run("an installation_repositories delivery with the action added keeps the repositories that it adds, and the others stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_added.json")

				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, ledgerOfOctoOrg, paymentsOfOctoOrg})
			})
		})

		t.Run("an installation_repositories delivery with the action added for an installation that the store does not hold keeps the installation, with its account, and the repositories that it adds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)

				postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_added.json")

				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg})
				require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, dataFolder))
			})
		})

		t.Run("an installation_repositories delivery with the action removed removes the repositories that it removes, and the others stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
			})
		})
	})

	t.Run("workflow_run", func(t *testing.T) {
		const paymentsUpdates = "/repositories/octo-org/payments/updates"
		otherBranchesIn := func(t *testing.T, dataFolder string) []pipeline.Branch {
			branches, err := storeIn(t, dataFolder).OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, time.Time{}, 100)
			require.NoError(t, err)
			return branches
		}

		t.Run("a workflow_run delivery of a commit that the store holds keeps the run within a few seconds, and the page of the commit shows its box with the icon of its state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA, signIn(t, board, "a1b2c3"))
				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, titlesOf(graphOf(page.Body.String())), "CI: queued")
			})
		})

		t.Run("deliveries of one run that come out of order end at the newest state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_completed.json", createdAt)
				postRun(t, board, "delivery-2", "workflow_run_requested.json", createdAt)
				postRun(t, board, "delivery-3", "workflow_run_in_progress.json", createdAt)

				requireNoDeliveryToWork(t, dataFolder)
				requireRuns(t, dataFolder, []pipeline.Run{completedCI(createdAt)})
			})
		})

		t.Run("deliveries of one run that come out of order end at the newest state, also with a restart of the server between them", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				first := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				stopFirst := runUntilStopped(t, first)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, first, "delivery-1", "workflow_run_completed.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{completedCI(createdAt)})
				stopFirst()
				require.NoError(t, first.Close())
				restarted := runningBoard(t, dataFolder, io.Discard)

				postRun(t, restarted, "delivery-2", "workflow_run_in_progress.json", createdAt)

				requireNoDeliveryToWork(t, dataFolder)
				requireRuns(t, dataFolder, []pipeline.Run{completedCI(createdAt)})
			})
		})

		t.Run("a delivery that the worker works again after a stop that came before it marked the delivery worked leaves the same run", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				first := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				stopFirst := runUntilStopped(t, first)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, first, "delivery-1", "workflow_run_in_progress.json", createdAt)
				postRecorded(t, first, "delivery-2", "workflow_job", "workflow_job_completed.json")
				requireNoDeliveryToWork(t, dataFolder)
				stopFirst()
				require.NoError(t, first.Close())
				execute(t, asOperator(t, dataFolder), `UPDATE deliveries SET worked_at = NULL WHERE id = 'delivery-1'`)

				runningBoard(t, dataFolder, io.Discard)

				requireNoDeliveryToWork(t, dataFolder)
				inProgress := recordedCI(createdAt)
				inProgress.Status = "in_progress"
				inProgress.Jobs = []pipeline.Job{completedBuild()}
				requireRuns(t, dataFolder, []pipeline.Run{inProgress})
			})
		})

		t.Run("a delivery of a commit that the store does not hold keeps only the branch of its run, with the time that GitHub created the run: it keeps no run, reads nothing from GitHub, sends no update, and counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, nil))
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()
				createdAt := postedAt.Add(-time.Hour).UTC().Truncate(time.Second)

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"head_branch": "release/2.0", "created_at": createdAt.Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, postedAt))
				require.Equal(t, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt}}, otherBranchesIn(t, dataFolder))
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
				require.Empty(t, requestsOf(gitHub, "/repos/"))
			})
		})

		t.Run("the first push to a new release branch puts the branch in the branch selector of the next page of the repository, also when the store holds no commit of the branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const paymentsAddress = "https://board.example.com/repositories/octo-org/payments"
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepDefaultBranch(context.Background(), paymentsOfOctoOrg.ID, "main"))

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{
					"head_branch": "release/2.0", "head_sha": "7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f", "created_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
				})

				requireNoDeliveryToWork(t, dataFolder)
				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))
				require.Equal(t, http.StatusOK, page.Code)
				require.Equal(t, branchSelector{shown: "Branch main", entries: []selectorEntry{
					{name: "main", address: paymentsAddress, shown: true},
					{name: "release/2.0", address: paymentsAddress + "?branch=release%2F2.0"},
				}}, branchSelectorOf(t, page.Body.String()))
			})
		})

		t.Run("a run that GitHub created before the days to keep runs changes nothing, reads nothing from GitHub, and counts as worked, as the backfill keeps none", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-91*24*time.Hour))

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("a run that GitHub created before the days to keep runs, and in the 30 days before the keep, keeps its branch and no run, and reads nothing from GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 7)
				holdCommit(t, dataFolder)
				run(t, board)
				createdAt := time.Now().Add(-10 * 24 * time.Hour).UTC().Truncate(time.Second)

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"head_branch": "release/2.0", "created_at": createdAt.Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt}}, otherBranchesIn(t, dataFolder))
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("a run that GitHub created more than 30 days before the keep keeps no branch, also when the days to keep runs are more than 30, and the store keeps the run with its head branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-31 * 24 * time.Hour).UTC().Truncate(time.Second)

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"head_branch": "release/2.0", "created_at": createdAt.Format(time.RFC3339)})

				ofRelease := recordedCI(createdAt)
				ofRelease.HeadBranch = "release/2.0"
				requireRuns(t, dataFolder, []pipeline.Run{ofRelease})
				require.Empty(t, otherBranchesIn(t, dataFolder))
			})
		})

		t.Run("a run that names no branch, such as a run of a pull request, keeps no branch, and the store keeps the run with its head branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"event": "pull_request", "head_branch": "retry-refunds", "created_at": createdAt.Format(time.RFC3339)})

				ofPullRequest := recordedCI(createdAt)
				ofPullRequest.Event = "pull_request"
				ofPullRequest.HeadBranch = "retry-refunds"
				requireRuns(t, dataFolder, []pipeline.Run{ofPullRequest})
				require.Empty(t, otherBranchesIn(t, dataFolder))
			})
		})

		t.Run("a run of a repository that the store does not hold keeps no branch, and the delivery counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)

				postRunOf(t, board, "delivery-1", ledgerOfOctoOrg, map[string]any{"head_branch": "release/2.0", "created_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				require.Zero(t, rowsIn(t, dataFolder, "branches"))
			})
		})

		t.Run("an error of the store at the keep of the branch of a run makes the worker try the delivery again after 1 second, and the branch is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_branches BEFORE INSERT ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses branches'); END`)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"head_branch": "release/2.0", "created_at": createdAt.Format(time.RFC3339)})

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[0])
				execute(t, operator, `DROP TRIGGER refuse_branches`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt}}, otherBranchesIn(t, dataFolder))
			})
		})

		t.Run("an error of the store makes the worker try the delivery again after 1 second, and the run is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_runs BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[0])
				execute(t, operator, `DROP TRIGGER refuse_runs`)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})
		t.Run("an error of the store at the keep of a run that the store holds makes the worker try the delivery again, and the newer state is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, recordedCI(createdAt), nil))
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_runs BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
				run(t, board)

				postRun(t, board, "delivery-1", "workflow_run_completed.json", createdAt)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_runs`)
				requireRuns(t, dataFolder, []pipeline.Run{completedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})
	})

	t.Run("workflow_job", func(t *testing.T) {
		t.Run("a workflow_job delivery of a run that the store holds adds the job, and the page of the commit shows it with the icon of its state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{{ID: 86200950, Name: "build", Status: "queued", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
				page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA, signIn(t, board, "a1b2c3"))
				require.Contains(t, titlesOf(graphOf(page.Body.String())), "build: queued")
			})
		})

		t.Run("a workflow_job delivery changes the state of a job that the store holds, and the page shows its new icon", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_completed.json")

				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{completedBuild()}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
				page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA, signIn(t, board, "a1b2c3"))
				require.Contains(t, titlesOf(graphOf(page.Body.String())), "build: success")
			})
		})

		t.Run("a workflow_job delivery of a completed job that failed keeps the job with its failed step and the count of its steps", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				postJobWith(t, board, "delivery-2", "workflow_job_completed.json", map[string]any{
					"conclusion": "failure",
					"steps": []any{
						map[string]any{"number": 1, "name": "Set up job", "status": "completed", "conclusion": "success"},
						map[string]any{"number": 2, "name": "Run go test ./...", "status": "completed", "conclusion": "failure"},
						map[string]any{"number": 3, "name": "Complete job", "status": "completed", "conclusion": "success"},
					},
				})

				failedBuild := completedBuild()
				failedBuild.Conclusion = "failure"
				failedBuild.FailedStep, failedBuild.StepCount = pipeline.Step{Number: 2, Name: "Run go test ./..."}, 3
				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{failedBuild}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
			})
		})

		t.Run("deliveries of one job that come out of order end at the newest state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_completed.json")
				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_in_progress.json")
				postRecorded(t, board, "delivery-4", "workflow_job", "workflow_job_queued.json")

				requireNoDeliveryToWork(t, dataFolder)
				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{completedBuild()}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
			})
		})

		t.Run("a workflow_job delivery of a run that the store does not hold changes nothing, and counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)

				postRecorded(t, board, "delivery-1", "workflow_job", "workflow_job_queued.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, 0, rowsIn(t, dataFolder, "jobs"))
			})
		})

		t.Run("an error of the store makes the worker try the delivery again after 1 second, and the job is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, recordedCI(createdAt), nil))
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_jobs BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
				postRecorded(t, board, "delivery-1", "workflow_job", "workflow_job_completed.json")

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[0])
				execute(t, operator, `DROP TRIGGER refuse_jobs`)
				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{completedBuild()}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("a job that waits for approval", func(t *testing.T) {
			waitingBuild := pipeline.Job{ID: 86200950, Name: "build", Status: "waiting", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
			production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}, {Name: "Release Managers", Team: true}}}
			approvedProduction := pipeline.Approval{
				Environment: "production",
				Review:      &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 26, 10, 9, 30, 0, time.UTC)},
			}
			boardWithRun := func(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) (*server.Server, pipeline.Run) {
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				return board, recordedCI(createdAt)
			}
			postWaiting := func(t *testing.T, board *server.Server, id string) {
				postJobWith(t, board, id, "workflow_job_queued.json", map[string]any{"status": "waiting"})
			}

			t.Run("a delivery that moves a job of a held run into the status waiting makes the worker read the approvals of the run, and the store then holds the approval of its environment with its reviewers", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

					postWaiting(t, board, "delivery-3")

					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			t.Run("the worker reads the approvals from the repository of the job when the store holds more than one repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					apiOfOctoOrg := github.Repository{ID: 718302500, InstallationID: 52817394, Owner: "octo-org", Name: "api"}
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					opened := storeIn(t, dataFolder)
					installRepositories(t, opened, apiOfOctoOrg, paymentsOfOctoOrg)
					require.NoError(t, opened.MarkBackfilled(context.Background(), apiOfOctoOrg.ID, nil))
					run(t, board)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
					requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})

					postWaiting(t, board, "delivery-2")

					ci := recordedCI(createdAt)
					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			t.Run("a later delivery that moves the job out of waiting reads the approvals again, and the store then holds the review of its environment with its time and the reviewers that it held", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")
					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, approvedProduction)

					postJobWith(t, board, "delivery-3", "workflow_job_queued.json", map[string]any{"status": "in_progress", "started_at": "2026-11-26T10:09:32Z"})

					started := waitingBuild
					started.Status = "in_progress"
					started.StartedAt = time.Date(2026, 11, 26, 10, 9, 32, 0, time.UTC)
					ci.Jobs = []pipeline.Job{started}
					ci.Approvals = []pipeline.Approval{{Environment: "production", Reviewers: production.Reviewers, Review: approvedProduction.Review}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 2)
				})
			})

			t.Run("a second job of the attempt that starts to wait while the store holds an approval with no review reads nothing, and neither does a delivery that repeats the status waiting", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")

					postJobWith(t, board, "delivery-3", "workflow_job_queued.json", map[string]any{"id": 86200951, "name": "lint", "status": "waiting"})
					postWaiting(t, board, "delivery-4")

					waitingLint := waitingBuild
					waitingLint.ID, waitingLint.Name = 86200951, "lint"
					ci.Jobs = []pipeline.Job{waitingBuild, waitingLint}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					requireNoDeliveryToWork(t, dataFolder)
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 1)
				})
			})

			t.Run("when GitHub lists no pending environment for an attempt with a waiting job, the next keep of a job of that attempt reads again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)

					postWaiting(t, board, "delivery-3")

					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 2)
				})
			})

			t.Run("when GitHub refuses the read, the store keeps the job as the delivery gives it, the log names the repository, the run and the cause, the delivery counts as worked, and the repository is not marked to backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().
						answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642).
						answer(pendingDeploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error"}`)
					board, ci := boardWithRun(t, dataFolder, gitHub, log)

					postWaiting(t, board, "delivery-2")

					requireLogged(t, log, `level=WARN msg="the board cannot read the approvals of a run from GitHub, and keeps the run and its jobs as it read them" repository=octo-org/payments run=30433642 error="github.com answered 500: Server Error"`)
					requireNoDeliveryToWork(t, dataFolder)
					ci.Jobs = []pipeline.Job{waitingBuild}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})

			t.Run("an error of the store at the keep of the approvals makes the worker try the delivery again after 1 second, and the approvals are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, `CREATE TRIGGER refuse_approvals BEFORE INSERT ON approvals BEGIN SELECT RAISE(ABORT, 'the store refuses approvals'); END`)

					postWaiting(t, board, "delivery-2")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, "1s", waitsAfterErrors(log)[0])
					execute(t, operator, `DROP TRIGGER refuse_approvals`)
					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})

			t.Run("an error of the store at the read of the repository of the job makes the worker try the delivery again after 1 second, and the approvals are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, `ALTER TABLE repositories RENAME TO repositories_aside`)

					postWaiting(t, board, "delivery-2")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, "1s", waitsAfterErrors(log)[0])
					execute(t, operator, `ALTER TABLE repositories_aside RENAME TO repositories`)
					ci.Jobs = []pipeline.Job{waitingBuild}
					ci.Approvals = []pipeline.Approval{production}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})

			t.Run("a read that GitHub refuses when the job leaves waiting is tried again at the next keep of a job of the attempt, and the store then holds the review", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, approvedProduction).
						answer(pendingDeploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error"}`)
					postJobWith(t, board, "delivery-3", "workflow_job_queued.json", map[string]any{"status": "in_progress", "started_at": "2026-11-26T10:09:32Z"})
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, approvedProduction)

					postJobWith(t, board, "delivery-4", "workflow_job_completed.json", map[string]any{"started_at": "2026-11-26T10:09:32Z"})

					ci.Jobs = []pipeline.Job{{ID: 86200950, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: waitingBuild.CreatedAt, StartedAt: time.Date(2026, 11, 26, 10, 9, 32, 0, time.UTC), EndedAt: completedBuild().EndedAt, StepCount: 2}}
					ci.Approvals = []pipeline.Approval{{Environment: "production", Reviewers: production.Reviewers, Review: approvedProduction.Review}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 3)
				})
			})

			t.Run("a job that the store holds as waiting with no approval, as the backfill keeps it, gets the approvals of its run read when it leaves waiting", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, approvedProduction)
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					backfilled := recordedCI(createdAt)
					backfilled.Jobs = []pipeline.Job{waitingBuild}
					require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, backfilled, nil))
					run(t, board)

					postJobWith(t, board, "delivery-1", "workflow_job_queued.json", map[string]any{"status": "in_progress", "started_at": "2026-11-26T10:09:32Z"})

					started := waitingBuild
					started.Status = "in_progress"
					started.StartedAt = time.Date(2026, 11, 26, 10, 9, 32, 0, time.UTC)
					backfilled.Jobs = []pipeline.Job{started}
					backfilled.Approvals = []pipeline.Approval{approvedProduction}
					requireRuns(t, dataFolder, []pipeline.Run{backfilled})
				})
			})

			t.Run("an environment that a later read no longer names, for example one with a wait timer and no reviewer, does not hold back the read of a later wait of another environment", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					staging := pipeline.Approval{Environment: "staging"}
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, staging)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642)
					postJobWith(t, board, "delivery-3", "workflow_job_queued.json", map[string]any{"status": "in_progress", "started_at": "2026-11-26T10:05:00Z"})
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)

					postJobWith(t, board, "delivery-4", "workflow_job_queued.json", map[string]any{"id": 86200951, "name": "lint", "status": "waiting"})

					started := waitingBuild
					started.Status = "in_progress"
					started.StartedAt = time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC)
					waitingLint := waitingBuild
					waitingLint.ID, waitingLint.Name = 86200951, "lint"
					ci.Jobs = []pipeline.Job{started, waitingLint}
					ci.Approvals = []pipeline.Approval{production, staging}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 3)
				})
			})

			t.Run("a second job that waits for an environment that a reviewer approved earlier in the attempt shows the new wait, and the store keeps the earlier review", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postWaiting(t, board, "delivery-2")
					requireNoDeliveryToWork(t, dataFolder)
					untimedReview := &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Ship it"}
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, pipeline.Approval{Environment: "production", Review: untimedReview})
					postJobWith(t, board, "delivery-3", "workflow_job_queued.json", map[string]any{"status": "in_progress", "started_at": "2026-11-26T10:09:32Z"})
					postJobWith(t, board, "delivery-4", "workflow_job_completed.json", map[string]any{"started_at": "2026-11-26T10:09:32Z"})
					requireNoDeliveryToWork(t, dataFolder)
					secondWait := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}}
					gitHub.answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, secondWait, pipeline.Approval{Environment: "production", Review: untimedReview})

					postJobWith(t, board, "delivery-5", "workflow_job_queued.json", map[string]any{"id": 86200951, "name": "migrate", "status": "waiting"})

					migrate := waitingBuild
					migrate.ID, migrate.Name = 86200951, "migrate"
					ci.Jobs = []pipeline.Job{{ID: 86200950, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: waitingBuild.CreatedAt, StartedAt: time.Date(2026, 11, 26, 10, 9, 32, 0, time.UTC), EndedAt: completedBuild().EndedAt, StepCount: 2}, migrate}
					ci.Approvals = []pipeline.Approval{{Environment: "production", Reviewers: secondWait.Reviewers, Review: untimedReview}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 3)
				})
			})

			t.Run("a waiting job of a repository that the store no longer holds reads nothing", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
					board, _ := boardWithRun(t, dataFolder, gitHub, io.Discard)
					execute(t, asOperator(t, dataFolder), `PRAGMA foreign_keys = ON; DELETE FROM repositories WHERE id = 718302541`)

					postWaiting(t, board, "delivery-2")

					requireNoDeliveryToWork(t, dataFolder)
					require.Equal(t, 0, rowsIn(t, dataFolder, "jobs"))
					require.Empty(t, requestsOf(gitHub, "/pending_deployments"))
				})
			})
		})

		t.Run("a job that fails", func(t *testing.T) {
			undefinedBackoff := pipeline.Annotation{
				Message: "undefined: backoff (typecheck)",
				Path:    "internal/retry/backoff.go",
				Line:    43,
				URL:     "https://github.com/octo-org/payments/blob/" + addRetryToPayments.SHA + "/internal/retry/backoff.go#L43",
			}
			exitCode := pipeline.Annotation{Message: "Process completed with exit code 1."}
			failedBuild := completedBuild()
			failedBuild.Conclusion = "failure"
			boardWithRun := func(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) (*server.Server, pipeline.Run) {
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				return board, recordedCI(createdAt)
			}
			postFailed := func(t *testing.T, board *server.Server, id string) {
				postJobWith(t, board, id, "workflow_job_completed.json", map[string]any{"conclusion": "failure"})
			}

			t.Run("a delivery that completes a job of a held run with the conclusion failure makes the worker read the error annotations of the job, and the store then holds them", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, undefinedBackoff, exitCode)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)

					postFailed(t, board, "delivery-2")

					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{undefinedBackoff, exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			t.Run("a failed job whose check run holds a notice and 11 error annotations keeps the first 10 error annotations and the count 1", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					listed := []map[string]any{{"path": ".github", "start_line": 1, "annotation_level": "notice", "message": "1 issue was found"}}
					var first10 []pipeline.Annotation
					for n := 1; n <= 11; n++ {
						listed = append(listed, map[string]any{"path": ".github", "start_line": 371, "annotation_level": "failure", "message": fmt.Sprintf("test %d failed", n)})
						if n <= 10 {
							first10 = append(first10, pipeline.Annotation{Message: fmt.Sprintf("test %d failed", n)})
						}
					}
					gitHub := gitHubOfPayments().answer(errorAnnotationsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950), http.StatusOK, mustJSON(listed))
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)

					postFailed(t, board, "delivery-2")

					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: first10, More: 1}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			for _, conclusion := range []string{"success", "skipped", "cancelled"} {
				t.Run("a delivery that completes a job with the conclusion "+conclusion+" reads no error annotation", func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						dataFolder := t.TempDir()
						gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
						board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)

						postJobWith(t, board, "delivery-2", "workflow_job_completed.json", map[string]any{"conclusion": conclusion})

						completed := completedBuild()
						completed.Conclusion = conclusion
						ci.Jobs = []pipeline.Job{completed}
						requireRuns(t, dataFolder, []pipeline.Run{ci})
						requireNoDeliveryToWork(t, dataFolder)
						require.Empty(t, requestsOf(gitHub, "/annotations"))
					})
				})
			}

			t.Run("a delivery that ends a waiting job with the conclusion failure makes the worker read the approvals of the run and the error annotations of the job", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
					gitHub := gitHubOfPayments().
						answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postJobWith(t, board, "delivery-2", "workflow_job_queued.json", map[string]any{"status": "waiting"})
					requireNoDeliveryToWork(t, dataFolder)

					postFailed(t, board, "delivery-3")

					ci.Jobs = []pipeline.Job{failedBuild}
					ci.Approvals = []pipeline.Approval{production}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/pending_deployments"), 2)
				})
			})

			t.Run("a stop of the server ends a read of the error annotations in progress, and the worker works the delivery again after a restart", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					held := &holdingGitHub{gitHub: gitHubOfPayments(), held: "/annotations", arrived: make(chan struct{}), release: make(chan struct{})}
					first := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
					holdCommit(t, dataFolder)
					stopFirst := runUntilStopped(t, first)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, first, "delivery-1", "workflow_run_requested.json", createdAt)
					requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
					postFailed(t, first, "delivery-2")
					within(t, held.arrived)

					stopFirst()

					require.NoError(t, first.Close())
					delivery, found, err := storeIn(t, dataFolder).DeliveryToWork(context.Background())
					require.NoError(t, err)
					require.True(t, found)
					require.Equal(t, "delivery-2", delivery.ID)
					restarted := backfillingBoard(t, dataFolder, gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode).httpClient(), io.Discard, 90)
					run(t, restarted)
					ci := recordedCI(createdAt)
					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			t.Run("a repeat of the delivery of a failed job whose error annotations the store holds reads nothing", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postFailed(t, board, "delivery-2")

					postFailed(t, board, "delivery-3")

					requireNoDeliveryToWork(t, dataFolder)
					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/annotations"), 1)
				})
			})

			t.Run("the worker reads the error annotations from the repository of the job when the store holds more than one repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					apiOfOctoOrg := github.Repository{ID: 718302500, InstallationID: 52817394, Owner: "octo-org", Name: "api"}
					gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					opened := storeIn(t, dataFolder)
					installRepositories(t, opened, apiOfOctoOrg, paymentsOfOctoOrg)
					require.NoError(t, opened.MarkBackfilled(context.Background(), apiOfOctoOrg.ID, nil))
					run(t, board)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
					requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})

					postFailed(t, board, "delivery-2")

					ci := recordedCI(createdAt)
					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
				})
			})

			t.Run("when GitHub refuses the read, the store keeps the job as the delivery gives it, the log names the repository, the run, the job and the cause, the delivery counts as worked, and the repository is not marked to backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().answer(errorAnnotationsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950), http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
					board, ci := boardWithRun(t, dataFolder, gitHub, log)

					postFailed(t, board, "delivery-2")

					requireLogged(t, log, `level=WARN msg="the board cannot read the error annotations of a job from GitHub, and keeps the job as it read it" repository=octo-org/payments run=30433642 job=86200950 error="github.com answered 403: Resource not accessible by integration"`)
					requireNoDeliveryToWork(t, dataFolder)
					ci.Jobs = []pipeline.Job{failedBuild}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})

			t.Run("a read that GitHub refuses is tried again at a later keep of the job, and the store then holds the error annotations", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments().answer(errorAnnotationsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950), http.StatusInternalServerError, `{"message":"Server Error"}`)
					board, ci := boardWithRun(t, dataFolder, gitHub, io.Discard)
					postFailed(t, board, "delivery-2")
					requireNoDeliveryToWork(t, dataFolder)
					gitHub.answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)

					postFailed(t, board, "delivery-3")

					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					require.Len(t, requestsOf(gitHub, "/annotations"), 2)
				})
			})

			t.Run("an error of the store at the keep of the error annotations makes the worker try the delivery again after 1 second, and the error annotations are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board, ci := boardWithRun(t, dataFolder, gitHub, log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, `CREATE TRIGGER refuse_annotations BEFORE INSERT ON job_annotations BEGIN SELECT RAISE(ABORT, 'the store refuses error annotations'); END`)

					postFailed(t, board, "delivery-2")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, "1s", waitsAfterErrors(log)[0])
					execute(t, operator, `DROP TRIGGER refuse_annotations`)
					ci.Jobs = []pipeline.Job{failedBuild}
					ci.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{ci})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})
		})
	})

	t.Run("new run", func(t *testing.T) {
		build := pipeline.Job{ID: 86200950, Name: "build", Status: "in_progress", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC)}
		lint := pipeline.Job{ID: 86200951, Name: "lint", Status: "queued", StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
		ciWorkflow := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n  lint:\n    needs: build\n    runs-on: ubuntu-latest\n    steps:\n      - run: make lint\n"}
		gitHubWithCI := func() *fakeGitHub {
			return gitHubOfPayments().
				answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, build, lint).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, ".github/workflows/ci.yml", ciWorkflow)
		}

		t.Run("a run that the store did not hold gets the jobs of its last attempt and the workflow file of its path at its commit from GitHub, and the store keeps them with the run", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubWithCI(), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{build, lint}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
			})
		})

		t.Run("a run whose jobs the worker reads with a job in the status waiting gets the approvals of the run read in the same keep", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				waitingLint := pipeline.Job{ID: 86200951, Name: "lint", Status: "waiting", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
				production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
				gitHub := gitHubWithCI().
					answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, build, waitingLint).
					answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{build, waitingLint}
				requested.Approvals = []pipeline.Approval{production}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
			})
		})

		t.Run("a later delivery of a run whose waiting job has an approval with no review in the store reads no approvals", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				waitingLint := pipeline.Job{ID: 86200951, Name: "lint", Status: "waiting", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
				production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
				gitHub := gitHubWithCI().
					answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, build, waitingLint).
					answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireNoDeliveryToWork(t, dataFolder)

				postRun(t, board, "delivery-2", "workflow_run_in_progress.json", createdAt)

				inProgress := recordedCI(createdAt)
				inProgress.Status = "in_progress"
				inProgress.Jobs = []pipeline.Job{build, waitingLint}
				inProgress.Approvals = []pipeline.Approval{production}
				requireRuns(t, dataFolder, []pipeline.Run{inProgress})
				require.Len(t, requestsOf(gitHub, "/pending_deployments"), 1)
			})
		})

		t.Run("an error of the store at the read of whether a new run waits for its approvals to be read makes the worker try the delivery again after 1 second, and the try after the store works again reads the approvals", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				waitingLint := pipeline.Job{ID: 86200951, Name: "lint", Status: "waiting", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
				production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
				gitHub := gitHubWithCI().
					answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, build, waitingLint).
					answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `ALTER TABLE approvals RENAME TO approvals_aside`)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[0])
				execute(t, operator, `ALTER TABLE approvals_aside RENAME TO approvals`)
				requireNoDeliveryToWork(t, dataFolder)
				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{build, waitingLint}
				requested.Approvals = []pipeline.Approval{production}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
			})
		})

		t.Run("failed jobs", func(t *testing.T) {
			failed := func(id int64, name string) pipeline.Job {
				return pipeline.Job{
					ID: id, Name: name, Status: "completed", Conclusion: "failure",
					CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC), EndedAt: time.Date(2026, 11, 26, 10, 4, 2, 0, time.UTC),
				}
			}
			failedLint := failed(86200951, "lint")
			failedBuild := failed(86200950, "build")
			vet := pipeline.Job{ID: 86200952, Name: "vet", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC), EndedAt: time.Date(2026, 11, 26, 10, 3, 0, 0, time.UTC)}
			missingReturn := pipeline.Annotation{Message: "missing return (typecheck)", Path: "internal/retry/backoff.go", Line: 12, URL: "https://github.com/octo-org/payments/blob/" + addRetryToPayments.SHA + "/internal/retry/backoff.go#L12"}
			exitCode := pipeline.Annotation{Message: "Process completed with exit code 1."}
			waitingDeploy := pipeline.Job{ID: 86200953, Name: "deploy", Status: "waiting", CreatedAt: time.Date(2026, 11, 26, 10, 4, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 4, 3, 0, time.UTC)}
			production := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}
			const lintAnnotations = "GET https://api.github.com/repos/octo-org/payments/check-runs/86200951/annotations?per_page=100"
			const buildAnnotations = "GET https://api.github.com/repos/octo-org/payments/check-runs/86200950/annotations?per_page=100"

			t.Run("a run whose jobs the worker reads with failed jobs gets the error annotations of each failed job read in the same keep, in the order of the jobs", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedLint, vet, failedBuild).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200951, missingReturn).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					requested := recordedCI(createdAt)
					requested.Jobs = []pipeline.Job{failedLint, vet, failedBuild}
					requested.JobAnnotations = []pipeline.JobAnnotations{
						{JobID: 86200951, Annotations: []pipeline.Annotation{missingReturn}},
						{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}},
					}
					requireRuns(t, dataFolder, []pipeline.Run{requested})
					require.Equal(t, []string{lintAnnotations, buildAnnotations}, requestsOf(gitHub, "/annotations"))
				})
			})

			t.Run("a run whose jobs the worker reads with a waiting job and a failed job gets the approvals of the run and the error annotations of the failed job read in the same keep", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedBuild, waitingDeploy).
						answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					requested := recordedCI(createdAt)
					requested.Jobs = []pipeline.Job{failedBuild, waitingDeploy}
					requested.Approvals = []pipeline.Approval{production}
					requested.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{requested})
				})
			})

			t.Run("an error of the store at the keep of the approvals of a new run makes the worker try the delivery again after 1 second, and the try after the store works again keeps the approvals and the error annotations", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedBuild, waitingDeploy).
						answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, production).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := boardWithCommit(t, dataFolder, gitHub, log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, `CREATE TRIGGER refuse_approvals BEFORE INSERT ON approvals BEGIN SELECT RAISE(ABORT, 'the store refuses approvals'); END`)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					run(t, board)

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, "1s", waitsAfterErrors(log)[0])
					execute(t, operator, `DROP TRIGGER refuse_approvals`)
					requireNoDeliveryToWork(t, dataFolder)
					requested := recordedCI(createdAt)
					requested.Jobs = []pipeline.Job{failedBuild, waitingDeploy}
					requested.Approvals = []pipeline.Approval{production}
					requested.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{requested})
				})
			})

			t.Run("a later delivery of a run whose failed job holds its error annotations reads them no more", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedBuild).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
					requireNoDeliveryToWork(t, dataFolder)

					postRun(t, board, "delivery-2", "workflow_run_in_progress.json", createdAt)

					requireNoDeliveryToWork(t, dataFolder)
					inProgress := recordedCI(createdAt)
					inProgress.Status = "in_progress"
					inProgress.Jobs = []pipeline.Job{failedBuild}
					inProgress.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{inProgress})
					require.Equal(t, []string{buildAnnotations}, requestsOf(gitHub, "/annotations"))
				})
			})

			t.Run("a run with 21 failed jobs gets the error annotations of the first 20 read", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					var shards []pipeline.Job
					var first20 []string
					for n := range 21 {
						shard := failed(86201000+int64(n), fmt.Sprintf("test shard %d", n+1))
						shards = append(shards, shard)
						if n < 20 {
							first20 = append(first20, fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/check-runs/%d/annotations?per_page=100", shard.ID))
						}
					}
					gitHub := gitHubWithCI().answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, shards...)
					for _, shard := range shards {
						gitHub.answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, shard.ID, exitCode)
					}
					board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					requireNoDeliveryToWork(t, dataFolder)
					require.Equal(t, first20, requestsOf(gitHub, "/annotations"))
					require.Len(t, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA)[0].JobAnnotations, 20)
				})
			})

			t.Run("the first read that GitHub refuses ends the reads of the keep, the log names the job, and a later keep of the run reads again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedLint, failedBuild).
						answer(errorAnnotationsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 86200951), http.StatusInternalServerError, `{"message":"Server Error"}`).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := runningBoardWithCommit(t, dataFolder, gitHub, log)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
					requireLogged(t, log, `level=WARN msg="the board cannot read the error annotations of a job from GitHub, and keeps the job as it read it" repository=octo-org/payments run=30433642 job=86200951 error="github.com answered 500: Server Error"`)
					requireNoDeliveryToWork(t, dataFolder)
					refused := requestsOf(gitHub, "/annotations")
					gitHub.answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200951, missingReturn)

					postRun(t, board, "delivery-2", "workflow_run_in_progress.json", createdAt)

					inProgress := recordedCI(createdAt)
					inProgress.Status = "in_progress"
					inProgress.Jobs = []pipeline.Job{failedLint, failedBuild}
					inProgress.JobAnnotations = []pipeline.JobAnnotations{
						{JobID: 86200951, Annotations: []pipeline.Annotation{missingReturn}},
						{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}},
					}
					requireRuns(t, dataFolder, []pipeline.Run{inProgress})
					require.Equal(t, [][]string{{lintAnnotations}, {lintAnnotations, lintAnnotations, buildAnnotations}}, [][]string{refused, requestsOf(gitHub, "/annotations")})
				})
			})

			t.Run("an error of the store at the read of the failed jobs to read makes the worker try the delivery again after 1 second, and the try after the store works again reads the error annotations", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithCI().
						answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, failedBuild).
						answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, exitCode)
					board := boardWithCommit(t, dataFolder, gitHub, log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, `ALTER TABLE job_annotations RENAME TO job_annotations_aside`)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					run(t, board)

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, "1s", waitsAfterErrors(log)[0])
					execute(t, operator, `ALTER TABLE job_annotations_aside RENAME TO job_annotations`)
					requireNoDeliveryToWork(t, dataFolder)
					requested := recordedCI(createdAt)
					requested.Jobs = []pipeline.Job{failedBuild}
					requested.JobAnnotations = []pipeline.JobAnnotations{{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}}
					requireRuns(t, dataFolder, []pipeline.Run{requested})
				})
			})
		})

		t.Run("a later delivery of a run that the store holds reads nothing from GitHub, also when another run of the commit comes first", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithCI()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				pullRequestCI := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, pullRequestCI, nil))
				run(t, board)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireNoDeliveryToWork(t, dataFolder)
				requests := len(gitHub.requests())

				postRun(t, board, "delivery-2", "workflow_run_in_progress.json", createdAt)

				inProgress := recordedCI(createdAt)
				inProgress.Status = "in_progress"
				inProgress.Jobs = []pipeline.Job{build, lint}
				requireRuns(t, dataFolder, []pipeline.Run{pullRequestCI, inProgress})
				require.Len(t, gitHub.requests(), requests)
			})
		})

		t.Run("a run whose path another run of the commit has shares the file of that run, and reads no workflow file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithCI()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				pullRequestCI := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, pullRequestCI, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}))
				run(t, board)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{build, lint}
				requireRuns(t, dataFolder, []pipeline.Run{pullRequestCI, requested})
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
				require.Empty(t, requestsOf(gitHub, "/contents/"))
			})
		})

		t.Run("the deliveries of a repository ask GitHub for one installation token, not one for each delivery", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithCI().answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433700)
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				postRunWith(t, board, "delivery-2", "workflow_run_requested.json", map[string]any{"id": 30433700, "name": "Lint", "path": ".github/workflows/lint.yml", "created_at": createdAt.Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				require.Len(t, requestsOf(gitHub, "/jobs?"), 2)
				require.Len(t, requestsOf(gitHub, "/access_tokens"), 1)
			})
		})

		t.Run("each read of GitHub ends after 10 seconds with no answer, counted from that read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithCI()
				held := &holdingGitHub{gitHub: gitHub, held: "/jobs?", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))
				within(t, held.arrived)
				time.Sleep(2 * time.Second)

				close(held.release)

				requireNoDeliveryToWork(t, dataFolder)
				require.Len(t, gitHub.timesLeftOfRequests(), 3)
				heldRequests := 0
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					if timeLeft < 9*time.Second {
						heldRequests++
						continue
					}
					require.LessOrEqual(t, timeLeft, 10*time.Second)
				}
				require.Equal(t, 1, heldRequests)
			})
		})

		t.Run("the worker reads the jobs of a new run from the repository of the run, with one client for each repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				addLedger := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", CommittedAt: time.Date(2026, 11, 26, 9, 50, 0, 0, time.UTC)}
				reconcile := pipeline.Job{ID: 86200990, Name: "reconcile", Status: "queued", StartedAt: time.Date(2026, 11, 26, 10, 3, 1, 0, time.UTC)}
				gitHub := gitHubWithCI().answerJobs(ledgerOfOctoOrg, tokenOfOctoOrg, 30433700, reconcile)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, ledgerOfOctoOrg, paymentsOfOctoOrg)
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, nil, nil))
				require.NoError(t, opened.KeepCommit(context.Background(), ledgerOfOctoOrg.ID, addLedger, nil, nil))
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, []string{addRetryToPayments.SHA}))
				require.NoError(t, opened.MarkBackfilled(context.Background(), ledgerOfOctoOrg.ID, []string{addLedger.SHA}))
				run(t, board)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				postRunOf(t, board, "delivery-2", ledgerOfOctoOrg, map[string]any{"id": 30433700, "name": "Reconcile", "path": ".github/workflows/reconcile.yml", "head_sha": addLedger.SHA, "html_url": "https://github.com/octo-org/ledger/actions/runs/30433700", "created_at": createdAt.Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				paymentsCI := recordedCI(createdAt)
				paymentsCI.Jobs = []pipeline.Job{build, lint}
				require.Equal(t, []pipeline.Run{paymentsCI}, runsIn(t, opened, paymentsOfOctoOrg, addRetryToPayments.SHA))
				ledgerReconcile := recordedCI(createdAt)
				ledgerReconcile.ID = 30433700
				ledgerReconcile.WorkflowName = "Reconcile"
				ledgerReconcile.WorkflowPath = ".github/workflows/reconcile.yml"
				ledgerReconcile.URL = "https://github.com/octo-org/ledger/actions/runs/30433700"
				ledgerReconcile.Jobs = []pipeline.Job{reconcile}
				require.Equal(t, []pipeline.Run{ledgerReconcile}, runsIn(t, opened, ledgerOfOctoOrg, addLedger.SHA))
			})
		})

		t.Run("a run of a higher attempt than the run that the store holds gets the jobs of that attempt from GitHub, and the jobs of the earlier attempt leave the store", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				rebuild := pipeline.Job{ID: 86201200, Name: "build", Status: "queued", StartedAt: time.Date(2026, 11, 26, 10, 20, 3, 0, time.UTC)}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments().answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, rebuild), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				firstAttempt := completedCI(createdAt)
				firstAttempt.Jobs = []pipeline.Job{completedBuild()}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, firstAttempt, nil))
				run(t, board)

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"run_attempt": 2, "created_at": createdAt.Format(time.RFC3339)})

				secondAttempt := recordedCI(createdAt)
				secondAttempt.Attempt = 2
				secondAttempt.Jobs = []pipeline.Job{rebuild}
				requireRuns(t, dataFolder, []pipeline.Run{secondAttempt})
			})
		})

		t.Run("a run of a lower attempt than the run that the store holds reads nothing from GitHub and changes nothing", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				secondAttempt := recordedCI(createdAt)
				secondAttempt.Attempt = 2
				secondAttempt.Status = "in_progress"
				secondAttempt.Jobs = []pipeline.Job{{ID: 86201200, Name: "build", Status: "in_progress", StartedAt: time.Date(2026, 11, 26, 10, 20, 8, 0, time.UTC)}}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, secondAttempt, nil))
				run(t, board)

				postRun(t, board, "delivery-1", "workflow_run_completed.json", createdAt)

				requireNoDeliveryToWork(t, dataFolder)
				requireRuns(t, dataFolder, []pipeline.Run{secondAttempt})
				require.Empty(t, requestsOf(gitHub, "/jobs?"))
			})
		})

		t.Run("a workflow_job delivery of a new attempt that the worker works before the workflow_run delivery of that attempt shows after it, as the worker reads the jobs of that attempt", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				rebuild := pipeline.Job{ID: 86201200, Name: "build", Status: "completed", Conclusion: "success", StartedAt: time.Date(2026, 11, 26, 10, 20, 8, 0, time.UTC), EndedAt: time.Date(2026, 11, 26, 10, 26, 30, 0, time.UTC)}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments().answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, rebuild), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				firstAttempt := completedCI(createdAt)
				firstAttempt.Jobs = []pipeline.Job{completedBuild()}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, firstAttempt, nil))
				run(t, board)

				postJobWith(t, board, "delivery-1", "workflow_job_completed.json", map[string]any{"id": 86201200, "run_attempt": 2, "started_at": "2026-11-26T10:20:08Z", "completed_at": "2026-11-26T10:26:30Z"})
				postRunWith(t, board, "delivery-2", "workflow_run_in_progress.json", map[string]any{"run_attempt": 2, "created_at": createdAt.Format(time.RFC3339)})

				requireNoDeliveryToWork(t, dataFolder)
				secondAttempt := recordedCI(createdAt)
				secondAttempt.Status = "in_progress"
				secondAttempt.Attempt = 2
				secondAttempt.Jobs = []pipeline.Job{rebuild}
				requireRuns(t, dataFolder, []pipeline.Run{secondAttempt})
			})
		})

		t.Run("a workflow_job delivery of a new attempt that comes after the workflow_run delivery of that attempt adds the job to that attempt", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				rebuild := pipeline.Job{ID: 86201200, Name: "build", Status: "queued", StartedAt: time.Date(2026, 11, 26, 10, 20, 3, 0, time.UTC)}
				relint := pipeline.Job{ID: 86201201, Name: "lint", Status: "queued", CreatedAt: time.Date(2026, 11, 26, 10, 20, 1, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 20, 4, 0, time.UTC)}
				board := boardWithCommit(t, dataFolder, gitHubOfPayments().answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642, rebuild), io.Discard)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				firstAttempt := completedCI(createdAt)
				firstAttempt.Jobs = []pipeline.Job{completedBuild()}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, firstAttempt, nil))
				run(t, board)
				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"run_attempt": 2, "created_at": createdAt.Format(time.RFC3339)})

				postJobWith(t, board, "delivery-2", "workflow_job_queued.json", map[string]any{"id": 86201201, "name": "lint", "run_attempt": 2, "created_at": "2026-11-26T10:20:01Z", "started_at": "2026-11-26T10:20:04Z"})

				requireNoDeliveryToWork(t, dataFolder)
				secondAttempt := recordedCI(createdAt)
				secondAttempt.Attempt = 2
				secondAttempt.Jobs = []pipeline.Job{rebuild, relint}
				requireRuns(t, dataFolder, []pipeline.Run{secondAttempt})
			})
		})

		t.Run("a board whose GitHub App is not set up keeps a new run as the delivery gives it, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHubOfPayments().httpClient()})
				require.NoError(t, err)
				holdCommit(t, dataFolder)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				delivery := github.Delivery{ID: "delivery-1", Event: "workflow_run", Payload: []byte(runPayload(t, "workflow_run_requested.json", map[string]any{"created_at": createdAt.Format(time.RFC3339)}))}
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="the setup of the GitHub App has not ended"`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a mark to backfill during a backfill of the repository makes the backfill read the repository again after it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetryToPayments).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				held := &holdingGitHub{gitHub: gitHub, held: "state=open", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/actions/runs?head_sha=")) == 2 }, 5*time.Second, 10*time.Millisecond)
			})
		})

		t.Run("a stop of the server ends a read of GitHub in progress, and the worker works the delivery again after a restart", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := gitHubWithCI()
				held.arrived = make(chan struct{})
				held.release = make(chan struct{})
				first := boardWithCommit(t, dataFolder, held, io.Discard)
				stopFirst := runUntilStopped(t, first)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				postRun(t, first, "delivery-1", "workflow_run_requested.json", createdAt)
				within(t, held.arrived)

				stopFirst()

				require.NoError(t, first.Close())
				delivery, found, err := storeIn(t, dataFolder).DeliveryToWork(context.Background())
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, "delivery-1", delivery.ID)
				restarted := backfillingBoard(t, dataFolder, gitHubWithCI().httpClient(), io.Discard, 90)
				run(t, restarted)
				requested := recordedCI(createdAt)
				requested.Jobs = []pipeline.Job{build, lint}
				requireRuns(t, dataFolder, []pipeline.Run{requested})
			})
		})

		t.Run("when GitHub refuses a read, the worker keeps the run as the delivery gives it, logs the repository, the delivery ID and the cause, counts the delivery as worked, and the backfill reads the repository again at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `level=WARN msg="the worker cannot read the jobs or the workflow file of a run from GitHub, keeps the run as the delivery gives it, and marks the repository to backfill" repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
			})
		})

		t.Run("after a mark to backfill, the backfill reads the repository and marks it backfilled again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetryToPayments).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				assert.Eventually(t, func() bool { return len(repositoriesToBackfillIn(t, dataFolder)) == 0 }, 5*time.Second, 10*time.Millisecond)
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a new run that the worker keeps as the delivery gives it shares the workflow file that the store holds for its path", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				pullRequestCI := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-3 * time.Hour).UTC().Truncate(time.Second)}
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, pullRequestCI, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}))
				run(t, board)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))

				requireNoDeliveryToWork(t, dataFolder)
				_, err := storeIn(t, dataFolder).DeleteRunsCreatedBefore(context.Background(), time.Now().Add(-2*time.Hour))
				require.NoError(t, err)
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
			})
		})

		t.Run("when the private key of the App does not parse, the worker keeps the run as the delivery gives it, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				holdCommit(t, dataFolder)
				run(t, board)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="the private key of the App 1042117 does not parse`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		storeErrors := []struct {
			name    string
			refuse  string
			restore string
		}{
			{name: "the read of the commit", refuse: `UPDATE commits SET parents = 'not JSON'`, restore: `UPDATE commits SET parents = '[]'`},
			{name: "the read of the runs of the commit", refuse: `ALTER TABLE jobs RENAME TO jobs_aside`, restore: `ALTER TABLE jobs_aside RENAME TO jobs`},
			{name: "the read of the workflow files of the commit", refuse: `ALTER TABLE workflow_files RENAME TO workflow_files_aside`, restore: `ALTER TABLE workflow_files_aside RENAME TO workflow_files`},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" makes the worker try the delivery again before it reads GitHub, and the run is kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments()
					board := boardWithCommit(t, dataFolder, gitHub, log)
					pullRequestCI := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)}
					require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, pullRequestCI, nil))
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)
					createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

					postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Empty(t, requestsOf(gitHub, "/jobs?"))
					execute(t, operator, storeError.restore)
					requireRuns(t, dataFolder, []pipeline.Run{pullRequestCI, recordedCI(createdAt)})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})
		}

		t.Run("an error of the store at the mark to backfill after a refusal of GitHub makes the worker try the delivery again, and the run is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_backfills BEFORE DELETE ON backfills BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
				execute(t, operator, `DROP TRIGGER refuse_backfills`)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("when the workflow file cannot be read, the worker keeps the run as the delivery gives it, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithCI().answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=%s Bearer %s", addRetryToPayments.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
			})
		})
	})

	t.Run("push", func(t *testing.T) {
		pushedAt := fakeClockStart
		readScheme := pipeline.Commit{SHA: "6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8c7d", Subject: "Read the card scheme from the token", Author: "Mona Lisa", CommittedAt: pushedAt.Add(-2 * time.Minute), Parents: []string{addRetryToPayments.SHA}}
		retryDeclined := pipeline.Commit{SHA: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", Subject: "Retry a declined card once", Author: "Grace Hopper", CommittedAt: pushedAt.Add(-time.Minute), Parents: []string{readScheme.SHA}}
		queuedBuild := pipeline.Job{ID: 86200950, Name: "build", Status: "queued", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
		ciWorkflow := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		queuedCI := func(createdAt time.Time) pipeline.Run {
			queued := recordedCI(createdAt)
			queued.Jobs = []pipeline.Job{queuedBuild}
			return queued
		}
		gitHubOfThePush := func(runsOfTheNewest ...pipeline.Run) *fakeGitHub {
			return gitHubOfPayments().
				answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, retryDeclined.SHA, readScheme, retryDeclined).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA, runsOfTheNewest...).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA, ".github/workflows/ci.yml", ciWorkflow)
		}

		t.Run("a push to the default branch of a repository that the store holds keeps each commit of the push, with its parents, as a commit of the default branch within a few seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfThePush(), io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("a reload of the page of the repository lists the push at the top, selected, with +1 in push for its older commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := boardWithCommit(t, dataFolder, gitHubOfThePush(queuedCI(createdAt)), io.Discard)
				pushedBefore := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: createdAt.Add(-time.Hour)}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{pushedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3")).Body.String()
				requireInOrder(t, rowsOf(page), "Retry a declined card once", "+1 in push", "Add a retry to the payment client")
				require.Equal(t, []string{"9d8c7b6"}, markedRows(page))
			})
		})

		t.Run("when the store did not hold the newest commit of the push, the worker reads its runs, with their jobs and workflow files, and the store keeps them with it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				deploy := pipeline.Run{ID: 30433660, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Actor: "mona", Status: "queued", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433660", CreatedAt: createdAt.Add(time.Minute), StartedAt: createdAt.Add(time.Minute)}
				deployWorkflow := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  production:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make deploy\n"}
				gitHub := gitHubOfThePush(queuedCI(createdAt), deploy).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA, ".github/workflows/deploy.yml", deployWorkflow)
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Run{queuedCI(createdAt), deploy}, runsIn(t, opened, paymentsOfOctoOrg, retryDeclined.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow, ".github/workflows/deploy.yml": deployWorkflow}, workflowFilesIn(t, opened, paymentsOfOctoOrg, retryDeclined.SHA))
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, readScheme.SHA))
			})
		})

		t.Run("a newest commit that the store held as the head commit of a pull request becomes a commit of the default branch and keeps its runs, with no read of runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfThePush()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				reviewed := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)}
				pullRequest := pipeline.PullRequest{Number: 61, Title: "Retry a declined card once", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: retryDeclined.SHA}
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pullRequest, retryDeclined, []pipeline.Run{reviewed}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
				require.Equal(t, []pipeline.Run{reviewed}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, retryDeclined.SHA))
				require.Empty(t, requestsOf(gitHub, "/actions/runs?"))
				require.Empty(t, requestsOf(gitHub, "/contents/"))
			})
		})

		t.Run("later workflow_run and workflow_job deliveries of the newest commit change its run and its job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := runningBoardWithCommit(t, dataFolder, gitHubOfThePush(queuedCI(createdAt)), io.Discard)
				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				postRunWith(t, board, "delivery-2", "workflow_run_completed.json", map[string]any{"head_sha": retryDeclined.SHA, "created_at": createdAt.Format(time.RFC3339)})
				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_completed.json")

				requireNoDeliveryToWork(t, dataFolder)
				completed := completedCI(createdAt)
				completed.Jobs = []pipeline.Job{completedBuild()}
				require.Equal(t, []pipeline.Run{completed}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, retryDeclined.SHA))
			})
		})

		t.Run("commits of a push with the same time come newest first, as the push put them on the branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				sameTimeAsNewest := readScheme
				sameTimeAsNewest.CommittedAt = retryDeclined.CommittedAt
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, retryDeclined.SHA, sameTimeAsNewest, retryDeclined).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA)
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, sameTimeAsNewest, addRetryToPayments})
			})
		})

		t.Run("a run of the newest commit that GitHub created before the days to keep runs is not kept, and the worker reads no jobs of it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfThePush(queuedCI(time.Now().Add(-91 * 24 * time.Hour).UTC().Truncate(time.Second)))
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
				requireNoDeliveryToWork(t, dataFolder)
				require.Empty(t, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, retryDeclined.SHA))
				require.Empty(t, requestsOf(gitHub, "/jobs?"))
			})
		})

		t.Run("a push that creates the default branch keeps the commit after it alone, with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				startPayments := pipeline.Commit{SHA: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d", Subject: "Start the payment service"}
				gitHub := gitHubOfPayments().
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, startPayments).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, startPayments.SHA, queuedCI(createdAt))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, nil))
				run(t, board)
				var payload map[string]any
				require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, "push_that_creates_a_branch.json")), &payload))
				payload["ref"] = "refs/heads/main"
				body := mustJSON(payload)

				requireAccepted(t, postDelivery(board, "delivery-1", "push", body, signedWith(webhookSecretOfTheApp, body)))

				requireCommits(t, dataFolder, []pipeline.Commit{startPayments})
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Run{queuedCI(createdAt)}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, startPayments.SHA))
			})
		})

		t.Run("a push whose two commits have no common ancestor, which GitHub cannot compare, keeps the commit after it alone, with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				gitHub := gitHubOfPayments().
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, retryDeclined.SHA, tokenOfOctoOrg), http.StatusNotFound, `{"message":"No common ancestor between 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b and 9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c.","status":"404"}`).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA, queuedCI(createdAt))
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{addRetryToPayments, {SHA: retryDeclined.SHA, Subject: retryDeclined.Subject}})
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Run{queuedCI(createdAt)}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, retryDeclined.SHA))
			})
		})

		t.Run("a push whose compare lists no commit, as for a force push back to an older commit, keeps no commit and reads no runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, retryDeclined.SHA).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA, queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second)))
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Empty(t, requestsOf(gitHub, "/actions/runs?"))
			})
		})

		unchanged := []struct {
			name    string
			payload func(t *testing.T) string
		}{
			{name: "a push to another branch that the board did not backfill", payload: func(t *testing.T) string { return recordedPayload(t, "push_to_another_branch.json") }},
			{name: "a push that creates another branch that the board did not backfill", payload: func(t *testing.T) string { return recordedPayload(t, "push_that_creates_a_branch.json") }},
			{name: "a push that deletes a branch", payload: func(t *testing.T) string { return recordedPayload(t, "push_that_deletes_a_branch.json") }},
			{name: "a push of a tag with the name of the default branch", payload: func(t *testing.T) string { return recordedPayload(t, "push_of_a_tag.json") }},
			{name: "a push to the default branch of a repository that the store does not hold", payload: func(t *testing.T) string {
				var payload map[string]any
				require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, "push_to_the_default_branch.json")), &payload))
				maps.Copy(payload["repository"].(map[string]any), map[string]any{"id": ledgerOfOctoOrg.ID, "name": "ledger", "full_name": "octo-org/ledger"})
				return mustJSON(payload)
			}},
		}
		for _, push := range unchanged {
			t.Run(push.name+" changes nothing, reads nothing from GitHub, and counts as worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfThePush()
					board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
					body := push.payload(t)

					requireAccepted(t, postDelivery(board, "delivery-1", "push", body, signedWith(webhookSecretOfTheApp, body)))

					requireNoDeliveryToWork(t, dataFolder)
					require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
					require.Empty(t, gitHub.requests())
				})
			})
		}

		t.Run("each read of GitHub for a push ends after 10 seconds with no answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfThePush(queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second)))
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Len(t, gitHub.timesLeftOfRequests(), 5)
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					require.Greater(t, timeLeft, 9*time.Second)
					require.LessOrEqual(t, timeLeft, 10*time.Second)
				}
			})
		})

		refusedReads := []struct {
			name    string
			request string
		}{
			{name: "the compare of the push", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, retryDeclined.SHA, tokenOfOctoOrg)},
			{name: "the runs of the newest commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=%s&per_page=100 Bearer %s", retryDeclined.SHA, tokenOfOctoOrg)},
			{name: "the jobs of a run of the newest commit", request: jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)},
			{name: "the workflow file of a run of the newest commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=%s Bearer %s", retryDeclined.SHA, tokenOfOctoOrg)},
		}
		for _, refused := range refusedReads {
			t.Run("when GitHub refuses "+refused.name+", the push keeps no commit, the log names the repository, the delivery ID and the cause, the delivery counts as worked, and the repository is marked to backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfThePush(queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second))).
						answer(refused.request, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := runningBoardWithCommit(t, dataFolder, gitHub, log)

					postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

					requireNoDeliveryToWork(t, dataFolder)
					requireLogged(t, log, `level=WARN msg="the worker cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill" repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
					requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
					require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("a board whose GitHub App is not set up keeps no commit of a push, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHubOfThePush().httpClient()})
				require.NoError(t, err)
				holdCommit(t, dataFolder)
				delivery := github.Delivery{ID: "delivery-1", Event: "push", Payload: []byte(recordedPayload(t, "push_to_the_default_branch.json"))}
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))

				run(t, board)

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="the setup of the GitHub App has not ended"`)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		storeErrors := []struct {
			name    string
			prepare func(t *testing.T, opened *store.Store)
			refuse  string
			restore string
		}{
			{
				name:    "the read of the repositories",
				prepare: func(t *testing.T, opened *store.Store) {},
				refuse:  `ALTER TABLE repositories RENAME TO repositories_aside`,
				restore: `ALTER TABLE repositories_aside RENAME TO repositories`,
			},
			{
				name: "the read of the newest commit",
				prepare: func(t *testing.T, opened *store.Store) {
					pullRequest := pipeline.PullRequest{Number: 61, Title: "Retry a declined card once", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: retryDeclined.SHA}
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pullRequest, retryDeclined, nil, nil))
				},
				refuse:  `UPDATE commits SET parents = 'not JSON' WHERE sha = '` + retryDeclined.SHA + `'`,
				restore: `UPDATE commits SET parents = '[]' WHERE sha = '` + retryDeclined.SHA + `'`,
			},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" makes the worker try the push again before it reads GitHub, and the commits are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfThePush()
					board := boardWithCommit(t, dataFolder, gitHub, log)
					storeError.prepare(t, storeIn(t, dataFolder))
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)

					postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Empty(t, requestsOf(gitHub, "/compare/"))
					execute(t, operator, storeError.restore)
					requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})
		}

		t.Run("an error of the store at the keep of a commit makes the worker try the push again, and the commits are kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfThePush(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_commits BEFORE INSERT ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				execute(t, operator, `DROP TRIGGER refuse_commits`)
				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("an error of the store at the mark to backfill after a refusal of GitHub makes the worker try the push again, and the repository is marked to backfill when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfThePush().answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, retryDeclined.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_backfills BEFORE DELETE ON backfills BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_backfills`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		releaseFix := "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"
		releaseCandidate := "8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c"
		liveOn := func(id int64, environment, sha, ref string, behind pipeline.CommitsBehind) pipeline.Deployment {
			createdAt := pushedAt.Add(-time.Duration(2000-id) * time.Minute)
			return pipeline.Deployment{ID: id, Environment: environment, SHA: sha, Ref: ref, CreatedAt: createdAt, Status: "success", StatusID: 52004000 + id, StatusAt: createdAt.Add(2 * time.Minute), Behind: &behind}
		}
		holdDeployments := func(t *testing.T, dataFolder string, deployments ...pipeline.Deployment) {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, deployments))
			for _, deployment := range deployments {
				if deployment.Behind != nil {
					require.NoError(t, opened.KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, deployment.ID, *deployment.Behind))
				}
			}
		}
		withBehind := func(deployment pipeline.Deployment, behind pipeline.CommitsBehind) pipeline.Deployment {
			deployment.Behind = &behind
			return deployment
		}
		compareOf := func(sha, branch string) string {
			return strings.TrimSuffix(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, sha, branch), " Bearer "+tokenOfOctoOrg)
		}

		t.Run("after a push to the branch of a live deployment, the commits behind of each live deployment of that branch and their newest commits come from a new read of GitHub, the store keeps them, and the open pages of the repository get an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pushedFix := pipeline.Commit{SHA: "f1e2d3c4b5a6f7e8d9c0b1a2f3e4d5c6b7a8f9e0", Subject: "Retry a declined card once more", Author: "Ada Lovelace"}
				logFix := pipeline.Commit{SHA: "e1d2c3b4a5f6e7d8c9b0a1f2e3d4c5b6a7f8e9d0", Subject: "Log the retry of a declined card", Author: "Grace Hopper"}
				fixRelease := pipeline.Commit{SHA: releaseFix, Subject: "Fix the release of the payment retry", Author: "Mona Lisa"}
				gitHub := gitHubOfPayments().
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, "release/1.2", "ahead", 2, pushedFix, logFix).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCandidate, "release/1.2", "ahead", 3, pushedFix, logFix, fixRelease)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				production := liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 0, OnBranch: true})
				staging := liveOn(1806, "staging", releaseCandidate, "release/1.2", pipeline.CommitsBehind{Count: 1, OnBranch: true})
				development := liveOn(1805, "development", addRetryToPayments.SHA, "main", pipeline.CommitsBehind{Count: 4, OnBranch: true})
				holdDeployments(t, dataFolder, production, staging, development)
				run(t, board)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")

				requireUpdateWithin(t, stream, postedAt, time.Second)
				requireNoDeliveryToWork(t, dataFolder)
				development.Subject = addRetryToPayments.Subject
				require.Equal(t, []pipeline.Deployment{
					withBehind(production, pipeline.CommitsBehind{Count: 2, OnBranch: true}),
					withBehind(staging, pipeline.CommitsBehind{Count: 3, OnBranch: true}),
					development,
				}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, map[int64][]pipeline.Commit{
					production.ID: {pushedFix, logFix},
					staging.ID:    {pushedFix, logFix, fixRelease},
				}, map[int64][]pipeline.Commit{
					production.ID: newestCommitsBehindIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, production.ID),
					staging.ID:    newestCommitsBehindIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, staging.ID),
				})
				require.ElementsMatch(t, []string{compareOf(releaseFix, "release/1.2"), compareOf(releaseCandidate, "release/1.2")}, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("a push to the default branch keeps the commits of the push, as before, and also reads again the commits behind of the live deployments of the default branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfThePush().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "main", "ahead", 2)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				live := liveOn(1807, "production", addRetryToPayments.SHA, "main", pipeline.CommitsBehind{Count: 0, OnBranch: true})
				holdDeployments(t, dataFolder, live)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments})
				requireNoDeliveryToWork(t, dataFolder)
				live.Subject = addRetryToPayments.Subject
				require.Equal(t, []pipeline.Deployment{withBehind(live, pipeline.CommitsBehind{Count: 2, OnBranch: true})}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		noRead := []struct {
			name string
			live pipeline.Deployment
			post func(t *testing.T, board *server.Server)
		}{
			{
				name: "a push to a branch with no live deployment",
				live: liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 0, OnBranch: true}),
				post: func(t *testing.T, board *server.Server) {
					postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")
				},
			},
			{
				name: "a push of a repository that the store does not hold",
				live: liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 0, OnBranch: true}),
				post: func(t *testing.T, board *server.Server) {
					postPushWith(t, board, "delivery-1", "push_to_another_branch.json", map[string]any{
						"ref":        "refs/heads/release/1.2",
						"repository": map[string]any{"id": ledgerOfOctoOrg.ID, "name": "ledger", "full_name": "octo-org/ledger", "default_branch": "main"},
					})
				},
			},
			{
				name: "a push to the branch of a deployment that is not live yet",
				live: pipeline.Deployment{ID: 1807, Environment: "production", SHA: releaseFix, Ref: "release/1.2", CreatedAt: pushedAt.Add(-time.Hour), Status: "in_progress", StatusID: 52005807, StatusAt: pushedAt.Add(-time.Hour)},
				post: func(t *testing.T, board *server.Server) {
					postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")
				},
			},
			{
				name: "a push to the branch of a live deployment whose commits behind the board did not read yet",
				live: pipeline.Deployment{ID: 1807, Environment: "production", SHA: releaseFix, Ref: "release/1.2", CreatedAt: pushedAt.Add(-time.Hour), Status: "success", StatusID: 52005807, StatusAt: pushedAt.Add(-time.Hour)},
				post: func(t *testing.T, board *server.Server) {
					postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")
				},
			},
		}
		for _, push := range noRead {
			t.Run(push.name+" reads no commits behind from GitHub, and counts as worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPayments()
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					holdDeployments(t, dataFolder, push.live)
					run(t, board)

					push.post(t, board)

					requireNoDeliveryToWork(t, dataFolder)
					require.Empty(t, requestsOf(gitHub, "/repos/"))
					require.Equal(t, []pipeline.Deployment{push.live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				})
			})
		}

		t.Run("after a push that deletes the branch of a live deployment, its row on the environments page shows that the commit is not on the branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				holdDeployments(t, dataFolder, liveOn(1807, "production", releaseFix, "retry-declined-cards", pipeline.CommitsBehind{Count: 0, OnBranch: true}))
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				before := getAs(board, "/repositories/octo-org/payments/environments", viewer)
				require.Contains(t, textOf(partOf(t, before.Body.String(), "environments")), "retry-declined-cards Up to date")

				postRecorded(t, board, "delivery-1", "push", "push_that_deletes_a_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				page := getAs(board, "/repositories/octo-org/payments/environments", viewer)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "retry-declined-cards Not on the branch")
			})
		})

		t.Run("when GitHub refuses the read of commits behind, the store keeps the commits behind before the push, the log names the repository, the branch, the delivery and the cause, the repository is marked to backfill, and the delivery counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answer(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, "release/1.2"), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				live := liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 1, OnBranch: true})
				holdDeployments(t, dataFolder, live)
				run(t, board)

				postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `level=WARN msg="the worker cannot read the commits behind of a live deployment of the branch of a push from GitHub, keeps the commits behind before the push, and marks the repository to backfill" repository=octo-org/payments branch=release/1.2 delivery=delivery-1 error="github.com answered 500: Server Error"`)
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a board whose GitHub App is not set up keeps the commits behind before the push, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHubOfPayments().httpClient()})
				require.NoError(t, err)
				holdCommit(t, dataFolder)
				live := liveOn(1807, "production", releaseFix, "retry-declined-cards", pipeline.CommitsBehind{Count: 1, OnBranch: true})
				holdDeployments(t, dataFolder, live)
				delivery := github.Delivery{ID: "delivery-1", Event: "push", Payload: []byte(recordedPayload(t, "push_to_another_branch.json"))}
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))

				run(t, board)

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments branch=retry-declined-cards delivery=delivery-1 error="the setup of the GitHub App has not ended"`)
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("an error of the store at the mark to backfill after a refusal of the commits behind makes the worker try the push again, and the repository is marked to backfill when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answer(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, "release/1.2"), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				holdDeployments(t, dataFolder, liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 1, OnBranch: true}))
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_backfills BEFORE DELETE ON backfills BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_backfills`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		liveStoreErrors := []struct {
			name    string
			refuse  string
			restore string
		}{
			{name: "the read of the deployments", refuse: `UPDATE deployments SET status_at = 'the morning of the deploy'`, restore: `UPDATE deployments SET status_at = '` + liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{}).StatusAt.Format("2006-01-02T15:04:05.000000000Z07:00") + `'`},
			{name: "the keep of the commits behind", refuse: `CREATE TRIGGER refuse BEFORE UPDATE OF commits_behind ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the commits behind'); END`, restore: `DROP TRIGGER refuse`},
		}
		for _, storeError := range liveStoreErrors {
			t.Run("an error of the store at "+storeError.name+" of a push makes the worker try the push again, and the commits behind are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfPayments().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix, "release/1.2", "ahead", 2)
					board := boardWithCommit(t, dataFolder, gitHub, log)
					live := liveOn(1807, "production", releaseFix, "release/1.2", pipeline.CommitsBehind{Count: 1, OnBranch: true})
					holdDeployments(t, dataFolder, live)
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)

					postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					execute(t, operator, storeError.restore)
					requireNoDeliveryToWork(t, dataFolder)
					require.Equal(t, []pipeline.Deployment{withBehind(live, pipeline.CommitsBehind{Count: 2, OnBranch: true})}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				})
			})
		}

		t.Run("a push reads again the commits behind of at most 50 live deployments of its branch, the newest first, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, log)
				var deployments []pipeline.Deployment
				for n := range 51 {
					deployments = append(deployments, liveOn(int64(1700+n), fmt.Sprintf("region-%02d", n), fmt.Sprintf("%040x", 1700+n), "release/1.2", pipeline.CommitsBehind{Count: 1, OnBranch: true}))
				}
				holdDeployments(t, dataFolder, deployments...)
				run(t, board)

				postPushTo(t, board, "delivery-1", "push_to_another_branch.json", "refs/heads/release/1.2")

				requireNoDeliveryToWork(t, dataFolder)
				var compared []string
				for _, deployment := range deployments[1:] {
					compared = append(compared, compareOf(deployment.SHA, "release/1.2"))
				}
				require.ElementsMatch(t, compared, requestsOf(gitHub, "/compare/"))
				requireLogged(t, log, `level=WARN msg="the board reads again the commits behind of only some live deployments of a branch: the newest first" repository=octo-org/payments branch=release/1.2 read=50 left_out=1`)
			})
		})

		declinedCards := pipeline.Branch{Name: "retry-declined-cards", NewestRunAt: pushedAt.Add(-time.Hour)}
		startDeclines := pipeline.Commit{SHA: "5b4a3f2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a", Subject: "Start the retry of declined cards", Author: "Grace Hopper", CommittedAt: pushedAt.Add(-3 * time.Minute), Parents: []string{addRetryToPayments.SHA}}
		countDeclines := pipeline.Commit{SHA: "1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d", Subject: "Count the declines of a card", Author: "Mona Lisa", CommittedAt: pushedAt.Add(-2 * time.Minute), Parents: []string{startDeclines.SHA}}
		retryOnceMore := pipeline.Commit{SHA: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d", Subject: "Retry a declined card once more", Author: "Mona Lisa", CommittedAt: pushedAt.Add(-time.Minute), Parents: []string{countDeclines.SHA}}
		compareOfTheBranchPush := fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", startDeclines.SHA, retryOnceMore.SHA, tokenOfOctoOrg)
		gitHubOfTheBranchPush := func(runsOfTheNewest ...pipeline.Run) *fakeGitHub {
			return gitHubOfPayments().
				answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, startDeclines.SHA, retryOnceMore.SHA, countDeclines, retryOnceMore).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryOnceMore.SHA, runsOfTheNewest...).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, retryOnceMore.SHA, ".github/workflows/ci.yml", ciWorkflow)
		}
		keepBackfilledBranch := func(t *testing.T, dataFolder string, branch pipeline.Branch, commit pipeline.Commit, runs ...pipeline.Run) {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{branch}))
			require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, branch.Name))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), paymentsOfOctoOrg.ID, branch.Name, commit, runs, nil))
			require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, branch.Name, time.Now(), []string{commit.SHA}))
		}

		t.Run("a push to a backfilled branch keeps each commit of the push as a commit of the branch within a few seconds, with the runs, jobs and workflow files of its newest commit, and the open pages of the repository get an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := boardWithCommit(t, dataFolder, gitHubOfTheBranchPush(queuedCI(createdAt)), io.Discard)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				run(t, board)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireUpdateWithin(t, stream, postedAt, time.Second)
				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{retryOnceMore, countDeclines, startDeclines}, branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
				require.Equal(t, []pipeline.Run{queuedCI(createdAt)}, runsIn(t, opened, paymentsOfOctoOrg, retryOnceMore.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}, workflowFilesIn(t, opened, paymentsOfOctoOrg, retryOnceMore.SHA))
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, countDeclines.SHA))
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a reload of the page of the backfilled branch lists the push at the top, selected, with +1 in push for its older commit, as the page of the default branch does", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := boardWithCommit(t, dataFolder, gitHubOfTheBranchPush(queuedCI(createdAt)), io.Discard)
				pushedBefore := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Actor: "grace", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: createdAt.Add(-time.Hour)}
				require.NoError(t, storeIn(t, dataFolder).KeepDefaultBranch(context.Background(), paymentsOfOctoOrg.ID, "main"))
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines, pushedBefore)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				page := getAs(board, "/repositories/octo-org/payments?branch=retry-declined-cards", signIn(t, board, "a1b2c3")).Body.String()
				requireInOrder(t, rowsOf(page), "Retry a declined card once more", "+1 in push", "Start the retry of declined cards")
				require.Equal(t, []string{"2e1d0c9"}, markedRows(page))
			})
		})

		t.Run("a newest commit of a push to a backfilled branch that the store held as the head commit of a pull request joins the commits of the branch and keeps its runs, with no read of runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheBranchPush()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				reviewed := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)}
				pullRequest := pipeline.PullRequest{Number: 62, Title: "Retry a declined card once more", URL: "https://github.com/octo-org/payments/pull/62", HeadSHA: retryOnceMore.SHA}
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pullRequest, retryOnceMore, []pipeline.Run{reviewed}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{retryOnceMore, countDeclines, startDeclines}, branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
				require.Equal(t, []pipeline.Run{reviewed}, runsIn(t, opened, paymentsOfOctoOrg, retryOnceMore.SHA))
				require.Empty(t, requestsOf(gitHub, "/actions/runs?"))
			})
		})

		t.Run("a push to a backfilled branch whose compare lists no commit, as for a force push back to an older commit, keeps no commit, reads no runs and sends no update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, startDeclines.SHA, retryOnceMore.SHA).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryOnceMore.SHA, queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second)))
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				run(t, board)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, postedAt))
				require.Equal(t, []pipeline.Commit{startDeclines}, branchCommitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
				require.Len(t, requestsOf(gitHub, "/compare/"), 1)
				require.Empty(t, requestsOf(gitHub, "/actions/runs?"))
			})
		})

		notKept := []struct {
			name   string
			branch func(t *testing.T, dataFolder string)
			post   func(t *testing.T, board *server.Server)
			after  store.HeldBranch
		}{
			{
				name: "a push to a branch that the board did not backfill, which marks no backfill of the branch",
				branch: func(t *testing.T, dataFolder string) {
					require.NoError(t, storeIn(t, dataFolder).KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{declinedCards}))
				},
				post: func(t *testing.T, board *server.Server) {
					postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")
				},
				after: store.HeldBranch{},
			},
			{
				name: "a push to a backfilled branch that waits for its backfill, which still waits",
				branch: func(t *testing.T, dataFolder string) {
					keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
					require.NoError(t, storeIn(t, dataFolder).MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, declinedCards.Name))
				},
				post: func(t *testing.T, board *server.Server) {
					postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")
				},
				after: store.HeldBranch{ToBackfill: true, Backfilled: true},
			},
			{
				name: "a push that deletes a backfilled branch, which marks no backfill of the branch",
				branch: func(t *testing.T, dataFolder string) {
					keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				},
				post: func(t *testing.T, board *server.Server) {
					postRecorded(t, board, "delivery-1", "push", "push_that_deletes_a_branch.json")
				},
				after: store.HeldBranch{Backfilled: true},
			},
			{
				name: "a push of a tag with the name of a backfilled branch, which marks no backfill of the branch",
				branch: func(t *testing.T, dataFolder string) {
					keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				},
				post: func(t *testing.T, board *server.Server) {
					postPushWith(t, board, "delivery-1", "push_to_another_branch.json", map[string]any{"ref": "refs/tags/retry-declined-cards"})
				},
				after: store.HeldBranch{Backfilled: true},
			},
		}
		for _, push := range notKept {
			t.Run(push.name+", keeps no commit of the branch, reads no compare, and counts as worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfTheBranchPush()
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					push.branch(t, dataFolder)
					run(t, board)

					push.post(t, board)

					requireNoDeliveryToWork(t, dataFolder)
					opened := storeIn(t, dataFolder)
					for _, sha := range []string{retryOnceMore.SHA, countDeclines.SHA} {
						_, held, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, sha)
						require.NoError(t, err)
						require.False(t, held)
					}
					require.Empty(t, requestsOf(gitHub, "/compare/"))
					require.Equal(t, push.after, branchIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
				})
			})
		}

		t.Run("a push to a branch whose backfill runs, after the backfill read the newest commit of the branch, gives the mark of the branch a new time, so the backfill after it keeps the commits of the push", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, declinedCards.Name, startDeclines.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, startDeclines.SHA, startDeclines).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, startDeclines.SHA)
				held := &holdingGitHub{gitHub: gitHub, held: "/commits?per_page=50", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{declinedCards}))
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, declinedCards.Name))
				run(t, board)
				within(t, held.arrived)
				time.Sleep(time.Second)
				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")
				requireNoDeliveryToWork(t, dataFolder)
				gitHub.
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, declinedCards.Name, retryOnceMore.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, retryOnceMore.SHA, retryOnceMore, countDeclines, startDeclines).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryOnceMore.SHA).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, countDeclines.SHA)

				close(held.release)

				shasOfTheBranch := func() []string {
					var shas []string
					for _, commit := range branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name) {
						shas = append(shas, commit.SHA)
					}
					return shas
				}
				assert.Eventually(t, func() bool { return len(shasOfTheBranch()) == 3 }, 5*time.Second, 10*time.Millisecond)
				require.ElementsMatch(t, []string{retryOnceMore.SHA, countDeclines.SHA, startDeclines.SHA}, shasOfTheBranch())
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("a push to a branch that waits for no backfill starts no backfill of a branch that waits, so a backfill that stopped starts again only within its hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheBranchPush()
				board := boardWithCommit(t, dataFolder, gitHub, log)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: pushedAt.Add(-time.Hour)}}))
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, "release/1.2"))
				run(t, board)
				requireLogged(t, log, `msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2`)
				synctest.Wait()

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, "/commits/heads/release/1.2"), 1)
			})
		})

		t.Run("an error of the store at the mark of a branch that waits for its backfill makes the worker try the push again, and the delivery counts as worked when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheBranchPush()
				board := boardWithCommit(t, dataFolder, gitHub, log)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				require.NoError(t, storeIn(t, dataFolder).MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, declinedCards.Name))
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_branch_marks BEFORE UPDATE OF backfill_asked_at ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_branch_marks`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("a push to the default branch keeps its commits as commits of the default branch only, as before, also when the store holds that branch as a backfilled branch, as after a rename of the default branch on GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfThePush(), io.Discard)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), paymentsOfOctoOrg.ID, "trunk"))
				require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{{Name: "main", NewestRunAt: pushedAt.Add(-time.Hour)}}))
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, "main"))
				require.NoError(t, opened.KeepBranchCommit(context.Background(), paymentsOfOctoOrg.ID, "main", addRetryToPayments, nil, nil))
				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, "main", time.Now(), []string{addRetryToPayments.SHA}))
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, "main"))
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Commit{retryDeclined, readScheme, addRetryToPayments}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, branchCommitsIn(t, opened, paymentsOfOctoOrg, "main"))
			})
		})

		t.Run("a push to a backfilled branch that is the branch of a live deployment keeps the push, and the commits behind of the live deployment come from a new read of GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheBranchPush().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, startDeclines.SHA, declinedCards.Name, "ahead", 2)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				live := liveOn(1807, "production", startDeclines.SHA, declinedCards.Name, pipeline.CommitsBehind{Count: 0, OnBranch: true})
				holdDeployments(t, dataFolder, live)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{retryOnceMore, countDeclines, startDeclines}, branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
				live.Subject = startDeclines.Subject
				require.Equal(t, []pipeline.Deployment{withBehind(live, pipeline.CommitsBehind{Count: 2, OnBranch: true})}, deploymentsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a branch that is marked to backfill while the worker reads the push keeps no commit of the push, and the open pages of the repository get no update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheBranchPush()
				held := &holdingGitHub{gitHub: gitHub, held: "/compare/", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				run(t, board)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")
				within(t, held.arrived)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, declinedCards.Name))
				releasedAt := time.Now()

				close(held.release)

				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, releasedAt))
				require.Equal(t, []pipeline.Commit{startDeclines}, branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
			})
		})

		t.Run("each read of GitHub for a push to a backfilled branch ends after 10 seconds with no answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheBranchPush(queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second)))
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Len(t, gitHub.timesLeftOfRequests(), 5)
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					require.Greater(t, timeLeft, 9*time.Second)
					require.LessOrEqual(t, timeLeft, 10*time.Second)
				}
			})
		})

		refusedBranchReads := []struct {
			name    string
			request string
		}{
			{name: "the compare of the push", request: compareOfTheBranchPush},
			{name: "the runs of the newest commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=%s&per_page=100 Bearer %s", retryOnceMore.SHA, tokenOfOctoOrg)},
			{name: "the jobs of a run of the newest commit", request: jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)},
			{name: "the workflow file of a run of the newest commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=%s Bearer %s", retryOnceMore.SHA, tokenOfOctoOrg)},
		}
		for _, refused := range refusedBranchReads {
			t.Run("when GitHub refuses "+refused.name+" of a push to a backfilled branch, the push keeps no commit, the log names the repository, the branch, the delivery ID and the cause, the delivery counts as worked, and the backfill reads the branch again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfTheBranchPush(queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second))).
						answer(refused.request, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := boardWithCommit(t, dataFolder, gitHub, log)
					keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
					run(t, board)

					postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

					requireNoDeliveryToWork(t, dataFolder)
					requireLogged(t, log, `level=WARN msg="the worker cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill" repository=octo-org/payments branch=retry-declined-cards delivery=delivery-1 error="github.com answered 500: Server Error"`)
					requireLogged(t, log, `msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=retry-declined-cards`)
					opened := storeIn(t, dataFolder)
					require.Equal(t, []pipeline.Commit{startDeclines}, branchCommitsIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
					require.Equal(t, store.HeldBranch{ToBackfill: true, Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, declinedCards.Name))
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		branchStoreErrors := []struct {
			name    string
			prepare func(t *testing.T, opened *store.Store)
			refuse  string
			restore string
		}{
			{
				name:    "the read of the branch",
				prepare: func(t *testing.T, opened *store.Store) {},
				refuse:  `ALTER TABLE branches RENAME TO branches_aside`,
				restore: `ALTER TABLE branches_aside RENAME TO branches`,
			},
			{
				name: "the read of the newest commit",
				prepare: func(t *testing.T, opened *store.Store) {
					pullRequest := pipeline.PullRequest{Number: 62, Title: "Retry a declined card once more", URL: "https://github.com/octo-org/payments/pull/62", HeadSHA: retryOnceMore.SHA}
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pullRequest, retryOnceMore, nil, nil))
				},
				refuse:  `UPDATE commits SET parents = 'not JSON' WHERE sha = '` + retryOnceMore.SHA + `'`,
				restore: `UPDATE commits SET parents = '[]' WHERE sha = '` + retryOnceMore.SHA + `'`,
			},
		}
		for _, storeError := range branchStoreErrors {
			t.Run("an error of the store at "+storeError.name+" of a push to a backfilled branch makes the worker try the push again before it reads GitHub, and the commits are kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfTheBranchPush()
					board := boardWithCommit(t, dataFolder, gitHub, log)
					keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
					storeError.prepare(t, storeIn(t, dataFolder))
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)

					postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Empty(t, requestsOf(gitHub, "/compare/"))
					execute(t, operator, storeError.restore)
					requireNoDeliveryToWork(t, dataFolder)
					require.Equal(t, []pipeline.Commit{retryOnceMore, countDeclines, startDeclines}, branchCommitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
				})
			})
		}

		t.Run("an error of the store at the keep of a push to a backfilled branch makes the worker try the push again, and the commits are kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfTheBranchPush(), log)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_branch_commits BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits of a branch'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []pipeline.Commit{startDeclines}, branchCommitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
				execute(t, operator, `DROP TRIGGER refuse_branch_commits`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Commit{retryOnceMore, countDeclines, startDeclines}, branchCommitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
			})
		})

		t.Run("an error of the store at the mark to backfill after a refusal of GitHub makes the worker try the push to a backfilled branch again, and the branch is marked to backfill when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheBranchPush().answer(compareOfTheBranchPush, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				keepBackfilledBranch(t, dataFolder, declinedCards, startDeclines)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_branch_marks BEFORE UPDATE OF backfill_asked_at ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "push", "push_to_another_branch.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
				execute(t, operator, `DROP TRIGGER refuse_branch_marks`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, store.HeldBranch{ToBackfill: true, Backfilled: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, declinedCards.Name))
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})
	})

	t.Run("pull_request", func(t *testing.T) {
		receiptByEmail := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a"}
		openedHead := pipeline.Commit{SHA: receiptByEmail.HeadSHA, Subject: "Send the refund receipt by email"}
		pushedHead := pipeline.Commit{SHA: "8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e", Subject: "Send the receipt to the card holder"}
		receiptAtPushedHead := receiptByEmail
		receiptAtPushedHead.HeadSHA = pushedHead.SHA
		queuedBuild := pipeline.Job{ID: 86200950, Name: "build", Status: "queued", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}
		ciWorkflow := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: pull_request\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		queuedCI := func(createdAt time.Time) pipeline.Run {
			queued := recordedCI(createdAt)
			queued.Jobs = []pipeline.Job{queuedBuild}
			return queued
		}
		reviewedBefore := pipeline.Run{ID: 30433600, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "pull_request", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: fakeClockStart.Add(-2 * time.Hour)}
		gitHubOfTheHead := func(head pipeline.Commit, runs ...pipeline.Run) *fakeGitHub {
			return gitHubOfPayments().
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, head).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, head.SHA, runs...).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, head.SHA, ".github/workflows/ci.yml", ciWorkflow)
		}

		t.Run("an opened delivery of a repository that the store holds keeps the open pull request within a few seconds, and a reload of the page lists it with its head commit and the icon of each run of that commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := runningBoardWithCommit(t, dataFolder, gitHubOfTheHead(openedHead, queuedCI(createdAt)), io.Discard)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receiptByEmail})
				page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3")).Body.String()
				requireInOrder(t, page, "Open pull requests", "4b3a2f1", "PR #61", "Send the refund receipt by email")
				require.Equal(t, map[string]string{"CI: queued": "queued"}, iconsByText(rowsOf(page)))
			})
		})

		t.Run("when the store did not hold the head commit, the worker reads it and its runs, with their jobs and workflow files, and the store keeps them with the pull request", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := runningBoardWithCommit(t, dataFolder, gitHubOfTheHead(openedHead, queuedCI(createdAt)), io.Discard)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				held, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, openedHead.SHA)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, store.HeldCommit{Commit: openedHead}, held)
				require.Equal(t, []pipeline.Run{queuedCI(createdAt)}, runsIn(t, opened, paymentsOfOctoOrg, openedHead.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciWorkflow}, workflowFilesIn(t, opened, paymentsOfOctoOrg, openedHead.SHA))
			})
		})

		t.Run("a synchronize delivery keeps the new head commit of the pull request with its runs, and the old head commit leaves the store with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := boardWithCommit(t, dataFolder, gitHubOfTheHead(pushedHead, queuedCI(createdAt)), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptByEmail, openedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_synchronize.json")

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receiptAtPushedHead})
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Run{queuedCI(createdAt)}, runsIn(t, opened, paymentsOfOctoOrg, pushedHead.SHA))
				_, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, openedHead.SHA)
				require.NoError(t, err)
				require.False(t, found)
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, openedHead.SHA))
			})
		})

		t.Run("a synchronize delivery that comes after the merge of the pull request, for example a delivery that GitHub sends again, does not open the merged pull request again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfTheHead(pushedHead), io.Discard)
				mergedBefore := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt to the card holder", URL: "https://github.com/octo-org/payments/pull/61", MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8"}
				require.NoError(t, storeIn(t, dataFolder).KeepMergedPullRequests(context.Background(), paymentsOfOctoOrg.ID, []pipeline.PullRequest{mergedBefore}))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_synchronize.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{mergedBefore}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a head commit that the store held, as a commit of the default branch, is not read again and keeps its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postPullRequestWith(t, board, "delivery-1", "pull_request_opened.json", func(payload map[string]any) {
					payload["pull_request"].(map[string]any)["head"].(map[string]any)["sha"] = addRetryToPayments.SHA
				})

				atRetry := receiptByEmail
				atRetry.HeadSHA = addRetryToPayments.SHA
				requirePullRequests(t, dataFolder, []pipeline.PullRequest{atRetry})
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{reviewedBefore}, runsIn(t, opened, paymentsOfOctoOrg, addRetryToPayments.SHA))
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("later workflow_run and workflow_job deliveries of the head commit change its run and its job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
				board := runningBoardWithCommit(t, dataFolder, gitHubOfTheHead(openedHead, queuedCI(createdAt)), io.Discard)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				postRunWith(t, board, "delivery-2", "workflow_run_completed.json", map[string]any{"head_sha": openedHead.SHA, "created_at": createdAt.Format(time.RFC3339)})
				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_completed.json")

				requireNoDeliveryToWork(t, dataFolder)
				completed := completedCI(createdAt)
				completed.Jobs = []pipeline.Job{completedBuild()}
				require.Equal(t, []pipeline.Run{completed}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, openedHead.SHA))
			})
		})

		t.Run("an edited delivery keeps the new title of the pull request, with no read of GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_edited.json")

				renamed := receiptAtPushedHead
				renamed.Title = "Send the refund receipt to the card holder"
				requirePullRequests(t, dataFolder, []pipeline.PullRequest{renamed})
				opened := storeIn(t, dataFolder)
				held, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, pushedHead.SHA)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, store.HeldCommit{Commit: pushedHead}, held)
				require.Equal(t, []pipeline.Run{reviewedBefore}, runsIn(t, opened, paymentsOfOctoOrg, pushedHead.SHA))
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("an opened delivery of a repository that the store does not hold changes no pull request, reads nothing from GitHub, and counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheHead(openedHead)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, nil, nil))
				run(t, board)

				postPullRequestWith(t, board, "delivery-1", "pull_request_opened.json", func(payload map[string]any) {
					maps.Copy(payload["repository"].(map[string]any), map[string]any{"id": ledgerOfOctoOrg.ID, "name": "ledger", "full_name": "octo-org/ledger"})
				})

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{receiptAtPushedHead}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Empty(t, gitHub.requests())
			})
		})

		closed := []struct {
			name string
			file string
		}{
			{name: "a merged pull request", file: "pull_request_closed_merged.json"},
			{name: "a pull request closed with no merge", file: "pull_request_closed_with_no_merge.json"},
		}
		for _, pullRequest := range closed {
			t.Run("a closed delivery of "+pullRequest.name+" reads nothing from GitHub, and counts as worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfTheHead(pushedHead)
					board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
					require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, nil, nil))
					run(t, board)

					postRecorded(t, board, "delivery-1", "pull_request", pullRequest.file)

					requireNoDeliveryToWork(t, dataFolder)
					require.Empty(t, gitHub.requests())
				})
			})
		}

		mergedReceipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt to the card holder", URL: "https://github.com/octo-org/payments/pull/61", MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8"}

		t.Run("a closed delivery of a merged pull request takes it off the open pull requests: a reload of the page no longer lists it, and the page of its merge commit names it in the header", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				opened := storeIn(t, dataFolder)
				mergeOfReceipt := pipeline.Commit{SHA: mergedReceipt.MergeCommitSHA, Subject: "Merge pull request #61 from octo-org/refund-receipt", Author: "Mona Lisa", CommittedAt: time.Now().Add(-time.Minute).UTC().Truncate(time.Second), Parents: []string{addRetryToPayments.SHA, pushedHead.SHA}}
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, mergeOfReceipt, nil, nil))
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_closed_merged.json")

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{mergedReceipt})
				viewer := signIn(t, board, "a1b2c3")
				require.NotContains(t, rowsOf(getAs(board, "/repositories/octo-org/payments", viewer).Body.String()), "PR #61")
				commitPage := getAs(board, "/repositories/octo-org/payments/commits/"+mergeOfReceipt.SHA, viewer).Body.String()
				require.Contains(t, linkAddresses(commitPage), "https://github.com/octo-org/payments/pull/61")
				requireInOrder(t, textOf(commitPage), "Mona Lisa", "PR #61 Send the refund receipt to the card holder")
			})
		})

		t.Run("a closed delivery of a pull request with no merge takes it out of the store", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_closed_with_no_merge.json")

				requirePullRequests(t, dataFolder, nil)
			})
		})

		t.Run("a closed delivery of a merged pull request that comes before the push of its merge leaves the head commit with its runs, as a commit of the default branch after the push", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				mergedAt := time.Now().UTC().Truncate(time.Second)
				headOfReceipt := pipeline.Commit{SHA: pushedHead.SHA, Subject: pushedHead.Subject, Author: "Mona Lisa", CommittedAt: mergedAt.Add(-2 * time.Minute), Parents: []string{addRetryToPayments.SHA}}
				mergeOfReceipt := pipeline.Commit{SHA: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", Subject: "Merge pull request #61 from octo-org/refund-receipt", Author: "Mona Lisa", CommittedAt: mergedAt.Add(-time.Minute), Parents: []string{addRetryToPayments.SHA, pushedHead.SHA}}
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, mergeOfReceipt.SHA, headOfReceipt, mergeOfReceipt).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, mergeOfReceipt.SHA)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postPullRequestWith(t, board, "delivery-1", "pull_request_closed_merged.json", func(payload map[string]any) {
					payload["pull_request"].(map[string]any)["merge_commit_sha"] = mergeOfReceipt.SHA
				})
				postRecorded(t, board, "delivery-2", "push", "push_to_the_default_branch.json")

				requireCommits(t, dataFolder, []pipeline.Commit{mergeOfReceipt, headOfReceipt, addRetryToPayments})
				require.Equal(t, []pipeline.Run{reviewedBefore}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, pushedHead.SHA))
			})
		})

		t.Run("the head commit of a pull request closed with no merge leaves the store with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, []pipeline.Run{reviewedBefore}, nil))
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_closed_with_no_merge.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				_, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, pushedHead.SHA)
				require.NoError(t, err)
				require.False(t, found)
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, pushedHead.SHA))
			})
		})

		t.Run("a closed delivery of a merged pull request that the store does not hold keeps it as merged", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_closed_merged.json")

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{mergedReceipt})
			})
		})

		t.Run("a closed delivery with no merge of a pull request that the store does not hold changes no pull request", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptByEmail, openedHead, nil, nil))
				run(t, board)

				postPullRequestWith(t, board, "delivery-1", "pull_request_closed_with_no_merge.json", func(payload map[string]any) {
					payload["number"] = 62
					payload["pull_request"].(map[string]any)["number"] = 62
				})

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{receiptByEmail}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		closedRefusals := []struct {
			name     string
			file     string
			trigger  string
			expected []pipeline.PullRequest
		}{
			{name: "a merged pull request", file: "pull_request_closed_merged.json", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses the pull request'); END`, expected: []pipeline.PullRequest{mergedReceipt}},
			{name: "a pull request closed with no merge", file: "pull_request_closed_with_no_merge.json", trigger: `CREATE TRIGGER refuse BEFORE DELETE ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`},
		}
		for _, refusal := range closedRefusals {
			t.Run("an error of the store at the close of "+refusal.name+" makes the worker try it again, and the change is kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := boardWithCommit(t, dataFolder, gitHubOfPayments(), log)
					require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receiptAtPushedHead, pushedHead, nil, nil))
					operator := asOperator(t, dataFolder)
					execute(t, operator, refusal.trigger)
					run(t, board)

					postRecorded(t, board, "delivery-1", "pull_request", refusal.file)

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Equal(t, []pipeline.PullRequest{receiptAtPushedHead}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
					execute(t, operator, `DROP TRIGGER refuse`)
					requirePullRequests(t, dataFolder, refusal.expected)
					requireNoDeliveryToWork(t, dataFolder)
				})
			})
		}

		t.Run("each read of GitHub for a pull request ends after 10 seconds with no answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheHead(openedHead, queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second)))
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Len(t, gitHub.timesLeftOfRequests(), 5)
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					require.Greater(t, timeLeft, 9*time.Second)
					require.LessOrEqual(t, timeLeft, 10*time.Second)
				}
			})
		})

		refusedReads := []struct {
			name    string
			request string
		}{
			{name: "the head commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/commits/%s?per_page=1 Bearer %s", openedHead.SHA, tokenOfOctoOrg)},
			{name: "the runs of the head commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=%s&per_page=100 Bearer %s", openedHead.SHA, tokenOfOctoOrg)},
			{name: "the jobs of a run of the head commit", request: jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)},
			{name: "the workflow file of a run of the head commit", request: fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=%s Bearer %s", openedHead.SHA, tokenOfOctoOrg)},
		}
		for _, refused := range refusedReads {
			t.Run("when GitHub refuses "+refused.name+", the pull request is not kept, the log names the repository, the delivery ID and the cause, the delivery counts as worked, and the repository is marked to backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfTheHead(openedHead, queuedCI(time.Now().Add(-time.Hour).UTC().Truncate(time.Second))).
						answer(refused.request, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := runningBoardWithCommit(t, dataFolder, gitHub, log)

					postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

					requireNoDeliveryToWork(t, dataFolder)
					requireLogged(t, log, `level=WARN msg="the worker cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill" repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
					requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
					opened := storeIn(t, dataFolder)
					require.Empty(t, pullRequestsIn(t, opened, paymentsOfOctoOrg))
					_, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, openedHead.SHA)
					require.NoError(t, err)
					require.False(t, found)
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("a board whose GitHub App is not set up keeps no pull request, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHubOfTheHead(openedHead).httpClient()})
				require.NoError(t, err)
				holdCommit(t, dataFolder)
				delivery := github.Delivery{ID: "delivery-1", Event: "pull_request", Payload: []byte(recordedPayload(t, "pull_request_opened.json"))}
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))

				run(t, board)

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="the setup of the GitHub App has not ended"`)
				require.Empty(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		gitHubOfABackfill := func(open ...pipeline.PullRequest) *fakeGitHub {
			return gitHubOfTheHead(openedHead).
				answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
				answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetryToPayments).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
				answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, open...).
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, pushedHead).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, pushedHead.SHA).
				answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
		}

		t.Run("a pull request that a delivery changes during a backfill of its repository keeps the change, and the backfill does not write the pull request as it read it before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfABackfill(receiptAtPushedHead)
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/" + pushedHead.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_edited.json")
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0`)
				renamed := receiptAtPushedHead
				renamed.Title = "Send the refund receipt to the card holder"
				require.Equal(t, []pipeline.PullRequest{renamed}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Len(t, requestsOf(gitHub, "state=open"), 1)
			})
		})

		t.Run("the pull requests that deliveries open during a backfill of their repository, after the backfill read the open pull requests, stay after the backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfABackfill(), held: "state=closed", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				receiptByText := pipeline.PullRequest{Number: 62, Title: "Send the refund receipt by text message", URL: "https://github.com/octo-org/payments/pull/62", HeadSHA: pushedHead.SHA}
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")
				postPullRequestWith(t, board, "delivery-2", "pull_request_opened.json", func(payload map[string]any) {
					pullRequest := payload["pull_request"].(map[string]any)
					maps.Copy(pullRequest, map[string]any{"number": receiptByText.Number, "title": receiptByText.Title, "html_url": receiptByText.URL})
					pullRequest["head"].(map[string]any)["sha"] = receiptByText.HeadSHA
				})
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, []pipeline.PullRequest{receiptByText, receiptByEmail}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pull request that a delivery closes during a backfill of its repository stays closed after the backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfABackfill(receiptAtPushedHead), held: "/commits/" + pushedHead.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_closed_with_no_merge.json")
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Empty(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a merged pull request that a delivery edits while the backfill reads the merged pull requests keeps the edit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				mergedBefore := mergedReceipt
				mergedBefore.Title = "Send the refund receipt by email"
				gitHub := gitHubOfABackfill().answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, mergedBefore)
				held := &holdingGitHub{gitHub: gitHub, held: "state=closed", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postPullRequestWith(t, board, "delivery-1", "pull_request_closed_merged.json", func(payload map[string]any) { payload["action"] = "edited" })
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, []pipeline.PullRequest{mergedReceipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pull request that a delivery changes before a backfill reads the open pull requests is written as the backfill reads it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfABackfill(receiptAtPushedHead), held: "/commits?", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_edited.json")
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=1`)
				require.Equal(t, []pipeline.PullRequest{receiptAtPushedHead}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pull request that a delivery changes while the backfill reads the open pull requests keeps the change", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfABackfill(receiptAtPushedHead), held: "state=open", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_edited.json")
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0`)
				renamed := receiptAtPushedHead
				renamed.Title = "Send the refund receipt to the card holder"
				require.Equal(t, []pipeline.PullRequest{renamed}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pull request delivery of another repository during a backfill does not keep the backfill from writing the pull request with the same number", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfABackfill(receiptAtPushedHead).
					answerCommit(ledgerOfOctoOrg, tokenOfOctoOrg, openedHead).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, openedHead.SHA)
				held := &holdingGitHub{gitHub: gitHub, held: "octo-org/payments/commits/" + pushedHead.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg, ledgerOfOctoOrg)
				require.NoError(t, opened.MarkBackfilled(context.Background(), ledgerOfOctoOrg.ID, nil))
				run(t, board)
				within(t, held.arrived)
				postPullRequestWith(t, board, "delivery-1", "pull_request_opened.json", func(payload map[string]any) {
					maps.Copy(payload["repository"].(map[string]any), map[string]any{"id": ledgerOfOctoOrg.ID, "name": "ledger", "full_name": "octo-org/ledger"})
				})
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=1`)
				require.Equal(t, []pipeline.PullRequest{receiptAtPushedHead}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a head commit that the backfill read for one pull request keeps its runs for a later pull request with the same head commit, also when a delivery took it out of the store in between", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				byPostHead := pipeline.Commit{SHA: "1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d", Subject: "Send the refund receipt by post"}
				receiptByPost := pipeline.PullRequest{Number: 63, Title: "Send the refund receipt by post", URL: "https://github.com/octo-org/payments/pull/63", HeadSHA: byPostHead.SHA}
				receiptByText := pipeline.PullRequest{Number: 62, Title: "Send the refund receipt by text message", URL: "https://github.com/octo-org/payments/pull/62", HeadSHA: openedHead.SHA}
				gitHub := gitHubOfABackfill(receiptByEmail, receiptByPost, receiptByText).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, openedHead.SHA, reviewedBefore).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, byPostHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, byPostHead.SHA)
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/" + byPostHead.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_synchronize.json")
				requireNoDeliveryToWork(t, dataFolder)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{receiptByPost, receiptByText, receiptAtPushedHead}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{reviewedBefore}, runsIn(t, opened, paymentsOfOctoOrg, openedHead.SHA))
			})
		})

		storeErrors := []struct {
			name    string
			prepare func(t *testing.T, opened *store.Store)
			refuse  string
			restore string
		}{
			{
				name:    "the read of the repositories",
				prepare: func(t *testing.T, opened *store.Store) {},
				refuse:  `ALTER TABLE repositories RENAME TO repositories_aside`,
				restore: `ALTER TABLE repositories_aside RENAME TO repositories`,
			},
			{
				name: "the read of the head commit",
				prepare: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, openedHead, nil, nil))
				},
				refuse:  `UPDATE commits SET parents = 'not JSON' WHERE sha = '` + openedHead.SHA + `'`,
				restore: `UPDATE commits SET parents = '[]' WHERE sha = '` + openedHead.SHA + `'`,
			},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" makes the worker try the pull request again before it reads GitHub, and the pull request is kept when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubOfTheHead(openedHead)
					board := boardWithCommit(t, dataFolder, gitHub, log)
					storeError.prepare(t, storeIn(t, dataFolder))
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)

					postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					require.Empty(t, requestsOf(gitHub, "/commits/"))
					execute(t, operator, storeError.restore)
					requirePullRequests(t, dataFolder, []pipeline.PullRequest{receiptByEmail})
					requireNoDeliveryToWork(t, dataFolder)
				})
			})
		}

		t.Run("an error of the store at the keep of the pull request makes the worker try it again, and the pull request is kept when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardWithCommit(t, dataFolder, gitHubOfTheHead(openedHead), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_pull_requests BEFORE INSERT ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses pull requests'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				require.Empty(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				execute(t, operator, `DROP TRIGGER refuse_pull_requests`)
				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receiptByEmail})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("an error of the store at the mark to backfill after a refusal of GitHub makes the worker try the pull request again, and the repository is marked to backfill when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheHead(openedHead).answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/commits/%s?per_page=1 Bearer %s", openedHead.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_backfills BEFORE DELETE ON backfills BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_backfills`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})
	})

	t.Run("deployment_status", func(t *testing.T) {
		const paymentsUpdates = "/repositories/octo-org/payments/updates"
		const environmentsOfPayments = "/repositories/octo-org/payments/environments"
		releaseCommit := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Release 1.2 with the payment retry"}
		releaseCI := ciRunAt(30434010, fakeClockStart.Add(-time.Hour))
		ciFile := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		deployedToProduction := pipeline.Deployment{
			ID:          1807,
			Environment: "production",
			SHA:         releaseCommit.SHA,
			Ref:         "release/1.2",
			CreatedAt:   time.Date(2026, 11, 27, 3, 10, 2, 0, time.UTC),
			Status:      "success",
			StatusID:    52005807,
			StatusAt:    time.Date(2026, 11, 27, 3, 12, 41, 0, time.UTC),
			JobID:       86201300,
		}
		withStatus := func(deployment pipeline.Deployment, statusID int64, status string) pipeline.Deployment {
			deployment.StatusID, deployment.Status = statusID, status
			return deployment
		}
		gitHubOfTheRelease := func() *fakeGitHub {
			return gitHubOfPayments().
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, releaseCI).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, ".github/workflows/ci.yml", ciFile).
				answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "release/1.2", "ahead", 2)
		}
		serverError := `{"message":"Server Error","status":"500"}`

		t.Run("a delivery of a repository that the store holds keeps the deployment with the status of the delivery, also a deployment that the store did not hold, counts as worked, and the environments page shows the status", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)

				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress"})

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []pipeline.Deployment{withStatus(deployedToProduction, 52005807, "in_progress")}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				page := getAs(board, environmentsOfPayments, signIn(t, board, "a1b2c3"))
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production No successful deploy found – – In progress 9e8d7c6")
			})
		})

		t.Run("a delivery whose status is older than the status that the store holds, by its ID, leaves the held status, also when it comes twice", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{deployedToProduction}))
				behind := pipeline.CommitsBehind{Count: 2, OnBranch: true}
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, deployedToProduction.ID, behind))
				run(t, board)

				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"id": 52005806, "state": "in_progress"})
				postDeploymentStatusWith(t, board, "delivery-2", map[string]any{"id": 52005806, "state": "in_progress"})

				requireNoDeliveryToWork(t, dataFolder)
				held := deployedToProduction
				held.Behind = &behind
				require.Equal(t, []pipeline.Deployment{held}, deploymentsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a delivery of a repository that the store does not hold changes nothing, reads nothing from GitHub, sends no update, and counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheRelease()
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, postedAt))
				require.Equal(t, 0, rowsIn(t, dataFolder, "deployments"))
				require.Empty(t, requestsOf(gitHub, "/repos/"))
			})
		})

		t.Run("the open pages of the repository get an update before any read of GitHub, and the environments page shows the new live deployment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := &holdingGitHub{gitHub: gitHubOfTheRelease(), held: "/commits/" + releaseCommit.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				within(t, held.arrived)
				requireUpdateWithin(t, stream, postedAt, time.Second)
				page := getAs(board, environmentsOfPayments, viewer)
				require.Contains(t, textOf(partOf(t, page.Body.String(), "environments")), "production 9e8d7c6 2026-11-27 03:12 UTC release/1.2")
				close(held.release)
			})
		})

		t.Run("after the worker reads a new live commit, the open pages of the repository get one more update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := &holdingGitHub{gitHub: gitHubOfTheRelease(), held: "/commits/" + releaseCommit.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")
				within(t, held.arrived)
				time.Sleep(1100 * time.Millisecond)
				releasedAt := time.Now()

				close(held.release)

				requireUpdateWithin(t, stream, releasedAt, time.Second)
			})
		})

		workersPath := ".github/workflows/workers.yml"
		workersFile := github.WorkflowFile{
			BlobSHA: "4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f",
			Content: "name: Workers\non: push\njobs:\n  workers:\n    name: Deploy ${{ matrix.service }} to workers\n    strategy:\n      matrix:\n        service: [invoices, payouts]\n    runs-on: ubuntu-latest\n    environment: production\n    steps:\n      - run: ./deploy\n",
		}
		workersRun := github.RunOfCommit{HeadSHA: releaseCommit.SHA, Run: pipeline.Run{
			ID: 30434030, WorkflowName: "Workers", WorkflowPath: workersPath, Event: "push", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1,
			URL: "https://github.com/octo-org/payments/actions/runs/30434030", CreatedAt: fakeClockStart.Add(-time.Hour), StartedAt: fakeClockStart.Add(-59 * time.Minute), EndedAt: fakeClockStart.Add(-50 * time.Minute),
		}}
		deployJob := github.JobChange{RunID: workersRun.Run.ID, RunAttempt: 1, Job: pipeline.Job{
			ID: 86201300, Name: "Deploy invoices to workers", Status: "completed", Conclusion: "success", StartedAt: fakeClockStart.Add(-58 * time.Minute), EndedAt: fakeClockStart.Add(-51 * time.Minute),
		}}
		answerDeployJob := func(gitHub *fakeGitHub) *fakeGitHub {
			return gitHub.
				answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJob).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, workersPath, workersFile)
		}
		jobOfTheDelivery := strings.TrimSuffix(jobRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deployJob.Job.ID), " Bearer "+tokenOfOctoOrg)
		commitOfTheRelease := "GET https://api.github.com/repos/octo-org/payments/commits/" + releaseCommit.SHA + "?per_page=1"

		t.Run("a delivery whose deploy job the store holds as a job of a run that it keeps reads no job from GitHub, and the store keeps the deployment with its deploy job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheRelease()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				withDeployJob := workersRun.Run
				withDeployJob.Jobs = []pipeline.Job{deployJob.Job}
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{withDeployJob}, github.WorkflowFiles{workersPath: workersFile}))
				run(t, board)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				require.Zero(t, requestCount(gitHub, jobOfTheDelivery))
				live := deployedToProduction
				live.Subject, live.Behind, live.MatrixValues = releaseCommit.Subject, &pipeline.CommitsBehind{Count: 2, OnBranch: true}, "invoices"
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a delivery whose deploy job the store does not hold makes the worker read the job, the run and the workflow file, the store keeps them, and the open pages of the repository get one more update after the reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := answerDeployJob(gitHubOfTheRelease())
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/jobs/86201300", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress"})
				within(t, held.arrived)
				time.Sleep(1100 * time.Millisecond)
				releasedAt := time.Now()

				close(held.release)

				requireUpdateWithin(t, stream, releasedAt, time.Second)
				requireNoDeliveryToWork(t, dataFolder)
				inProgress := withStatus(deployedToProduction, 52005807, "in_progress")
				inProgress.MatrixValues = "invoices"
				require.Equal(t, []pipeline.Deployment{inProgress}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 1, requestCount(gitHub, strings.TrimSuffix(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun.Run.ID), " Bearer "+tokenOfOctoOrg)))
				require.Equal(t, 1, requestCount(gitHub, strings.TrimSuffix(workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, workersPath), " Bearer "+tokenOfOctoOrg)))
			})
		})

		t.Run("a delivery reads the deploy jobs of at most 50 deployments of the repository, the newest first, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)
				var queued []pipeline.Deployment
				for n := int64(0); n <= 50; n++ {
					queued = append(queued, pipeline.Deployment{ID: 1900 + n, Environment: "preview", SHA: releaseCommit.SHA, Ref: "release/1.2", CreatedAt: fakeClockStart, Status: "queued", StatusID: 52006000 + n, StatusAt: fakeClockStart, JobID: 86260000 + n})
				}
				require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, queued))

				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress"})

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `level=WARN msg="the board reads the deploy jobs of only some deployments of a repository: the newest first" repository=octo-org/payments read=50 left_out=2`)
				requests := strings.Join(gitHub.requests(), "\n")
				require.Equal(t, 50, strings.Count(requests, "/actions/jobs/"))
				require.NotContains(t, requests, "/actions/jobs/86260000")
				require.Contains(t, requests, "/actions/jobs/86260001")
				require.Contains(t, requests, "/actions/jobs/86260050")
			})
		})

		t.Run("when GitHub refuses the read of a deploy job, the open pages of the repository get one more update after the refused read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheRelease().answer(jobRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deployJob.Job.ID), http.StatusInternalServerError, serverError)
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/jobs/86201300", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress"})
				within(t, held.arrived)
				time.Sleep(1100 * time.Millisecond)
				releasedAt := time.Now()

				close(held.release)

				requireUpdateWithin(t, stream, releasedAt, time.Second)
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("the open pages of the repository get an update before the read of the deploy job from GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := &holdingGitHub{gitHub: answerDeployJob(gitHubOfTheRelease()), held: "/actions/jobs/86201300", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress"})

				within(t, held.arrived)
				requireUpdateWithin(t, stream, postedAt, time.Second)
				close(held.release)
			})
		})

		t.Run("the keep reads the deploy jobs before the live commits, and the store keeps the live deployment with its deploy job and its live commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := answerDeployJob(gitHubOfTheRelease())
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				requests := gitHub.requests()
				require.Contains(t, requests, commitOfTheRelease)
				require.Less(t, slices.Index(requests, jobOfTheDelivery), slices.Index(requests, commitOfTheRelease))
				live := deployedToProduction
				live.Subject, live.Behind, live.MatrixValues = releaseCommit.Subject, &pipeline.CommitsBehind{Count: 2, OnBranch: true}, "invoices"
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("when GitHub refuses the read of a deploy job, the store keeps the deployment as the delivery gives it, reads no live commit, the log names the repository, the delivery and the cause, the repository is marked to backfill, and the delivery counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answer(jobRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deployJob.Job.ID), http.StatusInternalServerError, serverError)
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `level=WARN msg="the worker cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment as the delivery gives it, and marks the repository to backfill" repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
				toRead := deployedToProduction
				toRead.JobToRead = true
				require.Equal(t, []pipeline.Deployment{toRead}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Zero(t, requestCount(gitHub, commitOfTheRelease))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("when the keep makes a deployment the live deployment of its environment, the worker reads its commit, every run of that commit and its commits behind, the store keeps them, and the commit opens in the commits view with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfTheRelease(), io.Discard)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				opened := storeIn(t, dataFolder)
				live := deployedToProduction
				live.Subject = releaseCommit.Subject
				live.Behind = &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{releaseCI}, runsIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				page := getAs(board, "/repositories/octo-org/payments/commits/"+releaseCommit.SHA, signIn(t, board, "a1b2c3"))
				require.Equal(t, http.StatusOK, page.Code)
				require.Contains(t, titlesOf(graphOf(page.Body.String())), "CI: success")
			})
		})

		t.Run("a status that names no job and makes no deployment live sends one update to the open pages of the repository, and reads nothing from GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheRelease()
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postDeploymentStatusWith(t, board, "delivery-1", map[string]any{"state": "in_progress", "log_url": "", "target_url": ""})

				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1500 * time.Millisecond)
				require.Len(t, updatesAfter(stream, postedAt), 1)
				require.Empty(t, requestsOf(gitHub, "/repos/"))
			})
		})

		t.Run("a delivery whose payload has no deployment changes nothing, and counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfTheRelease(), io.Discard)
				var payload map[string]any
				require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, "deployment_status_success.json")), &payload))
				delete(payload, "deployment")
				body := mustJSON(payload)

				requireAccepted(t, postDelivery(board, "delivery-1", "deployment_status", body, signedWith(webhookSecretOfTheApp, body)))

				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, 0, rowsIn(t, dataFolder, "deployments"))
			})
		})

		t.Run("a status reads the live commit of each live deployment whose commits behind the board did not read, also of another environment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				candidate := pipeline.Commit{SHA: "8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c", Subject: "Release candidate 1.2 with the payment retry"}
				candidateCI := ciRunAt(30434020, fakeClockStart.Add(-2*time.Hour))
				gitHub := gitHubOfTheRelease().
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, candidate).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, candidate.SHA, candidateCI).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, candidate.SHA, ".github/workflows/ci.yml", ciFile).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, candidate.SHA, "release/1.2", "ahead", 5)
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				staging := pipeline.Deployment{ID: 1806, Environment: "staging", SHA: candidate.SHA, Ref: "release/1.2", CreatedAt: deployedToProduction.CreatedAt.Add(-time.Hour), Status: "success", StatusID: 52005806, StatusAt: deployedToProduction.StatusAt.Add(-time.Hour)}
				require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{staging}))
				run(t, board)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				production := deployedToProduction
				production.Subject, production.Behind = releaseCommit.Subject, &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				staging.Subject, staging.Behind = candidate.Subject, &pipeline.CommitsBehind{Count: 5, OnBranch: true}
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Deployment{production, staging}, deploymentsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{releaseCI}, runsIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				require.Equal(t, []pipeline.Run{candidateCI}, runsIn(t, opened, paymentsOfOctoOrg, candidate.SHA))
			})
		})

		t.Run("when GitHub refuses a read of a new live commit, the store keeps the deployment as the delivery gives it, the log names the repository, the delivery and the cause, the repository is marked to backfill, and the delivery counts as worked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answer(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "release/1.2"), http.StatusInternalServerError, serverError)
				board := runningBoardWithCommit(t, dataFolder, gitHub, log)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `level=WARN msg="the worker cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment as the delivery gives it, and marks the repository to backfill" repository=octo-org/payments delivery=delivery-1 error="github.com answered 500: Server Error"`)
				withSubject := deployedToProduction
				withSubject.Subject = releaseCommit.Subject
				require.Equal(t, []pipeline.Deployment{withSubject}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a board whose GitHub App is not set up keeps the deployment as the delivery gives it, logs the cause, and marks the repository to backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHubOfTheRelease().httpClient()})
				require.NoError(t, err)
				holdCommit(t, dataFolder)
				delivery := github.Delivery{ID: "delivery-1", Event: "deployment_status", Payload: []byte(recordedPayload(t, "deployment_status_success.json"))}
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))

				run(t, board)

				requireNoDeliveryToWork(t, dataFolder)
				requireLogged(t, log, `repository=octo-org/payments delivery=delivery-1 error="the setup of the GitHub App has not ended"`)
				toRead := deployedToProduction
				toRead.JobToRead = true
				require.Equal(t, []pipeline.Deployment{toRead}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("an error of the store at the mark to backfill after a refusal of GitHub makes the worker try the delivery again, and the repository is marked to backfill when the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answer(commitsBehindRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "release/1.2"), http.StatusInternalServerError, serverError)
				board := boardWithCommit(t, dataFolder, gitHub, log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_backfills BEFORE DELETE ON backfills BEGIN SELECT RAISE(ABORT, 'the store refuses to mark'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_backfills`)
				requireNoDeliveryToWork(t, dataFolder)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		storeErrors := []struct {
			name    string
			refuse  string
			restore string
		}{
			{name: "the read of the repositories", refuse: `ALTER TABLE repositories RENAME TO repositories_aside`, restore: `ALTER TABLE repositories_aside RENAME TO repositories`},
			{name: "the read of the deployments", refuse: `CREATE TRIGGER spoil AFTER INSERT ON deployments BEGIN UPDATE deployments SET status_at = 'the morning of the deploy' WHERE id = NEW.id; END`, restore: `DROP TRIGGER spoil; UPDATE deployments SET status_at = '2026-11-27T03:12:41.000000000Z'`},
			{name: "the keep of the deployment", refuse: `CREATE TRIGGER refuse BEFORE INSERT ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the deployment'); END`, restore: `DROP TRIGGER refuse`},
			{name: "the keep of the commits behind of a new live commit", refuse: `CREATE TRIGGER refuse BEFORE UPDATE OF commits_behind ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the commits behind'); END`, restore: `DROP TRIGGER refuse`},
			{name: "the keep of the deploy job", refuse: `CREATE TRIGGER refuse BEFORE UPDATE OF job_name ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the deploy job'); END`, restore: `DROP TRIGGER refuse`},
			{name: "the read of the live deployments after the keep of the deploy job", refuse: `CREATE TRIGGER spoil AFTER UPDATE OF job_name ON deployments BEGIN UPDATE deployments SET status_at = 'the morning of the deploy' WHERE id = NEW.id; END`, restore: `DROP TRIGGER spoil; UPDATE deployments SET status_at = '2026-11-27T03:12:41.000000000Z'`},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" makes the worker try the delivery again, and the live commit is kept with its commits behind when the store works again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := boardWithCommit(t, dataFolder, gitHubOfTheRelease(), log)
					operator := asOperator(t, dataFolder)
					execute(t, operator, storeError.refuse)
					run(t, board)

					postRecorded(t, board, "delivery-1", "deployment_status", "deployment_status_success.json")

					require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 1 }, 5*time.Second, 10*time.Millisecond)
					execute(t, operator, storeError.restore)
					requireNoDeliveryToWork(t, dataFolder)
					live := deployedToProduction
					live.Subject = releaseCommit.Subject
					live.Behind = &pipeline.CommitsBehind{Count: 2, OnBranch: true}
					require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				})
			})
		}
	})

	t.Run("other deliveries", func(t *testing.T) {
		others := map[string]struct {
			event   string
			payload string
		}{
			"an installation delivery with the action suspend": {event: "installation", payload: recordedPayload(t, "installation_suspend.json")},
			"a ping delivery": {event: "ping", payload: pingPayload},
		}
		for name, other := range others {
			t.Run(name+" changes no repository, and counts as worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					board := runningBoard(t, dataFolder, io.Discard)
					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireAccepted(t, postDelivery(board, "delivery-2", other.event, other.payload, signedWith(webhookSecretOfTheApp, other.payload)))

					requireNoDeliveryToWork(t, dataFolder)
					requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
					require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, dataFolder))
				})
			})
		}

		for _, event := range []string{"installation", "workflow_run", "workflow_job", "push", "pull_request", "deployment_status"} {
			t.Run("a delivery of the event "+event+" that the worker cannot read is logged with its delivery ID, counts as worked, and the next delivery is worked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := runningBoard(t, dataFolder, log)
					cut := `{"action":"created","installation":`

					requireAccepted(t, postDelivery(board, "delivery-cut-short", event, cut, signedWith(webhookSecretOfTheApp, cut)))
					postRecorded(t, board, "delivery-2", "installation", "installation_created.json")

					requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
					requireNoDeliveryToWork(t, dataFolder)
					require.Contains(t, log.String(), "delivery-cut-short")
				})
			})
		}
	})

	t.Run("error of the store", func(t *testing.T) {
		t.Run("the worker tries a delivery again after 1 second, then after twice the last wait, with no other delivery, until the store works again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, refuseInstallations)
				keepWithNoSignal(t, dataFolder, "delivery-1", "installation", "installation_created.json")

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 2 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []string{"1s", "2s"}, waitsAfterErrors(log)[:2])
				times := timesOfErrors(t, log)
				require.InDelta(t, 1.0, times[1].Sub(times[0]).Seconds(), 0.25)
				execute(t, operator, `DROP TRIGGER refuse_installations`)
				opened := storeIn(t, dataFolder)
				require.Never(t, func() bool {
					_, found, err := opened.DeliveryToWork(context.Background())
					return err == nil && !found
				}, 1500*time.Millisecond, 20*time.Millisecond)
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("after the worker works the delivery that failed, the first wait after the next error is 1 second again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, refuseInstallations)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				run(t, board)
				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 2 }, 5*time.Second, 10*time.Millisecond)
				execute(t, operator, `DROP TRIGGER refuse_installations`)
				requireNoDeliveryToWork(t, dataFolder)
				errorsBefore := len(waitsAfterErrors(log))
				execute(t, operator, refuseInstallations)

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_added.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) > errorsBefore }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[errorsBefore])
				execute(t, operator, `DROP TRIGGER refuse_installations`)
				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, ledgerOfOctoOrg, paymentsOfOctoOrg})
			})
		})

		t.Run("after the worker works a delivery, the first wait after the next error is 1 second again, also when the error comes in the same pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				operator := asOperator(t, dataFolder)
				execute(t, operator, refuseInstallations)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				run(t, board)
				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 2 }, 5*time.Second, 10*time.Millisecond)
				swap, err := operator.Begin()
				require.NoError(t, err)
				_, err = swap.Exec(`DROP TRIGGER refuse_installations`)
				require.NoError(t, err)
				_, err = swap.Exec(`CREATE TRIGGER refuse_invoices BEFORE INSERT ON repositories WHEN NEW.id = 718302612 BEGIN SELECT RAISE(ABORT, 'the store refuses invoices'); END`)
				require.NoError(t, err)
				require.NoError(t, swap.Commit())
				errorsBefore := len(waitsAfterErrors(log))

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_added.json")

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) > errorsBefore }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, "1s", waitsAfterErrors(log)[errorsBefore])
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				execute(t, operator, `DROP TRIGGER refuse_invoices`)
				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, ledgerOfOctoOrg, paymentsOfOctoOrg})
			})
		})

		t.Run("after an error of the store at the read of the next delivery, the worker reads again, with no other delivery", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				operator := asOperator(t, dataFolder)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				execute(t, operator, `ALTER TABLE deliveries RENAME TO deliveries_aside`)

				run(t, board)

				require.Eventually(t, func() bool { return len(waitsAfterErrors(log)) >= 2 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []string{"1s", "2s"}, waitsAfterErrors(log)[:2])
				execute(t, operator, `ALTER TABLE deliveries_aside RENAME TO deliveries`)
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				requireNoDeliveryToWork(t, dataFolder)
			})
		})
	})

	t.Run("order", func(t *testing.T) {
		t.Run("the worker works the deliveries one after the other, in the order received", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
				postRecorded(t, board, "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", "installation", "installation_created.json")
				postRecorded(t, board, "c1d2e3f4-cb5e-11f0-8a4b-1c2d3e4f5a6b", "installation_repositories", "installation_repositories_added.json")
				postRecorded(t, board, "a0b1c2d3-cb5e-11f0-b1c2-3d4e5f6a7b8c", "installation", "installation_deleted.json")
				postRecorded(t, board, "0e7d6c5b-cb5e-11f0-9e8f-4a5b6c7d8e9f", "installation_repositories", "installation_repositories_added.json")

				run(t, board)

				requireNoDeliveryToWork(t, dataFolder)
				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg})
			})
		})
	})

	t.Run("new delivery", func(t *testing.T) {
		t.Run("a delivery that comes in while the worker has no work is worked within a few seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireNoDeliveryToWork(t, dataFolder)

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
			})
		})
	})

	t.Run("restart", func(t *testing.T) {
		t.Run("a server that starts on a store with deliveries that were not worked works them in the order received, with no new delivery", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				first := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
				postRecorded(t, first, "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", "installation", "installation_created.json")
				postRecorded(t, first, "c1d2e3f4-cb5e-11f0-8a4b-1c2d3e4f5a6b", "installation_repositories", "installation_repositories_removed.json")
				require.NoError(t, first.Close())

				runningBoard(t, dataFolder, io.Discard)

				requireNoDeliveryToWork(t, dataFolder)
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
			})
		})

		t.Run("after a restart, the deliveries that were not worked before the stop are worked before a delivery that comes in after the restart", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				first := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
				postRecorded(t, first, "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", "installation", "installation_created.json")
				postRecorded(t, first, "c1d2e3f4-cb5e-11f0-8a4b-1c2d3e4f5a6b", "installation_repositories", "installation_repositories_removed.json")
				require.NoError(t, first.Close())
				restarted := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
				postRecorded(t, restarted, "0e7d6c5b-cb5e-11f0-9e8f-4a5b6c7d8e9f", "installation", "installation_deleted.json")

				run(t, restarted)

				requireNoDeliveryToWork(t, dataFolder)
				requireRepositories(t, dataFolder, nil)
			})
		})

		t.Run("a delivery that was worked before a stop is not worked again after the restart, and the installations and the repositories stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				firstLog := &runningLog{}
				first := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), firstLog)
				stopFirst := runUntilStopped(t, first)
				postRecorded(t, first, "delivery-1", "installation", "installation_created.json")
				requireNoDeliveryToWork(t, dataFolder)
				stopFirst()
				require.NoError(t, first.Close())
				require.Contains(t, firstLog.String(), "installation=52817394")
				restartLog := &runningLog{}

				restarted := runningBoard(t, dataFolder, restartLog)

				requireAccepted(t, postDelivery(restarted, "delivery-2", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload)))
				requireNoDeliveryToWork(t, dataFolder)
				require.NotContains(t, restartLog.String(), "installation=52817394")
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, dataFolder))
			})
		})
	})

	t.Run("log", func(t *testing.T) {
		t.Run("names each installation that changed, its account, and the number of repositories that it added and removed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := runningBoard(t, dataFolder, log)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				require.Contains(t, log.String(), "installation=52817394 account=octo-org added=2 removed=0")
				require.Contains(t, log.String(), "installation=52817394 account=octo-org added=0 removed=1")
				require.NotContains(t, log.String(), "level=ERROR")
			})
		})
	})

	t.Run("updates", func(t *testing.T) {
		const paymentsUpdates = "/repositories/octo-org/payments/updates"
		createdAt := fakeClockStart.Add(-time.Hour)

		t.Run("after the worker keeps a workflow_run delivery of a commit that the store holds, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps a workflow_job delivery of a run that the store holds, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps a job that starts to wait for approval, each stream of the repository gets an update before the read of the approvals, and another after the keep of the approvals", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerApprovals(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, 30433642, pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}})
				held := &holdingGitHub{gitHub: gitHub, held: "/pending_deployments", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postJobWith(t, board, "delivery-2", "workflow_job_queued.json", map[string]any{"status": "waiting"})

				within(t, held.arrived)
				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
				time.Sleep(1100 * time.Millisecond)
				releasedAt := time.Now()
				close(held.release)
				for _, stream := range streams {
					requireUpdateWithin(t, stream, releasedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps a job that fails, each stream of the repository gets an update before the read of the error annotations, and another after the keep of the error annotations", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerErrorAnnotations(paymentsOfOctoOrg, tokenOfOctoOrg, 86200950, pipeline.Annotation{Message: "Process completed with exit code 1."})
				held := &holdingGitHub{gitHub: gitHub, held: "/annotations", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postJobWith(t, board, "delivery-2", "workflow_job_completed.json", map[string]any{"conclusion": "failure"})

				within(t, held.arrived)
				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
				time.Sleep(1100 * time.Millisecond)
				releasedAt := time.Now()
				close(held.release)
				for _, stream := range streams {
					requireUpdateWithin(t, stream, releasedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps the commit of a push of one commit to the default branch, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				retryDeclined := pipeline.Commit{SHA: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", Subject: "Retry a declined card once", Author: "Grace Hopper", CommittedAt: time.Now().UTC().Truncate(time.Second).Add(-time.Minute), Parents: []string{addRetryToPayments.SHA}}
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, retryDeclined.SHA, retryDeclined).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA)
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps an open pull request, and after it closes one, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				openedHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				gitHub := gitHubOfPayments().
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, openedHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, openedHead.SHA)
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				openedAt := time.Now()

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				requireUpdateWithin(t, stream, openedAt, time.Second)
				require.Len(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg), 1)
				time.Sleep(1100 * time.Millisecond)
				closedAt := time.Now()

				postRecorded(t, board, "delivery-2", "pull_request", "pull_request_closed_with_no_merge.json")

				requireUpdateWithin(t, stream, closedAt, time.Second)
			})
		})

		t.Run("a delivery that changes nothing sends no update: a run of a commit that the store does not hold, a job of a run that the store does not hold, and a push whose compare lists no commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments().answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"created_at": createdAt.Format(time.RFC3339), "head_sha": "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"})
				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")
				postRecorded(t, board, "delivery-3", "push", "push_to_the_default_branch.json")
				postRun(t, board, "delivery-4", "workflow_run_requested.json", createdAt)

				requireUpdateWithin(t, stream, postedAt, time.Second)
				time.Sleep(1500 * time.Millisecond)
				require.Len(t, updatesAfter(stream, postedAt), 1)
			})
		})

		t.Run("a stream gets the update of a change only after the store keeps the change", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				opened := storeIn(t, dataFolder)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				require.Eventually(t, func() bool { return len(stream.events()) == 1 }, 5*time.Second, 10*time.Millisecond)
				gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
				run(t, board)
				time.Sleep(1100 * time.Millisecond)
				postedAt := time.Now()
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				select {
				case <-gitHub.arrived:
				case <-time.After(5 * time.Second):
					t.Fatal("the worker did not read the jobs of the new run from GitHub")
				}
				holdWriteLock(t, dataFolder, 500*time.Millisecond)

				close(gitHub.release)
				takeLaterRequests(t, gitHub)

				require.Eventually(t, func() bool { return len(updatesAfter(stream, postedAt)) > 0 }, 5*time.Second, time.Millisecond)
				runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
				require.NoError(t, err)
				require.Len(t, runs, 1)
			})
		})

		t.Run("a stream whose page stops reading holds back no other delivery of the worker", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStreamThatStopsReading(board, paymentsUpdates, viewer)
				defer stream.close(t)
				<-stream.waiting

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")
				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_in_progress.json")

				requireNoDeliveryToWork(t, dataFolder)
			})
		})
	})
}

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

func timesOfErrors(t *testing.T, log *runningLog) []time.Time {
	var times []time.Time
	for _, found := range regexp.MustCompile(`time=(\S+) level=ERROR msg="the worker cannot work a delivery, and tries again"`).FindAllStringSubmatch(log.String(), -1) {
		at, err := time.Parse(time.RFC3339Nano, found[1])
		require.NoError(t, err)
		times = append(times, at)
	}
	return times
}

func keepWithNoSignal(t *testing.T, dataFolder, id, event, file string) {
	delivery := github.Delivery{ID: id, Event: event, Payload: []byte(recordedPayload(t, file))}
	require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), delivery, time.Now()))
}

func waitsAfterErrors(log *runningLog) []string {
	var waits []string
	for _, found := range regexp.MustCompile(`tries again" after=(\S+)`).FindAllStringSubmatch(log.String(), -1) {
		waits = append(waits, found[1])
	}
	return waits
}

func runningBoard(t *testing.T, dataFolder string, log io.Writer) *server.Server {
	board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
	run(t, board)
	return board
}

func run(t *testing.T, board *server.Server) {
	t.Cleanup(runUntilStopped(t, board))
}

func runUntilStopped(t *testing.T, board *server.Server) func() {
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- board.Serve(ctx, newMemoryListener()) }()
	return func() {
		stop()
		require.NoError(t, within(t, stopped))
	}
}

type memoryListener struct {
	connections chan net.Conn
	closed      chan struct{}
	close       sync.Once
}

func newMemoryListener() *memoryListener {
	return &memoryListener{connections: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case connection := <-l.connections:
		return connection, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) Close() error {
	l.close.Do(func() { close(l.closed) })
	return nil
}

func (l *memoryListener) Addr() net.Addr {
	return memoryAddress{}
}

type memoryAddress struct{}

func (memoryAddress) Network() string { return "memory" }

func (memoryAddress) String() string { return "memory" }

func recordedPayload(t *testing.T, file string) string {
	payload, err := os.ReadFile(filepath.Join("..", "github", "testdata", file))
	require.NoError(t, err)
	return string(payload)
}

func postRecorded(t *testing.T, board *server.Server, id, event, file string) {
	payload := recordedPayload(t, file)
	requireAccepted(t, postDelivery(board, id, event, payload, signedWith(webhookSecretOfTheApp, payload)))
}

func requireAccepted(t *testing.T, response interface{ Result() *http.Response }) {
	require.Equal(t, http.StatusAccepted, response.Result().StatusCode)
}

func requireRepositories(t *testing.T, dataFolder string, expected []github.Repository) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		repositories, err := opened.Repositories(context.Background())
		return err == nil && assert.ObjectsAreEqual(expected, repositories)
	}, 5*time.Second, 10*time.Millisecond)
	repositories, err := opened.Repositories(context.Background())
	require.NoError(t, err)
	require.Equal(t, expected, repositories)
}

func requireNoDeliveryToWork(t *testing.T, dataFolder string) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		_, found, err := opened.DeliveryToWork(context.Background())
		return err == nil && !found
	}, 5*time.Second, 10*time.Millisecond)
	delivery, found, err := opened.DeliveryToWork(context.Background())
	require.NoError(t, err)
	require.False(t, found, "the store has the delivery %s to work", delivery.ID)
}

func installationsIn(t *testing.T, dataFolder string) map[int64]string {
	rows, err := asOperator(t, dataFolder).Query(`SELECT id, account FROM installations`)
	require.NoError(t, err)
	installations := map[int64]string{}
	for rows.Next() {
		var id int64
		var account string
		require.NoError(t, rows.Scan(&id, &account))
		installations[id] = account
	}
	require.NoError(t, rows.Err())
	return installations
}

// testing/synctest starts the fake clock of each bubble at this time
var fakeClockStart = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

var addRetryToPayments = pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", Author: "Mona Lisa", CommittedAt: fakeClockStart.Add(-38 * time.Hour)}

func boardWithCommit(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) *server.Server {
	board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
	holdCommit(t, dataFolder)
	return board
}

func holdCommit(t *testing.T, dataFolder string) {
	opened := storeIn(t, dataFolder)
	installRepositories(t, opened, paymentsOfOctoOrg)
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, nil, nil))
	require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, []string{addRetryToPayments.SHA}))
}

func runningBoardWithCommit(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) *server.Server {
	board := boardWithCommit(t, dataFolder, gitHub, log)
	run(t, board)
	return board
}

func gitHubOfPayments() *fakeGitHub {
	return newFakeGitHub().
		answerSignIn("a1b2c3", "ghu_octocat", "octocat").
		answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"installations":[{"id":52817394}]}`).
		answer("GET https://api.github.com/user/installations/52817394/repositories?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"repositories":[{"id":718302541,"name":"payments","full_name":"octo-org/payments","owner":{"login":"octo-org"}}]}`).
		answerInstallationToken(52817394, tokenOfOctoOrg).
		answerRateLimit(tokenOfOctoOrg, 5000, 5000, time.Now().Add(time.Hour)).
		answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)
}

func postRun(t *testing.T, board *server.Server, id, file string, createdAt time.Time) {
	postRunWith(t, board, id, file, map[string]any{"created_at": createdAt.UTC().Format(time.RFC3339)})
}

func postRunWith(t *testing.T, board *server.Server, id, file string, fields map[string]any) {
	body := runPayload(t, file, fields)
	requireAccepted(t, postDelivery(board, id, "workflow_run", body, signedWith(webhookSecretOfTheApp, body)))
}

func runPayload(t *testing.T, file string, fields map[string]any) string {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	maps.Copy(payload["workflow_run"].(map[string]any), fields)
	return mustJSON(payload)
}

func postRunOf(t *testing.T, board *server.Server, id string, repository github.Repository, fields map[string]any) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, "workflow_run_requested.json")), &payload))
	maps.Copy(payload["workflow_run"].(map[string]any), fields)
	payload["repository"] = map[string]any{"id": repository.ID, "name": repository.Name, "full_name": repository.FullName(), "owner": map[string]any{"login": repository.Owner}}
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "workflow_run", body, signedWith(webhookSecretOfTheApp, body)))
}

func postJobWith(t *testing.T, board *server.Server, id, file string, fields map[string]any) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	maps.Copy(payload["workflow_job"].(map[string]any), fields)
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "workflow_job", body, signedWith(webhookSecretOfTheApp, body)))
}

func postDeploymentStatusWith(t *testing.T, board *server.Server, id string, fields map[string]any) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, "deployment_status_success.json")), &payload))
	maps.Copy(payload["deployment_status"].(map[string]any), fields)
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "deployment_status", body, signedWith(webhookSecretOfTheApp, body)))
}

func postPushTo(t *testing.T, board *server.Server, id, file, ref string) {
	postPushWith(t, board, id, file, map[string]any{"ref": ref})
}

func postPushWith(t *testing.T, board *server.Server, id, file string, fields map[string]any) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	maps.Copy(payload, fields)
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "push", body, signedWith(webhookSecretOfTheApp, body)))
}

func postPullRequestWith(t *testing.T, board *server.Server, id, file string, set func(payload map[string]any)) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	set(payload)
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "pull_request", body, signedWith(webhookSecretOfTheApp, body)))
}

func requirePullRequests(t *testing.T, dataFolder string, expected []pipeline.PullRequest) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		pullRequests, err := opened.PullRequests(context.Background(), paymentsOfOctoOrg.ID)
		return err == nil && assert.ObjectsAreEqual(expected, pullRequests)
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, expected, pullRequestsIn(t, opened, paymentsOfOctoOrg))
}

func requestsOf(gitHub *fakeGitHub, part string) []string {
	var found []string
	for _, request := range gitHub.requests() {
		if strings.Contains(request, part) {
			found = append(found, request)
		}
	}
	return found
}

func recordedCI(createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           30433642,
		RunName:      "Add a retry to the payment client",
		WorkflowName: "CI",
		WorkflowPath: ".github/workflows/ci.yml",
		Event:        "push",
		HeadBranch:   "main",
		Actor:        "mona",
		Status:       "queued",
		Attempt:      1,
		URL:          "https://github.com/octo-org/payments/actions/runs/30433642",
		CreatedAt:    createdAt,
		StartedAt:    time.Date(2026, 11, 26, 10, 2, 11, 0, time.UTC),
	}
}

func completedCI(createdAt time.Time) pipeline.Run {
	completed := recordedCI(createdAt)
	completed.Status = "completed"
	completed.Conclusion = "success"
	completed.EndedAt = time.Date(2026, 11, 26, 10, 8, 47, 0, time.UTC)
	return completed
}

func completedBuild() pipeline.Job {
	return pipeline.Job{
		ID:         86200950,
		Name:       "build",
		Status:     "completed",
		Conclusion: "success",
		CreatedAt:  time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC),
		StartedAt:  time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC),
		EndedAt:    time.Date(2026, 11, 26, 10, 8, 41, 0, time.UTC),
		StepCount:  2,
	}
}

func requireRuns(t *testing.T, dataFolder string, expected []pipeline.Run) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
		return err == nil && assert.ObjectsAreEqual(expected, runs)
	}, 5*time.Second, 10*time.Millisecond)
	runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
	require.NoError(t, err)
	require.Equal(t, expected, runs)
}

func requireCommits(t *testing.T, dataFolder string, expected []pipeline.Commit) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		commits, err := opened.Commits(context.Background(), paymentsOfOctoOrg.ID, math.MaxInt)
		return err == nil && assert.ObjectsAreEqual(expected, commits)
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, expected, commitsIn(t, opened, paymentsOfOctoOrg))
}

func rowsIn(t *testing.T, dataFolder, table string) int {
	var rows int
	require.NoError(t, asOperator(t, dataFolder).QueryRow(`SELECT count(*) FROM `+table).Scan(&rows))
	return rows
}

func storeIn(t *testing.T, dataFolder string) *store.Store {
	opened, err := store.Open(context.Background(), filepath.Join(dataFolder, "board.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}

func newestCommitsBehindIn(t *testing.T, opened *store.Store, repository github.Repository, deploymentID int64) []pipeline.Commit {
	behind, err := opened.CommitsBehind(context.Background(), repository.ID, deploymentID)
	require.NoError(t, err)
	return behind.NewestCommits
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

func scriptPathOf(t *testing.T, page, file string) string {
	for _, found := range regexp.MustCompile(`<script src="([^"]*)" defer></script>`).FindAllStringSubmatch(page, -1) {
		if strings.HasSuffix(found[1], "/"+file) {
			return found[1]
		}
	}
	require.Fail(t, "the page loads no script "+file, page)
	return ""
}

func boardWithPayments(t *testing.T, dataFolder string) (*server.Server, *http.Cookie) {
	gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
	board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
	installRepositories(t, storeIn(t, dataFolder), github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"})
	return board, signIn(t, board, "a1b2c3")
}

func iconsByText(page string) map[string]string {
	icons := map[string]string{}
	for _, shown := range regexp.MustCompile(`aria-label="([^"]*)"[^>]*><svg [^>]*><use href="#ic-([a-z-]+)"/>`).FindAllStringSubmatch(page, -1) {
		icons[shown[1]] = shown[2]
	}
	return icons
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

func textOf(page string) string {
	withoutStyle := regexp.MustCompile(`(?s)<style>.*?</style>`).ReplaceAllString(page, " ")
	withoutTags := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(withoutStyle, " ")
	return strings.Join(strings.Fields(html.UnescapeString(withoutTags)), " ")
}

func rowsOf(page string) string {
	rows := regexp.MustCompile(`(?s)<aside class="commits"[^>]*>(.*?)</aside>`).FindStringSubmatch(page)
	if rows == nil {
		return ""
	}
	return rows[1]
}

func graphOf(page string) string {
	return regexp.MustCompile(`(?s)<svg class="graph".*?</svg>`).FindString(page)
}

func titlesOf(part string) []string {
	var titles []string
	for _, title := range regexp.MustCompile(`<title>([^<]*)</title>`).FindAllStringSubmatch(part, -1) {
		titles = append(titles, strings.Split(html.UnescapeString(title[1]), "\n")...)
	}
	return titles
}

func requestCount(gitHub *fakeGitHub, request string) int {
	count := 0
	for _, sent := range gitHub.requests() {
		if sent == request {
			count++
		}
	}
	return count
}

func requireInOrder(t *testing.T, page string, texts ...string) {
	t.Helper()
	rest := page
	for _, text := range texts {
		found := strings.Index(rest, text)
		require.GreaterOrEqual(t, found, 0, "%q is not after the text before it in the page", text)
		rest = rest[found+len(text):]
	}
}

func updatesAfter(stream *streamRecorder, after time.Time) []time.Time {
	var times []time.Time
	for _, line := range stream.lines() {
		if strings.HasPrefix(line.text, "event: update") && !line.at.Before(after) {
			times = append(times, line.at)
		}
	}
	return times
}

func waitOneSecondAfterTheFirstUpdate(t *testing.T, streams ...*streamRecorder) {
	for _, stream := range streams {
		require.Eventually(t, func() bool { return len(stream.events()) > 0 }, 5*time.Second, 10*time.Millisecond)
	}
	time.Sleep(1100 * time.Millisecond)
}

func requireUpdateWithin(t *testing.T, stream *streamRecorder, after time.Time, longest time.Duration) {
	require.Eventually(t, func() bool { return len(updatesAfter(stream, after)) > 0 }, 5*time.Second, 10*time.Millisecond)
	require.LessOrEqual(t, updatesAfter(stream, after)[0].Sub(after), longest)
}

const serverWriteTimeout = 60 * time.Second

type streamLine struct {
	at   time.Time
	text string
}

type streamRecorder struct {
	header http.Header
	cancel context.CancelFunc
	done   chan struct{}

	reading chan struct{}
	waiting chan struct{}

	mu            sync.Mutex
	code          int
	written       []streamLine
	closed        bool
	readsAgain    bool
	writeDeadline time.Time
}

func openStream(board *server.Server, path string, signIn *http.Cookie) *streamRecorder {
	return openStreamWith(board, path, signIn, nil)
}

func openStreamWith(board *server.Server, path string, signIn *http.Cookie, reading chan struct{}) *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("Accept", "text/event-stream")
	if signIn != nil {
		request.AddCookie(signIn)
	}
	stream := &streamRecorder{header: http.Header{}, cancel: cancel, done: make(chan struct{}), reading: reading, waiting: make(chan struct{}, 1), writeDeadline: time.Now().Add(serverWriteTimeout)}
	go func() {
		defer close(stream.done)
		board.ServeHTTP(stream, request)
	}()
	return stream
}

func (s *streamRecorder) Header() http.Header {
	return s.header
}

func (s *streamRecorder) WriteHeader(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == 0 {
		s.code = code
	}
}

func (s *streamRecorder) Write(text []byte) (int, error) {
	if s.reading != nil {
		select {
		case s.waiting <- struct{}{}:
		default:
		}
		<-s.reading
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("the page closed the stream")
	}
	if !time.Now().Before(s.writeDeadline) {
		return 0, os.ErrDeadlineExceeded
	}
	if s.code == 0 {
		s.code = http.StatusOK
	}
	s.written = append(s.written, streamLine{at: time.Now(), text: string(text)})
	return len(text), nil
}

func (s *streamRecorder) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeDeadline = deadline
	return nil
}

func (s *streamRecorder) FlushError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("the page closed the stream")
	}
	return nil
}

func (s *streamRecorder) stop() {
	s.readAgain()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
}

func (s *streamRecorder) readAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reading != nil && !s.readsAgain {
		close(s.reading)
		s.readsAgain = true
	}
}

func (s *streamRecorder) text() string {
	var text strings.Builder
	for _, line := range s.lines() {
		text.WriteString(line.text)
	}
	return text.String()
}

func (s *streamRecorder) status() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

func (s *streamRecorder) lines() []streamLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]streamLine(nil), s.written...)
}

func (s *streamRecorder) events() []string {
	var events []string
	for _, line := range s.lines() {
		if strings.HasPrefix(line.text, "event:") {
			events = append(events, line.text)
		}
	}
	return events
}

func (s *streamRecorder) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *streamRecorder) close(t *testing.T) {
	s.stop()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after its request ended")
	}
}

func holdWriteLock(t *testing.T, dataFolder string, hold time.Duration) {
	operator, err := asOperator(t, dataFolder).Conn(context.Background())
	require.NoError(t, err)
	_, err = operator.ExecContext(context.Background(), "BEGIN IMMEDIATE")
	require.NoError(t, err)
	released := make(chan struct{})
	t.Cleanup(func() { <-released })
	go func() {
		defer close(released)
		time.Sleep(hold)
		_, _ = operator.ExecContext(context.Background(), "COMMIT")
		_ = operator.Close()
	}()
}

func scriptPathOfTheBoard(t *testing.T, file string) string {
	board, viewer := boardWithPayments(t, t.TempDir())
	return scriptPathOf(t, getAs(board, "/repositories/octo-org/payments", viewer).Body.String(), file)
}

func (l *memoryListener) client(t *testing.T) *http.Client {
	transport := &http.Transport{DialContext: l.dial}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func openStreamAt(t *testing.T, page *http.Client, path string, signIn *http.Cookie) *bufio.Reader {
	request, err := http.NewRequest(http.MethodGet, "http://board.example.com"+path, nil)
	require.NoError(t, err)
	request.Header.Set("Accept", "text/event-stream")
	request.AddCookie(signIn)
	response, err := page.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	stream := bufio.NewReader(response.Body)
	first, err := stream.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "event: update\n", first)
	return stream
}

func takeLaterRequests(t *testing.T, gitHub *fakeGitHub) {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-gitHub.arrived:
			case <-done:
				return
			}
		}
	}()
}

func closeStreams(t *testing.T, streams []*streamRecorder) {
	for _, stream := range streams {
		stream.close(t)
	}
}

func openStreamThatStopsReading(board *server.Server, path string, signIn *http.Cookie) *streamRecorder {
	return openStreamWith(board, path, signIn, make(chan struct{}))
}

func (l *memoryListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	board, page := net.Pipe()
	select {
	case l.connections <- board:
		return page, nil
	case <-l.closed:
		return nil, errors.New("the board does not listen")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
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

type follow struct {
	extension string
	stream    string
	fetch     string
	trigger   string
	sync      string
	swap      string
	parts     string
}
