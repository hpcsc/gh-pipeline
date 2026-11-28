## Contents
1. Task 1: Read the newest commit of a branch with the SHA that the read before gave
2. Task 2: Keep each new deployment that the newest deployments of a repository list
3. Task 3: Follow the newest status of each deployment that has not ended
4. Task 4: Count the commits behind again when the newest commit of the branch of a live deployment changes
5. Task 5: Document the poll of the deployments and of the branches, and its cost

## Story Reference

From US-013, "See which commit is live in each environment", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-013`).

In the poll mode and in the local mode, no webhook tells the board of a deployment status or of a push to a branch. Each
pass of the poll reads, for each repository, the 100 newest deployments with the ETag of the answer before, the newest
status of each new deployment and of each deployment that has not ended, and the newest commit of each branch of a live
deployment with the SHA that the pass before read. Each change goes to the keeper, as a delivery of the same kind does,
so the open pages of the repository change with no reload, within the time of a pass, as for a run. GitHub counts no
call for an answer of 304, so a pass in which nothing changed costs no call.

Story acceptance criteria that this change covers:
- When a deployment status changes on GitHub, the page changes with no reload, as fast as the commits view. (In the poll
  mode and in the local mode.)
- Each row names the branch that the live commit was deployed from. It shows how many commits the live commit is behind
  that branch, or "Up to date" when it is the newest commit of the branch. (In the poll mode and in the local mode, the
  count follows the branch.)

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run.
  - A board for a team that reads with the token of one person. A board that more than one person uses needs the
    GitHub App.
  - Logs. The board and the CLI link to GitHub for them.
  - Alerts, and charts of trends over many weeks.
  - CI systems other than GitHub Actions.
- The poll reads no list of environments. A new environment shows from its first deployment among the 100 newest
  deployments of the repository.
- An environment that someone deletes on GitHub keeps its row, as with webhooks.
- The rule of the wait between two passes, the unused share of the rate limit and the stop at one half of the local
  mode do not change: the new reads count as the other reads of a pass.
- A board with webhooks does not poll.
- The poll keeps no commit of a branch other than the default branch.

**Deferred:** None.

## Codebase Context

- `poll.RepositoryPoller` (`internal/poll/repository_poller.go`) reads each repository in `pollChanges`
  (`repository_poller.go:228-241`), one read after the other: the push, the open pull requests, the runs, the pull
  requests that the open list left out, and the closed pull requests. The first read that GitHub refuses ends the reads
  of that repository for the pass, and the log names it once (`repository_poller.go:129-160`). `answersBefore`
  (`repository_poller.go:517-556`) holds the ETags and the SHA that the pass before read; an ETag is used again only
  after the keeper kept the change of its answer. The first pass after a start asks with no ETag.
- `pollRuns` keeps the runs that a list changed and follows each run not completed with an ETag of its own
  (`repository_poller.go:370-455`). A run that GitHub answers with 404 is read no more until the next start
  (`repository_poller.go:418-423`). `pollPush` reads the newest commit of the default branch with the SHA before
  (`repository_poller.go:243-267`) through `Client.NewestCommitIfChanged` (`internal/github/client.go:107-122`), which
  reads `HEAD` and gives `ErrNotChanged` for a 304 and no SHA for a 409.
- `poll.Keeper` (`repository_poller.go:25-30`) is the keeper of `internal/server`. `keeper.KeepDeployment` keeps a
  `github.DeploymentChange`, and for a new live deployment reads its commit and the runs of that commit when the store
  does not hold them, and its commits behind, so the new live commit opens in the commits view with its runs. The
  calls of those reads count in the pass, as the reads of a new run do. `keeper.KeepCommitsBehind` reads again the
  commits behind of each live deployment of a `github.BranchChange`. Both send the updates and mark the repository to
  backfill after a refused read.
  `Client.DeploymentsIfChanged` and `Client.DeploymentStatusIfChanged` read with an ETag. `Store.Deployments` and
  `pipeline.Environments` give the deployments and the live deployment of each environment.
- The pace counts the calls of a pass from the calls that GitHub counted for the clients of an installation
  (`repository_poller.go:100-115`), less the first read of each repository (`tasks/learnings.md`, "A pace of polls by a
  rate limit leaves out the calls of the first read of each repository"). In the local mode, each read goes through the
  stop at one half of the rate limit of the token. At one half of the limit, a change shows within 60 seconds only while
  a pass counts about 40 calls or fewer (`tasks/learnings.md`, "At one half of the limit, the poll of the local mode
  shows a change within 60 seconds only while a pass counts about 40 calls or fewer").
- The tests of `internal/poll` run a board through `server.New` in `testing/synctest`, with the fake GitHub of
  `internal/poll/fake_github_test.go`, which answers 404 to each request that a test does not name. The builders
  `gitHubOfPolledPayments` and `gitHubOfLocalPayments` (`repository_poller_test.go:73-89`) give the answers of a pass;
  they get the answers of the new reads, so the tests of the rate limit keep their counts of calls. The tests of
  `internal/poll` do not kill a mutant of `internal/server` (`tasks/learnings.md`, "clerk mutants judges a mutant only
  with the tests of its package").
- At the last task, `clerk finish` refuses a method of an exported interface whose only caller is in its package while
  another package implements it, such as the new methods of `poll.Keeper` (`tasks/learnings.md`, "clerk finish of the
  last task refuses an exported method of an interface that only the standard library calls"). The planned design names
  them.
- A 304 answer costs no call of the rate limit, and `GET /repos/{owner}/{repo}/commits/HEAD` with the quoted SHA before
  in `If-None-Match` answers 304 while the default branch does not move (`tasks/learnings.md`, "A 304 answer of GitHub
  costs no call of the rate limit"). Nobody checked live that the same holds for a branch other than `HEAD`.

## Tasks

### Task 1: Read the newest commit of a branch with the SHA that the read before gave

**Behavior:** `Client.NewestCommitOfBranchIfChanged` gives the SHA of the newest commit of one branch, and
`ErrNotChanged` when it is the SHA that the read before gave.

**Acceptance Criteria:**
- [x] The read asks for the newest commit of the branch with the quoted SHA before in `If-None-Match`, and gives
  `ErrNotChanged` for a 304.
- [x] A branch whose name holds a slash, for example `release/1.2`, is read as one branch.
- [x] A branch that GitHub does not hold (422) gives no SHA and no error, so a deleted branch counts as a change once.
  A 404 gives `ErrNotFound`, a refused read of the repository.
- [x] Each other refusal goes through `explain`, so a used-up rate limit gives a `RateLimitRefusal`.
- [x] `NewestCommitIfChanged` gives the same answers as before for the default branch.

**Affected Files/Modules:**
- `internal/github/client.go` — `NewestCommitOfBranchIfChanged`
- `internal/github/client_test.go` — the group `newest commit of a branch if changed`

**Patterns to Follow:**
- `internal/github/client.go:107-122`
- `internal/github/client_test.go:1590-1618`
- `tasks/learnings.md`, "Plan a read of github.Client and its errors as one task"

**Testable:** Yes

**Certainty:** high — `NewestCommitIfChanged` (`client.go:107-122`) reads the newest commit of `HEAD` with the SHA
before, and this read names a branch in place of `HEAD`.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/` passes.

**Depends on:** None

### Task 2: Keep each new deployment that the newest deployments of a repository list

**Behavior:** After the closed pull requests, a pass reads the 100 newest deployments of the repository with the ETag of
the answer before. For each new deployment that it must show, it reads its newest status, and the keeper keeps the
deployment as for a `deployment_status` delivery.

**Acceptance Criteria:**
- [x] The pass reads the deployments after each other read of the repository, so a refusal of the deployments changes
  none of the other reads of the pass.
- [x] A listed deployment that the store does not hold is new when its ID is greater than the ID of each deployment that
  the store holds for its environment. For an environment of which the store holds no deployment, the 10 newest listed
  deployments of that environment are new. The pass reads the newest status of each new deployment with no ETag, and
  gives the deployment to `Keeper.KeepDeployment`, also a deployment with no status. It reads every status of the
  answer before it keeps any, and keeps the new deployments oldest first, with none that is older than a newer one of
  its environment with the status `success`.
- [x] A listed deployment that is not new is not read.
- [x] An answer of 304 changes nothing. The pass keeps the ETag of the list only after the keeper kept each new
  deployment of the answer.
- [x] A 404 of the list gives no deployment and no warning. A 403 or another refusal ends the reads of the repository
  for the pass with the warning of a repository that the poll cannot read, and the next pass reads it again.
- [x] A refused read of the status of a new deployment ends the reads of the repository for the pass in the same way,
  and keeps no ETag of the list.
- [x] A pass that keeps a deployment sends an update to the open pages of its repository, so the environments page
  shows the deployment within the time of a pass, as a new run shows.
- [x] The first pass after a start asks with no ETag, so it keeps each deployment that GitHub created while the board
  was stopped.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the read of the deployments in `pollChanges`, and `Keeper.KeepDeployment`
- `internal/poll/repository_poller_test.go` — the group `deployments`, and the answers of the new read in the builders
  of a pass
- `internal/poll/fake_github_test.go` — answers of the deployments and of the status of a deployment

**Patterns to Follow:**
- `internal/poll/repository_poller.go:228-241`
- `internal/poll/repository_poller.go:370-410`
- `internal/poll/repository_poller.go:517-556`
- `internal/poll/repository_poller_test.go:73-170`
- `internal/poll/repository_poller_test.go:715-851`
- `internal/poll/fake_github_test.go:210-257`
- `tasks/learnings.md`, "A test of internal/server runs the board in testing/synctest, on an in-memory listener"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `pollRuns` keeps the runs that the list of the newest runs changed (`repository_poller.go:370-410`);
the variation is a choice of the listed deployments to read from what the store holds for each environment.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/ ./internal/server/ ./internal/cli/` passes.

**Depends on:** None

### Task 3: Follow the newest status of each deployment that has not ended

**Behavior:** A pass reads the newest status of each deployment that the store holds as not ended, with the ETag of the
answer before, and the keeper keeps a changed status.

**Acceptance Criteria:**
- [x] A deployment has not ended when it has no status, or its state is queued or in progress. A deployment with the
  status `success`, `failure`, `error` or `inactive` is not read.
- [x] Each read of a status sends the ETag of the answer before for that deployment. A 304 changes nothing. A changed
  status goes to `Keeper.KeepDeployment`, and the pass keeps the ETag after the keep.
- [x] A deployment whose statuses GitHub answers with 404 is read no more until the next start, and the log tells it
  once with the repository and the deployment.
- [x] A refused read ends the reads of the repository for the pass, with the warning of a repository that the poll
  cannot read, and keeps no ETag of that answer.
- [x] A status that makes a deployment the live deployment of its environment shows on an open environments page within
  the time of a pass, and its commit opens in the commits view with its runs after the reads of the keeper.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the deployments followed, and their ETags in `answersBefore`
- `internal/poll/repository_poller_test.go` — the group `deployments not ended`
- `internal/poll/fake_github_test.go` — answers of the status of a deployment with an ETag

**Patterns to Follow:**
- `internal/poll/repository_poller.go:411-479`
- `internal/poll/repository_poller.go:541-556`
- `internal/poll/repository_poller_test.go:171-295`
- `task:2`
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — the runs not completed get their own ETags and a 404 ends their follow
(`repository_poller.go:411-479`); the variation is a set to follow that comes from the state of each deployment of the
store, not from a query of the store.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/ ./internal/server/` passes.

**Depends on:** Task 2

### Task 4: Count the commits behind again when the newest commit of the branch of a live deployment changes

**Behavior:** A pass reads the newest commit of each branch of a live deployment of the repository, with the SHA that
the pass before read. When it changed, the keeper counts again the commits behind of each live deployment of that
branch, as for a push delivery.

**Acceptance Criteria:**
- [x] The branches are the branches of the live deployments of `pipeline.Environments` over the deployments of the
  store, each read once in a pass.
- [x] A read that GitHub answers with 304 changes nothing. A new SHA goes to `Keeper.KeepCommitsBehind`, and the pass
  keeps the SHA after the keep.
- [x] The first pass after a start reads each branch with no SHA before, so it counts again each live deployment, also
  after a stop of the board.
- [x] A branch that GitHub no longer holds goes to the keeper once, so its rows show that the commit is not on the
  branch, and the poll reads it no more until the next start, because GitHub counts each answer of 422.
- [x] A refused read ends the reads of the repository for the pass, with the warning of a repository that the poll
  cannot read, and keeps no SHA of that answer.
- [x] A push to the branch of a live deployment shows its new count on an open environments page within the time of a
  pass.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the read of the branches of the live deployments, and `Keeper.KeepCommitsBehind`
- `internal/poll/repository_poller_test.go` — the group `branches of live deployments`
- `internal/poll/fake_github_test.go` — answers of the newest commit of a branch

**Patterns to Follow:**
- `internal/poll/repository_poller.go:243-267`
- `internal/poll/repository_poller_test.go:296-443`
- `task:1`
- `task:2`
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `pollPush` reads the newest commit of the default branch with the SHA before
(`repository_poller.go:243-267`); the variation is one read for each branch of a live deployment, and a deleted branch
that counts as a change once.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/ ./internal/server/` passes.

**Depends on:** Task 1, Task 2

### Task 5: Document the poll of the deployments and of the branches, and its cost

**Behavior:** `docs/server.md` and `docs/design.md` tell what the poll reads of the deployments and of the branches, what
it costs, and how fast a change shows.

**Acceptance Criteria:**
- [x] The table of the reads in "The Poll of the Repositories" lists the 100 newest deployments, the newest status of
  each new deployment and of each deployment that has not ended, and the newest commit of each branch of a live
  deployment, each with what it asks with and what the poll then does.
- [x] No sentence of `docs/server.md` or `docs/design.md` says that the poll reads no deployment. "Poll Mode" in
  `docs/design.md` tells the reads of the deployments and of the branches.
- [x] "The Calls to GitHub" gives the reads of a pass for these, the calls of a deploy with the reads of a new live
  commit (its commit, its runs with their jobs and workflow files, and its compare), the calls of a push to the branch
  of a live deployment, and the example of 20 repositories with the new count of reads.
- [x] "The Reads of the Local Mode" and "The Wait Between Two Passes" tell that these reads count as the other reads of
  a pass.
- [x] `docs/design.md` lists, in "The Data From GitHub", the list of the environments, the 100 newest deployments of a
  repository, the newest status of a deployment, and the newest commit of a branch, with the `deployment_status` and
  `push` webhooks that change them. Its row of the table `deployments` names the columns that the store holds.
- [x] The environments page in `docs/server.md` says that a row changes with no reload in each mode. A search of both
  files for `deploy` finds no statement that this change made false.

**Affected Files/Modules:**
- `docs/server.md` — "The Poll of the Repositories", "The Reads of the Local Mode", "The Wait Between Two Passes", "The
  Calls to GitHub", the environments page
- `docs/design.md` — "The Data From GitHub", "Poll Mode", "The Store"

**Patterns to Follow:**
- `docs/server.md:1337-1432`
- `docs/server.md:1660-1705`
- `docs/design.md:38-50`
- `docs/design.md:260-297`
- `tasks/learnings.md`, "A poll-mode change makes statements of docs/server.md false that were true only with webhooks"

**Testable:** No

**Certainty:** high — the table of the reads of a pass and the calls of a pass (`docs/server.md:1337-1432`, `:1660-1705`)
tell each read of the poll in the same way.

**Blast radius:** low

**Verification:** Read the changed sections against the code of Tasks 1 to 4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The read of a branch (Task 1) comes first because the count of a branch (Task 4) uses it. The new deployments
  (Task 2) come before the deployments not ended (Task 3), because Task 3 follows the deployments that Task 2 keeps. The
  documentation comes last.
- Story criteria covered: the change of a page with no reload after a deployment status in the poll mode and in the
  local mode (Tasks 2 and 3), and the commits behind that follow the branch in those modes (Tasks 1 and 4).
- Deferred: none.
