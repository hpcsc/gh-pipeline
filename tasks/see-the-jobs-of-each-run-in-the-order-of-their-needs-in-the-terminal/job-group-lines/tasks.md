## Contents
1. Task 1: Give a job group its state, its run time, its longest wait and the names of its environments
2. Task 2: Write the jobs of one job group as one group line
3. Task 3: Write each failed job of a group line on its own line under it
4. Task 4: Document the group line in the terminal

## Story Reference

From US-020, "See the jobs of each run in the order of their needs in the terminal", in `user-stories/gh-pipeline.md`
(key `gh-pipeline/US-020`). Goal G1: one command, or one page, shows the full pipeline of a commit.

As a developer, I want the CLI to show the jobs of each run in the order of their `needs`, with each matrix on one
line, so that I see in the terminal which job waits for which, as on the board.

Story acceptance criteria that this change covers:
- The jobs of a matrix show as one line: the name of the job in the workflow file, one status icon for each job of
  the matrix, the number of jobs, and the time from the start of the first job to the end of the last job, for
  example `2 ✓ test  ✓ ✓ ✓ ✓  4 jobs  1m 43s  after build`.
- Each job of a matrix that failed also shows on its own line under the matrix line, with its full name and its run
  time, for example `✗ test (1.27, macos)  1m 21s`.

Story acceptance criterion that this change keeps true:
- The run lines, their marks, the tree of runs and the URLs stay as they are.

`gh pipeline` writes the jobs of each run in the order of the stages of their job groups, with the stage number at
the first job of each stage and `after` with the needs of each job. A job group is the jobs of one run that share one
YAML key, as the jobs of one matrix do, and each of its jobs has a line of its own. On the graph of the board, the jobs
of one YAML key share one box with an icon for each job. This change writes each job group of more than one job as one
line, as the board draws one box, and puts each failed job of it on a line of its own under it.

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
- The order of the jobs, the stages, the stage numbers and `after` do not change; a group line takes the stage number
  and the `after` of its job group.
- A job group of one job keeps its job line with the name that GitHub gives the job, also the one job of a matrix of
  one value.
- The board does not change: its boxes show no state of a box and no time across the jobs of a box.
- The JSON document does not change.
- The command makes no new call to GitHub and reads no new file.
- A job of a group line that was cancelled, skipped, or that is queued or in progress, gets no line of its own; only
  a job whose icon is `✗` does.
- A group line names no matrix values: the environments of its deploy jobs show by name only, and the matrix values
  of each deploy job that passed stay in the line `Live after`.
- The icons of a group line have no bound on their number: a matrix of many jobs makes its line, and the name column
  of its run, wide. The command does not cut or wrap them.
- `internal/cli/watch` does not change.
- `docs/proposal.md` stays as it is.

**Deferred:** None. This change ends where the story ends.

## Codebase Context

- `internal/pipeline/job_group.go` — `JobGroup` holds the `YAMLJob`, the `Jobs` and the `Stage` of the jobs of one run
  that share one YAML key, or of one job with no YAML key, with `Needs`; `Run.JobGroups` (`internal/pipeline/run.go`)
  gives the groups of a run. `layout.JobBox` embeds the group that it places.
- `internal/pipeline/pipeline.go` — `Pipeline.State` (`:86-114`) and `Pipeline.Result` (`:116-140`) give one state for
  the states of many runs; `Pipeline.EndedAt` (`:154-172`) and `Pipeline.Duration` (`:174-185`) give a time across
  many runs and jobs. `internal/pipeline/state.go` holds `State`, `newState` and `Completed`.
- `internal/pipeline/job.go` — `Job.RunTime` (`:18-27`), `Job.WaitTime` (`:29-41`), `Job.Skipped` (`:51-53`) and
  `Job.EnvironmentWithMatrixValues` (`:55-60`) take the time of the read from their caller.
  `internal/pipeline/environment.go:40-43` — GitHub matches the names of environments with no regard to case.
- `internal/cli/text/text.go` — the job lines of a run, in the order of the stages of their job groups, with the
  column of stage numbers, the name padded by display width, the run time right-aligned, the wait, the environment and
  `after`, each in one column for the run. `runTimeOrStatus` (`:171-180`) gives `skipped`, a status or a duration;
  `Icon` (`:144-159`) the icon of a state; `withoutControlCharacters` (`:194-201`).
- `internal/cli/text/text_test.go` — the group `jobs` of `TestWrite`; `linesOfRuns` stops at the first blank line after
  the runs, so a job-line test compares it.
- `internal/cli/root_test.go` — the test of the deploy jobs of a push run (`:253-310`) serves a matrix
  (`Deploy ${{ matrix.service }}`, environment `workers`, jobs `Deploy api` and `Deploy invoices`) and compares the
  whole output with the line `Live after`. The other tests of `TestRun` serve no job group of more than one job.
- `docs/cli.md` — "The Pipeline of a Commit" (`:16-112`): its example has the jobs `Deploy api` and `Deploy invoices`
  of one matrix; the bullet of deploy jobs names the matrix values after ` · `. `docs/design.md:99-104` — the jobs of
  one YAML key share one box on the graph, and the name that a box of more than one job shows.
- `docs/server.md:1230-1233` — a box of more than one job on the board shows the name of its YAML job, the number of
  its jobs and the icon of each job.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: a group line is the line of the text output for a job group of more than one job; a failed job line is the
  line of a failed job of a group line, under it. `row` is the word of the board, and `matrix` stays the word of the
  strategy of a YAML job.

## Tasks

### Task 1: Give a job group its state, its run time, its longest wait and the names of its environments

**Behavior:** A job group gives one state for its jobs, whether every job of it was skipped, the time from the first
start to the last end of its jobs, the longest wait of its jobs, and the names of the environments of its deploy jobs.

**Acceptance Criteria:**
- [ ] A group whose jobs are all queued is queued. A group with a job that has not completed and a job that started
  or completed is in progress.
- [ ] A group whose jobs all completed is failure when a job failed, else cancelled when a job was cancelled, else
  skipped when every job was skipped or neutral, else success. `Pipeline.Result` gives the same result for the same
  states, from one rule of `internal/pipeline`, and its tests pass with no change.
- [ ] A group is skipped when every job of it was skipped; a neutral job is not skipped.
- [ ] The run time of a group is from the earliest start to the latest end of its jobs that started and were not
  skipped: jobs from 09:14:20 to 09:15:30 and from 09:14:25 to 09:16:03 give 1m 43s. While a job of the group has not
  completed, the run time goes to the time that the caller gives. A group with no such started job has no run time.
- [ ] The wait time of a group is the longest wait time of its jobs; a group with no job that has a wait time has
  none.
- [ ] The environment names of a group are the environments of its deploy jobs, each once with no regard to case in
  the spelling of its first job, in the order of the run; a group with no deploy job has none.

**Affected Files/Modules:**
- `internal/pipeline/job_group.go` — the state, the skipped check, the run time, the wait time and the environment
  names of a job group.
- `internal/pipeline/job_group_test.go` — new: `TestJobGroup`, grouped by operation.
- `internal/pipeline/state.go` — the rule of one result for a set of completed states.
- `internal/pipeline/pipeline.go` — `Pipeline.Result` takes that rule.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:86-140`
- `internal/pipeline/pipeline.go:154-185`
- `internal/pipeline/job.go:18-60`
- `internal/pipeline/environment.go:40-43`
- `internal/pipeline/job_test.go:16-112`
- `internal/pipeline/pipeline_test.go:616-675`

**Testable:** Yes — the tests are written in this task, through the methods of `JobGroup`.

**Certainty:** medium — `Pipeline.State` and `Pipeline.Result` (`pipeline.go:86-140`) give one state for many states,
and `Pipeline.EndedAt` (`:154-172`) a time across many jobs; the variation is a span over the jobs of one group that
leaves out its skipped jobs, and a state of a group that one queued job keeps in progress after another job ended.

**Blast radius:** low — rules over the data of one run; `Pipeline.Result` keeps its results, which its tests hold.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Write the jobs of one job group as one group line

**Behavior:** A job group of more than one job writes one group line in the place of the lines of its jobs: the stage
number when the group is the first of its stage, the icon of the state of the group, the name of its YAML job, the icon
of each of its jobs, the number of its jobs, its run time, its wait, its environments and its `after`.

**Acceptance Criteria:**
- [ ] A group of four jobs of stage 2 that need build, which all passed, writes
  `    2 ✓ test  ✓ ✓ ✓ ✓  4 jobs  1m 43s  after build` when no other line of its run is wider.
- [ ] The name is the name of the YAML job, with each `${{ … }}` taken out, or its key when that leaves no name, as
  the box of the board shows it. The icons of the jobs follow the order of the run, with one space between them. The
  count is the number of jobs and the word `jobs`.
- [ ] The run time of a group line is the run time of the group, `skipped` when every job of it was skipped, and the
  status of its first job when no job of it started.
- [ ] A group line shows `wait` and the wait time of the group when it is 2 seconds or more.
- [ ] A group line of deploy jobs shows `→` and the environment names of the group, with a comma and a space between
  them and no matrix values, for example `→ workers`.
- [ ] The run time, the wait, the environments and the `after` of a group line stand in the columns of its run; its
  name, its icons and its count together count for the width of the name column of the run, by display width.
- [ ] A job group of one job keeps its job line, with the name that GitHub gives the job.
- [ ] A group line leaves out the control characters of the name of its YAML job.
- [ ] The test of `TestRun` that serves the matrix `Deploy ${{ matrix.service }}` expects one group line for
  `Deploy api` and `Deploy invoices`, with `→ workers`, and the line `Live after` as before. The job lines of runs with
  no job group of more than one job do not change.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the group line in the job lines of a run.
- `internal/cli/text/text_test.go` — tests of the group line in the group `jobs` of `TestWrite`.
- `internal/cli/root_test.go` — the expected output of the test of the deploy jobs of a push run.

**Patterns to Follow:**
- `internal/cli/text/text.go:95-128`
- `internal/cli/text/text.go:144-180`
- `internal/cli/text/text_test.go:541-588`
- `internal/cli/root_test.go:253-310`
- `task:1`

**Testable:** Yes — the tests are written in this task, through `text.Write` and `cli.Run`.

**Certainty:** medium — the job lines of `text.go:95-128` line up the parts of the lines of one run; the variation is
a name part that holds an icon for each job and a count, and an environment part with more than one name.

**Blast radius:** low — text for a person; `docs/cli.md` sends a script to `--json`, which does not change.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Write each failed job of a group line on its own line under it

**Behavior:** Under a group line, each job of the group that failed has a failed job line: its icon two columns right
of the icon of the group line, the name that GitHub gives the job, its run time, its wait and its environment, in the
columns of the run.

**Acceptance Criteria:**
- [ ] A group of four jobs with one failed job writes `    2 ✗ test  ✓ ✓ ✗ ✓  4 jobs  1m 43s  after build` and under
  it `        ✗ test (1.27, macos)   1m 21s`, whose run time stands in the column of the run time of the group line,
  when no other line of its run is wider.
- [ ] Each job of the group whose icon is `✗` gets a failed job line, also a job that timed out, in the order of the
  run. A job that was cancelled or skipped, or that is queued or in progress, gets none.
- [ ] A failed job line shows the wait of its job when it is 2 seconds or more, and its environment with its matrix
  values after ` · `, as a job line does; it shows no stage number and no `after`.
- [ ] The run time, the wait and the environment of a failed job line stand in the columns of its run; its name with
  its indent counts for the width of the name column of the run.
- [ ] The job line of a job group of one job that failed gets no second line.
- [ ] A failed job line leaves out the control characters of the job name.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the failed job lines under a group line.
- `internal/cli/text/text_test.go` — tests of the failed job lines in the group `jobs` of `TestWrite`.

**Patterns to Follow:**
- `internal/cli/text/text.go:95-128`
- `internal/cli/text/text_test.go:507-523`
- `internal/cli/text/text_test.go:620-638`
- `task:2`

**Testable:** Yes — the tests are written in this task, through `text.Write`.

**Certainty:** high — a failed job line is a job line of `text.go:95-128` with a deeper indent, under the group line of
Task 2.

**Blast radius:** low — text for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Document the group line in the terminal

**Behavior:** `docs/cli.md` says what a group line shows and when a failed job of it has a line of its own, and its
examples show the jobs of a matrix on one line. `docs/design.md` says that the jobs of one YAML key share one line in
the CLI, as they share one box on the graph.

**Acceptance Criteria:**
- [ ] "The Pipeline of a Commit" in `docs/cli.md` says that the jobs of one YAML key, for example the jobs of a matrix
  or the jobs of a reusable workflow that one caller job calls, show as one line, and what that line holds: the stage
  number, the icon of its state, the name of the YAML job, the icon of each job in the order of the run, the number of
  jobs, the time from the start of the first job to the end of the last one, the longest wait, the environment names
  with no matrix values, and `after`.
- [ ] It says how the state of the line follows from the states of its jobs, and that a line whose jobs were all
  skipped shows `skipped`, and one whose jobs have not started shows the status of its first job.
- [ ] It says that each job of the line whose icon is `✗` shows on its own line under it, with its full name, its run
  time, its wait and its environment with its matrix values.
- [ ] The bullet of deploy jobs says that a job line of a job of a matrix shows its matrix values after ` · `, and
  that a line of the jobs of one YAML key shows only the names of the environments; the matrix values of the deploy
  jobs that passed stay in the line `Live after`.
- [ ] The example of "The Pipeline of a Commit" shows `Deploy api` and `Deploy invoices` as one line of the matrix
  `Deploy`, and an example shows a failed job of a matrix under its line. When `README.md` holds an example of the text
  output, it shows the jobs of a matrix as that example does.
- [ ] `docs/design.md:102-104` says that the jobs of one YAML key share one box on the graph and one line in the CLI,
  and that the name rule of a box of more than one job applies to that line.

**Affected Files/Modules:**
- `docs/cli.md` — "The Pipeline of a Commit" and its example.
- `docs/design.md` — "The YAML Key of a Job".
- `README.md` — its example of the text output, when it has one.

**Patterns to Follow:**
- `docs/cli.md:24-112`
- `docs/design.md:99-104`
- `docs/server.md:1230-1233`

**Testable:** No — documentation.

**Certainty:** high — "The Pipeline of a Commit" (`docs/cli.md:47-112`) gives one bullet for each part of a job line,
and `docs/server.md:1230-1233` describes the box of more than one job.

**Blast radius:** low — documentation of text for a person.

**Verification:** Read each example against the tests of Tasks 2 and 3; `mise exec -- task test:unit` passes.

**Depends on:** Task 3

## Summary

- 4 tasks: the facts of a job group in `internal/pipeline`, then the group line, then the failed job lines under it,
  then the documentation. Each task stays green: Task 1 adds rules that nothing calls yet and keeps the results of
  `Pipeline.Result`, and Task 2 changes the expected output of the one test of `TestRun` that serves a matrix in the
  same commit as the text.
- Covered: the jobs of a matrix as one line with its name, an icon for each job, the number of jobs and the time from
  the first start to the last end (Tasks 1, 2), and each failed job of a matrix on its own line under it (Task 3), with
  their documentation (Task 4). Kept: the run lines, their marks, the tree and the URLs.
- No task is low certainty: the state and the time of a group follow the rules of a pipeline over its runs, and the
  lines add parts to the columns that the job lines already line up.
