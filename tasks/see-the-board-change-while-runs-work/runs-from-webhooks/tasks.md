## Contents
1. Task 1: Read a workflow_run or workflow_job delivery as the change that it reports
2. Task 2: Keep the newer state of a run or a job
3. Task 3: Work the workflow_run and workflow_job deliveries of the commits that the store holds
4. Task 4: Read the jobs and the workflow file of a run that the store did not hold
5. Task 5: Document how runs and jobs follow their webhooks

## Story Reference

From US-009, "See the board change while runs work", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-009`).

The worker of the server works the `workflow_run` and `workflow_job` deliveries. For a commit that the store holds,
the store keeps each run and each job at the newer of the state that it holds and the state that the delivery gives,
so that deliveries that come in any order end at the newest state. A run that the store did not hold gets the jobs of
its last attempt and its workflow file from GitHub, so the graph places its jobs by their `needs` and finds its
upstream run. A reload of the page of a commit then shows each new run and job, and the state of each, within a few
seconds after GitHub sends the webhook.

Story acceptance criteria that this change covers (the store side; a reload of the page shows the change):
- A new run or job shows on an open page within 10 seconds after GitHub sends its webhook.
- Status icons change.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run.
  - Logs. The board and the CLI link to GitHub for them.
  - Alerts, and charts of trends over many weeks.
  - CI systems other than GitHub Actions.
- An open page does not change: the change shows after a reload.
- A run or a job of a commit that the store does not hold changes nothing. A commit gets into the store only from
  the backfill: the `push` and `pull_request` deliveries change nothing.
- The `deployment_status` deliveries change nothing.
- A run that no webhook changes keeps the state that the store holds: there is no repair of runs that stay `queued` or
  `in_progress`.
- A delivery that GitHub did not send is not asked for again.
- `gh pipeline` does not change.

**Deferred:**
- The repair of stuck runs of `docs/design.md:244` ("Every 5 minutes, the worker reads again each run that stays
  `queued` or `in_progress` for more than one hour"). No criterion of the story asks for it.

## Codebase Context

- `internal/server/worker.go:36-88`: the worker works one delivery at a time in the order received. `work` reads an
  installation change with `github.ReadInstallationChange` (`internal/github/installation_change.go:19-65`) and keeps
  it with `store.MarkWorkedWith`, which writes the change and marks the delivery worked in one transaction
  (`internal/store/store.go:179-181`, `:543-566`). Any other delivery counts as worked with no change. An error of the
  store makes the worker try again after 1 second, then twice the last wait, up to 1 minute; a delivery ends a wait.
- `internal/server/worker_test.go:87-108` posts a `workflow_run` delivery with no repository and checks that it changes
  no repository and counts as worked; that test must stay true. The recorded payloads are in
  `internal/github/testdata/` and `recordedPayload` reads them (`internal/server/worker_test.go:379-383`).
- The store keeps one row for each run (the last attempt) and its jobs in a separate table with a position
  (`internal/store/store.go:56-88`). `runStatements` (`:613-638`) deletes a run by ID and inserts it with its jobs,
  the rule of the backfill. A run has a foreign key to its commit, and a job to its run and attempt, both with
  `ON DELETE CASCADE`, so a write of a run of a commit that the store does not hold fails unless the store checks.
- `internal/github/client.go:204-245`: `Client.jobs` (unexported) reads the jobs of the last attempt with
  `filter=latest`, and `Client.run` maps a REST run: the end of a completed run is its `updated_at`. go-github gives
  the payload of a `workflow_run` delivery as `WorkflowRunEvent` with the same `WorkflowRun` type, and of a
  `workflow_job` delivery as `WorkflowJobEvent`, with `run_id`, `run_attempt`, `status`, `conclusion`, `started_at`
  and `completed_at`.
- `internal/server/backfiller.go:24-32`, `:63-91`: the backfill reads a repository through `app.Client(&httpClient,
  repository)` (`internal/github/app.go:112-126`) with a timeout of 30 seconds a call, and keeps a commit with its runs
  and workflow files. `Store.WorkflowFiles(repositoryID, sha)` gives the files of the runs of a commit by path
  (`internal/store/store.go:427-457`), and `Store.Runs` gives its runs with their jobs (`:353-397`).
- `internal/server/server.go:105-118` makes the worker with the store, the log and the backfill loop; the worker
  signals the backfill loop after an installation change (`worker.go:85`). `RepositoriesToBackfill` lists each
  repository with no row in `backfills` (`internal/store/store.go:191-198`).
- `internal/server/setup_test.go:923-946`: `fakeGitHub.answerRuns` answers the runs of a commit and the jobs of each
  run; the fake returns the error of a cancelled request context (`:972-1014`).
- `tasks/learnings.md`: each branch of `github.Client` needs a test in `internal/github/client_test.go`; a store
  transaction writes first, then reads to check; a fake GitHub of `internal/server` returns the error of a cancelled
  context; name the error path of a worker as criteria; a test that reads the log of a running board uses
  `runningLog`; the GitHub answers of runs (a run waits with the status `waiting` after a job ran); Go commands run
  through `mise exec`.
- Words: a "change" is what one delivery reports, as `InstallationChange` is. The "newer state" is the state that wins
  when the deliveries of a run or a job come out of order (`docs/design.md:238-239`).

## Tasks

### Task 1: Read a workflow_run or workflow_job delivery as the change that it reports

**Behavior:** `internal/github` reads a `workflow_run` delivery as the run that it reports, with its repository and
its commit, and a `workflow_job` delivery as the job that it reports, with its repository and the run and attempt of
the job. Each has the same fields and the same rules as a run and a job that `Client.Runs` gives.

**Acceptance Criteria:**
- [x] A `workflow_run` delivery gives its repository (ID, installation, owner and name), the head SHA of the run, and
  the run with its ID, attempt, workflow name and path, event, actor, status, conclusion, address and creation and
  start times. A completed run ends at the time when GitHub last updated it, as a run of `Client.Runs` does.
- [x] A `workflow_job` delivery gives its repository, the ID and the attempt of its run, and the job with its ID,
  name, status, conclusion and start and end times, as a job of `Client.Runs` has them.
- [x] A run and a job of a delivery, and of the REST API, come from one mapping each, so a change to a field changes
  both.
- [x] A delivery of another event gives no change. A payload that does not parse is an error that names the delivery
  ID.

**Affected Files/Modules:**
- `internal/github/run_change.go` — new: the run change and the job change, and their readers
- `internal/github/run_change_test.go` — new
- `internal/github/testdata/` — new recorded payloads of `workflow_run` (requested, in progress, completed) and
  `workflow_job` (queued, in progress, completed)
- `internal/github/client.go` — the mapping of a run and of a job, shared with the readers

**Patterns to Follow:**
- `internal/github/installation_change.go:19-65`
- `internal/github/installation_change_test.go:14-103`
- `internal/github/client.go:204-245`

**Testable:** Yes — through the exported readers, with recorded payloads.

**Certainty:** high — `internal/github/installation_change.go:19-65` reads a delivery into a change in the same way.

**Blast radius:** low — a read of a signed payload into plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the newer state of a run or a job

**Behavior:** `store.Store` keeps a run of a commit that it holds, and a job of a run that it holds, at the newer of
the state that it holds and the given state, so that states given in any order end at the newest.

**Acceptance Criteria:**
- [ ] A run of a commit that the store does not hold changes nothing, with no error. A job of a run, or of an attempt
  of a run, that the store does not hold changes nothing, with no error.
- [ ] A run with a higher attempt than the run that the store holds replaces it, and the jobs of the older attempt
  leave the store. A run with a lower attempt changes nothing.
- [ ] In one attempt, a completed run is not replaced by a run that started or a queued run, and a run that started
  is not replaced by a queued run. A run has started when its status is `in_progress`, or when it waits (`waiting`)
  after a job of it ran. A state of the same rank replaces the held state.
- [ ] A job follows the same order: completed over in progress over queued or waiting.
- [ ] A newer state of a run that the store holds keeps the jobs and the workflow file of that run.
- [ ] A run that the store did not hold is kept with the jobs and the workflow file given with it, in the order given.
  A job that the store did not hold comes after the jobs of its run that the store holds.
- [ ] The same run or job given twice leaves the same rows.
- [ ] Each write writes first and then checks, so another connection that holds the write lock makes it wait, not
  fail at once.

**Affected Files/Modules:**
- `internal/store/store.go` — the keep of a run and of a job
- `internal/store/store_test.go` — new groups for the two keeps

**Patterns to Follow:**
- `internal/store/store.go:235-246`
- `internal/store/store.go:613-638`
- `internal/store/store.go:200-233`
- `internal/store/store_test.go:587-765`

**Testable:** Yes — through the exported keeps and `Store.Runs`.

**Certainty:** medium — `internal/store/store.go:613-638` replaces a run by its ID; the variation is a write that
compares its state with the held row and keeps the jobs of a run that it does not replace.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Work the workflow_run and workflow_job deliveries of the commits that the store holds

**Behavior:** The worker keeps the run of each `workflow_run` delivery and the job of each `workflow_job` delivery.
A reload of the page of the commit shows each new run and job, and the new state of each.

**Acceptance Criteria:**
- [ ] Within a few seconds after the receiver keeps a `workflow_run` delivery of a commit that the store holds, the
  store holds the run, and the page of the commit shows its box with the icon of its state.
- [ ] A `workflow_job` delivery of a run that the store holds adds or changes the job, and the page shows it with the
  icon of its state.
- [ ] Deliveries of one run that come out of order end at the newest state, also with a restart of the server between
  them.
- [ ] A delivery of a commit, a run or an attempt that the store does not hold changes nothing and counts as worked.
  So does a run that GitHub created before the days to keep runs, as the backfill keeps none.
- [ ] An error of the store makes the worker try the delivery again with its waits, as for an installation delivery.
  A delivery that the worker works again, after an error or a stop, keeps the same state.

**Affected Files/Modules:**
- `internal/server/worker.go` — work the two events
- `internal/server/worker_test.go` — new groups for runs and jobs

**Patterns to Follow:**
- `internal/server/worker.go:73-88`
- `internal/server/worker_test.go:33-124`
- `internal/server/worker_test.go:125-216`
- `task:1`
- `task:2`

**Testable:** Yes — post deliveries to a running board, then read the store and the page of the commit.

**Certainty:** high — `internal/server/worker.go:73-88` works an installation delivery into the store in the same way.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Read the jobs and the workflow file of a run that the store did not hold

**Behavior:** When the worker keeps a run that the store did not hold, it reads from GitHub the jobs of the last
attempt of the run, and the workflow file of its path at its commit when no run of that commit has the file. The page
then places the jobs of the run by their `needs`, and shows a `workflow_run` run under its upstream run.

**Acceptance Criteria:**
- [ ] A run that the store did not hold gets the jobs of its last attempt from GitHub, and the store keeps them with
  the run. A later delivery of a run that the store holds reads nothing.
- [ ] The run gets the workflow file of its path at its head SHA when the store holds no file of that path for
  another run of the commit. A run whose path another run of the commit has shares that file and reads none.
- [ ] `Client.Jobs` reads the jobs of the last attempt of one run, from every page, and explains a refusal of GitHub
  as the other reads of `Client` do.
- [ ] The worker keeps one client for each repository, so the deliveries of a repository ask GitHub for one
  installation token for its hour, not one for each delivery.
- [ ] Each read of the worker has a timeout of 10 seconds, and a stop of the server ends a read in progress.
- [ ] When GitHub refuses a read or does not answer in time, the worker keeps the run as the delivery gives it, logs
  the repository, the delivery ID and the cause, and counts the delivery as worked. The repository is then marked to
  backfill, and the backfill reads it again, at once or within the hour.

**Affected Files/Modules:**
- `internal/github/client.go` — `Client.Jobs`
- `internal/github/client_test.go` — a group for the jobs of one run
- `internal/store/store.go` — mark a repository to backfill again
- `internal/store/store_test.go`
- `internal/server/worker.go` — the reads, the clients of the repositories, the timeout and the fall back
- `internal/server/worker_test.go`
- `internal/server/server.go` — the worker gets the setup and the HTTP client
- `internal/server/setup_test.go` — a fake answer of the jobs of one run

**Patterns to Follow:**
- `internal/server/backfiller.go:24-32`
- `internal/server/backfiller.go:63-91`
- `internal/github/app.go:112-126`
- `internal/github/client.go:141-167`
- `internal/github/client.go:204-222`
- `internal/github/client_test.go:359-523`
- `internal/server/setup_test.go:923-946`
- `task:3`

**Testable:** Yes — post deliveries to a running board with a fake GitHub, then read the store, the requests of the
fake and the log.

**Certainty:** medium — `internal/server/backfiller.go:63-91` reads runs, jobs and files with an installation token;
the variation is reads inside the work of one delivery, with a timeout and a fall back to the backfill.

**Blast radius:** low — reads of the installed repositories through the token that the backfill already uses.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document how runs and jobs follow their webhooks

**Behavior:** `docs/server.md` tells what the worker does with a `workflow_run` and a `workflow_job` delivery, the
rule of the newer state, the reads of GitHub for a new run, and the fall back to the backfill.

**Acceptance Criteria:**
- [ ] "The Work of a Delivery" lists `workflow_run` and `workflow_job` with their change, the rule of the newer state,
  and that a delivery of a commit that the store does not hold changes nothing.
- [ ] The text tells the reads of GitHub for a run that the store did not hold, their timeout of 10 seconds, and the
  backfill again after a refusal, with its log line.
- [ ] "The Page of a Repository" and "The Backfill" no longer say that a run keeps the state that the backfill read.
  They still say that a push after the backfill does not show, and that the page does not change while it is open.
- [ ] "After a Restart" tells that a delivery worked again after a stop keeps the same state.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:552-586`
- `docs/server.md:638-646`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:552-586` documents the work of the installation deliveries in the same form.

**Blast radius:** low — documentation.

**Verification:** Each statement matches the tests of Tasks 1 to 4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The reads of a delivery (Task 1) and the keeps of the store (Task 2) have no order between them. The
  worker joins them for the commits that the store holds (Task 3), then reads GitHub for a run that is new to it
  (Task 4), and the documentation closes it (Task 5).
- Story criteria covered, on the store side: a new run or job of a commit that the store holds, and each change of its
  state, is in the store within a few seconds after GitHub sends the webhook, and a reload shows it.
- Task 2 is the rule that the rest depends on: GitHub sends the webhooks of a run in no fixed order, and can send one
  twice. No task is `high` blast radius, and no task is `low` certainty.
