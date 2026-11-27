## Contents
1. Task 1: Read the runs, the jobs, the newest commit and the pull requests of a repository with the answer before
2. Task 2: Give the runs that the store holds as not completed
3. Task 3: Keep a change of a run, a job, a push or a pull request with no delivery
4. Task 4: Poll the runs and the jobs of each repository in the poll mode
5. Task 5: Poll the pushes to the default branch and the pull requests of each repository
6. Task 6: Document how a board in the poll mode follows its repositories and moves to webhooks

## Story Reference

From US-017, "Run a board with no public address", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-017`).

A board in the poll mode gets no webhook. A pass of the poll reads each repository of the store, one at a time: the
newest commit of the default branch, the newest runs, the open pull requests, and the jobs of each run that has not
completed. Each read asks with the ETag of the answer before, and GitHub answers 304 when nothing changed, which costs
no call against the rate limit. When an answer changed, the poll keeps what changed as the worker keeps the change of a
delivery, and the open pages of the repository change with no reload, as with webhooks. A pass starts 15 seconds after
the end of the pass before it, so a new run or job shows within 60 seconds after GitHub records it. The first pass
after a start asks with no ETag, so a board that moves from webhooks to the poll mode keeps every row and gets what
changed while it was stopped.

Story acceptance criteria that this change covers:
- With no webhook, a new run or job shows on an open page within 60 seconds after GitHub records it.
- Each page that changes with no reload when webhooks arrive also changes in the poll mode, within 60 seconds.
- An operator can move a board from the poll mode to webhooks, and back, with no loss of data.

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
- The poll reads no deployment: no page of the board shows the deployments.
- The poll does not slow down when the calls left in the hour of an installation run low: each pass starts 15 seconds
  after the pass before it.
- To move between the modes, the board writes nothing to GitHub: the operator turns the webhook of the App on or off,
  and ticks its events, in the settings of the App.
- The work of the deliveries with webhooks, the pages and the stream of updates do not change. A run that no webhook
  changes with webhooks still keeps the state that the store holds.
- The reads of one repository are not concurrent, and two repositories are not read at the same time.

**Deferred:**
- The pace of the polls within the rate limit of each installation.
- The poll of the deployments of each repository, which the environments view needs.

## Codebase Context

- `internal/server/worker.go:128-339` keeps each kind of change of a delivery: `keepRun` (a run of a commit that the
  store holds; the jobs and the workflow file from GitHub for a new run or a higher attempt; a refused read keeps the
  run as given and marks the repository to backfill), `keepJob`, `keepPush` (the compare and the runs of the newest
  commit when the store did not hold it), and `keepPullRequest` with `keepOpenPullRequest` and `closePullRequest`, whose
  writes go through `backfiller.writeDelivered`. Each one sends `updates.send(repositoryID)` and ends with
  `Store.MarkWorked(deliveryID)`, and its log lines name the delivery. `clients` (`internal/server/clients.go`) keeps
  one GitHub client for each repository in a map with no lock, which only the worker goroutine uses today.
- `tasks/see-the-board-change-while-runs-work/decisions.md` entries 5, 6, 9, 10, 11 and 15 give the names as they are:
  `backfiller.markToBackfill(ctx, repositoryID)` marks and signals in one call; `backfiller.writeDelivered(repositoryID,
  number, write)`; `Store.KeepJob` gives `(repositoryID, held, err)`; `Store.Commit` gives `store.HeldCommit`;
  `updates.send(repositoryID)` is the one path from a write of the store to the open pages; `updates.serve` is the
  stream.
- `internal/store/store.go:279-295`, `:315-399`: `KeepRun` keeps a run of a held commit, and each job given with it,
  each at its newer state, inside the write lock; a held run keeps its jobs and workflow file. `Store.Commits(ctx, id,
  count)` gives the newest commits of the default branch; `Store.PullRequests` the pull requests of a repository.
  `held_commit.go` is the precedent of a value that the store gives with one fact more than `internal/pipeline` has.
- `internal/github/client.go:114-169` lists the open and the merged pull requests, `:171-197` the runs of a commit,
  `:234-245` the jobs of the last attempt, `:376-397` explains each refusal. go-github answers a 304 with a
  `*gogithub.ErrorResponse` whose status is 304, and its `RepositoriesService.GetCommitSHA1` sends the SHA known as
  `If-None-Match` and gets 304 when the branch did not move. No read of `internal/github` sends `If-None-Match` today.
- `internal/server/backfiller.go:70-102` is the precedent of a pass over the repositories of the store that reads
  GitHub one repository at a time and goes on after a refusal; `server.go:119-138` starts each job; `schedule.Loop`
  works at start, on a signal, and a fixed time after each work.
- Tests: `internal/server/setup_test.go:798-1110` is the fake GitHub, keyed by method, address and token; it has no
  answer that depends on `If-None-Match` yet. `answerRuns`, `answerJobs`, `answerCompare`, `answerCommit`,
  `answerOpenPullRequests` (`:880-990`) answer the reads of the backfill and the worker.
  `internal/server/worker_test.go:1898-2170` holds `runningLog`, `runningBoard`, `runningBoardWithCommit` and
  `storeIn`.
- `tasks/learnings.md`, the entries that apply here: every writer of a run keeps it at the newer state; a check outside
  the write lock must not lead to a keep that can insert; a writer of pull requests goes through the guard of the
  backfill; the state of a pull request, not the action, says whether it is open; a merged pull request never opens
  again; a test of `internal/server` cannot move the clock, so the time between two passes lives in `schedule.Loop`, and
  state that a job carries from one pass to the next has no server test unless a test reaches a second pass; a time
  limit of a criterion must hold the sum of the GitHub timeouts on its path; a server test of a recorded run sets
  `created_at` relative to now; name the error path of a background job as criteria; plan the work of one change kind
  in one task; each mutant of `internal/server` runs the whole server suite, so run mutants directly with no limit.
- Words: a "pass" is one read of every repository (the redeliverer uses the word for one of its reads); the "answer
  before" is the answer of the same read in the pass before, whose ETag the next read sends; a run is "not completed"
  when its status is not `completed`.

## Tasks

### Task 1: Read the runs, the jobs, the newest commit and the pull requests of a repository with the answer before

**Behavior:** `github.Client` reads, for its repository, the newest 100 runs, one run, the jobs of a run, the SHA of the
newest commit of the default branch, the open pull requests, and one pull request. Each list asks with the ETag of the
answer before, and the newest commit with the SHA read before, and a 304 answer says that nothing changed.

**Acceptance Criteria:**
- [ ] The newest 100 runs of the repository come each with the SHA of its commit and the fields and rules of a run of
  `Client.Runs`, with the ETag of the answer. One run comes by its ID in the same form.
- [ ] The jobs of the last attempt of a run come with the fields of `Client.Jobs` and the ETag of the answer; a run with
  more than 100 jobs gives every page.
- [ ] The SHA of the newest commit of the default branch comes from one read; asked with the SHA read before, an
  unchanged branch answers 304.
- [ ] The open pull requests that GitHub updated last, up to 100, come with the fields of `Client.OpenPullRequests`
  and the ETag of the answer. One pull request comes by its number, as open with its head commit, as merged with its
  merge commit, or as closed with no merge.
- [ ] A read with the ETag or the SHA of the answer before that GitHub answers 304 gives `github.ErrNotChanged` and no
  value. A read with no ETag sends no `If-None-Match`.
- [ ] A refusal or no answer gives the errors of the other reads of `Client`: a rate limit names its reset, and 404
  names the repository.

**Affected Files/Modules:**
- `internal/github/client.go` — the reads with the answer before, and `ErrNotChanged`
- `internal/github/client_test.go` — a group for each read
- `internal/github/testdata/` — recorded answers of the runs of a repository, a run, a commit SHA and the open pull
  requests

**Patterns to Follow:**
- `internal/github/client.go:114-169`
- `internal/github/client.go:171-245`
- `internal/github/client.go:376-397`
- `internal/github/client_test.go:359-582`
- `internal/github/client_test.go:1102-1203`

**Testable:** Yes — through the exported reads of `Client` with a fake transport that checks `If-None-Match` and
answers 200 with an ETag, or 304.

**Certainty:** medium — `internal/github/client.go:114-245` reads each list over its pages; the variation is a request
with `If-None-Match` and a 304 answer, which go-github gives as an error response and no read here handles.

**Blast radius:** low — reads of public fields of runs, commits and pull requests.

**Verification:** `mise exec -- task test:unit` passes. By hand, with the gh session of this machine: `gh api -i
'repos/cli/cli/actions/runs?per_page=1'` twice, the second time with `-H 'If-None-Match: <ETag of the first>'`, answers
304, and `X-RateLimit-Remaining` does not drop; record the result in the run's learnings.

**Depends on:** None

### Task 2: Give the runs that the store holds as not completed

**Behavior:** `store.Store` gives the runs of a repository whose status is not `completed`, each with the SHA of its
commit, so that a poll can read each one again.

**Acceptance Criteria:**
- [ ] The store gives each run of the repository, at its last attempt, whose status is `queued`, `in_progress`,
  `waiting` or any other status but `completed`, with its ID, attempt, workflow path and the SHA of its commit, and no
  run of another repository.
- [ ] A run of the head commit of an open pull request counts, as a run of a commit of the default branch does.
- [ ] A repository with no run that is not completed gives none, with no error. An error of the store names the
  repository.

**Affected Files/Modules:**
- `internal/store/store.go` — the read of the runs that are not completed
- `internal/store/held_run.go` — new: a run that the store holds, with the SHA of its commit
- `internal/store/store_test.go` — a new group for the read

**Patterns to Follow:**
- `internal/store/held_commit.go:1-8`
- `internal/store/store.go:589-634`
- `internal/store/store_test.go:1623-1694`

**Testable:** Yes — through `Store.RunsNotCompleted` after the keeps of commits and runs.

**Certainty:** high — `internal/store/store.go:589-634` reads the runs of a commit, and `held_commit.go` gives a
stored value with one more fact.

**Blast radius:** low — a read.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Keep a change of a run, a job, a push or a pull request with no delivery

**Behavior:** The keeps of the worker move to `keeper`, which takes a change and no delivery: it reads from GitHub what
the change lacks, keeps it in the store, and sends an update to the open pages of the repository. The worker reads each
delivery into its change, gives the change to its keeper, and marks the delivery worked. Nothing that a board with
webhooks does changes.

**Acceptance Criteria:**
- [ ] The tests of the worker for runs, jobs, new runs, pushes, pull requests, errors of the store, the restart and the
  log pass with no change to what they check.
- [ ] A keeper keeps a run, a job, a push or a pull request change with the rules of the worker: what it reads from
  GitHub, the mark to backfill after a refused read, the writes of pull requests through the guard of the backfill, and
  one update to the open pages of the repository.
- [ ] The log lines of a board with webhooks keep their text and name the delivery.
- [ ] Each keeper reads GitHub through clients of its own, so two keepers in two goroutines share no client.

**Affected Files/Modules:**
- `internal/server/keeper.go` — new: the keeps of each change, moved from the worker
- `internal/server/worker.go` — reads a delivery, gives its change to the keeper, marks it worked

**Patterns to Follow:**
- `internal/server/worker.go:128-339`
- `internal/server/worker.go:17-35`
- `internal/server/clients.go:10-36`

**Testable:** No — a move of code; the tests of the worker check the same behaviour through the deliveries.

**Certainty:** high — the code moves from `internal/server/worker.go:128-339` with its rules as they are.

**Blast radius:** low — rows that GitHub can give again; the worker tests guard the webhooks path.

**Verification:** `mise exec -- task test:unit` passes, with `-race`, and `go vet -tags=unit ./...` passes.

**Depends on:** None

### Task 4: Poll the runs and the jobs of each repository in the poll mode

**Behavior:** A board in the poll mode reads, in each pass, the newest runs of each repository and the jobs of each
run that has not completed, and keeps each change through its keeper. The open pages of a repository change with no
reload when its runs or jobs change.

**Acceptance Criteria:**
- [ ] In the poll mode, after the setup, a pass starts at start and 15 seconds after the end of the pass before it, and
  reads each repository of the store one at a time, with one request at a time. With webhooks, or before the setup
  ends, the board polls nothing.
- [ ] A pass reads the newest 100 runs of each repository. A run of a commit that the store holds is kept at the newer
  state; a run that the store did not hold, or a higher attempt, gets its jobs and its workflow file from GitHub, as for
  a delivery. A run of a commit that the store does not hold, or one that GitHub created before the days to keep runs,
  changes nothing.
- [ ] For each run that the store holds as not completed, a pass reads its jobs, and the run itself when the newest 100
  runs leave it out; the store keeps the run and each job at the newer state. So a run that ends between two passes
  shows its end and the end of each of its jobs, also when it is no longer among the newest 100 runs.
- [ ] Each read asks with the ETag of the answer before, and a 304 answer changes nothing. A pass that keeps a change
  of a repository sends an update to its open pages; a pass in which GitHub answers 304 to each read of a repository
  sends it no update.
- [ ] The first pass after a start asks with no ETag, so on a store that a board kept before a stop, with webhooks or
  with polls, it keeps each change that GitHub made in the meantime to the newest 100 runs and to each run not
  completed. Every row of the store stays.
- [ ] A refused read of a repository, or no answer within 10 seconds, does not stop the pass: the log names the
  repository and the cause, once until a read of that repository works again, and the next pass reads it again with no
  ETag. A refused read of the jobs or the workflow file of a new run keeps the run as listed and marks the repository to
  backfill, as for a delivery.
- [ ] An error of the store ends the pass, the log tells it, and the next pass tries again.
- [ ] The poll asks GitHub for one installation token for each repository each hour. The worker and the poll keep
  changes at the same time with no data race.
- [ ] A stop of the server ends a pass in progress.

**Affected Files/Modules:**
- `internal/server/repository_poller.go` — new: the pass over the repositories and its loop
- `internal/server/repository_poller_test.go` — new
- `internal/server/server.go` — the poll in the poll mode, with a keeper and clients of its own
- `internal/server/setup_test.go` — answers of the fake GitHub that depend on `If-None-Match`

**Patterns to Follow:**
- `internal/server/backfiller.go:70-102`
- `internal/server/server.go:119-138`
- `internal/server/worker_test.go:94-302`
- `internal/server/worker_test.go:303-711`
- `internal/server/setup_test.go:953-990`
- `task:1`
- `task:2`
- `task:3`

**Testable:** Yes — through `server.New` and `Run` in the poll mode with a fake GitHub: the first pass at start, a
restart, the store and the stream of updates.

**Certainty:** medium — `internal/server/backfiller.go:70-102` reads each repository of the store and goes on after a
refusal, and the keeper keeps each change; the variation is the difference between two answers, through the ETag,
that decides what to keep, and the runs that the store holds as not completed, read again in each pass.

**Blast radius:** low — rows that GitHub can give again, through the keeps of the worker.

**Verification:** `mise exec -- task test:unit` passes, with `-race`.

**Depends on:** Task 1, Task 2, Task 3

### Task 5: Poll the pushes to the default branch and the pull requests of each repository

**Behavior:** A pass also reads the newest commit of the default branch and the open pull requests of each repository,
and keeps a push or a pull request as the worker keeps the change of a `push` or a `pull_request` delivery. The open
pages show a new push at the top of the list, and the pull requests as they open, change and close.

**Acceptance Criteria:**
- [ ] A pass reads the SHA of the newest commit of the default branch with the SHA that it read before. When the SHA
  moves, the store keeps the commits of the push from the commit before, and the runs of the newest commit with their
  jobs and workflow files, as for a push delivery. The first pass after a start takes the commit before from the
  newest commit of the default branch that the store holds.
- [ ] A newest commit that the store holds already as a commit of the default branch changes nothing. A move back to an
  older commit keeps no commit, and two commits with no common ancestor keep the newest commit alone, as for a push
  delivery.
- [ ] A pass reads the open pull requests with the ETag of the answer before. A pull request that opens, opens again,
  or gets a new head commit or a new title is kept with its head commit, which the pass reads with its runs when the
  store does not hold it, as for a `pull_request` delivery.
- [ ] A pull request that the store holds as open and that the open pull requests no longer hold is read alone:
  merged, it is kept as merged with its merge commit; closed with no merge, it leaves the store with its head commit, as
  for a closed delivery. This holds also for a pull request that closed while the board was stopped.
- [ ] Each write of a pull request goes through the guard of the backfill, so a backfill in progress does not write
  over it or delete it.
- [ ] A refused read of the commits of a push, or of the head commit of a pull request, keeps none of it, marks the
  repository to backfill, and the next pass reads it again. A pass that keeps a push or a pull request sends an update
  to the open pages of the repository.
- [ ] On a store that a board with webhooks filled, the first pass in the poll mode keeps each push and each change of
  a pull request that GitHub made while the board was stopped, and every row of the store stays.

**Affected Files/Modules:**
- `internal/server/repository_poller.go` — the newest commit and the open pull requests in each pass
- `internal/server/repository_poller_test.go` — groups for pushes and pull requests
- `internal/server/setup_test.go` — answers of the fake GitHub for the commit SHA and the open pull requests

**Patterns to Follow:**
- `internal/server/worker.go:214-339`
- `internal/server/worker_test.go:712-1053`
- `internal/server/worker_test.go:1054-1669`
- `internal/server/setup_test.go:880-950`
- `task:4`

**Testable:** Yes — through `server.New` and `Run` in the poll mode with a fake GitHub, then the store, the page of
the repository and the stream of updates.

**Certainty:** medium — `internal/server/worker.go:214-339` keeps a push and a pull request; the variation is a push
found from the move of the newest commit, with no commit before that GitHub gives, and a close found when a pull
request leaves the open list.

**Blast radius:** low — rows that GitHub can give again, through the keeps of the worker.

**Verification:** `mise exec -- task test:unit` passes, with `-race`.

**Depends on:** Task 4

### Task 6: Document how a board in the poll mode follows its repositories and moves to webhooks

**Behavior:** `docs/server.md` tells what a pass of the poll reads and keeps, how soon a change shows, what a pass
costs, and how an operator moves a board between the poll mode and webhooks. `docs/design.md` says the same in its
words.

**Acceptance Criteria:**
- [ ] A section of `docs/server.md` on the poll mode tells the pass, its reads, the ETag and the 304, the first pass
  after a start, what each change does (with links to the work of each delivery), and what a refused read does, with
  its log line.
- [ ] "The Page of a Repository" and "Updates With No Reload" say that in the poll mode a change shows after the next
  pass, and that a pass of 20 repositories whose reads take a second each shows a change within 60 seconds; and that
  the worker or the poll sends the update.
- [ ] "The Calls to GitHub" counts the calls of a pass: three reads for each repository and two for each run not
  completed, none of them counted when GitHub answers 304, and the calls of a delivery of the same kind for each
  change.
- [ ] A section "Move a Board Between Webhooks and Polls" tells both moves. To webhooks: while the board polls, turn the
  webhook of the App on, check that its URL is `<public address>/webhooks`, tick the five events, then start the board
  without `--poll`. To polls: start the board with `--poll`, then turn the webhook off. It says that the store keeps
  every row in both moves, that a delivery that comes while the board polls is kept and worked, and what to do for an
  App with no webhook secret.
- [ ] `docs/design.md` "Poll Mode" lists the reads of a pass as the code makes them, and says that the deployments come
  with the view that shows them.
- [ ] Each statement matches the code of tasks 1 to 5.

**Affected Files/Modules:**
- `docs/server.md` — the poll mode, the pages, the calls, the move
- `docs/design.md` — the poll mode

**Patterns to Follow:**
- `docs/server.md:682-891`
- `docs/server.md:441-477`
- `docs/server.md:969-1017`
- `docs/server.md:271-282`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:682-891` describes the work of each delivery in the same words.

**Blast radius:** low — documentation; the steps of the move change settings of the App by hand, and the doc must name
each one.

**Verification:** Read the sections against the code of tasks 1 to 5.

**Depends on:** Task 5

## Summary
- 6 tasks. Tasks 1 to 3 have no dependency between them: the reads of GitHub, the read of the store, and the move of
  the keeps out of the worker. Task 4 joins them for runs and jobs, task 5 adds pushes and pull requests, one task for
  each kind of change, and task 6 documents both and the move.
- Covers AC2 (a new run or job within 60 seconds), AC3 (the pushes, the pull requests, the runs and the jobs of each
  page) and AC5 (the first pass after a start keeps what changed while the board was stopped; the docs tell the move,
  which needs no write to GitHub by the board).
- The 60 seconds holds while a pass ends within 45 seconds: a pass reads one request at a time, each with a timeout of
  10 seconds, so a slow GitHub makes it longer. The docs say so.
- Certainty is high for tasks 2, 3 and 6 and medium for tasks 1, 4 and 5; every task has blast radius low.
