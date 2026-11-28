package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const liveDeploymentsToRead = 50

type liveCommits struct {
	config Config
	store  *store.Store
}

func newLiveCommits(config Config, store *store.Store) *liveCommits {
	return &liveCommits{config: config, store: store}
}

func (l *liveCommits) keepForUncountedDeployments(ctx context.Context, client *github.Client, repository github.Repository) (keptRuns int, err error) {
	deployments, err := l.store.Deployments(ctx, repository.ID)
	if err != nil {
		return 0, err
	}
	var uncounted []pipeline.Deployment
	for _, environment := range pipeline.Environments(deployments) {
		if environment.Live != nil && environment.Live.Behind == nil {
			uncounted = append(uncounted, *environment.Live)
		}
	}
	slices.SortFunc(uncounted, func(a, b pipeline.Deployment) int { return cmp.Compare(b.ID, a.ID) })
	if leftOut := uncounted[min(len(uncounted), liveDeploymentsToRead):]; len(leftOut) > 0 {
		l.config.Log.Warn("the board reads the commits of only some live deployments of a repository: the newest first", "repository", repository.FullName(), "read", liveDeploymentsToRead, "left_out", len(leftOut))
		uncounted = uncounted[:liveDeploymentsToRead]
	}

	for _, live := range uncounted {
		runs, err := l.keepDeployedCommit(ctx, client, repository.ID, live)
		keptRuns += runs
		if err != nil {
			return keptRuns, err
		}
		behind, err := client.CommitsBehind(ctx, live.SHA, live.Ref)
		if err != nil {
			return keptRuns, err
		}
		if err := l.store.KeepCommitsBehind(ctx, repository.ID, live.ID, behind); err != nil {
			return keptRuns, err
		}
	}
	return keptRuns, nil
}

func (l *liveCommits) keepDeployedCommit(ctx context.Context, client *github.Client, repositoryID int64, live pipeline.Deployment) (keptRuns int, err error) {
	held, found, err := l.store.Commit(ctx, repositoryID, live.SHA)
	if err != nil {
		return 0, err
	}
	commit := held.Commit
	if found {
		heldRuns, err := l.store.Runs(ctx, repositoryID, live.SHA)
		if err != nil {
			return 0, err
		}
		if len(heldRuns) > 0 {
			return 0, nil
		}
	} else {
		commit, err = client.Commit(ctx, live.SHA)
		if errors.Is(err, github.ErrUnknownRef) || errors.Is(err, github.ErrNotFound) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
	}

	var everyRun time.Time
	runs, err := client.Runs(ctx, live.SHA, everyRun)
	if err != nil {
		return 0, err
	}
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, err := client.WorkflowFiles(ctx, live.SHA, paths)
	if err != nil {
		return 0, err
	}
	kept, err := l.store.KeepDeployedCommit(ctx, repositoryID, live.ID, commit, runs, files)
	if err != nil {
		return 0, err
	}
	if !kept {
		return 0, nil
	}
	return len(runs), nil
}
