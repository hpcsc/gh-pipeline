## Contents
1. Task 1: Mark a workflow_run run with no upstream run on the commit "upstream run not found"
2. Task 2: Show a manual run with the login of the person who started it
3. Task 3: List the runs that GitHub runs on the newest commit of the default branch under "Other runs on this SHA"
4. Task 4: Show the marks of the runs at the top level and the other runs in docs/cli.md

## Story Reference

From US-002, "Show which run started which", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-002`).

`gh pipeline <ref>` tells why each run that the commit did not start is in its output. A `workflow_run` run whose
upstream run is not on the commit has the mark "upstream run not found". A `workflow_dispatch` run is a manual run,
with the login of the person who started it. Runs of the events that GitHub runs on the newest commit of the default
branch go to a separate list, "Other runs on this SHA", with one line that tells why.

Story acceptance criteria that this change covers:
- A `workflow_run` run with no upstream run on the commit shows at the top level, with the mark "upstream run not
  found".
- A `workflow_dispatch` run shows at the top level as a manual run, with the login of the person who started it.
- Runs with the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`, `schedule` and
  `dynamic` show in a separate list, "Other runs on this SHA". One line tells why.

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
- The rule that finds the upstream run of a run does not change, and no link is exact.
- The candidates for the upstream run are the completed runs (`docs/design.md:93-94`). While a person re-runs the
  upstream run, the run that an earlier attempt started has no candidate, and shows the mark "upstream run not
  found" until the re-run ends.
- A run with an event that is not in the list of other runs, and that is not `workflow_run` or
  `workflow_dispatch`, for example `repository_dispatch`, shows at the top level with its event and no mark
  (`docs/design.md:139-142`).
- A commit whose only runs are other runs does not search for a newer commit of its push.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:** None. This change ends where the story ends.

## Codebase Context

- `internal/pipeline` has no I/O, and takes and gives plain values (`docs/design.md:27`, `docs/design.md:33-34`).
  `pipeline.New` (`internal/pipeline/pipeline.go`) builds the `Pipeline` of a commit. Its runs are the runs with no
  upstream run on the commit, in the order in which GitHub created them. Each run with the event `workflow_run` that
  has an upstream run is among the downstream runs of that run, with the rule that found the link (`ended last` or
  `earlier attempt`). A `workflow_run` run with no upstream run on the commit stays at the top level, with no rule.
  Read `internal/pipeline/run.go` and `internal/pipeline/pipeline.go` for the names that the code uses.
- `Run.Skipped` in `internal/pipeline/run.go` is a rule that a run answers from its own fields.
- `Client.run` in `internal/github/client.go` maps one run of the API to a `pipeline.Run`. The REST API gives each
  run the person who started it (`actor`) and the person who started its last attempt (`triggering_actor`). The
  person who started the run is `actor`.
- `internal/cli/text/text.go`: `Write` prints the commit line, a blank line, then the runs, each with its jobs and
  its downstream runs under it, with their marks; a commit with no runs gets one of two messages in their place.
  `runLine` builds a run line, and the attempt number on it shows only in some cases.
- This breakdown names the code in `internal/pipeline`, `internal/github/client.go` and `internal/cli/text` by
  function, not by line. Find the code by these names.
- `internal/cli/root.go:98-109` searches for a newer commit of the push only when the commit has no runs at all.
- `internal/cli/root_test.go` runs the command against a fake GitHub on the socket of the `gh` session (see the
  learning "Test a command of internal/cli through the gh socket" in `tasks/learnings.md`). `answerRuns` serves
  `testdata/runs.json` and `testdata/jobs/*.json`. `testdata/runs.json` has a `workflow_dispatch` run, Release.
- `docs/design.md:123-131` names the events of the other runs and tells why: GitHub runs them on the newest commit of
  the default branch, not on the commit that the event is about. A comment on a pull request starts an
  `issue_comment` run with the SHA of the default branch.
- `docs/design.md:58-59`: GitHub records the person who started a `workflow_dispatch` run.
- From `tasks/learnings.md`: a read of `github.Client` and its errors is one task, and each branch of the client
  needs its own test in `internal/github/client_test.go`. Each test file starts with the `unit` build tag, or
  `task test:unit` does not run it.
- Words: "manual run" is a run that a person started with `workflow_dispatch`. "Other runs" are the runs that have
  the SHA of the commit but whose event GitHub runs on the newest commit of the default branch. "Actor" is the login
  of the person who started a run. "Mark" is the text on a run line that tells how the run came to run; it is not
  the status icon.

## Tasks

### Task 1: Mark a workflow_run run with no upstream run on the commit "upstream run not found"

**Behavior:** A run with the event `workflow_run` that has no upstream run on the commit stays at the top level, and
its run line has the mark "upstream run not found".

**Acceptance Criteria:**
- [x] A run with the event `workflow_run` and no upstream run on the commit has its upstream run not found.
- [x] Its run line, at the top level, has the mark "upstream run not found".
- [x] A run at the top level with another event has no such mark.
- [x] A run under its upstream run has no such mark.
- [x] `gh pipeline <ref>` prints the mark for a `workflow_run` run whose upstream workflows have no completed run on
  the commit.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — a `workflow_run` run with no upstream run on the commit.
- `internal/pipeline/run_test.go` — the cases.
- `internal/cli/text/text.go` — the mark on the run line.
- `internal/cli/text/text_test.go` — the mark.
- `internal/cli/root_test.go` — the mark in the output of the command.

**Patterns to Follow:**
- `internal/pipeline/run.go` (`Run.Skipped`)
- `internal/pipeline/run_test.go`
- `internal/cli/text/text.go` (`runLine`, the attempt number)

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Run.Skipped` in `internal/pipeline/run.go` is a rule that a run answers from its own fields,
and the attempt number in `runLine` of `internal/cli/text/text.go` a field that a run line shows only in some cases.

**Blast radius:** low — plain values, and output for a person.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 2: Show a manual run with the login of the person who started it

**Behavior:** The client gives each run the login of the person who started it. A run with the event
`workflow_dispatch` is a manual run: it shows at the top level, and its run line says that it is a manual run and
gives that login.

**Acceptance Criteria:**
- [x] The client gives each run the login of the person who started it.
- [x] A run with the event `workflow_dispatch` is a manual run.
- [x] The run line of a manual run says that it is a manual run, and gives the login of the person who started it.
- [x] A run with another event shows no login.
- [x] `gh pipeline <ref>` prints a manual run at the top level with the login of the person who started it.

**Affected Files/Modules:**
- `internal/github/client.go` — the login of the person who started each run.
- `internal/github/client_test.go` — the login in the runs that the client gives.
- `internal/github/testdata/` — the person who started each run, in the answers of the runs endpoint.
- `internal/pipeline/run.go` — the login of the person who started a run, and a manual run.
- `internal/pipeline/run_test.go` — a manual run.
- `internal/cli/text/text.go` — the manual run and its login on the run line.
- `internal/cli/text/text_test.go` — the manual run.
- `internal/cli/root_test.go` — the manual run in the output of the command.
- `internal/cli/testdata/runs.json` — the person who started each run.

**Patterns to Follow:**
- `internal/github/client.go` (`Client.run`)
- `internal/github/client_test.go`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Client.run` in `internal/github/client.go` maps each field of a run from the API, and task 1
gives a mark on a run line from a rule of the run.

**Blast radius:** low — the login is public on the page of the run, and the output is for a person.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: List the runs that GitHub runs on the newest commit of the default branch under "Other runs on this SHA"

**Behavior:** The runs of the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`,
`schedule` and `dynamic` are not among the runs of the commit. `gh pipeline <ref>` prints them after the runs of the
commit, under the line "Other runs on this SHA", with one line that tells why: GitHub runs these events on the
newest commit of the default branch, not on the commit that the event is about.

**Acceptance Criteria:**
- [x] The runs of the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`, `schedule` and
  `dynamic` are other runs, apart from the runs of the commit.
- [x] The other runs are in the order in which GitHub created them. A run whose upstream run is an other run stays
  under it.
- [x] After the runs of the commit, the output prints the line "Other runs on this SHA", one line that tells why,
  and then each other run with its jobs.
- [x] A commit with no other runs prints no such list.
- [x] A commit whose only runs are other runs prints that GitHub has no workflow run for this commit yet, and then
  the list of other runs.
- [x] `gh pipeline <ref>` prints an `issue_comment` run in the list of other runs, and not among the runs of the
  commit.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — the other runs, apart from the runs of the commit.
- `internal/pipeline/pipeline_test.go` — the other runs.
- `internal/cli/text/text.go` — the list of other runs, with its line that tells why.
- `internal/cli/text/text_test.go` — the list.
- `internal/cli/root_test.go` — the list in the output of the command.
- `internal/cli/testdata/` — a run of one of these events, with its jobs.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go` (`New`)
- `internal/pipeline/pipeline_test.go`
- `internal/cli/text/text.go` (`Write`)
- `docs/design.md:123-131`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `New` in `internal/pipeline/pipeline.go` orders the runs of a commit, and `Write` in
`internal/cli/text/text.go` prints a message in place of the runs; a second list of runs, apart from the runs of the
commit, with its own heading and a line that tells why, is the variation.

**Blast radius:** low — plain values, and output for a person.

**Verification:** `task test:unit` passes.

**Depends on:** Task 2

### Task 4: Show the marks of the runs at the top level and the other runs in docs/cli.md

**Behavior:** `docs/cli.md` shows an example of the output with a manual run, a run with the mark "upstream run not
found" and the list of other runs, and tells what each one means.

**Acceptance Criteria:**
- [x] The example of the output shows a manual run with the login of the person who started it.
- [x] It shows a `workflow_run` run with the mark "upstream run not found", and says when a run gets that mark.
- [x] It shows the list "Other runs on this SHA" with its line that tells why, and names the events whose runs go
  there.
- [x] It says that a commit whose only runs are other runs prints that GitHub has no workflow run for this commit
  yet, and then the other runs.

**Affected Files/Modules:**
- `docs/cli.md` — the marks of the runs at the top level, and the list of other runs.

**Patterns to Follow:**
- `docs/cli.md` (the section "The Pipeline of a Commit")

**Testable:** No — documentation only.

**Certainty:** high — the section "The Pipeline of a Commit" of `docs/cli.md` gives the form of an example of the
output and of the notes under it.

**Blast radius:** low — documentation only.

**Verification:** manual check: each example matches the output of `task cli -- <ref>` for a commit with such runs,
apart from the SHAs, names and times.

**Depends on:** Task 3

## Summary

- 4 tasks.
- Order: the mark of a `workflow_run` run at the top level first (task 1), because it uses only the link that the
  pipeline already finds; then the manual run (task 2), which adds a field from the API; then the list of other
  runs (task 3), which changes the shape of the output; then the docs (task 4).
- Story acceptance criteria covered: "upstream run not found" (task 1), the manual run with its login (task 2), and
  "Other runs on this SHA" (task 3).
- Assessments: tasks 1, 2 and 4 are high certainty, each with its precedent named; task 3 is medium. No task is low
  certainty, because each task adds one field or one list to code that already shows the runs of a commit. No task
  is high blast radius: every task only reads, and the output is for a person.
