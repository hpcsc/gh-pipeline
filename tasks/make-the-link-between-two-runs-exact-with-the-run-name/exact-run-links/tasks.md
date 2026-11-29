## Contents
1. Task 1: Give each run the run name that GitHub gives it
2. Task 2: Link a workflow_run run to the run that its run name names
3. Task 3: Mark the run line of a link that the run name names as exact
4. Task 4: Tell in docs/cli.md how a run name makes the link to the upstream run exact

## Story Reference

From US-012, "Make the link between two runs exact with the run name", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-012`).

`gh pipeline <ref>` links a `workflow_run` run to the upstream run that its run name names. A workflow maintainer puts
`after run <id>` in the `run-name` of the workflow, and GitHub keeps the run name as `display_title`. When run `<id>`
is a run of the commit, the run shows under it with the mark `exact`, where a link of the derived rule shows `derived`.
When run `<id>` is not a run of the commit, the derived rule finds the upstream run as it does today. `docs/cli.md`
shows a `run-name` that does this for a workflow that starts on `workflow_run` and on `workflow_dispatch`.

Story acceptance criteria that this change covers:
- A `workflow_run` run can have `after run <id>` in its run name. When run `<id>` has the same SHA, the two runs link
  with the mark "exact".
- When run `<id>` does not have the same SHA, gh-pipeline uses the derived rule for that run.
- `docs/cli.md` shows a `run-name` that works for a workflow that starts on `workflow_run` and on `workflow_dispatch`.
- A run name with no `after run <id>` gives the same result as before this story: the tests of the derived rule, the
  marks and the tree pass unchanged.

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
- The store of the board keeps no run name. The board links each run by the derived rule, with a dashed line, as on
  main.
- The command prints no run name: the run line keeps the workflow name.
- The run name counts only for a run with the event `workflow_run`. A `workflow_dispatch` run stays a manual run, also
  when its run name holds `after run <id>`.
- An exact link does not tell which attempt of the upstream run started the run: its run line has the mark `exact` and
  no mark `earlier attempt`.
- The command reads no run of another commit: a run name that names a run of another SHA gives the derived rule.
- `--jq`, `--template` and `--pr`. `--watch` shows the mark through `text.Write` with no change to
  `internal/cli/watch`. Of `--json`, this change touches only the word of the rule named in run name, and only when the
  JSON document is on main as the run starts.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- `internal/github/client.go:715-736`: `pipelineRun` maps each field of a run from the REST API onto `pipeline.Run`.
  Every run from GitHub goes through it: `Client.Runs`, `Client.NewestRunsIfChanged`, `Client.RunsInProgressIfChanged`,
  `Client.RunIfChanged` (through `runOfCommit`, `internal/github/run_of_commit.go`), and `ReadRunChange` for a
  `workflow_run` delivery (`internal/github/run_change.go`). It maps no `display_title`. go-github v93 gives
  `WorkflowRun.GetDisplayTitle`. Read a go-github payload only through its Get methods (learning "A reader of
  internal/github reads a go-github payload only through its Get methods").
- The fixtures of `internal/github/testdata` already hold `display_title`: `"Deploy after run 30433642"` for run
  30433650 in `runs_page_1.json`, `runs_of_the_repository.json` and `run_30433650.json`, and `"Add a retry to the payment
  client"` in the `workflow_run_*.json` payloads. So the full-struct tests change: runs `client_test.go:484-560`, newest
  runs, runs in progress and run if changed `client_test.go:1718-1800`, and `run_change_test.go:15-48` (learning "A new
  field of a run from the API goes in the full-struct runs test").
- The store keeps no run name (`internal/store/store.go:67-85`), so the tests of `internal/server` that read runs from
  the store do not change. `internal/poll` compares a run from GitHub only with a run from GitHub
  (`internal/poll/repository_poller.go:415`, `:430`), and its fake serves no `display_title`, so no test of
  `internal/poll` changes either.
- `internal/server/commits_view.go:26`: `runNameColumns` counts the columns of the workflow name in a run box (`:478`).
  Rename it to `workflowNameColumns`, so that "run name" names only the run name of a run.
- `internal/pipeline/pipeline.go`: `New` (`:18-53`) sorts the runs by `Run.CompareCreation` and calls `upstreamRun`
  (`:224-254`) for each run with the runs created before it, which keeps the tree free of loops. `upstreamRun` returns
  an index into those runs, the rule, and whether it found one. A run of an event in `otherRunEvents` at the top level
  goes to the other runs, with the runs under it. The rule values are `pipeline.Rule` (`internal/pipeline/run.go:9-14`);
  `Run.UpstreamNotFound` (`run.go:74-76`) is true for a `workflow_run` run with no rule. Every run that `New` gets has
  the SHA of the commit: the CLI reads them by `head_sha` and the board by the SHA of the commit.
- Name the new rule for what it does, not for its mark: `pipeline.NamedInRunName`, with the mark `exact` in
  `internal/cli/text` (learning "Name a pipeline value for its rule, not for the mark that shows it"). Plan no exported
  method of `Run` for the text `after run <id>`: only `New` reads it.
- `internal/pipeline/pipeline_test.go:47-210`: the scenarios of the upstream run are under `t.Run("new")` of
  `TestPipeline`; new scenarios go there too (learning "Scenarios of pipeline.New stay under t.Run(\"new\")").
- `internal/cli/text/text.go:57-83`: `runLine` adds `attempt N`, then `derived` for any rule, then `earlier attempt`,
  then `upstream run not found`, then the manual mark. `internal/cli/text` owns the marks (learning "internal/cli/text
  owns the marks that gh pipeline and the board share"). A run-line test of `TestWrite` compares `linesOfRuns` or the
  lines of the runs (learning "A job-line test of internal/cli/text compares linesOfRuns").
- `internal/cli/root_test.go:434-455` serves its own runs and jobs inline, and `:127-149` serves the workflow files of a
  chain. The fake answers 404 for a path with no answer, and the command then goes on. Another story changes
  `internal/cli/root_test.go` and `docs/cli.md` at the same time: add a group or a scenario, and change no shared
  fixture of `internal/cli/testdata`. That story adds `--json` with a JSON document in a new package
  `internal/cli/document`, which gives each `pipeline.Rule` a word: `derived` for ended last and `earlier attempt` for
  earlier attempt. When that package is on main as this run starts, the rule named in run name needs its word `exact`
  there too. The same story adds `Run.JobURL` at the end of `internal/pipeline/run.go`, and changes `newShownJobBox` of
  `internal/server/commits_view.go`; keep the changes of this run to other lines of both files.
- The display_title of a `workflow_run` run of a workflow with no `run-name` is the workflow name (checked live on
  github/docs on 2026-11-29), so a commit subject does not reach it.
- From `tasks/learnings.md`: run the suite through `mise exec -- task test:unit`; each test file starts with the `unit`
  build tag; a manual check uses `-R cli/cli`.
- Words: "run name" is the name that the `run-name` of a workflow gives one run, which the API gives as
  `display_title`. "Named in run name" is the rule of a link that the run name names, and "exact" is its mark. "Derived"
  is the mark of the rules ended last and earlier attempt.

## Tasks

### Task 1: Give each run the run name that GitHub gives it

**Behavior:** Each run that the client reads, and the run of a `workflow_run` delivery, has the run name that GitHub
gives as `display_title`.

**Acceptance Criteria:**
- [x] The runs of a commit, the newest runs, the runs in progress and one run by its ID each have the run name that
  GitHub gives; the full-struct tests give each run its run name from the fixtures.
- [x] The run of a `workflow_run` delivery with the action requested, and with the action completed, has its run name.
- [x] The constant of `internal/server` that counts the columns of the workflow name in a run box is named for the
  workflow name, so "run name" names only the run name of a run.
- [x] No test of `internal/server` or `internal/poll` changes.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the run name of a run.
- `internal/github/client.go` — the run name in the map of a run.
- `internal/github/client_test.go` — the run name in the full-struct tests of the runs.
- `internal/github/run_change_test.go` — the run name of the run of a delivery.
- `internal/server/commits_view.go` — the name of the constant of the columns of the workflow name.

**Patterns to Follow:**
- `internal/github/client.go:715-736`
- `internal/github/client_test.go:484-560`
- `internal/github/client_test.go:1718-1800`
- `internal/github/run_change_test.go:15-48`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `pipelineRun` at `internal/github/client.go:715-736` maps each field of a run, and the
full-struct tests at `internal/github/client_test.go:484-560` and `:1718-1800` compare every field.

**Blast radius:** low — the run of a delivery and of a poll gets the run name too; the store keeps none, and the poll
compares runs from GitHub only with runs from GitHub.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Link a workflow_run run to the run that its run name names

**Behavior:** `pipeline.New` puts a `workflow_run` run under the run that its run name names, with the rule named in
run name, before it tries the derived rule. When the run name names no run of the commit that GitHub created before the
run, the derived rule finds the upstream run as before.

**Acceptance Criteria:**
- [x] A `workflow_run` run whose run name is `Deploy after run <id>`, where `<id>` is the ID of a run of the commit that
  GitHub created before it, goes under that run with the rule named in run name. This holds also when another candidate
  ended later, at or before GitHub created the run, so that the derived rule picks the other candidate.
- [x] The named run is the upstream run whatever its status, for example while a re-run of it is in progress. It is the
  upstream run also when its workflow is not an upstream workflow of the run, and when the run has no upstream workflows
  because its workflow file is not at the commit.
- [x] The run name gives the ID from the lower-case text `after run `, then digits, anywhere in the name, up to the
  first character that is not a digit; when the name holds the text twice, the first counts. `after run` with no
  digits, the text in another case, and digits that do not fit an int64 name no run.
- [x] A run name that names a run that is not a run of the commit, the run itself, or a run that GitHub created after
  the run, gives the upstream run of the derived rule, with the rule ended last or earlier attempt, or no upstream run.
- [x] A run with another event whose run name holds `after run <id>`, for example a `workflow_dispatch` run, gets no
  upstream run.
- [x] A run whose run name names an other run on the SHA stays under it, in the other runs.
- [x] The scenarios of the derived rule under `t.Run("new")` pass unchanged: a run name with no `after run <id>` gives
  the same tree and the same rules as before.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the rule named in run name.
- `internal/pipeline/pipeline.go` — the upstream run that the run name names, before the derived rule.
- `internal/pipeline/pipeline_test.go` — the scenarios of the run name under `t.Run("new")`.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:224-254`
- `internal/pipeline/pipeline.go:18-53`
- `internal/pipeline/pipeline_test.go:47-210`
- `internal/pipeline/run.go:9-14`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `upstreamRun` at `internal/pipeline/pipeline.go:224-254` picks the upstream run from the runs
created before the run; the variation is a run picked by an ID that the run name gives, before the candidates, with no
check of its status or its workflow.

**Blast radius:** low — the tree of runs that `gh pipeline` prints and that the board builds; the board gets no run name
from its store, so its tree does not change.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Mark the run line of a link that the run name names as exact

**Behavior:** `gh pipeline` prints the mark `exact` on the run line of a run whose run name names its upstream run,
where a link of the derived rule prints `derived`.

**Acceptance Criteria:**
- [x] A run with the rule named in run name has the mark `exact` after its attempt number, and no mark `derived` or
  `earlier attempt`.
- [x] The run lines of the rules ended last and earlier attempt, and of a run with no upstream run, keep their marks.
- [x] `gh pipeline` on a commit whose runs GitHub gives with a `display_title` prints a Deploy run under the CI run that
  its run name names, with the mark `exact`, where the derived rule picks another upstream run that ended later. The
  test serves its own runs, jobs and workflow files, and changes no shared fixture of `internal/cli/testdata`.
- [x] Only when main holds `internal/cli/document/document.go` as this run starts: the JSON document of `--json` gives
  the rule named in run name the word `exact`, with a case in `internal/cli/document/document_test.go`. Else the JSON
  document is not part of this task.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the mark `exact` on the run line.
- `internal/cli/text/text_test.go` — the run line of an exact link.
- `internal/cli/root_test.go` — `gh pipeline` with a run name that names the upstream run.
- `internal/cli/document/document.go` and `document_test.go` — the word `exact` of the rule, only when the files are on
  main as this run starts.

**Patterns to Follow:**
- `internal/cli/text/text.go:57-83`
- `internal/cli/text/text_test.go:175-215`
- `internal/cli/root_test.go:434-455`
- `internal/cli/root_test.go:127-149`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `runLine` at `internal/cli/text/text.go:57-83` adds a mark for each rule, and
`internal/cli/root_test.go:434-455` serves the runs of one test inline.

**Blast radius:** low — output for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Tell in docs/cli.md how a run name makes the link to the upstream run exact

**Behavior:** `docs/cli.md` shows a `run-name` that names the upstream run, for a workflow that starts on
`workflow_run` and on `workflow_dispatch`, and tells when the command marks a link `exact`. `docs/design.md` gives the
rule.

**Acceptance Criteria:**
- [ ] "The Upstream Run" of `docs/cli.md` shows a workflow that starts on `workflow_run` and on `workflow_dispatch`,
  with the `run-name` of `docs/design.md:136-142`. It tells that a `workflow_run` run then gets the run name
  `Deploy after run <id>` with the ID of its upstream run, that a `workflow_dispatch` run gets `Deploy` and stays a
  manual run, and that GitHub shows the run name in its list of runs.
- [ ] The rule in `docs/cli.md` gives the run name first: the lower-case text `after run <id>`, the first one in the
  name, and a run of the commit that GitHub created before the run, whatever its status and its workflow. Then it gives
  the steps of the derived rule. An example of the output shows a run with the mark `exact`.
- [ ] The bullet of the mark `derived` in "The Pipeline of a Commit" says that a run under another run has the mark
  `derived`, or `exact` when its run name names its upstream run.
- [ ] The bullet about a run that a run of another commit started says that a run name that names a run of another
  commit gives the derived rule. The sentence "The command does not read that text yet." is not in the file.
- [ ] In `docs/design.md`, the row "Run to run" of "How gh-pipeline Finds Each Link" names the rule of the run name, and
  "The Upstream Run" gives that rule before the steps of the derived rule, with the cases that give the derived rule.
- [ ] Only when `docs/cli.md` has a section of the JSON document as this run starts: its list of the words of the rule
  holds `exact`, for a link whose upstream run the run name names.

**Affected Files/Modules:**
- `docs/cli.md` — "The Pipeline of a Commit", "The Upstream Run", and the words of the rule in the section of the JSON
  document when it is there.
- `docs/design.md` — "How gh-pipeline Finds Each Link" and "The Upstream Run".

**Patterns to Follow:**
- `docs/cli.md:161-223`
- `docs/design.md:112-143`
- `docs/design.md:61-79`

**Testable:** No — documentation only.

**Certainty:** high — "The Upstream Run" of `docs/cli.md:161-223` gives the form of the rule, of an example of the
output and of the notes under it.

**Blast radius:** low — documentation; the text `after run <id>` that it tells workflow maintainers to put in their
workflow files is the form that the story gives.

**Verification:** manual check: the example output matches the form of the run lines of `TestWrite` in
`internal/cli/text/text_test.go`, apart from the SHAs, names and times, and the `run-name` is the one of
`docs/design.md`.

**Depends on:** Task 3

## Summary

- 4 tasks.
- Order: the run name from GitHub first (task 1), with the full-struct tests that it changes; then the rule in
  `internal/pipeline` (task 2); then the mark of the CLI and the command test (task 3); then the docs (task 4).
- Story acceptance criteria covered: the exact link with the mark `exact` (tasks 1 to 3), the derived rule for a run of
  another SHA (task 2), the `run-name` in `docs/cli.md` (task 4), and the same result for a run name with no
  `after run <id>` (task 2: the derived scenarios stay as they are).
- The four tasks are the whole behaviour: one field from GitHub, one rule, one mark and its docs.
