## Contents
1. Task 1: Carry the token of a gh session to the API of its host only, as gh holds it now
2. Task 2: Show on each page of the local mode that GitHub refuses the token of gh, until a new login
3. Task 3: Read the token that gh holds at the time of each read
4. Task 4: Document the token of the local mode

## Story Reference

From US-019, "Run the board on my own machine with my gh login", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-019`).

The token of a `gh` session can often write to the repositories of the person. The board of the local mode uses it only
to read, sends it only to the API of its host, and writes it to no file, no page and no log line. It keeps the token in
its memory, in a `github.Session`, and reads it from `gh` again before its first request, before the next request after
GitHub refuses it, and before the first request 15 seconds or more after the last read. So a new `gh auth login` takes
effect with no restart, and so does a `gh auth logout`, also when GitHub keeps accepting the token that `gh` no longer
holds. While GitHub refuses the token, or `gh` holds none, each page says so and names `gh auth login`, and an open page
shows it with no reload.

Story acceptance criterion that this change covers:
- The board writes the token to no file, no page and no log line. When GitHub refuses the token, for example after
  `gh auth logout`, each page says so and names `gh auth login`. After a new login, the board continues with no restart.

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
- The board does not ask GitHub to revoke a token, and does not run `gh auth login` or any other command of `gh` that
  changes its login.
- The board reads the token of one host: the host of its repositories.
- A board with a GitHub App does not change: its sign-ins, the end of a sign-in that GitHub refuses, and its installation
  tokens stay as they are.
- The commands of the CLI other than `serve` read the token as before.

**Deferred:** None.

## Codebase Context

- In the local mode, `sessionClients` (`internal/server/session_clients.go`) makes the client of each repository from
  `Config.HTTPClient`, which the CLI makes with the token that `gh` held at the start (`internal/cli/session.go:12-24`),
  and from `Config.Host`, through one `github.RateLimitStop` of one half, which `newInLocalMode` makes with
  `github.NewRateLimitStop(unusedShareOfTheLocalMode)`. `serve` calls `namedRepositories`, `hostOfAll` and
  `sessionHTTPClient(host)` itself, and `readRepositoriesOfLocalMode(ctx, httpClient, host, named)` only reads; the reads
  at the start do not go through the stop. `localViewer` (`internal/server/local_viewer.go`) gives each view the
  repositories of `Config.Repositories` through the methods of `viewers`: `headerOf`, `listOrAskToSignIn`, `listOrRefuse`
  and `canRead`.
- `installationTokenTransport` (`internal/github/installation_token_transport.go:1-31`) takes a token from its source
  for each request, and `apiOnlyTransport` (`api_only_transport.go:1-19`) gives it only to requests for
  `https://api.github.com`. `App.Client` (`app.go:112-122`) builds a `Client` on them. `ghinstallation` adds its token
  also to a request that GitHub redirects to another host, so the board takes the token itself and adds it only for the
  API host (`tasks/learnings.md`, "Wrap ghinstallation and send the installation token only to api.github.com").
- `NewClient` (`internal/github/client.go:30-52`) reads `https://api.github.com/` for github.com and
  `https://<host>/api/v3/` for a GitHub Enterprise Server.
- `Viewer.explain` (`internal/github/viewer.go:79-97`) turns a 401 into `ErrUserTokenRefused`, and `Client.explain`
  (`internal/github/client.go:546-569`) turns it into `ErrTokenRefused` ("<host> refused the token: <message>"). The
  `RateLimitStop` skips the rate-limit headers of a 401. The sign-ins end a
  sign-in that GitHub refuses, and each view shows the message of a list that it cannot read
  (`internal/server/sign_in.go:203-224`, `repositories_view.go:41-49`). The stream of updates sends one update to the open
  pages of a repository with `updates.send` (`updates.go:95-104`).
- go-gh reads its config file once in a process (`config.Read` with a `sync.Once`). `auth.TokenForHost` gives the token
  of `GH_TOKEN` or `GITHUB_TOKEN` for github.com and of `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` for other
  hosts, then the token of the config file, and only then runs `gh auth token --secure-storage --hostname <host>`. So
  in a running board, a token in the config file of `gh` does not change when `gh auth login` writes a new one.
- `gh auth logout` removes the token from `gh`. Whether GitHub then refuses the token is not checked live, so the board
  reads the token again after 15 seconds, whatever GitHub answers.
- The CLI tests point `GH_PATH` at a missing file (`internal/cli/root_test.go:1076-1084`), so go-gh never runs `gh`; a
  test can point it at a script that prints a token.
- Words: the gh session is the login of `gh` on one host; a token that GitHub answers with 401 is refused, as
  `ErrUserTokenRefused` says.

## Tasks

### Task 1: Carry the token of a gh session to the API of its host only, as gh holds it now

**Behavior:** `github.Session` holds the token that `gh` gives for one host, adds it only to the requests for the API of
that host, and reads it from `gh` again by a fixed rule. It tells whether the board can read with the token, and calls
a function on each change.

**Acceptance Criteria:**
- [x] `Session.Client` gives a `github.Client` of a repository on the host of the session, whose requests carry the token
  of the session.
- [x] The token goes only to a request for the API of the host over https: `api.github.com` for github.com, the host
  itself for a GitHub Enterprise Server. A request for another host or over http carries no token, also after a
  redirect.
- [x] The session reads the token with the function that it got: before its first request, before the next request after
  the host answers 401, and before the first request 15 seconds or more after the last read. It reads no token at other
  times.
- [x] When the function gives no token, the session sends no request, and each request gets an error that says that `gh`
  holds no token for the host and names `gh auth login --hostname <host>`.
- [x] An answer 401 makes the session refused. The first answer after it that is not 401 ends the refusal. While `gh`
  holds no token, the session is refused too. Each change between refused and not refused calls the function of changes
  once.
- [x] No error of the session holds the token. Requests from more than one goroutine at the same time get the same rules.

**Affected Files/Modules:**
- `internal/github/session.go` — new: `Session`
- `internal/github/session_test.go` — new: `TestSession`

**Patterns to Follow:**
- `internal/github/installation_token_transport.go:1-31`
- `internal/github/api_only_transport.go:1-19`
- `internal/github/app.go:112-122`
- `internal/github/viewer.go:82-100`
- `internal/github/client.go:30-52`
- The tests run in `testing/synctest` with a fake transport, so the 15 seconds pass with no real wait. `Session` reads
  the time with the `time` package and takes no clock.

**Testable:** Yes

**Certainty:** medium — `installationTokenTransport` and `apiOnlyTransport` (`installation_token_transport.go:1-31`,
`api_only_transport.go:1-19`) add a token from a source only to the requests for `api.github.com`; the variation is a
token that is read again by a rule of refusals and of time, for any host of `gh`.

**Blast radius:** high — it decides which request carries the token of a person, which can often write.

**Verification:** `mise exec -- go test -tags=unit ./internal/github/` passes.

**Depends on:** None

### Task 2: Show on each page of the local mode that GitHub refuses the token of gh, until a new login

**Behavior:** In the local mode, the board reads through one `github.Session` for its host, with the reader of the token
that the CLI gives as `Config.ReadToken`. While the session is refused, each page says so and names `gh auth login`, and
each change of the session sends an update to the open pages.

**Acceptance Criteria:**
- [ ] In the local mode, the backfill, the poll and the keeper read through one `Session` for `Config.Host`, made with
  `Config.ReadToken`, and through the one `RateLimitStop` of one half. `Config.HTTPClient` carries no token.
- [ ] While the session is refused, `/`, the page of each repository and the page of each commit say that GitHub refuses
  the token that `gh` holds for the host, or that `gh` holds none. The message names `gh auth login --hostname <host>`,
  and says that the board goes on with no restart.
- [ ] An open page shows the message within 60 seconds after the refusal, and shows its data again within 60 seconds
  after a new login of `gh`, with no reload. The stream of updates stays open in between.
- [ ] After a new login, the next pass of the poll reads with the new token, and the backfill of a repository that a
  refused read marked runs again, with no restart.
- [ ] The token appears in no log line, no page and no file of the data folder, after a backfill, a pass of the poll, a
  refusal and a new login.
- [ ] `gh-pipeline serve` gives the board a reader of the token of `gh` and an HTTP client with no token. The start reads
  each named repository with the same reader.

**Affected Files/Modules:**
- `internal/server/server.go` — `Config.ReadToken`; the session of the local mode, and the update of the open pages on
  each change
- `internal/server/session_clients.go` — each client of the local mode goes through the session
- `internal/server/local_viewer.go` — the message of a refused session on each page
- `internal/server/local_viewer_test.go` — the refusal, the new login, and the token in no log line, page or file
- `internal/cli/root.go` — gives the board the reader of the token
- `internal/cli/root_test.go` — the serve group: no token in the standard error, the pages or the data folder

**Patterns to Follow:**
- `task:1`
- `internal/server/sign_in.go:203-224`
- `internal/server/repositories_view.go:41-49`
- `internal/server/updates.go:95-104`
- `internal/server/updates_test.go:121-200`
- Each leaf test runs the board in `testing/synctest` on an in-memory listener; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — the sign-ins end on a refused user token, and each view shows the message of a list that it
cannot read (`sign_in.go:203-224`, `repositories_view.go:41-49`); the variation is one refusal for every page of the
board, which ends with no action in the browser.

**Blast radius:** high — what each page shows while the token is refused, and whether the token reaches a log line, a page
or a file.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/poll/ ./internal/cli/` passes.

**Depends on:** Task 1

### Task 3: Read the token that gh holds at the time of each read

**Behavior:** The reader of the token that `gh-pipeline serve` gives the local mode gives, at each read, the token that
`gh` holds for the host at that time, also when `gh` keeps it in its config file.

**Acceptance Criteria:**
- [ ] With `GH_TOKEN` or `GITHUB_TOKEN` for github.com, or `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` for
  another host, the read gives that token, as go-gh does.
- [ ] With no such variable, each read runs `gh` (`GH_PATH`, else `gh` on the `PATH`) for the host, so a read after
  `gh auth login` gives the new token, from the keyring or from the config file of `gh`.
- [ ] With no variable and no `gh` that gives a token, the read gives no token, and the start stops with the message of a
  host for which `gh` holds no token.
- [ ] The start and the first read of the board each run `gh`, and the board reads with the token that the later run
  gave.
- [ ] A read writes nothing to the standard error, and no message of a failed read holds the token.

**Affected Files/Modules:**
- `internal/cli/session.go` — the reader of the token of `gh`
- `internal/cli/root.go` — the start and the board use the reader
- `internal/cli/root_test.go` — the session group gets a `gh` at `GH_PATH` that prints a token

**Patterns to Follow:**
- `internal/cli/session.go:12-24`
- `internal/cli/root_test.go:1076-1084`
- `internal/cli/root_test.go:579-628`
- `task:2`

**Testable:** Yes

**Certainty:** low — no code here reads a token again while the process runs, go-gh reads its config once in a process,
and how `gh` answers after `gh auth logout` and a new `gh auth login` is not checked live.

**Blast radius:** high — credential handling: the read of the token of the person.

**Verification:** `mise exec -- go test -tags=unit ./internal/cli/ ./cmd/gh-pipeline/` passes.

**Depends on:** Task 2

### Task 4: Document the token of the local mode

**Behavior:** `docs/server.md` and `docs/design.md` tell where the token of the local mode goes, when the board reads it
from `gh` again, and what each page shows while GitHub refuses it.

**Acceptance Criteria:**
- [ ] `docs/server.md` has a section on the token of the local mode: the host and the requests that get it, that the board
  writes it to no file, no page and no log line, the three times at which the board reads it from `gh`, the message of each
  page while GitHub refuses it or `gh` holds none, and that `gh auth login` and `gh auth logout` take effect with no
  restart.
- [ ] "Local Mode" of `docs/design.md` says that the board reads the token from `gh` again after a refusal, and before the
  first request 15 seconds or more after the last read.
- [ ] "Security" of `docs/design.md` and of `docs/server.md` agree with the section of the token.

**Affected Files/Modules:**
- `docs/server.md` — the token of the local mode
- `docs/design.md` — the reads of the token again

**Patterns to Follow:**
- `docs/server.md:402-443`
- `docs/design.md:299-321`
- `docs/design.md:427-442`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:402-443` documents the user token of a sign-in and the end of a sign-in in the same
form.

**Blast radius:** low — documentation.

**Verification:** Read the changed sections against the behaviour of Tasks 1 to 3.

**Depends on:** Task 3

## Summary

- 4 tasks. Task 1 builds the session with its rules, in `internal/github`, whose suite is fast. Task 2 moves every read of
  the local mode onto it and shows its refusal on each page. Task 3 makes the reader give the token that `gh` holds at the
  time of the read. Task 4 documents it.
- Covered: the criterion of the token (Tasks 1, 2, 3).
