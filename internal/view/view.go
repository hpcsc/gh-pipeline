package view

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	UpdatesRoute = "GET /repositories/{owner}/{name}/updates"
	AssetsPath   = "/assets/"
)

type Config struct {
	Log                  *slog.Logger
	Store                *store.Store
	Viewers              Viewers
	Updates              *Updates
	LinksFrom            *url.URL
	GitHubHost           string
	ContentPolicy        string
	CommitsShown         int
	BranchSelectorPeriod time.Duration
	OldestRunToKeep      func(now time.Time) time.Time
	MarkBranchToBackfill func(ctx context.Context, repositoryID int64, branch string) error
	InstallAddress       func() string
}

func (c Config) policyWithScripts() string {
	return c.ContentPolicy + "; script-src 'self'; connect-src 'self'"
}

func Handle(routes *http.ServeMux, config Config) {
	assets := newAssets()
	routes.HandleFunc("GET "+AssetsPath, assets.serve)
	commitsView := newCommitsView(config, assets)
	routes.HandleFunc("GET /{$}", newRepositoriesView(config, commitsView).show)
	routes.HandleFunc("GET /repositories/{owner}/{name}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}/runs/{run}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}/jobs/{job}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/environments", newEnvironmentsView(config, assets, commitsView).show)
	routes.HandleFunc(UpdatesRoute, config.Updates.serve)
}
