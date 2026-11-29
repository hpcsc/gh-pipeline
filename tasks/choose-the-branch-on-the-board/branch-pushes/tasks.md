## Contents
1. Task 1: Keep a push to a backfilled branch in the store
2. Task 2: Give each push to a branch the commits before and after it
3. Task 3: Keep each push to a backfilled branch that a delivery gives
4. Task 4: Read the newest commit of each backfilled branch in each pass of the poll
5. Task 5: Tell in docs/server.md how a push to a backfilled branch shows

## Story Reference

From US-018, "Choose the branch on the board", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-018`).

After its backfill, a backfilled branch shows each new push in its list, as the default branch does. With webhooks, a
`push` delivery to the branch keeps the commits of the push as commits of the branch, with the runs of its newest
commit. In the poll mode and the local mode, each pass reads the newest commit of each backfilled branch and keeps the
push when it moved. Open pages show the push with no reload.

Story acceptance criteria that this change covers:
- A selected branch shows its pushes in the commit list, in the same form as the default branch. (Each push after the
  backfill of the branch, in each mode.)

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
- A push to a branch that the board did not backfill keeps no commit, also a push to a branch of the selector: the
  first selection of a branch reads its commits.
- A push that deletes a backfilled branch keeps no commit and removes none: the list of the branch keeps the commits
  that the store holds. A force push keeps the commits that it brought, and the commits that it took off the branch stay
  commits of the branch.
- The pushes to the default branch keep their commits as before.
- A push to a branch while its backfill runs or waits keeps no commit: the backfill reads the newest commits of the
  branch.
- In the poll mode and the local mode, a pass reads at most 50 backfilled branches.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- On `main` before this change, the store keeps the commits of a backfilled branch (`Store.KeepBranchCommit`,
  `Store.BranchCommits`, `Store.MarkBranchToBackfill`, `Store.Branch`) and marks a branch backfilled
  (`Store.MarkBranchBackfilled`), which keeps a mark to backfill that came after the backfill started. The backfiller
  backfills each branch that waits for its backfill, and the page of a backfilled branch lists its pushes. Read
  `internal/store/store.go`, `internal/server/backfiller.go` and `internal/server/commits_view.go` at the start of the
  run for the names and the lines.
- When those names are not on `main` at the start, the backfill of a branch is not on `main`: stop and ask.
- `internal/store/store.go` (line numbers of e2b9571): `KeepPush` (`:370-389`) keeps the commits of a push and the runs
  of its newest commit in one write; `KeepDeployedCommit` (`:946-961`) keeps only for a row that the store holds when it
  writes, and says whether it kept. A check outside the write lock must not lead to a keep that can insert (learning "A
  worker check outside the write lock must not lead to a keep that can insert").
- `internal/github/branch_change.go:16-35`: `ReadBranchChange` gives the repository and the branch of a push to any
  branch, also a push that creates or deletes it, and found = false for a tag. `internal/github/push_change.go:16-38`
  reads the commits before and after a push to the default branch, with an empty SHA before for a push that creates
  it. The recorded payloads include `push_to_another_branch.json`, `push_that_creates_a_branch.json` and
  `push_that_deletes_a_branch.json`.
- `internal/server/keeper.go`: `KeepPush` (`:126-162`) reads the compare of a push and the runs of its newest commit
  when the store did not hold it, marks the repository to backfill after a refusal, and sends an update when it kept
  commits; `KeepCommitsBehind` (`:311-334`) reads again the commits behind of the live deployments of a branch.
  `internal/server/worker.go:94-110` works a push delivery: the push to the default branch, then the commits behind of
  its branch; `keepPush` (`:161-167`) and `keepCommitsBehind` (`:169-178`) log a refused read.
- `internal/poll/repository_poller.go`: `Keeper` (`:31-38`) is the interface that the keeper of the server implements;
  `pollPush` (`:258-282`) reads the newest commit of the default branch with the SHA that it read before;
  `pollBranchesOfLiveDeployments` and `branchesOfLiveDeployments` (`:486-540`) read the newest commit of each branch of
  a live deployment, at most 50, with `answersBefore.branchSHAs` (`:721-756`), and read no more a branch that GitHub
  answers with 422 until the next start. The tests of those reads are
  `internal/poll/repository_poller_test.go:1161-1350`; the fake answers the newest commit of a branch
  (`internal/poll/fake_github_test.go:267-269`) and a compare (`:128-150`).
- From `tasks/learnings.md`: plan the worker work of one delivery kind in one task; each delivery kind of the worker
  needs a test of a store error at the mark to backfill; poll tasks that each add a read to `RepositoryPoller` make
  every audit fold ambiguous, so the reads of the poll go in one task; a test of `internal/server` or `internal/poll`
  runs in `testing/synctest`; a test of the pushes gives a commit with no run a time relative to now; a keeper method is
  named for what the store keeps.

## Tasks

### Task 1: Keep a push to a backfilled branch in the store

**Behavior:** The store keeps the commits of a push as commits of a backfilled branch, with the runs and workflow files
of the newest commit, in one write, and says whether it kept them. It gives the branches of a repository whose pushes it
keeps (`BranchesToKeepPushesOf`), and says whether it keeps the pushes of one branch (`KeepsPushesOf`).

**Acceptance Criteria:**
- [x] `KeepBranchPush` keeps each commit of a push as a commit of the branch, and the runs, jobs and workflow files of the
  newest commit, in one write, by the rules of `KeepPush`, and says that it kept them.
- [x] A branch that the store does not hold as backfilled, or that waits for its backfill, keeps nothing, and
  `KeepBranchPush` says that it kept nothing. The check is in the same write as the keep.
- [x] A commit that the store held keeps its flag of the default branch, and a new commit is not a commit of the
  default branch.
- [x] `BranchesToKeepPushesOf` gives the branches of a repository whose pushes the store keeps, the newest run first.
- [x] A store that refuses the write, which a test makes with a trigger, keeps no commit of the push and gives an error
  that names the branch.

**Affected Files/Modules:**
- `internal/store/store.go` — the keep of a push to a branch and the read of the backfilled branches.
- `internal/store/store_test.go` — each criterion above.

**Patterns to Follow:**
- `internal/store/store.go:370-389`
- `internal/store/store.go:946-961`
- `internal/store/store.go:1327-1345`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/store/store.go:370-389` keeps the commits of a push with the runs of its newest commit in
one write, and `:946-961` keeps only for a row that it holds and says so.

**Blast radius:** low — writes that keep rows only, for a branch that a viewer backfilled.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Give each push to a branch the commits before and after it

**Behavior:** `github.ReadBranchChange` gives the SHA before and the SHA after a push to a branch, so the keeper can
read the commits of the push.

**Acceptance Criteria:**
- [ ] A push to a branch gives the SHA before and the SHA after the push.
- [ ] A push that creates the branch gives no SHA before, and a push that deletes the branch gives no SHA after.
- [ ] A push of a tag still gives found = false, and a payload that is not JSON still gives an error that names the
  delivery ID.

**Affected Files/Modules:**
- `internal/github/branch_change.go` — the SHAs before and after the push.
- `internal/github/branch_change_test.go` — each criterion above, with the recorded payloads.

**Patterns to Follow:**
- `internal/github/branch_change.go:16-35`
- `internal/github/push_change.go:16-38`
- `internal/github/branch_change_test.go:13-61`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/push_change.go:16-38` reads the SHAs before and after a push, and leaves out the
SHA before for a push that creates the branch.

**Blast radius:** low — two fields that the keeper reads.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Keep each push to a backfilled branch that a delivery gives

**Behavior:** With webhooks, a `push` delivery to a backfilled branch keeps the commits of the push as commits of the
branch, with the runs of its newest commit when the store did not hold it, and the open pages get an update.

**Acceptance Criteria:**
- [ ] A push delivery to a backfilled branch keeps each commit of the push as a commit of the branch within a few
  seconds, with the runs, jobs and workflow files of its newest commit when the store did not hold that commit, and
  sends an update to each open page of the repository. The reads are those of a push to the default branch: the compare,
  the commit alone for a push that creates the branch or for two commits with no common ancestor, and the newest 250
  commits of a larger push.
- [ ] A push to a branch that is not backfilled, a push to a branch that waits for its backfill, a push that deletes a
  branch and a push of a tag keep no commit and read no compare.
- [ ] The delivery still reads again the commits behind of the live deployments of its branch.
- [ ] A refused read, or a read with no answer within 10 seconds, keeps no commit of the push, logs the repository, the
  branch, the delivery ID and the cause, counts the delivery as worked, and marks the branch to backfill, so its backfill
  reads its newest 50 commits again. A mark that comes while the backfill of that branch runs makes the backfiller
  backfill it again after that backfill.
- [ ] An error of the store at the keep, or at the mark to backfill, makes the worker try the delivery again, and the
  commits are kept, or the branch is marked, when the store works again.
- [ ] A push to the default branch is kept as before.
- [ ] Each test runs the board in `testing/synctest`.

**Affected Files/Modules:**
- `internal/server/keeper.go` — the keep of a push to a backfilled branch.
- `internal/server/worker.go` — a push delivery keeps a push to a backfilled branch before it reads the commits behind.
- `internal/server/worker_test.go` — each criterion above.

**Patterns to Follow:**
- `internal/server/keeper.go:126-178`
- `internal/server/worker.go:94-110`
- `internal/server/worker.go:161-178`
- `internal/server/worker_test.go:792-1250`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/server/keeper.go:126-162` keeps a push to the default branch with the same reads; the
variation is a delivery whose push two keeps share, and a refusal that marks a branch, not the repository, to backfill.

**Blast radius:** low — writes that keep the commits of a branch that a viewer backfilled, with the reads of a push.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Read the newest commit of each backfilled branch in each pass of the poll

**Behavior:** In the poll mode and the local mode, each pass reads the newest commit of each backfilled branch with the
SHA that it read before, and keeps the push when the branch moved.

**Acceptance Criteria:**
- [ ] A pass reads the newest commit of each backfilled branch, at most 50, the newest run first, with the SHA that it
  read before. An answer of 304 counts nothing.
- [ ] A new SHA keeps the push from the newest commit of the branch that the store holds to that SHA, as a delivery
  does, and the open pages show it within the time of a pass.
- [ ] A branch that is both a backfilled branch and the branch of a live deployment is read once in a pass, and a new SHA
  serves both keeps.
- [ ] A branch that GitHub no longer holds is read no more until the next start, and the log tells it once.
- [ ] A refused read of a branch ends the reads of the repository for the pass, as a refused read of another list does.
  A refused read of a keep marks the branch to backfill, and the log says so.
- [ ] The first pass after a start reads each backfilled branch with no SHA before.
- [ ] When a repository has more than 50 backfilled branches, the log tells the bound once for the repository.
- [ ] The `Keeper` interface of `internal/poll` has the keep of a push to a backfilled branch.
- [ ] Each test runs the board in `testing/synctest`.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — the read of the backfilled branches in a pass, and the `Keeper` interface.
- `internal/poll/repository_poller_test.go` — each criterion above.

**Patterns to Follow:**
- `internal/poll/repository_poller.go:258-282`
- `internal/poll/repository_poller.go:486-540`
- `internal/poll/repository_poller.go:721-756`
- `internal/poll/repository_poller_test.go:1161-1350`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/poll/repository_poller.go:486-540` reads the newest commit of each branch of a live
deployment with the SHA before and a bound; the variation is one read of a branch that serves two keeps.

**Blast radius:** low — one read for each backfilled branch in a pass, which GitHub counts only when the branch moved,
inside the pace of the poll.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Tell in docs/server.md how a push to a backfilled branch shows

**Behavior:** `docs/server.md` tells how a push to a backfilled branch comes to its list in each mode, what it costs, and
what a refused read does.

**Acceptance Criteria:**
- [ ] "A Push" tells the push to a backfilled branch: the reads, the keep, the update, the pushes that keep no commit,
  and a refused read that marks the branch to backfill, with its log line.
- [ ] "The Work of a Delivery" says that a push to a backfilled branch keeps its commits, and each sentence that says
  that a push to another branch keeps no commit, also "The board shows no commit of another branch", says what it now
  keeps.
- [ ] "The Poll of the Repositories" lists the read of the newest commit of each backfilled branch, its bound of 50,
  the shared read with the branches of the live deployments, a branch that GitHub no longer holds, and its log lines.
- [ ] "The Calls to GitHub" gives the calls of a push to a backfilled branch, and the reads of a pass for each
  backfilled branch.
- [ ] "The Page of a Repository" and "Updates With No Reload" say that a push to a backfilled branch shows on its open
  page, with webhooks within a few seconds and in the poll mode and the local mode after the next pass, and remove the
  limit that a push after the backfill of a branch keeps no commit.
- [ ] Each list of `docs/server.md` of where a commit comes into the store names the push to a backfilled branch.

**Affected Files/Modules:**
- `docs/server.md` — "A Push", "The Work of a Delivery", "The Poll of the Repositories", "The Calls to GitHub", "The
  Page of a Repository" and "Updates With No Reload".

**Patterns to Follow:**
- `docs/server.md:1396-1472`
- `docs/server.md:1644-1704`
- `docs/server.md:2133-2143`

**Testable:** No — documentation only.

**Certainty:** high — `docs/server.md:1396-1472` tells a push to the default branch and a push to the branch of a live
deployment.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/server/keeper.go`, `internal/server/worker.go` and
`internal/poll/repository_poller.go`.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the store keep first (task 1) and the SHAs of a push to a branch (task 2), because the keeper needs both; then
  the keep of a delivery (task 3), which adds the keeper method; then the poll, which calls it (task 4); then the docs
  (task 5).
- Story acceptance criterion covered: the pushes of a selected branch in its list after its backfill, with webhooks, in
  the poll mode and in the local mode.
