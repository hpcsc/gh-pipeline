## Contents
1. Task 1: Read the last commits of a branch
2. Task 2: Read a repository of an installation with an installation token of the App
3. Task 3: Keep the commits, runs and jobs of a repository in the store
4. Task 4: Read the last 50 commits of the default branch and their runs for each repository in the store
5. Task 5: Delete the runs older than the days that --keep-runs-days sets
6. Task 6: Document the backfill and the deletion of old runs

## Story Reference

From US-007, "Run a board for the repositories of a team", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-007`).

For each repository that the store holds, the server reads the last 50 commits of the default branch and the runs of
each commit, with their jobs, through an installation token of the App, and keeps them in the store. This is the
backfill of the repository. At start and every hour, the server deletes the runs that GitHub created more than 90
days before; `--keep-runs-days` changes the number of days.

Story acceptance criteria that this change covers:
- For each repository, the board reads the last 50 commits of the default branch and their runs. (The list of the
  repositories is not here.)
- The server deletes runs older than 90 days. A flag changes the number of days.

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
- The pages of the board do not change. No page shows a commit, a run or the state of a backfill; the server log
  tells the backfill of each repository.
- A repository is read once. A run that changes on GitHub after its backfill keeps the state that the backfill read.
- The store keeps the last attempt of each run, as the list of runs of GitHub gives it. Earlier attempts are not
  read.
- The store keeps no workflow file and no upstream workflows. The read of the runs still reads the workflow file of
  each `workflow_run` run, as the CLI does.
- The workflow path and the `display_title` of a run, and the author and the time of a commit.
- Branches other than the default branch, and pull requests.
- The deletion removes runs and their jobs. Commits stay.
- The database has one version of its tables. An upgrade of a database that older tables made is out of scope.

**Deferred:**
- None.

## Codebase Context

- `internal/server` has the server of `gh-pipeline serve` with its config (data folder, public address, listen
  address, and an `*http.Client` for GitHub), and the worker, which works the deliveries of the store one at a time
  and keeps the installations and the repositories that the `installation` and `installation_repositories`
  deliveries name. `internal/store` is the SQLite database of the board, with its tables of installations,
  repositories and deliveries, created at first open. `github.App` in `internal/github/app.go` holds the ID and the
  private key of the App; `github.Repository` holds the ID, the installation ID, the owner and the name of a
  repository. Find the code by these names.
- `docs/design.md:219-220`: when a user installs the App on a repository, the worker reads the last 50 commits of
  the default branch, and their runs through the REST API. `docs/design.md:253-266`: the tables `commits`
  (repository, SHA), `runs` (run ID, attempt) and `jobs` (job ID), and the deletion of runs older than 90 days.
  `docs/design.md:238-239`: the store keeps only what GitHub sent, and `pipeline` derives every link each time.
- `docs/design.md:309`: the App gets its installation tokens through `bradleyfalzon/ghinstallation`. An installation
  token lasts one hour. The rate limit of an installation is at least 5,000 calls each hour.
- `internal/github/client.go`: `DefaultBranch` (`:56-63`) reads the default branch. `Runs` (`:65-103`) reads every
  run of a commit over every page, the jobs of each run, and the workflow file of each `workflow_run` run, and gives
  `pipeline.Run` values with their jobs. `jobs` (`:130-147`) maps the jobs and does not keep their IDs.
  `PushedWith` (`:171-225`) turns a 404 into "none" and not into an error. `explain` (`:289-315`) turns a rate limit
  into a message with the time when it resets.
- `internal/cli/root.go:66-112` is the CLI reading a commit and its runs through the client, in the order that a
  backfill also needs. `internal/cli/session.go:12-24` makes an `*http.Client` that carries a token for one host.
- `internal/cli/root.go:29-63` defines the flags of the commands, with an environment variable as a source.
- `internal/pipeline/run.go:15-31`, `internal/pipeline/job.go:5-11` and `internal/pipeline/commit.go:3-6` are the
  values that the store keeps and gives back, so that `pipeline.New` can take them as the CLI gives them.
- `tasks/learnings.md`: a read of `github.Client` and its errors is one task, and each branch needs a test in
  `internal/github/client_test.go`; the list of runs of GitHub stops after 1,000 runs when it is filtered; each test
  file starts with the `unit` build tag; `clerk lint` refuses a method that lives apart from the file that declares
  its type.
- Words: "backfill" is the read of the last 50 commits of the default branch of a repository and their runs, as
  `docs/design.md:234` names it. "Days to keep runs" is the number of days that the server keeps a run, from the
  time when GitHub created it. "Installation token" is the token that the App gets for one installation.

## Tasks

### Task 1: Read the last commits of a branch

**Behavior:** The client reads the last commits of a branch, newest first, up to a number that the caller gives,
each with its SHA and its subject.

**Acceptance Criteria:**
- [x] The client gives the commits of a branch newest first, at most the number asked for, each with its SHA and
  the first line of its message as its subject.
- [x] A branch with fewer commits than the number asked for gives all of them.
- [x] An empty repository, which GitHub answers with 409, gives no commits and no error.
- [x] A rate limit tells when the limit resets. Any other refusal gives the error of the other reads of the client.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the last commits of a branch.
- `internal/github/client_test.go`
- `internal/github/testdata/` — a trimmed answer of GitHub for the list of commits of a branch.

**Patterns to Follow:**
- `internal/github/client.go:56-63`
- `internal/github/client.go:171-186`
- `internal/github/client.go:284-287`
- `internal/github/client_test.go:177-199`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/client.go:56-63` and `:171-186` are reads of the same client, one with a
refusal that gives "none".

**Blast radius:** low — a read of one repository.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 2: Read a repository of an installation with an installation token of the App

**Behavior:** The App gives a client for a repository of one of its installations. The client sends an installation
token with each read. The App gets the token from GitHub with its ID and private key, and gets a new one before it
expires.

**Acceptance Criteria:**
- [x] The client of a repository of an installation sends, with each read, an installation token that GitHub gave
  the App for that installation.
- [x] The App asks GitHub for the token with a token that its private key signed, and asks for no token of another
  installation.
- [x] One installation token serves every read until shortly before it expires, and then the App gets a new one.
- [x] The installation token and the token that the private key signed go only to api.github.com.
- [x] A private key that does not parse gives an error that says so, without the key.
- [x] A refusal of GitHub to give a token, for example for an installation that was removed, gives an error that
  names the installation.

**Affected Files/Modules:**
- `internal/github/app.go` — the client of a repository of an installation.
- `internal/github/app_test.go`
- `go.mod`, `go.sum` — `bradleyfalzon/ghinstallation`.

**Patterns to Follow:**
- `internal/cli/session.go:12-24`
- `internal/github/client.go:27-40`
- `internal/cli/root_test.go:518-567`

**Testable:** Yes — the tests are written in this task, with a private key that the test makes.

**Certainty:** medium — `internal/cli/session.go:12-24` gives a client that carries a token for one host; a token
that the App signs for and renews each hour, through `ghinstallation`, is the variation.

**Blast radius:** high — credential handling: the private key of the App signs for each installation token, and
each token can read every repository of its installation.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 3: Keep the commits, runs and jobs of a repository in the store

**Behavior:** The store keeps the commits of a repository and the runs of each commit with their jobs, and gives them
back as the values of `pipeline`. Each job keeps the ID that GitHub gives it. The data of a repository leaves the
store with the repository.

**Acceptance Criteria:**
- [x] The store keeps the commits of a repository by SHA, with their subject, and the runs of each commit by run ID
  and attempt, with their jobs by job ID.
- [x] The store gives back the commits of a repository, and the runs of a commit with their jobs, as the values of
  `pipeline` that the client gave it.
- [x] A second write of a run with the same ID and attempt replaces the first, with its jobs.
- [x] Each job that the client reads has the ID that GitHub gives it.
- [x] A repository that leaves the store takes its commits, runs and jobs with it.
- [x] The rows stay after the store is opened again.

**Affected Files/Modules:**
- `internal/store/store.go` — the commits, runs and jobs of a repository.
- `internal/store/store_test.go`
- `internal/pipeline/job.go` — the ID of a job.
- `internal/github/client.go` — the ID of each job that the client reads.
- `internal/github/client_test.go`

**Patterns to Follow:**
- `internal/pipeline/run.go:15-31`
- `internal/pipeline/job.go:5-11`
- `internal/github/client.go:130-147`
- `docs/design.md:253-266`

**Testable:** Yes — the tests are written in this task, with a temporary database file.

**Certainty:** medium — `internal/pipeline/run.go:15-31` and `internal/github/client.go:130-147` give the values and
their mapping; writing them to a database and reading them back is the variation.

**Blast radius:** low — the store holds a copy of what GitHub sent.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 4: Read the last 50 commits of the default branch and their runs for each repository in the store

**Behavior:** For each repository in the store with no finished backfill, the worker reads the default branch, its
last 50 commits, and the runs of each commit with their jobs, through an installation token, and keeps them. It
reads one repository at a time, at start, when a repository joins the store, and every hour for a backfill that did
not finish.

**Acceptance Criteria:**
- [x] A repository that joins the store gets its backfill: the default branch, its last 50 commits, and the runs of
  each commit with their jobs, in the store.
- [x] The backfill keeps no run that GitHub created before the days to keep runs.
- [x] A repository whose backfill finished is not read again, also after a restart.
- [x] A repository with a backfill that did not finish is read again at start and every hour.
- [x] A rate limit or any other refusal stops the backfill of that repository. The log names the repository and the
  cause, and for a rate limit the time when it resets. The commits and runs that the backfill kept stay.
- [x] An empty repository, and a repository with no runs, finish their backfill.
- [x] A repository that leaves the store during its backfill keeps no commits or runs in the store.
- [x] The worker reads one repository at a time, with one request at a time, and the work of deliveries goes on
  during a backfill.
- [x] The log names each repository that finished its backfill, with the number of commits and runs that it kept.

**Affected Files/Modules:**
- `internal/server/worker.go` — the backfill.
- `internal/server/worker_test.go`
- `internal/store/store.go` — the backfill state of each repository.
- `internal/store/store_test.go`
- `internal/server/server.go` — the server gives the worker the App and the days to keep runs.

**Patterns to Follow:**
- `internal/cli/root.go:66-112`
- `task:1`
- `task:2`
- `task:3`

**Testable:** Yes — the tests are written in this task, with a fake GitHub and a temporary database file.

**Certainty:** medium — `internal/cli/root.go:66-112` reads a commit and its runs in the same order; 50 commits in
the background, under the rate limit of an installation, with a try again every hour, is the variation.

**Blast radius:** low — the backfill reads only what GitHub lets the installation read, and writes a copy of it.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1, Task 2, Task 3

### Task 5: Delete the runs older than the days that --keep-runs-days sets

**Behavior:** At start and every hour, the server deletes each run that GitHub created more than the days to keep
runs before, with its jobs, and each delivery that it received more than 14 days before. `--keep-runs-days` sets the
days, 90 when it is not given.

**Acceptance Criteria:**
- [x] `gh-pipeline serve --keep-runs-days <days>` and `GH_PIPELINE_KEEP_RUNS_DAYS` set the days to keep runs. The
  default is 90.
- [x] A value that is not a whole number of 1 or more is refused with a message that names the flag, and the command
  exits with 1.
- [x] At start and every hour, the server deletes each run that GitHub created more than that number of days before,
  with its jobs. A run created after that time stays.
- [x] At start and every hour, the server deletes each delivery that it received more than 14 days before.
- [x] Commits stay.
- [x] The log tells the number of runs and of deliveries that each deletion removed.

**Affected Files/Modules:**
- `internal/store/store.go` — the deletion of old runs and old deliveries.
- `internal/store/store_test.go`
- `internal/server/server.go` — the deletion at start and every hour, which a `schedule.Loop` runs, as it runs the
  backfill.
- `internal/server/worker_test.go`
- `internal/server/server.go` — the days to keep runs in the config.
- `internal/cli/root.go` — the flag.
- `internal/cli/root_test.go` — the refusal of a wrong value.

**Patterns to Follow:**
- `internal/cli/root.go:29-63`
- `internal/cli/root_test.go:569-628`
- `task:3`
- `task:4`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/root.go:29-63` gives a flag with an environment variable; a deletion that runs
every hour is the variation.

**Blast radius:** high — a destructive write: a wrong limit deletes runs that the backfill does not read again.

**Verification:** `task test:unit` passes.

**Depends on:** Task 4

### Task 6: Document the backfill and the deletion of old runs

**Behavior:** `docs/server.md` tells what the server reads for each repository, what that costs in calls to GitHub,
and when it deletes old runs.

**Acceptance Criteria:**
- [ ] `docs/server.md` tells the backfill: the last 50 commits of the default branch, their runs and jobs, read once
  for each repository, and the log line of each repository.
- [ ] `docs/server.md` tells the calls that a backfill costs (one for each commit, one for each run, and one for each
  workflow file of a `workflow_run` run), the rate limit of an installation, and what happens at a rate limit.
- [ ] `docs/server.md` gives `--keep-runs-days` with its environment variable and its default, and tells that the
  server deletes deliveries after 14 days.

**Affected Files/Modules:**
- `docs/server.md` — the backfill and the deletion.

**Patterns to Follow:**
- `docs/cli.md`

**Testable:** No

**Certainty:** high — `docs/cli.md` is the precedent for the docs of a mode of the binary.

**Blast radius:** low — documentation only.

**Verification:** Read `docs/server.md` against `go run ./cmd/gh-pipeline serve --help` and the tests of tasks 1 to
5.

**Depends on:** Task 5

## Summary

- 6 tasks.
- Order: the three parts that the backfill needs, each on its own (tasks 1 to 3: the read of the commits, the
  installation token, the store of commits, runs and jobs); then the backfill (task 4), which joins them; then the
  deletion of old runs (task 5), which needs runs in the store. The docs come last (task 6).
- Story acceptance criteria covered: the read of the last 50 commits of the default branch and their runs for each
  repository (task 4); the deletion of runs older than 90 days, with a flag for the days (task 5).
- Assessments: task 1 is high certainty, with the reads of the client as its precedent. Task 2 is high blast
  radius, because the private key signs for each installation token. Task 5 is high blast radius, because it
  deletes runs.
