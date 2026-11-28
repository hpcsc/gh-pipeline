package server

import (
	"context"
	"net/http"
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

// testing/synctest stops its fake clock while a goroutine waits on a sync.Mutex, and SQLite waits on that clock for its write lock
type channelMutex chan struct{}

func (m channelMutex) lock() {
	m <- struct{}{}
}

func (m channelMutex) unlock() {
	<-m
}

type backfiller struct {
	config     Config
	setup      *setup
	store      *store.Store
	httpClient http.Client
	loop       *schedule.Loop

	mu                  channelMutex
	markedSinceBackfill map[int64]bool
	deliveredSinceRead  map[int64]map[int]bool
}

func newBackfiller(config Config, setup *setup, store *store.Store) *backfiller {
	httpClient := *config.HTTPClient
	httpClient.Timeout = backfillCallTimeout
	b := &backfiller{config: config, setup: setup, store: store, httpClient: httpClient, mu: make(channelMutex, 1), markedSinceBackfill: map[int64]bool{}, deliveredSinceRead: map[int64]map[int]bool{}}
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
	b.mu.lock()
	defer b.mu.unlock()
	b.markedSinceBackfill[repositoryID] = true
	if err := b.store.MarkToBackfill(ctx, repositoryID); err != nil {
		return err
	}
	b.loop.Signal()
	return nil
}

func (b *backfiller) writeDelivered(repositoryID int64, number int, write func() error) error {
	b.mu.lock()
	defer b.mu.unlock()
	if delivered, recording := b.deliveredSinceRead[repositoryID]; recording {
		delivered[number] = true
	}
	return write()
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
	type readCommit struct {
		commit pipeline.Commit
		runs   []pipeline.Run
		files  github.WorkflowFiles
	}
	readCommits := map[string]readCommit{}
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
		readCommits[commit.SHA] = readCommit{commit: commit}
		kept.commits++
		kept.runs += len(runs)
	}

	b.recordDeliveredPullRequests(repository.ID)
	defer b.stopRecordingDeliveredPullRequests(repository.ID)
	open, err := client.OpenPullRequests(ctx, openPullRequestsToBackfill)
	if err != nil {
		return kept, err
	}
	var pullRequestNumbers []int
	for _, pullRequest := range open {
		read, readBefore := readCommits[pullRequest.HeadSHA]
		if !readBefore {
			read.commit, err = client.Commit(ctx, pullRequest.HeadSHA)
			if err != nil {
				return kept, err
			}
			read.runs, err = client.Runs(ctx, pullRequest.HeadSHA, oldestKept)
			if err != nil {
				return kept, err
			}
			read.files, err = client.WorkflowFiles(ctx, pullRequest.HeadSHA, b.workflowPathsOf(read.runs))
			if err != nil {
				return kept, err
			}
		}
		err := b.withDeliveredPullRequests(repository.ID, func(delivered map[int]bool) error {
			if delivered[pullRequest.Number] {
				return nil
			}
			if err := b.store.KeepOpenPullRequest(ctx, repository.ID, pullRequest, read.commit, read.runs, read.files); err != nil {
				return err
			}
			readCommits[read.commit.SHA] = read
			kept.openPullRequests++
			if !readBefore {
				kept.runs += len(read.runs)
			}
			return nil
		})
		if err != nil {
			return kept, err
		}
		pullRequestNumbers = append(pullRequestNumbers, pullRequest.Number)
	}

	merged, err := client.MergedPullRequests(ctx, closedPullRequestsToBackfill)
	if err != nil {
		return kept, err
	}
	err = b.withDeliveredPullRequests(repository.ID, func(delivered map[int]bool) error {
		var notDelivered []pipeline.PullRequest
		for _, pullRequest := range merged {
			if !delivered[pullRequest.Number] {
				notDelivered = append(notDelivered, pullRequest)
			}
			pullRequestNumbers = append(pullRequestNumbers, pullRequest.Number)
		}
		if err := b.store.KeepMergedPullRequests(ctx, repository.ID, notDelivered); err != nil {
			return err
		}
		for number := range delivered {
			pullRequestNumbers = append(pullRequestNumbers, number)
		}
		return b.store.DeletePullRequestsExcept(ctx, repository.ID, pullRequestNumbers)
	})
	if err != nil {
		return kept, err
	}

	return kept, b.markBackfilledUnlessMarkedAgain(ctx, repository.ID, keptSHAs)
}

func (b *backfiller) recordDeliveredPullRequests(repositoryID int64) {
	b.mu.lock()
	defer b.mu.unlock()
	b.deliveredSinceRead[repositoryID] = map[int]bool{}
}

func (b *backfiller) stopRecordingDeliveredPullRequests(repositoryID int64) {
	b.mu.lock()
	defer b.mu.unlock()
	delete(b.deliveredSinceRead, repositoryID)
}

func (b *backfiller) withDeliveredPullRequests(repositoryID int64, write func(delivered map[int]bool) error) error {
	b.mu.lock()
	defer b.mu.unlock()
	return write(b.deliveredSinceRead[repositoryID])
}

func (b *backfiller) forgetMark(repositoryID int64) {
	b.mu.lock()
	defer b.mu.unlock()
	delete(b.markedSinceBackfill, repositoryID)
}

func (b *backfiller) markBackfilledUnlessMarkedAgain(ctx context.Context, repositoryID int64, keptSHAs []string) error {
	b.mu.lock()
	defer b.mu.unlock()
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
	held, err := b.store.HoldsRepository(ctx, repository.ID)
	return err == nil && !held
}

type keptCounts struct {
	commits          int
	runs             int
	openPullRequests int
}
