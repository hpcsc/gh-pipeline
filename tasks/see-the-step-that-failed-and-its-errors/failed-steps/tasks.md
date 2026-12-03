## Contents
1. Task 1: Give each completed job from GitHub its failed step and its count of steps
2. Task 2: Keep the failed step and the count of steps of each job in the store
3. Task 3: Tell in docs/server.md and docs/design.md what the board keeps of the steps of a job

## Story Reference

From US-025, "See the step that failed and its errors", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-025`).

The board keeps the failed step of each completed job: the first step, in the order of GitHub, whose conclusion is
`failure`, with the number and the name that GitHub gives it, and the count of the steps of the job. GitHub gives the
steps with every read of a job, so the board makes no new call: the jobs of a run, a job by its ID, and the
`workflow_job` delivery each give them. The worker, the backfill and the poll each keep them. The store keeps them in
the table `jobs`, so the tables get the next version: a store of the version before drops and creates the tables of the
backfill at its first open, and every repository backfills again.

The number of a step is the number that GitHub gives it, which is not always its place in the list: astral-sh/uv job
143857943563 numbers its steps 1, 2, 3, 6, 7. A job that has not completed has no failed step and a count of 0, also when
GitHub lists its steps, so the change of a step during a run does not make the poll keep the job again.

Story acceptance criteria that this change covers: none in full. It keeps what the details of a failed job need to name
the step that failed, to link to it, and to say that a job failed before its first step.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run, and no approval of a deploy.
  - A board for a team that reads with the token of one person. A board that more than one person uses needs the
    GitHub App.
  - Logs. The board and the CLI link to GitHub for them. The error annotations of US-025 are not logs.
  - Alerts, and charts of trends over many weeks. US-029 gives numbers to the tools of an operator, and the board
    itself sends no alert.
  - CI systems other than GitHub Actions.
- No page shows the failed step: the details, the graph, the timeline and the header show what they show when this
  change starts, and the details still show no steps.
- The board makes no new call to GitHub, and the cost of a backfill does not change.
- The store keeps one failed step and a count for each job, not the list of its steps, their status or their times.
- A job that has not completed has no failed step and a count of 0.
- The board reads no error annotation.
- `gh pipeline`, its JSON document and its watch do not change. `Client.Jobs` gives each job of the CLI its failed step
  too, and the CLI shows none.

**Deferred:** The details of a failed job name no step.

## Codebase Context

- Every read of a job maps through `pipelineJob` (`internal/github/client.go:975-985`): `Client.Jobs` (`:510-521`),
  which `Client.Runs` uses for `gh pipeline` and the backfill and the keeper uses for a new run; `Client.JobsIfChanged`
  (`:568-593`), the poll; `Client.Job` (`:523-533`), the deploy jobs; and `ReadJobChange`
  (`internal/github/job_change.go`), the worker. go-github v93 gives the steps as `WorkflowJob.Steps` of `TaskStep` with
  `Name`, `Status`, `Conclusion` and `Number` (an int64); read each through its Get method (learning "A reader of
  internal/github reads a go-github payload only through its Get methods").
- Seen live with `gh api` on 2026-12-03: cli/cli job 142820546699 has the conclusion `failure` and step 5 "Run unit and
  integration tests" with the conclusion `failure`; golangci/golangci-lint job 137186828342, cancelled by the fail-fast
  of its matrix, has step 4 "Run tests" with the conclusion `cancelled` and no failed step; an in-progress job lists all
  its steps, the later ones as `pending`.
- The recorded payload `internal/github/testdata/workflow_job_completed.json` has two steps with the conclusion
  `success`, so the job that it gives has the count 2. The job fixtures `jobs_*.json` of internal/github have no steps.
  `completedBuild` (`internal/server/worker_test.go:4275-4285`) is the job of that payload as the store keeps it.
- The table `jobs` (`internal/store/store.go:100-113`) is written by `keepJob` (`:720-742`), which `KeepJob`, `KeepRun`
  and `KeepCommit` all use, and read by `jobs` (`:1046-1075`). `Store.JobAsKept` (`:1042-1044`) gives the fields that the
  store keeps, and the poll compares a job from GitHub with the held job with `==`
  (`internal/poll/repository_poller.go:742`), so the new fields of `pipeline.Job` stay comparable: no slice and no
  pointer (learning "A field that github.Client maps and the store does not keep makes the poll write each job again").
- The store is at version 11 (`store.go:26`); `rebuildOlderTablesIn` (`:2028-2050`) drops the tables of
  `backfillTables` and creates the schema. Commit 4906126 added the creation time of a job the same way: the column, the
  version and its test (`internal/store/store_test.go:327-359`), `JobAsKept`, and the fixtures of the worker, the
  backfill (`ciRunAt`, `internal/server/backfiller_test.go:3174-3212`) and the poll
  (`internal/poll/repository_poller_test.go:2053-2090`); learning "A field that the store keeps for a run needs a value
  in the run fixtures of each writer of runs".
- The fakes of internal/server and internal/poll build the JSON of a job with `jobJSON`
  (`internal/server/setup_test.go:1463-1465`, `internal/poll/fake_github_test.go:443-445`), which gives no steps.
- Tests of internal/server run the board in `testing/synctest` (learning "A test of internal/server runs the board in
  testing/synctest"). `postJobWith` (`internal/server/worker_test.go:4196`) posts a recorded payload with fields of a
  test, so a test can give a job the conclusion `failure` and its steps.

## Tasks

### Task 1: Give each completed job from GitHub its failed step and its count of steps

**Behavior:** `internal/pipeline` holds a step of a job, with its number and its name, and a job holds its failed step and
its count of steps. Each read of a job in `internal/github` gives a completed job the first step, in the order of GitHub,
whose conclusion is `failure`, and the count of the steps that GitHub gives it. A job that has not completed takes
neither.

**Acceptance Criteria:**
- [x] A completed job with a step of the conclusion `failure` takes that step as its failed step, with the number and the
  name that GitHub gives it. With two such steps, it takes the first in the order of GitHub.
- [x] The number of the failed step is the number that GitHub gives, also when it is not the place of the step in the
  list: steps numbered 1, 2, 3, 6, 7 whose step 6 failed give the number 6.
- [x] A completed job takes the count of the steps that GitHub gives it, and a completed job with no step has the count 0.
- [x] A completed job with no step of the conclusion `failure`, for example a success, or a cancelled job whose running
  step has the conclusion `cancelled`, has no failed step.
- [x] A job that has not completed, queued, `waiting` or in progress, has no failed step and the count 0, also when GitHub
  lists its steps.
- [x] The jobs of a run, the jobs of a run if changed, a job by its ID, and the job of a `workflow_job` delivery each give
  the failed step and the count. The completed delivery of the recorded payload gives the count 2 and no failed step.
- [x] A step that GitHub gives with no name or no number gives an empty name or the number 0, with no panic.

**Affected Files/Modules:**
- `internal/pipeline/step.go` — new: a step of a job, with its number and its name
- `internal/pipeline/job.go` — the failed step and the count of steps of a job
- `internal/github/client.go` — `pipelineJob` gives a completed job its failed step and its count of steps
- `internal/github/client_test.go` — tests in the groups `jobs`, `jobs if changed` and `job` of `TestClient`
- `internal/github/job_change_test.go` — the completed delivery gives the count of its steps, in the group `read`

**Patterns to Follow:**
- `internal/github/client.go:975-985`
- `internal/github/client_test.go:914-988`
- `internal/github/client_test.go:2143-2201`
- `internal/github/client_test.go:3046-3097`
- `internal/github/job_change_test.go:28-47`

**Testable:** Yes

**Certainty:** high — `pipelineJob` maps each field of a job of GitHub through its Get methods, and every read of a job
goes through it.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Keep the failed step and the count of steps of each job in the store

**Behavior:** The table `jobs` keeps the failed step, its number and its name, and the count of steps of each job, and
the runs of a commit give them back. A newer state of a job replaces them, and `Store.JobAsKept` gives them, so the poll
keeps a failed job once. The worker, the backfill and the poll each keep them. The tables take the next version.

**Acceptance Criteria:**
- [ ] A keep of a job keeps its failed step and its count of steps, through `KeepJob` and through the jobs of
  `KeepRun` and `KeepCommit`, and the runs of the commit give them back.
- [ ] A newer state of a job replaces its failed step and its count, and a keep that the rank of the held state refuses
  keeps the ones that the store holds.
- [ ] A job as kept is the job that the runs give back after the keep, with its failed step and its count of steps.
- [ ] The tables of version 12 are the first with the failed step: a store of version 11 or older drops and creates the
  tables of the backfill, keeps its installations, repositories and deliveries, and every repository backfills again; a
  store of version 12 keeps its jobs with their failed steps at open. When the version on main is above 11 when this
  task starts, the failed step takes the next version instead, and the version tests say so.
- [ ] A `workflow_job` delivery of a completed job with the conclusion `failure` and a failed step keeps the job with
  that step and its count, and the completed delivery of the recorded payload keeps the count 2.
- [ ] The backfill keeps the failed step and the count of each job of the runs that it reads.
- [ ] A pass of the poll keeps a failed job with its failed step and its count. A later changed answer of the jobs that
  holds only what the store holds, the failed step and the count included, keeps nothing and sends no update.
- [ ] The fakes of GitHub of internal/server and internal/poll give each job as many steps as its count, with its failed
  step at its number and the conclusion `failure`, so the tests of the worker, the backfill and the poll serve the
  steps as GitHub does.

**Affected Files/Modules:**
- `internal/store/store.go` — the columns of the failed step and the count in the table `jobs`, the keep and the read of
  a job, `JobAsKept`, and the version
- `internal/store/store_test.go` — the groups `open` (the version), `keep job`, `keep run` and `runs`
- `internal/server/worker_test.go` — a test in the group `workflow_job`, and `completedBuild` with the count of its steps
- `internal/server/setup_test.go` — `jobJSON` gives the steps of a job
- `internal/server/backfiller_test.go` — a test in the group `backfill` with a failed job of its own; the fixtures
  `ciRunAt` and `deployRunAt` stay as they are
- `internal/poll/repository_poller_test.go` — tests in the group `passes with answers that hold what the store holds`
- `internal/poll/fake_github_test.go` — `jobJSON` gives the steps of a job

**Patterns to Follow:**
- `internal/store/store.go:100-113`
- `internal/store/store.go:720-742`
- `internal/store/store.go:1042-1075`
- `internal/store/store.go:2028-2050`
- `internal/store/store_test.go:327-359`
- `internal/store/store_test.go:2066-2084`
- `internal/server/worker_test.go:4275-4285`
- `internal/server/setup_test.go:1463-1465`
- `internal/server/backfiller_test.go:3174-3212`
- `internal/poll/repository_poller_test.go:2053-2090`
- The tests of internal/server and internal/poll run in `testing/synctest`, as each test of `TestWorker` and
  `TestRepositoryPoller` does, so no test waits on the real clock.

**Testable:** Yes

**Certainty:** high — commit 4906126 added the creation time of a job as a column of `jobs` with a new version, its
version test, `JobAsKept`, and the fixtures of the worker, the backfill and the poll.

**Blast radius:** high — a schema migration: the first start of a board on the new version drops and creates the tables
of the backfill and backfills every repository again, and a server of version 11 then refuses the store.

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Tell in docs/server.md and docs/design.md what the board keeps of the steps of a job

**Behavior:** The docs say that the board keeps the failed step and the count of steps of each completed job, from the
reads of jobs that it already makes, and which version of the tables is the first with them.

**Acceptance Criteria:**
- [ ] The row `jobs` of "The Store" in `docs/server.md` names the failed step of a completed job, its number and its
  name, empty when no step failed, and the count of its steps, 0 for a job that has not completed.
- [ ] The versions sentence of "The Store" names the version of this change as the first with the failed step of a job,
  says that the backfill reads it with the jobs, and that a server of version 11 then refuses the store.
- [ ] The row `workflow_job` of "The Work of a Delivery" says that the job is kept with its failed step and its count of
  steps. The poll keeps each job "as for a `workflow_job` delivery", so "The Poll of the Repositories" needs no change.
- [ ] "The Calls to GitHub" stays as it is, because the steps come with the jobs.
- [ ] The row `jobs` of "The Store" in `docs/design.md` names the failed step and the count of steps, and the rows of the
  jobs in "The Data From GitHub" say that a job comes with its steps.
- [ ] The sentence "The details show no logs, no steps and no annotations of a job" in "The Details of a Run or a Job"
  stays true.

**Affected Files/Modules:**
- `docs/server.md` — "The Store" and "The Work of a Delivery"
- `docs/design.md` — "The Data From GitHub" and "The Store"

**Patterns to Follow:**
- `docs/server.md:494-511`
- `docs/server.md:624-643`
- `docs/server.md:2111-2115`
- `docs/design.md:39-47`
- `docs/design.md:427-441`

**Testable:** No

**Certainty:** high — each section has rows and sentences of the same kind for the creation time of a job.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 and 2

**Depends on:** Task 2

## Summary

- 3 tasks. The mapping comes first, because the store keeps what it gives. The store task holds every writer of jobs:
  when the store keeps the count, the job of the recorded payload in the tests of the worker gets the count 2, so the
  fixtures of the worker, the backfill and the poll change in the same commit as the column. The docs come last.
- Story criteria covered: none in full. This change keeps the data that the details of a failed job need for criteria 1,
  3 (the step) and 4.
- Task 2 is high blast radius: the new version backfills every repository again.
- Every change of `store.Store` is in task 2 (learning "A store method that a later task adds puts store.go in two task
  commits"), and every change of the reads of `github.Client` is in task 1.
