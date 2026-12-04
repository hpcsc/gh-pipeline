package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	_ "modernc.org/sqlite"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const repositoriesByName = `SELECT id, installation_id, owner, name FROM repositories ORDER BY owner, name`

const version = 15

const maxJobsWithAnnotations = 20

const branchKeepsPushes = `default_branch = 0 AND backfill_finished_at IS NOT NULL AND backfill_asked_at IS NULL`

const maxRunsThatCanHoldConcurrencyGroups = 100

const maxRunsCreatedInSpan = 100

const maxOpenedCommits = 100

const trimmedOpenedCommits = `SELECT sha FROM opened_commits WHERE repository_id = ?1
	AND sha NOT IN (SELECT sha FROM opened_commits WHERE repository_id = ?1 ORDER BY opened_at DESC, rowid DESC LIMIT ?2)`

const runsByStatus = `CREATE INDEX IF NOT EXISTS runs_by_status ON runs (repository_id, status)`

const runsByCreation = `CREATE INDEX IF NOT EXISTS runs_by_creation ON runs (repository_id, created_at)`

var indexesOfThisVersion = []string{runsByStatus, runsByCreation}

const candidateRunColumns = `runs.head_sha, runs.id, runs.attempt, runs.run_name, runs.workflow_name, runs.workflow_path, runs.workflow_blob_sha, runs.event, runs.head_branch, runs.actor, runs.status, runs.conclusion, runs.url,
	runs.created_at, runs.started_at, runs.ended_at, repositories.owner, repositories.name AS repository_name`

const candidatesWithJobs = `SELECT candidates.head_sha, candidates.id, candidates.attempt, candidates.run_name, candidates.workflow_name, candidates.workflow_path, candidates.workflow_blob_sha, candidates.event, candidates.head_branch, candidates.actor, candidates.status, candidates.conclusion, candidates.url,
		candidates.created_at, candidates.started_at, candidates.ended_at, candidates.owner, candidates.repository_name,
		jobs.id, coalesce(jobs.name, ''), coalesce(jobs.status, ''), coalesce(jobs.conclusion, ''), coalesce(jobs.created_at, ''), coalesce(jobs.started_at, ''), coalesce(jobs.ended_at, ''),
		coalesce(jobs.failed_step_number, 0), coalesce(jobs.failed_step_name, ''), coalesce(jobs.step_count, 0)
	FROM candidates LEFT JOIN jobs ON jobs.run_id = candidates.id AND jobs.run_attempt = candidates.attempt`

const trimmedDeployments = `SELECT id FROM deployments WHERE repository_id = ?1 AND environment = ?2
	AND id NOT IN (SELECT id FROM deployments WHERE repository_id = ?1 AND environment = ?2 ORDER BY id DESC LIMIT 100)
	AND id NOT IN (SELECT max(id) FROM deployments WHERE repository_id = ?1 AND environment = ?2 AND job_name != '' AND status IN ('success', 'inactive') GROUP BY job_name ORDER BY max(id) DESC LIMIT 100)`

var ErrHoldsInstallation = errors.New("the store holds an installation of a GitHub App")

var ErrLeftTheStore = errors.New("the repository left the store during the backfill")

var ErrOpenedCommitLeftTheStore = errors.New("the opened commit left the store during its backfill")

const waitingJob = `EXISTS (SELECT 1 FROM jobs WHERE run_id = runs.id AND run_attempt = runs.attempt AND status = 'waiting')`

const pendingApproval = `EXISTS (SELECT 1 FROM approvals WHERE run_id = runs.id AND run_attempt = runs.attempt AND pending = 1)`

const reviewSinceJobCreated = `EXISTS (SELECT 1 FROM approvals WHERE run_id = runs.id AND run_attempt = runs.attempt AND approved IS NOT NULL AND reviewed_at >= jobs.created_at)`

const approvalsToRead = `(` + waitingJob + `) != (` + pendingApproval + `)`

const annotationsOfJobHeld = `EXISTS (SELECT 1 FROM job_annotations WHERE job_id = jobs.id)`

const jobsWithAnnotationsOfAttempt = `(SELECT count(*) FROM job_annotations JOIN jobs AS annotated ON annotated.id = job_annotations.job_id
	WHERE annotated.run_id = jobs.run_id AND annotated.run_attempt = jobs.run_attempt)`

var backfillTables = []string{"opened_commits", "branch_commits", "branches", "newest_commits_behind", "deployments", "workflow_files", "pull_requests", "approvals", "job_annotations", "jobs", "runs", "commits", "backfills"}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS installations (
		id INTEGER PRIMARY KEY,
		account TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS repositories (
		id INTEGER PRIMARY KEY,
		installation_id INTEGER NOT NULL,
		owner TEXT NOT NULL,
		name TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS deliveries (
		sequence INTEGER PRIMARY KEY,
		id TEXT NOT NULL UNIQUE,
		event TEXT NOT NULL,
		payload BLOB NOT NULL,
		received_at TEXT NOT NULL,
		worked_at TEXT
	)`,
	`CREATE INDEX IF NOT EXISTS deliveries_to_work ON deliveries (sequence) WHERE worked_at IS NULL`,
	`CREATE INDEX IF NOT EXISTS deliveries_by_receipt ON deliveries (received_at)`,
	`CREATE TABLE IF NOT EXISTS commits (
		repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		subject TEXT NOT NULL,
		author TEXT NOT NULL,
		committed_at TEXT NOT NULL,
		parents TEXT NOT NULL,
		on_default_branch INTEGER NOT NULL,
		PRIMARY KEY (repository_id, sha)
	)`,
	`CREATE TABLE IF NOT EXISTS runs (
		id INTEGER NOT NULL,
		attempt INTEGER NOT NULL,
		repository_id INTEGER NOT NULL,
		head_sha TEXT NOT NULL,
		run_name TEXT NOT NULL,
		workflow_name TEXT NOT NULL,
		workflow_path TEXT NOT NULL,
		workflow_blob_sha TEXT NOT NULL,
		event TEXT NOT NULL,
		head_branch TEXT NOT NULL,
		actor TEXT NOT NULL,
		status TEXT NOT NULL,
		conclusion TEXT NOT NULL,
		url TEXT NOT NULL,
		created_at TEXT NOT NULL,
		started_at TEXT NOT NULL,
		ended_at TEXT NOT NULL,
		PRIMARY KEY (id, attempt),
		FOREIGN KEY (repository_id, head_sha) REFERENCES commits (repository_id, sha) ON DELETE CASCADE
	)`,
	`CREATE INDEX IF NOT EXISTS runs_of_commit ON runs (repository_id, head_sha)`,
	runsByStatus,
	runsByCreation,
	`CREATE TABLE IF NOT EXISTS jobs (
		id INTEGER PRIMARY KEY,
		run_id INTEGER NOT NULL,
		run_attempt INTEGER NOT NULL,
		position INTEGER NOT NULL,
		name TEXT NOT NULL,
		status TEXT NOT NULL,
		conclusion TEXT NOT NULL,
		created_at TEXT NOT NULL,
		started_at TEXT NOT NULL,
		ended_at TEXT NOT NULL,
		failed_step_number INTEGER NOT NULL,
		failed_step_name TEXT NOT NULL,
		step_count INTEGER NOT NULL,
		FOREIGN KEY (run_id, run_attempt) REFERENCES runs (id, attempt) ON DELETE CASCADE
	)`,
	`CREATE INDEX IF NOT EXISTS jobs_of_run ON jobs (run_id, run_attempt)`,
	`CREATE TABLE IF NOT EXISTS job_annotations (
		job_id INTEGER PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
		annotations TEXT NOT NULL,
		more INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS approvals (
		run_id INTEGER NOT NULL,
		run_attempt INTEGER NOT NULL,
		environment TEXT NOT NULL COLLATE NOCASE,
		reviewers TEXT NOT NULL,
		pending INTEGER NOT NULL,
		approved INTEGER,
		reviewed_by TEXT NOT NULL,
		comment TEXT NOT NULL,
		reviewed_at TEXT NOT NULL,
		PRIMARY KEY (run_id, run_attempt, environment),
		FOREIGN KEY (run_id, run_attempt) REFERENCES runs (id, attempt) ON DELETE CASCADE
	)`,
	`CREATE TABLE IF NOT EXISTS workflow_files (
		repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		blob_sha TEXT NOT NULL,
		content TEXT NOT NULL,
		PRIMARY KEY (repository_id, path, blob_sha)
	)`,
	`CREATE TABLE IF NOT EXISTS pull_requests (
		repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		title TEXT NOT NULL,
		url TEXT NOT NULL,
		head_sha TEXT NOT NULL,
		merge_commit_sha TEXT NOT NULL,
		PRIMARY KEY (repository_id, number)
	)`,
	`CREATE TABLE IF NOT EXISTS deployments (
		repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
		id INTEGER NOT NULL,
		environment TEXT NOT NULL,
		sha TEXT NOT NULL,
		ref TEXT NOT NULL,
		created_at TEXT NOT NULL,
		status TEXT NOT NULL,
		status_id INTEGER NOT NULL,
		status_at TEXT NOT NULL,
		commits_behind INTEGER,
		on_branch INTEGER,
		job_id INTEGER NOT NULL,
		job_name TEXT,
		run_id INTEGER NOT NULL DEFAULT 0,
		workflow_path TEXT NOT NULL DEFAULT '',
		workflow_blob_sha TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (repository_id, id)
	)`,
	`CREATE INDEX IF NOT EXISTS deployments_of_environment ON deployments (repository_id, environment, id)`,
	`CREATE INDEX IF NOT EXISTS deployments_of_commit ON deployments (repository_id, sha)`,
	`CREATE INDEX IF NOT EXISTS deployments_of_run ON deployments (repository_id, run_id)`,
	`CREATE TABLE IF NOT EXISTS newest_commits_behind (
		repository_id INTEGER NOT NULL,
		deployment_id INTEGER NOT NULL,
		position INTEGER NOT NULL,
		sha TEXT NOT NULL,
		subject TEXT NOT NULL,
		author TEXT NOT NULL,
		PRIMARY KEY (repository_id, deployment_id, position),
		FOREIGN KEY (repository_id, deployment_id) REFERENCES deployments (repository_id, id) ON DELETE CASCADE
	)`,
	`CREATE TABLE IF NOT EXISTS backfills (
		repository_id INTEGER PRIMARY KEY REFERENCES repositories (id) ON DELETE CASCADE,
		finished_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS branches (
		repository_id INTEGER NOT NULL REFERENCES repositories (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		default_branch INTEGER NOT NULL,
		newest_run_at TEXT,
		backfill_asked_at TEXT,
		backfill_finished_at TEXT,
		PRIMARY KEY (repository_id, name)
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS default_branch_of_repository ON branches (repository_id) WHERE default_branch = 1`,
	`CREATE INDEX IF NOT EXISTS branches_by_newest_run ON branches (repository_id, newest_run_at DESC, name)`,
	`CREATE TABLE IF NOT EXISTS branch_commits (
		repository_id INTEGER NOT NULL,
		branch TEXT NOT NULL,
		sha TEXT NOT NULL,
		PRIMARY KEY (repository_id, branch, sha),
		FOREIGN KEY (repository_id, branch) REFERENCES branches (repository_id, name) ON DELETE CASCADE,
		FOREIGN KEY (repository_id, sha) REFERENCES commits (repository_id, sha) ON DELETE CASCADE
	)`,
	`CREATE INDEX IF NOT EXISTS branch_commits_of_commit ON branch_commits (repository_id, sha)`,
	`CREATE TABLE IF NOT EXISTS opened_commits (
		repository_id INTEGER NOT NULL,
		sha TEXT NOT NULL,
		opened_at TEXT NOT NULL,
		backfill_finished_at TEXT,
		PRIMARY KEY (repository_id, sha),
		FOREIGN KEY (repository_id, sha) REFERENCES commits (repository_id, sha) ON DELETE CASCADE
	)`,
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	info, err := file.Stat()
	_ = file.Close()
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("the group or other users can open the store %s: give it mode 0600, for example with chmod 600 %s", path, path)
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	address := url.URL{Scheme: "file", Path: absolute, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_journal_mode=WAL"}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}

	s := &Store{db: db}
	if err := s.rebuildOlderTables(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) KeepDelivery(ctx context.Context, delivery github.Delivery, receivedAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO deliveries (id, event, payload, received_at) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		delivery.ID, delivery.Event, delivery.Payload, s.timeText(receivedAt),
	)
	if err != nil {
		return fmt.Errorf("the server cannot keep the delivery %s: %w", delivery.ID, err)
	}
	return nil
}

func (s *Store) HoldsDelivery(ctx context.Context, deliveryID string) (bool, error) {
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE id = ?)`, deliveryID).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("the server cannot read whether the store holds the delivery %s: %w", deliveryID, err)
	}
	return held, nil
}

func (s *Store) DeliveryToWork(ctx context.Context) (github.Delivery, bool, error) {
	var delivery github.Delivery
	err := s.db.QueryRowContext(ctx, `SELECT id, event, payload FROM deliveries WHERE worked_at IS NULL ORDER BY sequence LIMIT 1`).
		Scan(&delivery.ID, &delivery.Event, &delivery.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return github.Delivery{}, false, nil
	}
	if err != nil {
		return github.Delivery{}, false, fmt.Errorf("the server cannot read the next delivery to work: %w", err)
	}
	return delivery, true, nil
}

func (s *Store) MarkWorked(ctx context.Context, deliveryID string) error {
	return s.markWorked(ctx, deliveryID, nil)
}

func (s *Store) MarkWorkedWith(ctx context.Context, deliveryID string, change github.InstallationChange) error {
	return s.markWorked(ctx, deliveryID, s.installationStatements(change))
}

func (s *Store) ReplaceInstallations(ctx context.Context, listed []github.Installation) ([]github.InstallationChange, error) {
	var changes []github.InstallationChange
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		heldAccounts, err := s.heldInstallations(ctx, conn)
		if err != nil {
			return err
		}
		held, err := s.repositories(ctx, conn, repositoriesByName)
		if err != nil {
			return err
		}

		var statements []statement
		statements, changes = s.listedInstallationsStatements(listed, heldAccounts, held)
		for _, statement := range statements {
			if _, err := conn.ExecContext(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the server cannot keep the installations of the App: %w", err)
	}
	return changes, nil
}

func (s *Store) ReplaceRepositories(ctx context.Context, listed []github.Repository) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var holdsInstallation bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM installations)`).Scan(&holdsInstallation); err != nil {
			return err
		}
		if holdsInstallation {
			return ErrHoldsInstallation
		}

		held, err := s.repositories(ctx, conn, repositoriesByName)
		if err != nil {
			return err
		}

		listedIDs := map[int64]bool{}
		var statements []statement
		for _, repository := range listed {
			listedIDs[repository.ID] = true
			statements = append(statements, s.repositoryStatement(0, repository))
		}
		for _, repository := range held {
			if !listedIDs[repository.ID] {
				statements = append(statements, s.deleteRepositoryStatement(repository.ID))
			}
		}
		for _, statement := range statements {
			if _, err := conn.ExecContext(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the repositories of the local mode: %w", err)
	}
	return nil
}

func (s *Store) Repositories(ctx context.Context) ([]github.Repository, error) {
	repositories, err := s.repositories(ctx, s.db, repositoriesByName)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the repositories of the store: %w", err)
	}
	return repositories, nil
}

func (s *Store) HoldsRepository(ctx context.Context, repositoryID int64) (bool, error) {
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM repositories WHERE id = ?)`, repositoryID).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("the server cannot read whether the store holds the repository %d: %w", repositoryID, err)
	}
	return held, nil
}

func (s *Store) RepositoriesToBackfill(ctx context.Context) ([]github.Repository, error) {
	repositories, err := s.repositories(ctx, s.db, `SELECT id, installation_id, owner, name FROM repositories
		WHERE id NOT IN (SELECT repository_id FROM backfills) ORDER BY owner, name`)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the repositories to backfill: %w", err)
	}
	return repositories, nil
}

func (s *Store) MarkToBackfill(ctx context.Context, repositoryID int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM backfills WHERE repository_id = ?`, repositoryID); err != nil {
		return fmt.Errorf("the server cannot mark the repository %d to backfill: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) MarkBackfilled(ctx context.Context, repositoryID int64, keptSHAs []string) error {
	shas, err := json.Marshal(append([]string{}, keptSHAs...))
	if err != nil {
		return fmt.Errorf("the server cannot mark the repository %d backfilled: %w", repositoryID, err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("the server cannot mark the repository %d backfilled: %w", repositoryID, err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx,
		`INSERT INTO backfills (repository_id, finished_at) VALUES (?, ?) ON CONFLICT (repository_id) DO NOTHING`,
		repositoryID, s.timeText(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("the server cannot mark the repository %d backfilled: %w", repositoryID, err)
	}
	var held int
	err = tx.QueryRowContext(ctx,
		`SELECT count(*) FROM commits WHERE repository_id = ? AND on_default_branch = 1 AND sha IN (SELECT value FROM json_each(?))`,
		repositoryID, string(shas),
	).Scan(&held)
	if err != nil {
		return fmt.Errorf("the server cannot mark the repository %d backfilled: %w", repositoryID, err)
	}
	if held != len(keptSHAs) {
		return fmt.Errorf("the store holds %d of the %d commits that the backfill of the repository %d kept, because the repository left the store during the backfill", held, len(keptSHAs), repositoryID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("the server cannot mark the repository %d backfilled: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) KeepCommit(ctx context.Context, repositoryID int64, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		return s.keepCommit(ctx, conn, repositoryID, commit, runs, files)
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the commit %s of the repository %d: %w", commit.SHA, repositoryID, err)
	}
	return nil
}

func (s *Store) KeepPush(ctx context.Context, repositoryID int64, newestFirst []pipeline.Commit, runsOfNewest []pipeline.Run, filesOfNewest github.WorkflowFiles) error {
	if len(newestFirst) == 0 {
		return nil
	}
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		return s.keepEachCommitOfPush(newestFirst, runsOfNewest, filesOfNewest, func(commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
			return s.keepCommit(ctx, conn, repositoryID, commit, runs, files)
		})
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the push to %s of the repository %d: %w", newestFirst[0].SHA, repositoryID, err)
	}
	return nil
}

func (s *Store) keepEachCommitOfPush(newestFirst []pipeline.Commit, runsOfNewest []pipeline.Run, filesOfNewest github.WorkflowFiles, keep func(commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error) error {
	for n, commit := range newestFirst {
		runs, files := runsOfNewest, filesOfNewest
		if n > 0 {
			runs, files = nil, nil
		}
		if err := keep(commit, runs, files); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) keepCommit(ctx context.Context, conn *sql.Conn, repositoryID int64, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
	_, err := conn.ExecContext(ctx,
		`INSERT INTO commits (repository_id, sha, subject, author, committed_at, parents, on_default_branch) VALUES (?, ?, ?, ?, ?, ?, 1)
			ON CONFLICT (repository_id, sha) DO UPDATE SET subject = excluded.subject, author = excluded.author, committed_at = excluded.committed_at, parents = excluded.parents, on_default_branch = 1`,
		s.commitArgs(repositoryID, commit)...,
	)
	if err != nil {
		return err
	}
	return s.keepRuns(ctx, conn, repositoryID, commit.SHA, runs, files)
}

func (s *Store) keepCommitOffDefaultBranch(ctx context.Context, conn *sql.Conn, repositoryID int64, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
	_, err := conn.ExecContext(ctx,
		`INSERT INTO commits (repository_id, sha, subject, author, committed_at, parents, on_default_branch) VALUES (?, ?, ?, ?, ?, ?, 0)
			ON CONFLICT (repository_id, sha) DO UPDATE SET subject = excluded.subject, author = excluded.author, committed_at = excluded.committed_at, parents = excluded.parents`,
		s.commitArgs(repositoryID, commit)...,
	)
	if err != nil {
		return err
	}
	return s.keepRuns(ctx, conn, repositoryID, commit.SHA, runs, files)
}

func (s *Store) KeepBranchCommit(ctx context.Context, repositoryID int64, branch string, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		if err := s.requireBranch(ctx, conn, repositoryID, branch); err != nil {
			return err
		}
		if err := s.keepCommitOffDefaultBranch(ctx, conn, repositoryID, commit, runs, files); err != nil {
			return err
		}
		return s.keepInBranch(ctx, conn, repositoryID, branch, commit.SHA)
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the commit %s of the branch %s of the repository %d: %w", commit.SHA, branch, repositoryID, err)
	}
	return nil
}

func (s *Store) KeepBranchCommitIfHeld(ctx context.Context, repositoryID int64, branch, sha string) (held bool, err error) {
	err = s.writeLocked(ctx, func(conn *sql.Conn) error {
		if err := s.requireBranch(ctx, conn, repositoryID, branch); err != nil {
			return err
		}
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM commits WHERE repository_id = ? AND sha = ?)`, repositoryID, sha).Scan(&held); err != nil {
			return err
		}
		if !held {
			return nil
		}
		return s.keepInBranch(ctx, conn, repositoryID, branch, sha)
	})
	if err != nil {
		return false, fmt.Errorf("the server cannot keep the commit %s of the branch %s of the repository %d: %w", sha, branch, repositoryID, err)
	}
	return held, nil
}

func (s *Store) KeepBranchPush(ctx context.Context, repositoryID int64, branch string, newestFirst []pipeline.Commit, runsOfNewest []pipeline.Run, filesOfNewest github.WorkflowFiles) (kept bool, err error) {
	if len(newestFirst) == 0 {
		return false, nil
	}
	err = s.writeLocked(ctx, func(conn *sql.Conn) error {
		if kept, err = s.keepsPushesOf(ctx, conn, repositoryID, branch); err != nil {
			return err
		}
		if !kept {
			return nil
		}
		return s.keepEachCommitOfPush(newestFirst, runsOfNewest, filesOfNewest, func(commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
			if err := s.keepCommitOffDefaultBranch(ctx, conn, repositoryID, commit, runs, files); err != nil {
				return err
			}
			return s.keepInBranch(ctx, conn, repositoryID, branch, commit.SHA)
		})
	})
	if err != nil {
		return false, fmt.Errorf("the server cannot keep the push to %s of the branch %s of the repository %d: %w", newestFirst[0].SHA, branch, repositoryID, err)
	}
	return kept, nil
}

func (s *Store) requireBranch(ctx context.Context, conn *sql.Conn, repositoryID int64, branch string) error {
	var held bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE repository_id = ? AND name = ?)`, repositoryID, branch).Scan(&held); err != nil {
		return err
	}
	if !held {
		return fmt.Errorf("the store holds no branch %s of the repository %d, because %w", branch, repositoryID, ErrLeftTheStore)
	}
	return nil
}

func (s *Store) keepInBranch(ctx context.Context, conn *sql.Conn, repositoryID int64, branch, sha string) error {
	_, err := conn.ExecContext(ctx,
		`INSERT INTO branch_commits (repository_id, branch, sha) VALUES (?, ?, ?) ON CONFLICT (repository_id, branch, sha) DO NOTHING`,
		repositoryID, branch, sha,
	)
	return err
}

func (s *Store) KeepRun(ctx context.Context, repositoryID int64, sha string, run pipeline.Run, files github.WorkflowFiles) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var commits int
		err := conn.QueryRowContext(ctx, `SELECT count(*) FROM commits WHERE repository_id = ? AND sha = ?`, repositoryID, sha).Scan(&commits)
		if err != nil {
			return err
		}
		if commits == 0 {
			return nil
		}
		return s.keepRuns(ctx, conn, repositoryID, sha, []pipeline.Run{run}, files)
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the run %d of the commit %s: %w", run.ID, sha, err)
	}
	return nil
}

func (s *Store) keepRuns(ctx context.Context, conn *sql.Conn, repositoryID int64, sha string, runs []pipeline.Run, files github.WorkflowFiles) error {
	for path, file := range files {
		_, err := conn.ExecContext(ctx,
			`INSERT INTO workflow_files (repository_id, path, blob_sha, content) VALUES (?, ?, ?, ?) ON CONFLICT (repository_id, path, blob_sha) DO NOTHING`,
			repositoryID, path, file.BlobSHA, file.Content,
		)
		if err != nil {
			return err
		}
	}
	for _, run := range runs {
		if err := s.keepRun(ctx, conn, repositoryID, sha, run, files[run.WorkflowPath].BlobSHA); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) keepRun(ctx context.Context, conn *sql.Conn, repositoryID int64, sha string, run pipeline.Run, blobSHA string) error {
	held, found, err := s.heldRun(ctx, conn, run.ID)
	if err != nil {
		return err
	}
	switch {
	case !found:
		_, err = conn.ExecContext(ctx,
			`INSERT INTO runs (id, attempt, repository_id, head_sha, run_name, workflow_name, workflow_path, workflow_blob_sha, event, head_branch, actor, status, conclusion, url, created_at, started_at, ended_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.Attempt, repositoryID, sha, run.RunName, run.WorkflowName, run.WorkflowPath, run.Event, run.HeadBranch, run.Actor, run.Status, run.Conclusion, run.URL, s.timeText(run.CreatedAt), s.timeText(run.StartedAt), s.timeText(run.EndedAt),
		)
	case run.Attempt < held.Attempt:
		return nil
	default:
		err = s.keepNewerState(ctx, conn, run, held)
	}
	if err != nil {
		return err
	}

	_, err = conn.ExecContext(ctx,
		`UPDATE runs SET workflow_blob_sha = coalesce(nullif(?, ''), (SELECT other.workflow_blob_sha FROM runs AS other
				WHERE other.repository_id = runs.repository_id AND other.head_sha = runs.head_sha AND other.workflow_path = runs.workflow_path AND other.workflow_blob_sha != ''), '')
			WHERE id = ? AND workflow_blob_sha = ''`,
		blobSHA, run.ID,
	)
	if err != nil {
		return err
	}
	return s.keepJobsOf(ctx, conn, run)
}

func (s *Store) keepNewerState(ctx context.Context, conn *sql.Conn, run, held pipeline.Run) error {
	if run.Attempt > held.Attempt {
		if _, err := conn.ExecContext(ctx, `DELETE FROM jobs WHERE run_id = ? AND run_attempt = ?`, held.ID, held.Attempt); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM approvals WHERE run_id = ? AND run_attempt = ?`, held.ID, held.Attempt); err != nil {
			return err
		}
	}
	given := run
	given.Jobs = append(slices.Clone(held.Jobs), run.Jobs...)
	if run.Attempt == held.Attempt && s.runRank(given) < s.runRank(held) {
		return nil
	}
	_, err := conn.ExecContext(ctx,
		`UPDATE runs SET attempt = ?, run_name = ?, workflow_name = ?, workflow_path = ?, event = ?, head_branch = ?, actor = ?, status = ?, conclusion = ?, url = ?, created_at = ?, started_at = ?, ended_at = ?
			WHERE id = ?`,
		run.Attempt, run.RunName, run.WorkflowName, run.WorkflowPath, run.Event, run.HeadBranch, run.Actor, run.Status, run.Conclusion, run.URL, s.timeText(run.CreatedAt), s.timeText(run.StartedAt), s.timeText(run.EndedAt), run.ID,
	)
	return err
}

func (s *Store) keepJobsOf(ctx context.Context, conn *sql.Conn, run pipeline.Run) error {
	for _, job := range run.Jobs {
		if _, _, err := s.keepJob(ctx, conn, run.ID, run.Attempt, job); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) heldRun(ctx context.Context, conn *sql.Conn, runID int64) (pipeline.Run, bool, error) {
	held := pipeline.Run{ID: runID}
	err := conn.QueryRowContext(ctx, `SELECT attempt, status, conclusion FROM runs WHERE id = ?`, runID).Scan(&held.Attempt, &held.Status, &held.Conclusion)
	if errors.Is(err, sql.ErrNoRows) {
		return pipeline.Run{}, false, nil
	}
	if err != nil {
		return pipeline.Run{}, false, err
	}

	rows, err := conn.QueryContext(ctx, `SELECT status FROM jobs WHERE run_id = ? AND run_attempt = ?`, held.ID, held.Attempt)
	if err != nil {
		return pipeline.Run{}, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var job pipeline.Job
		if err := rows.Scan(&job.Status); err != nil {
			return pipeline.Run{}, false, err
		}
		held.Jobs = append(held.Jobs, job)
	}
	return held, true, rows.Err()
}

func (s *Store) KeepJob(ctx context.Context, runID int64, runAttempt int, job pipeline.Job) (RunOfKeptJob, error) {
	var kept RunOfKeptJob
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		held, written, err := s.keepJob(ctx, conn, runID, runAttempt, job)
		if err != nil {
			return err
		}
		kept, err = s.runOfKeptJob(ctx, conn, job, held, written)
		return err
	})
	if err != nil {
		return RunOfKeptJob{}, fmt.Errorf("the server cannot keep the job %d of the run %d: %w", job.ID, runID, err)
	}
	return kept, nil
}

func (s *Store) runOfKeptJob(ctx context.Context, conn *sql.Conn, job, held pipeline.Job, written bool) (RunOfKeptJob, error) {
	var run RunOfKeptJob
	repository := &run.Repository
	var toRead, pending, reviewedSince, annotationsHeld bool
	var jobsWithAnnotations int
	err := conn.QueryRowContext(ctx,
		`SELECT repositories.id, repositories.installation_id, repositories.owner, repositories.name, runs.head_sha,
				`+approvalsToRead+`, `+pendingApproval+`, `+reviewSinceJobCreated+`, `+annotationsOfJobHeld+`, `+jobsWithAnnotationsOfAttempt+`
			FROM jobs JOIN runs ON runs.id = jobs.run_id AND runs.attempt = jobs.run_attempt JOIN repositories ON repositories.id = runs.repository_id
			WHERE jobs.id = ?`,
		job.ID,
	).Scan(&repository.ID, &repository.InstallationID, &repository.Owner, &repository.Name, &run.HeadSHA, &toRead, &pending, &reviewedSince, &annotationsHeld, &jobsWithAnnotations)
	if errors.Is(err, sql.ErrNoRows) {
		return RunOfKeptJob{}, nil
	}
	if err != nil {
		return RunOfKeptJob{}, err
	}
	run.Held = true
	leftWaiting := held.WaitsForApproval() && !job.WaitsForApproval()
	run.MustReadApprovals = written && (toRead || leftWaiting && (pending || !reviewedSince))
	run.MustReadAnnotations = s.failedWithNoAnnotations(job, annotationsHeld) && jobsWithAnnotations < maxJobsWithAnnotations
	return run, nil
}

func (s *Store) keepJob(ctx context.Context, conn *sql.Conn, runID int64, runAttempt int, job pipeline.Job) (held pipeline.Job, written bool, err error) {
	err = conn.QueryRowContext(ctx, `SELECT status FROM jobs WHERE id = ?`, job.ID).Scan(&held.Status)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := conn.ExecContext(ctx,
			`INSERT INTO jobs (id, run_id, run_attempt, position, name, status, conclusion, created_at, started_at, ended_at, failed_step_number, failed_step_name, step_count)
				SELECT ?, id, attempt, (SELECT coalesce(max(position) + 1, 0) FROM jobs WHERE run_id = runs.id AND run_attempt = runs.attempt), ?, ?, ?, ?, ?, ?, ?, ?, ?
				FROM runs WHERE id = ? AND attempt = ?`,
			job.ID, job.Name, job.Status, job.Conclusion, s.timeText(job.CreatedAt), s.timeText(job.StartedAt), s.timeText(job.EndedAt), job.FailedStep.Number, job.FailedStep.Name, job.StepCount, runID, runAttempt,
		)
		return pipeline.Job{}, true, err
	}
	if err != nil {
		return pipeline.Job{}, false, err
	}
	if s.jobRank(job) < s.jobRank(held) {
		return held, false, nil
	}
	_, err = conn.ExecContext(ctx,
		`UPDATE jobs SET name = ?, status = ?, conclusion = ?, created_at = ?, started_at = ?, ended_at = ?, failed_step_number = ?, failed_step_name = ?, step_count = ? WHERE id = ?`,
		job.Name, job.Status, job.Conclusion, s.timeText(job.CreatedAt), s.timeText(job.StartedAt), s.timeText(job.EndedAt), job.FailedStep.Number, job.FailedStep.Name, job.StepCount, job.ID,
	)
	return held, true, err
}

func (s *Store) KeepApprovals(ctx context.Context, runID int64, runAttempt int, approvals []pipeline.Approval) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var runs int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE id = ? AND attempt = ?`, runID, runAttempt).Scan(&runs); err != nil {
			return err
		}
		if runs == 0 {
			return nil
		}
		if _, err := conn.ExecContext(ctx, `UPDATE approvals SET pending = 0 WHERE run_id = ? AND run_attempt = ?`, runID, runAttempt); err != nil {
			return err
		}
		for _, approval := range approvals {
			if err := s.keepApproval(ctx, conn, runID, runAttempt, approval); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the approvals of the run %d: %w", runID, err)
	}
	return nil
}

func (s *Store) keepApproval(ctx context.Context, conn *sql.Conn, runID int64, runAttempt int, approval pipeline.Approval) error {
	reviewers := []heldReviewer{}
	for _, reviewer := range approval.Reviewers {
		reviewers = append(reviewers, heldReviewer(reviewer))
	}
	reviewersText, _ := json.Marshal(reviewers)
	if approval.Review == nil {
		_, err := conn.ExecContext(ctx,
			`INSERT INTO approvals (run_id, run_attempt, environment, reviewers, pending, approved, reviewed_by, comment, reviewed_at) VALUES (?, ?, ?, ?, 1, NULL, '', '', ?)
				ON CONFLICT (run_id, run_attempt, environment) DO UPDATE SET environment = excluded.environment, reviewers = excluded.reviewers, pending = 1`,
			runID, runAttempt, approval.Environment, string(reviewersText), s.timeText(time.Time{}),
		)
		return err
	}
	review := approval.Review
	_, err := conn.ExecContext(ctx,
		`INSERT INTO approvals (run_id, run_attempt, environment, reviewers, pending, approved, reviewed_by, comment, reviewed_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)
			ON CONFLICT (run_id, run_attempt, environment) DO UPDATE SET environment = excluded.environment,
				reviewers = CASE WHEN excluded.reviewers = '[]' THEN approvals.reviewers ELSE excluded.reviewers END,
				pending = 0, approved = excluded.approved, reviewed_by = excluded.reviewed_by, comment = excluded.comment, reviewed_at = excluded.reviewed_at`,
		runID, runAttempt, approval.Environment, string(reviewersText), review.Approved, review.ReviewedBy, review.Comment, s.timeText(review.ReviewedAt),
	)
	return err
}

func (s *Store) MustReadApprovals(ctx context.Context, runID int64, runAttempt int) (bool, error) {
	var toRead bool
	err := s.db.QueryRowContext(ctx, `SELECT `+approvalsToRead+` FROM runs WHERE id = ? AND attempt = ?`, runID, runAttempt).Scan(&toRead)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("the server cannot read whether the run %d waits for its approvals to be read: %w", runID, err)
	}
	return toRead, nil
}

func (s *Store) KeepAnnotations(ctx context.Context, annotations pipeline.JobAnnotations) error {
	held := []heldAnnotation{}
	for _, annotation := range annotations.Annotations {
		held = append(held, heldAnnotation(annotation))
	}
	heldText, _ := json.Marshal(held)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO job_annotations (job_id, annotations, more) SELECT id, ?, ? FROM jobs
			WHERE id = ? AND (`+annotationsOfJobHeld+` OR `+jobsWithAnnotationsOfAttempt+` < ?)
			ON CONFLICT (job_id) DO UPDATE SET annotations = excluded.annotations, more = excluded.more`,
		string(heldText), annotations.More, annotations.JobID, maxJobsWithAnnotations,
	)
	if err != nil {
		return fmt.Errorf("the server cannot keep the error annotations of the job %d: %w", annotations.JobID, err)
	}
	return nil
}

func (s *Store) AnnotationsToRead(ctx context.Context, runID int64, runAttempt int) ([]int64, error) {
	toRead, err := s.annotationsToRead(ctx, runID, runAttempt)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the jobs of the run %d whose error annotations to read: %w", runID, err)
	}
	return toRead, nil
}

func (s *Store) annotationsToRead(ctx context.Context, runID int64, runAttempt int) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, status, conclusion, `+annotationsOfJobHeld+` FROM jobs WHERE run_id = ? AND run_attempt = ? ORDER BY position`,
		runID, runAttempt,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var toRead []int64
	jobsWithAnnotations := 0
	for rows.Next() {
		var job pipeline.Job
		var annotationsHeld bool
		if err := rows.Scan(&job.ID, &job.Status, &job.Conclusion, &annotationsHeld); err != nil {
			return nil, err
		}
		if annotationsHeld {
			jobsWithAnnotations++
		}
		if s.failedWithNoAnnotations(job, annotationsHeld) {
			toRead = append(toRead, job.ID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return toRead[:min(len(toRead), maxJobsWithAnnotations-jobsWithAnnotations)], nil
}

func (s *Store) failedWithNoAnnotations(job pipeline.Job, annotationsHeld bool) bool {
	return job.State() == pipeline.Failure && !annotationsHeld
}

func (s *Store) KeepOpenPullRequest(ctx context.Context, repositoryID int64, pullRequest pipeline.PullRequest, head pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) error {
	if pullRequest.Merged() {
		return fmt.Errorf("the server cannot keep the pull request #%d of the repository %d as open: it has the merge commit %s", pullRequest.Number, repositoryID, pullRequest.MergeCommitSHA)
	}
	if head.SHA != pullRequest.HeadSHA {
		return fmt.Errorf("the server cannot keep the pull request #%d of the repository %d: the commit %s is not its head commit %s", pullRequest.Number, repositoryID, head.SHA, pullRequest.HeadSHA)
	}
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var merged bool
		err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pull_requests WHERE repository_id = ? AND number = ? AND merge_commit_sha != '')`, repositoryID, pullRequest.Number).Scan(&merged)
		if err != nil {
			return err
		}
		if merged {
			return nil
		}
		if err := s.keepCommitOffDefaultBranch(ctx, conn, repositoryID, head, runs, files); err != nil {
			return err
		}
		for _, statement := range []statement{s.oldHeadCommitStatement(repositoryID, pullRequest.Number, pullRequest.HeadSHA), s.pullRequestStatement(repositoryID, pullRequest)} {
			if _, err := conn.ExecContext(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the pull request #%d of the repository %d: %w", pullRequest.Number, repositoryID, err)
	}
	return nil
}

func (s *Store) KeepMergedPullRequests(ctx context.Context, repositoryID int64, merged []pipeline.PullRequest) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("the server cannot keep the merged pull requests of the repository %d: %w", repositoryID, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, pullRequest := range merged {
		if !pullRequest.Merged() {
			return fmt.Errorf("the server cannot keep the pull request #%d of the repository %d as merged: it has no merge commit", pullRequest.Number, repositoryID)
		}
		statement := s.pullRequestStatement(repositoryID, pullRequest)
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("the server cannot keep the pull request #%d of the repository %d: %w", pullRequest.Number, repositoryID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("the server cannot keep the merged pull requests of the repository %d: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) Commits(ctx context.Context, repositoryID int64, count int) ([]pipeline.Commit, error) {
	commits, err := s.commits(ctx,
		`SELECT sha, subject, author, committed_at, parents FROM commits WHERE repository_id = ? AND on_default_branch = 1 ORDER BY committed_at DESC, rowid LIMIT ?`,
		repositoryID, count,
	)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the commits of the repository %d: %w", repositoryID, err)
	}
	return commits, nil
}

func (s *Store) BranchCommits(ctx context.Context, repositoryID int64, branch string, count int) ([]pipeline.Commit, error) {
	commits, err := s.commits(ctx,
		`SELECT commits.sha, commits.subject, commits.author, commits.committed_at, commits.parents FROM branch_commits
			JOIN commits ON commits.repository_id = branch_commits.repository_id AND commits.sha = branch_commits.sha
			WHERE branch_commits.repository_id = ? AND branch_commits.branch = ? ORDER BY commits.committed_at DESC, branch_commits.rowid LIMIT ?`,
		repositoryID, branch, count,
	)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the commits of the branch %s of the repository %d: %w", branch, repositoryID, err)
	}
	return commits, nil
}

func (s *Store) commits(ctx context.Context, query string, args ...any) ([]pipeline.Commit, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var commits []pipeline.Commit
	for rows.Next() {
		commit, err := s.commitOf(rows)
		if err != nil {
			return nil, err
		}
		commits = append(commits, commit)
	}
	return commits, rows.Err()
}

func (s *Store) Commit(ctx context.Context, repositoryID int64, sha string) (HeldCommit, bool, error) {
	var held HeldCommit
	var committedAt, parents string
	err := s.db.QueryRowContext(ctx,
		`SELECT sha, subject, author, committed_at, parents, on_default_branch,
				EXISTS (SELECT 1 FROM branch_commits JOIN branches ON branches.repository_id = branch_commits.repository_id AND branches.name = branch_commits.branch
					WHERE branch_commits.repository_id = commits.repository_id AND branch_commits.sha = commits.sha AND branches.backfill_finished_at IS NOT NULL),
				EXISTS (SELECT 1 FROM opened_commits WHERE opened_commits.repository_id = commits.repository_id AND opened_commits.sha = commits.sha AND opened_commits.backfill_finished_at IS NULL)
			FROM commits WHERE repository_id = ? AND sha = ?`,
		repositoryID, sha,
	).Scan(&held.SHA, &held.Subject, &held.Author, &committedAt, &parents, &held.OnDefaultBranch, &held.OnBackfilledBranch, &held.ToBackfill)
	if errors.Is(err, sql.ErrNoRows) {
		return HeldCommit{}, false, nil
	}
	if err == nil {
		err = s.readTimeAndParents(&held.Commit, committedAt, parents)
	}
	if err != nil {
		return HeldCommit{}, false, fmt.Errorf("the server cannot read the commit %s of the repository %d: %w", sha, repositoryID, err)
	}
	return held, true, nil
}

func (s *Store) commitOf(row interface{ Scan(...any) error }) (pipeline.Commit, error) {
	var commit pipeline.Commit
	var committedAt, parents string
	if err := row.Scan(&commit.SHA, &commit.Subject, &commit.Author, &committedAt, &parents); err != nil {
		return pipeline.Commit{}, err
	}
	if err := s.readTimeAndParents(&commit, committedAt, parents); err != nil {
		return pipeline.Commit{}, err
	}
	return commit, nil
}

func (s *Store) readTimeAndParents(commit *pipeline.Commit, committedAt, parents string) error {
	var err error
	if commit.CommittedAt, err = s.timeOf(committedAt); err != nil {
		return err
	}
	var parentSHAs []string
	if err := json.Unmarshal([]byte(parents), &parentSHAs); err != nil {
		return err
	}
	if len(parentSHAs) > 0 {
		commit.Parents = parentSHAs
	}
	return nil
}

func (s *Store) Runs(ctx context.Context, repositoryID int64, sha string) ([]pipeline.Run, error) {
	runs, err := s.runsWithoutJobs(ctx, repositoryID, sha)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the runs of the commit %s: %w", sha, err)
	}
	for i := range runs {
		runs[i].Jobs, err = s.jobs(ctx, runs[i])
		if err != nil {
			return nil, fmt.Errorf("the server cannot read the runs of the commit %s: %w", sha, err)
		}
		runs[i].Approvals, err = s.approvals(ctx, runs[i])
		if err != nil {
			return nil, fmt.Errorf("the server cannot read the runs of the commit %s: %w", sha, err)
		}
		runs[i].JobAnnotations, err = s.jobAnnotations(ctx, runs[i])
		if err != nil {
			return nil, fmt.Errorf("the server cannot read the runs of the commit %s: %w", sha, err)
		}
	}
	return runs, nil
}

func (s *Store) runsWithoutJobs(ctx context.Context, repositoryID int64, sha string) ([]pipeline.Run, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, attempt, run_name, workflow_name, workflow_path, event, head_branch, actor, status, conclusion, url, created_at, started_at, ended_at
			FROM runs WHERE repository_id = ? AND head_sha = ? ORDER BY rowid`,
		repositoryID, sha,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var runs []pipeline.Run
	for rows.Next() {
		var run pipeline.Run
		var createdAt, startedAt, endedAt string
		if err := rows.Scan(&run.ID, &run.Attempt, &run.RunName, &run.WorkflowName, &run.WorkflowPath, &run.Event, &run.HeadBranch, &run.Actor, &run.Status, &run.Conclusion, &run.URL, &createdAt, &startedAt, &endedAt); err != nil {
			return nil, err
		}
		if err := s.readRunTimes(&run, createdAt, startedAt, endedAt); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (s *Store) RunsNotCompleted(ctx context.Context, repositoryID int64) ([]github.RunOfCommit, error) {
	runs, err := s.runsNotCompleted(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the runs that are not completed of the repository %d: %w", repositoryID, err)
	}
	return runs, nil
}

func (s *Store) runsNotCompleted(ctx context.Context, repositoryID int64) ([]github.RunOfCommit, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT head_sha, id, attempt, run_name, workflow_name, workflow_path, event, head_branch, actor, status, conclusion, url, created_at, started_at, ended_at
			FROM runs WHERE repository_id = ? AND status != 'completed' ORDER BY rowid`,
		repositoryID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var runs []github.RunOfCommit
	for rows.Next() {
		var held github.RunOfCommit
		run := &held.Run
		var createdAt, startedAt, endedAt string
		if err := rows.Scan(&held.HeadSHA, &run.ID, &run.Attempt, &run.RunName, &run.WorkflowName, &run.WorkflowPath, &run.Event, &run.HeadBranch, &run.Actor, &run.Status, &run.Conclusion, &run.URL, &createdAt, &startedAt, &endedAt); err != nil {
			return nil, err
		}
		if err := s.readRunTimes(run, createdAt, startedAt, endedAt); err != nil {
			return nil, err
		}
		runs = append(runs, held)
	}
	return runs, rows.Err()
}

func (s *Store) RunsThatCanHoldConcurrencyGroups(ctx context.Context, repositoryID int64) ([]github.RunOfCommit, error) {
	runs, err := s.runsThatCanHoldConcurrencyGroups(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the runs that can hold a concurrency group of the repository %d: %w", repositoryID, err)
	}
	return runs, nil
}

func (s *Store) runsThatCanHoldConcurrencyGroups(ctx context.Context, repositoryID int64) ([]github.RunOfCommit, error) {
	statuses, _ := json.Marshal(pipeline.StatusesThatHoldConcurrencyGroups())
	return s.runsWithConcurrencyGroups(ctx, repositoryID,
		`WITH candidates AS (
				SELECT `+candidateRunColumns+`
				FROM runs JOIN repositories ON repositories.id = runs.repository_id
				WHERE runs.repository_id = ? AND runs.status IN (SELECT value FROM json_each(?)) ORDER BY runs.created_at DESC, runs.id DESC LIMIT ?
			)
			`+candidatesWithJobs+`
			ORDER BY candidates.created_at DESC, candidates.id DESC, jobs.position`,
		repositoryID, string(statuses), maxRunsThatCanHoldConcurrencyGroups,
	)
}

func (s *Store) RunsCreatedIn(ctx context.Context, repositoryID int64, spans []Span) ([]github.RunOfCommit, error) {
	runs, err := s.runsCreatedIn(ctx, repositoryID, spans)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the runs created in the spans of the repository %d: %w", repositoryID, err)
	}
	return runs, nil
}

func (s *Store) runsCreatedIn(ctx context.Context, repositoryID int64, spans []Span) ([]github.RunOfCommit, error) {
	var rowIDs []int64
	for _, span := range spans {
		ofSpan, err := s.newestRowIDsCreatedIn(ctx, repositoryID, span)
		if err != nil {
			return nil, err
		}
		rowIDs = append(rowIDs, ofSpan...)
	}
	if len(rowIDs) == 0 {
		return nil, nil
	}
	listed, _ := json.Marshal(rowIDs)
	return s.runsWithConcurrencyGroups(ctx, repositoryID,
		`WITH candidates AS (
				SELECT `+candidateRunColumns+`
				FROM runs JOIN repositories ON repositories.id = runs.repository_id
				WHERE runs.rowid IN (SELECT value FROM json_each(?))
			)
			`+candidatesWithJobs+`
			ORDER BY candidates.created_at, candidates.id, jobs.position`,
		string(listed),
	)
}

func (s *Store) newestRowIDsCreatedIn(ctx context.Context, repositoryID int64, span Span) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rowid FROM runs WHERE repository_id = ? AND created_at BETWEEN ? AND ? ORDER BY created_at DESC, id DESC LIMIT ?`,
		repositoryID, s.timeText(span.From), s.timeText(span.To), maxRunsCreatedInSpan,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var rowIDs []int64
	for rows.Next() {
		var rowID int64
		if err := rows.Scan(&rowID); err != nil {
			return nil, err
		}
		rowIDs = append(rowIDs, rowID)
	}
	return rowIDs, rows.Err()
}

func (s *Store) runsWithConcurrencyGroups(ctx context.Context, repositoryID int64, query string, args ...any) ([]github.RunOfCommit, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var repository github.Repository
	var runs []github.RunOfCommit
	runsOfFile := map[string][]int{}
	for rows.Next() {
		var candidate github.RunOfCommit
		run := &candidate.Run
		var job pipeline.Job
		var jobID sql.NullInt64
		var blobSHA, createdAt, startedAt, endedAt, jobCreatedAt, jobStartedAt, jobEndedAt string
		if err := rows.Scan(&candidate.HeadSHA, &run.ID, &run.Attempt, &run.RunName, &run.WorkflowName, &run.WorkflowPath, &blobSHA, &run.Event, &run.HeadBranch, &run.Actor, &run.Status, &run.Conclusion, &run.URL,
			&createdAt, &startedAt, &endedAt, &repository.Owner, &repository.Name,
			&jobID, &job.Name, &job.Status, &job.Conclusion, &jobCreatedAt, &jobStartedAt, &jobEndedAt, &job.FailedStep.Number, &job.FailedStep.Name, &job.StepCount); err != nil {
			return nil, err
		}
		if len(runs) == 0 || runs[len(runs)-1].Run.ID != run.ID {
			if err := s.readRunTimes(run, createdAt, startedAt, endedAt); err != nil {
				return nil, err
			}
			runsOfFile[blobSHA] = append(runsOfFile[blobSHA], len(runs))
			runs = append(runs, candidate)
		}
		if !jobID.Valid {
			continue
		}
		job.ID = jobID.Int64
		if err := s.readJobTimes(&job, jobCreatedAt, jobStartedAt, jobEndedAt); err != nil {
			return nil, err
		}
		jobs := &runs[len(runs)-1].Run.Jobs
		*jobs = append(*jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	contents, err := s.contentsOfFiles(ctx, repositoryID, slices.Collect(maps.Keys(runsOfFile)))
	if err != nil {
		return nil, err
	}
	for blobSHA, content := range contents {
		var ofFile []github.RunOfCommit
		for _, i := range runsOfFile[blobSHA] {
			ofFile = append(ofFile, runs[i])
		}
		given := github.WorkflowFile{Content: content}.GiveConcurrencyGroups(ofFile, repository)
		for n, i := range runsOfFile[blobSHA] {
			runs[i] = given[n]
		}
	}
	return runs, nil
}

func (s *Store) readRunTimes(run *pipeline.Run, createdAt, startedAt, endedAt string) error {
	var err error
	if run.CreatedAt, err = s.timeOf(createdAt); err != nil {
		return err
	}
	if run.StartedAt, err = s.timeOf(startedAt); err != nil {
		return err
	}
	run.EndedAt, err = s.timeOf(endedAt)
	return err
}

func (s *Store) JobAsKept(job pipeline.Job) pipeline.Job {
	return pipeline.Job{
		ID: job.ID, Name: job.Name, Status: job.Status, Conclusion: job.Conclusion, CreatedAt: job.CreatedAt, StartedAt: job.StartedAt, EndedAt: job.EndedAt,
		FailedStep: job.FailedStep, StepCount: job.StepCount,
	}
}

func (s *Store) jobs(ctx context.Context, run pipeline.Run) ([]pipeline.Job, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, status, conclusion, created_at, started_at, ended_at, failed_step_number, failed_step_name, step_count FROM jobs WHERE run_id = ? AND run_attempt = ? ORDER BY position`,
		run.ID, run.Attempt,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var jobs []pipeline.Job
	for rows.Next() {
		var job pipeline.Job
		var createdAt, startedAt, endedAt string
		if err := rows.Scan(&job.ID, &job.Name, &job.Status, &job.Conclusion, &createdAt, &startedAt, &endedAt, &job.FailedStep.Number, &job.FailedStep.Name, &job.StepCount); err != nil {
			return nil, err
		}
		if err := s.readJobTimes(&job, createdAt, startedAt, endedAt); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *Store) readJobTimes(job *pipeline.Job, createdAt, startedAt, endedAt string) error {
	var err error
	if job.CreatedAt, err = s.timeOf(createdAt); err != nil {
		return err
	}
	if job.StartedAt, err = s.timeOf(startedAt); err != nil {
		return err
	}
	job.EndedAt, err = s.timeOf(endedAt)
	return err
}

func (s *Store) approvals(ctx context.Context, run pipeline.Run) ([]pipeline.Approval, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT environment, reviewers, approved, reviewed_by, comment, reviewed_at FROM approvals WHERE run_id = ? AND run_attempt = ? ORDER BY environment`,
		run.ID, run.Attempt,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var approvals []pipeline.Approval
	for rows.Next() {
		var approval pipeline.Approval
		var reviewersText, reviewedAt string
		var approved sql.NullBool
		var review pipeline.Review
		if err := rows.Scan(&approval.Environment, &reviewersText, &approved, &review.ReviewedBy, &review.Comment, &reviewedAt); err != nil {
			return nil, err
		}
		var reviewers []heldReviewer
		if err := json.Unmarshal([]byte(reviewersText), &reviewers); err != nil {
			return nil, err
		}
		for _, reviewer := range reviewers {
			approval.Reviewers = append(approval.Reviewers, pipeline.Reviewer(reviewer))
		}
		if approved.Valid {
			review.Approved = approved.Bool
			if review.ReviewedAt, err = s.timeOf(reviewedAt); err != nil {
				return nil, err
			}
			approval.Review = &review
		}
		approvals = append(approvals, approval)
	}
	return approvals, rows.Err()
}

func (s *Store) jobAnnotations(ctx context.Context, run pipeline.Run) ([]pipeline.JobAnnotations, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT job_annotations.job_id, job_annotations.annotations, job_annotations.more
			FROM job_annotations JOIN jobs ON jobs.id = job_annotations.job_id
			WHERE jobs.run_id = ? AND jobs.run_attempt = ? ORDER BY jobs.position`,
		run.ID, run.Attempt,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var jobAnnotations []pipeline.JobAnnotations
	for rows.Next() {
		var read pipeline.JobAnnotations
		var heldText string
		if err := rows.Scan(&read.JobID, &heldText, &read.More); err != nil {
			return nil, err
		}
		var held []heldAnnotation
		if err := json.Unmarshal([]byte(heldText), &held); err != nil {
			return nil, err
		}
		for _, annotation := range held {
			read.Annotations = append(read.Annotations, pipeline.Annotation(annotation))
		}
		jobAnnotations = append(jobAnnotations, read)
	}
	return jobAnnotations, rows.Err()
}

func (s *Store) WorkflowFiles(ctx context.Context, repositoryID int64, sha string) (github.WorkflowFiles, error) {
	files, err := s.workflowFiles(ctx, repositoryID, sha)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the workflow files of the commit %s: %w", sha, err)
	}
	return files, nil
}

func (s *Store) workflowFiles(ctx context.Context, repositoryID int64, sha string) (github.WorkflowFiles, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT workflow_files.path, workflow_files.blob_sha, workflow_files.content FROM runs
			JOIN workflow_files ON workflow_files.repository_id = runs.repository_id AND workflow_files.path = runs.workflow_path AND workflow_files.blob_sha = runs.workflow_blob_sha
			WHERE runs.repository_id = ? AND runs.head_sha = ?`,
		repositoryID, sha,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	files := github.WorkflowFiles{}
	for rows.Next() {
		var path string
		var file github.WorkflowFile
		if err := rows.Scan(&path, &file.BlobSHA, &file.Content); err != nil {
			return nil, err
		}
		files[path] = file
	}
	return files, rows.Err()
}

func (s *Store) PullRequests(ctx context.Context, repositoryID int64) ([]pipeline.PullRequest, error) {
	pullRequests, err := s.pullRequests(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the pull requests of the repository %d: %w", repositoryID, err)
	}
	return pullRequests, nil
}

func (s *Store) pullRequests(ctx context.Context, repositoryID int64) ([]pipeline.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT number, title, url, head_sha, merge_commit_sha FROM pull_requests WHERE repository_id = ? ORDER BY number DESC`,
		repositoryID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var pullRequests []pipeline.PullRequest
	for rows.Next() {
		var pullRequest pipeline.PullRequest
		if err := rows.Scan(&pullRequest.Number, &pullRequest.Title, &pullRequest.URL, &pullRequest.HeadSHA, &pullRequest.MergeCommitSHA); err != nil {
			return nil, err
		}
		pullRequests = append(pullRequests, pullRequest)
	}
	return pullRequests, rows.Err()
}

func (s *Store) KeepDeployments(ctx context.Context, repositoryID int64, deployments []pipeline.Deployment) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var held bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM repositories WHERE id = ?)`, repositoryID).Scan(&held); err != nil {
			return err
		}
		if !held {
			return nil
		}

		environments := map[string]bool{}
		for _, deployment := range deployments {
			environments[deployment.Environment] = true
			_, err := conn.ExecContext(ctx,
				`INSERT INTO deployments (repository_id, id, environment, sha, ref, created_at, status, status_id, status_at, job_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT (repository_id, id) DO UPDATE SET status = excluded.status, status_id = excluded.status_id, status_at = excluded.status_at,
						job_id = CASE deployments.job_id WHEN 0 THEN excluded.job_id ELSE deployments.job_id END
					WHERE excluded.status_id > deployments.status_id`,
				repositoryID, deployment.ID, deployment.Environment, deployment.SHA, deployment.Ref, s.timeText(deployment.CreatedAt), deployment.Status, deployment.StatusID, s.timeText(deployment.StatusAt), deployment.JobID,
			)
			if err != nil {
				return err
			}
		}
		_, err := conn.ExecContext(ctx,
			`UPDATE deployments SET job_name = jobs.name, run_id = runs.id, workflow_path = runs.workflow_path, workflow_blob_sha = runs.workflow_blob_sha
				FROM jobs JOIN runs ON runs.id = jobs.run_id AND runs.attempt = jobs.run_attempt
					JOIN workflow_files ON workflow_files.repository_id = runs.repository_id AND workflow_files.path = runs.workflow_path AND workflow_files.blob_sha = runs.workflow_blob_sha
				WHERE deployments.repository_id = ?1 AND deployments.job_name IS NULL AND jobs.id = deployments.job_id AND runs.repository_id = ?1`,
			repositoryID,
		)
		if err != nil {
			return err
		}
		for environment := range environments {
			for _, statement := range []statement{s.unneededCommitsOfTrimmedDeploymentsStatement(repositoryID, environment), s.trimDeploymentsStatement(repositoryID, environment)} {
				if _, err := conn.ExecContext(ctx, statement.sql, statement.args...); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the deployments of the repository %d: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) KeepDeployedCommit(ctx context.Context, repositoryID, deploymentID int64, commit pipeline.Commit, runs []pipeline.Run, files github.WorkflowFiles) (kept bool, err error) {
	err = s.writeLocked(ctx, func(conn *sql.Conn) error {
		err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM deployments WHERE repository_id = ? AND id = ? AND sha = ?)`, repositoryID, deploymentID, commit.SHA).Scan(&kept)
		if err != nil {
			return err
		}
		if !kept {
			return nil
		}
		return s.keepCommitOffDefaultBranch(ctx, conn, repositoryID, commit, runs, files)
	})
	if err != nil {
		return false, fmt.Errorf("the server cannot keep the commit %s of the deployment %d of the repository %d: %w", commit.SHA, deploymentID, repositoryID, err)
	}
	return kept, nil
}

func (s *Store) KeepDeployJob(ctx context.Context, repositoryID, deploymentID int64, job github.JobChange, workflowPath string, file github.WorkflowFile) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		kept, err := conn.ExecContext(ctx,
			`UPDATE deployments SET job_name = ?, run_id = ?, workflow_path = ?, workflow_blob_sha = ? WHERE repository_id = ? AND id = ? AND job_name IS NULL`,
			job.Job.Name, job.RunID, workflowPath, file.BlobSHA, repositoryID, deploymentID,
		)
		if err != nil {
			return err
		}
		if count, _ := kept.RowsAffected(); count == 0 || file.BlobSHA == "" {
			return nil
		}
		_, err = conn.ExecContext(ctx,
			`INSERT INTO workflow_files (repository_id, path, blob_sha, content) VALUES (?, ?, ?, ?) ON CONFLICT (repository_id, path, blob_sha) DO NOTHING`,
			repositoryID, workflowPath, file.BlobSHA, file.Content,
		)
		return err
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the deploy job of the deployment %d of the repository %d: %w", deploymentID, repositoryID, err)
	}
	return nil
}

func (s *Store) WorkflowFileOfRun(ctx context.Context, repositoryID, runID int64) (path string, file github.WorkflowFile, found bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT workflow_files.path, workflow_files.blob_sha, workflow_files.content FROM (
				SELECT workflow_path, workflow_blob_sha FROM runs WHERE repository_id = ?1 AND id = ?2
				UNION ALL
				SELECT workflow_path, workflow_blob_sha FROM deployments WHERE repository_id = ?1 AND run_id = ?2
			) AS held
			JOIN workflow_files ON workflow_files.repository_id = ?1 AND workflow_files.path = held.workflow_path AND workflow_files.blob_sha = held.workflow_blob_sha
			LIMIT 1`,
		repositoryID, runID,
	).Scan(&path, &file.BlobSHA, &file.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", github.WorkflowFile{}, false, nil
	}
	if err != nil {
		return "", github.WorkflowFile{}, false, fmt.Errorf("the server cannot read the workflow file of the run %d of the repository %d: %w", runID, repositoryID, err)
	}
	return path, file, true, nil
}

func (s *Store) KeepCommitsBehind(ctx context.Context, repositoryID, deploymentID int64, behind pipeline.CommitsBehind) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		counted, err := conn.ExecContext(ctx,
			`UPDATE deployments SET commits_behind = ?, on_branch = ? WHERE repository_id = ? AND id = ?`,
			behind.Count, behind.OnBranch, repositoryID, deploymentID,
		)
		if err != nil {
			return err
		}
		if held, _ := counted.RowsAffected(); held == 0 {
			return nil
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM newest_commits_behind WHERE repository_id = ? AND deployment_id = ?`, repositoryID, deploymentID); err != nil {
			return err
		}
		for position, commit := range behind.NewestCommits {
			_, err := conn.ExecContext(ctx,
				`INSERT INTO newest_commits_behind (repository_id, deployment_id, position, sha, subject, author) VALUES (?, ?, ?, ?, ?, ?)`,
				repositoryID, deploymentID, position, commit.SHA, commit.Subject, commit.Author,
			)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the commits behind of the deployment %d of the repository %d: %w", deploymentID, repositoryID, err)
	}
	return nil
}

func (s *Store) CommitsBehind(ctx context.Context, repositoryID, deploymentID int64) (pipeline.CommitsBehind, error) {
	behind, err := s.commitsBehind(ctx, repositoryID, deploymentID)
	if err != nil {
		return pipeline.CommitsBehind{}, fmt.Errorf("the server cannot read the commits behind of the deployment %d of the repository %d: %w", deploymentID, repositoryID, err)
	}
	return behind, nil
}

func (s *Store) commitsBehind(ctx context.Context, repositoryID, deploymentID int64) (pipeline.CommitsBehind, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT deployments.commits_behind, deployments.on_branch, newest_commits_behind.sha, newest_commits_behind.subject, newest_commits_behind.author
			FROM deployments LEFT JOIN newest_commits_behind ON newest_commits_behind.repository_id = deployments.repository_id AND newest_commits_behind.deployment_id = deployments.id
			WHERE deployments.repository_id = ? AND deployments.id = ? AND deployments.commits_behind IS NOT NULL
			ORDER BY newest_commits_behind.position`,
		repositoryID, deploymentID,
	)
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	defer func() { _ = rows.Close() }()

	var behind pipeline.CommitsBehind
	for rows.Next() {
		var sha, subject, author sql.NullString
		if err := rows.Scan(&behind.Count, &behind.OnBranch, &sha, &subject, &author); err != nil {
			return pipeline.CommitsBehind{}, err
		}
		if sha.Valid {
			behind.NewestCommits = append(behind.NewestCommits, pipeline.Commit{SHA: sha.String, Subject: subject.String, Author: author.String})
		}
	}
	if err := rows.Err(); err != nil {
		return pipeline.CommitsBehind{}, err
	}
	return behind, nil
}

func (s *Store) Deployments(ctx context.Context, repositoryID int64) ([]pipeline.Deployment, error) {
	deployments, err := s.deployments(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the deployments of the repository %d: %w", repositoryID, err)
	}
	return deployments, nil
}

func (s *Store) deployments(ctx context.Context, repositoryID int64) ([]pipeline.Deployment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT deployments.created_at, deployments.status_at, deployments.id, deployments.environment, deployments.sha, deployments.ref, deployments.status, deployments.status_id, coalesce(commits.subject, ''),
				deployments.commits_behind, deployments.on_branch, deployments.job_id, deployments.job_id != 0 AND deployments.job_name IS NULL, coalesce(deployments.job_name, ''), deployments.workflow_blob_sha
			FROM deployments LEFT JOIN commits ON commits.repository_id = deployments.repository_id AND commits.sha = deployments.sha
			WHERE deployments.repository_id = ? ORDER BY deployments.id DESC`,
		repositoryID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var deployments []pipeline.Deployment
	deployJobsOfFile := map[string][]int{}
	var jobNames []string
	for rows.Next() {
		var deployment pipeline.Deployment
		var createdAt, statusAt, jobName, blobSHA string
		var commitsBehind sql.NullInt64
		var onBranch sql.NullBool
		if err := rows.Scan(&createdAt, &statusAt, &deployment.ID, &deployment.Environment, &deployment.SHA, &deployment.Ref, &deployment.Status, &deployment.StatusID, &deployment.Subject, &commitsBehind, &onBranch,
			&deployment.JobID, &deployment.JobToRead, &jobName, &blobSHA); err != nil {
			return nil, err
		}
		if deployment.CreatedAt, err = s.timeOf(createdAt); err != nil {
			return nil, err
		}
		if deployment.StatusAt, err = s.timeOf(statusAt); err != nil {
			return nil, err
		}
		if commitsBehind.Valid {
			deployment.Behind = &pipeline.CommitsBehind{Count: int(commitsBehind.Int64), OnBranch: onBranch.Bool}
		}
		deployJobsOfFile[blobSHA] = append(deployJobsOfFile[blobSHA], len(deployments))
		jobNames = append(jobNames, jobName)
		deployments = append(deployments, deployment)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	contents, err := s.contentsOfFiles(ctx, repositoryID, slices.Collect(maps.Keys(deployJobsOfFile)))
	if err != nil {
		return nil, err
	}
	for blobSHA, indexes := range deployJobsOfFile {
		var deployJobs []pipeline.Job
		for _, i := range indexes {
			deployJobs = append(deployJobs, pipeline.Job{Name: jobNames[i]})
		}
		given := github.WorkflowFile{Content: contents[blobSHA]}.GiveYAMLJobs(deployJobs)
		for n, i := range indexes {
			deployments[i].MatrixValues = given[n].MatrixValues
		}
	}
	return deployments, nil
}

func (s *Store) contentsOfFiles(ctx context.Context, repositoryID int64, blobSHAs []string) (map[string]string, error) {
	held, _ := json.Marshal(blobSHAs)
	rows, err := s.db.QueryContext(ctx,
		`SELECT blob_sha, content FROM workflow_files WHERE repository_id = ? AND blob_sha IN (SELECT value FROM json_each(?)) ORDER BY path, blob_sha`,
		repositoryID, string(held),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	contents := map[string]string{}
	for rows.Next() {
		var blobSHA, content string
		if err := rows.Scan(&blobSHA, &content); err != nil {
			return nil, err
		}
		contents[blobSHA] = content
	}
	return contents, rows.Err()
}

func (s *Store) RunsOfDeployments(ctx context.Context, repositoryID int64) ([]RunOfDeployment, error) {
	runs, err := s.runsOfDeployments(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the runs of the deployments of the repository %d: %w", repositoryID, err)
	}
	return runs, nil
}

func (s *Store) runsOfDeployments(ctx context.Context, repositoryID int64) ([]RunOfDeployment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT deployments.id, deployments.run_id, runs.id IS NOT NULL, coalesce(runs.head_sha, ''), coalesce(runs.workflow_name, ''), coalesce(runs.event, ''), coalesce(runs.url, '')
			FROM deployments LEFT JOIN runs ON runs.id = deployments.run_id AND runs.repository_id = deployments.repository_id
			WHERE deployments.repository_id = ? AND deployments.run_id != 0 ORDER BY deployments.id DESC`,
		repositoryID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var runs []RunOfDeployment
	for rows.Next() {
		var ofDeployment RunOfDeployment
		run := &ofDeployment.Run
		if err := rows.Scan(&ofDeployment.DeploymentID, &run.ID, &ofDeployment.Held, &ofDeployment.HeadSHA, &run.WorkflowName, &run.Event, &run.URL); err != nil {
			return nil, err
		}
		runs = append(runs, ofDeployment)
	}
	return runs, rows.Err()
}

func (s *Store) KeepDefaultBranch(ctx context.Context, repositoryID int64, name string) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `UPDATE branches SET default_branch = 0 WHERE repository_id = ? AND name != ? AND default_branch = 1`, repositoryID, name)
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx,
			`INSERT INTO branches (repository_id, name, default_branch) SELECT id, ?, 1 FROM repositories WHERE id = ?
				ON CONFLICT (repository_id, name) DO UPDATE SET default_branch = 1`,
			name, repositoryID,
		)
		return err
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the default branch %s of the repository %d: %w", name, repositoryID, err)
	}
	return nil
}

func (s *Store) KeepBranches(ctx context.Context, repositoryID int64, branches []pipeline.Branch) error {
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		for _, branch := range branches {
			_, err := conn.ExecContext(ctx,
				`INSERT INTO branches (repository_id, name, default_branch, newest_run_at) SELECT id, ?, 0, ? FROM repositories WHERE id = ?
					ON CONFLICT (repository_id, name) DO UPDATE SET newest_run_at = max(coalesce(branches.newest_run_at, ''), excluded.newest_run_at)`,
				branch.Name, s.timeText(branch.NewestRunAt), repositoryID,
			)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the server cannot keep the branches of the repository %d: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) DefaultBranch(ctx context.Context, repositoryID int64) (name string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT name FROM branches WHERE repository_id = ? AND default_branch = 1`, repositoryID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("the server cannot read the default branch of the repository %d: %w", repositoryID, err)
	}
	return name, true, nil
}

func (s *Store) OtherBranchesWithRunsSince(ctx context.Context, repositoryID int64, since time.Time, count int) ([]pipeline.Branch, error) {
	branches, err := s.otherBranchesWithRunsSince(ctx, repositoryID, since, count)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the branches of the repository %d: %w", repositoryID, err)
	}
	return branches, nil
}

func (s *Store) otherBranchesWithRunsSince(ctx context.Context, repositoryID int64, since time.Time, count int) ([]pipeline.Branch, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT newest_run_at, name FROM branches WHERE repository_id = ? AND default_branch = 0 AND newest_run_at >= ? ORDER BY newest_run_at DESC, name LIMIT ?`,
		repositoryID, s.timeText(since), count,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var branches []pipeline.Branch
	for rows.Next() {
		var branch pipeline.Branch
		var newestRunAt string
		if err := rows.Scan(&newestRunAt, &branch.Name); err != nil {
			return nil, err
		}
		if branch.NewestRunAt, err = s.timeOf(newestRunAt); err != nil {
			return nil, err
		}
		branches = append(branches, branch)
	}
	return branches, rows.Err()
}

func (s *Store) Branch(ctx context.Context, repositoryID int64, name string) (HeldBranch, bool, error) {
	var held HeldBranch
	err := s.db.QueryRowContext(ctx,
		`SELECT backfill_asked_at IS NOT NULL, backfill_finished_at IS NOT NULL FROM branches WHERE repository_id = ? AND name = ?`,
		repositoryID, name,
	).Scan(&held.ToBackfill, &held.Backfilled)
	if errors.Is(err, sql.ErrNoRows) {
		return HeldBranch{}, false, nil
	}
	if err != nil {
		return HeldBranch{}, false, fmt.Errorf("the server cannot read the branch %s of the repository %d: %w", name, repositoryID, err)
	}
	return held, true, nil
}

func (s *Store) MarkBranchToBackfill(ctx context.Context, repositoryID int64, branch string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE branches SET backfill_asked_at = ? WHERE repository_id = ? AND name = ? AND default_branch = 0`,
		s.timeText(time.Now()), repositoryID, branch,
	)
	if err != nil {
		return fmt.Errorf("the server cannot mark the branch %s of the repository %d to backfill: %w", branch, repositoryID, err)
	}
	return nil
}

func (s *Store) MarkWaitingBranchToBackfill(ctx context.Context, repositoryID int64, branch string) (marked bool, err error) {
	result, err := s.db.ExecContext(ctx,
		`UPDATE branches SET backfill_asked_at = ? WHERE repository_id = ? AND name = ? AND default_branch = 0 AND backfill_asked_at IS NOT NULL`,
		s.timeText(time.Now()), repositoryID, branch,
	)
	if err != nil {
		return false, fmt.Errorf("the server cannot mark the waiting branch %s of the repository %d to backfill: %w", branch, repositoryID, err)
	}
	count, _ := result.RowsAffected()
	return count > 0, nil
}

func (s *Store) BranchesToBackfill(ctx context.Context) ([]BranchToBackfill, error) {
	branches, err := s.branchesToBackfill(ctx)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the branches to backfill: %w", err)
	}
	return branches, nil
}

func (s *Store) branchesToBackfill(ctx context.Context) ([]BranchToBackfill, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT branches.name, repositories.id, repositories.installation_id, repositories.owner, repositories.name FROM branches
			JOIN repositories ON repositories.id = branches.repository_id
			WHERE branches.backfill_asked_at IS NOT NULL ORDER BY branches.backfill_asked_at, repositories.owner, repositories.name, branches.name`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var branches []BranchToBackfill
	for rows.Next() {
		var branch BranchToBackfill
		repository := &branch.Repository
		if err := rows.Scan(&branch.Branch, &repository.ID, &repository.InstallationID, &repository.Owner, &repository.Name); err != nil {
			return nil, err
		}
		branches = append(branches, branch)
	}
	return branches, rows.Err()
}

func (s *Store) KeepsPushesOf(ctx context.Context, repositoryID int64, branch string) (bool, error) {
	keeps, err := s.keepsPushesOf(ctx, s.db, repositoryID, branch)
	if err != nil {
		return false, fmt.Errorf("the server cannot read whether it keeps the pushes of the branch %s of the repository %d: %w", branch, repositoryID, err)
	}
	return keeps, nil
}

func (s *Store) keepsPushesOf(ctx context.Context, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, repositoryID int64, branch string) (bool, error) {
	var keeps bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE repository_id = ? AND name = ? AND `+branchKeepsPushes+`)`, repositoryID, branch).Scan(&keeps)
	return keeps, err
}

func (s *Store) BranchesToKeepPushesOf(ctx context.Context, repositoryID int64) ([]string, error) {
	branches, err := s.branchesToKeepPushesOf(ctx, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the branches of the repository %d whose pushes it keeps: %w", repositoryID, err)
	}
	return branches, nil
}

func (s *Store) branchesToKeepPushesOf(ctx context.Context, repositoryID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM branches WHERE repository_id = ? AND `+branchKeepsPushes+`
			ORDER BY newest_run_at DESC, name`,
		repositoryID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var branches []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		branches = append(branches, name)
	}
	return branches, rows.Err()
}

func (s *Store) MarkBranchBackfilled(ctx context.Context, repositoryID int64, branch string, startedAt time.Time, keptSHAs []string) error {
	shas, _ := json.Marshal(append([]string{}, keptSHAs...))
	var left error
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var branchHeld bool
		var held int
		err := conn.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM branches WHERE repository_id = ?1 AND name = ?2),
				(SELECT count(*) FROM branch_commits WHERE repository_id = ?1 AND branch = ?2 AND sha IN (SELECT value FROM json_each(?3)))`,
			repositoryID, branch, string(shas),
		).Scan(&branchHeld, &held)
		if err != nil {
			return err
		}
		if !branchHeld {
			left = fmt.Errorf("the store holds no branch %s of the repository %d, because %w", branch, repositoryID, ErrLeftTheStore)
			return nil
		}
		if held != len(keptSHAs) {
			left = fmt.Errorf("the store holds %d of the %d commits that the backfill of the branch %s of the repository %d kept, because %w", held, len(keptSHAs), branch, repositoryID, ErrLeftTheStore)
			return nil
		}
		_, err = conn.ExecContext(ctx,
			`UPDATE branches SET backfill_finished_at = ?, backfill_asked_at = CASE WHEN backfill_asked_at > ? THEN backfill_asked_at END WHERE repository_id = ? AND name = ?`,
			s.timeText(time.Now()), s.timeText(startedAt), repositoryID, branch,
		)
		return err
	})
	if left != nil {
		return left
	}
	if err != nil {
		return fmt.Errorf("the server cannot mark the branch %s of the repository %d backfilled: %w", branch, repositoryID, err)
	}
	return nil
}

func (s *Store) KeepOpenedCommit(ctx context.Context, repositoryID int64, commit pipeline.Commit) (kept bool, err error) {
	err = s.writeLocked(ctx, func(conn *sql.Conn) error {
		inserted, err := conn.ExecContext(ctx,
			`INSERT INTO commits (repository_id, sha, subject, author, committed_at, parents, on_default_branch) SELECT id, ?2, ?3, ?4, ?5, ?6, 0 FROM repositories WHERE id = ?1
				ON CONFLICT (repository_id, sha) DO NOTHING`,
			s.commitArgs(repositoryID, commit)...,
		)
		if err != nil {
			return err
		}
		if count, _ := inserted.RowsAffected(); count == 0 {
			return nil
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO opened_commits (repository_id, sha, opened_at) VALUES (?, ?, ?)`, repositoryID, commit.SHA, s.timeText(time.Now()))
		if err != nil {
			return err
		}
		for _, statement := range []statement{s.unneededCommitsOfTrimmedOpenedCommitsStatement(repositoryID), s.trimOpenedCommitsStatement(repositoryID)} {
			if _, err := conn.ExecContext(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		kept = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("the server cannot keep the opened commit %s of the repository %d: %w", commit.SHA, repositoryID, err)
	}
	return kept, nil
}

func (s *Store) OpenedCommitsToBackfill(ctx context.Context) ([]OpenedCommitToBackfill, error) {
	commits, err := s.openedCommitsToBackfill(ctx)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the opened commits to backfill: %w", err)
	}
	return commits, nil
}

func (s *Store) openedCommitsToBackfill(ctx context.Context) ([]OpenedCommitToBackfill, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT opened_commits.sha, repositories.id, repositories.installation_id, repositories.owner, repositories.name FROM opened_commits
			JOIN repositories ON repositories.id = opened_commits.repository_id
			WHERE opened_commits.backfill_finished_at IS NULL ORDER BY opened_commits.opened_at, opened_commits.rowid`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var commits []OpenedCommitToBackfill
	for rows.Next() {
		var commit OpenedCommitToBackfill
		repository := &commit.Repository
		if err := rows.Scan(&commit.SHA, &repository.ID, &repository.InstallationID, &repository.Owner, &repository.Name); err != nil {
			return nil, err
		}
		commits = append(commits, commit)
	}
	return commits, rows.Err()
}

func (s *Store) KeepOpenedCommitBackfill(ctx context.Context, repositoryID int64, sha string, runs []pipeline.Run, files github.WorkflowFiles) error {
	var left error
	err := s.writeLocked(ctx, func(conn *sql.Conn) error {
		var held bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM opened_commits WHERE repository_id = ? AND sha = ?)`, repositoryID, sha).Scan(&held); err != nil {
			return err
		}
		if !held {
			left = fmt.Errorf("the store holds no opened commit %s of the repository %d: %w", sha, repositoryID, ErrOpenedCommitLeftTheStore)
			return nil
		}
		if err := s.keepRuns(ctx, conn, repositoryID, sha, runs, files); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `UPDATE opened_commits SET backfill_finished_at = ? WHERE repository_id = ? AND sha = ?`, s.timeText(time.Now()), repositoryID, sha)
		return err
	})
	if left != nil {
		return left
	}
	if err != nil {
		return fmt.Errorf("the server cannot keep the runs of the opened commit %s of the repository %d: %w", sha, repositoryID, err)
	}
	return nil
}

func (s *Store) DeletePullRequest(ctx context.Context, repositoryID int64, number int) error {
	err := s.write(ctx, []statement{
		s.oldHeadCommitStatement(repositoryID, number, ""),
		{sql: `DELETE FROM pull_requests WHERE repository_id = ? AND number = ?`, args: []any{repositoryID, number}},
	})
	if err != nil {
		return fmt.Errorf("the server cannot delete the pull request #%d of the repository %d: %w", number, repositoryID, err)
	}
	return nil
}

func (s *Store) DeletePullRequestsExcept(ctx context.Context, repositoryID int64, numbers []int) error {
	kept, _ := json.Marshal(append([]int{}, numbers...))
	err := s.write(ctx, []statement{
		{
			sql:  `DELETE FROM pull_requests WHERE repository_id = ? AND number NOT IN (SELECT value FROM json_each(?))`,
			args: []any{repositoryID, string(kept)},
		},
		s.unneededCommitsStatement(repositoryID),
	})
	if err != nil {
		return fmt.Errorf("the server cannot delete the pull requests of the repository %d: %w", repositoryID, err)
	}
	return nil
}

func (s *Store) DeleteRunsCreatedBefore(ctx context.Context, before time.Time) (int64, error) {
	deleted, err := s.db.ExecContext(ctx,
		`DELETE FROM runs WHERE created_at < ?
			AND NOT EXISTS (SELECT 1 FROM deployments WHERE deployments.repository_id = runs.repository_id AND deployments.sha = runs.head_sha)`,
		s.timeText(before),
	)
	if err != nil {
		return 0, fmt.Errorf("the server cannot delete the runs created before %s: %w", s.timeText(before), err)
	}
	count, _ := deleted.RowsAffected()
	return count, nil
}

func (s *Store) DeleteDeliveriesReceivedBefore(ctx context.Context, before time.Time) (int64, error) {
	deleted, err := s.db.ExecContext(ctx, `DELETE FROM deliveries WHERE received_at < ?`, s.timeText(before))
	if err != nil {
		return 0, fmt.Errorf("the server cannot delete the deliveries received before %s: %w", s.timeText(before), err)
	}
	count, _ := deleted.RowsAffected()
	return count, nil
}

func (s *Store) repositories(ctx context.Context, db interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, query string) ([]github.Repository, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var repositories []github.Repository
	for rows.Next() {
		var repository github.Repository
		if err := rows.Scan(&repository.ID, &repository.InstallationID, &repository.Owner, &repository.Name); err != nil {
			return nil, err
		}
		repositories = append(repositories, repository)
	}
	return repositories, rows.Err()
}

func (s *Store) markWorked(ctx context.Context, deliveryID string, statements []statement) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
		}
	}
	marked, err := tx.ExecContext(ctx, `UPDATE deliveries SET worked_at = ? WHERE id = ? AND worked_at IS NULL`, s.timeText(time.Now()), deliveryID)
	if err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	if count, _ := marked.RowsAffected(); count != 1 {
		return fmt.Errorf("the store holds no delivery %s that is not worked", deliveryID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	return nil
}

func (s *Store) installationStatements(change github.InstallationChange) []statement {
	if change.Deleted {
		return []statement{
			{sql: `DELETE FROM repositories WHERE installation_id = ?`, args: []any{change.InstallationID}},
			s.deleteInstallationStatement(change.InstallationID),
		}
	}

	statements := []statement{s.installationStatement(change.InstallationID, change.Account)}
	for _, repository := range change.Added {
		statements = append(statements, s.repositoryStatement(change.InstallationID, repository))
	}
	for _, repository := range change.Removed {
		statements = append(statements, s.deleteRepositoryStatement(repository.ID))
	}
	return statements
}

func (s *Store) heldInstallations(ctx context.Context, conn *sql.Conn) (map[int64]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id, account FROM installations`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	accounts := map[int64]string{}
	for rows.Next() {
		var id int64
		var account string
		if err := rows.Scan(&id, &account); err != nil {
			return nil, err
		}
		accounts[id] = account
	}
	return accounts, rows.Err()
}

func (s *Store) listedInstallationsStatements(listed []github.Installation, heldAccounts map[int64]string, held []github.Repository) ([]statement, []github.InstallationChange) {
	changes := map[int64]*github.InstallationChange{}
	changeOf := func(installationID int64, account string) *github.InstallationChange {
		if changes[installationID] == nil {
			changes[installationID] = &github.InstallationChange{InstallationID: installationID, Account: account}
		}
		return changes[installationID]
	}
	heldByID := map[int64]github.Repository{}
	for _, repository := range held {
		heldByID[repository.ID] = repository
	}

	var statements []statement
	accounts := maps.Clone(heldAccounts)
	listedIDs := map[int64]bool{}
	listedRepositories := map[int64]github.Repository{}
	suspended := map[int64]bool{}
	for _, installation := range listed {
		listedIDs[installation.ID] = true
		if account, found := heldAccounts[installation.ID]; !found || account != installation.Account {
			statements = append(statements, s.installationStatement(installation.ID, installation.Account))
		}
		accounts[installation.ID] = installation.Account
		if installation.Suspended {
			suspended[installation.ID] = true
			continue
		}

		for _, repository := range installation.Repositories {
			listedRepositories[repository.ID] = repository
			before := heldByID[repository.ID]
			if before == repository {
				continue
			}
			statements = append(statements, s.repositoryStatement(installation.ID, repository))
			if before.InstallationID != repository.InstallationID {
				change := changeOf(installation.ID, installation.Account)
				change.Added = append(change.Added, repository)
			}
		}
	}

	for _, repository := range held {
		if now, found := listedRepositories[repository.ID]; found {
			if now.InstallationID != repository.InstallationID {
				change := changeOf(repository.InstallationID, accounts[repository.InstallationID])
				change.Removed = append(change.Removed, repository)
			}
			continue
		}
		if suspended[repository.InstallationID] {
			continue
		}
		statements = append(statements, s.deleteRepositoryStatement(repository.ID))
		change := changeOf(repository.InstallationID, accounts[repository.InstallationID])
		change.Removed = append(change.Removed, repository)
	}

	for id, account := range heldAccounts {
		if listedIDs[id] {
			continue
		}
		statements = append(statements, s.deleteInstallationStatement(id))
		changeOf(id, account).Deleted = true
	}

	var changed []github.InstallationChange
	for _, change := range changes {
		changed = append(changed, *change)
	}
	slices.SortFunc(changed, func(a, b github.InstallationChange) int { return cmp.Compare(a.InstallationID, b.InstallationID) })
	return statements, changed
}

func (s *Store) write(ctx context.Context, statements []statement) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) writeLocked(ctx context.Context, write func(conn *sql.Conn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	err = write(conn)
	if err == nil {
		_, err = conn.ExecContext(ctx, `COMMIT`)
	}
	if err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
	}
	return err
}

func (s *Store) runRank(run pipeline.Run) int {
	switch {
	case run.Status == "completed":
		return 2
	case run.Status == "in_progress", run.Status == "waiting" && run.State() == pipeline.InProgress:
		return 1
	default:
		return 0
	}
}

func (s *Store) jobRank(job pipeline.Job) int {
	switch job.Status {
	case "completed":
		return 2
	case "in_progress":
		return 1
	default:
		return 0
	}
}

func (s *Store) commitArgs(repositoryID int64, commit pipeline.Commit) []any {
	parents, _ := json.Marshal(append([]string{}, commit.Parents...))
	return []any{repositoryID, commit.SHA, commit.Subject, commit.Author, s.timeText(commit.CommittedAt), string(parents)}
}

func (s *Store) installationStatement(installationID int64, account string) statement {
	return statement{
		sql:  `INSERT INTO installations (id, account) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET account = excluded.account`,
		args: []any{installationID, account},
	}
}

func (s *Store) deleteInstallationStatement(installationID int64) statement {
	return statement{sql: `DELETE FROM installations WHERE id = ?`, args: []any{installationID}}
}

func (s *Store) repositoryStatement(installationID int64, repository github.Repository) statement {
	return statement{
		sql: `INSERT INTO repositories (id, installation_id, owner, name) VALUES (?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET installation_id = excluded.installation_id, owner = excluded.owner, name = excluded.name`,
		args: []any{repository.ID, installationID, repository.Owner, repository.Name},
	}
}

func (s *Store) deleteRepositoryStatement(repositoryID int64) statement {
	return statement{sql: `DELETE FROM repositories WHERE id = ?`, args: []any{repositoryID}}
}

func (s *Store) pullRequestStatement(repositoryID int64, pullRequest pipeline.PullRequest) statement {
	return statement{
		sql: `INSERT INTO pull_requests (repository_id, number, title, url, head_sha, merge_commit_sha) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (repository_id, number) DO UPDATE SET title = excluded.title, url = excluded.url, head_sha = excluded.head_sha, merge_commit_sha = excluded.merge_commit_sha`,
		args: []any{repositoryID, pullRequest.Number, pullRequest.Title, pullRequest.URL, pullRequest.HeadSHA, pullRequest.MergeCommitSHA},
	}
}

func (s *Store) oldHeadCommitStatement(repositoryID int64, number int, newHeadSHA string) statement {
	return statement{
		sql: `DELETE FROM commits WHERE repository_id = ?1 AND on_default_branch = 0 AND sha != ?3
			AND sha = (SELECT head_sha FROM pull_requests WHERE repository_id = ?1 AND number = ?2)
			AND sha NOT IN (SELECT head_sha FROM pull_requests WHERE repository_id = ?1 AND number != ?2)
			AND sha NOT IN (SELECT sha FROM deployments WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM branch_commits WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM opened_commits WHERE repository_id = ?1)`,
		args: []any{repositoryID, number, newHeadSHA},
	}
}

func (s *Store) unneededCommitsStatement(repositoryID int64) statement {
	return statement{
		sql: `DELETE FROM commits WHERE repository_id = ?1 AND on_default_branch = 0
			AND sha NOT IN (SELECT head_sha FROM pull_requests WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM deployments WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM branch_commits WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM opened_commits WHERE repository_id = ?1)`,
		args: []any{repositoryID},
	}
}

func (s *Store) unneededCommitsOfTrimmedDeploymentsStatement(repositoryID int64, environment string) statement {
	return statement{
		sql: `DELETE FROM commits WHERE repository_id = ?1 AND on_default_branch = 0
			AND sha IN (SELECT sha FROM deployments WHERE repository_id = ?1 AND id IN (` + trimmedDeployments + `))
			AND sha NOT IN (SELECT head_sha FROM pull_requests WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM deployments WHERE repository_id = ?1 AND id NOT IN (` + trimmedDeployments + `))
			AND sha NOT IN (SELECT sha FROM branch_commits WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM opened_commits WHERE repository_id = ?1)`,
		args: []any{repositoryID, environment},
	}
}

func (s *Store) unneededCommitsOfTrimmedOpenedCommitsStatement(repositoryID int64) statement {
	return statement{
		sql: `DELETE FROM commits WHERE repository_id = ?1 AND on_default_branch = 0
			AND sha IN (` + trimmedOpenedCommits + `)
			AND sha NOT IN (SELECT head_sha FROM pull_requests WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM deployments WHERE repository_id = ?1)
			AND sha NOT IN (SELECT sha FROM branch_commits WHERE repository_id = ?1)`,
		args: []any{repositoryID, maxOpenedCommits},
	}
}

func (s *Store) trimOpenedCommitsStatement(repositoryID int64) statement {
	return statement{
		sql:  `DELETE FROM opened_commits WHERE repository_id = ?1 AND sha IN (` + trimmedOpenedCommits + `)`,
		args: []any{repositoryID, maxOpenedCommits},
	}
}

func (s *Store) trimDeploymentsStatement(repositoryID int64, environment string) statement {
	return statement{
		sql:  `DELETE FROM deployments WHERE repository_id = ?1 AND id IN (` + trimmedDeployments + `)`,
		args: []any{repositoryID, environment},
	}
}

func (s *Store) timeText(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func (s *Store) timeOf(text string) (time.Time, error) {
	return time.Parse(timeLayout, text)
}

func (s *Store) rebuildOlderTables(ctx context.Context) error {
	return s.writeLocked(ctx, func(conn *sql.Conn) error { return s.rebuildOlderTablesIn(ctx, conn) })
}

func (s *Store) rebuildOlderTablesIn(ctx context.Context, conn *sql.Conn) error {
	var stored int
	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&stored); err != nil {
		return err
	}
	if stored > version {
		return fmt.Errorf("a newer server made its tables, of version %d, and this server knows the tables up to version %d", stored, version)
	}
	if stored == version {
		for _, index := range indexesOfThisVersion {
			if _, err := conn.ExecContext(ctx, index); err != nil {
				return err
			}
		}
		return nil
	}

	var statements []string
	for _, table := range backfillTables {
		statements = append(statements, `DROP TABLE IF EXISTS `+table)
	}
	statements = append(statements, schema...)
	statements = append(statements, fmt.Sprintf(`PRAGMA user_version = %d`, version))
	for _, statement := range statements {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

type statement struct {
	sql  string
	args []any
}
