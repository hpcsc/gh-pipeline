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

func (l *liveCommits) toRead(ctx context.Context, repository github.Repository) ([]pipeline.Deployment, error) {
	deployments, err := l.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	var toRead []pipeline.Deployment
	for _, environment := range pipeline.Environments(deployments) {
		if environment.Live != nil && environment.Live.Behind == nil {
			toRead = append(toRead, *environment.Live)
		}
	}
	slices.SortFunc(toRead, func(a, b pipeline.Deployment) int { return cmp.Compare(b.ID, a.ID) })
	if leftOut := toRead[min(len(toRead), liveDeploymentsToRead):]; len(leftOut) > 0 {
		l.config.Log.Warn("the board reads the commits of only some live deployments of a repository: the newest first", "repository", repository.FullName(), "read", liveDeploymentsToRead, "left_out", len(leftOut))
		toRead = toRead[:liveDeploymentsToRead]
	}
	return toRead, nil
}

func (l *liveCommits) keep(ctx context.Context, client *github.Client, repositoryID int64, deployments []pipeline.Deployment) (keptRuns int, readErr, err error) {
	for _, live := range deployments {
		runs, readErr, err := l.keepDeployedCommit(ctx, client, repositoryID, live)
		keptRuns += runs
		if readErr != nil || err != nil {
			return keptRuns, readErr, err
		}
		behind, readErr := client.CommitsBehind(ctx, live.SHA, live.Ref)
		if readErr != nil {
			return keptRuns, readErr, nil
		}
		if err := l.store.KeepCommitsBehind(ctx, repositoryID, live.ID, behind); err != nil {
			return keptRuns, nil, err
		}
	}
	return keptRuns, nil, nil
}

func (l *liveCommits) keepDeployedCommit(ctx context.Context, client *github.Client, repositoryID int64, live pipeline.Deployment) (keptRuns int, readErr, err error) {
	held, found, err := l.store.Commit(ctx, repositoryID, live.SHA)
	if err != nil {
		return 0, nil, err
	}
	commit := held.Commit
	if found {
		heldRuns, err := l.store.Runs(ctx, repositoryID, live.SHA)
		if err != nil {
			return 0, nil, err
		}
		if len(heldRuns) > 0 {
			return 0, nil, nil
		}
	} else {
		commit, readErr = client.Commit(ctx, live.SHA)
		if errors.Is(readErr, github.ErrUnknownRef) || errors.Is(readErr, github.ErrNotFound) {
			return 0, nil, nil
		}
		if readErr != nil {
			return 0, readErr, nil
		}
	}

	var everyRun time.Time
	runs, readErr := client.Runs(ctx, live.SHA, everyRun)
	if readErr != nil {
		return 0, readErr, nil
	}
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, readErr := client.WorkflowFiles(ctx, live.SHA, paths)
	if readErr != nil {
		return 0, readErr, nil
	}
	kept, err := l.store.KeepDeployedCommit(ctx, repositoryID, live.ID, commit, runs, files)
	if err != nil {
		return 0, nil, err
	}
	if !kept {
		return 0, nil, nil
	}
	return len(runs), nil, nil
}
