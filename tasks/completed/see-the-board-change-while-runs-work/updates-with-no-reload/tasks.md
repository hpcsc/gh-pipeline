## Contents
1. Task 1: Count up the run times of the runs and jobs in progress with a script of the board
2. Task 2: Stream the updates of a repository to a signed-in viewer who can read it
3. Task 3: Send an update to the open pages of a repository after each change that the worker keeps
4. Task 4: Change the parts of the page on each update, and keep the selected commit and the zoom
5. Task 5: Document the updates of the board

## Story Reference

From US-009, "See the board change while runs work", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-009`).

An open page of a repository changes with no reload. After the worker keeps a change of a repository, the server
sends an update to each open page of that repository, as a server-sent event that carries no data. On each update,
htmx fetches the page of the commit that the page shows and swaps the parts that change: the list of pushes and open
pull requests, the header of the selected commit, the graph and the other runs. The selected commit, the zoom that the
viewer chose and the scroll of the graph stay. The run times of the runs and jobs in progress count up each second.
When the connection drops, the page tells it, connects again and shows the newest state.

The scripts come from the binary, with no build step and no other host: htmx and its SSE extension as the files that
their projects publish, and one script of the board. The page of a repository gets a content security policy that
allows only scripts of the board's own address and connections to it.

Story acceptance criteria that this change covers:
- A new run or job shows on an open page within 10 seconds after GitHub sends its webhook.
- Status icons change, and the run times of runs in progress count up, with no reload.
- A new push shows at the top of the commit list.
- When the connection to the server drops, the page connects again and shows the newest state.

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
- The page `/` and the setup pages do not change with no reload, and keep their content security policies.
- An update carries no data of a repository: the page fetches what it shows with the rules of the page.
- A backfill sends no update: a reload shows what it kept.
- The times of the commits stay in UTC: no script shows them in the time zone of the viewer.
- The zoom still needs no script, and the page does not keep the zoom from one page to the next.
- No sign-in comes back after a restart of the server: the viewer reloads the page and signs in again.
- No test runs the scripts in Go: the tests check the markup, the headers and the files that the scripts read and
  that the server sends, and a browser checks the count and the swaps.

**Deferred:**
- None.

## Codebase Context

- `internal/server/server.go:25`: `contentPolicy` (`default-src 'none'; style-src 'unsafe-inline'; frame-ancestors
  'none'; base-uri 'none'`) goes on every answer in `ServeHTTP` (`:163-176`). The setup page sets its own policy with
  the hash of its one inline script (`internal/server/setup.go:45-56`). `internal/server/commits_view_test.go:1608-1619`
  pins the policy of the page of a repository and checks that it has no script.
- `internal/server/server.go:120-157`: `Run` serves with a `WriteTimeout` of 60 seconds, and on a stop calls
  `Shutdown` with a grace of 20 seconds; a request still in progress after the grace makes `Run` return an error and
  the command exit with 1 (`docs/server.md:34-36`, `internal/server/server_test.go:238-284`).
- `internal/server/server.go:178-189` and `internal/server/sign_in.go:92-116`: every path except the sign-in, the
  webhooks and the setup before it ends needs a sign-in; a GET with no sign-in goes to `/signin`, which keeps the path,
  and any other method gets 401.
- `internal/server/commits_view.go:52-136`: the page of a repository and of a commit reads the viewer's list with
  `signIns.readList` (`internal/server/sign_in.go:191-205`) and answers 404 to a viewer whose list does not hold the
  repository. It selects the newest push when the address names no commit.
- `internal/server/templates/commits.html:101-150`: the list is `section.commits`, the selected commit is
  `section.commit` with its header (`.sha`, `h3`, `.meta`, `.stats`), the `.zoomable` wrapper with the zoom controls and
  the `.frame` around `svg.graph`, and the list `.other-runs`. The zoom is radio buttons and one
  `.zoomable:has(#zoom-N:checked)` rule each (`:47-51`); the tests read them at
  `internal/server/commits_view_test.go:1553-1606`.
- `internal/server/commits_view.go:307-319`, `:400-478`: `selectedCommit.Duration`, `shownRunBox.RunTime` and
  `shownJobBox.RunTime` are text from `text.Duration` and `text.RunTimeOrStatus`
  (`internal/cli/text/text.go:128-158`): `45s`, `3m 07s`, `1h 02m`. `pipeline.Run.RunTime`, `pipeline.Job.RunTime` and
  `pipeline.Pipeline.Duration` give the duration and whether it runs to now.
- The worker (`internal/server/worker.go`) keeps runs, jobs, the commits of a push and pull requests from their
  deliveries, one delivery at a time; it takes a signal through a channel of one (`worker.go:35-40`), and signals the
  backfill loop after an installation change (`worker.go:349`). Each pull request write goes through
  `backfiller.writeDelivered` (`worker.go:307-309`, `:317-322`), so an update after a pull request follows
  `keepOpenPullRequest` and `closePullRequest`.
- htmx 2 and its SSE extension (`htmx-ext-sse`) are published on npm with BSD Zero Clause licenses. htmx reads its
  settings from a `meta name="htmx-config"` element: `allowEval`, `allowScriptTags`, `historyEnabled`,
  `selfRequestsOnly`. The SSE extension connects again with a growing wait after the connection drops.
- `tasks/learnings.md`: test a no-script control through its ids, its wrapper and its rule; look at a page with a dump
  test and headless Chrome (a script of the page must be beside the dumped file); a test that reads the log of a
  running board uses `runningLog`; a change to the route or the sign-in rule of a path can break the serve tests of
  `internal/cli`; the audit of a browser flow finds what tests of one request miss; plan the exported fields of the
  template data types; `internal/cli/text` owns the marks that the CLI and the board share.
- Words: an "update" is what the server sends to the open pages of a repository after the board changes it
  (`docs/design.md:30`, `:232`, `:301-302`). A "stream" is the one long answer that carries the updates to one page. A
  page "follows" the updates of its repository.

## Tasks

### Task 1: Count up the run times of the runs and jobs in progress with a script of the board

**Behavior:** The run time of each run and each job in progress, and "Running for" of a pipeline that has not
completed, count up each second on the page with no reload. The server sends the script of the board from the binary,
and the page of a repository allows only the scripts of the board's own address.

**Acceptance Criteria:**
- [x] Each run time that runs to now (a run or a job in progress, a pipeline that has not completed) carries its whole
  seconds at the time of the page. The script of the board adds to them each second the seconds since the page showed
  that part, in the format of `text.Duration`. A completed, queued or skipped run time does not change.
- [x] The count does not use the clock of the viewer's computer: a clock that is minutes off counts the same.
- [x] The server sends each script of the board from the binary at an address that holds the hash of its content, with
  a JavaScript content type, `X-Content-Type-Options: nosniff`, and a cache of one year. A script needs no sign-in,
  before or after the setup. An address of no script answers 404.
- [x] The page of a repository and of a commit gets the policy `default-src 'none'; script-src 'self'; style-src
  'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'`, and has no inline script.
- [x] Every other page keeps the policy of every page, and the setup page keeps its own. Every answer carries
  `X-Content-Type-Options: nosniff`. Every path other than the scripts keeps its sign-in rule.

**Affected Files/Modules:**
- `internal/server/scripts.go` — new: the scripts of the board from the binary, and their addresses
- `internal/server/scripts/board.js` — new: the count of the run times
- `internal/server/server.go` — the route of the scripts, their sign-in rule, `nosniff` on every answer
- `internal/server/commits_view.go` — the policy of the page, the run times that count, the address of the script
- `internal/server/templates/commits.html` — the run times that count, the script element
- `internal/server/server_test.go` — the scripts and the headers
- `internal/server/commits_view_test.go` — the policy and the run times that count

**Patterns to Follow:**
- `internal/server/setup.go:45-56`
- `internal/server/server.go:163-189`
- `internal/server/commits_view.go:400-478`
- `internal/cli/text/text.go:128-158`
- `internal/server/commits_view_test.go:1608-1619`
- `internal/server/server_test.go:389-403`

**Testable:** Yes — the tests check the headers, the served script and the marked run times; a browser checks the
count.

**Certainty:** medium — `internal/server/setup.go:45-56` runs one script under its own policy; the variation is a
script file that the server sends from the binary, with a timer.

**Blast radius:** high — a change of the Content-Security-Policy header of a page that shows private data, and a path
that needs no sign-in.

**Verification:** `mise exec -- task test:unit` passes, and in a browser the run time of a run in progress counts up.

**Depends on:** None

### Task 2: Stream the updates of a repository to a signed-in viewer who can read it

**Behavior:** `/repositories/{owner}/{name}/updates` answers the same viewers as the page of the repository with a
stream of server-sent events: one update at once, then an update each time the board changes the repository.

**Acceptance Criteria:**
- [x] A signed-in viewer whose list holds the repository gets a stream with the content type `text/event-stream`, no
  copy in a cache, and no buffer in a proxy. The first event of the stream is an update.
- [x] Any other signed-in viewer gets 404 and no stream, also when the store holds the repository. A request with no
  sign-in gets 401, sets no cookie and does not go to `/signin`.
- [x] Updates that come while a stream writes count as one, and a stream sends at most one update each second. An
  update of one repository reaches only the streams of that repository.
- [x] A stream sends a comment line at least every 30 seconds, and stays open past the write timeout of the server.
- [x] A stream ends at its next line after the sign-in of its viewer ends, by a sign-out or the expiry of the token.
- [x] A stop of the server ends each stream at once: `Run` returns no error within the grace, also with streams open.

**Affected Files/Modules:**
- `internal/server/updates.go` — new: the updates of each repository to the streams that follow them
- `internal/server/commits_view.go` — the stream of the updates of a repository
- `internal/server/server.go` — the route, the 401 of the stream, the end of the streams at a stop
- `internal/server/updates_test.go` — new

**Patterns to Follow:**
- `internal/server/commits_view.go:52-82`
- `internal/server/sign_in.go:92-116`
- `internal/server/server.go:120-157`
- `internal/server/server_test.go:238-284`
- `internal/server/worker.go:35-40`

**Testable:** Yes — read streams of a running board with signed-in cookies, as a browser does.

**Certainty:** low — the first answer of the server that stays open; no instance here of a stream, of a write deadline
for one answer, or of an end of answers at a stop.

**Blast radius:** high — authorization: a new path that must hold to the viewer's repositories.

**Verification:** `mise exec -- task test:unit` passes, and a stream read by hand stays open for two minutes with its
comment lines.

**Depends on:** None

### Task 3: Send an update to the open pages of a repository after each change that the worker keeps

**Behavior:** After the worker keeps a run, a job, the commits of a push or a pull request, each stream of that
repository gets an update within a second.

**Acceptance Criteria:**
- [x] After the worker keeps the change of a `workflow_run`, `workflow_job`, `push` or `pull_request` delivery, each
  stream of the repository of the change gets an update within a second.
- [ ] A delivery that changes nothing, for example a run of a commit that the store does not hold, sends no update.
  The streams of other repositories get none.
  Not met in full: a delivery of an older or repeated state of a run or a job that the store holds still sends an
  update, and the page fetches the same state. The example holds, and docs/server.md states the limit. Decision 14
  of the orchestrator lands the branch with it.
- [x] Fifty `workflow_job` deliveries of one run in a few seconds give at most one update each second on a stream.
- [x] An update takes the ID of a repository, so any part of the server that changes the store can send one.

**Affected Files/Modules:**
- `internal/server/worker.go` — send an update after each kept change
- `internal/server/worker_test.go`
- `internal/server/server.go` — give the updates to the worker

**Patterns to Follow:**
- `internal/server/worker.go:35-40`
- `internal/server/worker.go:349`
- `internal/server/worker_test.go:233-245`
- `task:2`

**Testable:** Yes — post deliveries to a running board, and read a stream of the repository.

**Certainty:** medium — `internal/server/worker.go:349` signals the backfill loop after a change; the variation is an
update to many streams, by repository.

**Blast radius:** low — a signal with no data.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Change the parts of the page on each update, and keep the selected commit and the zoom

**Behavior:** The page of a repository follows the updates of its repository with htmx and its SSE extension. On each
update it fetches the page of the commit that it shows and swaps the parts that change. The viewer sees each new push,
run and job, and each change of state, with no reload.

**Acceptance Criteria:**
- [x] On each update the page fetches the page of the commit that it shows, or the page of the repository when it shows
  no commit, and swaps the list of pushes and open pull requests, the header of the selected commit, the graph and the
  other runs.
- [x] A new push shows at the top of the list with no reload. The selected commit stays the commit that the page
  shows, and its row stays marked. A page with no commit shows the newest push, selected, when the first push comes.
- [x] A new run or job, and each change of state, shows in the header, on the graph and in the icons of the rows with
  no reload, within 10 seconds after GitHub sends the webhook.
- [x] The zoom that the viewer chose and the scroll of the graph in its frame stay after an update: the zoom controls
  and the frame are not swapped. A selected commit that gets its first run shows its graph, fitted, with no reload.
- [x] The run times go on counting from the values of the swapped parts.
- [x] An answer other than 200, for example after the sign-in ended, leaves the page as it was.
- [x] When the connection to the board drops, the page shows that it lost the connection and connects again. When it
  connects again, the note goes and the page shows the newest state. While the connection stays lost, the note asks the
  viewer to reload the page, which signs in again after a restart of the server.
- [x] htmx and its SSE extension come from the binary as scripts of the board, and each is the file that its project
  publishes for its version, as a test checks with the hash that the project publishes. htmx runs no expression of an
  attribute and no script of a swapped part, sends requests only to the board, and keeps no copy of the page in the
  storage of the browser.
- [x] The policy of the page of a repository adds `connect-src 'self'`; the other pages keep theirs.

**Affected Files/Modules:**
- `internal/server/scripts/htmx.min.js` — new: the file of htmx 2, as published
- `internal/server/scripts/htmx-ext-sse.js` — new: the file of the SSE extension, as published
- `internal/server/scripts/board.js` — the note of the lost connection
- `internal/server/scripts.go` — the two published files
- `internal/server/templates/commits.html` — the parts that an update swaps, with stable ids; the follow of the stream;
  the settings of htmx; the note
- `internal/server/commits_view.go` — the addresses to fetch and to follow, and the policy
- `internal/server/commits_view_test.go`
- `internal/server/server_test.go` — the hashes of the published files

**Patterns to Follow:**
- `internal/server/templates/commits.html:101-150`
- `internal/server/commits_view_test.go:1553-1606`
- `internal/server/commits_view.go:52-136`
- `task:1`
- `task:2`

**Testable:** Yes — the tests check the parts, their ids, the controls that stay outside them, the addresses, the
settings, the policy and the published files; a browser checks the swaps, the zoom and the connection.

**Certainty:** low — a new dependency (htmx and its SSE extension), and a swap of parts that keeps the zoom controls and
the frame, with no instance here.

**Blast radius:** high — the Content-Security-Policy of the page changes again, and the page runs code from outside the
repository.

**Verification:** `mise exec -- task test:unit` passes, and in a browser on a running board a `workflow_run` delivery
changes the graph with the zoom kept, and a stop and a start of the connection show the note and then the newest state.

**Depends on:** Task 1, Task 3

### Task 5: Document the updates of the board

**Behavior:** `docs/server.md` tells how the page of a repository changes with no reload, the stream of the updates,
the scripts and the policy of the page; `docs/design.md` tells how an update reaches a page.

**Acceptance Criteria:**
- [x] "The Page of a Repository" says that the page changes with no reload, and that the run times in progress count
  up.
- [x] A section tells the stream of the updates of a repository: its address, who can open it, the answer with no
  sign-in, one update at once and at most one each second, the comment lines, its end, and what the page does when the
  connection drops.
- [x] "The Graph" no longer says that the page has no script: the zoom needs no script, and the page runs only the
  scripts of the board, with the policy of the page.
- [x] "The Proxy in Front of the Server" says that the proxy must not buffer the stream, and that a proxy with HTTP/2
  lets a browser keep more than six pages of the board open.
- [x] `docs/design.md` "The Board" tells that an update carries no data and that the page fetches the parts that it
  shows, and "The Stack" names the SSE extension of htmx, served from the binary.

**Affected Files/Modules:**
- `docs/server.md`
- `docs/design.md`

**Patterns to Follow:**
- `docs/server.md:495-503`
- `docs/server.md:81-93`
- `docs/design.md:299-304`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:495-503` documents the graph and its policy in the same form.

**Blast radius:** low — documentation.

**Verification:** Each statement matches the tests of Tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks. The count of the run times (Task 1) brings the scripts of the board and the policy of the page, and has a
  behaviour of its own. The stream (Task 2) and the updates of the worker (Task 3) come before the page that follows
  them (Task 4), and the documentation closes it (Task 5).
- Story criteria covered: the no-reload half of the new run or job within 10 seconds, of the status icons and run
  times, and of the new push at the top of the list; and the connection again after a drop, with the newest state.
- Tasks 2 and 4 are `low` certainty: the first answer of the server that stays open, and the first dependency of the
  board that runs in the browser. Tasks 1, 2 and 4 are `high` blast radius: two changes of the content security policy
  of a page with private data, a path that needs no sign-in, and a new path that must hold to the viewer's
  repositories.
