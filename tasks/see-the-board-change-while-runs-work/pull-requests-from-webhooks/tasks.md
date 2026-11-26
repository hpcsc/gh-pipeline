## Contents
1. Task 1: Read a pull_request delivery as the pull request that it reports
2. Task 2: Remove the head commit that a pull request no longer needs
3. Task 3: Keep an opened pull request, or its new head commit, with the runs of that commit
4. Task 4: Take a closed pull request off the open pull requests
5. Task 5: Document how the open pull requests follow their webhooks

## Story Reference

From US-009, "See the board change while runs work", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-009`).

The worker of the server works the `pull_request` deliveries. A pull request that opens, opens again or gets a new
head commit is kept as an open pull request with its head commit, and the runs of that commit when the store did not
hold it; the later webhooks of those runs then change them. A pull request whose title changes keeps its new title. A
merged pull request leaves the open pull requests and is kept as merged, so the header of its merge commit names it; a
pull request closed with no merge leaves the store. A head commit that no open pull request and no push of the default
branch needs leaves the store with its runs.

Story acceptance criteria that this change covers (the store side; a reload of the page shows the change):
- A new run or job shows on an open page within 10 seconds after GitHub sends its webhook: for the head commit of an
  open pull request, also a new one.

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
- An open page does not change: the change shows after a reload.
- The list keeps its rule: the open pull requests of the store, newest number first, with no limit of 50 for a pull
  request that opens after the backfill. A draft pull request is an open pull request.
- An action that changes no field the board keeps (for example `labeled`, `assigned`, `review_requested`,
  `ready_for_review`) changes nothing.
- The board does not read the commits of a pull request other than its head commit, and does not read the reviews.

**Deferred:**
- None.

## Codebase Context

- The worker works one delivery at a time (`internal/server/worker.go`). It reads a delivery into a change with a
  reader of `internal/github` (`internal/github/installation_change.go:19-65` is the pattern), keeps the commits of a
  push with the runs of a commit that the store did not hold (read with their jobs and workflow files), keeps runs and
  jobs at their newer state, and marks the repository to backfill when GitHub refuses a read.
- `internal/server/backfiller.go:93-120`: the backfill reads the head commit of an open pull request with
  `Client.Commit` and its runs, unless it read that commit already, and keeps them with
  `Store.KeepOpenPullRequest(repositoryID, pullRequest, head, runs, files)` (`internal/store/store.go:248-266`), which
  keeps the head commit with `on_default_branch = 0` and does not change a commit of the default branch to 0.
- `internal/store/store.go:268-288`: `KeepMergedPullRequests` keeps merged pull requests with their merge commit and an
  empty head SHA. `:488-505`: `DeletePullRequestsExcept` deletes the pull requests not given, and each commit with
  `on_default_branch = 0` that no pull request has as its head commit; the cascade takes its runs and jobs.
- `internal/github/client.go:84-123`: an open pull request has its number, title, address and head SHA; a merged one
  has its merge commit, taken only when GitHub gives a merge time (`:111`). go-github gives the payload of a
  `pull_request` delivery as `PullRequestEvent`: `action` and the pull request with `merged`, `merge_commit_sha` and
  `head.sha`. GitHub gives an open pull request a `merge_commit_sha` too: the commit of a test merge, not a merge.
- `pipeline.PullRequestOf` (`internal/pipeline/pull_request.go:16-22`) names the open pull request of a head commit
  and the merged pull request of a merge commit, for the header of a commit.
- `internal/server/setup_test.go:882-922`: the fake GitHub answers a commit and the pull requests.
- `tasks/learnings.md`: `Store.Commits` gives no head commit of a pull request, and `Store.Commit` does; a store
  transaction writes first and then reads to check.

## Tasks

### Task 1: Read a pull_request delivery as the pull request that it reports

**Behavior:** `internal/github` reads a `pull_request` delivery as the pull request that it reports: open with its head
commit, merged with its merge commit, or closed with neither.

**Acceptance Criteria:**
- [x] A delivery with the action `opened`, `reopened`, `synchronize` or `edited` gives its repository and the open pull
  request with its number, title, address and head SHA.
- [x] A delivery with the action `closed` of a merged pull request gives the pull request with its merge commit and no
  head SHA; of a pull request closed with no merge, it gives a closed pull request.
- [x] The merge commit that GitHub gives an open pull request is not taken.
- [x] Another action gives no change. A delivery of another event gives no change. A payload that does not parse is an
  error that names the delivery ID.

**Affected Files/Modules:**
- `internal/github/pull_request_change.go` — new: the pull request change and its reader
- `internal/github/pull_request_change_test.go` — new
- `internal/github/testdata/` — new recorded payloads of `pull_request`: opened, synchronize, edited, closed merged,
  closed with no merge, labeled

**Patterns to Follow:**
- `internal/github/installation_change.go:19-65`
- `internal/github/installation_change_test.go:14-103`
- `internal/github/client.go:84-123`

**Testable:** Yes — through the exported reader, with recorded payloads.

**Certainty:** high — `internal/github/installation_change.go:19-65` reads a delivery into a change, and
`internal/github/client.go:103-123` takes the merge commit of a merged pull request only.

**Blast radius:** low — a read of a signed payload into plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Remove the head commit that a pull request no longer needs

**Behavior:** `store.Store` keeps one pull request at a time, and removes the head commit that it no longer needs:
the old head commit of a pull request with a new head commit, the head commit of a merged pull request, and the pull
request closed with no merge with its head commit.

**Acceptance Criteria:**
- [x] `KeepOpenPullRequest` with a new head commit replaces the old head commit of the pull request. The old head commit
  leaves the store with its runs and jobs, unless it is a commit of the default branch or the head commit of another
  open pull request.
- [ ] `KeepMergedPullRequests` of a pull request that the store held as open takes its head commit off in the same way.
- [x] `DeletePullRequest` removes one pull request of a repository, and its head commit in the same way. The pull
  requests of another repository, and a pull request with the same number in another repository, stay.
- [x] Each change writes first and then checks.

**Affected Files/Modules:**
- `internal/store/store.go` — the keeps of a pull request, and the delete of one
- `internal/store/store_test.go`

**Patterns to Follow:**
- `internal/store/store.go:248-288`
- `internal/store/store.go:488-505`
- `internal/store/store_test.go:1099-1216`
- `internal/store/store_test.go:1534-1609`

**Testable:** Yes — through the exported keeps and deletes, `Store.Commit` and `Store.Runs`.

**Certainty:** medium — `internal/store/store.go:488-505` removes the head commits that no pull request needs; the
variation is one pull request at a time, with a head commit that a new one replaces.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Keep an opened pull request, or its new head commit, with the runs of that commit

**Behavior:** The worker keeps a pull request that opens, opens again, gets a new head commit or a new title. A reload
of the page of the repository shows its row with its head commit and the icons of its runs.

**Acceptance Criteria:**
- [x] Within a few seconds after the receiver keeps an `opened`, `reopened` or `synchronize` delivery of a repository
  that the store holds, the store holds the open pull request with its head commit, and a reload of the page lists it.
- [x] When the store did not hold the head commit, the worker reads the commit and its runs, with their jobs and
  workflow files, and the store keeps them with the pull request. A head commit that the store held, for example a
  commit of the default branch, is not read again and keeps its runs.
- [x] A later `workflow_run` or `workflow_job` delivery of the head commit changes its runs.
- [x] An `edited` delivery keeps the new title, with no read.
- [x] A delivery of a repository that the store does not hold changes nothing and counts as worked.
- [x] When GitHub refuses a read or does not answer in time, the pull request is not kept, the log names the
  repository, the delivery ID and the cause, the delivery counts as worked, and the repository is marked to backfill,
  as for a push.

**Affected Files/Modules:**
- `internal/server/worker.go` — work an open pull request
- `internal/server/worker_test.go` — a group for pull requests

**Patterns to Follow:**
- `internal/server/backfiller.go:93-120`
- `internal/server/worker.go`
- `internal/server/setup_test.go:882-922`
- `task:1`
- `task:2`

**Testable:** Yes — post deliveries to a running board with a fake GitHub, then read the store and the page.

**Certainty:** medium — `internal/server/backfiller.go:93-120` keeps an open pull request with its head commit and its
runs; the variation is one pull request from a delivery, whose new head commit replaces the old one.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1, Task 2

### Task 4: Take a closed pull request off the open pull requests

**Behavior:** The worker takes a closed pull request off the open pull requests. A merged pull request stays in the
store as merged, and the header of its merge commit names it.

**Acceptance Criteria:**
- [x] After a `closed` delivery of a merged pull request, a reload of the page no longer lists it as open, and the page
  of its merge commit names it in the header.
- [x] After a `closed` delivery of a pull request with no merge, the store no longer holds it.
- [ ] Its head commit leaves the store with its runs, unless a push of the default branch or another open pull request
  needs it.
- [x] A `closed` delivery of a pull request that the store does not hold keeps a merged one as merged, and changes
  nothing for one closed with no merge. No `closed` delivery reads GitHub.

**Affected Files/Modules:**
- `internal/server/worker.go` — work a closed pull request
- `internal/server/worker_test.go`

**Patterns to Follow:**
- `internal/server/backfiller.go:122-135`
- `task:2`
- `task:3`

**Testable:** Yes — post deliveries to a running board, then read the store and the page.

**Certainty:** high — Task 3 works a pull request delivery, and Task 2 gives the keeps and the delete of the store.

**Blast radius:** low — rows that GitHub can give again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document how the open pull requests follow their webhooks

**Behavior:** `docs/server.md` tells what the worker does with a `pull_request` delivery, and what the page of a
repository shows of a pull request that changes after the backfill.

**Acceptance Criteria:**
- [x] "The Work of a Delivery" lists `pull_request` with each action and its change, its reads of GitHub, and the
  head commit that leaves the store.
- [x] "The Page of a Repository" no longer says that the pull requests stay as the backfill read them. It still says
  that the page does not change while it is open.
- [x] "The Calls to GitHub" tells the calls of a pull request.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:552-586`
- `docs/server.md:354-369`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:552-586` documents the work of a delivery in the same form.

**Blast radius:** low — documentation.

**Verification:** Each statement matches the tests of Tasks 1 to 4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The read of a delivery (Task 1) and the keeps of the store (Task 2) have no order between them. The worker
  keeps an open pull request (Task 3), then takes a closed one off (Task 4), and the documentation closes it (Task 5).
- Story criteria covered, on the store side: the runs of the head commit of an open pull request, also one that opens
  or gets a new head commit after the backfill, follow their webhooks, and a merged pull request leaves the list.
- No criterion of the story names the pull requests; without this change a merged pull request stays listed as open,
  and the runs of a new head commit change nothing. No task is `high` blast radius, and no task is `low` certainty.
