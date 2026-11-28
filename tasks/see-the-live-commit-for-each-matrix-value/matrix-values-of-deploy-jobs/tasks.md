## Contents
1. Task 1: Read the deploy job that the status of a deployment names
2. Task 2: Keep the deploy job of each deployment in the store, and give its matrix values at each read
3. Task 3: Keep the newest successful deployment of each deploy job name through the trim
4. Task 4: Read the deploy jobs of the deployments in the backfill
5. Task 5: Read the deploy jobs in the keep of a deployment status
6. Task 6: Document the deploy job of each deployment

## Story Reference

From US-014, "See the live commit for each matrix value", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-014`).

GitHub writes one deployment record for each job of GitHub Actions that names an environment, so a matrix of three
workers that deploys to one environment writes three records. A deployment record does not name its job, but each
status of it does: the `log_url` of the status is the address of the job on GitHub, for example
`https://github.com/cli/cli/actions/runs/45714863374/job/139561250524`. This change makes the board keep, for each
deployment, its deploy job: the job that the status names, the name of that job, and the workflow file of its run. The
store then gives each deployment the matrix values that the name rule reads from the job name, the same rule that
finds the YAML key of a job on the commits view. The board reads the deploy job in each mode: in the backfill, and in
the keep of a deployment status, which the worker calls for a webhook and the poll calls in the poll mode and the local
mode.

Story acceptance criteria that this change covers:
- The board reads the matrix value from the job name, with the same name rule that finds the YAML key. (The store gives
  the matrix values of each deployment; the rows of the environments page do not use them yet.)
- When a matrix job deploys to an environment, each matrix value gets its own row, for example `workers · invoices`.
  (The store keeps the newest successful deployment of each deploy job name, so that the deployment of each matrix
  value stays.)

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
- The environments page and the commit list show one row and one Live chip for each environment, as before. Nothing
  that a person sees groups deployments by their matrix values.
- The backfill reads the statuses of the deployments of an environment newest first until the first success, at most
  10, as before. The poll keeps the new deployments of a pass as before.
- The board takes the job of a deployment only from the `log_url` or the `target_url` of its newest status. It reads no
  job from the payload, the task or the description of the deployment, and links no `workflow_job` delivery to a
  deployment.
- The board shows no job name on any page.
- The store keeps no matrix value: it keeps the job name and the workflow file, and the read applies the name rule each
  time.

**Deferred:**
- The rows of the environments page and the Live chips for each matrix value.

## Codebase Context

- `pipeline.Deployment` (`internal/pipeline/deployment.go:17-28`) holds a deployment with its newest status. Both
  readers of a status map it through `deploymentWithStatus` (`internal/github/client.go:713-718`): the REST read
  `Client.DeploymentStatusIfChanged` (`client.go:454-465`) and the webhook reader `github.ReadDeploymentChange`
  (`internal/github/deployment_change.go:16-33`). go-github's `DeploymentStatus` has `LogURL` and `TargetURL`; its
  `DeploymentStatusEvent` decodes no job and no run of the delivery.
- Checked live on cli/cli on 2026-11-29 with `gh api`: each status of a deployment that GitHub Actions creates, `waiting`,
  `queued`, `in_progress`, `success`, and the `inactive` that GitHub writes itself, has `log_url` and `target_url` both
  `https://github.com/cli/cli/actions/runs/<run ID>/job/<job ID>`. The deployment has `payload: {}`, `task: deploy` and
  no description. `GET /repos/{o}/{r}/actions/jobs/{job_id}` gives the name, `run_id`, `run_attempt` and `head_sha` of
  the job; `GET /repos/{o}/{r}/actions/runs/{run_id}` gives the `path` of the workflow file. Three separate jobs of one
  run (`linux`, `windows`, `release`) each wrote their own deployment to `production`, each named by its own job.
- `Client.RunIfChanged(ctx, runID, etag)` (`client.go:377-385`) reads one run by its ID as a `github.RunOfCommit` with
  its head SHA and its workflow path. `Client.WorkflowFiles(ctx, sha, paths)` (`client.go:306-339`) reads the workflow
  files of a commit and gives none for a 404. `github.JobChange` (`internal/github/job_change.go:11-19`) is a job with
  its run ID and attempt, from the REST answers and from a `workflow_job` delivery. `Client.explain`
  (`client.go:629-656`) maps a 404 to `ErrNotFound`, a 401 to `ErrTokenRefused`, a 403 to `ErrForbidden`, and a refusal
  for the rate limit to a `RateLimitRefusal`.
- The name rule is `workflow.Workflow.YAMLJobOf` (`internal/workflow/workflow.go:52-59`, `:117-140`): each `${{ … }}` of
  the name of a YAML job is a wildcard, a matrix job with no expression also matches `<name> (<values>)`, the wildcard of
  a called workflow is not a matrix value, and the matrix values are joined with ", ". `github.WorkflowFile.giveYAMLJobs`
  (`internal/github/workflow_file.go:21-34`) parses one file and gives each job its YAML key and its matrix values;
  `WorkflowFiles.GiveYAMLJobs` (`:49-58`) applies it to the runs of one commit for the commits view
  (`internal/server/commits_view.go:237`).
- The store (`internal/store/store.go`) is at tables version 5 (`:26`). A version step drops and creates the tables of
  the backfill (`backfillTables`, `:33`; `rebuildOlderTablesIn`, `:1341-1365`), so every repository backfills again at
  the first start after it. The table `deployments` (`:115-130`) keys a deployment by repository and ID, with the
  environment, the SHA, the ref, the newest status and the commits behind. `KeepDeployments` (`:885-921`) takes a
  status only when its ID is greater, then trims each environment of the keep to its 100 newest deployments
  (`trimmedDeployments`, `:28-29`; `unneededCommitsOfTrimmedDeploymentsStatement` and `trimDeploymentsStatement`,
  `:1312-1327`). `KeepDeployedCommit` (`:923-938`) checks the deployment inside the write lock and gives kept = false
  when the store no longer holds it. `Deployments` (`:951-993`) reads every deployment of a repository, newest first.
- The table `jobs` (`store.go:86-98`) holds each job of a run that the store keeps, by job ID, with its name; the table
  `runs` (`:66-85`) holds the workflow path and `workflow_blob_sha`, which names a row of `workflow_files` (`:99-105`).
  `keepRuns` (`:425-441`) keeps the workflow files before the runs; `workflowFiles` (`:832-855`) reads the files of the
  runs of one commit. The backfill keeps the runs of the 50 newest commits of the default branch and of the open pull
  requests before it reads the deployments (`internal/server/backfiller.go:116-241`), and `liveCommits` keeps the runs
  of each live commit.
- `liveCommits` (`internal/server/live_commits.go:15-133`) is the shape of a read for each deployment: `toRead` takes
  the deployments that need the read, at most 50 and newest first, with one warning line that names read and
  left_out; `keep` reads GitHub and keeps through the store, and gives a refusal of GitHub as readErr and an error of
  the store as err. The backfill calls it after `keepDeployments` (`backfiller.go:225-241`), and a refused read stops
  the backfill there. `keeper.KeepDeployment` (`internal/server/keeper.go:249-284`) keeps the deployment, sends an
  update, reads the live commits, sends one more update, and marks the repository to backfill after a refused read. The
  worker calls it for a `deployment_status` delivery, and `poll.Keeper` takes it for the poll mode and the local mode.
- The fake GitHub of internal/server answers each status of `fakeGitHub.answerDeployments` with no `log_url`
  (`internal/server/setup_test.go:1164-1188`), and the fake of internal/poll does the same
  (`internal/poll/fake_github_test.go:250-265`). So the tests of the backfill and of the poll read no deploy job until a
  test names one. The recorded payload `internal/github/testdata/deployment_status_success.json` has the `log_url`
  `https://github.com/octo-org/payments/actions/runs/30434010/job/86201300`, so the tests of the group
  `deployment_status` of `TestWorker` (`internal/server/worker_test.go:2104-2330`) read the job 86201300.
- Words: the deploy job of a deployment is the job of GitHub Actions that its newest status names. "Matrix values" is
  the word of `pipeline.Job.MatrixValues` for the same thing.

## Tasks

### Task 1: Read the deploy job that the status of a deployment names

**Behavior:** `pipeline.Deployment` gets `JobID`: the ID of the job that the newest status of the deployment names.
Both readers of a status take it from the `log_url` of the status, or from the `target_url` when the `log_url` is
empty. `Client.Job` reads one job of the repository by its ID and gives its name, its run ID and the attempt of its run.

**Acceptance Criteria:**
- [x] A status whose `log_url` has the path `/<owner>/<name>/actions/runs/<run ID>/job/<job ID>` gives the deployment
  that job ID, in the answer of `Client.DeploymentStatusIfChanged` and in the change of `github.ReadDeploymentChange`.
  The recorded payload gives the job 86201300.
- [x] A status with an empty `log_url` takes the job ID from its `target_url`.
- [x] A status whose URL has another path gives the job ID 0: an empty URL, a path with no `job` part, a job part that
  is not a number, and a path with more parts after the job ID. Each of these cases has its own test, so that no mutant
  of the check lives.
- [x] A deployment with no status keeps the job ID 0.
- [x] `Client.Job` gives the name, the run ID and the attempt of the run of a job as a `github.JobChange`. A 404 gives
  found = false with no error. A 401, a 403 and a refusal for the rate limit give the errors that the other reads of
  the client give for them.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — the field `JobID`
- `internal/github/client.go` — `Client.Job`; `deploymentWithStatus` takes the job ID from the URLs of the status
- `internal/github/client_test.go` — a group `job`, and cases of the group `deployment status if changed`
- `internal/github/deployment_change_test.go` — the job ID of the recorded payload, and the cases of the URL

**Patterns to Follow:**
- `internal/github/client.go:377-385`
- `internal/github/client.go:55-69`
- `internal/github/client.go:629-656`
- `internal/github/client.go:703-718`
- `internal/github/client_test.go:1623-1635`
- `internal/github/client_test.go:2249-2380`
- `internal/github/deployment_change_test.go:15-60`
- `tasks/learnings.md`, "Plan a read of github.Client and its errors as one task"
- `tasks/learnings.md`, "A reader of internal/github reads a go-github payload only through its Get methods"
- `tasks/learnings.md`, "A token that cannot read a repository gets a 404 or a 403 that is not a rate limit"
- `tasks/learnings.md`, "A new GitHub dependency is not low certainty by itself"

**Testable:** Yes

**Certainty:** medium — `Client.RunIfChanged` (`client.go:377-385`) reads one item by its ID with the error map of
`explain`; the variation is an ID that the board takes from the URL of a status, whose shape was checked live only on
github.com.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/github/ ./internal/pipeline/` passes.

**Depends on:** None

### Task 2: Keep the deploy job of each deployment in the store, and give its matrix values at each read

**Behavior:** The tables step to version 6. The table `deployments` gets the columns of the deploy job: the job ID, the
run ID, the job name, the workflow path and the hash of the workflow file. `KeepDeployments` keeps the job ID of the
status, and when the store holds that job as a job of a run that it keeps, with a workflow file, it takes the job name,
the run and the workflow file in the same write. `Store.KeepDeployJob` keeps the deploy job that the board read for one
deployment. `Store.WorkflowFileOfRun` gives the workflow path and file of a run. `Store.Deployments` gives each
deployment its `JobID`, `JobToRead` and `MatrixValues`: the matrix values that the name rule gives the job name in the
workflow file of its run, through `github.WorkflowFile.GiveYAMLJobs`.

**Acceptance Criteria:**
- [x] The first open of a store of version 5 drops and creates the tables of the backfill, so each repository needs a
  backfill again; a store of version 6 opens with its rows; a store of version 7 does not open.
- [x] `KeepDeployments` keeps the job ID of the status. A later status of the same deployment keeps the held job ID and
  the held deploy job, also a later status that names no job. A held deployment with no job ID takes the job ID of a
  later status that names one.
- [x] A deployment whose job the store holds, as a job of a run that the store keeps with a workflow file, is kept with
  the job name, the run ID, the workflow path and the hash of the file, with no call to GitHub, and `JobToRead` is
  false.
- [x] A deployment with a job ID whose job the store does not hold, or whose run the store holds with no workflow file,
  has `JobToRead` true until `KeepDeployJob`. A deployment with no job ID has `JobToRead` false and no matrix values.
- [x] `KeepDeployJob` keeps the job name, the run ID, the workflow path and the workflow file, and `JobToRead` becomes
  false. A job that GitHub does not give, and a run or a file that GitHub does not give, keep the deploy job as read
  with no matrix values. `KeepDeployJob` of a deployment that the store does not hold keeps nothing and gives no error,
  with the check inside the write lock: a test that holds the write lock with another connection proves it.
- [x] `WorkflowFileOfRun` gives the workflow path and file of a run that the store keeps, also of an earlier attempt,
  and of a run whose file the deploy job of another deployment holds. A run of another repository, and a run that the
  store holds with no file, give found = false.
- [x] `Deployments` gives the matrix values by the name rule: the YAML job `Deploy ${{ matrix.service }} to workers`
  and the job name `Deploy invoices to workers` give `invoices`; a matrix job with no expression in its name and the
  job name `release (invoices, eu)` give `invoices, eu`; a job of no matrix, and a job name that no YAML job matches,
  give none. It parses each workflow file once for one read.
- [x] A read that fails between two rows gives the error, as the other reads of the store do.
- [x] The expected deployments of the group `deployment_status` of `TestWorker` hold the job of the recorded payload,
  with `JobToRead` true, because no code reads the deploy job from GitHub yet.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — the fields `JobToRead` and `MatrixValues`
- `internal/github/workflow_file.go` — `WorkflowFile.GiveYAMLJobs`, the exported form of `giveYAMLJobs`
- `internal/store/store.go` — version 6, the columns, `KeepDeployments`, `KeepDeployJob`, `WorkflowFileOfRun`,
  `Deployments`
- `internal/store/store_test.go` — the groups `open`, `keep deployments`, `deployments`, and new groups
  `keep deploy job` and `workflow file of run`
- `internal/server/worker_test.go` — the expected deployments of the group `deployment_status`

**Patterns to Follow:**
- `internal/store/store.go:26-33`
- `internal/store/store.go:885-938`
- `internal/store/store.go:951-993`
- `internal/store/store.go:425-441`
- `internal/store/store.go:832-855`
- `internal/store/store.go:1337-1365`
- `internal/store/store_test.go:25-120`
- `internal/store/store_test.go:3452-3965`
- `internal/github/workflow_file.go:21-58`
- `tasks/learnings.md`, "A store transaction that reads before it writes ignores busy_timeout"
- `tasks/learnings.md`, "A store test of a write-lock race runs in testing/synctest"
- `tasks/learnings.md`, "A view whose column fails on one row kills the rows.Err mutant of a store read"
- `tasks/learnings.md`, "A store over modernc.org/sqlite is not low certainty by itself"
- `tasks/learnings.md`, "A new argument of a store keep method changes the tests of internal/server and internal/cli"
- `tasks/learnings.md`, "Bound the work that a stored workflow file can cause on a page"

**Testable:** Yes

**Certainty:** medium — `KeepDeployedCommit` (`store.go:923-938`) checks a deployment inside the write lock, `keepRuns`
(`store.go:425-441`) keeps the workflow files that runs name by hash, and `rebuildOlderTablesIn`
(`store.go:1341-1365`) is the version step; the variation is a keep that takes columns from the tables `jobs` and
`runs` in the same write, and a read that applies the name rule of internal/github to each row.

**Blast radius:** high — a version step from 5 to 6 drops and refills the tables of the backfill of every board at its
first start, so every repository backfills again.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/ ./internal/github/ ./internal/server/` passes.

**Depends on:** Task 1

### Task 3: Keep the newest successful deployment of each deploy job name through the trim

**Behavior:** The trim of `KeepDeployments` keeps the 100 newest deployments of each environment, as before, and also
keeps the newest deployment of each deploy job name of that environment whose status is `success` or `inactive`. So the
deployment of a matrix value that deploys less often than the others stays in the store.

**Acceptance Criteria:**
- [x] Of an environment with more than 100 deployments, a deployment beyond the 100 newest stays when it is the newest
  deployment of its deploy job name with the status `success` or `inactive`. An older deployment of the same job name
  with the status `success` goes.
- [x] Beyond the 100 newest, a deployment with no job name, a deployment whose deploy job is to read, and a deployment
  of a job name with the status `failure` go, as before.
- [x] The commit of a deployment that the trim keeps stays. The commit of a trimmed deployment goes when no other
  deployment and no open pull request names it, as before.
- [x] The trim of one environment keeps each deployment of another environment, also one of the same job name.

**Affected Files/Modules:**
- `internal/store/store.go` — `trimmedDeployments` and the two statements of the trim
- `internal/store/store_test.go` — the group `keep deployments`

**Patterns to Follow:**
- `internal/store/store.go:28-29`
- `internal/store/store.go:1312-1327`
- `internal/store/store_test.go:3452-3723`
- `tasks/learnings.md`, "A removal of commits in a keep removes only the rows that the keep orphans"

**Testable:** Yes

**Certainty:** medium — the trim statements (`store.go:1312-1327`) select the deployments beyond the 100 newest of an
environment; the variation is a row of each job name that the selection keeps.

**Blast radius:** high — it changes which deployments, and which commits of trimmed deployments, the store deletes.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/` passes.

**Depends on:** Task 2

### Task 4: Read the deploy jobs of the deployments in the backfill

**Behavior:** A new type `deployJobs` of internal/server reads the deploy jobs that the store holds as to read. `toRead`
gives at most 50 deployments of a repository whose deploy job is to read, the newest first. `keep` reads the job with
`Client.Job`; takes the workflow file of its run from `Store.WorkflowFileOfRun`, or else reads the run with
`Client.RunIfChanged` and the workflow file at the head SHA of the run with `Client.WorkflowFiles`, each run once in one
keep; and keeps each deploy job with `Store.KeepDeployJob`. The backfill calls it after the deployments and before the
live commits.

**Acceptance Criteria:**
- [ ] After the deployments, the backfill reads the deploy job of each deployment whose job the store does not hold:
  the job, the run, and the workflow file at the head SHA of the run. The store keeps them, and the deployment gives the
  matrix values of its job.
- [ ] A deployment whose job the store holds as a job of a backfilled run costs no read.
- [ ] Two deployments of one run read the run and the workflow file once. A run whose workflow file the deploy job of
  another deployment holds costs only the read of the job.
- [ ] A job that GitHub answers with 404 keeps the deploy job as read with no name. A run or a workflow file that GitHub
  answers with 404 keeps the job with no file. In each case the backfill goes on and finishes.
- [ ] A refused read of a job, a run or a file stops the backfill, as each refused read does, and the repository needs a
  backfill again. In the local mode, these reads stop at one half of the rate limit of the token, as the other reads
  of the backfill do.
- [ ] The backfill reads the deploy jobs of at most 50 deployments, the newest first, and logs once
  `msg="the board reads the deploy jobs of only some deployments of a repository: the newest first"` with the
  repository, read=50 and left_out.
- [ ] A deployment that leaves the store while the backfill reads its job keeps nothing, and the backfill finishes.
- [ ] A store that refuses the keep of a deploy job stops the backfill, and the repository needs a backfill again.
- [ ] The deploy jobs come before the live commits: a test sees the request of the job before the request of the
  commit of the live deployment.

**Affected Files/Modules:**
- `internal/server/deploy_jobs.go` — new: `deployJobs`, `newDeployJobs`, `toRead`, `keep`
- `internal/server/backfiller.go` — the field `deployJobs`, and its call after the deployments
- `internal/server/backfiller_test.go` — the deploy jobs in the group `backfill`
- `internal/server/setup_test.go` — `answerDeployments` gives the status of a deployment with a job ID the `log_url` of
  that job; new methods of `fakeGitHub` that answer the read of a job and of a run, with their request helpers

**Patterns to Follow:**
- `internal/server/live_commits.go:15-133`
- `internal/server/backfiller.go:225-241`
- `internal/server/backfiller.go:296-317`
- `internal/server/backfiller_test.go:721-1068`
- `internal/server/setup_test.go:1164-1188`
- `internal/server/setup_test.go:1396-1422`
- `tasks/learnings.md`, "A backfill read for each item of a GitHub list needs a bound and an order"
- `tasks/learnings.md`, "A helper of the fake GitHub of internal/server is a method in setup_test.go"
- `tasks/learnings.md`, "Make the store fail in a test with a SQLite trigger or a renamed table"
- `tasks/learnings.md`, "A trigger that spoils a row for a server test must spoil it on update too"
- `tasks/learnings.md`, "A fake GitHub of internal/server returns the error of a cancelled request context"
- `tasks/learnings.md`, "A test of internal/server runs the board in testing/synctest, on an in-memory listener"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock, and no test takes more than 5 seconds.

**Testable:** Yes

**Certainty:** medium — `liveCommits` (`live_commits.go:15-133`) is a read for each deployment in the backfill, with a
bound, an order, a warning and a keep that checks the row; the variation is three reads, with a lookup in the store for
each run between them.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** Task 1, Task 2

### Task 5: Read the deploy jobs in the keep of a deployment status

**Behavior:** `keeper.KeepDeployment` keeps the deployment and sends an update, as before. Then it reads the deploy
jobs through `deployJobs`, then the live commits, as before, and sends one more update after those reads. The worker
calls it for a `deployment_status` delivery, and the poll calls it through `poll.Keeper` in the poll mode and the local
mode.

**Acceptance Criteria:**
- [ ] A `deployment_status` delivery whose job the store holds reads no job from GitHub, and the store keeps the
  deployment with its deploy job.
- [ ] A delivery whose job the store does not hold makes the worker read the job, the run and the workflow file, the
  store keeps them, and the open pages of the repository get one more update after the reads.
- [ ] The open pages get the first update before any read of GitHub, also of the deploy job.
- [ ] The keep reads the deploy jobs before the live commits.
- [ ] When GitHub refuses the read of a deploy job, the store keeps the deployment as the delivery gives it, the log
  names the repository, the delivery and the cause, the keeper marks the repository to backfill, and the delivery
  counts as worked.
- [ ] When the store refuses the mark to backfill after that refusal, the worker tries the delivery again, and the
  repository is marked when the store works again.
- [ ] The expected deployments of the group `deployment_status` hold the deploy job of the recorded payload as read,
  with `JobToRead` false.

**Affected Files/Modules:**
- `internal/server/keeper.go` — the field `deployJobs`, and `KeepDeployment`
- `internal/server/worker_test.go` — the group `deployment_status`

**Patterns to Follow:**
- `internal/server/keeper.go:249-284`
- `internal/server/worker_test.go:2104-2330`
- `internal/server/worker_test.go:740-770`
- `task:4`
- `tasks/learnings.md`, "Prove that a keep sends its update before a read of GitHub with holdingGitHub"
- `tasks/learnings.md`, "Each delivery kind of the worker needs a test of a store error at the mark to backfill"
- `tasks/learnings.md`, "A mutant that leaves a delivery unworked times out in the tests of the worker"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock, and no test takes more than 5 seconds.

**Testable:** Yes

**Certainty:** medium — `KeepDeployment` (`keeper.go:249-284`) keeps first, sends an update, then reads the live commits
and marks the repository to backfill after a refusal; the variation is one more stage of reads before the live commits.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/ ./internal/poll/` passes.

**Depends on:** Task 4

### Task 6: Document the deploy job of each deployment

**Behavior:** `docs/server.md` tells that the board keeps the deploy job of each deployment, where it reads it, what it
costs, and what the trim keeps.

**Acceptance Criteria:**
- [ ] "The Store" names the deploy job that the store keeps for each deployment, and that the trim keeps the newest
  deployment of each deploy job name with the status `success` or `inactive`.
- [ ] "A Deployment Status", "The Poll of the Repositories" and "The Backfill" tell when the board reads the deploy job,
  that it reads it before the live commits, the bound of 50 with its log line, and what a 404 and a refusal do.
- [ ] "The Calls to GitHub" gives the calls of the deploy jobs: none for a job that the store holds, 1 for the job, and
  2 for the run and the workflow file of a run whose file the store does not hold.
- [ ] The text that tells what the first start after a step of the tables backfills names tables version 6.
- [ ] A search of `docs/server.md` for "the page of each", "takes its commits", "keeps no commits" and "comes into the
  store only" finds no list that the deploy job makes short.

**Affected Files/Modules:**
- `docs/server.md` — "The Store", "A Deployment Status", "The Poll of the Repositories", "The Backfill", "The Calls to
  GitHub"

**Patterns to Follow:**
- `docs/server.md:475-556`
- `docs/server.md:1459-1506`
- `docs/server.md:1793-1990`
- `tasks/learnings.md`, "A new page or table of the board makes the lists of docs/server.md short"
- `tasks/learnings.md`, "A poll-mode change makes statements of docs/server.md false that were true only with webhooks"

**Testable:** No

**Certainty:** high — `docs/server.md` has a section for each part that this change touches (`docs/server.md:475-556`,
`:1459-1506`, `:1793-1990`).

**Blast radius:** low

**Verification:** A read of the changed sections against the code of Tasks 1 to 5.

**Depends on:** Task 5

## Summary
- 6 tasks. Task 1 reads the job that a status names, Task 2 keeps it in the store and gives the matrix values at each
  read, Task 3 keeps the deployment of each job name through the trim, Tasks 4 and 5 read the deploy jobs in the
  backfill and in the keep of a status, and Task 6 documents them. Each task is green alone: until Task 4, no code reads
  a deploy job from GitHub, and the deployments of the store say that their jobs are to read.
- Task 2 changes the expected values of the group `deployment_status` of `TestWorker`, and Task 5 changes them again.
  An audit fix of those lines folds into the task commit that added them.
- Covers the story criterion of the name rule, at the read of the store, and the part of the criterion of one row for
  each matrix value that the store holds: the deployment of each deploy job name stays.
