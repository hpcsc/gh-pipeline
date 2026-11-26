package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	commitsToBackfill            = 50
	openPullRequestsToBackfill   = 50
	closedPullRequestsToBackfill = 100
	backfillCallTimeout          = 30 * time.Second
)

type backfiller struct {
	config     Config
	setup      *setup
	store      *store.Store
	httpClient http.Client
	loop       *schedule.Loop

	mu                  sync.Mutex
	markedSinceBackfill map[int64]bool
}

func newBackfiller(config Config, setup *setup, store *store.Store) *backfiller {
	httpClient := *config.HTTPClient
	httpClient.Timeout = backfillCallTimeout
	b := &backfiller{config: config, setup: setup, store: store, httpClient: httpClient, markedSinceBackfill: map[int64]bool{}}
	b.loop = schedule.New(time.Hour, b.backfillEach)
	return b
}

func (b *backfiller) run(ctx context.Context) {
	b.loop.Run(ctx)
}

func (b *backfiller) signal() {
	b.loop.Signal()
}

func (b *backfiller) markToBackfill(ctx context.Context, repositoryID int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.markedSinceBackfill[repositoryID] = true
	if err := b.store.MarkToBackfill(ctx, repositoryID); err != nil {
		return err
	}
	b.loop.Signal()
	return nil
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
	kept, err := b.keep(ctx, app, repository)
	if ctx.Err() != nil {
		return
	}
	if err != nil && b.leftTheStore(ctx, repository) {
		b.config.Log.Info("the backfill of a repository ended, because the repository left the store", "repository", repository.FullName())
		return
	}
	if err != nil {
		b.config.Log.Warn("the backfill of a repository stopped, and starts again within an hour", "repository", repository.FullName(), "commits", kept.commits, "runs", kept.runs, "open_pull_requests", kept.openPullRequests, "error", err)
		return
	}
	b.config.Log.Info("the backfill of a repository finished", "repository", repository.FullName(), "commits", kept.commits, "runs", kept.runs, "open_pull_requests", kept.openPullRequests)
}

func (b *backfiller) keep(ctx context.Context, app github.App, repository github.Repository) (keptCounts, error) {
	var kept keptCounts
	b.forgetMark(repository.ID)
	client, err := app.Client(&b.httpClient, repository)
	if err != nil {
		return kept, err
	}
	branch, err := client.DefaultBranch(ctx)
	if err != nil {
		return kept, err
	}
	commits, err := client.Commits(ctx, branch, commitsToBackfill)
	if err != nil {
		return kept, err
	}

	oldestKept := b.config.oldestRunToKeep(time.Now())
	var keptSHAs []string
	readCommits := map[string]pipeline.Commit{}
	for _, commit := range commits {
		runs, err := client.Runs(ctx, commit.SHA, oldestKept)
		if err != nil {
			return kept, err
		}
		files, err := client.WorkflowFiles(ctx, commit.SHA, b.workflowPathsOf(runs))
		if err != nil {
			return kept, err
		}
		if err := b.store.KeepCommit(ctx, repository.ID, commit, runs, files); err != nil {
			return kept, err
		}
		keptSHAs = append(keptSHAs, commit.SHA)
		readCommits[commit.SHA] = commit
		kept.commits++
		kept.runs += len(runs)
	}

	open, err := client.OpenPullRequests(ctx, openPullRequestsToBackfill)
	if err != nil {
		return kept, err
	}
	var pullRequestNumbers []int
	for _, pullRequest := range open {
		head, readBefore := readCommits[pullRequest.HeadSHA]
		var runs []pipeline.Run
		var files github.WorkflowFiles
		if !readBefore {
			head, err = client.Commit(ctx, pullRequest.HeadSHA)
			if err != nil {
				return kept, err
			}
			runs, err = client.Runs(ctx, pullRequest.HeadSHA, oldestKept)
			if err != nil {
				return kept, err
			}
			files, err = client.WorkflowFiles(ctx, pullRequest.HeadSHA, b.workflowPathsOf(runs))
			if err != nil {
				return kept, err
			}
		}
		if err := b.store.KeepOpenPullRequest(ctx, repository.ID, pullRequest, head, runs, files); err != nil {
			return kept, err
		}
		readCommits[head.SHA] = head
		pullRequestNumbers = append(pullRequestNumbers, pullRequest.Number)
		kept.openPullRequests++
		kept.runs += len(runs)
	}

	merged, err := client.MergedPullRequests(ctx, closedPullRequestsToBackfill)
	if err != nil {
		return kept, err
	}
	if err := b.store.KeepMergedPullRequests(ctx, repository.ID, merged); err != nil {
		return kept, err
	}
	for _, pullRequest := range merged {
		pullRequestNumbers = append(pullRequestNumbers, pullRequest.Number)
	}
	if err := b.store.DeletePullRequestsExcept(ctx, repository.ID, pullRequestNumbers); err != nil {
		return kept, err
	}

	return kept, b.markBackfilledUnlessMarkedAgain(ctx, repository.ID, keptSHAs)
}

func (b *backfiller) forgetMark(repositoryID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.markedSinceBackfill, repositoryID)
}

func (b *backfiller) markBackfilledUnlessMarkedAgain(ctx context.Context, repositoryID int64, keptSHAs []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.markedSinceBackfill[repositoryID] {
		return nil
	}
	return b.store.MarkBackfilled(ctx, repositoryID, keptSHAs)
}

func (b *backfiller) workflowPathsOf(runs []pipeline.Run) []string {
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	return paths
}

func (b *backfiller) leftTheStore(ctx context.Context, repository github.Repository) bool {
	repositories, err := b.store.Repositories(ctx)
	return err == nil && !slices.ContainsFunc(repositories, func(held github.Repository) bool { return held.ID == repository.ID })
}

type keptCounts struct {
	commits          int
	runs             int
	openPullRequests int
}
