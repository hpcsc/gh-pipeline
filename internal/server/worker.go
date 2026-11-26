package server

import (
	"context"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	firstWait   = time.Second
	longestWait = time.Minute
)

type worker struct {
	config       Config
	store        *store.Store
	signals      chan struct{}
	backfillLoop *schedule.Loop
}

func newWorker(config Config, store *store.Store, backfillLoop *schedule.Loop) *worker {
	return &worker{config: config, store: store, signals: make(chan struct{}, 1), backfillLoop: backfillLoop}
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
	if !change.Run.CreatedAt.Before(w.config.oldestRunToKeep(time.Now())) {
		if err := w.store.KeepRun(ctx, change.Repository.ID, change.HeadSHA, change.Run, nil); err != nil {
			return err
		}
	}
	return w.store.MarkWorked(ctx, deliveryID)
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
