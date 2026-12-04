## Contents
1. Task 1: Read the commit of the deploy that was live before the live one in the backfill
2. Task 2: Tell in docs/server.md that the backfill reads the commit of the deploy that was live before

## Story Reference

From US-027, "See the deploy history of an environment", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-027`).

To roll back, an on-call engineer needs the commit that was live before the last deploy. The deploy history of a row
marks that deploy with the chip "Live before", and shows the subject of its commit, a link to the page of its commit
and a link to its run on the board when the store holds the commit and the run. A running board holds them, because it
read the commit and the runs of that deployment when it was live. After a backfill, the store can lack them: the
backfill reads the commit of the live deployment of each row, and the 50 newest commits of the default branch. This
change makes the backfill also read the commit and the runs of the deployment that was live before the live one of
each row, as it does for the live one, so the deploy to roll back to shows its subject and opens on the board also
right after a backfill.

Story acceptance criteria that this change covers, for the deploy that was live before:
- Each deploy shows its time, the short SHA and the subject of its commit, its result, and the run that made it.
- Each commit links to its page on the board, and each run links to the run on the page of its commit.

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
- The backfill reads the commit of the deployment that was live before the live one of each row, and of no other
  deploy of the history. A deploy whose commit the store does not hold still shows no subject and links to GitHub.
- The worker with webhooks and the poll read nothing more. A running board read the commit of that deployment when the
  deployment was live.
- The backfill reads no commits behind for the deployment that was live before.
- The deploy history, the rows, and the reads of the deploy jobs and of the live commits show and read what they do
  now.
- The store does not change its tables or its version, and keeps the commit and the runs with the rules that it has
  for the commit of a deployment.
- `gh pipeline` does not change.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- `pipeline.Environment.LiveBefore` gives the deployment that was live before the live deployment of a row: the newest
  deployment of the row older than the live one with the status `success` or `inactive`.
- `liveCommits` (`internal/server/live_commits.go`) reads for the backfill and for the keeper: `toRead` (`:26-38`) takes
  the live deployment of each row with no commits behind, newest first, at most `liveDeploymentsToRead` (50), and logs
  how many it left out (`newestToRead`, `:54-61`); `keep` (`:63-73`) calls `keepDeployedCommit` for each, then reads the
  commits behind of each; `keepDeployedCommit` (`:94-139`) takes the commit from the store or reads it, reads every run
  of its SHA with no bound by the days to keep runs and the workflow file of each path, and keeps them with
  `Store.KeepDeployedCommit`, which keeps nothing when the store no longer holds the deployment. A commit that the store
  holds with runs costs no read.
- `backfiller.keep` (`internal/server/backfiller.go:337-355`) reads the deploy jobs, then the live commits, and adds
  the runs of the live commits to the count of runs of its log line (learnings: "The counts of a backfill log line count
  each kept row once, after the keep").
- The backfill runs for each repository whose backfill did not finish: at start, for a repository that joins, after a
  mark to backfill, and every hour for a backfill that did not finish (`docs/server.md:2994-3006`). In the local mode,
  the stop at one half of the rate limit of the token holds each read of the backfill.
- The keeper (`internal/server/keeper.go:399-426`) reads the live commits after a deployment status, with the worker
  and with the poll. When a new deployment of a row becomes live, the earlier live deployment, whose commit the board
  read, becomes the deployment that was live before.
- The tests run a backfilling board on a fake GitHub in `testing/synctest`: the reads of a live commit
  (`internal/server/backfiller_test.go:769-830`), one commit of three live deployments read once (`:976-1000`), a
  deployment that leaves the store during the read (`:1066-1087`), the bound of 50 with its log line (`:1088-1117`),
  and the stop of the local mode (`:1118-1130`). The fake GitHub helpers of these reads are in
  `internal/server/setup_test.go` (learnings: "A helper of the fake GitHub of internal/server is a method in
  setup_test.go").
- The words: `live` is the deployment that a row runs now; `live before` is the deployment that was live before it.

## Tasks

### Task 1: Read the commit of the deploy that was live before the live one in the backfill

**Behavior:** After the live commits, the backfill reads the commit of the deployment that was live before the live
deployment of each row, when the store does not hold that commit, or holds it with no run: the commit, every run of
its SHA with its jobs, also a run older than the days to keep runs, and the workflow file of each path, as for a live
deployment. The store keeps them as the commit of that deployment. The backfill reads no commits behind for it. It
reads at most 50 such deployments, the newest first, and logs how many it left out.

**Acceptance Criteria:**
- [x] After a backfill, the deployment that was live before the live deployment of a row has its commit, every run of
  its SHA with its jobs, also a run that GitHub created before the days to keep runs, and the workflow file of each path
  of those runs in the store, when the store did not hold the commit before.
- [x] A commit of the deployment that was live before that the store holds with no run gets every run of its SHA read,
  and stays a commit of the default branch when it was one.
- [x] A commit of the deployment that was live before that the store holds with runs costs no read.
- [x] The backfill reads no compare for a deployment that was live before, and keeps no commits behind for it.
- [x] A commit that is live in one row and live before in another, or live before in two rows, is read once, and its
  runs count once in the count of runs of the backfill.
- [x] The backfill reads the commits of at most 50 deployments that were live before, the newest first, and the log
  names the repository, the number read and the number left out.
- [x] A deployment that leaves the store while the backfill reads its commit keeps no commit, its runs do not count, and
  the backfill finishes.
- [x] A commit that GitHub does not know is not kept, and the backfill goes on.
- [x] A refusal of GitHub ends the backfill as a refusal of the read of a live commit does, so the backfill starts again
  within an hour. In the local mode, the reads stop at one half of the rate limit of the token, as the other reads of
  the backfill do.
- [x] The reads of the deploy jobs and of the live commits, and their order, do not change.

**Affected Files/Modules:**
- `internal/server/live_commits.go` — the deployments that were live before, to read, and the read of their commits
  with no commits behind
- `internal/server/backfiller.go` — `backfiller.keep` reads them after the live commits, and counts their runs
- `internal/server/backfiller_test.go` — the reads of the commit of the deployment that was live before, next to the
  tests of the live commits

**Patterns to Follow:**
- `internal/server/live_commits.go:26-139`
- `internal/server/backfiller.go:337-355`
- `internal/server/backfiller_test.go:769-830`
- `internal/server/backfiller_test.go:976-1000`
- `internal/server/backfiller_test.go:1066-1130`

**Testable:** Yes

**Certainty:** high — `liveCommits.keepDeployedCommit` (`internal/server/live_commits.go:94-139`) reads and keeps the
commit, the runs and the workflow files of a deployment, with a bound of 50 and its log line (`:54-61`), and the
backfill tests of the live commits (`internal/server/backfiller_test.go:769-1130`) cover each read; the tests run in
`testing/synctest`, as those tests do.

**Blast radius:** low — more reads of GitHub in a backfill only, at most 50 commits, held by the stop at one half in the
local mode; the store keeps them with its rules for the commit of a deployment.

**Verification:** `mise exec -- go test -tags=unit ./internal/server/... ./internal/poll/...` passes.

**Depends on:** None

### Task 2: Tell in docs/server.md that the backfill reads the commit of the deploy that was live before

**Behavior:** `docs/server.md` says that the backfill reads the commit and the runs of the deployment that was live
before the live deployment of each row, with its cost, and the sentences that list where a commit comes into the store
and which runs the store keeps past the days to keep runs name it.

**Acceptance Criteria:**
- [x] "The Backfill" names the read in its first paragraph, and tells it after the read of the live commits: which
  deployment, when the store holds its commit, no commits behind, the bound of 50 with its log line, and a commit read
  once.
- [x] "The Calls to GitHub" gives the calls of the read: the commit, the runs, the jobs of each run and the workflow
  files, with the bound.
- [x] "The Environments Page" and "The Deploy History" say that the backfill reads the commit of the deployment that was
  live before, so after a backfill the deploy that was live before shows its subject and links to its page and its run
  on the board.
- [x] The sentence of "The Work of a Delivery" that lists where a commit comes into the store, and "Old Runs and
  Deliveries", name the read.
- [x] The log line of the bound in the docs is the log line that the tests of task 1 give.

**Affected Files/Modules:**
- `docs/server.md` — "The Backfill", "The Calls to GitHub", "The Environments Page", "The Deploy History", "The Work of
  a Delivery", "Old Runs and Deliveries"

**Patterns to Follow:**
- `docs/server.md:3103-3130`
- `docs/server.md:3280-3292`
- `docs/server.md:2292-2296`
- `docs/server.md:3545-3565`

**Testable:** No

**Certainty:** high — "The Backfill" (`docs/server.md:3103-3130`) and "The Calls to GitHub" (`:3280-3292`) tell the read
of the live commits, which this read follows.

**Blast radius:** low — documents only.

**Verification:** Each log line and count that the docs give matches the tests of task 1.

**Depends on:** Task 1

## Summary

- 2 tasks: the read in the backfill, then the documents.
- Covered: the subject of the commit, the link of the commit to its page on the board, and the link of the run to the
  run on the page of its commit, for the deploy that was live before, also right after a backfill (task 1).
- Not here: a read of the commit of any other deploy of the history.
- No task is high blast radius or low certainty.
