## Contents
1. Task 1: Send a viewer who has not signed in to sign in with GitHub through the App
2. Task 2: Sign the viewer in when GitHub sends them back
3. Task 3: List the installed repositories that the viewer can read
4. Task 4: End a sign-in, and read the list of a viewer again after 10 minutes
5. Task 5: Document the sign-in and who can see a repository

## Story Reference

From US-007, "Run a board for the repositories of a team", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-007`).

After the setup, every page of the board needs a sign-in with GitHub, through the App of the board. The page of the
board lists the repositories that the App is installed on and that the signed-in viewer can read on GitHub. The
server asks GitHub for that list with the user token of the viewer, and keeps the answer for 10 minutes.

Story acceptance criteria that this change covers:
- After the operator installs the App on repositories, the board lists them. (Reading their commits and runs is not
  here.)
- Every page needs a sign-in with GitHub. A viewer sees only the repositories that the viewer can read on GitHub.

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
- The list of repositories comes from GitHub, for the user token of the viewer. The server keeps no list of its own
  for the page, and keeps no record of who signed in.
- A sign-in lives in the memory of the server. After a restart, each viewer signs in again. The user token is never
  written to disk.
- A sign-in ends when its user token expires. The server does not renew a user token.
- A repository that GitHub does not list for the viewer in an installation of the App, also a public repository
  that the viewer can read on GitHub with no permission of their own. The list shows fewer repositories, never more.
- Roles on the board, for example an operator who sees more than a viewer.
- A page of one repository, its commits, its runs, or any link from a row of the list.

**Deferred:**
- Webhooks: before this change and after it, the server answers no webhook.

## Codebase Context

- `internal/server` has the server of `gh-pipeline serve`: the config (data folder, public address, listen address,
  and an `*http.Client` for GitHub), the setup page with its setup link, and the credentials file `app.json` in the
  data folder, which the server reads at start. Before the setup ends, the setup pages are open. `github.App` in
  `internal/github/app.go` holds the credentials: the client ID and the client secret are the ones that a sign-in
  needs. The manifest of the App names `/signin/done` under the public address as the return of a sign-in. Find the
  code by these names.
- `docs/design.md:271-274`: a viewer signs in with GitHub through the same App. The server shows a repository only
  when the API lists it for that user in the installation, and keeps that answer for 10 minutes.
  `docs/design.md:338-339`: every page needs a signed-in viewer who can read the repository.
- GitHub gives a GitHub App the web flow of OAuth: the browser goes to the authorize page of GitHub with the client
  ID of the App, the return address and a state; GitHub sends it back with a code; the server sends the code with
  the client ID and the client secret to GitHub and gets a user token. A user token of an App expires after 8 hours
  when the App keeps the default of GitHub. With a user token, the REST API lists the installations of the App that
  the user can reach, and the repositories of each installation that the user can reach. go-github v93 has both
  lists, each with an `...Iter` method that reads every page.
- `internal/github/client.go:65-73` reads a GitHub list over every page with an `...Iter` method of go-github, and
  `internal/github/client.go:289-315` maps the refusals of GitHub to messages.
- `internal/github/client_test.go:785-840` is the fake GitHub: one answer for each URL. A server test gives the
  server an `*http.Client` with such a transport.
- `internal/cli/text/text.go` takes control characters out of the text that GitHub sends before it prints it. A
  page of `html/template` escapes text by itself.
- The prototype `docs/prototype/board.html:295-305` has a header with the name of the board and the repository.
- `tasks/learnings.md`: each test file starts with the `unit` build tag. Each branch of a call in `internal/github`
  needs a test in `internal/github`. `clerk lint` refuses a method that lives apart from the file that declares its
  type, so a new method of `github.App` goes in `internal/github/app.go`.
- Words: "viewer" is a person signed in to the board. "Sign-in" is the record in the server that one viewer signed
  in, behind one random value in a cookie; it is not "session", which in this repository is the host and the token
  of `gh`. "Login" is the name of an account on GitHub. "User token" is the token that GitHub gives the App for one
  viewer. "Installation" is one install of the App on an account, with its repositories.

## Tasks

### Task 1: Send a viewer who has not signed in to sign in with GitHub through the App

**Behavior:** After the setup, every page of the board needs a sign-in. A browser with no sign-in goes to `/signin`,
which sends it to the authorize page of GitHub for the App of the board, with a random state.

**Acceptance Criteria:**
- [x] After the setup, every page of the board needs a sign-in, also the setup page. The pages that need none are
  `/signin` and `/signin/done`, and, before the setup ends, the setup pages.
- [x] A `GET` of a page with no sign-in sends the browser to `/signin`, which keeps the path of the page asked for.
- [x] Any other method on a page with no sign-in gets 401 and changes nothing.
- [x] `/signin` sends the browser to the authorize page of GitHub with the client ID of the App, the return address
  `/signin/done` under the public address, and a random state that the server also puts in a cookie of that
  browser.
- [x] Before the setup ends, `/signin` sends the browser to the setup page.

**Affected Files/Modules:**
- `internal/server/server.go` — the rule that every page needs a sign-in, and its routes.
- `internal/server/server_test.go`
- `internal/server/sign_in.go` — new: the sign-in pages.
- `internal/server/sign_in_test.go` — new.
- `internal/github/app.go` — the authorize address of the App.
- `internal/github/app_test.go`

**Patterns to Follow:**
- `docs/design.md:271-274`
- `internal/github/client_test.go:785-840`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — the repository has no sign-in, no cookie and no rule over its pages.

**Blast radius:** high — authentication: the rule decides which pages a person with no sign-in reaches.

**Verification:** `task test:unit` passes.

**Depends on:** None

### Task 2: Sign the viewer in when GitHub sends them back

**Behavior:** GitHub sends the browser back to `/signin/done` with a code and the state. The server sends the code
with the client ID and the client secret of the App to GitHub, gets a user token, reads the login of the viewer,
and starts a sign-in under a new random value in a cookie. The browser goes back to the page that it asked for.

**Acceptance Criteria:**
- [x] A return with the state of the cookie of that browser makes the server get a user token for the code and the
  login of the viewer, and start a sign-in.
- [x] Each sign-in gets a new random value of at least 32 bytes, in a cookie that is `HttpOnly`, `Secure`,
  `SameSite=Lax`, for the path `/`. The state cookie ends.
- [x] The browser goes to the path that it asked for before the sign-in. A path that is not a path of the board,
  for example one that names another host, sends it to `/`.
- [x] A return with no state, with a state that is not the one of the cookie, with an error from GitHub (for example
  when the viewer cancels), or with a code that GitHub refuses starts no sign-in, and shows a message with a link to
  sign in again.
- [x] The user token stays in the memory of the server: no page, no log line and no file holds it.

**Affected Files/Modules:**
- `internal/github/app.go` — a user token and the viewer for a code of the sign-in.
- `internal/github/app_test.go`
- `internal/github/viewer.go` — new: the viewer, as their user token reads GitHub.
- `internal/github/viewer_test.go` — new.
- `internal/github/testdata/` — trimmed answers of GitHub for the token and for the user.
- `internal/server/sign_in.go` — the return from GitHub, and the sign-ins.
- `internal/server/sign_in_test.go`

**Patterns to Follow:**
- `internal/github/client.go:56-63`
- `internal/github/client.go:289-315`
- `internal/github/client_test.go:785-840`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — the exchange of a code for a user token goes to github.com, not to the REST API that
`internal/github` calls, and no precedent in the repository starts a sign-in.

**Blast radius:** high — authentication and credentials: the client secret leaves the server here, and the user
token comes in.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: List the installed repositories that the viewer can read

**Behavior:** The page `/` of the board lists the repositories of the installations of the App that GitHub lists for
the user token of the viewer. Each page shows the login of the viewer and a button to sign out.

**Acceptance Criteria:**
- [x] `/` lists the repositories of every installation of the App that GitHub lists for the user token of the
  viewer, each as `owner/name`, sorted by that name, over every page of both lists of GitHub.
- [x] Two viewers who can read different repositories of one installation each see only their own.
- [x] An installation that GitHub refuses to list for the viewer adds no repository, and the page still shows the
  others.
- [x] A viewer with no repository in the list sees that the board has no repository that they can read, and the
  install link of the App.
- [x] A rate limit or another refusal of GitHub shows a message on the page, and no repository. The message of a
  rate limit tells when the limit resets.
- [x] Each page shows the login of the viewer and a button to sign out.

**Affected Files/Modules:**
- `internal/github/viewer.go` — the repositories that the viewer can read in the installations of the App.
- `internal/github/viewer_test.go`
- `internal/github/testdata/` — trimmed answers of GitHub for both lists, over two pages.
- `internal/server/repositories_view.go` — new: the page `/`.
- `internal/server/repositories_view_test.go` — new.
- `internal/server/templates/repositories.html` — new.
- `internal/server/server.go` — the route of `/`.

**Patterns to Follow:**
- `internal/github/client.go:65-73`
- `internal/github/client.go:289-315`
- `internal/github/client_test.go:201-230`
- `task:2`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:65-73` reads a list over every page; two lists that span the
installations, with the token of a viewer instead of the token of `gh`, are the variation.

**Blast radius:** high — authorization: the list decides which repositories a viewer sees.

**Verification:** `task test:unit` passes.

**Depends on:** Task 2

### Task 4: End a sign-in, and read the list of a viewer again after 10 minutes

**Behavior:** The server keeps the list of a viewer for 10 minutes, then asks GitHub again. A sign-in ends at
sign-out, when its user token expires, and when GitHub refuses its user token.

**Acceptance Criteria:**
- [x] A page in the 10 minutes after the list was read shows the same list with no call to GitHub. A page after
  that reads the list again.
- [x] Sign-out ends the sign-in: the value of its cookie opens no page after that.
- [x] A sign-in whose user token has expired opens no page. The next `GET` goes to `/signin`.
- [x] When GitHub refuses the user token of a sign-in, the sign-in ends, and the browser goes to `/signin`.
- [x] After a restart of the server, no sign-in opens a page.

**Affected Files/Modules:**
- `internal/server/sign_in.go` — the end of a sign-in, and the list of a viewer for 10 minutes.
- `internal/server/sign_in_test.go`
- `internal/server/repositories_view.go` — the end of a sign-in whose user token GitHub refuses.
- `internal/server/repositories_view_test.go`

**Patterns to Follow:**
- `task:2`
- `task:3`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `task:2` and `task:3` hold the sign-in and the list; the times, the expiry and a token that
GitHub refuses are the variation.

**Blast radius:** high — authentication: these rules decide how long a person keeps access to the board.

**Verification:** `task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document the sign-in and who can see a repository

**Behavior:** `docs/server.md` tells how a viewer signs in, which repositories each viewer sees, and when a sign-in
ends.

**Acceptance Criteria:**
- [x] `docs/server.md` tells that every page needs a sign-in with GitHub through the App, and which pages do not.
- [x] `docs/server.md` tells that the list holds the repositories of the installations of the App that GitHub lists
  for the viewer, that the server keeps that list for 10 minutes, and that a public repository with no permission
  of the viewer does not show.
- [x] `docs/server.md` tells that a sign-in ends at sign-out, when its token expires, and at a restart.

**Affected Files/Modules:**
- `docs/server.md` — sign-in and the list of repositories.

**Patterns to Follow:**
- `docs/cli.md`

**Testable:** No

**Certainty:** high — `docs/cli.md` is the precedent for the docs of a mode of the binary.

**Blast radius:** low — documentation only.

**Verification:** Read `docs/server.md` against the tests of tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the rule over the pages first (task 1), so that no page that comes after it is open; then the return from
  GitHub that starts a sign-in (task 2), the list that a sign-in opens (task 3), and the end of a sign-in with the
  10 minutes of the list (task 4). The docs come last (task 5).
- Story acceptance criteria covered: the board lists the repositories of the App after an install (task 3); every
  page needs a sign-in with GitHub (tasks 1, 2 and 4); a viewer sees only the repositories that they can read (task
  3).
- Deferred from the story: the read of the commits and runs of each repository.
- Assessments: tasks 1 and 2 are low certainty, because the repository has no sign-in to follow. Tasks 1 to 4 are
  high blast radius, because they decide who signs in, for how long, and which repositories each viewer sees.
