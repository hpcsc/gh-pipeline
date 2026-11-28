## Contents
1. Task 1: Give each matrix value of a deploy job its own row
2. Task 2: Name the matrix values of each row on the environments page and in the Live chips
3. Task 3: Read the live deployment of each matrix value in the backfill
4. Task 4: Keep each new deployment of a pass of the poll
5. Task 5: Document the rows of matrix values

## Story Reference

From US-014, "See the live commit for each matrix value", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-014`).

As an on-call engineer, I want one row for each matrix value of a deploy job, so that I know the commit of each service.
The store gives each deployment the matrix values of its deploy job, which the name rule reads from the job name. This
change makes the environments page show one row for each environment and matrix values, for example `workers ·
invoices`, each with its own live commit, its own count of commits behind and its own newer deploy. A deploy job with
no matrix values keeps one row for its environment. The Live chips of the commit list name the same rows. The backfill
reads enough deployments to find the live deployment of each matrix value, and the poll keeps each new deployment of a
pass, so that each matrix value gets its row in each mode.

Story acceptance criteria that this change covers:
- When a matrix job deploys to an environment, each matrix value gets its own row, for example `workers · invoices`.
- The board reads the matrix value from the job name, with the same name rule that finds the YAML key. (The rows use the
  matrix values that the store gives.)
- A deploy job with no matrix value keeps one row for its environment.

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
- The page has no column of its own for the matrix values: the name of the row holds them.
- The rows key by the environment and the matrix values, not by the YAML key or the name of the job: two jobs of one
  environment with no matrix values share the row of the environment, and two matrix jobs with the same matrix values
  share one row.
- The board reads the deploy job of a deployment as before: no new read, no new column and no change of the trim.
- A matrix value whose deployments are all older than the 10 newest deployments of its environment gets no row from a
  backfill; its next deploy gives it one.
- In the poll mode and the local mode, the poll reads no later status of a deployment that ended, as before.

**Deferred:**
- None.

## Codebase Context

- `pipeline.Environments` (`internal/pipeline/environment.go:14-43`) sorts the deployments by `EnvironmentKey` (the
  name with no regard to case) and then by ID, newest first, groups them by that key, and gives each group its name
  (the name of its newest deployment), its live deployment (the newest whose status is `success`) and its newer
  deployment (the newest, when it is in progress or failed and not live). `TestEnvironment`
  (`internal/pipeline/environment_test.go:13-160`) tests it with deployment literals.
- `Store.Deployments` gives each deployment `JobID`, `JobToRead` (the store holds a job ID and not yet the name of the
  job and the workflow file of its run) and `MatrixValues` (by the name rule, `github.WorkflowFile.GiveYAMLJobs`), and
  `Store.KeepDeployJob` keeps a deploy job. The deploy job of a deployment that the backfill, the worker or the poll
  keeps is read through `deployJobs` (`internal/server/deploy_jobs.go`) before the live commits.
- Every reader of the rows goes through `pipeline.Environments` over `Store.Deployments`: the environments page
  (`internal/server/environments_view.go:86-117`, with the row type `environmentRow` at `:154-158`), the Live chips
  (`internal/server/commits_view.go:178-189`, and `newShownPipeline` at `:296-320`, which says "Live: a, b" for one or
  two names and "Live in N environments" for three or more), the live commits (`internal/server/live_commits.go:26-52`)
  and the branches of the live deployments in the poll (`internal/poll/repository_poller.go:515-533`).
- `liveCommits.keep` (`live_commits.go:63-73`) reads the commit and the runs of each live deployment once for each SHA,
  because after the first keep the store holds them; `keepCommitsBehind` (`:75-86`) reads one compare for each live
  deployment.
- The backfill reads, for each environment, the 100 newest deployments and then the newest status of each, newest
  first, until the first with the status `success`, at most 10 (`internal/server/backfiller.go:296-317`,
  `statusesOfEnvironmentToBackfill` at `:20`).
- The poll reads the newest status of each new deployment of an answer before it keeps any, and keeps them oldest first,
  with none older than a newer success of its environment (`internal/poll/repository_poller.go:595-640`,
  `deploymentsToKeep` at `:625-640`); the test of that rule is at `internal/poll/repository_poller_test.go:882-904`.
- Checked live on cli/cli: GitHub wrote `inactive` on two deployments of one run, each a few seconds after the success
  of another deployment of that run to the same environment (2026-11-17, deployments 7869589760 and 7869589761, with
  `production_environment` false), and wrote none for the four deployments of a later run (2026-11-25). GitHub
  documents that a success adds `inactive` to the earlier successful deployments of a non-production environment.
  `docs/server.md:1079` says that a deployment with the status `inactive` is never the live deployment.
- The fakes give a status a `log_url` only for a deployment with a job ID (`fakeGitHub.answerDeployments`,
  `internal/server/setup_test.go`), and answer the reads of a job and of a run with their methods of `fakeGitHub`. The
  fake of internal/poll gives no `log_url` (`internal/poll/fake_github_test.go:250-265`).
- Words: a row is one environment and one set of matrix values of the environments page; the matrix values are the
  word of `pipeline.Job.MatrixValues`; the Live chip is the label of a row of the commit list.

## Tasks

### Task 1: Give each matrix value of a deploy job its own row

**Behavior:** `pipeline.Environments` gives one `Environment` for each environment, with no regard to case, and each set
of matrix values. `Environment` gets `MatrixValues`. A deployment whose deploy job is to read counts in no row. A
deployment with the status `inactive` counts as a success in its row when another row of its environment holds a
deployment with the status `success`.

**Acceptance Criteria:**
- [x] Three deployments to `workers` whose deploy jobs have the matrix values `api`, `emails` and `invoices` give three
  rows of `workers`, each with its own live deployment and its own newer deployment.
- [x] A deployment with no matrix values counts in the row of its environment with no matrix values, also when the
  environment has rows of matrix values.
- [x] Two deployments of one environment with no matrix values share one row, also from two jobs; two deployments with
  the same matrix values share one row; the matrix values `API` and `api` are two rows.
- [x] A deployment whose deploy job is to read counts in no row: it is not the live deployment and not the newer
  deployment of any row, and an environment of only such deployments gives no row.
- [x] A deployment with the status `inactive` is the live deployment of its row when it is the newest deployment of the
  row with the status `success` or `inactive`, and another row of its environment holds a deployment with the status
  `success`. In an environment of one row, a deployment with the status `inactive` is never the live deployment, as
  before.
- [x] The rows of one environment take the name of the newest deployment of the environment, so each of them has one
  spelling.
- [x] The rows come sorted by the name of the environment with no regard to case, then the row with no matrix values
  first, then by the matrix values with no regard to case. The test lists the rows in an order that no rotation sorts.
- [x] A deployment counts only in its own row.

**Affected Files/Modules:**
- `internal/pipeline/environment.go` — `Environment.MatrixValues`, and the rows of `Environments`
- `internal/pipeline/environment_test.go` — the group `environments`

**Patterns to Follow:**
- `internal/pipeline/environment.go:14-43`
- `internal/pipeline/environment_test.go:13-160`
- `tasks/learnings.md`, "GitHub matches environment names with no regard to case"
- `tasks/learnings.md`, "A test of a sort over the values of a Go map lists three items in an order that no rotation
  sorts"
- `tasks/learnings.md`, "Name a pipeline value for its rule, not for the mark that shows it"

**Testable:** Yes

**Certainty:** medium — `pipeline.Environments` (`environment.go:14-43`) groups deployments by a key and picks the live
and the newer deployment of each group; the variation is a key with the matrix values, a deployment that counts in no
row while its deploy job is to read, and an `inactive` deployment that counts by the success of another row, which
follows GitHub behaviour seen live once and not the next time.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/pipeline/ ./internal/server/ ./internal/poll/` passes.

**Depends on:** None

### Task 2: Name the matrix values of each row on the environments page and in the Live chips

**Behavior:** A new function `environmentRowName` of internal/server gives the name of a row: the name of the
environment, a space, `·`, a space and the matrix values, or the name of the environment alone for a row with no matrix
values. The environments page names each row with it, and the Live chips of the commit list name each row where the
commit is live with it.

**Acceptance Criteria:**
- [x] The environments page shows the rows `workers · emails` and `workers · invoices`, each with the short SHA, the
  subject, the time, the branch and the count of its own live commit, and its own newer deploy.
- [x] A row with no matrix values shows the name of the environment alone, also beside rows of matrix values of the same
  environment.
- [x] A row with more than one matrix value shows them as the name rule gives them, for example `workers · invoices,
  eu`.
- [x] The Live chip of a commit that is live in one or two rows names them, for example "Live: workers · invoices".
  A commit that is live in three or more rows shows "Live in N environments", where N counts the rows, and the title of
  the chip names each row.
- [x] The page reads nothing from GitHub.

**Affected Files/Modules:**
- `internal/server/environments_view.go` — `environmentRowName`, and the name of each row
- `internal/server/environments_view_test.go` — the group `rows`
- `internal/server/commits_view.go` — `liveEnvironmentsOf` names each row with `environmentRowName`
- `internal/server/commits_view_test.go` — the Live chips of the group `pushes`

**Patterns to Follow:**
- `internal/server/environments_view.go:86-117`
- `internal/server/environments_view.go:154-158`
- `internal/server/commits_view.go:178-189`
- `internal/server/commits_view.go:296-320`
- `internal/server/environments_view_test.go:113-262`
- `internal/server/commits_view_test.go:495-545`
- `tasks/learnings.md`, "In internal/server, mark is taken: a label on a row of the commit list is a chip"
- `tasks/learnings.md`, "Plan the template data types of a page of internal/server in its design"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** high — `environmentsView.rowsOf` (`environments_view.go:86-117`) and `commitsView.liveEnvironmentsOf`
(`commits_view.go:178-189`) already name each row of `pipeline.Environments`.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** Task 1

### Task 3: Read the live deployment of each matrix value in the backfill

**Behavior:** The backfill reads the newest status of each of the 10 newest deployments of each environment, and the
first success does not end the reads. `liveCommits.keepCommitsBehind` reads one compare for each SHA and branch, and
keeps its count for each live deployment of that SHA and branch.

**Acceptance Criteria:**
- [x] For each environment, the backfill reads the newest status of each of its 10 newest deployments, newest first,
  also after a deployment with the status `success`; an environment with fewer deployments reads each of them.
- [x] After a backfill, each matrix value whose live deployment is among the 10 newest deployments of its environment
  has a row with its live commit and its count.
- [x] Three live deployments of one SHA and one branch read the commit and its runs once, read one compare, and each
  keeps the count. Two live deployments of one SHA and two branches read one compare for each branch.
- [x] The backfill reads the live commits of at most 50 live deployments, newest first, as before.

**Affected Files/Modules:**
- `internal/server/backfiller.go` — `deploymentsWithStatusesOf` reads with no stop at the first success
- `internal/server/live_commits.go` — `keepCommitsBehind` reads one compare for each SHA and branch
- `internal/server/backfiller_test.go` — the deployments and the live commits of the group `backfill`

**Patterns to Follow:**
- `internal/server/backfiller.go:296-317`
- `internal/server/live_commits.go:63-86`
- `internal/server/backfiller_test.go:391-485`
- `internal/server/backfiller_test.go:928-950`
- `tasks/learnings.md`, "A backfill read for each item of a GitHub list needs a bound and an order"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** high — `deploymentsWithStatusesOf` (`backfiller.go:296-317`) and `keepCommitsBehind`
(`live_commits.go:75-86`) are the reads that change; the change takes out a stop and reads a compare once for each SHA
and branch.

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/server/` passes.

**Depends on:** Task 1

### Task 4: Keep each new deployment of a pass of the poll

**Behavior:** The pass keeps each new deployment of an answer, oldest first, also a deployment older than a newer
success of its environment, because the poll does not know the matrix values of a deployment before the keep reads its
deploy job.

**Acceptance Criteria:**
- [x] A pass whose answer holds three new deployments of one environment with the status `success` keeps all three,
  oldest first, and the store holds each of them with its status.
- [x] The pass still reads the newest status of each new deployment of the answer before it keeps any, so a refused read
  or a store error in the middle leaves the newer ones to the next pass.
- [x] For an environment of which the store holds no deployment, the pass keeps only the 10 newest listed deployments of
  that environment, as before.

**Affected Files/Modules:**
- `internal/poll/repository_poller.go` — `pollNewDeployments` keeps each new deployment; `deploymentsToKeep` goes
- `internal/poll/repository_poller_test.go` — the group `deployments`

**Patterns to Follow:**
- `internal/poll/repository_poller.go:595-640`
- `internal/poll/repository_poller_test.go:835-904`
- `tasks/learnings.md`, "A poll that finds new items by an ID above the newest held one reads them all before any keep
  and keeps them oldest first"
- `tasks/learnings.md`, "Poll tasks that each add a read to RepositoryPoller make every audit fold ambiguous"
- Each leaf test runs in `testing/synctest`; no test waits on the real clock.

**Testable:** Yes

**Certainty:** high — `pollNewDeployments` (`repository_poller.go:595-623`) already keeps the new deployments oldest
first; the change takes out the rule of `deploymentsToKeep` (`:625-640`).

**Blast radius:** low

**Verification:** `mise exec -- go test -tags=unit ./internal/poll/` passes.

**Depends on:** None

### Task 5: Document the rows of matrix values

**Behavior:** `docs/server.md` and `docs/design.md` tell that the environments page has one row for each environment and
matrix values, how the board finds the deploy job and its matrix values, and what the backfill and the poll read for
them.

**Acceptance Criteria:**
- [ ] "The Environments Page" of `docs/server.md` tells the rows of matrix values, their names and their order, that a
  deployment whose deploy job is to read shows in no row, and when a deployment with the status `inactive` is live in
  its row.
- [ ] "The Page of a Repository" tells that the Live chips name the rows of matrix values, and that N counts the rows.
- [ ] "The Backfill" tells that it reads the newest status of each of the 10 newest deployments of each environment, and
  "The Calls to GitHub" gives the new counts, with one compare for each SHA and branch.
- [ ] "The Poll of the Repositories" tells that a pass keeps each new deployment, oldest first.
- [ ] `docs/design.md` names the reads of a job and of a run in "The Data From GitHub", the link from a deployment to its
  deploy job by the `log_url` of its status in "How gh-pipeline Finds Each Link", the live commit of each environment
  and matrix value in the link "Environment to commit", and the deploy job in the table `deployments` of "The Store".

**Affected Files/Modules:**
- `docs/server.md` — "The Environments Page", "The Page of a Repository", "The Backfill", "The Calls to GitHub", "The
  Poll of the Repositories"
- `docs/design.md` — "The Data From GitHub", "How gh-pipeline Finds Each Link", "The Store"

**Patterns to Follow:**
- `docs/server.md:1056-1127`
- `docs/server.md:746-822`
- `docs/server.md:1793-1990`
- `docs/design.md:38-73`
- `docs/design.md:371-381`
- `tasks/learnings.md`, "A new page or table of the board makes the lists of docs/server.md short"

**Testable:** No

**Certainty:** high — each section that this change touches exists (`docs/server.md:1056-1127`, `docs/design.md:38-73`,
`:371-381`).

**Blast radius:** low

**Verification:** A read of the changed sections against the code of Tasks 1 to 4.

**Depends on:** Task 1, Task 2, Task 3, Task 4

## Summary
- 5 tasks. Task 1 gives the rule of the rows in internal/pipeline, which every reader of the rows takes at once. Task 2
  names the rows on the two pages. Tasks 3 and 4 make the backfill and the poll keep the deployment of each matrix
  value. Task 5 documents them.
- Task 1 holds the choice that a deployment with the status `inactive` is live in its row when another row of its
  environment holds a success. It follows what GitHub wrote on cli/cli on 2026-11-17; a person must check it on a real
  matrix deploy.
- Covers all three story criteria for the rows. The name rule itself is read at the read of the store, which this
  change takes as it is.
