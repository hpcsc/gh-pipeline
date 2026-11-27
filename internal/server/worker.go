package server

import (
	"context"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	firstWait   = time.Second
	longestWait = time.Minute
)

type worker struct {
	config     Config
	store      *store.Store
	clients    *clients
	signals    chan struct{}
	backfiller *backfiller
	updates    *updates
}

func newWorker(config Config, setup *setup, store *store.Store, backfiller *backfiller, updates *updates) *worker {
	return &worker{
		config:     config,
		store:      store,
		clients:    newClients(config, setup),
		signals:    make(chan struct{}, 1),
		backfiller: backfiller,
		updates:    updates,
	}
}

func (w *worker) signal() {
	select {
	case w.signals <- struct{}{}:
	default:
	}
}

func (w *worker) run(ctx context.Context) {
	var wait time.Duration
	for {
		var waitEnds <-chan time.Time
		worked, err := w.workDeliveries(ctx)
		if worked {
			wait = 0
		}
		if err != nil && ctx.Err() == nil {
			wait = min(max(2*wait, firstWait), longestWait)
			w.config.Log.Error("the worker cannot work a delivery, and tries again", "after", wait, "error", err)
			waitEnds = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-w.signals:
		case <-waitEnds:
		}
	}
}

func (w *worker) workDeliveries(ctx context.Context) (bool, error) {
	worked := false
	for {
		delivery, found, err := w.store.DeliveryToWork(ctx)
		if err != nil || !found {
			return worked, err
		}
		if err := w.work(ctx, delivery); err != nil {
			return worked, err
		}
		worked = true
	}
}

func (w *worker) work(ctx context.Context, delivery github.Delivery) error {
	runChange, found, err := github.ReadRunChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepRun(ctx, delivery.ID, runChange)
	}

	jobChange, found, err := github.ReadJobChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepJob(ctx, delivery.ID, jobChange)
	}

	pushChange, found, err := github.ReadPushChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepPush(ctx, delivery.ID, pushChange)
	}

	pullRequestChange, found, err := github.ReadPullRequestChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepPullRequest(ctx, delivery.ID, pullRequestChange)
	}

	installationChange, found, err := github.ReadInstallationChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepInstallationChange(ctx, delivery.ID, installationChange)
	}
	return w.store.MarkWorked(ctx, delivery.ID)
}

func (w *worker) skipUnreadable(ctx context.Context, deliveryID string, err error) error {
	w.config.Log.Warn("the worker cannot read a delivery, and counts it as worked", "error", err)
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepRun(ctx context.Context, deliveryID string, change github.RunChange) error {
	if change.Run.CreatedAt.Before(w.config.oldestRunToKeep(time.Now())) {
		return w.store.MarkWorked(ctx, deliveryID)
	}
	_, commitHeld, err := w.store.Commit(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return err
	}
	if !commitHeld {
		return w.store.MarkWorked(ctx, deliveryID)
	}

	mustReadFromGitHub, err := w.mustReadFromGitHub(ctx, change)
	if err != nil {
		return err
	}
	run := change.Run
	var files github.WorkflowFiles
	if mustReadFromGitHub {
		held, err := w.store.WorkflowFiles(ctx, change.Repository.ID, change.HeadSHA)
		if err != nil {
			return err
		}
		withJobs, read, readErr := w.readFromGitHub(ctx, change, held)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if readErr != nil {
			w.config.Log.Warn("the worker cannot read the jobs or the workflow file of a run from GitHub, keeps the run as the delivery gives it, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
			if err := w.backfiller.markToBackfill(ctx, change.Repository.ID); err != nil {
				return err
			}
		} else {
			run, files = withJobs, read
		}
	}
	if err := w.store.KeepRun(ctx, change.Repository.ID, change.HeadSHA, run, files); err != nil {
		return err
	}
	w.updates.send(change.Repository.ID)
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) mustReadFromGitHub(ctx context.Context, change github.RunChange) (bool, error) {
	runs, err := w.store.Runs(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return false, err
	}
	for _, held := range runs {
		if held.ID == change.Run.ID {
			return held.Attempt < change.Run.Attempt, nil
		}
	}
	return true, nil
}

func (w *worker) readFromGitHub(ctx context.Context, change github.RunChange, held github.WorkflowFiles) (pipeline.Run, github.WorkflowFiles, error) {
	client, err := w.clients.forRepository(change.Repository)
	if err != nil {
		return pipeline.Run{}, nil, err
	}
	run := change.Run
	if run.Jobs, err = client.Jobs(ctx, run.ID); err != nil {
		return pipeline.Run{}, nil, err
	}
	if _, found := held[run.WorkflowPath]; found {
		return run, nil, nil
	}
	read, err := client.WorkflowFiles(ctx, change.HeadSHA, []string{run.WorkflowPath})
	if err != nil {
		return pipeline.Run{}, nil, err
	}
	return run, read, nil
}

func (w *worker) keepJob(ctx context.Context, deliveryID string, change github.JobChange) error {
	repositoryID, runHeld, err := w.store.KeepJob(ctx, change.RunID, change.RunAttempt, change.Job)
	if err != nil {
		return err
	}
	if runHeld {
		w.updates.send(repositoryID)
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepPush(ctx context.Context, deliveryID string, change github.PushChange) error {
	repositoryHeld, err := w.store.HoldsRepository(ctx, change.Repository.ID)
	if err != nil {
		return err
	}
	if !repositoryHeld {
		return w.store.MarkWorked(ctx, deliveryID)
	}
	_, newestHeld, err := w.store.Commit(ctx, change.Repository.ID, change.After)
	if err != nil {
		return err
	}

	var commits []pipeline.Commit
	var newestRuns []pipeline.Run
	var newestFiles github.WorkflowFiles
	client, readErr := w.clients.forRepository(change.Repository)
	if readErr == nil {
		commits, readErr = client.CommitsOfPush(ctx, change.Before, change.After)
	}
	if len(commits) > 0 && !newestHeld {
		newestRuns, newestFiles, readErr = w.readRunsOf(ctx, client, change.After)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
		if err := w.backfiller.markToBackfill(ctx, change.Repository.ID); err != nil {
			return err
		}
		return w.store.MarkWorked(ctx, deliveryID)
	}
	for _, commit := range commits {
		var runs []pipeline.Run
		var files github.WorkflowFiles
		if commit.SHA == change.After {
			runs, files = newestRuns, newestFiles
		}
		if err := w.store.KeepCommit(ctx, change.Repository.ID, commit, runs, files); err != nil {
			return err
		}
	}
	if len(commits) > 0 {
		w.updates.send(change.Repository.ID)
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) readRunsOf(ctx context.Context, client *github.Client, sha string) ([]pipeline.Run, github.WorkflowFiles, error) {
	runs, err := client.Runs(ctx, sha, w.config.oldestRunToKeep(time.Now()))
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, err := client.WorkflowFiles(ctx, sha, paths)
	if err != nil {
		return nil, nil, err
	}
	return runs, files, nil
}

func (w *worker) keepPullRequest(ctx context.Context, deliveryID string, change github.PullRequestChange) error {
	repositoryHeld, err := w.store.HoldsRepository(ctx, change.Repository.ID)
	if err != nil {
		return err
	}
	switch {
	case !repositoryHeld:
		return w.store.MarkWorked(ctx, deliveryID)
	case change.Closed:
		return w.closePullRequest(ctx, deliveryID, change)
	default:
		return w.keepOpenPullRequest(ctx, deliveryID, change)
	}
}

func (w *worker) keepOpenPullRequest(ctx context.Context, deliveryID string, change github.PullRequestChange) error {
	held, headHeld, err := w.store.Commit(ctx, change.Repository.ID, change.PullRequest.HeadSHA)
	if err != nil {
		return err
	}

	head := held.Commit
	var runs []pipeline.Run
	var files github.WorkflowFiles
	if !headHeld {
		var readErr error
		head, runs, files, readErr = w.readHeadCommit(ctx, change)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if readErr != nil {
			w.config.Log.Warn("the worker cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
			if err := w.backfiller.markToBackfill(ctx, change.Repository.ID); err != nil {
				return err
			}
			return w.store.MarkWorked(ctx, deliveryID)
		}
	}
	err = w.backfiller.writeDelivered(change.Repository.ID, change.PullRequest.Number, func() error {
		return w.store.KeepOpenPullRequest(ctx, change.Repository.ID, change.PullRequest, head, runs, files)
	})
	if err != nil {
		return err
	}
	w.updates.send(change.Repository.ID)
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) closePullRequest(ctx context.Context, deliveryID string, change github.PullRequestChange) error {
	err := w.backfiller.writeDelivered(change.Repository.ID, change.PullRequest.Number, func() error {
		if change.PullRequest.Merged() {
			return w.store.KeepMergedPullRequests(ctx, change.Repository.ID, []pipeline.PullRequest{change.PullRequest})
		}
		return w.store.DeletePullRequest(ctx, change.Repository.ID, change.PullRequest.Number)
	})
	if err != nil {
		return err
	}
	w.updates.send(change.Repository.ID)
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) readHeadCommit(ctx context.Context, change github.PullRequestChange) (pipeline.Commit, []pipeline.Run, github.WorkflowFiles, error) {
	client, err := w.clients.forRepository(change.Repository)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	head, err := client.Commit(ctx, change.PullRequest.HeadSHA)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	runs, files, err := w.readRunsOf(ctx, client, change.PullRequest.HeadSHA)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	return head, runs, files, nil
}

func (w *worker) keepInstallationChange(ctx context.Context, deliveryID string, change github.InstallationChange) error {
	if err := w.store.MarkWorkedWith(ctx, deliveryID, change); err != nil {
		return err
	}
	w.backfiller.signal()
	w.config.Log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	return nil
}
