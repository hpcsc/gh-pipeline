## Contents
1. Task 1: Read the upstream workflows of a workflow file
2. Task 2: Give each workflow_run run the upstream workflows of its workflow file at the commit
3. Task 3: Hold each workflow_run run under the upstream run that ended last before GitHub created it
4. Task 4: Print each run under its upstream run, with the mark "derived"
5. Task 5: Link a run to the upstream run whose earlier attempt started it, with the mark "earlier attempt"
6. Task 6: Show the tree of runs in docs/cli.md

## Story Reference

From US-002, "Show which run started which", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-002`).

`gh pipeline <ref>` prints each run with the event `workflow_run` under its upstream run, so that the runs of a
commit read as one tree. pipeline finds the upstream run with the rule in `docs/design.md:88-104`, from the
`on.workflow_run.workflows` list of the workflow file of the run and from the times of the runs. GitHub does not
record the link, so each run under another run has the mark "derived".

Story acceptance criteria that this change covers:
- A run with the event `workflow_run` shows under its upstream run. The upstream run has the same SHA, and its
  workflow is in the `on.workflow_run.workflows` list of the run. Of these runs, it ended last before GitHub created
  the run.
- A chain of CI, then Deploy, then Notify shows as a tree three levels deep.
- A person can re-run the upstream run. The run that the failed attempt started then still shows under it, with the
  mark "earlier attempt".
- Each run that shows under another run has the mark "derived", because GitHub does not record that link.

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
- The exact link from the text `after run <id>` in the run name. Every link that this change finds is derived.
- The candidates for the upstream run are the completed runs, as `docs/design.md:93-94` says. While a person re-runs
  the upstream run, its last attempt is not completed. The run that an earlier attempt started then has no
  candidate, and shows at the top level until the re-run ends.
- The upstream workflows of a run come from its workflow file at the commit, not from the default branch. A
  workflow file that is not at the commit, or that is not YAML, gives the run no upstream workflows, so the run
  shows at the top level.
- The command keeps no cache of workflow files. It reads the workflow file of each `workflow_run` run each time
  it runs.
- A run that another repository starts, through `repository_dispatch` or through the API, shows at the top level
  with its event (`docs/design.md:139-142`).
- The YAML key, the `needs`, the environment and the matrix values of a job.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:**
- A run with the event `workflow_run` that has no upstream run on the commit shows at the top level, like any other
  run, with no mark. The mark "upstream run not found" is not here.
- A run with the event `workflow_dispatch` shows at the top level like any other run, with no mark and no login.
- Runs with the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`, `schedule` and
  `dynamic` show with the other runs of the commit. The command does not set them apart.

## Codebase Context

- `internal/pipeline` has no I/O, and takes and gives plain values (`docs/design.md:27`, `docs/design.md:33-34`):
  - `pipeline.New` (`internal/pipeline/pipeline.go:14-21`) builds the `Pipeline` of a commit: its `Runs` in the
    order in which GitHub created them (ID breaks a tie), and `PushedWith` for a commit with no runs.
  - `Run` (`internal/pipeline/run.go`) holds the last attempt of a run: ID, workflow name, event, status,
    conclusion, attempt, URL, the times of creation, start and end, and its jobs. A run that ended ends at the time
    of its last update, because the REST API gives a run no end time.
- `internal/github/client.go`:
  - `Runs` (`:64-83`) reads every run whose head SHA is the commit, over every page, then the jobs of each run.
    `run` (`:104-123`) maps one run of the API to a `pipeline.Run`.
  - `PushedWith` (`:125-140`) is a read whose 404 gives "none" and not an error.
  - `explain` (`:243-269`) turns a rate limit into the message that tells when it resets, and turns every 404 into
    the error of a repository that does not exist. A workflow file that is not at the commit must not reach that
    404 mapping.
  - The REST API gives the path of the workflow file of each run. The contents endpoint gives a file at a ref
    (`docs/design.md:43`).
- `internal/cli/text/text.go`: `Write` (`:15-33`) prints the commit line, a blank line, then for each run its run
  line (`runLine`, `:39-52`) and its jobs, indented, with their run times in one column (`jobLines`, `:54-74`). The
  attempt number (`:46-48`) is the one field of a run line that shows only in some cases.
- `internal/cli/root.go:67-112` reads the commit and its runs through the client, then prints
  `pipeline.New(commit, runs, pushedWith)`. It does not change when the client gives each run more data.
- `internal/cli/root_test.go` runs the command against a fake GitHub on the socket of the `gh` session (see the
  learning "Test a command of internal/cli through the gh socket" in `tasks/learnings.md`). `answerRuns`
  (`:684-695`) serves `testdata/runs.json` and `testdata/jobs/*.json`. A request with no answer gets a 404.
  `testdata/runs.json` has CI (`push`), CodeQL (`push`), Deploy (`workflow_run`, attempt 2, ended after Notify was
  created), Notify (`workflow_run`) and Release (`workflow_dispatch`), and no `path` on any run.
- The rule for the upstream run is `docs/design.md:88-104`. A re-run keeps the ID and the `created_at` of the run,
  and the list of runs shows only its last attempt (`docs/design.md:133-137`).
- `docs/proposal.md:51-63` is the planned output: a run under its upstream run is indented, with `└` before its
  status icon, and its jobs are indented under it.
- `internal/workflow` does not exist yet. `docs/design.md:26` gives it the job of reading workflow files with
  actionlint, and `docs/design.md:307` pins actionlint to one exact version. actionlint v1.7.12 gives the
  `workflows` list of the `workflow_run` event by name. It reports a key that it does not know as an error, and
  still gives the rest of the workflow. Content that is not YAML gives no workflow at all.
- From `tasks/learnings.md`: a read of `github.Client` and its errors is one task, and each branch of the client
  needs its own test in `internal/github/client_test.go`, because `clerk mutants` judges a mutant only with the tests
  of its package. Each test file starts with the `unit` build tag, or `task test:unit` does not run it.
- Words: run, workflow, upstream run and pipeline as `docs/proposal.md:31-43` defines them. "Upstream workflows"
  are the workflows in the `on.workflow_run.workflows` list of a workflow. "Downstream runs" are the runs whose
  upstream run a run is. "Rule" is the rule that found a link (`docs/design.md:52-64`). "Mark" is the text on a run
  line that tells how the run links to its upstream run; it is not the status icon.

## Tasks

### Task 1: Read the upstream workflows of a workflow file

**Behavior:** `internal/workflow` reads the content of a workflow file with actionlint, and gives the names of the
workflows in its `on.workflow_run.workflows` list. These are the upstream workflows of the workflow.

**Acceptance Criteria:**
- [ ] A workflow that starts on `workflow_run` gives the names in its `workflows` list, in the order of the file.
- [ ] A workflow that does not start on `workflow_run` gives no upstream workflows.
- [ ] A workflow file with a key that actionlint does not know still gives its upstream workflows.
- [ ] Content that is not YAML gives an error.
- [ ] `go.mod` requires one exact release of actionlint.

**Affected Files/Modules:**
- `internal/workflow/workflow.go` — new: a workflow file as actionlint reads it, with its upstream workflows.
- `internal/workflow/workflow_test.go` — new.
- `go.mod`, `go.sum` — the actionlint requirement.

**Patterns to Follow:**
- `internal/cli/version/version.go:23-50`
- `internal/cli/version/version_test.go:13-58`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/version/version.go:23-50` gives a pure function over plain input; YAML read
through actionlint, which this repository has not used, and a workflow that actionlint reads with errors, are the
variation.

**Blast radius:** low — it only reads content that it is given.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 2: Give each workflow_run run the upstream workflows of its workflow file at the commit

**Behavior:** For each run with the event `workflow_run`, the client reads the workflow file of the run at the
commit, and gives the run the upstream workflows of that file. The output of the command does not change yet.

**Acceptance Criteria:**
- [ ] Each run with the event `workflow_run` has the upstream workflows of its workflow file, read at the commit.
- [ ] The client reads each workflow file once, also when more than one run comes from it.
- [ ] The client reads no workflow file for a run with another event.
- [ ] A workflow file that is not at the commit gives its runs no upstream workflows. It is not the error of a
  repository that does not exist.
- [ ] A workflow file that is not YAML gives its runs no upstream workflows, and the read of the runs gives no
  error.
- [ ] A refusal for the rate limit while the client reads a workflow file tells when the limit resets. Any other
  refusal gives its error, as for the other reads of the client.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the workflow file of each `workflow_run` run, at the commit.
- `internal/github/client_test.go` — the cases of the read.
- `internal/github/testdata/` — the answer of the contents endpoint for a workflow file.
- `internal/pipeline/run.go` — the upstream workflows of a run.

**Patterns to Follow:**
- `internal/github/client.go:64-83`
- `internal/github/client.go:125-140`
- `internal/github/client_test.go:199-335`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:125-140` gives a read whose 404 means "none", and `:64-83` a read
for each run; the content of a file, read once for each workflow file and given to another package to read, is the
variation.

**Blast radius:** low — it only reads, with the session that the client already uses.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: Hold each workflow_run run under the upstream run that ended last before GitHub created it

**Behavior:** `pipeline.New` finds the upstream run of each run with the event `workflow_run`, with steps 1 and 2
of the rule in `docs/design.md:93-95`, and holds the run among the downstream runs of its upstream run, with the
rule `derived`. The runs of the pipeline are the runs with no upstream run on the commit.

**Acceptance Criteria:**
- [ ] The upstream run of a `workflow_run` run is, of the completed runs of the commit whose workflow name is in its
  upstream workflows, the one that ended last at or before GitHub created the run. The link has the rule
  `derived`.
- [ ] Only a run with the event `workflow_run` gets an upstream run.
- [ ] A run that is not completed is not an upstream run.
- [ ] A `workflow_run` run with no such upstream run stays with the runs of the pipeline, at the top level.
- [ ] A chain of CI, then Deploy, then Notify, where the upstream workflows of Notify are CI and Deploy and Deploy
  ended last before GitHub created Notify, gives CI at the top level, Deploy under CI and Notify under Deploy.
- [ ] The runs at the top level, and the downstream runs of each run, are in the order in which GitHub created them.
- [ ] Each run shows once in the pipeline.
- [ ] Of two candidates that ended at the same time, the choice does not depend on the order in which the runs
  come.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — the upstream run of each `workflow_run` run, and the runs at the top level.
- `internal/pipeline/pipeline_test.go` — the cases of the rule.
- `internal/pipeline/run.go` — the downstream runs of a run, and the rule that found the link to its upstream run.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:14-21`
- `internal/pipeline/pipeline_test.go:13-38`
- `docs/design.md:88-104`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/pipeline/pipeline.go:14-21` orders runs over plain values; a link between two runs
found by a rule over their times and workflow names, and runs held under runs, are the variation.

**Blast radius:** low — plain values with no I/O.

**Verification:** `task test:unit` passes.

**Depends on:** Task 2

### Task 4: Print each run under its upstream run, with the mark "derived"

**Behavior:** `gh pipeline <ref>` prints each downstream run under its upstream run, after the jobs of the upstream
run: indented one level more, with `└` before its status icon, and with its own jobs indented under it. Its run line
has the mark "derived".

**Acceptance Criteria:**
- [ ] Each downstream run prints after the run line and the jobs of its upstream run, indented one level more, with
  `└` before its status icon, as in `docs/proposal.md:55-62`.
- [ ] The jobs of a downstream run are indented under its run line, and their run times are in one column.
- [ ] The run line of each run under another run has the mark "derived".
- [ ] A run at the top level has no `└` and no mark.
- [ ] `gh pipeline <ref>` prints a chain of CI, then Deploy, then Notify as a tree three levels deep, from the
  workflow files of Deploy and Notify at the commit.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the downstream runs of each run, under it, with the mark.
- `internal/cli/text/text_test.go` — the tree and the mark.
- `internal/cli/root_test.go` — the tree in the output of the command.
- `internal/cli/testdata/` — the path of the workflow file of each run, and the answers of the contents endpoint for
  the workflow files of the `workflow_run` runs.

**Patterns to Follow:**
- `internal/cli/text/text.go:15-74`
- `internal/cli/text/text_test.go:49-134`
- `internal/cli/root_test.go:91-117`
- `docs/proposal.md:51-63`
- `task:3`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/text/text.go:54-74` indents the jobs under their run; runs indented under runs
at any depth, each with its jobs under it, are the variation.

**Blast radius:** low — the output is for a person.

**Verification:** `task test:unit` passes; manual check: `task cli -- -R <a repository with a workflow_run workflow>
<sha>` prints the run of that workflow under its upstream run.

**Depends on:** Task 3

### Task 5: Link a run to the upstream run whose earlier attempt started it, with the mark "earlier attempt"

**Behavior:** When no candidate ended at or before GitHub created the run, a person re-ran the upstream run, and the
API shows only its last attempt. pipeline then takes step 3 of the rule in `docs/design.md:96-98`, and the run line
has the mark "earlier attempt".

**Acceptance Criteria:**
- [ ] When no candidate ended at or before GitHub created the run, the upstream run is, of the candidates with an
  attempt above 1, the one that GitHub created last before the run. The link has the rule `earlier attempt`.
- [ ] A run whose candidates all ended after GitHub created it, all at attempt 1, has no upstream run, and stays at
  the top level.
- [ ] The run line of a run linked by this rule has the mark "earlier attempt", and also the mark "derived".
- [ ] `gh pipeline <ref>` prints such a run under its upstream run, with both marks.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — step 3 of the rule.
- `internal/pipeline/pipeline_test.go` — the cases of step 3.
- `internal/cli/text/text.go` — the mark "earlier attempt".
- `internal/cli/text/text_test.go` — the mark.
- `internal/cli/root_test.go` — the mark in the output of the command.

**Patterns to Follow:**
- `task:3`
- `task:4`
- `internal/cli/text/text.go:46-48`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — task 3 gives the rule and task 4 the mark on a run line; step 3 is a second branch of the same
rule, with the time of creation in place of the time of the end.

**Blast radius:** low — plain values, and output for a person.

**Verification:** `task test:unit` passes.

**Depends on:** Task 4

### Task 6: Show the tree of runs in docs/cli.md

**Behavior:** `docs/cli.md` shows an example of the output with runs under their upstream runs, and tells how the
command finds the upstream run of a run.

**Acceptance Criteria:**
- [ ] The example of the output shows a tree three levels deep, with the mark "derived", and a run with the mark
  "earlier attempt".
- [ ] It says that a run with the event `workflow_run` shows under its upstream run, and that the mark "derived"
  means that GitHub does not record that link.
- [ ] It gives the rule for the upstream run in a few sentences, with a link to `docs/design.md#the-upstream-run`.
- [ ] It says that the upstream workflows come from the workflow file of the run at the commit, and that a run with
  no upstream run on the commit shows at the top level.

**Affected Files/Modules:**
- `docs/cli.md` — the tree of runs in the output of `gh pipeline <ref>`.

**Patterns to Follow:**
- `docs/cli.md:16-50`
- `docs/proposal.md:51-63`

**Testable:** No — documentation only.

**Certainty:** high — `docs/cli.md:16-50` gives the form of an example of the output and of the notes under it.

**Blast radius:** low — documentation only.

**Verification:** manual check: the example matches the output of `task cli -- <ref>` for a commit with a
`workflow_run` run, apart from the SHAs, names and times.

**Depends on:** Task 5

## Summary

- 6 tasks.
- Order: the read of a workflow file first (task 1), then the read of the workflow file of each `workflow_run` run
  at the commit (task 2), so that the rule has its input; then the rule and the tree as plain values (task 3), the
  tree in the output (task 4), the fallback for a re-run upstream run (task 5), and the docs (task 6).
- Story acceptance criteria covered: the upstream run of a `workflow_run` run (tasks 2, 3, 4), the tree three levels
  deep (tasks 3, 4), the mark "earlier attempt" (task 5), and the mark "derived" (task 4).
- Assessments: no task is low certainty. Task 1 uses actionlint for the first time; its API for this use is one
  parse and the `workflows` list of one event, checked in v1.7.12. Tasks 1 to 4 are medium, each with its
  variation named. No task is high blast radius: every task only reads, and the output is for a person.
