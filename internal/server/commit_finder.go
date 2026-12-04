package server

import (
	"context"
	"errors"
	"log/slog"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

type commitFinder struct {
	log   *slog.Logger
	store *store.Store
}

func newCommitFinder(log *slog.Logger, store *store.Store) *commitFinder {
	return &commitFinder{log: log, store: store}
}

func (f *commitFinder) find(ctx context.Context, repository github.Repository, raw string) (pipeline.Commit, error) {
	if sha, isFullSHA := commitInputOf(raw).fullSHA(); isFullSHA {
		held, found, err := f.store.Commit(ctx, repository.ID, sha)
		if err != nil {
			f.log.Error("the board cannot read a commit of a repository", "repository", repository.FullName(), "sha", sha, "error", err)
			return pipeline.Commit{}, errors.New("the board cannot read the commits of this repository from its store")
		}
		if found {
			return held.Commit, nil
		}
	}
	return pipeline.Commit{}, errors.New("the board holds no commit with this SHA in this repository")
}
