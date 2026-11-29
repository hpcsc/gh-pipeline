## Contents
1. Task 1: Keep the run name of each run in the store of the board
2. Task 2: Draw the line to an upstream run that the run name names solid
3. Task 3: Tell in docs/server.md that the board keeps the run name and draws the exact link solid

## Story Reference

From US-012, "Make the link between two runs exact with the run name", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-012`).

The board draws the exact link to the upstream run that a run name names. The store keeps the run name of each run,
which GitHub gives as `display_title`, so the commits page links a `workflow_run` run under the run that its run name
names, as `gh pipeline` does. The line from that upstream run is solid, and the line of a link of the derived rule
stays dashed. A store of an earlier version drops and creates the tables of the backfill on its first open, and every
repository backfills again.

Story acceptance criteria that this change covers:
- A `workflow_run` run can have `after run <id>` in its run name. When run `<id>` has the same SHA, the two runs link
  with the mark "exact". On the board, the run stands under run `<id>`, with a solid line from it.
- A run name with no `after run <id>` gives the same result as before this story: the graph draws the same boxes and the
  same dashed lines.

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
- The board shows no label of a line and no rule of a selected run: the only sign of an exact link is its solid line.
- No page of the board shows the run name.
- The rule that links the runs, and the marks of `gh pipeline`, stay as they are.
- The store keeps no run of a store of an earlier version over the rebuild: the backfill reads each repository again,
  as it does at each change of version.
- The store keeps the run name that GitHub gives for each state of a run; it does not read the run name of a run again
  when nothing else of the run changed.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- On main before this change, `pipeline.Run.RunName` holds the run name that GitHub gives as `display_title`,
  `github.Client` and `github.ReadRunChange` fill it, and `pipeline.New` links a `workflow_run` run to the run that its
  run name names with the rule `pipeline.NamedInRunName`. The commits view builds its pipelines with the same
  `pipeline.New` on the runs that `store.Store.Runs` gives (`internal/server/commits_view.go:166-176`, `:196`, `:216`,
  `:237`).
- `internal/store/store.go`: the table `runs` (`:67-85`) has no column for the run name. `keepRun` (`:450-481`) inserts
  a new run; `keepNewerState` (`:483-500`) updates a run at a newer state; `runsWithoutJobs` (`:730-754`) and
  `runsNotCompleted` (`:764-789`) read the runs. `version` (`:26`) is 6, and `rebuildOlderTablesIn` (`:1451-1475`) drops
  and creates the tables of the backfill for a store of an earlier version. Commit 8713616 moved the version from 5 to 6
  with a new column, and changed the rebuild test at `internal/store/store_test.go:205-227` and the test of a newer
  version at `:280-298`.
- Every writer of a run goes through `keepRun`: the backfill, the worker of webhooks and the poll (learning "Every writer
  of a run keeps it at the newer state, the backfill too"). Each must keep the run name of the run that it gives.
- The tests of `internal/server` and `internal/poll` that post a recorded `workflow_run` payload expect the runs of
  `recordedCI` (`internal/server/worker_test.go:3118-3139`, `internal/poll/repository_poller_test.go:3317-3330`), and
  the payloads hold `"display_title": "Add a retry to the payment client"`, so those expected runs get that run name.
  The fakes of GitHub serve runs with no `display_title` (`runJSON`, `internal/server/setup_test.go:1369-1375` and
  `internal/poll/fake_github_test.go:435-441`). Serve the run name of each run that they answer as `display_title`, so a
  run with a run name reads back with it (learning "A field that github.Client maps and the store does not keep makes
  the poll write each job again", about a fake that hid a field).
- `internal/layout/graph.go:193-232`: `placeBand` adds a line from each upstream run to each downstream run with
  `Dashed: true` at `:217`; `Line.Dashed` (`:81-87`) gives the class `dashed` in
  `internal/server/templates/commits.html:145`. Tests of `internal/layout` assert the rules of a placement, not its
  pixels (learning "Tests of internal/layout assert the rules of a placement, not its pixels"); the line test is
  `internal/layout/graph_test.go:87-103`.
- `internal/server/commits_view_test.go:1225-1244` keeps runs and a workflow file with `KeepCommit`, reads the page, and
  checks the lines with `drawingOf(...).lineEnds()`.
- `docs/server.md:557-572` gives each version of the tables and what its first start backfills; `:1015-1026` gives the
  lines of the graph; `:1067-1068` says that a line shows no rule; `:2168-2176` names the first start on tables of
  version 6. `docs/design.md:403` lists `display_title` in the table `runs`, and `:447` says that the line between two
  runs is dashed because the link is derived.
- From `tasks/learnings.md`: a test of `internal/server` runs the board in `testing/synctest`; a test of `internal/store`
  makes the store fail with a trigger or a renamed table; run the suite through `mise exec -- task test:unit`; each test
  file starts with the `unit` build tag.
- Words: the column of the table `runs` is `run_name`, the word of the field `RunName`. "Exact link" is a link whose
  upstream run the run name of the downstream run names.

## Tasks

### Task 1: Keep the run name of each run in the store of the board

**Behavior:** The store keeps the run name of each run that the backfill, a webhook delivery or a poll gives it, and
gives it back with the runs of a commit and with the runs that have not completed. A store of an earlier version drops
and creates the tables of the backfill on its first open, so every repository backfills again.

**Acceptance Criteria:**
- [x] A run that the store keeps comes back from `Runs` with its run name, and `RunsNotCompleted` gives the run name of
  a run that has not completed.
- [x] A newer state of a run that the store holds keeps the run name of that state.
- [x] A store of version 6 opens with no commit, run, job, workflow file, deployment or backfill, its installations,
  repositories and deliveries as they were, every repository to backfill, and version 7.
- [x] A store whose version is above 7 is refused with a message that names the file and its version, and the open
  changes nothing in it.
- [x] The run of a `workflow_run` delivery reaches the store with the run name of its payload, through the worker and
  through the board in the poll mode; the fakes of GitHub serve the run name of each run as `display_title`.

**Affected Files/Modules:**
- `internal/store/store.go` — the column `run_name`, its keep, its reads and the version of the tables.
- `internal/store/store_test.go` — the run name of a kept run, and the tests of the versions.
- `internal/server/worker_test.go` — the run name of the expected runs of a recorded payload.
- `internal/server/setup_test.go` — the run name of a run that the fake GitHub answers.
- `internal/poll/repository_poller_test.go` — the run name of the expected runs of a recorded payload.
- `internal/poll/fake_github_test.go` — the run name of a run that the fake GitHub answers.

**Patterns to Follow:**
- `internal/store/store.go:67-85`
- `internal/store/store.go:450-500`
- `internal/store/store.go:730-789`
- `internal/store/store.go:1451-1475`
- `internal/store/store_test.go:205-227`
- `internal/store/store_test.go:280-298`
- `internal/server/worker_test.go:3118-3139`
- `internal/server/setup_test.go:1369-1375`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — commit 8713616 added a column and moved the store from version 5 to 6, with the rebuild test at
`internal/store/store_test.go:205-227`.

**Blast radius:** high — a schema migration: the first start of each board on version 7 drops and creates the tables of
the backfill and backfills every repository again, at the cost of calls to GitHub, and a server of version 6 then
refuses the store.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Draw the line to an upstream run that the run name names solid

**Behavior:** The graph draws the line from an upstream run to a downstream run solid when the run name of the
downstream run names the upstream run, and dashed when the derived rule found the link. The commits page links such a
run under the run that its run name names.

**Acceptance Criteria:**
- [x] `layout.Place` gives a solid line from an upstream run to a downstream run with the rule named in run name, and a
  dashed line for the rules ended last and earlier attempt; the test of the dashed line passes unchanged.
- [x] The page of a commit whose store holds two upstream runs and a Deploy run whose run name names the one that ended
  first draws Deploy in the next column after the named run, with a solid line from it, where the derived rule picks the
  run that ended last.
- [x] The page of a commit whose runs have no `after run <id>` draws the same boxes and dashed lines as before: the test
  of the dashed line of the page passes unchanged.

**Affected Files/Modules:**
- `internal/layout/graph.go` — the dash of the line from an upstream run.
- `internal/layout/graph_test.go` — the solid line of an exact link.
- `internal/server/commits_view_test.go` — the page of a commit with an exact link.

**Patterns to Follow:**
- `internal/layout/graph.go:193-232`
- `internal/layout/graph_test.go:87-103`
- `internal/server/commits_view_test.go:1225-1244`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `placeBand` at `internal/layout/graph.go:217` sets the dash of each line from an upstream run, and
`internal/server/commits_view_test.go:1225-1244` checks the lines of the page.

**Blast radius:** low — the look of a line on a page.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Tell in docs/server.md that the board keeps the run name and draws the exact link solid

**Behavior:** `docs/server.md` gives version 7 of the tables and what its first start backfills, and the solid line of a
link that the run name names. `docs/design.md` gives the run name in the table `runs` and the two kinds of line.

**Acceptance Criteria:**
- [x] "The Store" of `docs/server.md` says that the tables of version 7 are the first with the run name of a run, and
  that the first start of a server with version 7 on a store of version 6 or older backfills each repository again.
- [x] The bullets of the graph in `docs/server.md` say that the line from an upstream run is dashed when the rule finds
  the link, and solid when the run name of the downstream run names the upstream run, with a link to
  [the upstream run](cli.md#the-upstream-run).
- [x] The sentence that a line shows no rule says what the solid line shows, and that a line shows no mark "derived" or
  "earlier attempt" and no wait.
- [x] Each sentence of `docs/server.md` that names the first start on tables of version 6 is still true with version 7.
- [x] `docs/design.md` lists the run name in the table `runs` in place of `display_title`, and says that the line
  between two runs is dashed for a derived link and solid for an exact link.
- [x] "The Upstream Run" of `docs/design.md` no longer says that the store of the board keeps no run name and that the
  board links each run with the derived rule: it says that the board links a run to the run that its run name names,
  as `gh pipeline` does (decision 3 of the story).

**Affected Files/Modules:**
- `docs/server.md` — "The Store", the lines of the graph, and "The Calls to GitHub".
- `docs/design.md` — "The Upstream Run", "The Store" and "The Board".

**Patterns to Follow:**
- `docs/server.md:557-572`
- `docs/server.md:1015-1026`
- `docs/design.md:395-412`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:557-572` gives each version of the tables with the column that it adds.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/store/store.go` and `internal/layout/graph.go`.

**Depends on:** Task 2

## Summary

- 3 tasks.
- Order: the store keeps the run name first (task 1), because the board can find no exact link without it; then the
  solid line and the page that shows it (task 2); then the docs (task 3).
- Story acceptance criteria covered: the exact link on the board (tasks 1 and 2), and the same graph for a run name with
  no `after run <id>` (task 2).
- Three tasks are the whole behaviour: one column, one line and their docs. The store task has the high blast radius;
  the line task alone would change nothing on a page, because no run reaches the board with a run name before task 1.
