## Contents
1. Task 1: Backfill the repositories of the local mode with the token that gh holds for their host
2. Task 2: Poll the repositories of the local mode so that an open page changes within 60 seconds
3. Task 3: Stop every read of the local mode at half of the rate limit of the token until the reset
4. Task 4: Pace the polls of the local mode to half of the rate limit of the token
5. Task 5: Document the reads of the local mode

## Story Reference

From US-019, "Run the board on my own machine with my gh login", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-019`).

The board of the local mode reads its repositories with the token that `gh` holds for their host, through the HTTP
client of the `gh` session that the CLI uses. The backfill reads each repository at the first start, as with a GitHub
App, and the poll reads each repository as in the poll mode, so the pages change with no reload: a new run or job
shows on an open page within 60 seconds after GitHub records it. The token of a person has a rate limit of 5,000 calls
each hour, and the other `gh` commands of that person use the same limit. So the board leaves one half of the limit
unused: the poll spreads its calls above that half over the time to the reset, and every read of the board, the
backfill too, stops when the calls left reach that half, until the reset.

Story acceptance criteria that this change covers:
- The second sentence of the criterion of the pages: "They change with no reload as in the poll mode of US-017: a new
  run or job shows on an open page within 60 seconds after GitHub records it."
- With 5 active repositories, the board uses at most half of the hourly API rate limit of the token, so that the other
  `gh` commands of the developer keep working.
- The part of the criterion of the named repositories that the board does after the start: "It reads each repository
  with the token that `gh` holds for its host."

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
- The board reads with the token that `gh` held at the start. When GitHub refuses it, each read fails as any refused
  read does: the log names it, and no page says so. A new login of `gh` takes effect at the next start.
- A board with a GitHub App does not change: the poll mode keeps one fifth of the limit of each installation unused,
  and its backfill is not stopped at a share of the limit.
- The local mode reads no installation, no webhook and no try of a delivery.
- No page shows the rate limit or the wait of the poll. The log does.

**Deferred:** Pages of the local mode that say when GitHub refuses the token, and reads with the token that `gh` holds
at the time of each read.

## Codebase Context

- In the poll mode, `server.New` (`internal/server/server.go:122-129`) makes `clients` (`internal/server/clients.go:19-49`),
  which gives each repository a `github.Client` with an installation token of the App, and starts
  `poll.NewRepositoryPoller` with a keeper on a `schedule.NewWithWaitFromWork` loop. The worker makes its own keeper
  with its own `clients` (`worker.go:24-32`). The poller reads nothing before the setup ends
  (`internal/poll/repository_poller.go:68-71`), through the function of the App that it gets.
- The backfiller (`internal/server/backfiller.go:80-130`) gets each client from the App of the setup with an HTTP client
  whose timeout is 30 seconds. It runs at start, every hour and on a signal, and backfills each repository that the store
  holds as not backfilled.
- The poller groups the repositories by `Repository.InstallationID`: each installation has its own `github.Pace`, made
  by `github.NewPace(unusedShareOfTheRateLimit)` with the constant 0.2 (`repository_poller.go:18-19`, `:180-187`), and
  its own time for its next pass. The repositories of the local mode have no installation, so they share one pace. The
  log lines of the rate limit name an installation (`repository_poller.go:93-96`, `:160-178`).
- `github.Pace` and `github.RateLimit` (`internal/github/pace.go:1-38`, `rate_limit.go:1-22`) take the unused share
  from their caller. `callCounter` (`call_counter.go:1-27`) wraps the transport of a client and reads each answer.
  `RateLimitRefusal` (`rate_limit_refusal.go:1-36`) is the error of a used-up limit, which the poller and the backfill
  already handle.
- A backfill of one repository costs about 455 calls, and about 955 with 50 open pull requests (`docs/server.md`, "The
  Calls to GitHub"). So the first backfill of 5 busy repositories can pass half of a limit of 5,000 calls, and the
  stop at half of the limit holds the backfill too.
- `server.Config.HTTPClient` is the HTTP client of every read of GitHub. In the local mode the CLI gives the HTTP client
  of the `gh` session for the host (`internal/cli/session.go:12-24`), which adds the token only to a request for that
  host or a subdomain of it.
- The tests of `internal/poll` start a board through `server.New` (`internal/poll/repository_poller_test.go:1629-1683`)
  with their own fake GitHub (`internal/poll/fake_github_test.go`), and run in `testing/synctest`. The fake keys an
  answer by its `Authorization` header when the request has one.
- Words: the unused share is the share of the rate limit that the board leaves to the other users of the token
  (`unusedShare` in `github.NewPace`); calls left and reset, as in `github.RateLimit`.

## Tasks

### Task 1: Backfill the repositories of the local mode with the token that gh holds for their host

**Behavior:** In the local mode, the backfill reads each repository of the local mode through `sessionClients`, which
makes each client from the HTTP client of the `Config` and its host. `gh-pipeline serve` gives the board the HTTP client
of the `gh` session for the host of the repositories.

**Acceptance Criteria:**
- [x] In the local mode, the backfill reads each repository that the store holds as not backfilled at start, every hour
  and on a signal, as with a GitHub App. The page of the repository then shows its commits, their runs and jobs, and its
  open pull requests.
- [x] In the local mode, each request of the backfill goes to the API of `Config.Host` through `Config.HTTPClient`, and
  has the timeout of the backfill.
- [x] A backfill of the local mode that GitHub refuses stops with the log line of a stopped backfill, and starts again
  within an hour.
- [x] `gh-pipeline serve` in a clone of a repository of github.com backfills it with the token that `gh` holds for
  github.com. For a repository of a GitHub Enterprise Server, each request goes only to that host, with the token of that
  host.
- [x] A board with a GitHub App backfills each repository with an installation token of its App, as before.

**Affected Files/Modules:**
- `internal/server/session_clients.go` — new: `sessionClients`, the client of each repository of the local mode, which
  implements `poll.Clients`
- `internal/server/backfiller.go` — gets each client from the clients of its mode
- `internal/server/backfiller_test.go` — the backfill of the local mode
- `internal/server/server.go` — `Config.Host`; the backfiller of the local mode
- `internal/cli/root.go` — gives the board the HTTP client of the `gh` session and the host
- `internal/cli/root_test.go` — the serve group gets the backfill of the local mode and its tokens

**Patterns to Follow:**
- `internal/server/clients.go:19-49`
- `internal/server/backfiller.go:80-130`
- `internal/github/app.go:112-122`
- `internal/server/backfiller_test.go:33-120`
- `internal/cli/root_test.go:579-628`
- Each leaf test of the backfill runs the board in `testing/synctest` on an in-memory listener; no test waits on the real
  clock.

**Testable:** Yes

**Certainty:** medium — `clients` (`clients.go:19-49`) and the backfiller (`backfiller.go:80-130`) make each client from
the App; the variation is a client of the `gh` session with no installation.

**Blast radius:** low — the HTTP client of the `gh` session adds the token only to a request for its host, whatever
address the board asks.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/cli/` passes.

**Depends on:** None

### Task 2: Poll the repositories of the local mode so that an open page changes within 60 seconds

**Behavior:** In the local mode, the board runs the poll of the repositories as in the poll mode, with `sessionClients`,
so each page of a repository of the local mode changes with no reload.

**Acceptance Criteria:**
- [x] In the local mode, the poll reads each repository of the store at start, and then after its wait, with the reads
  of the poll mode: the newest commit of the default branch, the open and the closed pull requests, the newest runs, the
  runs in progress, and the jobs of each run that the store holds as not completed.
- [x] In the local mode, a new run, a new job, a push to the default branch and a new pull request show on an open page
  of the repository within 60 seconds after GitHub records them, while a pass ends within 44 seconds, and the open page
  gets an update.
- [x] The poller reads only when its readiness check says so: always in the local mode, and after the setup ends with a
  GitHub App.
- [x] In the local mode, the board reads no installation of an App, and the log line `the board listens` has
  `learns_of_changes="by polls of GitHub"`.
- [x] The poll mode of a board with a GitHub App reads as before.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the readiness check in place of the function of the App
- `internal/poll/repository_poller_test.go` — the cases of the local mode
- `internal/server/server.go` — the poll and the keeper of the local mode

**Patterns to Follow:**
- `internal/server/server.go:122-129`
- `internal/poll/repository_poller.go:50-75`
- `internal/poll/repository_poller_test.go:82-160`
- `internal/poll/repository_poller_test.go:1678-1683`
- Each leaf test runs in `testing/synctest`, so the wait between two passes moves with no real wait.

**Testable:** Yes

**Certainty:** medium — the poll mode (`server.go:122-129`) wires the same poller; the variation is a poll with no App
and no installation, whose clients come from the `gh` session.

**Blast radius:** low — reads of GitHub, kept through the keeps of the store that the poll mode uses.

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/ ./internal/server/` passes.

**Depends on:** Task 1

### Task 3: Stop every read of the local mode at half of the rate limit of the token until the reset

**Behavior:** `github.RateLimitStop` reads the rate limit from each answer of GitHub. While the calls left of the token
are at or below its share of the limit, it gives each request a refusal of the rate limit until the reset, and GitHub
gets no request. In the local mode, every read of the board goes through one `RateLimitStop` of one half.

**Acceptance Criteria:**
- [x] After an answer whose calls left are at or below the share of its limit, each request until the reset gets a
  `github.RateLimitRefusal` with the time of the reset, and the transport under it gets no request.
- [x] After the reset, requests go to GitHub again. An answer with more calls left above the share ends the stop.
- [x] An answer with no header of the rate limit, for example of a GitHub Enterprise Server with no rate limit, changes
  nothing. An answer of 304 and an answer of `GET /rate_limit` count as answers.
- [x] Two clients that share one `RateLimitStop` stop together, also when they read at the same time.
- [x] In the local mode, the backfill, the poll and the keeper send each request through one `RateLimitStop` of one half.
  A backfill that reaches half of the limit stops with its log line, which names the time of the reset, and starts again
  within an hour. The poll waits until the reset.

**Affected Files/Modules:**
- `internal/github/rate_limit_stop.go` — new: `RateLimitStop`
- `internal/github/rate_limit_stop_test.go` — new: `TestRateLimitStop`
- `internal/server/session_clients.go` — each client of the local mode goes through one `RateLimitStop`
- `internal/server/backfiller_test.go` — the stop of a backfill of the local mode at half of the limit

**Patterns to Follow:**
- `internal/github/call_counter.go:1-27`
- `internal/github/rate_limit_refusal.go:1-36`
- `internal/github/rate_limit.go:1-22`
- `internal/github/client_test.go:1630-1764`
- `task:1`
- The tests run in `testing/synctest`, so the time of the reset passes with no real wait. `RateLimitStop` reads the time
  with the `time` package and takes no clock.

**Testable:** Yes

**Certainty:** medium — `callCounter` (`call_counter.go:1-27`) wraps the transport of a client and reads each answer;
the variation is a refusal that the board gives itself before GitHub sees the request, from the answers of every client
of the token.

**Blast radius:** low — a wrong stop holds the board until the reset, or lets it use more of the limit of the developer;
no data changes.

**Verification:** `mise exec -- go test -tags=unit ./internal/github/ ./internal/server/` passes.

**Depends on:** Task 1

### Task 4: Pace the polls of the local mode to half of the rate limit of the token

**Behavior:** `poll.NewRepositoryPoller` gets the unused share of its pace: one fifth with a GitHub App and one half in the
local mode. In the local mode, the log lines of the rate limit name the host of the token.

**Acceptance Criteria:**
- [x] In the local mode, the poll paces itself with `github.NewPace` and an unused share of one half. The poll mode keeps
  one fifth.
- [x] With a limit of 5,000 and 5 active repositories, the calls that the poll of the local mode counts in one hour stay
  at or below 2,500, from any number of calls left at the start of the hour.
- [x] In the local mode, the line of a wait above 45 seconds, the line of a used-up limit and the line of a rate limit
  that the poll cannot read name the host of the token, and no installation. The lines of the poll mode do not change.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the unused share from the constructor, and the lines of the local mode
- `internal/poll/repository_poller_test.go` — the cases of the pace of the local mode
- `internal/server/server.go` — gives each poller its share

**Patterns to Follow:**
- `internal/github/pace.go:1-38`
- `internal/poll/repository_poller.go:160-187`
- `internal/poll/repository_poller_test.go:1266-1420`
- `task:2`
- Each leaf test runs in `testing/synctest`, so the hour of the test passes with no real wait.

**Testable:** Yes

**Certainty:** high — the poller makes each pace with `github.NewPace` and the constant share
(`repository_poller.go:180-187`), and `repository_poller_test.go:1266-1420` tests the waits that the share gives.

**Blast radius:** low — a wrong wait uses more of the limit of the developer until the reset, and the stop of Task 3 holds
it at half.

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/ ./internal/server/` passes.

**Depends on:** Task 2, Task 3

### Task 5: Document the reads of the local mode

**Behavior:** `docs/server.md` and `docs/design.md` tell how the board of the local mode reads its repositories, and how
it keeps half of the rate limit of the token for the other `gh` commands of the developer.

**Acceptance Criteria:**
- [ ] `docs/server.md` tells the backfill and the poll of the local mode with the token that `gh` holds for the host,
  the time within which a change shows, the half of the limit that the poll paces itself to, the stop of every read at
  that half until the reset, and the log lines of each.
- [ ] "The Calls to GitHub" of `docs/server.md` says what the stop at half of the limit does to the first backfill of
  many repositories in the local mode.
- [ ] "Local Mode" of `docs/design.md` says that the half of the limit holds every read of the board, the backfill too.
- [ ] Each statement of "The Poll of the Repositories" and "The Wait Between Two Passes" that holds only for a board
  with a GitHub App says so.

**Affected Files/Modules:**
- `docs/server.md` — the reads of the local mode
- `docs/design.md` — the half of the limit for every read

**Patterns to Follow:**
- `docs/server.md:1077-1230`
- `docs/server.md:1313-1360`
- `docs/design.md:260-321`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:1170-1230` documents the pace of the poll mode in the same form.

**Blast radius:** low — documentation.

**Verification:** Read the changed sections against the behaviour of Tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks. Task 1 gives the local mode its clients and the backfill, which Tasks 2 and 3 build on. Task 2 adds the poll.
  Task 3 adds the stop at half of the limit to every read, and Task 4 paces the poll to that half, so the stop holds only
  a burst. Task 5 documents it.
- Covered: the second sentence of the criterion of the pages (Task 2), the criterion of the rate limit (Tasks 3, 4), and
  the reads with the token of `gh` after the start (Task 1).
- Deferred: the criterion of the token, as Boundaries says.
