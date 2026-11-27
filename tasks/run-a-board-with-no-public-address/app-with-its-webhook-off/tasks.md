## Contents
1. Task 1: Start the board in the poll mode with --poll
2. Task 2: Create the GitHub App with its webhook turned off in the poll mode
3. Task 3: Document how to start a board that GitHub cannot reach

## Story Reference

From US-017, "Run a board with no public address", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-017`).

A board inside a private network has an address that the browsers of the team reach and GitHub does not. The setup
and the sign-in still work there, because GitHub sends both back to that address through the browser of the user. The
operator starts such a board with `gh-pipeline serve --poll`, or with `GH_PIPELINE_POLL=true`: the poll mode, in which
the board learns of changes by polls of GitHub and not by webhooks. In the poll mode the setup page creates the GitHub
App with its webhook turned off, and the board asks GitHub for no failed delivery of that webhook. With neither the
flag nor the variable, the board uses webhooks, as before.

Story acceptance criterion that this change covers (the setup half):
- `gh-pipeline serve` starts with an address that the browsers of the team reach and GitHub does not reach. The setup
  page then creates the GitHub App with its webhook turned off.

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
- The board writes nothing new to GitHub: it does not turn the webhook of its App on or off, and does not set its URL
  or its secret. The operator does that in the settings of the App.
- The board in the poll mode reads no installation, no repository and no run from GitHub: the store gets nothing that
  a webhook does not bring.
- `--public-address` keeps its name and its rule: an https address with a host and no path.
- A start with no public address does not start the board. `gh pipeline` does not change.
- The setup page shows the same button and the same text in both modes.

**Deferred:**
- The repositories of the App and the changes of their runs, jobs, pushes and pull requests in the poll mode.
- The pace of the polls within the rate limit of each installation.
- The local mode of `docs/design.md` (a start with no address), which US-019 describes.

## Codebase Context

- `internal/cli/root.go:60-90` declares the flags of `serve`, each with a `GH_PIPELINE_*` variable through
  `cli.EnvVars`; `serve` (`:161-188`) builds `server.Config`, refuses a missing data folder, public address or listen
  address, and adds the names of the flag and the variable to `server.ErrKeepRunsDays`. Its tests are the `serve` group
  of `internal/cli/root_test.go:703-926`, with `useServeEnv`, `serveUntilAnswered` and `serveUntilLogged`
  (`:927-1010`). `tasks/learnings.md`: urfave/cli v3 applies a variable that is set but empty, so a test that needs the
  default unsets it, never sets it to ""; a change to what a path of the board answers before the setup can break
  these tests, so run the tests of `internal/cli` in the task that changes the start.
- `internal/server/server.go:31-38` is `Config`; `New` (`:73-125`) makes the setup, the sign-ins, the backfiller, the
  deletion loop, the redelivery loop and the worker; `Run` (`:127-165`) starts the worker, the backfiller, the deletion
  loop and the redelivery loop on every board, and logs "the board listens".
- `internal/server/redeliverer.go:34-86`: a pass returns early only before the setup ends, so every board with an App
  reads the tries of its webhook at start. The server tests count those requests apart, in
  `fakeGitHub.webhookRequests()` (`internal/server/setup_test.go:1018-1022`, `:1036-1060`).
- `internal/github/manifest.go:29-50`: `NewManifest(publicAddress)` gives the hook URL `<address>/webhooks` with
  `active: true`, and the five events `workflow_run`, `workflow_job`, `push`, `deployment_status` and `pull_request`.
  `internal/server/setup.go:96-143` sends it from the button; `internal/server/setup_test.go:97-245` reads the manifest
  that the page sends with `sentManifest`.
- `internal/github/app.go:28-57`: `CompleteManifest` refuses a conversion without all the credentials, and
  `HasAllCredentials` requires the webhook secret. `internal/server/credentials_file.go:22-43` reads `app.json` with the
  same rule, so a file with no webhook secret stops the start today. `github.ReadDelivery` refuses every request when
  the webhook secret is empty (`internal/github/delivery.go:21-44`).
- The receiver (`internal/server/receiver.go:26-49`) and the worker do not depend on the mode: a signed delivery is kept
  and worked in both modes.
- `docs/server.md:10-37` lists the flags; `:137-162` tells the App, its webhooks and the redelivery; `:602-681` the
  receiver and the passes that ask GitHub to send a failed delivery again. `docs/design.md:184-198` and `:256-267`
  describe the two ways a board with an App learns of changes, and `:397-411` the Security rules.
- Words: the "poll mode" is the mode of a board that learns of changes by polls of GitHub (`docs/design.md:256`); the
  App's webhook is "turned off" or "on" (the story's words; GitHub's box is **Active**).

## Tasks

### Task 1: Start the board in the poll mode with --poll

**Behavior:** `gh-pipeline serve` takes `--poll` and `GH_PIPELINE_POLL`. In the poll mode the board logs that it
learns of changes by polls of GitHub, and it asks GitHub for no try of its webhook. With webhooks it logs that it
learns of changes from webhooks, and it works as before. In both modes the receiver keeps a signed delivery and the
worker works it.

**Acceptance Criteria:**
- [x] `--poll` and `GH_PIPELINE_POLL=true` start the board in the poll mode; with neither, and with an empty
  `GH_PIPELINE_POLL`, the board uses webhooks. The flag wins over the variable. A value of the variable that is not a
  boolean stops the start with a message that names the variable, and the command exits with 1.
- [x] `gh-pipeline serve --help` lists `--poll` with its variable and what it does.
- [x] At start the log names how the board learns of changes: by polls of GitHub, or from webhooks.
- [x] After the setup, a board in the poll mode asks GitHub for no try of the webhook of its App, at start or later. A
  board with webhooks asks at start, as before.
- [x] In the poll mode, a signed delivery to `POST /webhooks` gets 202, and the worker works it, as with webhooks.

**Affected Files/Modules:**
- `internal/cli/root.go` — the flag, and the mode in `server.Config`
- `internal/cli/root_test.go` — the flag, the variable, the help and the log line
- `internal/server/server.go` — `Config.Poll`; the redelivery loop only with webhooks; the log line of the mode
- `internal/server/redeliverer_test.go` — a board in the poll mode asks for no try

**Patterns to Follow:**
- `internal/cli/root.go:60-90`
- `internal/cli/root_test.go:703-800`
- `internal/server/server.go:127-165`
- `internal/server/redeliverer_test.go:22-70`

**Testable:** Yes — through `cli.Run` with the flag and the variable, and through `server.New` and `Run` with a fake
GitHub whose `webhookRequests()` the test reads.

**Certainty:** high — `internal/cli/root.go:60-90` adds each serve flag with its variable, and `server.go:127-142`
starts each job of the board.

**Blast radius:** low — a new flag with the old behaviour as its default; the redeliverer stops only in the new mode.

**Verification:** `mise exec -- task test:unit` passes, the tests of `internal/cli` included.

**Depends on:** None

### Task 2: Create the GitHub App with its webhook turned off in the poll mode

**Behavior:** In the poll mode the button of the setup page sends a manifest whose webhook is turned off and which
subscribes to no event, so GitHub creates an App that sends the board no webhook. The setup of the poll mode ends also
when GitHub gives the App no webhook secret, and a start with webhooks refuses such an App, because it cannot check a
delivery.

**Acceptance Criteria:**
- [x] In the poll mode the manifest that the button sends has the hook `{"url": "<public address>/webhooks",
  "active": false}` and no `default_events`; its name, its permissions and its return addresses are those of the
  webhooks mode. With webhooks the manifest is as before.
- [x] A conversion that gives the ID, the slug, the client ID, the client secret and the private key of the App is a
  whole set of credentials, with a webhook secret or without one. A conversion without one of those five is refused as
  before, and the page says that GitHub keeps the App that it created.
- [x] In the poll mode a return from GitHub with an App that has no webhook secret ends the setup: the server writes
  `app.json` with mode `0600`, and the page shows the App and its install link. With webhooks the same return does not
  end the setup: the server writes no file, and the page says that the App has no webhook secret and that GitHub keeps
  the App.
- [x] A start with webhooks whose `app.json` holds no webhook secret stops with a message that names the file and says
  to start with `--poll`, or to give the App a webhook as `docs/server.md` tells. A start in the poll mode with the same
  file starts the board, and `POST /webhooks` refuses each request with 401.
- [x] No page and no log line holds the client secret, the webhook secret or the private key, in either mode.

**Affected Files/Modules:**
- `internal/github/manifest.go` — the state of the hook, and no events with the hook turned off
- `internal/github/manifest_test.go` — the manifest of each mode
- `internal/github/app.go` — the whole set of credentials without the webhook secret
- `internal/github/app_test.go` — the conversion with no webhook secret
- `internal/server/setup.go` — the manifest of the mode; the return of an App with no webhook secret
- `internal/server/setup_test.go` — the button, the return and the restart in each mode
- `internal/server/server.go` — the start with webhooks refuses an App with no webhook secret

**Patterns to Follow:**
- `internal/github/manifest.go:29-50`
- `internal/github/manifest_test.go:14-64`
- `internal/github/app.go:28-57`
- `internal/github/app_test.go:28-157`
- `internal/server/setup.go:96-175`
- `internal/server/setup_test.go:97-245`
- `internal/server/setup_test.go:585-654`
- `task:1`

**Testable:** Yes — through `github.NewManifest`, `github.CompleteManifest`, and the setup pages of a board made with
`server.New`, with a fake GitHub that answers the conversion.

**Certainty:** medium — `internal/github/manifest.go:29-50` builds the manifest and `internal/server/setup.go:145-175`
ends the setup; the variation is an inactive hook with no events, whose conversion nobody watched GitHub give a
webhook secret.

**Blast radius:** high — credential handling: which credentials make a whole set of the App, and the App that GitHub
creates for the operator.

**Verification:** `mise exec -- task test:unit` passes. By hand, when a GitHub account is at hand: create one App in
the poll mode, and record whether the conversion gave a webhook secret and whether the settings of the App show the
hook URL.

**Depends on:** Task 1

### Task 3: Document how to start a board that GitHub cannot reach

**Behavior:** `docs/server.md` tells an operator when to give `--poll`, what the setup page creates in the poll mode,
and which jobs of the server run in each mode. `docs/design.md` says the same in its words.

**Acceptance Criteria:**
- [ ] The table of flags of "Start the Board" lists `--poll` and `GH_PIPELINE_POLL`, with the default (webhooks) and
  what an empty variable gives. A paragraph tells that a board whose public address GitHub cannot reach, for example
  inside a private network, starts with `--poll`, and that the address is still an https address that the browsers of
  the team reach.
- [ ] "The App" tells that in the poll mode the App has its webhook turned off and subscribes to no event, and that the
  server then asks GitHub to send no delivery again. "The Signature" tells that the passes that ask GitHub to send a
  failed delivery again run only with webhooks, and that `POST /webhooks` keeps a signed delivery in both modes.
- [ ] "After a Restart" tells that a start with webhooks stops when `app.json` holds no webhook secret, with the fix.
- [ ] `docs/design.md` "Security" says that the server asks GitHub to send a failed delivery again only with webhooks.
- [ ] Each statement matches the code: the flag, the variable, the manifest and the jobs that each mode starts.

**Affected Files/Modules:**
- `docs/server.md` — the flag, the App of the poll mode, the passes of the redeliverer, the restart
- `docs/design.md` — the Security rule of the redelivery

**Patterns to Follow:**
- `docs/server.md:10-37`
- `docs/server.md:137-162`
- `docs/server.md:242-270`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:10-37` lists each flag with its variable and default in the same form.

**Blast radius:** low — documentation.

**Verification:** Read the sections against the code of tasks 1 and 2.

**Depends on:** Task 2

## Summary
- 3 tasks. Task 1 adds the mode and its effect on the jobs of the server, because the setup needs the mode to choose
  the manifest. Task 2 changes what the setup sends and takes, with the risk of this change: the rule of a whole
  set of credentials. Task 3 documents both.
- Covers the setup half of AC1: the start with an address that GitHub does not reach, and the App with its webhook
  turned off. The repositories of that App, the changes of their runs and the rate limit are not part of this change.
  Task 2 keeps the hook URL in the manifest, so that a move to webhooks needs no write to GitHub by the board.
- Certainty is high for tasks 1 and 3 and medium for task 2; task 2 is the one task with blast radius high.
