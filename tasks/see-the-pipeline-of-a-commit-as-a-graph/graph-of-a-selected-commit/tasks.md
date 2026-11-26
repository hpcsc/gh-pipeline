## Contents
1. Task 1: Give the state of a run and of a job, and the overall state, the counts and the duration of a pipeline
2. Task 2: Place the start point of a commit and a box for each run with its jobs
3. Task 3: Show a selected commit with its header
4. Task 4: Draw the graph of the selected commit, with a link to GitHub on each run and job
5. Task 5: Document the page of a commit

## Story Reference

From US-008, "See the pipeline of a commit as a graph", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-008`).

Each row of the page of a repository opens its commit at `/repositories/{owner}/{name}/commits/{sha}`, and the page of
a repository opens with its newest push selected. A selected commit shows a header: its SHA, subject and author, the
pull request that it belongs to, the overall status of its pipeline, the number of runs and jobs, and the time from
the first queued run to the last job. Under the header, the server draws the graph of the pipeline: the start point
(the push or the pull request) with a line to a box for each run, and the jobs of each run in its box. Each run and
each job links to its page on GitHub. A new package, `internal/layout`, gives each start point, box and line its
place, with no I/O, so that a later page can draw the same graph again.

Story acceptance criteria that this change covers:
- A selected commit shows its SHA, subject, author, pull request, overall status, and number of runs and jobs. It also
  shows the time from the first queued run to the last job.
- The graph starts at the push or the pull request. Each run that it started is a box, with its jobs. (The columns
  in the order of `needs`, the lines of `needs` and the boxes of a matrix are not here.)
- Each run and each job links to its page on GitHub, where the logs are.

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
- Every run of the pipeline starts from the start point of the commit, in one column: no run stands to the right of
  another, no line is dashed, and no manual run has a start point of its own.
- The jobs of a run stand one under another in the order of the run, each in a box of its own: no column of `needs`,
  no line between jobs, and no box shared by the jobs of a matrix.
- The other runs on the SHA show nowhere on the page.
- No zoom control: the graph only fits the width of the page.
- No panel of details for a selected run or job, no switch "Show how links are found", no timeline, and no
  environment of a deploy job.
- The page does not change while it is open, and times show in UTC.
- The page has no script. The content security policy of the server does not change.

**Deferred:**
- None.

## Codebase Context

- The page of a repository is `commitsView` in `internal/server/commits_view.go` with
  `internal/server/templates/commits.html`. It opens only for a repository in the viewer's list from GitHub, reads the
  data of the repository from the store by its ID, and lists the pushes and the open pull requests, each row with a
  status icon for each run. `Server.ServeHTTP` (`internal/server/server.go:158-171`) gives every page the content
  security policy (no script source), no referrer and `no-store`; the routes are in `server.New` (`:100-112`).
- `internal/store/store.go`: `Commits` gives the commits of the default branch with their author, time and parents;
  `Runs` (`:248-260`) gives the runs of a commit with their jobs, the last attempt of each run, and the address of
  each run on GitHub (`URL`); `PullRequests` gives the open pull requests with their head commits and the merged ones
  with their merge commits. The store keeps no address of a job: the page of a job on GitHub is the address of its run
  with `/job/` and the ID of the job.
- `internal/pipeline`: `New` (`pipeline.go:17-55`) gives the runs of the commit, each with its downstream runs, and
  the other runs on the SHA apart. `Run.RunTime` (`run.go:33-42`) and `Job.RunTime` (`job.go:14-23`) give the run time
  while a run works; `pipeline_test.go:13-40` shows the tests, one umbrella with a group for each operation.
- `docs/design.md:285-310` describes the board and `internal/layout` (`:28`): no I/O, plain values in and out. The
  prototype draws the header (`docs/prototype/board.html:723-783`), the overall state (`:499-507`), the layout of the
  boxes (`:633-680`) and the graph (`:823-927`).
- `internal/server/server_test.go:313-387` checks that each page with no sign-in goes to /signin and that a signed-in
  page asks for `no-store`.
- `tasks/learnings.md`: a value of `internal/pipeline` is named for its rule, not for the mark that shows it; the
  scenarios of an operation of `pipeline.Pipeline` stay in one group of the umbrella; a page with private data is
  tested over the requests that a browser makes; Go commands run through `mise exec`.
- Words: the "start point" is where the graph starts: the push or the pull request. A "box" is the place of a run, or
  of a job inside a run. A "line" joins a start point to a box. The "overall state" is the state of the whole
  pipeline: queued, in progress, or the conclusion of its runs. The "state" of a run or a job comes from its status
  and conclusion on GitHub.

## Tasks

### Task 1: Give the state of a run and of a job, and the overall state, the counts and the duration of a pipeline

**Behavior:** `pipeline.State` is the state of a run or of a job: queued, in progress, success, failure, cancelled or
skipped. `gh pipeline` and the page of a repository take the icon of each run and job from `Run.State` and
`Job.State`, so the rule has one copy. A pipeline gives its overall state, the number of its runs and of their jobs,
and the time from its first queued run to the end of its last job.

**Acceptance Criteria:**
- [ ] A run or a job with no conclusion is in progress when it started, and queued when it did not. A run that waits
  for an approval after one of its jobs started is in progress. The conclusion success is success, skipped and neutral
  are skipped, cancelled is cancelled, and every other conclusion is failure.
- [ ] `gh pipeline` and the page of a repository show the same icons as before, from `Run.State` and `Job.State`.
- [ ] The runs of a pipeline are its runs and their downstream runs at every depth; the other runs on the SHA are not
  among them.
- [ ] The overall state is queued while no run of the pipeline has started and one has not completed, and in progress
  while a run has started and one has not completed.
- [ ] When every run has completed, the overall state is failure when a run failed; else cancelled when a run was
  cancelled and none succeeded; else skipped when every run was skipped; else success.
- [ ] A pipeline with no run has no overall state.
- [ ] The number of runs counts the runs of the pipeline, and the number of jobs counts their jobs.
- [ ] The duration runs from the earliest creation of a run to the latest end of a run or a job, or to the time given
  as now while a run has not completed. A pipeline with no run has no duration.

**Affected Files/Modules:**
- `internal/pipeline/state.go` — new.
- `internal/pipeline/run.go`
- `internal/pipeline/run_test.go`
- `internal/pipeline/job.go`
- `internal/pipeline/job_test.go`
- `internal/pipeline/pipeline.go`
- `internal/pipeline/pipeline_test.go`
- `internal/cli/text/text.go` — `statusIcon` takes a `pipeline.State`.
- `internal/server/commits_view.go` — `newShownRun` takes the state from `Run.State`.

**Patterns to Follow:**
- `internal/pipeline/run.go:33-42`
- `internal/pipeline/job.go:14-23`
- `internal/cli/text/text.go:109-127`
- `internal/server/commits_view.go:185-204`
- `docs/prototype/board.html:499-507`
- `docs/prototype/board.html:604-629`
- `internal/pipeline/pipeline_test.go:13-40`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/text/text.go:109-127` and `internal/server/commits_view.go:185-204` hold the rule
of the state of a run, and the prototype folds the states of runs (`docs/prototype/board.html:499-507`); the variation
is one rule in `internal/pipeline` over every run of the pipeline at every depth.

**Blast radius:** low — values that a page and the CLI show; the output of the CLI does not change.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Place the start point of a commit and a box for each run with its jobs

**Behavior:** `internal/layout` gives the graph of a pipeline: the start point of the commit at the left, a box for
each run in one column to its right, the jobs of each run in its box, a line from the start point to each run, and the
size of the whole graph. It has no I/O.

**Acceptance Criteria:**
- [ ] The graph has one start point, at the left, and one box for each run of the pipeline, downstream runs included,
  in one column to the right of the start point, in the order of creation, with no two boxes over each other.
- [ ] Each box of a run holds a box for each of its jobs, one under another in the order of the run, and is tall
  enough for them.
- [ ] A line goes from the start point to each box of a run.
- [ ] The width and the height of the graph hold every start point and box, with a margin.
- [ ] The other runs on the SHA get no box.
- [ ] The same pipeline gives the same graph.

**Affected Files/Modules:**
- `internal/layout/layout.go` — new.
- `internal/layout/layout_test.go` — new.

**Patterns to Follow:**
- `docs/prototype/board.html:633-680`
- `internal/pipeline/pipeline.go:17-55`
- `internal/pipeline/pipeline_test.go:13-40`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype places these boxes (`docs/prototype/board.html:633-680`); the variation is a
Go package with no I/O that a page calls each time it draws.

**Blast radius:** low — places on a drawing.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show a selected commit with its header

**Behavior:** `GET /repositories/{owner}/{name}/commits/{sha}` shows the page of the repository with that commit
selected, and the page of a repository selects its newest push. The selected commit shows its header: SHA, subject,
author, pull request, overall state, number of runs and jobs, and the time from the first queued run to the last job.

**Acceptance Criteria:**
- [ ] Each row of the pushes and of the open pull requests links to the page of its commit, and the row of the
  selected commit is marked.
- [ ] The page of a repository shows its newest push selected; a repository with no commit selects none.
- [ ] The store gives one commit of a repository by its SHA, of the default branch or the head commit of a pull
  request, with its subject and author; a SHA that the store holds only for another repository gives none.
- [ ] The header shows the SHA, the subject and the author of the commit, its overall state, the number of runs and
  jobs, and the duration of its pipeline: "running for" while it works.
- [ ] The header names the pull request of the commit with a link to it: the open pull request whose head commit it
  is, or the merged pull request whose merge commit it is. A commit with neither names none.
- [ ] A commit with no run shows that GitHub has no workflow run for it.
- [ ] A viewer whose list does not hold the repository gets 404 and no data of the commit, as for the page of the
  repository.
- [ ] A SHA that is not a commit of that repository in the store gets 404, also when the store holds it for another
  repository.
- [ ] A GET of the page of a commit with no sign-in goes to /signin, which keeps the path, and the page of a signed-in
  viewer asks the browser to keep no copy.
- [ ] Each text from GitHub shows as text, never as markup.

**Affected Files/Modules:**
- `internal/store/store.go` — `Store.Commit`.
- `internal/store/store_test.go`
- `internal/server/server.go` — the route.
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `internal/store/store.go:281-319`
- `internal/server/repositories_view.go:30-61`
- `internal/server/server.go:100-112`
- `internal/server/server_test.go:313-387`
- `docs/prototype/board.html:723-783`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/server/repositories_view.go:30-61` is a signed-in page of the same server, and the
prototype draws the header, and `internal/store/store.go:281-319` reads the commits of a repository; the variation is a
path that names a commit, which the page must find among the commits of that repository.

**Blast radius:** high — authorization: a new path that shows the data of one commit, which must hold to the
viewer's repositories and to the commits of the repository in the path.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 4: Draw the graph of the selected commit, with a link to GitHub on each run and job

**Behavior:** Under the header, the page draws the graph of the selected commit as SVG from the places of
`internal/layout`: the start point, a line to each run, each run with its jobs. Each run and each job links to its page
on GitHub. The graph fits the width of the page.

**Acceptance Criteria:**
- [ ] The start point of a commit of the default branch reads "Push", and that of the head commit of an open pull
  request reads "Pull request" with its number and title; both show the short SHA and the subject.
- [ ] Each box of a run shows the name of its workflow, its status icon and its run time, or its status before it
  starts; each box of a job shows its status icon, its name and its run time.
- [ ] Each box of a run links to the address of the run on GitHub, and each box of a job links to the page of the job
  on GitHub: the address of its run, `/job/`, and the ID of the job.
- [ ] A graph wider than the page shrinks to the width of the page, and a narrower graph keeps its size.
- [ ] A name too long for its box is cut to fit, and the whole name shows as the title of the box.
- [ ] Each text from GitHub shows as text, never as markup, and each link goes only to the address that the store
  holds.
- [ ] The page has no script, and the content security policy of the server does not change.

**Affected Files/Modules:**
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `docs/prototype/board.html:823-927`
- `internal/cli/text/text.go:45-84`
- `task:2`
- `task:3`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype draws this graph (`docs/prototype/board.html:823-927`); the variation is SVG
that `html/template` writes on the server, with no script.

**Blast radius:** low — the page of Task 3 decides who reads it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2, Task 3

### Task 5: Document the page of a commit

**Behavior:** `docs/server.md` tells the address of the page of a commit, what its header and its graph show, and
where each link goes.

**Acceptance Criteria:**
- [ ] `docs/server.md` names the address of the page of a commit, the selection of the newest push, and who can open
  it.
- [ ] `docs/server.md` tells what the header shows, the rule of the overall state, and the pull request of a commit.
- [ ] `docs/server.md` tells what the graph shows and that each run and job links to GitHub.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:285-306`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:285-306` documents a page of the board in the same way.

**Blast radius:** low — documentation.

**Verification:** Read `docs/server.md` against the behaviour of Tasks 1–4.

**Depends on:** Task 4

## Summary

- 5 tasks. The rules with no I/O come first (Tasks 1–2), then the page of a commit with its rule of who can open it
  (Task 3), then the drawing (Task 4), then the documentation (Task 5).
- Story criteria covered: the header of a selected commit whole; the start point and a box for each run with its
  jobs; the link of each run and job to GitHub. The columns of `needs`, the boxes of a matrix and the place of each
  run by what started it are not here.
- Task 3 is `high` blast radius. No task is `low` certainty.
