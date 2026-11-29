## Contents
1. Task 1: Give the result and the end of a pipeline whose runs have all completed
2. Task 2: Write the result of a pipeline with its time from the first queued run
3. Task 3: End the watch when its pipeline has ended, and write the result at the end
4. Task 4: Exit with 1 when a run of the watched pipeline failed or was cancelled
5. Task 5: Document the end of the watch and its exit status

## Story Reference

From US-003, "Watch a commit until its pipeline ends", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-003`).

`gh pipeline --watch` ends after three refreshes in a row with no run queued or in progress, or at once when every run
ended more than one minute before. While the commit has no run, it waits up to 5 minutes for the first run. At its end,
it prints the result of the pipeline and the time from the first queued run to the end of the last job. The exit status
is 0 when every run passed or was skipped, and 1 when a run failed or was cancelled. The runs that the commit did not
start do not count.

Story acceptance criteria that this change covers:
- When the commit has no run yet, for example right after a push, the watch waits up to 5 minutes for the first run.
- The watch stops after three refreshes in a row with no run queued or in progress. When every run ended more than one
  minute before, it stops at once. It then prints the result of the pipeline, and the time from the first queued run to
  the end of the last job.
- The exit status is 0 when every run passed or was skipped. It is 1 when a run failed or was cancelled. A run that the
  commit did not start, for example a run from a comment on a pull request, does not count.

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
- The overall state of the board header (`docs/server.md`, "The Header") keeps its rule: a cancelled run beside a run
  that succeeded shows success there. `Pipeline.State` does not change.
- The command without `--watch` exits with 0 for any pipeline, and prints no result line.
- How the watch refreshes stays as it is: the 15 seconds after the end of each read, the output in a terminal and
  outside one, the reads with the ETag of the answer before, a refresh that cannot reach GitHub, the answers of GitHub
  that end the watch, and the interrupt.
- No bound on the time of a watch while a run of the pipeline is queued or in progress, for example a run that waits for
  an approval.
- A `workflow_run` run that a run of another commit started, and that shows in the pipeline of the newest commit of the
  default branch, counts for the end and the result like any run of the pipeline. The command does not tell it apart.
- A watch that ends with no run of the commit prints no result line, and exits with 0.
- No line of the watch while it waits for the first run, beyond the output of the command for a commit with no run.
- `--json`, `--jq`, `--template` and `--pr`; the exit status of `--json --watch`.

**Deferred:** None. This change ends where the story ends.

## Codebase Context

- `internal/cli/watch/watch.go` — `Watch` reads the pipeline at its start and 15 seconds after the end of each read,
  through the function that its caller gives. It ends at the first refresh in which no run of the pipeline is queued or
  in progress, and gives its caller the pipeline of the last refresh that read it. In a terminal it draws each refresh
  on the alternate screen, and at its end leaves it and writes the last pipeline on the normal screen; outside a
  terminal it writes the last pipeline once, at its end. A refresh that cannot reach GitHub writes the line of
  `text.WriteRefreshError`, and the next refresh tries again. Its tests (`watch_test.go`, `TestWatch`) run in
  `testing/synctest` with a fake read, where the clock starts at 2000-01-01 00:00 UTC.
- `internal/pipeline/pipeline.go` — `RunsAtEveryDepth` (`:55-67`) gives the runs of the pipeline at every depth in the
  order of their creation, and not the other runs on the SHA; `State` (`:69-97`) is the overall state of the board
  header; `Duration` (`:111-129`) runs from the earliest creation of a run to the latest end of a run or a job, or to the
  time that the caller gives while a run has not completed. `PushedWith` holds the newer commit that a commit with no run
  came in one push with. `TestPipeline` (`pipeline_test.go`) groups by operation: `state` (`:294-395`), `duration`
  (`:429-494`).
- `docs/server.md:997-1006` — the rule of the overall state of a pipeline on the board. The board header writes the time
  as "First queued run to last job" (`internal/server/templates/commits.html:135`).
- `internal/cli/text/text.go` — `Icon` (`:107-122`) gives the status icon of a state; `Duration` (`:145-155`) the format
  of a run time. `internal/cli/text/refresh_error.go` writes the line of a refresh that cannot reach GitHub.
- `internal/cli/root.go:27-34` — `cli.Run` prints the error of the action to the standard error and returns 1, for any
  error. The action of `gh pipeline --watch` runs the watch and returns its error.
- `internal/cli/root_test.go` — the group `watch` of `TestRun` serves runs that all completed on 2026-11-20 (for example
  `runs_of_a_chain.json`, whose Deploy failed), so each `--watch` test ends at its first refresh. These tests cannot
  move a fake clock: a test that needs a second refresh waits 15 real seconds.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: the result of a pipeline is what the exit status of the watch follows; the overall state is the board's
  `Pipeline.State`; a conclusion belongs to one run or job.

## Tasks

### Task 1: Give the result and the end of a pipeline whose runs have all completed

**Behavior:** A pipeline whose runs have all completed has a result and an end. The result is failure when a run
failed, else cancelled when a run was cancelled, else skipped when every run was skipped, else success. The end is the
latest end of a run or a job. A pipeline with no run, or with a run that has not completed, has neither.

**Acceptance Criteria:**
- [ ] When every run of the pipeline has completed, the result is failure when a run has a conclusion other than
  success, skipped, neutral and cancelled; else cancelled when a run was cancelled; else skipped when every run was
  skipped or neutral; else success.
- [ ] A cancelled run beside a run that succeeded gives the result cancelled, where `State` gives success, and `State`
  keeps its values.
- [ ] A pipeline with no run, or with a run at any depth that has not completed, has no result.
- [ ] A downstream run at any depth counts for the result; the other runs on the SHA do not.
- [ ] The end of a pipeline whose runs have all completed is the latest end of a run or a job at every depth, also when
  that is the end of a run with no jobs. A pipeline with no run, or with a run that has not completed, has no end. The
  other runs on the SHA do not count.
- [ ] `Duration` keeps its values for each pipeline of its tests.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — the result and the end of a pipeline.
- `internal/pipeline/pipeline_test.go` — groups `result` and `end` of `TestPipeline`.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:69-97`
- `internal/pipeline/pipeline.go:111-129`
- `internal/pipeline/pipeline_test.go:294-395`
- `internal/pipeline/pipeline_test.go:429-494`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/pipeline/pipeline.go:69-97` derives the state of a pipeline from the states of its runs
at every depth, and `:111-129` its last end, with tests of each rule in `pipeline_test.go:294-494`.

**Blast radius:** low — plain values with no I/O; the exit status reads them in Task 4.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Write the result of a pipeline with its time from the first queued run

**Behavior:** The result line names the result of a pipeline with its status icon, and the time from the first queued
run to the end of the last job, in the format of a run time, with the words of the board header.

**Acceptance Criteria:**
- [ ] For a pipeline with a result, the line is a blank line, then the status icon of the result, the result
  (success, failure, cancelled or skipped), and "First queued run to last job" with the time in the format of a run
  time, for example `14m 32s`.
- [ ] The time runs from the earliest creation of a run of the pipeline to its end, at every depth; the other runs on the
  SHA do not count.
- [ ] A pipeline with no result writes nothing.
- [ ] A writer that fails gives its error.

**Affected Files/Modules:**
- `internal/cli/text/result.go` — new: the result line.
- `internal/cli/text/result_test.go` — new.

**Patterns to Follow:**
- `internal/cli/text/text.go:15-39`
- `internal/cli/text/text.go:107-155`
- `internal/cli/text/text_test.go:17-47`
- `internal/server/templates/commits.html:135`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/cli/text/text.go:15-39` writes a part of the output from a pipeline, and `:107-155` give
the status icon and the format of a run time that this line uses.

**Blast radius:** low — one line of text.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: End the watch when its pipeline has ended, and write the result at the end

**Behavior:** The watch ends after three refreshes in a row in which no run of the pipeline is queued or in progress,
or at once when every run of the pipeline ended more than one minute before. While the commit has no run, it waits up
to 5 minutes for the first run. At its end, it writes the result line under the last pipeline. This replaces the end at
the first refresh with no run queued or in progress.

**Acceptance Criteria:**
- [ ] The watch ends after three refreshes in a row in which no run of the pipeline, at any depth, is queued or in
  progress. The first refresh counts. A refresh with a run queued or in progress starts the row again, and so does a
  refresh that cannot reach GitHub.
- [ ] The watch ends at once, at the first refresh in which every run of the pipeline has completed and the end of the
  pipeline is more than one minute before the time of that refresh; also at the first refresh of the watch.
- [ ] A `workflow_run` run that a later read gives within the row of three refreshes shows, and the watch goes on with
  it. A run that waits for an approval keeps the watch going.
- [ ] While the pipeline has no run, the watch waits for the first run up to 5 minutes from its start, with a refresh
  every 15 seconds. A run that shows within the 5 minutes starts the rules above. At 5 minutes with no run, the watch
  ends with the output of the command for a commit with no run.
- [ ] A commit that came in one push with a newer commit ends the watch at once, at the first refresh that names that
  commit, with the output of the command for it.
- [ ] The other runs on this SHA neither keep the watch going, nor end the wait for the first run.
- [ ] At its end, after the pipeline of the last refresh, the watch writes the line of `text.WriteResult`: in a
  terminal on the normal screen after it leaves the alternate screen, outside a terminal after the pipeline. A watch
  that ends with no run, at an answer of GitHub that ends it, or at an interrupt writes no result line.
- [ ] The tests of the end at the first refresh with no run queued or in progress change to these rules. Each test runs
  in `testing/synctest` with a read that does no network I/O, and dates its runs from the start of the fake clock.

**Affected Files/Modules:**
- `internal/cli/watch/watch.go` — the end of the watch, the wait for the first run, and the result line at the end.
- `internal/cli/watch/watch_test.go` — the groups of `TestWatch` for the end of the watch and its result line.

**Patterns to Follow:**
- `internal/schedule/loop_test.go:17-100` — the tests run in `testing/synctest`, as this task's tests do.
- `internal/pipeline/pipeline.go:69-97`
- `internal/pipeline/pipeline.go:111-129`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/schedule/loop_test.go:17-100` moves the fake clock of `testing/synctest` across waits
of a loop; a row of three refreshes, a bound of 5 minutes from the start, and an end time of GitHub compared with the
clock are a variation that it does not have.

**Blast radius:** low — when the watch ends and what it writes; the exit status that scripts read comes in Task 4.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Exit with 1 when a run of the watched pipeline failed or was cancelled

**Behavior:** `gh pipeline --watch` exits with 1 when the result of the pipeline at the end of the watch is failure or
cancelled, with nothing on the standard error, because the result line says it. It exits with 0 when the result is
success or skipped, and when the watch ended with no run of the commit. The command without `--watch` keeps exit
status 0 for any pipeline.

**Acceptance Criteria:**
- [ ] A watched pipeline with a run that failed, at any depth, prints the pipeline and the result line, nothing to the
  standard error, and exits with 1.
- [ ] A watched pipeline with a cancelled run beside a run that succeeded exits with 1.
- [ ] A watched pipeline whose runs all passed or were skipped exits with 0.
- [ ] A failed or cancelled run in the list of other runs on this SHA does not make the exit status 1.
- [ ] An answer of GitHub that ends the watch, and an interrupt, still exit with 1 with their message on the standard
  error.
- [ ] Without `--watch`, a pipeline with a failed run exits with 0, as before.
- [ ] `gh pipeline --help` says for `--watch` that the watch ends with the result of the pipeline, and that the exit
  status is 1 when a run failed or was cancelled.
- [ ] The test of a commit whose runs have all completed under `--watch` prints the result line, and its exit status
  follows the result.
- [ ] No test of `internal/cli` waits for a refresh: each `--watch` test answers runs that ended more than one minute
  before the clock of the test, and none answers a commit with no run.

**Affected Files/Modules:**
- `internal/cli/root.go` — the exit status of the watch from the result of its last pipeline, and the use of
  `--watch`.
- `internal/cli/root_test.go` — the group `watch` of `TestRun`.
- `internal/cli/testdata/` — fixtures of runs that all passed or were skipped, of a cancelled run beside a run that
  succeeded, and of a failed run among the other runs on the SHA, all ended on 2026-11-20.

**Patterns to Follow:**
- `internal/cli/root.go:27-34`
- `internal/cli/root_test.go:127-148`
- `internal/cli/root_test.go:354-400`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/root.go:27-34` gives exit status 1 for any error of the action and prints it; an
exit status of 1 with nothing printed is a variation that it does not have.

**Blast radius:** high — the exit status of `--watch` is a contract that scripts outside the repository read: a wrong 0
lets a script go on after a failed or cancelled run.

**Verification:** `mise exec -- task test:unit` passes, and `go run ./cmd/gh-pipeline -R cli/cli <a SHA with a failed
run> --watch; echo $?` prints the result line and 1.

**Depends on:** Task 3

### Task 5: Document the end of the watch and its exit status

**Behavior:** `docs/cli.md` tells when the watch ends, what it prints at its end, and its exit status, and
`docs/design.md` gives the same rules in "The CLI".

**Acceptance Criteria:**
- [ ] The section "Watch a Commit" of `docs/cli.md` tells the end after three refreshes in a row with no run queued or
  in progress and why one is not enough, the end at once when every run ended more than one minute before, the wait of
  up to 5 minutes for the first run, and the end at once for a commit that came in one push with a newer commit.
- [ ] It shows the result line with an example, and tells that the time runs from the first queued run to the end of the
  last job.
- [ ] It gives the exit status in a table: 0 for success and skipped and for a watch that ends with no run, 1 for
  failure and cancelled, 1 for an answer of GitHub that ends the watch and for an interrupt. It tells that the other
  runs on this SHA do not count, and that a cancelled run beside a run that succeeded gives 1, where the board header
  shows success.
- [ ] The `--watch` bullets of "The CLI" in `docs/design.md` say "no run queued or in progress", the end at once after
  one minute, the wait of 5 minutes for the first run, and the exit status.
- [ ] No statement of the section about the end at the first refresh with no run queued or in progress, or about exit
  status 0 for any watch that ends, stays.
- [ ] Each statement matches the code and the tests of Tasks 1 to 4.

**Affected Files/Modules:**
- `docs/cli.md` — the section "Watch a Commit".
- `docs/design.md` — the `--watch` bullets of "The CLI".

**Patterns to Follow:**
- `docs/cli.md:16-72`
- `docs/design.md:173-191`
- `docs/server.md:997-1006`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:997-1006` gives the rule of the state of a pipeline as a table, and
`docs/design.md:173-191` the bullets of the CLI.

**Blast radius:** low — documentation.

**Verification:** Read both sections against the tests of Tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks. Task 1 puts the rules of the result and the end in `internal/pipeline`, where the state and the time of a
  pipeline already live. Task 2 writes the result line from them. Task 3 changes when the watch ends and writes the
  line at the end, with tests on the fake clock of `testing/synctest`. Task 4 gives the exit status, the one part that
  scripts read, last and on its own. Task 5 documents what Tasks 1 to 4 built.
- Story criteria covered: the wait of up to 5 minutes for the first run (Task 3); the end after three refreshes in a row
  or at once after one minute, then the result and the time from the first queued run to the end of the last job
  (Tasks 1, 2, 3); the exit status, with the runs that the commit did not start left out (Tasks 1, 4).
- Deferred: none.
