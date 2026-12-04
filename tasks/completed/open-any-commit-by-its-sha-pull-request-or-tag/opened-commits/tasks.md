## Contents
1. Task 1: Keep the commits that viewers open in the store, at most 100 for each repository
2. Task 2: Keep a found commit that the store does not hold, and show a note on its page until its runs come
3. Task 3: Read the runs of each opened commit that waits for its backfill, and show them with no reload
4. Task 4: Tell in docs/server.md and docs/design.md how the board keeps and reads an opened commit

## Story Reference

From US-022, "Open any commit by its SHA, pull request or tag", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-022`).

The box of the page of a repository finds a commit by its SHA, a short SHA, a pull request number or a tag, and opens
its page. A commit that the store does not hold, for example a commit older than the 50 newest of its branch or a commit
of a branch that the board does not list, must open too. The board keeps the commit that the find read as an opened
commit, and opens its page, which shows a note in place of its runs. The backfiller then reads the runs of the commit
and their workflow files from GitHub, as it reads the commits of a branch, and the end of the read sends an update, so
the page shows the pipeline with no reload. After that, the runs of the commit change on its page as the runs of any
commit that the store holds. The store keeps at most 100 opened commits for each repository.

Story acceptance criteria that this change covers:
- A commit that the store does not hold opens too. The board reads the commit and its runs from GitHub, and the page
  shows a note until the read ends.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run, and no approval of a deploy.
  - A board for a team that reads with the token of one person. A board that more than one person uses needs the
    GitHub App.
  - Logs. The board and the CLI link to GitHub for them. The error annotations of US-025 are not logs.
  - Alerts, and charts of trends over many weeks. US-029 gives numbers to the tools of an operator, and the board
    itself sends no alert.
  - CI systems other than GitHub Actions.
- The find, its kinds of input, its messages, its reads and its stop at one half of the rate limit do not change.
- The backfill of an opened commit reads the runs that GitHub created in the days to keep runs, as each backfill does,
  and the deleter deletes them after those days, as any run. It reads no approval and no error annotation.
- The page of a commit that the store does not hold still answers 404 by its address: only a find keeps an opened
  commit, after GitHub found the commit.
- A find of a commit that the store holds changes nothing in the store, also for an opened commit, whose time of open
  stays.
- An opened commit has no row in the list of pushes or of open pull requests.
- `gh pipeline` does not change.

**Deferred:** None. This change ends where its criterion ends.

## Codebase Context

- When this change starts, the form of the page of a repository finds a commit through `view.Config.FindCommit`, which
  `internal/server/commit_finder.go` gives, and `commitsView.show` answers 303 to the page of the commit that the find
  gives (`internal/view/commits_view.go`). The page of a commit that the store does not hold answers 404 with "The board
  holds no commit with this SHA in this repository." (`internal/view/commits_view.go:195-199`).
- `Store.Commit` gives a `store.HeldCommit` with the flags `OnDefaultBranch` and `OnBackfilledBranch`
  (`internal/store/store.go:1002-1022`, `internal/store/held_commit.go`). `keepCommitOffDefaultBranch` keeps a commit
  with `on_default_branch = 0` and leaves the flag of a held commit (`store.go:503-513`).
- The backfill of a branch is the precedent: the table `branch_commits` holds the commits of a branch
  (`store.go:226-235`); the page marks the branch through `view.Config.MarkBranchToBackfill`
  (`internal/view/commits_view.go:137-143`, `internal/server/backfiller.go:70-76`); `Store.BranchesToBackfill` lists
  the marked branches with their repository as `store.BranchToBackfill` (`store.go:1844-1873`,
  `internal/store/branch_to_backfill.go`); the backfiller reads them before each repository and at the end, each once in
  a pass (`backfiller.go:98-133`), reads the rate limit and stops at one half, reads the runs created in the days to keep
  runs and their workflow files, keeps them, marks the branch, logs, and sends an update (`backfiller.go:135-202`);
  `Store.MarkBranchBackfilled` refuses with `ErrLeftTheStore` when the rows that the backfill kept are gone
  (`store.go:1921-1956`).
- Three removals take a commit off the default branch out of the store: the old head commit of a pull request, the
  unneeded commits, and the commits of trimmed deployments (`store.go:2256-2286`). Each leaves a commit that a pull
  request, a deployment or a branch holds. A removal of commits in a keep removes only the rows that the keep orphans
  (learning "A removal of commits in a keep removes only the rows that the keep orphans").
- The keeper keeps the runs of a commit only when the store holds it (`internal/server/keeper.go:48-54`), with the poll
  and with webhooks, and each writer keeps a run at its newer state (`store.go:662-682`).
- The store is at version 14 (`store.go:26`). A new table is one more version: the server drops and creates the tables
  of `backfillTables` (`store.go:72`, `:2307-2333`) and backfills every repository again. The rebuild test of version 13
  (`internal/store/store_test.go:519-557`) and the refusal of a newer version (`:608-624`) are the tests that move.
- The header of a selected commit shows its stats when it has runs, and "GitHub has no workflow run for this commit."
  when it has none (`internal/view/templates/commits.html:51-61`). The header is the part `commit-header`, which an
  update swaps (`commits.html:20`). The page of a branch that waits for its backfill shows "The board reads the last 50
  commits of this branch from GitHub, and shows them when the read ends." (`commits.html:37`).
- The tests of the backfill of a branch run a board with a GitHub App and of the local mode on a fake GitHub
  (`internal/server/backfiller_test.go:2582-3166`, helpers at `:3168-3200`), in `testing/synctest`.
- Words: an opened commit is a commit that the store holds because a viewer opened it with the form. It is not an open
  pull request. The backfill of an opened commit reads its runs; an opened commit waits for its backfill until then.

## Tasks

### Task 1: Keep the commits that viewers open in the store, at most 100 for each repository

**Behavior:** The store keeps opened commits in a new table at version 15. It keeps a commit as an opened commit that
waits for its backfill, says of a held commit whether it waits for its backfill, lists the opened commits that wait,
and keeps the runs that the backfill of an opened commit read together with the end of that backfill. It keeps at most
100 opened commits for each repository, and no removal of commits takes an opened commit out.

**Acceptance Criteria:**
- [x] The tables are at version 15. A store of version 14 or older opens with no commit, run, job, opened commit or
  backfill, its installations, repositories and deliveries as they were, and every repository to backfill. A server of
  version 15 refuses a store of a newer version.
- [x] `KeepOpenedCommit` of a commit that the store does not hold keeps it off the default branch with its subject,
  author, time and parents, and `Store.Commit` then gives it with `WaitsForBackfill`.
- [x] `KeepOpenedCommit` of a commit that the store holds keeps its flags, its runs and its jobs. A keep of a commit
  that is an opened commit already changes nothing: its time of open and its backfill stay.
- [x] `OpenedCommitsToBackfill` lists each opened commit that waits for its backfill, of every repository, the commit
  opened first first, each with its repository.
- [x] `KeepOpenedCommitRuns` keeps the runs with their jobs and the workflow files, each run at its newer state as
  `KeepRun` keeps it, and the end of the backfill, in one write. After it, `Store.Commit` gives the commit with no
  `WaitsForBackfill`, and `OpenedCommitsToBackfill` leaves it out.
- [x] `KeepOpenedCommitRuns` for an opened commit that the store no longer holds keeps nothing, and gives an error that
  wraps `ErrLeftTheStore`.
- [x] A keep of a 101st opened commit of a repository removes the opened commit that a viewer opened first, and its
  commit, runs and jobs when no push, branch, pull request or deployment holds the commit. The opened commits of another
  repository stay.
- [x] The removal of the old head commit of a pull request, the removal of the unneeded commits and the removal of the
  commits of trimmed deployments leave an opened commit with its runs.
- [x] A repository that leaves the store takes its opened commits.

**Affected Files/Modules:**
- `internal/store/store.go` — the table, the version, the three new methods, the flag in `Commit`, the trim, and the
  clause of the three removals of commits
- `internal/store/store_test.go` — the rebuild test of version 14, the refusal test, and groups `keep opened commit`,
  `opened commits to backfill` and `keep opened commit runs`, with the trim in `testing/synctest`
- `internal/store/held_commit.go` — the flag `WaitsForBackfill`
- `internal/store/opened_commit_to_backfill.go` — new: an opened commit that waits for its backfill, with its repository

**Patterns to Follow:**
- `internal/store/store.go:226-235`
- `internal/store/store.go:503-529`
- `internal/store/store.go:1002-1022`
- `internal/store/store.go:1844-1873`
- `internal/store/store.go:1921-1956`
- `internal/store/store.go:2256-2286`
- `internal/store/store.go:2307-2333`
- `internal/store/branch_to_backfill.go:1-8`
- `internal/store/store_test.go:519-557`
- `internal/store/store_test.go:608-624`
- `internal/store/store_test.go:6856-6972`
- `internal/store/store_test.go:7458-7510`
- `internal/store/store_test.go:7703-7829`
- `internal/store/store_test.go:4987-5116`

**Testable:** Yes

**Certainty:** medium — `branch_commits`, `BranchesToBackfill`, `MarkBranchBackfilled` and the version step of version
14 are the table, the list, the end of a backfill and the rebuild (`internal/store/store.go:226-235`, `:1844-1956`,
`internal/store/store_test.go:519-557`); the variation is a bound of 100 rows for each repository whose trim removes the
commits that it orphans.

**Blast radius:** high — a schema migration that drops and creates the tables of the backfill and backfills every
repository again, and destructive writes: the trim and the three removals of commits.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/store/... ./internal/server/... ./internal/poll/...`
passes.

**Depends on:** None

### Task 2: Keep a found commit that the store does not hold, and show a note on its page until its runs come

**Behavior:** After a find, the page reads the store for the commit that the find gave. When the store does not hold
it, the page keeps it as an opened commit through a new field of `view.Config`, which the server gives in both modes:
the backfiller keeps the commit and starts its loop. The page of an opened commit that waits for its backfill shows a
note in its header in place of its runs.

**Acceptance Criteria:**
- [x] A find that gives a commit that the store does not hold keeps it as an opened commit, with the subject, the
  author, the time and the parents that the find read, and answers 303 to the page of the commit.
- [x] A find that gives a commit that the store holds keeps nothing.
- [x] A keep that the store refuses shows a message, the page answers 500, and a log line names the repository, the
  SHA and the cause.
- [x] The page of an opened commit that waits for its backfill shows its SHA, subject and author, and, in the part
  `commit-header`, "The board reads the runs of this commit from GitHub, and shows them when the read ends." in place of
  the stats and of "GitHub has no workflow run for this commit.", also when a delivery kept a run of it. The graph, the
  timeline and the details show no run while the note shows.
- [x] The page of an opened commit marks no row of the list.
- [x] With a GitHub App and in the local mode, a find of a commit that the store does not hold keeps it through the
  backfiller, and the page of the commit answers 200 with the note.

**Affected Files/Modules:**
- `internal/view/view.go` — the field of `Config` that keeps an opened commit
- `internal/view/commits_view.go` — the keep after a find, the flag of the selected commit
- `internal/view/templates/commits.html` — the note in the header
- `internal/view/commits_view_test.go` — tests in the group `commit form` and the group `selected commit`
- `internal/server/backfiller.go` — the keep of an opened commit, which signals the loop
- `internal/server/backfiller_test.go` — a group `backfill of an opened commit`
- `internal/server/server.go` — `handleViews` gives the keep of the backfiller to `view.Config`

**Patterns to Follow:**
- `task:1`
- `internal/view/view.go:24-39`
- `internal/view/commits_view.go:137-143`
- `internal/server/backfiller.go:70-76`
- `internal/server/server.go:329-346`
- `internal/view/templates/commits.html:37`
- `internal/view/templates/commits.html:51-61`
- `internal/view/commits_view_test.go:1114-1413`
- `internal/server/backfiller_test.go:2582-3166`

**Testable:** Yes

**Certainty:** high — the page of a branch marks it through `view.Config.MarkBranchToBackfill`, which the backfiller
gives (`internal/view/commits_view.go:137-143`, `internal/server/backfiller.go:70-76`), and shows a note while it waits
(`internal/view/templates/commits.html:37`).

**Blast radius:** low — a keep of at most 100 commits for each repository from a page that the viewer can read; the
trim is in task 1.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/view/... ./internal/server/...` passes.

**Depends on:** Task 1

### Task 3: Read the runs of each opened commit that waits for its backfill, and show them with no reload

**Behavior:** The backfiller reads the opened commits that wait for their backfill before each repository and at the
end of a pass, as it reads the branches. For each, it reads the rate limit and stops at one half, reads the runs of the
commit with their jobs and the workflow files of their paths, keeps them with the end of the backfill, and sends an
update, so the open pages of the commit show its pipeline.

**Acceptance Criteria:**
- [x] With a GitHub App and in the local mode, the backfill of an opened commit reads the runs of the commit that GitHub
  created in the days to keep runs, the jobs of each run and the workflow file of each path at the commit, and the
  store keeps them.
- [x] The end of the backfill sends an update to the open pages of the repository, and the next page of the commit
  shows its header with its stats, its graph and its timeline, with no note.
- [x] A log line says that the backfill of an opened commit finished, with the repository, the SHA and the count of
  runs.
- [x] Before its reads, the backfill of an opened commit reads the rate limit. When one half of the calls of the limit
  or more is used, it reads nothing more, the log says so, the commit keeps waiting, and the backfill starts again
  within an hour. A GitHub Enterprise Server that answers the read of the rate limit with 404 lets it read on.
- [x] A read that fails stops the backfill of that commit with a log line that names the repository, the SHA and the
  cause. The commit keeps waiting, the backfill starts again within an hour, and the other opened commits, branches and
  repositories go on.
- [x] A run that the store holds at a newer state than the read keeps its newer state.
- [x] An opened commit that leaves the store during its backfill, because its repository leaves or a keep of newer
  opened commits removes it, keeps nothing, and the log says that its backfill ended.
- [x] A pass reads each opened commit once.

**Affected Files/Modules:**
- `internal/server/backfiller.go` — the backfill of the opened commits in the loop
- `internal/server/backfiller_test.go` — tests in the group `backfill of an opened commit`

**Patterns to Follow:**
- `task:2`
- `internal/server/backfiller.go:98-133`
- `internal/server/backfiller.go:135-202`
- `internal/server/backfiller_test.go:2582-3166`
- `internal/server/backfiller_test.go:3168-3200`

**Testable:** Yes

**Certainty:** high — the backfill of a branch reads, keeps, logs and sends an update in the same loop, at one half of
the rate limit (`internal/server/backfiller.go:98-202`), with its tests (`internal/server/backfiller_test.go:2582-3166`).

**Blast radius:** low — reads of GitHub at one half of the rate limit and keeps of runs at their newer state.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/server/... ./internal/poll/...` passes.

**Depends on:** Task 2

### Task 4: Tell in docs/server.md and docs/design.md how the board keeps and reads an opened commit

**Behavior:** The documents tell that a find of a commit that the store does not hold keeps an opened commit, what its
page shows until its backfill ends, what the backfill reads and costs, how the store bounds the opened commits, and the
version 15 of the tables.

**Acceptance Criteria:**
- [x] The sentence of the form in "The Page of a Repository" of `docs/server.md` that says that a commit that the store
  does not hold opens a page that says that the board holds no commit with this SHA tells the opened commit instead.
- [x] "The Page of a Commit" names an opened commit among the commits whose page opens, and "The Header" tells the note.
- [x] "The Store" tells the table of the opened commits, the bound of 100 for each repository, version 15 in the
  sentence of the versions, and that a repository that leaves takes its opened commits.
- [x] A section after "The Backfill of a Branch" tells the backfill of an opened commit, and "The Backfill", "The Calls
  to GitHub" and "A Backfill That Stops" name it.
- [x] "Updates With No Reload" names the update at the end of the backfill of an opened commit, and "The Work of a
  Delivery" names the find among the ways that a commit comes into the store.
- [x] "The Store" of `docs/design.md` has a row for the table of the opened commits, and "The Board" names the opened
  commit in the row of the view Commits.
- [x] The sentence of "The Store" that lists the ways that the store holds the commit of a deployment, for the subject of
  the deployment, names an opened commit.
- [x] A search of `docs/server.md` for "takes its commits", "keeps no commits", "comes into the store only", "holds for
  its SHA", "sends no update" and "the page of each" finds no list that the opened commits make false.

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository", "The Page of a Commit", "The Header", "The Store", "Updates With No
  Reload", "The Work of a Delivery", "The Backfill", a new section after "The Backfill of a Branch", "The Calls to
  GitHub", "A Backfill That Stops"
- `docs/design.md` — "The Store", "The Board"

**Patterns to Follow:**
- `docs/server.md:3178-3263`
- `docs/server.md:503-680`
- `docs/server.md:1306-1391`
- `docs/server.md:1097-1195`
- `docs/design.md:553-594`

**Testable:** No

**Certainty:** high — "The Backfill of a Branch" and "The Store" of `docs/server.md` tell the precedent read and table.

**Blast radius:** low — documents.

**Verification:** manual read of the changed sections.

**Depends on:** Task 3

## Summary

- 4 tasks. The store comes first, with every new method of the store, so no later task changes `store.go`; task 2 makes
  the find keep an opened commit and its page show the note; task 3 reads its runs and ends the note; the documents
  come last.
- Covered: a commit that the store does not hold opens (task 2), the board reads its runs from GitHub (task 3), and the
  page shows a note until the read ends (tasks 2, 3). The commit itself comes from the read of the find.
- This change stands alone under five tasks: with the form that finds a commit it holds 9 tasks and 20 weighted files,
  above the band, and it is a table at a new version with a trim and a read in the background, which a reviewer judges
  apart from a page that waits on GitHub.
- Task 1 is high blast radius: the version step and the removals of commits. Task 1 is medium certainty: the trim that
  removes the commits that it orphans.
