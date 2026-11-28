## Contents
1. Task 1: Read the commits behind a branch from GitHub
2. Task 2: Keep the commit of each deployment with its runs, out of reach of the removals of the store
3. Task 3: Read the commit, its runs and its commits behind for each live deployment in the backfill
4. Task 4: Show the branch and the commits behind of each live commit, and open each live commit in the commits view
5. Task 5: Document the commits of the live deployments, their runs and their cost

## Story Reference

From US-013, "See which commit is live in each environment", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-013`).

For each live deployment whose count of commits behind the board has not read, the board reads the commit of the
deployment, the runs of that commit, and the count of commits that the branch of the deployment holds after it. The
store keeps them. The store keeps the commit of each deployment that it holds, with the runs of that commit: the removal
of the head commits of pull requests, the trim of old deployments and the deletion of old runs leave such a commit and
its runs. So each live commit opens in the commits view with its runs, also a commit of a release branch, a commit
older than the days to keep runs, and a commit that only a deploy names. Each row of the environments page shows the
subject of its live commit, the branch of the deploy, and "Up to date", "N commits behind" or "Not on the branch". In
this change, the backfill makes these reads.

Story acceptance criteria that this change covers:
- An environments page lists each environment that a job of the repository deployed to. Each row shows the live
  commit, which is the commit of the last successful deploy. The row gives its short SHA, its subject and the time of
  the deploy. (The subject of every live commit.)
- Each row names the branch that the live commit was deployed from. It shows how many commits the live commit is behind
  that branch, or "Up to date" when it is the newest commit of the branch. (The count at the time of the read.)
- A selected live commit opens in the commits view. (Every live commit, with its runs.)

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
- The board reads no commit and no run for a newer deployment. Its short SHA opens in the commits view only when the
  store holds its commit for another reason.
- The commit list of the page of a repository does not list a commit that the store keeps only for a deployment. Such
  a commit opens from the environments page, and no row of the list is selected.
- The count of commits behind is the count at the time of the read. A push to the branch after the read changes no
  count.
- The store does not decide whether the default branch holds a commit that it keeps for a deployment: it keeps such a
  commit as a commit off the default branch.
- A deploy whose SHA has no runs on GitHub, for example a merge SHA that only a pull_request run deploys, opens with no
  runs.
- Each environment keeps one row, with no matrix value.

**Deferred:**
- A count of commits behind that follows each push to the branch, and a row that changes with no reload when a
  deployment goes live.

## Codebase Context

- The environments page (`internal/server/environments_view.go`) shows the rows of `pipeline.Environments` over
  `Store.Deployments`. A short SHA links to the page of its commit on the board when `Store.Commit` finds the commit,
  and else to GitHub. `Store.Deployments` gives the subject of a deployment from the commit that the store holds for its
  SHA. The store is at version 4, and `deployments` is one of the tables of the backfill.
- The page of a commit (`internal/server/commits_view.go:201-239`) opens each commit that `Store.Commit` finds, with its
  runs from `Store.Runs` and its workflow files, and answers 404 for any other. A commit off the default branch with no
  pull request gets the start point "Push" (`commits_view.go:233-237`, `:398-420`).
- The store removes commits off the default branch in three statements: the old head commit of a pull request
  (`oldHeadCommitStatement`, `store.go:1156-1163`, which `KeepOpenPullRequest` and `DeletePullRequest` run), and each
  head commit that no open pull request needs (`unneededHeadCommitsStatement`, `store.go:1165-1171`, which
  `DeletePullRequestsExcept` runs at the end of each backfill). The deleter removes each run that GitHub created before
  the days to keep runs, every hour (`DeleteRunsCreatedBefore`, `store.go:888-895`; `internal/server/deleter.go:21-33`).
  A run goes with its commit through `ON DELETE CASCADE`.
- `KeepOpenPullRequest` keeps a commit off the default branch with its runs and files in one `writeLocked` transaction
  (`store.go:549-588`); `keepRuns` keeps each run at the newer state (`store.go:394-443`).
- `Client.Commit` reads one commit and gives `ErrUnknownRef` for a 422 (`internal/github/client.go:55-67`).
  `Client.Runs` reads every run of a SHA with its jobs, and leaves out each run created before the time that it gets
  (`client.go:243-269`). `Client.WorkflowFiles` reads each path once (`client.go:271-284`). The keeper reads the head
  commit of a pull request and its runs and files in the same way (`internal/server/keeper.go:158-172`, `:231-245`).
  `CommitsOfPush` reads a compare and handles its 404 (`client.go:124-144`). A compare answer has `status`
  (`identical`, `ahead`, `behind`, `diverged`) and `ahead_by`. The compare fixtures `compare_ahead.json`,
  `compare_identical.json`, `compare_behind.json`, `compare_diverged.json` and `compare_no_common_ancestor.json` exist.
- A version step of the store drops and creates again each table of `backfillTables`, so every repository gets a new
  backfill (`store.go:26-30`, `:1185-1209`). That is how existing stores get the commits of their live deployments.
- The counts of the log lines of a backfill count each kept row once, after the keep (`tasks/learnings.md`, "The counts
  of a backfill log line count each kept row once, after the keep").
- A check outside the write lock must not lead to a keep that can insert (`tasks/learnings.md`, "A worker check outside
  the write lock must not lead to a keep that can insert").
- Words: the deployed commit is the commit of one deployment; the commits behind are the commits that the branch of a
  deploy holds after the deployed commit.

## Tasks

### Task 1: Read the commits behind a branch from GitHub

**Behavior:** `Client.CommitsBehind` compares a commit with a branch, and gives how many commits the branch holds after
the commit, or that the branch does not hold the commit.

**Acceptance Criteria:**
- [ ] `identical` gives a count of 0 on the branch. `ahead` gives `ahead_by` on the branch.
- [ ] `behind` and `diverged` give a commit that is not on the branch.
- [ ] A 404, for a branch that GitHub does not hold or a commit with no common ancestor, gives a commit that is not on
  the branch and no error.
- [ ] A branch whose name holds a slash, for example `release/1.2`, is compared as one branch.
- [ ] The read asks GitHub for one commit of the compare, because the count needs only `status` and `ahead_by`.
- [ ] Each other refusal goes through `explain`, so a used-up rate limit gives a `RateLimitRefusal`, and a 401 gives
  `ErrTokenRefused`.

**Affected Files/Modules:**
- `internal/github/client.go` — `CommitsBehind`
- `internal/github/client_test.go` — the group `commits behind`, with the compare fixtures

**Patterns to Follow:**
- `internal/github/client.go:124-144`
- `internal/github/client.go:392-412`
- `internal/github/client_test.go:807-900`
- `internal/github/client_test.go:1069-1226`
- `tasks/learnings.md`, "Plan a read of github.Client and its errors as one task"

**Testable:** Yes

**Certainty:** medium — `CommitsOfPush` and `PushedWith` (`client.go:124-144`, `:392-412`) read a compare and handle its
404; the variation is a compare whose `status` decides whether the branch holds the commit.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/` passes.

**Depends on:** None

### Task 2: Keep the commit of each deployment with its runs, out of reach of the removals of the store

**Behavior:** The store keeps the deployed commit of a deployment that it holds, with the runs and the workflow files of
that commit, and the commits behind of the deployment. Each commit that a deployment of the store names stays, with its
runs, through the removals of head commits, the trim of old deployments and the deletion of old runs. The tables of the
store get version 5.

**Acceptance Criteria:**
- [ ] `pipeline.Deployment` holds the commits behind that the board read for it, as a `pipeline.CommitsBehind` with a
  count and whether the branch holds the commit, or none.
- [ ] `Store.KeepDeployedCommit` keeps the commit of a deployment that the store holds, with the runs and the workflow
  files that it gets. A commit that the store did not hold becomes a commit off the default branch. A commit that the
  store holds keeps whether it is a commit of the default branch. Each run is kept at the newer state, as for the runs
  of a commit.
- [ ] `Store.KeepCommitsBehind` keeps the commits behind of a deployment that the store holds.
- [ ] Both keep nothing for a deployment that the store does not hold, also when the trim removes it during the reads,
  and check it inside the write lock of the keep.
- [ ] `Store.Deployments` gives each deployment with its commits behind, and with no commits behind when the board read
  none. A keep of a newer status keeps the commits behind of the deployment.
- [ ] The removal of the old head commit of a pull request, of the head commits that no open pull request needs, and of
  the commits of the deployments that the trim removes, leaves each commit that a deployment of the store names, with
  its runs. A commit off the default branch that no open pull request and no deployment of the store needs is removed,
  also after the trim removes the last deployment that named it.
- [ ] `Store.DeleteRunsCreatedBefore` keeps each run of a commit that a deployment of the store names, and deletes each
  other run created before the time that it gets. Its count names only the runs that it deleted.
- [ ] A store of version 4 or older opens with no deployment, keeps its installations, repositories and deliveries, and
  gives every repository to backfill. A store of a newer version stops the open as before.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — `Deployment.Behind` and the new type `CommitsBehind`
- `internal/store/store.go` — `version` 5, the commits behind of a deployment, `KeepDeployedCommit`,
  `KeepCommitsBehind`, and the commits and runs that deployments keep in `oldHeadCommitStatement`,
  `unneededHeadCommitsStatement`, the trim of `KeepDeployments` and `DeleteRunsCreatedBefore`
- `internal/store/store_test.go` — the version group of `open`, the groups `keep deployed commit` and `keep commits
  behind`, and the commits of deployments in the groups `keep open pull request`, `delete pull request`, `delete pull
  requests except`, `keep deployments` and `delete runs created before`

**Patterns to Follow:**
- `internal/store/store.go:549-588`
- `internal/store/store.go:394-443`
- `internal/store/store.go:862-895`
- `internal/store/store.go:1156-1171`
- `internal/store/store.go:1185-1209`
- `internal/store/store_test.go:2458-2712`
- `internal/store/store_test.go:3104-3297`
- `tasks/learnings.md`, "A store transaction that reads before it writes ignores busy_timeout"
- `tasks/learnings.md`, "A worker check outside the write lock must not lead to a keep that can insert"

**Testable:** Yes

**Certainty:** medium — `KeepOpenPullRequest` keeps a commit off the default branch with its runs, and the head-commit
statements remove such commits (`store.go:549-588`, `:1156-1171`); the variation is a commit that deployments keep, which
three removals and the deletion of old runs must leave.

**Blast radius:** high — a version step of the tables, and a change of what the removal of head commits and the
deletion of old runs delete.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/ ./internal/server/` passes.

**Depends on:** None

### Task 3: Read the commit, its runs and its commits behind for each live deployment in the backfill

**Behavior:** After the deployments, the backfill reads, for each environment whose live deployment has no commits
behind, the deployed commit, its runs and its commits behind, through `liveCommits`, and the store keeps them.

**Acceptance Criteria:**
- [ ] The live deployments come from `pipeline.Environments` over the deployments of the store.
- [ ] The backfill takes the commit from the store when the store holds it, and else reads it from GitHub. A commit that
  GitHub does not know (404 or 422) is not kept, and the backfill goes on to the count.
- [ ] When the store does not hold the commit, or holds no run of it, the backfill reads every run of its SHA with the
  jobs of each, with no bound by the days to keep runs, and the workflow file of each path of those runs, once for each
  path. The store keeps the commit with them.
- [ ] A commit that the store holds with runs is not read again, so a live commit among the commits of the backfill
  costs no read of a commit or of runs.
- [ ] Then the backfill reads the commits behind the branch of the deployment, and the store keeps them.
- [ ] A refusal of one of these reads stops the backfill as a refusal of a commit does, and the backfill starts again
  within an hour.
- [ ] The runs that the backfill keeps for live commits count in the runs of its log lines, once each, after the keep.
- [ ] In the local mode, the reads go through the stop at one half of the rate limit of the token, as the other reads
  of the backfill do.

**Affected Files/Modules:**
- `internal/server/live_commits.go` — new: `liveCommits` and `keepMissing`
- `internal/server/backfiller.go` — the reads of the live commits after the deployments, and their runs in the counts
- `internal/server/backfiller_test.go` — the live commits of the backfill, with the answers of the fake built through
  `fakeGitHub.answer`

**Patterns to Follow:**
- `internal/server/keeper.go:158-172`
- `internal/server/keeper.go:231-245`
- `internal/server/backfiller.go:110-220`
- `internal/server/backfiller.go:268-272`
- `internal/server/backfiller_test.go:35-200`
- `tasks/learnings.md`, "The counts of a backfill log line count each kept row once, after the keep"
- `tasks/learnings.md`, "Before a backfill keeps data that a client read already fetches, check that read for the same calls"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — the keeper reads a head commit with its runs and files (`keeper.go:158-172`, `:231-245`); the
variation is a read of runs with no age bound, which only a live deployment with no commits behind starts.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/poll/ ./internal/cli/` passes.

**Depends on:** Task 1, Task 2

### Task 4: Show the branch and the commits behind of each live commit, and open each live commit in the commits view

**Behavior:** Each row of the environments page names the branch of its live deployment, with its commits behind. Each
live commit that the store keeps opens in the commits view with its runs.

**Acceptance Criteria:**
- [ ] The row names the branch of the live deployment. It shows "Up to date" for a count of 0 on the branch, "1 commit
  behind" or "N commits behind" for a count above 0, and "Not on the branch" for a commit that the branch does not
  hold. It shows no count when the board read none.
- [ ] The row shows the subject of each live commit that the store keeps.
- [ ] The short SHA of each live commit that the store keeps links to the page of that commit on the board.
- [ ] The page of a commit that the store keeps only for a deployment shows its runs and its graph, with the start
  point "Push", and selects no row of the commit list. Its runs created before the days to keep runs show too.
- [ ] A live commit that the store does not keep, for example after a refused read, still links to the commit on
  GitHub.

**Affected Files/Modules:**
- `internal/server/environments_view.go` — the branch and the commits behind of a row
- `internal/server/templates/environments.html` — the column of the branch
- `internal/server/environments_view_test.go` — the branch, the count words, and the links of kept commits
- `internal/server/commits_view_test.go` — the group `selected commit`: a commit kept for a deployment

**Patterns to Follow:**
- `internal/server/commits_view.go:169-199`
- `internal/server/commits_view.go:201-239`
- `internal/server/commits_view_test.go:608-922`

**Testable:** Yes

**Certainty:** high — the page of a commit opens each commit that the store holds (`commits_view.go:201-239`), and a row
shows a value of the store as the rows of the commit list do (`commits_view.go:169-199`).

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes. A look at the environments page in
headless Chrome, at a width of 540 and of 1280, as `tasks/learnings.md` tells in "Look at a page of internal/server with
a dump test and headless Chrome".

**Depends on:** Task 2

### Task 5: Document the commits of the live deployments, their runs and their cost

**Behavior:** `docs/server.md` tells what the board reads and keeps for each live deployment, which commits and runs the
store keeps for deployments, and what the reads cost.

**Acceptance Criteria:**
- [ ] "The Store" names the columns of the commits behind, the version 5 of the tables, and the rule that the store
  keeps each commit that a deployment of the store names, with its runs.
- [ ] "Old Runs and Deliveries" tells that the deletion keeps each run of a commit that a deployment of the store
  names.
- [ ] "The Backfill" and "The Calls to GitHub" tell the reads of each live commit, with no bound by the days to keep
  runs, and their calls, with an example.
- [ ] The environments page tells the branch, the count words, and that each live commit that the store keeps opens in
  the commits view. "The Page of a Commit" tells the page of a commit that the store keeps only for a deployment.
- [ ] The section of the head commits of pull requests tells that a commit that a deployment names stays after its
  pull request closes. A search of the file for `deploy`, `head commit` and `days to keep runs` finds no statement that
  this change made false.

**Affected Files/Modules:**
- `docs/server.md` — "The Store", "Old Runs and Deliveries", "The Backfill", "The Calls to GitHub", "The Page of a
  Commit", the environments page

**Patterns to Follow:**
- `docs/server.md:471-525`
- `docs/server.md:872-925`
- `docs/server.md:1507-1660`
- `docs/server.md:1726-1742`

**Testable:** No

**Certainty:** high — "The Store" and "Old Runs and Deliveries" (`docs/server.md:471-525`, `:1726-1742`) tell each table
and each deletion in the same way.

**Blast radius:** low

**Verification:** Read the changed sections against the code of Tasks 1 to 4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The compare (Task 1) and the store (Task 2) depend on no other task. The reads of the backfill (Task 3) use
  both. The page (Task 4) shows what Task 2 keeps, and its tests keep the rows themselves. The documentation comes last.
- Story criteria covered: the subject of every live commit (Tasks 2, 3, 4), the branch and the commits behind at the
  time of the read (Tasks 1, 3, 4), and every live commit that opens in the commits view with its runs (Tasks 2, 3, 4).
- Deferred: the count that follows each push to the branch, and the change of a row with no reload.
