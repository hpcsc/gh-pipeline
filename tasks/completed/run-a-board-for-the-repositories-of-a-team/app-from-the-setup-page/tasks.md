## Contents
1. Task 1: Start gh-pipeline serve with a data folder and a public HTTPS address
2. Task 2: Send GitHub the manifest of a read-only App from the one button of the setup page
3. Task 3: Keep the credentials that GitHub sends back in a file that only the server's user can read
4. Task 4: Keep the setup after a restart
5. Task 5: Document gh-pipeline serve and its setup

## Story Reference

From US-007, "Run a board for the repositories of a team", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-007`).

`gh-pipeline serve` is the second mode of the binary: the server of the board. It starts with a data folder and a
public HTTPS address. On the first visit, its setup page has one button. The button sends GitHub the manifest of a
GitHub App with read-only permissions and the webhooks that the board needs, and GitHub creates the App. GitHub then
sends the credentials of the App back to the server, which keeps them in a file that only its own user can read.
After a restart, the server reads that file, and the setup stays.

Story acceptance criteria that this change covers:
- `gh-pipeline serve` starts the board from the binary. It needs only a data folder and a public HTTPS address.
  (The container image is not here.)
- On the first visit, a setup page has one button. The button creates a GitHub App with read-only permissions and
  the webhooks that the board needs. The server keeps the credentials of the App in a file that only its own user
  can read.
- After a restart, the setup stays. (The data of the board is not here.)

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
- The server listens on plain HTTP. A proxy in front of it holds the certificate of the public address. The server
  does not get or renew a certificate.
- A public address with a path, for example `https://example.com/board`. The address is a host, with a port or not.
- A GitHub Enterprise Server. The board uses github.com only.
- `gh-pipeline serve` on Windows. The mode checks of the data folder and of the credentials file use Unix modes. The
  CLI still builds for Windows.
- A server with no public address, and an App with its webhook turned off.
- A change of the App after the setup: other permissions, other events, a new private key. To start again, the
  operator deletes the credentials file and the App.

**Deferred:**
- Sign-in. Every page of this change is open to anyone who reaches the public address. Before the setup ends, the
  setup page shows its button only to a person who has the setup link from the server log.
- The list of repositories, the webhook receiver, the database, and any read of a repository.
- The container image.

## Codebase Context

- `docs/design.md:3-5`: one binary with two modes, the CLI and the server of the board (`gh-pipeline serve`).
  `docs/design.md:23-31` gives `internal/server` the pages of the board and the webhook receiver, and
  `internal/github` the REST client and "the token of `gh` or of a GitHub App".
- `docs/design.md:170-192` is the server and the GitHub App: a data folder, a public HTTPS address, a private App
  with the read-only permissions of the table at `docs/design.md:180-186`, created with the manifest flow. GitHub
  sends the ID, the private key and the webhook secret back to the server, which writes them to a file in the data
  folder with mode `0600`. `docs/design.md:334-340` (security): only read permissions, and the private key and the
  webhook secret stay in a file with mode `0600`, not in the database.
- `docs/design.md:194-210`: the webhooks that the board takes are `workflow_run`, `workflow_job`, `push`,
  `deployment_status` and `pull_request`, at `POST /webhooks`.
- `docs/design.md:271-274`: viewers sign in through the same App, so the manifest names the return address of the
  sign-in too.
- `docs/design.md:276-280` and `docs/design.md:303-313`: pages are HTML from `html/template`, with no build step for
  the frontend. The stack has no web framework.
- `cmd/gh-pipeline/main.go:11-16` stops on an interrupt only, through `signal.NotifyContext`.
- `internal/cli/root.go:29-63`: the root command of `urfave/cli` v3 has the flag `-R` (with `GH_REPO` as its
  source), the argument `ref`, and one subcommand, `version`. `serve` is a second subcommand with its own flags.
  `cli.Run` returns 1 and prints the error to the standard error for any failure.
- `internal/cli/root_test.go:652-656` (`run`) calls `cli.Run` with the arguments of a test, and
  `internal/cli/root_test.go:569-628` is a table of the messages that the command prints. A refusal of `serve` needs
  no fake GitHub.
- `internal/github/client.go:27-40` makes a go-github client from an `*http.Client`, and
  `internal/github/client.go:289-315` maps the refusals of GitHub to messages. That mapping names a repository, so a
  call that is not about a repository needs its own messages. go-github v93 has the call that turns the code of the
  manifest flow into the credentials of the App (`Apps.CompleteAppManifest`); the call needs no token.
- `internal/github/client_test.go:785-840` is the fake GitHub of the client tests: an `http.RoundTripper` with one
  answer for each URL, from `testdata/`. A server test can give the server an `*http.Client` with such a transport.
- `tasks/learnings.md`: each test file starts with the `unit` build tag, or `task test:unit` does not run it. Each
  branch of a call in `internal/github` needs a test in `internal/github`, because `clerk mutants` judges a mutant
  only with the tests of its package. `clerk lint` refuses a method that lives apart from the file that declares its
  type.
- Words: "App" is the GitHub App of one board. "Credentials" are the ID, client ID, client secret, webhook secret and
  private key that GitHub sends back for the manifest. "Public address" is the https address at which GitHub and the
  browsers reach the board. "Data folder" holds the credentials file. "Setup link" is the address of the setup page
  with a random value, which the server writes to its log. "State" is the random value that ties a return from
  GitHub to the request that the server sent there.

## Tasks

### Task 1: Start gh-pipeline serve with a data folder and a public HTTPS address

**Behavior:** `gh-pipeline serve` starts the server of the board on its listen address, with a data folder and a
public HTTPS address. It refuses a missing or a wrong value with a message, and it stops when the process gets an
interrupt or a terminate signal.

**Acceptance Criteria:**
- [x] `gh-pipeline serve --data <folder> --public-address https://board.example.com` starts a server that answers
  HTTP on the listen address, `:8080` unless `--listen` gives another.
- [x] `GH_PIPELINE_DATA`, `GH_PIPELINE_PUBLIC_ADDRESS` and `GH_PIPELINE_LISTEN` give the same values as the flags.
- [x] Without a data folder or without a public address, the command names the value that is missing, and exits
  with 1.
- [x] A public address that is not `https`, that has no host, or that has a path, a query or a fragment is refused
  with a message that names the address, and the command exits with 1.
- [x] A data folder that does not exist is created with mode `0700`. A data folder that the server cannot create or
  write to stops the start, with a message that names the folder.
- [x] A listen address that is in use stops the start with a message that names it.
- [x] An interrupt or a terminate signal stops the server after the requests in progress end, and the command exits
  with 0.
- [x] Each address that the server sends to a browser or to GitHub starts with the public address, never with the
  host of the request.
- [x] `gh pipeline <ref>` and `gh pipeline version` work as before.

**Affected Files/Modules:**
- `cmd/gh-pipeline/main.go` — stop on a terminate signal as on an interrupt.
- `internal/cli/root.go` — the subcommand `serve` and its flags.
- `internal/cli/root_test.go` — the refusals of `serve`.
- `internal/server/server.go` — new: the server of one data folder at one public address, and its config.
- `internal/server/server_test.go` — new.

**Patterns to Follow:**
- `internal/cli/root.go:29-63`
- `internal/cli/root_test.go:569-628`
- `internal/cli/root_test.go:652-656`
- `cmd/gh-pipeline/main.go:11-16`

**Testable:** Yes — the tests are written in this task. The stop on a terminate signal is checked by hand: start the
binary, send it `SIGTERM`, and see exit status 0.

**Certainty:** medium — `internal/cli/root.go:29-63` gives a subcommand with flags; a command that runs an HTTP
server until a signal is the variation.

**Blast radius:** high — the mode of the data folder decides who can read the credentials file, and every return
address that GitHub sends a code to is built from the public address.

**Verification:** `task test:unit` passes. `go build ./...` passes.

**Depends on:** None

### Task 2: Send GitHub the manifest of a read-only App from the one button of the setup page

**Behavior:** Before the setup, the server writes a setup link to its log. The setup page, opened with that link,
has one button. The button sends GitHub the manifest of a private App with read-only permissions and the webhooks
that the board needs, so GitHub creates the App for the account of the person who clicks, or for the organization
that they name.

**Acceptance Criteria:**
- [x] Before the setup, the server writes to its log the setup link: the public address of the setup page with a
  random value that changes at each start.
- [x] A visit to the board before the setup goes to the setup page. Without the value of the setup link, the page
  says to open the setup link from the server log, and it has no button.
- [x] With the value of the setup link, the setup page has one button and an optional field for the organization
  that owns the App. With no organization, GitHub creates the App for the account of the person who clicks.
- [x] An organization name with a character that GitHub does not allow in an account name is refused, and nothing
  goes to GitHub.
- [x] The button sends GitHub the manifest through the manifest flow of `docs/design.md:188-192`, with a random
  state for this browser.
- [x] Every permission in the manifest is read: actions, contents, deployments, pull requests and metadata. No
  permission is write.
- [x] The manifest names the webhooks `workflow_run`, `workflow_job`, `push`, `deployment_status` and
  `pull_request`, and an active webhook at the public address with the path `/webhooks`.
- [x] The manifest names three return addresses under the public address: after GitHub creates the App
  (`/setup/done`), after a sign-in (`/signin/done`), and after an install (`/`).
- [x] The App is private. Its name holds the host of the public address and has at most 34 characters.

**Affected Files/Modules:**
- `internal/github/app.go` — new: the manifest of the App of a board.
- `internal/github/app_test.go` — new.
- `internal/server/setup.go` — new: the setup link and the setup page.
- `internal/server/setup_test.go` — new.
- `internal/server/templates/setup.html` — new: the setup page.
- `internal/server/server.go` — the routes of the setup.

**Patterns to Follow:**
- `docs/design.md:176-192`
- `docs/prototype/board.html:295-305`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — no page, template or manifest flow exists in the repository; the manifest flow is a GitHub
behaviour that the code has not used.

**Blast radius:** high — the button decides which App the board trusts and which permissions it asks for, and the
setup link decides who can press it.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: Keep the credentials that GitHub sends back in a file that only the server's user can read

**Behavior:** After GitHub creates the App, it sends the browser back to `/setup/done` with a code. The server sends
the code to GitHub, gets the credentials of the App, and writes them to a file in the data folder that only its own
user can read. The setup page then shows the App and a link to install it on repositories.

**Acceptance Criteria:**
- [x] A return to `/setup/done` with the state that the server gave this browser in the last hour makes the server
  send the code to GitHub. GitHub answers with the ID, slug, name and owner of the App, its client ID, client
  secret, webhook secret and private key.
- [x] The server writes the credentials to `app.json` in the data folder, with mode `0600`. A stop during the write
  leaves no file or the whole file, never a part of it.
- [x] After the write, the setup page shows the name of the App, the account that owns it, and a link to install the
  App on repositories. It has no button.
- [x] A return with no state, with a state that the server did not give this browser, or with no code changes no
  file and shows a message.
- [x] A return after the setup ended changes no file. Its message says that the setup has ended, and that GitHub
  keeps the App that this return created until the operator deletes it.
- [x] A code that GitHub refuses (used, or older than an hour) writes no file. The message gives the status code and
  the message of GitHub, and says to start the setup again. It does not say that a repository does not exist.
- [x] No page and no log line holds the client secret, the webhook secret or the private key.

**Affected Files/Modules:**
- `internal/github/app.go` — the App and its credentials, from the code of the manifest flow.
- `internal/github/app_test.go` — the answer of GitHub, and its refusals.
- `internal/github/testdata/` — a trimmed answer of GitHub for the code of a manifest.
- `internal/server/setup.go` — the return from GitHub, and the credentials file.
- `internal/server/setup_test.go`

**Patterns to Follow:**
- `internal/github/client.go:42-54`
- `internal/github/client.go:289-315`
- `internal/github/client_test.go:785-840`
- `task:2`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:42-54` gives one go-github call with its refusals mapped; an
answer that holds credentials, which go to a file of mode `0600` in one step, is the variation.

**Blast radius:** high — credential handling: the private key, the webhook secret and the client secret are written
to disk here.

**Verification:** `task test:unit` passes.

**Depends on:** Task 2

### Task 4: Keep the setup after a restart

**Behavior:** A server that starts on a data folder with a credentials file reads it, and the setup stays ended: the
setup page shows the App and its install link, and the server writes no setup link to its log. A credentials file
that another user can read, or that does not read, stops the start.

**Acceptance Criteria:**
- [x] A server that starts on a data folder with `app.json` shows the setup page with the name and the owner of the
  App from the file, and the install link with its slug. The page has no button.
- [x] That server writes no setup link to its log, and a value of an old setup link opens no button.
- [x] A credentials file with a mode that lets the group or other users read it stops the start. The message names
  the file and says to give it mode `0600`.
- [x] A credentials file that is not a whole set of credentials stops the start, with a message that names the
  file.

**Affected Files/Modules:**
- `internal/server/server.go` — the server reads the credentials file at start.
- `internal/server/setup.go` — the setup page of a server whose setup has ended.
- `internal/server/server_test.go`
- `internal/server/setup_test.go`

**Patterns to Follow:**
- `task:3`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — the file is the one that `task:3` writes, read back at start.

**Blast radius:** high — the check of the mode refuses a credentials file that other users can read.

**Verification:** `task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document gh-pipeline serve and its setup

**Behavior:** `docs/server.md` tells an operator how to start the board and set it up. `docs/design.md` tells the
setup as it works.

**Acceptance Criteria:**
- [x] `docs/server.md` gives the command, each flag with its environment variable and its default, the proxy that
  holds the certificate of the public address, the setup link in the log, the one button and the organization
  field, the permissions and the webhooks of the App, the credentials file with its mode, and that the setup stays
  after a restart.
- [x] `docs/server.md` tells why a team names its organization: GitHub installs a private App only on the account
  that owns it.
- [x] `docs/server.md` tells how to start the setup again: delete the credentials file and the App.
- [x] "The GitHub App" in `docs/design.md` tells the setup link, the organization that owns the App, and the name of
  the credentials file.
- [x] Each flag in `docs/server.md` is a flag that `gh-pipeline serve --help` lists.

**Affected Files/Modules:**
- `docs/server.md` — new: the server of the board.
- `docs/design.md` — "The GitHub App".

**Patterns to Follow:**
- `docs/cli.md`

**Testable:** No

**Certainty:** high — `docs/cli.md` is the precedent for the docs of a mode of the binary.

**Blast radius:** low — documentation only.

**Verification:** Read `docs/server.md` against `go run ./cmd/gh-pipeline serve --help`.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the command and the server first (task 1), because every page needs them; then the page with the button
  (task 2), the return from GitHub and the credentials file (task 3), and the start on a data folder that has that
  file (task 4). The docs come last (task 5).
- Story acceptance criteria covered: the start from the binary with a data folder and a public HTTPS address (task
  1); the setup page with one button, the read-only App with its webhooks, and the credentials in a file that only
  the server's user can read (tasks 2 and 3); the setup after a restart (task 4).
- Deferred from the story: the container image, the list of repositories, sign-in, the webhook receiver, and the
  data of the board.
- Assessments: task 2 is low certainty, because the repository has no page and no manifest flow. Tasks 1 to 4 are
  high blast radius, because they decide the public address that GitHub sends codes to, the App that the board
  trusts, and the file that holds its credentials.
