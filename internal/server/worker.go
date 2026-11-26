package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	firstWait   = time.Second
	longestWait = time.Minute
)

type worker struct {
	config       Config
	setup        *setup
	store        *store.Store
	httpClient   http.Client
	clients      map[github.Repository]*github.Client
	signals      chan struct{}
	backfiller   *backfiller
	backfillLoop *schedule.Loop
}

func newWorker(config Config, setup *setup, store *store.Store, backfiller *backfiller, backfillLoop *schedule.Loop) *worker {
	httpClient := *config.HTTPClient
	httpClient.Timeout = gitHubCallTimeout
	return &worker{
		config:       config,
		setup:        setup,
		store:        store,
		httpClient:   httpClient,
		clients:      map[github.Repository]*github.Client{},
		signals:      make(chan struct{}, 1),
		backfiller:   backfiller,
		backfillLoop: backfillLoop,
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

	mustReadJobs, err := w.mustReadJobs(ctx, change)
	if err != nil {
		return err
	}
	run := change.Run
	var files github.WorkflowFiles
	if mustReadJobs {
		if run, files, err = w.runWithJobs(ctx, deliveryID, change); err != nil {
			return err
		}
	}
	if err := w.store.KeepRun(ctx, change.Repository.ID, change.HeadSHA, run, files); err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) mustReadJobs(ctx context.Context, change github.RunChange) (bool, error) {
	_, commitHeld, err := w.store.Commit(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return false, err
	}
	if !commitHeld {
		return false, nil
	}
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

func (w *worker) runWithJobs(ctx context.Context, deliveryID string, change github.RunChange) (pipeline.Run, github.WorkflowFiles, error) {
	files, err := w.store.WorkflowFiles(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return pipeline.Run{}, nil, err
	}
	run, read, readErr := w.readJobsAndFile(ctx, change, files)
	if ctx.Err() != nil {
		return pipeline.Run{}, nil, ctx.Err()
	}
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the jobs or the workflow file of a run from GitHub, keeps the run as the delivery gives it, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
		if err := w.backfiller.markToBackfill(ctx, change.Repository.ID); err != nil {
			return pipeline.Run{}, nil, err
		}
		w.backfillLoop.Signal()
		return change.Run, files, nil
	}
	maps.Copy(files, read)
	return run, files, nil
}

func (w *worker) readJobsAndFile(ctx context.Context, change github.RunChange, held github.WorkflowFiles) (pipeline.Run, github.WorkflowFiles, error) {
	client, err := w.client(change.Repository)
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

func (w *worker) client(repository github.Repository) (*github.Client, error) {
	if client, found := w.clients[repository]; found {
		return client, nil
	}
	app, ended := w.setup.gitHubApp()
	if !ended {
		return nil, errors.New("the setup of the GitHub App has not ended")
	}
	client, err := app.Client(&w.httpClient, repository)
	if err != nil {
		return nil, err
	}
	w.clients[repository] = client
	return client, nil
}

func (w *worker) keepJob(ctx context.Context, deliveryID string, change github.JobChange) error {
	if err := w.store.KeepJob(ctx, change.RunID, change.RunAttempt, change.Job); err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepInstallationChange(ctx context.Context, deliveryID string, change github.InstallationChange) error {
	if err := w.store.MarkWorkedWith(ctx, deliveryID, change); err != nil {
		return err
	}
	w.backfillLoop.Signal()
	w.config.Log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	return nil
}
