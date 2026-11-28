## Contents
1. Task 1: Read a repository with its ID from GitHub
2. Task 2: Keep exactly the repositories of the local mode in the store
3. Task 3: Keep the repositories of the local mode in its store at the start, never in the store of a board with a GitHub App
4. Task 4: Name the repositories of the local mode at the start of serve
5. Task 5: Document the repositories of the local mode

## Story Reference

From US-019, "Run the board on my own machine with my gh login", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-019`).

The board of the local mode shows the repositories that the developer names when the board starts, as arguments of
`gh-pipeline serve`. With no name, it shows the repository that the CLI reads: the repository of `-R` or `GH_REPO`, or
the repository of the clone in the current folder. Before the board starts, it reads each repository once with the token
that `gh` holds for its host. When `gh` holds no token for the host, or the token cannot read a repository, the board does
not start, and the message names the repository and the command to run, for example
`gh auth login --hostname github.com`. The store of the local mode then holds exactly the named repositories. A store that
a board with a GitHub App filled stops the start, because a board for a team must never lose its repositories to a start
with no address.

Story acceptance criterion that this change covers:
- The board shows the repositories that the developer names when the board starts. With no name, it shows the
  repository of the clone in the current folder, as the CLI does. It reads each repository with the token that `gh`
  holds for its host. When `gh` holds no token for a host, or the token cannot read a repository, the board does not
  start, and the message names the repository and the command to run, for example `gh auth login --hostname <host>`.

The reads of the commits, runs and pull requests of each repository after the start are not part of this change.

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
- The board does not find repositories from the token, for example each repository of an organization. The stories file
  keeps this as an open question.
- One board of the local mode shows the repositories of one host. Names on two hosts stop the start.
- The start reads each named repository once, to check the token and to get its ID. The board reads no commit, run, job,
  workflow file or pull request of it, so the page of each repository says that the board holds no commit of it.
- A board with an address does not take names. It shows the repositories of the installations of its App, as before.

**Deferred:** The backfill and the poll of the named repositories, the rate limit of the token, and the behaviour of the
board when GitHub refuses the token after the start.

## Codebase Context

- `findRepository` (`internal/cli/root.go:199-209`) gives the repository of `-R` or `GH_REPO`, or the repository of the
  clone through `repository.Current` of go-gh, which reads `GH_REPO` too. `repository.Parse` takes
  `[HOST/]OWNER/REPO` with the default host of `gh`. The root flag `--repo` is not local to the root command, so
  `gh-pipeline serve -R owner/name` sets it.
- `sessionHTTPClient` (`internal/cli/session.go:12-24`) reads the token of a host with `auth.TokenForHost`, and refuses a
  host with no token with the message `gh has no token for <host>: run gh auth login --hostname <host>`. The go-gh client
  adds the token only to a request for the host or a subdomain of it.
- `github.Client.DefaultBranch` (`internal/github/client.go:72-79`) reads `GET /repos/{owner}/{name}`, and
  `Client.explain` (`client.go:535-552`) turns a 404 into an error that names the repository and the host. The test data
  `internal/github/testdata/repository.json` holds an answer of that read.
- `Store.ReplaceInstallations` (`internal/store/store.go:197-222`) keeps exactly a listed set in one locked write, and
  the cascade of the tables removes the commits, runs, jobs, workflow files, pull requests and backfill of each
  repository that leaves (`store.go:30-116`). A store method that deletes the rows that its list leaves out is a Replace
  (`tasks/learnings.md`, "A store method that deletes the rows its list leaves out is a Replace, not a Keep").
  `Store.HoldsRepository` (`store.go:232-239`) reads whether a row exists.
- The installations of a board with a GitHub App come from the deliveries of webhooks or from the reads of the
  installations in the poll mode. "Start the Setup Again" in `docs/server.md:389-400` deletes `app.json` and keeps the
  store, so a store can hold the installations of a team while its data folder holds no `app.json`.
- `server.Config.Repositories` gives the repositories that the board of the local mode shows, through `localViewer`.
- The refusal table of the CLI tests each message of a read of GitHub (`internal/cli/root_test.go:630-689`), and the
  session group tests which token goes to which host (`root_test.go:579-628`). `useLocalClone`
  (`root_test.go:1086-1093`) makes a clone with a remote.
- Words: the repositories of the local mode are the repositories that the start names; the store keeps them under no
  installation.

## Tasks

### Task 1: Read a repository with its ID from GitHub

**Behavior:** `github.Client.Repository` reads the repository of the client from GitHub, and gives its ID and its owner
and name as GitHub gives them.

**Acceptance Criteria:**
- [x] `Client.Repository` gives a `github.Repository` with the ID, the owner and the name that GitHub gives, and no
  installation. A repository that GitHub renamed gives its new owner and name.
- [x] A repository that does not exist, or that the token cannot read, gives the error of the other reads of `Client`,
  which names the repository and the host. A rate limit gives a `github.RateLimitRefusal`. Any other refusal gives the
  status and the message of GitHub.
- [x] A repository on a GitHub Enterprise Server is read from the API of that host.

**Affected Files/Modules:**
- `internal/github/client.go` — `Client.Repository`
- `internal/github/client_test.go` — the cases of the read

**Patterns to Follow:**
- `internal/github/client.go:72-79`
- `internal/github/client.go:535-552`
- `internal/github/client_test.go:208-231`

**Testable:** Yes

**Certainty:** high — `Client.DefaultBranch` (`client.go:72-79`) reads the same endpoint and turns its refusals into
errors with `Client.explain`.

**Blast radius:** low — a read that changes nothing.

**Verification:** `mise exec -- go test -tags=unit ./internal/github/` passes.

**Depends on:** None

### Task 2: Keep exactly the repositories of the local mode in the store

**Behavior:** `store.Store.ReplaceRepositories` leaves the store holding exactly the given repositories, and
`store.Store.HoldsInstallations` tells whether the store holds an installation of a GitHub App.

**Acceptance Criteria:**
- [ ] `ReplaceRepositories` keeps each given repository with its ID, its owner and its name, under no installation, in
  one locked write.
- [ ] A repository that the store holds and that the list gives keeps its commits, runs, jobs, workflow files, pull
  requests and backfill, also when the list gives it another owner or name.
- [ ] Each repository of the store that the list does not give leaves the store, with its commits, runs, jobs, workflow
  files, pull requests and backfill. A list with no repository removes every repository of the store.
- [ ] A write that fails changes nothing in the store, and its error names the write.
- [ ] `HoldsInstallations` is true when the store holds an installation, and false for a store with no installation.

**Affected Files/Modules:**
- `internal/store/store.go` — `Store.ReplaceRepositories` and `Store.HoldsInstallations`
- `internal/store/store_test.go` — the replace repositories group and the holds installations group

**Patterns to Follow:**
- `internal/store/store.go:197-222`
- `internal/store/store.go:232-239`
- `internal/store/store.go:947-1020`
- `internal/store/store_test.go:626-946`
- `internal/store/store_test.go:2712-2737`

**Testable:** Yes

**Certainty:** high — `ReplaceInstallations` (`store.go:197-222`) keeps exactly a listed set of installations and
repositories in one locked write, and `HoldsRepository` (`store.go:232-239`) reads whether a row exists.

**Blast radius:** high — a write that removes repositories with their commits, runs and pull requests.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/` passes.

**Depends on:** None

### Task 3: Keep the repositories of the local mode in its store at the start, never in the store of a board with a GitHub App

**Behavior:** In the local mode, `server.New` keeps exactly the repositories of `Config.Repositories` in the store before
the board serves a page. A store that holds an installation of a GitHub App stops the start, as a data folder with
`app.json` does.

**Acceptance Criteria:**
- [ ] In the local mode, after `server.New`, the store holds exactly the repositories of `Config.Repositories`. A
  repository that an earlier start of the local mode named, and that this start does not name, leaves the store with its
  data.
- [ ] In the local mode, a store that holds an installation of a GitHub App stops the start with
  `server.ErrNeedsPublicAddress`. The message names the store, and says that a board with a GitHub App needs its address.
  The store changes nothing, and the start closes it.
- [ ] A store that the replace cannot write stops the start with a message that names the store, and the start closes
  it.
- [ ] The log line of the start names the repositories that the board shows.
- [ ] A board with an address does not read or change the repositories of its store at the start.

**Affected Files/Modules:**
- `internal/server/server.go` — the guard and the replace at the start of the local mode
- `internal/server/server_test.go` — the start group gets the cases of the store of the local mode

**Patterns to Follow:**
- `task:2`
- `internal/server/server.go:88-101`
- `internal/server/server_test.go:80-88`

**Testable:** Yes

**Certainty:** high — `server.New` (`server.go:88-101`) opens the store and closes it again when a later check of the
start fails, and `server_test.go:80-88` tests a start that leaves the store closed.

**Blast radius:** high — it decides whether a start with no address can remove the repositories of a board for a team.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** Task 2

### Task 4: Name the repositories of the local mode at the start of serve

**Behavior:** `gh-pipeline serve [HOST/]OWNER/REPO...` with no public address shows the named repositories. With no
name, it shows the repository that the CLI reads. It reads each repository once with the token that `gh` holds for its
host, and does not start when it cannot.

**Acceptance Criteria:**
- [ ] In the local mode, `gh-pipeline serve` takes each argument as a repository in the form `[HOST/]OWNER/REPO`, as `-R`
  does, and the board shows each of them, once.
- [ ] With no argument, the board shows the repository of `-R` or `GH_REPO`, else the repository of the clone in the
  current folder, as the CLI does. Outside a clone and with no name, the start stops with a message that says to run it
  in a clone or to name the repositories.
- [ ] The start reads each named repository with `Client.Repository`, with the token that `gh` holds for its host, and
  gives the board the ID and the name that GitHub gives. Two names of one repository, for example its old and its new
  name, show it once.
- [ ] When `gh` holds no token for the host, the start stops, reads nothing from GitHub, and the message names the
  repository and says to run `gh auth login --hostname <host>`.
- [ ] When the token cannot read a repository, or GitHub refuses the token, the start stops, and the message names the
  repository and the host, and says to run `gh auth login --hostname <host>`. A rate limit or a GitHub that the command
  cannot reach stops the start with a message that names the repository and the cause.
- [ ] Names on two hosts stop the start with a message that names both hosts and says that one board of the local mode
  shows the repositories of one host.
- [ ] A name that does not parse stops the start with a message that names it.
- [ ] A start with a public address and a repository name stops with a message that says that a board with a GitHub App
  shows the repositories of the installations of its App.
- [ ] Each request of the start goes only to the host of the repositories, with the token of that host, as the session
  tests of the CLI check.
- [ ] `gh-pipeline serve --help` shows the arguments.

**Affected Files/Modules:**
- `internal/cli/root.go` — the arguments of serve, the read of each named repository, and the messages of its refusals
- `internal/cli/root_test.go` — the serve group gets the cases of the named repositories

**Patterns to Follow:**
- `task:1`
- `internal/cli/root.go:199-209`
- `internal/cli/session.go:12-24`
- `internal/cli/root_test.go:399-480`
- `internal/cli/root_test.go:579-689`

**Testable:** Yes

**Certainty:** high — `findRepository` (`root.go:199-209`) and `sessionHTTPClient` (`session.go:12-24`) find the
repository and its token for the CLI, and the refusal table (`root_test.go:630-689`) tests each message of a read.

**Blast radius:** high — the token of `gh` enters the board here, and a wrong host gets it.

**Verification:** `mise exec -- go test -tags=unit ./internal/cli/ ./cmd/gh-pipeline/` passes.

**Depends on:** Task 1, Task 3

### Task 5: Document the repositories of the local mode

**Behavior:** `docs/server.md`, `docs/design.md` and `README.md` tell how the developer names the repositories of the
local mode, what the start checks, and what the store of the local mode keeps.

**Acceptance Criteria:**
- [ ] `docs/server.md` tells the arguments of serve in the local mode, the repository of the clone with no name, the
  read of each repository at the start, each message that stops the start, the rule of one host, and the guard against
  the store of a board with a GitHub App.
- [ ] "The Store" and "The Repositories on the Board" of `docs/server.md` say what the store and the list page hold in
  the local mode.
- [ ] "Local Mode" of `docs/design.md` says that one board of the local mode shows the repositories of one host.
- [ ] `README.md` says that `gh-pipeline serve` with no address shows the repositories of the developer on their own
  machine.

**Affected Files/Modules:**
- `docs/server.md` — the repositories of the local mode
- `docs/design.md` — the rule of one host
- `README.md` — the local mode in the first lines

**Patterns to Follow:**
- `docs/server.md:246-292`
- `docs/server.md:444-468`
- `docs/design.md:299-321`
- `README.md:9-11`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:444-468` documents the list of the repositories of a board with a GitHub App in
the same form.

**Blast radius:** low — documentation.

**Verification:** Read the changed sections against the behaviour of Tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks. Tasks 1 and 2 add the read and the store methods that the start needs, with no caller of each other. Task 3
  makes the start of the local mode keep the named repositories and refuse the store of a team. Task 4 lets the
  developer name the repositories, and checks each one before the start. Task 5 documents it.
- Covered: the criterion of the named repositories (Tasks 1, 3, 4), with its read of each repository at the start. Its
  reads after the start are deferred, as Boundaries says.
- The read in Task 1 and its errors are one task, and every new method of `store.Store` is in Task 2
  (`tasks/learnings.md`, "Plan a read of github.Client and its errors as one task" and "A store method that a later task
  adds puts store.go in two task commits").
