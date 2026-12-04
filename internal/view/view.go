package view

import (
	"context"
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

//go:embed templates/bar.html
var barHTML string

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
	KeepOpenedCommit     func(ctx context.Context, repositoryID int64, commit pipeline.Commit) error
	CommitsBehind        func(ctx context.Context, repository github.Repository, base, head string) (pipeline.CommitsBehind, error)
	FindCommit           func(ctx context.Context, repository github.Repository, input string) (pipeline.Commit, error)
	InstallAddress       func() string
	ReadProblem          func() (github.ReadProblem, bool)
}

func (c Config) policyWithScripts() string {
	return c.ContentPolicy + "; script-src 'self'; connect-src 'self'"
}

func pagesOf(name, page string) *template.Template {
	return template.Must(template.Must(template.New(name).Funcs(template.FuncMap{"asset": AssetPath}).Parse(page)).Parse(barHTML))
}

func Handle(routes *http.ServeMux, config Config) {
	routes.HandleFunc("GET "+AssetsPath, bundle.serve)
	commitsView := newCommitsView(config, bundle)
	routes.HandleFunc("GET /{$}", newRepositoriesView(config, commitsView).show)
	routes.HandleFunc("GET /repositories/{owner}/{name}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}/runs/{run}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}/jobs/{job}", commitsView.show)
	routes.HandleFunc("GET /repositories/{owner}/{name}/environments", newEnvironmentsView(config, bundle, commitsView).show)
	routes.HandleFunc(UpdatesRoute, config.Updates.serve)
}
