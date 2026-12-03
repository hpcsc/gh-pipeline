## Contents
1. Task 1: Read the error annotations of a job from GitHub
2. Task 2: Ask for the Checks permission in the manifest of the App
3. Task 3: Keep the error annotations of each job in the store
4. Task 4: Read the error annotations of a job when the board keeps it as failed
5. Task 5: Tell in docs/server.md and docs/design.md how the board reads and keeps the error annotations

## Story Reference

From US-025, "See the step that failed and its errors", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-025`).

The board keeps the error annotations of each job that fails. When the worker or the poll keeps a job that completed
in the state failure, or the keeper keeps a new run or attempt with failed jobs, the board reads the annotations of the
check run of the job from GitHub: one call, `GET /repos/{owner}/{repo}/check-runs/{job ID}/annotations?per_page=100`,
because the ID of the check run of a job is its job ID. It keeps the first 10 annotations of the level `failure`, in the
order of GitHub, with the message, and the file and the line when the annotation names a file, and the count of the
other annotations of the level `failure`. Then it sends an update to each open page of the repository. At most 20 jobs of
one attempt of a run get a read. The backfill reads no annotation.

The annotations need the Checks permission of the App: the permissions page of the REST docs lists the annotations
under "Checks" repository permissions, read, for private resources. The manifest asks for `checks: read`. An App with no
Checks permission reads no annotation of a private repository until its owner adds the permission and each installation accepts
it; GitHub answers 403 until then, and the board logs it. The token of `gh` of the local mode, with the scope `repo`,
reads them.

Seen live with `gh api` on 2026-12-03: golangci/golangci-lint job 132790230982 has 8 annotations of the level
`failure` and 1 `notice`; one names `pkg/golinters/depguard/depguard.go` at line 43, with the `blob_href` of that file
at the commit. An annotation that names no file has the path `.github`, the default of GitHub for a command with no
file, and a line that is not a line of a file: "Process completed with exit code 1." of cli/cli job 142820546699 is at
`.github` line 371. astral-sh/uv job 143857943563 failed with no annotation.

Story acceptance criteria that this change covers: none in full. It reads and keeps what the details of a failed job
need to list its error annotations and to link each one to its place on GitHub.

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
- No page shows an annotation: the details still show no annotations.
- The board reads no annotation of a job that succeeded, was skipped, was cancelled or has not completed, and keeps no
  annotation of the level `notice` or `warning`, and no title or raw details of an annotation.
- The backfill reads no annotation, so a failed job that the backfill keeps has none.
- The read takes one page of 100 annotations: a job with more than 100 annotations counts only the error annotations
  of that page.
- The read has no stop at a share of the rate limit: it costs 1 call for each failed job, at most 20 for each attempt
  of a run.
- The board reads no log, and no check run or check suite other than the annotations of a job.
- The setup of the App and its webhooks do not change, apart from the permission: the App subscribes to no new event.
- `gh pipeline`, its JSON document and its watch read no annotation.

**Deferred:** The details of a failed job list no error annotation.

## Codebase Context

- `Client.Approvals` (`internal/github/client.go:648-713`) reads the reviews of a run through `getIfChanged`
  (`:903-921`) with an answer type of its own, because go-github has no method for them. go-github v93 has
  `ChecksService.ListCheckRunAnnotations`, but its `CheckRunAnnotation` has no `blob_href`, so the read of the
  annotations decodes its own answer type in the same way. Each refusal goes through `explain` (`:923-949`); learning
  "Plan a read of github.Client and its errors as one task".
- `github.Reads` counts a 403 as neither a success nor a failure (`internal/github/reads.go:83-96`), so a refused read of
  an App with no Checks permission does not show the note of failed reads; a 500 does.
- The manifest of the App lists its permissions in `DefaultPermissions` (`internal/github/manifest.go:38-44`), tested by
  `TestManifest/new` (`internal/github/manifest_test.go:13-60`) in both modes.
- The approvals of a run are the precedent of the store and the keeper (commit 6ecc294): the table `approvals`
  (`internal/store/store.go:114-126`) in `backfillTables` (`:46`), `KeepApprovals` (`:744-792`), `MustReadApprovals`
  (`:794-805`), the read in `Runs` (`:951-967`, `:1077-`), and the report of the keep of a job,
  `store.RunOfKeptJob.MustReadApprovals` (`internal/store/run_of_kept_job.go:1-10`), which `runOfKeptJob` decides in the
  keep (`store.go:697-718`). A table of rows under a job goes with its job through a foreign key with `ON DELETE
  CASCADE`, as `jobs` goes with its run (`:100-113`); `keepNewerState` removes the jobs of an earlier attempt (`:625-645`).
- `keeper.KeepJob` (`internal/server/keeper.go:137-150`) and the end of `keeper.KeepRun` (`:88-95`) read the approvals
  after the keep, through `keepApprovals` (`:152-170`), which logs a refused read and keeps nothing. The worker calls
  `KeepJob` for a `workflow_job` delivery and the poll for each job whose kept form changed, so one change in the keeper
  serves both.
- `pipeline.Job` holds its state (`internal/pipeline/job.go:40-42`): failure for every conclusion other than `success`,
  `skipped`, `neutral` and `cancelled` (`state.go:16-34`).
- Tests of internal/server run the board in `testing/synctest` (learning "A test of internal/server runs the board in
  testing/synctest"). `postJobWith` (`internal/server/worker_test.go:4196`) posts a recorded payload with fields of a
  test. The fake GitHub answers through helper methods in `internal/server/setup_test.go`, such as `answerApprovals`
  (`:1218-1255`); learning "A helper of the fake GitHub of internal/server is a method in setup_test.go". `holdingGitHub`
  holds one path to prove the update before a read (learning "Prove that a keep sends its update before a read of GitHub
  with holdingGitHub"; `worker_test.go:3837-3870`).

## Tasks

### Task 1: Read the error annotations of a job from GitHub

**Behavior:** `internal/pipeline` holds an error annotation, with its message, the path and the line of the file that it
names, and its address on GitHub, and the error annotations of one job, with the count of the others. `github.Client`
reads the annotations of the check run of a job and gives its error annotations.

**Acceptance Criteria:**
- [x] The read costs one call: `GET /repos/{owner}/{repo}/check-runs/{job ID}/annotations?per_page=100`.
- [x] Only the annotations of the level `failure` count: an answer with annotations of the levels `notice`, `warning`
  and `failure` gives only those of `failure`.
- [x] The read gives the first 10 error annotations in the order of GitHub, and the count of the other error
  annotations of the answer: 13 error annotations give 10 and the count 3, and 4 give 4 and the count 0.
- [x] An annotation whose path is not `.github` names a file: it gives the path, the start line, and the address
  `blob_href` with `#L` and the start line, for example
  `https://github.com/golangci/golangci-lint/blob/bd81376ac3e56d3acba0f2f22b4bc70b1fddae97/pkg/golinters/depguard/depguard.go#L43`.
- [x] An annotation with the path `.github` names no file: it gives its message, and no path, no line and no address.
- [x] Each message and each path is cut to its first 1,000 characters, by character, not by byte.
- [x] An empty answer gives no annotation and the count 0.
- [x] A refusal gives the error that `explain` gives: a rate limit as a `RateLimitRefusal`, 401 as `ErrTokenRefused`,
  403 as `ErrForbidden`, for example for an App with no Checks permission on a private repository, and 404 as
  `ErrNotFound`.

**Affected Files/Modules:**
- `internal/pipeline/annotation.go` — new: an error annotation, and the error annotations of one job
- `internal/github/client.go` — the read of the error annotations of a job, after `Client.Job`, with its answer type
- `internal/github/client_test.go` — a group for the error annotations under `TestClient`, after the group `job`

**Patterns to Follow:**
- `internal/github/client.go:523-533`
- `internal/github/client.go:648-713`
- `internal/github/client.go:903-949`
- `internal/github/client_test.go:3046-3097`
- `internal/github/client_test.go:3193-3226`
- `internal/github/client_test.go:3430-3492`

**Testable:** Yes

**Certainty:** medium — `Client.Approvals` reads an answer type of its own through `getIfChanged`; the variation is the
Checks API, read with the job ID as the ID of the check run, and the rules of the level and the path, which come from
live answers.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Ask for the Checks permission in the manifest of the App

**Behavior:** The manifest of the App asks for `checks: read` beside its other read permissions, with webhooks and in the
poll mode.

**Acceptance Criteria:**
- [ ] The manifest of a board with webhooks asks for `checks: read`, and `actions`, `contents`, `deployments`,
  `pull_requests` and `metadata` as before, all `read`.
- [ ] The manifest of the poll mode asks for the same permissions, with the webhook turned off and no event.
- [ ] The App asks for no write permission and no new event.

**Affected Files/Modules:**
- `internal/github/manifest.go` — the permission `checks: read`
- `internal/github/manifest_test.go` — the tests of the group `new`

**Patterns to Follow:**
- `internal/github/manifest.go:38-44`
- `internal/github/manifest_test.go:13-60`

**Testable:** Yes

**Certainty:** high — the manifest lists each permission of the App in `DefaultPermissions`, and its tests compare the
whole form.

**Blast radius:** high — a new permission of the GitHub App: each new App reads the check runs of every repository that
it is installed on, and an existing App reads them only after its owner adds the permission and each installation
accepts it.

**Verification:** tests pass

**Depends on:** None

### Task 3: Keep the error annotations of each job in the store

**Behavior:** The store keeps the error annotations of each job whose annotations the board read, in a new table
`job_annotations`, and the runs of a commit give each run the annotations of its jobs. The keep of a job tells the
keeper when to read the annotations of the job, and the store gives the failed jobs of an attempt whose annotations it
must read. The tables take the next version.

**Acceptance Criteria:**
- [ ] A keep of the error annotations of a job that the store holds keeps them, and the runs of the commit give them
  back with the run of the job: each annotation with its message, path, line and address, in the order of the keep,
  and the count of the others. The test keeps three annotations in an order that no sort of their messages, paths or
  lines gives.
- [ ] A keep replaces the annotations that the store held for the job. A keep with no annotation keeps the read, so the
  job no longer waits for a read.
- [ ] A keep for a job that the store does not hold keeps nothing, and the store checks the job in the same write.
- [ ] The annotations go with their job: a newer attempt of a run removes them with the jobs of the earlier attempt, and
  a run that leaves the store takes them, at the deletion of old runs, with a commit that leaves, and with a repository
  that leaves.
- [ ] The keep of a job tells to read its annotations when the keep wrote the job, the job is completed in the state
  failure, the store holds no annotations of it, and the attempt of its run holds the annotations of fewer than 20 jobs.
  So a repeat of a failed job whose read GitHub refused tells to read again.
- [ ] The keep of a job tells no read for a job that succeeded, was skipped or cancelled, or has not completed, for a
  job whose annotations the store holds, for a keep that the rank of the held state refuses, for the 21st failed job of
  an attempt, and for a job of a run that the store does not hold.
- [ ] For an attempt of a run that it holds, the store gives the failed jobs whose annotations it does not hold, in the
  order of the jobs, at most as many as bring the jobs of the attempt with annotations to 20. An attempt that the store
  does not hold gives none.
- [ ] `Store.KeepJob` and `Store.KeepRun` keep their signatures, so the callers in the tests of internal/server and
  internal/poll do not change.
- [ ] The tables of the version after the one on main when this task starts are the first with the annotations: a store
  of the version before drops and creates the tables of the backfill, the annotations with them, keeps its
  installations, repositories and deliveries, and every repository backfills again; a store of the new version keeps
  its annotations at open.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the error annotations of the jobs of a run, which the runs of the store give
- `internal/store/store.go` — the table `job_annotations`, the version, the keep and the read of the annotations, the
  report of the keep of a job, and the failed jobs of an attempt whose annotations to read
- `internal/store/store_test.go` — groups for the keep of annotations, the annotations to read, the report of the keep of
  a job and the version
- `internal/store/run_of_kept_job.go` — whether the keeper must read the annotations of the kept job

**Patterns to Follow:**
- `internal/store/store.go:114-126`
- `internal/store/store.go:697-718`
- `internal/store/store.go:744-805`
- `internal/store/store.go:951-967`
- `internal/store/store.go:2028-2050`
- `internal/store/store_test.go:395-431`
- `internal/store/store_test.go:2381-2709`
- `internal/store/run_of_kept_job.go:1-10`

**Testable:** Yes

**Certainty:** high — commit 6ecc294 added the approvals of a run the same way: a table that leaves with its run, a
keep, the runs that give it back, the report of the keep of a job, and a version with its test.

**Blast radius:** high — a schema migration: the first start of a board on the new version drops and creates the tables
of the backfill and backfills every repository again, and a server of the version before then refuses the store.

**Verification:** tests pass

**Depends on:** Task 1

### Task 4: Read the error annotations of a job when the board keeps it as failed

**Behavior:** When the keep of a job tells to read its annotations, or when the store gives failed jobs to read for a
new run or attempt that the keeper kept with its jobs, the keeper reads the error annotations of each job from GitHub,
keeps them, and sends an update to each open page of the repository. The worker and the poll both reach this through
the keeper.

**Acceptance Criteria:**
- [ ] A `workflow_job` delivery that completes a job of a held run with the conclusion `failure` makes the worker read
  the annotations of the job, and the store then holds its error annotations.
- [ ] A delivery that completes a job with `success`, `skipped` or `cancelled` reads nothing, and so does a repeat of the
  delivery of a failed job whose annotations the store holds.
- [ ] A new run or attempt whose jobs the worker reads with failed jobs gets the annotations of each failed job read in
  the same keep, in the order of the jobs, at most 20.
- [ ] After the keep of a failed job, each open stream of the repository gets an update before the read of the
  annotations, and another after their keep.
- [ ] The worker reads the annotations with the client of the repository of the job, also when the store holds more
  than one repository.
- [ ] When GitHub refuses the read, the store keeps the job as the delivery gives it, the log names the repository, the
  run, the job and the cause, the delivery counts as worked, and the repository is not marked to backfill. In the keep of
  a new run, the first refused read ends the reads of that keep. A later keep of the job reads again.
- [ ] An error of the store at the keep of the annotations makes the worker try the delivery again after 1 second, and
  the annotations are kept when the store works again.

**Affected Files/Modules:**
- `internal/server/keeper.go` — the read and the keep of the annotations after the keep of a job or of a run
- `internal/server/worker_test.go` — tests in the groups `workflow_job`, `new run` and `updates`
- `internal/server/setup_test.go` — the answer of the fake GitHub for the annotations of a job

**Patterns to Follow:**
- `internal/server/keeper.go:40-96`
- `internal/server/keeper.go:137-170`
- `internal/server/worker_test.go:459-660`
- `internal/server/worker_test.go:776-840`
- `internal/server/worker_test.go:3837-3870`
- `internal/server/setup_test.go:1218-1255`
- The tests run in `testing/synctest`, as each test of `TestWorker` does, so no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `keeper.keepApprovals` reads GitHub after the keep of a job or a run from the report of the
store, keeps the answer and sends an update; the variation is one read for each failed job with a bound for each
attempt, and a refusal that GitHub gives an App with no Checks permission.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1, Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the board reads and keeps the error annotations

**Behavior:** The docs say when the board reads the error annotations of a job and at what cost, what the store keeps,
why the App asks for the Checks permission, and how an operator gives that permission to an App that has none.

**Acceptance Criteria:**
- [ ] The table of "The App" in `docs/server.md` has the row Checks, Read. A paragraph tells the operator of an App
  with no Checks permission to open **Developer settings**, then **GitHub Apps**, then the App, and under **Permissions &
  events**, **Repository permissions**, to give **Checks** the access **Read-only** and save; and that the owner of each
  installation then accepts the new permission on the page of the installation. Until then GitHub answers 403 to the
  read of the annotations of a private repository, the board logs it, and the other reads work as before.
- [ ] The sentence of "The Pushes" that says the App has no Checks permission for the check suites says that the board
  reads no check suite.
- [ ] "The Store" has the row of the table `job_annotations`, names it among the tables of the backfill in the versions
  sentence and among the rows that leave with a job, a run and a repository, and says that the tables of the new version
  are the first with the annotations, so the first start on it backfills each repository again and a server of the
  version before refuses the store.
- [ ] "The Work of a Delivery" says that a `workflow_job` delivery that completes a job in the state failure reads the
  error annotations of the job, at 1 call, with the bound of 20 jobs for each attempt, with no stop at a share of the rate
  limit, that the server sends an update after the keep, and gives the log line of a refused read. "A New Run" says the
  same for the failed jobs of a new run or attempt. The poll keeps each job "as for a `workflow_job` delivery", so "The
  Poll of the Repositories" needs no change.
- [ ] The docs say that the backfill reads no annotation, so "The Calls to GitHub" stays as it is.
- [ ] "The Data From GitHub" of `docs/design.md` has the row of the annotations of a job, with its endpoint and the
  `workflow_job` delivery whose completion in the state failure starts the read; "The GitHub App" has the row Checks;
  and "The Store" has the row `job_annotations`.
- [ ] The sentence "The details show no logs ... and no annotations" of "The Details of a Run or a Job" stays true.
- [ ] Each list of docs/server.md that names every table, or what a repository or a run takes with it when it leaves
  the store, names the annotations (learning "A new page or table of the board makes the lists of docs/server.md
  short").

**Affected Files/Modules:**
- `docs/server.md` — "The App", "The Store", "The Pushes", "The Work of a Delivery" and "A New Run"
- `docs/design.md` — "The Data From GitHub", "The GitHub App" and "The Store"

**Patterns to Follow:**
- `docs/server.md:414-444`
- `docs/server.md:494-657`
- `docs/server.md:1034-1040`
- `docs/server.md:2172-2205`
- `docs/server.md:2222-2261`
- `docs/design.md:39-63`
- `docs/design.md:254-282`
- `docs/design.md:409-449`

**Testable:** No

**Certainty:** high — each section has rows and sentences of the same kind for the approvals of a run and the
permissions of the App.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 to 4

**Depends on:** Task 2, Task 4

## Summary

- 5 tasks. The read of GitHub comes first, with the types that the store keeps. The permission stands alone, because it
  changes what every App can read. The store follows the read, the keeper joins them, and the docs come last.
- Story criteria covered: none in full. This change reads and keeps the error annotations that the details of a failed
  job need for criteria 2 and 3 (the annotations).
- Task 2 and task 3 are high blast radius: a new permission of the App, and a new version that backfills every
  repository again.
- Every new method of `store.Store` is in task 3 (learning "A store method that a later task adds puts store.go in two
  task commits"), and the read with its errors is in task 1. Task 3 adds a field to `store.RunOfKeptJob`, which
  `keeper.go` reads only from task 4 on, so the build stays green with no change of `keeper.go` in task 3.
