package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	commitsToBackfill   = 50
	backfillCallTimeout = 30 * time.Second
)

type backfiller struct {
	config     Config
	setup      *setup
	store      *store.Store
	httpClient http.Client
}

func newBackfiller(config Config, setup *setup, store *store.Store) *backfiller {
	httpClient := *config.HTTPClient
	httpClient.Timeout = backfillCallTimeout
	return &backfiller{config: config, setup: setup, store: store, httpClient: httpClient}
}

func (b *backfiller) backfillEach(ctx context.Context) {
	app, ended := b.setup.gitHubApp()
	if !ended {
		return
	}

	repositories, err := b.store.RepositoriesToBackfill(ctx)
	if err != nil {
		if ctx.Err() == nil {
			b.config.Log.Error("the server cannot read the repositories to backfill, and tries again within an hour", "error", err)
		}
		return
	}
	for _, repository := range repositories {
		b.backfill(ctx, app, repository)
	}
}

func (b *backfiller) backfill(ctx context.Context, app github.App, repository github.Repository) {
	commits, runs, err := b.keep(ctx, app, repository)
	if ctx.Err() != nil {
		return
	}
	if err != nil && b.leftTheStore(ctx, repository) {
		b.config.Log.Info("the backfill of a repository ended, because the repository left the store", "repository", repository.FullName())
		return
	}
	if err != nil {
		b.config.Log.Warn("the backfill of a repository stopped, and starts again within an hour", "repository", repository.FullName(), "commits", commits, "runs", runs, "error", err)
		return
	}
	b.config.Log.Info("the backfill of a repository finished", "repository", repository.FullName(), "commits", commits, "runs", runs)
}

func (b *backfiller) keep(ctx context.Context, app github.App, repository github.Repository) (int, int, error) {
	client, err := app.Client(&b.httpClient, repository)
	if err != nil {
		return 0, 0, err
	}
	branch, err := client.DefaultBranch(ctx)
	if err != nil {
		return 0, 0, err
	}
	commits, err := client.Commits(ctx, branch, commitsToBackfill)
	if err != nil {
		return 0, 0, err
	}

	oldestKept := b.config.oldestRunToKeep(time.Now())
	var keptSHAs []string
	keptRuns := 0
	for _, commit := range commits {
		runs, err := client.Runs(ctx, commit.SHA, oldestKept)
		if err != nil {
			return len(keptSHAs), keptRuns, err
		}
		if err := b.store.KeepCommit(ctx, repository.ID, commit, runs); err != nil {
			return len(keptSHAs), keptRuns, err
		}
		keptSHAs = append(keptSHAs, commit.SHA)
		keptRuns += len(runs)
	}
	return len(keptSHAs), keptRuns, b.store.MarkBackfilled(ctx, repository.ID, keptSHAs)
}

func (b *backfiller) leftTheStore(ctx context.Context, repository github.Repository) bool {
	repositories, err := b.store.Repositories(ctx)
	return err == nil && !slices.ContainsFunc(repositories, func(held github.Repository) bool { return held.ID == repository.ID })
}
