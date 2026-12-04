//go:build unit

package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/require"
)

func TestStore(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		t.Run("the store and the files that SQLite adds beside it, in WAL mode, can be opened only by the user of the server", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")

			openStore(t, path)

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, path))
		})

		t.Run("the first open creates the tables of installations, repositories, deliveries, commits, runs, jobs, the error annotations of jobs, approvals, pull requests, workflow files, deployments, the newest commits behind of deployments, backfills, branches, the commits of branches and the opened commits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")

			openStore(t, path)

			var tables []string
			rows, err := asOperator(t, path).Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
			require.NoError(t, err)
			for rows.Next() {
				var table string
				require.NoError(t, rows.Scan(&table))
				tables = append(tables, table)
			}
			require.NoError(t, rows.Err())
			require.Equal(t, []string{"approvals", "backfills", "branch_commits", "branches", "commits", "deliveries", "deployments", "installations", "job_annotations", "jobs", "newest_commits_behind", "opened_commits", "pull_requests", "repositories", "runs", "workflow_files"}, tables)
		})

		t.Run("a commit of a branch goes with its commit and with its branch, and a commit can be a commit of two branches once each", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, nil, nil))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			}))
			operator := asOperator(t, path)
			_, err := operator.Exec(`PRAGMA foreign_keys = ON;
				INSERT INTO branch_commits (repository_id, branch, sha) VALUES
					(718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'),
					(718302541, 'hotfix', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'),
					(718302541, 'hotfix', '7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b')`)
			require.NoError(t, err)
			_, err = operator.Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'hotfix', '7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b')`)
			require.ErrorContains(t, err, "UNIQUE constraint failed")

			_, err = operator.Exec(`PRAGMA foreign_keys = ON; DELETE FROM commits WHERE sha = '7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b'; DELETE FROM branches WHERE name = 'release/1.2'`)

			require.NoError(t, err)
			require.Equal(t, 1, rowsIn(t, path, "branch_commits"))
		})

		t.Run("a store of the current version keeps every row at open, also its commits, runs with their approvals, the failed steps of their jobs and the error annotations of their jobs, workflow files, pull requests, deployments with their commits behind and their newest commits behind, deployed commits and deploy jobs, backfills, branches and opened commits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			production := pipeline.Approval{
				Environment: "production",
				Reviewers:   []pipeline.Reviewer{{Name: "octocat"}, {Name: "Release Managers", Team: true}},
				Review:      &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)},
			}
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production}))
			failedStaging := deployRun().Jobs[1]
			failedStaging.Status, failedStaging.Conclusion, failedStaging.EndedAt = "completed", "failure", time.Date(2026, 11, 20, 9, 36, 40, 0, time.UTC)
			failedStaging.FailedStep, failedStaging.StepCount = pipeline.Step{Number: 4, Name: "Run ./deploy staging"}, 6
			_, err = first.KeepJob(context.Background(), deployRun().ID, 2, failedStaging)
			require.NoError(t, err)
			stagingAnnotations := pipeline.JobAnnotations{
				JobID:       failedStaging.ID,
				Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}},
				More:        2,
			}
			require.NoError(t, first.KeepAnnotations(context.Background(), stagingAnnotations))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{ciRun()}, nil))
			invoicesToWorkers := workersDeployment(1810, 86210001)
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, releaseDeployment, invoicesToWorkers}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			keepDeployedCommit(t, first, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
			require.NoError(t, first.KeepDeployJob(context.Background(), payments.ID, invoicesToWorkers.ID, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			release := pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release}))
			keepOpenedCommit(t, first, payments.ID, oldCommit)
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())

			opened := openStore(t, path)

			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, "main", defaultBranchIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Branch{release}, otherBranchesIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			withApproval := deployRun()
			withApproval.Approvals = []pipeline.Approval{production}
			withApproval.Jobs[1] = failedStaging
			withApproval.JobAnnotations = []pipeline.JobAnnotations{stagingAnnotations}
			require.Equal(t, []pipeline.Run{withApproval}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Deployment{
				withMatrixValues(withSubject(invoicesToWorkers, retryCommit.Subject), "invoices"),
				withSubject(withBehind(productionDeployment, pipeline.CommitsBehind{Count: 3, OnBranch: true}), retryCommit.Subject),
				withSubject(releaseDeployment, releaseCommit.Subject),
			}, deploymentsIn(t, opened, payments.ID))
			require.Equal(t, newestCommitsBehindProduction, newestCommitsBehindIn(t, opened, payments.ID, productionDeployment.ID))
			require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, []store.OpenedCommitToBackfill{{Repository: payments, SHA: oldCommit.SHA}}, openedCommitsToBackfillIn(t, opened))
			require.Equal(t, []github.Repository{ledger}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store with the tables of the server before the version of its tables opens with its installations, repositories and deliveries as they were, no commit, run, job or backfill, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			makeStoreWithoutVersion(t, path)

			opened := openStore(t, path)

			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Equal(t, []keptDelivery{
				{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "installation", Payload: `{"action":"created"}`, ReceivedAt: "2026-11-25T09:41:07.000000000Z"},
			}, keptDeliveries(t, path))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 1, before the pull requests, opens with its installations, repositories and deliveries as they were, no commit, run, job, pull request or backfill, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			makeStoreOfVersion1(t, path)

			opened := openStore(t, path)

			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Equal(t, []keptDelivery{
				{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "installation", Payload: `{"action":"created"}`, ReceivedAt: "2026-11-25T09:41:07.000000000Z"},
			}, keptDeliveries(t, path))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Empty(t, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of an earlier version that holds pull requests opens with none, because the rebuild drops the table of pull requests too", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments)
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 1`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Empty(t, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []github.Repository{payments}, repositoriesIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 2, before the workflow files, opens with no workflow file, its installations and repositories as they were, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 2`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, []github.Repository{payments}, repositoriesIn(t, opened))
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 3, before the deployments, opens with no deployment, no commit, run or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, because the rebuild drops the table of deployments too", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 3`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, 0, rowsIn(t, path, "deployments"))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 4, before the commits behind, opens with no deployment, no commit, run or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the commits of the live deployments", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, releaseDeployment}))
			keepDeployedCommit(t, first, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 4`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, 0, rowsIn(t, path, "deployments"))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 5, before the deploy jobs, opens with no deployment, no commit, run, workflow file or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the deploy job of each deployment", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, releaseDeployment}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 5`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, 0, rowsIn(t, path, "deployments"))
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 6, before the run names, opens with no commit, run, job, workflow file, deployment or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the run name of each run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 6`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			require.Equal(t, 0, rowsIn(t, path, "deployments"))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 7, before the branches, opens with no commit, run, job, workflow file, pull request, deployment, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the branches of each repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 7`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"workflow_files": 0, "pull_requests": 0, "deployments": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"workflow_files": rowsIn(t, path, "workflow_files"),
				"pull_requests":  rowsIn(t, path, "pull_requests"),
				"deployments":    rowsIn(t, path, "deployments"),
				"branches":       rowsIn(t, path, "branches"),
				"branch_commits": rowsIn(t, path, "branch_commits"),
				"backfills":      rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 8, before the creation time of jobs, opens with no commit, run, job, workflow file, pull request, deployment, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the creation time of each job", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 8`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"workflow_files": 0, "pull_requests": 0, "deployments": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"workflow_files": rowsIn(t, path, "workflow_files"),
				"pull_requests":  rowsIn(t, path, "pull_requests"),
				"deployments":    rowsIn(t, path, "deployments"),
				"branches":       rowsIn(t, path, "branches"),
				"branch_commits": rowsIn(t, path, "branch_commits"),
				"backfills":      rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 9, before the approvals, opens with no commit, run, job, approval, workflow file, pull request, deployment, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 9`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"approvals":      rowsIn(t, path, "approvals"),
				"workflow_files": rowsIn(t, path, "workflow_files"),
				"pull_requests":  rowsIn(t, path, "pull_requests"),
				"deployments":    rowsIn(t, path, "deployments"),
				"branches":       rowsIn(t, path, "branches"),
				"branch_commits": rowsIn(t, path, "branch_commits"),
				"backfills":      rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 10, before the newest commits behind, opens with no commit, run, job, approval, workflow file, pull request, deployment, newest commit behind, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the newest commits behind of each live deployment", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 10`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "newest_commits_behind": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"approvals":             rowsIn(t, path, "approvals"),
				"workflow_files":        rowsIn(t, path, "workflow_files"),
				"pull_requests":         rowsIn(t, path, "pull_requests"),
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				"branches":              rowsIn(t, path, "branches"),
				"branch_commits":        rowsIn(t, path, "branch_commits"),
				"backfills":             rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 11, before the failed steps of jobs, opens with no commit, run, job, approval, workflow file, pull request, deployment, newest commit behind, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the failed step and the count of steps of each job", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 11`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "newest_commits_behind": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"approvals":             rowsIn(t, path, "approvals"),
				"workflow_files":        rowsIn(t, path, "workflow_files"),
				"pull_requests":         rowsIn(t, path, "pull_requests"),
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				"branches":              rowsIn(t, path, "branches"),
				"branch_commits":        rowsIn(t, path, "branch_commits"),
				"backfills":             rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 12, before the head branches of runs, opens with no commit, run, job, approval, workflow file, pull request, deployment, newest commit behind, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill, so that the backfill reads the head branch of each run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 12`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "newest_commits_behind": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"approvals":             rowsIn(t, path, "approvals"),
				"workflow_files":        rowsIn(t, path, "workflow_files"),
				"pull_requests":         rowsIn(t, path, "pull_requests"),
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				"branches":              rowsIn(t, path, "branches"),
				"branch_commits":        rowsIn(t, path, "branch_commits"),
				"backfills":             rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 13, before the error annotations of jobs, opens with no commit, run, job, error annotation, approval, workflow file, pull request, deployment, newest commit behind, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRunWithFailedJobs()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 13`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"job_annotations": 0, "approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "newest_commits_behind": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"job_annotations":       rowsIn(t, path, "job_annotations"),
				"approvals":             rowsIn(t, path, "approvals"),
				"workflow_files":        rowsIn(t, path, "workflow_files"),
				"pull_requests":         rowsIn(t, path, "pull_requests"),
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				"branches":              rowsIn(t, path, "branches"),
				"branch_commits":        rowsIn(t, path, "branch_commits"),
				"backfills":             rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 14, before the opened commits, opens with no commit, run, job, opened commit, error annotation, approval, workflow file, pull request, deployment, newest commit behind, branch, commit of a branch or backfill, its installations, repositories and deliveries as they were, and every repository to backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRunWithFailedJobs()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, first.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}}}))
			require.NoError(t, first.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}))
			require.NoError(t, first.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, first.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, first.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, first.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, first.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			keepOpenedCommit(t, first, payments.ID, oldCommit)
			require.NoError(t, first.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{releaseRun()}, nil))
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (718302541, 'release/1.2', '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b'); PRAGMA user_version = 14`)
			require.NoError(t, err)

			opened := openStore(t, path)

			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, map[string]int{"opened_commits": 0, "job_annotations": 0, "approvals": 0, "workflow_files": 0, "pull_requests": 0, "deployments": 0, "newest_commits_behind": 0, "branches": 0, "branch_commits": 0, "backfills": 0}, map[string]int{
				"opened_commits":        rowsIn(t, path, "opened_commits"),
				"job_annotations":       rowsIn(t, path, "job_annotations"),
				"approvals":             rowsIn(t, path, "approvals"),
				"workflow_files":        rowsIn(t, path, "workflow_files"),
				"pull_requests":         rowsIn(t, path, "pull_requests"),
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				"branches":              rowsIn(t, path, "branches"),
				"branch_commits":        rowsIn(t, path, "branch_commits"),
				"backfills":             rowsIn(t, path, "backfills"),
			})
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
			require.Len(t, keptDeliveries(t, path), 1)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
			require.Equal(t, 15, versionOf(t, path))
		})

		t.Run("a store of version 1 keeps a pull request with its head commit and its runs after the open", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			makeStoreOfVersion1(t, path)
			opened := openStore(t, path)

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("a store with the tables of the server before the version of its tables keeps a commit with its author, its time and its parents after the open", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			makeStoreWithoutVersion(t, path)
			opened := openStore(t, path)

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("an open of a store whose tables need a rebuild waits while another connection holds the write lock of the store, and then rebuilds them", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			makeStoreWithoutVersion(t, path)
			writer, err := asOperator(t, path).Conn(context.Background())
			require.NoError(t, err)
			t.Cleanup(func() { _ = writer.Close() })
			_, err = writer.ExecContext(context.Background(), `BEGIN IMMEDIATE`)
			require.NoError(t, err)
			_, err = writer.ExecContext(context.Background(), `INSERT INTO installations (id, account) VALUES (61029384, 'octocat')`)
			require.NoError(t, err)
			committed := make(chan error, 1)
			go func() {
				time.Sleep(300 * time.Millisecond)
				_, err := writer.ExecContext(context.Background(), `COMMIT`)
				committed <- err
			}()

			opened, err := store.Open(context.Background(), path)

			require.NoError(t, err)
			t.Cleanup(func() { _ = opened.Close() })
			require.NoError(t, <-committed)
			require.Equal(t, map[int64]string{52817394: "octo-org", 61029384: "octocat"}, installationsIn(t, path))
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store whose version is above the version of the server is refused with a message that names the file, and the open changes nothing in it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, first.Close())
			_, err = asOperator(t, path).Exec(`PRAGMA user_version = 16`)
			require.NoError(t, err)
			tables := tablesOf(t, path)

			_, err = store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
			require.ErrorContains(t, err, "version 16")
			require.Equal(t, tables, tablesOf(t, path))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 2}, rowsOfCommits(t, path))
			require.Equal(t, 16, versionOf(t, path))
		})

		failedRebuilds := []struct {
			name   string
			change string
		}{
			{name: "a table of the operator that refers to a commit, which stops the drop of the commits", change: `CREATE TABLE notes (repository_id INTEGER, sha TEXT, FOREIGN KEY (repository_id, sha) REFERENCES commits (repository_id, sha));
				INSERT INTO notes (repository_id, sha) VALUES (718302541, '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b')`},
			{name: "a table of the operator with the name of an index of the store, which stops the creation of the index", change: `DROP INDEX jobs_of_run; CREATE TABLE jobs_of_run (note TEXT)`},
		}
		for _, failed := range failedRebuilds {
			t.Run("a rebuild that fails on "+failed.name+" leaves the store as it was, and the open gives an error that names the file", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				makeStoreWithoutVersion(t, path)
				_, err := asOperator(t, path).Exec(failed.change)
				require.NoError(t, err)
				tables := tablesOf(t, path)

				_, err = store.Open(context.Background(), path)

				require.ErrorContains(t, err, "the server cannot open the store "+path)
				require.Equal(t, tables, tablesOf(t, path))
				require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
				require.Equal(t, 1, rowsIn(t, path, "backfills"))
				require.Equal(t, 0, versionOf(t, path))
			})
		}

		t.Run("an open with a context that is cancelled gives an error that names the file", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			cancelled, cancel := context.WithCancel(context.Background())
			cancel()

			_, err := store.Open(cancelled, path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
			require.ErrorIs(t, err, context.Canceled)
		})

		t.Run("a file that is not a SQLite database is refused with a message that names the file", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			require.NoError(t, os.WriteFile(path, []byte("the notes of an operator, which are not a database"), 0o600))

			_, err := store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
		})

		t.Run("a store in a folder whose name has a space, a question mark and a hash is the file of that name", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board data?team=payments#1", "board.db")
			require.NoError(t, os.Mkdir(filepath.Dir(path), 0o700))

			openStore(t, path)

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, path))
		})

		t.Run("a relative path opens the store under the working folder", func(t *testing.T) {
			folder := t.TempDir()
			t.Chdir(folder)

			openStore(t, "board.db")

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, filepath.Join(folder, "board.db")))
		})

		t.Run("a file in a folder that does not exist is refused with a message that names the file and says that the file does not exist", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "missing", "board.db")

			_, err := store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
			require.ErrorIs(t, err, fs.ErrNotExist)
		})

		for _, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o620, 0o602, 0o610, 0o601} {
			t.Run(fmt.Sprintf("a store with mode %#o, which the group or other users can open, is refused with a message that names the file and says to give it mode 0600", mode), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				first, err := store.Open(context.Background(), path)
				require.NoError(t, err)
				require.NoError(t, first.Close())
				require.NoError(t, os.Chmod(path, mode))

				_, err = store.Open(context.Background(), path)

				require.ErrorContains(t, err, "the group or other users can open the store "+path+": give it mode 0600")
			})
		}
	})

	t.Run("keep delivery", func(t *testing.T) {
		t.Run("keeps the delivery ID, the event, the payload and the time of receipt in UTC", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			receivedAt := time.Date(2026, 11, 26, 20, 41, 7, 123456789, time.FixedZone("AEDT", 11*60*60))

			err := opened.KeepDelivery(context.Background(), github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(`{"zen":"Keep it logically awesome."}`)}, receivedAt)

			require.NoError(t, err)
			require.Equal(t, []keptDelivery{
				{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: `{"zen":"Keep it logically awesome."}`, ReceivedAt: "2026-11-26T09:41:07.123456789Z"},
			}, keptDeliveries(t, path))
		})

		t.Run("a delivery whose ID the store already holds is kept once, with what the first one held", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			first := time.Date(2026, 11, 26, 9, 41, 7, 0, time.UTC)
			require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(`{"zen":"Keep it logically awesome."}`)}, first))

			err := opened.KeepDelivery(context.Background(), github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "installation", Payload: []byte(`{"action":"created"}`)}, first.Add(time.Minute))

			require.NoError(t, err)
			require.Equal(t, []keptDelivery{
				{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: `{"zen":"Keep it logically awesome."}`, ReceivedAt: "2026-11-26T09:41:07.000000000Z"},
			}, keptDeliveries(t, path))
		})

		t.Run("deliveries kept at the same time from many requests are all kept", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			failed := make(chan error, 40)
			var kept sync.WaitGroup

			for n := range 40 {
				kept.Go(func() {
					failed <- opened.KeepDelivery(context.Background(), github.Delivery{ID: fmt.Sprintf("delivery-%02d", n), Event: "ping", Payload: []byte(`{}`)}, time.Now())
				})
			}
			kept.Wait()
			close(failed)

			for err := range failed {
				require.NoError(t, err)
			}
			require.Len(t, keptDeliveries(t, path), 40)
		})

		t.Run("a kept delivery stays after the store closes and opens again", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, first.KeepDelivery(context.Background(), github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(`{}`)}, time.Date(2026, 11, 26, 9, 41, 7, 0, time.UTC)))
			require.NoError(t, first.Close())

			openStore(t, path)

			require.Equal(t, []keptDelivery{
				{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: `{}`, ReceivedAt: "2026-11-26T09:41:07.000000000Z"},
			}, keptDeliveries(t, path))
		})

		t.Run("a store that cannot keep the delivery gives an error that names the delivery ID", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.KeepDelivery(context.Background(), github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(`{}`)}, time.Now())

			require.ErrorContains(t, err, "the server cannot keep the delivery 72d3162e-cc78-11e3-81ab-4c9367dc0958")
		})
	})

	t.Run("holds delivery", func(t *testing.T) {
		t.Run("a delivery that the store kept is held, whether the worker worked it or not", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55")
			require.NoError(t, opened.MarkWorked(context.Background(), "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10"))

			held := map[string]bool{}
			for _, id := range []string{"5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55"} {
				holds, err := opened.HoldsDelivery(context.Background(), id)
				require.NoError(t, err)
				held[id] = holds
			}

			require.Equal(t, map[string]bool{"5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10": true, "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55": true}, held)
		})

		t.Run("a delivery that the store never kept is not held", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10")

			held, err := opened.HoldsDelivery(context.Background(), "c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44")

			require.NoError(t, err)
			require.False(t, held)
		})

		t.Run("a store that cannot read the deliveries gives an error that names the delivery ID", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`ALTER TABLE deliveries RENAME TO deliveries_aside`)
			require.NoError(t, err)

			_, err = opened.HoldsDelivery(context.Background(), "c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44")

			require.ErrorContains(t, err, "the server cannot read whether the store holds the delivery c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44")
		})
	})

	t.Run("delivery to work", func(t *testing.T) {
		t.Run("gives the delivery received first among the deliveries that are not worked, whatever the order of their IDs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", "7e8f9a0b-cb5e-11f0-b1c2-3d4e5f6a7b8c", "0a1b2c3d-cb5e-11f0-8a4b-1c2d3e4f5a6b")
			require.NoError(t, opened.MarkWorked(context.Background(), "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55"))

			delivery, found, err := opened.DeliveryToWork(context.Background())

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.Delivery{ID: "7e8f9a0b-cb5e-11f0-b1c2-3d4e5f6a7b8c", Event: "ping", Payload: []byte(`{"zen":"7e8f9a0b-cb5e-11f0-b1c2-3d4e5f6a7b8c"}`)}, delivery)
		})

		t.Run("a store whose deliveries are all worked has no delivery to work", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "delivery-1")
			require.NoError(t, opened.MarkWorked(context.Background(), "delivery-1"))

			_, found, err := opened.DeliveryToWork(context.Background())

			require.NoError(t, err)
			require.False(t, found)
		})

		t.Run("a store that cannot read its deliveries gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, _, err = closed.DeliveryToWork(context.Background())

			require.ErrorContains(t, err, "the server cannot read the next delivery to work")
		})
	})

	t.Run("mark worked", func(t *testing.T) {
		t.Run("a delivery that is worked a second time gives an error that names it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "delivery-1")
			require.NoError(t, opened.MarkWorked(context.Background(), "delivery-1"))

			err := opened.MarkWorked(context.Background(), "delivery-1")

			require.EqualError(t, err, "the store holds no delivery delivery-1 that is not worked")
		})

		t.Run("a delivery that the store does not hold gives an error that names it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))

			err := opened.MarkWorked(context.Background(), "delivery-1")

			require.EqualError(t, err, "the store holds no delivery delivery-1 that is not worked")
		})

		t.Run("a store that cannot mark the delivery worked gives an error that names it", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.MarkWorked(context.Background(), "delivery-1")

			require.ErrorContains(t, err, "the server cannot mark the delivery delivery-1 worked")
		})
	})

	t.Run("mark worked with an installation change", func(t *testing.T) {
		t.Run("an added installation is kept with its account, and each of its repositories with its ID and its full name", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			keepDeliveries(t, opened, "delivery-1")

			err := opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments, ledger}})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger, payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{52817394: "octo-org"}, installationsIn(t, path))
		})

		t.Run("a deleted installation removes the installation and each of its repositories, and the repositories of another installation stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			keepDeliveries(t, opened, "delivery-1", "delivery-2", "delivery-3")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments, ledger}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-2", github.InstallationChange{InstallationID: 61029384, Account: "octocat", Added: []github.Repository{dotfiles}}))

			err := opened.MarkWorkedWith(context.Background(), "delivery-3", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Deleted: true})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{dotfiles}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{61029384: "octocat"}, installationsIn(t, path))
		})

		t.Run("added repositories join the repositories that the installation has, and removed repositories leave, and the others stay", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "delivery-1", "delivery-2", "delivery-3")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments, ledger}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-2", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{invoices}}))

			err := opened.MarkWorkedWith(context.Background(), "delivery-3", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{ledger, payments}})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{invoices}, repositoriesIn(t, opened))
		})

		t.Run("a repository that the store holds is kept once, with the installation, the owner and the name of the last change that adds it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "delivery-1", "delivery-2")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))
			renamed := github.Repository{ID: 718302541, InstallationID: 61029384, Owner: "octocat", Name: "payments-api"}

			err := opened.MarkWorkedWith(context.Background(), "delivery-2", github.InstallationChange{InstallationID: 61029384, Account: "octocat", Added: []github.Repository{renamed}})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{renamed}, repositoriesIn(t, opened))
		})

		t.Run("a delivery that the store does not hold gives an error, and the store keeps none of the changes of the installation and can work the next delivery", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			keepDeliveries(t, opened, "delivery-1")

			err := opened.MarkWorkedWith(context.Background(), "delivery-not-kept", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments, ledger}})

			require.EqualError(t, err, "the store holds no delivery delivery-not-kept that is not worked")
			require.Empty(t, repositoriesIn(t, opened))
			require.Empty(t, installationsIn(t, path))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{invoices}}))
			require.Equal(t, []github.Repository{invoices}, repositoriesIn(t, opened))
		})

		refusals := []struct {
			name    string
			trigger string
		}{
			{name: "a statement of the change", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON repositories BEGIN SELECT RAISE(ABORT, 'the store refuses repositories'); END`},
			{name: "the mark", trigger: `CREATE TRIGGER refuse BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" that the store refuses gives an error that names the delivery, the store keeps none of the changes, and the delivery stays to work", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				keepDeliveries(t, opened, "delivery-1")
				_, err := asOperator(t, path).Exec(refusal.trigger)
				require.NoError(t, err)

				err = opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}})

				require.ErrorContains(t, err, "the server cannot mark the delivery delivery-1 worked")
				require.Empty(t, repositoriesIn(t, opened))
				require.Empty(t, installationsIn(t, path))
				delivery, found, err := opened.DeliveryToWork(context.Background())
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, "delivery-1", delivery.ID)
			})
		}

		leaves := map[string]github.InstallationChange{
			"a removed repository":   {InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}},
			"a deleted installation": {InstallationID: 52817394, Account: "octo-org", Deleted: true},
		}
		for name, change := range leaves {
			t.Run(name+" takes the commits, runs, jobs, workflow files and pull requests of its repository with it, and those of another installation stay", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				keepDeliveries(t, opened, "dotfiles-installed", "leave")
				require.NoError(t, opened.MarkWorkedWith(context.Background(), "dotfiles-installed", github.InstallationChange{InstallationID: 61029384, Account: "octocat", Added: []github.Repository{dotfiles}}))
				dotfilesRun := ciRun()
				dotfilesRun.ID = 30433900
				dotfilesRun.Jobs = []pipeline.Job{{ID: 86201300, Name: "lint", Status: "queued"}}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
				require.NoError(t, opened.KeepCommit(context.Background(), dotfiles.ID, retryCommit, []pipeline.Run{dotfilesRun}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}))
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
				require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry}))
				dotfilesPullRequest := pipeline.PullRequest{Number: 7, Title: "Add the zsh aliases", URL: "https://github.com/octocat/dotfiles/pull/7", MergeCommitSHA: retryCommit.SHA}
				require.NoError(t, opened.KeepMergedPullRequests(context.Background(), dotfiles.ID, []pipeline.PullRequest{dotfilesPullRequest}))

				err := opened.MarkWorkedWith(context.Background(), "leave", change)

				require.NoError(t, err)
				require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
				require.Equal(t, []pipeline.Run{dotfilesRun}, runsIn(t, opened, dotfiles.ID, retryCommit.SHA))
				require.Equal(t, 1, rowsIn(t, path, "workflow_files"))
				require.Equal(t, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}, workflowFilesIn(t, opened, dotfiles.ID, retryCommit.SHA))
				require.Equal(t, 1, rowsIn(t, path, "pull_requests"))
				require.Equal(t, []pipeline.PullRequest{dotfilesPullRequest}, pullRequestsIn(t, opened, dotfiles.ID))
			})
		}

		t.Run("marks the delivery worked", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			keepDeliveries(t, opened, "delivery-1")

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			_, found, err := opened.DeliveryToWork(context.Background())
			require.NoError(t, err)
			require.False(t, found)
		})
	})

	t.Run("replace installations", func(t *testing.T) {
		const octoOrgInstallation, octocatInstallation = 52817394, 61029384
		octoOrg := func(repositories ...github.Repository) github.Installation {
			return github.Installation{ID: octoOrgInstallation, Account: "octo-org", Repositories: repositories}
		}
		octocat := func(repositories ...github.Repository) github.Installation {
			return github.Installation{ID: octocatInstallation, Account: "octocat", Repositories: repositories}
		}

		t.Run("keeps each listed installation with its account, and each of its repositories with its ID, installation, owner and name", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(payments, ledger), octocat(dotfiles)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger, payments, dotfiles}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org", octocatInstallation: "octocat"}, installationsIn(t, path))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Added: []github.Repository{payments, ledger}},
				{InstallationID: octocatInstallation, Account: "octocat", Added: []github.Repository{dotfiles}},
			}, changes)
		})

		t.Run("a repository that the store holds under another installation and another name takes the listed ones, and keeps its commits and its backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			transferred := github.Repository{ID: payments.ID, InstallationID: octocatInstallation, Owner: "octocat", Name: "payments-api"}

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octocat(transferred)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{transferred}, repositoriesIn(t, opened))
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Empty(t, repositoriesToBackfillIn(t, opened))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Removed: []github.Repository{payments}, Deleted: true},
				{InstallationID: octocatInstallation, Account: "octocat", Added: []github.Repository{transferred}},
			}, changes)
		})

		t.Run("a repository that the store holds under its installation with another name takes the listed name, and the installation gains and loses no repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			renamed := github.Repository{ID: payments.ID, InstallationID: octoOrgInstallation, Owner: "octo-org", Name: "payments-api"}

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(renamed)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{renamed}, repositoriesIn(t, opened))
			require.Empty(t, changes)
		})

		t.Run("an installation that the store holds under another account takes the listed account, also in its change", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			renamed := github.Installation{ID: octoOrgInstallation, Account: "octo-industries", Repositories: []github.Repository{payments}}

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{renamed})

			require.NoError(t, err)
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-industries"}, installationsIn(t, path))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-industries", Removed: []github.Repository{ledger}},
			}, changes)
		})

		t.Run("each repository of a listed installation that the list does not hold leaves the store, and so does each installation that the list does not hold, with its repositories", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger, invoices)
			installRepositories(t, opened, dotfiles)

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(payments)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org"}, installationsIn(t, path))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Removed: []github.Repository{invoices, ledger}},
				{InstallationID: octocatInstallation, Account: "octocat", Removed: []github.Repository{dotfiles}, Deleted: true},
			}, changes)
		})

		t.Run("a list with no installation removes every installation and repository of the store", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			installRepositories(t, opened, dotfiles)

			changes, err := opened.ReplaceInstallations(context.Background(), nil)

			require.NoError(t, err)
			require.Empty(t, repositoriesIn(t, opened))
			require.Empty(t, installationsIn(t, path))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Removed: []github.Repository{payments}, Deleted: true},
				{InstallationID: octocatInstallation, Account: "octocat", Removed: []github.Repository{dotfiles}, Deleted: true},
			}, changes)
		})

		leaves := map[string][]github.Installation{
			"a repository that the list leaves out of its installation": {octoOrg(), octocat(dotfiles)},
			"an installation that the list does not hold":               {octocat(dotfiles)},
		}
		for name, listed := range leaves {
			t.Run(name+" takes the commits, runs, jobs, workflow files, pull requests and backfill of its repository with it, and those of another repository stay", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				installRepositories(t, opened, dotfiles)
				dotfilesRun := ciRun()
				dotfilesRun.ID = 30433900
				dotfilesRun.Jobs = []pipeline.Job{{ID: 86201300, Name: "lint", Status: "queued"}}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
				require.NoError(t, opened.KeepCommit(context.Background(), dotfiles.ID, retryCommit, []pipeline.Run{dotfilesRun}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}))
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
				dotfilesPullRequest := pipeline.PullRequest{Number: 7, Title: "Add the zsh aliases", URL: "https://github.com/octocat/dotfiles/pull/7", MergeCommitSHA: retryCommit.SHA}
				require.NoError(t, opened.KeepMergedPullRequests(context.Background(), dotfiles.ID, []pipeline.PullRequest{dotfilesPullRequest}))
				require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
				require.NoError(t, opened.MarkBackfilled(context.Background(), dotfiles.ID, []string{retryCommit.SHA}))

				_, err := opened.ReplaceInstallations(context.Background(), listed)

				require.NoError(t, err)
				require.Equal(t, []github.Repository{dotfiles}, repositoriesIn(t, opened))
				require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
				require.Equal(t, []pipeline.Run{dotfilesRun}, runsIn(t, opened, dotfiles.ID, retryCommit.SHA))
				require.Equal(t, 1, rowsIn(t, path, "workflow_files"))
				require.Equal(t, []pipeline.PullRequest{dotfilesPullRequest}, pullRequestsIn(t, opened, dotfiles.ID))
				require.Equal(t, 1, rowsIn(t, path, "pull_requests"))
				require.Equal(t, 1, rowsIn(t, path, "backfills"))
				require.Empty(t, repositoriesToBackfillIn(t, opened))
			})
		}

		t.Run("a suspended installation keeps its account and the repositories that the store holds for it, and gives no change", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			installRepositories(t, opened, dotfiles)
			suspended := github.Installation{ID: octoOrgInstallation, Account: "octo-org", Suspended: true}

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{suspended, octocat(dotfiles)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger, payments, dotfiles}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org", octocatInstallation: "octocat"}, installationsIn(t, path))
			require.Empty(t, changes)
		})

		t.Run("a suspended installation that the store does not hold is kept with its account and no repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{{ID: octocatInstallation, Account: "octocat", Suspended: true}})

			require.NoError(t, err)
			require.Empty(t, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octocatInstallation: "octocat"}, installationsIn(t, path))
			require.Empty(t, changes)
		})

		t.Run("gives one change for each installation that gained or lost a repository, and none for an installation that the store holds as listed", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			installRepositories(t, opened, dotfiles)

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(payments, invoices), octocat(dotfiles)})

			require.NoError(t, err)
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Added: []github.Repository{invoices}, Removed: []github.Repository{ledger}},
			}, changes)
		})

		t.Run("gives the changes in the order of their installation IDs, whatever the order of the list", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			labs := github.Repository{ID: 718309001, InstallationID: 70000301, Owner: "octo-labs", Name: "probes"}

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{
				octoOrg(payments),
				{ID: 70000301, Account: "octo-labs", Repositories: []github.Repository{labs}},
				octocat(dotfiles),
			})

			require.NoError(t, err)
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Added: []github.Repository{payments}},
				{InstallationID: octocatInstallation, Account: "octocat", Added: []github.Repository{dotfiles}},
				{InstallationID: 70000301, Account: "octo-labs", Added: []github.Repository{labs}},
			}, changes)
		})

		t.Run("the same list a second time changes nothing and gives no change", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			listed := []github.Installation{octoOrg(payments, ledger), octocat(dotfiles)}
			_, err := opened.ReplaceInstallations(context.Background(), listed)
			require.NoError(t, err)

			changes, err := opened.ReplaceInstallations(context.Background(), listed)

			require.NoError(t, err)
			require.Empty(t, changes)
			require.Equal(t, []github.Repository{ledger, payments, dotfiles}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org", octocatInstallation: "octocat"}, installationsIn(t, path))
		})

		t.Run("the same list a second time writes no row, so a store that refuses every write of installations and repositories takes it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			listed := []github.Installation{octoOrg(payments, ledger), {ID: octocatInstallation, Account: "octocat", Suspended: true}}
			_, err := opened.ReplaceInstallations(context.Background(), listed)
			require.NoError(t, err)
			for _, table := range []string{"installations", "repositories"} {
				for _, write := range []string{"INSERT", "UPDATE", "DELETE"} {
					_, err := asOperator(t, path).Exec(fmt.Sprintf(`CREATE TRIGGER refuse_%s_%s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'refused'); END`, write, table, write, table))
					require.NoError(t, err)
				}
			}

			changes, err := opened.ReplaceInstallations(context.Background(), listed)

			require.NoError(t, err)
			require.Empty(t, changes)
		})

		t.Run("a repository that the list adds has no backfill, so the store lists it to backfill, and a repository that stays keeps its backfill", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))

			_, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(payments, ledger), octocat(dotfiles)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger, dotfiles}, repositoriesToBackfillIn(t, opened))
		})

		writeRefusals := map[string]string{
			"the insert of an installation": `CREATE TRIGGER refuse BEFORE INSERT ON installations BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the update of an installation": `CREATE TRIGGER refuse BEFORE UPDATE ON installations BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the delete of an installation": `CREATE TRIGGER refuse BEFORE DELETE ON installations BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the insert of a repository":    `CREATE TRIGGER refuse BEFORE INSERT ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the update of a repository":    `CREATE TRIGGER refuse BEFORE UPDATE ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the delete of a repository":    `CREATE TRIGGER refuse BEFORE DELETE ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
		}
		for name, trigger := range writeRefusals {
			t.Run(name+" that the store refuses gives an error and no change, and the store keeps its installations and repositories as they were", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments, ledger)
				installRepositories(t, opened, dotfiles)
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)
				renamed := github.Repository{ID: payments.ID, InstallationID: octoOrgInstallation, Owner: "octo-org", Name: "payments-api"}
				withAnotherAccount := github.Installation{ID: octoOrgInstallation, Account: "octo-industries", Repositories: []github.Repository{renamed, invoices}}
				notHeld := github.Installation{ID: 70000001, Account: "octo-labs"}

				changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{withAnotherAccount, notHeld})

				require.ErrorContains(t, err, "the server cannot keep the installations of the App")
				require.Nil(t, changes)
				require.Equal(t, []github.Repository{ledger, payments, dotfiles}, repositoriesIn(t, opened))
				require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org", octocatInstallation: "octocat"}, installationsIn(t, path))
			})
		}

		readRefusals := map[string]string{
			"the installations": `ALTER TABLE installations RENAME TO installations_aside`,
			"the repositories":  `ALTER TABLE repositories RENAME TO repositories_aside`,
		}
		for name, rename := range readRefusals {
			t.Run("a read of "+name+" that the store refuses gives an error and no change", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				_, err := asOperator(t, path).Exec(rename)
				require.NoError(t, err)

				changes, err := opened.ReplaceInstallations(context.Background(), nil)

				require.ErrorContains(t, err, "the server cannot keep the installations of the App")
				require.Nil(t, changes)
			})
		}

		t.Run("a repository that the store holds with an installation that is not a number gives an error and no change, and the store keeps its repositories", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`INSERT INTO repositories (id, installation_id, owner, name) VALUES (718302541, 'octo-org', 'octo-org', 'payments')`)
			require.NoError(t, err)

			changes, err := opened.ReplaceInstallations(context.Background(), nil)

			require.ErrorContains(t, err, "the server cannot keep the installations of the App")
			require.Nil(t, changes)
			require.Equal(t, 1, rowsIn(t, path, "repositories"))
		})

		t.Run("waits while another connection holds the write lock of the store, and then reads the store as that connection left it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			holdWriteLock(t, path, 300*time.Millisecond)

			changes, err := opened.ReplaceInstallations(context.Background(), []github.Installation{octoOrg(payments)})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{payments}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{octoOrgInstallation: "octo-org"}, installationsIn(t, path))
			require.Equal(t, []github.InstallationChange{
				{InstallationID: octoOrgInstallation, Account: "octo-org", Added: []github.Repository{payments}},
				{InstallationID: octocatInstallation, Account: "octocat", Deleted: true},
			}, changes)
		})
	})

	t.Run("replace repositories", func(t *testing.T) {
		localPayments := github.Repository{ID: payments.ID, Owner: "octo-org", Name: "payments"}
		localDotfiles := github.Repository{ID: dotfiles.ID, Owner: "octocat", Name: "dotfiles"}

		t.Run("keeps each given repository with its ID, its owner and its name, under no installation", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			err := opened.ReplaceRepositories(context.Background(), []github.Repository{localDotfiles, localPayments})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{localPayments, localDotfiles}, repositoriesIn(t, opened))
			require.Empty(t, installationsIn(t, path))
		})

		t.Run("a given repository with an installation is kept under no installation", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))

			err := opened.ReplaceRepositories(context.Background(), []github.Repository{payments})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{localPayments}, repositoriesIn(t, opened))
		})

		t.Run("a repository that the store holds and that the list gives under another owner and name takes them, and keeps its commits, runs, jobs, workflow files, pull requests and backfill", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			renamed := github.Repository{ID: payments.ID, Owner: "octo-finance", Name: "billing"}

			err := opened.ReplaceRepositories(context.Background(), []github.Repository{renamed})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{renamed}, repositoriesIn(t, opened))
			require.Equal(t, map[string]int{"commits": 2, "runs": 1, "jobs": 2}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Empty(t, repositoriesToBackfillIn(t, opened))
		})

		t.Run("each repository of the store that the list does not give leaves it with its commits, runs, jobs, workflow files, pull requests and backfill, and those of a given repository stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			localLedger := github.Repository{ID: ledger.ID, Owner: "octo-org", Name: "ledger"}
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments, localLedger, localDotfiles}))
			dotfilesRun := ciRun()
			dotfilesRun.ID = 30433900
			dotfilesRun.Jobs = []pipeline.Job{{ID: 86201300, Name: "lint", Status: "queued"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, opened.KeepCommit(context.Background(), dotfiles.ID, retryCommit, []pipeline.Run{dotfilesRun}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			dotfilesPullRequest := pipeline.PullRequest{Number: 7, Title: "Add the zsh aliases", URL: "https://github.com/octocat/dotfiles/pull/7", MergeCommitSHA: retryCommit.SHA}
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), dotfiles.ID, []pipeline.PullRequest{dotfilesPullRequest}))
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA}))
			require.NoError(t, opened.MarkBackfilled(context.Background(), dotfiles.ID, []string{retryCommit.SHA}))

			err := opened.ReplaceRepositories(context.Background(), []github.Repository{localDotfiles})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{localDotfiles}, repositoriesIn(t, opened))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{dotfilesRun}, runsIn(t, opened, dotfiles.ID, retryCommit.SHA))
			require.Equal(t, 1, rowsIn(t, path, "workflow_files"))
			require.Equal(t, []pipeline.PullRequest{dotfilesPullRequest}, pullRequestsIn(t, opened, dotfiles.ID))
			require.Equal(t, 1, rowsIn(t, path, "pull_requests"))
			require.Equal(t, 1, rowsIn(t, path, "backfills"))
			require.Empty(t, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a list with no repository removes every repository of the store", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments, localDotfiles}))

			err := opened.ReplaceRepositories(context.Background(), nil)

			require.NoError(t, err)
			require.Empty(t, repositoriesIn(t, opened))
		})

		installationSeeds := map[string]func(t *testing.T, opened *store.Store){
			"an installation with its repositories and their commits": func(t *testing.T, opened *store.Store) {
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			},
			"a suspended installation with no repository": func(t *testing.T, opened *store.Store) {
				_, err := opened.ReplaceInstallations(context.Background(), []github.Installation{{ID: 61029384, Account: "octocat", Suspended: true}})
				require.NoError(t, err)
			},
		}
		for name, seed := range installationSeeds {
			t.Run("a store that holds "+name+" refuses the replace with ErrHoldsInstallation, and keeps its installations, repositories and commits", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				seed(t, opened)
				repositoriesBefore, installationsBefore, commitsBefore := repositoriesIn(t, opened), installationsIn(t, path), rowsIn(t, path, "commits")

				err := opened.ReplaceRepositories(context.Background(), []github.Repository{localDotfiles})

				require.ErrorIs(t, err, store.ErrHoldsInstallation)
				require.ErrorContains(t, err, "the server cannot keep the repositories of the local mode")
				require.Equal(t, repositoriesBefore, repositoriesIn(t, opened))
				require.Equal(t, installationsBefore, installationsIn(t, path))
				require.Equal(t, commitsBefore, rowsIn(t, path, "commits"))
			})
		}

		t.Run("an installation that another connection keeps while the replace waits for the write lock stops the replace with ErrHoldsInstallation, and the store keeps its repositories", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			localLedger := github.Repository{ID: ledger.ID, Owner: "octo-org", Name: "ledger"}
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localLedger}))
			holdWriteLock(t, path, 300*time.Millisecond)

			err := opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments})

			require.ErrorIs(t, err, store.ErrHoldsInstallation)
			require.Equal(t, []github.Repository{localLedger}, repositoriesIn(t, opened))
			require.Equal(t, map[int64]string{61029384: "octocat"}, installationsIn(t, path))
		})

		t.Run("a read of the installations that the store refuses gives an error that names the write, and the store keeps its repositories", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE installations RENAME TO installations_aside`)
			require.NoError(t, err)

			err = opened.ReplaceRepositories(context.Background(), []github.Repository{localDotfiles})

			require.ErrorContains(t, err, "the server cannot keep the repositories of the local mode")
			require.NotErrorIs(t, err, store.ErrHoldsInstallation)
			require.Equal(t, []github.Repository{localPayments}, repositoriesIn(t, opened))
		})

		writeRefusals := map[string]string{
			"the insert of a repository": `CREATE TRIGGER refuse BEFORE INSERT ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the update of a repository": `CREATE TRIGGER refuse BEFORE UPDATE ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
			"the delete of a repository": `CREATE TRIGGER refuse BEFORE DELETE ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`,
		}
		for name, trigger := range writeRefusals {
			t.Run(name+" that the store refuses gives an error that names the write, and the store keeps its repositories and their commits as they were", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				localLedger := github.Repository{ID: ledger.ID, Owner: "octo-org", Name: "ledger"}
				require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments, localLedger}))
				require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, nil, nil))
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)
				renamed := github.Repository{ID: payments.ID, Owner: "octo-finance", Name: "billing"}

				err = opened.ReplaceRepositories(context.Background(), []github.Repository{renamed, localDotfiles})

				require.ErrorContains(t, err, "the server cannot keep the repositories of the local mode")
				require.Equal(t, []github.Repository{localLedger, localPayments}, repositoriesIn(t, opened))
				require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, ledger.ID))
			})
		}

		t.Run("a repository that the store holds with an installation that is not a number gives an error that names the write, and the store keeps its repositories as they were", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`INSERT INTO repositories (id, installation_id, owner, name) VALUES (718302588, 'octo-org', 'octo-org', 'ledger')`)
			require.NoError(t, err)

			err = opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments})

			require.ErrorContains(t, err, "the server cannot keep the repositories of the local mode")
			require.Equal(t, 1, rowsIn(t, path, "repositories"))
		})
	})

	t.Run("keep commit", func(t *testing.T) {
		t.Run("keeps a commit of a repository with its runs and their jobs, and gives them back as the client gave them, with the run name and the path of the workflow file of each run and without the upstream workflows", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			deploy := deployRun()
			deploy.UpstreamWorkflows = []string{"CI"}

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deploy, ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun(), ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("keeps the failed step and the count of steps of each job of its runs, and gives them back", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			failedCI := ciRunWithFailedJobs()

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{failedCI}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{failedCI}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a commit with no runs is kept, and has no runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Empty(t, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a second keep of a run with the same ID and attempt keeps the newer state of the run, with its run name and its head branch, and of each of its jobs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			finished := deployRun()
			finished.RunName = "Deploy to production after run 30433642"
			finished.HeadBranch = "trunk"
			finished.Status = "completed"
			finished.Conclusion = "failure"
			finished.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			finished.Jobs[1].Status = "completed"
			finished.Jobs[1].Conclusion = "failure"
			finished.Jobs[1].EndedAt = time.Date(2026, 11, 20, 9, 39, 58, 0, time.UTC)

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{finished}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{finished}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 2, rowsIn(t, path, "jobs"))
		})

		t.Run("a later keep of an older state of a run, as from a backfill that read GitHub before a webhook, keeps the newer state with its run name, its head branch and the jobs that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			completed := deployRun()
			completed.RunName = "Deploy to production after run 30433642"
			completed.HeadBranch = "trunk"
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, completed, nil))
			production := pipeline.Job{ID: 86201103, Name: "production", Status: "queued", StartedAt: time.Date(2026, 11, 20, 9, 31, 16, 0, time.UTC)}
			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, production)
			require.NoError(t, err)

			err = opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			completed.Jobs = append(deployRun().Jobs, production)
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep of a later attempt of a run replaces the earlier attempt, with its run name, its head branch and its jobs, because the store keeps the last attempt of each run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			rerun := deployRun()
			rerun.Attempt = 3
			rerun.RunName = "Deploy to production after run 30433642"
			rerun.HeadBranch = "trunk"
			rerun.Jobs = []pipeline.Job{{ID: 86201190, Name: "gate", Status: "queued", StartedAt: time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)}}

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{rerun}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{rerun}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 1, rowsIn(t, path, "jobs"))
		})

		t.Run("a later keep of an older state of a run with its workflow file links the run to the file, and the run keeps the newer state", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, completed, nil))

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
			completed.Jobs = deployRun().Jobs
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("gives back the author, the time in UTC and the parents in their order that the commit was kept with", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			mergedInSydney := mergeCommit
			mergedInSydney.CommittedAt = time.Date(2026, 11, 20, 20, 20, 0, 0, time.FixedZone("AEDT", 11*60*60))

			err := opened.KeepCommit(context.Background(), payments.ID, mergedInSydney, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeCommit}, commitsIn(t, opened, payments.ID))
		})

		t.Run("a commit with no parents, the first commit of a repository, gives back no parents, and the store keeps an empty JSON list for them", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			firstCommit := pipeline.Commit{SHA: "0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6", Subject: "Start the repository", Author: "Ada Lovelace", CommittedAt: time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)}

			err := opened.KeepCommit(context.Background(), payments.ID, firstCommit, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{firstCommit}, commitsIn(t, opened, payments.ID))
			var parents string
			require.NoError(t, asOperator(t, path).QueryRow(`SELECT parents FROM commits`).Scan(&parents))
			require.Equal(t, "[]", parents)
		})

		t.Run("a second keep of a commit keeps it once, with the subject, the author, the time and the parents of the second", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			reworded := pipeline.Commit{
				SHA:         retryCommit.SHA,
				Subject:     "Retry the payment client once",
				Author:      "Grace Hopper",
				CommittedAt: time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC),
				Parents:     []string{"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"},
			}

			err := opened.KeepCommit(context.Background(), payments.ID, reworded, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{reworded}, commitsIn(t, opened, payments.ID))
		})

		t.Run("the commits and runs stay after the store closes and opens again", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments)
			require.NoError(t, first.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, nil))
			require.NoError(t, first.Close())

			opened := openStore(t, path)

			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun(), ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a commit of a repository that the store does not hold gives an error that names the commit and the repository, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a commit with no runs of a repository that the store does not hold gives an error that names the commit and the repository, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a job that the store refuses gives an error, and the store keeps nothing of the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)

			err = opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a workflow file that the store refuses gives an error, and the store keeps nothing of the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON workflow_files BEGIN SELECT RAISE(ABORT, 'the store refuses workflow files'); END`)
			require.NoError(t, err)

			err = opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
		})

		t.Run("a store that cannot keep the commit gives an error that names it", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
		})

		t.Run("a commit that the store holds as the head commit of a pull request joins the commits of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			atRetry := refundRetry
			atRetry.HeadSHA = retryCommit.SHA
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, atRetry, retryCommit, nil, nil))

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
		})
	})

	t.Run("keep push", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: retryCommit.CommittedAt.Add(time.Minute), Parents: []string{retryCommit.SHA}}
		mergeOfLog := pipeline.Commit{SHA: mergeCommit.SHA, Subject: mergeCommit.Subject, Author: mergeCommit.Author, CommittedAt: retryCommit.CommittedAt.Add(2 * time.Minute), Parents: []string{logRetry.SHA, "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"}}

		t.Run("keeps each commit of the push as a commit of the default branch, and the runs and the workflow files with the newest commit, the first one given", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepPush(context.Background(), payments.ID, []pipeline.Commit{mergeOfLog, logRetry, retryCommit}, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeOfLog, logRetry, retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, mergeOfLog.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, mergeOfLog.SHA))
			require.Empty(t, runsIn(t, opened, payments.ID, logRetry.SHA))
		})

		t.Run("a push with no commit keeps nothing, and no error", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepPush(context.Background(), payments.ID, nil, nil, nil)

			require.NoError(t, err)
			require.Empty(t, commitsIn(t, opened, payments.ID))
		})

		for _, refused := range []struct {
			name string
			sha  string
		}{
			{name: "the newest commit", sha: mergeOfLog.SHA},
			{name: "the oldest commit", sha: retryCommit.SHA},
		} {
			t.Run("an error of the store at "+refused.name+" keeps no commit of the push, and names the newest commit and the repository", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse_a_commit BEFORE INSERT ON commits WHEN NEW.sha = '` + refused.sha + `' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit'); END`)
				require.NoError(t, err)

				err = opened.KeepPush(context.Background(), payments.ID, []pipeline.Commit{mergeOfLog, logRetry, retryCommit}, []pipeline.Run{deployRun()}, nil)

				require.ErrorContains(t, err, "the server cannot keep the push to "+mergeOfLog.SHA+" of the repository 718302541")
				require.Empty(t, commitsIn(t, opened, payments.ID))
				require.Equal(t, 0, rowsIn(t, path, "runs"))
			})
		}
	})

	t.Run("keep run", func(t *testing.T) {
		t.Run("a run of a commit that the store does not hold changes nothing, with no error, and keeps none of its workflow files", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
		})

		t.Run("a run of a commit that the store holds only for another repository changes nothing, with no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, nil, nil))

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.NoError(t, err)
			require.Equal(t, map[string]int{"commits": 1, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a run that the store did not hold is kept with the jobs and the workflow file given with it, the jobs in the order given", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			deploy := deployRun()
			deploy.Jobs = []pipeline.Job{deploy.Jobs[1], deploy.Jobs[0]}

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deploy, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{ciRun(), deploy}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run that the store did not hold is kept with the failed step and the count of steps of each of its jobs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			failedCI := ciRunWithFailedJobs()

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, failedCI, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{failedCI}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run that the store did not hold, kept with no workflow file, shares the file that another run of the commit has for its path", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}))
			rerunOfCI := ciRun()
			rerunOfCI.ID = 30433690
			rerunOfCI.Event = "workflow_dispatch"
			rerunOfCI.CreatedAt = time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)
			rerunOfCI.Jobs = nil

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, rerunOfCI, nil)

			require.NoError(t, err)
			_, err = opened.DeleteRunsCreatedBefore(context.Background(), time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC))
			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run kept with no workflow file shares no file of a run of another commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			ciAtMerge := ciRun()
			ciAtMerge.ID = 30433700
			changedCIWorkflow := github.WorkflowFile{BlobSHA: "6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c", Content: "name: CI\non: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, []pipeline.Run{ciAtMerge}, github.WorkflowFiles{ciWorkflowPath: changedCIWorkflow}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, ciRun(), nil)

			require.NoError(t, err)
			require.Empty(t, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run kept with no workflow file shares no file of another path, and a later keep with its own file links it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, ciRun(), nil))

			err := opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile, ciWorkflowPath: ciWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run with a higher attempt than the run that the store holds replaces it with the jobs given with it, the jobs of the older attempt leave the store, and the workflow file stays", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			rerun := deployRun()
			rerun.Attempt = 3
			rerun.Status = "queued"
			rerun.StartedAt = time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
			rerun.Jobs = []pipeline.Job{{ID: 86201190, Name: "gate", Status: "queued", StartedAt: time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)}}

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, rerun, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{rerun}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 1, rowsIn(t, path, "jobs"))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run with a lower attempt than the run that the store holds changes nothing", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			earlier := deployRun()
			earlier.Attempt = 1
			earlier.Status = "completed"
			earlier.Conclusion = "failure"
			earlier.EndedAt = time.Date(2026, 11, 20, 9, 29, 40, 0, time.UTC)
			earlier.Jobs = nil

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, earlier, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("in one attempt, the completed state of a run in progress replaces it, and the run keeps the jobs and the workflow file that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "failure"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, completed, nil)

			require.NoError(t, err)
			completed.Jobs = deployRun().Jobs
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
		})

		gate := pipeline.Job{ID: 86201101, Name: "gate", Status: "completed", Conclusion: "success", StartedAt: time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 31, 10, 0, time.UTC)}
		approval := pipeline.Job{ID: 86201100, Name: "approval", Status: "waiting", StartedAt: time.Date(2026, 11, 20, 9, 31, 2, 0, time.UTC)}
		inState := func(status, conclusion string, jobs ...pipeline.Job) pipeline.Run {
			run := deployRun()
			run.Status = status
			run.Conclusion = conclusion
			if conclusion != "" {
				run.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			}
			run.Jobs = jobs
			return run
		}

		unchanged := []struct {
			name  string
			held  pipeline.Run
			given pipeline.Run
		}{
			{name: "a completed run is not replaced by a run in progress", held: inState("completed", "success", gate), given: inState("in_progress", "")},
			{name: "a completed run is not replaced by a queued run", held: inState("completed", "success", gate), given: inState("queued", "")},
			{name: "a run in progress is not replaced by a queued run", held: inState("in_progress", "", gate), given: inState("queued", "")},
			{name: "a run that waits after a job of it ran has started, and is not replaced by a queued run", held: inState("waiting", "", approval, gate), given: inState("queued", "")},
			{name: "a run in progress is not replaced by a run that waits before any job of it ran", held: inState("in_progress", ""), given: inState("waiting", "")},
		}
		for _, states := range unchanged {
			t.Run("in one attempt, "+states.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{states.held}, nil))

				err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, states.given, nil)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Run{states.held}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		replaced := []struct {
			name     string
			held     pipeline.Run
			given    pipeline.Run
			expected pipeline.Run
		}{
			{name: "a queued run is replaced by a run in progress", held: inState("queued", ""), given: inState("in_progress", ""), expected: inState("in_progress", "")},
			{name: "a run in progress is replaced by a run that waits after a job of it ran, a state of the same rank", held: inState("in_progress", "", gate), given: inState("waiting", ""), expected: inState("waiting", "", gate)},
			{name: "a queued run is replaced by a run that waits before any job of it ran, a state of the same rank", held: inState("queued", ""), given: inState("waiting", ""), expected: inState("waiting", "")},
		}
		for _, states := range replaced {
			t.Run("in one attempt, "+states.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{states.held}, nil))

				err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, states.given, nil)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Run{states.expected}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		t.Run("the same run given twice leaves the same rows", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 2}, rowsOfCommits(t, path))
			require.Equal(t, 1, rowsIn(t, path, "workflow_files"))
		})

		t.Run("a job that the store refuses gives an error that names the run and the commit, and the store keeps nothing of the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, map[string]int{"commits": 1, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
		})

		t.Run("a new run that the store refuses gives an error that names the run and the commit, and the store keeps none of its jobs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, map[string]int{"commits": 1, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a delete of the jobs of an earlier attempt that the store refuses gives an error that names the run and the commit, and the run keeps the attempt that the store holds", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE DELETE ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses to delete jobs'); END`)
			require.NoError(t, err)
			rerun := deployRun()
			rerun.Attempt = 3
			rerun.Jobs = nil

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, rerun, nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a link of a new run to its workflow file that the store refuses gives an error that names the run and the commit, and the store keeps nothing of the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, map[string]int{"commits": 1, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a newer state that the store refuses gives an error that names the run and the commit, and the run keeps the state that the store holds", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
			require.NoError(t, err)
			rerun := deployRun()
			rerun.Attempt = 3
			rerun.Jobs = nil

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, rerun, nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run that the store holds with an attempt that is not a number gives an error that names the run and the commit, and the store keeps the row", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			held := deployRun()
			held.Jobs = nil
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{held}, nil))
			_, err := asOperator(t, path).Exec(`UPDATE runs SET attempt = 'two'`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			var attempt string
			require.NoError(t, asOperator(t, path).QueryRow(`SELECT attempt FROM runs`).Scan(&attempt))
			require.Equal(t, "two", attempt)
		})

		t.Run("a store that cannot read the jobs of the run that it holds gives an error that names the run and the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE jobs RENAME TO jobs_aside`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, inState("completed", "success"), nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})

		t.Run("a store that cannot read its commits gives an error that names the run and the commit, and keeps no run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE commits RENAME TO commits_aside`)
			require.NoError(t, err)

			err = opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, 0, rowsIn(t, path, "runs"))
		})

		t.Run("waits while another connection holds the write lock of the store, and then keeps the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			holdWriteLock(t, path, 300*time.Millisecond)

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a write lock that another connection holds past the busy timeout of 5 seconds gives an error that names the run and the commit, and the run keeps the state that the store holds", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			holdWriteLock(t, path, 6*time.Second)
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "success"

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, completed, nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store that cannot keep the run gives an error that names the run and the commit", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.KeepRun(context.Background(), payments.ID, retryCommit.SHA, deployRun(), nil)

			require.ErrorContains(t, err, "the server cannot keep the run 30433650 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})
	})

	t.Run("keep job", func(t *testing.T) {
		production := pipeline.Job{ID: 86201099, Name: "production", Status: "queued", StartedAt: time.Date(2026, 11, 20, 9, 31, 16, 0, time.UTC)}

		t.Run("a job as kept is the job that the runs give back after the keep, with its creation time, its failed step and its count of steps, and with no environment or matrix values", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			read := pipeline.Job{
				ID: 86201099, Name: "Deploy invoices", Status: "completed", Conclusion: "failure",
				CreatedAt: time.Date(2026, 11, 20, 9, 31, 12, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 16, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 34, 2, 0, time.UTC),
				Environment: "workers", MatrixValues: "invoices", FailedStep: pipeline.Step{Number: 5, Name: "Run ./deploy invoices"}, StepCount: 7,
			}

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, read)

			require.NoError(t, err)
			kept := runsIn(t, opened, payments.ID, retryCommit.SHA)[0].Jobs
			require.Equal(t, opened.JobAsKept(read), kept[len(kept)-1])
		})

		t.Run("a newer state of a job keeps the creation time of that state, and the runs give it back", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			completed := deployRun().Jobs[1]
			completed.Status, completed.Conclusion = "completed", "success"
			completed.CreatedAt, completed.EndedAt = time.Date(2026, 11, 20, 9, 31, 12, 0, time.UTC), time.Date(2026, 11, 20, 9, 33, 40, 0, time.UTC)

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, completed)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{deployRun().Jobs[0], completed}, runsIn(t, opened, payments.ID, retryCommit.SHA)[0].Jobs)
		})

		t.Run("a new job is kept with its failed step and its count of steps, and the runs give them back", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			failedProduction := pipeline.Job{
				ID: 86201099, Name: "production", Status: "completed", Conclusion: "failure",
				StartedAt: time.Date(2026, 11, 20, 9, 31, 16, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 34, 2, 0, time.UTC),
				FailedStep: pipeline.Step{Number: 6, Name: "Run ./deploy production"}, StepCount: 8,
			}

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, failedProduction)

			require.NoError(t, err)
			expected := deployRun()
			expected.Jobs = append(expected.Jobs, failedProduction)
			require.Equal(t, []pipeline.Run{expected}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a newer state of a job replaces its failed step and its count of steps, and the runs give them back", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			failedStaging := deployRun().Jobs[1]
			failedStaging.Status, failedStaging.Conclusion, failedStaging.EndedAt = "completed", "failure", time.Date(2026, 11, 20, 9, 36, 40, 0, time.UTC)
			failedStaging.FailedStep, failedStaging.StepCount = pipeline.Step{Number: 4, Name: "Run ./deploy staging"}, 6

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, failedStaging)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{deployRun().Jobs[0], failedStaging}, runsIn(t, opened, payments.ID, retryCommit.SHA)[0].Jobs)
		})

		t.Run("a keep that the rank of the held state refuses keeps the failed step and the count of steps that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			failedStaging := deployRun().Jobs[1]
			failedStaging.Status, failedStaging.Conclusion, failedStaging.EndedAt = "completed", "failure", time.Date(2026, 11, 20, 9, 36, 40, 0, time.UTC)
			failedStaging.FailedStep, failedStaging.StepCount = pipeline.Step{Number: 4, Name: "Run ./deploy staging"}, 6
			withFailedStaging := deployRun()
			withFailedStaging.Jobs[1] = failedStaging
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withFailedStaging}, nil))

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, deployRun().Jobs[1])

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withFailedStaging}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a job of a run that the store does not hold changes nothing, with no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))

			kept, err := opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.NoError(t, err)
			require.Equal(t, store.RunOfKeptJob{}, kept)
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 1, rowsIn(t, path, "jobs"))
		})

		t.Run("a job of an attempt of a run that the store does not hold changes nothing, with no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))

			kept, err := opened.KeepJob(context.Background(), deployRun().ID, 1, production)

			require.NoError(t, err)
			require.Equal(t, store.RunOfKeptJob{}, kept)
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 2, rowsIn(t, path, "jobs"))
		})

		t.Run("a job that the store did not hold comes after the jobs of its run that the store holds, and the keep gives the repository and the commit of the run", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{deployRun()}, nil))

			kept, err := opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.NoError(t, err)
			require.Equal(t, store.RunOfKeptJob{Repository: ledger, HeadSHA: retryCommit.SHA, Held: true}, kept)
			expected := deployRun()
			expected.Jobs = append(expected.Jobs, production)
			require.Equal(t, []pipeline.Run{expected}, runsIn(t, opened, ledger.ID, retryCommit.SHA))
		})

		t.Run("the completed state of a job in progress replaces it, and the job keeps its place among the jobs of its run", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			staging := deployRun().Jobs[1]
			staging.Status = "completed"
			staging.Conclusion = "failure"
			staging.EndedAt = time.Date(2026, 11, 20, 9, 39, 58, 0, time.UTC)

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, staging)

			require.NoError(t, err)
			expected := deployRun()
			expected.Jobs[1] = staging
			require.Equal(t, []pipeline.Run{expected}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		inState := func(status, conclusion string) pipeline.Job {
			job := pipeline.Job{ID: 86201102, Name: "staging", Status: status, Conclusion: conclusion, StartedAt: time.Date(2026, 11, 20, 9, 31, 14, 0, time.UTC)}
			if conclusion != "" {
				job.EndedAt = time.Date(2026, 11, 20, 9, 39, 58, 0, time.UTC)
			}
			return job
		}
		withJob := func(job pipeline.Job) pipeline.Run {
			run := deployRun()
			run.Jobs = []pipeline.Job{job}
			return run
		}

		unchanged := []struct {
			name  string
			held  pipeline.Job
			given pipeline.Job
		}{
			{name: "a completed job is not replaced by a job in progress", held: inState("completed", "success"), given: inState("in_progress", "")},
			{name: "a completed job is not replaced by a queued job", held: inState("completed", "success"), given: inState("queued", "")},
			{name: "a job in progress is not replaced by a queued job", held: inState("in_progress", ""), given: inState("queued", "")},
			{name: "a job in progress is not replaced by a waiting job", held: inState("in_progress", ""), given: inState("waiting", "")},
		}
		for _, states := range unchanged {
			t.Run(states.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withJob(states.held)}, nil))

				_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, states.given)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Run{withJob(states.held)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		replaced := []struct {
			name  string
			held  pipeline.Job
			given pipeline.Job
		}{
			{name: "a queued job is replaced by a job in progress", held: inState("queued", ""), given: inState("in_progress", "")},
			{name: "a waiting job is replaced by a queued job, a state of the same rank", held: inState("waiting", ""), given: inState("queued", "")},
		}
		for _, states := range replaced {
			t.Run(states.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withJob(states.held)}, nil))

				_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, states.given)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Run{withJob(states.given)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		t.Run("the same job given twice leaves the same rows", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, production)
			require.NoError(t, err)

			_, err = opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.NoError(t, err)
			expected := deployRun()
			expected.Jobs = append(expected.Jobs, production)
			require.Equal(t, []pipeline.Run{expected}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 3, rowsIn(t, path, "jobs"))
		})

		t.Run("approvals to read after the keep", func(t *testing.T) {
			waiting := pipeline.Job{ID: 86201103, Name: "production", Status: "waiting", CreatedAt: time.Date(2026, 11, 20, 9, 34, 0, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 34, 0, 0, time.UTC)}
			waitingEU := pipeline.Job{ID: 86201104, Name: "production-eu", Status: "waiting", CreatedAt: time.Date(2026, 11, 20, 9, 34, 1, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 34, 1, 0, time.UTC)}
			inProgress := func(job pipeline.Job) pipeline.Job {
				job.Status = "in_progress"
				job.StartedAt = time.Date(2026, 11, 20, 9, 41, 7, 0, time.UTC)
				return job
			}
			completed := func(job pipeline.Job) pipeline.Job {
				job.Status, job.Conclusion = "completed", "success"
				job.EndedAt = time.Date(2026, 11, 20, 9, 44, 30, 0, time.UTC)
				return job
			}
			pending := pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}
			reviewed := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: time.Date(2026, 11, 20, 9, 41, 5, 0, time.UTC)}}
			reviewedStaging := pipeline.Approval{Environment: "staging", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC)}}
			reviewedBeforeTheWait := pipeline.Approval{Environment: "staging", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", ReviewedAt: time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)}}
			runWith := func(jobs ...pipeline.Job) pipeline.Run {
				run := deployRun()
				run.Jobs = append(run.Jobs, jobs...)
				return run
			}

			cases := []struct {
				name      string
				held      []pipeline.Job
				approvals []pipeline.Approval
				given     pipeline.Job
				toRead    bool
			}{
				{name: "a job that starts to wait tells to read the approvals of its run when the store holds no approval with no review", given: waiting, toRead: true},
				{name: "a job that starts to wait while the store holds only a reviewed approval of the attempt tells to read", approvals: []pipeline.Approval{reviewed}, given: waiting, toRead: true},
				{name: "a second job that starts to wait while the store holds an approval with no review tells no read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{pending}, given: waitingEU},
				{name: "a keep that repeats the status waiting while the store holds an approval with no review tells no read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{pending}, given: waiting},
				{name: "a keep that repeats the status waiting while the store holds no approval of the attempt tells to read again", held: []pipeline.Job{waiting}, given: waiting, toRead: true},
				{name: "a keep that moves the job out of waiting while the store holds an approval with no review tells to read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{pending}, given: inProgress(waiting), toRead: true},
				{name: "a keep that moves the job out of waiting while the store holds only a reviewed approval tells no read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{reviewed}, given: inProgress(waiting)},
				{name: "a keep that moves the job out of waiting while the store holds only a review from before the creation of the job, for example of another environment, tells to read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{reviewedBeforeTheWait}, given: inProgress(waiting), toRead: true},
				{name: "a keep that the rank of the held state refuses tells no read, also while another job of the attempt waits with no approval held", held: []pipeline.Job{inProgress(waiting), waitingEU}, given: waiting},
				{name: "a keep of a job that does not wait, while no job of the attempt waits, tells no read", given: inProgress(waiting)},
				{name: "a keep of a new job that does not wait, while the store holds an approval with no review, tells no read", held: []pipeline.Job{waiting}, approvals: []pipeline.Approval{pending}, given: inProgress(waitingEU)},
				{name: "a keep that moves the job out of waiting while the store holds no approval of the attempt tells to read, so a job that the backfill kept while it waits gets its approval", held: []pipeline.Job{waiting}, given: inProgress(waiting), toRead: true},
				{name: "a keep that moves the job out of waiting while another job of the attempt still waits and the store holds an approval with no review tells to read", held: []pipeline.Job{waiting, waitingEU}, approvals: []pipeline.Approval{pending}, given: inProgress(waiting), toRead: true},
				{name: "a keep that moves the job out of waiting while another job of the attempt still waits tells to read when the store holds a pending environment, also with a review of another environment from after the creation of the job", held: []pipeline.Job{waiting, waitingEU}, approvals: []pipeline.Approval{pending, reviewedStaging}, given: inProgress(waiting), toRead: true},
				{name: "a keep of a job while the store holds an approval with no review and no job of the attempt waits tells to read, so a read that failed at the end of the wait is tried again", held: []pipeline.Job{inProgress(waiting)}, approvals: []pipeline.Approval{pending}, given: completed(inProgress(waiting)), toRead: true},
			}
			for _, keep := range cases {
				t.Run(keep.name, func(t *testing.T) {
					opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
					installRepositories(t, opened, payments)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{runWith(keep.held...)}, nil))
					require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, keep.approvals))

					kept, err := opened.KeepJob(context.Background(), deployRun().ID, 2, keep.given)

					require.NoError(t, err)
					require.Equal(t, store.RunOfKeptJob{Repository: payments, HeadSHA: retryCommit.SHA, Held: true, MustReadApprovals: keep.toRead}, kept)
				})
			}
		})

		t.Run("error annotations to read after the keep", func(t *testing.T) {
			completedWith := func(conclusion string) pipeline.Job {
				staging := deployRun().Jobs[1]
				staging.Status, staging.Conclusion, staging.EndedAt = "completed", conclusion, time.Date(2026, 11, 20, 9, 36, 40, 0, time.UTC)
				return staging
			}
			withStaging := func(staging pipeline.Job) pipeline.Run {
				run := deployRun()
				run.Jobs[1] = staging
				return run
			}
			otherRunOfTheSameAttempt := ciRunWithFailedJobs()
			otherRunOfTheSameAttempt.Attempt = deployRun().Attempt

			cases := []struct {
				name      string
				held      pipeline.Run
				annotated []pipeline.Job
				given     pipeline.Job
				toRead    bool
			}{
				{name: "a keep that completes a job with the conclusion failure tells to read its error annotations", held: deployRun(), given: completedWith("failure"), toRead: true},
				{name: "a keep that completes a job with the conclusion timed_out, which is the state failure, tells to read its error annotations", held: deployRun(), given: completedWith("timed_out"), toRead: true},
				{name: "a keep that completes a job with the conclusion success tells no read", held: deployRun(), given: completedWith("success")},
				{name: "a keep that completes a job with the conclusion skipped tells no read", held: deployRun(), given: completedWith("skipped")},
				{name: "a keep that completes a job with the conclusion neutral tells no read", held: deployRun(), given: completedWith("neutral")},
				{name: "a keep that completes a job with the conclusion cancelled tells no read", held: deployRun(), given: completedWith("cancelled")},
				{name: "a keep of a job that has not completed tells no read", held: withStaging(pipeline.Job{ID: 86201102, Name: "staging", Status: "queued"}), given: deployRun().Jobs[1]},
				{name: "a keep of a failed job whose error annotations the store holds tells no read", held: withStaging(completedWith("failure")), annotated: []pipeline.Job{completedWith("failure")}, given: completedWith("failure")},
				{name: "a repeat of a failed job whose error annotations the store does not hold, as after a read that GitHub refused, tells to read again", held: withStaging(completedWith("failure")), given: completedWith("failure"), toRead: true},
				{name: "a keep that the rank of the held state refuses tells no read, also when the store holds the job as failed with no error annotations", held: withStaging(completedWith("failure")), given: deployRun().Jobs[1]},
				{
					name: "a failed job of an attempt that holds the error annotations of 20 jobs tells no read", held: withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 20)),
					annotated: failedDeployJobs(86202001, 20), given: completedWith("failure"),
				},
				{
					name: "a failed job of an attempt that holds the error annotations of 19 jobs tells to read, whatever the error annotations of the jobs of another run of the same attempt", held: withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 19)),
					annotated: append(failedDeployJobs(86202001, 19), otherRunOfTheSameAttempt.Jobs[:2]...), given: completedWith("failure"), toRead: true,
				},
			}
			for _, keep := range cases {
				t.Run(keep.name, func(t *testing.T) {
					opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
					installRepositories(t, opened, payments)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{keep.held, otherRunOfTheSameAttempt}, nil))
					keepReadsOf(t, opened, keep.annotated)

					kept, err := opened.KeepJob(context.Background(), deployRun().ID, 2, keep.given)

					require.NoError(t, err)
					require.Equal(t, store.RunOfKeptJob{Repository: payments, HeadSHA: retryCommit.SHA, Held: true, MustReadAnnotations: keep.toRead}, kept)
				})
			}

			t.Run("a failed job of a run that the store does not hold tells no read", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))

				kept, err := opened.KeepJob(context.Background(), deployRun().ID, 2, completedWith("failure"))

				require.NoError(t, err)
				require.Equal(t, store.RunOfKeptJob{}, kept)
			})
		})

		t.Run("a job that the store refuses gives an error that names the job and the run, and the run keeps the jobs that the store holds", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)
			staging := deployRun().Jobs[1]
			staging.Status = "completed"
			staging.Conclusion = "success"

			_, err = opened.KeepJob(context.Background(), deployRun().ID, 2, staging)

			require.ErrorContains(t, err, "the server cannot keep the job 86201102 of the run 30433650")
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a new job that the store refuses gives an error that names the job and the run, and the run keeps the jobs that the store holds", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)

			_, err = opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.ErrorContains(t, err, "the server cannot keep the job 86201099 of the run 30433650")
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store that cannot read the jobs gives an error that names the job and the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE jobs RENAME TO jobs_aside`)
			require.NoError(t, err)

			_, err = opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.ErrorContains(t, err, "the server cannot keep the job 86201099 of the run 30433650")
		})

		t.Run("a store that cannot read the run of the job after the keep gives an error that names the job and the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE runs RENAME TO runs_aside`)
			require.NoError(t, err)
			staging := deployRun().Jobs[1]
			staging.Status = "completed"
			staging.Conclusion = "success"

			_, err = opened.KeepJob(context.Background(), deployRun().ID, 2, staging)

			require.ErrorContains(t, err, "the server cannot keep the job 86201102 of the run 30433650")
		})

		t.Run("waits while another connection holds the write lock of the store, and then keeps the job", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			holdWriteLock(t, path, 300*time.Millisecond)

			_, err := opened.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.NoError(t, err)
			expected := deployRun()
			expected.Jobs = append(expected.Jobs, production)
			require.Equal(t, []pipeline.Run{expected}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store that cannot keep the job gives an error that names the job and the run", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.KeepJob(context.Background(), deployRun().ID, 2, production)

			require.ErrorContains(t, err, "the server cannot keep the job 86201099 of the run 30433650")
		})
	})

	t.Run("keep approvals", func(t *testing.T) {
		production := pipeline.Approval{
			Environment: "production",
			Reviewers:   []pipeline.Reviewer{{Name: "hubot"}, {Name: "Release Managers", Team: true}, {Name: "octocat"}},
		}
		staging := pipeline.Approval{
			Environment: "staging",
			Review:      &pipeline.Review{Approved: false, ReviewedBy: "hubot", Comment: "Not during the freeze", ReviewedAt: time.Date(2026, 11, 20, 9, 35, 40, 0, time.UTC)},
		}
		withApprovals := func(run pipeline.Run, approvals ...pipeline.Approval) pipeline.Run {
			run.Approvals = approvals
			return run
		}

		t.Run("a keep for a run that the store holds at that attempt keeps the approvals, and the runs of the commit give them back with their environments, their reviewers in order, each team still a team, and their reviews with comment and time", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun(), deployRun()}, nil))

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production, staging})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{ciRun(), withApprovals(deployRun(), production, staging)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a review with no time comes back with no time", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			untimed := pipeline.Approval{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it"}}

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{untimed})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), untimed)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep replaces the approval of each environment that it names, with no regard to case, and an approval of the attempt that it does not name stays as it was", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production, staging}))
			newReviewers := pipeline.Approval{Environment: "Production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}}

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{newReviewers})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), newReviewers, staging)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("an approval with a review and no reviewer keeps the reviewers that the store held for its environment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production}))
			review := &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)}

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Review: review}})

			require.NoError(t, err)
			reviewedProduction := production
			reviewedProduction.Review = review
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), reviewedProduction)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("an approval with no review of an environment whose approval holds a review keeps that review, so a second wait of the environment in the attempt does not erase the review of the first", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			review := &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)}
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Review: review}}))

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}}})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), pipeline.Approval{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "mona"}}, Review: review})}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("an approval with no review and no reviewer replaces the reviewers that the store held for its environment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production}))

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production"}})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), pipeline.Approval{Environment: "production"})}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep for a run that the store does not hold, or holds at another attempt, keeps nothing", func(t *testing.T) {
			for _, run := range []struct {
				name    string
				id      int64
				attempt int
			}{
				{name: "a run that the store does not hold", id: releaseRun().ID, attempt: 1},
				{name: "another attempt of a run that the store holds", id: deployRun().ID, attempt: 1},
			} {
				t.Run(run.name, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "board.db")
					opened := openStore(t, path)
					installRepositories(t, opened, payments)
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))

					err := opened.KeepApprovals(context.Background(), run.id, run.attempt, []pipeline.Approval{production})

					require.NoError(t, err)
					require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
					require.Equal(t, 0, rowsIn(t, path, "approvals"))
				})
			}
		})

		t.Run("a newer attempt of a run removes the approvals of the earlier attempt", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production, staging}))
			third := deployRun()
			third.Attempt = 3
			third.Jobs = nil

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, third, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{third}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 0, rowsIn(t, path, "approvals"))
		})

		t.Run("a run that leaves the store takes its approvals with it", func(t *testing.T) {
			leaves := []struct {
				name  string
				leave func(t *testing.T, opened *store.Store)
			}{
				{
					name: "the deletion of old runs",
					leave: func(t *testing.T, opened *store.Store) {
						_, err := opened.DeleteRunsCreatedBefore(context.Background(), time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC))
						require.NoError(t, err)
					},
				},
				{
					name: "a commit that leaves",
					leave: func(t *testing.T, opened *store.Store) {
						require.NoError(t, opened.DeletePullRequest(context.Background(), payments.ID, refundRetry.Number))
					},
				},
				{
					name: "a repository that leaves",
					leave: func(t *testing.T, opened *store.Store) {
						keepDeliveries(t, opened, "removed")
						require.NoError(t, opened.MarkWorkedWith(context.Background(), "removed", github.InstallationChange{InstallationID: payments.InstallationID, Account: payments.Owner, Removed: []github.Repository{payments}}))
					},
				},
			}
			for _, leave := range leaves {
				t.Run(leave.name, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "board.db")
					opened := openStore(t, path)
					installRepositories(t, opened, payments)
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
					require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production, staging}))
					require.Equal(t, 2, rowsIn(t, path, "approvals"))

					leave.leave(t, opened)

					require.Equal(t, 0, rowsIn(t, path, "runs"))
					require.Equal(t, 0, rowsIn(t, path, "approvals"))
				})
			}
		})

		refused := []struct {
			name     string
			approval pipeline.Approval
		}{
			{name: "an approval with no review", approval: pipeline.Approval{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}}},
			{name: "an approval with a review", approval: staging},
		}
		for _, refusal := range refused {
			t.Run("a keep of "+refusal.name+" that the store refuses gives an error that names the run, and the store keeps the approvals that it held", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
				require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production}))
				_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON approvals WHEN NEW.environment = 'staging' BEGIN SELECT RAISE(ABORT, 'the store refuses approvals'); END`)
				require.NoError(t, err)

				err = opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{{Environment: "production"}, refusal.approval})

				require.ErrorContains(t, err, "the server cannot keep the approvals of the run 30433650")
				require.Equal(t, []pipeline.Run{withApprovals(deployRun(), production)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		t.Run("a keep whose end of the waits that it does not name the store refuses gives an error that names the run, and keeps no approval", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production}))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON approvals BEGIN SELECT RAISE(ABORT, 'the store refuses approvals'); END`)
			require.NoError(t, err)

			err = opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{staging})

			require.ErrorContains(t, err, "the server cannot keep the approvals of the run 30433650")
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), production)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store that cannot read the runs gives an error that names the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE runs RENAME TO runs_aside`)
			require.NoError(t, err)

			err = opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production})

			require.ErrorContains(t, err, "the server cannot keep the approvals of the run 30433650")
		})

		t.Run("waits while another connection holds the write lock of the store, and then keeps the approvals", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			holdWriteLock(t, path, 300*time.Millisecond)

			err := opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{production})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withApprovals(deployRun(), production)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})
	})

	t.Run("must read approvals", func(t *testing.T) {
		waiting := pipeline.Job{ID: 86201103, Name: "production", Status: "waiting", CreatedAt: time.Date(2026, 11, 20, 9, 34, 0, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 34, 0, 0, time.UTC)}
		withWaitingJob := func() pipeline.Run {
			run := deployRun()
			run.Jobs = append(run.Jobs, waiting)
			return run
		}

		cases := []struct {
			name      string
			run       pipeline.Run
			approvals []pipeline.Approval
			toRead    bool
		}{
			{name: "a run that the store kept with a job in the status waiting and no approval waits for its approvals to be read", run: withWaitingJob(), toRead: true},
			{
				name: "a run with a job in the status waiting and only reviewed approvals waits for its approvals to be read", run: withWaitingJob(),
				approvals: []pipeline.Approval{{Environment: "staging", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat"}}}, toRead: true,
			},
			{name: "a run with no job in the status waiting does not wait for its approvals to be read", run: deployRun()},
			{
				name: "a run whose approval with no review the store holds does not wait for its approvals to be read", run: withWaitingJob(),
				approvals: []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}},
			},
			{
				name: "a run whose approval with no review the store holds, while no job of it waits, must read its approvals, so a read that failed at the end of a wait is tried again", run: deployRun(),
				approvals: []pipeline.Approval{{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}}}, toRead: true,
			},
		}
		for _, held := range cases {
			t.Run(held.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{held.run}, nil))
				require.NoError(t, opened.KeepApprovals(context.Background(), held.run.ID, held.run.Attempt, held.approvals))

				toRead, err := opened.MustReadApprovals(context.Background(), held.run.ID, held.run.Attempt)

				require.NoError(t, err)
				require.Equal(t, held.toRead, toRead)
			})
		}

		t.Run("an approval with no review that a later read of the attempt does not name no longer holds back the read of a waiting job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withWaitingJob()}, nil))
			staging := pipeline.Approval{Environment: "staging"}
			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{staging}))
			heldBack, err := opened.MustReadApprovals(context.Background(), deployRun().ID, 2)
			require.NoError(t, err)

			require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, nil))

			toRead, err := opened.MustReadApprovals(context.Background(), deployRun().ID, 2)
			require.NoError(t, err)
			require.Equal(t, []bool{false, true}, []bool{heldBack, toRead})
			withStaging := withWaitingJob()
			withStaging.Approvals = []pipeline.Approval{staging}
			require.Equal(t, []pipeline.Run{withStaging}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run that the store does not hold, or holds at another attempt, does not wait for its approvals to be read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withWaitingJob()}, nil))

			notHeld, err := opened.MustReadApprovals(context.Background(), releaseRun().ID, 1)
			require.NoError(t, err)
			otherAttempt, err := opened.MustReadApprovals(context.Background(), deployRun().ID, 1)
			require.NoError(t, err)

			require.Equal(t, []bool{false, false}, []bool{notHeld, otherAttempt})
		})

		t.Run("a store that cannot read the approvals gives an error that names the run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withWaitingJob()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE approvals RENAME TO approvals_aside`)
			require.NoError(t, err)

			_, err = opened.MustReadApprovals(context.Background(), deployRun().ID, 2)

			require.ErrorContains(t, err, "the run 30433650")
		})
	})

	t.Run("keep annotations", func(t *testing.T) {
		retryUndefined := pipeline.Annotation{
			Message: "undefined: backoff (typecheck)",
			Path:    "internal/invoices/retry.go",
			Line:    43,
			URL:     "https://github.com/octo-org/payments/blob/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/internal/invoices/retry.go#L43",
		}
		exitCode := pipeline.Annotation{Message: "Process completed with exit code 1."}
		missingReturn := pipeline.Annotation{
			Message: "missing return (typecheck)",
			Path:    "internal/cards/scheme.go",
			Line:    12,
			URL:     "https://github.com/octo-org/payments/blob/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/internal/cards/scheme.go#L12",
		}
		withAnnotations := func(run pipeline.Run, annotations ...pipeline.JobAnnotations) pipeline.Run {
			run.JobAnnotations = annotations
			return run
		}

		t.Run("a keep for a job that the store holds keeps its error annotations, and the runs of the commit give them back with the run of the job, each with its message, path, line and address, in the order of the keep, with the count of the others", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs(), deployRun()}, nil))
			build := pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{retryUndefined, exitCode, missingReturn}, More: 4}

			err := opened.KeepAnnotations(context.Background(), build)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withAnnotations(ciRunWithFailedJobs(), build), deployRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("the runs give the error annotations of the jobs of a run in the order of the jobs, whatever the order of the keeps and of the IDs of the jobs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			run := ciRun()
			run.Conclusion = "failure"
			run.Jobs = []pipeline.Job{completedJob(86200953, "test (linux)", "failure"), completedJob(86200950, "build", "failure"), completedJob(86200952, "lint", "failure")}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{run}, nil))
			test := pipeline.JobAnnotations{JobID: 86200953, Annotations: []pipeline.Annotation{exitCode}}
			build := pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{retryUndefined}}
			lint := pipeline.JobAnnotations{JobID: 86200952, Annotations: []pipeline.Annotation{missingReturn}}
			require.NoError(t, opened.KeepAnnotations(context.Background(), lint))
			require.NoError(t, opened.KeepAnnotations(context.Background(), test))

			err := opened.KeepAnnotations(context.Background(), build)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withAnnotations(run, test, build, lint)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep replaces the error annotations that the store held for the job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))
			require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{retryUndefined, missingReturn}, More: 1}))
			again := pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}

			err := opened.KeepAnnotations(context.Background(), again)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withAnnotations(ciRunWithFailedJobs(), again)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep with no error annotation keeps the read, so the runs give the job a read with no annotation, and the job no longer waits for a read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))

			err := opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withAnnotations(ciRunWithFailedJobs(), pipeline.JobAnnotations{JobID: 86200950})}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			toRead, err := opened.AnnotationsToRead(context.Background(), ciRun().ID, 1)
			require.NoError(t, err)
			kept, err := opened.KeepJob(context.Background(), ciRun().ID, 1, ciRunWithFailedJobs().Jobs[0])
			require.NoError(t, err)
			require.Equal(t, []int64{86200951}, toRead)
			require.False(t, kept.MustReadAnnotations)
		})

		t.Run("a keep for a job that the store does not hold keeps nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))

			err := opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86209999, Annotations: []pipeline.Annotation{exitCode}})

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "job_annotations"))
			require.Equal(t, []pipeline.Run{ciRunWithFailedJobs()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a keep for a job of an attempt that holds the error annotations of 20 other jobs keeps nothing, and a keep that replaces the error annotations of one of those 20 jobs keeps them", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 21))}, nil))
			keepReadsOf(t, opened, failedDeployJobs(86202001, 20))
			first := pipeline.JobAnnotations{JobID: 86202001, Annotations: []pipeline.Annotation{exitCode}}

			overTheCap := opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86202021, Annotations: []pipeline.Annotation{exitCode}})
			replaced := opened.KeepAnnotations(context.Background(), first)

			require.Equal(t, []error{nil, nil}, []error{overTheCap, replaced})
			kept := runsIn(t, opened, payments.ID, retryCommit.SHA)[0].JobAnnotations
			require.Equal(t, []any{20, first, int64(86202020)}, []any{len(kept), kept[0], kept[len(kept)-1].JobID})
		})

		t.Run("a keep for the 20th job of an attempt keeps it, whatever the error annotations of another run of the same attempt", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			otherRunOfTheSameAttempt := ciRunWithFailedJobs()
			otherRunOfTheSameAttempt.Attempt = deployRun().Attempt
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 20)), otherRunOfTheSameAttempt}, nil))
			keepReadsOf(t, opened, append(failedDeployJobs(86202001, 19), otherRunOfTheSameAttempt.Jobs[:2]...))

			err := opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86202020, Annotations: []pipeline.Annotation{exitCode}})

			require.NoError(t, err)
			require.Equal(t, 22, rowsIn(t, path, "job_annotations"))
		})

		t.Run("a newer attempt of a run removes the error annotations of the jobs of the earlier attempt", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			withFailedJobs := withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 2))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withFailedJobs}, nil))
			keepReadsOf(t, opened, failedDeployJobs(86202001, 2))
			third := deployRun()
			third.Attempt = 3
			third.Jobs = nil

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, third, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{third}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, 0, rowsIn(t, path, "job_annotations"))
		})

		t.Run("a run that leaves the store takes the error annotations of its jobs with it", func(t *testing.T) {
			leaves := []struct {
				name  string
				leave func(t *testing.T, opened *store.Store)
			}{
				{
					name: "the deletion of old runs",
					leave: func(t *testing.T, opened *store.Store) {
						_, err := opened.DeleteRunsCreatedBefore(context.Background(), time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC))
						require.NoError(t, err)
					},
				},
				{
					name: "a commit that leaves",
					leave: func(t *testing.T, opened *store.Store) {
						require.NoError(t, opened.DeletePullRequest(context.Background(), payments.ID, refundRetry.Number))
					},
				},
				{
					name: "a repository that leaves",
					leave: func(t *testing.T, opened *store.Store) {
						keepDeliveries(t, opened, "removed")
						require.NoError(t, opened.MarkWorkedWith(context.Background(), "removed", github.InstallationChange{InstallationID: payments.InstallationID, Account: payments.Owner, Removed: []github.Repository{payments}}))
					},
				},
			}
			for _, leave := range leaves {
				t.Run(leave.name, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "board.db")
					opened := openStore(t, path)
					installRepositories(t, opened, payments)
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{ciRunWithFailedJobs()}, nil))
					keepReadsOf(t, opened, ciRunWithFailedJobs().Jobs[:2])
					require.Equal(t, 2, rowsIn(t, path, "job_annotations"))

					leave.leave(t, opened)

					require.Equal(t, 0, rowsIn(t, path, "runs"))
					require.Equal(t, 0, rowsIn(t, path, "job_annotations"))
				})
			}
		})

		t.Run("a keep that the store refuses gives an error that names the job, and the store keeps the error annotations that it held", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))
			held := pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{retryUndefined}}
			require.NoError(t, opened.KeepAnnotations(context.Background(), held))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON job_annotations BEGIN SELECT RAISE(ABORT, 'the store refuses error annotations'); END`)
			require.NoError(t, err)

			err = opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}})

			require.ErrorContains(t, err, "the server cannot keep the error annotations of the job 86200950")
			require.Equal(t, []pipeline.Run{withAnnotations(ciRunWithFailedJobs(), held)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("waits while another connection holds the write lock of the store, and then keeps the error annotations", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))
			holdWriteLock(t, path, 300*time.Millisecond)
			build := pipeline.JobAnnotations{JobID: 86200950, Annotations: []pipeline.Annotation{exitCode}}

			err := opened.KeepAnnotations(context.Background(), build)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{withAnnotations(ciRunWithFailedJobs(), build)}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})
	})

	t.Run("annotations to read", func(t *testing.T) {
		t.Run("gives the failed jobs of the attempt whose error annotations the store does not hold, in the order of the jobs, and no job that succeeded, was skipped or cancelled, or has not completed", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			run := ciRun()
			run.Conclusion = "failure"
			run.Jobs = []pipeline.Job{
				completedJob(86200953, "test (linux)", "failure"),
				completedJob(86200960, "vet", "success"),
				completedJob(86200950, "build", "failure"),
				completedJob(86200961, "docs", "skipped"),
				completedJob(86200962, "e2e", "cancelled"),
				completedJob(86200963, "release notes", "neutral"),
				completedJob(86200952, "lint", "timed_out"),
				{ID: 86200954, Name: "bench", Status: "in_progress", StartedAt: time.Date(2026, 11, 20, 9, 14, 16, 0, time.UTC)},
				completedJob(86200955, "coverage", "failure"),
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{run}, nil))
			keepReadsOf(t, opened, run.Jobs[8:])

			toRead, err := opened.AnnotationsToRead(context.Background(), run.ID, 1)

			require.NoError(t, err)
			require.Equal(t, []int64{86200953, 86200950, 86200952}, toRead)
		})

		t.Run("gives at most as many failed jobs as bring the jobs of the attempt with error annotations to 20", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			run := withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 21))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{run}, nil))
			keepReadsOf(t, opened, failedDeployJobs(86202001, 18))

			toRead, err := opened.AnnotationsToRead(context.Background(), deployRun().ID, 2)

			require.NoError(t, err)
			require.Equal(t, []int64{86202019, 86202020}, toRead)
		})

		t.Run("an attempt that holds the error annotations of 20 jobs gives none", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			run := withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 22))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{run}, nil))
			keepReadsOf(t, opened, failedDeployJobs(86202001, 20))

			toRead, err := opened.AnnotationsToRead(context.Background(), deployRun().ID, 2)

			require.NoError(t, err)
			require.Empty(t, toRead)
		})

		t.Run("an attempt that the store does not hold gives none", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{withMoreJobsOf(deployRun(), failedDeployJobs(86202001, 2))}, nil))

			otherAttempt, err := opened.AnnotationsToRead(context.Background(), deployRun().ID, 1)
			require.NoError(t, err)
			notHeld, err := opened.AnnotationsToRead(context.Background(), releaseRun().ID, 1)
			require.NoError(t, err)

			require.Equal(t, [][]int64{nil, nil}, [][]int64{otherAttempt, notHeld})
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "a table of error annotations that the store cannot read", change: `ALTER TABLE job_annotations RENAME TO job_annotations_aside`},
			{
				name: "a job with no status",
				change: `ALTER TABLE jobs RENAME TO jobs_aside;
					CREATE VIEW jobs AS SELECT id, run_id, run_attempt, position, NULL AS status, conclusion FROM jobs_aside`,
			},
			{
				name: "a later job that the store cannot read",
				change: `ALTER TABLE jobs RENAME TO jobs_aside;
					CREATE VIEW jobs AS SELECT id, run_id, run_attempt, position, CASE WHEN position = 1 THEN json('not json') ELSE status END AS status, conclusion FROM jobs_aside`,
			},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the run", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRunWithFailedJobs()}, nil))
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				toRead, err := opened.AnnotationsToRead(context.Background(), ciRun().ID, 1)

				require.Nil(t, toRead)
				require.ErrorContains(t, err, "the server cannot read the jobs of the run 30433642")
			})
		}
	})

	t.Run("commits", func(t *testing.T) {
		t.Run("gives the commits of the repository newest first by their time, whatever the order in which the store kept them, and not the commits of another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: time.Date(2026, 11, 20, 9, 16, 40, 0, time.UTC), Parents: []string{retryCommit.SHA}}
			ledgerCommit := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds", Author: "Grace Hopper", CommittedAt: time.Date(2026, 11, 20, 9, 18, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, ledgerCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, nil, nil))

			commits, err := opened.Commits(context.Background(), payments.ID, math.MaxInt)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeCommit, logRetry, retryCommit}, commits)
		})

		t.Run("commits with the same time come in the order that the store kept them", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			sameTime := time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC)
			first := pipeline.Commit{SHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: sameTime}
			second := pipeline.Commit{SHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Subject: "Bump the Go version", Author: "Grace Hopper", CommittedAt: sameTime}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, first, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, second, nil, nil))

			commits, err := opened.Commits(context.Background(), payments.ID, math.MaxInt)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{first, second, retryCommit}, commits)
		})

		t.Run("gives at most the number of commits asked, the newest, with commits of the same time in the order that the store kept them", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			sameTime := time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC)
			first := pipeline.Commit{SHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: sameTime}
			second := pipeline.Commit{SHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Subject: "Bump the Go version", Author: "Grace Hopper", CommittedAt: sameTime}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, first, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, second, nil, nil))

			commits, err := opened.Commits(context.Background(), payments.ID, 2)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{first, second}, commits)
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "a time of a commit that does not parse", change: `UPDATE commits SET committed_at = 'yesterday'`},
			{name: "parents of a commit that are not a list", change: `UPDATE commits SET parents = 'the merge base'`},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the repository, and no commits", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				commits, err := opened.Commits(context.Background(), payments.ID, math.MaxInt)

				require.Nil(t, commits)
				require.ErrorContains(t, err, "the server cannot read the commits of the repository 718302541")
			})
		}

		t.Run("a store that cannot read its commits gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.Commits(context.Background(), payments.ID, math.MaxInt)

			require.ErrorContains(t, err, "the server cannot read the commits of the repository 718302541")
		})
	})

	t.Run("commit", func(t *testing.T) {
		t.Run("gives a commit of the default branch of the repository by its SHA, with its subject, author, time and parents, as a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, nil, nil))

			commit, found, err := opened.Commit(context.Background(), payments.ID, mergeCommit.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: mergeCommit, OnDefaultBranch: true}, commit)
		})

		t.Run("gives the head commit of an open pull request, which is not a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			commit, found, err := opened.Commit(context.Background(), payments.ID, refundRetryHead.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: refundRetryHead, OnDefaultBranch: false}, commit)
		})

		t.Run("gives a commit of a backfilled branch as a commit of a backfilled branch, also when it is the head commit of an open pull request", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, refundRetryHead, nil)

			commit, found, err := opened.Commit(context.Background(), payments.ID, refundRetryHead.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: refundRetryHead, OnBackfilledBranch: true}, commit)
		})

		t.Run("a commit of a branch whose backfill has not finished, as after a backfill that stopped, is not a commit of a backfilled branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, refundRetryHead, nil, nil))

			commit, found, err := opened.Commit(context.Background(), payments.ID, refundRetryHead.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: refundRetryHead}, commit)
		})

		t.Run("a commit of a branch whose backfill has not finished is not a commit of a backfilled branch, also when a branch with the same name in another repository is backfilled", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, refundRetryHead, nil, nil))
			keepBranches(t, opened, ledger.ID, releaseBranch)
			markBranchToBackfill(t, opened, ledger.ID, releaseBranch.Name)
			require.NoError(t, opened.MarkBranchBackfilled(context.Background(), ledger.ID, releaseBranch.Name, time.Now(), nil))

			commit, found, err := opened.Commit(context.Background(), payments.ID, refundRetryHead.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: refundRetryHead}, commit)
		})

		t.Run("a commit of the default branch whose SHA a branch of another repository holds is not a commit of a backfilled branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBackfilledBranch(t, opened, ledger.ID, releaseBranch, retryCommit, nil)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			commit, found, err := opened.Commit(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: retryCommit, OnDefaultBranch: true}, commit)
		})

		t.Run("a SHA that the store holds only for another repository gives no commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, nil, nil))

			_, found, err := opened.Commit(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.False(t, found)
		})

		t.Run("a SHA that the store does not hold gives no commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			_, found, err := opened.Commit(context.Background(), payments.ID, mergeCommit.SHA)

			require.NoError(t, err)
			require.False(t, found)
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "a time of the commit that does not parse", change: `UPDATE commits SET committed_at = 'yesterday'`},
			{name: "parents of the commit that are not a list", change: `UPDATE commits SET parents = 'the merge base'`},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the commit and the repository", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				_, found, err := opened.Commit(context.Background(), payments.ID, retryCommit.SHA)

				require.False(t, found)
				require.ErrorContains(t, err, "the server cannot read the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
			})
		}

		t.Run("a store that cannot read its commits gives an error that names the commit", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, found, err := closed.Commit(context.Background(), payments.ID, retryCommit.SHA)

			require.False(t, found)
			require.ErrorContains(t, err, "the server cannot read the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541")
		})
	})

	t.Run("runs", func(t *testing.T) {
		t.Run("gives only the runs of that commit of that repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			otherCommit := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
			otherRun := ciRun()
			otherRun.ID = 30433700
			otherRun.Jobs = []pipeline.Job{{ID: 86201200, Name: "build", Status: "queued"}}
			ledgerRun := ciRun()
			ledgerRun.ID = 30433800
			ledgerRun.Jobs = nil
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, otherCommit, []pipeline.Run{otherRun}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{ledgerRun}, nil))

			runs, err := opened.Runs(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{deployRun()}, runs)
		})

		t.Run("a store that cannot read its runs gives an error that names the commit", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.Runs(context.Background(), payments.ID, retryCommit.SHA)

			require.ErrorContains(t, err, "the server cannot read the runs of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "an attempt that is not a number", change: `UPDATE runs SET attempt = 'second' WHERE id = 30433650`},
			{name: "a creation time of a run that does not parse", change: `UPDATE runs SET created_at = 'yesterday' WHERE id = 30433650`},
			{name: "a start time of a run that does not parse", change: `UPDATE runs SET started_at = 'yesterday' WHERE id = 30433650`},
			{name: "an end time of a run that does not parse", change: `UPDATE runs SET ended_at = 'yesterday' WHERE id = 30433650`},
			{name: "a creation time of a job that does not parse", change: `UPDATE jobs SET created_at = 'yesterday' WHERE id = 86201102`},
			{name: "a start time of a job that does not parse", change: `UPDATE jobs SET started_at = 'yesterday' WHERE id = 86201102`},
			{name: "an end time of a job that does not parse", change: `UPDATE jobs SET ended_at = 'yesterday' WHERE id = 86201102`},
			{name: "a count of steps of a job that is not a number", change: `UPDATE jobs SET step_count = 'six' WHERE id = 86201102`},
			{name: "an approval whose review is neither approved nor rejected", change: `UPDATE approvals SET approved = 'maybe' WHERE environment = 'production'`},
			{name: "reviewers of an approval that are not a JSON list", change: `UPDATE approvals SET reviewers = 'octocat' WHERE environment = 'production'`},
			{name: "a time of a review that does not parse", change: `UPDATE approvals SET reviewed_at = 'yesterday' WHERE environment = 'production'`},
			{name: "a table of approvals that the store cannot read", change: `ALTER TABLE approvals RENAME TO approvals_aside`},
			{
				name: "a later approval of a run that the store cannot read",
				change: `ALTER TABLE approvals RENAME TO approvals_aside;
					CREATE VIEW approvals AS SELECT run_id, run_attempt, environment, CASE WHEN environment = 'staging' THEN json('not json') ELSE reviewers END AS reviewers, approved, reviewed_by, comment, reviewed_at FROM approvals_aside`,
			},
			{name: "a count of the other error annotations of a job that is not a number", change: `UPDATE job_annotations SET more = 'four' WHERE job_id = 86201101`},
			{name: "error annotations of a job that are not a JSON list", change: `UPDATE job_annotations SET annotations = 'undefined: backoff' WHERE job_id = 86201101`},
			{name: "a table of error annotations that the store cannot read", change: `ALTER TABLE job_annotations RENAME TO job_annotations_aside`},
			{
				name: "later error annotations of a run that the store cannot read",
				change: `ALTER TABLE job_annotations RENAME TO job_annotations_aside;
					CREATE VIEW job_annotations AS SELECT job_id, CASE WHEN job_id = 86201102 THEN json('not json') ELSE annotations END AS annotations, more FROM job_annotations_aside`,
			},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the commit", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
				require.NoError(t, opened.KeepApprovals(context.Background(), deployRun().ID, 2, []pipeline.Approval{
					{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)}},
					{Environment: "staging", Reviewers: []pipeline.Reviewer{{Name: "hubot"}}},
				}))
				keepReadsOf(t, opened, deployRun().Jobs)
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				runs, err := opened.Runs(context.Background(), payments.ID, retryCommit.SHA)

				require.Nil(t, runs)
				require.ErrorContains(t, err, "the server cannot read the runs of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
			})
		}

		t.Run("a store that cannot read the jobs of a run gives an error that names the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE jobs RENAME TO jobs_aside`)
			require.NoError(t, err)

			_, err = opened.Runs(context.Background(), payments.ID, retryCommit.SHA)

			require.ErrorContains(t, err, "the server cannot read the runs of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})
	})

	t.Run("runs not completed", func(t *testing.T) {
		withoutJobs := func(run pipeline.Run) pipeline.Run {
			run.Jobs = nil
			return run
		}
		runWithStatus := func(id int64, status string) pipeline.Run {
			run := ciRun()
			run.ID = id
			run.Status = status
			run.Conclusion = ""
			run.EndedAt = time.Time{}
			run.Jobs = nil
			return run
		}

		t.Run("gives each run of the repository whose status is not completed, queued, in progress, waiting or any other, with the SHA of its commit, its run name and its head branch and without its jobs, and no completed run and no run of another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{runWithStatus(30433700, "queued"), runWithStatus(30433710, "waiting"), runWithStatus(30433720, "requested")}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{runWithStatus(30433800, "in_progress")}, nil))

			runs, err := opened.RunsNotCompleted(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: retryCommit.SHA, Run: withoutJobs(deployRun())},
				{HeadSHA: logRetry.SHA, Run: runWithStatus(30433700, "queued")},
				{HeadSHA: logRetry.SHA, Run: runWithStatus(30433710, "waiting")},
				{HeadSHA: logRetry.SHA, Run: runWithStatus(30433720, "requested")},
			}, runs)
		})

		t.Run("a run counts by its last attempt: a run whose first attempt completed counts at a second attempt that is queued", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			secondAttempt := runWithStatus(ciRun().ID, "queued")
			secondAttempt.Attempt = 2
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, secondAttempt, nil))

			runs, err := opened.RunsNotCompleted(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{{HeadSHA: retryCommit.SHA, Run: secondAttempt}}, runs)
		})

		t.Run("a run of the head commit of an open pull request counts, as a run of a commit of the default branch does", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{runWithStatus(30433900, "in_progress")}, nil))

			runs, err := opened.RunsNotCompleted(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{{HeadSHA: refundRetryHead.SHA, Run: runWithStatus(30433900, "in_progress")}}, runs)
		})

		t.Run("a repository with no run that is not completed gives none, and no error", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))

			runs, err := opened.RunsNotCompleted(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Empty(t, runs)
		})

		t.Run("a store that cannot read its runs gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.RunsNotCompleted(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot read the runs that are not completed of the repository 718302541")
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "an attempt that is not a number", change: `UPDATE runs SET attempt = 'second' WHERE id = 30433650`},
			{name: "a creation time that does not parse", change: `UPDATE runs SET created_at = 'yesterday' WHERE id = 30433650`},
			{name: "a start time that does not parse", change: `UPDATE runs SET started_at = 'yesterday' WHERE id = 30433650`},
			{name: "an end time that does not parse", change: `UPDATE runs SET ended_at = 'yesterday' WHERE id = 30433650`},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the repository, and no runs", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, nil))
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				runs, err := opened.RunsNotCompleted(context.Background(), payments.ID)

				require.Nil(t, runs)
				require.ErrorContains(t, err, "the server cannot read the runs that are not completed of the repository 718302541")
			})
		}
	})

	t.Run("runs that can hold concurrency groups", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
		runWithStatus := func(id int64, status string, createdAt time.Time) pipeline.Run {
			run := ciRun()
			run.ID = id
			run.Status = status
			run.Conclusion = ""
			run.CreatedAt = createdAt
			run.StartedAt = createdAt.Add(5 * time.Second)
			run.EndedAt = time.Time{}
			run.Jobs = nil
			return run
		}

		t.Run("gives each run of the repository on any commit whose status is in progress, queued or waiting, the newest first by creation, with the SHA of its commit, its head branch and its jobs, and no pending, requested or completed run and no run of another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			queued := runWithStatus(30433700, "queued", time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC))
			queued.HeadBranch = "log-retry"
			queued.Jobs = []pipeline.Job{{ID: 86201200, Name: "build", Status: "queued", CreatedAt: time.Date(2026, 11, 20, 9, 40, 3, 0, time.UTC)}}
			waiting := runWithStatus(30433710, "waiting", time.Date(2026, 11, 20, 9, 25, 0, 0, time.UTC))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{
				queued,
				waiting,
				runWithStatus(30433720, "pending", time.Date(2026, 11, 20, 9, 45, 0, 0, time.UTC)),
				runWithStatus(30433730, "requested", time.Date(2026, 11, 20, 9, 46, 0, 0, time.UTC)),
			}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{runWithStatus(30433800, "in_progress", time.Date(2026, 11, 20, 9, 50, 0, 0, time.UTC))}, nil))

			runs, err := opened.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: logRetry.SHA, Run: queued},
				{HeadSHA: logRetry.SHA, Run: waiting},
				{HeadSHA: retryCommit.SHA, Run: deployRun()},
			}, runs)
		})

		t.Run("two runs created at the same time come the one with the higher ID first", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			first := runWithStatus(30433700, "in_progress", time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC))
			newest := runWithStatus(30433690, "in_progress", time.Date(2026, 11, 20, 9, 50, 0, 0, time.UTC))
			second := runWithStatus(30433710, "in_progress", time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{first, newest, second}, nil))

			runs, err := opened.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: retryCommit.SHA, Run: newest},
				{HeadSHA: retryCommit.SHA, Run: second},
				{HeadSHA: retryCommit.SHA, Run: first},
			}, runs)
		})

		t.Run("gives the run and each of its jobs the concurrency group that the workflow file kept for the run gives them on the commit of the run, and a run whose file the store does not hold no group", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			deployFile := github.WorkflowFile{
				BlobSHA: "7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e",
				Content: "name: Deploy\non: push\nconcurrency: deploy-${{ github.sha }}\njobs:\n" +
					"  staging:\n    runs-on: ubuntu-latest\n    concurrency:\n      group: staging-${{ github.repository }}\n    steps:\n      - run: ./deploy\n" +
					"  smoke:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./smoke\n",
			}
			deploying := runWithStatus(30433700, "in_progress", time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC))
			deploying.WorkflowName, deploying.WorkflowPath = "Deploy", deployWorkflowPath
			deploying.Jobs = []pipeline.Job{
				{ID: 86201200, Name: "staging", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 40, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 40, 6, 0, time.UTC)},
				{ID: 86201201, Name: "smoke", Status: "queued", CreatedAt: time.Date(2026, 11, 20, 9, 40, 3, 0, time.UTC)},
			}
			deployingLater := runWithStatus(30433710, "queued", time.Date(2026, 11, 20, 9, 45, 0, 0, time.UTC))
			deployingLater.WorkflowName, deployingLater.WorkflowPath = "Deploy", deployWorkflowPath
			ciFile := github.WorkflowFile{
				BlobSHA: "1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f",
				Content: "name: CI\non: push\nconcurrency: ci-${{ github.ref }}\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n",
			}
			building := runWithStatus(30433720, "in_progress", time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC))
			building.HeadBranch = "log-retry"
			building.Jobs = []pipeline.Job{{ID: 86201300, Name: "build", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 30, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 30, 6, 0, time.UTC)}}
			linting := runWithStatus(30433730, "in_progress", time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC))
			linting.WorkflowName, linting.WorkflowPath = "Lint", ".github/workflows/lint.yml"
			linting.Jobs = []pipeline.Job{{ID: 86201400, Name: "lint", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 20, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 20, 6, 0, time.UTC)}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deploying}, github.WorkflowFiles{deployWorkflowPath: deployFile}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{deployingLater, building, linting}, github.WorkflowFiles{deployWorkflowPath: deployFile, ciWorkflowPath: ciFile}))

			runs, err := opened.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

			require.NoError(t, err)
			deployingLater.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "deploy-2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"}
			deploying.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "deploy-3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}
			deploying.Jobs[0].ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "staging-octo-org/payments"}
			building.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "ci-refs/heads/log-retry"}
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: logRetry.SHA, Run: deployingLater},
				{HeadSHA: retryCommit.SHA, Run: deploying},
				{HeadSHA: logRetry.SHA, Run: building},
				{HeadSHA: logRetry.SHA, Run: linting},
			}, runs)
		})

		t.Run("gives at most the 100 newest runs by creation, each with all its jobs, whatever the order of their IDs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			var kept []pipeline.Run
			var newest []github.RunOfCommit
			for i := range 101 {
				createdAt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Minute)
				run := runWithStatus(30440000+int64(i*37%101), "in_progress", createdAt)
				run.Jobs = []pipeline.Job{
					{ID: 86300000 + 2*int64(i), Name: "build", Status: "in_progress", CreatedAt: createdAt.Add(time.Second), StartedAt: createdAt.Add(2 * time.Second)},
					{ID: 86300001 + 2*int64(i), Name: "test", Status: "queued", CreatedAt: createdAt.Add(time.Second)},
				}
				kept = append(kept, run)
				if i < 100 {
					newest = append(newest, github.RunOfCommit{HeadSHA: retryCommit.SHA, Run: run})
				}
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, kept, nil))

			runs, err := opened.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, newest, runs)
		})

		t.Run("a store of this version with no index of the runs by status gets it at its next open, so the read finds the runs by their status and not by a scan of every run of the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			made, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, made.Close())
			_, err = asOperator(t, path).Exec(`DROP INDEX runs_by_status`)
			require.NoError(t, err)

			reopened := openStore(t, path)
			installRepositories(t, reopened, payments)

			var plan []string
			rows, err := asOperator(t, path).Query(`EXPLAIN QUERY PLAN SELECT id FROM runs WHERE repository_id = ? AND status IN (SELECT value FROM json_each(?))`, payments.ID, `["in_progress"]`)
			require.NoError(t, err)
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id, parent, notUsed int
				var detail string
				require.NoError(t, rows.Scan(&id, &parent, &notUsed, &detail))
				plan = append(plan, detail)
			}
			require.Contains(t, plan, "SEARCH runs USING INDEX runs_by_status (repository_id=? AND status=?)")
		})

		t.Run("a store of this version that cannot make the index of the runs by status does not open, and names the store", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			made, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, made.Close())
			_, err = asOperator(t, path).Exec(`DROP INDEX runs_by_status; CREATE TABLE runs_by_status (id INTEGER)`)
			require.NoError(t, err)

			_, err = store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
		})

		t.Run("a store that cannot read its runs gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot read the runs that can hold a concurrency group of the repository 718302541")
		})

		damages := []struct {
			name   string
			change string
		}{
			{name: "an attempt that is not a number", change: `UPDATE runs SET attempt = 'second' WHERE id = 30433650`},
			{name: "a creation time of a run that does not parse", change: `UPDATE runs SET created_at = 'yesterday' WHERE id = 30433650`},
			{name: "a start time of a run that does not parse", change: `UPDATE runs SET started_at = 'yesterday' WHERE id = 30433650`},
			{name: "an end time of a run that does not parse", change: `UPDATE runs SET ended_at = 'yesterday' WHERE id = 30433650`},
			{name: "a creation time of a job that does not parse", change: `UPDATE jobs SET created_at = 'yesterday' WHERE id = 86201102`},
			{name: "a start time of a job that does not parse", change: `UPDATE jobs SET started_at = 'yesterday' WHERE id = 86201102`},
			{name: "an end time of a job that does not parse", change: `UPDATE jobs SET ended_at = 'yesterday' WHERE id = 86201102`},
			{name: "a count of steps of a job that is not a number", change: `UPDATE jobs SET step_count = 'six' WHERE id = 86201102`},
			{
				name: "a later job of a run that the store cannot read",
				change: `ALTER TABLE jobs RENAME TO jobs_aside;
					CREATE VIEW jobs AS SELECT id, run_id, run_attempt, position, CASE WHEN id = 86201102 THEN json('not json') ELSE name END AS name, status, conclusion, created_at, started_at, ended_at, failed_step_number, failed_step_name, step_count FROM jobs_aside`,
			},
			{
				name: "a job of an older run that the store cannot read",
				change: `ALTER TABLE jobs RENAME TO jobs_aside;
					CREATE VIEW jobs AS SELECT id, run_id, run_attempt, position, CASE WHEN id = 86201101 THEN json('not json') ELSE name END AS name, status, conclusion, created_at, started_at, ended_at, failed_step_number, failed_step_name, step_count FROM jobs_aside`,
			},
			{name: "a table of workflow files that the store cannot read", change: `ALTER TABLE workflow_files RENAME TO workflow_files_aside`},
		}
		for _, damage := range damages {
			t.Run(damage.name+" in the store gives an error that names the repository, and no runs", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				newer := deployRun()
				newer.ID, newer.CreatedAt = 30433660, deployRun().CreatedAt.Add(time.Minute)
				newer.Jobs = []pipeline.Job{{ID: 86201201, Name: "gate", Status: "in_progress", CreatedAt: newer.CreatedAt, StartedAt: newer.CreatedAt}}
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), newer}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
				_, err := asOperator(t, path).Exec(damage.change)
				require.NoError(t, err)

				runs, err := opened.RunsThatCanHoldConcurrencyGroups(context.Background(), payments.ID)

				require.Nil(t, runs)
				require.ErrorContains(t, err, "the server cannot read the runs that can hold a concurrency group of the repository 718302541")
			})
		}
	})

	t.Run("runs created in spans", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
		runCreatedAt := func(id int64, status, conclusion string, createdAt time.Time) pipeline.Run {
			run := ciRun()
			run.ID = id
			run.Status = status
			run.Conclusion = conclusion
			run.CreatedAt = createdAt
			run.StartedAt = createdAt
			run.EndedAt = time.Time{}
			if status == "completed" {
				run.EndedAt = createdAt.Add(12 * time.Second)
			}
			run.Jobs = nil
			return run
		}
		start := time.Date(2026, 11, 20, 10, 55, 0, 0, time.UTC)
		end := time.Date(2026, 11, 20, 10, 56, 0, 0, time.UTC)
		span := []store.Span{{From: start, To: end}}

		t.Run("gives each run of the repository on any commit and in any state that GitHub created at or after the start and at or before the end, the oldest first by creation, with the SHA of its commit, its head branch and its jobs, and no run created outside the span and no run of another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			atStart := runCreatedAt(30433700, "completed", "cancelled", start)
			beforeStart := runCreatedAt(30433690, "completed", "success", start.Add(-time.Second))
			inProgress := runCreatedAt(30433680, "in_progress", "", start.Add(30*time.Second))
			inProgress.HeadBranch = "log-retry"
			inProgress.Jobs = []pipeline.Job{{ID: 86201200, Name: "build", Status: "in_progress", CreatedAt: start.Add(33 * time.Second), StartedAt: start.Add(36 * time.Second)}}
			atEnd := runCreatedAt(30433720, "pending", "", end)
			afterEnd := runCreatedAt(30433730, "queued", "", end.Add(time.Second))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{atStart, beforeStart}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{atEnd, afterEnd, inProgress}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{runCreatedAt(30433800, "in_progress", "", start.Add(20*time.Second))}, nil))

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, span)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: retryCommit.SHA, Run: atStart},
				{HeadSHA: logRetry.SHA, Run: inProgress},
				{HeadSHA: logRetry.SHA, Run: atEnd},
			}, runs)
		})

		t.Run("two runs created at the same time come the one with the lower ID first", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			last := runCreatedAt(30433690, "in_progress", "", start.Add(41*time.Second))
			higher := runCreatedAt(30433710, "in_progress", "", start.Add(40*time.Second))
			lower := runCreatedAt(30433700, "in_progress", "", start.Add(40*time.Second))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{last, higher, lower}, nil))

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, span)

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: retryCommit.SHA, Run: lower},
				{HeadSHA: retryCommit.SHA, Run: higher},
				{HeadSHA: retryCommit.SHA, Run: last},
			}, runs)
		})

		t.Run("gives the run and each of its jobs the concurrency group that the workflow file kept for the run gives them on the commit of the run, and a run whose file the store does not hold no group", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			deployFile := github.WorkflowFile{
				BlobSHA: "7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e",
				Content: "name: Deploy\non: push\nconcurrency: deploy-${{ github.ref }}\njobs:\n" +
					"  staging:\n    runs-on: ubuntu-latest\n    concurrency:\n      group: staging-${{ github.sha }}\n    steps:\n      - run: ./deploy\n",
			}
			replaced := runCreatedAt(30433700, "completed", "cancelled", start.Add(10*time.Second))
			replaced.WorkflowName, replaced.WorkflowPath = "Deploy", deployWorkflowPath
			replacing := runCreatedAt(30433710, "in_progress", "", start.Add(20*time.Second))
			replacing.WorkflowName, replacing.WorkflowPath, replacing.HeadBranch = "Deploy", deployWorkflowPath, "log-retry"
			replacing.Jobs = []pipeline.Job{{ID: 86201200, Name: "staging", Status: "in_progress", CreatedAt: start.Add(23 * time.Second), StartedAt: start.Add(26 * time.Second)}}
			linting := runCreatedAt(30433720, "in_progress", "", start.Add(30*time.Second))
			linting.WorkflowName, linting.WorkflowPath = "Lint", ".github/workflows/lint.yml"
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{replaced}, github.WorkflowFiles{deployWorkflowPath: deployFile}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, logRetry, []pipeline.Run{replacing, linting}, github.WorkflowFiles{deployWorkflowPath: deployFile}))

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, span)

			require.NoError(t, err)
			replaced.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "deploy-refs/heads/main"}
			replacing.ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "deploy-refs/heads/log-retry"}
			replacing.Jobs[0].ConcurrencyGroup = &pipeline.ConcurrencyGroup{Name: "staging-2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"}
			require.Equal(t, []github.RunOfCommit{
				{HeadSHA: retryCommit.SHA, Run: replaced},
				{HeadSHA: logRetry.SHA, Run: replacing},
				{HeadSHA: logRetry.SHA, Run: linting},
			}, runs)
		})

		t.Run("gives at most the 100 newest runs by creation, the oldest first, each with all its jobs, whatever the order of their IDs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			var kept []pipeline.Run
			var newest []github.RunOfCommit
			for i := range 101 {
				createdAt := start.Add(time.Duration(i) * 500 * time.Millisecond)
				run := runCreatedAt(30440000+int64(i*37%101), "in_progress", "", createdAt)
				run.Jobs = []pipeline.Job{
					{ID: 86300000 + 2*int64(i), Name: "build", Status: "in_progress", CreatedAt: createdAt.Add(time.Second), StartedAt: createdAt.Add(2 * time.Second)},
					{ID: 86300001 + 2*int64(i), Name: "test", Status: "queued", CreatedAt: createdAt.Add(time.Second)},
				}
				kept = append([]pipeline.Run{run}, kept...)
				if i > 0 {
					newest = append(newest, github.RunOfCommit{HeadSHA: retryCommit.SHA, Run: run})
				}
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, kept, nil))

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, span)

			require.NoError(t, err)
			require.Equal(t, newest, runs)
		})

		t.Run("gives the runs of more than one span, the 100 newest of each span, each run once, the oldest first", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			var kept []pipeline.Run
			var all []github.RunOfCommit
			for i := range 101 {
				run := runCreatedAt(30440000+int64(i*37%101), "in_progress", "", start.Add(time.Duration(i)*500*time.Millisecond))
				kept = append([]pipeline.Run{run}, kept...)
				all = append(all, github.RunOfCommit{HeadSHA: retryCommit.SHA, Run: run})
			}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, kept, nil))

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, []store.Span{{From: start, To: end}, {From: start, To: start.Add(10 * time.Second)}})

			require.NoError(t, err)
			require.Equal(t, all, runs)
		})

		t.Run("no span gives no run and reads nothing, also from a store that cannot read", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			runs, err := closed.RunsCreatedIn(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.Empty(t, runs)
		})

		t.Run("a store of this version with no index of the runs by creation gets it at its next open, so the read finds the runs by their creation and not by a scan of every run of the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			made, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, made.Close())
			_, err = asOperator(t, path).Exec(`DROP INDEX runs_by_creation`)
			require.NoError(t, err)

			reopened := openStore(t, path)
			installRepositories(t, reopened, payments)

			var plan []string
			rows, err := asOperator(t, path).Query(`EXPLAIN QUERY PLAN SELECT rowid FROM runs WHERE repository_id = ? AND created_at BETWEEN ? AND ? ORDER BY created_at DESC, id DESC LIMIT 100`, payments.ID, "2026-11-20T10:55:00.000000000Z", "2026-11-20T10:56:00.000000000Z")
			require.NoError(t, err)
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id, parent, notUsed int
				var detail string
				require.NoError(t, rows.Scan(&id, &parent, &notUsed, &detail))
				plan = append(plan, detail)
			}
			require.Contains(t, plan, "SEARCH runs USING INDEX runs_by_creation (repository_id=? AND created_at>? AND created_at<?)")
		})

		t.Run("a store of this version that cannot make the index of the runs by creation does not open, and names the store", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			made, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, made.Close())
			_, err = asOperator(t, path).Exec(`DROP INDEX runs_by_creation; CREATE TABLE runs_by_creation (id INTEGER)`)
			require.NoError(t, err)

			_, err = store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
		})

		t.Run("a store that cannot read its runs gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.RunsCreatedIn(context.Background(), payments.ID, span)

			require.ErrorContains(t, err, "the server cannot read the runs created in the spans of the repository 718302541")
		})

		t.Run("a run in the span that the store cannot read gives an error that names the repository, and no runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			later := deployRun()
			later.ID, later.CreatedAt = 30433660, deployRun().CreatedAt.Add(time.Minute)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), later}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			_, err := asOperator(t, path).Exec(`UPDATE runs SET started_at = 'yesterday' WHERE id = 30433660`)
			require.NoError(t, err)

			runs, err := opened.RunsCreatedIn(context.Background(), payments.ID, []store.Span{{From: deployRun().CreatedAt, To: later.CreatedAt}})

			require.Nil(t, runs)
			require.ErrorContains(t, err, "the server cannot read the runs created in the spans of the repository 718302541")
		})
	})

	t.Run("workflow files", func(t *testing.T) {
		t.Run("gives the workflow file of each run of the commit by its path, with the blob SHA and the content that the commit was kept with", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{
				deployWorkflowPath: deployWorkflowFile,
				ciWorkflowPath:     ciWorkflowFile,
			}))

			files, err := opened.WorkflowFiles(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{
				deployWorkflowPath: deployWorkflowFile,
				ciWorkflowPath:     ciWorkflowFile,
			}, files)
		})

		t.Run("a run whose workflow file the commit was kept without has no file", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}))

			files, err := opened.WorkflowFiles(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}, files)
		})

		t.Run("a file with the same path and blob SHA is kept once, also when many commits and runs of the repository have it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			mergeDeploy := deployRun()
			mergeDeploy.ID = 30433702
			mergeDeploy.Jobs = nil
			mergeDeployAgain := mergeDeploy
			mergeDeployAgain.ID = 30433703
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))

			err := opened.KeepCommit(context.Background(), payments.ID, mergeCommit, []pipeline.Run{mergeDeploy, mergeDeployAgain}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, 1, rowsIn(t, path, "workflow_files"))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, mergeCommit.SHA))
		})

		t.Run("a path whose file changed between two commits gives each commit the file that it was kept with", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			mergeDeploy := deployRun()
			mergeDeploy.ID = 30433702
			mergeDeploy.Jobs = nil
			changedDeployFile := github.WorkflowFile{BlobSHA: "0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c", Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI, Lint]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))

			err := opened.KeepCommit(context.Background(), payments.ID, mergeCommit, []pipeline.Run{mergeDeploy}, github.WorkflowFiles{deployWorkflowPath: changedDeployFile})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: changedDeployFile}, workflowFilesIn(t, opened, payments.ID, mergeCommit.SHA))
		})

		t.Run("gives only the files of the repository, also for a commit and a path that another repository has too", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			ledgerDeploy := deployRun()
			ledgerDeploy.ID = 30433800
			ledgerDeploy.Jobs = nil
			ledgerDeployFile := github.WorkflowFile{BlobSHA: "6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d", Content: "name: Deploy ledger\non: push\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy-ledger\n"}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{ledgerDeploy}, github.WorkflowFiles{deployWorkflowPath: ledgerDeployFile}))

			files, err := opened.WorkflowFiles(context.Background(), payments.ID, retryCommit.SHA)

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, files)
		})

		t.Run("a workflow file with no content in the store gives an error that names the commit, and no files", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			_, err := asOperator(t, path).Exec(`DROP TABLE workflow_files;
				CREATE TABLE workflow_files (repository_id INTEGER, path TEXT, blob_sha TEXT, content TEXT);
				INSERT INTO workflow_files (repository_id, path, blob_sha, content) VALUES (718302541, '.github/workflows/deploy.yml', '8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b', NULL)`)
			require.NoError(t, err)

			files, err := opened.WorkflowFiles(context.Background(), payments.ID, retryCommit.SHA)

			require.Nil(t, files)
			require.ErrorContains(t, err, "the server cannot read the workflow files of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})

		t.Run("a store that cannot read its workflow files gives an error that names the commit, and no files", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE workflow_files RENAME TO workflow_files_aside`)
			require.NoError(t, err)

			files, err := opened.WorkflowFiles(context.Background(), payments.ID, retryCommit.SHA)

			require.Nil(t, files)
			require.ErrorContains(t, err, "the server cannot read the workflow files of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")
		})
	})

	t.Run("keep open pull request", func(t *testing.T) {
		t.Run("keeps an open pull request with its head commit and the runs and jobs of that commit, and gives back the runs of the head commit as for a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun(), ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun(), ciRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("keeps the workflow files of the runs of the head commit with the pull request", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{ciRun()}, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{ciWorkflowPath: ciWorkflowFile}, workflowFilesIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("the head commit of an open pull request is not among the commits of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
		})

		t.Run("a commit of the default branch that is also the head commit of a pull request stays among the commits of the default branch after the keep of the pull request", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			atRetry := refundRetry
			atRetry.HeadSHA = retryCommit.SHA

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, atRetry, retryCommit, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a later keep of the pull request with an older state of a run of its head commit keeps the newer state that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, refundRetryHead.SHA, completed, nil))

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			completed.Jobs = deployRun().Jobs
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("a second keep of a pull request keeps it once, with the title, the address and the head commit of the second", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			pushedAgain := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout and a 503", URL: "https://github.com/octo-org/payments/pull/58#renamed", HeadSHA: mergeCommit.SHA}

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, pushedAgain, mergeCommit, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{pushedAgain}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, mergeCommit.SHA))
		})

		t.Run("a new head commit of the pull request replaces the old one, which leaves the store with its runs and jobs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			pushed := refundRetry
			pushed.HeadSHA = refundRetryPushedHead.SHA

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, pushed, refundRetryPushedHead, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{pushed}, pullRequestsIn(t, opened, payments.ID))
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, refundRetryPushedHead.SHA))
		})

		for _, need := range otherNeedsOfRetryCommit() {
			t.Run("an old head commit that is "+need.name+" stays with its runs", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				need.keep(t, opened)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetryAtRetryCommit(), retryCommit, nil, nil))

				err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil)

				require.NoError(t, err)
				require.True(t, holdsCommit(t, opened, payments.ID, retryCommit.SHA))
				require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		t.Run("an old head commit that is an opened commit stays with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, retryCommit)
			require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, retryCommit.SHA, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetryAtRetryCommit(), retryCommit, nil, nil))

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil)

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("an old head commit with the SHA of the head commit of a pull request of another repository leaves only the store of its own repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			ledgerRefund := pipeline.PullRequest{Number: 60, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/ledger/pull/60", HeadSHA: refundRetryHead.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), ledger.ID, ledgerRefund, refundRetryHead, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			pushed := refundRetry
			pushed.HeadSHA = refundRetryPushedHead.SHA

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, pushed, refundRetryPushedHead, nil, nil)

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.True(t, holdsCommit(t, opened, ledger.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, ledger.ID, refundRetryHead.SHA))
		})

		t.Run("an old head commit with the SHA of a deployment of another repository leaves the store with its runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{stagingDeployment}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			pushed := refundRetry
			pushed.HeadSHA = refundRetryPushedHead.SHA

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, pushed, refundRetryPushedHead, nil, nil)

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a delete of the old head commit that the store refuses gives an error that names the pull request, and the pull request keeps its old head commit with its runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE DELETE ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`)
			require.NoError(t, err)
			pushed := refundRetry
			pushed.HeadSHA = refundRetryPushedHead.SHA

			err = opened.KeepOpenPullRequest(context.Background(), payments.ID, pushed, refundRetryPushedHead, []pipeline.Run{ciRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryPushedHead.SHA))
		})

		t.Run("a pull request that the store holds as merged stays merged, and the store keeps nothing of the head commit, because GitHub does not open a merged pull request again", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			mergedBefore := pipeline.PullRequest{Number: 58, Title: refundRetry.Title, URL: refundRetry.URL, MergeCommitSHA: mergeCommit.SHA}
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{mergedBefore}))

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{mergedBefore}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a pull request with the number of a merged pull request of another repository is kept open", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), ledger.ID, []pipeline.PullRequest{{Number: 58, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/ledger/pull/58", MergeCommitSHA: mergeCommit.SHA}}))

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("a pull request of a repository that the store does not hold gives an error that names the pull request and the repository, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})

		refusals := map[string]string{
			"a job":          `CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`,
			"a pull request": `CREATE TRIGGER refuse BEFORE INSERT ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses pull requests'); END`,
		}
		for refused, trigger := range refusals {
			t.Run(refused+" that the store refuses gives an error that names the pull request, and the store keeps nothing of the pull request or its head commit", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)

				err = opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil)

				require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
				require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
				require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
			})
		}

		t.Run("a head commit that the store refuses gives an error that names the pull request, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits'); END`)
			require.NoError(t, err)

			err = opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
			require.Empty(t, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("a job of the head commit that the store refuses gives an error that names the pull request, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)

			err = opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Empty(t, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("a merged pull request gives an error that names it, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			merged := refundRetry
			merged.MergeCommitSHA = mergeCommit.SHA

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, merged, refundRetryHead, []pipeline.Run{ciRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541 as open")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})

		t.Run("a head commit that is not the head commit of the pull request gives an error that names the pull request, and the store keeps nothing of it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, mergeCommit, []pipeline.Run{ciRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})
	})

	t.Run("keep merged pull requests", func(t *testing.T) {
		t.Run("keeps the merged pull requests of a repository, each with its merge commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry, paymentLog})

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{paymentRetry, paymentLog}, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("an open pull request that the store holds and that GitHub merged since is kept once, as merged", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			mergedSince := pipeline.PullRequest{Number: 58, Title: refundRetry.Title, URL: refundRetry.URL, MergeCommitSHA: mergeCommit.SHA}

			err := opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{mergedSince})

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{mergedSince}, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("an open pull request that the store holds and that GitHub merged since keeps its head commit with its runs, because a push of the merge can bring that commit to the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			mergedSince := pipeline.PullRequest{Number: 58, Title: refundRetry.Title, URL: refundRetry.URL, MergeCommitSHA: mergeCommit.SHA}

			err := opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{mergedSince})

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("a pull request that the store refuses gives an error that names it, and the store keeps none of the merged pull requests", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON pull_requests WHEN NEW.number = 49 BEGIN SELECT RAISE(ABORT, 'the store refuses pull request 49'); END`)
			require.NoError(t, err)

			err = opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry, paymentLog})

			require.ErrorContains(t, err, "the server cannot keep the pull request #49 of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})

		t.Run("a pull request with no merge commit gives an error that names it, and the store keeps none of the merged pull requests", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry, refundRetry})

			require.ErrorContains(t, err, "the server cannot keep the pull request #58 of the repository 718302541 as merged")
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})

		t.Run("merged pull requests that the store refuses at the end of the step give an error that names the repository, and the store keeps none of them", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TABLE notes (installation_id INTEGER REFERENCES installations (id) DEFERRABLE INITIALLY DEFERRED);
				CREATE TRIGGER note AFTER INSERT ON pull_requests BEGIN INSERT INTO notes (installation_id) VALUES (-1); END`)
			require.NoError(t, err)

			err = opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry, paymentLog})

			require.ErrorContains(t, err, "the server cannot keep the merged pull requests of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "pull_requests"))
		})

		t.Run("a store that cannot keep the merged pull requests gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry})

			require.ErrorContains(t, err, "the server cannot keep the merged pull requests of the repository 718302541")
		})
	})

	t.Run("pull requests", func(t *testing.T) {
		t.Run("gives the open and the merged pull requests of the repository by number, newest first, and not the pull requests of another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			refundLedger := pipeline.PullRequest{Number: 56, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: retryCommit.SHA}
			ledgerPullRequest := pipeline.PullRequest{Number: 60, Title: "Add the ledger of refunds", URL: "https://github.com/octo-org/ledger/pull/60", HeadSHA: retryCommit.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundLedger, retryCommit, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentLog, paymentRetry}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), ledger.ID, ledgerPullRequest, retryCommit, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			pullRequests, err := opened.PullRequests(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry, refundLedger, paymentRetry, paymentLog}, pullRequests)
		})

		t.Run("a number of a pull request that is not a number in the store gives an error that names the repository, and no pull requests", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			_, err := asOperator(t, path).Exec(`UPDATE pull_requests SET number = 'fifty-eight'`)
			require.NoError(t, err)

			pullRequests, err := opened.PullRequests(context.Background(), payments.ID)

			require.Nil(t, pullRequests)
			require.ErrorContains(t, err, "the server cannot read the pull requests of the repository 718302541")
		})

		t.Run("a pull request that the store cannot read after the first gives an error that names the repository, and no pull requests", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentLog}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE pull_requests RENAME TO pull_requests_aside;
				CREATE VIEW pull_requests AS SELECT repository_id, number, CASE WHEN number = 49 THEN abs(-9223372036854775808) ELSE title END AS title, url, head_sha, merge_commit_sha FROM pull_requests_aside`)
			require.NoError(t, err)

			pullRequests, err := opened.PullRequests(context.Background(), payments.ID)

			require.Nil(t, pullRequests)
			require.ErrorContains(t, err, "the server cannot read the pull requests of the repository 718302541")
		})

		t.Run("a store that cannot read its pull requests gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.PullRequests(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot read the pull requests of the repository 718302541")
		})
	})

	t.Run("repositories", func(t *testing.T) {
		t.Run("a store with no installation has no repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))

			require.Empty(t, repositoriesIn(t, opened))
		})

		t.Run("a store that cannot read its repositories gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.Repositories(context.Background())

			require.ErrorContains(t, err, "the server cannot read the repositories of the store")
		})

		t.Run("an installation of a repository in the store that is not a number gives an error and no repositories", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`UPDATE repositories SET installation_id = 'second'`)
			require.NoError(t, err)

			repositories, err := opened.Repositories(context.Background())

			require.Nil(t, repositories)
			require.ErrorContains(t, err, "the server cannot read the repositories of the store")
		})
	})

	t.Run("holds repository", func(t *testing.T) {
		t.Run("a repository of an installation that the store keeps is held, and a repository with another ID is not", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			held := map[int64]bool{}
			for _, id := range []int64{payments.ID, ledger.ID} {
				holds, err := opened.HoldsRepository(context.Background(), id)
				require.NoError(t, err)
				held[id] = holds
			}

			require.Equal(t, map[int64]bool{payments.ID: true, ledger.ID: false}, held)
		})

		t.Run("a store that cannot read the repositories gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`ALTER TABLE repositories RENAME TO repositories_aside`)
			require.NoError(t, err)

			_, err = opened.HoldsRepository(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot read whether the store holds the repository 718302541")
		})
	})

	t.Run("repositories to backfill", func(t *testing.T) {
		t.Run("are the repositories that are not marked backfilled, by full name", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger, invoices)
			require.NoError(t, opened.MarkBackfilled(context.Background(), ledger.ID, nil))

			repositories, err := opened.RepositoriesToBackfill(context.Background())

			require.NoError(t, err)
			require.Equal(t, []github.Repository{invoices, payments}, repositories)
		})

		t.Run("a repository marked backfilled needs no backfill after the store opens again", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			installRepositories(t, first, payments, ledger)
			require.NoError(t, first.MarkBackfilled(context.Background(), payments.ID, nil))
			require.NoError(t, first.Close())

			opened := openStore(t, path)

			require.Equal(t, []github.Repository{ledger}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a repository that leaves the store and joins it again needs a backfill again", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store that cannot read its repositories gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.RepositoriesToBackfill(context.Background())

			require.ErrorContains(t, err, "the server cannot read the repositories to backfill")
		})
	})

	t.Run("mark to backfill", func(t *testing.T) {
		t.Run("a repository marked backfilled is a repository to backfill again, and the other repositories stay as they were", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
			require.NoError(t, opened.MarkBackfilled(context.Background(), ledger.ID, nil))

			err := opened.MarkToBackfill(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a repository that is not marked backfilled stays a repository to backfill, once", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.MarkToBackfill(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store that cannot mark the repository gives an error that names it", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.MarkToBackfill(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot mark the repository 718302541 to backfill")
		})
	})

	t.Run("mark backfilled", func(t *testing.T) {
		t.Run("a second mark of a repository changes nothing", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))

			err := opened.MarkBackfilled(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a repository whose kept commits are all in the store is marked backfilled", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			err := opened.MarkBackfilled(context.Background(), payments.ID, []string{mergeCommit.SHA, retryCommit.SHA})

			require.NoError(t, err)
			require.Equal(t, []github.Repository{ledger}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a repository that left the store and joined it again during its backfill, and so lost a kept commit, is not marked, and gives an error that names it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, nil, nil))
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			err := opened.MarkBackfilled(context.Background(), payments.ID, []string{mergeCommit.SHA, retryCommit.SHA})

			require.EqualError(t, err, "the store holds 1 of the 2 commits that the backfill of the repository 718302541 kept, because the repository left the store during the backfill")
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("waits while another connection holds the write lock of the store, and then marks the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			writer, err := asOperator(t, path).Conn(context.Background())
			require.NoError(t, err)
			t.Cleanup(func() { _ = writer.Close() })
			_, err = writer.ExecContext(context.Background(), `BEGIN IMMEDIATE`)
			require.NoError(t, err)
			_, err = writer.ExecContext(context.Background(), `INSERT INTO installations (id, account) VALUES (61029384, 'octocat')`)
			require.NoError(t, err)
			committed := make(chan error, 1)
			go func() {
				time.Sleep(300 * time.Millisecond)
				_, err := writer.ExecContext(context.Background(), `COMMIT`)
				committed <- err
			}()

			err = opened.MarkBackfilled(context.Background(), payments.ID, []string{retryCommit.SHA})

			require.NoError(t, err)
			require.NoError(t, <-committed)
			require.Empty(t, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a kept commit that the store holds only as the head commit of a pull request does not count, and the repository is not marked", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			err := opened.MarkBackfilled(context.Background(), payments.ID, []string{refundRetryHead.SHA})

			require.EqualError(t, err, "the store holds 0 of the 1 commits that the backfill of the repository 718302541 kept, because the repository left the store during the backfill")
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store that cannot count the kept commits gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`ALTER TABLE commits RENAME TO commits_aside`)
			require.NoError(t, err)

			err = opened.MarkBackfilled(context.Background(), payments.ID, nil)

			require.ErrorContains(t, err, "the server cannot mark the repository 718302541 backfilled")
			require.Equal(t, []github.Repository{payments}, repositoriesToBackfillIn(t, opened))
		})

		t.Run("a store that cannot mark the repository gives an error that names it", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			err = closed.MarkBackfilled(context.Background(), payments.ID, nil)

			require.ErrorContains(t, err, "the server cannot mark the repository 718302541 backfilled")
		})

		t.Run("a repository that the store does not hold gives an error that names it, because it left the store during its backfill", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))

			err := opened.MarkBackfilled(context.Background(), payments.ID, nil)

			require.ErrorContains(t, err, "the server cannot mark the repository 718302541 backfilled")
		})
	})

	t.Run("delete pull request", func(t *testing.T) {
		t.Run("deletes the pull request with its head commit and the runs and jobs of that commit, and the other pull requests of the repository stay, as does the pull request with the same number in another repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			ledgerRefund := pipeline.PullRequest{Number: 58, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/ledger/pull/58", HeadSHA: retryCommit.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentLog}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), ledger.ID, ledgerRefund, retryCommit, []pipeline.Run{ciRun()}, nil))

			err := opened.DeletePullRequest(context.Background(), payments.ID, refundRetry.Number)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{paymentLog}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.PullRequest{ledgerRefund}, pullRequestsIn(t, opened, ledger.ID))
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, ledger.ID, retryCommit.SHA))
		})

		for _, need := range otherNeedsOfRetryCommit() {
			t.Run("a head commit that is "+need.name+" stays with its runs", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				need.keep(t, opened)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetryAtRetryCommit(), retryCommit, nil, nil))

				err := opened.DeletePullRequest(context.Background(), payments.ID, refundRetry.Number)

				require.NoError(t, err)
				require.True(t, holdsCommit(t, opened, payments.ID, retryCommit.SHA))
				require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			})
		}

		t.Run("a number that the store does not hold changes nothing, with no error", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))

			err := opened.DeletePullRequest(context.Background(), payments.ID, 61)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		refusals := map[string]string{
			"the pull request": `CREATE TRIGGER refuse BEFORE DELETE ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`,
			"its head commit":  `CREATE TRIGGER refuse BEFORE DELETE ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`,
		}
		for refused, trigger := range refusals {
			t.Run("a delete of "+refused+" that the store refuses gives an error that names the pull request and the repository, and the pull request stays with its head commit and its runs", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)

				err = opened.DeletePullRequest(context.Background(), payments.ID, refundRetry.Number)

				require.ErrorContains(t, err, "the server cannot delete the pull request #58 of the repository 718302541")
				require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
				require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
			})
		}
	})

	t.Run("delete pull requests except", func(t *testing.T) {
		t.Run("deletes each pull request of the repository whose number is not given, open or merged, and the pull requests of another repository stay", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			closedSince := pipeline.PullRequest{Number: 56, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: retryCommit.SHA}
			ledgerPullRequest := pipeline.PullRequest{Number: 56, Title: "Add the ledger of refunds", URL: "https://github.com/octo-org/ledger/pull/56", HeadSHA: retryCommit.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, closedSince, retryCommit, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry, paymentLog}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), ledger.ID, ledgerPullRequest, retryCommit, []pipeline.Run{ciRun()}, nil))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, []int{refundRetry.Number, paymentRetry.Number})

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry, paymentRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.PullRequest{ledgerPullRequest}, pullRequestsIn(t, opened, ledger.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, ledger.ID, retryCommit.SHA))
		})

		t.Run("deletes the head commit of each deleted pull request with its runs and jobs, and a head commit that is a commit of the default branch stays with its runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			fromTheDefaultBranch := pipeline.PullRequest{Number: 56, Title: "Release the retry", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: retryCommit.SHA}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, fromTheDefaultBranch, retryCommit, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a commit that the store keeps for a deployment stays with its runs, and the head commit of a deleted pull request that no deployment names goes", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("the head commit of a deleted pull request that a deployment names stays with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{stagingDeployment}))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("the head commit of a deleted pull request that is a commit of a backfilled branch stays with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, refundRetryHead, nil)

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{refundRetryHead}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("the head commit of a deleted pull request that is an opened commit stays with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, refundRetryHead)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("a head commit with the SHA of a deployment of another repository goes with its pull request", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{stagingDeployment}))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("the head commit of a pull request that stays keeps its runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{paymentRetry}))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, []int{refundRetry.Number})

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("no number deletes every pull request of the repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))

			err := opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.NoError(t, err)
			require.Empty(t, pullRequestsIn(t, opened, payments.ID))
		})

		t.Run("a store that refuses the delete gives an error that names the repository, and the pull requests stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE DELETE ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`)
			require.NoError(t, err)

			err = opened.DeletePullRequestsExcept(context.Background(), payments.ID, nil)

			require.ErrorContains(t, err, "the server cannot delete the pull requests of the repository 718302541")
			require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, payments.ID))
		})
	})

	t.Run("delete runs created before", func(t *testing.T) {
		t.Run("deletes each run that GitHub created before the time, with its jobs, in every repository, and the runs created at the time or after it stay, and so do the commits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			limit := time.Date(2026, 8, 22, 9, 0, 0, 0, time.UTC)
			old := ciRun()
			old.CreatedAt = limit.Add(-time.Nanosecond)
			atTheLimit := deployRun()
			atTheLimit.CreatedAt = limit
			oldOfLedger := ciRun()
			oldOfLedger.ID = 30433800
			oldOfLedger.CreatedAt = limit.Add(-48 * time.Hour)
			oldOfLedger.Jobs = []pipeline.Job{{ID: 86201400, Name: "build", Status: "completed", Conclusion: "success"}}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{old, atTheLimit}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{oldOfLedger}, nil))

			deleted, err := opened.DeleteRunsCreatedBefore(context.Background(), limit.In(time.FixedZone("AEST", 10*60*60)))

			require.NoError(t, err)
			require.Equal(t, int64(2), deleted)
			require.Equal(t, []pipeline.Run{atTheLimit}, runsIn(t, opened, payments.ID, retryCommit.SHA))
			require.Empty(t, runsIn(t, opened, ledger.ID, retryCommit.SHA))
			require.Equal(t, map[string]int{"commits": 2, "runs": 1, "jobs": 2}, rowsOfCommits(t, path))
		})

		t.Run("keeps each run of a commit that a deployment of the store names, also a run that GitHub created before the time, and counts only the runs that it deleted", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			limit := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
			oldRelease := releaseRun()
			oldRelease.CreatedAt = limit.Add(-90 * 24 * time.Hour)
			oldOfDefaultBranch := ciRun()
			oldOfDefaultBranch.CreatedAt = limit.Add(-time.Hour)
			oldOfProduction := deployRun()
			oldOfProduction.CreatedAt = limit.Add(-time.Hour)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{oldRelease}, nil)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{oldOfDefaultBranch}, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, mergeCommit, []pipeline.Run{oldOfProduction}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{{ID: 1795, Environment: "production", SHA: mergeCommit.SHA, Ref: "main", CreatedAt: limit.Add(-time.Hour)}}))

			deleted, err := opened.DeleteRunsCreatedBefore(context.Background(), limit)

			require.NoError(t, err)
			require.Equal(t, int64(1), deleted)
			require.Equal(t, []pipeline.Run{oldRelease}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, []pipeline.Run{oldOfProduction}, runsIn(t, opened, payments.ID, mergeCommit.SHA))
			require.Empty(t, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a run of a commit with the SHA of a deployment of another repository is deleted", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			limit := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
			old := ciRun()
			old.CreatedAt = limit.Add(-time.Hour)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{old}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{productionDeployment}))

			deleted, err := opened.DeleteRunsCreatedBefore(context.Background(), limit)

			require.NoError(t, err)
			require.Equal(t, int64(1), deleted)
			require.Empty(t, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store with no run created before the time deletes none", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))

			deleted, err := opened.DeleteRunsCreatedBefore(context.Background(), ciRun().CreatedAt)

			require.NoError(t, err)
			require.Zero(t, deleted)
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a store that cannot delete the runs gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.DeleteRunsCreatedBefore(context.Background(), time.Date(2026, 8, 22, 9, 0, 0, 0, time.UTC))

			require.ErrorContains(t, err, "the server cannot delete the runs created before 2026-08-22T09:00:00.000000000Z")
		})
	})

	t.Run("keep deployments", func(t *testing.T) {
		t.Run("keeps each deployment of a repository with its ID, its environment, its SHA, its ref, its creation time and its status", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{stagingDeployment, productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment that the store holds takes a status whose ID is greater than the ID of the held status", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(productionDeployment, "in_progress", 52004410)}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a status whose ID is lower than the ID of the held status changes nothing, also when the keep comes later", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(productionDeployment, "in_progress", 52004410)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a status with the ID of the held status changes nothing", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(productionDeployment, "failure", productionDeployment.StatusID)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment that the store holds with no status takes the status of the keep", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withNoStatus(productionDeployment)}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a keep with no status leaves the status that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withNoStatus(productionDeployment)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("after a keep, the store holds at most the 100 newest deployments, by ID, of each environment of the keep", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			deployments := []pipeline.Deployment{stagingDeployment}
			for id := int64(2001); id <= 2101; id++ {
				deployments = append(deployments, pipeline.Deployment{ID: id, Environment: "production", SHA: retryCommit.SHA, Ref: "main", CreatedAt: productionDeployment.CreatedAt})
			}

			err := opened.KeepDeployments(context.Background(), payments.ID, deployments)

			require.NoError(t, err)
			var expected []int64
			for id := int64(2101); id >= 2002; id-- {
				expected = append(expected, id)
			}
			expected = append(expected, stagingDeployment.ID)
			require.Equal(t, expected, deploymentIDsOf(deploymentsIn(t, opened, payments.ID)))
		})

		t.Run("the 100 newest deployments of an environment are counted in each repository on its own", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			var ledgerDeployments []pipeline.Deployment
			for id := int64(2001); id <= 2100; id++ {
				ledgerDeployments = append(ledgerDeployments, pipeline.Deployment{ID: id, Environment: "production", SHA: mergeCommit.SHA, Ref: "main", CreatedAt: productionDeployment.CreatedAt})
			}
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, ledgerDeployments))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.NoError(t, err)
			require.Len(t, deploymentsIn(t, opened, ledger.ID), 100)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a newer status of a deployment keeps the commits behind of the deployment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(productionDeployment, "in_progress", 52004410)}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 2, OnBranch: true}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withBehind(productionDeployment, pipeline.CommitsBehind{Count: 2, OnBranch: true})}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("keeps the job that the status of a deployment names, as a deploy job to read while the store holds no such job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment whose job the store holds as a job of a run that it keeps with its workflow file takes the job in the same keep, has no deploy job to read, and gives the matrix values of the job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withMatrixValues(withSubject(workersDeployment(1810, 86210001), retryCommit.Subject), "invoices")}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment whose job the store holds as a job of a run with no workflow file has its deploy job to read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, nil))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withJobToRead(withSubject(workersDeployment(1810, 86210001), retryCommit.Subject))}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment whose job the store holds only as a job of a run of another repository has its deploy job to read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, payments.ID))
		})

		for name, laterJobID := range map[string]int64{"another job": 86210002, "no job": 0} {
			t.Run("a later status that names "+name+" keeps the job ID that the store holds", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(workersDeployment(1810, 86210001), "in_progress", 52004510)}))
				later := workersDeployment(1810, laterJobID)

				err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{later})

				require.NoError(t, err)
				require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, payments.ID))
			})
		}

		t.Run("a later status keeps the deploy job that the store holds, with its matrix values", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(workersDeployment(1810, 86210001), "in_progress", 52004510)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 0)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withMatrixValues(workersDeployment(1810, 86210001), "invoices")}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment that the store holds with no job takes the job of a later status that names one", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(workersDeployment(1810, 0), "queued", 52004510)}))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deploy job that the store took from a job of a run stays, with its matrix values, after a new attempt of the run takes that job out of the store", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
			secondAttempt := workersRun()
			secondAttempt.Attempt = 2
			secondAttempt.Jobs = []pipeline.Job{{ID: 86210101, Name: "Deploy invoices to workers", Status: "queued"}}

			err := opened.KeepRun(context.Background(), payments.ID, retryCommit.SHA, secondAttempt, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{{ID: 86210101, Name: "Deploy invoices to workers", Status: "queued"}}, runsIn(t, opened, payments.ID, retryCommit.SHA)[0].Jobs)
			require.Equal(t, []pipeline.Deployment{withMatrixValues(withSubject(workersDeployment(1810, 86210001), retryCommit.Subject), "invoices")}, deploymentsIn(t, opened, payments.ID))
		})

		hundredNewerDeployments := func() []pipeline.Deployment {
			var newer []pipeline.Deployment
			for id := int64(2001); id <= 2100; id++ {
				newer = append(newer, pipeline.Deployment{ID: id, Environment: "production", SHA: retryCommit.SHA, Ref: "main", CreatedAt: productionDeployment.CreatedAt})
			}
			return newer
		}

		olderOfJob := func(id, jobID int64, status string) pipeline.Deployment {
			return pipeline.Deployment{ID: id, Environment: "production", SHA: releaseCommit.SHA, Ref: "release/1.2", CreatedAt: releaseDeployment.CreatedAt, Status: status, StatusID: 52003000 + id, StatusAt: releaseDeployment.StatusAt, JobID: jobID}
		}

		for _, status := range []string{"success", "inactive"} {
			t.Run("a deployment beyond the 100 newest of its environment stays when it is the newest deployment of its deploy job name with the status "+status+", and an older deployment of that job name with the status success goes", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success"), olderOfJob(1701, 86210002, status)}))
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
				olderRetry := workersJob(86210001)
				olderRetry.Job.ID = 86210002
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1701, olderRetry, workersWorkflowPath, workersWorkflowFile))

				err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

				require.NoError(t, err)
				deployments := deploymentsIn(t, opened, payments.ID)
				require.Len(t, deployments, 101)
				require.Equal(t, withMatrixValues(olderOfJob(1701, 86210002, status), "invoices"), deployments[100])
			})
		}

		t.Run("beyond the 100 newest of an environment, the newest deployment of each deploy job name with the status success stays, for each job name", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success"), olderOfJob(1701, 86210002, "success"), olderOfJob(1702, 86210003, "success")}))
			for deploymentID, jobID := range map[int64]int64{1700: 86210001, 1701: 86210002, 1702: 86210003} {
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, deploymentID, workersJob(jobID), workersWorkflowPath, workersWorkflowFile))
			}

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				withMatrixValues(olderOfJob(1702, 86210003, "success"), "invoices, eu"),
				withMatrixValues(olderOfJob(1701, 86210002, "success"), "payouts"),
				withMatrixValues(olderOfJob(1700, 86210001, "success"), "invoices"),
			}, deploymentsIn(t, opened, payments.ID)[100:])
		})

		t.Run("beyond the 100 newest of an environment, the newest deployment of a deploy job name with the status success stays, and a newer one of that name with the status failure goes", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success"), olderOfJob(1701, 86210002, "failure")}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			failedRetry := workersJob(86210001)
			failedRetry.Job.ID = 86210002
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1701, failedRetry, workersWorkflowPath, workersWorkflowFile))

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.Equal(t, []int64{1700}, deploymentIDsOf(deploymentsIn(t, opened, payments.ID)[100:]))
		})

		t.Run("beyond the 100 newest of an environment, an older deployment of a deploy job name goes when a newer deployment of that job name with the status success is among the 100 newest", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success")}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			newer := hundredNewerDeployments()
			newer[50] = withStatus(newer[50], "success", 52009051)
			newer[50].JobID = 86210002
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, newer))
			retry := workersJob(86210001)
			retry.Job.ID = 86210002
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, newer[50].ID, retry, workersWorkflowPath, workersWorkflowFile))

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{withStatus(newer[99], "success", 52009100)})

			require.NoError(t, err)
			require.Len(t, deploymentsIn(t, opened, payments.ID), 100)
			require.NotContains(t, deploymentIDsOf(deploymentsIn(t, opened, payments.ID)), int64(1700))
		})

		t.Run("beyond the 100 newest of an environment, the trim keeps the newest deployment of only the 100 newest deploy job names, so a job name that changes on each run, for example with the version of the release, keeps the environment at 200 deployments", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			for id := int64(1600); id <= 1700; id++ {
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(id, 86240000+id, "success")}))
				release := github.JobChange{RunID: 30440000 + id, RunAttempt: 1, Job: pipeline.Job{ID: 86240000 + id, Name: fmt.Sprintf("Deploy 1.0.%d", id)}}
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, id, release, "", github.WorkflowFile{}))
			}

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			deployments := deploymentIDsOf(deploymentsIn(t, opened, payments.ID))
			require.Len(t, deployments, 200)
			require.NotContains(t, deployments, int64(1600))
			require.Equal(t, []int64{1700, 1601}, []int64{deployments[100], deployments[199]})
		})

		trimmedAsBefore := []struct {
			name string
			keep func(t *testing.T, opened *store.Store)
		}{
			{
				name: "a deployment whose deploy job has no job name, because GitHub did not give the job",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, github.JobChange{}, "", github.WorkflowFile{}))
				},
			},
			{
				name: "a deployment whose deploy job is to read",
				keep: func(t *testing.T, opened *store.Store) {},
			},
		}
		for _, trimmed := range trimmedAsBefore {
			t.Run("beyond the 100 newest of an environment, "+trimmed.name+" goes, also with the status success", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success")}))
				trimmed.keep(t, opened)

				err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

				require.NoError(t, err)
				require.Len(t, deploymentsIn(t, opened, payments.ID), 100)
				require.NotContains(t, deploymentIDsOf(deploymentsIn(t, opened, payments.ID)), int64(1700))
			})
		}

		t.Run("a deployment that the trim keeps for its deploy job name keeps its deployed commit with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success")}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			keepDeployedCommit(t, opened, payments.ID, 1700, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("the trim of an environment keeps the newest deployment of a deploy job name of that environment, also when another environment holds a newer deployment of that job name, which stays too", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			ofStaging := olderOfJob(1750, 86210002, "success")
			ofStaging.Environment = "staging"
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{olderOfJob(1700, 86210001, "success"), ofStaging}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1700, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			stagingRetry := workersJob(86210001)
			stagingRetry.Job.ID = 86210002
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1750, stagingRetry, workersWorkflowPath, workersWorkflowFile))

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.Equal(t, []int64{1750, 1700}, deploymentIDsOf(deploymentsIn(t, opened, payments.ID)[100:]))
		})

		t.Run("a trim of the last deployment that names a deployed commit off the default branch removes the commit with its runs and jobs, also when a deployment of another repository names its SHA, and the deployed commit of a deployment that stays keeps its runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{{ID: 1901, Environment: "production", SHA: releaseCommit.SHA, Ref: "release/1.2", CreatedAt: releaseDeployment.CreatedAt}}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, append([]pipeline.Deployment{releaseDeployment}, hundredNewerDeployments()[:99]...)))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
			keepDeployedCommit(t, opened, payments.ID, 2050, retryCommit, []pipeline.Run{ciRun()}, nil)

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments()[99:])

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, map[string]int{"commits": 1, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		needsAfterTheTrim := []struct {
			name string
			keep func(t *testing.T, opened *store.Store)
		}{
			{
				name: "the deployed commit of a deployment of another environment",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{{ID: 1790, Environment: "staging", SHA: releaseCommit.SHA, Ref: "release/1.2", CreatedAt: releaseDeployment.CreatedAt}}))
				},
			},
			{
				name: "the head commit of an open pull request",
				keep: func(t *testing.T, opened *store.Store) {
					releasePullRequest := pipeline.PullRequest{Number: 57, Title: "Release 1.2", URL: "https://github.com/octo-org/payments/pull/57", HeadSHA: releaseCommit.SHA}
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, releasePullRequest, releaseCommit, nil, nil))
				},
			},
			{
				name: "a commit of the default branch",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, releaseCommit, nil, nil))
				},
			},
			{
				name: "a commit of a backfilled branch",
				keep: func(t *testing.T, opened *store.Store) {
					keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				},
			},
		}
		for _, need := range needsAfterTheTrim {
			t.Run("a deployed commit of a trimmed deployment that is also "+need.name+" stays with its runs", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
				keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
				need.keep(t, opened)

				err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

				require.NoError(t, err)
				require.True(t, holdsCommit(t, opened, payments.ID, releaseCommit.SHA))
				require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
			})
		}

		t.Run("a deployed commit of a trimmed deployment that is also an opened commit stays with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, releaseCommit)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("a keep of deployments leaves each commit off the default branch that no trimmed deployment named, such as the head commit of a merged pull request whose push can still bring it to the default branch, also when a deployment of another repository names its SHA", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{stagingDeployment}))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, []pipeline.Run{deployRun()}, nil))
			merged := pipeline.PullRequest{Number: refundRetry.Number, Title: refundRetry.Title, URL: refundRetry.URL, MergeCommitSHA: mergeCommit.SHA}
			require.NoError(t, opened.KeepMergedPullRequests(context.Background(), payments.ID, []pipeline.PullRequest{merged}))

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.True(t, holdsCommit(t, opened, payments.ID, refundRetryHead.SHA))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, refundRetryHead.SHA))
		})

		t.Run("a trim in one repository leaves the commit with the same SHA of another repository, with its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			ledgerRelease := pipeline.PullRequest{Number: 61, Title: "Release 1.2 of the ledger", URL: "https://github.com/octo-org/ledger/pull/61", HeadSHA: releaseCommit.SHA}
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), ledger.ID, ledgerRelease, releaseCommit, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			err := opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.NoError(t, err)
			require.False(t, holdsCommit(t, opened, payments.ID, releaseCommit.SHA))
			require.True(t, holdsCommit(t, opened, ledger.ID, releaseCommit.SHA))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, ledger.ID, releaseCommit.SHA))
		})

		t.Run("a removal of the commit of a trimmed deployment that the store refuses gives an error that names the repository, and the store keeps the deployment with its commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE DELETE ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`)
			require.NoError(t, err)

			err = opened.KeepDeployments(context.Background(), payments.ID, hundredNewerDeployments())

			require.ErrorContains(t, err, "the server cannot keep the deployments of the repository 718302541")
			require.Equal(t, []pipeline.Deployment{withSubject(releaseDeployment, releaseCommit.Subject)}, deploymentsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("a repository that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, ledger)

			err := opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "deployments"))
		})

		failedKeeps := map[string]string{
			"a deployment that the store refuses": `CREATE TRIGGER refuse BEFORE INSERT ON deployments WHEN NEW.id = 1803 BEGIN SELECT RAISE(ABORT, 'the store refuses the deployment'); END`,
			"a trim that the store refuses":       `CREATE TRIGGER refuse BEFORE DELETE ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`,
		}
		for failed, trigger := range failedKeeps {
			t.Run(failed+" gives an error that names the repository, and the store keeps nothing of the keep", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)
				deployments := []pipeline.Deployment{productionDeployment, stagingDeployment}
				for id := int64(2001); id <= 2100; id++ {
					deployments = append(deployments, pipeline.Deployment{ID: id, Environment: "staging", SHA: retryCommit.SHA, Ref: "main", CreatedAt: productionDeployment.CreatedAt})
				}

				err = opened.KeepDeployments(context.Background(), payments.ID, deployments)

				require.ErrorContains(t, err, "the server cannot keep the deployments of the repository 718302541")
				require.Equal(t, 0, rowsIn(t, path, "deployments"))
			})
		}

		t.Run("a keep of the deploy job of a deployment from a job of a run that the store refuses gives an error that names the repository, and the store keeps nothing of the keep", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE OF job_name ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the deploy job'); END`)
			require.NoError(t, err)

			err = opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)})

			require.ErrorContains(t, err, "the server cannot keep the deployments of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "deployments"))
		})

		t.Run("a store that cannot read whether it holds the repository gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`ALTER TABLE repositories RENAME TO repositories_aside`)
			require.NoError(t, err)

			err = opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment})

			require.ErrorContains(t, err, "the server cannot keep the deployments of the repository 718302541")
		})
	})

	t.Run("deployments", func(t *testing.T) {
		t.Run("gives the deployments of a repository newest first by ID, each with the subject of its commit when the store holds the commit as a commit of the default branch or as the head commit of a pull request", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetry, refundRetryHead, nil, nil))
			ofReleaseBranch := pipeline.Deployment{ID: 1801, Environment: "production", SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Ref: "release/1.2", CreatedAt: time.Date(2026, 11, 19, 16, 45, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{ofReleaseBranch, stagingDeployment, productionDeployment}))

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				withSubject(stagingDeployment, refundRetryHead.Subject),
				withSubject(productionDeployment, retryCommit.Subject),
				ofReleaseBranch,
			}, deployments)
		})

		t.Run("gives each deployment the matrix values that the name rule reads from the name of its deploy job in the workflow file of its run, and none for a job of no matrix or a job that no YAML job matches", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{
				workersDeployment(1810, 86210001),
				workersDeployment(1811, 86210003),
				workersDeployment(1812, 86210004),
				workersDeployment(1813, 86210005),
			}))

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				withSubject(workersDeployment(1813, 86210005), retryCommit.Subject),
				withSubject(workersDeployment(1812, 86210004), retryCommit.Subject),
				withMatrixValues(withSubject(workersDeployment(1811, 86210003), retryCommit.Subject), "invoices, eu"),
				withMatrixValues(withSubject(workersDeployment(1810, 86210001), retryCommit.Subject), "invoices"),
			}, deployments)
		})

		t.Run("gives the deploy jobs of two workflow files each the matrix values of its own file", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001), workersDeployment(1811, 86220001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			regions := github.WorkflowFile{BlobSHA: "6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d", Content: "name: Regions\non: push\njobs:\n  payouts:\n    name: Deploy payouts to ${{ matrix.region }}\n    strategy:\n      matrix:\n        region: [eu, us]\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
			payoutsToEU := github.JobChange{RunID: 30435002, RunAttempt: 1, Job: pipeline.Job{ID: 86220001, Name: "Deploy payouts to eu"}}
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1811, payoutsToEU, ".github/workflows/regions.yml", regions))

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				withMatrixValues(workersDeployment(1811, 86220001), "eu"),
				withMatrixValues(workersDeployment(1810, 86210001), "invoices"),
			}, deployments)
		})

		t.Run("gives only the deployments of that repository, and no subject from a commit that the store holds only for another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, nil, nil))
			ofLedger := pipeline.Deployment{ID: 1901, Environment: "production", SHA: retryCommit.SHA, Ref: "main", CreatedAt: time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{ofLedger}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deployments)
		})

		t.Run("a repository that leaves the store takes its deployments with it, and the deployments of another repository stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			ofLedger := pipeline.Deployment{ID: 1901, Environment: "production", SHA: mergeCommit.SHA, Ref: "main", CreatedAt: time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{ofLedger}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			keepDeliveries(t, opened, "leave")

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))

			require.Equal(t, 1, rowsIn(t, path, "deployments"))
			require.Empty(t, deploymentsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Deployment{ofLedger}, deploymentsIn(t, opened, ledger.ID))
		})

		t.Run("a store that cannot read its deployments gives an error that names the repository, and no deployments", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`ALTER TABLE deployments RENAME TO deployments_aside`)
			require.NoError(t, err)

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.Nil(t, deployments)
			require.ErrorContains(t, err, "the server cannot read the deployments of the repository 718302541")
		})

		t.Run("a store that fails on a later row of its deployments gives an error that names the repository, and no deployments", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE deployments RENAME TO deployments_aside;
				CREATE VIEW deployments AS SELECT repository_id, id, CASE WHEN id = 1802 THEN json('the store cannot read this row') ELSE environment END AS environment,
					sha, ref, created_at, status, status_id, status_at, commits_behind, on_branch, job_id, job_name, run_id, workflow_path, workflow_blob_sha FROM deployments_aside`)
			require.NoError(t, err)

			deployments, err := opened.Deployments(context.Background(), payments.ID)

			require.Nil(t, deployments)
			require.ErrorContains(t, err, "the server cannot read the deployments of the repository 718302541")
		})

		fileFailures := []struct {
			name   string
			change string
		}{
			{name: "cannot read the workflow files of the deploy jobs", change: `ALTER TABLE workflow_files RENAME TO workflow_files_aside`},
			{name: "holds a workflow file of a deploy job with no content", change: `ALTER TABLE workflow_files RENAME TO workflow_files_aside;
				CREATE VIEW workflow_files AS SELECT repository_id, path, blob_sha, NULL AS content FROM workflow_files_aside`},
			{name: "fails on a later workflow file of the deploy jobs", change: `ALTER TABLE workflow_files RENAME TO workflow_files_aside;
				CREATE VIEW workflow_files AS SELECT repository_id, path, blob_sha, CASE WHEN path = '.github/workflows/workers.yml' THEN json('the store cannot read this file') ELSE content END AS content FROM workflow_files_aside`},
		}
		for _, failure := range fileFailures {
			t.Run("a store that "+failure.name+" gives an error that names the repository, and no deployments", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001), workersDeployment(1811, 86220001)}))
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
				regions := github.WorkflowFile{BlobSHA: "6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d", Content: "name: Regions\non: push\njobs:\n  payouts:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
				require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1811, github.JobChange{RunID: 30435002, RunAttempt: 1, Job: pipeline.Job{ID: 86220001, Name: "payouts"}}, ".github/workflows/regions.yml", regions))
				_, err := asOperator(t, path).Exec(failure.change)
				require.NoError(t, err)

				deployments, err := opened.Deployments(context.Background(), payments.ID)

				require.Nil(t, deployments)
				require.ErrorContains(t, err, "the server cannot read the deployments of the repository 718302541")
			})
		}

		for _, column := range []string{"created_at", "status_at", "status_id"} {
			t.Run("a deployment whose "+column+" the store cannot read gives an error that names the repository, and no deployments", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
				_, err := asOperator(t, path).Exec(`UPDATE deployments SET ` + column + ` = 'the morning of the deploy'`)
				require.NoError(t, err)

				deployments, err := opened.Deployments(context.Background(), payments.ID)

				require.Nil(t, deployments)
				require.ErrorContains(t, err, "the server cannot read the deployments of the repository 718302541")
			})
		}
	})

	t.Run("runs of deployments", func(t *testing.T) {
		deployJobOfRun := func(runID, jobID int64) github.JobChange {
			return github.JobChange{RunID: runID, RunAttempt: 1, Job: pipeline.Job{ID: jobID, Name: "deploy", Status: "completed", Conclusion: "success"}}
		}
		deploymentOfJob := func(id int64, sha string, jobID int64) pipeline.Deployment {
			deployment := workersDeployment(id, jobID)
			deployment.SHA = sha
			return deployment
		}

		t.Run("gives the run of the deploy job of each deployment whose run the store holds, with its workflow name, its event, its URL and the SHA of its commit, also when the run is of another commit than the deployment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{
				deploymentOfJob(1810, retryCommit.SHA, 86210001),
				deploymentOfJob(1811, refundRetryHead.SHA, 86200801),
			}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1811, deployJobOfRun(30433510, 86200801), ".github/workflows/release.yml", github.WorkflowFile{}))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{
				{DeploymentID: 1811, Held: true, HeadSHA: releaseCommit.SHA, Run: pipeline.Run{ID: 30433510, WorkflowName: "Release", Event: "push", URL: "https://github.com/octo-org/payments/actions/runs/30433510"}},
				{DeploymentID: 1810, Held: true, HeadSHA: retryCommit.SHA, Run: pipeline.Run{ID: 30435001, WorkflowName: "Workers", Event: "push", URL: "https://github.com/octo-org/payments/actions/runs/30435001"}},
			}, runs)
		})

		t.Run("a deployment whose deploy job names a run that the store does not hold gives the run ID only, not held", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{deploymentOfJob(1810, retryCommit.SHA, 86210001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{{DeploymentID: 1810, Run: pipeline.Run{ID: 30435001}}}, runs)
		})

		t.Run("gives the deployments newest first by ID, also when their runs and the order in which the store kept them give another order", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{
				deploymentOfJob(1811, retryCommit.SHA, 86230002),
				deploymentOfJob(1810, retryCommit.SHA, 86230001),
				deploymentOfJob(1812, retryCommit.SHA, 86230003),
			}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, deployJobOfRun(30436002, 86230001), deployWorkflowPath, github.WorkflowFile{}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1811, deployJobOfRun(30436003, 86230002), deployWorkflowPath, github.WorkflowFile{}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1812, deployJobOfRun(30436001, 86230003), deployWorkflowPath, github.WorkflowFile{}))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{
				{DeploymentID: 1812, Run: pipeline.Run{ID: 30436001}},
				{DeploymentID: 1811, Run: pipeline.Run{ID: 30436003}},
				{DeploymentID: 1810, Run: pipeline.Run{ID: 30436002}},
			}, runs)
		})

		t.Run("gives nothing for a deployment with no deploy job, a deploy job that GitHub did not give, or a deploy job to read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{
				productionDeployment,
				deploymentOfJob(1810, retryCommit.SHA, 86210001),
				deploymentOfJob(1811, retryCommit.SHA, 86210002),
				deploymentOfJob(1812, retryCommit.SHA, 86210003),
			}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, github.JobChange{}, "", github.WorkflowFile{}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1812, workersJob(86210003), workersWorkflowPath, workersWorkflowFile))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{{DeploymentID: 1812, Run: pipeline.Run{ID: 30435001}}}, runs)
		})

		t.Run("gives only the deployments of the repository, and no run that the store holds for another repository", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{deploymentOfJob(1910, retryCommit.SHA, 86210002)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), ledger.ID, 1910, workersJob(86210002), workersWorkflowPath, workersWorkflowFile))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{deploymentOfJob(1810, retryCommit.SHA, 86210001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{{DeploymentID: 1810, Run: pipeline.Run{ID: 30435001}}}, runs)
		})

		t.Run("a run that the store holds at a later attempt than the attempt of the deploy job gives the run as the store holds it", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{deploymentOfJob(1810, retryCommit.SHA, 86201102)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, github.JobChange{RunID: 30433650, RunAttempt: 1, Job: pipeline.Job{ID: 86201102, Name: "staging"}}, deployWorkflowPath, deployWorkflowFile))

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []store.RunOfDeployment{
				{DeploymentID: 1810, Held: true, HeadSHA: retryCommit.SHA, Run: pipeline.Run{ID: 30433650, WorkflowName: "Deploy", Event: "workflow_run", URL: "https://github.com/octo-org/payments/actions/runs/30433650"}},
			}, runs)
		})

		t.Run("a store that cannot read gives an error that names the repository, and no runs", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			runs, err := closed.RunsOfDeployments(context.Background(), payments.ID)

			require.Nil(t, runs)
			require.ErrorContains(t, err, "the server cannot read the runs of the deployments of the repository 718302541")
		})

		t.Run("a deployment whose run ID the store cannot read gives an error that names the repository, and no runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{deploymentOfJob(1810, retryCommit.SHA, 86210001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			_, err := asOperator(t, path).Exec(`UPDATE deployments SET run_id = 'the run of the deploy'`)
			require.NoError(t, err)

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.Nil(t, runs)
			require.ErrorContains(t, err, "the server cannot read the runs of the deployments of the repository 718302541")
		})

		t.Run("a store that fails on a later row gives an error that names the repository, and no runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{deploymentOfJob(1810, retryCommit.SHA, 86210001), deploymentOfJob(1811, retryCommit.SHA, 86210002)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1811, workersJob(86210002), workersWorkflowPath, workersWorkflowFile))
			_, err := asOperator(t, path).Exec(`ALTER TABLE deployments RENAME TO deployments_aside;
				CREATE VIEW deployments AS SELECT repository_id, id, environment, sha, ref, created_at, status, status_id, status_at, commits_behind, on_branch, job_id, job_name,
					CASE WHEN id = 1810 THEN json('the store cannot read this row') ELSE run_id END AS run_id, workflow_path, workflow_blob_sha FROM deployments_aside`)
			require.NoError(t, err)

			runs, err := opened.RunsOfDeployments(context.Background(), payments.ID)

			require.Nil(t, runs)
			require.ErrorContains(t, err, "the server cannot read the runs of the deployments of the repository 718302541")
		})
	})

	t.Run("keep deploy job", func(t *testing.T) {
		t.Run("keeps the job name, the run and the workflow file that the board read for a deployment whose deploy job is to read, and the deployment has no deploy job to read and gives the matrix values of the job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1811, 86210003)}))

			err := opened.KeepDeployJob(context.Background(), payments.ID, 1811, workersJob(86210003), workersWorkflowPath, workersWorkflowFile)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withMatrixValues(workersDeployment(1811, 86210003), "invoices, eu")}, deploymentsIn(t, opened, payments.ID))
			path, file, found, err := opened.WorkflowFileOfRun(context.Background(), payments.ID, 30435001)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, workersWorkflowPath, path)
			require.Equal(t, workersWorkflowFile, file)
		})

		notGiven := []struct {
			name string
			job  github.JobChange
			path string
		}{
			{name: "a job that GitHub does not give"},
			{name: "a run that GitHub does not give", job: workersJob(86210001)},
			{name: "a workflow file that GitHub does not give", job: workersJob(86210001), path: workersWorkflowPath},
		}
		for _, read := range notGiven {
			t.Run(read.name+" keeps the deploy job as read, with no matrix values", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))

				err := opened.KeepDeployJob(context.Background(), payments.ID, 1810, read.job, read.path, github.WorkflowFile{})

				require.NoError(t, err)
				require.Equal(t, []pipeline.Deployment{workersDeployment(1810, 86210001)}, deploymentsIn(t, opened, payments.ID))
				require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			})
		}

		t.Run("a deployment whose deploy job the store holds keeps the held deploy job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))

			err := opened.KeepDeployJob(context.Background(), payments.ID, 1810, github.JobChange{}, "", github.WorkflowFile{})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withMatrixValues(workersDeployment(1810, 86210001), "invoices")}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a deployment that the store does not hold, or holds only for another repository, keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))

			err := opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile)

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, ledger.ID))
		})

		t.Run("a deployment that another connection trims while the keep waits for the write lock keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
			holdWriteLockWith(t, path, 300*time.Millisecond, `DELETE FROM deployments WHERE id = 1810`)

			err := opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile)

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "workflow_files"))
			require.Equal(t, 0, rowsIn(t, path, "deployments"))
		})

		refusals := map[string]string{
			"the deploy job":    `CREATE TRIGGER refuse BEFORE UPDATE ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the deploy job'); END`,
			"the workflow file": `CREATE TRIGGER refuse BEFORE INSERT ON workflow_files BEGIN SELECT RAISE(ABORT, 'the store refuses the workflow file'); END`,
		}
		for refused, trigger := range refusals {
			t.Run("a keep whose "+refused+" the store refuses gives an error that names the deployment and the repository, and the deploy job stays to read", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
				_, err := asOperator(t, path).Exec(trigger)
				require.NoError(t, err)

				err = opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile)

				require.ErrorContains(t, err, "the server cannot keep the deploy job of the deployment 1810 of the repository 718302541")
				require.Equal(t, []pipeline.Deployment{withJobToRead(workersDeployment(1810, 86210001))}, deploymentsIn(t, opened, payments.ID))
			})
		}
	})

	t.Run("workflow file of run", func(t *testing.T) {
		t.Run("gives the workflow path and the workflow file of a run that the store keeps, also when the store holds the run at a later attempt than the attempt of a job", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}))

			path, file, found, err := opened.WorkflowFileOfRun(context.Background(), payments.ID, deployRun().ID)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, deployWorkflowPath, path)
			require.Equal(t, deployWorkflowFile, file)
		})

		t.Run("gives the workflow path and the workflow file of a run whose file the deploy job of another deployment holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
			require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, workersWorkflowFile))

			path, file, found, err := opened.WorkflowFileOfRun(context.Background(), payments.ID, 30435001)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, workersWorkflowPath, path)
			require.Equal(t, workersWorkflowFile, file)
		})

		noFile := []struct {
			name string
			keep func(t *testing.T, opened *store.Store)
		}{
			{
				name: "a run that the store holds only for another repository",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, retryCommit, []pipeline.Run{workersRun()}, github.WorkflowFiles{workersWorkflowPath: workersWorkflowFile}))
				},
			},
			{
				name: "a run that the store holds with no workflow file",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{workersRun()}, nil))
				},
			},
			{
				name: "a run whose deploy job the store holds with no workflow file",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{workersDeployment(1810, 86210001)}))
					require.NoError(t, opened.KeepDeployJob(context.Background(), payments.ID, 1810, workersJob(86210001), workersWorkflowPath, github.WorkflowFile{}))
				},
			},
			{
				name: "a run that the store does not hold",
				keep: func(t *testing.T, opened *store.Store) {},
			},
		}
		for _, run := range noFile {
			t.Run(run.name+" gives found = false", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				run.keep(t, opened)

				_, _, found, err := opened.WorkflowFileOfRun(context.Background(), payments.ID, 30435001)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a store that cannot read the workflow files gives an error that names the run and the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`ALTER TABLE workflow_files RENAME TO workflow_files_aside`)
			require.NoError(t, err)

			_, _, found, err := opened.WorkflowFileOfRun(context.Background(), payments.ID, 30435001)

			require.ErrorContains(t, err, "the server cannot read the workflow file of the run 30435001 of the repository 718302541")
			require.False(t, found)
		})
	})

	t.Run("keep deployed commit", func(t *testing.T) {
		t.Run("keeps the deployed commit of a deployment that the store holds, with the runs, the jobs and the workflow files of the commit, as a commit off the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun(), deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.True(t, kept)
			held, found, err := opened.Commit(context.Background(), payments.ID, releaseCommit.SHA)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldCommit{Commit: releaseCommit, OnDefaultBranch: false}, held)
			require.Equal(t, []pipeline.Run{releaseRun(), deployRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, releaseCommit.SHA))
			require.Empty(t, commitsIn(t, opened, payments.ID))
		})

		t.Run("a deployed commit that the store holds as a commit of the default branch stays a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, productionDeployment.ID, retryCommit, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a later keep with an older state of a run of the commit keeps the newer state that the store holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			keepDeployedCommit(t, opened, payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{deployRun()}, nil)
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, releaseCommit.SHA, completed, nil))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			require.True(t, kept)
			completed.Jobs = deployRun().Jobs
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("a deployment that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a deployment that the store holds only for another repository keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{releaseDeployment}))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a commit that is not the deployed commit of the deployment keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, retryCommit, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a deployment that another connection trims while the keep waits for the write lock keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
			holdWriteLockWith(t, path, 300*time.Millisecond, `DELETE FROM deployments WHERE id = 1801`)

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		refusals := []struct {
			refused string
			trigger string
			runs    []pipeline.Run
		}{
			{refused: "the commit", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits'); END`},
			{refused: "a job", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`, runs: []pipeline.Run{releaseRun()}},
		}
		for _, refusal := range refusals {
			t.Run(refusal.refused+" that the store refuses gives an error that names the commit, the deployment and the repository, and the store keeps nothing of the commit", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
				_, err := asOperator(t, path).Exec(refusal.trigger)
				require.NoError(t, err)

				kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, refusal.runs, nil)

				require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the deployment 1801 of the repository 718302541")
				require.False(t, kept)
				require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
			})
		}

		t.Run("a store that cannot read whether it holds the deployment gives an error that names the deployment", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`ALTER TABLE deployments RENAME TO deployments_aside`)
			require.NoError(t, err)

			kept, err := opened.KeepDeployedCommit(context.Background(), payments.ID, releaseDeployment.ID, releaseCommit, nil, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the deployment 1801 of the repository 718302541")
			require.False(t, kept)
		})
	})

	t.Run("keep commits behind", func(t *testing.T) {
		afterAPush := append([]pipeline.Commit{{SHA: "e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5", Subject: "Retry a declined card once more", Author: "Ada Lovelace"}}, newestCommitsBehindProduction...)

		t.Run("keeps the commits behind of a deployment that the store holds, which its deployments give with it, and a deployment with no commits behind gives none", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				stagingDeployment,
				withBehind(productionDeployment, pipeline.CommitsBehind{Count: 3, OnBranch: true}),
			}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("keeps a commit that is not on the branch as not on the branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, releaseDeployment.ID, pipeline.CommitsBehind{OnBranch: false})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{withBehind(releaseDeployment, pipeline.CommitsBehind{OnBranch: false})}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("keeps the newest commits behind of the deployment in the order of the read", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction})

			require.NoError(t, err)
			require.Equal(t, newestCommitsBehindProduction, newestCommitsBehindIn(t, opened, payments.ID, productionDeployment.ID))
		})

		t.Run("a later keep keeps its newest commits behind in place of those that the deployment held, and the count of the later keep", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 4, OnBranch: true, NewestCommits: afterAPush})

			require.NoError(t, err)
			require.Equal(t, afterAPush, newestCommitsBehindIn(t, opened, payments.ID, productionDeployment.ID))
			require.Equal(t, []pipeline.Deployment{withBehind(productionDeployment, pipeline.CommitsBehind{Count: 4, OnBranch: true})}, deploymentsIn(t, opened, payments.ID))
		})

		t.Run("a later keep with no commit leaves the deployment no newest commit behind", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 0, OnBranch: true})

			require.NoError(t, err)
			require.Empty(t, newestCommitsBehindIn(t, opened, payments.ID, productionDeployment.ID))
			require.Equal(t, 0, rowsIn(t, path, "newest_commits_behind"))
		})

		t.Run("a keep for one deployment leaves the newest commits behind of another deployment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, stagingDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: newestCommitsBehindStaging}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction})

			require.NoError(t, err)
			require.Equal(t, newestCommitsBehindStaging, newestCommitsBehindIn(t, opened, payments.ID, stagingDeployment.ID))
		})

		t.Run("a deployment that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction})

			require.NoError(t, err)
			require.Equal(t, map[string]int{"deployments": 0, "newest_commits_behind": 0}, map[string]int{
				"deployments":           rowsIn(t, path, "deployments"),
				"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
			})
		})

		t.Run("a deployment that the store holds only for another repository keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{productionDeployment}))

			err := opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deploymentsIn(t, opened, ledger.ID))
			require.Empty(t, deploymentsIn(t, opened, payments.ID))
			require.Equal(t, 0, rowsIn(t, path, "newest_commits_behind"))
		})

		t.Run("a deployment that another connection trims while the keep waits for the write lock keeps nothing and gives no error", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment}))
				holdWriteLockWith(t, path, 300*time.Millisecond, `DELETE FROM deployments WHERE id = 1801`)

				err := opened.KeepCommitsBehind(context.Background(), payments.ID, releaseDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction})

				require.NoError(t, err)
				require.Equal(t, map[string]int{"deployments": 0, "newest_commits_behind": 0}, map[string]int{
					"deployments":           rowsIn(t, path, "deployments"),
					"newest_commits_behind": rowsIn(t, path, "newest_commits_behind"),
				})
			})
		})

		t.Run("the trim of a deployment takes its newest commits behind with it, and the newest commits behind of a deployment that stays stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{releaseDeployment, stagingDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, releaseDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, stagingDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: newestCommitsBehindStaging}))
			var hundredNewer []pipeline.Deployment
			for id := int64(2001); id <= 2100; id++ {
				hundredNewer = append(hundredNewer, pipeline.Deployment{ID: id, Environment: "production", SHA: retryCommit.SHA, Ref: "main", CreatedAt: productionDeployment.CreatedAt})
			}

			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, hundredNewer))

			require.Empty(t, newestCommitsBehindIn(t, opened, payments.ID, releaseDeployment.ID))
			require.Equal(t, newestCommitsBehindStaging, newestCommitsBehindIn(t, opened, payments.ID, stagingDeployment.ID))
			require.Equal(t, len(newestCommitsBehindStaging), rowsIn(t, path, "newest_commits_behind"))
		})

		t.Run("a repository that leaves the store takes the newest commits behind of its deployments with it, and those of another repository stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{stagingDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), ledger.ID, stagingDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: newestCommitsBehindStaging}))
			keepDeliveries(t, opened, "leave")

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))

			require.Equal(t, len(newestCommitsBehindStaging), rowsIn(t, path, "newest_commits_behind"))
			require.Equal(t, newestCommitsBehindStaging, newestCommitsBehindIn(t, opened, ledger.ID, stagingDeployment.ID))
		})

		refusals := []struct {
			refused string
			trigger string
			behind  pipeline.CommitsBehind
		}{
			{
				refused: "the count",
				trigger: `CREATE TRIGGER refuse BEFORE UPDATE ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`,
				behind:  pipeline.CommitsBehind{Count: 4, OnBranch: true, NewestCommits: afterAPush},
			},
			{
				refused: "the removal of the newest commits behind that the deployment held, in a keep with no commit",
				trigger: `CREATE TRIGGER refuse BEFORE DELETE ON newest_commits_behind BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`,
				behind:  pipeline.CommitsBehind{Count: 0, OnBranch: true},
			},
			{
				refused: "a newest commit behind",
				trigger: `CREATE TRIGGER refuse BEFORE INSERT ON newest_commits_behind WHEN NEW.sha = 'e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5' BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`,
				behind:  pipeline.CommitsBehind{Count: 4, OnBranch: true, NewestCommits: afterAPush},
			},
		}
		for _, refusal := range refusals {
			t.Run("a keep that the store refuses at "+refusal.refused+" gives an error that names the deployment and the repository, and the deployment keeps the count and the newest commits behind that it held", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
				_, err := asOperator(t, path).Exec(refusal.trigger)
				require.NoError(t, err)

				err = opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, refusal.behind)

				require.ErrorContains(t, err, "the server cannot keep the commits behind of the deployment 1802 of the repository 718302541")
				require.Equal(t, []pipeline.Deployment{withBehind(productionDeployment, pipeline.CommitsBehind{Count: 3, OnBranch: true})}, deploymentsIn(t, opened, payments.ID))
				require.Equal(t, newestCommitsBehindProduction, newestCommitsBehindIn(t, opened, payments.ID, productionDeployment.ID))
			})
		}
	})

	t.Run("commits behind", func(t *testing.T) {
		t.Run("gives the count, whether the branch holds the commit and the newest commits behind of one deployment of a repository, newest first, as kept, and not those of another deployment", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, stagingDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: newestCommitsBehindStaging}))

			behind, err := opened.CommitsBehind(context.Background(), payments.ID, productionDeployment.ID)

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}, behind)
		})

		t.Run("a deployment whose commit is not on the branch gives its count and its newest commits behind, not on the branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: false, NewestCommits: newestCommitsBehindStaging}))

			behind, err := opened.CommitsBehind(context.Background(), payments.ID, productionDeployment.ID)

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 1, OnBranch: false, NewestCommits: newestCommitsBehindStaging}, behind)
		})

		t.Run("a deployment with a count and no newest commit behind gives the count with no commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment, stagingDeployment}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 0, OnBranch: true}))
			require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, stagingDeployment.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true, NewestCommits: newestCommitsBehindStaging}))

			behind, err := opened.CommitsBehind(context.Background(), payments.ID, productionDeployment.ID)

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 0, OnBranch: true}, behind)
		})

		noneHeld := map[string]func(t *testing.T, opened *store.Store){
			"a deployment whose commits behind the board did not read": func(t *testing.T, opened *store.Store) {
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
			},
			"a deployment that the store does not hold": func(t *testing.T, opened *store.Store) {},
			"a deployment that the store holds only for another repository": func(t *testing.T, opened *store.Store) {
				require.NoError(t, opened.KeepDeployments(context.Background(), ledger.ID, []pipeline.Deployment{productionDeployment}))
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), ledger.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
			},
		}
		for none, keep := range noneHeld {
			t.Run(none+" gives no commits behind", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				keep(t, opened)

				behind, err := opened.CommitsBehind(context.Background(), payments.ID, productionDeployment.ID)

				require.NoError(t, err)
				require.Equal(t, pipeline.CommitsBehind{}, behind)
			})
		}

		failedReads := map[string]string{
			"cannot read the newest commits behind":   `ALTER TABLE newest_commits_behind RENAME TO newest_commits_behind_aside`,
			"cannot read the count of the deployment": `UPDATE deployments SET commits_behind = 'many'`,
			"fails between the first and the second newest commit behind": `ALTER TABLE newest_commits_behind RENAME TO newest_commits_behind_aside;
				CREATE VIEW newest_commits_behind AS SELECT repository_id, deployment_id, position, sha, subject,
					CASE WHEN position = 1 THEN json('not json') ELSE author END AS author FROM newest_commits_behind_aside`,
		}
		for failed, change := range failedReads {
			t.Run("a store that "+failed+" gives an error that names the deployment and the repository, and no commits behind", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), payments.ID, productionDeployment.ID, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: newestCommitsBehindProduction}))
				_, err := asOperator(t, path).Exec(change)
				require.NoError(t, err)

				behind, err := opened.CommitsBehind(context.Background(), payments.ID, productionDeployment.ID)

				require.ErrorContains(t, err, "the server cannot read the commits behind of the deployment 1802 of the repository 718302541")
				require.Equal(t, pipeline.CommitsBehind{}, behind)
			})
		}
	})

	t.Run("keep default branch", func(t *testing.T) {
		t.Run("keeps the name of the default branch of a repository, which the default branch gives", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), ledger.ID, "trunk"))

			err := opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.NoError(t, err)
			require.Equal(t, map[int64]string{payments.ID: "main", ledger.ID: "trunk"}, map[int64]string{
				payments.ID: defaultBranchIn(t, opened, payments.ID),
				ledger.ID:   defaultBranchIn(t, opened, ledger.ID),
			})
		})

		t.Run("a later keep replaces the default branch, and the branch that was the default stays as a branch with its newest run", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "master"))
			master := pipeline.Branch{Name: "master", NewestRunAt: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{master}))

			err := opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.NoError(t, err)
			require.Equal(t, "main", defaultBranchIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Branch{master}, otherBranchesIn(t, opened, payments.ID))
		})

		t.Run("a branch with a run that becomes the default branch keeps its newest run, and leaves the other branches with runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "main", NewestRunAt: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}}))

			err := opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.NoError(t, err)
			require.Equal(t, "main", defaultBranchIn(t, opened, payments.ID))
			require.Empty(t, otherBranchesIn(t, opened, payments.ID))
		})

		t.Run("a keep for a repository that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepDefaultBranch(context.Background(), ledger.ID, "main")

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "branches"))
		})

		t.Run("a keep that the store refuses gives an error that names the branch and the repository, and keeps nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			err = opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.ErrorContains(t, err, "the server cannot keep the default branch main of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "branches"))
		})

		t.Run("a replace of the default branch that the store refuses keeps the default branch as it was", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "master"))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			err = opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.ErrorContains(t, err, "the server cannot keep the default branch main of the repository 718302541")
			require.Equal(t, "master", defaultBranchIn(t, opened, payments.ID))
		})

		t.Run("a store that refuses to take the default from the branch that was the default gives an error that names the branch and the repository, and keeps the default branch as it was", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "master"))
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			err = opened.KeepDefaultBranch(context.Background(), payments.ID, "main")

			require.ErrorContains(t, err, "the server cannot keep the default branch main of the repository 718302541")
			require.Equal(t, "master", defaultBranchIn(t, opened, payments.ID))
		})
	})

	t.Run("keep branches", func(t *testing.T) {
		t.Run("keeps each branch with the time of its newest run, which the other branches with runs give", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			release := pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}
			hotfix := pipeline.Branch{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)}

			err := opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release, hotfix})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{release, hotfix}, otherBranchesIn(t, opened, payments.ID))
		})

		t.Run("keeps the later of the time that the store holds and the given time, so the keep of an older run does not move a branch down", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			}))

			err := opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)},
			})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)},
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
			}, otherBranchesIn(t, opened, payments.ID))
		})

		t.Run("two names that differ only in case are two branches", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			upper := pipeline.Branch{Name: "Release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}
			lower := pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)}

			err := opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{upper, lower})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{upper, lower}, otherBranchesIn(t, opened, payments.ID))
		})

		t.Run("a kept branch has no time of a backfill, neither asked nor finished", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}})

			require.NoError(t, err)
			var asked, finished sql.NullString
			require.NoError(t, asOperator(t, path).QueryRow(`SELECT backfill_asked_at, backfill_finished_at FROM branches WHERE repository_id = 718302541 AND name = 'release/1.2'`).Scan(&asked, &finished))
			require.Equal(t, []sql.NullString{{}, {}}, []sql.NullString{asked, finished})
		})

		t.Run("a keep for a repository that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepBranches(context.Background(), ledger.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}})

			require.NoError(t, err)
			require.Equal(t, 0, rowsIn(t, path, "branches"))
		})

		t.Run("a keep that the store refuses gives an error that names the repository, and keeps none of the branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON branches WHEN NEW.name = 'hotfix' BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			err = opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			})

			require.ErrorContains(t, err, "the server cannot keep the branches of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "branches"))
		})

		t.Run("a store that cannot read whether it holds the repository gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE repositories RENAME TO repositories_aside`)
			require.NoError(t, err)

			err = opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}})

			require.ErrorContains(t, err, "the server cannot keep the branches of the repository 718302541")
		})
	})

	t.Run("default branch", func(t *testing.T) {
		t.Run("a repository with no default branch in the store gives none, also when it has branches with runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "main", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))

			name, found, err := opened.DefaultBranch(context.Background(), payments.ID)

			require.NoError(t, err)
			require.False(t, found)
			require.Empty(t, name)
		})

		t.Run("a store that cannot read the branches gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branches RENAME TO branches_aside`)
			require.NoError(t, err)

			_, _, err = opened.DefaultBranch(context.Background(), payments.ID)

			require.ErrorContains(t, err, "the server cannot read the default branch of the repository 718302541")
		})
	})

	t.Run("other branches with runs since", func(t *testing.T) {
		t.Run("gives the branches whose newest run is at or after the time, the newest run first, two of the same time in the order of their names, at most the count asked, and leaves out the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			since := time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "main", NewestRunAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)},
				{Name: "hotfix-b", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
				{Name: "release/1.1", NewestRunAt: time.Date(2026, 10, 29, 8, 59, 59, 0, time.UTC)},
				{Name: "hotfix-a", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "release/1.0", NewestRunAt: since},
			}))
			require.NoError(t, opened.KeepBranches(context.Background(), ledger.ID, []pipeline.Branch{{Name: "ledger-only", NewestRunAt: time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)}}))

			branches, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, since, 3)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix-a", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
				{Name: "hotfix-b", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			}, branches)
			all, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, since, 10)
			require.NoError(t, err)
			require.Equal(t, []string{"release/1.2", "hotfix-a", "hotfix-b", "release/1.0"}, namesOf(all))
		})

		t.Run("a repository that leaves the store takes its branches with it, and has none when it joins again", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			ledgerRelease := pipeline.Branch{Name: "release/2.0", NewestRunAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)}
			require.NoError(t, opened.KeepBranches(context.Background(), ledger.ID, []pipeline.Branch{ledgerRelease}))
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			_, found, err := opened.DefaultBranch(context.Background(), payments.ID)
			require.NoError(t, err)
			require.False(t, found)
			require.Empty(t, otherBranchesIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Branch{ledgerRelease}, otherBranchesIn(t, opened, ledger.ID))
		})

		t.Run("a store that cannot read the branches gives an error that names the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branches RENAME TO branches_aside`)
			require.NoError(t, err)

			branches, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, time.Time{}, 100)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541")
		})

		t.Run("a name of a branch that the store cannot read gives an error that names the repository, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE branches RENAME TO branches_aside;
				CREATE VIEW branches AS SELECT repository_id, NULL AS name, default_branch, newest_run_at FROM branches_aside`)
			require.NoError(t, err)

			branches, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, time.Time{}, 100)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541")
		})

		t.Run("a branch that the store cannot read after a branch that it read gives an error that names the repository, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)},
				{Name: "release/1.1", NewestRunAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)},
				{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			}))
			_, err := asOperator(t, path).Exec(`ALTER TABLE branches RENAME TO branches_aside;
				CREATE VIEW branches AS SELECT repository_id, CASE WHEN name = 'hotfix' THEN json('not json') ELSE name END AS name, default_branch, newest_run_at FROM branches_aside`)
			require.NoError(t, err)

			branches, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, time.Time{}, 100)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541")
		})

		t.Run("a time of a branch in the store that is not a time gives an error that names the repository, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}}))
			_, err := asOperator(t, path).Exec(`UPDATE branches SET newest_run_at = 'yesterday'`)
			require.NoError(t, err)

			branches, err := opened.OtherBranchesWithRunsSince(context.Background(), payments.ID, time.Time{}, 100)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541")
		})
	})

	t.Run("keep branch commit", func(t *testing.T) {
		t.Run("keeps a commit with its runs, their jobs and the workflow files as a commit of the branch, and not as a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)

			err := opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Empty(t, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{deployRun(), ciRun()}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("a commit that the store holds as a commit of the default branch stays one with its runs, and joins the commits of the branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			keepBranches(t, opened, payments.ID, releaseBranch)

			err := opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, retryCommit, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Commit{retryCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a later keep of an older state of a run keeps the newer state that the store holds, with the jobs that it holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{deployRun()}, nil))
			completed := deployRun()
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 20, 9, 40, 2, 0, time.UTC)
			completed.Jobs = nil
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, releaseCommit.SHA, completed, nil))

			err := opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			completed.Jobs = deployRun().Jobs
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, releaseCommit.SHA))
		})

		t.Run("a second keep of a commit of the branch keeps it once, with the subject of the second", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, nil, nil))
			reworded := releaseCommit
			reworded.Subject = "Release 1.2 with the payment and refund retries"

			err := opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, reworded, nil, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{reworded}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a branch that the store does not hold gives an error that names the commit, the branch and the repository, and the store keeps nothing of the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)

			err := opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the branch release/1.2 of the repository 718302541")
			require.ErrorIs(t, err, store.ErrLeftTheStore)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a store that cannot read whether it holds the branch gives an error that names the commit, the branch and the repository, and does not say that the repository left the store", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branch_commits RENAME TO branch_commits_aside; ALTER TABLE branches RENAME TO branches_aside`)
			require.NoError(t, err)

			err = opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the branch release/1.2 of the repository 718302541")
			require.NotErrorIs(t, err, store.ErrLeftTheStore)
		})

		t.Run("a job that the store refuses gives an error that names the commit, the branch and the repository, and the store keeps nothing of the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`)
			require.NoError(t, err)

			err = opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the branch release/1.2 of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0, "branch_commits": 0}, map[string]int{"commits": rowsIn(t, path, "commits"), "runs": rowsIn(t, path, "runs"), "jobs": rowsIn(t, path, "jobs"), "branch_commits": rowsIn(t, path, "branch_commits")})
		})

		t.Run("a commit of the branch that the store refuses gives an error that names the commit, the branch and the repository, and the store keeps nothing of the commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the commit of the branch'); END`)
			require.NoError(t, err)

			err = opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, []pipeline.Run{releaseRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the commit 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d of the branch release/1.2 of the repository 718302541")
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})
	})

	t.Run("keep branch commit if held", func(t *testing.T) {
		t.Run("a commit that the store holds joins the commits of the branch with its runs and its flag of the default branch, and is kept", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			keepBranches(t, opened, payments.ID, releaseBranch)

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, retryCommit.SHA)

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, []pipeline.Commit{retryCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		t.Run("a commit that the store holds, of a branch that the store does not hold, gives an error that says that the repository left the store, and the store keeps nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			held, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, retryCommit.SHA)

			require.False(t, held)
			require.ErrorIs(t, err, store.ErrLeftTheStore)
			require.Equal(t, 0, rowsIn(t, path, "branch_commits"))
		})

		t.Run("a commit that the store does not hold is not kept, and the store keeps nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, releaseCommit.SHA)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, map[string]int{"commits": 0, "branch_commits": 0}, map[string]int{"commits": rowsIn(t, path, "commits"), "branch_commits": rowsIn(t, path, "branch_commits")})
		})

		t.Run("a SHA that the store holds only for another repository is not kept", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			require.NoError(t, opened.KeepCommit(context.Background(), ledger.ID, releaseCommit, nil, nil))
			keepBranches(t, opened, payments.ID, releaseBranch)

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, releaseCommit.SHA)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, 0, rowsIn(t, path, "branch_commits"))
		})

		t.Run("a commit that is already a commit of the branch is kept, once", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, releaseCommit, nil, nil))

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, releaseCommit.SHA)

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, []pipeline.Commit{releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a commit of the branch that the store refuses gives an error that names the commit, the branch and the repository, and is not kept", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the commit of the branch'); END`)
			require.NoError(t, err)

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, retryCommit.SHA)

			require.False(t, kept)
			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the branch release/1.2 of the repository 718302541")
		})

		t.Run("a store that cannot read whether it holds the commit gives an error that names the commit, the branch and the repository, and the commit is not kept", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`ALTER TABLE commits RENAME TO commits_aside`)
			require.NoError(t, err)

			kept, err := opened.KeepBranchCommitIfHeld(context.Background(), payments.ID, releaseBranch.Name, retryCommit.SHA)

			require.False(t, kept)
			require.ErrorContains(t, err, "the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the branch release/1.2 of the repository 718302541")
		})
	})

	t.Run("keep branch push", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: retryCommit.CommittedAt.Add(time.Minute), Parents: []string{retryCommit.SHA}}
		mergeOfLog := pipeline.Commit{SHA: mergeCommit.SHA, Subject: mergeCommit.Subject, Author: mergeCommit.Author, CommittedAt: retryCommit.CommittedAt.Add(2 * time.Minute), Parents: []string{logRetry.SHA, "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"}}

		t.Run("keeps each commit of the push as a commit of the backfilled branch, with the runs and the workflow files of the newest commit, the first one given, and says that it kept them", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)

			kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{mergeOfLog, logRetry, retryCommit}, []pipeline.Run{deployRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, []pipeline.Commit{mergeOfLog, logRetry, retryCommit, releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Equal(t, []pipeline.Run{deployRun()}, runsIn(t, opened, payments.ID, mergeOfLog.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, mergeOfLog.SHA))
			require.Empty(t, runsIn(t, opened, payments.ID, logRetry.SHA))
			require.Empty(t, commitsIn(t, opened, payments.ID))
		})

		t.Run("a commit that the store holds as a commit of the default branch stays one with its runs, and a new commit of the push is not a commit of the default branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)

			kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{logRetry, retryCommit}, nil, nil)

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, []pipeline.Commit{retryCommit}, commitsIn(t, opened, payments.ID))
			require.Equal(t, []pipeline.Commit{logRetry, retryCommit, releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		for _, notKept := range []struct {
			name  string
			setup func(t *testing.T, opened *store.Store)
		}{
			{name: "a branch that the store holds and did not backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
			}},
			{name: "a branch that waits for its first backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			}},
			{name: "a backfilled branch that waits for its backfill again", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			}},
			{name: "a backfilled branch that became the default branch", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, releaseBranch.Name))
			}},
			{name: "a branch that the store does not hold", setup: func(t *testing.T, opened *store.Store) {}},
			{name: "a branch that the store backfilled only for another repository", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, ledger.ID, releaseBranch, releaseCommit, nil)
			}},
		} {
			t.Run(notKept.name+" keeps no commit of the push, and says that it kept nothing", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				notKept.setup(t, opened)

				kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{logRetry, retryCommit}, []pipeline.Run{ciRun()}, nil)

				require.NoError(t, err)
				require.False(t, kept)
				require.Equal(t, []bool{false, false}, []bool{holdsCommit(t, opened, payments.ID, logRetry.SHA), holdsCommit(t, opened, payments.ID, retryCommit.SHA)})
			})
		}

		t.Run("a push with no commit keeps nothing, and says that it kept nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)

			kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, nil, nil, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, []pipeline.Commit{releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a branch that another connection marks to backfill while the keep waits for the write lock keeps no commit of the push, and says that it kept nothing", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
			holdWriteLockWith(t, path, 300*time.Millisecond, `UPDATE branches SET backfill_asked_at = '2026-11-30T10:00:00.000000000Z' WHERE name = 'release/1.2'`)

			kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{logRetry, retryCommit}, []pipeline.Run{ciRun()}, nil)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, []pipeline.Commit{releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
		})

		for _, refused := range []struct {
			name    string
			trigger string
		}{
			{name: "the newest commit", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON commits WHEN NEW.sha = '` + mergeOfLog.SHA + `' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit'); END`},
			{name: "the oldest commit", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON commits WHEN NEW.sha = '` + retryCommit.SHA + `' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit'); END`},
			{name: "a run of the newest commit", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses the run'); END`},
			{name: "the oldest commit of the branch", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON branch_commits WHEN NEW.sha = '` + retryCommit.SHA + `' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit of the branch'); END`},
		} {
			t.Run("an error of the store at "+refused.name+" keeps no commit of the push, and names the newest commit, the branch and the repository", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				_, err := asOperator(t, path).Exec(refused.trigger)
				require.NoError(t, err)

				kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{mergeOfLog, logRetry, retryCommit}, []pipeline.Run{deployRun()}, nil)

				require.ErrorContains(t, err, "the server cannot keep the push to "+mergeOfLog.SHA+" of the branch release/1.2 of the repository 718302541")
				require.False(t, kept)
				require.Equal(t, []pipeline.Commit{releaseCommit}, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
				require.Equal(t, 1, rowsIn(t, path, "commits"))
				require.Equal(t, 0, rowsIn(t, path, "runs"))
			})
		}

		t.Run("a store that cannot read whether it keeps the pushes of the branch gives an error that names the newest commit, the branch and the repository, and keeps no commit of the push", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branch_commits RENAME TO branch_commits_aside; ALTER TABLE branches RENAME TO branches_aside`)
			require.NoError(t, err)

			kept, err := opened.KeepBranchPush(context.Background(), payments.ID, releaseBranch.Name, []pipeline.Commit{logRetry, retryCommit}, nil, nil)

			require.ErrorContains(t, err, "the server cannot keep the push to "+logRetry.SHA+" of the branch release/1.2 of the repository 718302541")
			require.False(t, kept)
			require.Equal(t, 1, rowsIn(t, path, "commits"))
		})
	})

	t.Run("branch commits", func(t *testing.T) {
		t.Run("gives the commits of the branch newest first by their time, whatever the order in which the store kept them, and no commit that only another branch, only the default branch or the same branch of another repository holds", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBranches(t, opened, payments.ID, releaseBranch, hotfixBranch)
			keepBranches(t, opened, ledger.ID, releaseBranch)
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: time.Date(2026, 11, 20, 9, 16, 40, 0, time.UTC), Parents: []string{retryCommit.SHA}}
			for _, commit := range []pipeline.Commit{retryCommit, mergeCommit, logRetry} {
				require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, commit, nil, nil))
			}
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, hotfixBranch.Name, refundRetryHead, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, releaseCommit, nil, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), ledger.ID, releaseBranch.Name, refundRetryPushedHead, nil, nil))

			commits, err := opened.BranchCommits(context.Background(), payments.ID, releaseBranch.Name, math.MaxInt)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeCommit, logRetry, retryCommit}, commits)
		})

		t.Run("commits with the same time come in the order that the store kept them as commits of the branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			sameTime := time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC)
			first := pipeline.Commit{SHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Subject: "Log the retry of the payment client", Author: "Ada Lovelace", CommittedAt: sameTime}
			second := pipeline.Commit{SHA: "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", Subject: "Bump the Go version", Author: "Grace Hopper", CommittedAt: sameTime}
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, second, nil, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, first, nil, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, second, nil, nil))

			commits, err := opened.BranchCommits(context.Background(), payments.ID, releaseBranch.Name, math.MaxInt)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{first, second}, commits)
		})

		t.Run("gives at most the number of commits asked, the newest", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			for _, commit := range []pipeline.Commit{retryCommit, mergeCommit, refundRetryHead} {
				require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, commit, nil, nil))
			}

			commits, err := opened.BranchCommits(context.Background(), payments.ID, releaseBranch.Name, 2)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{refundRetryHead, mergeCommit}, commits)
		})

		t.Run("a repository that leaves the store takes the commits of its branches with it, and has none when it joins again, and the commits of the branches of another repository stay", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBranches(t, opened, payments.ID, releaseBranch)
			keepBranches(t, opened, ledger.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, retryCommit, []pipeline.Run{ciRun()}, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), ledger.ID, releaseBranch.Name, mergeCommit, nil, nil))
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			keepBranches(t, opened, payments.ID, releaseBranch)
			require.Empty(t, branchCommitsIn(t, opened, payments.ID, releaseBranch.Name))
			require.False(t, holdsCommit(t, opened, payments.ID, retryCommit.SHA))
			require.Equal(t, []pipeline.Commit{mergeCommit}, branchCommitsIn(t, opened, ledger.ID, releaseBranch.Name))
		})

		t.Run("a time of a commit that does not parse in the store gives an error that names the branch and the repository, and no commits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, retryCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`UPDATE commits SET committed_at = 'yesterday'`)
			require.NoError(t, err)

			commits, err := opened.BranchCommits(context.Background(), payments.ID, releaseBranch.Name, math.MaxInt)

			require.Nil(t, commits)
			require.ErrorContains(t, err, "the server cannot read the commits of the branch release/1.2 of the repository 718302541")
		})

		t.Run("a store that cannot read its commits gives an error that names the branch and the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.BranchCommits(context.Background(), payments.ID, releaseBranch.Name, math.MaxInt)

			require.ErrorContains(t, err, "the server cannot read the commits of the branch release/1.2 of the repository 718302541")
		})
	})

	t.Run("mark branch to backfill", func(t *testing.T) {
		t.Run("a marked branch waits for its backfill and is not backfilled, and the other branches do not wait", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch, hotfixBranch)

			err := opened.MarkBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

			require.NoError(t, err)
			require.Equal(t, []store.HeldBranch{
				{ToBackfill: true},
				{},
			}, []store.HeldBranch{branchIn(t, opened, payments.ID, releaseBranch.Name), branchIn(t, opened, payments.ID, hotfixBranch.Name)})
		})

		t.Run("the default branch is never marked", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))

			err := opened.MarkBranchToBackfill(context.Background(), payments.ID, "main")

			require.NoError(t, err)
			require.Equal(t, store.HeldBranch{}, branchIn(t, opened, payments.ID, "main"))
			require.Empty(t, branchesToBackfillIn(t, opened))
		})

		t.Run("a name that the store holds only for another repository marks nothing", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBranches(t, opened, ledger.ID, releaseBranch)

			err := opened.MarkBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

			require.NoError(t, err)
			require.Empty(t, branchesToBackfillIn(t, opened))
		})

		t.Run("a mark that the store refuses gives an error that names the branch and the repository, and the branch does not wait", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`)
			require.NoError(t, err)

			err = opened.MarkBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

			require.ErrorContains(t, err, "the server cannot mark the branch release/1.2 of the repository 718302541 to backfill")
			require.Equal(t, store.HeldBranch{}, branchIn(t, opened, payments.ID, releaseBranch.Name))
		})
	})

	t.Run("mark waiting branch to backfill", func(t *testing.T) {
		t.Run("a branch that waits for its backfill gets a later mark and is marked, so a backfill that started before the mark leaves the branch waiting", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
				time.Sleep(time.Second)
				startedAt := time.Now()
				time.Sleep(time.Second)

				marked, err := opened.MarkWaitingBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

				require.NoError(t, err)
				require.True(t, marked)
				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, nil))
				require.Equal(t, store.HeldBranch{ToBackfill: true, Backfilled: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
			})
		})

		for _, notMarked := range []struct {
			name  string
			setup func(t *testing.T, opened *store.Store)
			held  store.HeldBranch
		}{
			{name: "a backfilled branch that does not wait for a backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
			}, held: store.HeldBranch{Backfilled: true}},
			{name: "a branch that the store did not backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
			}, held: store.HeldBranch{}},
			{name: "a branch that waits and became the default branch", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, releaseBranch.Name))
			}, held: store.HeldBranch{ToBackfill: true}},
		} {
			t.Run(notMarked.name+" is not marked", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
					installRepositories(t, opened, payments)
					notMarked.setup(t, opened)
					time.Sleep(time.Second)
					startedAt := time.Now()
					time.Sleep(time.Second)

					marked, err := opened.MarkWaitingBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

					require.NoError(t, err)
					require.False(t, marked)
					require.Equal(t, notMarked.held, branchIn(t, opened, payments.ID, releaseBranch.Name))
					if notMarked.held.ToBackfill {
						require.NoError(t, opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, nil))
						require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
					}
				})
			})
		}

		t.Run("a branch that waits only in another repository is not marked, and the mark of the other repository keeps its time", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				keepBranches(t, opened, payments.ID, releaseBranch)
				keepBranches(t, opened, ledger.ID, releaseBranch)
				markBranchToBackfill(t, opened, ledger.ID, releaseBranch.Name)
				time.Sleep(time.Second)
				startedAt := time.Now()
				time.Sleep(time.Second)

				marked, err := opened.MarkWaitingBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

				require.NoError(t, err)
				require.False(t, marked)
				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), ledger.ID, releaseBranch.Name, startedAt, nil))
				require.Equal(t, []store.HeldBranch{{}, {Backfilled: true}}, []store.HeldBranch{branchIn(t, opened, payments.ID, releaseBranch.Name), branchIn(t, opened, ledger.ID, releaseBranch.Name)})
			})
		})

		t.Run("a mark that the store refuses gives an error that names the branch and the repository", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`)
			require.NoError(t, err)

			marked, err := opened.MarkWaitingBranchToBackfill(context.Background(), payments.ID, releaseBranch.Name)

			require.False(t, marked)
			require.ErrorContains(t, err, "the server cannot mark the waiting branch release/1.2 of the repository 718302541 to backfill")
		})
	})

	t.Run("branches to backfill", func(t *testing.T) {
		t.Run("gives each branch that waits for its backfill with its repository, the oldest mark first, and leaves out a branch that is not marked and a branch that is backfilled", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				backfilled := pipeline.Branch{Name: "release/1.1", NewestRunAt: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)}
				keepBranches(t, opened, payments.ID, releaseBranch, hotfixBranch, backfilled)
				keepBranches(t, opened, ledger.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, hotfixBranch.Name)
				time.Sleep(time.Second)
				markBranchToBackfill(t, opened, ledger.ID, releaseBranch.Name)
				time.Sleep(time.Second)
				markBranchToBackfill(t, opened, payments.ID, backfilled.Name)
				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), payments.ID, backfilled.Name, time.Now(), nil))

				branches, err := opened.BranchesToBackfill(context.Background())

				require.NoError(t, err)
				require.Equal(t, []store.BranchToBackfill{
					{Repository: payments, Branch: hotfixBranch.Name},
					{Repository: ledger, Branch: releaseBranch.Name},
				}, branches)
			})
		})

		t.Run("a store that cannot read the branches gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			branches, err := closed.BranchesToBackfill(context.Background())

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches to backfill")
		})

		t.Run("a name of a branch that the store cannot read gives an error, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branches RENAME TO branches_aside;
				CREATE VIEW branches AS SELECT repository_id, NULL AS name, default_branch, newest_run_at, backfill_asked_at, backfill_finished_at FROM branches_aside`)
			require.NoError(t, err)

			branches, err := opened.BranchesToBackfill(context.Background())

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches to backfill")
		})
	})

	t.Run("keeps pushes of", func(t *testing.T) {
		t.Run("a backfilled branch that does not wait for a backfill keeps its pushes", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)

			keeps, err := opened.KeepsPushesOf(context.Background(), payments.ID, releaseBranch.Name)

			require.NoError(t, err)
			require.True(t, keeps)
		})

		for _, notKept := range []struct {
			name  string
			setup func(t *testing.T, opened *store.Store)
		}{
			{name: "a branch that the store holds and did not backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
			}},
			{name: "a branch that waits for its first backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			}},
			{name: "a backfilled branch that waits for its backfill again", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			}},
			{name: "a backfilled branch that became the default branch", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, releaseBranch.Name))
			}},
			{name: "a branch that the store does not hold", setup: func(t *testing.T, opened *store.Store) {}},
			{name: "a branch that the store backfilled only for another repository", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, ledger.ID, releaseBranch, releaseCommit, nil)
			}},
		} {
			t.Run(notKept.name+" keeps no push", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				notKept.setup(t, opened)

				keeps, err := opened.KeepsPushesOf(context.Background(), payments.ID, releaseBranch.Name)

				require.NoError(t, err)
				require.False(t, keeps)
			})
		}

		t.Run("a store that cannot read the branches gives an error that names the branch and the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			keeps, err := closed.KeepsPushesOf(context.Background(), payments.ID, releaseBranch.Name)

			require.False(t, keeps)
			require.ErrorContains(t, err, "the server cannot read whether it keeps the pushes of the branch release/1.2 of the repository 718302541")
		})
	})

	t.Run("branches to keep pushes of", func(t *testing.T) {
		t.Run("gives the branches of the repository whose pushes the store keeps, the newest run first and two of the same time in the order of their names, whatever the order of their backfills", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			olderRelease := pipeline.Branch{Name: "release/1.1", NewestRunAt: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)}
			audit := pipeline.Branch{Name: "audit", NewestRunAt: hotfixBranch.NewestRunAt}
			for _, branch := range []pipeline.Branch{olderRelease, hotfixBranch, releaseBranch, audit} {
				keepBackfilledBranch(t, opened, payments.ID, branch, releaseCommit, nil)
			}

			branches, err := opened.BranchesToKeepPushesOf(context.Background(), payments.ID)

			require.NoError(t, err)
			require.Equal(t, []string{releaseBranch.Name, audit.Name, hotfixBranch.Name, olderRelease.Name}, branches)
		})

		for _, left := range []struct {
			name  string
			setup func(t *testing.T, opened *store.Store)
		}{
			{name: "a branch that the store holds and did not backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, hotfixBranch)
			}},
			{name: "a branch that waits for its first backfill", setup: func(t *testing.T, opened *store.Store) {
				keepBranches(t, opened, payments.ID, hotfixBranch)
				markBranchToBackfill(t, opened, payments.ID, hotfixBranch.Name)
			}},
			{name: "a backfilled branch that waits for its backfill again", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, hotfixBranch, releaseCommit, nil)
				markBranchToBackfill(t, opened, payments.ID, hotfixBranch.Name)
			}},
			{name: "a backfilled branch that became the default branch", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, hotfixBranch, releaseCommit, nil)
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, hotfixBranch.Name))
			}},
			{name: "a backfilled branch of another repository", setup: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, ledger.ID, hotfixBranch, releaseCommit, nil)
			}},
		} {
			t.Run("leaves out "+left.name, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
				left.setup(t, opened)

				branches, err := opened.BranchesToKeepPushesOf(context.Background(), payments.ID)

				require.NoError(t, err)
				require.Equal(t, []string{releaseBranch.Name}, branches)
			})
		}

		t.Run("a store that cannot read the branches gives an error that names the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			branches, err := closed.BranchesToKeepPushesOf(context.Background(), payments.ID)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541 whose pushes it keeps")
		})

		t.Run("a name of a branch that the store cannot read gives an error that names the repository, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBackfilledBranch(t, opened, payments.ID, releaseBranch, releaseCommit, nil)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branch_commits RENAME TO branch_commits_aside; ALTER TABLE branches RENAME TO branches_aside;
				CREATE VIEW branches AS SELECT repository_id, NULL AS name, default_branch, newest_run_at, backfill_asked_at, backfill_finished_at FROM branches_aside`)
			require.NoError(t, err)

			branches, err := opened.BranchesToKeepPushesOf(context.Background(), payments.ID)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541 whose pushes it keeps")
		})

		t.Run("a branch that the store cannot read after a branch that it read gives an error that names the repository, and no branches", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			for _, branch := range []pipeline.Branch{releaseBranch, {Name: "release/1.1", NewestRunAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)}, hotfixBranch} {
				keepBackfilledBranch(t, opened, payments.ID, branch, releaseCommit, nil)
			}
			_, err := asOperator(t, path).Exec(`ALTER TABLE branch_commits RENAME TO branch_commits_aside; ALTER TABLE branches RENAME TO branches_aside;
				CREATE VIEW branches AS SELECT repository_id, CASE WHEN name = 'hotfix' THEN json('not json') ELSE name END AS name, default_branch, newest_run_at, backfill_asked_at, backfill_finished_at FROM branches_aside`)
			require.NoError(t, err)

			branches, err := opened.BranchesToKeepPushesOf(context.Background(), payments.ID)

			require.Nil(t, branches)
			require.ErrorContains(t, err, "the server cannot read the branches of the repository 718302541 whose pushes it keeps")
		})
	})

	t.Run("branch", func(t *testing.T) {
		t.Run("gives a branch of the repository that neither waits for its backfill nor is backfilled", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch, hotfixBranch)

			held, found, err := opened.Branch(context.Background(), payments.ID, releaseBranch.Name)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, store.HeldBranch{}, held)
		})

		t.Run("a name that the store holds only for another repository gives no branch", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments, ledger)
			keepBranches(t, opened, ledger.ID, releaseBranch)

			_, found, err := opened.Branch(context.Background(), payments.ID, releaseBranch.Name)

			require.NoError(t, err)
			require.False(t, found)
		})

		t.Run("a store that cannot read the branches gives an error that names the branch and the repository", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, found, err := closed.Branch(context.Background(), payments.ID, releaseBranch.Name)

			require.False(t, found)
			require.ErrorContains(t, err, "the server cannot read the branch release/1.2 of the repository 718302541")
		})
	})

	t.Run("mark branch backfilled", func(t *testing.T) {
		t.Run("a branch whose kept commits are all commits of the branch is backfilled, and waits no more", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
				time.Sleep(time.Second)
				startedAt := time.Now()
				require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, mergeCommit, nil, nil))
				require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, retryCommit, nil, nil))

				err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, []string{mergeCommit.SHA, retryCommit.SHA})

				require.NoError(t, err)
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
				require.Empty(t, branchesToBackfillIn(t, opened))
			})
		})

		t.Run("a mark at the time that the backfill started came before the start, and the branch waits no more", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)

				err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, time.Now(), nil)

				require.NoError(t, err)
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
			})
		})

		t.Run("a mark to backfill that came after the backfill started stays, so the backfilled branch waits for its backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				keepBranches(t, opened, payments.ID, releaseBranch)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
				startedAt := time.Now()
				time.Sleep(time.Second)
				markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)

				err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, nil)

				require.NoError(t, err)
				require.Equal(t, store.HeldBranch{ToBackfill: true, Backfilled: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
				require.Equal(t, []store.BranchToBackfill{{Repository: payments, Branch: releaseBranch.Name}}, branchesToBackfillIn(t, opened))
			})
		})

		t.Run("a branch that lost a kept commit, because its repository left the store and joined it again during the backfill, is not backfilled, and gives an error that says so", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			startedAt := time.Now()
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, mergeCommit, nil, nil))
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))
			keepBranches(t, opened, payments.ID, releaseBranch)
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, releaseBranch.Name, retryCommit, nil, nil))

			err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, []string{mergeCommit.SHA, retryCommit.SHA})

			require.EqualError(t, err, "the store holds 1 of the 2 commits that the backfill of the branch release/1.2 of the repository 718302541 kept, because the repository left the store during the backfill")
			require.ErrorIs(t, err, store.ErrLeftTheStore)
			require.Equal(t, store.HeldBranch{}, branchIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a kept commit that the store holds only as a commit of another branch or of the default branch does not count, and the branch still waits", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch, hotfixBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			startedAt := time.Now()
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), payments.ID, hotfixBranch.Name, mergeCommit, nil, nil))

			err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, startedAt, []string{retryCommit.SHA, mergeCommit.SHA})

			require.EqualError(t, err, "the store holds 0 of the 2 commits that the backfill of the branch release/1.2 of the repository 718302541 kept, because the repository left the store during the backfill")
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a branch that the store does not hold gives an error that says that the repository left the store during the backfill", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			err := opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, time.Now(), nil)

			require.EqualError(t, err, "the store holds no branch release/1.2 of the repository 718302541, because the repository left the store during the backfill")
			require.ErrorIs(t, err, store.ErrLeftTheStore)
		})

		t.Run("a mark that the store refuses gives an error that names the branch and the repository, and the branch still waits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON branches BEGIN SELECT RAISE(ABORT, 'the store refuses the mark'); END`)
			require.NoError(t, err)

			err = opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, time.Now(), nil)

			require.ErrorContains(t, err, "the server cannot mark the branch release/1.2 of the repository 718302541 backfilled")
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
		})

		t.Run("a store that cannot count the kept commits gives an error that names the branch and the repository, and the branch still waits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepBranches(t, opened, payments.ID, releaseBranch)
			markBranchToBackfill(t, opened, payments.ID, releaseBranch.Name)
			_, err := asOperator(t, path).Exec(`ALTER TABLE branch_commits RENAME TO branch_commits_aside`)
			require.NoError(t, err)

			err = opened.MarkBranchBackfilled(context.Background(), payments.ID, releaseBranch.Name, time.Now(), nil)

			require.ErrorContains(t, err, "the server cannot mark the branch release/1.2 of the repository 718302541 backfilled")
			require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, payments.ID, releaseBranch.Name))
		})
	})

	t.Run("keep opened commit", func(t *testing.T) {
		t.Run("keeps a commit that the store does not hold off the default branch, with its subject, author, time and parents, as an opened commit that waits for its backfill", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, oldCommit)

			require.NoError(t, err)
			require.True(t, kept)
			require.Equal(t, store.HeldCommit{Commit: oldCommit, ToBackfill: true}, heldCommitIn(t, opened, payments.ID, oldCommit.SHA))
			require.Empty(t, commitsIn(t, opened, payments.ID))
		})

		heldCommits := []struct {
			name string
			keep func(t *testing.T, opened *store.Store)
			held store.HeldCommit
		}{
			{
				name: "a commit of the default branch",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
				},
				held: store.HeldCommit{Commit: retryCommit, OnDefaultBranch: true},
			},
			{
				name: "the head commit of an open pull request",
				keep: func(t *testing.T, opened *store.Store) {
					require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, refundRetryAtRetryCommit(), retryCommit, []pipeline.Run{ciRun()}, nil))
				},
				held: store.HeldCommit{Commit: retryCommit},
			},
			{
				name: "a commit of a backfilled branch",
				keep: func(t *testing.T, opened *store.Store) {
					keepBackfilledBranch(t, opened, payments.ID, releaseBranch, retryCommit, []pipeline.Run{ciRun()})
				},
				held: store.HeldCommit{Commit: retryCommit, OnBackfilledBranch: true},
			},
		}
		for _, held := range heldCommits {
			t.Run(held.name+" keeps its flags, its runs and its jobs, and does not become an opened commit", func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				held.keep(t, opened)

				kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, retryCommit)

				require.NoError(t, err)
				require.False(t, kept)
				require.Equal(t, held.held, heldCommitIn(t, opened, payments.ID, retryCommit.SHA))
				require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
				require.Empty(t, openedCommitsToBackfillIn(t, opened))
			})
		}

		t.Run("a keep of an opened commit that waits for its backfill keeps its time of open, so it stays before an opened commit that a viewer opened after it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments)
				keepOpenedCommit(t, opened, payments.ID, oldCommit)
				time.Sleep(time.Second)
				keepOpenedCommit(t, opened, payments.ID, releaseCommit)
				time.Sleep(time.Second)

				kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, oldCommit)

				require.NoError(t, err)
				require.False(t, kept)
				require.Equal(t, []store.OpenedCommitToBackfill{
					{Repository: payments, SHA: oldCommit.SHA},
					{Repository: payments, SHA: releaseCommit.SHA},
				}, openedCommitsToBackfillIn(t, opened))
			})
		})

		t.Run("a keep of an opened commit whose backfill ended changes nothing, so it waits for no backfill again and keeps its runs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)
			require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{ciRun()}, nil))

			kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, oldCommit)

			require.NoError(t, err)
			require.False(t, kept)
			require.Equal(t, store.HeldCommit{Commit: oldCommit}, heldCommitIn(t, opened, payments.ID, oldCommit.SHA))
			require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, oldCommit.SHA))
		})

		t.Run("a keep for a repository that the store does not hold keeps nothing and gives no error", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)

			kept, err := opened.KeepOpenedCommit(context.Background(), ledger.ID, oldCommit)

			require.NoError(t, err)
			require.False(t, kept)
			require.False(t, holdsCommit(t, opened, ledger.ID, oldCommit.SHA))
			require.Empty(t, openedCommitsToBackfillIn(t, opened))
		})

		t.Run("the 100th opened commit of a repository removes none, so the opened commit that a viewer opened first stays", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				keepOpenedCommit(t, opened, payments.ID, oldCommit)
				keepNewerOpenedCommits(t, opened, payments.ID, 98)
				time.Sleep(time.Second)

				kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, mergeCommit)

				require.NoError(t, err)
				require.True(t, kept)
				require.True(t, holdsCommit(t, opened, payments.ID, oldCommit.SHA))
				require.Equal(t, 100, rowsIn(t, path, "opened_commits"))
			})
		})

		t.Run("the 101st opened commit of a repository removes the opened commit that a viewer opened first, with its commit, runs and jobs, and the opened commits of another repository stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments, ledger)
				keepOpenedCommit(t, opened, ledger.ID, releaseCommit)
				require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), ledger.ID, releaseCommit.SHA, []pipeline.Run{releaseRun()}, nil))
				time.Sleep(time.Second)
				keepOpenedCommit(t, opened, payments.ID, oldCommit)
				require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{ciRun()}, nil))
				keepNewerOpenedCommits(t, opened, payments.ID, 99)
				time.Sleep(time.Second)

				kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, mergeCommit)

				require.NoError(t, err)
				require.True(t, kept)
				require.False(t, holdsCommit(t, opened, payments.ID, oldCommit.SHA))
				require.True(t, holdsCommit(t, opened, payments.ID, mergeCommit.SHA))
				require.Equal(t, map[string]int{"commits": 101, "runs": 1, "jobs": 1}, rowsOfCommits(t, path))
				require.Equal(t, 101, rowsIn(t, path, "opened_commits"))
				require.Equal(t, []pipeline.Run{releaseRun()}, runsIn(t, opened, ledger.ID, releaseCommit.SHA))
			})
		})

		for _, need := range otherNeedsOfRetryCommit() {
			t.Run("an opened commit that the 101st opened commit removes and that is also "+need.name+" stays with its runs, and waits for no backfill", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "board.db")
					opened := openStore(t, path)
					installRepositories(t, opened, payments)
					keepOpenedCommit(t, opened, payments.ID, retryCommit)
					need.keep(t, opened)
					keepNewerOpenedCommits(t, opened, payments.ID, 99)
					time.Sleep(time.Second)

					kept, err := opened.KeepOpenedCommit(context.Background(), payments.ID, mergeCommit)

					require.NoError(t, err)
					require.True(t, kept)
					require.False(t, heldCommitIn(t, opened, payments.ID, retryCommit.SHA).ToBackfill)
					require.Equal(t, []pipeline.Run{ciRun()}, runsIn(t, opened, payments.ID, retryCommit.SHA))
					require.Equal(t, 100, rowsIn(t, path, "opened_commits"))
				})
			})
		}

		t.Run("a removal of the opened commit that a viewer opened first that the store refuses gives an error that names the commit and the repository, and the store keeps neither the new opened commit nor a change to the others", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				keepOpenedCommit(t, opened, payments.ID, oldCommit)
				keepNewerOpenedCommits(t, opened, payments.ID, 99)
				_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE DELETE ON opened_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the removal'); END`)
				require.NoError(t, err)
				time.Sleep(time.Second)

				_, err = opened.KeepOpenedCommit(context.Background(), payments.ID, mergeCommit)

				require.ErrorContains(t, err, "the server cannot keep the opened commit 7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b of the repository 718302541")
				require.False(t, holdsCommit(t, opened, payments.ID, mergeCommit.SHA))
				require.Equal(t, store.HeldCommit{Commit: oldCommit, ToBackfill: true}, heldCommitIn(t, opened, payments.ID, oldCommit.SHA))
				require.Equal(t, 100, rowsIn(t, path, "opened_commits"))
			})
		})

		t.Run("a keep that the store refuses gives an error that names the commit and the repository, and the store holds no commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON opened_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			_, err = opened.KeepOpenedCommit(context.Background(), payments.ID, oldCommit)

			require.ErrorContains(t, err, "the server cannot keep the opened commit b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7 of the repository 718302541")
			require.False(t, holdsCommit(t, opened, payments.ID, oldCommit.SHA))
		})

		t.Run("a keep of a commit that the store refuses gives an error that names the commit and the repository, and the store holds no opened commit", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			_, err := asOperator(t, path).Exec(`CREATE TRIGGER refuse BEFORE INSERT ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)
			require.NoError(t, err)

			_, err = opened.KeepOpenedCommit(context.Background(), payments.ID, oldCommit)

			require.ErrorContains(t, err, "the server cannot keep the opened commit b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7 of the repository 718302541")
			require.Equal(t, 0, rowsIn(t, path, "opened_commits"))
		})

		t.Run("a repository that leaves the store takes its opened commits with it, and has none when it joins again, and the opened commits of another repository stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments, ledger)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)
			keepOpenedCommit(t, opened, ledger.ID, oldCommit)
			keepDeliveries(t, opened, "leave", "join")

			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			require.False(t, holdsCommit(t, opened, payments.ID, oldCommit.SHA))
			require.Equal(t, []store.OpenedCommitToBackfill{{Repository: ledger, SHA: oldCommit.SHA}}, openedCommitsToBackfillIn(t, opened))
			require.Equal(t, 1, rowsIn(t, path, "opened_commits"))
		})
	})

	t.Run("opened commits to backfill", func(t *testing.T) {
		t.Run("gives each opened commit that waits for its backfill with its repository, the commit opened first first, and leaves out an opened commit whose backfill ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
				installRepositories(t, opened, payments, ledger)
				keepOpenedCommit(t, opened, payments.ID, retryCommit)
				require.NoError(t, opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, retryCommit.SHA, nil, nil))
				time.Sleep(time.Second)
				keepOpenedCommit(t, opened, payments.ID, releaseCommit)
				time.Sleep(time.Second)
				keepOpenedCommit(t, opened, ledger.ID, refundRetryHead)
				time.Sleep(time.Second)
				keepOpenedCommit(t, opened, payments.ID, mergeCommit)

				commits, err := opened.OpenedCommitsToBackfill(context.Background())

				require.NoError(t, err)
				require.Equal(t, []store.OpenedCommitToBackfill{
					{Repository: payments, SHA: releaseCommit.SHA},
					{Repository: ledger, SHA: refundRetryHead.SHA},
					{Repository: payments, SHA: mergeCommit.SHA},
				}, commits)
			})
		})

		t.Run("a store that cannot read the opened commits gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			commits, err := closed.OpenedCommitsToBackfill(context.Background())

			require.Nil(t, commits)
			require.ErrorContains(t, err, "the server cannot read the opened commits to backfill")
		})

		t.Run("a SHA of an opened commit that the store cannot read gives an error, and no opened commits", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)
			_, err := asOperator(t, path).Exec(`ALTER TABLE opened_commits RENAME TO opened_commits_aside;
				CREATE VIEW opened_commits AS SELECT rowid AS rowid, repository_id, NULL AS sha, opened_at, backfill_finished_at FROM opened_commits_aside`)
			require.NoError(t, err)

			commits, err := opened.OpenedCommitsToBackfill(context.Background())

			require.Nil(t, commits)
			require.ErrorContains(t, err, "the server cannot read the opened commits to backfill")
		})
	})

	t.Run("keep opened commit backfill", func(t *testing.T) {
		t.Run("keeps the runs with their jobs and the workflow files of the opened commit, and ends its backfill, so it waits no more", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)

			err := opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{deployRun(), ciRun()}, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{deployRun(), ciRun()}, runsIn(t, opened, payments.ID, oldCommit.SHA))
			require.Equal(t, github.WorkflowFiles{deployWorkflowPath: deployWorkflowFile}, workflowFilesIn(t, opened, payments.ID, oldCommit.SHA))
			require.Equal(t, store.HeldCommit{Commit: oldCommit}, heldCommitIn(t, opened, payments.ID, oldCommit.SHA))
			require.Empty(t, openedCommitsToBackfillIn(t, opened))
		})

		t.Run("a run that the store holds at a newer state than the read keeps its newer state, with its jobs", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)
			completed := deployRun()
			completed.Status, completed.Conclusion, completed.EndedAt = "completed", "success", time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC)
			completed.Jobs[1].Status, completed.Jobs[1].Conclusion, completed.Jobs[1].EndedAt = "completed", "success", time.Date(2026, 11, 20, 9, 39, 58, 0, time.UTC)
			require.NoError(t, opened.KeepRun(context.Background(), payments.ID, oldCommit.SHA, completed, nil))

			err := opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{deployRun()}, nil)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{completed}, runsIn(t, opened, payments.ID, oldCommit.SHA))
		})

		t.Run("an opened commit whose repository left the store and joined it again during the backfill keeps no run, and gives an error that says so", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			keepOpenedCommit(t, opened, payments.ID, oldCommit)
			keepDeliveries(t, opened, "leave", "join")
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "leave", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Removed: []github.Repository{payments}}))
			require.NoError(t, opened.MarkWorkedWith(context.Background(), "join", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{payments}}))

			err := opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{ciRun()}, nil)

			require.EqualError(t, err, "the store holds no opened commit b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7 of the repository 718302541: the opened commit left the store during its backfill")
			require.ErrorIs(t, err, store.ErrOpenedCommitLeftTheStore)
			require.Equal(t, map[string]int{"commits": 0, "runs": 0, "jobs": 0}, rowsOfCommits(t, path))
		})

		t.Run("a commit that the store holds and that is not an opened commit keeps no run, and gives an error that says that the store holds no opened commit", func(t *testing.T) {
			opened := openStore(t, filepath.Join(t.TempDir(), "board.db"))
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, nil, nil))

			err := opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, retryCommit.SHA, []pipeline.Run{ciRun()}, nil)

			require.ErrorIs(t, err, store.ErrOpenedCommitLeftTheStore)
			require.Empty(t, runsIn(t, opened, payments.ID, retryCommit.SHA))
		})

		for _, refusal := range []struct {
			name    string
			trigger string
		}{
			{name: "a keep of a run", trigger: `CREATE TRIGGER refuse BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`},
			{name: "the end of the backfill", trigger: `CREATE TRIGGER refuse BEFORE UPDATE ON opened_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the end'); END`},
		} {
			t.Run(refusal.name+" that the store refuses gives an error that names the commit and the repository, keeps no run, and the commit still waits", func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				opened := openStore(t, path)
				installRepositories(t, opened, payments)
				keepOpenedCommit(t, opened, payments.ID, oldCommit)
				_, err := asOperator(t, path).Exec(refusal.trigger)
				require.NoError(t, err)

				err = opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{ciRun()}, nil)

				require.ErrorContains(t, err, "the server cannot keep the runs of the opened commit b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7 of the repository 718302541")
				require.Empty(t, runsIn(t, opened, payments.ID, oldCommit.SHA))
				require.Equal(t, store.HeldCommit{Commit: oldCommit, ToBackfill: true}, heldCommitIn(t, opened, payments.ID, oldCommit.SHA))
			})
		}

		t.Run("a store that cannot read whether it holds the opened commit gives an error that names the commit and the repository, and keeps no run", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			installRepositories(t, opened, payments)
			require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, oldCommit, nil, nil))
			_, err := asOperator(t, path).Exec(`ALTER TABLE opened_commits RENAME TO opened_commits_aside`)
			require.NoError(t, err)

			err = opened.KeepOpenedCommitBackfill(context.Background(), payments.ID, oldCommit.SHA, []pipeline.Run{ciRun()}, nil)

			require.ErrorContains(t, err, "the server cannot keep the runs of the opened commit b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7 of the repository 718302541")
			require.Empty(t, runsIn(t, opened, payments.ID, oldCommit.SHA))
		})
	})

	t.Run("delete deliveries received before", func(t *testing.T) {
		t.Run("deletes each delivery received before the time, worked or not, and the deliveries received at the time or after it stay", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened := openStore(t, path)
			limit := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
			for id, receivedAt := range map[string]time.Time{"worked-before": limit.Add(-time.Hour), "not-worked-before": limit.Add(-time.Nanosecond), "at-the-limit": limit, "after": limit.Add(time.Hour)} {
				require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "ping", Payload: []byte(`{}`)}, receivedAt))
			}
			require.NoError(t, opened.MarkWorked(context.Background(), "worked-before"))

			deleted, err := opened.DeleteDeliveriesReceivedBefore(context.Background(), limit.In(time.FixedZone("AEDT", 11*60*60)))

			require.NoError(t, err)
			require.Equal(t, int64(2), deleted)
			var ids []string
			for _, delivery := range keptDeliveries(t, path) {
				ids = append(ids, delivery.ID)
			}
			require.ElementsMatch(t, []string{"at-the-limit", "after"}, ids)
		})

		t.Run("a store that cannot delete the deliveries gives an error", func(t *testing.T) {
			closed, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "board.db"))
			require.NoError(t, err)
			require.NoError(t, closed.Close())

			_, err = closed.DeleteDeliveriesReceivedBefore(context.Background(), time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC))

			require.ErrorContains(t, err, "the server cannot delete the deliveries received before 2026-11-12T09:00:00.000000000Z")
		})
	})

	t.Run("close", func(t *testing.T) {
		t.Run("leaves the store with no file of SQLite beside it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened, err := store.Open(context.Background(), path)
			require.NoError(t, err)

			require.NoError(t, opened.Close())

			require.Equal(t, map[string]os.FileMode{"board.db": 0o600}, modesInFolderOf(t, path))
		})
	})
}

var (
	payments = github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
	ledger   = github.Repository{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"}
	invoices = github.Repository{ID: 718302612, InstallationID: 52817394, Owner: "octo-org", Name: "invoices"}
	dotfiles = github.Repository{ID: 402918377, InstallationID: 61029384, Owner: "octocat", Name: "dotfiles"}
)

var retryCommit = pipeline.Commit{
	SHA:         "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
	Subject:     "Add a retry to the payment client",
	Author:      "Ada Lovelace",
	CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC),
	Parents:     []string{"1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"},
}

var mergeCommit = pipeline.Commit{
	SHA:         "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
	Subject:     "Merge pull request #54 from octo-org/retry",
	Author:      "Grace Hopper",
	CommittedAt: time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC),
	Parents:     []string{"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"},
}

var refundRetryHead = pipeline.Commit{
	SHA:         "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
	Subject:     "Retry the refund client on a timeout",
	Author:      "Mona Lisa",
	CommittedAt: time.Date(2026, 11, 21, 4, 44, 0, 0, time.UTC),
	Parents:     []string{"7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"},
}

var refundRetryPushedHead = pipeline.Commit{
	SHA:         "6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e",
	Subject:     "Retry the refund client on a 503 too",
	Author:      "Mona Lisa",
	CommittedAt: time.Date(2026, 11, 21, 6, 2, 0, 0, time.UTC),
	Parents:     []string{"4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b"},
}

var refundRetry = pipeline.PullRequest{
	Number:  58,
	Title:   "Retry the refund client on a timeout",
	URL:     "https://github.com/octo-org/payments/pull/58",
	HeadSHA: refundRetryHead.SHA,
}

var paymentRetry = pipeline.PullRequest{
	Number:         54,
	Title:          "Add a retry to the payment client",
	URL:            "https://github.com/octo-org/payments/pull/54",
	MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
}

var paymentLog = pipeline.PullRequest{
	Number:         49,
	Title:          "Log the retry of the payment client",
	URL:            "https://github.com/octo-org/payments/pull/49",
	MergeCommitSHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d",
}

func deployRun() pipeline.Run {
	return pipeline.Run{
		ID:           30433650,
		RunName:      "Deploy after run 30433642",
		WorkflowName: "Deploy",
		WorkflowPath: ".github/workflows/deploy.yml",
		Event:        "workflow_run",
		HeadBranch:   "main",
		Actor:        "octocat",
		Status:       "in_progress",
		Attempt:      2,
		URL:          "https://github.com/octo-org/payments/actions/runs/30433650",
		CreatedAt:    time.Date(2026, 11, 20, 9, 20, 15, 0, time.UTC),
		StartedAt:    time.Date(2026, 11, 20, 9, 31, 2, 0, time.UTC),
		Jobs: []pipeline.Job{
			{ID: 86201101, Name: "gate", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 31, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 31, 10, 0, time.UTC)},
			{ID: 86201102, Name: "staging", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 14, 0, time.UTC)},
		},
	}
}

func ciRunWithFailedJobs() pipeline.Run {
	failed := ciRun()
	failed.Conclusion = "failure"
	failed.Jobs = []pipeline.Job{
		{ID: 86200950, Name: "build", Status: "completed", Conclusion: "failure", CreatedAt: time.Date(2026, 11, 20, 9, 14, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 15, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 17, 4, 0, time.UTC), FailedStep: pipeline.Step{Number: 6, Name: "Run go test ./..."}, StepCount: 7},
		{ID: 86200951, Name: "lint", Status: "completed", Conclusion: "failure", CreatedAt: time.Date(2026, 11, 20, 9, 14, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 16, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 15, 30, 0, time.UTC), FailedStep: pipeline.Step{Number: 3, Name: "Run golangci-lint"}, StepCount: 4},
		{ID: 86200952, Name: "vet", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 14, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 17, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 15, 2, 0, time.UTC), StepCount: 5},
	}
	return failed
}

func completedJob(id int64, name, conclusion string) pipeline.Job {
	return pipeline.Job{
		ID: id, Name: name, Status: "completed", Conclusion: conclusion,
		CreatedAt: time.Date(2026, 11, 20, 9, 14, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 15, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 17, 4, 0, time.UTC),
	}
}

func failedDeployJobs(firstID int64, count int) []pipeline.Job {
	var jobs []pipeline.Job
	for n := range count {
		jobs = append(jobs, pipeline.Job{
			ID: firstID + int64(n), Name: fmt.Sprintf("deploy to region %d", n+1), Status: "completed", Conclusion: "failure",
			CreatedAt: time.Date(2026, 11, 20, 9, 31, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 33, 0, 0, time.UTC),
			FailedStep: pipeline.Step{Number: 3, Name: "Run ./deploy"}, StepCount: 4,
		})
	}
	return jobs
}

func withMoreJobsOf(run pipeline.Run, jobs []pipeline.Job) pipeline.Run {
	run.Jobs = append(run.Jobs, jobs...)
	return run
}

func keepReadsOf(t *testing.T, opened *store.Store, jobs []pipeline.Job) {
	for _, job := range jobs {
		require.NoError(t, opened.KeepAnnotations(context.Background(), pipeline.JobAnnotations{JobID: job.ID}))
	}
}

func ciRun() pipeline.Run {
	return pipeline.Run{
		ID:           30433642,
		RunName:      "Add a retry to the payment client",
		WorkflowName: "CI",
		WorkflowPath: ".github/workflows/ci.yml",
		Event:        "push",
		HeadBranch:   "main",
		Actor:        "mona",
		Status:       "completed",
		Conclusion:   "success",
		Attempt:      1,
		URL:          "https://github.com/octo-org/payments/actions/runs/30433642",
		CreatedAt:    time.Date(2026, 11, 20, 9, 14, 10, 0, time.UTC),
		StartedAt:    time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC),
		EndedAt:      time.Date(2026, 11, 20, 9, 20, 12, 0, time.UTC),
		Jobs: []pipeline.Job{
			{ID: 86200950, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 14, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 15, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 17, 4, 0, time.UTC)},
		},
	}
}

const deployWorkflowPath = ".github/workflows/deploy.yml"

var deployWorkflowFile = github.WorkflowFile{
	BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b",
	Content: "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n",
}

const ciWorkflowPath = ".github/workflows/ci.yml"

var ciWorkflowFile = github.WorkflowFile{
	BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
	Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n",
}

var productionDeployment = pipeline.Deployment{
	ID:          1802,
	Environment: "production",
	SHA:         retryCommit.SHA,
	Ref:         "main",
	CreatedAt:   time.Date(2026, 11, 20, 9, 31, 0, 0, time.UTC),
	Status:      "success",
	StatusID:    52004417,
	StatusAt:    time.Date(2026, 11, 20, 9, 36, 12, 0, time.UTC),
}

var newestCommitsBehindProduction = []pipeline.Commit{
	{SHA: "5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f9a8b7c6d", Subject: "Log each declined card", Author: "Grace Hopper"},
	{SHA: "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", Subject: "Read the card scheme from the token", Author: "Mona Lisa"},
	{SHA: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b", Subject: "Add the card scheme to the log of declines", Author: "Ada Lovelace"},
}

var newestCommitsBehindStaging = []pipeline.Commit{
	{SHA: "d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4", Subject: "Refund a retried card", Author: "Margaret Hamilton"},
}

var stagingDeployment = pipeline.Deployment{
	ID:          1803,
	Environment: "staging",
	SHA:         refundRetryHead.SHA,
	Ref:         "refund-retry",
	CreatedAt:   time.Date(2026, 11, 21, 4, 50, 0, 0, time.UTC),
	Status:      "in_progress",
	StatusID:    52004420,
	StatusAt:    time.Date(2026, 11, 21, 4, 51, 3, 0, time.UTC),
}

var releaseCommit = pipeline.Commit{
	SHA:         "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d",
	Subject:     "Release 1.2 with the payment retry",
	Author:      "Grace Hopper",
	CommittedAt: time.Date(2026, 11, 19, 16, 20, 0, 0, time.UTC),
	Parents:     []string{"8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c"},
}

var releaseDeployment = pipeline.Deployment{
	ID:          1801,
	Environment: "production",
	SHA:         releaseCommit.SHA,
	Ref:         "release/1.2",
	CreatedAt:   time.Date(2026, 11, 19, 16, 45, 0, 0, time.UTC),
	Status:      "success",
	StatusID:    52004401,
	StatusAt:    time.Date(2026, 11, 19, 16, 49, 30, 0, time.UTC),
}

func releaseRun() pipeline.Run {
	return pipeline.Run{
		ID:           30433510,
		WorkflowName: "Release",
		WorkflowPath: ".github/workflows/release.yml",
		Event:        "push",
		HeadBranch:   "release/1.2",
		Actor:        "grace",
		Status:       "completed",
		Conclusion:   "success",
		Attempt:      1,
		URL:          "https://github.com/octo-org/payments/actions/runs/30433510",
		CreatedAt:    time.Date(2026, 11, 19, 16, 21, 0, 0, time.UTC),
		StartedAt:    time.Date(2026, 11, 19, 16, 21, 4, 0, time.UTC),
		EndedAt:      time.Date(2026, 11, 19, 16, 44, 51, 0, time.UTC),
		Jobs: []pipeline.Job{
			{ID: 86200801, Name: "deploy", Status: "completed", Conclusion: "success", StartedAt: time.Date(2026, 11, 19, 16, 21, 9, 0, time.UTC), EndedAt: time.Date(2026, 11, 19, 16, 44, 50, 0, time.UTC)},
		},
	}
}

const workersWorkflowPath = ".github/workflows/workers.yml"

var workersWorkflowFile = github.WorkflowFile{
	BlobSHA: "4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f",
	Content: "name: Workers\non: push\njobs:\n" +
		"  workers:\n    name: Deploy ${{ matrix.service }} to workers\n    strategy:\n      matrix:\n        service: [invoices, payouts]\n    runs-on: ubuntu-latest\n    environment: workers\n    steps:\n      - run: ./deploy\n" +
		"  release:\n    strategy:\n      matrix:\n        service: [invoices]\n        region: [eu]\n    runs-on: ubuntu-latest\n    environment: workers\n    steps:\n      - run: ./release\n" +
		"  smoke:\n    runs-on: ubuntu-latest\n    environment: workers\n    steps:\n      - run: ./smoke\n",
}

func workersRun() pipeline.Run {
	job := func(id int64, name string) pipeline.Job {
		return pipeline.Job{ID: id, Name: name, Status: "completed", Conclusion: "success", StartedAt: time.Date(2026, 11, 20, 9, 32, 0, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 35, 0, 0, time.UTC)}
	}
	return pipeline.Run{
		ID:           30435001,
		WorkflowName: "Workers",
		WorkflowPath: workersWorkflowPath,
		Event:        "push",
		Actor:        "mona",
		Status:       "completed",
		Conclusion:   "success",
		Attempt:      1,
		URL:          "https://github.com/octo-org/payments/actions/runs/30435001",
		CreatedAt:    time.Date(2026, 11, 20, 9, 31, 30, 0, time.UTC),
		StartedAt:    time.Date(2026, 11, 20, 9, 31, 40, 0, time.UTC),
		EndedAt:      time.Date(2026, 11, 20, 9, 35, 0, 0, time.UTC),
		Jobs: []pipeline.Job{
			job(86210001, "Deploy invoices to workers"),
			job(86210002, "Deploy payouts to workers"),
			job(86210003, "release (invoices, eu)"),
			job(86210004, "smoke"),
			job(86210005, "cleanup"),
		},
	}
}

func workersJob(jobID int64) github.JobChange {
	for _, job := range workersRun().Jobs {
		if job.ID == jobID {
			return github.JobChange{RunID: workersRun().ID, RunAttempt: 1, Job: job}
		}
	}
	panic(fmt.Sprintf("the run of the workers has no job %d", jobID))
}

func workersDeployment(id, jobID int64) pipeline.Deployment {
	createdAt := time.Date(2026, 11, 20, 9, 32, 0, 0, time.UTC)
	return pipeline.Deployment{
		ID:          id,
		Environment: "workers",
		SHA:         retryCommit.SHA,
		Ref:         "main",
		CreatedAt:   createdAt,
		Status:      "success",
		StatusID:    52004500 + id,
		StatusAt:    createdAt.Add(3 * time.Minute),
		JobID:       jobID,
	}
}

func withJobToRead(deployment pipeline.Deployment) pipeline.Deployment {
	deployment.JobToRead = true
	return deployment
}

func withMatrixValues(deployment pipeline.Deployment, matrixValues string) pipeline.Deployment {
	deployment.MatrixValues = matrixValues
	return deployment
}

func keepDeployedCommit(t *testing.T, opened *store.Store, repositoryID, deploymentID int64, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) {
	kept, err := opened.KeepDeployedCommit(context.Background(), repositoryID, deploymentID, commit, runs, files)
	require.NoError(t, err)
	require.True(t, kept)
}

func withBehind(deployment pipeline.Deployment, behind pipeline.CommitsBehind) pipeline.Deployment {
	deployment.Behind = &behind
	return deployment
}

func withSubject(deployment pipeline.Deployment, subject string) pipeline.Deployment {
	deployment.Subject = subject
	return deployment
}

func withStatus(deployment pipeline.Deployment, status string, statusID int64) pipeline.Deployment {
	deployment.Status = status
	deployment.StatusID = statusID
	deployment.StatusAt = deployment.CreatedAt.Add(time.Minute)
	return deployment
}

func withNoStatus(deployment pipeline.Deployment) pipeline.Deployment {
	deployment.Status = ""
	deployment.StatusID = 0
	deployment.StatusAt = time.Time{}
	return deployment
}

func deploymentsIn(t *testing.T, opened *store.Store, repositoryID int64) []pipeline.Deployment {
	deployments, err := opened.Deployments(context.Background(), repositoryID)
	require.NoError(t, err)
	return deployments
}

func newestCommitsBehindIn(t *testing.T, opened *store.Store, repositoryID, deploymentID int64) []pipeline.Commit {
	behind, err := opened.CommitsBehind(context.Background(), repositoryID, deploymentID)
	require.NoError(t, err)
	return behind.NewestCommits
}

func deploymentIDsOf(deployments []pipeline.Deployment) []int64 {
	var ids []int64
	for _, deployment := range deployments {
		ids = append(ids, deployment.ID)
	}
	return ids
}

func refundRetryAtRetryCommit() pipeline.PullRequest {
	atRetry := refundRetry
	atRetry.HeadSHA = retryCommit.SHA
	return atRetry
}

func otherNeedsOfRetryCommit() []struct {
	name string
	keep func(t *testing.T, opened *store.Store)
} {
	return []struct {
		name string
		keep func(t *testing.T, opened *store.Store)
	}{
		{
			name: "a commit of the default branch",
			keep: func(t *testing.T, opened *store.Store) {
				require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, retryCommit, []pipeline.Run{ciRun()}, nil))
			},
		},
		{
			name: "the head commit of another open pull request",
			keep: func(t *testing.T, opened *store.Store) {
				releaseRetry := pipeline.PullRequest{Number: 56, Title: "Release the retry", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: retryCommit.SHA}
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), payments.ID, releaseRetry, retryCommit, []pipeline.Run{ciRun()}, nil))
			},
		},
		{
			name: "the deployed commit of a deployment of the store",
			keep: func(t *testing.T, opened *store.Store) {
				require.NoError(t, opened.KeepDeployments(context.Background(), payments.ID, []pipeline.Deployment{productionDeployment}))
				keepDeployedCommit(t, opened, payments.ID, productionDeployment.ID, retryCommit, []pipeline.Run{ciRun()}, nil)
			},
		},
		{
			name: "a commit of a backfilled branch",
			keep: func(t *testing.T, opened *store.Store) {
				keepBackfilledBranch(t, opened, payments.ID, releaseBranch, retryCommit, []pipeline.Run{ciRun()})
			},
		},
	}
}

var oldCommit = pipeline.Commit{
	SHA:         "b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7",
	Subject:     "Round each refund to the cent",
	Author:      "Margaret Hamilton",
	CommittedAt: time.Date(2026, 8, 3, 14, 2, 0, 0, time.UTC),
	Parents:     []string{"a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6"},
}

func keepNewerOpenedCommits(t *testing.T, opened *store.Store, repositoryID int64, count int) {
	for n := 1; n <= count; n++ {
		time.Sleep(time.Second)
		commit := pipeline.Commit{
			SHA:         fmt.Sprintf("%040d", n),
			Subject:     fmt.Sprintf("Change %d of the refunds", n),
			Author:      "Mona Lisa",
			CommittedAt: time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute),
		}
		keepOpenedCommit(t, opened, repositoryID, commit)
	}
}

func keepOpenedCommit(t *testing.T, opened *store.Store, repositoryID int64, commit pipeline.Commit) {
	kept, err := opened.KeepOpenedCommit(context.Background(), repositoryID, commit)
	require.NoError(t, err)
	require.True(t, kept)
}

func heldCommitIn(t *testing.T, opened *store.Store, repositoryID int64, sha string) store.HeldCommit {
	held, found, err := opened.Commit(context.Background(), repositoryID, sha)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func openedCommitsToBackfillIn(t *testing.T, opened *store.Store) []store.OpenedCommitToBackfill {
	commits, err := opened.OpenedCommitsToBackfill(context.Background())
	require.NoError(t, err)
	return commits
}

func holdsCommit(t *testing.T, opened *store.Store, repositoryID int64, sha string) bool {
	_, held, err := opened.Commit(context.Background(), repositoryID, sha)
	require.NoError(t, err)
	return held
}

func installRepositories(t *testing.T, opened *store.Store, repositories ...github.Repository) {
	id := fmt.Sprintf("installed-%d", repositories[0].ID)
	keepDeliveries(t, opened, id)
	require.NoError(t, opened.MarkWorkedWith(context.Background(), id, github.InstallationChange{InstallationID: repositories[0].InstallationID, Account: repositories[0].Owner, Added: repositories}))
}

func defaultBranchIn(t *testing.T, opened *store.Store, repositoryID int64) string {
	name, found, err := opened.DefaultBranch(context.Background(), repositoryID)
	require.NoError(t, err)
	require.True(t, found)
	return name
}

func otherBranchesIn(t *testing.T, opened *store.Store, repositoryID int64) []pipeline.Branch {
	branches, err := opened.OtherBranchesWithRunsSince(context.Background(), repositoryID, time.Time{}, math.MaxInt)
	require.NoError(t, err)
	return branches
}

func namesOf(branches []pipeline.Branch) []string {
	var names []string
	for _, branch := range branches {
		names = append(names, branch.Name)
	}
	return names
}

var releaseBranch = pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)}

var hotfixBranch = pipeline.Branch{Name: "hotfix", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)}

func keepBranches(t *testing.T, opened *store.Store, repositoryID int64, branches ...pipeline.Branch) {
	require.NoError(t, opened.KeepBranches(context.Background(), repositoryID, branches))
}

func keepBackfilledBranch(t *testing.T, opened *store.Store, repositoryID int64, branch pipeline.Branch, commit pipeline.Commit, runs []pipeline.Run) {
	keepBranches(t, opened, repositoryID, branch)
	markBranchToBackfill(t, opened, repositoryID, branch.Name)
	startedAt := time.Now()
	require.NoError(t, opened.KeepBranchCommit(context.Background(), repositoryID, branch.Name, commit, runs, nil))
	require.NoError(t, opened.MarkBranchBackfilled(context.Background(), repositoryID, branch.Name, startedAt, []string{commit.SHA}))
}

func markBranchToBackfill(t *testing.T, opened *store.Store, repositoryID int64, name string) {
	require.NoError(t, opened.MarkBranchToBackfill(context.Background(), repositoryID, name))
}

func branchIn(t *testing.T, opened *store.Store, repositoryID int64, name string) store.HeldBranch {
	held, found, err := opened.Branch(context.Background(), repositoryID, name)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func branchesToBackfillIn(t *testing.T, opened *store.Store) []store.BranchToBackfill {
	branches, err := opened.BranchesToBackfill(context.Background())
	require.NoError(t, err)
	return branches
}

func branchCommitsIn(t *testing.T, opened *store.Store, repositoryID int64, branch string) []pipeline.Commit {
	commits, err := opened.BranchCommits(context.Background(), repositoryID, branch, math.MaxInt)
	require.NoError(t, err)
	return commits
}

func repositoriesToBackfillIn(t *testing.T, opened *store.Store) []github.Repository {
	repositories, err := opened.RepositoriesToBackfill(context.Background())
	require.NoError(t, err)
	return repositories
}

func commitsIn(t *testing.T, opened *store.Store, repositoryID int64) []pipeline.Commit {
	commits, err := opened.Commits(context.Background(), repositoryID, math.MaxInt)
	require.NoError(t, err)
	return commits
}

func runsIn(t *testing.T, opened *store.Store, repositoryID int64, sha string) []pipeline.Run {
	runs, err := opened.Runs(context.Background(), repositoryID, sha)
	require.NoError(t, err)
	return runs
}

func workflowFilesIn(t *testing.T, opened *store.Store, repositoryID int64, sha string) github.WorkflowFiles {
	files, err := opened.WorkflowFiles(context.Background(), repositoryID, sha)
	require.NoError(t, err)
	return files
}

func pullRequestsIn(t *testing.T, opened *store.Store, repositoryID int64) []pipeline.PullRequest {
	pullRequests, err := opened.PullRequests(context.Background(), repositoryID)
	require.NoError(t, err)
	return pullRequests
}

func holdWriteLock(t *testing.T, path string, hold time.Duration) {
	holdWriteLockWith(t, path, hold, `INSERT INTO installations (id, account) VALUES (61029384, 'octocat')`)
}

func holdWriteLockWith(t *testing.T, path string, hold time.Duration, write string) {
	writer, err := asOperator(t, path).Conn(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = writer.Close() })
	_, err = writer.ExecContext(context.Background(), `BEGIN IMMEDIATE`)
	require.NoError(t, err)
	_, err = writer.ExecContext(context.Background(), write)
	require.NoError(t, err)
	committed := make(chan error, 1)
	go func() {
		time.Sleep(hold)
		_, err := writer.ExecContext(context.Background(), `COMMIT`)
		committed <- err
	}()
	t.Cleanup(func() { require.NoError(t, <-committed) })
}

func rowsOfCommits(t *testing.T, path string) map[string]int {
	return map[string]int{"commits": rowsIn(t, path, "commits"), "runs": rowsIn(t, path, "runs"), "jobs": rowsIn(t, path, "jobs")}
}

func rowsIn(t *testing.T, path string, table string) int {
	var rows int
	require.NoError(t, asOperator(t, path).QueryRow(`SELECT count(*) FROM `+table).Scan(&rows))
	return rows
}

func makeStoreWithoutVersion(t *testing.T, path string) {
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	_, err := asOperator(t, path).Exec(`
		PRAGMA journal_mode = WAL;
		CREATE TABLE installations (
			id INTEGER PRIMARY KEY,
			account TEXT NOT NULL
		);
		CREATE TABLE repositories (
			id INTEGER PRIMARY KEY,
			installation_id INTEGER NOT NULL,
			owner TEXT NOT NULL,
			name TEXT NOT NULL
		);
		CREATE TABLE deliveries (
			sequence INTEGER PRIMARY KEY,
			id TEXT NOT NULL UNIQUE,
			event TEXT NOT NULL,
			payload BLOB NOT NULL,
			received_at TEXT NOT NULL,
			worked_at TEXT
		);
		CREATE INDEX deliveries_to_work ON deliveries (sequence) WHERE worked_at IS NULL;
		CREATE INDEX deliveries_by_receipt ON deliveries (received_at);
		CREATE TABLE commits (
			repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
			sha TEXT NOT NULL,
			subject TEXT NOT NULL,
			PRIMARY KEY (repository_id, sha)
		);
		CREATE TABLE runs (
			id INTEGER NOT NULL,
			attempt INTEGER NOT NULL,
			repository_id INTEGER NOT NULL,
			head_sha TEXT NOT NULL,
			workflow_name TEXT NOT NULL,
			event TEXT NOT NULL,
			actor TEXT NOT NULL,
			status TEXT NOT NULL,
			conclusion TEXT NOT NULL,
			url TEXT NOT NULL,
			created_at TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT NOT NULL,
			PRIMARY KEY (id, attempt),
			FOREIGN KEY (repository_id, head_sha) REFERENCES commits (repository_id, sha) ON DELETE CASCADE
		);
		CREATE INDEX runs_of_commit ON runs (repository_id, head_sha);
		CREATE TABLE jobs (
			id INTEGER PRIMARY KEY,
			run_id INTEGER NOT NULL,
			run_attempt INTEGER NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			status TEXT NOT NULL,
			conclusion TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT NOT NULL,
			FOREIGN KEY (run_id, run_attempt) REFERENCES runs (id, attempt) ON DELETE CASCADE
		);
		CREATE INDEX jobs_of_run ON jobs (run_id, run_attempt);
		CREATE TABLE backfills (
			repository_id INTEGER PRIMARY KEY REFERENCES repositories (id) ON DELETE CASCADE,
			finished_at TEXT NOT NULL
		);
		INSERT INTO installations (id, account) VALUES (52817394, 'octo-org');
		INSERT INTO repositories (id, installation_id, owner, name) VALUES (718302541, 52817394, 'octo-org', 'payments'), (718302588, 52817394, 'octo-org', 'ledger');
		INSERT INTO deliveries (id, event, payload, received_at, worked_at)
			VALUES ('72d3162e-cc78-11e3-81ab-4c9367dc0958', 'installation', '{"action":"created"}', '2026-11-25T09:41:07.000000000Z', '2026-11-25T09:41:08.000000000Z');
		INSERT INTO commits (repository_id, sha, subject) VALUES (718302541, '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b', 'Add a retry to the payment client');
		INSERT INTO runs (id, attempt, repository_id, head_sha, workflow_name, event, actor, status, conclusion, url, created_at, started_at, ended_at)
			VALUES (30433642, 1, 718302541, '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b', 'CI', 'push', 'mona', 'completed', 'success', 'https://github.com/octo-org/payments/actions/runs/30433642',
				'2026-11-20T09:14:10.000000000Z', '2026-11-20T09:14:12.000000000Z', '2026-11-20T09:20:12.000000000Z');
		INSERT INTO jobs (id, run_id, run_attempt, position, name, status, conclusion, started_at, ended_at)
			VALUES (86200950, 30433642, 1, 0, 'build', 'completed', 'success', '2026-11-20T09:14:15.000000000Z', '2026-11-20T09:17:04.000000000Z');
		INSERT INTO backfills (repository_id, finished_at) VALUES (718302541, '2026-11-25T10:00:00.000000000Z');
	`)
	require.NoError(t, err)
}

func makeStoreOfVersion1(t *testing.T, path string) {
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	_, err := asOperator(t, path).Exec(`
		PRAGMA journal_mode = WAL;
		CREATE TABLE installations (
			id INTEGER PRIMARY KEY,
			account TEXT NOT NULL
		);
		CREATE TABLE repositories (
			id INTEGER PRIMARY KEY,
			installation_id INTEGER NOT NULL,
			owner TEXT NOT NULL,
			name TEXT NOT NULL
		);
		CREATE TABLE deliveries (
			sequence INTEGER PRIMARY KEY,
			id TEXT NOT NULL UNIQUE,
			event TEXT NOT NULL,
			payload BLOB NOT NULL,
			received_at TEXT NOT NULL,
			worked_at TEXT
		);
		CREATE INDEX deliveries_to_work ON deliveries (sequence) WHERE worked_at IS NULL;
		CREATE INDEX deliveries_by_receipt ON deliveries (received_at);
		CREATE TABLE commits (
			repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
			sha TEXT NOT NULL,
			subject TEXT NOT NULL,
			author TEXT NOT NULL,
			committed_at TEXT NOT NULL,
			parents TEXT NOT NULL,
			PRIMARY KEY (repository_id, sha)
		);
		CREATE TABLE runs (
			id INTEGER NOT NULL,
			attempt INTEGER NOT NULL,
			repository_id INTEGER NOT NULL,
			head_sha TEXT NOT NULL,
			workflow_name TEXT NOT NULL,
			event TEXT NOT NULL,
			actor TEXT NOT NULL,
			status TEXT NOT NULL,
			conclusion TEXT NOT NULL,
			url TEXT NOT NULL,
			created_at TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT NOT NULL,
			PRIMARY KEY (id, attempt),
			FOREIGN KEY (repository_id, head_sha) REFERENCES commits (repository_id, sha) ON DELETE CASCADE
		);
		CREATE INDEX runs_of_commit ON runs (repository_id, head_sha);
		CREATE TABLE jobs (
			id INTEGER PRIMARY KEY,
			run_id INTEGER NOT NULL,
			run_attempt INTEGER NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			status TEXT NOT NULL,
			conclusion TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT NOT NULL,
			FOREIGN KEY (run_id, run_attempt) REFERENCES runs (id, attempt) ON DELETE CASCADE
		);
		CREATE INDEX jobs_of_run ON jobs (run_id, run_attempt);
		CREATE TABLE backfills (
			repository_id INTEGER PRIMARY KEY REFERENCES repositories (id) ON DELETE CASCADE,
			finished_at TEXT NOT NULL
		);
		INSERT INTO installations (id, account) VALUES (52817394, 'octo-org');
		INSERT INTO repositories (id, installation_id, owner, name) VALUES (718302541, 52817394, 'octo-org', 'payments'), (718302588, 52817394, 'octo-org', 'ledger');
		INSERT INTO deliveries (id, event, payload, received_at, worked_at)
			VALUES ('72d3162e-cc78-11e3-81ab-4c9367dc0958', 'installation', '{"action":"created"}', '2026-11-25T09:41:07.000000000Z', '2026-11-25T09:41:08.000000000Z');
		INSERT INTO commits (repository_id, sha, subject, author, committed_at, parents)
			VALUES (718302541, '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b', 'Add a retry to the payment client', 'Ada Lovelace', '2026-11-20T09:14:03.000000000Z', '["1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"]');
		INSERT INTO runs (id, attempt, repository_id, head_sha, workflow_name, event, actor, status, conclusion, url, created_at, started_at, ended_at)
			VALUES (30433642, 1, 718302541, '3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b', 'CI', 'push', 'mona', 'completed', 'success', 'https://github.com/octo-org/payments/actions/runs/30433642',
				'2026-11-20T09:14:10.000000000Z', '2026-11-20T09:14:12.000000000Z', '2026-11-20T09:20:12.000000000Z');
		INSERT INTO jobs (id, run_id, run_attempt, position, name, status, conclusion, started_at, ended_at)
			VALUES (86200950, 30433642, 1, 0, 'build', 'completed', 'success', '2026-11-20T09:14:15.000000000Z', '2026-11-20T09:17:04.000000000Z');
		INSERT INTO backfills (repository_id, finished_at) VALUES (718302541, '2026-11-25T10:00:00.000000000Z');
		PRAGMA user_version = 1;
	`)
	require.NoError(t, err)
}

func versionOf(t *testing.T, path string) int {
	var version int
	require.NoError(t, asOperator(t, path).QueryRow(`PRAGMA user_version`).Scan(&version))
	return version
}

func tablesOf(t *testing.T, path string) []string {
	rows, err := asOperator(t, path).Query(`SELECT type, name, sql FROM sqlite_master ORDER BY type, name`)
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var kind, name string
		var definition sql.NullString
		require.NoError(t, rows.Scan(&kind, &name, &definition))
		tables = append(tables, kind+" "+name+": "+definition.String)
	}
	require.NoError(t, rows.Err())
	return tables
}

func keepDeliveries(t *testing.T, opened *store.Store, ids ...string) {
	for _, id := range ids {
		require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "ping", Payload: []byte(`{"zen":"` + id + `"}`)}, time.Now()))
	}
}

func repositoriesIn(t *testing.T, opened *store.Store) []github.Repository {
	repositories, err := opened.Repositories(context.Background())
	require.NoError(t, err)
	return repositories
}

func installationsIn(t *testing.T, path string) map[int64]string {
	rows, err := asOperator(t, path).Query(`SELECT id, account FROM installations`)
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

type keptDelivery struct {
	ID         string
	Event      string
	Payload    string
	ReceivedAt string
}

func keptDeliveries(t *testing.T, path string) []keptDelivery {
	rows, err := asOperator(t, path).Query(`SELECT id, event, payload, received_at FROM deliveries ORDER BY sequence`)
	require.NoError(t, err)
	var kept []keptDelivery
	for rows.Next() {
		var delivery keptDelivery
		require.NoError(t, rows.Scan(&delivery.ID, &delivery.Event, &delivery.Payload, &delivery.ReceivedAt))
		kept = append(kept, delivery)
	}
	require.NoError(t, rows.Err())
	return kept
}

func openStore(t *testing.T, path string) *store.Store {
	opened, err := store.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}

func asOperator(t *testing.T, path string) *sql.DB {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func modesInFolderOf(t *testing.T, path string) map[string]os.FileMode {
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	modes := map[string]os.FileMode{}
	for _, entry := range entries {
		info, err := entry.Info()
		require.NoError(t, err)
		modes[entry.Name()] = info.Mode().Perm()
	}
	return modes
}
