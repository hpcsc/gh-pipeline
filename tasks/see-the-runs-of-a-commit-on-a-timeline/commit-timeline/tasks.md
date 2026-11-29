## Contents
1. Task 1: Place each run and job of a pipeline on one time axis
2. Task 2: Show the timeline of the selected commit on its page
3. Task 3: Choose the graph or the timeline with controls that need no script
4. Task 4: Keep the time that GitHub created each job in the store of the board
5. Task 5: Show the wait of each job for a runner as the first part of its bar
6. Task 6: Tell in docs/server.md and docs/design.md how the page shows the timeline

## Story Reference

From US-011, "See the runs of a commit on a timeline", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-011`).

The page of a commit shows each run and job of its pipeline on one time axis. Above the graph, the controls "Show"
choose the graph or the timeline, with no script. The timeline has a row for each run of the pipeline at every depth,
in the order of creation, and under each run a row for each of its jobs. The axis starts at the creation of the first
run. Its start shows the date and the clock time as a time of the board, and each other tick shows the minutes after
the start, for example `+5m`. The bar of a run goes from its start to its end. The bar of a job has two parts: the wait
for a runner, and the run time in the color of its state. A run or a job in progress extends to the time of the page.
The store keeps the time that GitHub created each job, so the board has the wait. The tables get the next version, so a
store of the version before drops and creates the tables of the backfill on its first open, and every repository
backfills again.

Story acceptance criteria that this change covers:
- A timeline view puts every run and job of the commit on one axis, from the first queued run. The axis shows the clock
  time at the start and the minutes after it.
- Each job bar has two parts: the wait for a runner, and the run time in the color of its status. A job in progress
  extends to the current time.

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
- The bar of a deploy job has no label of its environment, and the header lists no environment: a deploy job shows as
  any other job.
- The rows of the timeline link to nothing. The graph links each run and job to GitHub.
- The page does not keep the choice of the controls "Show": the next page opens with the graph, and no address names
  the choice.
- Between two updates, the bars and the axis stay as the page drew them. Only the run times count up.
- The other runs on the SHA have no row. They stay in their list under the drawing.
- The timeline has no zoom: it fits the width of the page, and the zoom controls apply to the graph only.
- The timeline shows no wait between two runs, no rule of a link and no line between two rows.
- `gh pipeline`, its JSON document and its watch do not change.
- The store keeps no row of a store of an earlier version over the rebuild: the backfill reads each repository again,
  as at each change of version.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- When this change starts, each clock time of a page of the board is a `time` element whose `datetime` is the time in
  UTC, and the script of the board writes it in the time zone of the viewer (the type `shownTime` of
  `internal/server`). The start of the axis is such a time.
- `internal/pipeline` holds each rule of the times: `Pipeline.RunsAtEveryDepth` gives the runs at every depth in the
  order of creation (`pipeline.go:55-67`; learning "A view that lists the runs of a pipeline at every depth reads them
  from pipeline.Pipeline"), `Pipeline.EndedAt` and `Pipeline.Duration` give the span of the header from the first
  queued run (`:145-176`), `Run.RunTime` (`run.go:45-54`), and `Job.RunTime` and `Job.WaitTime` (`job.go:18-41`) run
  to the time given while a run or job is in progress or waits. `Job.WaitTime` gives no wait for a skipped job or a job
  with no creation time.
- `internal/layout/graph.go:158-191`: `Place` gives the graph of a pipeline with no I/O; `docs/design.md:28` says that
  `internal/layout` places the timeline too. Tests of `internal/layout` assert the rules of a placement, not its pixels
  (`graph_test.go:15-60`; learning "Tests of internal/layout assert the rules of a placement, not its pixels").
- `internal/server/commits_view.go`: `selectedCommitOf` (`:223-261`) builds the pipeline with the YAML jobs of the
  stored workflow files, and `show` reads the time of the page once (`:91`). `newShownGraph` (`:391-413`) and
  `newShownRunBox` (`:469-488`) turn the placement into the template data, with the state classes of `shownStates`
  (`:328-335`), the run time or status of `internal/cli/text` and a `shownDuration` that counts up (`:351-359`).
  Learning "internal/cli/text owns the marks that gh pipeline and the board share".
- `internal/server/templates/commits.html`: the zoom is radio buttons with labels and one `.zoomable:has(#zoom-N:checked)`
  rule for each (`:41-54`, `:141-142`); `.zoomable:not(:has(.graph))` hides the zoom while there is no graph (`:47`).
  The follow (`:108`) names the parts that an update swaps. The content policy allows inline style attributes
  (`internal/server/server.go:29`).
- `internal/store/store.go`: the table `jobs` (`:88-100`) has no column for the time that GitHub created a job; `keepJob`
  (`:563-586`) inserts a new job and updates a job at a newer state; `JobAsKept` and `jobs` (`:804-834`) give a job back
  with no creation time. `version` (`:26`) is 7 at the time of this plan, and `rebuildOlderTablesIn` (`:1453-1477`)
  drops and creates the tables of the backfill for a store of an earlier version. This change moves `version` to the
  version after the one on main when it starts: 8, or 9 when another change of the schema landed first. Read
  `const version` on main at the start, and use that number + 1 in the code, the tests and the docs. Commit 8d1ca79
  added the column `run_name` of `runs` and moved the version from 6 to 7, and c79c4ef checked the column in the
  backfill tests.
- The three writers of jobs give each job its creation time: the backfill and the poll through `github.Client`
  (`internal/github/client.go:739-749`), and the worker through `github.ReadJobChange`
  (`internal/github/job_change.go:17-19`). The poll compares each job from GitHub with `Store.JobAsKept`
  (`internal/poll/repository_poller.go:661`), and its test of a creation time that the store does not keep is
  `internal/poll/repository_poller_test.go:1612-1646` (learning "A field that github.Client maps and the store does not
  keep makes the poll write each job again"). The fake GitHub of `internal/poll` serves `created_at` for jobs
  (`internal/poll/fake_github_test.go:443-445`); the fake of `internal/server` does not (`setup_test.go:1377-1379`).
- The tests of the worker compare the runs of the store with whole runs (`requireRuns`,
  `internal/server/worker_test.go:3153-3162`), and the recorded `workflow_job` payloads hold `created_at`, so the
  expected jobs of those tests (`:254-300`, `completedBuild` at `:3142-3151`) get the creation time of the payload. The
  job fixtures of the backfill tests are in `ciRunAt` and `deployRunAt` (`internal/server/backfiller_test.go:2373-2412`),
  and they have no creation time (learning "A field that the store keeps for a run needs a value in the run fixtures of
  each writer of runs").
- From `tasks/learnings.md`: plan the template data types with their exported fields in the design; test a control
  with no script through its ids, its wrapper and its rule; an htmx element that swaps itself out of band keeps
  `hx-sync="this:replace"`; bound the work that a stored workflow file can cause on a page (a job name is text from a
  writer of the repository); look at a page in headless Chrome with a dump test; run the suite through
  `mise exec -- task test:unit`; each test file starts with the `unit` build tag.
- Words: the timeline is the drawing of the pipeline on one time axis. A bar is the line of one run or job on the axis.
  The bar of a job has a wait part and a run part. A tick is a place on the axis with its text. The controls "Show"
  choose the graph or the timeline. The creation time of a job is the time that GitHub created it.

## Tasks

### Task 1: Place each run and job of a pipeline on one time axis

**Behavior:** `layout.PlaceOnTimeline` gives the axis of the pipeline of a commit, its ticks, and a bar for each run at
every depth with the bars of its jobs, each part of a bar as a share of the axis.

**Acceptance Criteria:**
- [x] The axis starts at the creation of the first run of the pipeline at every depth, and ends at the last end of a
  run or a job; while a run has not completed, it ends at the time given. It spans one minute or more.
- [x] One tick stands at the start. The other ticks stand at each whole step after the start: the smallest step of 1,
  2, 5, 10, 15, 30, 60 or 120 minutes that gives no more than 10 ticks after the start, and for a longer axis the
  smallest whole multiple of 120 minutes that gives no more than 10 ticks after the start, also for an axis whose
  length is the longest that a time.Duration holds. Each tick gives its time after the start and its place on the axis.
- [x] One run bar stands for each run of the pipeline at every depth, in the order of creation, also a manual run and a
  run downstream of another run. The other runs on the SHA and the runs downstream of them have no bar.
- [x] The job bars of a run are in the order of the run.
- [x] The run part of a run or a job goes from its start to its end, or to the time given while it is in progress,
  where it ends at the end of the axis. A run or a job that has not started and a skipped job have no run part.
- [x] The wait part of a job goes from its creation to its start, or to the time given while it waits, and ends where
  its run part starts. A job with no creation time, a skipped job and a job with no wait have no wait part.
- [x] Each part stays inside the axis, from its start to its end.

**Affected Files/Modules:**
- `internal/layout/timeline.go` — new: the timeline of a pipeline
- `internal/layout/timeline_test.go` — new: the rules of the placement on the axis

**Patterns to Follow:**
- `internal/layout/graph.go:158-191`
- `internal/layout/graph_test.go:15-60`
- `internal/pipeline/pipeline.go:145-176`
- `internal/pipeline/job.go:18-41`
- `internal/pipeline/run.go:45-54`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/layout/graph.go:158-191` places the runs and jobs of a pipeline with no I/O; the
variation is a place by a share of a time span, with ticks at a chosen step.

**Blast radius:** low — a placement with no I/O, which only the page reads.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Show the timeline of the selected commit on its page

**Behavior:** Under the graph, the page of a commit shows the timeline of its pipeline: the axis with the time of its
start and its ticks, and a row for each run and job with its icon, its name, its bar and its run time. An update swaps
the timeline.

**Acceptance Criteria:**
- [ ] A selected commit with runs shows a row for each run, with the icon of its state and the name of its workflow,
  and under it a row for each of its jobs, with the icon of its state and its name, in the order of the placement.
- [ ] The start of the axis shows the creation of the first run as a time of the board, and each other tick reads the
  minutes after the start, for example `+5m`.
- [ ] Each run part has the class of the state of its run or job that the graph uses. The run part of a run or a job in
  progress ends at the end of the axis.
- [ ] The column at the right shows the run time or the status of each row, as the boxes of the graph do, and the run
  time of a run or a job in progress carries its seconds, so it counts up.
- [ ] The title of a run part gives the run time of its run or job.
- [ ] A name too long for its column shows cut with "…", and the whole name shows as the title of the row.
- [ ] Each name from GitHub and from a workflow file shows as text, never as markup.
- [ ] A commit with no run shows no timeline.
- [ ] The timeline fits the width of the page. A page narrower than the least width of the timeline scrolls it
  sideways inside its frame, and the page around it does not get wider.
- [ ] The timeline is a part that an update swaps, with its own id in the parts of the follow, and the fetched page
  holds it once.

**Affected Files/Modules:**
- `internal/server/timeline.go` — new: the template data of the timeline
- `internal/server/commits_view.go` — the timeline of the selected commit
- `internal/server/templates/commits.html` — the timeline, its frame and its part in the follow
- `internal/server/commits_view_test.go` — the rows, the axis, the run parts, the run times and the swap

**Patterns to Follow:**
- `internal/server/commits_view.go:223-261`
- `internal/server/commits_view.go:391-413`
- `internal/server/commits_view.go:469-488`
- `internal/server/templates/commits.html:108`
- `internal/server/templates/commits.html:141-153`
- `internal/server/commits_view_test.go:1429-1450`
- `internal/server/commits_view_test.go:1886-1898`
- `internal/server/commits_view_test.go:1900-1926`
- `internal/server/commits_view_test.go:1978-1997`

**Testable:** Yes — the tests are written in this task; a browser checks the look.

**Certainty:** medium — `internal/server/commits_view.go:391-488` turns the graph of `internal/layout` into template
data with the state classes and the run times; the variation is a drawing in HTML by shares of the axis.

**Blast radius:** low — a new part of a page that shows only what the page already shows.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome the timeline of a pipeline in progress
shows its rows and bars, also at a width of 540 pixels.

**Depends on:** Task 1

### Task 3: Choose the graph or the timeline with controls that need no script

**Behavior:** Above the graph, the controls "Show", with "Graph" and "Timeline", choose what the page shows for the
selected commit. Radio buttons and CSS rules set the choice, as they set the zoom. Graph is on when the page opens, and
an update keeps the choice.

**Acceptance Criteria:**
- [ ] The page has the controls "Show": "Graph", on, and "Timeline", off, each a radio button with its label.
- [ ] With "Timeline" on, the rule of its id hides the row of the graph controls, with the zoom controls and the switch
  "Show how links are found", and the frame of the graph, and shows the timeline. With "Graph" on, the rule of its id
  hides the timeline. The tests read each control as its id, its label and its checked state, and match the wrapper
  that the rule of each id names around the controls, the graph and the timeline.
- [ ] The controls "Show" stand outside the row of the graph controls, so they stay on the page with "Timeline" on.
- [ ] A selected commit with no run has the controls on the page with "Graph" on, hidden while there is no graph, so
  its first run shows the graph, fitted.
- [ ] The controls stand outside the parts that an update swaps, so an update keeps the choice.
- [ ] The page has no inline script and loads no other script.

**Affected Files/Modules:**
- `internal/server/templates/commits.html` — the controls "Show" and their rules
- `internal/server/commits_view_test.go` — the controls, their rules and their place outside the swapped parts

**Patterns to Follow:**
- `internal/server/templates/commits.html:41-54`
- `internal/server/templates/commits.html:141-142`
- `internal/server/commits_view_test.go:1843-1885`
- `internal/server/commits_view_test.go:2033-2059`

**Testable:** Yes — the tests are written in this task; a browser checks that an update keeps the choice.

**Certainty:** high — the zoom of `internal/server/templates/commits.html:41-54` and `:141-142` is radio buttons and
CSS rules outside the swapped parts, with its tests at `internal/server/commits_view_test.go:1843-1885`.

**Blast radius:** low — the look of one page.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome "Timeline" shows the timeline and hides
the graph and the zoom, also after an update.

**Depends on:** Task 2

### Task 4: Keep the time that GitHub created each job in the store of the board

**Behavior:** The store keeps the creation time of each job that the backfill, a webhook delivery or a poll gives it,
and gives it back with the runs of a commit. The tables get the next version, so a store of the version before drops
and creates the tables of the backfill on its first open, and every repository backfills again.

**Acceptance Criteria:**
- [ ] A job that the store keeps comes back from `Runs` with its creation time, and a newer state of a job keeps the
  creation time of that state.
- [ ] A backfill keeps each job with the creation time that GitHub gives: the job fixtures of the backfill tests have a
  creation time, so a backfill that loses it fails a test.
- [ ] The job of a `workflow_job` delivery reaches the store with the creation time of its payload, through the worker.
  The fake GitHub of `internal/server` serves the creation time of each job as `created_at`.
- [ ] A pass of the poll keeps each job with the creation time that GitHub gives. `JobAsKept` gives a job with its
  creation time, so a pass whose answer of the jobs holds only what the store holds, the creation time included, keeps
  nothing and sends no update. The test of the poll about the creation time that the store does not keep becomes this
  test.
- [ ] A store of the version that main holds when this change starts opens with no commit, run, job, workflow file,
  deployment or backfill, its installations, repositories and deliveries as they were, every repository to backfill,
  and the next version.
- [ ] A store whose version is above the new version is refused with a message that names the file and its version,
  and the open changes nothing in it.

**Affected Files/Modules:**
- `internal/store/store.go` — the column `created_at` of the table `jobs`, its keep, its read, `JobAsKept` and the
  version of the tables
- `internal/store/store_test.go` — the creation time of a kept job, and the tests of the versions
- `internal/server/setup_test.go` — the creation time of a job that the fake GitHub answers
- `internal/server/backfiller_test.go` — the creation time of the job fixtures of the backfill
- `internal/server/worker_test.go` — the creation time of the expected jobs of a recorded payload
- `internal/poll/repository_poller_test.go` — the creation time of a polled job, and the test of an answer of the jobs
  that holds what the store holds

**Patterns to Follow:**
- `internal/store/store.go:88-100`
- `internal/store/store.go:563-586`
- `internal/store/store.go:804-834`
- `internal/store/store.go:1453-1477`
- `internal/store/store_test.go:230-252`
- `internal/store/store_test.go:304-322`
- `internal/store/store_test.go:1891-1906`
- `internal/server/setup_test.go:1377-1379`
- `internal/server/backfiller_test.go:2373-2412`
- `internal/server/worker_test.go:254-287`
- `internal/poll/repository_poller_test.go:1612-1646`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — commit 8d1ca79 added a column and moved the store from version 6 to 7, with the rebuild test at
`internal/store/store_test.go:230-252`, and c79c4ef checked the column in the backfill tests.

**Blast radius:** high — a schema migration: the first start of each board on the new version drops and creates the
tables of the backfill and backfills every repository again, at the cost of calls to GitHub, and a server of the
version before then refuses the store.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Show the wait of each job for a runner as the first part of its bar

**Behavior:** The bar of a job shows its wait part before its run part: from the creation of the job to its start, or
to the end of the axis while it waits, in a pattern apart from the color of each state. A note under the timeline
tells what each part shows.

**Acceptance Criteria:**
- [ ] The bar of a job that waited for a runner shows a wait part that ends where its run part starts, with the title
  "waited <wait> for a runner", where the wait has the format of a run time.
- [ ] A queued job shows only its wait part, which ends at the end of the axis.
- [ ] A job that the store kept with no creation time, and a skipped job, show no wait part.
- [ ] The wait part has a pattern that no class of a state has.
- [ ] Under the timeline, a note says that the hatched part is the wait for a runner and the solid part is the run
  time.

**Affected Files/Modules:**
- `internal/server/timeline.go` — the wait part of a job
- `internal/server/templates/commits.html` — the wait part and the note
- `internal/server/commits_view_test.go` — the wait part of a job that waited, of a queued job and of a job with no
  creation time

**Patterns to Follow:**
- `task:2`
- `task:4`
- `internal/cli/text/text.go:100-102`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — task 2 draws the run part of each bar from the placement, and task 1 places the wait part.

**Blast radius:** low — a part of a bar on one page.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome the wait part of a job shows hatched
before its run part.

**Depends on:** Task 4

### Task 6: Tell in docs/server.md and docs/design.md how the page shows the timeline

**Behavior:** `docs/server.md` tells the timeline of the page of a commit, the controls "Show", the part that an
update swaps, and the new version of the tables with the creation time of a job. `docs/design.md` gives that time in the
table `jobs` and the controls "Show" in "The Board".

**Acceptance Criteria:**
- [ ] A section "The Timeline" under "The Page of a Commit", after "The Graph", tells the controls "Show", the rows and
  their order, the axis and its ticks, the two parts of the bar of a job, the column at the right, the cut of a long
  name, the frame, and that the rows link to nothing.
- [ ] The section says that between two updates the bars and the axis stay as the page drew them and only the run times
  count up, and that the page does not keep the choice of the controls.
- [ ] "Updates With No Reload" names the timeline among the parts that an update changes, with the right number of
  parts, and says that an update keeps the choice of the controls "Show".
- [ ] "The Store" gives the column `created_at` of the table `jobs` in UTC, says that the tables of the new version
  are the first with the creation time of a job, and that the first start of a server with the new version on a store
  of an earlier version backfills each repository again.
- [ ] Each sentence of `docs/server.md` that names the version before as the newest version of the tables names the
  new version, also a sentence that another change of the schema added before this change started.
- [ ] `docs/design.md` names the creation time in the row `jobs` of "The Store", and says in "The Board" that the
  controls "Show" choose the graph or the timeline with no script.

**Affected Files/Modules:**
- `docs/server.md` — "The Store", "Updates With No Reload" and the new section "The Timeline"
- `docs/design.md` — "The Store" and "The Board"

**Patterns to Follow:**
- `docs/server.md:1010-1073`
- `docs/server.md:889-911`
- `docs/server.md:556-573`
- `docs/design.md:411-421`
- `docs/design.md:437-466`

**Testable:** No — documentation only.

**Certainty:** high — "The Graph" of `docs/server.md:1010-1073` tells the drawing of the same page, and
`docs/server.md:556-573` gives each version of the tables with the column that it adds.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/layout/timeline.go`, `internal/server/timeline.go`,
the template and `internal/store/store.go`. Search `docs/server.md` for "changes five parts", for the number of the
version before and for each other list of the parts of the page before the commit.

**Depends on:** Task 5

## Summary

- 6 tasks.
- Order: the placement first (task 1), because the page has nothing to draw without it; then the timeline with its run
  parts (task 2); then the controls that choose it (task 3); then the creation time of each job in the store (task 4),
  because the page can show no wait without it; then the wait part that it makes possible (task 5); then the docs
  (task 6).
- Story acceptance criteria covered: the timeline on one axis from the first queued run, with the clock time at the
  start and the minutes after it (tasks 1, 2 and 3); the two parts of the bar of a job, in the color of its state, and a
  job in progress that extends to the time of the page (tasks 1, 2, 4 and 5).
- Task 4 has the high blast radius. It stands next to the task that first shows what it keeps.
