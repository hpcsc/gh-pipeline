## Contents
1. Task 1: Give each job of a run the approval of its environment
2. Task 2: Read the approvals of a run from GitHub
3. Task 3: Keep the approvals of each attempt of a run in the store
4. Task 4: Read the approvals of a run when a job of it starts or ends its wait for approval
5. Task 5: Show the approval of each job in the details of its box
6. Task 6: Tell in docs/server.md and docs/design.md how the board reads, keeps and shows the approvals

## Story Reference

From US-023, "See which approval a run waits for", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-023`).

The details of a job show the approval of its environment. When a job starts to wait for the approval of an
environment, the board reads from GitHub who can approve the deploy, and keeps it. When the wait ends, the board reads
the review: whether the reviewer approved or rejected the deploy, the login of the reviewer, the comment, and the time
of the review. The details of a box of jobs then show, for each approval of its jobs, the environment, the people and
the teams that can approve it, or the review, with a link to the run on GitHub, where a reviewer approves it. The
keeper sends an update after it keeps the approvals, so an open page shows the review with no reload. The store keeps
the approvals in a new table, so the tables get the next version: a store of the version before drops and creates the
tables of the backfill at its first open, and every repository backfills again.

GitHub records no time of a review. The time comes from the deployment that GitHub Actions writes for the waiting job:
its status `waiting` names the job, and the next status comes at the end of the wait (`queued` at an approval, seen live
on aws/aws-cdk deployment 8172383916 and astral-sh/uv deployment 8209222494; `error` when a newer run cancels the
waiting run, seen live on aws/aws-cdk deployment 8223018380).

Story acceptance criteria that this change covers:
- The details of the job name the environment, and the people and the teams that can approve the deploy. They link to
  the run on GitHub, where a reviewer approves it.
- After a reviewer approves or rejects the deploy, the job shows its new state with no reload. The details give the
  name of the reviewer, the time, and the comment of the reviewer.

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
- The graph and the timeline show a job that waits for approval as they do when this change starts: its box shows the
  status `waiting` with the state word "queued", and the timeline draws its wait for approval as a wait for a runner.
- The box of a run, and the details of a run, show no approval.
- The backfill reads no approval. A job that the backfill keeps while it waits shows its approval only after the next
  keep of a job of its run by the worker or the poll.
- A job whose environment the board does not know, from its workflow file or from its deployment, shows no approval.
- The details show no wait timer and no rule of a GitHub App of an environment, only what the two lists of GitHub name.
- The read of the approvals has no stop at a share of the rate limit: it costs 2 calls, and 2 more for each reviewed
  environment, at most 10.
- `gh pipeline`, its JSON document and its watch do not change: they show no approval.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- A job that waits for the approval of an environment has the status `waiting`, no conclusion, and a start time equal
  to its creation time (live: aws/aws-cdk run 46863808031, job 143399752218). The store keeps `waiting` as a status of
  rank 0, as `queued` (`Store.jobRank`, `internal/store/store.go:1722-1731`), and `keepJob` reads the held status before
  it writes (`:673-696`). `Store.KeepJob` gives only the repository and whether the store holds the job (`:647-659`).
- `GET /repos/{owner}/{repo}/actions/runs/{run_id}/pending_deployments` lists each environment that the run waits for,
  with its reviewers: type `User` with a login, or type `Team`. go-github v93 reads it with
  `ActionsService.GetPendingDeployments`, and `RequiredReviewer` unmarshals a user or a team. A list can name no
  reviewer (live: aws/aws-cdk run 46789414402, vercel/next.js run 46136047985).
- `GET /repos/{owner}/{repo}/actions/runs/{run_id}/approvals` lists each review with `state` (`approved` or `rejected`),
  `user.login`, `comment` and the `environments` that it names, and no time. go-github v93 has no method for it, so the
  client makes the request itself, as `getIfChanged` does (`internal/github/client.go:784-802`).
- The statuses of a deployment, newest first, each with `state`, `created_at` and `log_url`: `jobIDOf` finds the job that
  a status names (`client.go:900-918`), and `DeploymentStatusIfChanged` reads the newest status alone (`:629-640`). Each
  refusal of GitHub goes through `explain` (`:804-830`); learning "Plan a read of github.Client and its errors as one
  task".
- The board learns each change of a job through `keeper.KeepJob` (`internal/server/keeper.go:127-136`): the worker calls
  it for a `workflow_job` delivery (`internal/server/worker.go:160-165`), and the poll for each job whose kept form
  changed (`internal/poll/repository_poller.go:729-751`), so one change in the keeper serves both. `keeper.KeepRun`
  reads the jobs of a new run or attempt from GitHub (`keeper.go:40-125`). `keeper.readForKeptDeployment` (`:332-359`)
  and `deployJobs` (`internal/server/deploy_jobs.go:22-63`) are the pattern of a read after a keep, with an update after
  it. The keeper gets a client with `clients.ForRepository`, which takes a `github.Repository`; `Store.Repositories`
  (`store.go:317-323`) gives the repositories of the store.
- The store is at version 9 (`store.go:26`) since commit 4906126, which added the creation time of a job with its version
  test (`internal/store/store_test.go:318-340`). `rebuildOlderTablesIn` (`store.go:1820-1843`) drops the tables of
  `backfillTables` (`:35`) and creates the schema. `keepNewerState` removes the jobs of an earlier attempt (`:594-611`),
  and `Store.Runs` gives each run its jobs (`:843-855`, `:934-963`).
- `pipeline.Deployments.GiveEnvironments` gives a job a value of a second source by its ID
  (`internal/pipeline/deployment.go:90-110`), and `Environment.nameKey` compares the names of environments with no regard
  to case (`internal/pipeline/environment.go:40-43`; learning "GitHub matches environment names with no regard to case").
- The details of a box of jobs (`internal/view/job_details.go:11-69`, `templates/commits.html:95-111`) get the run of
  the box, so `pipeline.Run.ApprovalOf` reaches them with no change of `selectedCommitOf`. Each clock time of the details
  is a `shownTime`, in the time zone of the viewer. Learnings "Plan the template data types of a page of internal/server
  in its design" and "A planned file of template data whose type groups never refer to each other is two files".
- Tests of internal/server run the board in `testing/synctest` on an in-memory listener (learning "A test of
  internal/server runs the board in testing/synctest"). `postJobWith` (`internal/server/worker_test.go:3792-3798`) posts a
  recorded `workflow_job` payload with fields of a test, so a test can give a job the status `waiting`. The fake GitHub
  answers through helper methods in `internal/server/setup_test.go` (`answerJobs` and `answerDeployments`,
  `:1157-1205`).

## Tasks

### Task 1: Give each job of a run the approval of its environment

**Behavior:** `internal/pipeline` holds the approval of an environment in a run: the environment, the reviewers that
can approve it (each a person or a team), and the review once a reviewer answered (approved or rejected, the login of
the reviewer, the comment, and the time). A run holds its approvals, and gives each of its jobs the approval of the
environment of the job.

**Acceptance Criteria:**
- [x] A job takes the approval of its run whose environment is the environment of the job, with no regard to case:
  an approval of `Production` is the approval of a job of `production`.
- [x] A job with no environment, and a job whose environment no approval of its run names, takes no approval.
- [x] Two jobs of one run with different environments, for example two matrix jobs, each take the approval of their own
  environment, and two jobs with one environment take the same approval.
- [x] A run with no approval gives no approval to any of its jobs.

**Affected Files/Modules:**
- `internal/pipeline/approval.go` — new: the approval, the reviewer and the review
- `internal/pipeline/run.go` — the approvals of a run, and the approval of one of its jobs
- `internal/pipeline/run_test.go` — a group for the approval of a job under `TestRun`

**Patterns to Follow:**
- `internal/pipeline/deployment.go:90-110`
- `internal/pipeline/environment.go:40-43`
- `internal/pipeline/run.go:139-157`
- `internal/pipeline/run_test.go:13-66`

**Testable:** Yes

**Certainty:** high — `Deployments.GiveEnvironments` gives a job a value of a second source, and `Environment.nameKey`
compares the names of environments with no regard to case.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Read the approvals of a run from GitHub

**Behavior:** `github.Client` reads the approvals of a run: the environments that GitHub lists as pending with their
reviewers, the reviews of the run, and the time of each review from the statuses of the deployment of its environment.
It gives one approval for each environment that the pending list or a review names.

**Acceptance Criteria:**
- [x] Each environment of the pending list gives an approval with its reviewers in the order of GitHub: a reviewer of
  type `User` by its login, and a reviewer of type `Team` by its name, marked as a team. An environment with no reviewer
  gives an approval with no reviewer, and an empty list gives no approval.
- [x] Each review gives each environment that it names its review: approved for the state `approved` and rejected for
  `rejected`, the login of its user, and its comment, empty when GitHub gives none. An environment that two reviews name
  takes the review that GitHub lists first. An environment that the pending list names takes no review, also when an
  earlier review of the run names it.
- [x] The time of a review is the creation time of the first status after the last `waiting` status of the deployment
  of its environment on the commit of the run whose statuses name a job of that run, by the path rule of `jobIDOf`. An
  environment with no such deployment, or whose deployment has no status after `waiting`, gives its review no time.
- [x] At most 10 environments get the time of their review in one read, in the order of the reviews; the review of any
  other environment has no time.
- [x] A refusal of any of these reads gives the error that `explain` gives: a rate limit as a `RateLimitRefusal`, 401 as
  `ErrTokenRefused`, 403 as `ErrForbidden`, and 404 as `ErrNotFound`.
- [x] A run with no pending environment and no review gives no approval, at a cost of 2 calls.

**Affected Files/Modules:**
- `internal/github/client.go` — the read of the approvals of a run, with the reviews through a request of the client
- `internal/github/client_test.go` — a group for the approvals under `TestClient`

**Patterns to Follow:**
- `internal/github/client.go:589-604`
- `internal/github/client.go:629-640`
- `internal/github/client.go:784-830`
- `internal/github/client.go:890-918`
- `internal/github/client_test.go:2829-2907`
- `internal/github/client_test.go:2960-3024`

**Testable:** Yes

**Certainty:** low — the design is what the task decides: GitHub records no time of a review, and the order of the
statuses of a deployment that gives it was seen live for an approval and a cancel, but not for a rejection.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Keep the approvals of each attempt of a run in the store

**Behavior:** The store keeps the approvals of the attempt of a run that it holds, gives each run its approvals, and
tells the keeper when the approvals of a run must be read from GitHub: at the keep of a job, and when the keeper asks
for a run that it kept. The tables take the next version.

**Acceptance Criteria:**
- [x] A keep of approvals for a run that the store holds at that attempt keeps them, and the runs of the commit give
  them back, each with its environment, its reviewers in their order, each team still a team, and its review with its
  comment and its time.
- [x] A keep holds one whole read of the attempt, with no regard to case: an environment that the read lists as pending
  takes the reviewers of the read, is pending, and keeps the review that the store held; an environment that a review
  names takes the review, is no longer pending, and keeps the reviewers that the store held when the review gives
  none; an environment that the read does not name keeps its reviewers and its review, and is no longer pending.
- [x] A keep of approvals for a run that the store does not hold, or holds at another attempt, keeps nothing.
- [x] A newer attempt of a run removes the approvals of the earlier attempt. A run that leaves the store takes its
  approvals with it: the deletion of old runs, a commit that leaves, and a repository that leaves.
- [x] An attempt of a run must read its approvals when it holds a job in the status `waiting` and no pending
  environment, or holds a pending environment and no job in the status `waiting`. The store tells this for an attempt
  that it holds when the keeper asks, so a new run that the store kept with a job in the status `waiting` tells to
  read, and a run whose waiting job has a pending environment tells no read.
- [x] The keep of a job gives the repository and the commit of its run, and tells to read the approvals of the run when
  its attempt must read them after the keep, or when the keep moved the job out of the status `waiting` while the store
  holds a pending environment for that attempt, or holds no review from after the creation of the job. A keep that
  leaves the status as it was while a pending environment is held, a keep that the rank of the held state refuses, and
  a keep of a job of a run that the store does not hold tell no read.
- [x] `Store.KeepRun` keeps its signature, so the callers of the keep of a run in the tests of internal/server and
  internal/poll do not change.
- [x] The tables of version 10 are the first with the approvals: a store of version 9 or older drops and creates the
  tables of the backfill, the approvals with them, keeps its installations, repositories and deliveries, and every
  repository backfills again; a store of version 10 keeps its approvals at open. When the version on main is above 9
  when this task starts, the approvals take the next version instead, and the version tests say so.

**Affected Files/Modules:**
- `internal/store/store.go` — the table of approvals, the version, the keep of approvals, the approvals of each run,
  the report of the keep of a job, and whether a run waits for its approvals to be read
- `internal/store/store_test.go` — groups for the keep of approvals, the report of the keep of a job, the runs that
  wait for their approvals to be read, and the version
- `internal/server/keeper.go` — takes the report of the keep of a job where it took the repository and the mark of a
  held run, with no read of GitHub yet, so the build stays green

**Patterns to Follow:**
- `internal/store/store.go:89-103`
- `internal/store/store.go:525-620`
- `internal/store/store.go:647-696`
- `internal/store/store.go:843-855`
- `internal/store/store.go:934-963`
- `internal/store/store.go:1820-1843`
- `internal/store/store_test.go:81-120`
- `internal/store/store_test.go:318-340`
- `internal/store/store_test.go:1985-2040`

**Testable:** Yes

**Certainty:** high — commit 4906126 added a column of the table of jobs with a new version and its test, and
`keepNewerState` removes the jobs of an earlier attempt.

**Blast radius:** high — a schema migration: the first start of a board on the new version drops and creates the
tables of the backfill and backfills every repository again, and a server of version 9 then refuses the store.

**Verification:** tests pass

**Depends on:** Task 1

### Task 4: Read the approvals of a run when a job of it starts or ends its wait for approval

**Behavior:** When the keep of a job tells to read the approvals of its run, or when the store tells it for a new run
or attempt that the keeper kept with the jobs that it read, the keeper reads the approvals from GitHub, keeps them, and
sends an update to each open page of the repository. The worker and the poll both reach this through the keeper.

**Acceptance Criteria:**
- [x] A `workflow_job` delivery that moves a job of a held run into the status `waiting` makes the worker read the
  approvals of the run, and the store then holds the approval of its environment with its reviewers.
- [x] A later delivery that moves the job out of `waiting` reads the approvals again, and the store then holds the
  review of its environment with its time, and the reviewers that it held.
- [x] A new run or attempt whose jobs the worker reads with a job in the status `waiting` gets its approvals read in
  the same keep.
- [x] A second job of the same attempt that starts to wait while the store holds a pending environment reads nothing,
  and neither does a delivery that repeats the status `waiting`. When GitHub lists no pending environment for
  an attempt with a waiting job, the next keep of a job of that attempt reads again.
- [x] After the keep of the approvals, each open stream of the repository gets an update, so an open page shows the
  review and the new state of the job with no reload.
- [x] When GitHub refuses the read, the store keeps the job as the delivery gives it, the log names the repository, the
  run and the cause, the delivery counts as worked, and the repository is not marked to backfill.
- [x] A job of a repository that the store no longer holds reads nothing.

**Affected Files/Modules:**
- `internal/server/keeper.go` — the read and the keep of the approvals after the keep of a job or a run
- `internal/server/worker_test.go` — tests in the groups `workflow_job`, `new run` and `updates`
- `internal/server/setup_test.go` — answers of the fake GitHub for the pending list, the reviews, and the deployments
  and statuses of a commit

**Patterns to Follow:**
- `internal/server/keeper.go:40-136`
- `internal/server/keeper.go:303-359`
- `internal/server/deploy_jobs.go:22-63`
- `internal/server/worker_test.go:370-458`
- `internal/server/worker_test.go:763-790`
- `internal/server/worker_test.go:3423-3460`
- `internal/server/setup_test.go:1157-1205`
- The tests run in `testing/synctest`, as each test of `TestWorker` does, so no test waits on the real clock.

**Testable:** Yes

**Certainty:** medium — `keeper.readForKeptDeployment` reads GitHub after a keep and sends an update; the variation is a
read that the report of the keep of a job starts, on a path that read nothing before, and a refused read that marks no
backfill.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2, Task 3

### Task 5: Show the approval of each job in the details of its box

**Behavior:** The details of a box of jobs show each approval of its jobs once: the environment, who can approve it
while the job waits, or the review once a reviewer answered, with a link to the run on GitHub.

**Acceptance Criteria:**
- [x] The details of a box whose job has the approval of its environment show the environment, and a link to the run
  on GitHub, where a reviewer approves the deploy.
- [x] While the job has the status `waiting`, the approval shows "Waits for approval" and who can approve it: each
  person by login, then each team by name, in the order of GitHub. An approval with no reviewer says that GitHub names
  no reviewer that the board can read. A box of two jobs of one environment shows the wait when one of them waits.
- [x] An approval with a review shows "Approved by" or "Rejected by" with the login of the reviewer, the time of the
  review as a time of the board, in the time zone of the viewer, and the comment. A review with no comment shows no
  comment, and a review with no time shows no time.
- [x] A job that left its wait, whose approval has no review, shows that its wait ended with no review.
- [x] A box of more than one job shows each approval of its jobs once, in the order of the jobs: two jobs of one
  environment show it once. A box whose jobs have no approval shows no approval.
- [x] Each environment, login, team name and comment from GitHub shows as text, never as markup.
- [x] The approval stands in the details, which each update swaps, so a review that the board keeps after the page
  loaded shows at the next update.

**Affected Files/Modules:**
- `internal/view/job_details.go` — the approvals of the details of a box of jobs
- `internal/view/templates/commits.html` — the approval in the details of a box of jobs
- `internal/view/commits_view_test.go` — tests in the group `details`

**Patterns to Follow:**
- `internal/view/job_details.go:11-69`
- `internal/view/templates/commits.html:95-111`
- `internal/view/commits_view_test.go:3724-3742`
- `internal/view/commits_view_test.go:4055-4077`
- `internal/view/commits_view_test.go:4078-4160`

**Testable:** Yes

**Certainty:** high — the details of a box of jobs show rows from the run of the box, with each clock time as a
`shownTime`.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1, Task 3

### Task 6: Tell in docs/server.md and docs/design.md how the board reads, keeps and shows the approvals

**Behavior:** The docs say when the board reads the approvals of a run, what the store keeps, and what the details of a
job show.

**Acceptance Criteria:**
- [x] "The Store" of `docs/server.md` has the row of the table `approvals`, names it among the rows that leave with a
  run and with a repository, and says that the tables of the new version are the first with the approvals, so the first
  start on it backfills each repository again and a server of the version before refuses the store.
- [x] "The Work of a Delivery" says that a `workflow_job` delivery that moves a job into or out of the status `waiting`
  reads the approvals of its run, at its cost in calls, and gives the log line of a refused read; "A New Run" says the
  same for a new run with a job in that status. The poll keeps each job "as for a `workflow_job` delivery", so "The
  Poll of the Repositories" needs no change.
- [x] "The Details of a Run or a Job" describes the approval: the environment, who can approve it, the review with its
  time and its comment, a wait that ended with no review, and the link to the run on GitHub. It says where the time of
  a review comes from, that a job that the backfill keeps while it waits shows its approval after the next keep of a
  job of its run, and that `gh pipeline` shows no approval.
- [x] "The Data From GitHub" of `docs/design.md` has rows for the pending list of a run, the reviews of a run and the
  statuses of a deployment, and "The Store" has the row of the table `approvals`.
- [x] Each sentence that says the board sends an update after a keep stays true.

**Affected Files/Modules:**
- `docs/server.md` — "The Store", "The Work of a Delivery", "A New Run" and "The Details of a Run or a Job"
- `docs/design.md` — "The Data From GitHub" and "The Store"

**Patterns to Follow:**
- `docs/server.md:477-602`
- `docs/server.md:1668-1790`
- `docs/server.md:1383-1455`
- `docs/design.md:39-63`
- `docs/design.md:405-443`

**Testable:** No

**Certainty:** high — each section has rows and sentences of the same kind for the deploy jobs and the creation time of
a job.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 to 5

**Depends on:** Task 4, Task 5

## Summary

- 6 tasks. The rule of a job's approval comes first because the read, the store and the details all use its types.
  The read of GitHub and the store follow it apart, so each lands with its own tests, and the keeper joins them. The
  details come after the store, because their tests keep approvals in it. The docs come last.
- Story criteria covered: the details name the environment, the people and the teams that can approve the deploy, and
  link to the run on GitHub (tasks 2, 3, 4 and 5); after a review, the job shows its new state with no reload, and the
  details give the name of the reviewer, the time and the comment (tasks 2, 3, 4 and 5).
- Task 2 is low certainty: the time of a review comes from the order of the statuses of a deployment, which GitHub does
  not document. Task 3 is high blast radius: the new version backfills every repository again.
- Every new method of `store.Store` is in task 3 (learning "A store method that a later task adds puts store.go in two
  task commits"), and every read of `github.Client` with its errors is in task 2. Task 3 changes only the line of
  `internal/server/keeper.go` that takes the report of the keep of a job, so the build stays green; task 4 adds the
  reads around it.
