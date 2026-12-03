package server

import (
	"context"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/poll"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/hpcsc/gh-pipeline/internal/view"
)

const deployJobsOfAKeep = 50

var _ poll.Keeper = (*keeper)(nil)

type keeper struct {
	config      Config
	store       *store.Store
	clients     repositoryClients
	backfiller  *backfiller
	updates     *view.Updates
	deployJobs  *deployJobs
	liveCommits *liveCommits
}

func newKeeper(config Config, clients repositoryClients, store *store.Store, backfiller *backfiller, updates *view.Updates) *keeper {
	return &keeper{
		config:      config,
		store:       store,
		clients:     clients,
		backfiller:  backfiller,
		updates:     updates,
		deployJobs:  newDeployJobs(config, store, deployJobsOfAKeep),
		liveCommits: newLiveCommits(config, store),
	}
}

func (k *keeper) KeepRun(ctx context.Context, change github.RunChange) (readErr, err error) {
	now := time.Now()
	if err := k.keepBranch(ctx, change, now); err != nil {
		return nil, err
	}
	if change.Run.CreatedAt.Before(k.config.oldestRunToKeep(now)) {
		return nil, nil
	}
	_, commitHeld, err := k.store.Commit(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return nil, err
	}
	if !commitHeld {
		return nil, nil
	}

	mustReadFromGitHub, err := k.mustReadFromGitHub(ctx, change)
	if err != nil {
		return nil, err
	}
	run := change.Run
	var files github.WorkflowFiles
	if mustReadFromGitHub {
		held, err := k.store.WorkflowFiles(ctx, change.Repository.ID, change.HeadSHA)
		if err != nil {
			return nil, err
		}
		var withJobs pipeline.Run
		var read github.WorkflowFiles
		withJobs, read, readErr = k.readFromGitHub(ctx, change, held)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if readErr != nil {
			if err := k.backfiller.markToBackfill(ctx, change.Repository.ID); err != nil {
				return readErr, err
			}
		} else {
			run, files = withJobs, read
		}
	}
	if err := k.store.KeepRun(ctx, change.Repository.ID, change.HeadSHA, run, files); err != nil {
		return readErr, err
	}
	k.updates.Send(change.Repository.ID)
	if readErr != nil {
		return readErr, nil
	}
	approvalsToRead, err := k.store.MustReadApprovals(ctx, run.ID, run.Attempt)
	if err != nil {
		return nil, err
	}
	if approvalsToRead {
		if err := k.keepApprovals(ctx, change.Repository, change.HeadSHA, run.ID, run.Attempt); err != nil {
			return nil, err
		}
	}
	annotationsToRead, err := k.store.AnnotationsToRead(ctx, run.ID, run.Attempt)
	if err != nil {
		return nil, err
	}
	return nil, k.keepAnnotations(ctx, change.Repository, run.ID, annotationsToRead)
}

func (k *keeper) keepBranch(ctx context.Context, change github.RunChange, now time.Time) error {
	if change.Branch == "" || change.Run.CreatedAt.Before(now.Add(-branchSelectorPeriod)) {
		return nil
	}
	return k.store.KeepBranches(ctx, change.Repository.ID, []pipeline.Branch{{Name: change.Branch, NewestRunAt: change.Run.CreatedAt}})
}

func (k *keeper) mustReadFromGitHub(ctx context.Context, change github.RunChange) (bool, error) {
	runs, err := k.store.Runs(ctx, change.Repository.ID, change.HeadSHA)
	if err != nil {
		return false, err
	}
	for _, held := range runs {
		if held.ID == change.Run.ID {
			return held.Attempt < change.Run.Attempt, nil
		}
	}
	return true, nil
}

func (k *keeper) readFromGitHub(ctx context.Context, change github.RunChange, held github.WorkflowFiles) (pipeline.Run, github.WorkflowFiles, error) {
	client, err := k.clients.ForRepository(change.Repository)
	if err != nil {
		return pipeline.Run{}, nil, err
	}
	run := change.Run
	if run.Jobs, err = client.Jobs(ctx, run.ID); err != nil {
		return pipeline.Run{}, nil, err
	}
	if _, found := held[run.WorkflowPath]; found {
		return run, nil, nil
	}
	read, err := client.WorkflowFiles(ctx, change.HeadSHA, []string{run.WorkflowPath})
	if err != nil {
		return pipeline.Run{}, nil, err
	}
	return run, read, nil
}

func (k *keeper) KeepJob(ctx context.Context, change github.JobChange) error {
	kept, err := k.store.KeepJob(ctx, change.RunID, change.RunAttempt, change.Job)
	if err != nil {
		return err
	}
	if !kept.Held {
		return nil
	}
	k.updates.Send(kept.Repository.ID)
	if kept.MustReadApprovals {
		if err := k.keepApprovals(ctx, kept.Repository, kept.HeadSHA, change.RunID, change.RunAttempt); err != nil {
			return err
		}
	}
	if !kept.MustReadAnnotations {
		return nil
	}
	return k.keepAnnotations(ctx, kept.Repository, change.RunID, []int64{change.Job.ID})
}

func (k *keeper) keepApprovals(ctx context.Context, repository github.Repository, sha string, runID int64, runAttempt int) error {
	client, readErr := k.clients.ForRepository(repository)
	var approvals []pipeline.Approval
	if readErr == nil {
		approvals, readErr = client.Approvals(ctx, runID, sha)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if readErr != nil {
		k.config.Log.Warn("the board cannot read the approvals of a run from GitHub, and keeps the run and its jobs as it read them", "repository", repository.FullName(), "run", runID, "error", readErr)
		return nil
	}
	if err := k.store.KeepApprovals(ctx, runID, runAttempt, approvals); err != nil {
		return err
	}
	k.updates.Send(repository.ID)
	return nil
}

func (k *keeper) keepAnnotations(ctx context.Context, repository github.Repository, runID int64, jobIDs []int64) error {
	client, readErr := k.clients.ForRepository(repository)
	for _, jobID := range jobIDs {
		var annotations pipeline.JobAnnotations
		if readErr == nil {
			annotations, readErr = client.ErrorAnnotations(ctx, jobID)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if readErr != nil {
			k.config.Log.Warn("the board cannot read the error annotations of a job from GitHub, and keeps the job as it read it", "repository", repository.FullName(), "run", runID, "job", jobID, "error", readErr)
			return nil
		}
		if err := k.store.KeepAnnotations(ctx, annotations); err != nil {
			return err
		}
		k.updates.Send(repository.ID)
	}
	return nil
}

func (k *keeper) KeepPush(ctx context.Context, change github.PushChange) (readErr, err error) {
	repositoryHeld, err := k.store.HoldsRepository(ctx, change.Repository.ID)
	if err != nil {
		return nil, err
	}
	if !repositoryHeld {
		return nil, nil
	}
	commits, newestRuns, newestFiles, readErr, err := k.readPush(ctx, change.Repository, change.Before, change.After)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return readErr, k.backfiller.markToBackfill(ctx, change.Repository.ID)
	}
	if err := k.store.KeepPush(ctx, change.Repository.ID, commits, newestRuns, newestFiles); err != nil {
		return nil, err
	}
	if len(commits) > 0 {
		k.updates.Send(change.Repository.ID)
	}
	return nil, nil
}

func (k *keeper) KeepBranchPush(ctx context.Context, change github.BranchChange) (readErr, err error) {
	if change.After == "" {
		return nil, nil
	}
	if err := k.backfiller.markWaitingBranchToBackfill(ctx, change.Repository.ID, change.Branch); err != nil {
		return nil, err
	}
	keepsPushes, err := k.store.KeepsPushesOf(ctx, change.Repository.ID, change.Branch)
	if err != nil {
		return nil, err
	}
	if !keepsPushes {
		return nil, nil
	}
	commits, newestRuns, newestFiles, readErr, err := k.readPush(ctx, change.Repository, change.Before, change.After)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return readErr, k.backfiller.markBranchToBackfill(ctx, change.Repository.ID, change.Branch)
	}
	kept, err := k.store.KeepBranchPush(ctx, change.Repository.ID, change.Branch, commits, newestRuns, newestFiles)
	if err != nil {
		return nil, err
	}
	if kept {
		k.updates.Send(change.Repository.ID)
	}
	return nil, nil
}

func (k *keeper) readPush(ctx context.Context, repository github.Repository, before, after string) (commits []pipeline.Commit, newestRuns []pipeline.Run, newestFiles github.WorkflowFiles, readErr, err error) {
	_, newestHeld, err := k.store.Commit(ctx, repository.ID, after)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	client, readErr := k.clients.ForRepository(repository)
	if readErr == nil {
		commits, readErr = client.CommitsOfPush(ctx, before, after)
	}
	if len(commits) > 0 && !newestHeld {
		newestRuns, newestFiles, readErr = k.readRunsOf(ctx, client, after)
	}
	return commits, newestRuns, newestFiles, readErr, nil
}

func (k *keeper) readRunsOf(ctx context.Context, client *github.Client, sha string) ([]pipeline.Run, github.WorkflowFiles, error) {
	runs, err := client.Runs(ctx, sha, k.config.oldestRunToKeep(time.Now()))
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, err := client.WorkflowFiles(ctx, sha, paths)
	if err != nil {
		return nil, nil, err
	}
	return runs, files, nil
}

func (k *keeper) KeepPullRequest(ctx context.Context, change github.PullRequestChange) (readErr, err error) {
	repositoryHeld, err := k.store.HoldsRepository(ctx, change.Repository.ID)
	if err != nil {
		return nil, err
	}
	switch {
	case !repositoryHeld:
		return nil, nil
	case change.Closed:
		return nil, k.closePullRequest(ctx, change)
	default:
		return k.keepOpenPullRequest(ctx, change)
	}
}

func (k *keeper) keepOpenPullRequest(ctx context.Context, change github.PullRequestChange) (readErr, err error) {
	held, headHeld, err := k.store.Commit(ctx, change.Repository.ID, change.PullRequest.HeadSHA)
	if err != nil {
		return nil, err
	}

	head := held.Commit
	var runs []pipeline.Run
	var files github.WorkflowFiles
	if !headHeld {
		head, runs, files, readErr = k.readHeadCommit(ctx, change)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if readErr != nil {
			return readErr, k.backfiller.markToBackfill(ctx, change.Repository.ID)
		}
	}
	err = k.backfiller.writeDelivered(change.Repository.ID, change.PullRequest.Number, func() error {
		return k.store.KeepOpenPullRequest(ctx, change.Repository.ID, change.PullRequest, head, runs, files)
	})
	if err != nil {
		return nil, err
	}
	k.updates.Send(change.Repository.ID)
	return nil, nil
}

func (k *keeper) closePullRequest(ctx context.Context, change github.PullRequestChange) error {
	err := k.backfiller.writeDelivered(change.Repository.ID, change.PullRequest.Number, func() error {
		if change.PullRequest.Merged() {
			return k.store.KeepMergedPullRequests(ctx, change.Repository.ID, []pipeline.PullRequest{change.PullRequest})
		}
		return k.store.DeletePullRequest(ctx, change.Repository.ID, change.PullRequest.Number)
	})
	if err != nil {
		return err
	}
	k.updates.Send(change.Repository.ID)
	return nil
}

func (k *keeper) readHeadCommit(ctx context.Context, change github.PullRequestChange) (pipeline.Commit, []pipeline.Run, github.WorkflowFiles, error) {
	client, err := k.clients.ForRepository(change.Repository)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	head, err := client.Commit(ctx, change.PullRequest.HeadSHA)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	runs, files, err := k.readRunsOf(ctx, client, change.PullRequest.HeadSHA)
	if err != nil {
		return pipeline.Commit{}, nil, nil, err
	}
	return head, runs, files, nil
}

func (k *keeper) KeepDeployment(ctx context.Context, change github.DeploymentChange) (readErr, err error) {
	repositoryHeld, err := k.store.HoldsRepository(ctx, change.Repository.ID)
	if err != nil {
		return nil, err
	}
	if !repositoryHeld {
		return nil, nil
	}
	if err := k.store.KeepDeployments(ctx, change.Repository.ID, []pipeline.Deployment{change.Deployment}); err != nil {
		return nil, err
	}
	k.updates.Send(change.Repository.ID)

	read, readErr, err := k.readForKeptDeployment(ctx, change.Repository)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if read {
		k.updates.Send(change.Repository.ID)
	}
	if err != nil {
		return nil, err
	}
	if readErr != nil {
		return readErr, k.backfiller.markToBackfill(ctx, change.Repository.ID)
	}
	return nil, nil
}

func (k *keeper) readForKeptDeployment(ctx context.Context, repository github.Repository) (read bool, readErr, err error) {
	jobsToRead, err := k.deployJobs.toRead(ctx, repository)
	if err != nil {
		return false, nil, err
	}
	if len(jobsToRead) > 0 {
		client, readErr := k.clients.ForRepository(repository)
		if readErr == nil {
			readErr, err = k.deployJobs.keep(ctx, client, repository.ID, jobsToRead)
		}
		if readErr != nil || err != nil {
			return true, readErr, err
		}
	}

	liveToRead, err := k.liveCommits.toRead(ctx, repository)
	if err != nil {
		return len(jobsToRead) > 0, nil, err
	}
	if len(liveToRead) == 0 {
		return len(jobsToRead) > 0, nil, nil
	}
	client, readErr := k.clients.ForRepository(repository)
	if readErr == nil {
		_, readErr, err = k.liveCommits.keep(ctx, client, repository.ID, liveToRead)
	}
	return true, readErr, err
}

func (k *keeper) KeepCommitsBehind(ctx context.Context, change github.BranchChange) (readErr, err error) {
	toReadAgain, err := k.liveCommits.toReadAgain(ctx, change.Repository, change.Branch)
	if err != nil {
		return nil, err
	}
	if len(toReadAgain) == 0 {
		return nil, nil
	}
	client, readErr := k.clients.ForRepository(change.Repository)
	if readErr == nil {
		readErr, err = k.liveCommits.keepCommitsBehind(ctx, client, change.Repository.ID, toReadAgain)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	k.updates.Send(change.Repository.ID)
	if err != nil {
		return nil, err
	}
	if readErr != nil {
		return readErr, k.backfiller.markToBackfill(ctx, change.Repository.ID)
	}
	return nil, nil
}
