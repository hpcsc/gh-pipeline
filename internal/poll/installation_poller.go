package poll

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const InstallationsEvery = time.Minute

type InstallationPoller struct {
	log            *slog.Logger
	gitHubApp      func() (github.App, bool)
	store          *store.Store
	httpClient     *http.Client
	signalBackfill func()
	installations  *github.Installations
}

func NewInstallationPoller(log *slog.Logger, gitHubApp func() (github.App, bool), store *store.Store, httpClient *http.Client, signalBackfill func()) *InstallationPoller {
	return &InstallationPoller{log: log, gitHubApp: gitHubApp, store: store, httpClient: httpClient, signalBackfill: signalBackfill}
}

func (p *InstallationPoller) Poll(ctx context.Context) {
	app, ended := p.gitHubApp()
	if !ended {
		return
	}
	if p.installations == nil {
		installations, err := app.Installations(p.httpClient)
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
			p.log.Error("the server cannot keep the installations of the App, and tries again within a minute", "error", err)
		}
		return
	}

	for _, change := range changes {
		p.log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	}
	if slices.ContainsFunc(changes, func(change github.InstallationChange) bool { return len(change.Added) > 0 }) {
		p.signalBackfill()
	}
}

func (p *InstallationPoller) logCannotRead(ctx context.Context, err error) {
	if ctx.Err() == nil {
		p.log.Warn("the server cannot read the installations of the App, and tries again within a minute", "error", err)
	}
}
