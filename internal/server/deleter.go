package server

import (
	"context"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/store"
)

const deliveriesKeptFor = 14 * 24 * time.Hour

type deleter struct {
	config Config
	store  *store.Store
}

func newDeleter(config Config, store *store.Store) *deleter {
	return &deleter{config: config, store: store}
}

func (d *deleter) deleteOld(ctx context.Context) {
	now := time.Now()
	runs, err := d.store.DeleteRunsCreatedBefore(ctx, d.config.oldestRunToKeep(now))
	if err != nil {
		d.logError(ctx, err)
		return
	}
	deliveries, err := d.store.DeleteDeliveriesReceivedBefore(ctx, now.Add(-deliveriesKeptFor))
	if err != nil {
		d.logError(ctx, err)
		return
	}
	d.config.Log.Info("the server deleted old runs and deliveries", "runs", runs, "deliveries", deliveries)
}

func (d *deleter) logError(ctx context.Context, err error) {
	if ctx.Err() == nil {
		d.config.Log.Error("the server cannot delete old runs and deliveries, and tries again within an hour", "error", err)
	}
}
