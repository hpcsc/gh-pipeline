## Contents
1. Task 1: Give each run from GitHub the branch that it names
2. Task 2: Keep the branch of each run that a delivery or a pass of the poll gives
3. Task 3: Tell in docs/server.md that each new run puts its branch in the branch selector

## Story Reference

From US-018, "Choose the branch on the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-018`).

The branch selector lists each branch with a run in the last 30 days. Each run that the board learns of after the
backfill of its repository puts its branch in the selector: a `workflow_run` delivery with webhooks, and a run of the
newest runs or of the runs in progress in a pass of the poll in the poll mode and the local mode. So the first push to a
new release branch puts that branch in the selector, also when the store holds no commit of it.

Story acceptance criteria that this change covers:
- A branch selector lists the default branch first. Then it lists each branch with a run in the last 30 days, the
  branch with the newest run first. (For each run after the backfill of the repository, in each mode.)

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
- The keep of a branch sends no update, and the selector of an open page does not change with an update: a new branch
  shows at the next load of the page.
- The store keeps no branch of a run in the table `runs`: the branch goes only to the table of the branches.
- The rule of the branch that a run names does not change: only a run of the event `push` or `workflow_dispatch` names
  its head branch.
- A run that GitHub created more than 30 days before the keep names no branch, also when the days to keep runs are more
  than 30.
- In the poll mode and the local mode, a re-run of an old run that GitHub lists at the place of its first attempt keeps
  no branch, as it keeps no run.
- The keep of a run reads nothing more from GitHub.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- On `main` before this change, `internal/github` holds the rule of the branch that a run names: a run of the event
  `push` or `workflow_dispatch` names its head branch, and a run of any other event names none.
  `github.Client.BranchesOfRunsSince` uses that rule for the read of the backfill. `pipeline.Branch` holds a branch and
  the time of its newest run, and `store.Store.KeepBranches` keeps the later time of each branch and keeps nothing for
  a repository that the store does not hold. The branch selector reads `Store.BranchesWithRunsSince` for the 30 days
  before the page. Read `internal/github/client.go`, `internal/store/store.go` and `internal/server/commits_view.go` at
  the start of the run for the names and the lines.
- When those names are not on `main` at the start, the branch selector is not on `main`: stop and ask.
- `internal/github/run_of_commit.go:8-15`: `RunOfCommit` holds the head SHA and the run; `runOfCommit` maps a run of
  go-github for the newest runs, the runs in progress and one run (`internal/github/client.go:412-443`) and for a
  `workflow_run` delivery (`internal/github/run_change.go:15-29`). The full-struct tests of those reads are
  `internal/github/client_test.go:1722-1800` and `internal/github/run_change_test.go:15-68`; the fixtures
  `runs_of_the_repository.json` and `run_30433650.json` hold a `pull_request` run on `retry-refunds`, a `workflow_run`
  run and a `push` run on `main`, and `workflow_run_*.json` hold a `push` run on `main` (learning "A new field of a run
  from the API goes in the full-struct runs test").
- `internal/server/keeper.go:39-81`: `KeepRun` returns at once for a run older than the days to keep runs (`:40-42`) and
  for a commit that the store does not hold (`:43-49`); the worker (`internal/server/worker.go:143-152`) and the poll
  (`internal/poll/repository_poller.go:419`, `:453`) call it. A store error of a keep makes the worker try the delivery
  again.
- `internal/poll/repository_poller.go:385-470`: a pass keeps each run of the newest runs and of the runs in progress that
  changed since the answer before, and the first pass after a start keeps each of them. It compares a run from GitHub
  only with a run from GitHub, so a new field of `RunOfCommit` that the store does not keep makes no keep at each pass;
  `Store.RunsNotCompleted` gives runs with no branch.
- The fakes of GitHub serve runs through `runJSON` (`internal/server/setup_test.go:1369-1375`,
  `internal/poll/fake_github_test.go:435-441`) with no `head_branch`, and `main` can hold `display_title` in the same
  maps at the start; this change adds `head_branch` to them.
- `internal/server/worker_test.go:181-200` checks that a delivery of a commit that the store does not hold reads nothing
  and counts as worked; `:3118-3139` and `internal/poll/repository_poller_test.go:3317-3330` hold the runs of the
  recorded payloads.
- From `tasks/learnings.md`: a test of `internal/server` or `internal/poll` runs in `testing/synctest` and dates its runs
  from the fake clock; a server test of a recorded `workflow_run` payload sets `created_at` relative to now; a mutant of
  `internal/server` is killed only by the tests of `internal/server`, so the keep needs its own worker test; each
  delivery kind needs a test of a store error.

## Tasks

### Task 1: Give each run from GitHub the branch that it names

**Behavior:** Each run that `github.Client` reads from a list of runs or by its ID, and the run of each `workflow_run`
delivery, holds the branch that it names, by the rule that the read of the branches of the backfill uses.

**Acceptance Criteria:**
- [ ] A run of the event `push` or `workflow_dispatch` from the newest runs, from the runs in progress, from a read of
  one run and from a `workflow_run` delivery gives its head branch as its branch.
- [ ] A run of any other event, for example `pull_request`, `merge_group`, `workflow_run` or `schedule`, and a run with
  no head branch, give no branch.
- [ ] The rule is one function of `internal/github`, which the read of the branches of the backfill and the map of a run
  both call.
- [ ] The full-struct tests of the newest runs, the runs in progress, one run and the run of a delivery hold the branch
  of each run, and the name of each test says the rule.

**Affected Files/Modules:**
- `internal/github/run_of_commit.go` — the branch of a run.
- `internal/github/client_test.go` — the branch in the full-struct tests of the reads of runs.
- `internal/github/run_change_test.go` — the branch of the run of a delivery.

**Patterns to Follow:**
- `internal/github/run_of_commit.go:8-15`
- `internal/github/client_test.go:1722-1800`
- `internal/github/run_change_test.go:15-68`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/run_of_commit.go:13-15` maps each run of the reads and of the delivery, and the
rule of the branch is already in `internal/github`.

**Blast radius:** low — a field that no caller reads yet.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the branch of each run that a delivery or a pass of the poll gives

**Behavior:** The keeper keeps the branch of each run that it gets, with the time that GitHub created the run, before it
decides whether to keep the run. So with webhooks a `workflow_run` delivery, and in the poll mode and the local mode a
run that a pass keeps, puts its branch in the branch selector.

**Acceptance Criteria:**
- [ ] A `workflow_run` delivery of a run that GitHub created in the 30 days before the keep keeps its branch with that
  time, before the checks of the days to keep runs and of the commit. So a run of a commit that the store does not hold,
  for example the first push to a new release branch, puts its branch in the selector of the next page.
- [ ] The delivery of a run of a commit that the store does not hold still reads nothing from GitHub, sends no update,
  and counts as worked.
- [ ] A run older than 30 days, and a run with no branch, keep no branch.
- [ ] A run of a repository that the store does not hold keeps no branch, and the delivery counts as worked.
- [ ] A store error at the keep of the branch makes the worker try the delivery again, and the branch is kept when the
  store works again.
- [ ] In the poll mode, a run of the newest runs or of the runs in progress that a pass keeps puts its branch in the
  selector within the time of a pass; a pass in which the run did not change keeps nothing again. The same holds in the
  local mode.
- [ ] The fakes of GitHub of `internal/server` and `internal/poll` serve the branch of each run as `head_branch`.
- [ ] Each test runs in `testing/synctest`, and a test of a recorded payload sets the time of the run relative to the
  clock of the test.

**Affected Files/Modules:**
- `internal/server/keeper.go` — the keep of the branch in `KeepRun`.
- `internal/server/worker_test.go` — the branch of a delivery, the checks around it and the store error.
- `internal/server/setup_test.go` — `runJSON` serves the branch.
- `internal/poll/fake_github_test.go` — `runJSON` serves the branch.
- `internal/poll/repository_poller_test.go` — the branch of a run that a pass keeps.

**Patterns to Follow:**
- `internal/server/keeper.go:39-81`
- `internal/server/worker_test.go:181-200`
- `internal/server/worker_test.go:353-380`
- `internal/server/setup_test.go:1369-1375`
- `internal/poll/repository_poller_test.go:114-152`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/keeper.go:39-81` keeps each run that a delivery or a pass gives, and
`Store.KeepBranches` already keeps the later time of a branch.

**Blast radius:** low — one more write of the store for each run, which keeps a row of a branch and nothing else.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Tell in docs/server.md that each new run puts its branch in the branch selector

**Behavior:** `docs/server.md` says that the selector learns of a branch from each new run, in each mode, and removes
the limit that only the backfill adds a branch.

**Acceptance Criteria:**
- [ ] "The Page of a Repository" says that a run that a delivery or a pass of the poll gives adds its branch to the
  selector, and no longer names the limit that a branch that a run names after the backfill is not listed.
- [ ] "The Work of a Delivery" says that a `workflow_run` delivery keeps the branch of its run, also for a commit that
  the store does not hold, and that this sends no update.
- [ ] "The Poll of the Repositories" says that each run that a pass keeps keeps its branch, and that a re-run of an old
  run keeps none.
- [ ] Each sentence that says that a delivery of a commit that the store does not hold changes nothing says that it
  keeps the branch of its run.

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository", "The Work of a Delivery" and "The Poll of the Repositories".

**Patterns to Follow:**
- `docs/server.md:1296-1345`
- `docs/server.md:1640-1665`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:1296-1345` tells each change of a `workflow_run` delivery.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/server/keeper.go` and
`internal/poll/repository_poller.go`.

**Depends on:** Task 2

## Summary

- 3 tasks.
- Order: the branch of a run from GitHub first (task 1), because the keeper keeps it; then the keep in each mode (task
  2); then the docs (task 3).
- Story acceptance criterion covered: the branches of the selector for each run after the backfill of the repository,
  with webhooks, in the poll mode and in the local mode.
- Three tasks: the poll keeps each run through the same `KeepRun`, so the poll needs no code of its own and its tests
  belong to the task of the keep; a task of tests alone is not a task.
