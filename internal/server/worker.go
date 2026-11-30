package server

import (
	"context"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/hpcsc/gh-pipeline/internal/view"
)

const (
	firstWait   = time.Second
	longestWait = time.Minute
)

type worker struct {
	config     Config
	store      *store.Store
	keeper     *keeper
	signals    chan struct{}
	backfiller *backfiller
}

func newWorker(config Config, setup *setup, store *store.Store, backfiller *backfiller, updates *view.Updates) *worker {
	return &worker{
		config:     config,
		store:      store,
		keeper:     newKeeper(config, newClients(config, setup, gitHubCallTimeout), store, backfiller, updates),
		signals:    make(chan struct{}, 1),
		backfiller: backfiller,
	}
}

func (w *worker) signal() {
	select {
	case w.signals <- struct{}{}:
	default:
	}
}

func (w *worker) run(ctx context.Context) {
	var wait time.Duration
	for {
		var waitEnds <-chan time.Time
		worked, err := w.workDeliveries(ctx)
		if worked {
			wait = 0
		}
		if err != nil && ctx.Err() == nil {
			wait = min(max(2*wait, firstWait), longestWait)
			w.config.Log.Error("the worker cannot work a delivery, and tries again", "after", wait, "error", err)
			waitEnds = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-w.signals:
		case <-waitEnds:
		}
	}
}

func (w *worker) workDeliveries(ctx context.Context) (bool, error) {
	worked := false
	for {
		delivery, found, err := w.store.DeliveryToWork(ctx)
		if err != nil || !found {
			return worked, err
		}
		if err := w.work(ctx, delivery); err != nil {
			return worked, err
		}
		worked = true
	}
}

func (w *worker) work(ctx context.Context, delivery github.Delivery) error {
	runChange, found, err := github.ReadRunChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepRun(ctx, delivery.ID, runChange)
	}

	jobChange, found, err := github.ReadJobChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepJob(ctx, delivery.ID, jobChange)
	}

	pushChange, toDefaultBranch, err := github.ReadPushChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if toDefaultBranch {
		if err := w.keepPush(ctx, delivery.ID, pushChange); err != nil {
			return err
		}
	}

	branchChange, found, err := github.ReadBranchChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		if !toDefaultBranch {
			if err := w.keepBranchPush(ctx, delivery.ID, branchChange); err != nil {
				return err
			}
		}
		return w.keepCommitsBehind(ctx, delivery.ID, branchChange)
	}

	pullRequestChange, found, err := github.ReadPullRequestChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepPullRequest(ctx, delivery.ID, pullRequestChange)
	}

	deploymentChange, found, err := github.ReadDeploymentChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepDeployment(ctx, delivery.ID, deploymentChange)
	}

	installationChange, found, err := github.ReadInstallationChange(delivery)
	if err != nil {
		return w.skipUnreadable(ctx, delivery.ID, err)
	}
	if found {
		return w.keepInstallationChange(ctx, delivery.ID, installationChange)
	}
	return w.store.MarkWorked(ctx, delivery.ID)
}

func (w *worker) skipUnreadable(ctx context.Context, deliveryID string, err error) error {
	w.config.Log.Warn("the worker cannot read a delivery, and counts it as worked", "error", err)
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepRun(ctx context.Context, deliveryID string, change github.RunChange) error {
	readErr, err := w.keeper.KeepRun(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the jobs or the workflow file of a run from GitHub, keeps the run as the delivery gives it, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
	}
	if err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepJob(ctx context.Context, deliveryID string, change github.JobChange) error {
	if err := w.keeper.KeepJob(ctx, change); err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepPush(ctx context.Context, deliveryID string, change github.PushChange) error {
	readErr, err := w.keeper.KeepPush(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
	}
	return err
}

func (w *worker) keepBranchPush(ctx context.Context, deliveryID string, change github.BranchChange) error {
	readErr, err := w.keeper.KeepBranchPush(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill", "repository", change.Repository.FullName(), "branch", change.Branch, "delivery", deliveryID, "error", readErr)
	}
	return err
}

func (w *worker) keepCommitsBehind(ctx context.Context, deliveryID string, change github.BranchChange) error {
	readErr, err := w.keeper.KeepCommitsBehind(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the commits behind of a live deployment of the branch of a push from GitHub, keeps the commits behind before the push, and marks the repository to backfill", "repository", change.Repository.FullName(), "branch", change.Branch, "delivery", deliveryID, "error", readErr)
	}
	if err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepPullRequest(ctx context.Context, deliveryID string, change github.PullRequestChange) error {
	readErr, err := w.keeper.KeepPullRequest(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
	}
	if err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepDeployment(ctx context.Context, deliveryID string, change github.DeploymentChange) error {
	readErr, err := w.keeper.KeepDeployment(ctx, change)
	if readErr != nil {
		w.config.Log.Warn("the worker cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment as the delivery gives it, and marks the repository to backfill", "repository", change.Repository.FullName(), "delivery", deliveryID, "error", readErr)
	}
	if err != nil {
		return err
	}
	return w.store.MarkWorked(ctx, deliveryID)
}

func (w *worker) keepInstallationChange(ctx context.Context, deliveryID string, change github.InstallationChange) error {
	if err := w.store.MarkWorkedWith(ctx, deliveryID, change); err != nil {
		return err
	}
	w.backfiller.signal()
	w.config.Log.Info("an installation of the App changed", "installation", change.InstallationID, "account", change.Account, "added", len(change.Added), "removed", len(change.Removed))
	return nil
}
