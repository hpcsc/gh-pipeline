## Contents
1. Task 1: Refuse a start with no address that another machine can reach, or whose data folder holds a GitHub App
2. Task 2: Read the repositories that a request can see through one interface in every view
3. Task 3: Serve the pages of the local mode with no sign-in
4. Task 4: Refuse a request of the local mode whose Host header names no loopback address
5. Task 5: Start the local mode from gh-pipeline serve with no address
6. Task 6: Document the start of the local mode

## Story Reference

From US-019, "Run the board on my own machine with my gh login", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-019`).

A board with a GitHub App always needs an address, because GitHub sends the browser back to that address after the
setup and after each sign-in. So a start of `gh-pipeline serve` with no address starts the local mode: a board for the
person at the machine, with no GitHub App, no setup page, no sign-in and no certificate. The pages of the local mode
need no sign-in, so the board answers only on the loopback address, and it refuses each request whose `Host` header
does not name the loopback address. With no data folder named, the board keeps its data in the folder `gh-pipeline` of
the cache folder of the account. A data folder that holds the credentials of a GitHub App stops the start, so a board
for a team never starts in the local mode by mistake. The log says that the board runs in the local mode, and gives the
address to open.

Story acceptance criteria that this change covers:
- `gh-pipeline serve` with no arguments starts the board in the local mode. The local mode needs no GitHub App, no
  setup page, no address of the board and no certificate. With no data folder named, the board keeps its data in a
  folder of the account of the developer. The log says that the board runs in the local mode, and gives the address
  to open.
- The board starts with a GitHub App only when the operator gives the address of the board. When the data folder holds
  the credentials of a GitHub App and no address is given, the board does not start, and the message says that the
  board needs its address. So a board for a team never starts in the local mode by mistake.
- The board answers only on the loopback address of the machine. A start with a listen address that another machine
  can reach fails with a message that says why.
- The first sentence of the criterion of the pages: "The pages need no sign-in." It follows from the first criterion,
  because a sign-in needs the GitHub App.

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
- `gh-pipeline serve` gives the local mode no repository, so the list page of the local mode shows that the board holds
  no repository. The repositories that `server.Config` gives show; the CLI fills that list in no way here.
- The local mode reads nothing from GitHub: no backfill, no poll, no read of the token of `gh`.
- The local mode serves no setup page, no sign-in, no sign-out and no receiver of webhooks: `/setup`, `/signin`,
  `/signin/done`, `/signout` and `/webhooks` are not routes of it.
- A board with an address does not change: its setup, its sign-ins, its webhooks, its poll mode, its routes, its
  messages and its log lines stay as they are.
- `--public-address` keeps its name and stays an https address.

**Deferred:** The repositories that the developer names at the start, the reads of GitHub with the token of `gh`, and
pages of the local mode that change with no reload.

## Codebase Context

- `server.New` (`internal/server/server.go:74-136`) checks the public address first (`Config.publicAddress`,
  `server.go:46-59`), creates the data folder, opens the store, and then builds the setup, the sign-ins, the views, the
  backfiller, the loops, the worker and the receiver. Each of these takes the setup or the public address. `Serve`
  (`server.go:146-184`) starts the worker, the backfiller and each loop, and logs `the board listens` with `address`,
  `public_address` and `learns_of_changes`.
- `ServeHTTP` (`server.go:190-224`) asks for a sign-in on every path except `/signin`, `/signin/done`, `/webhooks` and
  `/scripts/`, and on `/setup` after the setup ends. The pages with a sign-in get `Cache-Control: no-store`.
- The three views get the repositories of a request from `signIns`: `commitsView.show`
  (`internal/server/commits_view.go:55-141`), `repositoriesView.show` (`repositories_view.go:28-55`) and
  `updates.serve` (`updates.go:30-93`). They use `listOrEndSignIn`, `listOf`, `repositoryOf`, `canRead`, `ended`,
  `end` and `refuse` (`sign_in.go:108-240`). The stream checks the access of its viewer again before each line
  (`tasks/learnings.md`, "A long-lived answer of internal/server checks the access of its viewer again before each
  write").
- The header of the repositories page and of the commits page shows the login and a sign-out button with no condition
  (`templates/repositories.html:26-32`, `templates/commits.html:92-98`); `templates/setup.html:65` shows them only with
  a login. The links of the commits view start with the public address (`commits_view.go:242-252`). The repositories
  view shows the install link of the App when the viewer has no repository (`repositories_view.go:28-55`,
  `templates/repositories.html:39-41`).
- The credentials file is `app.json` in the data folder (`credentials_file.go:18-43`). `newSetup` reads it after the
  store opens (`setup.go:50-79`).
- The CLI refuses a start with no data folder or no public address (`internal/cli/root.go:166-197`). `--listen` has the
  default `:8080` (`root.go:75-80`). An empty `GH_PIPELINE_LISTEN` stops the start, and a test that needs the default
  unsets the variable (`tasks/learnings.md`, "An empty GH_PIPELINE variable replaces the default of its flag"). The
  serve tests of the CLI start the board on a real listener and wait for a log line (`root_test.go:703-965`,
  `serveUntilLogged`). A change to `/` or `/signin` breaks these tests (`tasks/learnings.md`, "A change to / or
  /signin of internal/server breaks the serve tests of internal/cli").
- The server tests run the board in `testing/synctest` on an in-memory listener (`tasks/learnings.md`, "A test of
  internal/server runs the board in testing/synctest, on an in-memory listener"). Nothing in this change waits.
- `os.UserCacheDir` gives `$HOME/Library/Caches` on macOS and `$XDG_CACHE_HOME`, or `$HOME/.cache`, on Linux. A CLI test
  of the default data folder sets both variables to a temporary folder.
- Words: the local mode (`docs/design.md`, "Local Mode"); the loopback address; a viewer is a person who sees the board
  (`viewerHeader`, `github.Viewer`); a view is one screen of the board (`tasks/learnings.md`, "In internal/server, board
  names the whole server, and a type for one screen is a view").

## Tasks

### Task 1: Refuse a start with no address that another machine can reach, or whose data folder holds a GitHub App

**Behavior:** `server.New` with no public address starts the local mode. It refuses a listen address that another
machine can reach, and a data folder that holds `app.json`, each with an error that the CLI can tell apart and a
message that says why.

**Acceptance Criteria:**
- [x] A `Config` with no public address starts the board in the local mode. A `Config` with a public address starts a
  board with a GitHub App, with the same checks, in the same order and with the same messages as before.
- [x] In the local mode, a listen address whose host is an IP address of the loopback network (`127.0.0.0/8` or `::1`)
  or the name `localhost`, with any port, starts the board.
- [x] In the local mode, a listen address with no host (`:8080`), with `0.0.0.0` or `::`, with any other IP address or
  with any other name stops the start with `server.ErrListenNotLoopback`. The message names the listen address, and says
  that the pages of the local mode need no sign-in, so only the loopback address can answer them.
- [x] In the local mode, a data folder that holds `app.json`, whole or not, stops the start with
  `server.ErrNeedsPublicAddress`. The message names the file, and says that a board with a GitHub App needs its address.
- [x] Each refusal of the local mode opens no store, writes no file to the data folder, and writes no setup link to the
  log.
- [x] In the local mode, a data folder that does not exist is created with mode `0700`, as with an address.

**Affected Files/Modules:**
- `internal/server/server.go` — the mode from the public address, the two refusals of the local mode, and their errors
- `internal/server/server_test.go` — the start group gets the cases of the local mode

**Patterns to Follow:**
- `internal/server/server.go:30`
- `internal/server/server.go:46-59`
- `internal/server/server.go:74-95`
- `internal/server/setup.go:30`
- `internal/server/credentials_file.go:22-43`
- `internal/server/server_test.go:28-214`

**Testable:** Yes

**Certainty:** high — `server.go:46-59` checks the public address and refuses it before the data folder exists, and
`ErrKeepRunsDays` (`server.go:30`) is an error to which the CLI adds the names of its flags.

**Blast radius:** high — it decides which start opens the data folder of a board for a team, and who can reach a board
whose pages need no sign-in.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** None

### Task 2: Read the repositories that a request can see through one interface in every view

**Behavior:** The commits view, the repositories view and the stream of updates ask one interface, `viewers`, which
repositories a request can see, which of them a path names, and whether an open stream can write its next line.
`signIns` implements the interface. No page and no stream of a board with a GitHub App changes.

**Acceptance Criteria:**
- [x] `commitsView`, `repositoriesView` and `updates` call no method of `signIns` outside the `viewers` interface. The
  routes of the sign-in and the sign-out still use `signIns`.
- [x] The tests of `internal/server` and of `internal/cli` pass with no change to their assertions.

**Affected Files/Modules:**
- `internal/server/viewers.go` — new: the `viewers` interface
- `internal/server/sign_in.go` — `signIns` implements `viewers`
- `internal/server/commits_view.go` — gets the repositories of a request through `viewers`
- `internal/server/repositories_view.go` — gets the repositories of a request through `viewers`
- `internal/server/updates.go` — gets the repositories of a request, and the check before each line, through `viewers`
- `internal/server/server.go` — gives the views their `viewers`

**Patterns to Follow:**
- `internal/server/sign_in.go:108-240`
- `internal/server/clients.go:11`
- `internal/poll/repository_poller.go:33-36`
- `internal/server/updates.go:30-93`
- `internal/server/commits_view.go:55-141`

**Testable:** No — the change keeps every behaviour, and the tests of `internal/server` and `internal/cli` cover it.

**Certainty:** medium — `poll.Clients` (`internal/poll/repository_poller.go:33-36`, implemented at `internal/server/clients.go:11`) is an
interface between two parts of the board; the variation is an interface over the access of a request, which today
mixes the list, the end of a sign-in and the refusal of a stream.

**Blast radius:** high — it is the path by which each page decides which repositories a viewer can see.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/cli/` passes.

**Depends on:** None

### Task 3: Serve the pages of the local mode with no sign-in

**Behavior:** A board in the local mode serves its pages with no sign-in to the person at the machine, through
`localViewer`. It shows exactly the repositories of `Config.Repositories`. It has no setup, sign-in or webhook route,
runs only the jobs that the local mode has, and its log line names the local mode and the address to open.

**Acceptance Criteria:**
- [x] In the local mode, `/` lists each repository of `Config.Repositories` as `owner/name`, sorted by that name, with a
  link to its page, and no page asks for a sign-in. With no repository, `/` says that the board holds no repository,
  and shows no install link of a GitHub App.
- [x] In the local mode, the page of a repository of `Config.Repositories`, the page of one of its commits, and its
  stream of updates answer with no sign-in, as for a signed-in viewer who can read the repository. The page and the
  stream of any other repository answer 404, with the message that the board has no repository with this name.
- [x] An open stream of updates of the local mode stays open while the board runs, and gets its comment lines as with a
  GitHub App.
- [x] The header of each page of the local mode shows no login and no sign-out button. The header of a board with a
  GitHub App does not change.
- [x] Each link of the pages of the local mode is a path from the root of the board, with no host.
- [x] Each page of the local mode gets `Cache-Control: no-store` and the headers that `ServeHTTP` sets on each answer
  with a GitHub App.
- [x] In the local mode, `/setup`, `/signin`, `/signin/done`, `/signout` and `/webhooks` answer 404, and the board
  reads no credentials file.
- [x] In the local mode, the board runs the deletion of old runs, at start and every hour, and no worker, backfill,
  redelivery or poll.
- [x] In the local mode, the log line `the board listens` names the local mode and gives the address to open, `http://`
  and the address of the listener, and has no public address.

**Affected Files/Modules:**
- `internal/server/local_viewer.go` — new: `localViewer`, which implements `viewers` with the repositories of the
  `Config`
- `internal/server/local_viewer_test.go` — new: `TestLocalViewer`, the pages and the stream of the local mode
- `internal/server/server.go` — `Config.Repositories`; `New` builds the board of the local mode; `ServeHTTP` asks for no
  sign-in in it; `Serve` runs its jobs and logs its line
- `internal/server/commits_view.go` — the links with no host in the local mode
- `internal/server/repositories_view.go` — no install link in the local mode
- `internal/server/templates/repositories.html` — the login and the sign-out button only with a login
- `internal/server/templates/commits.html` — the login and the sign-out button only with a login

**Patterns to Follow:**
- `task:2`
- `internal/server/sign_in.go:203-240`
- `internal/server/templates/setup.html:65`
- `internal/server/server.go:120-135`
- `internal/server/server.go:175-179`
- `internal/server/repositories_view_test.go:16-60`
- `internal/server/updates_test.go:121-200`
- Each leaf test runs the board in `testing/synctest` on an in-memory listener, as the tests of `TestUpdates` do; no test
  waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `signIns` (`sign_in.go:203-240`) gives each view the repositories of a request; the variation is
a viewer with no sign-in, and a board that builds no setup, so each part that takes the setup must not run.

**Blast radius:** high — pages with no sign-in show the data of private repositories to whoever reaches the board.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/cli/` passes.

**Depends on:** Task 1, Task 2

### Task 4: Refuse a request of the local mode whose Host header names no loopback address

**Behavior:** In the local mode, the board answers a request only when its `Host` header names the loopback address, so
a web page in another tab cannot read the board through DNS rebinding.

**Acceptance Criteria:**
- [x] In the local mode, a request whose `Host` header names an IP address of `127.0.0.0/8`, `::1` or `localhost`, with
  or without a port, gets its page.
- [x] In the local mode, a request whose `Host` header names any other host, also a name that resolves to `127.0.0.1`,
  gets 403 with a message that names the host, and no data of a repository. This holds for every path, also the
  stream of updates and the scripts.
- [x] A board with a GitHub App answers each `Host` header as before.

**Affected Files/Modules:**
- `internal/server/server.go` — `ServeHTTP` checks the `Host` header in the local mode
- `internal/server/server_test.go` — the cases of the `Host` header

**Patterns to Follow:**
- `internal/server/server.go:190-224`
- `internal/server/server_test.go:470-529`

**Testable:** Yes

**Certainty:** medium — `ServeHTTP` (`server.go:190-224`) decides the answer of each path before the routes; the
variation is a rule on the `Host` header, which no rule of the board reads today.

**Blast radius:** high — with no sign-in, this check and the loopback listen address are the only protection of the pages.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** Task 3

### Task 5: Start the local mode from gh-pipeline serve with no address

**Behavior:** `gh-pipeline serve` with no `--public-address` and no `GH_PIPELINE_PUBLIC_ADDRESS` starts the board in the
local mode, on `127.0.0.1:8080` and with its data in the cache folder of the account, unless the flags name others.

**Acceptance Criteria:**
- [x] `gh-pipeline serve` with no arguments, no flags and no `GH_PIPELINE_*` variable starts the board in the local
  mode, on `127.0.0.1:8080`, with its data in the folder `gh-pipeline` of `os.UserCacheDir`, which it creates with mode
  `0700`. The standard error holds the log line that names the local mode and the address to open.
- [x] In the local mode, `--data` or `GH_PIPELINE_DATA` names another data folder. A cache folder that the account does
  not have stops the start with a message that says to give `--data` or to set `GH_PIPELINE_DATA`.
- [x] With no `--listen` and no `GH_PIPELINE_LISTEN`, the board listens on `127.0.0.1:8080` in the local mode and on
  `:8080` with a public address. An empty `GH_PIPELINE_LISTEN` still stops the start with its message.
- [x] A start of the local mode on a listen address that another machine can reach prints the message of
  `server.ErrListenNotLoopback` and says to give `--listen` with a loopback address, or to give the board an address
  with `--public-address`. The command exits with 1.
- [x] A start of the local mode whose data folder holds `app.json` prints the message of `server.ErrNeedsPublicAddress`
  and says to give `--public-address` or to set `GH_PIPELINE_PUBLIC_ADDRESS`. The command exits with 1.
- [x] A start with a public address and no data folder still stops with the message that names `--data` and
  `GH_PIPELINE_DATA`. No start stops any more because it has no public address.
- [x] `--poll` with no public address starts the local mode, as with no `--poll`.
- [x] `gh-pipeline serve --help` says that serve with no public address starts the local mode on this machine, and
  gives the default listen address and the default data folder of each mode.

**Affected Files/Modules:**
- `internal/cli/root.go` — the flags of serve, the defaults of the local mode, and the messages of its refusals
- `internal/cli/root_test.go` — the serve group: the start of the local mode, its defaults, its refusals and `--help`

**Patterns to Follow:**
- `internal/cli/root.go:60-95`
- `internal/cli/root.go:166-197`
- `internal/cli/root_test.go:703-965`

**Testable:** Yes

**Certainty:** high — `serve` (`root.go:166-197`) turns the flags into a `server.Config` and adds the names of the flags
to each error of the server that it can tell apart, and `root_test.go:703-965` tests each start and each refusal.

**Blast radius:** low — the server refuses a listen address that another machine can reach and a data folder with a
GitHub App, whatever the CLI gives it.

**Verification:** `mise exec -- go test -tags=unit ./internal/cli/ ./cmd/gh-pipeline/` passes.

**Depends on:** Task 1, Task 3

### Task 6: Document the start of the local mode

**Behavior:** `docs/server.md` tells how to start the board on your own machine with no address, what the local mode
needs and refuses, and where it keeps its data.

**Acceptance Criteria:**
- [x] `docs/server.md` has a section on the start of the local mode: the command with no flag, the default listen
  address and data folder of each mode, the log line with the address to open, the refusal of a listen address that
  another machine can reach, the refusal of a `Host` header that names no loopback address, and the refusal of a data
  folder that holds `app.json`.
- [x] The flags table of "Start the Board" gives the default of `--data` and of `--listen` in each mode, and says that a
  start with no `--public-address` is the local mode.
- [x] "Sign In to the Board", "The Data Folder" and "The Repositories on the Board" say what holds in the local mode:
  no sign-in, no credentials file, and the repositories that the start gives.
- [x] Each statement of `docs/server.md` that holds only for a board with a GitHub App says so.

**Affected Files/Modules:**
- `docs/server.md` — the start of the local mode

**Patterns to Follow:**
- `docs/server.md:10-72`
- `docs/server.md:225-245`
- `docs/server.md:402-468`
- `docs/design.md:299-321`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:40-72` documents the start of the poll mode in the same form.

**Blast radius:** low — documentation.

**Verification:** Read the changed sections against the behaviour of Tasks 1 to 5.

**Depends on:** Task 5

## Summary

- 6 tasks. Task 1 sets the two refusals of the local mode before any page can answer in it. Task 2 moves the views onto
  one interface with no change of behaviour, so Task 3 can add the viewer of the local mode. Task 4 adds the check of the
  `Host` header to the pages of Task 3. Task 5 makes the local mode the start of `gh-pipeline serve` with no address.
  Task 6 documents it.
- Covered: the criterion of the start of the local mode (Tasks 3, 5), the criterion of the GitHub App that needs its
  address (Tasks 1, 5), the criterion of the loopback address (Tasks 1, 4, 5), and the first sentence of the criterion
  of the pages (Task 3).
- Not covered here: the repositories that the developer names, the criterion of the rate limit, the second sentence of
  the criterion of the pages, and the criterion of the token.
