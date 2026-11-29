package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	commitsToBackfill               = 50
	openPullRequestsToBackfill      = 50
	closedPullRequestsToBackfill    = 100
	statusesOfEnvironmentToBackfill = 10
	environmentsToBackfill          = 50
	deployJobsToBackfill            = statusesOfEnvironmentToBackfill * environmentsToBackfill
	backfillCallTimeout             = 30 * time.Second
	branchSelectorPeriod            = 30 * 24 * time.Hour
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
	config      Config
	ready       func() bool
	clients     repositoryClients
	store       *store.Store
	deployJobs  *deployJobs
	liveCommits *liveCommits
	loop        *schedule.Loop

	mu                  channelMutex
	markedSinceBackfill map[int64]bool
	deliveredSinceRead  map[int64]map[int]bool
}

func newBackfiller(config Config, ready func() bool, clients repositoryClients, store *store.Store) *backfiller {
	b := &backfiller{config: config, ready: ready, clients: clients, store: store, deployJobs: newDeployJobs(config, store, deployJobsToBackfill), liveCommits: newLiveCommits(config, store), mu: make(channelMutex, 1), markedSinceBackfill: map[int64]bool{}, deliveredSinceRead: map[int64]map[int]bool{}}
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
	if !b.ready() {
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
		b.backfill(ctx, repository)
	}
}

func (b *backfiller) backfill(ctx context.Context, repository github.Repository) {
	kept, err := b.keep(ctx, repository)
	if ctx.Err() != nil {
		return
	}
	if err != nil && b.leftTheStore(ctx, repository) {
		b.config.Log.Info("the backfill of a repository ended, because the repository left the store", "repository", repository.FullName())
		return
	}
	if err != nil {
		b.config.Log.Warn("the backfill of a repository stopped, and starts again within an hour", "repository", repository.FullName(), "commits", kept.commits, "runs", kept.runs, "open_pull_requests", kept.openPullRequests, "deployments", kept.deployments, "error", err)
		return
	}
	b.config.Log.Info("the backfill of a repository finished", "repository", repository.FullName(), "commits", kept.commits, "runs", kept.runs, "open_pull_requests", kept.openPullRequests, "deployments", kept.deployments)
}

func (b *backfiller) keep(ctx context.Context, repository github.Repository) (keptCounts, error) {
	var kept keptCounts
	b.forgetMark(repository.ID)
	client, err := b.clients.ForRepository(repository)
	if err != nil {
		return kept, err
	}
	branch, err := client.DefaultBranch(ctx)
	if err != nil {
		return kept, err
	}
	if err := b.store.KeepDefaultBranch(ctx, repository.ID, branch); err != nil {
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

	kept.deployments, err = b.keepDeployments(ctx, client, repository)
	if err != nil {
		return kept, err
	}

	jobsToRead, err := b.deployJobs.toRead(ctx, repository)
	if err != nil {
		return kept, err
	}
	readErr, err := b.deployJobs.keep(ctx, client, repository.ID, jobsToRead)
	if err := cmp.Or(err, readErr); err != nil {
		return kept, err
	}

	liveToRead, err := b.liveCommits.toRead(ctx, repository)
	if err != nil {
		return kept, err
	}
	liveRuns, readErr, err := b.liveCommits.keep(ctx, client, repository.ID, liveToRead)
	kept.runs += liveRuns
	if err := cmp.Or(err, readErr); err != nil {
		return kept, err
	}

	if err := b.keepBranches(ctx, client, repository); err != nil {
		return kept, err
	}

	return kept, b.markBackfilledUnlessMarkedAgain(ctx, repository.ID, keptSHAs)
}

func (b *backfiller) keepBranches(ctx context.Context, client *github.Client, repository github.Repository) error {
	branches, eventsAtBound, err := client.BranchesOfRunsSince(ctx, time.Now().Add(-branchSelectorPeriod))
	if err != nil {
		return err
	}
	if len(eventsAtBound) > 0 {
		b.config.Log.Warn("the backfill reads only the 1,000 newest runs of an event of a repository, so the branch selector can leave out a branch whose runs are all older than those runs", "repository", repository.FullName(), "events", strings.Join(eventsAtBound, ","))
	}
	return b.store.KeepBranches(ctx, repository.ID, branches)
}

func (b *backfiller) keepDeployments(ctx context.Context, client *github.Client, repository github.Repository) (int, error) {
	listed, err := client.Environments(ctx)
	switch {
	case errors.Is(err, github.ErrForbidden):
		b.config.Log.Warn("the backfill cannot read the environments of a repository, and takes the environments that its deployments name", "repository", repository.FullName(), "error", err)
	case err != nil:
		return 0, err
	}

	newest, _, err := client.DeploymentsIfChanged(ctx, "", "")
	if errors.Is(err, github.ErrForbidden) {
		b.warnDeploymentsForbidden(repository, err)
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var environments []string
	for _, deployment := range newest {
		if !slices.Contains(environments, deployment.Environment) {
			environments = append(environments, deployment.Environment)
		}
	}
	for _, environment := range listed {
		if !slices.Contains(environments, environment) {
			environments = append(environments, environment)
		}
	}
	if leftOut := environments[min(len(environments), environmentsToBackfill):]; len(leftOut) > 0 {
		b.config.Log.Warn("the backfill reads the deployments of only some environments of a repository: first those of its newest deployments, then those that GitHub lists", "repository", repository.FullName(), "read", environmentsToBackfill, "left_out", len(leftOut))
		environments = environments[:environmentsToBackfill]
	}

	keptIDs := map[int64]bool{}
	for _, environment := range environments {
		read, err := b.deploymentsWithStatusesOf(ctx, client, environment)
		if errors.Is(err, github.ErrForbidden) {
			b.warnDeploymentsForbidden(repository, err)
			return len(keptIDs), nil
		}
		if err != nil {
			return len(keptIDs), err
		}
		if err := b.store.KeepDeployments(ctx, repository.ID, read); err != nil {
			return len(keptIDs), err
		}
		for _, deployment := range read {
			keptIDs[deployment.ID] = true
		}
	}
	return len(keptIDs), nil
}

func (b *backfiller) deploymentsWithStatusesOf(ctx context.Context, client *github.Client, environment string) ([]pipeline.Deployment, error) {
	newestFirst, _, err := client.DeploymentsIfChanged(ctx, environment, "")
	if err != nil {
		return nil, err
	}

	var read []pipeline.Deployment
	for _, deployment := range newestFirst[:min(len(newestFirst), statusesOfEnvironmentToBackfill)] {
		withStatus, _, _, err := client.DeploymentStatusIfChanged(ctx, deployment, "")
		if errors.Is(err, github.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		read = append(read, withStatus)
	}
	return read, nil
}

func (b *backfiller) warnDeploymentsForbidden(repository github.Repository, err error) {
	b.config.Log.Warn("the backfill cannot read the deployments of a repository, and reads no more of them", "repository", repository.FullName(), "error", err)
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
	deployments      int
}
