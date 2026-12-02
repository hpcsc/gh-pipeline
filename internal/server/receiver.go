package server

import (
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const gitHubMaxPayload = 25 << 20

type receiver struct {
	setup            *setup
	store            *store.Store
	worker           *worker
	log              *slog.Logger
	failedDeliveries atomic.Int64
}

func newReceiver(setup *setup, store *store.Store, worker *worker, log *slog.Logger) *receiver {
	return &receiver{setup: setup, store: store, worker: worker, log: log}
}

func (rc *receiver) receive(w http.ResponseWriter, r *http.Request) {
	receivedAt := time.Now()
	app, ended := rc.setup.gitHubApp()
	if !ended {
		rc.log.Warn("the board refuses a request to /webhooks, because its setup has not ended")
		http.Error(w, "The setup of the board has not ended, so the board has no webhook secret to check the request with.", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, gitHubMaxPayload)
	delivery, err := github.ReadDelivery(r, app.WebhookSecret)
	if err != nil {
		rc.failedDeliveries.Add(1)
		rc.log.Warn("the board refuses a request to /webhooks", "error", err)
		rc.refuse(w, err)
		return
	}

	if err := rc.store.KeepDelivery(r.Context(), delivery, receivedAt); err != nil {
		rc.failedDeliveries.Add(1)
		rc.log.Error("the board cannot keep a delivery", "error", err)
		http.Error(w, "The server cannot keep the delivery.", http.StatusInternalServerError)
		return
	}
	rc.worker.signal()
	w.WriteHeader(http.StatusAccepted)
}

func (rc *receiver) failedDeliveryCount() int {
	return int(rc.failedDeliveries.Load())
}

func (rc *receiver) refuse(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, github.ErrNoValidSignature):
		http.Error(w, "The request has no valid signature of the webhook secret of the App.", http.StatusUnauthorized)
	case errors.As(err, &tooLarge):
		http.Error(w, "The payload is above 25 MB.", http.StatusRequestEntityTooLarge)
	default:
		http.Error(w, err.Error()+".", http.StatusBadRequest)
	}
}
