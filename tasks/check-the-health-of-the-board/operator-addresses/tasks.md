## Contents
1. Task 1: Count the failed reads of the board and give the time since its last successful read
2. Task 2: Answer GET /health with whether the store and the reads from GitHub work
3. Task 3: Give the time since the last successful read and the count of failed reads at GET /metrics
4. Task 4: Count the failed webhook deliveries at GET /metrics
5. Task 5: Tell in docs/server.md and docs/design.md how an operator checks the board

## Story Reference

From US-029, "Check the health of the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-029`).

The board answers two addresses that need no sign-in. `GET /health` answers `200` when the board works, and `503`
when its store fails or when no read from GitHub succeeded in the last 10 minutes, with a body that names what
failed. `GET /metrics` gives, in the text format of Prometheus, the time since the last successful read from GitHub,
the number of reads that failed, and, with a GitHub App, the number of webhook deliveries that failed. Neither address
shows a repository name, a token or data of a commit, and neither makes a call to GitHub.

Story acceptance criteria that this change covers:
- A health address answers `200` when the board works. It answers `503` when the store fails, or when no read from
  GitHub succeeded in the last 10 minutes. The body of the answer names the check that failed.
- The metrics also give the time since the last successful read from GitHub, the number of reads that failed, and the
  number of webhook deliveries that failed.
- Both addresses answer with no sign-in. They show no repository name, no token and no data of a commit, so a board
  with a public address gives away nothing about its repositories. (For the two addresses and each line that this
  change gives.)
- A check of the health address, or a read of the metrics, makes no call to GitHub.

Choices that the story leaves open, and that this change makes:
1. The paths are `GET /health` and `GET /metrics`, at the listen address, in each mode. With a GitHub App they need no
   sign-in, before and after the setup, and only these two exact paths are free of it. In the local mode they answer
   only at a loopback host, as every path of the local mode does.
2. The health address judges two parts, the store and GitHub, and gives each on a line of a plain text body: `ok`, or
   what failed. The part of the store fails when a read of the repositories of the store fails. The part of GitHub
   fails when more than 10 minutes passed since the newest successful read of `github.Reads`, or since the start of the
   board while no read succeeded, and the store holds a repository. A board whose store holds no repository (before
   the end of the setup, or with no installation) reads nothing, so the part of GitHub passes. When the read of the
   store fails, the part of GitHub judges by the time alone. The body holds no text of an error, and the health
   address writes no log line: a probe comes every few seconds, and the jobs of the board already log each store error.
3. A successful read is a success of `github.Reads`: a status below 400, or 404, 409 or 422, also the read of the rate
   limit after each minute with no other read. A refusal of the rate limit makes the board read nothing until its
   reset, so the part of GitHub fails 10 minutes after the start of a refusal with no other successful read.
4. The metrics use the text format of Prometheus, version 0.0.4 (the open question of the stories file), written by the
   board with no new module. The lines: `gh_pipeline_time_since_last_successful_read_seconds` (gauge, whole seconds,
   counted from the start of the board while no read succeeded), `gh_pipeline_failed_reads_total` (counter) and
   `gh_pipeline_failed_webhook_deliveries_total` (counter). Each counter starts at 0 at each start of the board.
5. A failed read is a failure of `github.Reads`: no answer, also at the end of the timeout of a read, or a status of 500
   or above.
6. A failed webhook delivery is a request to `POST /webhooks`, after the end of the setup, that the board does not
   answer with 202: no valid signature, a payload above 25 MB, a signed request that is no delivery, or a delivery that
   the store cannot keep. GitHub records each of these as a failed delivery. A request with no valid signature counts
   also when GitHub did not send it, so a wrong webhook secret shows. A request before the end of the setup counts
   not, because GitHub sends the ping of the creation of the App before the board has the webhook secret. A board in
   the local mode has no receiver of webhooks and gives no line of failed deliveries.

## Boundaries

**Out of scope:**
- From the non-goals of the stories file: "Alerts, and charts of trends over many weeks. US-029 gives numbers to the
  tools of an operator, and the board itself sends no alert." and "Any action on GitHub: no start, cancel or re-run of
  a run, and no approval of a deploy."
- A delivery that never reaches the board, for example while the board is down or GitHub cannot reach it, is not a
  failed delivery of the metrics. A delivery that the board accepts and the worker later skips because it cannot read
  its payload is not one either.
- The health address does not tell a failed read apart from a refusal of the rate limit, and it does not judge the
  receiver of webhooks, the poll or the backfill on their own.
- No count for each repository, each job or each path, no histogram, and no new Go module.
- The pages, the notes and the log lines of the board do not change.

**Deferred:**
- The calls left and the time of the reset of each rate limit that the board uses: the metrics address gives no line
  of a rate limit.

## Codebase Context

- `github.Reads` (`internal/github/reads.go`) records the outcome of each read of the data of the repositories: the
  backfill, the worker, the poll and the read of the rate limit after each minute with no other read
  (`internal/server/connection_checker.go`). It sorts each answer into a success, a failure or neither (`record`,
  :67-81), and keeps under one lock the time of the start, the newest read, the newest success, a flag and a refusal.
  `LastReadAt` (:61-65) gives a time under the lock with no call of `changed`. It keeps no count. Its tests run in
  `testing/synctest` (`internal/github/reads_test.go`, groups "answers" :89-200 and "last read" :201-261).
- `server.Server` builds one `Reads` in each mode (`internal/server/server.go:150-151` with a GitHub App,
  :213-214 in the local mode) and registers its routes in `newWithGitHubApp` (:127-184) and `newInLocalMode`
  (:186-228). `needsSignIn` (:343-353) frees `/signin`, `/signin/done`, `/webhooks` and the assets from the sign-in,
  and the setup pages before the setup ends. In the local mode, `ServeHTTP` (:294-315) answers 403 at a host that is
  not a loopback host, and no path needs a sign-in.
- `connectionChecker.readRateLimit` reads the repositories of the store with `Store.Repositories`
  (`internal/server/connection_checker.go:43-50`); the store has no other method of a check. The store runs in WAL mode
  (`internal/store/store.go:213`), so a read does not wait for a write.
- The receiver (`internal/server/receiver.go:26-62`) answers 401 before the end of the setup and for no valid
  signature, 413 for a payload above 25 MB, 400 for a signed request that is no delivery, 500 when the store cannot
  keep the delivery, and 202 for a kept one. `callCounter` (`internal/github/call_counter.go:8-27`) counts with an
  atomic counter that another goroutine reads.
- The tests of `internal/server` run the board in `testing/synctest` on an in-memory listener
  (`connection_checker_test.go:18-33`). `server_test.go` holds the group "sign-in rule" (:857-943), the group "failed
  reads" (:1254-) and the fakes `gitHubThatStops` (:1544-1573) and `gitHubWithServerErrors` (:1575-1595).
  `receiver_test.go` holds `postDelivery` (:235) and `signedWith` (:252), and the group "refuse" (:105-172).
- The fake GitHub answers 404 to a request that it does not know, and `Reads` counts a 404 as a success. A test whose
  reads must fail fails each path of the job, also the request for an installation token and `GET /rate_limit`
  (learning "A test that makes every read of a job fail must also fail its token request and GET /rate_limit").
- The word `check` names the read of the rate limit of `connectionChecker`. The code of the health address does not
  call its parts checks.
- `docs/server.md` lists the paths with no sign-in in "Sign In to the Board" (:755-763), and the paths of the local
  mode in "The Local Mode" (:106-107). "Old Runs and Deliveries" (:3095-3119) ends the file. `docs/design.md` ends "The
  Server" with "The Note of Failed Reads" (:456-497), and "Security" (:579-596) says that every page needs a sign-in
  with a GitHub App.

## Tasks

### Task 1: Count the failed reads of the board and give the time since its last successful read

**Behavior:** `github.Reads` counts each failed read since the start of the board, and gives the time since the
newest successful read, or since the start of the board while no read succeeded.

**Acceptance Criteria:**
- [x] Each read that the record sorts as a failure (no answer to a read that its caller did not cancel, also at the end
  of its timeout, or a status of 500 or above) adds one to the count of failures, also while a refusal of the rate
  limit holds and while the problem of the reads already shows.
- [x] A success, an answer that changes nothing (401, 403, 429 or another status from 400 to 499), a read that its
  caller cancels, and a refusal that `RecordRefusal` records add nothing to the count.
- [x] The count is 0 at the start of the board.
- [x] The time since the last successful read counts from the newest success. While no read succeeded since the start
  of the board, it counts from the start. A failure and a refusal do not change it.
- [x] Neither number calls `changed`, and both are safe to read from another goroutine while reads go on.

**Affected Files/Modules:**
- `internal/github/reads.go` — the count of failures, and the two methods that give the count and the time since the
  last successful read
- `internal/github/reads_test.go` — tests of the count and of the time

**Patterns to Follow:**
- `internal/github/reads.go:61-65`
- `internal/github/reads.go:83-112`
- `internal/github/reads_test.go:89-200`
- `internal/github/reads_test.go:201-261`

**Testable:** Yes

**Certainty:** high — `Reads.LastReadAt` (reads.go:61-65) gives a time under the lock of the record, and each failure
lands in `recordFailure` (:99-112).

**Blast radius:** low

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/github/...`

**Depends on:** None

### Task 2: Answer GET /health with whether the store and the reads from GitHub work

**Behavior:** At `/health`, the board answers `200` when its store gives its repositories and a read from GitHub
succeeded in the last 10 minutes, and `503` when either part fails, with a plain text body that gives each part and
what failed. The address needs no sign-in, before and after the setup, and makes no call to GitHub.

**Acceptance Criteria:**
- [x] A board whose store works and whose newest successful read is less than 10 minutes old answers `200`, with a
  `text/plain` body that gives the store and GitHub each as ok.
- [x] A store whose read of the repositories fails, for example after its table of repositories was renamed, makes
  the answer `503`, and the body names the store as the part that failed.
- [x] When more than 10 minutes passed since the newest successful read, and the store holds a repository, the answer
  is `503`, and the body names GitHub and the 10 minutes. While no read succeeded since the start of the board, the 10
  minutes count from the start, so the first 10 minutes after a start pass.
- [x] After GitHub answers again, the next successful read, for example the read of the rate limit a minute later,
  makes the answer `200` again.
- [x] A board whose store holds no repository, before the end of the setup or with no installation, passes the part of
  GitHub at any time. When the read of the store fails, the part of GitHub judges by the time alone.
- [x] With a GitHub App, a `GET /health` with no sign-in gets the answer, before the setup ends and after it, and does
  not go to `/signin`. A path that only starts with `/health` still needs a sign-in. In the local mode, `/health`
  answers at a loopback host, and 403 at another host, as each path of the local mode does.
- [x] The body holds no repository name, no token, no data of a commit and no text of an error.
- [x] The answer makes no call to GitHub: the requests, the reads of the rate limit and the webhook requests of the fake
  GitHub do not grow. The health address writes no log line.

**Affected Files/Modules:**
- `internal/server/health.go` — new: the type that answers `/health` from the store and the record of the reads
- `internal/server/health_test.go` — new: `TestHealth`, through a board that runs in `testing/synctest`
- `internal/server/server.go` — the route `GET /health` in both constructors, and the path in `needsSignIn`
- `internal/server/server_test.go` — the group "sign-in rule": `/health` needs no sign-in, a longer path does

**Patterns to Follow:**
- `internal/server/server.go:343-353`
- `internal/server/server.go:127-228`
- `internal/server/connection_checker.go:43-50`
- `internal/server/server_test.go:857-943`
- `internal/server/server_test.go:1254-1300`
- `internal/server/server_test.go:1544-1595`
- `internal/server/connection_checker_test.go:18-33`
- `internal/server/local_viewer_test.go:291-304`
- `internal/server/receiver_test.go:163-172`
- `task:1`

**Testable:** Yes

**Certainty:** medium — `needsSignIn` frees `/webhooks` and the assets from the sign-in (server.go:343-353), and the
connection check reads the repositories of the store (connection_checker.go:43-50); the variation is the first answer
of the board for a tool rather than a browser, whose status judges the whole board.

**Blast radius:** high — authorization: it adds a path that needs no sign-in to a board whose every page needs one, so
a rule that frees more than the exact path opens the pages of private repositories to anyone who knows the public
address.

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/server/...`

**Depends on:** Task 1

### Task 3: Give the time since the last successful read and the count of failed reads at GET /metrics

**Behavior:** At `/metrics`, the board answers in the text format of Prometheus with the seconds since its last
successful read from GitHub and the number of its failed reads since the start. The address needs no sign-in, before
and after the setup, and makes no call to GitHub.

**Acceptance Criteria:**
- [x] The answer is `200` with the content type of the text format of Prometheus, version 0.0.4, and each line of a
  number follows its `# HELP` and `# TYPE` lines.
- [x] `gh_pipeline_time_since_last_successful_read_seconds` is a gauge: the whole seconds since the newest successful
  read, or since the start of the board while no read succeeded.
- [x] `gh_pipeline_failed_reads_total` is a counter: the number of failed reads since the start of the board, 0 after a
  start.
- [x] With a GitHub App, a `GET /metrics` with no sign-in gets the answer, before the setup ends and after it. A path
  that only starts with `/metrics` still needs a sign-in. In the local mode, `/metrics` answers at a loopback host, and
  403 at another host.
- [x] The answer holds no repository name, no token and no data of a commit, and makes no call to GitHub: the
  requests, the reads of the rate limit and the webhook requests of the fake GitHub do not grow.

**Affected Files/Modules:**
- `internal/server/metrics.go` — new: the type that answers `/metrics` from the record of the reads
- `internal/server/metrics_test.go` — new: `TestMetrics`, through a board that runs in `testing/synctest`
- `internal/server/server.go` — the route `GET /metrics` in both constructors, and the path beside `/health` in
  `needsSignIn`
- `internal/server/server_test.go` — the group "sign-in rule": `/metrics` needs no sign-in, a longer path does

**Patterns to Follow:**
- `task:2`
- `internal/server/server.go:343-353`
- `internal/server/server_test.go:857-943`
- `internal/server/server_test.go:1544-1595`
- `internal/server/connection_checker_test.go:18-33`

**Testable:** Yes

**Certainty:** medium — task 2 gives the route and the rule of no sign-in; the variation is the text format of
Prometheus, which no code of the repository writes yet, written by hand with no new module.

**Blast radius:** high — authorization: a second path that needs no sign-in on a board with a GitHub App; also a
contract consumed outside this repository, because the alerts of an operator read the names of the lines.

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/server/...`

**Depends on:** Task 2

### Task 4: Count the failed webhook deliveries at GET /metrics

**Behavior:** With a GitHub App, each request to `POST /webhooks` after the end of the setup that the board does not
answer with 202 adds one to `gh_pipeline_failed_webhook_deliveries_total`, which the metrics give. A board in the local
mode gives no such line.

**Acceptance Criteria:**
- [x] Each of these requests after the end of the setup adds one: no valid signature (401), a payload above 25 MB
  (413), a signed request with no delivery ID or no event (400), and a delivery that the store cannot keep (500).
- [x] A delivery that gets 202, also one whose ID the store already holds, adds nothing.
- [x] A request before the end of the setup adds nothing.
- [x] The line is a counter with its `# HELP` and `# TYPE` lines, 0 after a start, with webhooks and in the poll mode.
  The metrics of the local mode have no line of failed deliveries.
- [x] The line holds no delivery ID, and the read of the metrics makes no call to GitHub.

**Affected Files/Modules:**
- `internal/server/receiver.go` — the count of failed deliveries, and the method that gives it
- `internal/server/metrics.go` — the line of failed deliveries when the board has a receiver
- `internal/server/metrics_test.go` — a group of failed deliveries
- `internal/server/server.go` — gives the receiver to the metrics with a GitHub App

**Patterns to Follow:**
- `internal/server/receiver.go:26-62`
- `internal/github/call_counter.go:8-27`
- `internal/server/receiver_test.go:105-172`
- `internal/server/receiver_test.go:235-260`
- `task:3`

**Testable:** Yes

**Certainty:** high — each refusal of the receiver ends in `receive` or `refuse` (receiver.go:26-62), and `callCounter`
(call_counter.go:8-27) counts with an atomic counter that another goroutine reads.

**Blast radius:** low

**Verification:** tests pass: `mise exec -- go test -tags=unit ./internal/server/...`

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md how an operator checks the board

**Behavior:** The docs tell an operator what the two addresses answer, when the health address answers `503`, what each
line of the metrics counts, and that neither address needs a sign-in or gives away data of a repository.

**Acceptance Criteria:**
- [ ] A new section of `docs/server.md`, after "Old Runs and Deliveries", tells of the health address: its two parts,
  `200` and `503`, the 10 minutes and from when they count, that the read of the rate limit after each minute with no
  other read counts as a successful read, that a board with no repository passes the part of GitHub, that a refusal of
  the rate limit (the stop at one half of the local mode, or a used-up limit with a GitHub App) makes it `503` after 10
  minutes with no successful read, and an example of each body.
- [ ] The same section tells of the metrics: the text format of Prometheus, each line with its type and an example
  answer, that a failed read and a failed delivery count as the choices above say, that a delivery that
  never reaches the board is not counted, that each counter starts at 0 at each start, and that the local mode has no
  line of failed deliveries. It gives an example of a scrape config of Prometheus.
- [ ] The section says that both addresses need no sign-in, show no repository name, no token and no data of a commit,
  and make no call to GitHub, and that a proxy in front of the board can keep them from the internet.
- [ ] "Sign In to the Board" lists `/health` and `/metrics` among the paths with no sign-in, and "The Local Mode" names
  them among the paths of the local mode. A search of `docs/server.md` for "no sign-in", "every page" and "answer 404"
  finds no other list of paths that leaves them out.
- [ ] `docs/design.md` gets a subsection after "The Note of Failed Reads" that tells how the two addresses read the
  record of the reads, the store and the receiver, and why they make no call to GitHub. Its "Security" says that
  `/health` and `/metrics` need no sign-in and what they show.
- [ ] No sentence of the docs names a line of a rate limit at the metrics address.

**Affected Files/Modules:**
- `docs/server.md` — the new section, "Sign In to the Board", "The Local Mode"
- `docs/design.md` — the new subsection of "The Server", "Security"

**Patterns to Follow:**
- `docs/server.md:755-763`
- `docs/server.md:100-125`
- `docs/server.md:1145-1252`
- `docs/server.md:3095-3119`
- `docs/design.md:456-497`
- `docs/design.md:579-596`

**Testable:** No

**Certainty:** high — "The Note of Failed Reads" (docs/server.md:1145-1252, docs/design.md:456-497) tells of the record
of the reads in the same way.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 to 4, and each example matches what
the tests of tasks 2 to 4 assert

**Depends on:** Task 4

## Summary

- 5 tasks. The numbers of the record of the reads come first, because both addresses read them. The health address
  comes before the metrics, because it brings the rule of a path with no sign-in that the metrics then share. The count
  of failed deliveries comes after the metrics, because the metrics are the first place where a test can read it. The
  docs come last.
- Story criteria covered: the health address (tasks 1 and 2); the time since the last successful read, the failed
  reads and the failed deliveries (tasks 1, 3 and 4); no sign-in and nothing about a repository (tasks 2, 3 and 4, for
  the two addresses and their lines); no call to GitHub (tasks 2, 3 and 4).
- Not covered here: the calls left and the reset of each rate limit at the metrics address.
- High blast radius: tasks 2 and 3, the two paths that need no sign-in on a board with a GitHub App.
