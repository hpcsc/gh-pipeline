## Contents
1. Task 1: Keep each deployment status that a webhook brings, and send an update to the open pages of its repository
2. Task 2: Count the commits behind again after a push to the branch of a live deployment
3. Task 3: Mark each commit of the commit list that is live in an environment
4. Task 4: Document the deployment statuses, the pushes to a branch and the marks of the live commits

## Story Reference

From US-013, "See which commit is live in each environment", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-013`).

With webhooks, the board keeps each deployment status that GitHub sends, and the open pages of the repository change
with no reload, as fast as they change for a run. A deployment status that makes a deployment the live deployment of its
environment also gets its commit and the runs of that commit, when the store does not hold them, and its commits
behind its branch, so the new live commit opens in the commits view with its runs. A push to the branch of a live
deployment counts its commits behind again. The commit list of the page of a repository marks each commit that is live
in an environment, for example "Live: production", and links to the environments page.

Story acceptance criteria that this change covers:
- The commit list marks each commit that is live in an environment, for example "Live: production".
- When a deployment status changes on GitHub, the page changes with no reload, as fast as the commits view. (With
  webhooks.)
- Each row names the branch that the live commit was deployed from. It shows how many commits the live commit is behind
  that branch, or "Up to date" when it is the newest commit of the branch. (With webhooks, the count follows each push
  to that branch.)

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
- A board that polls GitHub, in the poll mode or in the local mode, reads no deployment and no branch after the
  backfill.
- A push to a branch keeps no commit of that branch, unless the branch is the default branch, as before.
- The header of a selected commit shows no mark. Only the rows of the commit list do.
- A commit that is live only as an older commit of a push marks no row, because the row of a push shows its newest
  commit.
- The worker reads no deployment from GitHub: a delivery gives the deployment and its status.
- Each environment keeps one row, with no matrix value.

**Deferred:**
- The change of a row with no reload in the poll mode and in the local mode.

## Codebase Context

- The environments page (`internal/server/environments_view.go`) shows the rows of `pipeline.Environments` over
  `Store.Deployments`, and follows the updates of its repository. The store keeps a deployment with
  `Store.KeepDeployments`, which takes a status only when its ID is greater. `liveCommits.toRead` and
  `liveCommits.keep` (`internal/server/live_commits.go`) read, for each live deployment with no commits behind, its commit when the store
  does not hold it, the runs of that commit with no bound by the days to keep runs when the store holds none, and its
  commits behind, and the store keeps them with `Store.KeepDeployedCommit` and `Store.KeepCommitsBehind`. The store
  keeps each commit that a deployment names, with its runs, through the removals of head commits and old runs.
  `Client.Commit`, `Client.Runs`, `Client.WorkflowFiles` and `Client.CommitsBehind` read them from GitHub.
- The worker (`internal/server/worker.go:77-118`) asks each reader of `internal/github` in turn and works the first that
  finds its change. Each reader gives found = false for a delivery of another event (`run_change.go:13-29`,
  `push_change.go:16-38`). `ReadPushChange` gives found = false for a push to a branch other than the default branch,
  and holds only what the worker keeps (`tasks/learnings.md`, "A reader of a webhook delivery gives found = false for a
  delivery that the board ignores"). A delivery that the worker cannot read counts as worked (`worker.go:120-123`).
- `keeper` (`internal/server/keeper.go`) keeps a change through the store and sends one update to the open pages of the
  repository with `updates.send` (`keeper.go:33-75`, `:120-156`). A read that GitHub refuses marks the repository to
  backfill and gives the error as `readErr` (`keeper.go:62-68`), and the worker logs it (`worker.go:125-152`). A keep of
  a repository that the store does not hold changes nothing (`keeper.go:120-127`).
- The App gets the `deployment_status` webhook from its manifest (`internal/github/manifest.go:41-45`). Today the worker
  counts such a delivery as worked and changes nothing (`docs/server.md:1143`).
- The recorded payloads live in `internal/github/testdata`, and the server tests read them through `recordedPayload`
  (`internal/server/worker_test.go:2212-2222`). The push payloads `push_to_the_default_branch.json`,
  `push_to_another_branch.json`, `push_that_creates_a_branch.json`, `push_that_deletes_a_branch.json` and
  `push_of_a_tag.json` exist. A reader reads a go-github payload only through its nil-safe `Get` methods
  (`tasks/learnings.md`, "A reader of internal/github reads a go-github payload only through its Get methods").
- `commitsView.pushRowsOf` and `openPullRequestRowsOf` build the rows of the commit list (`commits_view.go:169-199`), and
  `shownPipeline` carries what a row shows (`commits_view.go:272-288`). The rows stand inside `#commits`, which each
  update swaps (`templates/commits.html:106-126`). The chip `+N in push` is the pattern of a mark of a row
  (`commits.html:114`).
- The methods `KeepDeployment` and `KeepCommitsBehind` of `keeper` are exported because `poll.Keeper`, an interface of
  `internal/poll`, can take them; `poll.Keeper` does not hold them in this change, so the planned design names them as
  exported on purpose.
- Words: a deployment change is the deployment and the status that one `deployment_status` delivery gives; a branch
  change is a branch whose newest commit one push changed.

## Tasks

### Task 1: Keep each deployment status that a webhook brings, and send an update to the open pages of its repository

**Behavior:** `github.ReadDeploymentChange` reads a `deployment_status` delivery. The worker gives the change to
`keeper.KeepDeployment`, which keeps the deployment with its status, sends an update to the open pages of the
repository, and then reads the deployed commit, its runs and its commits behind of each live deployment that has no
commits behind.

**Acceptance Criteria:**
- [x] `ReadDeploymentChange` gives the repository with its installation, and the deployment with its ID, environment,
  SHA, ref with no `refs/heads/`, creation time, and the state, ID and creation time of the status of the delivery. It
  gives found = false for any other event, and an error for a payload that is not JSON. A payload with no deployment or
  no status gives found = false.
- [x] A `deployment_status` delivery of a repository that the store holds keeps the deployment with its status, also a
  deployment that the store did not hold, and counts as worked.
- [x] A delivery of a repository that the store does not hold changes nothing, reads nothing from GitHub and sends no
  update.
- [x] A delivery whose status is older than the held status, by its ID, leaves the held status, also when the same
  delivery comes twice.
- [x] After the keep, the open pages of the repository get an update with no read of GitHub on that path, so the
  environments page shows the new status within the time in which a new job shows.
- [x] When the keep makes a deployment the live deployment of its environment, the keeper reads its commit and the runs
  of that commit when the store does not hold them, and its commits behind, through `liveCommits.toRead` and `liveCommits.keep`. The
  store keeps them, and the open pages get one more update, so the new live commit opens in the commits view with its
  runs.
- [x] When GitHub refuses one of those reads, the store keeps the deployment as the delivery gives it, the log names the
  repository, the delivery and the cause, and the keeper marks the repository to backfill. The delivery counts as
  worked.
- [x] A `deployment_status` delivery that the worker cannot read is logged with its delivery ID, counts as worked, and
  the next delivery is worked.

**Affected Files/Modules:**
- `internal/github/deployment_change.go` — new: `DeploymentChange` and `ReadDeploymentChange`
- `internal/github/deployment_change_test.go` — new: `TestDeploymentChange`
- `internal/github/testdata/deployment_status_success.json` — new: a recorded `deployment_status` payload
- `internal/server/keeper.go` — `KeepDeployment`
- `internal/server/worker.go` — the `deployment_status` delivery
- `internal/server/worker_test.go` — the group `deployment_status`, and the event in the group of deliveries that the
  worker cannot read

**Patterns to Follow:**
- `internal/github/run_change.go:1-29`
- `internal/github/push_change.go:1-38`
- `internal/github/push_change_test.go:1-77`
- `internal/server/worker.go:77-152`
- `internal/server/keeper.go:33-75`
- `internal/server/worker_test.go:107-251`
- `internal/server/worker_test.go:1843-1885`
- `internal/server/worker_test.go:2212-2222`
- `tasks/learnings.md`, "A time limit of a criterion must hold the sum of the GitHub timeouts on its path"
- `tasks/learnings.md`, "Plan the worker work of one delivery kind in one task"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `ReadRunChange` and `keeper.KeepRun` (`run_change.go:13-29`, `keeper.go:33-75`) read a delivery
and keep it with reads of GitHub; the variation is a keep that sends its update before its reads, and reads only for the
deployment that the rule of the environments makes live.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/ ./internal/server/` passes.

**Depends on:** None

### Task 2: Count the commits behind again after a push to the branch of a live deployment

**Behavior:** `github.ReadBranchChange` reads a push delivery of any branch. The worker gives the change to
`keeper.KeepCommitsBehind`, which reads again the commits behind of each live deployment of that branch, keeps them and
sends an update. A push to the default branch also keeps its commits, as before.

**Acceptance Criteria:**
- [x] `ReadBranchChange` gives the repository and the branch of a push to any branch, also of a push that creates or
  deletes a branch. A push of a tag, and a delivery of another event, give found = false. A payload with no repository
  gives found = false.
- [x] After a push to the branch of a live deployment, the commits behind of each live deployment of that branch come
  from a new read of GitHub, the store keeps them, and the open pages of the repository get an update.
- [x] A push to the default branch keeps the commits of the push, as before, and also counts again the live deployments
  of the default branch.
- [x] A push to a branch with no live deployment, and a push of a repository that the store does not hold, read nothing
  from GitHub for the count.
- [x] After a push that deletes the branch of a live deployment, its row shows that the commit is not on the branch.
- [x] When GitHub refuses the read of a count, the store keeps the count before, the log names the repository, the
  delivery and the cause, and the keeper marks the repository to backfill. The delivery counts as worked.

**Affected Files/Modules:**
- `internal/github/branch_change.go` — new: `BranchChange` and `ReadBranchChange`
- `internal/github/branch_change_test.go` — new: `TestBranchChange`
- `internal/server/live_commits.go` — `keepCommitsBehind`, the count again of the live deployments of one branch
- `internal/server/keeper.go` — `KeepCommitsBehind`
- `internal/server/worker.go` — a push delivery gives its branch change, and for the default branch its push
- `internal/server/worker_test.go` — the group `push`

**Patterns to Follow:**
- `internal/github/push_change.go:1-38`
- `internal/github/push_change_test.go:1-77`
- `internal/server/keeper.go:120-156`
- `internal/server/worker.go:77-152`
- `internal/server/worker_test.go:791-1166`
- `task:1`
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `ReadPushChange` and `keeper.KeepPush` (`push_change.go:16-38`, `keeper.go:120-156`) read a push
and keep it; the variation is one push delivery that two keeps work, and a reader that takes the push of every branch.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/ ./internal/server/` passes.

**Depends on:** Task 1

### Task 3: Mark each commit of the commit list that is live in an environment

**Behavior:** Each row of the pushes and of the open pull requests on the page of a repository marks the environments
whose live commit is the commit of the row. The page links to the environments page of its repository.

**Acceptance Criteria:**
- [ ] A row whose commit is the live commit of one or two environments shows "Live: " and their names, in the order of
  `pipeline.Environments`, for example "Live: production" or "Live: production, staging".
- [ ] A row whose commit is the live commit of three or more environments shows "Live in N environments", and the names
  of all of them in the title of the mark.
- [ ] A commit of a newer deployment that is in progress or failed gets no mark.
- [ ] The marks stand inside the list that each update swaps, so a deploy that makes a new live commit moves the mark
  with no reload.
- [ ] The page of a repository and the page of a commit link to the environments page of the repository.
- [ ] The marks show in the local mode as with a GitHub App.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the live environments of each row, and the address of the environments page
- `internal/server/templates/commits.html` — the mark of a row, and the link to the environments page
- `internal/server/commits_view_test.go` — the groups `pushes` and `open pull requests`, and the link

**Patterns to Follow:**
- `internal/server/commits_view.go:142-199`
- `internal/server/commits_view.go:272-288`
- `internal/server/templates/commits.html:106-126`
- `internal/server/commits_view_test.go:250-472`
- `internal/server/commits_view_test.go:473-607`

**Testable:** Yes

**Certainty:** high — `pushRowsOf` and the chip `+N in push` (`commits_view.go:169-180`, `commits.html:114`) mark a row
from data of the store, and the marks take the rule of `pipeline.Environments` as it is.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes. A look at the commit list in headless
Chrome, at a width of 540 and of 1280, as `tasks/learnings.md` tells in "Look at a page of internal/server with a dump
test and headless Chrome".

**Depends on:** None

### Task 4: Document the deployment statuses, the pushes to a branch and the marks of the live commits

**Behavior:** `docs/server.md` tells what a `deployment_status` delivery and a push to the branch of a live deployment
change, what they cost, and what the marks of the commit list show.

**Acceptance Criteria:**
- [ ] "The Work of a Delivery" no longer says that a `deployment_status` delivery changes nothing, and a section tells
  what such a delivery keeps, its order by the ID of the status, the reads of a new live commit, and a refused read.
- [ ] "A Push" tells that a push to any branch counts again the commits behind of each live deployment of that branch.
- [ ] "The Page of a Repository" tells the marks of the live commits and the link to the environments page.
- [ ] "Updates With No Reload" names the deployment statuses and the pushes to a branch among the changes that send an
  update.
- [ ] "The Calls to GitHub" gives the calls of a deployment status, with the reads of a new live commit (its commit, its
  runs with their jobs and workflow files, and its compare), and of a push to the branch of a live deployment.
- [ ] The environments page says that, with webhooks, a row changes with no reload. A search of the file for `deploy`
  and `push` finds no statement that this change made false.

**Affected Files/Modules:**
- `docs/server.md` — "The Work of a Delivery", "A Push", "The Page of a Repository", "Updates With No Reload", "The
  Calls to GitHub", the environments page

**Patterns to Follow:**
- `docs/server.md:1084-1228`
- `docs/server.md:818-871`
- `docs/server.md:1627-1659`

**Testable:** No

**Certainty:** high — "A Push" and "A Pull Request" (`docs/server.md:1189-1283`) tell each delivery kind in the same
way.

**Blast radius:** low

**Verification:** Read the changed sections against the code of Tasks 1 to 3.

**Depends on:** Task 2, Task 3

## Summary

- 4 tasks. The worker work of each delivery kind is one task (Tasks 1 and 2), so each kind changes `worker.go` and
  `keeper.go` in one commit. Task 2 depends on Task 1 because both change the same files of the worker. The marks
  (Task 3) depend on no other task of this change. The documentation comes last.
- The change stands alone under five tasks: together with the poll of the deployments and of the branches, it holds 9
  tasks, the worker and the poll, and about 20 weighted files.
- Story criteria covered: the marks of the commit list (Task 3), the change of a page with no reload after a deployment
  status with webhooks (Task 1), and the commits behind that follow each push to the branch with webhooks (Task 2).
- Deferred: the change of a row with no reload in the poll mode and in the local mode.
