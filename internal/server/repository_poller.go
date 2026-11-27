package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const repositoriesPollEvery = 15 * time.Second

type repositoryPoller struct {
	config        Config
	setup         *setup
	store         *store.Store
	clients       *clients
	keeper        *keeper
	answersBefore map[int64]*answersBefore
	refused       map[int64]bool
	gone          map[int64]bool
}

func newRepositoryPoller(config Config, setup *setup, store *store.Store, backfiller *backfiller, updates *updates) *repositoryPoller {
	clients := newClients(config, setup)
	return &repositoryPoller{
		config:        config,
		setup:         setup,
		store:         store,
		clients:       clients,
		keeper:        newKeeper(config, clients, store, backfiller, updates),
		answersBefore: map[int64]*answersBefore{},
		refused:       map[int64]bool{},
		gone:          map[int64]bool{},
	}
}

func (p *repositoryPoller) poll(ctx context.Context) {
	if _, ended := p.setup.gitHubApp(); !ended {
		return
	}
	repositories, err := p.store.Repositories(ctx)
	if err != nil {
		p.logStoreError(ctx, err)
		return
	}
	for _, repository := range repositories {
		if err := p.pollRepository(ctx, repository); err != nil {
			p.logStoreError(ctx, err)
			return
		}
	}
}

func (p *repositoryPoller) pollRepository(ctx context.Context, repository github.Repository) error {
	before, found := p.answersBefore[repository.ID]
	if !found {
		before = &answersBefore{}
		p.answersBefore[repository.ID] = before
	}
	client, readErr := p.clients.forRepository(repository)
	if readErr == nil {
		var err error
		if readErr, err = p.pollRuns(ctx, client, repository, before); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if readErr != nil {
		if !p.refused[repository.ID] {
			p.config.Log.Warn("the poll cannot read a repository from GitHub, and reads it again with no ETag in the next pass", "repository", repository.FullName(), "error", readErr)
		}
		p.refused[repository.ID] = true
		delete(p.answersBefore, repository.ID)
		return nil
	}
	delete(p.refused, repository.ID)
	return nil
}

func (p *repositoryPoller) pollRuns(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	notCompleted, err := p.store.RunsNotCompleted(ctx, repository.ID)
	if err != nil {
		return nil, err
	}

	listed, etag, readErr := client.NewestRunsIfChanged(ctx, before.newestRuns)
	if !errors.Is(readErr, github.ErrNotChanged) {
		if readErr != nil {
			return readErr, nil
		}
		for _, run := range listed {
			if readErr, err := p.keeper.keepRun(ctx, github.RunChange{Repository: repository, RunOfCommit: run}); readErr != nil || err != nil {
				return readErr, err
			}
		}
		before.setNewestRuns(listed, etag)
	}

	followed := slices.DeleteFunc(notCompleted, func(run github.RunOfCommit) bool { return p.gone[run.Run.ID] })
	before.followRuns(followed)
	for _, run := range followed {
		etags := before.etagsOf(run.Run.ID)
		if before.leftOutOfNewestRuns(run.Run.ID) {
			if readErr, err := p.pollRunAlone(ctx, client, repository, run.Run.ID, etags); readErr != nil || err != nil {
				return readErr, err
			}
		}
		if p.gone[run.Run.ID] {
			continue
		}
		if readErr, err := p.pollJobs(ctx, client, run.Run.ID, etags); readErr != nil || err != nil {
			return readErr, err
		}
	}
	return nil, nil
}

func (p *repositoryPoller) pollRunAlone(ctx context.Context, client *github.Client, repository github.Repository, runID int64, etags *runETags) (readErr, err error) {
	read, etag, readErr := client.RunIfChanged(ctx, runID, etags.run)
	if errors.Is(readErr, github.ErrNotFound) {
		p.gone[runID] = true
		p.config.Log.Info("GitHub no longer gives a run that the store holds as not completed, and the poll reads it no more", "repository", repository.FullName(), "run", runID)
		return nil, nil
	}
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	if readErr, err := p.keeper.keepRun(ctx, github.RunChange{Repository: repository, RunOfCommit: read}); readErr != nil || err != nil {
		return readErr, err
	}
	etags.run = etag
	return nil, nil
}

func (p *repositoryPoller) pollJobs(ctx context.Context, client *github.Client, runID int64, etags *runETags) (readErr, err error) {
	jobs, etag, readErr := client.JobsIfChanged(ctx, runID, etags.jobs)
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	for _, job := range jobs {
		if err := p.keeper.keepJob(ctx, job); err != nil {
			return nil, err
		}
	}
	etags.jobs = etag
	return nil, nil
}

func (p *repositoryPoller) logStoreError(ctx context.Context, err error) {
	if ctx.Err() == nil {
		p.config.Log.Error("the poll cannot use the store, ends the pass, and tries again in the next pass", "error", err)
	}
}

type answersBefore struct {
	newestRuns       string
	newestRunsListed map[int64]bool
	etagsOfRuns      map[int64]*runETags
}

func (a *answersBefore) setNewestRuns(listed []github.RunOfCommit, etag string) {
	a.newestRuns = etag
	a.newestRunsListed = map[int64]bool{}
	for _, run := range listed {
		a.newestRunsListed[run.Run.ID] = true
	}
}

func (a *answersBefore) leftOutOfNewestRuns(runID int64) bool {
	return !a.newestRunsListed[runID]
}

func (a *answersBefore) followRuns(runs []github.RunOfCommit) {
	followed := map[int64]*runETags{}
	for _, run := range runs {
		followed[run.Run.ID] = cmp.Or(a.etagsOfRuns[run.Run.ID], &runETags{})
	}
	a.etagsOfRuns = followed
}

func (a *answersBefore) etagsOf(runID int64) *runETags {
	return a.etagsOfRuns[runID]
}

type runETags struct {
	run  string
	jobs string
}
