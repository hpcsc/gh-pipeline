## Contents
1. Task 1: Read a push delivery as the push that it reports
2. Task 2: Read the commits of a push with their parents
3. Task 3: Keep the commits of a push to the default branch, with the runs of its newest commit
4. Task 4: List the pushes of the 50 newest commits of the default branch
5. Task 5: Document how a push comes to the board

## Story Reference

From US-009, "See the board change while runs work", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-009`).

The worker of the server works the `push` deliveries. A push to the default branch of a repository that the store
holds brings each commit of the push into the store as a commit of the default branch, with its parents, so the
rule of the pushes puts the newest commit at the top of the list with "+N in push" for the older ones. The worker
also reads the runs of the newest commit when the store did not hold it, so a run whose webhooks came before the push
is not lost; the later webhooks of its runs then change them. The page lists the pushes of the 50 newest commits of
the default branch that the store holds.

Story acceptance criteria that this change covers (the store side; a reload of the page shows the change):
- A new push shows at the top of the commit list.
- A new run or job shows on an open page within 10 seconds after GitHub sends its webhook: for the commits of a new
  push.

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
- An open page does not change: the push shows after a reload.
- A push to a branch other than the default branch, or of a tag, keeps no commit. The board shows no branch other than
  the default branch.
- A force push keeps the commits that it brought; the commits that left the branch stay in the store.
- The worker reads the runs of the newest commit of a push only. GitHub runs the workflows of a push on its newest
  commit.
- Nothing deletes old commits from the store: the page reads only the 50 newest.
- The `pull_request` deliveries change nothing: the open pull requests stay as the backfill read them.
- The `push` deliveries are not a record of which commits came in one push: the rule of the pushes stays the rule of
  `docs/server.md:371-403`.

**Deferred:**
- None.

## Codebase Context

- The worker works one delivery at a time (`internal/server/worker.go`). It reads a delivery into a change with a
  reader of `internal/github` (`internal/github/installation_change.go:19-65` is the pattern), keeps runs and jobs at
  their newer state, reads GitHub for a run that the store did not hold with one client for each repository and a
  timeout of 10 seconds, and marks the repository to backfill when GitHub refuses a read.
- `internal/server/backfiller.go:63-91`: the backfill keeps each commit of the default branch with
  `Store.KeepCommit(repositoryID, commit, runs, files)`, after it reads the runs of the commit with `Client.Runs` and
  their files with `Client.WorkflowFiles`. `KeepCommit` sets `on_default_branch = 1`, also for a commit that the store
  held as the head commit of a pull request (`internal/store/store.go:235-246`).
- `internal/github/client.go:247-266`: `Client.PushedWith` compares a commit with the default branch; `:360-374` maps
  a commit with its parents. `tasks/learnings.md` ("GitHub answers of runs, compare and check suites, checked live"):
  a compare without a page size lists the newest 250 commits, and with `per_page` its page 1 holds the oldest; a
  compare of two commits with no common ancestor answers 404 (`internal/github/client.go:257-260`).
- go-github gives the payload of a `push` delivery as `PushEvent`: `ref`, `before`, `after`, `created`, `deleted`,
  `forced`, and the repository with its `default_branch`. The SHA before a push that creates its branch, and after a
  push that deletes it, is forty zeros.
- `pipeline.Pushes` (`internal/pipeline/push.go:15-97`) finds the pushes from the commits of the store, their parents
  and their runs: a commit on the first-parent chain with no run yet is the newest commit of a push of its own.
- `internal/server/commits_view.go:134-147`: the page reads every commit of the default branch that the store holds,
  and the runs of each, on each render; `Store.Commits` gives them newest first (`internal/store/store.go:290-317`).
  The backfill reads 50 commits (`internal/server/backfiller.go:14-19`).
- `internal/server/setup_test.go:858-955`: the fake GitHub answers of the backfill reads; a compare needs a new one.
- `tasks/learnings.md`: the runs of a commit include the push runs of its other branches; the counts of a log line
  count each kept row once; each branch of `github.Client` needs a test in `internal/github/client_test.go`.

## Tasks

### Task 1: Read a push delivery as the push that it reports

**Behavior:** `internal/github` reads a `push` delivery as the push that it reports: its repository, its branch, the
default branch of the repository, and the commits before and after the push.

**Acceptance Criteria:**
- [x] A `push` delivery gives its repository (ID, installation, owner and name), its branch, the default branch of
  the repository, and the SHAs before and after the push. It tells whether the push is to the default branch.
- [x] A push that deletes its branch gives no change. A push that creates its branch has no SHA before it.
- [x] A push of a tag is not a push to the default branch, also when the tag has the name of the default branch.
- [x] A delivery of another event gives no change. A payload that does not parse is an error that names the delivery
  ID.

**Affected Files/Modules:**
- `internal/github/push_change.go` — new: the push change and its reader
- `internal/github/push_change_test.go` — new
- `internal/github/testdata/` — new recorded payloads of `push`: to the default branch, to another branch, of a tag,
  a branch created, a branch deleted

**Patterns to Follow:**
- `internal/github/installation_change.go:19-65`
- `internal/github/installation_change_test.go:14-103`

**Testable:** Yes — through the exported reader, with recorded payloads.

**Certainty:** high — `internal/github/installation_change.go:19-65` reads a delivery into a change in the same way.

**Blast radius:** low — a read of a signed payload into plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Read the commits of a push with their parents

**Behavior:** `Client.CommitsOfPush` reads the commits that a push brought, from the compare of the SHAs before and
after it, with their parents, subjects, authors and times.

**Acceptance Criteria:**
- [x] The read gives each commit that the compare of the two SHAs lists, with its parents in their order, as
  `Client.Commits` gives a commit.
- [x] A push of more than 250 commits gives its 250 newest.
- [x] A push with no SHA before it, and a push whose two SHAs GitHub cannot compare (no common ancestor), give the
  commit after the push alone.
- [x] A refusal of GitHub is explained as for the other reads of `Client`, with the reset time of a rate limit.

**Affected Files/Modules:**
- `internal/github/client.go` — `Client.CommitsOfPush`
- `internal/github/client_test.go` — a group for the commits of a push
- `internal/github/testdata/` — compares of a push of one commit, of a merge commit, and of more than 250 commits

**Patterns to Follow:**
- `internal/github/client.go:247-266`
- `internal/github/client.go:360-374`
- `internal/github/client_test.go:623-884`

**Testable:** Yes — through `Client` with recorded answers.

**Certainty:** medium — `internal/github/client.go:247-266` compares a commit with the default branch; the variation is
a compare of the two ends of one push, which keeps the newest commits and falls back to one commit.

**Blast radius:** low — a read.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Keep the commits of a push to the default branch, with the runs of its newest commit

**Behavior:** The worker keeps each commit of a push to the default branch as a commit of the default branch, and the
runs of the newest commit with their jobs and workflow files. A reload of the page of the repository shows the push at
the top of the list.

**Acceptance Criteria:**
- [ ] Within a few seconds after the receiver keeps a `push` delivery to the default branch of a repository that the
  store holds, the store holds each commit of the push, with its parents, as a commit of the default branch.
- [ ] A reload of the page of the repository shows the push at the top of the list, selected, with "+N in push" for its
  older commits.
- [ ] When the store did not hold the newest commit, the worker reads its runs, with their jobs and workflow files, and
  the store keeps them with it. A commit that the store held already, for example as the head commit of a pull
  request, becomes a commit of the default branch and keeps its runs, with no read of runs.
- [ ] A later `workflow_run` or `workflow_job` delivery of the newest commit changes its runs.
- [ ] A push to another branch, of a tag, or to a repository that the store does not hold changes nothing and counts as
  worked.
- [ ] When GitHub refuses a read or does not answer in time, the push keeps no commit, the log names the repository, the
  delivery ID and the cause, the delivery counts as worked, and the repository is marked to backfill, as for a run.

**Affected Files/Modules:**
- `internal/server/worker.go` — work a push
- `internal/server/worker_test.go` — a group for pushes
- `internal/server/setup_test.go` — a fake answer of the compare of a push

**Patterns to Follow:**
- `internal/server/backfiller.go:63-91`
- `internal/server/worker.go`
- `internal/server/worker_test.go:33-124`
- `internal/server/setup_test.go:874-946`
- `task:1`
- `task:2`

**Testable:** Yes — post deliveries to a running board with a fake GitHub, then read the store and the page.

**Certainty:** medium — `internal/server/backfiller.go:63-91` keeps commits of the default branch with their runs;
the variation is commits that come from one push, beside the commits that the backfill read, with the runs of the
newest only.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: List the pushes of the 50 newest commits of the default branch

**Behavior:** The page of a repository finds its pushes from the 50 newest commits of the default branch that the
store holds, the number that the backfill reads, so the page does not grow as pushes come in.

**Acceptance Criteria:**
- [ ] `Store.Commits` gives at most the number of commits asked, newest first, with commits of the same time in the
  order that the store kept them.
- [ ] A repository with more than 50 commits of the default branch in the store lists the pushes of its 50 newest.
- [ ] The page of an older commit that the store holds still opens, by its address.

**Affected Files/Modules:**
- `internal/store/store.go` — the number of commits to give
- `internal/store/store_test.go`
- `internal/server/commits_view.go` — read the 50 newest commits
- `internal/server/commits_view_test.go`

**Patterns to Follow:**
- `internal/store/store.go:290-317`
- `internal/store/store_test.go:766-915`
- `internal/server/commits_view.go:134-147`

**Testable:** Yes — through `Store.Commits` and the page.

**Certainty:** high — `internal/store/store.go:290-317` reads the commits in the same order.

**Blast radius:** low — fewer rows on a page that the same viewers can open.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 5: Document how a push comes to the board

**Behavior:** `docs/server.md` tells what the worker does with a `push` delivery, its reads of GitHub, and that the
page lists the pushes of the 50 newest commits.

**Acceptance Criteria:**
- [ ] "The Work of a Delivery" lists `push` with its change, the read of the commits of the push and of the runs of its
  newest commit, and the pushes that change nothing.
- [ ] "The Page of a Repository" no longer says that a push after the backfill does not show, and tells that the page
  lists the pushes of the 50 newest commits. It still says that the page does not change while it is open.
- [ ] "The Pushes" tells the limits of a push from a webhook: the 250 newest commits of a large push, and the commits
  that a force push takes off the branch.
- [ ] "The Calls to GitHub" tells the calls of a push.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:552-586`
- `docs/server.md:371-403`
- `docs/server.md:656-682`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:552-586` documents the work of a delivery in the same form.

**Blast radius:** low — documentation.

**Verification:** Each statement matches the tests of Tasks 1 to 4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The read of a delivery (Task 1), the read of the commits of a push (Task 2) and the limit of the page
  (Task 4) have no order between them. The worker joins the reads (Task 3), and the documentation closes it (Task 5).
- Story criteria covered, on the store side: a new push to the default branch is at the top of the list after a
  reload, and the runs of its newest commit follow their webhooks from then on.
- Task 4 comes from this change: without it the page reads every commit that the pushes bring, and the runs of each,
  on each render. No task is `high` blast radius, and no task is `low` certainty.
