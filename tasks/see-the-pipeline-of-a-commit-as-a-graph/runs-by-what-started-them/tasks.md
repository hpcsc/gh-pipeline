## Contents
1. Task 1: Give the workflow path of each run, and read a workflow file at a commit with its SHA
2. Task 2: Keep the workflow file of each run by its path and SHA
3. Task 3: Read the workflow file of each run in the backfill
4. Task 4: Place each run by what started it
5. Task 5: Show each run by what started it on the graph of a commit
6. Task 6: Document the workflow files and the place of each run

## Story Reference

From US-008, "See the pipeline of a commit as a graph", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-008`).

The backfill reads the workflow file of each run that it keeps, and the store keeps each file once, by its
repository, path and SHA. The page of a commit reads the upstream workflows of each `workflow_run` run from the stored
file of its run, so `pipeline.New` finds its upstream run as `gh pipeline` does. The graph then puts a `workflow_run`
run to the right of its upstream run, with a dashed line between them. A `workflow_run` run with no upstream run on
the commit starts from the start point of the commit, with the label "upstream run not found". Each manual run starts
from its own start point, with the person who started it. The runs that have the SHA but that the commit did not
start show in a list under the graph, each with a link to GitHub.

Story acceptance criteria that this change covers:
- A `workflow_run` run shows to the right of its upstream run, with a dashed line between them.
- A manual run starts from its own start point, with the person who started it. Runs that have the SHA but that the
  commit did not start show in a list under the graph.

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
- The rule of the upstream run does not change: the board uses `pipeline.New` with its known limits, as `docs/cli.md`
  tells them. No exact link from the run name.
- A line shows no rule: no mark "derived" or "earlier attempt" on a line, no wait between two runs, and no switch
  "Show how links are found".
- The jobs of a run stand one under another, as before: the stored workflow files give no column of `needs` and no
  box of a matrix.
- The workflow file of a reusable workflow that a job calls is not read.
- The store keeps the raw workflow file and no parsed form of it; the page parses the files of a commit each time.
- A run keeps the workflow file that the backfill read at its commit; the file is not read again.
- The page does not change while it is open. It has no script, and the content security policy of the server does
  not change.

**Deferred:**
- None.

## Codebase Context

- `internal/github/client.go`: `Runs` (`:85-126`) reads the runs of a SHA with their jobs, and for each `workflow_run`
  run reads its workflow file once per path (`:109-120`) through `upstreamWorkflows` (`:128-151`), which reads the
  file at the commit with the contents endpoint and gives no file for a 404, a directory, a file over 1 MB or a file
  that is not YAML. `run` (`:173-193`) maps a run; the answer holds `path`
  (`internal/github/testdata/runs_page_1.json`). `workflow.Parse` (`internal/workflow/workflow.go:13-30`) gives the
  upstream workflows of a file.
- `internal/store/store.go`: `KeepCommit` (`:209-225`, statements `:408-430`) keeps a commit of the default branch
  with its runs and jobs in one step, and `KeepOpenPullRequest` keeps an open pull request with its head commit and runs
  in the same way; `Runs` (`:248-260`) gives the runs of a commit without upstream workflows. The store records the
  version of its tables and, at open, rebuilds the tables of the backfill of an older version. `docs/design.md:268`
  plans the table `workflows` with the key repository, path and SHA of the file.
- `internal/server/backfiller.go:65-94` reads and keeps each commit and each open pull request in one step; its tests
  use `answerRuns` of the fake GitHub (`internal/server/setup_test.go:888-911`), which gives a run no path.
- `internal/pipeline`: `New` (`pipeline.go:17-55`) links each `workflow_run` run with its upstream workflows under its
  upstream run (`Downstream`) with the rule `EndedLast` or `EarlierAttempt`, and puts the other runs apart
  (`OtherRuns`). `Run.Manual` (`run.go:52-54`), `Run.Actor` and `Run.UpstreamNotFound` (`:56-58`) are as `gh pipeline`
  shows them (`internal/cli/text/text.go:55-84`, `:29-35`).
- `internal/layout` places the start point of the commit and a box for each run in one column, with a line from the
  start point to each run. The page of a commit draws it as SVG in `internal/server/templates/commits.html`, from
  `internal/server/commits_view.go`.
- `docs/design.md:300-307`: each start point gets its own band (the commit, and each manual run), the depth of a run
  gives its column, and a line from an upstream run is dashed. `docs/design.md:99-100`: a run with no upstream run
  starts at the start of the graph with the label "upstream run not found". The prototype places bands and columns
  (`docs/prototype/board.html:633-680`) and lists the other runs (`:1015-1020`).
- Decisions of `tasks/show-which-run-started-which/decisions.md` (entries 2, 3, 5) and `docs/cli.md:74-130` give the
  known limits of the rule of the upstream run.
- `tasks/learnings.md`: a new field of a run from the API goes in the full-struct runs test of
  `internal/github/client_test.go` with values in its fixtures; each branch of the client has a test in its own
  package; the list of other runs is the story's list, not every event that GitHub runs on the default branch; Go
  commands run through `mise exec`.
- Words: the "workflow file" of a run is the YAML file at its `path`, at its commit; the "SHA of a file" is the SHA
  that the contents endpoint gives the file. A "band" is a start point with the runs that start from it.

## Tasks

### Task 1: Give the workflow path of each run, and read a workflow file at a commit with its SHA

**Behavior:** Each run that the client reads carries the path of its workflow file. The client reads the workflow
file of a path at a commit and gives it with its SHA and its content.

**Acceptance Criteria:**
- [x] Each run carries the path of its workflow file as GitHub gives it.
- [x] The client gives the workflow file of a path at a commit, with the SHA of the file and its content.
- [x] A path that is not at the commit, a path that names a directory, and a file over 1 MB whose content the contents
  endpoint does not give, give no file and no error.
- [x] A refusal for the rate limit tells when the limit resets. Any other refusal gives the error of the other reads
  of the client.
- [x] `gh pipeline` still finds the upstream run of each `workflow_run` run, and reads each workflow file of a commit
  once.

**Affected Files/Modules:**
- `internal/github/client.go` — the path of a run, and the read of a workflow file with its type.
- `internal/github/client_test.go`
- `internal/github/testdata/`
- `internal/pipeline/run.go` — the workflow path of a run.

**Patterns to Follow:**
- `internal/github/client.go:128-151`
- `internal/github/client.go:173-193`
- `internal/github/client_test.go:401-531`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/client.go:128-151` reads a workflow file at a commit with the same refusals.

**Blast radius:** low — a read of one repository.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the workflow file of each run by its path and SHA

**Behavior:** The store keeps a commit, or the head commit of an open pull request, with its runs and the workflow
files of those runs in one step. It keeps each file once for its repository, path and SHA, and gives the workflow
files of the runs of a commit by path.

**Acceptance Criteria:**
- [x] The store keeps each run with the path of its workflow file, and gives it back with it.
- [x] The store keeps the workflow files of the runs of a commit in the same step as the commit, for a commit of the
  default branch and for the head commit of an open pull request.
- [x] A file with the same repository, path and SHA is kept once, also when many commits and runs have it.
- [x] The store gives the workflow files of the runs of a commit by path; a run whose file the backfill did not get
  has none.
- [x] A repository that leaves the store takes its workflow files with it, and the files of one repository are not
  those of another.
- [x] The version of the tables goes up: a store of the earlier version opens with no workflow file, its
  installations, repositories and deliveries as they were, and every repository among the repositories to backfill.
- [x] A refusal of the store keeps nothing of the commit.

**Affected Files/Modules:**
- `internal/store/store.go` — the table of workflow files, the path of a run, the keeps and the read of the files.
- `internal/store/store_test.go`

**Patterns to Follow:**
- `internal/store/store.go:209-225`
- `internal/store/store.go:408-430`
- `internal/store/store_test.go:395-512`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/store/store.go:408-430` keeps rows with a commit in one step; the variation is a row
that many commits and runs share, by the SHA of the file.

**Blast radius:** low — a new table whose rows the backfill reads again; the rebuild of an older store is the one the
store already has.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Read the workflow file of each run in the backfill

**Behavior:** For each commit and each head commit of an open pull request that it keeps, the backfill reads the
workflow file of each path of its runs once, and keeps the files with the commit.

**Acceptance Criteria:**
- [x] For each commit that it keeps, the backfill reads the workflow file of each path of the runs of that commit at
  that commit, and keeps the files with the commit and its runs.
- [x] Two runs of a commit with the same path cost one read of the file.
- [x] A file that GitHub does not give leaves its runs with no file, and the backfill goes on.
- [x] A refusal of GitHub while the backfill reads a file stops the backfill of that repository as other refusals
  do, and what it kept stays.
- [x] The backfill reads no file for a run that it does not keep, because GitHub created it before the days to keep
  runs.

**Affected Files/Modules:**
- `internal/server/backfiller.go`
- `internal/server/backfiller_test.go`
- `internal/server/setup_test.go` — the path of a run, and the answer of a workflow file, in the fake GitHub.

**Patterns to Follow:**
- `internal/server/backfiller.go:65-94`
- `internal/server/backfiller_test.go:36-56`
- `internal/server/setup_test.go:888-911`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/backfiller.go:79-93` reads and keeps each commit with its runs in one step.

**Blast radius:** low — reads of the repositories of the installation.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Place each run by what started it

**Behavior:** The layout puts each downstream run in the column to the right of its upstream run, with a dashed line
from it, and gives each manual run its own start point and band. The runs that a manual run started stay in its band.

**Acceptance Criteria:**
- [x] A downstream run stands in the column to the right of its upstream run, not above it, with a dashed line from
  its upstream run; a chain three runs deep takes three columns.
- [x] Each manual run at the top level of the pipeline has a start point of its own, which carries the run, below the
  band of the commit, with a solid line to its box; the runs downstream of it stay in its band.
- [x] A band holds its start point and its runs, and no two bands stand over each other; a wide band of a manual run
  does not push the runs of the commit to the right.
- [x] A run at the top level that is not manual, for example a `workflow_run` run with no upstream run on the commit,
  starts from the start point of the commit.
- [x] The other runs on the SHA get no box, and neither do the runs downstream of them.

**Affected Files/Modules:**
- `internal/layout/graph.go`
- `internal/layout/graph_test.go`

**Patterns to Follow:**
- `docs/prototype/board.html:633-680`
- `docs/prototype/board.html:604-629`
- `internal/pipeline/pipeline.go:17-55`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype places bands and columns by depth (`docs/prototype/board.html:633-680`); the
variation is one band for each manual run, where the prototype has one band for all of them.

**Blast radius:** low — places on a drawing.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 5: Show each run by what started it on the graph of a commit

**Behavior:** The page of a commit gives each `workflow_run` run the upstream workflows of its stored workflow file,
so the pipeline links it under its upstream run, and draws the graph with dashed lines, the start point of each manual
run with its person, and the label "upstream run not found". Under the graph, it lists the other runs on the SHA.

**Acceptance Criteria:**
- [x] The page reads the upstream workflows of each `workflow_run` run from the stored workflow file of its run, and
  the pipeline links the same runs that `gh pipeline` links for the same runs and files.
- [x] A dashed line goes from each upstream run to its downstream run; the line from a start point is solid.
- [x] A `workflow_run` run with no upstream run on the commit starts from the start point of the commit, with the
  label "upstream run not found".
- [x] The start point of a manual run says that a person started the run, with the login of that person.
- [x] Under the graph, the list "Other runs on this SHA" shows each other run and each run downstream of one, with its
  status icon, its workflow name, its event and a link to the run on GitHub. A commit with no other run shows no
  list.
- [x] The status icons of a row in the list of commits count each run of the pipeline, downstream runs included, and
  no other run.
- [x] A stored workflow file that is not YAML gives its runs no upstream workflows, and the page still shows.

**Affected Files/Modules:**
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `internal/github/client.go:109-120`
- `internal/cli/text/text.go:29-35`
- `docs/prototype/board.html:823-927`
- `docs/prototype/board.html:1015-1020`
- `task:2`
- `task:4`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:109-120` gives runs their upstream workflows from a parsed file and
`internal/cli/text/text.go:29-35` lists the other runs; the variation is the files of the store at the time of a page.

**Blast radius:** low — the page keeps its rule of who can open it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2, Task 4

### Task 6: Document the workflow files and the place of each run

**Behavior:** `docs/server.md` tells that the backfill reads and keeps the workflow file of each run, what that costs,
and how the graph places each run; it points to the limits of the rule of the upstream run.

**Acceptance Criteria:**
- [ ] The table of the store lists the workflow files and the path of a run, and no sentence still says that the
  store keeps no workflow file.
- [ ] The table of calls of the backfill counts one read for each workflow path of the runs of each kept commit, with
  a worked example.
- [ ] The section of the page of a commit tells the dashed line, the label "upstream run not found", the start point
  of a manual run and the list of other runs, and links to the limits of the rule in `docs/cli.md`.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:183-211`
- `docs/server.md:420-439`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:420-439` counts the calls of the backfill in the same way.

**Blast radius:** low — documentation.

**Verification:** Read `docs/server.md` against the behaviour of Tasks 1–5.

**Depends on:** Task 3, Task 5

## Summary

- 6 tasks. The data runs from the read (Task 1) through the store (Task 2) to the backfill (Task 3). The layout
  (Task 4) has no I/O and needs none of it. The page (Task 5) joins both, and the documentation closes it (Task 6).
- Story criteria covered: a `workflow_run` run to the right of its upstream run with a dashed line; a manual run from
  its own start point with its person; the other runs on the SHA in a list under the graph.
- No task is `high` blast radius or `low` certainty.
