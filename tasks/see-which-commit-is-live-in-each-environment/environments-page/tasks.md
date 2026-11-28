## Contents
1. Task 1: Find the live deployment and the newer deployment of each environment from its deployments
2. Task 2: Read the environments, the deployments and the newest status of a deployment from GitHub
3. Task 3: Keep the deployments of each repository in the store
4. Task 4: Backfill the deployments of each repository
5. Task 5: Show the live deployment of each environment on the environments page of a repository
6. Task 6: Document the environments page, the deployments in the store and their backfill

## Story Reference

From US-013, "See which commit is live in each environment", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-013`).

The board shows, on one page for each repository, the live commit of each environment that a deployment of the
repository names. The live commit is the commit of the newest deployment of the environment whose newest status is
`success`. Each row gives the short SHA of the live commit and the time of the deploy, and the subject of the commit when
the store holds the commit. When a newer deployment of the environment is in progress or failed, the row shows
"In progress" or "Failed" with the SHA of that deployment. A short SHA links to the page of its commit on the board when
the store holds the commit, and else to the commit on GitHub.

The backfill reads the deployments of each repository from GitHub, and the store keeps them. The page shows what the
store holds.

Story acceptance criteria that this change covers:
- An environments page lists each environment that a job of the repository deployed to. Each row shows the live
  commit, which is the commit of the last successful deploy. The row gives its short SHA, its subject and the time of
  the deploy. (The subject of a live commit that the store holds.)
- A newer deploy to the environment can be in progress or failed. The row then shows "In progress" or "Failed", with the
  SHA of that deploy.
- A selected live commit opens in the commits view. (A live commit that the store holds.)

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
- Each environment has one row. A row does not show a matrix value of a deploy job.
- The board reads no commit, no run and no compare for a deployment. A live commit that the store does not hold, for
  example a commit of a release branch, shows no subject and links to the commit on GitHub.
- A row names no branch and no count of commits behind.
- The rows show what the backfill read. A new deployment, a new status of a deployment, and a push to a branch after the
  backfill change no row.
- The commit list of the page of a repository shows no mark of a live commit, and the page of a repository has no link
  to the environments page.
- The page shows no history of the deploys of an environment: only its live deployment and the newest deployment after
  it.
- The board takes every deployment that GitHub lists, also one that a tool other than GitHub Actions created.
- The store deletes no deployment by its age. An environment that someone deletes on GitHub keeps its row until its
  repository leaves the store or the store rebuilds its tables.
- The CLI does not change.

**Deferred:**
- The subject of every live commit, its branch and its count of commits behind, and the commits view of a live commit
  that the store does not hold yet.
- An open environments page that changes when GitHub records a new deployment status or a push to a branch, with no
  reload.
- A mark of each live commit in the commit list of the page of a repository, and a link from that page to the
  environments page.

## Codebase Context

- No code reads a deployment today. Only the manifest of the App asks for the permission `deployments: read` and the
  event `deployment_status` (`internal/github/manifest.go:41-45`). The App also has `actions: read`, which
  `GET /repos/{owner}/{repo}/environments` needs (GitHub docs, "Permissions required for GitHub Apps").
- `github.Client` (`internal/github/client.go`) reads one repository. A read with the answer before goes through
  `getIfChanged` (`client.go:521-539`): a 304 gives `ErrNotChanged`, and each read gives the ETag of its answer. A read
  with no ETag asks with none, as the first pass of the poll does. `explain` (`client.go:541-567`) maps a 404 to
  `ErrNotFound`, a 401 to `ErrTokenRefused`, a 403 to `ErrForbidden`, and a used-up limit to a `RateLimitRefusal`.
- go-github v93 has `Repositories.ListEnvironments`, `ListDeployments` with `DeploymentsListOptions.Environment`, and
  `ListDeploymentStatuses`. GitHub lists deployments and their statuses newest first.
- The client tests serve an answer from a file of `internal/github/testdata` with `fakeGitHub.answer`, and an inline
  value with `answerJSON` (`internal/github/client_test.go:2175-2203`).
- `store.Store` (`internal/store/store.go`) keeps the rows of the backfill. `writeLocked` (`store.go:1078-1096`) takes
  the write lock first. `version` is 3 (`store.go:26`), and a store of an older version drops the tables of
  `backfillTables` and creates them again (`store.go:1185-1209`), so every repository gets a new backfill
  (`tasks/learnings.md`, "A store over modernc.org/sqlite is not low certainty by itself"). The rows of a repository go
  with it through `ON DELETE CASCADE`. The store gives pipeline values (`pipeline.Commit`, `pipeline.Run`,
  `pipeline.PullRequest`). `Store.Commit` reads one commit of a repository, also a head commit of a pull request
  (`store.go:640-657`).
- `internal/pipeline` holds the rules over plain values, with no I/O: `PullRequestOf` (`pull_request.go:15-22`),
  `Pushes` (`push.go:15-94`), and `Run.State` with `State` (`run.go:50-53`, `state.go:3-36`). `Commit.ShortSHA` gives the
  first 7 characters (`commit.go:13-15`).
- The backfiller (`internal/server/backfiller.go:110-220`) reads the commits, the runs and the pull requests of a
  repository one request at a time, keeps each part, and marks the repository backfilled at the end. A refusal stops the
  backfill and logs it (`backfiller.go:94-108`). The backfill sends no update to the open pages.
- `commitsView` (`internal/server/commits_view.go:55-140`) is the pattern of a page of a repository: `viewers.headerOf`,
  `listOrAskToSignIn` and `repositoryList.namedBy` give the repository of the request in both modes, `render` sets
  `commitsPolicy`, and `commitAddressOf` and `pathOf` build the addresses (`commits_view.go:241-257`). The page of a
  commit opens each commit that `Store.Commit` finds, and answers 404 for any other (`commits_view.go:201-208`). The
  template (`internal/server/templates/commits.html:92-106`) holds `#token-problem` and the `#follow` element, which
  fetches the shown page on each update and swaps its parts. `Server.handleViews` (`internal/server/server.go:297-305`)
  routes the views. `ServeHTTP` sets `Cache-Control: no-store` on each page with a sign-in and in the local mode.
- The fake GitHub of the server tests (`internal/server/setup_test.go:928-1290`) answers 404 to each request that a test
  does not name. `fakeGitHub.answer(request, status, body)` serves any answer, so the tests of this change can name the
  new reads with no new helper of the fake. The serve tests of `internal/cli` and the poll tests also answer 404 to a
  read that they do not name.
- In the local mode a test sends its request to `http://127.0.0.1:8080` (`atLoopback`,
  `tasks/learnings.md`, "A test of the local mode of internal/server sends its request to http://127.0.0.1:8080").
- Words: a deployment is the record that GitHub keeps of one deploy; the live deployment of an environment is its newest
  deployment with the status `success`, and its commit is the live commit; the newer deployment is the newest deployment
  after it. The status of a deployment is the state of its newest deployment status, as GitHub gives it;
  `pipeline.State` stays the word for the state that the board shows.

## Tasks

### Task 1: Find the live deployment and the newer deployment of each environment from its deployments

**Behavior:** `pipeline.Environments` takes the deployments of one repository and gives one `pipeline.Environment` for
each environment that a deployment names, with its live deployment and its newer deployment. `pipeline.Deployment` gives
its state from its status, and the commit that it deployed.

**Acceptance Criteria:**
- [x] The live deployment of an environment is its newest deployment, by deployment ID, whose status is `success`, also
  when older deployments of the environment keep the status `success`, as GitHub does for a production environment.
- [x] A deployment whose status is `inactive`, or that has no status, is never the live deployment.
- [x] The newer deployment is the newest deployment of the environment after the live deployment, or the newest
  deployment when the environment has no live deployment. The environment holds it only when its state is in progress
  or failed. A newest deployment with the status `inactive` or with no status gives no newer deployment.
- [x] The state of a deployment is `pipeline.Success` for `success`, `pipeline.InProgress` for `in_progress`,
  `pipeline.Queued` for `queued`, `pending` and `waiting`, and `pipeline.Failure` for `failure` and `error`. Any other
  status gives no state.
- [x] Two deployments with the same creation time come in the order of their IDs.
- [x] The environments come sorted by name with no regard to case. A deployment of each environment counts only for its
  own environment.
- [x] The commit of a deployment is a `pipeline.Commit` with the SHA of the deployment and the subject that the store
  gave, so its short SHA is the short SHA of a commit.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — new: `Deployment`
- `internal/pipeline/deployment_test.go` — new: `TestDeployment`
- `internal/pipeline/environment.go` — new: `Environment` and `Environments`
- `internal/pipeline/environment_test.go` — new: `TestEnvironment`

**Patterns to Follow:**
- `internal/pipeline/pull_request.go:1-22`
- `internal/pipeline/run.go:16-53`
- `internal/pipeline/state.go:1-36`
- `internal/pipeline/commit.go:1-15`
- `internal/pipeline/pull_request_test.go:12-66`

**Testable:** Yes

**Certainty:** high — the rules of `internal/pipeline` over plain values (`pull_request.go:15-22`, `run.go:50-53`,
`state.go:14-36`) are the pattern, and this rule takes plain values too.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/pipeline/` passes.

**Depends on:** None

### Task 2: Read the environments, the deployments and the newest status of a deployment from GitHub

**Behavior:** `github.Client` reads the names of the environments of its repository, one page of the 100 newest
deployments of the repository or of one environment, and the newest status of one deployment. Each refusal that a
caller branches on has its sentinel.

**Acceptance Criteria:**
- [x] `Client.Environments` gives the name of each environment that GitHub lists for the repository, over every page of
  100. A 404 gives no environment and no error, because GitHub can answer 404 for a repository whose plan has no
  environments. A 403 gives an error with `ErrForbidden`.
- [x] `Client.DeploymentsIfChanged` gives the 100 newest deployments of the repository, or of one environment when the
  call names one, newest first, with the ETag of the answer. With the ETag of the answer before, a 304 gives
  `ErrNotChanged` and no deployment. A 404 gives no deployment and no error. A 403 gives an error with `ErrForbidden`.
- [x] Each deployment holds its ID, environment, SHA, creation time and ref. A ref that starts with `refs/heads/` holds
  the branch name with no `refs/heads/`. Any other ref, for example a tag, stays as GitHub gives it.
- [x] `Client.DeploymentStatusIfChanged` gives the deployment with the newest status that GitHub lists for it: its
  state, its ID and its creation time, with the ETag of the answer. It asks GitHub for one status. A deployment with no
  status gives found = false. A 304 gives `ErrNotChanged`. A 404 gives an error with `ErrNotFound`.
- [x] Each read goes through `explain`, so a used-up rate limit gives a `RateLimitRefusal`, and a 401 gives
  `ErrTokenRefused`.

**Affected Files/Modules:**
- `internal/github/client.go` — `Environments`, `DeploymentsIfChanged`, `DeploymentStatusIfChanged`
- `internal/github/client_test.go` — the groups `environments`, `deployments if changed` and `deployment status if
  changed`, with inline answers

**Patterns to Follow:**
- `internal/github/client.go:169-183`
- `internal/github/client.go:521-567`
- `internal/github/client_test.go:1619-1650`
- `internal/github/client_test.go:2175-2203`
- `tasks/learnings.md`, "Plan a read of github.Client and its errors as one task"

**Testable:** Yes

**Certainty:** medium — `OpenPullRequestsIfChanged` (`client.go:169-183`) reads one page with the answer before; the
variation is a read of one status for each deployment, and a 404 that gives no deployment rather than an error.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/` passes.

**Depends on:** Task 1

### Task 3: Keep the deployments of each repository in the store

**Behavior:** The store has the table `deployments`. It keeps each deployment of a repository that it holds, with its
newest status, and gives the deployments of a repository newest first, each with the subject of its commit when the
store holds the commit. The tables of the store get version 4.

**Acceptance Criteria:**
- [x] `Store.KeepDeployments` keeps each deployment that it gets, for a repository that the store holds. For a
  repository that the store does not hold, it keeps nothing and gives no error. The check of the repository is inside
  the write lock of the keep.
- [x] A deployment that the store holds takes the status of the keep only when the ID of that status is greater than the
  ID of the held status, or when the store held no status. An older status, or the same status again, changes nothing.
- [x] After each keep, the store holds at most the 100 newest deployments of each environment of the keep, by ID.
- [x] `Store.Deployments` gives the deployments of a repository, newest first by ID, each with its status. A deployment
  whose commit the store holds, as a commit of the default branch or as the head commit of a pull request, gives the
  subject of that commit, and any other gives no subject.
- [x] A repository that leaves the store takes its deployments with it.
- [x] A store of version 3 or older opens with no deployment, keeps its installations, repositories and deliveries, and
  gives every repository to backfill, because `deployments` is one of the tables that the backfill fills. A store of a
  newer version stops the open as before.
- [x] A store error of each method gives an error that names the repository.

**Affected Files/Modules:**
- `internal/store/store.go` — the table `deployments`, `version` 4, `KeepDeployments`, `Deployments`
- `internal/store/store_test.go` — the version group of `open`, and the groups `keep deployments` and `deployments`

**Patterns to Follow:**
- `internal/store/store.go:26-116`
- `internal/store/store.go:549-588`
- `internal/store/store.go:640-657`
- `internal/store/store.go:833-860`
- `internal/store/store.go:1078-1096`
- `internal/store/store.go:1185-1209`
- `internal/store/store_test.go:54-146`
- `internal/store/store_test.go:2458-2712`
- `tasks/learnings.md`, "A store transaction that reads before it writes ignores busy_timeout"
- `tasks/learnings.md`, "Make the store fail in a test with a SQLite trigger or a renamed table"

**Testable:** Yes

**Certainty:** medium — `KeepOpenPullRequest` in `writeLocked` and the version step (`store.go:549-588`,
`store.go:1078-1209`) are the pattern; the variation is a keep that takes a status only by the order of its ID and trims
each environment to its 100 newest deployments in the same transaction.

**Blast radius:** high — a version step of the tables: at its first start, each board drops and refills the tables of
the backfill, and backfills every repository again.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/` passes.

**Depends on:** Task 1

### Task 4: Backfill the deployments of each repository

**Behavior:** After the pull requests, the backfill reads the deployments of the repository and the newest status of
each that it needs, and the store keeps them.

**Acceptance Criteria:**
- [x] The backfill takes the environments that `Client.Environments` names and the environments that the 100 newest
  deployments of the repository name. For each environment, it reads the 100 newest deployments of that environment.
- [x] For each environment, the backfill reads the newest status of its deployments, newest first, until it reads a
  deployment with the status `success`, and reads at most 10 deployments. The store keeps each deployment that the
  backfill read a status of, and each deployment with no status among them.
- [x] An environment with no `success` among its 10 newest deployments has no live deployment.
- [x] A deployment whose statuses GitHub answers with 404 is not kept, and the backfill goes on.
- [x] A 403 of the read of the environments gives no environment from that list: the backfill takes the environments
  from the deployments alone, and logs a warning that names the repository and the cause. A 403 of a read of the
  deployments ends the part of the deployments with a warning that names the repository and the cause, and the backfill
  finishes. A 404 of the environments or of the deployments of the repository gives no deployment, and the backfill
  finishes with no warning.
- [x] Each other refusal of these reads, for example a rate limit, stops the backfill as it stops for a refusal of a
  commit, and the backfill starts again within an hour.
- [x] The line of a backfill that finished, and of one that stopped, names the number of deployments that the store
  kept, counted once each, after the keep.
- [x] In the local mode, the reads go through the stop at one half of the rate limit of the token, as the other reads
  of the backfill do.

**Affected Files/Modules:**
- `internal/server/backfiller.go` — the reads of the deployments, and the count in the log lines
- `internal/server/backfiller_test.go` — the deployments of the backfill, with the answers of the fake built through
  `fakeGitHub.answer`

**Patterns to Follow:**
- `internal/server/backfiller.go:94-220`
- `internal/server/backfiller.go:268-272`
- `internal/server/backfiller_test.go:35-200`
- `internal/server/backfiller_test.go:1115-1141`
- `tasks/learnings.md`, "The counts of a backfill log line count each kept row once, after the keep"
- `tasks/learnings.md`, "A test of internal/server runs the board in testing/synctest, on an in-memory listener"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `backfiller.keep` reads and keeps the open and merged pull requests after the commits
(`backfiller.go:110-220`); the variation is a number of reads that the statuses decide, and a 403 that ends only the part
of the deployments.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/poll/ ./internal/cli/` passes.

**Depends on:** Task 2, Task 3

### Task 5: Show the live deployment of each environment on the environments page of a repository

**Behavior:** The page `/repositories/{owner}/{name}/environments` lists each environment of the repository with the
short SHA of its live commit, its subject when the store holds the commit, the time of the deploy, and its newer deploy.
It follows the updates of its repository, as the page of a repository does.

**Acceptance Criteria:**
- [x] With a public address, only a signed-in viewer whose list holds the repository opens the page. A request with no
  sign-in goes to the sign-in, and any other viewer gets 404 with no data of the repository, as for the page of the
  repository. In the local mode, each request at the loopback address opens the page of a repository that the start
  names.
- [x] Each row names an environment, in the order of `pipeline.Environments`.
- [x] A row with a live deployment shows the short SHA of the live commit, its subject when the store holds the commit,
  and the time of the deploy: the time of its status `success`, in UTC, in the form of the times of the page of a
  repository.
- [x] A row with no live deployment says "No successful deploy found".
- [x] A row with a newer deployment shows "In progress" for the states queued and in progress, and "Failed" for the
  state failure, each with the short SHA of that deployment.
- [x] Each short SHA, of a live commit or of a newer deployment, links to the page of that commit on the board when the
  store holds the commit. Else it links to the commit on GitHub, on github.com or on the host of the local mode.
- [x] A repository with no deployment in the store shows that the board holds no deployment of it. A store error gives
  500 with a message, and a log line that names the repository.
- [x] The page links to the page of its repository and to the list of repositories.
- [x] The page follows the stream of updates of its repository. On each update it fetches its own path, and swaps the
  message of a problem with the token of `gh`, the table of the environments and the follow element, which the fetched
  page holds once each. It loads the scripts of the board with `commitsPolicy`.

**Affected Files/Modules:**
- `internal/server/environments_view.go` — new: `environmentsView` and the types of its rows
- `internal/server/templates/environments.html` — new: the page
- `internal/server/environments_view_test.go` — new: `TestEnvironmentsView`, with a board with a GitHub App and a board
  of the local mode
- `internal/server/server.go` — the route in `handleViews`

**Patterns to Follow:**
- `internal/server/commits_view.go:44-140`
- `internal/server/commits_view.go:241-270`
- `internal/server/templates/commits.html:1-106`
- `internal/server/server.go:297-305`
- `internal/server/commits_view_test.go:39-249`
- `internal/server/commits_view_test.go:1742-1800`
- `internal/server/commits_view_test.go:1913-1960`
- `internal/server/local_viewer_test.go:63-114`
- `tasks/learnings.md`, "Plan the template data types of a page of internal/server in its design"
- `tasks/learnings.md`, "In internal/server, board names the whole server, and a type for one screen is a view"

**Testable:** Yes

**Certainty:** medium — `commitsView` (`commits_view.go:44-140`) is a page of a repository that follows its updates in
both modes; the variation is a page with no selected commit, whose rows link to the board or to GitHub by what the store
holds.

**Blast radius:** high — a new route that shows the data of a private repository; a wrong rule of the viewer shows it to
a viewer who cannot read the repository.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/cli/` passes. A look at the page in
headless Chrome, at a width of 540 and of 1280, as `tasks/learnings.md` tells in "Look at a page of internal/server with
a dump test and headless Chrome".

**Depends on:** Task 1, Task 3

### Task 6: Document the environments page, the deployments in the store and their backfill

**Behavior:** `docs/server.md` tells an operator what the environments page shows, what the store keeps of a
deployment, what the backfill reads and what it costs.

**Acceptance Criteria:**
- [ ] A section tells the page `/repositories/{owner}/{name}/environments`: who can open it, each part of a row, the
  rule of the live deployment and of the newer deployment, the subject and the links by what the store holds, and the
  message of a repository with no deployment. It says that the page shows what the backfill read.
- [ ] "The Store" lists the table `deployments` and its columns, and tells that the tables of version 4 rebuild the
  tables of the backfill of an older store, so each repository gets a new backfill at the first start.
- [ ] "The Backfill" tells the reads of the deployments, the bound of 10 statuses for each environment, the 100 newest
  deployments that the store keeps of each environment, the end of the part of the deployments after a 403, and the
  count of deployments in its log lines.
- [ ] "The Calls to GitHub" gives the calls of the deployments in a backfill, with an example.
- [ ] No sentence of `docs/server.md` says any more that no page of the board shows the deployments. A search of the
  file for `deploy` finds no statement that this change made false.

**Affected Files/Modules:**
- `docs/server.md` — the environments page, "The Store", "The Backfill", "The Calls to GitHub", "The Poll of the
  Repositories"

**Patterns to Follow:**
- `docs/server.md:713-780`
- `docs/server.md:471-525`
- `docs/server.md:1507-1660`
- `tasks/learnings.md`, "A poll-mode change makes statements of docs/server.md false that were true only with webhooks"

**Testable:** No

**Certainty:** high — the sections of `docs/server.md` (`docs/server.md:713-780`, `:1592-1660`) tell each page and each
cost in the same way.

**Blast radius:** low

**Verification:** Read the changed sections against the code of Tasks 2 to 5.

**Depends on:** Task 4, Task 5

## Summary

- 6 tasks. The rule comes first (Task 1), because the store, the reads and the page give and take its values. The reads
  (Task 2) and the store (Task 3) depend only on it. The backfill (Task 4) joins them. The page (Task 5) reads the store
  and can be built after Task 3, with rows that its tests keep. The documentation comes last.
- Story criteria covered: the environments page and the short SHA, the time and, for a commit that the store holds, the
  subject of each live commit (Tasks 1, 3, 4, 5); the newer deploy in progress or failed (Tasks 1, 5); and the link of a
  live commit that the store holds to the commits view (Task 5).
- Deferred: the commit, the runs, the branch and the commits behind of every live commit; the change of a row with no
  reload; and the marks of the live commits in the commit list.
