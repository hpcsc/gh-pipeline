## Contents
1. Task 1: Keep the data of the board in a SQLite database in the data folder
2. Task 2: Refuse a webhook with no valid signature, and keep each delivery that has one
3. Task 3: Keep the repositories that each installation adds and removes
4. Task 4: Work after a restart the deliveries that the server kept and did not work
5. Task 5: Document the webhooks and the database

## Story Reference

From US-007, "Run a board for the repositories of a team", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-007`).

GitHub sends the webhooks of the App to `POST /webhooks`. The server checks the signature of each request with the
webhook secret of the App, refuses a request with no valid signature, and keeps each delivery in a SQLite database
in the data folder. A worker works the deliveries in the order received: the `installation` and
`installation_repositories` deliveries tell it which repositories each installation of the App adds and removes, and
it keeps them. The database stays after a restart, and the worker works each delivery that it did not work before
the stop.

Story acceptance criteria that this change covers:
- The server refuses a webhook with no valid signature.
- After a restart, the data stays. (The setup after a restart is not here.)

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
- The worker changes nothing for a delivery of `workflow_run`, `workflow_job`, `push`, `deployment_status`,
  `pull_request` or `ping`. It keeps each one, and counts it as worked.
- A read of the installations of the App or of their repositories through the API. The repositories in the store
  come only from deliveries. When GitHub fails to deliver an `installation` webhook, the store does not hold those
  repositories.
- A delivery that GitHub failed to deliver. The server does not ask GitHub to send it again.
- A suspended installation, and a repository that changes its name. The store keeps a repository by its ID, with the
  name of the delivery that added it.
- The deletion of old deliveries. The server keeps every delivery.
- The database has one version of its tables. An upgrade of a database that older tables made is out of scope.
- Any read of a repository through GitHub, and any change to the pages of the board.

**Deferred:**
- The commits and the runs of each repository.

## Codebase Context

- `internal/server` has the server of `gh-pipeline serve`: the config (data folder, public address, listen address,
  and an `*http.Client` for GitHub), the setup page, the credentials file `app.json` in the data folder, and the rule
  that every page needs a sign-in after the setup, except the sign-in pages and, before the setup ends, the setup
  pages. `github.App` in `internal/github/app.go` holds the webhook secret. The manifest of the App names an active
  webhook at `/webhooks` of the public address. The data folder has mode `0700` when the server creates it. Find the
  code by these names.
- `docs/design.md:194-215` is the receiver and the worker: the receiver checks `X-Hub-Signature-256`, writes the
  delivery to the store and answers 202; the worker reads the next delivery and writes what changed; the worker
  writes each change only once, by the delivery ID first.
- `docs/design.md:236-269` is the store: SQLite in WAL mode through `modernc.org/sqlite`, which needs no cgo, so the
  release binaries stay static. Its tables include `installations` (by installation ID: the account),
  `repositories` (by repository ID: the installation, the full name) and `deliveries` (by delivery ID: the event, the
  payload, the time of receipt and of the work). `docs/design.md:332`: the server gets tests with recorded payloads
  and a temporary SQLite file.
- go-github v93 checks the signature of a webhook (`ValidatePayload`, which compares with `hmac.Equal`), and reads
  the delivery ID and the event of a request (`DeliveryID`, `WebHookType`). It parses a payload into its event type
  (`ParseWebHook`), which gives the installation and its repositories for `installation` and
  `installation_repositories`. GitHub sends a payload of at most 25 MB, and sends `ping` when it creates the webhook
  of an App.
- `internal/github/client.go:42-54` wraps one go-github call in `internal/github`, so the rest of the code gets plain
  values and no go-github type.
- `.goreleaser.yaml:7-17` builds the binary with `CGO_ENABLED=0` for linux, darwin and windows, on amd64 and arm64.
  `Taskfile.test.yml:4-6` runs the unit tests with `-race`.
- `tasks/learnings.md`: each test file starts with the `unit` build tag. Each branch of a call in `internal/github`
  needs a test in `internal/github`. `clerk lint` refuses a method that lives apart from the file that declares its
  type.
- Words: "delivery" is one webhook that GitHub sent, by the ID of `X-GitHub-Delivery`; not "event", which is the
  kind of a delivery and of a run. "Installation" is one install of the App on an account, with its repositories.
  "Store" is the database of the board; not "repository", which is a repository on GitHub. "Worked" says that the
  worker took a delivery.

## Tasks

### Task 1: Keep the data of the board in a SQLite database in the data folder

**Behavior:** The server opens a SQLite database in its data folder at start, and closes it when it stops. The first
open creates the tables of installations, repositories and deliveries. A later open keeps their rows.

**Acceptance Criteria:**
- [x] The server opens its database in the data folder, as a SQLite file in WAL mode, through `modernc.org/sqlite`.
- [x] The first open creates the tables of installations, repositories and deliveries. An open of the same file
  keeps the rows that an earlier open wrote.
- [x] The database file and the files that SQLite adds beside it can be read only by the server's user.
- [x] The server closes the database when it stops.
- [x] A database that the server cannot open stops the start, with a message that names the file.
- [x] `go build ./...` with `CGO_ENABLED=0` passes for linux, darwin and windows, on amd64 and arm64.
- [x] `task test:unit`, which runs with `-race`, passes with the tests of the store.

**Affected Files/Modules:**
- `internal/store/store.go` — new: the database of the board.
- `internal/store/store_test.go` — new.
- `go.mod`, `go.sum` — `modernc.org/sqlite`.
- `internal/server/server.go` — the server opens and closes the store.

**Patterns to Follow:**
- `docs/design.md:236-269`
- `.goreleaser.yaml:7-17`

**Testable:** Yes — the tests are written in this task, with a temporary database file.

**Certainty:** low — the repository has no database; `modernc.org/sqlite` must build for six targets with no cgo and
pass the tests under `-race`.

**Blast radius:** low — the database holds a copy of what GitHub sent, in a data folder that only the server's user
can enter.

**Verification:** `task test:unit` passes. `CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build ./...` passes for each of
the six targets.

**Depends on:** None

### Task 2: Refuse a webhook with no valid signature, and keep each delivery that has one

**Behavior:** `POST /webhooks` checks `X-Hub-Signature-256` with the webhook secret of the App. A request with no
valid signature gets 401 and changes nothing. A request with one is a delivery: the server keeps it in the store and
answers 202.

**Acceptance Criteria:**
- [x] A request to `/webhooks` whose `X-Hub-Signature-256` is the signature of its body with the webhook secret is
  kept in the store, with its delivery ID, its event, its payload and the time of receipt, and gets 202.
- [x] A request with no `X-Hub-Signature-256`, with only the SHA-1 signature, with the signature of another secret,
  or with the signature of another body gets 401, and the store keeps nothing.
- [x] A body above 25 MB gets 413, and the store keeps nothing.
- [x] A delivery whose ID the store already holds gets 202, and the store holds it once.
- [x] A `ping` signed with the webhook secret after the setup gets 202, also in the run of the server in which the
  setup ends. The `ping` that GitHub sends when it creates the App comes in before the server has the webhook
  secret, gets 401, and GitHub shows it as a failed delivery.
- [x] `/webhooks` needs no sign-in. Before the setup ends, it refuses every request, because the server has no
  webhook secret.
- [x] No log line holds the webhook secret or the payload of a delivery.

**Affected Files/Modules:**
- `internal/github/delivery.go` — new: a delivery, from a request that the webhook secret signed.
- `internal/github/delivery_test.go` — new.
- `internal/server/webhooks.go` — new: the receiver.
- `internal/server/webhooks_test.go` — new.
- `internal/store/store.go` — keep a delivery.
- `internal/store/store_test.go`
- `internal/server/server.go` — the route of `/webhooks`, outside the sign-in rule.

**Patterns to Follow:**
- `internal/github/client.go:42-54`
- `docs/design.md:194-215`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:42-54` wraps one go-github call in `internal/github`; a check of
a request that comes in, not of an answer to a request that goes out, is the variation.

**Blast radius:** high — authentication of GitHub: the webhook secret decides which requests the server takes as
GitHub's.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: Keep the repositories that each installation adds and removes

**Behavior:** A worker in the server takes the deliveries one at a time, in the order received. An `installation` or
`installation_repositories` delivery adds or removes the installation and its repositories in the store. A delivery
of any other event changes nothing, and counts as worked.

**Acceptance Criteria:**
- [ ] An `installation` delivery with the action `created` keeps the installation, with its account, and each of
  its repositories, with its ID and its full name.
- [ ] An `installation` delivery with the action `deleted` removes the installation and its repositories.
- [ ] An `installation_repositories` delivery with the action `added` keeps the repositories that it adds, and with
  `removed` removes the repositories that it removes. The other repositories of the installation stay.
- [ ] A delivery of any other event or action changes no installation and no repository, and counts as worked.
- [ ] A delivery that the worker cannot read is logged with its delivery ID, counts as worked, and does not stop the
  work of the next deliveries.
- [ ] The worker takes the deliveries one at a time, in the order received. A delivery that comes in while the
  worker has no work is worked within a few seconds.
- [ ] The log names each installation that changed, its account, and the number of repositories that it added and
  removed.

**Affected Files/Modules:**
- `internal/github/delivery.go` — the installation and the repositories that an installation delivery names.
- `internal/github/delivery_test.go`
- `internal/github/testdata/` — recorded payloads of `installation` and `installation_repositories`.
- `internal/server/worker.go` — new: the worker.
- `internal/server/worker_test.go` — new.
- `internal/store/store.go` — installations, repositories, and the deliveries that are not worked.
- `internal/store/store_test.go`
- `internal/server/server.go` — the server starts and stops the worker.

**Patterns to Follow:**
- `internal/github/client.go:149-169`
- `internal/github/client_test.go:785-840`
- `task:2`

**Testable:** Yes — the tests are written in this task, with recorded payloads and a temporary database file.

**Certainty:** medium — `internal/github/client.go:149-169` maps one go-github value to a plain value; the payloads
of the installation events and a worker that runs beside the HTTP server are the variation.

**Blast radius:** low — the repositories in the store decide what the server reads, not what a viewer sees; the
list of a viewer comes from GitHub.

**Verification:** `task test:unit` passes.

**Depends on:** Task 2

### Task 4: Work after a restart the deliveries that the server kept and did not work

**Behavior:** At start, the worker works each delivery that the store holds and did not work, in the order received.
A delivery is worked once, also across a restart.

**Acceptance Criteria:**
- [ ] A server that starts on a database with deliveries that were not worked works them, in the order received,
  before the deliveries that come in after the start.
- [ ] A delivery that was worked before a stop is not worked again after the restart.
- [ ] The installations and the repositories that the store holds stay after a restart.
- [ ] A stop while the worker works a delivery leaves that delivery not worked, or worked with all of its changes.

**Affected Files/Modules:**
- `internal/server/worker.go` — the work at start.
- `internal/server/worker_test.go`
- `internal/store/store.go` — a delivery and its changes in one transaction.
- `internal/store/store_test.go`

**Patterns to Follow:**
- `task:3`

**Testable:** Yes — the tests are written in this task, with a database file that two servers open one after the
other.

**Certainty:** high — the worker of `task:3`, started on a database that holds deliveries.

**Blast radius:** low — a delivery worked twice or not at all changes a copy of what GitHub sent.

**Verification:** `task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document the webhooks and the database

**Behavior:** `docs/server.md` tells how the server takes webhooks and what its data folder holds.

**Acceptance Criteria:**
- [ ] `docs/server.md` tells that the server refuses a webhook with no valid signature, keeps each delivery, and
  works the installation deliveries to know the repositories of each installation.
- [ ] `docs/server.md` lists what the data folder holds, and tells that the database and the setup stay after a
  restart.
- [ ] `docs/server.md` tells that a repository whose `installation` webhook GitHub failed to deliver is not in the
  store.

**Affected Files/Modules:**
- `docs/server.md` — webhooks and the data folder.

**Patterns to Follow:**
- `docs/cli.md`

**Testable:** No

**Certainty:** high — `docs/cli.md` is the precedent for the docs of a mode of the binary.

**Blast radius:** low — documentation only.

**Verification:** Read `docs/server.md` against the tests of tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the store first (task 1), because the receiver keeps each delivery in it; then the receiver with its check
  of the signature (task 2), the worker that keeps the repositories of each installation (task 3), and the work of
  the deliveries kept before a restart (task 4). The docs come last (task 5).
- Story acceptance criteria covered: the server refuses a webhook with no valid signature (task 2); the data stays
  after a restart (tasks 1 and 4).
- Deferred from the story: the read of the commits and runs of each repository, and the deletion of old runs.
- Assessments: task 1 is low certainty, because the repository has no database. Task 2 is high blast radius,
  because the signature check decides which requests count as GitHub's.
