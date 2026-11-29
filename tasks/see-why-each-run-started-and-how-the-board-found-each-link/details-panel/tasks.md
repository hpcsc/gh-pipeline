## Contents
1. Task 1: Select a run of the graph by the address of the page of its commit
2. Task 2: Tell in the details of the selected run why it started
3. Task 3: Select a box of jobs of the graph by the address of one of its jobs
4. Task 4: List each job of the selected box with its times and its link to GitHub
5. Task 5: Tell in docs/server.md and docs/design.md how the page shows the details of a run or a job

## Story Reference

From US-010, "See why each run started and how the board found each link", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-010`).

The page of a commit shows the details of a run or a job that the viewer selects in the graph, under the drawing of
the commit. The address of the page names the selection:

- `/repositories/{owner}/{name}/commits/{sha}/runs/{run ID}` selects the box of a run.
- `/repositories/{owner}/{name}/commits/{sha}/jobs/{job ID}` selects the box of jobs that holds that job.

The box of each run and each box of jobs links to the address of its details. The selected box is marked, and an
update keeps the selection.

The details of a run tell why it started. For a run with an upstream run, they show that run, when it ended, how long
this run waited after it, and the marks of the link. For any other run, they show its event and the person who started
it. The details of a box of jobs show its YAML key, its `needs`, and a row for each of its jobs with its matrix values,
its environment, its start time, its wait, its run time and a link to GitHub.

Story acceptance criteria that this change covers:
- A selected run shows why it started. That is its event and the person who started it, or its upstream run. For an
  upstream run, it shows when that run ended and how long this run waited. The marks "earlier attempt" and "upstream
  run not found" show here too.
- A selected job shows its YAML key, its `needs`, its environment and its matrix values. It also lists each job of the
  matrix with its start time, wait, run time and a link to GitHub.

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
- A selection is a link that loads the page. The zoom, the switch "Show how links are found" and each other control of
  the drawing go back to their defaults, as at each selection of a commit. The page runs no script for a selection.
- Only a run of the pipeline at every depth, and a job of such a run, can be selected. The other runs on the SHA keep
  their list with its links to GitHub.
- A selected job of an earlier attempt of a run is not in the store, so its address gets 404. After a re-run, the jobs
  of the new attempt have new IDs, and an open page whose fetch gets 404 keeps what it shows.
- The details of a run show the attempt of the upstream run that the store holds, which is the newest attempt. They
  show no earlier attempt of it.
- The details of a job show the environment that the board finds in the workflow file of its run. The board reads no
  reusable workflow file, so a job whose environment comes from an input of its caller job shows no environment.
- The details show no logs, no steps and no annotations of a job.
- `gh pipeline` and its output do not change.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- When this change starts, three things must be on `main`. Check each before the task that needs it, and stop and ask
  the orchestrator when one is not there:
  - Before task 2: `text.UpstreamMarks` gives the marks of the link of a run (`internal/cli/text/text.go`), and
    `pipeline.Run.UpstreamWaitTime` gives the wait after the upstream run (`internal/pipeline/run.go`). The switch
    "Show how links are found" shows the key line of each box of jobs, with a bound on its needs
    (`internal/server/commits_view.go`).
  - Before task 2: each clock time of a page of the board is a time of the board, the type `shownTime` of
    `internal/server`, which the time of a push row uses.
  - Before task 4: the store keeps the time that GitHub created each job. `Store.Runs` gives
    `pipeline.Job.CreatedAt`, and the table `jobs` of `internal/store/store.go` has the column `created_at`.
- `internal/server/server.go:301-305` routes the page of a repository and the page of a commit to `commitsView.show`.
  `show` (`internal/server/commits_view.go:54-148`) reads the viewer, the repository of the path, the pushes and the
  pull requests, then the selected commit from the path value `sha` (`:114-132`). It answers 404 with a message for a
  SHA that the store does not hold. `ShownPath` (`:133-136`) is the address that the follow fetches on each update.
- `internal/server/commits_view.go`: `commitAddressOf` (`:263-265`) builds the link of a row to its commit from
  `linksFrom`, so in the local mode a link into the board is a path from the root
  (`internal/server/local_viewer_test.go:78-93`). `selectedCommitOf` (`:223-261`) builds the pipeline with the YAML jobs
  of the stored workflow files, then the graph. `newShownRunBox` (`:469-488`) links the box of a run to the run on
  GitHub. `newShownJobBox` (`:503-531`) links a box of one job to its job on GitHub, and each icon of a box of more than
  one job to its job. `newOtherRunRows` (`:382-389`) is the precedent of a list under the graph.
- `internal/server/templates/commits.html`: the follow (`:108`) names the parts that an update swaps. The box of a run
  is an `<a>` around a `<g class="run">` (`:147`). A box of more than one job is a `<g class="job">` with each icon in
  an `<a>` of its own after it (`:149-150`). The other runs on the SHA stand in the part `other-runs` under the frame of
  the graph (`:154-159`).
- `internal/pipeline/pipeline.go`: `RunsAtEveryDepth` (`:55-75`) gives the runs of the pipeline at every depth. A run
  at the top level has no upstream run. Each other run is in the `Downstream` of its upstream run.
  `internal/cli/document/document.go:79-92` finds the upstream run of each run as the run whose `Downstream` holds it
  (learning "A view that lists the runs of a pipeline at every depth reads them from pipeline.Pipeline").
- `internal/pipeline/job.go`: `RunTime` and `WaitTime` (`:18-41`) run to the time given while a job is in progress or
  waits. `WaitTime` gives no wait for a skipped job, a job with no creation time, or a job that started before its
  creation. `pipeline.Run.JobURL` (`internal/pipeline/run.go:93-95`) is the address of a job on GitHub.
  `text.JobRunTimeOrStatus` (`internal/cli/text/text.go:161-164`) is the run time or the status of a job.
- `internal/server/commits_view_test.go`: the selected commit (`:813-841`), the 404 of a SHA and of a viewer
  (`:995-1039`), the sign-in and `no-store` (`:1040-1070`), the box links (`:1451-1476`), the durations that count up in
  `testing/synctest` (`:1900-1958`), and the follow with its parts (`:1978-2032`). Helpers: `followOf`, `partOf`,
  `linkAddresses`, `markedRows` and `countedDurationsOf` (`:2149-2305`).
- From `tasks/learnings.md`:
  - The audit of a browser flow of `internal/server` finds what tests of one request miss: a page with private data
    sends `Cache-Control: no-store`.
  - A test of the local mode sends its request to `http://127.0.0.1:8080`.
  - Give a rule that reads the run name a fixture whose run name names no run.
  - Bound the work that a stored workflow file can cause on a page: the needs of a YAML job are text from a writer of
    the repository.
  - Plan the template data types with their exported fields in the design.
  - Look at a page in headless Chrome with a dump test.
  - A test of `internal/server` reads the time of the page on the fake clock of `testing/synctest`.
  - Run the suite through `mise exec -- task test:unit`. Each test file starts with the `unit` build tag.
- Words: the details are the part under the drawing that shows one selected run or one selected box of jobs. The
  selected run is the run that the address names. The selected job is the job that the address names, and its box is
  the selected box. The wait after the upstream run is the time from the end of the upstream run to the creation of the
  run. A time of the board is a clock time that a page shows in the time zone of the viewer.

## Tasks

### Task 1: Select a run of the graph by the address of the page of its commit

**Behavior:** The page `/repositories/{owner}/{name}/commits/{sha}/runs/{run ID}` shows the page of the commit with
that run selected. The box of the run is marked, and the details under the drawing show its name, its state and a link
to the run on GitHub. The box of each run links to that address, and a link ↗ in the box opens the run on GitHub. An
update keeps the selection.

**Acceptance Criteria:**
- [x] The page of a commit with `runs/` and the ID of a run of its pipeline at every depth answers 200 with the page of
  that commit, and marks the box of that run with `aria-current="true"`.
- [x] An ID that is not a number, the ID of an other run on the SHA, of a run of another commit, or of no run gets
  404, with the message that the board holds no run with this ID on this commit, and no data of the commit.
- [x] The same viewers can open the page as the page of its commit. With a public address, a viewer whose list from
  GitHub does not hold the repository gets 404 with no data of the commit, a browser with no sign-in goes to `/signin`,
  which keeps the path with the run, and the page asks the browser to keep no copy of it. In the local mode, each
  request to the loopback address for a repository that the start names opens it with no sign-in.
- [x] The box of each run links to the address of its details. The link is built as the link of a row to its commit
  is, so in the local mode it is a path from the root of the board. Each link keeps each value of the address that the
  other links of the page keep, for example the shown branch when the page names one.
- [x] A link ↗ at the top right of the box of each run opens the run on GitHub, at every zoom.
- [x] Under the drawing and above the other runs on the SHA, the part `details` shows the icon and the name of the
  selected run, its state, and the link "Open on GitHub" to the run. The details stand outside each wrapper whose rules
  hide the graph, so no control of the drawing hides them.
- [x] A page of a commit with a graph and no selection shows a hint in the part `details`: select the box of a run or a
  job to see its details. A commit with no run shows no details.
- [x] The details are a part that an update swaps, with its id in the parts of the follow. The address that the page
  fetches on each update is the address of the details, and the fetched page holds the part once.
- [x] The page makes no call to GitHub other than the read of the list of the viewer.
- [x] Each name from GitHub shows as text, never as markup.

**Affected Files/Modules:**
- `internal/server/server.go` — the route of the details of a run
- `internal/server/commits_view.go` — the selected run of the path, its 404, the marked box, the links of the boxes and
  the address that the follow fetches
- `internal/server/details.go` — new: the template data of the details
- `internal/server/templates/commits.html` — the part `details`, its hint, the link ↗ and the marked box
- `internal/server/commits_view_test.go` — the address, the 404, the viewers, the links, the marked box and the swap

**Patterns to Follow:**
- `internal/server/server.go:301-305`
- `internal/server/commits_view.go:114-136`
- `internal/server/commits_view.go:263-273`
- `internal/server/commits_view.go:469-488`
- `internal/server/templates/commits.html:108`
- `internal/server/templates/commits.html:147`
- `internal/server/templates/commits.html:154-159`
- `internal/server/commits_view_test.go:813-841`
- `internal/server/commits_view_test.go:995-1070`
- `internal/server/commits_view_test.go:1451-1476`
- `internal/server/commits_view_test.go:1978-2032`
- `internal/server/local_viewer_test.go:63-93`

**Testable:** Yes — the tests are written in this task; a browser checks the look.

**Certainty:** medium — the selected commit of `internal/server/commits_view.go:114-136` comes from the path of the
page, with a 404 for a SHA that the store does not hold, and the follow fetches the shown path (`:133-136`); the
variation is a selection below the commit, by an ID that only the pipeline of the commit holds, and boxes that link
into the board in place of GitHub.

**Blast radius:** high — a new route that serves the runs of a repository: a wrong check of the viewer shows the runs
of a private repository to a viewer who cannot read it.

**Verification:** `mise exec -- task test:unit` passes. In headless Chrome, a click on the box of a run opens its
details, a click on ↗ opens the run on GitHub, and an update keeps the details.

**Depends on:** None

### Task 2: Tell in the details of the selected run why it started

**Behavior:** The details of the selected run tell why it started. For a run with an upstream run, they show that run,
when it ended, how long this run waited after it, and the marks of the link. For any other run, they show its event
and the person who started it.

**Acceptance Criteria:**
- [x] `pipeline.Pipeline.UpstreamOf` gives the upstream run of a run at every depth of the pipeline, also of a run in
  the other runs on the SHA. A run at the top level has none.
- [x] The details of a run with an upstream run show "Why this run started" with the name of the workflow of the
  upstream run and "run" with its ID, as a link to the details of that run. They show its attempt when it is above 1,
  its state, and, when it completed, the time of the board when it ended.
- [x] They show how long this run waited after the upstream run, in the format of a run time, when the pipeline gives
  that wait.
- [x] They show the marks of the link that `gh pipeline` prints: `exact`, `derived`, or `derived` and
  `earlier attempt`. A run of the rule earlier attempt shows no wait. The tests of `exact` and `derived` include a run
  whose run name names no run of the commit.
- [x] The details of a run with no upstream run show its event, for example `push` or `workflow_dispatch`, and the
  login of the person who started it. A `workflow_run` run with no upstream run on the commit also shows the mark
  `upstream run not found`.
- [x] Each clock time of the details is a time of the board, in the form of the time of a push row.
- [x] Each name, event and login from GitHub shows as text, never as markup.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — the upstream run of a run of the pipeline
- `internal/pipeline/pipeline_test.go` — the upstream run at every depth, in the other runs, and at the top level
- `internal/server/details.go` — why the selected run started
- `internal/server/templates/commits.html` — the part of the details that tells why the run started
- `internal/server/commits_view_test.go` — the upstream run, its end, the wait, the marks, the event and the login

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:55-75`
- `internal/pipeline/pipeline_test.go:439-471`
- `internal/cli/document/document.go:79-92`
- `internal/server/commits_view_test.go:1225-1311`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/cli/document/document.go:79-92` finds the upstream run of each run as the run whose
`Downstream` holds it, and task 1 gives the details of the selected run.

**Blast radius:** low — text in the details of a run that the viewer can already open.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Select a box of jobs of the graph by the address of one of its jobs

**Behavior:** The page `/repositories/{owner}/{name}/commits/{sha}/jobs/{job ID}` shows the page of the commit with the
box of that job selected. The box is marked, and the details show its name, the workflow of its run, its YAML key and
its `needs`. The box of one job, and the name of a box of more than one job, link to that address. Each icon keeps its
link to its job on GitHub.

**Acceptance Criteria:**
- [x] The page of a commit with `jobs/` and the ID of a job of a run of its pipeline at every depth answers 200, and
  marks the box that holds the job with `aria-current="true"`. The ID of any job of a box of more than one job selects
  that box.
- [x] An ID that is not a number, the ID of a job of an other run on the SHA, of a job of another commit, or of no job
  gets 404, with the message that the board holds no job with this ID on this commit, and no data of the commit.
- [x] The same viewers can open the page as the page of its commit, with a public address and in the local mode, as for
  the details of a run.
- [x] The box of one job links to the details of its job, in place of its job on GitHub. The name and the count of a
  box of more than one job link to the details of the box through its first job. Each icon of such a box keeps its link
  to its job on GitHub. Each link is built as the links of the boxes of runs are.
- [x] The details show the icon and the name of the box, and the name of the workflow of its run as a link to the
  details of the run. They show the YAML key as `jobs.<key>`, or "no YAML key found".
- [x] They show the `needs` of the YAML job: each needed key in the order of the YAML job, with at most 10 needs and
  then `and N more`, or "none" when it needs no job. The bound is the bound of the key line that the switch "Show how
  links are found" shows in each box of jobs. A box with no YAML key shows no `needs`.
- [x] An update keeps the selection: the address that the page fetches on each update is the address of the job.
- [x] Each name, key and need shows as text, never as markup.

**Affected Files/Modules:**
- `internal/server/server.go` — the route of the details of a job
- `internal/server/commits_view.go` — the selected job of the path, its 404, the marked box and the links of the boxes
  of jobs
- `internal/server/details.go` — the details of the selected box of jobs
- `internal/server/templates/commits.html` — the details of a box of jobs and the links of the boxes of jobs
- `internal/server/commits_view_test.go` — the address, the 404, the links, the marked box, the key and the needs

**Patterns to Follow:**
- `task:1`
- `internal/server/commits_view.go:503-531`
- `internal/server/templates/commits.html:149-151`
- `internal/server/commits_view_test.go:1613-1691`
- `internal/layout/graph.go:47-55`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — task 1 selects a run by the address with the same viewers and the same 404, and each box of jobs
carries its jobs and its YAML job (`internal/layout/graph.go:47-55`).

**Blast radius:** high — a new route that serves the jobs of a repository: a wrong check of the viewer shows the jobs
of a private repository to a viewer who cannot read it.

**Verification:** `mise exec -- task test:unit` passes. In headless Chrome, a click on a box of jobs opens its details,
and a click on an icon opens its job on GitHub.

**Depends on:** Task 2

### Task 4: List each job of the selected box with its times and its link to GitHub

**Behavior:** The details of the selected box list each of its jobs with the icon of its state, its name, its matrix
values, its environment, its start time, its wait for a runner, its run time and a link to it on GitHub.

**Acceptance Criteria:**
- [x] The details have one row for each job of the box, in the order of the run, with the icon of its state, its name,
  its matrix values and its environment. A job with no matrix values, or no environment, shows "–" there.
- [x] The start time is a time of the board, in the form of the time of a push row. A job that has not started, and a
  skipped job, show "–".
- [x] The wait is the wait of the job for a runner, in the format of a run time. A job with no creation time, a skipped
  job and a job that started before its creation show "–". The wait of a queued job counts up, as a run time in
  progress does.
- [x] The run time is the run time or the status of the job, as its box shows it, and it counts up while the job is in
  progress.
- [x] Each row links to the job on GitHub: the address of its run, `/job/` and the ID of the job.
- [x] A test of the wait keeps the job through the store with its creation time, so the test shows that the page gets
  the creation time from the store.
- [x] Each name, matrix value and environment shows as text, never as markup.

**Affected Files/Modules:**
- `internal/server/details.go` — the rows of the jobs of the selected box
- `internal/server/templates/commits.html` — the table of the rows
- `internal/server/commits_view_test.go` — the rows, the times, the counts and the links

**Patterns to Follow:**
- `task:3`
- `internal/pipeline/job.go:18-41`
- `internal/cli/text/text.go:156-175`
- `internal/server/commits_view.go:503-514`
- `internal/server/commits_view_test.go:1900-1958`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — the boxes of jobs show the run time or the status of a job and count up
(`internal/server/commits_view.go:503-514`, `internal/server/commits_view_test.go:1900-1958`), and
`pipeline.Job.WaitTime` gives the wait (`internal/pipeline/job.go:29-41`).

**Blast radius:** low — rows of text in the details of a job that the viewer can already open.

**Verification:** `mise exec -- task test:unit` passes. In headless Chrome, the table of a matrix of 8 jobs fits the
page at a width of 540 pixels, or scrolls inside its frame.

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the page shows the details of a run or a job

**Behavior:** `docs/server.md` tells the addresses of the details, what the details of a run and of a job show, and
the new links of the boxes of the graph. `docs/design.md` says that a selection comes from the address, with no
script.

**Acceptance Criteria:**
- [ ] A section "The Details of a Run or a Job" under "The Page of a Commit", after the sections of the drawing of the
  commit, tells the two addresses, the 404 of an ID that is not of the pipeline, the viewers who can open them, the
  marked box and the hint.
- [ ] The section tells the details of a run: why it started, the upstream run with its end, the wait and the marks,
  or the event and the login, and the mark `upstream run not found`.
- [ ] The section tells the details of a job: the YAML key, the `needs` and their bound, and the row of each job with
  its times and its link.
- [ ] The section says that a selection is a link that loads the page, so the zoom, the switch and each other control
  of the drawing go back to their defaults, and that the page does not show an earlier attempt.
- [ ] "The Graph" says that the box of each run links to its details, with the link ↗ to the run on GitHub, that the
  box of one job and the name of a box of more than one job link to their details, and that each icon links to its job
  on GitHub. The sentence that each box links to GitHub (`docs/server.md:1049-1050`) goes.
- [ ] "Updates With No Reload" names the details among the parts that an update changes, with the right number of
  parts, and says that an update keeps the selection. "The Page of a Commit" names the two addresses.
- [ ] "The Board" of `docs/design.md` says that the details of a selected run or job come from the address of the page,
  with no script.

**Affected Files/Modules:**
- `docs/server.md` — the new section "The Details of a Run or a Job", "The Graph", "Updates With No Reload" and "The
  Page of a Commit"
- `docs/design.md` — "The Board"

**Patterns to Follow:**
- `docs/server.md:952-975`
- `docs/server.md:1010-1072`
- `docs/server.md:889-950`
- `docs/design.md:437-466`

**Testable:** No — documentation only.

**Certainty:** high — "The Page of a Commit" of `docs/server.md:952-975` tells an address with its viewers and its 404,
and "The Graph" (`:1010-1072`) tells each link of the drawing.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/server/server.go`,
`internal/server/commits_view.go`, `internal/server/details.go` and the template. Search `docs/server.md` for
"links to the page of the run on GitHub", for "parts", and for each other list of the parts of the page.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the selection of a run first (task 1), because the details have no place and no address without it. Then why
  the run started (task 2), which fills the details of a run. Then the selection of a box of jobs (task 3), with the
  same address rules, and the rows of its jobs (task 4), which need the creation time of each job in the store. Then
  the docs (task 5).
- Story acceptance criteria covered: the details of a selected run, with its event and its person, or its upstream run
  with its end, the wait and the marks (tasks 1 and 2). The details of a selected job, with its YAML key, its `needs`,
  its environment, its matrix values and the row of each job of the matrix (tasks 3 and 4).
- Tasks 1 and 3 have the high blast radius: each adds a route that serves the data of a repository.
