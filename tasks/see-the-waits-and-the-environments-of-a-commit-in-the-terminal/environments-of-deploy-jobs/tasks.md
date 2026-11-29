## Contents
1. Task 1: Read from the workflow file the environment that each job names
2. Task 2: Give each job of a run the environment of its YAML job
3. Task 3: Read the workflow file of every run of the commit
4. Task 4: Show the environment of each deploy job on its job line
5. Task 5: Tell in docs/cli.md which job is a deploy job and how its line shows the environment

## Story Reference

From US-005, "See the waits and the environments of a commit in the terminal", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-005`).

`gh pipeline <ref>` shows the environment of each deploy job. A deploy job is a job whose workflow file names an
environment. Its job line shows the environment after the run time, and a job of a matrix shows its matrix values next
to the environment, for example `→ workers · invoices`. The command reads the workflow file of every run of the commit
for this, and gives each job its YAML job and its matrix values with the rule that the board already uses.

Story acceptance criteria that this change covers:
- A job that names an environment is a deploy job, and shows the name of the environment. (The first sentence of the
  criterion.)
- A matrix job shows its matrix value next to the environment, for example `workers · invoices`.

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
- A job whose environment name holds an expression, for example `${{ matrix.env }}`, shows no environment, and is not a
  deploy job for the command. GitHub resolves such a name only when the job runs.
- A job that calls a reusable workflow, and each job of that reusable workflow, shows no environment: a caller job
  names no environment of its own.
- The command reads no deployment record of GitHub. The environment comes from the workflow file only.
- The board does not change. `GiveYAMLJobs` gives the jobs of the commits view an environment too, and no page shows it.
- The order of the jobs, the run lines, their marks and the tree of runs stay as they are.
- The command keeps no copy of a workflow file between two runs of the command.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:**
- The environment that a caller job sends as an input to its reusable workflow.
- The wait of a job for a runner, and the line "Live after" with the time to each environment, or the line that says
  that the commit reached no environment.

## Codebase Context

- `internal/workflow/workflow.go` parses a workflow file with actionlint v1.7.12. `Parse` sorts the jobs by their
  position in the file; `Workflow.add` keeps the YAML job (key, name, needs) of each job and a pattern of its name
  (`newJobPattern`); `Workflow.YAMLJobOf` gives the YAML job and the matrix values of a job name, from the first job in
  the order of the file whose pattern matches (`docs/design.md:80-109`). No code reads the `environment` of a job yet.
  actionlint gives it as `Job.Environment.Name`, for both forms of the file: a name alone, and a map with a name.
  `actionlint.ContainsExpression` tells whether a value holds an expression.
- `internal/github/workflow_file.go`: `WorkflowFile.GiveYAMLJobs` parses one file and gives each job its YAML job and
  its matrix values; `WorkflowFiles.GiveYAMLJobs` does it for the runs whose file it holds. Its callers are the commits
  view (`internal/server/commits_view.go:237`) and `Store.Deployments` (`internal/store/store.go:1072`), which read only
  the YAML job and the matrix values. `WorkflowFiles.GiveUpstreamWorkflows` gives the `workflow_run` runs their
  upstream workflows.
- `internal/pipeline/job.go`: `pipeline.Job` holds `YAMLJob` and `MatrixValues` from the parser. A rule that a job
  answers from its own fields is a method, for example `Job.Skipped`.
- `internal/pipeline/environment.go:33-38`: `Environment.NameWithMatrixValues` names one environment with one set of
  matrix values, `workers · invoices`, for the rows of the environments page. In `internal/pipeline`, one environment
  with one set of matrix values is an `Environment` (learning "In internal/pipeline, one environment and one set of
  matrix values is an Environment").
- `internal/cli/root.go:149-173`: `printPipeline` reads the runs with their jobs, then the workflow files of the
  `workflow_run` runs only (`:153-163`) with `Client.WorkflowFiles`, which reads each path once and gives no file for a
  404 (`internal/github/client.go:308-341`). It gives no YAML job to any job, so no job of the CLI has matrix values.
- `internal/cli/text/text.go`: `jobLines` (`:85-105`) prints the icon, the name and the run time of each job of a run,
  with the run times in one column, widths from `uniseg`, and `withoutControlCharacters` (`:157-164`) on each name.
- `internal/cli/root_test.go` runs the command through `cli.Run` against a fake GitHub on the socket of the `gh`
  session (learning "Test a command of internal/cli through the gh socket"). A path with no answer gets 404.
  `answerRuns` serves `testdata/runs.json`, `testdata/jobs/*.json` and `testdata/workflows/*.yml`; only `deploy.yml`
  and `notify.yml` exist there, and neither names an environment. A test that needs other runs serves them inline, as
  the test at `:150-171` does.
- Another story changes `internal/cli/root.go`, `root_test.go` and `docs/cli.md` at the same time, and moves every
  read of `printPipeline` into a type `github.PipelineReader` in a new file, `internal/github/pipeline_reader.go`.
  Look at main when the run starts: when that file is there, the read of the workflow files lives in it, so change
  the read there and add no `internal/cli/workflow_files.go`; else move the read of the workflow files from
  `printPipeline` into `internal/cli/workflow_files.go`. Record the home that the run takes with `clerk design note`.
  Change no shared fixture of `internal/cli/testdata`: each new test of this change serves its own runs, jobs and
  workflow files, so the expected output of the tests of the other story stays the same.
- From `tasks/learnings.md`: a test of first-in-file order gives the job that must win a key that sorts last; a test of
  `internal/cli` changes a fixture only through the fake; each test file starts with the `unit` build tag; run the
  suite through `mise exec -- task test:unit`; the `gh` session of this machine cannot read `hpcsc/gh-pipeline`, so a
  manual check uses `-R cli/cli`.
- Words: "deploy job" is a job whose workflow file names an environment. "Environment" is the name of a GitHub
  environment. "Matrix values" are the values that the name rule reads from the name of a job of a matrix.

## Tasks

### Task 1: Read from the workflow file the environment that each job names

**Behavior:** A parsed workflow file gives, for the name of a job, the environment that the YAML job of that name
names in the file. The YAML job of the name is found with the rule of the YAML key, so a job of a matrix and the raw
name of a skipped job of a matrix get the environment of their YAML job.

**Acceptance Criteria:**
- [x] A job whose file names its environment as a name alone gives that name, and a job whose file names it as a map
  with a name gives that name.
- [x] Each job of a matrix gives the environment of its YAML job, and so does the raw name that GitHub keeps for a
  skipped job of a matrix.
- [x] A job whose environment name holds an expression gives no environment, for example `${{ matrix.env }}` and
  `prod-${{ inputs.region }}`.
- [x] A job that names no environment, a job that calls a reusable workflow, and a name that matches no job give no
  environment.
- [x] The environment keeps the spelling of the file.
- [x] When two jobs match one name, the first job in the order of the file gives the environment; the test gives the
  job that must win a key that sorts after the other.

**Affected Files/Modules:**
- `internal/workflow/workflow.go` — the environment of each job, and the environment of a job name.
- `internal/workflow/workflow_test.go` — the cases.

**Patterns to Follow:**
- `internal/workflow/workflow.go:61-81`
- `internal/workflow/workflow.go:52-59`
- `internal/workflow/workflow_test.go:169-189`
- `internal/workflow/workflow_test.go:327-343`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Workflow.add` at `internal/workflow/workflow.go:61-81` reads the needs of each job from
actionlint, and `YAMLJobOf` at `:52-59` gives the values of the job that a name matches.

**Blast radius:** low — a rule over parsed text, with no I/O.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Give each job of a run the environment of its YAML job

**Behavior:** When a workflow file gives each job its YAML job and its matrix values, it gives each job the environment
of its YAML job too, from the same parse. A job with an environment is a deploy job. A deploy job gives its environment
with its matrix values as one `pipeline.Environment`, which names itself `workers · invoices`, or `workers` with no
matrix values.

**Acceptance Criteria:**
- [x] Each job of each run gets the environment of its YAML job, with its YAML job and its matrix values, and the file
  is parsed once for all the jobs of a run.
- [x] A job whose name matches no job of the file, and each job of a run whose file the files do not hold or whose
  file is not YAML, gets no environment.
- [x] A job with an environment is a deploy job, and gives its environment with its matrix values; a job with no
  environment is not a deploy job.
- [x] The name of the environment of a deploy job with matrix values is the environment, ` · ` and the matrix values,
  and with no matrix values the environment alone, by the rule that names the rows of the environments page.

**Affected Files/Modules:**
- `internal/github/workflow_file.go` — the environment of each job, from the parse that gives the YAML job.
- `internal/github/workflow_file_test.go` — the cases of the YAML jobs, with the environment.
- `internal/pipeline/job.go` — the environment of a job, and the environment of a deploy job with its matrix values.
- `internal/pipeline/job_test.go` — a deploy job and a job that is not one.

**Patterns to Follow:**
- `internal/github/workflow_file.go:21-34`
- `internal/github/workflow_file_test.go:56-110`
- `internal/pipeline/job.go:35-37`
- `internal/pipeline/environment.go:33-38`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `WorkflowFile.GiveYAMLJobs` at `internal/github/workflow_file.go:21-34` gives each job the
values of its YAML job, and `Environment.NameWithMatrixValues` at `internal/pipeline/environment.go:33-38` names an
environment with its matrix values.

**Blast radius:** low — the commits view and `Store.Deployments` call `GiveYAMLJobs` and read only the YAML job and
the matrix values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Read the workflow file of every run of the commit

**Behavior:** `gh pipeline <ref>` reads the workflow file of each run of the commit at the commit, each path once. It
gives each `workflow_run` run its upstream workflows, as it does now, and each job its YAML job, its matrix values and
its environment. The reads of the workflow files move from `printPipeline` to one function in a new file of
`internal/cli`, and `printPipeline` calls it; when main holds `internal/github/pipeline_reader.go`, the read of the
workflow files changes there in place of a new file.

**Acceptance Criteria:**
- [x] The command reads the workflow file of each run of the commit at the commit, the other runs on the SHA too, and
  reads a path once when more than one run has it.
- [x] The upstream run of each `workflow_run` run, and the marks of the runs, stay as they are.
- [x] A run whose workflow file is not at the commit, names a directory or is not YAML prints its jobs as before, and
  the command exits with 0.
- [x] A rate limit while the command reads the workflow file of a run of another event than `workflow_run` prints when
  the limit resets, nothing to the standard output, and exits with 1.
- [x] `printPipeline` in `internal/cli/root.go` reads the workflow files through one call, and has no other change;
  when main holds `internal/github/pipeline_reader.go`, `printPipeline` does not change.

**Affected Files/Modules:**
- `internal/cli/workflow_files.go` — new: the read of the workflow file of each run, and what the files give the runs
  and their jobs. When main holds `internal/github/pipeline_reader.go`, that file in its place.
- `internal/cli/root.go` — `printPipeline` calls it in place of its read of the files of the `workflow_run` runs.
- `internal/cli/root_test.go` — the test of the reads (`:173-189`) now expects the file of every run, and a test of
  the rate limit on the file of a `push` run.

**Patterns to Follow:**
- `internal/cli/root.go:153-163`
- `internal/cli/root_test.go:173-189`
- `internal/cli/root_test.go:255-268`

**Testable:** Yes — the tests are written in this task, through `cli.Run` and the paths that the fake GitHub receives.

**Certainty:** high — `internal/cli/root.go:153-163` reads the files of the `workflow_run` runs with
`Client.WorkflowFiles`, which reads each path once and gives no file for a 404 (`internal/github/client.go:308-341`).

**Blast radius:** low — one more call for each workflow path of the commit, read-only.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Show the environment of each deploy job on its job line

**Behavior:** The job line of a deploy job shows, after its run time, an arrow and the name of its environment with
its matrix values, for example `→ workers · invoices`. The environments of the jobs of one run are in one column. The
line of a job that is not a deploy job does not change.

**Acceptance Criteria:**
- [x] After the run time of a deploy job come two spaces, `→ `, and the name of its environment; a job of a matrix
  shows its matrix values after ` · `.
- [x] The environments of the jobs of one run are in one column. A job with no environment ends at its run time, with
  no space after it.
- [x] A skipped deploy job shows `skipped` in place of a run time, and its environment.
- [x] The control characters of an environment and of matrix values are left out, and the column lines up with
  characters two columns wide.
- [x] `gh pipeline <ref>` prints the environment of a deploy job of a `push` run from the workflow file of the run, and
  the matrix values of a job of a matrix next to it, for example `→ workers · invoices`. The test serves its own runs,
  jobs and file, and no shared fixture of `internal/cli/testdata` changes.
- [x] A job of a reusable workflow prints no environment.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the environment column of the job lines.
- `internal/cli/text/text_test.go` — the column.
- `internal/cli/root_test.go` — the environment of a deploy job in the output of the command.

**Patterns to Follow:**
- `internal/cli/text/text.go:85-105`
- `internal/cli/text/text_test.go:317-425`
- `internal/cli/root_test.go:150-171`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `jobLines` at `internal/cli/text/text.go:85-105` lines up the run times of the jobs of a run in
one column, with the widths of `uniseg` and the names without their control characters.

**Blast radius:** low — output for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Tell in docs/cli.md which job is a deploy job and how its line shows the environment

**Behavior:** `docs/cli.md` shows deploy jobs with their environments in an example of the output, and tells which job
is a deploy job, where its environment comes from, and which jobs show none.

**Acceptance Criteria:**
- [x] An example of the output shows deploy jobs with `→ <environment>`, and a job of a matrix with its matrix values
  after ` · `.
- [x] The notes say that a job whose workflow file names an environment is a deploy job, and that a job whose
  environment name holds an expression shows no environment.
- [x] The notes say that the command reads the workflow file of each run at the commit, in place of the file of each
  `workflow_run` run only.

**Affected Files/Modules:**
- `docs/cli.md` — the section "The Pipeline of a Commit".

**Patterns to Follow:**
- `docs/cli.md:16-73`

**Testable:** No — documentation only.

**Certainty:** high — the section "The Pipeline of a Commit" of `docs/cli.md` gives the form of an example of the
output and of the notes under it.

**Blast radius:** low — documentation only.

**Verification:** manual check: the example matches the form of the output of
`mise exec -- go run ./cmd/gh-pipeline -R cli/cli trunk`, apart from the SHAs, names and times.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the rule of the workflow file first (task 1), with no I/O; then the jobs of a run get the environment through
  the existing parse (task 2); then the command reads the file of every run (task 3), which changes only the calls;
  then the job line shows the environment (task 4), the first change that a person sees; then the docs (task 5).
- Story acceptance criteria covered: a job that names an environment is a deploy job and shows it (tasks 1 to 4), and
  a matrix job shows its matrix values next to the environment (tasks 2 and 4).
- Assessments: every task is high certainty, each with its precedent named. No task is high blast radius: every task
  only reads, and the output is for a person.
