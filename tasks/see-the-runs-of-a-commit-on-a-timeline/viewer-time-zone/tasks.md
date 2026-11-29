## Contents
1. Task 1: Show the time of each push in the time zone of the viewer
2. Task 2: Show the time of each deploy on the environments page in the time zone of the viewer
3. Task 3: Tell in docs/server.md that the board shows each time in the time zone of the viewer

## Story Reference

From US-011, "See the runs of a commit on a timeline", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-011`).

The board shows each clock time in the time zone of the viewer. A page of the board writes each clock time as an HTML
`time` element: its `datetime` is the time in UTC in RFC 3339 form, and its text is the time in UTC in the one layout
of the board, for example `2026-11-20 09:14 UTC`. The script of the board writes each such time in the same layout in
the time zone of the browser, with the short name of that zone in place of `UTC`, for example `2026-11-20 20:14 AEDT`.
It does this when the page loads and after each swap of an update. A browser that runs no script shows the time in UTC.
The times are the time of each push on the page of a repository and of a commit, and the time of each deploy on the
environments page.

Story acceptance criterion that this change covers:
- All times show in the time zone of the viewer.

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
- A message of a refusal of GitHub that names the time when a rate limit resets keeps the time in its text:
  `internal/github` writes that message for the CLI, the log and the board.
- The board keeps no time zone of a viewer and asks for none: the browser gives the zone. A viewer cannot choose
  another zone on the board.
- Durations do not change: run times, waits and "Running for" have no time zone.
- The store, the log, `gh pipeline` and the JSON of the CLI keep their times in UTC.
- The board shows no time with seconds and no time with no date: each time has the one layout of the board.

**Deferred:** None. This change ends where its criterion ends.

## Codebase Context

- `internal/server/commits_view.go:22` holds `shownTimeLayout` (`2006-01-02 15:04 UTC`). `pushRowsOf`
  (`:191-202`) gives each push row the time of its newest commit as text in that layout (`:197`), and the row of
  `templates/commits.html:113-117` shows it in the line of the short SHA (`:114`).
- `internal/server/environments_view.go:96-101` gives the live commit of each row its `DeployedAt` as text in the
  same layout (`:100`), and `templates/environments.html:67` shows it in the column "Deployed".
- `internal/server/scripts/board.js:20-46`: the script of the board. `countDurations` changes each element with
  `data-seconds` at the load and every second, and the script runs it again on `htmx:oobAfterSwap`. Both pages load it
  (`commits_view.go:68`, `environments_view.go:51`), and the content policy allows only the scripts of the board
  (`boardScriptsPolicy`, `commits_view.go:28`). The page of a repository swaps `#commits` on each update, and the
  environments page swaps `#environments` (`environments.html:58`).
- `docs/design.md:441-442` says that plain JavaScript shows times in the time zone of the viewer.
- Tests: `internal/server/commits_view_test.go:272-290` checks the time in UTC of each push; it keeps a commit whose
  time has the zone AEDT, so the UTC text is a conversion. `internal/server/environments_view_test.go:115-140` checks
  the time in UTC of each row. No Go test runs `board.js`: a browser check does, with a dump test and headless Chrome
  (learning "Look at a page of internal/server with a dump test and headless Chrome"). Remove each temporary test with
  `/bin/rm -f`.
- From `tasks/learnings.md`: run the suite through `mise exec -- task test:unit`; each test file starts with the
  `unit` build tag; html/template reads only exported fields, so the planned design names the fields of each template
  data type (learning "Plan the template data types of a page of internal/server in its design").
- Words: a time of the board is a clock time that a page shows. The time zone of the viewer is the zone of the
  browser that shows the page.

## Tasks

### Task 1: Show the time of each push in the time zone of the viewer

**Behavior:** Each row of the pushes gives the time of its newest commit as a `time` element, with the time in UTC
as its `datetime` and its text. The script of the board writes each `time` element of a page in the time zone of the
browser, when the page loads and after each swap of an update.

**Acceptance Criteria:**
- [x] Each push row holds a `time` element whose `datetime` is the time of its newest commit in UTC in RFC 3339 form,
  also for a commit whose time has another zone, and whose text is that time in UTC in the layout of the board.
- [x] The test of the pushes in UTC passes on the text of the page, so a browser with no script shows UTC.
- [x] In a browser, the script writes each `time` element of the page in the layout of the board in the time zone of
  the browser, with the short name of that zone in place of `UTC`, at the load of the page.
- [x] In a browser, a push row that an update swaps in shows its time in the time zone of the browser.
- [x] A `time` element whose `datetime` is not a time keeps its text.

**Affected Files/Modules:**
- `internal/server/scripts/board.js` — the time of each `time` element in the time zone of the browser
- `internal/server/commits_view.go` — the time of a push row as a time of the board
- `internal/server/templates/commits.html` — the `time` element of a push row
- `internal/server/commits_view_test.go` — the `time` element of each push row

**Patterns to Follow:**
- `internal/server/scripts/board.js:20-46`
- `internal/server/commits_view.go:191-202`
- `internal/server/commits_view.go:351-359`
- `internal/server/commits_view_test.go:272-290`
- `internal/server/commits_view_test.go:1900-1926`

**Testable:** Yes — the tests check the `time` element of each row; a browser checks the script.

**Certainty:** medium — `internal/server/scripts/board.js:20-46` changes marked elements at the load and after each
swap; the variation is a time in the time zone of the browser, which no script of the board formats yet.

**Blast radius:** low — the text of a time on a page.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome with a time zone other than UTC the time
of each push shows in that zone, also after an update.

**Depends on:** None

### Task 2: Show the time of each deploy on the environments page in the time zone of the viewer

**Behavior:** The environments page gives the time of the deploy of each row as a `time` element, with the time in
UTC as its `datetime` and its text, so the script of the board shows it in the time zone of the browser.

**Acceptance Criteria:**
- [ ] The column "Deployed" of each row with a live commit holds a `time` element whose `datetime` is the time of the
  deploy in UTC in RFC 3339 form, and whose text is that time in UTC in the layout of the board.
- [ ] The tests of the rows in UTC pass on the text of the page.
- [ ] In a browser, the time of each deploy shows in the time zone of the browser, also after an update swaps the
  table.

**Affected Files/Modules:**
- `internal/server/environments_view.go` — the time of a deploy as a time of the board
- `internal/server/templates/environments.html` — the `time` element of the column "Deployed"
- `internal/server/environments_view_test.go` — the `time` element of each row

**Patterns to Follow:**
- `internal/server/environments_view.go:96-101`
- `internal/server/environments_view_test.go:115-140`
- `task:1`

**Testable:** Yes — the tests check the `time` element of each row; a browser checks the script.

**Certainty:** high — task 1 gives a push row its `time` element, and the environments page uses the same layout
(`internal/server/environments_view.go:100`).

**Blast radius:** low — the text of a time on a page.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome with a time zone other than UTC the time
of each deploy shows in that zone.

**Depends on:** Task 1

### Task 3: Tell in docs/server.md that the board shows each time in the time zone of the viewer

**Behavior:** `docs/server.md` says that each page of the board shows its times in the time zone of the browser, and
in UTC with no script.

**Acceptance Criteria:**
- [ ] The bullet of a push in "The Page of a Repository" says that the time shows in the time zone of the viewer, and
  in UTC in a browser that runs no script.
- [ ] The environments page says the same of the time of a deploy, in place of "in UTC".
- [ ] The paragraph of the scripts of the board says that the script of the board also shows each time in the time
  zone of the viewer.
- [ ] The same paragraph names each page that runs the scripts of the board: the page of a repository, the page of a
  commit and the environments page. Of the other pages, it says that only the setup page allows a script: its one
  inline script.
- [ ] The sentence on the reset of a rate limit stays as it is, and no sentence says that a message shows its time in
  the time zone of the viewer.
- [ ] The statement of `docs/design.md` that plain JavaScript shows times in the time zone of the viewer is true; it
  does not change.

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository", "The Graph" (the scripts) and "The Environments Page"

**Patterns to Follow:**
- `docs/server.md:799`
- `docs/server.md:1062-1068`
- `docs/server.md:1144-1150`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:799` and `:1148` name the time of each page.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/server/scripts/board.js` and the templates.

**Depends on:** Task 2

## Summary

- 3 tasks.
- Order: the script and the first page that gives it a time (task 1), because the script changes nothing without a
  `time` element; then the second page (task 2); then the docs (task 3).
- Story acceptance criterion covered: all times show in the time zone of the viewer (tasks 1 and 2).
- Three tasks are the whole behaviour: one script rule, two pages that give it their times, and their docs.
