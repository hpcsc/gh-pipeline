## Contents
1. Task 1: Read the installations of the App and the repositories of each from GitHub
2. Task 2: Keep the installations and the repositories that GitHub lists
3. Task 3: Read the installations of the App at start and every minute in the poll mode
4. Task 4: Document how a board in the poll mode gets its repositories

## Story Reference

From US-017, "Run a board with no public address", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-017`).

A board in the poll mode gets no `installation` and no `installation_repositories` webhook, so no delivery brings a
repository into its store. In the poll mode the board reads the installations of its GitHub App, and the repositories
of each, from the REST API at start and every minute, and the store keeps exactly that set. A repository that joins
the store gets its backfill at once, so a reload of its page shows its last 50 commits and their runs. A repository
that GitHub no longer lists leaves the store, as it does after an installation delivery.

Story acceptance criterion that this change covers (the repositories half): `gh-pipeline serve` starts with an
address that the browsers of the team reach and GitHub does not reach. A board that GitHub cannot reach gets its
repositories from GitHub with no webhook.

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
- A board with webhooks reads no installation from the REST API: its repositories still come only from deliveries.
- An open page does not change: a repository and its backfill show after a reload.
- After its backfill, a repository of a board in the poll mode does not follow its runs, jobs, pushes or pull
  requests: the page shows what the backfill read.
- The page `/` and who can open a repository do not change: they follow the list of the viewer from GitHub.

**Deferred:**
- The changes of the runs, jobs, pushes and pull requests of each repository in the poll mode.

## Codebase Context

- `docs/server.md:879-891`: the repositories of the store come only from deliveries, and the server does not ask
  GitHub for the installations of the App. `internal/server/worker.go:357-364` keeps an installation change with
  `Store.MarkWorkedWith`, signals the backfill, and logs "an installation of the App changed" with the installation,
  the account and the numbers added and removed.
- `internal/store/store.go:189-191`, `:811-834`: `installationStatements` upserts the installation and each added
  repository, deletes each removed repository, and deletes an installation with its repositories. A repository has
  `ON DELETE CASCADE` from its commits, workflow files, pull requests and backfill (`:26-110`), and the runs and jobs
  follow their commit. `DeletePullRequestsExcept` (`:735-748`) is the precedent of a delete of the rows that a list
  does not hold. `writeLocked` (`:851-869`) takes the write lock first; `tasks/learnings.md`: a transaction that reads
  before it writes otherwise gets SQLITE_BUSY at once.
- `internal/github/viewer.go:42-80` lists the installations of a user and the repositories of each over every page,
  with go-github's `List...Iter`. `internal/github/app.go:112-134`: `App.Client` makes a client of one repository with
  an installation token (ghinstallation), and `App.Webhook` a client that the private key signs; both send the token
  only to `https://api.github.com` (`api_only_transport.go`, `installation_token_transport.go`). `internal/server/clients.go`
  keeps one client for each repository, so the worker asks for one token for each hour.
- `internal/server/redeliverer.go:20-86` and `server.go:119-138`: a job of its own type, run by a `schedule.Loop`,
  that does nothing before the setup ends. `internal/server/backfiller.go:42-48`: `backfiller.signal` starts a pass of
  the backfill.
- Tests: `internal/server/setup_test.go:798-1110` is the fake GitHub; `answerInstallations` (`:844-857`) answers the
  installations of a user, and `answerInstallationToken` (`:864-870`) a token. Requests under `/app/` are keyed
  "signed by the App". `internal/github/app_test.go:295-476` tests the clients of the App. `tasks/learnings.md`: a
  fake GitHub returns the error of a cancelled request context; a test of `internal/server` cannot move the clock, so
  it checks the read at start, and the minute lives in `schedule.Loop`; make the store fail with a trigger.
- Words: an "installation" is one install of the App on an account (`github.InstallationChange`,
  `installations` table). "poll" is a read of GitHub that the board repeats because no webhook tells it of a change.

## Tasks

### Task 1: Read the installations of the App and the repositories of each from GitHub

**Behavior:** `internal/github` reads the installations of the App, with a token that its private key signs, and the
repositories of each installation, with an installation token of that installation.

**Acceptance Criteria:**
- [ ] A read gives each installation of the App with its ID and the login of its account, and each repository of the
  installation with its ID, its installation, its owner and its name, from every page of both lists.
- [ ] A suspended installation comes as suspended, with no repositories, and the read asks for no token of it.
- [ ] Reads one after the other ask GitHub for one installation token for each installation each hour, not one for
  each read.
- [ ] The signed token and each installation token go only to `https://api.github.com`, also after a redirect to
  another host.
- [ ] A refusal of GitHub, or no answer, fails the whole read with an error that names the cause, as the other reads of
  the App do; a rate limit names the time when it resets. A refusal for one installation gives no partial list.

**Affected Files/Modules:**
- `internal/github/installations.go` — new: the installations of the App, and one installation
- `internal/github/installations_test.go` — new
- `internal/github/app.go` — the installations of the App, with its signed token
- `internal/github/testdata/` — recorded pages of `GET /app/installations` and `GET /installation/repositories`

**Patterns to Follow:**
- `internal/github/viewer.go:42-80`
- `internal/github/app.go:112-134`
- `internal/github/webhook.go:18-55`
- `internal/github/installation_token_transport.go:1-31`
- `internal/github/app_test.go:295-476`

**Testable:** Yes — through `App.Installations` with a fake transport that serves the recorded pages.

**Certainty:** medium — `internal/github/viewer.go:42-80` lists installations and their repositories over every page;
the variation is the installations of the App itself with its signed token, then a token for each installation, kept
for its hour.

**Blast radius:** high — credential handling: a new path that makes installation tokens and must send each one only
to `api.github.com`.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the installations and the repositories that GitHub lists

**Behavior:** `store.Store` keeps a whole list of installations as the set that it holds: it adds what the list adds,
and removes what the list no longer holds, and it gives the changes that it made.

**Acceptance Criteria:**
- [ ] Each listed installation is kept with its account, and each of its repositories with its ID, installation, owner
  and name. A repository that the store holds under another installation or another name takes the listed ones.
- [ ] Each repository of a listed installation that the list does not hold leaves the store, and so does each
  installation that the list does not hold, with its repositories. A repository that leaves takes its commits, runs,
  jobs, workflow files, pull requests and backfill with it, as an installation delivery does.
- [ ] A suspended installation keeps its account and the repositories that the store holds for it.
- [ ] The keep gives one change for each installation that gained or lost a repository, or left the store, with the
  repositories added and removed. The same list a second time changes nothing and gives no change.
- [ ] A repository that the keep adds has no backfill, so `RepositoriesToBackfill` lists it. A repository that stays
  keeps its backfill.
- [ ] The keep writes in one transaction that takes the write lock first: an error leaves the store as it was, and a
  connection that holds the write lock makes it wait.

**Affected Files/Modules:**
- `internal/store/store.go` — the keep of a list of installations
- `internal/store/store_test.go` — a new group for the keep

**Patterns to Follow:**
- `internal/store/store.go:811-834`
- `internal/store/store.go:735-748`
- `internal/store/store.go:851-869`
- `internal/store/store_test.go:489-625`
- `internal/store/store_test.go:2521-2596`
- `task:1`

**Testable:** Yes — through `Store.KeepInstallations`, `Store.Repositories` and `Store.RepositoriesToBackfill`.

**Certainty:** medium — `internal/store/store.go:811-834` keeps one installation change; the variation is a whole list
whose difference with the store gives the changes, in one locked write.

**Blast radius:** high — a destructive write: a list that leaves a repository out removes its commits, runs and pull
requests, which the backfill reads again only for the last 50 commits.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Read the installations of the App at start and every minute in the poll mode

**Behavior:** A board in the poll mode reads the installations of its App and their repositories at start and every
minute, and keeps them in the store. A repository that joins the store gets its backfill at once.

**Acceptance Criteria:**
- [ ] In the poll mode, after the setup, the board reads the installations at start and then every minute, and the
  store keeps the listed set. With webhooks, or before the setup ends, the board reads no installation.
- [ ] After a read that adds a repository, the backfill reads it at once, as after an installation delivery, and a
  reload of the page of the repository shows its commits.
- [ ] The log names each installation that changed, its account, and the numbers of repositories added and removed, as
  for an installation delivery.
- [ ] A refused read, a read with no answer within 10 seconds, or an error of the store changes nothing in the store;
  the log tells the cause, and the next read, within a minute, tries again.
- [ ] On a store that a board with webhooks filled, the first read keeps the repositories that GitHub still lists, with
  their commits, runs and pull requests, and removes only those that GitHub no longer lists.
- [ ] A stop of the server ends a read in progress.

**Affected Files/Modules:**
- `internal/server/installation_poller.go` — new: the read of the installations and its loop
- `internal/server/installation_poller_test.go` — new
- `internal/server/server.go` — the loop of the installations in the poll mode
- `internal/server/setup_test.go` — answers of the fake GitHub for the installations of the App and their repositories

**Patterns to Follow:**
- `internal/server/redeliverer.go:20-86`
- `internal/server/server.go:119-138`
- `internal/server/worker.go:357-364`
- `internal/server/redeliverer_test.go:22-70`
- `internal/server/setup_test.go:844-870`
- `internal/server/backfiller_test.go:869-878`
- `task:2`

**Testable:** Yes — through `server.New` and `Run` in the poll mode with a fake GitHub, then the store and the log.

**Certainty:** high — `internal/server/redeliverer.go:20-86` is a job of its own type and loop that reads GitHub after
the setup, and `worker.go:357-364` signals the backfill and logs an installation change.

**Blast radius:** high — it decides when a list of GitHub removes repositories from the store: a read that fails must
change nothing.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Document how a board in the poll mode gets its repositories

**Behavior:** `docs/server.md` and `docs/design.md` tell that a board in the poll mode reads the installations of its
App and their repositories every minute, what that costs, and what a read that fails changes.

**Acceptance Criteria:**
- [ ] "A Repository That Is Not in the Store" tells that in the poll mode the board reads the installations and their
  repositories at start and every minute, so a repository joins the store within a minute after the operator installs
  the App on it, and leaves it within a minute after the operator removes it.
- [ ] "The Backfill" lists the read of the installations that adds a repository among the times when the server reads
  a repository.
- [ ] "The Calls to GitHub" tells the calls of one read: one with the signed token for each 100 installations, and one
  with the installation token for each 100 repositories of an installation, each minute, with one installation token
  for each installation each hour.
- [ ] "The Data Folder" and "The Repositories on the Board" say that the store keeps its repositories from deliveries
  or from these reads.
- [ ] `docs/design.md` "Poll Mode" says that the board reads the installations of the App and their repositories every
  minute, because no installation webhook comes.
- [ ] Each statement matches the code of tasks 1 to 3.

**Affected Files/Modules:**
- `docs/server.md` — the repositories of the poll mode, the backfill, the calls
- `docs/design.md` — the poll mode

**Patterns to Follow:**
- `docs/server.md:879-891`
- `docs/server.md:969-1017`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:969-1017` counts the calls of each read in the same form.

**Blast radius:** low — documentation.

**Verification:** Read the sections against the code of tasks 1 to 3.

**Depends on:** Task 3

## Summary
- 4 tasks, dependency first: the read of GitHub, the keep of the store, the job that joins them, the documentation.
  Every new store method is in task 2, so `store.go` has one task commit.
- Covers the repositories half of AC1: a board that GitHub cannot reach gets the repositories of its App, and their
  backfill, with no webhook. The changes of those repositories after their backfill are not part of this change.
- Blast radius is high for tasks 1 to 3: an installation token for each installation, and a write that removes
  repositories with their rows. The criteria that guard it: a suspended installation keeps its repositories, a refusal
  for one installation gives no partial list, and a read that fails changes nothing.
