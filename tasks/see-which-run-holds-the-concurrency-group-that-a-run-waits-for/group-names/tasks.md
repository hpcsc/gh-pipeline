## Contents
1. Task 1: Name the concurrency group of a run from the key of its workflow file
2. Task 2: Evaluate the operators and the functions of a concurrency key
3. Task 3: Name the concurrency group of a job from the key of its YAML job
4. Task 4: Give each run and each job of a commit its concurrency group
5. Task 5: Show the concurrency group in the box of a run or a job that waits for it
6. Task 6: Tell in docs/server.md and docs/design.md how the graph names a concurrency group

## Story Reference

From US-024, "See which run holds the concurrency group that a run waits for", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-024`).

The graph names the concurrency group that a run or a job waits for. A workflow file can name a `concurrency` group
for the whole workflow, or for one job. GitHub then runs one run or one job of the group at a time, and gives the run
or the job that waits the status `pending`. GitHub does not record the name of the group: the name comes from the key
`concurrency` of the workflow file, and the key can hold expressions, for example `deploy-${{ github.ref }}`.

At each read of the page of a commit, the board finds the concurrency group of each run from the workflow-level key
of the workflow file that the store keeps for the run, and of each job from the key of its YAML job. The board
evaluates each expression of the key with the values that it knows of the run: the name of the workflow, the event,
the ID and the attempt of the run, the login of the actor, the repository, and the head SHA of a push or a manual run.
A value that the board does not know gives no name, when the evaluation reaches it. The box of a run or of one job
with the status `pending` then shows "Waits for" and the name of the group in place of its status, for example
"Waits for deploy-production", or "Waits for a concurrency group" when the board finds no name.

Story acceptance criteria that this change covers:
- A run that waits for its concurrency group shows "Waits for <group>" on the graph, for example "Waits for
  deploy-production".
- A job with its own concurrency group shows its wait in the same way: on the graph.
- When the board cannot find the name of the group, the run shows "Waits for a concurrency group" with no link: on the
  graph.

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
- The details of a run and of a box of jobs say nothing of a concurrency group. No page links to a run that holds a
  group, and the box names the group also when no run holds it.
- The board knows no branch of a run. A key whose evaluation reaches `github.ref`, `github.ref_name`, or
  `github.head_ref` or `github.base_ref` of a `pull_request` or `pull_request_target` run gives no name.
- A key whose evaluation reaches `inputs` of a manual run or a called workflow, `vars`, `secrets`, `needs`,
  `strategy`, `matrix`, a field of `github.event` other than the number of a pull request, or a key of `github` other
  than the known values, gives no name. So does a function other than `format`, `contains`, `startsWith` and
  `endsWith`.
- The board reads no key `concurrency` of a reusable workflow, nor of a job of a reusable workflow. It reads neither
  `cancel-in-progress` nor `queue`.
- The timeline, the rows of jobs in the details, the list of commits and the pull requests show a run or a job that
  waits for its group as before: the status `pending`, and the word of the state "queued".
- A run that GitHub cancelled in its wait shows "cancelled" and its wait as its run time, as before.
- The store keeps no concurrency group, and the board reads nothing new from GitHub.
- `gh pipeline`, its JSON document and its watch do not change.

**Deferred:** The run that holds a group, the details of a wait, the branch values of a run, and the run that
replaced a cancelled run. This change ends where its criteria end.

## Codebase Context

- GitHub gives a run that waits for its workflow-level group the status `pending`, with no job: live on
  PostHog/posthog run 47090991426 (Python CI, push on master), which was `pending` with 0 jobs while run 47090851150
  (Python CI, push on master) was `in_progress`. Their key, `.github/workflows/ci-python.yml:19-26` at e020462b, is
  `${{ github.workflow }}-${{ github.event_name == 'schedule' && 'scheduled' || github.head_ref || github.ref }}`.
  The docs of GitHub ("Control the concurrency of workflows and jobs") say that a waiting job or run is `pending`,
  that a group name has no regard to case, and that a job-level key can use `github`, `inputs`, `vars`, `needs`,
  `strategy` and `matrix`. No field of a run in the REST API or in the GraphQL schema names a group.
- The REST field `name` of a run is its run name when the workflow file sets `run-name`: home-assistant/core run
  47092264232 has the name "quality-scale-reviewer: #196281 …", and its workflow is named `quality-scale-reviewer`.
  `pipeline.Run.WorkflowName` comes from that field (`internal/github/client.go:951-973`), so `github.workflow` must
  come from the key `name` of the workflow file, or from the path of the file when it has none, as GitHub documents.
- actionlint v1.7.12 parses the workflow-level and the job-level `concurrency` as a text or as a map with `group`, and
  gives the group as its raw text with each `${{ … }}` (checked with a scratch program on 2026-12-03). It reports
  `queue: max` as an unexpected key and still gives the group. It has a parser of expressions (`ExprParser`,
  `ExprLexer`, and the nodes `VariableNode`, `ObjectDerefNode`, `IndexAccessNode`, `LogicalOpNode`, `CompareOpNode`,
  `NotOpNode`, `FuncCallNode` and the literals) and no evaluator.
- `internal/workflow/workflow.go` parses a file with actionlint (`Parse`, `:31-53`), keeps one `declaration` for each
  job (`:121-147`), and finds the declaration of a job by its name (`declarationMatching`, `:90-97`). An environment
  name with an expression gives no environment (`newDeclaration`, `:130-147`). Learning "The record of one job of a
  workflow file in internal/workflow is a declaration".
- `github.WorkflowFiles` gives runs what their workflow file says (`GiveYAMLJobs`, `GiveUpstreamWorkflows`, `Give`,
  `internal/github/workflow_file.go:23-63`). The view calls `files.Give` for the selected commit only
  (`internal/view/commits_view.go:331`); the CLI calls `Give` too (`internal/cli/workflow_files.go:23`), so a new
  method that only the view calls leaves `gh pipeline` as it is.
- A value that a parser gives and `pipeline.Job` holds is one type of `internal/pipeline` (learning), as
  `pipeline.YAMLJob` (`internal/pipeline/yaml_job.go`) and `pipeline.Approval` (`internal/pipeline/approval.go`).
- The box of a run shows `newShownRunTime` (`commits_view.go:532-535`): a run that has not started shows its status,
  so a `pending` run shows "pending". The box of one job shows `newShownJobRunTime` (`:537-546`), which gives "Waits
  for approval" to a job with the status `waiting`. `newShownRunTime` also gives the right column of the timeline
  (`internal/view/timeline.go:47-58`), and `newShownJobRunTime` the timeline and the rows of the details
  (`timeline.go:68-87`, `job_details.go:66-84`); the right column of the timeline is 150px wide (learning "The right
  column of the timeline has a fixed width"). A long name is cut to its box with `cut` (`:825-841`), and the whole
  name shows in the title of the box (`templates/commits.html:72`, `:76`).
- Learning "Bound the work that a stored workflow file can cause on a page": the board reads files that any writer of
  a repository controls, and each render evaluates them.

## Tasks

### Task 1: Name the concurrency group of a run from the key of its workflow file

**Behavior:** `workflow.Workflow` gives the concurrency group of a run from the workflow-level key `concurrency` of
its file, with the values that the board knows of the run in place of each `${{ … }}` that names one. A key with no
expression is its own name. A file with no workflow-level key gives no group. An expression that names a value that
the board does not know gives a group with no name, which names that value. This task brings the expressions that
name one value; Task 2 brings the operators and the functions.

**Acceptance Criteria:**
- [x] A key `concurrency: deploy-production`, and a key with `group: deploy-production`, give the group named
  `deploy-production`.
- [x] Each `${{ … }}` of a key that names a known value takes that value, and the text around it stays:
  `github.workflow` is the key `name` of the file, or the path of the file when it has no name, also for a run whose
  run name differs; `github.event_name` is the event of the run; `github.run_id` and `github.run_attempt` are its ID
  and its attempt; `github.actor` is the login of its actor; `github.repository` is the full name of the repository,
  and `github.repository_owner` its owner; `github.sha` is the head SHA for the events `push` and
  `workflow_dispatch`.
- [x] For a run of an event other than `pull_request` and `pull_request_target`, `github.head_ref` and
  `github.base_ref` are empty, and `github.event.pull_request.number` and `github.event.number` are null. For a run
  of an event other than `workflow_dispatch` and `workflow_call`, each `inputs` value is null. A null value shows as an
  empty text.
- [x] Any other value is unknown: for example `github.ref`, `github.sha` of a `pull_request` run, `inputs.environment`
  of a manual run, `vars.REGION`, `secrets.TOKEN`, or `github.event.head_commit.id`. The group then has no name and
  names the first unknown value that the evaluation reaches.
- [x] A file with no workflow-level key `concurrency` gives no group, and so does a key with no `group`.

**Affected Files/Modules:**
- `internal/pipeline/concurrency_group.go` — new: the type `ConcurrencyGroup`
- `internal/workflow/workflow.go` — read the key `name` and the workflow-level key `concurrency`; the method that
  gives the concurrency group of a run
- `internal/workflow/values.go` — new: the evaluation of the expressions of a key with the values that the board
  knows of a run
- `internal/workflow/workflow_test.go` — a group "concurrency group" in `TestWorkflow`

**Patterns to Follow:**
- `internal/workflow/workflow.go:31-53`
- `internal/workflow/workflow.go:130-147`
- `internal/workflow/workflow_test.go:398-540`
- `internal/pipeline/approval.go:1-29`

**Testable:** Yes

**Certainty:** medium — `workflow.Parse` reads keys with actionlint and checks a name for an expression
(`workflow.go:130-147`); the variation is to put values in place of the expressions of a key, which nothing here does.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Evaluate the operators and the functions of a concurrency key

**Behavior:** An expression of a concurrency key can use the literals, the operators and the functions of GitHub
expressions. The board evaluates them as GitHub documents them, so a key that chooses a part of the name from the
event, or that falls back from one value to another, gives the name that GitHub gives. An unknown value stops the
evaluation only when the evaluation reaches it. The evaluation stops at a bound, so a workflow file cannot make it
long.

**Acceptance Criteria:**
- [x] The literals: a text in single quotes with `''` for one quote, a number, `true`, `false` and `null`.
- [x] `||` gives its first operand that is not false, `''`, `0` or `null`, else its last; `&&` gives its first operand
  that is one of these, else its last; `!` gives the negation; `( )` groups. The key of Python CI of PostHog in the
  Codebase Context gives `Python CI-scheduled` for a run of the event `schedule`, and a group with no name that names
  `github.ref` for a push run.
- [x] `==`, `!=`, `<`, `<=`, `>` and `>=` compare as GitHub does: two texts with no regard to case, and values of
  other types as numbers.
- [x] The functions `format`, `contains`, `startsWith` and `endsWith`, with no regard to case in the last three. Any
  other function gives no name.
- [x] An unknown value on the side of `||` or `&&` that the evaluation does not reach gives no unknown: with the
  event `push`, `${{ github.event.pull_request.number || github.run_id }}` gives the ID of the run, and a key
  `${{ github.event_name == 'workflow_dispatch' && inputs.environment || 'production' }}` gives `production`.
- [x] A number shows as GitHub writes it, `true` and `false` as `true` and `false`.
- [x] An evaluation that makes a text longer than 1,000 bytes stops, and the group has no name, and so does a key
  longer than 1,000 bytes. A key that is not an expression that actionlint parses gives no name.

**Affected Files/Modules:**
- `internal/workflow/values.go` — the operators, the functions, the literals and the bound
- `internal/workflow/workflow_test.go` — the group "concurrency group" of `TestWorkflow`

**Patterns to Follow:**
- `task:1`
- `internal/workflow/workflow.go:169-195`
- `internal/workflow/workflow_test.go:364-383`

**Testable:** Yes

**Certainty:** low — an algorithm this repository has not used: the evaluation of GitHub expressions over the parse
tree of actionlint, which parses but does not evaluate.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Name the concurrency group of a job from the key of its YAML job

**Behavior:** `workflow.Workflow` gives the concurrency group of a job from the key `concurrency` of the YAML job that
its name matches, with the same evaluation as the group of its run. In a job-level key, `github.job` is the key of the
YAML job. A job whose name matches no YAML job, and a YAML job with no key `concurrency`, give no group.

**Acceptance Criteria:**
- [x] A job gives the group of the key of the YAML job that its name matches, with the rule of the YAML key of a job:
  a job of a matrix and the raw name of a skipped job of a matrix give the group of their YAML job.
- [x] `github.job` is the key of the YAML job, and every other value is the value of the run, as in Task 1 and Task 2.
- [x] A key that names `matrix`, `needs` or `strategy` gives a group with no name, which names that value.
- [x] A job whose name matches no YAML job, a YAML job with no key `concurrency`, and a job of a reusable workflow
  called from a caller job with no key of its own give no group. The workflow-level key gives no group to a job.

**Affected Files/Modules:**
- `internal/workflow/workflow.go` — the key `concurrency` of each declaration, and the method that gives the group of
  a job
- `internal/workflow/workflow_test.go` — the group "concurrency group of job" of `TestWorkflow`

**Patterns to Follow:**
- `internal/workflow/workflow.go:60-63`
- `internal/workflow/workflow.go:121-147`
- `internal/workflow/workflow_test.go:420-450`

**Testable:** Yes

**Certainty:** high — the environment of a job comes from the declaration that its name matches in the same way
(`workflow.go:60-63`, `:130-147`).

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2

### Task 4: Give each run and each job of a commit its concurrency group

**Behavior:** `github.WorkflowFiles` gives each run of a commit the concurrency group of its workflow file, and each
of its jobs the group of its YAML job, with the full name of the repository and the SHA of the commit. A run whose
file the files do not hold, or whose file is not YAML, keeps no group, and so do its jobs. `pipeline.Run` and
`pipeline.Job` hold the group.

**Acceptance Criteria:**
- [x] Each run gets the group of the workflow file at its path, and each of its jobs the group of its YAML job, also a
  run of the event `workflow_run` and its downstream runs before the pipeline links them.
- [x] A run whose workflow file the files do not hold, or whose file is not YAML, gets no group, and its jobs get none.
- [x] `Give`, which `gh pipeline` calls, gives no group, so the CLI does not change.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the field of the concurrency group of a run, after `Downstream`, the last field (`:39`)
- `internal/pipeline/job.go` — the field of the concurrency group of a job, after `YAMLJob` (`:13`)
- `internal/github/workflow_file.go` — the method that gives the groups
- `internal/github/workflow_file_test.go` — a group "give concurrency groups" of `TestWorkflowFiles`

**Patterns to Follow:**
- `internal/github/workflow_file.go:23-63`
- `internal/github/workflow_file_test.go:56-118`

**Testable:** Yes

**Certainty:** high — `GiveYAMLJobs` and `GiveUpstreamWorkflows` give runs and jobs what their file says
(`workflow_file.go:23-63`).

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 3

### Task 5: Show the concurrency group in the box of a run or a job that waits for it

**Behavior:** A run or a job waits for its concurrency group while GitHub gives it the status `pending`. The page of a
commit gives the runs and the jobs of the selected commit their groups, and the box of a run, or of one job, that
waits shows "Waits for" and the name of its group in place of its status, or "Waits for a concurrency group" when it
has no group or its group has no name. The text is cut to fit the box, and the whole text shows in the title of the
box.

**Acceptance Criteria:**
- [x] `pipeline.Run` and `pipeline.Job` say that they wait for their concurrency group when their status is
  `pending`, and only then.
- [x] The box of a `pending` run whose workflow file gives the group `deploy-production` shows "Waits for
  deploy-production" in place of "pending", with the icon of a queued run: the box cuts it to "Waits for
  deploy-pro…", and the title of the box gives the whole text.
- [x] The box of one `pending` job whose YAML job gives a group shows "Waits for" and its name in the same way, and the
  box of a job that waits for approval still shows "Waits for approval".
- [x] A `pending` run or job with no group, or whose group has no name, shows "Waits for a concurrency group".
- [x] A text too long for its box is cut to fit, and the whole text shows in the title of the box with the name and
  the word of the state.
- [x] The word of the state stays "queued", in the title of the box and in the label of the icon of a job in a box of
  more than one job. The timeline and the rows of the details show the status as before.
- [x] A name of a group from a workflow file shows as text, never as markup.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the rule that a run waits for its concurrency group, after `StartedByAnotherRun`
  (`:113-115`)
- `internal/pipeline/run_test.go` — a group "waits for a concurrency group" of `TestRun`, after "started by another
  run" (`:103-120`)
- `internal/pipeline/job.go` — the rule that a job waits for its concurrency group, after `Skipped` (`:48-50`)
- `internal/pipeline/job_test.go` — a group "waits for a concurrency group" of `TestJob`, after "skipped"
  (`:113-130`)
- `internal/view/commits_view.go` — `selectedCommitOf` gives the groups; the text of the box of a run and of one job
- `internal/view/templates/commits.html` — the title and the text of the box of a run (`:72`) and of one job (`:76`)
- `internal/view/commits_view_test.go` — the group "graph" of `TestCommitsView`, after the subtests of "Waits for
  approval" (`:2234-2325`)

**Patterns to Follow:**
- `internal/pipeline/job.go:52-54`
- `internal/pipeline/job_test.go:131-143`
- `internal/view/commits_view.go:537-546`
- `internal/view/commits_view.go:701-777`
- `internal/view/commits_view_test.go:2234-2325`
- `internal/view/commits_view_test.go:2367-2386`

**Testable:** Yes

**Certainty:** high — the box of a job that waits for approval shows its wait in place of its status
(`commits_view.go:537-546`), and a long name is cut with its whole name in the title (`:825-841`).

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 4

### Task 6: Tell in docs/server.md and docs/design.md how the graph names a concurrency group

**Behavior:** The docs tell what the box of a run or a job that waits for its concurrency group shows, and how the
board finds the name of the group: from which key, with which values, and when it finds no name.

**Acceptance Criteria:**
- [ ] "The Graph" of `docs/server.md` tells that a run or a job with the status `pending` waits for its concurrency
  group, what its box shows, that the text is cut with the whole text in the title, and that the word of its state
  stays "queued". The sentence that a job that waits for a concurrency group shows "queued" (`docs/server.md:1411-1412`)
  no longer says so.
- [ ] A new section "The Concurrency Group of a Run or a Job" under "How gh-pipeline Finds Each Link" of
  `docs/design.md`, after "The Environment of a Reusable Workflow", tells where the key comes from, the values that
  the board knows, the operators and the functions, the bound, why `github.workflow` comes from the file and not from
  the name of the run, and that the store keeps no group.
- [ ] No sentence of the docs says that the details or the timeline show a concurrency group.

**Affected Files/Modules:**
- `docs/server.md` — "The Graph" (`:1364-1420`)
- `docs/design.md` — "How gh-pipeline Finds Each Link" (`:69-210`)

**Patterns to Follow:**
- `docs/server.md:1404-1420`
- `docs/design.md:168-186`

**Testable:** No

**Certainty:** high — the docs of the wait for approval in the same sections (`docs/server.md:1404-1420`).

**Blast radius:** low

**Verification:** manual check of the docs against the page and the code

**Depends on:** Task 5

## Summary

- 6 tasks. Tasks 1 to 3 make the name of a group in `internal/workflow`, the riskiest part, first and alone; Task 4
  gives the names to the runs and the jobs of a commit; Task 5 shows them; Task 6 tells it.
- Covered: the name on the graph for a run (criterion 1), for a job (criterion 3, graph), and "Waits for a concurrency
  group" when the board finds no name (criterion 5, graph).
- Not here: the details and the run that holds the group (criteria 2, 3 and 5, details), the branch values of a run,
  and the run that replaced a cancelled run (criterion 4).
- Task 2 is low certainty: no code here evaluates an expression, and actionlint only parses them.
