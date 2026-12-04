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

const deploymentsToRead = 50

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
	return l.newestToRead(toRead, "the board reads the commits of only some live deployments of a repository: the newest first", "repository", repository.FullName()), nil
}

func (l *liveCommits) liveBeforeToRead(ctx context.Context, repository github.Repository) ([]pipeline.Deployment, error) {
	deployments, err := l.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	var toRead []pipeline.Deployment
	for _, environment := range pipeline.Environments(deployments) {
		liveBefore := environment.LiveBefore
		if liveBefore == nil {
			continue
		}
		_, _, withRuns, err := l.heldCommit(ctx, repository.ID, liveBefore.SHA)
		if err != nil {
			return nil, err
		}
		if !withRuns {
			toRead = append(toRead, *liveBefore)
		}
	}
	return l.newestToRead(toRead, "the backfill reads the commits of only some deployments that were live before the live deployments of a repository: the newest first", "repository", repository.FullName()), nil
}

func (l *liveCommits) toReadAgain(ctx context.Context, repository github.Repository, branch string) ([]pipeline.Deployment, error) {
	deployments, err := l.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	var toReadAgain []pipeline.Deployment
	for _, environment := range pipeline.Environments(deployments) {
		if live := environment.Live; live != nil && live.Behind != nil && live.Ref == branch {
			toReadAgain = append(toReadAgain, *live)
		}
	}
	return l.newestToRead(toReadAgain, "the board reads again the commits behind of only some live deployments of a branch: the newest first", "repository", repository.FullName(), "branch", branch), nil
}

func (l *liveCommits) newestToRead(deployments []pipeline.Deployment, warning string, attributes ...any) []pipeline.Deployment {
	slices.SortFunc(deployments, func(a, b pipeline.Deployment) int { return cmp.Compare(b.ID, a.ID) })
	if leftOut := deployments[min(len(deployments), deploymentsToRead):]; len(leftOut) > 0 {
		l.config.Log.Warn(warning, append(attributes, "read", deploymentsToRead, "left_out", len(leftOut))...)
		deployments = deployments[:deploymentsToRead]
	}
	return deployments
}

func (l *liveCommits) keep(ctx context.Context, client *github.Client, repositoryID int64, deployments []pipeline.Deployment) (keptRuns int, readErr, err error) {
	keptRuns, readErr, err = l.keepDeployedCommits(ctx, client, repositoryID, deployments)
	if readErr != nil || err != nil {
		return keptRuns, readErr, err
	}
	readErr, err = l.keepCommitsBehind(ctx, client, repositoryID, deployments)
	return keptRuns, readErr, err
}

func (l *liveCommits) keepDeployedCommits(ctx context.Context, client *github.Client, repositoryID int64, deployments []pipeline.Deployment) (keptRuns int, readErr, err error) {
	for _, deployed := range deployments {
		runs, readErr, err := l.keepDeployedCommit(ctx, client, repositoryID, deployed)
		keptRuns += runs
		if readErr != nil || err != nil {
			return keptRuns, readErr, err
		}
	}
	return keptRuns, nil, nil
}

func (l *liveCommits) keepCommitsBehind(ctx context.Context, client *github.Client, repositoryID int64, deployments []pipeline.Deployment) (readErr, err error) {
	type commitAndRef struct{ sha, ref string }
	readInThisKeep := map[commitAndRef]pipeline.CommitsBehind{}
	for _, live := range deployments {
		compared := commitAndRef{sha: live.SHA, ref: live.Ref}
		behind, readBefore := readInThisKeep[compared]
		if !readBefore {
			if behind, readErr = client.CommitsBehind(ctx, live.SHA, live.Ref); readErr != nil {
				return readErr, nil
			}
			readInThisKeep[compared] = behind
		}
		if err := l.store.KeepCommitsBehind(ctx, repositoryID, live.ID, behind); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (l *liveCommits) keepDeployedCommit(ctx context.Context, client *github.Client, repositoryID int64, deployed pipeline.Deployment) (keptRuns int, readErr, err error) {
	commit, found, withRuns, err := l.heldCommit(ctx, repositoryID, deployed.SHA)
	if err != nil {
		return 0, nil, err
	}
	if withRuns {
		return 0, nil, nil
	}
	if !found {
		commit, readErr = client.Commit(ctx, deployed.SHA)
		if errors.Is(readErr, github.ErrUnknownRef) || errors.Is(readErr, github.ErrNotFound) {
			return 0, nil, nil
		}
		if readErr != nil {
			return 0, readErr, nil
		}
	}

	var everyRun time.Time
	runs, readErr := client.Runs(ctx, deployed.SHA, everyRun)
	if readErr != nil {
		return 0, readErr, nil
	}
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, readErr := client.WorkflowFiles(ctx, deployed.SHA, paths)
	if readErr != nil {
		return 0, readErr, nil
	}
	kept, err := l.store.KeepDeployedCommit(ctx, repositoryID, deployed.ID, commit, runs, files)
	if err != nil {
		return 0, nil, err
	}
	if !kept {
		return 0, nil, nil
	}
	return len(runs), nil, nil
}

func (l *liveCommits) heldCommit(ctx context.Context, repositoryID int64, sha string) (commit pipeline.Commit, found, withRuns bool, err error) {
	held, found, err := l.store.Commit(ctx, repositoryID, sha)
	if err != nil {
		return pipeline.Commit{}, false, false, err
	}
	if !found {
		return pipeline.Commit{}, false, false, nil
	}
	runs, err := l.store.Runs(ctx, repositoryID, sha)
	if err != nil {
		return pipeline.Commit{}, false, false, err
	}
	return held.Commit, true, len(runs) > 0, nil
}
