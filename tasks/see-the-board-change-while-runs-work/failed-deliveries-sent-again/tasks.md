## Contents
1. Task 1: Read the attempts of GitHub to send the deliveries of the App, and ask GitHub to send one again
2. Task 2: Ask GitHub every 10 minutes to send again each failed delivery that the store does not hold
3. Task 3: Document how the board gets a failed delivery again

## Story Reference

From US-009, "See the board change while runs work", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-009`).

GitHub does not send a failed delivery again by itself (`docs/design.md:240-241`). At start, and then every 10
minutes, the server reads the attempts of GitHub to send the deliveries of the webhook of the App, and asks GitHub to
send again each delivery whose attempt got no answer or an answer of 500 or above, and that the store does not hold.
GitHub then sends it to `/webhooks` with the same delivery ID, and the worker works it as any delivery. The server
reads the attempts and asks for a delivery with a token that the private key of the App signs, and sends that token
only to `https://api.github.com`.

Story acceptance criteria that this change covers:
- When GitHub fails to deliver a webhook, the board shows the change within 15 minutes.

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
- The board changes nothing in a repository. To ask for a delivery again is a request to the webhook of the App, which
  needs no permission of the App; it is not an action on a run.
- A delivery that GitHub did not try to send, for example during an incident of GitHub, is not in the attempts, and
  the board does not get it.
- A delivery that the board refused on purpose (an answer below 500, for example 401, 400 or 413) is not asked for
  again.
- A delivery older than the 3 days for which GitHub keeps the attempts is not asked for again.
- No page shows the attempts or the deliveries asked for again: the log tells them.

**Deferred:**
- None.

## Codebase Context

- `docs/server.md:524-550`: the receiver answers 202, 400, 401, 413 or 500, and the store keeps a delivery once by its
  delivery ID (`X-GitHub-Delivery`), also when GitHub sends it again. `:546-547` says that the server does not ask
  GitHub to send a failed delivery again; `:581-586` tells the operator to send a failed installation delivery again by
  hand. `docs/design.md:240-241` asks for a pass every 10 minutes; `docs/design.md:361` says that gh-pipeline writes
  nothing to GitHub.
- On main nothing asks GitHub for a delivery again: `internal/server/worker.go` works the deliveries, and
  `internal/schedule` has the loop only (`internal/schedule/loop.go:1-34`).
- `internal/github/app.go:112-126`: `App.Client` reads a repository with an installation token through
  `installationTokenTransport` (`internal/github/installation_token_transport.go:11-35`), which adds the token only for
  `https://api.github.com` and closes the body of a refused token. ghinstallation gives the token that the private key
  signs with `NewAppsTransport`; it adds that token to every request that it carries, also to a redirect to another
  host.
- go-github lists the attempts with `Apps.ListHookDeliveries` (cursor pages, newest first) and asks for a delivery
  again with `Apps.RedeliverHookDelivery(id)`. Each attempt has an integer ID, the delivery ID as `guid`, the event,
  `delivered_at`, `status_code` and `redelivery`. The integer ID names the attempt; the delivery ID is the ID that the
  store keeps.
- `internal/server/deleter.go:1-40` and `internal/server/backfiller.go:34-50`: a job of the server on its own type, run
  by a `schedule.Loop` that `Server.Run` starts (`internal/server/server.go:112-131`); it does nothing before the setup
  ends, and logs an error only when its context did not end.
- `internal/store/store.go:151-173`: the store keeps and reads deliveries by their delivery ID.
- `internal/server/setup_test.go:820-1035`: the fake GitHub keys an answer by method, address and authorization, and
  names a token that the App signs "signed by the App" for the token requests.
- `tasks/learnings.md`: send a token of the App only to `api.github.com`; a fake GitHub returns the error of a
  cancelled context; a test of `internal/server` cannot move the clock, so the interval lives in `internal/schedule`;
  a test that times the worker posts deliveries before `Run` with care; Go commands run through `mise exec`.
- Words: an "attempt" is one try of GitHub to send a delivery, with the answer it got. To "redeliver" is to ask GitHub
  to send a delivery again, the word of the button on GitHub.

## Tasks

### Task 1: Read the attempts of GitHub to send the deliveries of the App, and ask GitHub to send one again

**Behavior:** `github.App` reads the attempts of GitHub to send the deliveries of its webhook, newest first, back to a
time, and asks GitHub to send the delivery of one attempt again. Both requests carry a token that the private key of
the App signs, and only to `https://api.github.com`.

**Acceptance Criteria:**
- [ ] The read gives each attempt with its ID, its delivery ID, its event, its time and its answer, from every page,
  back to the time given, and no attempt older than that time.
- [x] An attempt failed when it got no answer, or an answer of 500 or above. An answer below 500 is not a failure.
- [x] The ask of a delivery again names the ID of its attempt.
- [x] The token that the private key signs goes only to `https://api.github.com`: a redirect to another host, or to
  `http`, carries no token. A private key that does not parse is an error that names the App.
- [x] A refusal of GitHub is explained with its answer and its message, and a rate limit with the time when it resets.

**Affected Files/Modules:**
- `internal/github/delivery_attempt.go` — new: the attempt and its failure
- `internal/github/app.go` — the read of the attempts and the ask again
- `internal/github/app_test.go` — groups for the attempts and the ask again
- `internal/github/installation_token_transport.go` — the token that the App signs, sent only to `api.github.com`
- `internal/github/testdata/` — new recorded answers of the attempts, on two pages

**Patterns to Follow:**
- `internal/github/app.go:112-147`
- `internal/github/installation_token_transport.go:11-35`
- `internal/github/app_test.go:295-444`
- `internal/github/client.go:376-397`

**Testable:** Yes — through `github.App` with a fake transport and recorded answers.

**Certainty:** low — a new integration: the delivery log of the App's webhook with a token that the private key signs;
which attempts GitHub lists, and with what answer for a timeout, is not checked live.

**Blast radius:** high — credential handling: the private key of the App signs a token for a new endpoint.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Ask GitHub every 10 minutes to send again each failed delivery that the store does not hold

**Behavior:** At start, and then every 10 minutes, the server asks GitHub to send again each failed delivery that the
store does not hold. GitHub sends it to `/webhooks`, and the worker works it.

**Acceptance Criteria:**
- [ ] At start, after the setup ended, the server reads the attempts of the last 3 days. Each later pass reads back to
  one minute before the start of the pass before it.
- [ ] A pass asks again each delivery that has a failed attempt and that the store does not hold, once in the pass,
  also when it has several failed attempts. A delivery that the store holds, for example one that a later attempt
  delivered, is not asked for again.
- [ ] A pass asks again at most 100 deliveries, oldest first; the next pass asks for the others.
- [ ] A delivery that GitHub sends again is worked as any delivery: its change shows on the board within 15 minutes
  after the failed attempt.
- [ ] Before the setup ends, a pass does nothing. A refusal of GitHub ends the pass with a warning that names the
  cause, and the next pass tries again. A stop of the server ends a pass.
- [ ] The log names the number of deliveries asked for again in a pass that asked for one or more.

**Affected Files/Modules:**
- `internal/server/redeliverer.go` — new: the pass, run by a `schedule.Loop` every 10 minutes
- `internal/server/redeliverer_test.go` — new
- `internal/server/server.go` — start the loop
- `internal/store/store.go` — whether the store holds a delivery
- `internal/store/store_test.go`
- `internal/server/setup_test.go` — fake answers of the attempts and of the ask again

**Patterns to Follow:**
- `internal/server/deleter.go:1-40`
- `internal/server/backfiller.go:34-50`
- `internal/server/server.go:105-131`
- `internal/server/deleter_test.go:17-101`
- `internal/store/store.go:151-173`
- `task:1`

**Testable:** Yes — start a board with a fake GitHub, then read the requests of the fake and the log.

**Certainty:** medium — `internal/server/deleter.go:1-40` is a job of the server run by a `schedule.Loop`; the
variation is a window of time from one pass to the next, and a limit on the asks of a pass.

**Blast radius:** low — the number of asks of a pass has a limit, and each ask only sends a delivery again to the
board.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Document how the board gets a failed delivery again

**Behavior:** `docs/server.md` tells that the server asks GitHub to send a failed delivery again, when, which, and
with which token; `docs/design.md` no longer says that gh-pipeline writes nothing to GitHub.

**Acceptance Criteria:**
- [ ] "The Signature" no longer says that the server does not ask GitHub to send a failed delivery again, and tells the
  pass at start and every 10 minutes, the attempts that count as failed, the limit of 100, and the log line.
- [ ] "A Repository That Is Not in the Store" tells that a failed installation delivery comes again within 10 minutes,
  and keeps the steps by hand for a delivery older than 3 days.
- [ ] "The App" tells that the App reads, and asks GitHub to send a failed delivery of its own webhook again, which
  changes nothing in a repository.
- [ ] `docs/design.md` "Security" says that gh-pipeline changes nothing in a repository, and that the server asks GitHub
  only to send a failed delivery of its webhook again.

**Affected Files/Modules:**
- `docs/server.md`
- `docs/design.md`

**Patterns to Follow:**
- `docs/server.md:524-550`
- `docs/server.md:581-586`
- `docs/design.md:359-365`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:524-550` documents the answers of the receiver in the same form.

**Blast radius:** low — documentation.

**Verification:** Each statement matches the tests of Tasks 1 and 2.

**Depends on:** Task 2

## Summary

- 3 tasks. The change stands alone under five tasks: it is the first request of the board that asks GitHub to do
  something, with a token that the private key of the App signs, and it shares no type with the work of the runs,
  pushes and pull requests or with the page.
- Story criterion covered: when GitHub fails to deliver a webhook, the board shows the change within 15 minutes. The
  pass every 10 minutes leaves 5 minutes for GitHub to send the delivery and for the worker to work it.
- Task 1 is `low` certainty and `high` blast radius: a new integration of GitHub, with a token of the App for a new
  endpoint.
