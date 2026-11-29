## Contents
1. Task 1: Read from a workflow file what each caller job calls and sends, and the environment of each called job
2. Task 2: Read the file of each reusable workflow from the repository and at the ref that its uses value names
3. Task 3: Give each job of a reusable workflow the environment that its caller job sends
4. Task 4: Show the environment of each job of a reusable workflow in the output of gh pipeline
5. Task 5: Tell in docs/cli.md and docs/design.md where the environment of a job of a reusable workflow comes from

## Story Reference

From US-005, "See the waits and the environments of a commit in the terminal", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-005`).

`gh pipeline <ref>` shows the environment of each job of a reusable workflow. A caller job calls a reusable workflow
with `uses`, and GitHub names each job of that workflow `<caller name> / <called name>`. A reusable workflow often names
its environment from an input, for example `environment: ${{ inputs.environment }}`, and the value is then in the
`with` of the caller job. The command reads each reusable workflow, in the repository or in another repository, finds
the called job by its name, and shows the environment that it names, or the value that the caller job sends for its
input.

Story acceptance criterion that this change covers:
- A job that calls a reusable workflow shows the environment that the caller job sends as an input. (The second
  sentence of the criterion "A job that names an environment is a deploy job, and shows the name of the environment.")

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
- A value in the `with` of the caller job that holds an expression, for example `${{ matrix.environment }}`, gives no
  environment (`docs/design.md:146-147`).
- An input that the caller job does not send gives no environment, also when the reusable workflow gives the input a
  default.
- A job of a reusable workflow that itself calls another reusable workflow, which GitHub names with two ` / `, gets no
  environment.
- The command does not read `referenced_workflows` of a run. It reads a reusable workflow of another repository at the
  ref of `uses`, so a tag or a branch that moved after the run gives the file as it is now.
- A job whose reusable workflow GitHub answers with 404, or with a 403 that is not a rate limit, shows no environment
  and no path of the workflow.
- The board does not change: its pages read no reusable workflow.
- The line "Live after", the line that says that the commit reached no environment, and the wait of a job.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:** None. This change ends where the second sentence of the criterion ends.

## Codebase Context

- On main before this change, `printPipeline` (`internal/cli/root.go`) reads the workflow file of each run of the
  commit through one function of `internal/cli/workflow_files.go`. That function gives each `workflow_run` run its
  upstream workflows, and each job its YAML job, its matrix values and the environment that its YAML job names
  (`WorkflowFile.GiveYAMLJobs`, `Workflow.EnvironmentOf`). `pipeline.Job.Environment` holds the environment, and a job
  line shows it after the run time as `→ <environment>`, with the matrix values after ` · `. A caller job names no
  environment, so each job of a reusable workflow shows none. Change that function, not `printPipeline`: another story
  changes `printPipeline` at the same time. That story moves every read of `printPipeline` into a type
  `github.PipelineReader` in `internal/github/pipeline_reader.go`: when main holds that file as the run starts, the
  read of the workflow files lives there, so add the read of the reusable workflows there, and record the home with
  `clerk design note`.
- `internal/workflow/workflow.go`: `newJobPattern` (`:89-115`) gives a caller job (`jobInFile.WorkflowCall` is set) the
  forms of its name with ` / ` and a wildcard named `called` first, then its name alone, because GitHub names a job of
  a reusable workflow `<caller name> / <called name>` and a skipped caller job `<caller name>` alone
  (`docs/design.md:89-91`). `jobPattern.match` (`:117-135`) leaves the `called` group out of the matrix values. The
  called name is the name of the job in the reusable workflow, so the name rule of that file finds the called job.
- actionlint v1.7.12: `Job.WorkflowCall.Uses` is the uses value; `Job.WorkflowCall.Inputs` is the `with` of the caller
  job, by the name of the input in lower case, each with its `Value`; `Job.Environment.Name` is the environment of a
  job in both forms of the file.
- `internal/github/client.go`: `Client.WorkflowFiles` (`:308-321`) reads each path once at a ref; `workflowFile`
  (`:323-341`) gives no file for a 404, and passes every other refusal to `explain` (`:643-669`), which gives a rate
  limit refusal, `ErrTokenRefused` for a 401 and `ErrForbidden` for any other 403. The client reads one repository
  (`owner`, `name`) through `c.rest`, on one host; a read of another repository on the same host goes through the same
  `c.rest`, with the same token.
- Checked live on 2026-11-29 on cli/cli run 46219607881: the caller job `no-response` with the uses value
  `desktop/gh-cli-and-desktop-shared-workflows/.github/workflows/triage-no-response-close.yml@<sha>` gives the job
  `no-response / noResponse`; the skipped caller jobs `stale` and `pitch-surface` keep their keys alone; the `gh` token
  of this machine reads that file of the other repository with the contents endpoint of that repository at that ref.
  The name of a job of a matrix caller job, expected `<caller name> (<values>) / <called name>`, was not checked live.
- `internal/cli/root_test.go`: the fake GitHub matches an answer registered with a query (`?ref=<ref>`) when the
  request has it (`:1834-1849`), and answers 404 for a path with no answer. Each test of this change serves its own
  runs, jobs, workflow files and reusable workflows; no shared fixture of `internal/cli/testdata` changes.
- From `tasks/learnings.md`: a read of `github.Client` and its errors is one task, and each branch of the client needs
  its own test in `internal/github/client_test.go`, because `clerk mutants` judges a mutant only with the tests of its
  package; each message that the CLI prints needs a case in `internal/cli/root_test.go`. Bound the work that a
  workflow file can cause: a writer of the repository controls the uses values, so the reads have a bound and a form.
  A test of first-in-file order gives the job that must win a key that sorts last. Run the suite through
  `mise exec -- task test:unit`; each test file starts with the `unit` build tag.
- Words: "caller job" is a job that calls a reusable workflow with `uses`. "Called job" is a job of the reusable
  workflow, which GitHub names `<caller name> / <called name>`. "Reusable workflow" is the workflow file that a caller
  job calls, in the repository or in another repository. "Uses value" is the value of `uses` of a caller job.

## Tasks

### Task 1: Read from a workflow file what each caller job calls and sends, and the environment of each called job

**Behavior:** A parsed workflow file gives the uses value of each of its caller jobs. For the name of a job of a
reusable workflow, it gives the environment of the called job: the caller job of the name gives the reusable workflow
and the `with`, the reusable workflow gives the called job by its called name, and the called job gives its
environment, or the input whose value names it.

**Acceptance Criteria:**
- [x] A workflow file gives the uses value of each caller job, each once, in the order of the file, and a file with no
  caller job gives none.
- [x] A called job whose reusable workflow names its environment by name gives that name.
- [x] A called job whose environment is `${{ inputs.<name> }}` gives the value that the caller job sends for that
  input in its `with`. The input name matches with no regard to case, with or with no spaces inside the braces.
- [x] A `with` value that holds an expression, an input that the caller job does not send, and an environment with any
  other expression give no environment.
- [x] The called job is found in the reusable workflow with the rule of the YAML key, so a job of a matrix in the
  reusable workflow gets the environment of its YAML job.
- [x] A skipped caller job, which GitHub names with the caller name alone, gets the environment of the first job of the
  reusable workflow, in the order of the file, that gives one; the test gives that job a key that sorts after the
  other jobs.
- [x] A job of a matrix caller job, named `<caller name> (<values>) / <called name>`, gets the environment by the same
  rule.
- [x] A job whose called job calls another reusable workflow, a job whose reusable workflow is not given, and a job
  that is not a job of a caller job get no environment from this rule.

**Affected Files/Modules:**
- `internal/workflow/workflow.go` — the uses value and the `with` of each caller job, the environment input of a job,
  and the environment of a called job.
- `internal/workflow/workflow_test.go` — the cases.

**Patterns to Follow:**
- `internal/workflow/workflow.go:89-115`
- `internal/workflow/workflow.go:117-135`
- `internal/workflow/workflow_test.go:231-252`
- `internal/workflow/workflow_test.go:190-229`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `newJobPattern` and `jobPattern.match` at `internal/workflow/workflow.go:89-135` match the name
`<caller name> / <called name>` and keep the called name apart from the matrix values; the variation is a second
parsed file in which the called name finds the called job, and an input whose value comes from the `with` of the
caller job.

**Blast radius:** low — a rule over parsed text, with no I/O.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Read the file of each reusable workflow from the repository and at the ref that its uses value names

**Behavior:** The client reads the file of each uses value that it gets, once. A uses value `./.github/workflows/<file>`
is a file of the repository of the client, read at the commit. A uses value
`<owner>/<repository>/.github/workflows/<file>@<ref>` is a file of that repository, read at that ref, on the host of
the client and with its token. The client reads at most 20 uses values, the first in sorted order, and reads no uses
value of another form. A file that GitHub does not give the token gives no file, and the other reads go on.

**Acceptance Criteria:**
- [x] A uses value of the repository gives the file at the commit, and a uses value of another repository gives the
  file of that repository at its ref; each request goes to the host of the client.
- [x] The client reads each uses value once, also when the list names it more than once.
- [x] The client reads at most 20 uses values, the first 20 in sorted order, and gives no file for the others.
- [x] A uses value is not read when it has another form: a uses value of another repository with no ref, a path
  outside `.github/workflows`, a path with `..`, a file name that does not end in `.yml` or `.yaml`, or an owner or a
  repository whose name holds characters other than letters, digits, `-`, `_` and `.`.
- [x] A file that GitHub answers with 404, or with a 403 that is not a rate limit, gives no file for its uses value and
  no error, and the client reads the other uses values.
- [x] A refusal for the rate limit tells when the limit resets and gives no files; a refused token, and any other
  refusal, give their error as the read of a workflow file does, and give no files.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the reusable workflows, with its bound, its forms and its refusals.
- `internal/github/client_test.go` — a group for the read, with each branch.
- `internal/github/workflow_file.go` — the type that holds the file of each reusable workflow by its uses value.

**Patterns to Follow:**
- `internal/github/client.go:308-341`
- `internal/github/client.go:643-669`
- `internal/github/client_test.go:708-806`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `Client.WorkflowFiles` at `internal/github/client.go:308-341` reads each path once at a ref and
gives no file for a 404; the variation is the owner and the repository of another repository from a uses value, and a
403 that gives no file in place of an error. The read of another repository with the `gh` token was checked live.

**Blast radius:** low — GET requests to the API host of the client with its token, to a repository that a workflow file
names; a uses value of another form is not read, and the bound holds the calls.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Give each job of a reusable workflow the environment that its caller job sends

**Behavior:** The workflow files of the runs give the uses value of every caller job in them. With the files of the
reusable workflows, they give each job of a reusable workflow the environment of its called job, by the rule of the
workflow file, and parse each file once.

**Acceptance Criteria:**
- [x] The workflow files give the uses value of each caller job of each file, each once, sorted; a file that is not
  YAML gives none.
- [x] Each job of a reusable workflow that has no environment gets the environment of its called job, from the file of
  its run and the reusable workflow that its caller job calls; a job that has an environment keeps it.
- [x] A job whose run has no file in the workflow files, whose reusable workflow is not held, or whose file is not
  YAML gets no environment.
- [x] Each workflow file and each reusable workflow is parsed once, also when more than one run or job uses it.

**Affected Files/Modules:**
- `internal/github/workflow_file.go` — the uses values of the workflow files, and the environments of the jobs of
  reusable workflows.
- `internal/github/workflow_file_test.go` — the cases.

**Patterns to Follow:**
- `internal/github/workflow_file.go:21-58`
- `internal/github/workflow_file_test.go:56-110`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `WorkflowFiles.GiveYAMLJobs` at `internal/github/workflow_file.go:49-58` gives the jobs of each
run what the file of the run says, and `WorkflowFile.GiveYAMLJobs` at `:21-34` parses a file once for all its jobs.

**Blast radius:** low — plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Show the environment of each job of a reusable workflow in the output of gh pipeline

**Behavior:** `gh pipeline <ref>` reads the reusable workflows that the caller jobs of the runs call, and the job line of
each job of a reusable workflow shows its environment, for example `deploy-staging / deploy  5m 22s  → staging`.

**Acceptance Criteria:**
- [x] The command prints the environment of a job of a reusable workflow of the repository, from the `with` of its
  caller job.
- [x] The command prints the environment of a job of a reusable workflow of another repository, read from that
  repository at the ref of `uses`, on the host of the session, with the token that `gh` holds for that host.
- [x] A skipped caller job prints `skipped` and the environment of its reusable workflow.
- [x] The command reads each reusable workflow once, also when more than one job or run calls it.
- [x] A reusable workflow that GitHub answers with 404, or with a 403 that is not a rate limit, prints its jobs with no
  environment, and the command exits with 0.
- [x] A rate limit while the command reads a reusable workflow prints when the limit resets, nothing to the standard
  output, and exits with 1.
- [x] Each test serves its own runs, jobs, workflow files and reusable workflows, and `printPipeline` does not change.

**Affected Files/Modules:**
- `internal/cli/workflow_files.go` — the read of the reusable workflows, and their environments for the jobs; when
  main holds `internal/github/pipeline_reader.go`, that file in its place.
- `internal/cli/root_test.go` — the environments of the jobs of reusable workflows in the output of the command.

**Patterns to Follow:**
- `internal/cli/root.go:153-163`
- `internal/cli/root_test.go:191-213`
- `internal/cli/root_test.go:255-268`

**Testable:** Yes — the tests are written in this task, through `cli.Run`.

**Certainty:** high — `internal/cli/root.go:153-163` reads the files of the runs and gives the runs what they say, and
`internal/cli/root_test.go:191-213` and `:255-268` test a file that GitHub does not give and a rate limit on a file.

**Blast radius:** low — reads with the token of the `gh` session on its host; output for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Tell in docs/cli.md and docs/design.md where the environment of a job of a reusable workflow comes from

**Behavior:** `docs/cli.md` shows a job of a reusable workflow with its environment, and tells where the command reads
the reusable workflow and when a job shows no environment. `docs/design.md` says the same in its section on the
environment of a reusable workflow.

**Acceptance Criteria:**
- [ ] `docs/cli.md` shows a job of a reusable workflow with its environment in an example of the output, and says that
  its environment is the one that the called job names, or the value that the caller job sends for the input that
  names it.
- [ ] `docs/cli.md` says where each reusable workflow is read, that the command reads at most 20, and which jobs show
  no environment: a `with` value with an expression, an input that the caller does not send, a reusable workflow that
  the token cannot read, and a job of a reusable workflow that another reusable workflow calls.
- [ ] `docs/design.md` "The Environment of a Reusable Workflow" (`:143-147`) says where each reusable workflow is
  read, and "Links That GitHub Does Not Give" (`:170-171`) says that without access the job shows no environment.
- [ ] The count of calls of the CLI in `docs/design.md:57` holds, or gives the new count.

**Affected Files/Modules:**
- `docs/cli.md` — the section "The Pipeline of a Commit".
- `docs/design.md` — the environment of a reusable workflow, the links that GitHub does not give, and the count of
  calls.

**Patterns to Follow:**
- `docs/cli.md:16-73`
- `docs/design.md:143-171`

**Testable:** No — documentation only.

**Certainty:** high — the section "The Pipeline of a Commit" of `docs/cli.md` gives the form of an example and of its
notes, and `docs/design.md:143-147` already names the rule.

**Blast radius:** low — documentation only.

**Verification:** manual check: the example matches the form of the output of
`mise exec -- go run ./cmd/gh-pipeline -R cli/cli <sha>` for a commit of cli/cli with a run of
`triage-scheduled-tasks.yml`, apart from the SHAs, names and times.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the rule of the workflow file first (task 1), with no I/O; then the read of the reusable workflows with its
  refusals (task 2), as one task with its errors; then the step that gives the jobs their environments (task 3); then
  the command (task 4), the first change that a person sees; then the docs (task 5).
- Story acceptance criterion covered: a job that calls a reusable workflow shows the environment that the caller job
  sends as an input (tasks 1 to 4).
- Assessments: tasks 1 and 2 are medium certainty, each with its precedent and its variation named; tasks 3 to 5 are
  high. No task is high blast radius: every read is a GET to the host of the `gh` session, the uses values have a form
  and a bound, and the output is for a person.
