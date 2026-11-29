## Contents
1. Task 1: Add the wait of a run after its upstream run, and share the marks of that link
2. Task 2: Place the label of each line of the graph in the gap that the line crosses
3. Task 3: Label each line of the graph while the switch Show how links are found is on
4. Task 4: Show the YAML key and the needs of each box of jobs while the switch is on
5. Task 5: Tell in docs/server.md and docs/design.md how the switch shows each link

## Story Reference

From US-010, "See why each run started and how the board found each link", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-010`).

The page of a commit has the switch "Show how links are found" beside the zoom controls above the graph. The switch is
off when a page opens. With the switch on, each line of the graph shows a label that tells how the board found the
link:

- `recorded` on a line from a start point: GitHub records the commit, or the person, that started the run.
- `from YAML` on a line of a need: the `needs` of the workflow file at the commit.
- `exact` on a line to a run whose run name names its upstream run.
- `derived` on a line of the derived rule, with the wait from the end of the upstream run to the creation of the run,
  or with the mark `earlier attempt`.

With the switch on, each box of jobs also shows its YAML key and its `needs`, or "no YAML key found" when the name of
its job matches no key. `gh pipeline` and the board take the marks of a link from one function, so the two screens use
the same words.

Story acceptance criteria that this change covers:
- A switch, "Show how links are found", labels each line as recorded, from YAML, derived or exact. A derived line also
  shows the wait between the two runs.
- With the switch on, each job shows its YAML key and its `needs`.
- A job whose name matches no key in the YAML shows "no YAML key found", and has no `needs` lines.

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
- No run or job of the graph can be selected, and the page shows no details of a run or a job. Each box keeps its link
  to GitHub.
- The page does not keep the switch: the next page opens with the switch off, and no address names it. An update keeps
  it, as an update keeps the zoom.
- A line of the rule earlier attempt shows no wait: the attempt of the upstream run that the board holds ended after
  GitHub created the downstream run. A line marked `exact` shows no wait.
- The label of a line has no link and no title of its own.
- The note "upstream run not found" above the box of a run stays as it is, with the switch on or off.
- A job of a run whose workflow file the store does not hold, or whose file is not YAML, also shows "no YAML key found",
  because the board finds no key for it. The label does not tell the two causes apart.
- The board reads no reusable workflow file, so a job of a called workflow shows the key and the `needs` of its caller
  job.
- The output of `gh pipeline` and of `gh pipeline --json` does not change.
- The switch and the labels are on the graph only. No other drawing of the page gets a label.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- `internal/layout/graph.go`: `Line` (`:81-87`) has its two ends and `Dashed`. `newRunBox` draws a line from the right
  side of each box that a box needs to its left side (`:124-131`). `placeBand` draws a line from an upstream run to its
  downstream run, dashed unless the rule is `NamedInRunName` (`:217`), and a solid line from each start point to each
  run of its first column (`:236-238`). The gap between two columns of runs, and between a start point and its first
  column, is `runGapX`, 110 pixels (`:14`). The gap between two columns of job boxes is `jobColumnGap`, 30 pixels
  (`:23`). A need can skip a column, so its line crosses the boxes of that column. A loop of needs gives the boxes of
  the loop a column by `columnOf` (`:143-156`).
- `internal/layout/graph_test.go` checks the rules of a placement, not its pixels: `linesOf` (`:578-602`),
  `jobLinesOf` (`:651-670`), `requireApart` (`:511-519`), `requireEvenMargins` (`:521-531`) and `requireSideBySide`
  (`:533-545`) (learning "Tests of internal/layout assert the rules of a placement, not its pixels").
- `internal/pipeline/run.go`: `Rule` (`:13-19`) and `UpstreamNotFound` (`:89-91`). `pipeline.New` sets the rule of each
  linked run and puts the run in the `Downstream` of its upstream run (`internal/pipeline/pipeline.go:18-53`).
  `Job.WaitTime` (`internal/pipeline/job.go:29-41`) gives a wait with a flag for "no wait"; a method of
  `internal/pipeline` that gives a duration is named with Time (learning "A duration of internal/pipeline is named with
  Time, not Wait or After").
- `internal/cli/text/text.go`: `runLine` writes the marks `exact`, `derived`, `earlier attempt` and `upstream run not
  found` (`:67-77`), with their tests at `internal/cli/text/text_test.go:125-136` and `:202-230`. `Duration`
  (`:177-187`) is the format of a run time. The board imports `internal/cli/text` for each mark that it shares with `gh
  pipeline` (learning "internal/cli/text owns the marks that gh pipeline and the board share").
- `internal/server/commits_view.go`: `newShownGraph` (`:399-413`) gives the lines of `layout` to the template as they
  are, and `newShownRunBox` (`:469-488`) gives the lines of the needs of a run. `newShownJobBox` (`:503-531`) gives a
  box of one job its name and its run time, and a box of more than one job the name of its YAML job, cut to
  `yamlNameColumns` (`:27`), and its count. `cut` (`:544-560`) cuts a text to a number of columns with "…".
- `internal/server/templates/commits.html`: the zoom is radio buttons with labels inside `.zoomable`, with one
  `.zoomable:has(#zoom-N:checked)` rule for each control (`:41-54`, `:141-142`). `.zoomable:not(:has(.graph))` hides
  the controls while there is no graph (`:47`). The lines of the graph (`:145`) and of each box of a run (`:148`) are
  `<line class="line">` elements, with the class `dashed` for a derived line. A box of one job writes its name at the
  height 20 and its run time at the height 38 (`:151`). A box of more than one job writes its name and its count at the
  height 20, and its icons under them (`:149-150`). The follow (`:108`) names the parts that an update swaps. The zoom
  controls stand outside them.
- Before task 3, read the controls above the graph in `commits.html`. When other controls of the drawing stand beside
  the zoom, for example controls that choose the graph or another drawing, the switch hides under each rule that hides
  the zoom controls.
- `internal/server/commits_view_test.go`: `visibleTextOf` (`:2338-2340`) reads every text of a part except the titles,
  and 27 tests compare it. `drawingOf` (`:2429-2509`) reads the lines with a regexp of `<line class="line( dashed)?"`.
  The zoom tests (`:1843-1885`) and the update tests (`:2033-2060`) are the precedent of a control with no script.
  `titlesOf` is read with `Contains` and `Subset` only, so a new title does not change the tests that read it.
- From `tasks/learnings.md`:
  - Test a control with no script through its ids, its wrapper and its rule.
  - Give a rule that reads the run name a fixture whose run name names no run.
  - Bound the work that a stored workflow file can cause on a page: a key and its needs are text from a writer of the
    repository.
  - Plan the template data types with their exported fields in the design.
  - Look at a page in headless Chrome with a dump test.
  - Run the suite through `mise exec -- task test:unit`. Each test file starts with the `unit` build tag.
- Words: the switch is the checkbox "Show how links are found". The label of a line is the text on a line that tells
  how the board found it. A mark is a word that `gh pipeline` prints, for example `derived`. The wait after the upstream
  run is the time from the end of the upstream run to the creation of its downstream run. A link is what a line of the
  graph draws between a start point, a run or a box of jobs and the next.

## Tasks

### Task 1: Add the wait of a run after its upstream run, and share the marks of that link

**Behavior:** `pipeline.Run.UpstreamWaitTime` gives the time from the end of an upstream run to the creation of the
run. `text.UpstreamMarks` gives the marks of the link of a run to its upstream run. `gh pipeline` prints them, and the
board can show the same words.

**Acceptance Criteria:**
- [ ] A run that GitHub created after its upstream run ended has the wait from that end to its creation. A run created
  at the end of its upstream run has a wait of 0.
- [ ] A run has no wait after an upstream run that has not completed, or that ended after GitHub created the run. The
  attempt of an upstream run of the rule earlier attempt that the board holds is such a run.
- [ ] `UpstreamMarks` gives `exact` for the rule named in run name, `derived` for the rule ended last, `derived` and
  `earlier attempt` for the rule earlier attempt, `upstream run not found` for a `workflow_run` run with no upstream
  run, and no mark for any other run.
- [ ] `gh pipeline` prints each mark as before: the tests of `TestWrite` pass with no change of their expected output.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the wait after the upstream run
- `internal/pipeline/run_test.go` — the wait, its zero and its cases with no wait
- `internal/cli/text/text.go` — the marks of the link of a run, which the run line uses
- `internal/cli/text/text_test.go` — the marks of each rule

**Patterns to Follow:**
- `internal/pipeline/job.go:29-41`
- `internal/pipeline/job_test.go:48-112`
- `internal/pipeline/run_test.go:121-147`
- `internal/cli/text/text.go:67-77`
- `internal/cli/text/text_test.go:202-230`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Job.WaitTime` (`internal/pipeline/job.go:29-41`) gives a wait with a flag for no wait, and
`runLine` (`internal/cli/text/text.go:67-77`) holds the marks that the new function gives.

**Blast radius:** low — a rule with no I/O, and the marks of `gh pipeline`, whose tests guard its output.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Place the label of each line of the graph in the gap that the line crosses

**Behavior:** Each line of the graph, and each line of the needs of a run, gets the place of its label in the gap that
the line crosses. Each line from an upstream run carries the two runs that it joins. The gap between two columns of
job boxes is wide enough for a label.

**Acceptance Criteria:**
- [ ] The label of a line from a start point, and of a line from an upstream run, stands at the middle of the line, in
  the gap between the two boxes that it joins.
- [ ] The label of a line of a need stands on the line, at the middle of the gap to the left of the box that needs,
  also when the line crosses a column of boxes.
- [ ] No label stands inside the box of a run, the box of a job or a start point. Each label has half the width of a
  label free on each side, inside its gap.
- [ ] The gap between two columns of job boxes holds the label `from YAML` at the font size of a label. The gap
  between two columns of runs, and between a start point and its first column, holds the longest label of a line
  between runs, `earlier attempt`.
- [ ] Each other rule of the placement still holds: no two boxes over each other, the same margins in the box of a run,
  and no empty column between two columns.
- [ ] A line from an upstream run carries that run and its downstream run. A line from a start point and a line of a
  need carry no run.
- [ ] Needs that name each other in a loop do not stop the layout, and the label of each line of the loop stands inside
  the box of its run.

**Affected Files/Modules:**
- `internal/layout/graph.go` — the place of the label of each line, the runs of a line between runs, and the gaps
- `internal/layout/graph_test.go` — the rules of the places of the labels

**Patterns to Follow:**
- `internal/layout/graph.go:124-131`
- `internal/layout/graph.go:193-240`
- `internal/layout/graph_test.go:87-130`
- `internal/layout/graph_test.go:292-308`
- `internal/layout/graph_test.go:410-427`
- `internal/layout/graph_test.go:578-602`
- `internal/layout/graph_test.go:651-670`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/layout/graph.go:124-131`, `:217` and `:236-238` place each line from the boxes that
it joins; the variation is a place for text on a line, with a width that the layout keeps free in each gap.

**Blast radius:** low — a placement with no I/O, which only the page reads.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Label each line of the graph while the switch Show how links are found is on

**Behavior:** Above the graph, beside the zoom controls, the switch "Show how links are found" is off when a page
opens. With the switch on, each line of the graph shows its label. The switch needs no script, and an update keeps it.

**Acceptance Criteria:**
- [ ] The page has the switch: a checkbox with the label "Show how links are found", off, in the wrapper of the zoom
  controls and the frame of the graph, outside the parts that an update swaps. The tests read the switch as its id, its
  label and its checked state.
- [ ] With the switch off, no label shows, and the graph shows what it shows today. `visibleTextOf` leaves out the text
  that only the switch shows, so the tests that compare the visible text of the graph keep their expected text.
- [ ] With the switch on, the rule of its id shows the label of each line. The tests take the id from the switch to
  find the rule, and match the wrapper that the rule names around the switch and the graph.
- [ ] A line from the start point of a commit, or of a manual run, shows `recorded`. A line of a need shows
  `from YAML`. A line to a run whose run name names its upstream run shows `exact`.
- [ ] A line to a run of the rule ended last shows `derived` and `wait`, with the time from the end of the upstream run
  to the creation of the run, in the format of a run time. A line to a run of the rule earlier attempt shows `derived`
  and `earlier attempt`, with no wait. The tests of `exact` and `derived` include a run whose run name names no run of
  the commit, for example `Deploy after run 99`.
- [ ] Each label stands at the place that the layout gives its line.
- [ ] The switch hides while there is no graph, and under each rule of the page that hides the zoom controls.
- [ ] The page has no inline script and loads no other script.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the label of each line of the graph and of each box of a run
- `internal/server/templates/commits.html` — the switch, its rule, and the labels of the lines
- `internal/server/commits_view_test.go` — the switch, its rule, each label, and the visible text with the switch off

**Patterns to Follow:**
- `internal/server/templates/commits.html:41-54`
- `internal/server/templates/commits.html:141-148`
- `internal/server/commits_view.go:391-413`
- `internal/server/commits_view.go:469-488`
- `internal/server/commits_view_test.go:1225-1284`
- `internal/server/commits_view_test.go:1843-1885`
- `internal/server/commits_view_test.go:2033-2060`
- `internal/server/commits_view_test.go:2338-2340`

**Testable:** Yes — the tests are written in this task; a browser checks the look.

**Certainty:** high — the zoom of `internal/server/templates/commits.html:41-54` and `:141-142` is a control with no
script and one CSS rule for each id, with its tests at `internal/server/commits_view_test.go:1843-1885` and
`:2033-2060`, and `internal/server/commits_view.go:399-413` gives the lines to the template.

**Blast radius:** low — the look of one page.

**Verification:** `mise exec -- task test:unit` passes. In headless Chrome, with the switch on, each label stands
between the boxes of its line, also at a width of 540 pixels, and an update keeps the switch on.

**Depends on:** Task 1, Task 2

### Task 4: Show the YAML key and the needs of each box of jobs while the switch is on

**Behavior:** With the switch on, each box of jobs shows `jobs.<key>`, and ` · needs ` with the keys that it needs.
A box whose job has no YAML key shows "no YAML key found", and no line of a need goes to it or from it.

**Acceptance Criteria:**
- [ ] With the switch on, a box of one job shows the key line in place of its run time, and a box of more than one job
  shows it in place of its name. With the switch off, each box shows what it shows today.
- [ ] A box whose YAML job needs no job shows `jobs.<key>`. A box whose YAML job needs jobs shows
  `jobs.<key> · needs <key>, <key>`, in the order of the YAML job, with at most 10 needs and then `and N more`.
- [ ] A job whose name matches no key in the YAML shows "no YAML key found", and no line goes to or from its box, also
  with the switch on. So does each job of a run whose workflow file the store does not hold, or whose file is not YAML.
- [ ] A key line too long for its box shows cut with "…", and the whole key line shows in the title of the box.
- [ ] Each key and each need from a workflow file shows as text, never as markup.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the key line of each box of jobs
- `internal/server/templates/commits.html` — the key line and its rule
- `internal/server/commits_view_test.go` — the key line, its bound, "no YAML key found", the cut and the title

**Patterns to Follow:**
- `internal/server/commits_view.go:503-531`
- `internal/server/commits_view.go:544-560`
- `internal/server/templates/commits.html:149-151`
- `internal/server/commits_view_test.go:1563-1612`
- `internal/server/commits_view_test.go:1726-1774`
- `internal/server/commits_view_test.go:1821-1842`
- `internal/layout/graph.go:47-55`
- `task:3`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `newShownJobBox` (`internal/server/commits_view.go:503-531`) cuts the name of a box to its
columns and keeps the whole name for the title, and each box carries its YAML job (`internal/layout/graph.go:47-55`).

**Blast radius:** low — text in the boxes of one page.

**Verification:** `mise exec -- task test:unit` passes. In headless Chrome, with the switch on, each key line fits its
box.

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the switch shows each link

**Behavior:** `docs/server.md` tells the switch, each label of a line, and the key line of each box of jobs.
`docs/design.md` says that the switch needs no script, and names the labels with the kinds of links.

**Acceptance Criteria:**
- [ ] "The Graph" of `docs/server.md` tells the switch: where it stands, that it is off on each page, that it needs no
  script, that an update keeps it, that the next page does not keep it, and that it hides while there is no graph.
- [ ] "The Graph" tells each label and the line it is on. It tells the wait of a line of the rule ended last and its
  format, and that a line of the rule earlier attempt shows that mark with no wait.
- [ ] "The Graph" tells the key line of a box of jobs with the switch on, its bound of 10 needs, "no YAML key found",
  and that such a box has no line of a need.
- [ ] The paragraph that says that a line shows no mark `derived` or `earlier attempt` and no wait between two runs
  (`docs/server.md:1070-1072`) goes. The sentence that the line is solid when the run name names the upstream run stays
  true.
- [ ] "Updates With No Reload" says that an update keeps the switch, as it keeps the zoom.
- [ ] "The Board" of `docs/design.md` says that the switch needs no script, as the zoom does, and its bullet of the lines
  names the labels. The kinds of the table of "How gh-pipeline Finds Each Link" match the labels.

**Affected Files/Modules:**
- `docs/server.md` — "The Graph" and "Updates With No Reload"
- `docs/design.md` — "The Board" and "How gh-pipeline Finds Each Link"

**Patterns to Follow:**
- `docs/server.md:1010-1072`
- `docs/server.md:889-950`
- `docs/design.md:61-79`
- `docs/design.md:437-463`

**Testable:** No — documentation only.

**Certainty:** high — "The Graph" of `docs/server.md:1010-1072` tells each part of the same drawing, and
`docs/design.md:61-79` gives the kind of each link.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/layout/graph.go`, `internal/server/commits_view.go`
and the template. Search `docs/server.md` for "no mark", "no wait between two runs" and "Zoom".

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the wait after an upstream run and the shared marks first (task 1), because the labels of the lines between
  runs need both. The places of the labels next (task 2), because the page has nowhere to put a label without them.
  Then the switch with the labels of the lines (task 3), then the key line of each box of jobs that the same switch
  shows (task 4), then the docs (task 5).
- Story acceptance criteria covered: the switch that labels each line as recorded, from YAML, derived or exact, with the
  wait of a derived line (tasks 1, 2 and 3). The YAML key and the `needs` of each job with the switch on (task 4).
  "no YAML key found" with no `needs` lines (task 4).
