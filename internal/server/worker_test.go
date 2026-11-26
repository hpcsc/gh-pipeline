//go:build unit

package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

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
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)

			postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

			requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
		})

		t.Run("an installation delivery with the action deleted removes the repositories of the installation", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)
			postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
			requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

			postRecorded(t, board, "delivery-2", "installation", "installation_deleted.json")

			requireRepositories(t, dataFolder, nil)
		})

		t.Run("an installation_repositories delivery with the action added keeps the repositories that it adds, and the others stay", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)
			postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

			postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_added.json")

			requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, ledgerOfOctoOrg, paymentsOfOctoOrg})
		})

		t.Run("an installation_repositories delivery with the action added for an installation that the store does not hold keeps the installation, with its account, and the repositories that it adds", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)

			postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_added.json")

			requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg})
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, dataFolder))
		})

		t.Run("an installation_repositories delivery with the action removed removes the repositories that it removes, and the others stay", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)
			postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
			requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

			postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

			requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
		})
	})

	t.Run("workflow_run", func(t *testing.T) {
		t.Run("a workflow_run delivery of a commit that the store holds keeps the run within a few seconds, and the page of the commit shows its box with the icon of its state", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)
			createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

			postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

			requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
			page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA, signIn(t, board, "a1b2c3"))
			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, titlesOf(graphOf(page.Body.String())), "CI: queued")
		})

		t.Run("deliveries of one run that come out of order end at the newest state", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)
			createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)

			postRun(t, board, "delivery-1", "workflow_run_completed.json", createdAt)
			postRun(t, board, "delivery-2", "workflow_run_requested.json", createdAt)
			postRun(t, board, "delivery-3", "workflow_run_in_progress.json", createdAt)

			requireNoDeliveryToWork(t, dataFolder)
			requireRuns(t, dataFolder, []pipeline.Run{completedCI(createdAt)})
		})

		t.Run("deliveries of one run that come out of order end at the newest state, also with a restart of the server between them", func(t *testing.T) {
			dataFolder := t.TempDir()
			first := boardWithCommit(t, dataFolder, io.Discard)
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

		t.Run("a delivery that the worker works again after a stop that came before it marked the delivery worked leaves the same run", func(t *testing.T) {
			dataFolder := t.TempDir()
			first := boardWithCommit(t, dataFolder, io.Discard)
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

		t.Run("a delivery of a commit that the store does not hold changes nothing, and counts as worked", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)
			installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)

			postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))

			requireNoDeliveryToWork(t, dataFolder)
			require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
		})

		t.Run("a run that GitHub created before the days to keep runs changes nothing, and counts as worked, as the backfill keeps none", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)

			postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-91*24*time.Hour))

			requireNoDeliveryToWork(t, dataFolder)
			require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
		})

		t.Run("an error of the store makes the worker try the delivery again after 1 second, and the run is kept when the store works again", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			board := boardWithCommit(t, dataFolder, log)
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

	t.Run("workflow_job", func(t *testing.T) {
		t.Run("a workflow_job delivery of a run that the store holds adds the job, and the page of the commit shows it with the icon of its state", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)
			createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
			postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

			postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

			requested := recordedCI(createdAt)
			requested.Jobs = []pipeline.Job{{ID: 86200950, Name: "build", Status: "queued", StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)}}
			requireRuns(t, dataFolder, []pipeline.Run{requested})
			page := getAs(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA, signIn(t, board, "a1b2c3"))
			require.Contains(t, titlesOf(graphOf(page.Body.String())), "build: queued")
		})

		t.Run("a workflow_job delivery changes the state of a job that the store holds, and the page shows its new icon", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)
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

		t.Run("deliveries of one job that come out of order end at the newest state", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)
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

		t.Run("a workflow_job delivery of a run that the store does not hold changes nothing, and counts as worked", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoardWithCommit(t, dataFolder, io.Discard)

			postRecorded(t, board, "delivery-1", "workflow_job", "workflow_job_queued.json")

			requireNoDeliveryToWork(t, dataFolder)
			require.Equal(t, 0, rowsIn(t, dataFolder, "jobs"))
		})

		t.Run("an error of the store makes the worker try the delivery again after 1 second, and the job is kept when the store works again", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			board := boardWithCommit(t, dataFolder, log)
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

	t.Run("other deliveries", func(t *testing.T) {
		others := map[string]struct {
			event   string
			payload string
		}{
			"an installation delivery with the action suspend": {event: "installation", payload: recordedPayload(t, "installation_suspend.json")},
			"a ping delivery":         {event: "ping", payload: pingPayload},
			"a workflow_run delivery": {event: "workflow_run", payload: `{"action":"completed","workflow_run":{"id":30433642,"head_sha":"6dcb09b5b57875f334f61aebed695e2e4193db5e"}}`},
		}
		for name, other := range others {
			t.Run(name+" changes no repository, and counts as worked", func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoard(t, dataFolder, io.Discard)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireAccepted(t, postDelivery(board, "delivery-2", other.event, other.payload, signedWith(webhookSecretOfTheApp, other.payload)))

				requireNoDeliveryToWork(t, dataFolder)
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, dataFolder))
			})
		}

		for _, event := range []string{"installation", "workflow_run", "workflow_job"} {
			t.Run("an "+event+" delivery that the worker cannot read is logged with its delivery ID, counts as worked, and the next delivery is worked", func(t *testing.T) {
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
		}
	})

	t.Run("error of the store", func(t *testing.T) {
		t.Run("the worker tries a delivery again after 1 second, then after twice the last wait, with no other delivery, until the store works again", func(t *testing.T) {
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

		t.Run("after the worker works the delivery that failed, the first wait after the next error is 1 second again", func(t *testing.T) {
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

		t.Run("after the worker works a delivery, the first wait after the next error is 1 second again, also when the error comes in the same pass", func(t *testing.T) {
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

		t.Run("after an error of the store at the read of the next delivery, the worker reads again, with no other delivery", func(t *testing.T) {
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

	t.Run("order", func(t *testing.T) {
		t.Run("the worker works the deliveries one after the other, in the order received", func(t *testing.T) {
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

	t.Run("new delivery", func(t *testing.T) {
		t.Run("a delivery that comes in while the worker has no work is worked within a few seconds", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := runningBoard(t, dataFolder, io.Discard)
			postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
			requireNoDeliveryToWork(t, dataFolder)

			postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

			requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
		})
	})

	t.Run("restart", func(t *testing.T) {
		t.Run("a server that starts on a store with deliveries that were not worked works them in the order received, with no new delivery", func(t *testing.T) {
			dataFolder := t.TempDir()
			first := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			postRecorded(t, first, "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", "installation", "installation_created.json")
			postRecorded(t, first, "c1d2e3f4-cb5e-11f0-8a4b-1c2d3e4f5a6b", "installation_repositories", "installation_repositories_removed.json")
			require.NoError(t, first.Close())

			runningBoard(t, dataFolder, io.Discard)

			requireNoDeliveryToWork(t, dataFolder)
			requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
		})

		t.Run("after a restart, the deliveries that were not worked before the stop are worked before a delivery that comes in after the restart", func(t *testing.T) {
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

		t.Run("a delivery that was worked before a stop is not worked again after the restart, and the installations and the repositories stay", func(t *testing.T) {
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

	t.Run("log", func(t *testing.T) {
		t.Run("names each installation that changed, its account, and the number of repositories that it added and removed", func(t *testing.T) {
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
	go func() { stopped <- board.Run(ctx) }()
	return func() {
		stop()
		require.NoError(t, within(t, stopped))
	}
}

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

var addRetryToPayments = pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", Author: "Mona Lisa", CommittedAt: time.Date(2026, 11, 26, 10, 1, 58, 0, time.UTC)}

func boardWithCommit(t *testing.T, dataFolder string, log io.Writer) *server.Server {
	board := boardAfterSetupWith(t, dataFolder, viewerOfPayments(), log)
	opened := storeIn(t, dataFolder)
	installRepositories(t, opened, paymentsOfOctoOrg)
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, nil, nil))
	return board
}

func runningBoardWithCommit(t *testing.T, dataFolder string, log io.Writer) *server.Server {
	board := boardWithCommit(t, dataFolder, log)
	run(t, board)
	return board
}

func viewerOfPayments() *fakeGitHub {
	return newFakeGitHub().
		answerSignIn("a1b2c3", "ghu_octocat", "octocat").
		answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"installations":[{"id":52817394}]}`).
		answer("GET https://api.github.com/user/installations/52817394/repositories?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"repositories":[{"id":718302541,"name":"payments","full_name":"octo-org/payments","owner":{"login":"octo-org"}}]}`)
}

func postRun(t *testing.T, board *server.Server, id, file string, createdAt time.Time) {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	payload["workflow_run"].(map[string]any)["created_at"] = createdAt.UTC().Format(time.RFC3339)
	body := mustJSON(payload)
	requireAccepted(t, postDelivery(board, id, "workflow_run", body, signedWith(webhookSecretOfTheApp, body)))
}

func recordedCI(createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           30433642,
		WorkflowName: "CI",
		WorkflowPath: ".github/workflows/ci.yml",
		Event:        "push",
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
		StartedAt:  time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC),
		EndedAt:    time.Date(2026, 11, 26, 10, 8, 41, 0, time.UTC),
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
