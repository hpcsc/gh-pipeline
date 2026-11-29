## Contents
1. Task 1: Read the branches of the runs that GitHub created since a time
2. Task 2: Keep the branches of a repository in the store at version 8
3. Task 3: Keep the default branch and the branches of the runs of the last 30 days in the backfill
4. Task 4: Show the branch selector on the page of a repository and of a commit
5. Task 5: Tell in docs/server.md how the branch selector lists the branches

## Story Reference

From US-018, "Choose the branch on the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-018`).

The page of a repository and the page of a commit show a branch selector. The selector lists the default branch first.
Then it lists each branch that a run of a push or a manual run (`workflow_dispatch`) names, when GitHub created that run
in the last 30 days, the branch with the newest run first. The address of the page names the shown branch, so a link
opens the same branch. The open pull requests stay under the list for every branch. The backfill of a repository keeps
the name of its default branch and the branches of the runs of the last 30 days. The store keeps them in the tables of
version 8, which also hold the commits of each branch that the board backfills.

Story acceptance criteria that this change covers:
- A branch selector lists the default branch first. Then it lists each branch with a run in the last 30 days, the
  branch with the newest run first.
- The address of the page names the branch, so a link opens the same branch.
- The open pull requests stay in the list for every branch.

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
- The list of a branch other than the default branch shows no push: no read of the board keeps a commit as a commit of
  another branch, and the page says that the board holds no commit of that branch yet.
- The selector learns of a branch only from the backfill of its repository. A run that a delivery or a pass of the poll
  gives after the backfill adds no branch.
- Only a run of the event `push` or `workflow_dispatch` names a branch. A run of `pull_request`, `pull_request_target`,
  `merge_group`, `workflow_run`, `schedule` or any other event names none.
- The board reads no list of the branches of GitHub. A branch with no such run in the last 30 days is not in the
  selector, also when GitHub holds it.
- A run of a push of a tag names the tag as its branch, because GitHub gives the name of the tag as its head branch.
  The selector then lists the tag.
- A re-run keeps the time that GitHub created its first attempt, so a re-run does not move its branch up.
- The selector of an open page does not change with an update. A new branch shows at the next load of the page.
- Only the page of a repository and the page of a commit take a branch. The list of repositories, the environments page
  and the links of the graph name no branch.
- The page reads nothing from GitHub for the selector.
- The table of the commits of a branch, and the columns of the backfill of a branch, stay empty: no write of this change
  fills them.

**Deferred:**
- The pushes of a branch other than the default branch in its list.
- A branch that a run names after the backfill of its repository.

## Codebase Context

- Checked on `main` at cb0855c, where the store is at version 6. The criteria say version 8, because `main` is expected
  to hold version 7, with the run name of a run, when this change starts. Read `version` in
  `internal/store/store.go` at the start: when `main` holds another version, take the next number, and change the
  criteria and the docs to match.
- `internal/github/client.go`: `Commits` (`:96-114`) reads the commits of a branch; `Runs` (`:287-313`) reads the runs
  of a SHA with `ListRepositoryWorkflowRunsIter`; `oldestRunsSince` (`:620-649`) reads a list of runs with the filter
  `created`, and knows that GitHub gives empty pages after the first 1,000 runs of a filtered list (learning "GitHub
  answers of runs, compare and check suites, checked live"); `Environments` (`:472-487`) gives no item for an answer of
  404. `explain` (`:687-713`) maps each refusal, and a rate limit gives `RateLimitRefusal`. go-github v93 gives
  `WorkflowRun.GetHeadBranch` and `ListWorkflowRunsOptions.Event` and `.Created`.
- The fixtures of runs hold `head_branch` and `event` (`internal/github/testdata/runs_of_the_repository.json`,
  `runs_of_trunk_1000_page_*.json`). A run of a push of a tag has the name of the tag as its head branch.
- `internal/store/store.go`: `version` (`:26`), `backfillTables` (`:34`), `schema` (`:36-142`), and
  `rebuildOlderTablesIn` (`:1452-1476`), which drops and creates the tables of `backfillTables` for a store of an earlier
  version. Commit 8713616 moved the store from version 5 to 6; its tests are `internal/store/store_test.go:206-229` and
  `:280-298`; the first-open test lists the tables (`:38-54`). `Commits` (`:641-668`) gives commits newest first;
  `KeepDeployedCommit` (`:945-960`) keeps only for a row that the store holds; `writeLocked` (`:1326-1344`) takes the
  write lock first.
- `internal/server/backfiller.go`: `keep` (`:118-252`) reads the default branch (`:125`), the 50 commits, the pull
  requests, the deployments (`keepDeployments`, `:254-305`, with a 404 that gives none, a 403 that it logs, and a bound
  that it logs at `:282-285`), the deploy jobs and the live commits, and then marks the repository backfilled
  (`:251`). `backfill` (`:102-116`) logs a stop and a finish.
- `internal/server/commits_view.go`: `show` (`:55-149`) builds the page of a repository and of a commit; `pushesOf`
  (`:151-164`) reads the commits of the default branch; `openPullRequestRowsOf` (`:205-222`); `commitAddressOf`,
  `pathOf` and `addressOf` (`:264-274`) build the addresses. `ShownPath` (`:134-137`) is the address that the page
  fetches on each update. `internal/server/templates/commits.html:107-128` holds the follow element, the heading
  "Pushes to the default branch" (`:111`) and the open pull requests. The zoom is a control with no script, outside the
  parts that an update swaps (`commits.html:41-54`, `:141-142`).
- `internal/server/setup_test.go:1014-1110` holds the answers of the fake GitHub for the reads of the backfill, as
  methods of `fakeGitHub` (learning "A helper of the fake GitHub of internal/server is a method in setup_test.go"). The
  fake answers 404 to a request that no test answers (`:1252-1305`), so a backfill test that does not answer the new
  read gets a 404.
- From `tasks/learnings.md`: a test of `internal/server` runs the board in `testing/synctest`, and the fake clock starts
  at 2000-01-01 (`fakeClockStart`); a test of `internal/store` makes the store fail with a trigger; plan the template
  data types with their exported fields; test a control with no script through its ids, its wrapper and its rule; a
  backfill read for each item of a GitHub list needs a bound and an order; run the suite through
  `mise exec -- task test:unit`; each test file has the `unit` build tag.
- Words: the branch selector is the control; the shown branch is the branch whose list the page shows ("selected" is
  the word of the selected commit); `NewestRunAt` is the time that GitHub created the newest run of a branch.

## Tasks

### Task 1: Read the branches of the runs that GitHub created since a time

**Behavior:** `github.Client` reads the runs of the events `push` and `workflow_dispatch` that GitHub created since a
time, and gives each branch that those runs name, with the time of its newest run, newest first. `pipeline.Branch`
holds the name of a branch and the time of its newest run.

**Acceptance Criteria:**
- [x] `Client.BranchesOfRunsSince` reads the runs of the event `push`, and then the runs of the event
  `workflow_dispatch`, each with the filter `created` from the given time and 100 runs in each page.
- [x] It gives each head branch of those runs once, with the newest time that GitHub created a run of it, newest
  first; two branches with the same time come in the order of their names.
- [x] A run whose event is neither `push` nor `workflow_dispatch`, and a run with no head branch, name no branch.
- [x] It reads at most 10 pages of each event, the 1,000 runs that GitHub gives for a filtered list, and says whether
  a list of an event gave 1,000 runs.
- [x] An answer of 404 gives no branch and no error. A 401, a 403 and any other refusal give the errors of `explain`,
  and a used-up rate limit gives the refusal of the rate limit.

**Affected Files/Modules:**
- `internal/pipeline/branch.go` — new: the type `Branch`.
- `internal/github/client.go` — the read `BranchesOfRunsSince` and the rule of the branch that a run names.
- `internal/github/client_test.go` — the read, its bound and its refusals.
- `internal/github/testdata/` — a new fixture of a page of runs of pushes and manual runs on more than one branch, with a
  run of another event.

**Patterns to Follow:**
- `internal/github/client.go:620-649`
- `internal/github/client.go:472-487`
- `internal/github/client.go:287-313`
- `internal/github/client_test.go:1161-1221`
- `internal/github/client_test.go:2283-2320`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:620-649` reads a list of runs with the filter `created` and the bound
of 1,000 runs; the variation is two lists by event that give one value for each branch.

**Blast radius:** low — a read of GitHub that no caller uses yet.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the branches of a repository in the store at version 8

**Behavior:** The store keeps the name of the default branch of a repository and each branch that a run names, with the
time of its newest run. It gives the default branch, and the branches with a run since a time. The tables of version 8
are the first with the branches of a repository and with the commits of a branch, so a store of an earlier version
drops and creates the tables of the backfill on its first open, and every repository backfills again.

**Acceptance Criteria:**
- [x] `KeepDefaultBranch` keeps the name of the default branch of a repository, and a later keep replaces it.
- [x] `KeepBranches` keeps each branch with the later of the time that the store holds and the given time, so the keep
  of an older run does not move a branch down.
- [x] A keep for a repository that the store does not hold keeps nothing and gives no error.
- [x] `DefaultBranch` gives the name, and found = false for a repository with no default branch in the store.
- [x] `BranchesWithRunsSince` gives the branches whose newest run is at or after the given time, the newest run first,
  two of the same time in the order of their names, at most the count asked, and leaves out the default branch.
- [x] A repository that leaves the store takes its branches with it.
- [x] The first open creates the table `branches`, keyed by the repository and the name, and the table
  `branch_commits`, keyed by the repository, the branch and the SHA. A row of `branch_commits` goes with its commit and
  with its branch. `branches` has two times of the backfill of a branch, when a viewer asked for it and when it
  finished, empty for each branch that this change keeps.
- [x] A store of version 7 opens with no commit, run, job, workflow file, pull request, deployment, branch or backfill,
  its installations, repositories and deliveries as they were, every repository to backfill, and version 8. A store of
  version 8 keeps its branches at open.
- [x] A store whose version is above 8 is refused with a message that names the file and its version, and the open
  changes nothing in it.
- [x] A store that refuses a write of a branch, which a test makes with a trigger, gives an error that names the
  repository.

**Affected Files/Modules:**
- `internal/store/store.go` — the tables `branches` and `branch_commits`, the version of the tables, and the keeps and
  reads of the branches.
- `internal/store/store_test.go` — the keeps, the reads, the first open and the tests of the versions.

**Patterns to Follow:**
- `internal/store/store.go:34-142`
- `internal/store/store.go:1452-1476`
- `internal/store/store.go:641-668`
- `internal/store/store.go:945-960`
- `internal/store/store.go:1326-1344`
- `internal/store/store_test.go:38-54`
- `internal/store/store_test.go:206-229`
- `internal/store/store_test.go:280-298`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — commit 8713616 moved the store from version 5 to 6, with the rebuild test at
`internal/store/store_test.go:206-229`, and the tables follow `internal/store/store.go:36-142`.

**Blast radius:** high — a schema migration: the first start of each board on version 8 drops and creates the tables of
the backfill and backfills every repository again, at the cost of calls to GitHub, and a server of version 7 then refuses
the store.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Keep the default branch and the branches of the runs of the last 30 days in the backfill

**Behavior:** The backfill of a repository keeps the name of its default branch, and at its end reads the branches of
the runs of pushes and of manual runs that GitHub created in the last 30 days, and keeps them.

**Acceptance Criteria:**
- [x] The backfill keeps the name of the default branch that it reads before it reads the commits, so a backfill that
  stops later keeps it.
- [x] After the live commits, before the backfill marks the repository backfilled, it reads the branches of the runs
  that GitHub created in the 30 days before the read, and the store keeps them. The 30 days hold also when the days to
  keep runs are fewer than 30.
- [x] A 404 of that read gives no branch, and the backfill finishes with no warning.
- [x] Any other refusal of that read, and in the local mode the stop at one half of the rate limit of the token, stops
  the backfill as a refusal of another read does: the log names the repository and the cause, and the backfill starts
  again within an hour.
- [x] When a list of an event gives 1,000 runs, the log warns once for the backfill, names the repository and the
  event, and says that the selector can leave out a branch whose runs are all older than those runs.
- [x] A repository that leaves the store during the backfill keeps no branch, and the log says that the backfill ended.
- [x] Each test runs the board in `testing/synctest`, with the times of its runs from the fake clock.

**Affected Files/Modules:**
- `internal/server/backfiller.go` — the keep of the default branch and the read of the branches of the runs.
- `internal/server/backfiller_test.go` — the keeps, the 404, the refusals, the bound and its log line.
- `internal/server/setup_test.go` — a method of `fakeGitHub` that answers the runs of an event since a time.

**Patterns to Follow:**
- `internal/server/backfiller.go:118-158`
- `internal/server/backfiller.go:254-305`
- `internal/server/backfiller_test.go:572-615`
- `internal/server/backfiller_test.go:1090-1135`
- `internal/server/setup_test.go:1014-1020`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/backfiller.go:254-305` reads a GitHub list with a 404 that gives none and a
bound that it logs, and `:125` already reads the default branch.

**Blast radius:** low — two more reads of GitHub in each backfill, which the stop at one half of the rate limit of the
local mode also holds.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Show the branch selector on the page of a repository and of a commit

**Behavior:** The page of a repository and the page of a commit show a branch selector beside the list of pushes. The
address of the page names the shown branch, and each link of the list keeps it. The open pull requests show under the
list for every branch.

**Acceptance Criteria:**
- [ ] The selector names the shown branch and lists the default branch first, then at most 100 branches with a run in
  the 30 days before the page, the newest run first.
- [ ] Each entry is a link to the page of the repository with that branch: the default branch with no branch in the
  address, each other branch with its name in the query `branch`. A name with a slash, a hash, a plus sign, a percent
  sign or an ampersand opens the page of that branch.
- [ ] The page of a repository and the page of a commit with a branch in the address show that branch: the selector
  marks its entry, and the heading of the list reads "Pushes to " and the name. With no branch in the address, or with
  the name of the default branch, the page shows the default branch.
- [ ] A name that is neither the default branch nor a branch of the selector, also a name of the selector in another
  case, gets the answer 404 with no data of the repository.
- [ ] The list of a branch other than the default branch shows no push, and says that the board holds no commit of this
  branch yet. The page of the repository with that branch selects no commit.
- [ ] The open pull requests show under the list for every branch, and each row of a pull request links to the page of
  its head commit with the shown branch in the address.
- [ ] On each update, the page of a repository fetches its address with the branch, and the page of a commit fetches
  the page of that commit with the branch, so an update keeps the shown branch.
- [ ] The selector needs no script, and stands outside the parts that an update swaps, so an open selector stays open.
- [ ] A repository whose store holds no default branch yet shows no selector, and its list keeps the heading "Pushes to
  the default branch".
- [ ] A long name wraps inside the selector, and the page does not get wider.
- [ ] The page reads nothing from GitHub for the selector, with a public address and in the local mode.
- [ ] The template data of the page names the selector and its entries with the exported fields that the planned design
  lists.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the shown branch of the address, the entries of the selector, and the branch in
  the addresses of the page.
- `internal/server/templates/commits.html` — the selector, the heading of the list, and the note of a branch with no
  commit.
- `internal/server/commits_view_test.go` — the selector, the addresses, the 404, the open pull requests and the fetch of
  an update.

**Patterns to Follow:**
- `internal/server/commits_view.go:55-149`
- `internal/server/commits_view.go:264-274`
- `internal/server/templates/commits.html:107-128`
- `internal/server/commits_view_test.go:697-725`
- `internal/server/commits_view_test.go:1804-1843`
- `internal/server/commits_view_test.go:1944-2008`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/server/commits_view.go:55-149` builds the list and the addresses of the page, and the
zoom at `internal/server/templates/commits.html:142` is a control with no script; the variation is a page that takes a
value from its query and keeps it in each link and in the fetch of each update.

**Blast radius:** low — a page that reads the store, behind the same sign-in and the same list of the viewer.

**Verification:** `mise exec -- task test:unit` passes, and a headless Chrome look at the page at a narrow width shows
the selector open and closed.

**Depends on:** Task 2

### Task 5: Tell in docs/server.md how the branch selector lists the branches

**Behavior:** `docs/server.md` tells what the selector lists and in which order, how the address names the branch, what
the backfill reads for the selector and what it costs, and the tables of version 8.

**Acceptance Criteria:**
- [ ] "The Page of a Repository" tells the selector: the default branch first, the branches of the runs of pushes and
  manual runs of the last 30 days, the newest run first, at most 100, the query `branch` of the address, the answer 404,
  the list of another branch with no push, the open pull requests on every branch, and that the selector of an open
  page changes only at a load. It names the limits: a branch that a run names after the backfill is not listed, a re-run
  does not move its branch, and a tag whose push started a run is listed.
- [ ] "Updates With No Reload" says that the fetch of an update keeps the branch of the address.
- [ ] "The Store" lists `branches` and `branch_commits` in the table of tables, with each column, says that a repository
  that leaves the store takes its branches with it, and says that the tables of version 8 are the first with the
  branches, so the first start of a server with version 8 on a store of version 7 or older backfills each repository
  again.
- [ ] "The Backfill" tells the keep of the default branch and the read of the branches, its 404, its bound of 1,000 runs
  of each event and the log line of the bound. "The Calls to GitHub" gives its calls: 2, and at most 20, and the example
  sums count them.
- [ ] Each sentence that names a version of the tables or the first start on an earlier version stays true.
- [ ] Each list of `docs/server.md` of what a repository takes with it when it leaves the store names the branches
  (learning "A new page or table of the board makes the lists of docs/server.md short").

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository", "Updates With No Reload", "The Store", "The Backfill" and "The Calls to
  GitHub".

**Patterns to Follow:**
- `docs/server.md:475-572`
- `docs/server.md:772-849`
- `docs/server.md:1944-1971`
- `docs/server.md:2050-2099`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:557-572` gives each version of the tables, and `:1944-1971` tells a bounded read of
the backfill with its log line.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/store/store.go`, `internal/server/backfiller.go` and
`internal/server/commits_view.go`.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks.
- Order: the read of GitHub first (task 1), because the store keeps the value that it gives; then the store at version 8
  (task 2); then the backfill that fills the store (task 3) and the page that reads it (task 4), which both need only
  the store; then the docs (task 5).
- Story acceptance criteria covered: the selector and its order (tasks 1 to 4), the address that names the branch
  (task 4), and the open pull requests on every branch (task 4).
- The list of the pushes of another branch and the branches of later runs are deferred, as the Boundaries say.
