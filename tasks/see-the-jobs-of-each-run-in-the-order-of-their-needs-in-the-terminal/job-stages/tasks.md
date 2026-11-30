## Contents
1. Task 1: Give each run its job groups and the stage of each group
2. Task 2: Place the job boxes of the graph by the stages of their job groups
3. Task 3: Write the job lines of a run in the order of their stages, with the stage number at the first job of each stage
4. Task 4: Show after and the needs on the line of each job that needs other jobs
5. Task 5: Document the order of needs in the terminal

## Story Reference

From US-020, "See the jobs of each run in the order of their needs in the terminal", in `user-stories/gh-pipeline.md`
(key `gh-pipeline/US-020`). Goal G1: one command, or one page, shows the full pipeline of a commit.

As a developer, I want the CLI to show the jobs of each run in the order of their `needs`, so that I see in the
terminal which job waits for which, as on the board.

Story acceptance criteria that this change covers:
- The jobs of a run show in the order of their stages. The stage of a job is its `needs` depth in the workflow file:
  a job with no `needs` is stage 1, and a job that needs a stage 1 job is stage 2. The number of the stage shows at
  the left of the first job of each stage, for example `1 ✓ build` and then `2 ✓ test`.
- A job with `needs` shows `after` and the names of the jobs that it needs, for example `after build`.
- When the command cannot read the workflow file of a run, the jobs of that run show in the order that GitHub gives,
  with no stage numbers.

Story acceptance criteria that this change keeps true:
- The run lines, their marks, the tree of runs and the URLs stay as they are.
- The command reads each workflow file of the commit at most once, also when more than one run uses it.
  `Client.WorkflowFiles` already reads each path once for all the runs of one read, and a test of `TestRun` proves it;
  this change reads no new file.

`gh pipeline` writes the jobs of each run one line each, in the order that GitHub gives. The graph of the board puts
the jobs of a run in columns by their `needs`, with the jobs of one YAML key in one box. This change moves that rule
from `internal/layout` to `internal/pipeline`, where the graph and the text output both call it, and the text output
writes the jobs of each run in the order of their stages, with stage numbers and the needs of each job.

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
- The graph of the board does not change: each box of jobs stands in the column and at the place where it stands now,
  the boxes of a run keep their order, and the lines between them are the same. Only the place of the rule changes.
- The JSON document does not change: its jobs keep the order that GitHub gives, and it has no stage.
- The command makes no new call to GitHub and reads no new file.
- The run lines, their marks, the tree of runs and the URLs do not change.
- The job lines of a run whose jobs have no YAML key do not change: no workflow file at the commit, a file that is not
  YAML, or a file in which no job name matches.
- `after` lists every need of the YAML job, with no bound on their number, and names each need by its YAML key.
- `internal/cli/watch` does not change: each refresh of `--watch` writes the job lines through `text.Write`.
- `docs/proposal.md` stays as it is.

**Deferred:**
- One line for all the jobs of one YAML key, such as the jobs of a matrix, with an icon for each job, the number of
  jobs and one time across them, and a line of its own for each of those jobs that failed. Here each job of a matrix
  keeps a line of its own, in the stage of its YAML job, with the same `after` as the other jobs of that YAML job.

## Codebase Context

- `internal/layout/graph.go` — `newRunBox` (`:116-158`) groups the jobs of a run by `YAMLJob.Key` into job boxes, in
  the order of their first jobs in the run, with a box of its own for each job with no YAML job; `RunBox.columnOf`
  (`:160-173`) gives each box the column of its `needs` depth, guards a loop of needs, and counts a need of a key with
  no job in the run for nothing; `JobBox.needs` (`:74-79`) gives the needs of a box. `JobBox` (`:47-55`) holds `Jobs`,
  `YAMLJob`, the place and the icons. `internal/view` reads `JobBox.Jobs`, `JobBox.YAMLJob` and `JobBox.Icons`
  (`commits_view.go:703-760`, `job_details.go:22-38`).
- `internal/pipeline/run.go` — `Run` (`:21-39`) holds `Jobs`; its methods over jobs (`:56-66`). `TestRun` in
  `run_test.go` groups its scenarios by operation (`run time` at `:16-65`, `state` at `:229-273`).
- `internal/pipeline/yaml_job.go` — `YAMLJob` holds `Key`, `Name` (the name in the file with each `${{ … }}` taken
  out, or the key) and `Needs` (the keys in the spelling of the file's job, each once, in the order of the file:
  `internal/workflow/workflow.go:99-118`).
- `internal/cli/text/text.go` — `Write` (`:17-42`) writes the commit line, the runs, the line `Live after` and the
  other runs; `runLines` (`:48-56`) writes a run line, its job lines and its downstream runs at a depth; `jobLines`
  (`:95-128`) writes one line for each job: indent, icon, name padded to the widest name by display width, the run time
  right-aligned in a column, the wait column (padded only when an environment follows) and the environment.
  `withoutControlCharacters` (`:194-201`) drops each control character.
- `internal/cli/text/text_test.go` — the group `jobs` of `TestWrite` (`:432-658`); `linesOfRuns` (`:774-777`) stops at
  the first blank line after the runs, so a job-line test compares it.
- `internal/cli/root_test.go` — `TestRun` compares the whole output in the groups `runs` (`:101-226`), the deploy job
  tests (`:253-480`), `live after` (`:540-597`) and `watch` (`chainOutput`, `:1037-1048`). The fake GitHub serves
  `internal/cli/testdata/workflows/deploy.yml` (gate; staging needs gate; production needs staging) and `notify.yml`
  (notify) for the paths of `runs.json`; CI, CodeQL and Release have no file there. Several tests serve their own
  workflow files with `needs`. The test at `:200-226` proves that a path of more than one run is read once.
- `internal/github/client.go:371-384` — `Client.WorkflowFiles` reads each distinct path once, and
  `internal/cli/workflow_files.go:10-24` gives the jobs of every run of the read their YAML jobs.
- `docs/cli.md` — "The Pipeline of a Commit" (`:16-112`, with the example at `:24-46` and the bullets on job lines
  at `:47-112`); the examples of job lines at `:140-155`, `:200-212`, `:225-240`, `:250-258`, `:340-356` and
  `:378-390`. `docs/design.md` — the bullet of `layout` on the boxes of jobs (`:479-480`).
- `README.md` can hold an example of the text output, copied from the example of "The Pipeline of a Commit".
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`. gopls needs
  `GOFLAGS=-tags=unit` to see the tests.
- Words: a job group is the jobs of one run that share one YAML key, or one job with no YAML key; its stage is its
  `needs` depth in the run, from 1; the stage number is that number at the left of the first job line of a stage;
  the needs are the YAML keys that its YAML job needs. `depth` stays the word of the tree of runs in `runLines`, and
  `column` the word of the graph.

## Tasks

### Task 1: Give each run its job groups and the stage of each group

**Behavior:** A run gives its job groups: the jobs that share one YAML key are one group, and each job with no YAML
key is a group of its own. Each group has the stage of its `needs` in the run, and its needs. This is the rule that the
graph of the board places its boxes by, now in `internal/pipeline`.

**Acceptance Criteria:**
- [x] The jobs of a run with one YAML key are one job group, in the order of the run; each job with no YAML key is a
  job group of its own, also two jobs with the same name and no YAML key.
- [x] The job groups come in the order of their first jobs in the run, also when that order is not the order of their
  keys, for example the keys lint, build, test.
- [x] A group that needs no group of the run has stage 1; any other group has a stage one above the highest stage of
  the groups that it needs: build 1, test (needs build) 2, package (needs lint and test) 3.
- [x] A need of a key with no job in the run counts for nothing, so a group whose only need has no job in the run has
  stage 1.
- [x] Needs that name each other in a loop give each group of the loop a stage, and the rule ends.
- [x] The needs of a group are the needs of its YAML job, in the order of the file; a group with no YAML job has none.
- [x] A run with no jobs has no job groups.

**Affected Files/Modules:**
- `internal/pipeline/job_group.go` — new: the type of a job group, with its needs.
- `internal/pipeline/run.go` — the job groups of a run, with the stage of each.
- `internal/pipeline/run_test.go` — a group `job groups` of `TestRun`.

**Patterns to Follow:**
- `internal/layout/graph.go:116-173`
- `internal/layout/graph.go:74-79`
- `internal/layout/graph_test.go:245-292`
- `internal/layout/graph_test.go:411-432`
- `internal/pipeline/run.go:56-66`
- `internal/pipeline/run_test.go:16-65`

**Testable:** Yes — the tests are written in this task, through `Run.JobGroups`.

**Certainty:** high — the grouping and the stage rule are in `internal/layout/graph.go:116-173`, and move as they are.

**Blast radius:** low — a rule over the data of one run; nothing calls it yet.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Place the job boxes of the graph by the stages of their job groups

**Behavior:** The graph of the board takes the job groups of each run from `Run.JobGroups`, and puts each box in the
column of the stage of its group. `internal/layout` keeps no rule of its own for which jobs share a box or which column
a box takes. The graph is the same as before.

**Acceptance Criteria:**
- [x] Each job box is the job group of a run, placed: a box of stage 1 stands in the first column, and a box of stage
  N in column N.
- [x] The boxes of a run keep the order of their first jobs in the run, and the lines of needs go between the same
  boxes as before.
- [x] `internal/layout` holds no grouping of jobs by YAML key and no rule of the column of a box.
- [x] Every test of `internal/layout` and of `internal/view` passes with no change: the job boxes, their columns,
  their places, their icons, their lines and the order of the boxes on the page are the same.
- [x] `internal/view` reads the jobs and the YAML job of a box as before, with no change to its code.

**Affected Files/Modules:**
- `internal/layout/graph.go` — `JobBox` holds the job group that it places; `newRunBox` places the job groups of the
  run by their stages; the grouping, `columnOf` and `JobBox.needs` go.

**Patterns to Follow:**
- `internal/layout/graph.go:47-79`
- `internal/layout/graph.go:116-158`
- `internal/view/commits_view.go:703-760`
- `task:1`

**Testable:** Yes — `graph_test.go` (`:223-332`, `:411-451`) and `commits_view_test.go` (`:2232-2348`) check the
boxes, their columns and their lines through `layout.Place` and the page, and pass with no change.

**Certainty:** high — the same rule, from `internal/layout/graph.go:116-173`, now called from `internal/pipeline`.

**Blast radius:** low — the drawing of the graph of the board, which its tests hold as it is.

**Verification:** `mise exec -- task test:unit` passes, with no change to a test of `internal/layout` or
`internal/view`.

**Depends on:** Task 1

### Task 3: Write the job lines of a run in the order of their stages, with the stage number at the first job of each stage

**Behavior:** The text output writes the jobs of a run in the order of the stages of their job groups. In one stage,
the groups follow the order of their first jobs in the run, and the jobs of one group follow each other in the order
of the run. The number of the stage stands at the left of the first job line of each stage. A run whose jobs have no
YAML key writes its job lines as before.

**Acceptance Criteria:**
- [ ] A run whose jobs have YAML keys writes its job lines in the order of the stages: GitHub gives test (needs
  build), build, lint, and the lines are build, lint, then test.
- [ ] The stage number stands at the left of the first job line of each stage, then one space and the status icon:
  `    1 ✓ build` and then `    2 ✓ test`. The other lines of the stage have spaces in its place.
- [ ] The stage numbers of a run are right-aligned in a column as wide as its largest stage number, so a run of ten
  stages writes ` 9` and `10` in one column.
- [ ] A job with no YAML key in a run whose other jobs have one stands in stage 1, as its box stands in the first
  column of the graph.
- [ ] A run in which no job has a YAML key writes its jobs in the order that GitHub gives, with no column of stage
  numbers: the job tests of `text_test.go` that exist pass with no change.
- [ ] The run times, the waits and the environments of the lines of one run stay in one column each, and the columns
  of one run do not move the columns of another run.
- [ ] The run lines, their marks, the tree of runs and the URLs do not change, and the job lines of a downstream run
  keep the indent of its depth.
- [ ] The tests of `TestRun` whose runs have a workflow file expect the stage numbers, for example the Deploy of
  `runs.json`: `        1 ✓ gate            5s`, `        2 ✓ staging     5m 22s`, `        3 ✗ production  1h 01m`,
  and Notify: `            1 – notify  skipped`. The job lines of CI, CodeQL and Release, which have no workflow file
  in the fake, do not change. The `--watch` tests of `TestRun` expect the same lines.
- [ ] The test of `TestRun` that reads a path of more than one run once (`root_test.go:200-226`) passes with no
  change.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the job lines of a run in the order of the stages, with the column of stage numbers.
- `internal/cli/text/text_test.go` — tests of the order and the stage numbers in the group `jobs` of `TestWrite`.
- `internal/cli/root_test.go` — the expected output of each test whose runs have a workflow file with jobs that
  match, `chainOutput` of the group `watch` included.

**Patterns to Follow:**
- `internal/cli/text/text.go:48-56`
- `internal/cli/text/text.go:95-128`
- `internal/cli/text/text_test.go:432-458`
- `internal/cli/text/text_test.go:639-658`
- `internal/cli/text/text_test.go:774-777`
- `internal/cli/root_test.go:101-126`
- `task:1`

**Testable:** Yes — the tests are written in this task, through `text.Write` and `cli.Run`.

**Certainty:** medium — `jobLines` (`text.go:95-128`) lines up the columns of the jobs of one run; the variation is a
column that only the first line of each stage fills, which a run with no YAML key leaves out, and an order of lines
that is not the order of the run.

**Blast radius:** low — text for a person; `docs/cli.md` sends a script to `--json`, which does not change.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 4: Show after and the needs on the line of each job that needs other jobs

**Behavior:** The line of a job whose YAML job has `needs` ends with `after` and the YAML keys that it needs, in the
order of the workflow file. The `after` parts of the lines of one run stand in one column.

**Acceptance Criteria:**
- [ ] A job that needs build shows `after build` after its run time, its wait and its environment:
  `    2 ✓ test   1m 43s  after build`.
- [ ] A job with more than one need shows them in the order of the file, with a comma and a space between them:
  `after test, lint`.
- [ ] The `after` parts of the lines of one run are in one column: a line with no wait or no environment fills those
  columns with spaces when an `after` follows, and environments with characters two columns wide line up.
- [ ] A line with no needs, and every line of a run with no YAML key, ends at its last part, with no space after it.
- [ ] Every job of one job group shows the same `after`.
- [ ] A need of a key with no job in the run shows too, as the file names it.
- [ ] The `after` part leaves out the control characters of a need, because the content of a workflow file reaches
  the CLI with no sanitizing.
- [ ] The tests of `TestRun` expect the needs, for example `        2 ✓ staging     5m 22s  after gate` and
  `        3 ✗ production  1h 01m  after staging` in the Deploy of `runs.json`.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the `after` column of the job lines.
- `internal/cli/text/text_test.go` — tests of `after` in the group `jobs` of `TestWrite`.
- `internal/cli/root_test.go` — the expected output of each test whose runs have jobs with needs.

**Patterns to Follow:**
- `internal/cli/text/text.go:95-128`
- `internal/cli/text/text.go:194-201`
- `internal/cli/text/text_test.go:572-588`
- `internal/cli/text/text_test.go:620-638`
- `task:3`

**Testable:** Yes — the tests are written in this task, through `text.Write` and `cli.Run`.

**Certainty:** high — the wait and environment columns of `jobLines` (`text.go:95-128`) already pad a column only when
a later part follows, and line up by display width.

**Blast radius:** low — text for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document the order of needs in the terminal

**Behavior:** `docs/cli.md` says how the command orders the jobs of a run, where the stage number shows, what `after`
lists, and what a run shows when the command cannot read its workflow file; each example of the text output shows the
job lines in that form. `docs/design.md` says that the graph and the CLI share the rule of the stages.

**Acceptance Criteria:**
- [ ] "The Pipeline of a Commit" in `docs/cli.md` says: the stage of a job is its `needs` depth in the workflow file,
  from 1; the jobs of a run show in the order of their stages, and in one stage in the order of the first job of each
  YAML key in the run, with the jobs of one YAML key one after another; the stage number stands at the left of the
  first job of each stage; a job with no YAML key in a run whose file the command read is stage 1; the graph of the
  board puts the boxes of jobs in columns by the same rule.
- [ ] It says that a job with `needs` shows `after` and the YAML keys that it needs, in the order of the file, after
  its run time, its wait and its environment, in one column for the jobs of a run.
- [ ] It says that a run whose workflow file the command cannot read (no file at the commit, a file that is not
  YAML), or whose jobs match no job of the file, shows its jobs in the order that GitHub gives, with no stage numbers
  and no `after`.
- [ ] Each example of the text output in `docs/cli.md` shows its job lines as the command writes them for workflow
  files whose `needs` follow the example (test after build, staging after gate, production after staging), with the
  stage numbers and `after`. The sentence that the command reads a path once when more than one run has it stays.
- [ ] When `README.md` holds an example of the text output, it shows the job lines as the example of "The Pipeline of
  a Commit" does.
- [ ] The bullet of `layout` in `docs/design.md` (`:479-480`) says that `pipeline` gives the job groups of a run and
  the stage of each, and that the CLI writes the jobs of a run in the order of the same stages.

**Affected Files/Modules:**
- `docs/cli.md` — "The Pipeline of a Commit" and each example of the text output.
- `docs/design.md` — the bullet of `layout` on the boxes of jobs.
- `README.md` — its example of the text output, when it has one.

**Patterns to Follow:**
- `docs/cli.md:24-112`
- `docs/design.md:477-480`
- `docs/server.md:1220-1229`

**Testable:** No — documentation.

**Certainty:** high — "The Pipeline of a Commit" (`docs/cli.md:47-112`) already gives one bullet for each part of a
job line, and `docs/server.md:1220-1229` states the rule of the columns of the graph.

**Blast radius:** low — documentation of text for a person.

**Verification:** Read each example against the tests of Tasks 3 and 4; `mise exec -- task test:unit` passes.

**Depends on:** Task 2, Task 4

## Summary

- 5 tasks: the rule in `internal/pipeline`, then the graph on that rule, then the order and the stage numbers of the
  text output, then `after`, then the documentation. Each task stays green: Task 1 adds a rule that nothing calls yet,
  Task 2 keeps every test of the graph as it is, and Tasks 3 and 4 change the expected text in the same commit as the
  text.
- Covered: the order of the stages and the stage numbers (Tasks 1, 3), `after` and the needs (Task 4), the order of
  GitHub with no stage numbers for a run whose workflow file the command cannot read (Task 3), and the documentation
  of all three (Task 5). Kept: the run lines, their marks, the tree and the URLs (Task 3), and one read of each
  workflow file (Task 3, through the test that exists).
- No task is low certainty: the rule exists in the graph, and the text output adds columns as it does for the wait
  and the environment.
