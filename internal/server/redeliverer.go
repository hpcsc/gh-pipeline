package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	redeliveryEvery     = 10 * time.Minute
	gitHubKeepsTriesFor = 3 * 24 * time.Hour
	passOverlap         = time.Minute
	redeliveriesOfAPass = 100
)

type redeliverer struct {
	config     Config
	setup      *setup
	store      *store.Store
	httpClient http.Client
	readSince  time.Time
}

func newRedeliverer(config Config, setup *setup, store *store.Store) *redeliverer {
	httpClient := *config.HTTPClient
	httpClient.Timeout = gitHubCallTimeout
	return &redeliverer{config: config, setup: setup, store: store, httpClient: httpClient}
}

func (r *redeliverer) redeliverFailed(ctx context.Context) {
	app, ended := r.setup.gitHubApp()
	if !ended {
		return
	}

	start := time.Now()
	since := r.readSince
	if since.IsZero() {
		since = start.Add(-gitHubKeepsTriesFor)
	}
	webhook, err := app.Webhook(&r.httpClient)
	if err != nil {
		r.logCannotAsk(ctx, err, 0)
		return
	}
	failed, err := webhook.FailedDeliveries(ctx, since)
	if err != nil {
		r.logCannotAsk(ctx, err, 0)
		return
	}

	notHeld, err := r.notHeld(ctx, failed)
	if err != nil {
		if ctx.Err() == nil {
			r.config.Log.Error("the server cannot check which failed deliveries the store holds, and tries again within 10 minutes", "error", err)
		}
		return
	}
	toAsk := notHeld[:min(len(notHeld), redeliveriesOfAPass)]
	asked := 0
	for _, delivery := range toAsk {
		err := webhook.Redeliver(ctx, delivery)
		if errors.Is(err, github.ErrCannotRedeliver) {
			r.config.Log.Warn("GitHub cannot send a failed delivery again", "delivery", delivery.ID, "error", err)
			continue
		}
		if err != nil {
			r.logCannotAsk(ctx, err, asked)
			return
		}
		asked++
	}
	if asked > 0 {
		r.config.Log.Info("the server asked GitHub to send failed deliveries again", "deliveries", asked)
	}
	leftForTheNextPass := notHeld[len(toAsk):]
	if len(leftForTheNextPass) > 0 {
		r.readSince = leftForTheNextPass[0].FailedAt
	} else {
		r.readSince = start.Add(-passOverlap)
	}
}

func (r *redeliverer) notHeld(ctx context.Context, failed []github.FailedDelivery) ([]github.FailedDelivery, error) {
	var notHeld []github.FailedDelivery
	for _, delivery := range failed {
		held, err := r.store.HoldsDelivery(ctx, delivery.ID)
		if err != nil {
			return nil, err
		}
		if !held {
			notHeld = append(notHeld, delivery)
		}
	}
	return notHeld, nil
}

func (r *redeliverer) logCannotAsk(ctx context.Context, err error, asked int) {
	if ctx.Err() == nil {
		r.config.Log.Warn("the server cannot ask GitHub to send failed deliveries again, and tries again within 10 minutes", "deliveries", asked, "error", err)
	}
}
