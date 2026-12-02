## Contents
1. Task 1: Record the outcome of each read of the board from GitHub
2. Task 2: Show the note of failed reads on each page of a repository
3. Task 3: Show the note when a read of the poll fails, with an update to each open page
4. Task 4: Record the reads of the backfill and the worker
5. Task 5: Tell in docs/server.md and docs/design.md that each page of a repository shows a note while the reads fail

## Story Reference

From US-028, "See how old the data on the board is", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-028`).

The board records the outcome of each read that its backfill, its worker and its poll make from GitHub. While the
newest of those reads failed, the page of each repository, the page of each of its commits and its environments page
show a note: the board cannot reach GitHub, and the data is from the time of the last successful read. The note shows
at the first failed read, and goes at the next successful read, with no reload. The runs and the jobs on the page keep
the state of the last successful read.

Story acceptance criteria that this change covers:
- When the reads of the board from GitHub fail, the page of each repository and its environments page show a note.
  The note says that the board cannot reach GitHub, and it gives the time of the last successful read, for example "The
  board cannot reach GitHub. The data is from 14:05."
- The note shows within 2 minutes after the reads start to fail. It goes away with no reload after the next successful
  read. (For the reads that the backfill, the worker and the poll make.)
- The note is different from the note that the browser lost the connection to the board. So a viewer can tell which
  connection failed: from the browser to the board, or from the board to GitHub.
- The runs and the jobs on the page keep the state of the last successful read. The board does not show them as failed
  or as gone.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run, and no approval of a deploy.
  - A board for a team that reads with the token of one person. A board that more than one person uses needs the
    GitHub App.
  - Logs. The board and the CLI link to GitHub for them. The error annotations of US-025 are not logs.
  - Alerts, and charts of trends over many weeks. US-029 gives numbers to the tools of an operator, and the board
    itself sends no alert.
  - CI systems other than GitHub Actions.
- An address that tells whether the board works, and numbers about its reads from GitHub.
- `/` shows no note, because it follows no updates.
- The reads of the setup, of the sign-in, of the list of the repositories of each viewer, of the installations in the
  poll mode and of the redelivery of failed deliveries do not change the note. Each keeps its own message or log line.
- The board has one note for all its repositories, from the reads of all of them.
- The board writes no log line when the note starts or ends. Each job keeps its own log line of a failed read.
- The record is in the memory of the board. After a start, the note has no time of a successful read until a read
  succeeds, and it gives the time of the start.
- A start of the local mode that cannot read its repositories from GitHub still stops, as before.
- The note of a lost connection keeps its words.
- A backfill that a failed read stopped starts again within the hour, as before, also when the reads succeed again
  before then.
- The run time of a run in progress keeps its count up while the reads fail.
- When only some reads fail, for example the reads of one path of the API, the note shows at each failed read and goes
  at each successful one.

**Deferred:**
- A read that a rate limit refuses, by an answer of GitHub or by the stop of the local mode at one half of the limit of
  the token, shows no note, and does not change the time of the last successful read.
- The board reads GitHub only for the data of its repositories, so the note changes only at a read of the backfill, the
  worker or the poll. A board with webhooks that gets no delivery shows no note while GitHub gives no answer, and a
  note that one failed read showed stays until the next read of the board.

## Codebase Context

- Each read of the data of the repositories goes through a copy of `config.HTTPClient`. `newClients`
  (`internal/server/clients.go:20-24`) gives the clients of the backfill (`internal/server/server.go:142`), of the poll
  mode (`:152`) and of the worker (`internal/server/worker.go:29`), which get the config through `newWorker`
  (`server.go:160`). `newSessionClients` (`internal/server/session_clients.go:20-25`) gives the clients of the
  backfill and the poll of the local mode (`server.go:198`, `:200`), and puts the rate-limit stop above the transport
  of the config. `App.Client` (`internal/github/app.go:112-122`) and `Session.Client`
  (`internal/github/session.go:33-41`) put the token transports above that transport, and `ghinstallation` asks for an
  installation token through it too. The setup (`internal/server/setup.go:57`), the sign-in
  (`internal/server/sign_in.go:84`), the redelivery (`internal/server/redeliverer.go:29`) and the installations of the
  poll mode (`server.go:150`) use the same client of the config, and stay outside the record.
- A transport that reads each answer under a lock: `github.RateLimitStop` (`internal/github/rate_limit_stop.go:10-68`)
  and the call counter of `github.Client` (`internal/github/call_counter.go:8-23`). A state that calls back outside its
  lock when it changes: `github.Session` (`internal/github/session.go:87-111`).
- The message of a token problem: `localViewer.HeaderOf` (`internal/server/local_viewer.go:24-27`) gives it,
  `#token-problem` shows it on both pages (`internal/view/templates/commits.html:15`,
  `internal/view/templates/environments.html:14`), the follow line swaps it on each update (`commits.html:19`,
  `environments.html:18`), and the callback of the session sends an update to each open page of each repository
  (`server.go:190-193`, `internal/view/updates.go:98-104`). Its tests on a running board are
  `internal/server/local_viewer_test.go:156-245`, with a fake that wraps the fake GitHub (`:349-384`).
- `#connection-lost` (`commits.html:17`, `environments.html:16`) is the note of a lost connection, which only
  `internal/view/assets/board.js:56-61` shows. board.js writes each `time` element with a `datetime` in the time zone of
  the viewer, also after each swap (`board.js:47-54`, `:276`).
- `view.Config` (`internal/view/view.go:23-36`) holds functions that a mode can leave out, such as `InstallAddress`.
  The page data of each view is a struct in its `show` (`internal/view/commits_view.go:60-80`,
  `internal/view/environments_view.go:39-55`). `shownTime` (`commits_view.go:532-539`) is a time for a template.
  `newPages` (`internal/view/view_test.go:94-125`) takes changes of the config.
- The view tests list the parts of the follow line exactly: `internal/view/commits_view_test.go:739`, `:4183`,
  `:4193`, and `internal/view/environments_view_test.go:488`, `:491`.
- `internal/server/backfiller_test.go:2703-2735` says that a backfill of a branch that GitHub answers with 500 sends no
  update, and `internal/server/worker_test.go:2915-2935` expects an update after a 500.
- The fake GitHub of `internal/server` answers 404 to a request that it does not know (`setup_test.go:1313-1316`), and
  returns the error of the context of a request that ends (`:1294-1296`). It keeps the requests to the webhook apart
  from `requests()` (`:1270-1280`).
- From `tasks/learnings.md`: a test of `internal/server` runs the board in `testing/synctest` on an in-memory
  listener; a test of the local mode sends its request to `http://127.0.0.1:8080`; a fake GitHub returns the error of a
  cancelled request context; the list `/` follows no updates; "Refused" names only a 401 and a refusal of the rate
  limit; a new page part makes the lists of `docs/server.md` short.

## Tasks

### Task 1: Record the outcome of each read of the board from GitHub

**Behavior:** A new `github.Reads` gives a transport that records the outcome of each read that goes through it. While
the newest read that succeeded or failed is a failure, `Reads.Problem` gives the problem with the time of the last
successful read, and the record calls its `changed` function when a problem starts and when it ends.

**Acceptance Criteria:**
- [x] A read that GitHub answers with a status below 400, 304 too, or with 404, 409 or 422 succeeds. It ends a
  problem, and its time becomes the time of the last successful read.
- [x] A read that gets no answer, for example an error of the connection or the end of the timeout of its client, fails,
  and so does a read that GitHub answers with a status of 500 or above.
- [x] From the first failed read after a successful read, `Problem` gives a problem with the time of that successful
  read. With no successful read since the record started, the problem has no time of a successful read and gives the
  time of the start.
- [x] A read that GitHub answers with 401, 403, 429 or another status from 400 to 499, and a read that its caller
  cancels, change nothing: the problem stays as it was, and so does the time of the last successful read.
- [x] The record calls `changed` once when a problem starts and once when it ends, outside its lock, and not for a
  further failed read during a problem or a further successful read with no problem.
- [x] The transport passes each request and each answer on unchanged, keeps no request, and reads no body.
- [x] Reads from many goroutines at the same time record each outcome, under `-race`.

**Affected Files/Modules:**
- `internal/github/reads.go` — new: `Reads`, `ReadProblem`, `NewReads`.
- `internal/github/reads_test.go` — new: the tests of the record, in `testing/synctest`.

**Patterns to Follow:**
- `internal/github/rate_limit_stop.go:10-68`
- `internal/github/session.go:87-111`
- `internal/github/call_counter.go:8-23`
- `internal/github/rate_limit_stop_test.go:23-60`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/rate_limit_stop.go:10-68` reads each answer in a transport and
`internal/github/session.go:87-111` calls back on a change, but no transport here sorts each outcome into a success, a
failure or neither by its status and by the error of the context of its request.

**Blast radius:** low — the transport changes no request and no answer, and a wrong outcome only shows or hides a
note.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Show the note of failed reads on each page of a repository

**Behavior:** The page of a repository, the page of a commit and the environments page show the note of failed reads
from `view.Config.ReadProblem` above their data, and the follow line of each swaps the note on each update.

**Acceptance Criteria:**
- [x] With a problem whose last successful read is at 2026-12-02 14:05 UTC, the page of a repository, the page of a
  commit and the environments page show the note "The board cannot reach GitHub. The data is from 2026-12-02 14:05
  UTC.", with the time in a `time` element whose `datetime` is the time of the last successful read.
- [x] With a problem and no successful read since the start of the board, the note says "The board cannot reach
  GitHub. The data is from before the start of the board at <time>.", with the time of the start in a `time` element.
- [x] With no problem, and with a `view.Config` that has no `ReadProblem`, each of those pages holds the part of the
  note, empty and hidden, so that an update can show it.
- [x] The follow line of the page of a repository, of the page of a commit and of the environments page selects the
  part of the note out of band, beside the message of a token problem.
- [x] The note has its own id, apart from the note of a lost connection, and its words name GitHub. The note of a lost
  connection keeps its words and stays hidden.
- [x] A page with a message, for example the page of a commit that the store does not hold, shows the note too, as it
  shows the message of a token problem.
- [x] `/` shows no note.
- [x] With a problem, the runs and the jobs on the page of a commit show the state that the store holds, and no other
  part of the page changes.

**Affected Files/Modules:**
- `internal/view/view.go` — `Config.ReadProblem`, and the note of a page as a type for the templates.
- `internal/view/commits_view.go` — the note in the data of the page of a repository and of a commit.
- `internal/view/environments_view.go` — the note in the data of the environments page.
- `internal/view/templates/commits.html` — the part of the note beside `#token-problem`, and its id on the follow line.
- `internal/view/templates/environments.html` — the same.
- `internal/view/commits_view_test.go` — the lists of the parts of the follow line (`:739`, `:4183`, `:4193`), and the
  tests of the note in the groups "open" and "updates".
- `internal/view/environments_view_test.go` — the list of the parts of the follow line (`:488`, `:491`), and the tests
  of the note.

**Patterns to Follow:**
- `internal/view/templates/commits.html:15-19`
- `internal/view/templates/environments.html:14-18`
- `internal/view/view.go:23-36`
- `internal/view/commits_view.go:532-539`
- `internal/view/view_test.go:94-125`
- `internal/view/commits_view_test.go:4181-4200`
- `internal/view/commits_view_test.go:4365-4385`
- `internal/view/environments_view_test.go:480-495`

**Testable:** Yes — the tests are written in this task, through the routes of `view.Handle`.

**Certainty:** high — `#token-problem` (`internal/view/templates/commits.html:15`, `:19`) is a message of the whole
board that each update swaps, and `internal/view/commits_view.go:532-539` gives a time to a template.

**Blast radius:** low — a part of a page that shows what the record gives.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show the note when a read of the poll fails, with an update to each open page

**Behavior:** The board makes one record of the reads, gives its problem to the views, and puts its transport on the
clients of the poll in the poll mode and in the local mode. Each start and each end of a problem sends an update to
each open page of each repository, so the note shows and goes with no reload.

**Acceptance Criteria:**
- [x] In the local mode, while GitHub gives no answer, the page of a repository and its environments page show the
  note after the next pass of the poll, with the time of the last successful read, and an open page of each repository
  gets an update within 2 minutes after GitHub stops answering. Its stream stays open.
- [x] After GitHub answers again, the next pass of the poll ends the note: an open page gets an update, and the page
  that it fetches has the note hidden.
- [x] A further failed read while the note shows sends no further update, and a successful read with no note sends
  none.
- [x] While the reads of the poll fail, the page of a commit shows its runs and jobs at the state of the last
  successful read: a run in progress stays in progress, no run shows as failed, and the store holds each run and job
  that it held.
- [x] In the poll mode, a pass of the poll whose reads GitHub answers with 500 shows the note.
- [x] While GitHub answers 401 to the token of `gh`, the page shows the message of the token problem and no note of
  failed reads.

**Affected Files/Modules:**
- `internal/server/server.go` — the record, its update to each open page, a copy of the config whose HTTP client has the
  transport of the record for the clients of the poll, and `ReadProblem` in the config of the views.
- `internal/server/server_test.go` — a group of tests of the note on a running board, with a fake that gives no answer
  until the test lets GitHub answer again.

**Patterns to Follow:**
- `internal/server/session_clients.go:20-25`
- `internal/server/server.go:149-156`
- `internal/server/server.go:189-206`
- `internal/server/server.go:297-312`
- `internal/server/local_viewer_test.go:156-245`
- `internal/server/local_viewer_test.go:349-384`

**Testable:** Yes — the tests are written in this task, in `testing/synctest`.

**Certainty:** high — `internal/server/session_clients.go:20-25` puts a transport of the board on a copy of the client
of the config, and `internal/server/server.go:190-193` sends an update to each open page when the session changes.

**Blast radius:** low — every read of the poll goes through the transport, which passes each request and answer on
unchanged.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Record the reads of the backfill and the worker

**Behavior:** The reads of the backfill in each mode, and of the worker with a GitHub App, go through the transport of
the record too, so a failed read of either shows the note, and a successful one ends it.

**Acceptance Criteria:**
- [x] With webhooks, a read of the worker that GitHub answers with 500, for example of the jobs of a new run, shows the
  note on the page of the repository. A later successful read of the worker ends it.
- [x] A backfill whose read GitHub answers with 500 shows the note, in the local mode and with a GitHub App.
- [x] A read of the setup, of the sign-in, of the list of the repositories of a viewer, of the installations in the poll
  mode or of the redelivery that fails shows no note. A test names one of them.
- [x] A backfill of a branch that a refusal of GitHub stops still sends no update of its own: its test
  (`internal/server/backfiller_test.go:2703-2735`) tells the update of the note apart from an update of the backfill, or
  uses a refusal that changes no note.

**Affected Files/Modules:**
- `internal/server/server.go` — the copy of the config with the transport of the record for the backfill and the
  worker.
- `internal/server/server_test.go` — the tests of the reads of the backfill and the worker.
- `internal/server/backfiller_test.go` — the test of the backfill of a branch that GitHub answers with 500.

**Patterns to Follow:**
- `task:3`
- `internal/server/server.go:142`
- `internal/server/server.go:160`
- `internal/server/worker_test.go:3751-3766`
- `internal/server/backfiller_test.go:2703-2735`

**Testable:** Yes — the tests are written in this task, in `testing/synctest`.

**Certainty:** high — the same copy of the config as task 3, given to `newBackfiller` and `newWorker`
(`internal/server/server.go:142`, `:160`), which build their clients from it.

**Blast radius:** low — the reads of the backfill and the worker go through a transport that changes nothing.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md that each page of a repository shows a note while the reads fail

**Behavior:** The docs tell when the note shows and goes, its words, the reads that it follows, and what the page keeps
while the reads fail.

**Acceptance Criteria:**
- [ ] `docs/server.md` has a section on the note, under "The Page of a Repository": the pages that show it (the page of
  a repository, of a commit and the environments page, and not `/`), its two forms of words, the reads that it follows
  (the backfill, the worker and the poll) and the reads outside it, which answers count as a success, as a failure or
  as neither, that it shows at the first failed read and goes at the next successful read with no reload, that the
  runs and the jobs keep the state of the last successful read, and how to tell it from the note of a lost connection.
- [ ] The same section says that the note changes only at a read of the backfill, the worker or the poll, so with
  webhooks and no delivery it does not change, and that a refusal of a rate limit shows no note.
- [ ] "Updates With No Reload" (`docs/server.md:1024-1104`) names the note among the parts that an update changes,
  says that each start and end of the note sends an update to each open page of each repository, and tells the note
  of a lost connection apart from it.
- [ ] "The Environments Page" (`docs/server.md:1576-1580`) names the note among the parts that an update changes.
- [ ] Each list of `docs/server.md` that names the messages of a page, or says that a failed read writes only a log
  line, holds the note: search for "the page of each", "only the local mode shows" and "log each read that fails".
- [ ] `docs/design.md` has a subsection on the record of the reads and the note at the end of "The Server", after "Who
  Can See a Repository", and changes no other section.

**Affected Files/Modules:**
- `docs/server.md` — the section of the note, and the lists that it changes.
- `docs/design.md` — a subsection at the end of "The Server".

**Patterns to Follow:**
- `docs/server.md:232-291`
- `docs/server.md:1024-1104`
- `docs/server.md:1570-1581`
- `docs/design.md:366-404`

**Testable:** No — documentation.

**Certainty:** high — "The Token of the Local Mode" (`docs/server.md:232-291`) tells of a message of the whole board
with its pages, its words and its updates.

**Blast radius:** low — documentation.

**Verification:** Read the sections against the behaviour of tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the record first, because the pages and the board read it; then the note on the pages from a config value, so
  that the views are tested alone; then the board, first with the reads of the poll, where the story starts (a local
  board with no network), with the update that shows and hides the note; then the reads of the backfill and the worker;
  then the docs.
- Covered: the note on each page of a repository with the time of the last successful read (tasks 2 and 3), its show
  and its end with no reload at the reads of the board (tasks 3 and 4), the note apart from the note of a lost
  connection (task 2), and the runs and jobs at the state of the last successful read (tasks 2 and 3).
- Not covered here: a note while the board makes no read, and a note of a stop by a rate limit, as Boundaries say.
- No task is low certainty: the message of a token problem is a close precedent of the record, the update and the part
  of the page. No task is high blast radius.
