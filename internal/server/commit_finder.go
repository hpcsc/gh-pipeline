package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

type commitFinder struct {
	log   *slog.Logger
	store *store.Store
	calls *onDemandCalls
}

func newCommitFinder(log *slog.Logger, store *store.Store, calls *onDemandCalls) *commitFinder {
	return &commitFinder{log: log, store: store, calls: calls}
}

func (f *commitFinder) find(ctx context.Context, repository github.Repository, raw string) (pipeline.Commit, error) {
	input := commitInputOf(raw)
	if err := input.check(); err != nil {
		return pipeline.Commit{}, err
	}
	if sha, isFullSHA := input.fullSHA(); isFullSHA {
		held, found, err := f.heldCommit(ctx, repository, sha)
		if err != nil || found {
			return held, err
		}
	}

	call, cancel := context.WithTimeout(ctx, gitHubCallTimeout)
	defer cancel()
	commit, err := f.read(call, repository, input)
	if errors.Is(err, context.DeadlineExceeded) {
		return pipeline.Commit{}, fmt.Errorf("GitHub gave no answer within %s", gitHubCallTimeout)
	}
	return commit, err
}

func (f *commitFinder) read(ctx context.Context, repository github.Repository, input commitInput) (pipeline.Commit, error) {
	if number, isPullRequest := input.pullRequestNumber(); isPullRequest {
		return f.readPullRequest(ctx, repository, number)
	}
	ref := string(input)
	if sha, isFullSHA := input.fullSHA(); isFullSHA {
		ref = sha
	}
	commit, err := f.readCommit(ctx, repository, ref)
	if errors.Is(err, github.ErrUnknownRef) {
		return pipeline.Commit{}, f.notFound(input)
	}
	return commit, err
}

func (f *commitFinder) readPullRequest(ctx context.Context, repository github.Repository, number int) (pipeline.Commit, error) {
	var pullRequest pipeline.SelectedPullRequest
	err := f.calls.call(ctx, repository, func(client *github.Client) (err error) {
		pullRequest, err = client.SelectedPullRequest(ctx, number)
		return err
	})
	if err != nil {
		return pipeline.Commit{}, err
	}
	sha := pullRequest.PipelineSHA()
	held, found, err := f.heldCommit(ctx, repository, sha)
	if err != nil || found {
		return held, err
	}
	return f.readCommit(ctx, repository, sha)
}

func (f *commitFinder) readCommit(ctx context.Context, repository github.Repository, ref string) (commit pipeline.Commit, err error) {
	err = f.calls.call(ctx, repository, func(client *github.Client) (err error) {
		commit, err = client.Commit(ctx, ref)
		return err
	})
	return commit, err
}

func (f *commitFinder) heldCommit(ctx context.Context, repository github.Repository, sha string) (pipeline.Commit, bool, error) {
	held, found, err := f.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		f.log.Error("the board cannot read a commit of a repository", "repository", repository.FullName(), "sha", sha, "error", err)
		return pipeline.Commit{}, false, errors.New("the board cannot read the commits of this repository from its store")
	}
	return held.Commit, found, nil
}

func (f *commitFinder) notFound(input commitInput) error {
	_, isFullSHA := input.fullSHA()
	switch {
	case input.isShortSHA():
		// GitHub gives the same answer for a short SHA that matches no commit and for one that matches more than one
		return errors.New("GitHub finds no commit with this SHA in this repository, and a short SHA that matches more than one commit needs more characters")
	case isFullSHA:
		return errors.New("GitHub finds no commit with this SHA in this repository")
	default:
		return errors.New("GitHub finds no commit, tag or branch with this name in this repository")
	}
}
