## Contents
1. Task 1: Read the rate limit of GitHub after each minute with no other read
2. Task 2: Stop the reads in the record until the time of a refusal of the rate limit
3. Task 3: Name the rate limit and the time when the reads start again in the note
4. Task 4: Record the stop that the read of the rate limit finds
5. Task 5: Tell in docs/server.md and docs/design.md about the read of the rate limit and the note of a stop

## Story Reference

From US-028, "See how old the data on the board is", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-028`).

One minute after the newest read of the board from GitHub that succeeded or failed, the board reads the rate limit of
GitHub, a read that GitHub counts against no limit. The record of the reads keeps its outcome as the outcome of any
other read, so the note of failed reads shows and goes also when the board makes no other read, for example with
webhooks and no delivery. That read is also where the board learns that a rate limit stops its reads: the note then
says so, and gives the time when the reads start again.

Story acceptance criteria that this change covers:
- The note shows within 2 minutes after the reads start to fail. It goes away with no reload after the next successful
  read. (When the board makes no other read.)
- When a rate limit stops the reads, the note says so, and it gives the time when the reads start again.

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
- The board reads only the rate limit to learn whether GitHub answers. It reads no data of a repository for it, and it
  makes no such read while another read succeeded or failed in the last minute.
- One read for the board: with a GitHub App that has more than one installation, it reads the rate limit of the
  installation of the first repository of the store.
- The secondary rate limit of GitHub, which refuses a read for about a minute, shows no note: the read of the rate limit
  does not see it.
- An answer of 403 or 429 to a read of the data still changes nothing in the record. The board learns of a stop only
  from the read of the rate limit.
- The note of a stop stays until the first successful read at or after its time, also when that time passed a minute
  before.
- The pace of the poll, the stop of the local mode and the shares of the rate limit that the board leaves unused do not
  change.
- The board writes no log line when the note of a stop starts or ends.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- On `main` before this change, `github.Reads` (`internal/github/reads.go`) records the outcome of each read of the
  backfill, the worker and the poll through its transport, and `Reads.Problem` gives `github.ReadProblem` while the
  newest read that succeeded or failed is a failure. `internal/server/server.go` makes one `Reads`, sends an update to
  each open page at each start and end of a problem, puts its transport on a copy of the HTTP client of the config for
  those reads, and gives the problem to `view.Config.ReadProblem`. Both pages show the note in their own part, which
  each update swaps (`internal/view/templates/commits.html`, `internal/view/templates/environments.html`). Read those
  files at the start of the run for the names and the lines. When those names are not on `main`, the note of failed
  reads is not on `main`: stop and ask.
- `internal/server/deleter.go:12-40` is a job of its own with its type and a `schedule.Loop`
  (`internal/server/server.go:148`, `:204`). `schedule.NewWithWaitFromWork` (`internal/schedule/loop.go:19-21`) takes
  the wait from the work, as the poll does (`server.go:155`, `:205`). The poll takes `ready` (`setup.ended` with an App,
  always ready in the local mode, `server.go:155`, `:196`), and each job makes its own clients (`newClients`,
  `newSessionClients`), because the map of a clients value has no lock.
- `github.Client.RateLimit` reads `GET /rate_limit`, which GitHub counts against no limit (`docs/server.md:2808`). The
  poll reads it after each pass, and handles a refusal of the read (`internal/poll/repository_poller.go:184-206`). A
  GitHub Enterprise Server with no rate limit answers 404 (learning "A read of GitHub that a page starts needs a stop at
  a share of the rate limit").
- `github.RateLimit.Refusal` (`internal/github/rate_limit.go:24-33`) gives a `RateLimitRefusal` until the reset when no
  calls are left above an unused share, the same rule as the pace of the poll (`:11-22`) and the stop of the local mode
  (`internal/github/rate_limit_stop.go:28-32`). The shares are `unusedShareOfAnInstallation` (one fifth, the poll
  mode) and `unusedShareOfTheLocalMode` (one half), in `internal/server/server.go:26-27`. With webhooks, the board leaves
  no share unused. In the local mode, the stop refuses the read of the rate limit itself, above the transport of the
  record, so the job sees the refusal as the error of its read.
- GitHub's own refusal of the rate limit is an answer of 403 or 429, which the record takes as neither a success nor a
  failure, and go-github then refuses the later requests of the same client before its transport.
- The fake GitHub of `internal/server` keeps the requests to the webhook apart from `requests()`
  (`internal/server/setup_test.go:1265-1280`), and `answerRateLimit` (`:1010-1013`) answers a read of the rate limit.
  19 tests of `internal/server` sleep a minute or more in `testing/synctest`, so the new job reads during them.
- From `tasks/learnings.md`: a background job of `internal/server` gets its own type and loop; name the error path of a
  background job as criteria; a test of `internal/server` runs the board in `testing/synctest`; a time limit of a
  criterion must hold the sum of the GitHub timeouts on its path (one minute and the timeout of 10 seconds of a read);
  GitHub gives a 401 answer the rate limit of a request with no token.

## Tasks

### Task 1: Read the rate limit of GitHub after each minute with no other read

**Behavior:** A new job of the board reads the rate limit of GitHub one minute after the newest read that succeeded or
failed, counted from the start, with the client of the first repository of the store and through the transport of the
record. So the note of failed reads shows and goes also when the board makes no other read.

**Acceptance Criteria:**
- [x] `Reads.LastReadAt` gives the time of the newest read that succeeded or failed, and the time of the start before
  the first one.
- [x] With webhooks and no delivery, a board whose GitHub stops answering shows the note on the page of a repository and
  on its environments page within 2 minutes, and an open page gets an update.
- [x] With webhooks and no delivery, after GitHub answers again, the note goes within 2 minutes with no reload: an open
  page gets an update, and the page that it fetches has the note hidden.
- [x] The first read of the job comes one minute after the start, and each next one a minute after the newest read that
  succeeded or failed. A board whose poll reads every 15 seconds makes no read of the job.
- [x] The job reads with an installation token of the App, or with the token of `gh` in the local mode. A board with no
  repository in the store, or whose setup of the App has not ended, reads nothing.
- [x] A store error at the read of the repositories writes a log line, and the job tries again a minute later.
- [x] While GitHub answers 401 to the token, or `gh` holds no token, the page shows the message of the token problem and
  no note of failed reads.
- [x] A stop of the board during a read of the job ends it with no note and no log line.
- [x] The fake GitHub of `internal/server` keeps each read of the rate limit apart from `requests()`, as it keeps the
  requests to the webhook, so a test that lists each request of a board that idles a minute or more does not list the
  reads of the job.

**Affected Files/Modules:**
- `internal/github/reads.go` — `LastReadAt`.
- `internal/github/reads_test.go` — the tests of `LastReadAt`.
- `internal/server/connection_checker.go` — new: the job and its loop.
- `internal/server/connection_checker_test.go` — new: the tests of the job on a running board, in `testing/synctest`.
- `internal/server/server.go` — the job in each mode, with its own clients on the copy of the config that has the
  transport of the record.
- `internal/server/setup_test.go` — the reads of the rate limit apart from `requests()`.

**Patterns to Follow:**
- `internal/server/deleter.go:12-40`
- `internal/schedule/loop.go:13-21`
- `internal/server/server.go:148-165`
- `internal/server/server.go:196-206`
- `internal/poll/repository_poller.go:184-206`
- `internal/server/setup_test.go:1265-1280`
- `internal/server/local_viewer_test.go:197-245`

**Testable:** Yes — the tests are written in this task, in `testing/synctest`.

**Certainty:** medium — `internal/server/deleter.go:12-40` is a job with its own loop and
`internal/schedule/loop.go:19-21` takes the wait from the work, but no job here times its wait from the newest read of
the other jobs, or reads GitHub only for the outcome of the read.

**Blast radius:** low — one read of `GET /rate_limit`, which GitHub counts against no limit, with a token that the
board already sends to the same API host.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Stop the reads in the record until the time of a refusal of the rate limit

**Behavior:** `Reads.Refused` records a refusal of the rate limit. `Problem` then gives the refusal, and the stop holds
until its time, also through successful reads before that time.

**Acceptance Criteria:**
- [x] After a refusal until 15:00, `Problem` gives a problem with the refusal and the time of the last successful read,
  and the record calls `changed` once.
- [x] A successful read before 15:00 moves the time of the last successful read, and does not end the stop.
- [x] The first successful read at or after 15:00 ends the stop, and the record calls `changed` once.
- [x] A failed read during the stop keeps the stop. A failed read after 15:00 gives the problem with no refusal, and the
  record calls `changed` once.
- [x] A refusal with a later time replaces the stop, and the record calls `changed` once. The same refusal again, or a
  refusal whose time has passed, changes nothing.
- [x] A problem with no refusal keeps the rules that it had.

**Affected Files/Modules:**
- `internal/github/reads.go` — `Refused`, and the refusal of `ReadProblem`.
- `internal/github/reads_test.go` — the tests of the stop, in `testing/synctest`.

**Patterns to Follow:**
- `internal/github/rate_limit_stop.go:28-32`
- `internal/github/rate_limit_refusal.go:12-15`
- `internal/github/rate_limit_stop_test.go:23-41`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/rate_limit_stop.go:28-32` refuses until the reset of a rate limit, but no
state here holds a stop through successful reads until its time.

**Blast radius:** low — a stop only changes the words of the note and when it goes.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Name the rate limit and the time when the reads start again in the note

**Behavior:** When the problem holds a refusal, the note on each page of a repository says that a rate limit stops the
reads, and gives the time when they start again.

**Acceptance Criteria:**
- [x] With a refusal until 2026-12-02 15:00 UTC and a last successful read at 2026-12-02 14:05 UTC, the page of a
  repository, the page of a commit and the environments page show "A rate limit stops the reads of the board from
  GitHub until 2026-12-02 15:00 UTC. The data is from 2026-12-02 14:05 UTC.", each time in a `time` element with its
  `datetime`.
- [x] With a refusal and no successful read since the start of the board, the note says "A rate limit stops the reads
  of the board from GitHub until <time>. The data is from before the start of the board at <time>."
- [x] A problem with no refusal keeps the words "The board cannot reach GitHub."
- [x] The note of a stop is in the same part of the page as the note of failed reads, which each update swaps, apart
  from the note of a lost connection.

**Affected Files/Modules:**
- `internal/view/view.go` — the time when the reads start again in the note of a page.
- `internal/view/templates/commits.html` — the words of a stop in the note.
- `internal/view/templates/environments.html` — the same.
- `internal/view/commits_view_test.go` — a test of the words of a stop on the page of a repository and of a commit.
- `internal/view/environments_view_test.go` — a test of the words of a stop on the environments page.

**Patterns to Follow:**
- `internal/view/commits_view.go:532-539`
- `internal/view/templates/commits.html:15`
- `internal/view/templates/environments.html:14`
- `internal/view/view_test.go:94-125`
- `internal/view/commits_view_test.go:4181-4200`

**Testable:** Yes — the tests are written in this task, through the routes of `view.Handle`.

**Certainty:** high — the note of failed reads in the templates gives a time from `internal/view/commits_view.go:532-539`
and stands beside `#token-problem` (`internal/view/templates/commits.html:15`); this adds a second time to it.

**Blast radius:** low — the words of a part of a page.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Record the stop that the read of the rate limit finds

**Behavior:** The job records a stop when the stop of the local mode refuses its read, or when the rate limit that it
reads has no calls left above the share that the board leaves unused: none with webhooks, one fifth in the poll mode.

**Acceptance Criteria:**
- [x] In the local mode, when the calls left of the token reach one half of its limit, the note says within 2 minutes
  that a rate limit stops the reads until the reset, and an open page gets an update. After the reset, the next
  successful read ends the note, with an update.
- [x] In the poll mode, when the read gives calls left at or below one fifth of the limit of the installation, so that
  the poll waits for the reset, the note says within 2 minutes that a rate limit stops the reads until the reset.
- [x] With webhooks, when the read gives no call left, the note says the same. With one call left or more, the read
  records no stop.
- [x] A read of the rate limit that GitHub answers with 404, as a GitHub Enterprise Server with no rate limit does,
  ends a problem and records no stop.
- [x] While the stop holds, a successful read of the backfill does not end the note.

**Affected Files/Modules:**
- `internal/server/connection_checker.go` — the stop from the refusal of the read and from the rate limit that it
  gives.
- `internal/server/connection_checker_test.go` — the tests of the stop in each mode.
- `internal/server/server.go` — the unused share of each mode for the job.

**Patterns to Follow:**
- `task:1`
- `internal/github/rate_limit.go:24-33`
- `internal/poll/repository_poller.go:184-206`
- `internal/server/server.go:24-31`
- `internal/server/setup_test.go:1010-1013`

**Testable:** Yes — the tests are written in this task, in `testing/synctest`.

**Certainty:** high — `internal/github/rate_limit.go:24-33` gives the refusal at an unused share, and
`internal/poll/repository_poller.go:184-206` reads the rate limit and handles a refusal of that read.

**Blast radius:** low — the stop changes the words of the note; no read and no pace of the board changes.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2, Task 3

### Task 5: Tell in docs/server.md and docs/design.md about the read of the rate limit and the note of a stop

**Behavior:** The docs tell of the read of the rate limit after each minute with no other read, and of the note of a
stop by a rate limit.

**Acceptance Criteria:**
- [ ] The section of `docs/server.md` on the note of failed reads says that one minute after the newest read that
  succeeded or failed, counted from the start, the board reads the rate limit of GitHub with the client of the first
  repository of the store, a read that GitHub counts against no limit, so the note shows and goes within 2 minutes also
  with webhooks and no delivery. Its sentences that say that the note changes only at a read of the backfill, the
  worker or the poll, and that a refusal of a rate limit shows no note, say the rules of this change.
- [ ] The same section gives the words of a stop, the shares at which the note shows a stop (none left with webhooks,
  one fifth in the poll mode, one half in the local mode), that the stop holds until its time, and that the secondary
  rate limit of GitHub shows no note.
- [ ] "The Calls to GitHub" (`docs/server.md:2604-2833`) names the read of the rate limit after each minute with no
  other read, which costs no call, and the installation token that its job asks for each hour with a GitHub App.
- [ ] "The Reads of the Local Mode" (`docs/server.md:181-231`) and "The Wait Between Two Passes"
  (`docs/server.md:2246-2322`) say that the pages show the note of a stop while the board waits for the reset.
- [ ] The subsection of `docs/design.md` on the note, at the end of "The Server", names the read of the rate limit and
  the stop, and no other section changes.

**Affected Files/Modules:**
- `docs/server.md` — the section of the note, "The Calls to GitHub", "The Reads of the Local Mode" and "The Wait
  Between Two Passes".
- `docs/design.md` — the subsection of the note under "The Server".

**Patterns to Follow:**
- `docs/server.md:181-231`
- `docs/server.md:2246-2322`
- `docs/server.md:2604-2625`
- `docs/design.md:312-365`

**Testable:** No — documentation.

**Certainty:** high — "The Reads of the Local Mode" (`docs/server.md:181-231`) tells of a stop of the rate limit and
its share, and "The Calls to GitHub" (`docs/server.md:2604-2625`) lists each read with its cost.

**Blast radius:** low — documentation.

**Verification:** Read the sections against the behaviour of tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the read of each quiet minute first, because it gives the board a read when nothing else reads and it is
  where the stop comes from; then the stop in the record; then its words on the pages; then the job that records the
  stop that its read finds in each mode; then the docs.
- Covered: the note within 2 minutes, and its end with no reload, when the board makes no other read (task 1); the note
  of a stop by a rate limit with the time when the reads start again (tasks 2, 3 and 4).
- Not covered: the secondary rate limit of GitHub, as Boundaries say.
- No task is low certainty: the read of the rate limit and the rule of a stop at a share are in the poll and in
  `internal/github`. No task is high blast radius.
