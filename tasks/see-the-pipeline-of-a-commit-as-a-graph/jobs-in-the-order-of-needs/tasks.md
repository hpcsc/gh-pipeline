## Contents
1. Task 1: Find the YAML key, the needs and the matrix values of a job from its name
2. Task 2: Put the jobs of a run in columns by their needs, with one box for the jobs of one YAML key
3. Task 3: Show the jobs of each run by their needs on the graph of a commit
4. Task 4: Zoom the graph in and out, and scroll a large graph
5. Task 5: Document the YAML key of a job and the zoom of the graph

## Story Reference

From US-008, "See the pipeline of a commit as a graph", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-008`).

`internal/workflow` reads the jobs of a workflow file with their `needs`, and finds the YAML key of a job from the
name that the API gives it, with the rule of "The YAML Key of a Job" in `docs/design.md`. The wildcards of that rule
give the matrix values of the job. The page of a commit gives each job its YAML key, its `needs` and its matrix values
from the stored workflow file of its run. In each box of a run, the graph then puts the jobs in columns in the order
of `needs`, with a line for each `needs`, and the jobs of one YAML key, for example the jobs of one matrix, share one
box with the number of jobs and the status of each. The viewer can zoom the graph in and out, and scroll a large
graph; the graph opens fitted to the width of the page.

Story acceptance criteria that this change covers:
- Each run is a box, with its jobs in columns in the order of `needs`, and a line for each `needs`. The jobs of one
  matrix share one box, with the number of jobs and the status of each. (The start point and the box of each run are
  not part of this change.)
- The graph fits the width of the page. The viewer can zoom in and out, and scroll a large graph.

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
- The graph shows no YAML key, no list of `needs`, no label "no YAML key found", and no switch "Show how links are
  found". The YAML key only places the jobs.
- The environment of a job, and the input of a reusable workflow that names it. The workflow file of a reusable
  workflow is not read.
- `gh pipeline` prints its jobs as before: the YAML key of a job is not used by the CLI.
- No panel of details for a selected job, and no timeline.
- The zoom has no script: no zoom with the wheel of a mouse or with a pinch, and the zoom is not kept from one page to
  the next. The content security policy of the server does not change.

**Deferred:**
- None.

## Codebase Context

- `internal/workflow/workflow.go:13-30`: `Parse` reads a workflow file with actionlint and gives its upstream
  workflows; its tests are `internal/workflow/workflow_test.go:12-79`. `github.WorkflowFiles`
  (`internal/github/workflow_file.go`) is a map of the workflow files of a commit by path, and its
  `GiveUpstreamWorkflows(runs)` parses the file of each run. actionlint gives the jobs of a file with their
  keys, names, `needs`, `strategy.matrix` and `uses`.
- `docs/design.md:71-86` is the rule of the YAML key of a job: the name of a job or its key, each `${{ … }}` as a
  wildcard, ` / ` and a wildcard for a job that calls a reusable workflow (and the name alone when GitHub skips it),
  the first job in the order of the file that matches the full name, and the wildcards as the matrix values; a skipped
  matrix job keeps its raw name. `docs/cli.md:113-119` shows a job of a matrix with no `name`, `analyze (go)`: GitHub
  names it with its key and its values in brackets.
- `internal/pipeline/job.go:5-12`: a job has an ID, a name, a status, a conclusion and its times. The store keeps the
  jobs of each run in the order that GitHub gives them, and the workflow file of each run by its path and SHA; the page
  of a commit reads the files of the runs of a commit from the store and parses them for the upstream workflows.
- `internal/layout/graph.go` places the start points, a box for each run in the column of its depth, the bands, and
  the jobs of each run one under another in its box: `Graph` has `RunBoxes`, and `RunBox` has `JobBoxes`. The page of a commit draws it as SVG from `internal/server/commits_view.go`
  and `internal/server/templates/commits.html`, with a link on each run and job, and fits it to the width of the page.
- The prototype groups the jobs of a run by YAML key and places them by the depth of their `needs`
  (`docs/prototype/board.html:572-602`, `:633-640`), draws a box of a matrix with its jobs and a line for each `needs`
  (`:823-927`), finds the matrix values from a name (`:546-554`), and zooms with a script (`:785-809`, the frame of
  the graph at `:135`).
- `internal/server/server.go:25`: the content security policy has no script source and allows inline styles, so the
  zoom works with no script.
- `tasks/learnings.md`: the GitHub cases of a derived link are criteria; a value of `internal/pipeline` is named for
  its rule; Go commands run through `mise exec`.
- Words: the "YAML key" of a job is its key under `jobs:` in the workflow file. The "matrix values" of a job are the
  values that the wildcards of its name take. A "column" in a box of a run holds the jobs of one depth of `needs`.

## Tasks

### Task 1: Find the YAML key, the needs and the matrix values of a job from its name

**Behavior:** `Parse` gives the jobs of a workflow file in the order of the file, each with its YAML key, its name and
its `needs`. The workflow finds the YAML key of a job from the name that GitHub gives the job, with the rule of
`docs/design.md:71-86`, and gives the matrix values that the wildcards of the name take.

**Acceptance Criteria:**
- [x] `Parse` gives the jobs of the file in the order of the file, each with its key and its `needs`, whether `needs`
  is one key or a list.
- [x] The name of a job is its `name` with each `${{ … }}` taken out, or its key when the job has no `name` or the
  name holds only expressions.
- [x] A name matches the pattern of a job: its `name`, or its key when it has no `name`, with each `${{ … }}` as a
  wildcard. The first job in the order of the file whose pattern matches the full name gives the key.
- [x] A job that calls a reusable workflow also matches its name, ` / ` and any name, and its name alone, which GitHub
  gives it when it skips the job.
- [x] A job with a matrix whose name has no `${{ … }}` also matches its name, or its key, followed by a space and its
  values in brackets, as GitHub names it, for example `analyze (go)`.
- [x] The wildcards give the matrix values of the job in order; the wildcard after ` / ` is not a matrix value.
- [x] The raw name of a skipped matrix job, for example `Deploy ${{ matrix.service }} to production`, matches its job
  and gives no matrix value.
- [x] Each character of a name other than a wildcard matches only itself, also a dot, a bracket, a star, a plus or a
  question mark.
- [x] A name that matches no job gives no key.

**Affected Files/Modules:**
- `internal/workflow/workflow.go`
- `internal/workflow/workflow_test.go`

**Patterns to Follow:**
- `internal/workflow/workflow.go:13-30`
- `internal/workflow/workflow_test.go:12-79`
- `docs/prototype/board.html:546-554`
- `docs/design.md:71-86`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — the rule of `docs/design.md:71-86` is new to the repository, and the names that GitHub gives the
jobs of a matrix and of a reusable workflow are not checked live here beyond `analyze (go)`.

**Blast radius:** low — a derived place of a job on a page.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Put the jobs of a run in columns by their needs, with one box for the jobs of one YAML key

**Behavior:** Each job of a run can carry its YAML key, the name of its YAML job, its `needs` and its matrix values.
The layout gives one box for each YAML key of a run, with every job of that key, puts each box in the column of its
depth of `needs`, and draws a line from each box that a box needs to that box. A box of more than one job holds a
place for the status icon of each job.

**Acceptance Criteria:**
- [x] The jobs of a run with the same YAML key share one box, in the order of the run.
- [x] A box whose jobs need no job of the run is in the first column; any other box is one column to the right of the
  deepest box that it needs. A `needs` that names a key with no job in the run counts for nothing.
- [x] A line goes from each box that a box needs to that box.
- [x] A job with no YAML key has a box of its own in the first column, with no line.
- [x] The boxes of one column follow the order of their first jobs in the run, and no two boxes stand over each
  other.
- [x] A box of more than one job holds the icon of each job in rows, in the order of the run, and is tall enough for
  its rows.
- [x] The box of a run is wide and tall enough for its columns, and the runs and bands of the graph make room for it.
- [x] `needs` that name each other in a loop do not stop the layout.

**Affected Files/Modules:**
- `internal/pipeline/job.go` — the YAML key, the name of the YAML job, the needs and the matrix values of a job.
- `internal/layout/graph.go`
- `internal/layout/graph_test.go`

**Patterns to Follow:**
- `docs/prototype/board.html:572-602`
- `docs/prototype/board.html:633-640`
- `internal/pipeline/job.go:5-12`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype groups the jobs by key and gives the columns by depth
(`docs/prototype/board.html:572-602`); the variation is the boxes of jobs inside the boxes of runs of the Go layout.

**Blast radius:** low — places on a drawing.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Show the jobs of each run by their needs on the graph of a commit

**Behavior:** The page of a commit gives each job of each run its YAML key, its `needs` and its matrix values from the
stored workflow file of its run, with `github.WorkflowFiles.GiveYAMLJobs`, and draws each box of jobs in its column, with a line for each `needs`. A box with
more than one job shows the number of jobs and the status of each.

**Acceptance Criteria:**
- [x] The page gives each job the YAML key, the `needs` and the matrix values that the stored workflow file of its run
  gives its name.
- [x] The graph draws each box of jobs in its column, with a line for each `needs`.
- [x] A box with one job shows its status icon, its name and its run time, and links to the page of the job on GitHub.
- [x] A box with more than one job shows the name of its YAML job, the number of its jobs and a status icon for each
  job; each icon links to the page of its job on GitHub, with the name of the job and its matrix values as its text.
- [x] A run whose workflow file the store does not hold, or whose file is not YAML, shows each of its jobs in a box of
  its own in the first column.
- [x] Each text from GitHub and from a workflow file shows as text, never as markup.

**Affected Files/Modules:**
- `internal/github/workflow_file.go` — `WorkflowFiles.GiveYAMLJobs`, beside `GiveUpstreamWorkflows`.
- `internal/github/workflow_file_test.go`
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `internal/github/workflow_file.go`
- `docs/prototype/board.html:823-927`
- `docs/prototype/board.html:546-554`
- `task:1`
- `task:2`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype draws the boxes of a matrix and the lines of `needs`
(`docs/prototype/board.html:823-927`); the variation is SVG that `html/template` writes from the places of the Go
layout.

**Blast radius:** low — the page keeps its rule of who can open it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Zoom the graph in and out, and scroll a large graph

**Behavior:** The graph opens fitted to the width of the page. Controls above it set the zoom to fit, or to a step of
the natural size of the graph; a graph larger than its frame scrolls in its frame. The controls work with no script.

**Acceptance Criteria:**
- [x] The graph opens fitted to the width of the page: a wider graph shrinks to it, and a narrower one keeps its size.
- [x] The controls set the zoom to fit, or to 50 %, 75 %, 100 %, 150 % or 200 % of the natural size, and show which
  zoom is on.
- [x] A graph larger than its frame scrolls in both directions inside the frame, and the page around it does not move.
- [x] Every link of the graph works at every zoom.
- [x] The page has no script, and the content security policy of the server does not change.

**Affected Files/Modules:**
- `internal/server/templates/commits.html`
- `internal/server/commits_view_test.go`

**Patterns to Follow:**
- `docs/prototype/board.html:785-809`
- `docs/prototype/board.html:135`
- `internal/server/server.go:25`

**Testable:** Yes — the tests check the controls and the policy in the page; a check in a browser confirms the zoom.

**Certainty:** medium — the prototype sets the zoom with a script (`docs/prototype/board.html:785-809`); the variation
is controls with no script, because the content security policy of the server allows none.

**Blast radius:** low — the look of a page.

**Verification:** `mise exec -- task test:unit` passes, and the zoom works in a browser on a graph wider than the page.

**Depends on:** Task 3

### Task 5: Document the YAML key of a job and the zoom of the graph

**Behavior:** `docs/design.md` gives the rule of the YAML key with the names that GitHub gives the jobs of a matrix,
and says that the zoom of the graph needs no script. `docs/server.md` tells how the page of a commit places the jobs
and how the viewer zooms.

**Acceptance Criteria:**
- [ ] "The YAML Key of a Job" in `docs/design.md` tells the name of a job of a matrix whose name has no `${{ … }}`.
- [ ] "The Board" in `docs/design.md` no longer says that a script does the zoom of the graph.
- [ ] The section of the page of a commit in `docs/server.md` tells the columns of `needs`, the box of the jobs of one
  YAML key, a run whose workflow file the store does not hold, and the zoom.

**Affected Files/Modules:**
- `docs/design.md`
- `docs/server.md`

**Patterns to Follow:**
- `docs/design.md:71-86`
- `docs/design.md:285-310`

**Testable:** No — documentation.

**Certainty:** high — `docs/design.md:71-86` already tells the rule in the same form.

**Blast radius:** low — documentation.

**Verification:** Read both documents against the behaviour of Tasks 1–4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The rule of the YAML key (Task 1) and the layout of the jobs (Task 2) have no I/O and no order between
  them. The page joins them (Task 3), then gets its zoom (Task 4), and the documentation closes it (Task 5).
- Story criteria covered: the jobs of each run in columns in the order of `needs`, a line for each `needs`, one box
  for the jobs of a matrix with the number and the status of each; the fit of the graph to the page, its zoom and its
  scroll.
- Task 1 is `low` certainty: the rule is new here, and GitHub's names of the jobs of a matrix and of a reusable
  workflow are not checked live. No task is `high` blast radius.
