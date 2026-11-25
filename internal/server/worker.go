package server

import (
	"context"
	"log/slog"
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
	store        *store.Store
	log          *slog.Logger
	signals      chan struct{}
	backfillLoop *schedule.Loop
}

func newWorker(store *store.Store, log *slog.Logger, backfillLoop *schedule.Loop) *worker {
	return &worker{store: store, log: log, signals: make(chan struct{}, 1), backfillLoop: backfillLoop}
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
			w.log.Error("the worker cannot work a delivery, and tries again", "after", wait, "error", err)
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
	change, found, err := github.ReadInstallationChange(delivery)
	if err != nil {
		w.log.Warn("the worker cannot read a delivery, and counts it as worked", "error", err)
		return w.store.MarkWorked(ctx, delivery.ID)
	}
	if !found {
		return w.store.MarkWorked(ctx, delivery.ID)
	}

	if err := w.store.MarkWorkedWith(ctx, delivery.ID, change); err != nil {
		return err
	}
	w.backfillLoop.Signal()
	w.log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	return nil
}
