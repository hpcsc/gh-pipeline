## Contents
1. Task 1: Record the newest rate limit of each installation from the answers of GitHub
2. Task 2: Give the calls left and the reset of each installation at GET /metrics
3. Task 3: Give the calls left and the reset of the token of gh at GET /metrics in the local mode
4. Task 4: Tell in docs/server.md and docs/design.md which rate limits the metrics give

## Story Reference

From US-029, "Check the health of the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-029`).

The metrics address of the board gives, for each rate limit that the board reads the data of its repositories with,
the API calls left and the time when the limit resets. With a GitHub App, that is one rate limit for each installation
of the App, because all the repositories of one installation share one limit. In the local mode, it is the rate limit
of the token that `gh` holds for the host. The board learns each number from the headers of the answers of GitHub to
the reads that it makes anyway, so a read of the metrics makes no call to GitHub. A line names an installation by its
ID only.

Story acceptance criteria that this change covers:
- A metrics address gives, for each rate limit that the board uses, the API calls left and the time when the limit
  resets.
- Both addresses answer with no sign-in. They show no repository name, no token and no data of a commit, so a board
  with a public address gives away nothing about its repositories. (For the lines of the rate limits.)
- A check of the health address, or a read of the metrics, makes no call to GitHub. (For the lines of the rate
  limits.)

Choices that the story leaves open, and that this change makes:
1. The rate limits are those of the reads of the data of the repositories, which go through the record of the reads:
   with a GitHub App, the limit of each installation token; in the local mode, the limit of the token of `gh`. The App
   as itself (the list of its installations, its installation tokens, the tries of its webhook) and the user token of
   each viewer (the sign-in, the list of the repositories of a viewer) give no line.
2. Each number comes from the `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` headers of an answer.
   The newest answer of a rate limit gives its numbers. An answer of 401 gives none, because GitHub gives it the rate
   limit of a request with no token (learning "GitHub gives a 401 answer the rate limit of a request with no token").
   An answer to a request under `/app/` gives none: with a GitHub App, the request for an installation token goes
   through the same transport, signed by the App and not with the token of the installation.
3. The lines are `gh_pipeline_rate_limit_remaining` (gauge, the calls left) and
   `gh_pipeline_rate_limit_reset_timestamp_seconds` (gauge, the reset as Unix seconds). With a GitHub App, each line
   has the label `installation`, the ID of the installation, in the order of the IDs. In the local mode, the board has
   one token, and its lines have no label.
4. A rate limit shows from its first answer that has the headers, and keeps the numbers of its newest answer until the
   next start of the board, also after its reset. A GitHub Enterprise Server with no rate limit sends no such header,
   so it gives no line.
5. In the local mode, the stop at one half of the rate limit already reads the headers of each answer of the token of
   `gh`, so the metrics take its newest rate limit; with a GitHub App, a new record keeps the newest rate limit of each
   installation, and both read the headers by one rule.

## Boundaries

**Out of scope:**
- The size of each limit, the share of it that the board leaves unused, and the calls that the board counted.
- The rate limit of the App as itself and the rate limits of the user tokens of the viewers.
- The secondary rate limit of GitHub, which sends no such header.
- The health address, the pages, the notes and the log lines of the board do not change with the rate limits, and the
  stop of the local mode and the pace of the poll keep their rules.
- No call to GitHub to learn a rate limit: a rate limit that no answer gave since the start has no line.

**Deferred:** none.

## Codebase Context

- The metrics address (`internal/server/metrics.go`, type `metrics`) answers `GET /metrics` with no sign-in, in the
  text format of Prometheus, with the time since the last successful read, the failed reads and, with a GitHub App,
  the failed deliveries. `internal/server/metrics_test.go` (`TestMetrics`) runs the board in `testing/synctest`.
- `github.RateLimitStop` (`internal/github/rate_limit_stop.go:10-68`) reads `X-RateLimit-Limit`, `-Remaining` and
  `-Reset` of each answer in its transport (`read`, :34-45), skips the headers of a 401 (:62-65), and keeps the newest
  in `last` as a `github.RateLimit` (`internal/github/rate_limit.go:5-9`). Only the local mode has one
  (`internal/server/server.go:216`, given to each `sessionClients`).
- With a GitHub App, `clients.ForRepository` (`internal/server/clients.go:26-40`) builds the client of each repository
  with `App.Client` (`internal/github/app.go:112-122`), which puts the transport of the installation token, and the
  request of ghinstallation for that token, over the transport of the `http.Client` that it gets. That transport is
  the record of the reads, which `server.go:57-62` puts over the client of the config. `clients.CallsCountedSoFar`
  (:46-54) already groups the clients of one installation. `newClients` is called three times in `server.go`
  (:152, :164, :169) and once in `newWorker` (`internal/server/worker.go:25-33`).
- The fake GitHub of `internal/server` sends no header of a rate limit; `fakeGitHub.answerWithHeader`
  (`internal/server/setup_test.go:963-968`) gives an answer its headers. `runningBoardWithCommit` with
  `gitHubOfPayments` (`internal/server/worker_test.go:4145-4159`) runs a board with a key that parses, whose connection
  check reads `GET /rate_limit` with the installation token of 52817394 a minute after the start
  (`connection_checker_test.go:18-33`). `boardAfterSetupWith` gives a key that does not parse, so its board gets no
  installation token (learning "boardAfterSetupWith gives the App a private key that does not parse").
  `localBoardOfLogin` (`internal/server/local_viewer_test.go:291-304`) runs a board of the local mode.
- The tests of `internal/github` read the rate-limit headers through `rateLimitHeader` and `newGitHubOfOneToken`
  (`internal/github/rate_limit_stop_test.go:114-204`).
- `clerk finish` of the last task refuses `RoundTrip` of an unexported transport that only the standard library calls
  (learning "clerk finish of the last task refuses an exported method of an interface that only the standard library
  calls"); the task that adds the transport records `clerk design note` for it.

## Tasks

### Task 1: Record the newest rate limit of each installation from the answers of GitHub

**Behavior:** `github.RateLimits` gives a transport for each installation that reads the rate-limit headers of each
answer, and gives the newest rate limit of each installation that an answer gave.

**Acceptance Criteria:**
- [x] An answer with `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` gives the installation of
  its transport its limit, calls left and reset, and a newer answer replaces them.
- [x] An answer of 401, an answer to a request under `/app/`, an answer with a missing header or a header that is not
  a number, and a request with no answer change nothing.
- [x] The record gives each installation with its rate limit in the order of the installation IDs, and nothing before
  its first answer.
- [x] The transport passes each request and each answer on unchanged, reads no request header and no body, and takes
  the default transport for a nil base.
- [x] `RateLimitStop` and `RateLimits` read the headers of an answer by one rule in `internal/github/rate_limit.go`, and
  the tests of `RateLimitStop` pass unchanged.
- [x] The record is safe from more than one goroutine.

**Affected Files/Modules:**
- `internal/github/rate_limits.go` — new: the record, its transport and its constructor
- `internal/github/rate_limits_test.go` — new: `TestRateLimits`
- `internal/github/rate_limit.go` — the rule that reads the rate limit from the headers of an answer
- `internal/github/rate_limit_stop.go` — `read` uses that rule

**Patterns to Follow:**
- `internal/github/rate_limit_stop.go:21-68`
- `internal/github/reads.go:27-32`
- `internal/github/reads.go:124-135`
- `internal/github/rate_limit_stop_test.go:114-204`
- `internal/github/rate_limit_stop_test.go:261-292`

**Testable:** Yes

**Certainty:** medium — `RateLimitStop` reads the same headers of each answer in a transport and skips a 401
(rate_limit_stop.go:34-68); the variation is one rate limit for each installation, under the transport of the
installation token, which also carries the token requests that the App signs.

**Blast radius:** low

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/github/...`

**Depends on:** None

### Task 2: Give the calls left and the reset of each installation at GET /metrics

**Behavior:** With a GitHub App, the client of each repository reads through the transport of the record for its
installation, and the metrics give, for each installation that an answer gave, `gh_pipeline_rate_limit_remaining` and
`gh_pipeline_rate_limit_reset_timestamp_seconds` with the label `installation`.

**Acceptance Criteria:**
- [x] The reads of the backfill, the worker, the poll and the connection check go through the record, each for the
  installation of its repository.
- [x] After an answer with the headers to a read with the installation token of 52817394, the metrics give the calls
  left and the reset in Unix seconds of that answer, each line a gauge with its `# HELP` and `# TYPE` lines and the
  label `installation="52817394"`.
- [x] Two installations give the lines of each, in the order of their IDs.
- [x] An installation that no answer gave has no line. The answer to the request for its installation token does not
  change its lines.
- [x] The lines name no repository, no account and no token, and the read of the metrics makes no call to GitHub: the
  requests, the reads of the rate limit and the webhook requests of the fake GitHub do not grow.

**Affected Files/Modules:**
- `internal/server/clients.go` — `newClients` takes the record, and `ForRepository` puts its transport for the
  installation of the repository under the client of the App
- `internal/server/worker.go` — `newWorker` gives the record to its clients
- `internal/server/server.go` — one record for a board with a GitHub App, given to each `newClients` and to the metrics
- `internal/server/metrics.go` — the lines of the rate limits
- `internal/server/metrics_test.go` — a group of the rate limits of the installations

**Patterns to Follow:**
- `internal/server/clients.go:20-54`
- `internal/server/worker.go:25-33`
- `internal/server/server.go:57-62`
- `internal/server/server.go:150-182`
- `internal/server/worker_test.go:4145-4159`
- `internal/server/setup_test.go:963-968`
- `internal/server/connection_checker_test.go:18-33`
- `task:1`

**Testable:** Yes

**Certainty:** medium — `clients.CallsCountedSoFar` groups the clients of one installation (clients.go:46-54) and the
record of the reads wraps the client of the config (server.go:57-62, 150-151); the variation is a transport for each
installation inside `ForRepository`, which the four builders of clients share.

**Blast radius:** low

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/server/... ./internal/poll/...`

**Depends on:** Task 1

### Task 3: Give the calls left and the reset of the token of gh at GET /metrics in the local mode

**Behavior:** `RateLimitStop` gives the rate limit of the newest answer that it read, and the metrics of the local mode
give `gh_pipeline_rate_limit_remaining` and `gh_pipeline_rate_limit_reset_timestamp_seconds` with no label.

**Acceptance Criteria:**
- [x] `RateLimitStop` gives nothing before its first answer with the headers, and then the rate limit of its newest
  such answer; a 401 does not change it.
- [x] After an answer with the headers to a read of the backfill, the poll or the connection check, the metrics of the
  local mode give its calls left and its reset in Unix seconds, each line a gauge with its `# HELP` and `# TYPE` lines
  and no label.
- [x] A read that the stop at one half refuses sends no request and does not change the lines.
- [x] The lines name no host, no repository and no token, and the read of the metrics makes no call to GitHub.

**Affected Files/Modules:**
- `internal/github/rate_limit_stop.go` — the method that gives the newest rate limit
- `internal/github/rate_limit_stop_test.go` — tests of that method
- `internal/server/server.go` — gives the stop of the local mode to the metrics
- `internal/server/metrics.go` — the lines of the token of `gh`, with no label
- `internal/server/metrics_test.go` — a group of the rate limit of the local mode

**Patterns to Follow:**
- `internal/github/rate_limit_stop.go:10-45`
- `internal/github/rate_limit_stop_test.go:76-113`
- `internal/server/server.go:186-228`
- `internal/server/local_viewer_test.go:291-320`
- `internal/server/server_test.go:695-720`
- `task:2`

**Testable:** Yes

**Certainty:** high — the stop already keeps the rate limit of the newest answer of the token (rate_limit_stop.go:10-45),
and task 2 gives the lines of a rate limit.

**Blast radius:** low

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/github/... ./internal/server/...`

**Depends on:** Task 2

### Task 4: Tell in docs/server.md and docs/design.md which rate limits the metrics give

**Behavior:** The docs tell an operator which rate limits the metrics give, what each of their lines holds, and where
the numbers come from.

**Acceptance Criteria:**
- [x] The part of `docs/server.md` on the metrics lists the two lines of a rate limit, with an example for a board with
  a GitHub App and one for the local mode, and adds them to each sentence or table that lists the lines of the metrics.
- [x] It says which reads give the numbers (the reads of the data, also the read of the rate limit after each minute
  with no other read), that the App as itself and the user tokens of the viewers give none, that a rate limit shows
  from its first answer and keeps its newest answer until the next start, that a GitHub Enterprise Server with no rate
  limit gives no line, and that the label names the ID of an installation and no account.
- [x] `docs/design.md`, in its subsection on the health and the metrics, tells where the record of the rate limits sits
  (under the transport of the installation token, beside the record of the reads), why it skips the requests under
  `/app/` and the answers of 401, and that the local mode reads its stop.
- [x] No sentence of the docs still says that the metrics give no rate limit.

**Affected Files/Modules:**
- `docs/server.md` — the part on the metrics
- `docs/design.md` — the subsection on the health and the metrics

**Patterns to Follow:**
- `docs/server.md:181-236`
- `docs/server.md:1145-1252`
- `docs/design.md:456-497`

**Testable:** No

**Certainty:** high — "The Reads of the Local Mode" (docs/server.md:181-236) and "The Note of Failed Reads"
(docs/server.md:1145-1252, docs/design.md:456-497) tell of the rate limits and the records of the reads in the same
way.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 to 3, and each example matches what the
tests of tasks 2 and 3 assert

**Depends on:** Task 3

## Summary

- 4 tasks. The record comes first, because the metrics of both modes read the rule of the headers that it owns. The
  installations of a GitHub App come before the local mode, because they bring the lines of a rate limit that the local
  mode then gives with no label. The docs come last.
- This change has four tasks, not five: it is one mechanism, the numbers of the rate limits from the headers of the
  answers, and with the other numbers of the story in one change it would hold 9 tasks, 5 criteria and 18 weighted
  files.
- Story criteria covered: the calls left and the reset of each rate limit (tasks 1 to 3); no sign-in and nothing about a
  repository, and no call to GitHub, for the lines of the rate limits (tasks 2 and 3).
- No task has a high blast radius: the record reads only the headers of the answers, and the lines go to an address
  that already needs no sign-in.
