## Contents
1. Task 1: Order the runs of a commit, and measure the run time of each run and job
2. Task 2: List the runs of the commit under the commit line
3. Task 3: List the jobs of each run under the run
4. Task 4: Find the newer commit that a commit with no runs came in one push with
5. Task 5: Say why a commit has no runs
6. Task 6: Show the output of gh pipeline in docs/cli.md

## Story Reference

From US-001, "List every run and job of a commit in the terminal", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-001`).

Under the commit line, `gh pipeline <ref>` lists each run of the commit, in the order in which GitHub created them,
and under each run its jobs. A commit with no runs gets a message instead: the newer commit that it came in one push
with, or that GitHub has no workflow run for it yet.

Story acceptance criteria that this change covers:
- Each run shows its workflow name, event, status, run time and URL. A run with an attempt above 1 also shows its
  attempt number. The runs are in the order in which GitHub created them.
- Under each run, each job shows its status and its run time. A skipped job shows "skipped". A job in progress shows
  its run time so far.
- A commit can have no runs because it came in one push with a newer commit. The output then names that newer
  commit. Otherwise it says that GitHub has no workflow run for this commit yet.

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
- Which run started which. A `workflow_run` run lists at the top level with the other runs, in the order of creation,
  with no upstream run and no mark such as "derived".
- Runs whose event GitHub runs on the newest commit of the default branch (`issue_comment`, `pull_request_review`,
  `pull_request_review_comment`, `schedule`, `dynamic`) list with the other runs. The command does not set them
  apart.
- The wait of a job for a runner, the environment of a job, and its matrix values.
- The earlier attempts of a run and their jobs. Only the last attempt shows.
- The runs of the newer commit that a commit came in one push with. The output names that commit, and does not list
  its runs.
- A commit with no runs that is not on the default branch gets the message that GitHub has no workflow run for it
  yet, also when it came in one push with a newer commit of another branch.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:** None. This change ends where the story ends.

## Codebase Context

- The code that this change builds on:
  - `internal/pipeline` — `Commit`, with its SHA, its subject and its short SHA. The package has no I/O.
  - `internal/github` — `Client` reads one repository from the REST API of its host: the commit of a ref, and the
    default branch. It turns each refusal of GitHub into a clear error, and a rate limit into an error that tells
    when the limit resets. Its tests serve answers from `internal/github/testdata/`.
  - `internal/cli/text` — writes the commit line.
  - `internal/cli/root.go` — the root command takes a ref and `-R`, builds the client from the `gh` session, and
    prints the commit line. A failure prints to the standard error, with exit status 1.
- `docs/design.md:36-43` — the endpoints of the runs of a commit (`head_sha`) and of the jobs of a run. The list of
  runs shows only the last attempt of each run (`docs/design.md:133-137`). The REST API gives a run no end time;
  a run that ended was last updated when it ended.
- `docs/design.md:68-69` — the CLI has no `push` webhook, so it takes the next newer commit that has runs as the
  commit that a commit with no runs came in one push with, and that link is derived.
- `docs/design.md:44` — the compare endpoint lists the commits between two commits.
- `docs/proposal.md:51-62` — the planned output: a status icon, the workflow name, the event in brackets and the
  run time on each run line; the jobs indented under the run, with their run times in one column; "skipped" in place
  of a run time. This change shows no tree marks (`└`) and no environments (`→ staging`).
- `internal/cli/version/version.go:23-50` and `version_test.go:13-58` — pure functions over plain values, and one
  umbrella test per type with `t.Run` groups and testify `require`. Each test file starts with the `unit` build tag,
  or `task test:unit` does not run it.
- Words: run, job, event, attempt and pipeline as `docs/proposal.md:34-46` defines them; "run time" as the story
  writes it.

## Tasks

### Task 1: Order the runs of a commit, and measure the run time of each run and job

**Behavior:** The pipeline of a commit holds its runs in the order in which GitHub created them, each with its jobs.
Each run and each job gives its run time at a time that the caller gives, and tells whether it was skipped.

**Acceptance Criteria:**
- [x] Runs given in any order come out in the order of their creation times. Runs with the same creation time come
  out in the order of their IDs.
- [x] A run or a job that ended has the run time from its start to its end.
- [x] A run or a job in progress has the run time from its start to the time that the caller gives.
- [x] A run or a job that has not started has no run time.
- [x] A run or a job with the conclusion `skipped` is skipped.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — new: the pipeline of a commit, and its order of runs.
- `internal/pipeline/pipeline_test.go` — new.
- `internal/pipeline/run.go` — new: a run, at its last attempt, with its jobs and its run time.
- `internal/pipeline/run_test.go` — new.
- `internal/pipeline/job.go` — new: a job, with its run time.
- `internal/pipeline/job_test.go` — new.

**Patterns to Follow:**
- `internal/cli/version/version.go:23-50`
- `internal/cli/version/version_test.go:13-58`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/version/version.go:23-50` gives pure functions over plain values; times measured
against a clock that the caller gives, and an order over a list, are a variation that it does not have.

**Blast radius:** low — plain values with no I/O.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 2: List the runs of the commit under the commit line

**Behavior:** After the commit line, `gh pipeline <ref>` lists each run of the commit, in the order in which GitHub
created them. Each run line shows a status icon, the workflow name, the event, the run time and the URL of the run,
and the attempt number when the attempt is above 1.

**Acceptance Criteria:**
- [ ] The client reads every run whose head SHA is the commit, over every page of the answer.
- [ ] A run that ended ends at the time of its last update.
- [ ] Each run line shows a status icon, the workflow name, the event, the run time and the URL.
- [ ] A run with an attempt above 1 shows its attempt number. A run at attempt 1 shows none.
- [ ] A run in progress shows its run time so far. A skipped run shows "skipped" in place of a run time. A run that
  has not started shows its status in place of a run time.
- [ ] The status icons follow `docs/proposal.md:55-62` for success and skipped. Failure, cancelled, in progress and
  queued each have their own icon.
- [ ] A run time under a minute shows seconds (`5s`). From a minute, it shows minutes and seconds with two digits
  (`6m 00s`). From an hour, it shows hours and minutes with two digits.
- [ ] A rate limit while the client reads the runs gives the message that tells when the limit resets.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the runs of a commit, over every page.
- `internal/github/client_test.go` — the runs, over more than one page.
- `internal/github/testdata/` — the answers of the runs endpoint.
- `internal/cli/text/text.go` — writes the pipeline: the commit line, then a line for each run.
- `internal/cli/text/text_test.go` — the run lines.
- `internal/cli/root.go` — the command reads the runs and writes the pipeline at the time of the read.
- `internal/cli/root_test.go` — the runs in the output of the command.

**Patterns to Follow:**
- `docs/proposal.md:51-62`
- `docs/design.md:36-43`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — it is the first read of a list over many pages in this repository.

**Blast radius:** low — it only reads, and the output is for a person.

**Verification:** `task test:unit` passes; manual check: `task cli -- main` in this clone lists the runs of the newest
commit of `main`.

**Depends on:** Task 1

### Task 3: List the jobs of each run under the run

**Behavior:** Under each run line, `gh pipeline <ref>` lists the jobs of the last attempt of the run. Each job line
shows a status icon, the name of the job and its run time.

**Acceptance Criteria:**
- [ ] The client reads the jobs of the last attempt of each run, over every page of the answer.
- [ ] Each job line is indented under its run, and shows a status icon, the name and the run time. The run times of
  the jobs of a run are in one column, as in `docs/proposal.md:55-57`.
- [ ] A skipped job shows "skipped" in place of a run time.
- [ ] A job in progress shows its run time so far.
- [ ] A job that has not started shows its status in place of a run time.
- [ ] A rate limit while the client reads the jobs gives the message that tells when the limit resets.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the jobs of each run, over every page.
- `internal/github/client_test.go` — the jobs, over more than one page.
- `internal/github/testdata/` — the answers of the jobs endpoint.
- `internal/cli/text/text.go` — a line for each job under its run.
- `internal/cli/text/text_test.go` — the job lines.
- `internal/cli/root_test.go` — the jobs in the output of the command.

**Patterns to Follow:**
- `task:2`
- `docs/proposal.md:55-57`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — task 2 gives the read over many pages and the run lines; one read for each run, and lines
under each run line, are a variation that it does not have.

**Blast radius:** low — it only reads, and the output is for a person.

**Verification:** `task test:unit` passes; manual check: `task cli -- main` in this clone lists the jobs under each
run.

**Depends on:** Task 2

### Task 4: Find the newer commit that a commit with no runs came in one push with

**Behavior:** For a commit with no runs, the client finds the commits of the default branch after it, and of these
the oldest that has runs. That is the commit that the commit came in one push with. The pipeline of the commit
holds it.

**Acceptance Criteria:**
- [ ] A commit with no runs, followed on the default branch by commits of which some have runs, gives the oldest of
  those that have runs.
- [ ] A commit that is the newest commit of the default branch gives none.
- [ ] A commit that is not on the default branch gives none.
- [ ] A commit whose newer commits have no runs gives none.
- [ ] The search costs a fixed number of reads, whatever the number of newer commits.
- [ ] The pipeline of a commit with no runs holds the commit that the search gives, if any. A pipeline with runs holds
  none.

**Affected Files/Modules:**
- `internal/github/client.go` — the search for the newer commit that has runs.
- `internal/github/client_test.go` — the cases of the search.
- `internal/github/testdata/` — the answers of the compare endpoint and of the runs that the search reads.
- `internal/pipeline/pipeline.go` — the newer commit that a pipeline with no runs holds.
- `internal/pipeline/pipeline_test.go` — a pipeline with no runs.

**Patterns to Follow:**
- `task:2`
- `docs/design.md:68-69`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — the design is what the task decides: which commits count as newer, and how to tell which of
them have runs in a fixed number of reads.

**Blast radius:** low — it only reads.

**Verification:** `task test:unit` passes.

**Depends on:** Task 3

### Task 5: Say why a commit has no runs

**Behavior:** When the commit has no runs, `gh pipeline <ref>` prints, after the commit line, the short SHA and the
subject of the newer commit that it came in one push with, and says that GitHub ran the workflows of the push for
that commit. When there is no such commit, it says that GitHub has no workflow run for this commit yet. The exit
status is 0 in both cases.

**Acceptance Criteria:**
- [ ] A commit with no runs and a newer commit of its push prints the short SHA and the subject of that newer commit.
- [ ] A commit with no runs and no newer commit of its push prints that GitHub has no workflow run for this commit
  yet.
- [ ] The exit status is 0 in both cases.
- [ ] A commit with runs does not search for a newer commit.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the two messages for a commit with no runs.
- `internal/cli/text/text_test.go` — the two messages.
- `internal/cli/root.go` — the command searches for the newer commit when the commit has no runs.
- `internal/cli/root_test.go` — both messages in the output of the command.

**Patterns to Follow:**
- `task:2`
- `task:4`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — task 2 gives the output and the command; an output with no runs, in two forms, is a
variation that it does not have.

**Blast radius:** low — the output is for a person.

**Verification:** `task test:unit` passes.

**Depends on:** Task 4

### Task 6: Show the output of gh pipeline in docs/cli.md

**Behavior:** `docs/cli.md` shows an example of the output of `gh pipeline <ref>`, and tells what each part means.

**Acceptance Criteria:**
- [ ] `docs/cli.md` shows an example with runs and jobs, with a run at an attempt above 1 and a skipped job.
- [ ] It lists the status icons and what each one means.
- [ ] It says that a run or a job in progress shows its run time so far.
- [ ] It shows the two messages for a commit with no runs, and says that the newer commit is the next commit of the
  default branch that has runs.

**Affected Files/Modules:**
- `docs/cli.md` — the output of `gh pipeline <ref>`.

**Patterns to Follow:**
- `docs/cli.md:16-27`
- `docs/proposal.md:51-62`

**Testable:** No — documentation only.

**Certainty:** high — `docs/cli.md:16-27` gives the form of a section, and `docs/proposal.md:51-62` the form of an
example of the output.

**Blast radius:** low — documentation only.

**Verification:** manual check: the example matches the output of `task cli -- <ref>` for a commit of this
repository, apart from the SHAs, names and times.

**Depends on:** Task 5

## Summary

- 6 tasks.
- Order: the plain values and their rules first (task 1), because every later task uses them; then the runs
  (task 2) and the jobs under them (task 3), each from the read to the output; then the search for the newer commit
  of the push (task 4) and the messages for a commit with no runs (task 5); then the docs (task 6).
- Story acceptance criteria covered: the runs (task 2), the jobs (task 3), and a commit with no runs (tasks 4 and 5).
- Assessments: task 2 is low certainty because it is the first read over many pages here. Task 4 is low certainty
  because the rule for the newer commit and its cost are what the task decides. No task is high blast radius: every
  task only reads, and the output is for a person.
