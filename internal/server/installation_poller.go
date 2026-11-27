package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const installationsPollEvery = time.Minute

type installationPoller struct {
	config        Config
	setup         *setup
	store         *store.Store
	backfiller    *backfiller
	httpClient    http.Client
	installations *github.Installations
}

func newInstallationPoller(config Config, setup *setup, store *store.Store, backfiller *backfiller) *installationPoller {
	httpClient := *config.HTTPClient
	httpClient.Timeout = gitHubCallTimeout
	return &installationPoller{config: config, setup: setup, store: store, backfiller: backfiller, httpClient: httpClient}
}

func (p *installationPoller) poll(ctx context.Context) {
	app, ended := p.setup.gitHubApp()
	if !ended {
		return
	}
	if p.installations == nil {
		installations, err := app.Installations(&p.httpClient)
		if err != nil {
			p.logCannotRead(ctx, err)
			return
		}
		p.installations = installations
	}

	listed, err := p.installations.List(ctx)
	if err != nil {
		p.logCannotRead(ctx, err)
		return
	}
	changes, err := p.store.ReplaceInstallations(ctx, listed)
	if err != nil {
		if ctx.Err() == nil {
			p.config.Log.Error("the server cannot keep the installations of the App, and tries again within a minute", "error", err)
		}
		return
	}

	for _, change := range changes {
		p.config.Log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	}
	if slices.ContainsFunc(changes, func(change github.InstallationChange) bool { return len(change.Added) > 0 }) {
		p.backfiller.signal()
	}
}

func (p *installationPoller) logCannotRead(ctx context.Context, err error) {
	if ctx.Err() == nil {
		p.config.Log.Warn("the server cannot read the installations of the App, and tries again within a minute", "error", err)
	}
}
