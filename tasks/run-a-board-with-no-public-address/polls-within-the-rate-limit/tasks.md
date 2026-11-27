## Contents
1. Task 1: Read the rate limit of a token and the wait that spreads its calls left until the reset
2. Task 2: Run a job again after the wait that its work gives
3. Task 3: Pace the polls of each installation by its rate limit
4. Task 4: Document the rate limit of the poll mode

## Story Reference

From US-017, "Run a board with no public address", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-017`).

All the repositories of one installation of the App share its rate limit, at least 5,000 calls each hour. In the poll
mode a pass reads each repository every 15 seconds; an answer of 304 costs no call, but a busy repository changes on
most passes. After each pass the poll reads the rate limit of each installation, a read that GitHub counts against no
limit, and waits before the next pass for as long as it takes to spread the calls left over the time to the reset,
while it keeps one fifth of the limit for the backfill and the reads of new runs. It never starts a pass sooner than
15 seconds after the last one ends. So a board with 20 active repositories stays within the rate limit of the App, and
when it must wait longer than 45 seconds, the log says that a change can take more than 60 seconds to show.

Story acceptance criterion that this change covers:
- With 20 active repositories, the board stays within the API rate limit of the App.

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
- The backfill, the worker and the read of the installations are not paced. The backfill of many repositories at the
  first start can use up the limit, as with webhooks, and the poll then waits for the reset.
- A board with webhooks does not change.
- No page shows the rate limit or the wait of the poll; the log does.

**Deferred:** None.

## Codebase Context

- `internal/github/rate_limit.go:1-25` reads the reset of a primary or a secondary rate limit from a go-github error;
  `Client.rateLimited` (`internal/github/client.go:395-397`) words it. go-github's `RateLimitService.Get` reads
  `GET /rate_limit`, which GitHub counts against no limit, and gives the core limit, the calls left and the reset.
- `internal/schedule/loop.go:1-34`: `Loop` works at start, then waits its fixed time, a signal or the end of the context;
  `internal/schedule/loop_test.go:17-162` checks it in `synctest`. `tasks/learnings.md`: a test of `internal/server`
  cannot move the clock, so timing lives in `internal/schedule`, and state that a job carries between passes is checked
  where a test of its own package reaches it.
- `docs/server.md:969-1017` counts the calls of the backfill, a push and a pull request, and says that a team with many
  repositories can use up the limit of an installation at its first start. `docs/server.md:1018-1035` tells what a
  backfill does after a rate limit.
- The poll of the repositories of the store reads each repository one at a time, through one client for each repository,
  each made from the installation of the repository, and starts its next pass 15 seconds after the end of the last.
  Its passes, its reads with the answer before, and its log lines are in `internal/server/repository_poller.go`.
- Words: the "calls left" are the calls of the hour that GitHub has not counted yet (`X-RateLimit-Remaining`); the
  "reset" is the time when GitHub gives the calls of the next hour (`X-RateLimit-Reset`).

## Tasks

### Task 1: Read the rate limit of a token and the wait that spreads its calls left until the reset

**Behavior:** `github.Client` reads the rate limit of its token: the limit, the calls left and the reset. A
`github.RateLimit` gives the wait before the next pass of a poll that spreads the calls left over the time to the
reset, while it keeps a share of the limit that its caller names.

**Acceptance Criteria:**
- [x] `Client.RateLimit` gives the limit, the calls left and the time of the reset of the core limit of the token from
  `GET /rate_limit`. A refusal or no answer gives the errors of the other reads of `Client`.
- [x] For a pass that counted N calls, with M calls left above the kept share and T to the reset, the wait is T × N ÷
  M. With no call left above the kept share, the wait lasts until the reset. A pass that counted no call waits no time,
  and so does any pass after the time of the reset.
- [x] With a limit of 5,000, one fifth kept, and 20 repositories whose passes each count 60 calls, the waits of one
  hour keep the counted calls at or below 4,000, from any number of calls left at the start of the hour.
- [x] The kept share is a value that the caller gives, so another caller can keep one half of the limit.

**Affected Files/Modules:**
- `internal/github/rate_limit.go` — new type: the rate limit of a token, and its wait
- `internal/github/rate_limit_test.go` — new
- `internal/github/client.go` — the read of the rate limit
- `internal/github/client_test.go` — a group for the read
- `internal/github/testdata/` — a recorded answer of `GET /rate_limit`

**Patterns to Follow:**
- `internal/github/rate_limit.go:1-25`
- `internal/github/client.go:55-62`
- `internal/github/client.go:376-397`
- `internal/github/client_test.go:208-231`

**Testable:** Yes — through `Client.RateLimit` with a fake transport, and through `RateLimit` with plain values and a
time of now that the test gives.

**Certainty:** low — no rule in this repository spreads calls over the time to the reset of a limit, and the share
that it keeps is what this task decides.

**Blast radius:** low — a read, and a wait computed from it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Run a job again after the wait that its work gives

**Behavior:** `internal/schedule` makes a loop whose work gives the wait before its next work. It works at start, then
waits that time, or until a signal or the end of its context.

**Acceptance Criteria:**
- [x] The loop works at start. After a work that gives a wait of W, it works again W later, and not sooner.
- [x] A signal during the wait ends the wait at once, as for a loop with a fixed time.
- [x] The end of the context ends the loop during a wait or after a work.
- [x] A loop made with a fixed time keeps that time.

**Affected Files/Modules:**
- `internal/schedule/loop.go` — a loop whose work gives the wait
- `internal/schedule/loop_test.go` — groups for the new loop, in `synctest`

**Patterns to Follow:**
- `internal/schedule/loop.go:1-34`
- `internal/schedule/loop_test.go:17-162`

**Testable:** Yes — through the exported loop in `synctest`.

**Certainty:** medium — `internal/schedule/loop.go:23-33` waits a fixed time between two works; the variation is a
wait that each work gives.

**Blast radius:** low — the loop of one job.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Pace the polls of each installation by its rate limit

**Behavior:** After each pass, the poll reads the rate limit of each installation whose repositories it read, and waits
the longest of 15 seconds and the wait that each installation needs to keep one fifth of its limit.

**Acceptance Criteria:**
- [x] After a pass, the poll reads the rate limit once for each installation whose repositories it read, and waits
  before the next pass the longest of 15 seconds and the wait of each installation, with one fifth of the limit kept.
- [x] The calls of a pass are the calls that GitHub counted for the installation during the pass, so a pass in which
  GitHub answers 304 to each read keeps the wait at 15 seconds.
- [x] When GitHub refuses a read because the limit is used up, the pass reads no other repository of that
  installation, and the next pass of it waits for the reset that GitHub gives; the log tells the time of the reset.
- [x] When the wait passes 45 seconds, the log says so, with the installation, the calls left and the time of the reset,
  because a change can then take more than 60 seconds to show. A wait of 45 seconds or less logs nothing.
- [x] A refused read of the rate limit keeps the wait of the pass before, and the log tells the cause.

**Affected Files/Modules:**
- `internal/server/repository_poller.go` — the rate limit of each installation after a pass, and the wait
- `internal/server/repository_poller_test.go` — groups for the wait and its log lines
- `internal/server/setup_test.go` — an answer of the fake GitHub for the rate limit of an installation token

**Patterns to Follow:**
- `internal/server/redeliverer.go:34-106`
- `internal/server/backfiller.go:88-102`
- `internal/server/redeliverer_test.go:22-70`
- `task:1`
- `task:2`

**Testable:** Yes — through `server.New` and `Run` in the poll mode with a fake GitHub whose answers of `/rate_limit`
the test sets, then the log after the first pass.

**Certainty:** medium — `internal/server/backfiller.go:88-102` logs the stop of a job after a rate limit with its
reset; the variation is the wait of the next pass from the rate limits of several installations.

**Blast radius:** low — a wrong wait uses up the limit of an installation until its reset, as a large backfill can
today; no data changes.

**Verification:** `mise exec -- task test:unit` passes, with `-race`.

**Depends on:** Task 1, Task 2

### Task 4: Document the rate limit of the poll mode

**Behavior:** `docs/server.md` tells how the poll stays within the rate limit of each installation, what share it keeps,
when a change can take more than 60 seconds, and the log lines that say so. `docs/design.md` says the same in its words.

**Acceptance Criteria:**
- [x] "The Calls to GitHub" tells that after each pass the poll reads the rate limit of each installation, which costs
  no call, and waits so that the calls left above one fifth of the limit last until the reset, never less than 15
  seconds; with a worked example of 20 repositories.
- [x] The section on the poll mode quotes the log line of a wait above 45 seconds, and of a used-up limit, and says that
  the backfill of many repositories at the first start can use up the limit, after which the poll waits for the reset.
- [x] `docs/design.md` "Poll Mode" says that the poll keeps within the rate limit of each installation, and how.
- [x] Each statement matches the code of tasks 1 to 3.

**Affected Files/Modules:**
- `docs/server.md` — the calls and the rate limit of the poll mode
- `docs/design.md` — the poll mode

**Patterns to Follow:**
- `docs/server.md:969-1017`
- `docs/server.md:1018-1035`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:969-1017` counts the calls of each read with a worked example in the same form.

**Blast radius:** low — documentation.

**Verification:** Read the sections against the code of tasks 1 to 3.

**Depends on:** Task 3

## Summary
- 4 tasks. Tasks 1 and 2 have no dependency: the rule of the wait in `internal/github`, where plain values test it, and
  the loop in `internal/schedule`, where `synctest` moves the clock. Task 3 joins them in the poll, and task 4
  documents it.
- Covers AC4. The rate limit wins over the 60 seconds of a busy board: the poll waits longer, and the log says so.
- Certainty is low for task 1, medium for tasks 2 and 3, and high for task 4; every task has blast radius low.
