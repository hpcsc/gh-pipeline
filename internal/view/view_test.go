//go:build unit

package view_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/view"
	"github.com/stretchr/testify/require"
)

var payments = github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}

type fakeViewers struct {
	mu           sync.Mutex
	header       view.ViewerHeader
	repositories view.RepositoryList
	message      string
	answers      bool
	ended        bool
}

func viewersOf(repositories ...github.Repository) *fakeViewers {
	return &fakeViewers{repositories: repositories}
}

func (f *fakeViewers) HeaderOf(*http.Request) view.ViewerHeader {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.header
}

func (f *fakeViewers) ListOrAskToSignIn(w http.ResponseWriter, r *http.Request) (view.RepositoryList, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answers {
		w.Header().Set("Location", "/signin")
		w.WriteHeader(http.StatusSeeOther)
		_, _ = io.WriteString(w, "asked to sign in")
		return nil, "", true
	}
	return f.repositories, f.message, false
}

func (f *fakeViewers) ListOrRefuse(w http.ResponseWriter, r *http.Request) (view.RepositoryList, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answers {
		http.Error(w, "Sign in to the board with GitHub first.", http.StatusUnauthorized)
		return nil, "", true
	}
	return f.repositories, f.message, false
}

func (f *fakeViewers) CanRead(r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, found := f.repositories.NamedBy(r)
	return found && !f.ended
}

func (f *fakeViewers) list(repositories ...github.Repository) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repositories = repositories
}

func (f *fakeViewers) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = true
}

type pages struct {
	routes  *http.ServeMux
	viewers *fakeViewers
	updates *view.Updates
	log     *runningLog

	mu          sync.Mutex
	marked      []string
	askedToKeep []pipeline.Commit
}

func newPages(t *testing.T, dataFolder string, viewers *fakeViewers, changes ...func(*view.Config)) *pages {
	opened := storeIn(t, dataFolder)
	p := &pages{routes: http.NewServeMux(), viewers: viewers, updates: view.NewUpdates(viewers), log: &runningLog{}}
	config := view.Config{
		Log:                  slog.New(slog.NewTextHandler(p.log, nil)),
		Store:                opened,
		Viewers:              viewers,
		Updates:              p.updates,
		LinksFrom:            &url.URL{Scheme: "https", Host: "board.example.com"},
		GitHubHost:           "github.com",
		ContentPolicy:        "default-src 'none'; style-src 'self' 'unsafe-inline'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'",
		CommitsShown:         50,
		BranchSelectorPeriod: 30 * 24 * time.Hour,
		OldestRunToKeep:      func(now time.Time) time.Time { return now.Add(-90 * 24 * time.Hour) },
		MarkBranchToBackfill: func(ctx context.Context, repositoryID int64, branch string) error {
			p.mu.Lock()
			p.marked = append(p.marked, branch)
			p.mu.Unlock()
			return opened.MarkBranchToBackfill(ctx, repositoryID, branch)
		},
		KeepOpenedCommit: func(ctx context.Context, repositoryID int64, commit pipeline.Commit) error {
			p.mu.Lock()
			p.askedToKeep = append(p.askedToKeep, commit)
			p.mu.Unlock()
			_, err := opened.KeepOpenedCommit(ctx, repositoryID, commit)
			return err
		},
	}
	for _, change := range changes {
		change(&config)
	}
	view.Handle(p.routes, config)
	return p
}

func pagesOfPayments(t *testing.T, dataFolder string) *pages {
	installRepositories(t, storeIn(t, dataFolder), payments)
	return newPages(t, dataFolder, viewersOf(payments))
}

func (p *pages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.routes.ServeHTTP(w, r)
}

func (p *pages) markedBranches() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.marked...)
}

func (p *pages) commitsAskedToKeep() []pipeline.Commit {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pipeline.Commit{}, p.askedToKeep...)
}

func inLocalMode(config *view.Config) {
	config.LinksFrom = &url.URL{Path: "/"}
	config.InstallAddress = nil
}

func stylesheetOf(t *testing.T, pages http.Handler, page string) string {
	link := regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)">`).FindStringSubmatch(page)
	require.NotNil(t, link, "the page links no stylesheet")
	stylesheet := get(pages, link[1])
	require.Equal(t, http.StatusOK, stylesheet.Code)
	return stylesheet.Body.String()
}

func get(pages http.Handler, target string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	pages.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
	return response
}
