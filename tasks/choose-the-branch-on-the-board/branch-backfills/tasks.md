## Contents
1. Task 1: Keep the commits of a backfilled branch in the store
2. Task 2: Backfill each branch that waits for its backfill
3. Task 3: Show the pushes of a branch after the backfill that its first selection asks for
4. Task 4: Tell in docs/server.md and docs/design.md how the board backfills a branch

## Story Reference

From US-018, "Choose the branch on the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-018`).

When a viewer selects a branch of the branch selector for the first time, the board backfills the branch: it reads the
last 50 commits of the branch from GitHub, with their runs, and keeps them as the commits of the branch. Commits from
before the install of the App, or from before the start of the board, then show too. The list of the branch then shows
its pushes in the same form as the list of the default branch: the icons of the runs, "+N in push" and the Live chip.

Story acceptance criteria that this change covers:
- A selected branch shows its pushes in the commit list, in the same form as the default branch.
- When a viewer selects a branch for the first time, the board reads its last 50 commits and their runs. Commits from
  before the install of the App then show too.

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
- A push to a branch after its backfill keeps no commit: the list of the branch shows the commits that its backfill
  read. The runs of those commits change with their deliveries and with the passes of the poll, as the runs of each
  commit that the store holds do.
- The board backfills a branch once. A later selection reads nothing from GitHub, and no page asks for a second
  backfill of a branch.
- Only a branch that the selector lists can be backfilled. The default branch has no backfill of its own: the backfill
  of the repository reads it.
- The backfill of a repository, also after a mark to backfill, does not backfill its branches again.
- The board removes no commit of a backfilled branch: not by its age, not after a force push, and not after GitHub
  deletes the branch. A backfilled branch whose newest run is older than 30 days leaves the selector, and its page still
  opens by its address.
- No bound on the number of backfilled branches of a repository, other than the bound of 100 branches of the selector.
- The selector of an open page does not change with an update.

**Deferred:**
- The pushes to a backfilled branch after its backfill, with webhooks and in the poll mode and the local mode.

## Codebase Context

- On `main` before this change, the store holds the tables `branches` and `branch_commits`, at version 8 or 9.
  `branch_commits` is keyed by the repository, the branch and the SHA, and a row goes with its commit and with its
  branch; no write fills it yet. `branches` has the two times of the backfill of a branch, when a viewer asked for it
  and when it finished, both empty. `Store.DefaultBranch` and `Store.OtherBranchesWithRunsSince` give the default branch
  and the other branches of the selector, and `selectorBranches` of `internal/server` holds the pair; `pipeline.Branch` holds a branch. The page of a repository and of a commit takes the
  shown branch from the query `branch`, shows the branch selector, keeps the branch in its addresses, answers 404 for a
  name outside the selector, and says that the board holds no commit of a branch other than the default branch. Read
  `internal/store/store.go`, `internal/server/commits_view.go` and `internal/server/templates/commits.html` at the start
  of the run for the lines.
- When the store does not hold these tables at the start, the schema of the branches is not on `main`: stop and ask.
  This change moves no version of the store.
- `internal/store/store.go` (line numbers of e2b9571): `KeepCommit` and `keepCommit` (`:360-401`) keep a commit of the
  default branch with its runs and files in one step; `keepCommitOffDefaultBranch` (`:403-413`) keeps a commit that is
  not a commit of the default branch and keeps the flag of a commit that it held; `Commits` (`:642-669`) gives the
  commits of the default branch newest first; `Commit` (`:671-688`) gives a `HeldCommit` with `OnDefaultBranch`
  (`internal/store/held_commit.go`); `RepositoriesToBackfill`, `MarkToBackfill` and `MarkBackfilled` (`:309-358`) mark
  a backfill and check that the store still holds what it kept. Three statements remove commits that are not commits
  of the default branch: `oldHeadCommitStatement` (`:1405-1413`), `unneededCommitsStatement` (`:1415-1422`) and
  `unneededCommitsOfTrimmedDeploymentsStatement` (`:1424-1432`). Each must leave a commit of a backfilled branch.
- `internal/server/backfiller.go`: `backfillEach` (`:85-100`) backfills each repository that needs it, one at a time,
  at start, on a signal and every hour; `keep` (`:118-158`) reads the last 50 commits of the default branch, the runs
  of each commit with the days to keep runs, and the workflow files of their paths, and keeps each commit in one step;
  `backfill` (`:102-116`) logs a stop, an end because the repository left the store, and a finish. `signal`
  (`:61-63`) runs the loop again. The backfiller sends no update today.
- `internal/github/client.go`: `NewestCommitOfBranchIfChanged` (`:133-147`) reads `commits/heads/<branch>` as a SHA
  and gives an empty SHA for the 422 of a branch that GitHub does not hold (learning "GitHub answers
  commits/heads/{branch} with 422 for a branch that it does not hold"); `Commits` (`:96-114`) lists the commits from a
  ref or a SHA. A list from the name alone can answer with a tag of the same name.
- `internal/server/server.go`: `newWithGitHubApp` (`:119-167`) and `newInLocalMode` (`:169-208`) make the views with
  `handleViews` before they make the backfiller, so the views cannot yet signal it. `updates.send`
  (`internal/server/updates.go:92-96`) sends an update to each open page of a repository.
- `internal/server/commits_view.go`: `pushesOf` (`:150-163`) gives `pipeline.Pushes` the commits of the default branch;
  `pushRowsOf` (`:191-202`) makes the rows; `selectedCommitOf` (`:223-261`) gives the start point "Pull request #N" to a
  commit that is not a commit of the default branch and that an open pull request has as its head commit (`:255-258`).
- `internal/pipeline/push.go:15` takes the commits and runs of any list, so the rule of the pushes over the first-parent
  chain needs no change for a branch (learning "The runs of a commit include the push runs of its other branches").
- `internal/poll/fake_github_test.go:267-269` answers the newest commit of a branch; the fake of `internal/server` has
  no such method yet.
- From `tasks/learnings.md`: a job that marks a repository done must check that the rows it kept are still there; a
  mark that a running pass writes over must not be lost; a backfill read for each item of a list needs a bound; the
  counts of a backfill log line count each kept row once, after the keep; a test of `internal/server` runs in
  `testing/synctest`; a test makes the store fail with a trigger; prove that a keep sends its update with
  `holdingGitHub`; a removal of commits in a keep removes only the rows that the keep orphans.
- Words: a backfilled branch is a branch whose last 50 commits the board read after a viewer selected it; the backfill
  of a branch is that read; the commits of a branch are the rows of `branch_commits`.

## Tasks

### Task 1: Keep the commits of a backfilled branch in the store

**Behavior:** The store keeps a commit as a commit of a branch, with its runs and workflow files, and gives the commits
of a branch newest first. It marks a branch to backfill, gives the branches that wait for a backfill, and marks a
branch backfilled. The removals of commits leave each commit of a backfilled branch.

**Acceptance Criteria:**
- [x] `KeepBranchCommit` keeps a commit as a commit of a branch, with its runs, their jobs and the workflow files, in one
  step, by the rules of `KeepCommit` for runs and files. A commit that the store held keeps its flag of the default
  branch, and a commit that it did not hold is not a commit of the default branch.
- [x] `BranchCommits` gives the commits of a branch newest first by the time of the committer, with commits of the same
  time in the order that the store kept them, at most the count asked, each with its parents. It gives no commit that
  only another branch or only the default branch holds.
- [x] `MarkBranchToBackfill` marks a branch that the store holds to backfill, with the time of the mark.
  `BranchesToBackfill` gives each branch that waits, with its repository, the oldest mark first. `Branch` gives one
  branch of a repository, with whether it waits for its backfill and whether it is backfilled, and found = false for a
  name that the store does not hold.
- [x] `MarkBranchBackfilled` marks the branch backfilled only when the store holds each commit that the backfill kept as
  a commit of the branch, and else gives an error that says that the repository left the store. A mark to backfill that
  came after the backfill started stays, so the branch is backfilled again.
- [x] The removal of the old head commit of a pull request, the removal of the head commits that no open pull request
  needs, and the removal of the commits of the trimmed deployments each leave a commit of a backfilled branch, with its
  runs.
- [x] `HeldCommit` says whether the store holds the commit as a commit of a backfilled branch.
- [x] A repository that leaves the store takes the commits of its branches with it.
- [x] A store that refuses a write, which a test makes with a trigger, gives an error that names the branch.

**Affected Files/Modules:**
- `internal/store/store.go` — the keep and the read of the commits of a branch, the marks of the backfill of a branch,
  and the three removals of commits.
- `internal/store/held_commit.go` — whether a held commit is a commit of a backfilled branch.
- `internal/store/store_test.go` — each keep, read, mark and removal.

**Patterns to Follow:**
- `internal/store/store.go:360-413`
- `internal/store/store.go:642-688`
- `internal/store/store.go:309-358`
- `internal/store/store.go:1405-1432`
- `internal/store/held_commit.go`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/store/store.go:403-413` keeps a commit off the default branch and `:325-358` marks a
backfill done; the variation is the membership of a commit in a branch beside the flag of the default branch, which
three removals must read.

**Blast radius:** high — destructive writes: the three removals of commits decide which commits and runs leave the
store, so a wrong guard deletes the commits of a branch with their runs, or keeps commits that nothing needs.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Backfill each branch that waits for its backfill

**Behavior:** The backfiller backfills each branch that waits for its backfill: it reads the newest commit of the
branch, the last 50 commits from it, and the runs of each commit that the store does not hold, and keeps them as the
commits of the branch. When the backfill of a branch ends, the open pages of its repository get an update.

**Acceptance Criteria:**
- [x] The backfiller backfills each branch that waits, one at a time, at start, after a signal and every hour. It
  backfills the branches that wait before each backfill of a repository and after the last one, so a branch waits at
  most for the backfill of one repository.
- [x] The backfill of a branch reads the newest commit of the branch by its name as a branch, then the last 50 commits
  from that SHA, newest first, so a tag with the same name does not answer.
- [x] For each commit that the store does not hold, it reads the runs of the commit with the jobs of the last attempt
  of each run, and the workflow file of each path once, and keeps no run that GitHub created before the days to keep
  runs; the store keeps the commit with them in one step. A commit that the store holds, for example a commit of the
  default branch from which the branch started, costs no read: the store keeps it as a commit of the branch.
- [x] A commit from before the install of the App, or from before the start of the board, is kept, because the
  backfill reads it from GitHub.
- [x] A name of which GitHub holds no branch, for example a branch deleted after its runs or a tag whose push started a
  run, keeps no commit, the branch is marked backfilled, and the log tells it.
- [x] A refusal of GitHub, a read with no answer within 30 seconds, or in the local mode the stop at one half of the
  rate limit, stops the backfill of the branch. The commits that it kept stay, the branch waits for its backfill again,
  and the log names the repository, the branch, the commits and runs that it kept, and the cause. A later pass reads the
  branch again from its newest commit.
- [x] A repository that leaves the store during the backfill of a branch keeps nothing of it, and the log tells it.
- [x] The log names each branch whose backfill finished, with the commits and the runs that it kept, each counted once
  after the store kept it.
- [x] When the backfill of a branch finishes, or finds no branch on GitHub, the server sends an update to each open page
  of its repository; a backfill that stops sends none.
- [x] Each test runs the board in `testing/synctest`.

**Affected Files/Modules:**
- `internal/server/backfiller.go` — the backfill of each branch that waits, its log lines and its update.
- `internal/server/backfiller_test.go` — each read, keep, refusal, log line and the update.
- `internal/server/setup_test.go` — a method of `fakeGitHub` that answers the newest commit of a branch.
- `internal/server/server.go` — the backfiller gets the updates in each mode.

**Patterns to Follow:**
- `internal/server/backfiller.go:85-158`
- `internal/server/backfiller.go:349-375`
- `internal/github/client.go:133-147`
- `internal/poll/fake_github_test.go:267-269`
- `internal/server/backfiller_test.go:1038-1059`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/server/backfiller.go:118-158` reads the last 50 commits of the default branch with
their runs and keeps each in one step; the variation is a backfill of a branch between the backfills of repositories,
and a name that GitHub holds no branch of.

**Blast radius:** low — reads of GitHub that the rate limit and the stop of the local mode hold, and writes that keep
rows only.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show the pushes of a branch after the backfill that its first selection asks for

**Behavior:** A page that shows a branch of the selector that is not backfilled asks for its backfill and says that the
board reads its commits. A page that shows a backfilled branch lists its pushes in the form of the default branch.

**Acceptance Criteria:**
- [ ] The page of a repository or of a commit that shows a branch of the selector that is neither backfilled nor waiting
  marks it to backfill and signals the backfiller. A page of a branch that waits marks nothing again. The default branch
  is never marked.
- [ ] While the branch waits, the list says that the board reads the last 50 commits of the branch from GitHub and
  shows them when the read ends. When the backfill ends, the update shows the pushes with no reload.
- [ ] The list of a backfilled branch shows the pushes of the 50 newest commits of the branch that the store holds,
  newest first, by the rule of the pushes of the default branch over the first-parent chain of the branch. Each row
  shows the short SHA, the time and the subject, one icon for each run of the pipeline, "+N in push" and the Live chip.
- [ ] The page of a backfilled branch selects its newest push. The page of a commit with the branch marks its row when
  the list holds it.
- [ ] Each row of a push links to the page of its commit with the branch in the address.
- [ ] The start point of the graph of a commit of a backfilled branch reads "Push", also when an open pull request has
  it as its head commit.
- [ ] The list of a backfilled branch of which GitHub held no branch says that GitHub held no branch with this name when
  the board read it.
- [ ] A backfilled branch whose newest run is older than 30 days still opens by its address, with its list; the
  selector leaves it out.
- [ ] A commit that the branch shares with the default branch shows in the list of each.
- [ ] A store that refuses the mark gives the page an answer 500 with a message, and the log names the repository and
  the branch.
- [ ] Each of these holds with a public address and in the local mode.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the ask for the backfill, the list of a backfilled branch, the addresses of its
  rows and the start point of its commits.
- `internal/server/templates/commits.html` — the note of the list while the branch waits, and the note of a branch
  that GitHub did not hold.
- `internal/server/commits_view_test.go` — each criterion above.
- `internal/server/server.go` — the views get the signal of the backfiller in each mode.

**Patterns to Follow:**
- `internal/server/commits_view.go:150-163`
- `internal/server/commits_view.go:191-261`
- `internal/server/commits_view_test.go:651-700`
- `internal/server/commits_view_test.go:813-880`
- `internal/server/commits_view_test.go:1983-2032`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/commits_view.go:150-163` builds the pushes of the default branch with
`pipeline.Pushes` from the commits of the store, and the list of a branch gives the same rule its commits.

**Blast radius:** high — a page that a signed-in viewer opens with a GET starts reads of GitHub, about 452 calls for a
branch of 50 commits, on the rate limit of an installation or of the token of the person in the local mode.

**Verification:** `mise exec -- task test:unit` passes, and a headless Chrome look at the page shows the note while the
branch waits and the pushes after the update.

**Depends on:** Task 1, Task 2

### Task 4: Tell in docs/server.md and docs/design.md how the board backfills a branch

**Behavior:** `docs/server.md` tells the backfill of a branch, the list of a backfilled branch and what each costs.
`docs/design.md` names the tables of the branches and the read of the branches of runs.

**Acceptance Criteria:**
- [ ] "The Backfill" has a section on the backfill of a branch: when it starts and how long a branch waits, the reads,
  the commits that cost no read, a name of which GitHub holds no branch, a stop and its log line, the end of a
  repository that leaves the store, the log line of a finish, and the update at the end.
- [ ] "The Calls to GitHub" gives the calls of the backfill of a branch, with an example sum.
- [ ] "The Page of a Repository" and "The Pushes" tell the list of a backfilled branch, its note while it waits, and
  that the rule of the pushes reads the first-parent chain of the shown branch.
- [ ] "The Page of a Commit" and "The Graph" say that a commit of a backfilled branch opens by its address and reads
  "Push" at its start point.
- [ ] "The Store" tells the rows of `branch_commits`, that the removals of commits leave a commit of a backfilled
  branch, and that a repository that leaves the store takes the commits of its branches.
- [ ] Each sentence that lists where a commit comes into the store, also "a commit comes into the store only from" in
  "The Work of a Delivery", names the backfill of a branch (learning "A new page or table of the board makes the lists of
  docs/server.md short").
- [ ] "Updates With No Reload" says that the backfill of a branch sends an update when it ends, where the backfill of a
  repository sends none.
- [ ] `docs/design.md` lists `branches` and `branch_commits` in "The Store", the read of the runs of an event since a
  time in "The Data From GitHub", and the backfill of a branch at its first selection in "Webhooks".

**Affected Files/Modules:**
- `docs/server.md` — "The Backfill", "The Calls to GitHub", "The Page of a Repository", "The Pushes", "The Page of a
  Commit", "The Graph", "The Store", "The Work of a Delivery" and "Updates With No Reload".
- `docs/design.md` — "The Data From GitHub", "Webhooks" and "The Store".

**Patterns to Follow:**
- `docs/server.md:1879-1952`
- `docs/server.md:2054-2070`
- `docs/server.md:773-888`
- `docs/design.md:38-55`
- `docs/design.md:392-421`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:1879-1952` tells the backfill of a repository with its reads, stops and log lines.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/store/store.go`, `internal/server/backfiller.go` and
`internal/server/commits_view.go`.

**Depends on:** Task 3

## Summary

- 4 tasks.
- Order: the store first (task 1), because the backfill and the page both need its keeps, reads and marks; then the
  backfill of a branch (task 2); then the page that asks for it and lists its pushes (task 3); then the docs (task 4).
- Story acceptance criteria covered: the pushes of a selected branch in the form of the default branch (task 3), and the
  read of the last 50 commits and their runs at the first selection, with commits from before the install (tasks 2
  and 3).
- Four tasks: the page asks for the backfill and lists its result in the same files of `internal/server`, so a split of
  task 3 would put `commits_view.go` and its test in two task commits.
- The pushes to a backfilled branch after its backfill are deferred, as the Boundaries say.
