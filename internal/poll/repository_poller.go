package poll

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	shortestWaitBetweenPasses     = 15 * time.Second
	longestWaitWithNoLogLine      = 45 * time.Second
	readFailedForARunKeep         = "the poll cannot read the jobs or the workflow file of a run from GitHub, keeps the run as GitHub gives it, and marks the repository to backfill"
	readFailedForAPushKeep        = "the poll cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill"
	readFailedForAPullRequestKeep = "the poll cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill"
	readFailedForADeploymentKeep  = "the poll cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment, and marks the repository to backfill"
	readFailedForABranchKeep      = "the poll cannot read the commits behind of a live deployment of a branch whose newest commit changed from GitHub, keeps the commits behind before the change, and marks the repository to backfill"
	readFailedForABranchPushKeep  = "the poll cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill"

	deploymentsToReadOfANewEnvironment = 10
	deploymentsToFollow                = 50
	branchesToRead                     = 50
)

type Keeper interface {
	KeepRun(ctx context.Context, change github.RunChange) (readErr, err error)
	KeepJob(ctx context.Context, change github.JobChange) error
	KeepPush(ctx context.Context, change github.PushChange) (readErr, err error)
	KeepPullRequest(ctx context.Context, change github.PullRequestChange) (readErr, err error)
	KeepDeployment(ctx context.Context, change github.DeploymentChange) (readErr, err error)
	KeepCommitsBehind(ctx context.Context, change github.BranchChange) (readErr, err error)
	KeepBranchPush(ctx context.Context, change github.BranchChange) (readErr, err error)
}

type Clients interface {
	ForRepository(repository github.Repository) (*github.Client, error)
	CallsCountedSoFar(installationID int64) int
	SessionHost() (host string, ofSession bool)
}

type RepositoryPoller struct {
	log                      *slog.Logger
	ready                    func() bool
	store                    *store.Store
	clients                  Clients
	keeper                   Keeper
	unusedShare              float64
	answersBefore            map[int64]*answersBefore
	unreadable               map[int64]bool
	gone                     map[int64]bool
	goneDeployments          map[int64]bool
	loggedFollowBound        map[int64]bool
	loggedBranchBound        map[int64]bool
	loggedReadForPushesBound map[int64]bool
	installations            map[int64]*polledInstallation
}

func NewRepositoryPoller(log *slog.Logger, ready func() bool, store *store.Store, clients Clients, keeper Keeper, unusedShare float64) *RepositoryPoller {
	return &RepositoryPoller{
		log:                      log,
		ready:                    ready,
		store:                    store,
		clients:                  clients,
		keeper:                   keeper,
		unusedShare:              unusedShare,
		answersBefore:            map[int64]*answersBefore{},
		unreadable:               map[int64]bool{},
		gone:                     map[int64]bool{},
		goneDeployments:          map[int64]bool{},
		loggedFollowBound:        map[int64]bool{},
		loggedBranchBound:        map[int64]bool{},
		loggedReadForPushesBound: map[int64]bool{},
		installations:            map[int64]*polledInstallation{},
	}
}

func (p *RepositoryPoller) Poll(ctx context.Context) time.Duration {
	return max(shortestWaitBetweenPasses, p.pass(ctx))
}

func (p *RepositoryPoller) pass(ctx context.Context) time.Duration {
	if !p.ready() {
		return 0
	}
	repositories, err := p.store.Repositories(ctx)
	if err != nil {
		p.logStoreError(ctx, err)
		return 0
	}

	start := time.Now()
	read := map[int64]*github.Client{}
	refused := map[int64]*github.RateLimitRefusal{}
	for _, repository := range repositories {
		if refused[repository.InstallationID] != nil || start.Before(p.installationOf(repository.InstallationID).nextPassAt) {
			continue
		}
		client, refusal, err := p.pollRepository(ctx, repository)
		if err != nil {
			p.logStoreError(ctx, err)
			break
		}
		if client != nil {
			read[repository.InstallationID] = client
		}
		if refusal != nil {
			refused[repository.InstallationID] = refusal
			p.logRefusal(repository.InstallationID, refusal, "repository", repository.FullName())
		}
	}

	waits := map[int64]time.Duration{}
	for installationID, client := range read {
		installation := p.installations[installationID]
		countedSoFar := p.clients.CallsCountedSoFar(installationID) - installation.callsOfFirstReads
		if refusal := refused[installationID]; refusal != nil {
			waits[installationID] = installation.pace.EndPassWithRefusal(time.Now(), countedSoFar, refusal)
			continue
		}
		waits[installationID] = p.endPass(ctx, installationID, installation, client, countedSoFar)
	}
	end := time.Now()
	for installationID, wait := range waits {
		p.installations[installationID].nextPassAt = end.Add(max(shortestWaitBetweenPasses, wait))
	}
	return p.untilNextPass(end, repositories)
}

func (p *RepositoryPoller) untilNextPass(now time.Time, repositories []github.Repository) time.Duration {
	var soonest time.Duration
	for n, repository := range repositories {
		untilItsPass := p.installationOf(repository.InstallationID).nextPassAt.Sub(now)
		if n == 0 || untilItsPass < soonest {
			soonest = untilItsPass
		}
	}
	return soonest
}

func (p *RepositoryPoller) pollRepository(ctx context.Context, repository github.Repository) (client *github.Client, refusal *github.RateLimitRefusal, err error) {
	before, found := p.answersBefore[repository.ID]
	if !found {
		before = &answersBefore{}
		p.answersBefore[repository.ID] = before
	}
	client, readErr := p.clients.ForRepository(repository)
	if readErr == nil {
		readErr, err = p.pollChanges(ctx, client, repository, before)
		if !found {
			p.installationOf(repository.InstallationID).callsOfFirstReads += client.CallsCountedSoFar()
		}
		if err != nil {
			return nil, nil, err
		}
	}
	if ctx.Err() != nil {
		return client, nil, nil
	}
	if refusal, refused := errors.AsType[*github.RateLimitRefusal](readErr); refused {
		return client, refusal, nil
	}
	if readErr != nil {
		if !p.unreadable[repository.ID] {
			p.log.Warn("the poll cannot read a repository from GitHub, and reads it again in the next pass", "repository", repository.FullName(), "error", readErr)
		}
		p.unreadable[repository.ID] = true
		return client, nil, nil
	}
	delete(p.unreadable, repository.ID)
	return client, nil, nil
}

func (p *RepositoryPoller) endPass(ctx context.Context, installationID int64, installation *polledInstallation, client *github.Client, countedSoFar int) time.Duration {
	limit, err := client.RateLimit(ctx)
	if refusal, refused := errors.AsType[*github.RateLimitRefusal](err); refused {
		p.logRefusal(installationID, refusal)
		return installation.pace.EndPassWithRefusal(time.Now(), countedSoFar, refusal)
	}
	if err != nil {
		if ctx.Err() == nil && !installation.rateLimitUnreadable {
			p.logRateLimitUnreadable(installationID, err)
		}
		installation.rateLimitUnreadable = true
		return installation.pace.EndPassWithUnknownLimit(time.Now(), countedSoFar)
	}
	installation.rateLimitUnreadable = false

	wait := installation.pace.EndPass(time.Now(), countedSoFar, limit)
	if wait > longestWaitWithNoLogLine {
		p.logLongWait(installationID, limit, wait)
	}
	return wait
}

func (p *RepositoryPoller) logLongWait(installationID int64, limit github.RateLimit, wait time.Duration) {
	message := "the poll waits more than 45 seconds before its next pass to stay within the rate limit of an installation, so a change can take more than 60 seconds to show"
	holder, ofSession := p.holderOf(installationID)
	if ofSession {
		message = "the poll waits more than 45 seconds before its next pass to stay within the part of the rate limit of the token that the board uses, so a change can take more than 60 seconds to show"
	}
	p.log.Warn(message, holder, "calls_left", limit.Remaining, "reset", limit.Reset, "wait", wait.Round(time.Second))
}

func (p *RepositoryPoller) logRefusal(installationID int64, refusal *github.RateLimitRefusal, about ...any) {
	holder, ofSession := p.holderOf(installationID)
	details := append(append([]any{holder}, about...), "until", refusal.Until)
	if ofSession {
		p.log.Warn("a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal", append(details, "error", refusal)...)
		return
	}
	p.log.Warn("GitHub refused a read of the poll because an installation used up a rate limit, and the poll reads no repository of the installation until the time that GitHub gives", details...)
}

func (p *RepositoryPoller) logRateLimitUnreadable(installationID int64, err error) {
	message := "the poll cannot read the rate limit of an installation from GitHub, and waits as long as after the pass before"
	holder, ofSession := p.holderOf(installationID)
	if ofSession {
		message = "the poll cannot read the rate limit of the token from GitHub, and waits as long as after the pass before"
	}
	p.log.Warn(message, holder, "error", err)
}

func (p *RepositoryPoller) holderOf(installationID int64) (holder slog.Attr, ofSession bool) {
	if host, ofSession := p.clients.SessionHost(); ofSession {
		return slog.String("host", host), true
	}
	return slog.Int64("installation", installationID), false
}

func (p *RepositoryPoller) installationOf(installationID int64) *polledInstallation {
	installation, found := p.installations[installationID]
	if !found {
		installation = &polledInstallation{pace: github.NewPace(p.unusedShare)}
		p.installations[installationID] = installation
	}
	return installation
}

func (p *RepositoryPoller) pollChanges(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	for _, pollChange := range []func(context.Context, *github.Client, github.Repository, *answersBefore) (error, error){
		p.pollPush,
		p.pollOpenPullRequests,
		p.pollRuns,
		p.pollPullRequestsLeftOut,
		p.pollClosedPullRequests,
		p.pollDeployments,
	} {
		if readErr, err := pollChange(ctx, client, repository, before); readErr != nil || err != nil {
			return readErr, err
		}
	}
	return nil, nil
}

func (p *RepositoryPoller) pollPush(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	newest, readErr := client.NewestCommitIfChanged(ctx, before.newestCommitSHA)
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	if newest == "" {
		return nil, nil
	}
	pushedFrom, err := p.newestHeldCommit(ctx, repository)
	if err != nil {
		return nil, err
	}
	if newest != pushedFrom {
		readErr, err := p.keeper.KeepPush(ctx, github.PushChange{Repository: repository, Before: pushedFrom, After: newest})
		if err != nil {
			return nil, err
		}
		p.logReadFailedForKeep(repository, readFailedForAPushKeep, readErr)
	}
	before.newestCommitSHA = newest
	return nil, nil
}

func (p *RepositoryPoller) newestHeldCommit(ctx context.Context, repository github.Repository) (string, error) {
	newest, err := p.store.Commits(ctx, repository.ID, 1)
	if err != nil || len(newest) == 0 {
		return "", err
	}
	return newest[0].SHA, nil
}

func (p *RepositoryPoller) pollOpenPullRequests(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	listed, etag, readErr := client.OpenPullRequestsIfChanged(ctx, before.openPullRequestsETag)
	changed := !errors.Is(readErr, github.ErrNotChanged)
	if changed && readErr != nil {
		return readErr, nil
	}
	if !changed {
		listed = before.openPullRequests
	}
	held, err := p.store.PullRequests(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	var kept []pipeline.PullRequest
	for _, pullRequest := range listed {
		if !slices.Contains(held, pullRequest) {
			readErr, err := p.keeper.KeepPullRequest(ctx, github.PullRequestChange{Repository: repository, PullRequest: pullRequest})
			if err != nil {
				return nil, err
			}
			if readErr != nil {
				p.logReadFailedForKeep(repository, readFailedForAPullRequestKeep, readErr)
				continue
			}
		}
		kept = append(kept, pullRequest)
	}
	if changed {
		before.openPullRequestsETag = etag
	}
	before.openPullRequests = kept
	return nil, nil
}

func (p *RepositoryPoller) pollPullRequestsLeftOut(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	held, err := p.store.PullRequests(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	for _, pullRequest := range held {
		if pullRequest.Merged() || before.listsOpenPullRequest(pullRequest.Number) || before.openWhenReadAlone[pullRequest.Number] {
			continue
		}
		read, closed, readErr := client.PullRequest(ctx, pullRequest.Number)
		gone := errors.Is(readErr, github.ErrNotFound)
		if readErr != nil && !gone {
			return readErr, nil
		}
		left := github.PullRequestChange{Repository: repository, PullRequest: read, Closed: closed}
		switch {
		case gone:
			left.PullRequest, left.Closed = pipeline.PullRequest{Number: pullRequest.Number}, true
		case !closed:
			before.readAloneAsOpen(pullRequest.Number)
			if read == pullRequest {
				continue
			}
		}
		readErr, err := p.keeper.KeepPullRequest(ctx, left)
		if err != nil {
			return nil, err
		}
		p.logReadFailedForKeep(repository, readFailedForAPullRequestKeep, readErr)
	}
	return nil, nil
}

func (p *RepositoryPoller) pollClosedPullRequests(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	closed, etag, readErr := client.ClosedPullRequestsIfChanged(ctx, before.closedPullRequestsETag)
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	held, err := p.store.PullRequests(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	for _, pullRequest := range closed {
		heldAt := slices.IndexFunc(held, func(heldOne pipeline.PullRequest) bool { return heldOne.Number == pullRequest.Number })
		unchanged := heldAt >= 0 && held[heldAt] == pullRequest
		if unchanged || (!pullRequest.Merged() && heldAt < 0) {
			continue
		}
		if _, err := p.keeper.KeepPullRequest(ctx, github.PullRequestChange{Repository: repository, PullRequest: pullRequest, Closed: true}); err != nil {
			return nil, err
		}
	}
	before.closedPullRequestsETag = etag
	return nil, nil
}

func (p *RepositoryPoller) pollRuns(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	notCompleted, err := p.store.RunsNotCompleted(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	followed := slices.DeleteFunc(notCompleted, func(run github.RunOfCommit) bool { return p.gone[run.Run.ID] })
	following := p.byID(followed)

	newest, newestETag, readErr := client.NewestRunsIfChanged(ctx, before.newestRunsETag)
	newestChanged := !errors.Is(readErr, github.ErrNotChanged)
	if newestChanged && readErr != nil {
		return readErr, nil
	}
	inProgress, inProgressETag, readErr := client.RunsInProgressIfChanged(ctx, before.runsInProgressETag)
	inProgressChanged := !errors.Is(readErr, github.ErrNotChanged)
	if inProgressChanged && readErr != nil {
		return readErr, nil
	}
	if !newestChanged {
		newest = before.newestRuns
	}
	if !inProgressChanged {
		inProgress = before.runsInProgress
	}
	listedBefore := p.byID(slices.Concat(before.newestRuns, before.runsInProgress))
	listed := p.byID(slices.Concat(newest, inProgress))

	kept := map[int64]bool{}
	for _, run := range slices.Concat(newest, inProgress) {
		_, isFollowed := following[run.Run.ID]
		if kept[run.Run.ID] || isFollowed || reflect.DeepEqual(listedBefore[run.Run.ID], run) {
			continue
		}
		kept[run.Run.ID] = true
		readErr, err := p.keeper.KeepRun(ctx, github.RunChange{Repository: repository, RunOfCommit: run})
		if err != nil {
			return nil, err
		}
		p.logReadFailedForKeep(repository, readFailedForARunKeep, readErr)
	}

	before.followRuns(followed)
	for _, run := range followed {
		etags := before.etagsOf(run.Run.ID)
		listedRun, inLists := listed[run.Run.ID]
		changedSinceBefore := !reflect.DeepEqual(listedBefore[run.Run.ID], listedRun)
		var runETag string
		if !inLists {
			read, etag, readErr := client.RunIfChanged(ctx, run.Run.ID, etags.run)
			if errors.Is(readErr, github.ErrNotFound) {
				p.gone[run.Run.ID] = true
				p.log.Info("GitHub no longer gives a run that the store holds as not completed, and the poll reads it no more", "repository", repository.FullName(), "run", run.Run.ID)
				continue
			}
			if !errors.Is(readErr, github.ErrNotChanged) {
				if readErr != nil {
					return readErr, nil
				}
				listedRun, changedSinceBefore, runETag = read, true, etag
			}
		}

		if readErr, err := p.pollJobs(ctx, client, repository, run, etags); readErr != nil || err != nil {
			return readErr, err
		}
		if !changedSinceBefore {
			continue
		}
		readErr, err := p.keeper.KeepRun(ctx, github.RunChange{Repository: repository, RunOfCommit: listedRun})
		if err != nil {
			return nil, err
		}
		p.logReadFailedForKeep(repository, readFailedForARunKeep, readErr)
		if runETag != "" {
			etags.run = runETag
		}
	}

	if newestChanged {
		before.newestRunsETag, before.newestRuns = newestETag, newest
	}
	if inProgressChanged {
		before.runsInProgressETag, before.runsInProgress = inProgressETag, inProgress
	}
	return nil, nil
}

func (p *RepositoryPoller) pollDeployments(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore) (readErr, err error) {
	held, err := p.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	if readErr, err := p.pollBranches(ctx, client, repository, before, held); readErr != nil || err != nil {
		return readErr, err
	}
	if readErr, err := p.pollDeploymentsNotEnded(ctx, client, repository, before, held); readErr != nil || err != nil {
		return readErr, err
	}
	return p.pollNewDeployments(ctx, client, repository, before, held)
}

func (p *RepositoryPoller) pollBranches(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore, deployments []pipeline.Deployment) (readErr, err error) {
	ofLiveDeployments, leftOut := p.branchesOfLiveDeployments(before, deployments)
	p.logLeftOutBranches(repository, leftOut)
	toReadForPushes, err := p.branchesToReadForPushes(ctx, repository, before)
	if err != nil {
		return nil, err
	}
	before.forgetReadsForPushesExcept(toReadForPushes)
	branches := slices.Clone(ofLiveDeployments)
	for _, branch := range toReadForPushes {
		if !slices.Contains(branches, branch) {
			branches = append(branches, branch)
		}
	}

	for _, branch := range branches {
		forPushes := slices.Contains(toReadForPushes, branch)
		shaBefore := before.branchSHAs[branch]
		if forPushes && !before.readForPushes[branch] {
			shaBefore = ""
		}
		newest, readErr := client.NewestCommitOfBranchIfChanged(ctx, branch, shaBefore)
		if errors.Is(readErr, github.ErrNotChanged) {
			continue
		}
		if readErr != nil {
			return readErr, nil
		}
		change := github.BranchChange{Repository: repository, Branch: branch, After: newest}
		ofALiveDeployment := slices.Contains(ofLiveDeployments, branch)
		var countReadErr error
		if ofALiveDeployment {
			countReadErr, err = p.keeper.KeepCommitsBehind(ctx, change)
			if err != nil {
				return nil, err
			}
			if countReadErr != nil {
				p.log.Warn(readFailedForABranchKeep, "repository", repository.FullName(), "branch", branch, "error", countReadErr)
			}
		}
		if forPushes {
			if err := p.keepBranchPush(ctx, change); err != nil {
				return nil, err
			}
			before.recordReadForPushes(branch)
		}
		switch {
		case newest != "":
			before.recordNewestCommitOfBranch(branch, newest)
		case countReadErr == nil:
			before.recordGoneBranch(branch)
			message := "GitHub no longer holds a backfilled branch, and the poll reads it no more"
			if ofALiveDeployment {
				message = "GitHub no longer holds the branch of a live deployment, and the poll reads it no more"
			}
			p.log.Info(message, "repository", repository.FullName(), "branch", branch)
		}
	}
	return nil, nil
}

func (p *RepositoryPoller) keepBranchPush(ctx context.Context, change github.BranchChange) error {
	pushedFrom, err := p.newestHeldCommitOfBranch(ctx, change.Repository, change.Branch)
	if err != nil {
		return err
	}
	if change.After == pushedFrom {
		return nil
	}
	change.Before = pushedFrom
	readErr, err := p.keeper.KeepBranchPush(ctx, change)
	if err != nil {
		return err
	}
	if readErr != nil {
		p.log.Warn(readFailedForABranchPushKeep, "repository", change.Repository.FullName(), "branch", change.Branch, "error", readErr)
	}
	return nil
}

func (p *RepositoryPoller) newestHeldCommitOfBranch(ctx context.Context, repository github.Repository, branch string) (string, error) {
	newest, err := p.store.BranchCommits(ctx, repository.ID, branch, 1)
	if err != nil {
		return "", err
	}
	if len(newest) == 0 {
		return "", nil
	}
	return newest[0].SHA, nil
}

func (p *RepositoryPoller) branchesToReadForPushes(ctx context.Context, repository github.Repository, before *answersBefore) ([]string, error) {
	held, err := p.store.BranchesToKeepPushesOf(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	branches := slices.DeleteFunc(held, func(branch string) bool { return before.goneBranches[branch] })
	leftOut := max(0, len(branches)-branchesToRead)
	if leftOut > 0 && !p.loggedReadForPushesBound[repository.ID] {
		p.log.Warn("the poll reads only some backfilled branches of a repository: those with the newest runs first", "repository", repository.FullName(), "read", branchesToRead, "left_out", leftOut)
		p.loggedReadForPushesBound[repository.ID] = true
	}
	return branches[:len(branches)-leftOut], nil
}

func (p *RepositoryPoller) branchesOfLiveDeployments(before *answersBefore, held []pipeline.Deployment) (branches []string, leftOut int) {
	var counted []pipeline.Deployment
	for _, environment := range pipeline.Environments(held) {
		if environment.Live == nil {
			continue
		}
		if _, hasCount := environment.Live.CommitsBehindBranch(); hasCount && !before.goneBranches[environment.Live.Ref] {
			counted = append(counted, *environment.Live)
		}
	}
	slices.SortFunc(counted, func(a, b pipeline.Deployment) int { return cmp.Compare(b.ID, a.ID) })
	for _, live := range counted {
		if !slices.Contains(branches, live.Ref) {
			branches = append(branches, live.Ref)
		}
	}
	leftOut = max(0, len(branches)-branchesToRead)
	return branches[:len(branches)-leftOut], leftOut
}

func (p *RepositoryPoller) logLeftOutBranches(repository github.Repository, leftOut int) {
	if leftOut == 0 || p.loggedBranchBound[repository.ID] {
		return
	}
	p.log.Warn("the poll reads only some branches of the live deployments of a repository: those of the newest live deployments first", "repository", repository.FullName(), "read", branchesToRead, "left_out", leftOut)
	p.loggedBranchBound[repository.ID] = true
}

func (p *RepositoryPoller) pollDeploymentsNotEnded(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore, held []pipeline.Deployment) (readErr, err error) {
	followed, leftOut := p.followedDeployments(held)
	p.logLeftOutOfFollow(repository, leftOut)
	for _, deployment := range followed {
		read, _, etag, readErr := client.DeploymentStatusIfChanged(ctx, deployment, before.statusETags[deployment.ID])
		if errors.Is(readErr, github.ErrNotChanged) {
			continue
		}
		if errors.Is(readErr, github.ErrNotFound) {
			p.goneDeployments[deployment.ID] = true
			p.log.Info("GitHub no longer gives the statuses of a deployment that the store holds as not ended, and the poll reads them no more", "repository", repository.FullName(), "deployment", deployment.ID)
			continue
		}
		if readErr != nil {
			return readErr, nil
		}
		if read.StatusID != deployment.StatusID {
			readErr, err := p.keeper.KeepDeployment(ctx, github.DeploymentChange{Repository: repository, Deployment: read})
			if err != nil {
				return nil, err
			}
			p.logReadFailedForKeep(repository, readFailedForADeploymentKeep, readErr)
		}
		before.recordStatusETag(deployment.ID, etag)
	}
	return nil, nil
}

func (p *RepositoryPoller) followedDeployments(newestFirst []pipeline.Deployment) (followed []pipeline.Deployment, leftOut int) {
	var notEnded []pipeline.Deployment
	for _, deployment := range newestFirst {
		if !p.ended(deployment) && !p.goneDeployments[deployment.ID] {
			notEnded = append(notEnded, deployment)
		}
	}
	leftOut = max(0, len(notEnded)-deploymentsToFollow)
	return notEnded[:len(notEnded)-leftOut], leftOut
}

func (p *RepositoryPoller) logLeftOutOfFollow(repository github.Repository, leftOut int) {
	if leftOut == 0 || p.loggedFollowBound[repository.ID] {
		return
	}
	p.log.Warn("the poll follows the statuses of only some deployments not ended of a repository: the newest first", "repository", repository.FullName(), "followed", deploymentsToFollow, "left_out", leftOut)
	p.loggedFollowBound[repository.ID] = true
}

func (p *RepositoryPoller) ended(deployment pipeline.Deployment) bool {
	state, _ := deployment.State()
	return deployment.Status != "" && state.Completed()
}

func (p *RepositoryPoller) pollNewDeployments(ctx context.Context, client *github.Client, repository github.Repository, before *answersBefore, held []pipeline.Deployment) (readErr, err error) {
	listed, etag, readErr := client.DeploymentsIfChanged(ctx, "", before.deploymentsETag)
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	var newestFirst []pipeline.Deployment
	statusETags := map[int64]string{}
	for _, deployment := range p.newDeployments(listed, held) {
		withStatus, _, statusETag, readErr := client.DeploymentStatusIfChanged(ctx, deployment, "")
		if readErr != nil {
			return readErr, nil
		}
		newestFirst = append(newestFirst, withStatus)
		statusETags[deployment.ID] = statusETag
	}
	for _, deployment := range slices.Backward(newestFirst) {
		readErr, err := p.keeper.KeepDeployment(ctx, github.DeploymentChange{Repository: repository, Deployment: deployment})
		if err != nil {
			return nil, err
		}
		p.logReadFailedForKeep(repository, readFailedForADeploymentKeep, readErr)
		before.recordStatusETag(deployment.ID, statusETags[deployment.ID])
	}
	before.deploymentsETag = etag
	return nil, nil
}

func (p *RepositoryPoller) newDeployments(newestFirst, held []pipeline.Deployment) []pipeline.Deployment {
	newestHeld := map[string]int64{}
	for _, deployment := range held {
		newestHeld[deployment.EnvironmentKey()] = max(newestHeld[deployment.EnvironmentKey()], deployment.ID)
	}
	ofANewEnvironment := map[string]int{}
	var newDeployments []pipeline.Deployment
	for _, deployment := range newestFirst {
		environment := deployment.EnvironmentKey()
		if newest, heldAny := newestHeld[environment]; heldAny {
			if deployment.ID > newest {
				newDeployments = append(newDeployments, deployment)
			}
			continue
		}
		if ofANewEnvironment[environment] < deploymentsToReadOfANewEnvironment {
			ofANewEnvironment[environment]++
			newDeployments = append(newDeployments, deployment)
		}
	}
	return newDeployments
}

func (p *RepositoryPoller) pollJobs(ctx context.Context, client *github.Client, repository github.Repository, run github.RunOfCommit, etags *runETags) (readErr, err error) {
	jobs, etag, readErr := client.JobsIfChanged(ctx, run.Run.ID, etags.jobs)
	if errors.Is(readErr, github.ErrNotChanged) {
		return nil, nil
	}
	if readErr != nil {
		return readErr, nil
	}
	held, err := p.heldJobs(ctx, repository, run.HeadSHA)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		if held[job.Job.ID] == p.store.JobAsKept(job.Job) {
			continue
		}
		if err := p.keeper.KeepJob(ctx, job); err != nil {
			return nil, err
		}
	}
	etags.jobs = etag
	return nil, nil
}

func (p *RepositoryPoller) heldJobs(ctx context.Context, repository github.Repository, headSHA string) (map[int64]pipeline.Job, error) {
	runs, err := p.store.Runs(ctx, repository.ID, headSHA)
	if err != nil {
		return nil, err
	}
	held := map[int64]pipeline.Job{}
	for _, heldRun := range runs {
		for _, job := range heldRun.Jobs {
			held[job.ID] = job
		}
	}
	return held, nil
}

func (p *RepositoryPoller) logReadFailedForKeep(repository github.Repository, message string, readErr error) {
	if readErr != nil {
		p.log.Warn(message, "repository", repository.FullName(), "error", readErr)
	}
}

func (p *RepositoryPoller) byID(runs []github.RunOfCommit) map[int64]github.RunOfCommit {
	byID := map[int64]github.RunOfCommit{}
	for _, run := range runs {
		if _, found := byID[run.Run.ID]; !found {
			byID[run.Run.ID] = run
		}
	}
	return byID
}

func (p *RepositoryPoller) logStoreError(ctx context.Context, err error) {
	if ctx.Err() == nil {
		p.log.Error("the poll cannot use the store, ends the pass, and tries again in the next pass", "error", err)
	}
}

type answersBefore struct {
	newestCommitSHA        string
	openPullRequestsETag   string
	openPullRequests       []pipeline.PullRequest
	openWhenReadAlone      map[int]bool
	closedPullRequestsETag string
	newestRunsETag         string
	newestRuns             []github.RunOfCommit
	runsInProgressETag     string
	runsInProgress         []github.RunOfCommit
	etagsOfRuns            map[int64]*runETags
	deploymentsETag        string
	statusETags            map[int64]string
	branchSHAs             map[string]string
	goneBranches           map[string]bool
	readForPushes          map[string]bool
}

func (a *answersBefore) readAloneAsOpen(number int) {
	if a.openWhenReadAlone == nil {
		a.openWhenReadAlone = map[int]bool{}
	}
	a.openWhenReadAlone[number] = true
}

func (a *answersBefore) listsOpenPullRequest(number int) bool {
	return slices.ContainsFunc(a.openPullRequests, func(pullRequest pipeline.PullRequest) bool { return pullRequest.Number == number })
}

func (a *answersBefore) followRuns(runs []github.RunOfCommit) {
	followed := map[int64]*runETags{}
	for _, run := range runs {
		followed[run.Run.ID] = cmp.Or(a.etagsOfRuns[run.Run.ID], &runETags{})
	}
	a.etagsOfRuns = followed
}

func (a *answersBefore) recordNewestCommitOfBranch(branch, sha string) {
	if a.branchSHAs == nil {
		a.branchSHAs = map[string]string{}
	}
	a.branchSHAs[branch] = sha
}

func (a *answersBefore) recordReadForPushes(branch string) {
	if a.readForPushes == nil {
		a.readForPushes = map[string]bool{}
	}
	a.readForPushes[branch] = true
}

func (a *answersBefore) forgetReadsForPushesExcept(branches []string) {
	maps.DeleteFunc(a.readForPushes, func(branch string, _ bool) bool { return !slices.Contains(branches, branch) })
}

func (a *answersBefore) recordGoneBranch(branch string) {
	if a.goneBranches == nil {
		a.goneBranches = map[string]bool{}
	}
	a.goneBranches[branch] = true
}

func (a *answersBefore) recordStatusETag(deploymentID int64, etag string) {
	if a.statusETags == nil {
		a.statusETags = map[int64]string{}
	}
	a.statusETags[deploymentID] = etag
}

func (a *answersBefore) etagsOf(runID int64) *runETags {
	return a.etagsOfRuns[runID]
}

type runETags struct {
	run  string
	jobs string
}

type polledInstallation struct {
	pace                *github.Pace
	callsOfFirstReads   int
	rateLimitUnreadable bool
	nextPassAt          time.Time
}
