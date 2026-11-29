## Contents
1. Task 1: Give each job that its workflow file names no environment for the environment of its deployment
2. Task 2: List in the header of a commit each environment that it reached
3. Task 3: Show the chip "<environment> live" on the bar of each deploy job that ended with success
4. Task 4: Tell in docs/server.md where the page of a commit shows the environments that its commit reached

## Story Reference

From US-011, "See the runs of a commit on a timeline", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-011`).

The page of a commit shows each environment that its commit reached. The header shows the line "Live after" with each
environment that a deploy job of the pipeline deployed to with success, and the time from the first queued run, as
the line `Live after` of `gh pipeline` does. On the timeline, the bar of each deploy job that ended with success has
the chip "<environment> live", for example "production live" or "workers · invoices live". A job gets its environment
from the workflow file that the store keeps for its run. When the file names none, for example for a job of a reusable
workflow whose environment comes from an input of the caller job, the job takes the environment of the deployment that
GitHub wrote for it, which the store keeps with the ID of the job.

Story acceptance criteria that this change covers:
- The bar of a deploy job that ended with success shows "<environment> live".
- The header of the commit lists each environment that the commit reached, with the time from the first queued run.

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
- A commit that reached no environment shows no line "Live after" and no note that it reached none.
- The deployment of a job gives the job the name of its environment, and nothing more. Whether that job gives an entry
  and a chip depends on the state of the job (success), not on the status of its deployment, because GitHub writes
  `inactive` on a successful deployment when a later one succeeds.
- A deployment whose job is not a job of the pipeline gives nothing, for example a deployment of a tool other than
  GitHub Actions or of another commit.
- A job whose environment comes only from its deployment has no environment on the page when the store holds no such
  deployment: the trim of the store deletes the older deployments of an environment, and a backfill reads only the 10
  newest deployments of each environment. So an older commit can show fewer entries than `gh pipeline` shows for it.
- `gh pipeline` reads no deployment, and it does not change. A job whose environment comes from an expression that is
  not an input of a caller job, for example `${{ matrix.environment }}`, has an entry and a chip on the board, and no
  environment in `gh pipeline`.
- The board keeps no reusable workflow file and reads none.
- The Live chip of the rows of the commit list does not change, and the header shows no Live chip.
- The rule of the environments that a pipeline reached, `Pipeline.ReachedEnvironments`, does not change.
- The header shows no clock time of a deploy: only the time from the first queued run.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- When this change starts, the page of a commit shows the timeline of its pipeline: `layout.PlaceOnTimeline` gives a
  `layout.JobBar` for each job with its `pipeline.Job`, and `internal/server/timeline.go` turns each into a
  `shownJobBar` with its run part, which ends at the end of the job.
- `pipeline.Pipeline.ReachedEnvironments` (`internal/pipeline/pipeline.go:178-207`) gives one entry for each
  environment and set of matrix values that a deploy job of the pipeline deployed to with success, at every depth of
  the tree, with the time from the first queued run to the end of the job, sorted by that time.
  `internal/cli/text/text.go:125-137` shows it as the line `Live after`, with `Environment.NameWithMatrixValues`
  (`internal/pipeline/environment.go:33`) and `text.Duration`.
- A deploy job is a job with an environment: `Job.EnvironmentWithMatrixValues` (`internal/pipeline/job.go:55-60`). The
  commits view builds its pipeline with `files.GiveYAMLJobs` (`internal/server/commits_view.go:236`), which gives each
  job its environment from the stored workflow file (`internal/github/workflow_file.go:23-36`). The file gives no
  environment for an expression, also not for `${{ inputs.environment }}` (`internal/workflow/workflow.go:131-138`).
  `gh pipeline` gives a job of a reusable workflow its environment from the reusable workflow file, which it reads from
  GitHub (`github.ReusableWorkflowFiles.GiveEnvironments`, `internal/github/workflow_file.go:83-101`). The board keeps
  no reusable workflow file.
- The store keeps each deployment with its environment and the job ID that its statuses name (`pipeline.Deployment`,
  `internal/pipeline/deployment.go:17-31`; `Store.Deployments`, `internal/store/store.go:1018-1083`). GitHub Actions
  writes one deployment for each job that names an environment, also a job of a reusable workflow, and each status
  names the job in its `log_url` (`docs/server.md:530-540`). Checked live on 2026-11-29 on
  `responsible-ai-collaborative/aiid`: deployment 7643573724, environment `production`, has the statuses
  `in_progress`, `success` and `inactive`, and each names job 128900490455, `call-deploy / netlify-deploy`, of run
  42535454275. That job is in the reusable workflow `deploy.yml`, whose environment is `${{ inputs.environment }}`.
- `internal/server/commits_view.go`: `show` reads the deployments of the repository once, for the Live chips
  (`liveEnvironmentsOf`, `:106`, `:177-189`), before `selectedCommitOf` (`:223-261`) fills `selectedCommit`
  (`:361-373`); `newShownPipeline` (`:304-320`) makes the Live chip of a row. `internal/server/templates/commits.html`:
  the header (`:130-140`), which an update swaps as `#commit-header`, the class `chip live` (`:83-84`) and the template
  `live` (`:167`).
- Tests: the header at `internal/server/commits_view_test.go:880-901`; the helpers `deployed` and `keepDeployments`
  at `:38-45`; the Live chip at `:501-512`; a deployment with a deploy job at `:527-544`, with `byDeployJob` and
  `keepDeployJob` at `internal/server/environments_view_test.go:568-579`; a page whose jobs get their YAML jobs from a
  stored workflow file at `internal/server/commits_view_test.go:1563-1612`. The tests of `pipeline.Deployment` are in
  `internal/pipeline/deployment_test.go:13-85`.
- `docs/server.md`: "The Header" (`:976-1009`); the sentence that the header of the selected commit shows no chip
  (`:813`); the deploy job of a deployment and the trim (`:515-540`); `docs/cli.md`: "Live After" (`:114-161`), the
  rule that the header follows, which says that `gh pipeline` reads no deployment.
- From `tasks/learnings.md`: a label on a row is a chip in `internal/server`; a rule that the CLI and the board share
  goes on a type of `internal/pipeline` or `internal/github` that both can call, not in a page; `clerk mutants` judges a
  mutant of `internal/pipeline` only with the tests of that package; bound the work that a stored workflow file can
  cause on a page (an environment name is text from a writer of the repository); look at a page in headless Chrome
  with a dump test; run the suite through `mise exec -- task test:unit`; each test file starts with the `unit` build
  tag.
- Words: an environment that a commit reached is an entry of `Pipeline.ReachedEnvironments`. The line "Live after"
  lists them. The deployment of a job is the deployment whose deploy job is that job. A chip is a label on a row or a
  bar of a page.

## Tasks

### Task 1: Give each job that its workflow file names no environment for the environment of its deployment

**Behavior:** `pipeline.Deployments.GiveEnvironments` gives each job of the runs that has no environment the
environment of its deployment: the deployment whose job ID is the ID of the job.

**Acceptance Criteria:**
- [x] A job with no environment takes the environment of its deployment, in the spelling of the deployment.
- [x] A job whose workflow file names its environment keeps that environment.
- [x] A deployment with no job ID gives no environment, and a job with no deployment keeps no environment.
- [x] A deployment of a job that is not in the runs changes nothing, and the order of the runs and of their jobs, and
  the matrix values of each job, do not change.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — the environment that a deployment gives its job
- `internal/pipeline/deployment_test.go` — the job that takes the environment of its deployment, and the jobs that do not

**Patterns to Follow:**
- `internal/github/workflow_file.go:83-101`
- `internal/pipeline/deployment.go:17-31`
- `internal/pipeline/deployment_test.go:13-85`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `github.ReusableWorkflowFiles.GiveEnvironments` (`internal/github/workflow_file.go:83-101`) gives
each job with no environment one from a second source, and `pipeline.Deployment` holds the job ID.

**Blast radius:** low — a rule with no I/O that gives a job a name.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: List in the header of a commit each environment that it reached

**Behavior:** The page gives the jobs of the selected commit their environments from the stored workflow files and then
from the deployments that the store holds. The header shows the line "Live after" with each environment that a deploy
job of the pipeline deployed to with success, its matrix values, and the time from the first queued run, in the order
of `gh pipeline`.

**Acceptance Criteria:**
- [ ] The header shows "Live after" and each environment, with its matrix values after " · ", and its time from the
  first queued run in the format of a run time, in the order of the rule, for example
  "Live after staging 8m 14s production 12m 09s".
- [ ] A job of a reusable workflow whose environment comes from an input, and whose deployment the store holds, gives
  an entry with the environment of its deployment.
- [ ] A deploy job of a run under another run counts; a deploy job of another run on the SHA does not.
- [ ] A deploy job that failed, was cancelled, was skipped or has not ended gives no entry, also when the status of its
  deployment is `success`, and a commit with no entry shows no line.
- [ ] A job with no environment in the stored workflow file and no deployment in the store gives no entry.
- [ ] The page reads the deployments of the repository once, as it does for the Live chips.
- [ ] Each name from a workflow file or a deployment shows as text, never as markup.
- [ ] The entries are text, not chips: the header holds no element with the class `chip`.
- [ ] An update swaps the header, so the fetched page of a commit whose deploy job ended since shows its entry.

**Affected Files/Modules:**
- `internal/server/commits_view.go` — the environments of the jobs from the deployments, and the environments that the
  selected commit reached
- `internal/server/templates/commits.html` — the line "Live after" in the header
- `internal/server/commits_view_test.go` — the entries, their order, the entry of a job of a reusable workflow, the jobs
  that give none, and the escape

**Patterns to Follow:**
- `internal/cli/text/text.go:125-137`
- `internal/server/commits_view.go:177-189`
- `internal/server/commits_view.go:223-261`
- `internal/server/templates/commits.html:130-140`
- `internal/server/commits_view_test.go:880-901`
- `internal/server/commits_view_test.go:527-544`
- `internal/server/environments_view_test.go:568-579`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/cli/text/text.go:125-137` shows the same rule as the line `Live after`, and
`internal/server/commits_view.go:177-189` reads the deployments that the page gives to task 1.

**Blast radius:** low — text in the header of one page.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show the chip "<environment> live" on the bar of each deploy job that ended with success

**Behavior:** On the timeline, the bar of each job whose state is success and that has an environment, from its
workflow file or from its deployment, has the chip "<environment> live" at the end of its run part.

**Acceptance Criteria:**
- [ ] The bar of a deploy job whose state is success has the chip "<environment> live", with the matrix values of the
  job after " · ", for example "production live" and "workers · invoices live".
- [ ] A job of a reusable workflow whose environment its deployment gives has the chip too.
- [ ] Each such job has its own chip, also two jobs that deployed to one environment.
- [ ] A deploy job that failed, was cancelled, was skipped or has not ended, and a job with no environment, have no
  chip.
- [ ] Each name shows as text, never as markup.
- [ ] In a browser, the chip stays inside the axis: a chip of a run part that ends near the end of the axis stands
  before the end of its run part.

**Affected Files/Modules:**
- `internal/server/timeline.go` — the chip of the bar of a job
- `internal/server/templates/commits.html` — the chip on the bar
- `internal/server/commits_view_test.go` — the chips of the bars

**Patterns to Follow:**
- `internal/server/commits_view.go:304-320`
- `internal/server/templates/commits.html:83-84`
- `internal/server/templates/commits.html:167`
- `internal/server/commits_view_test.go:501-512`
- `task:2`

**Testable:** Yes — the tests are written in this task; a browser checks the place of the chip.

**Certainty:** high — the Live chip of `internal/server/commits_view.go:304-320` labels a row with the names of
environments, and `Job.EnvironmentWithMatrixValues` (`internal/pipeline/job.go:55-60`) gives the name.

**Blast radius:** low — a label on a bar of one page.

**Verification:** `mise exec -- task test:unit` passes, and in headless Chrome the chip of a deploy job that ended near
the end of the axis stays inside it.

**Depends on:** Task 2

### Task 4: Tell in docs/server.md where the page of a commit shows the environments that its commit reached

**Behavior:** `docs/server.md` tells the line "Live after" of the header and the chip of the bar of a deploy job, where
the page finds the environment of a job, and the limits of the board.

**Acceptance Criteria:**
- [ ] "The Header" has a bullet for the line "Live after": each environment and its matrix values that a deploy job
  deployed to with success, with the time from the first queued run, with the rule of
  [Live After](cli.md#live-after).
- [ ] The bullet says that the page finds the environment of a job in the workflow file that the store keeps for its
  run, and, when the file names none, in the deployment that GitHub wrote for the job, as
  [The Store](#the-store) tells. It names the job of a reusable workflow whose environment comes from an input as the
  case that needs the deployment.
- [ ] The bullet says that the state of the job decides, not the state of the deployment, and that a commit with no
  entry shows no line.
- [ ] The bullet gives the limits: a job whose deployment the store no longer holds, after the trim or before a
  backfill read it, gives no entry; and the board can show an environment that `gh pipeline` does not show, because
  `gh pipeline` reads no deployment.
- [ ] "The Timeline" says that the bar of each deploy job that ended with success has the chip "<environment> live".
- [ ] The sentence that the header of the selected commit shows no chip stays true, and names the Live chip of the
  rows.

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository" (the sentence of the Live chip), "The Header" and "The Timeline"

**Patterns to Follow:**
- `docs/server.md:976-1009`
- `docs/server.md:813`
- `docs/server.md:515-540`
- `docs/cli.md:114-161`

**Testable:** No — documentation only.

**Certainty:** high — `docs/cli.md:114-161` tells the same rule for `gh pipeline`, and `docs/server.md:530-540` tells
the deploy job of a deployment.

**Blast radius:** low — documentation only.

**Verification:** manual check: each statement matches `internal/pipeline/deployment.go`,
`internal/server/commits_view.go`, `internal/server/timeline.go` and the template.

**Depends on:** Task 3

## Summary

- 4 tasks.
- Order: the rule that gives a job the environment of its deployment first (task 1), in `internal/pipeline` with its
  own tests; then the header, which reads the deployments and shows the entries (task 2); then the chips of the bars
  (task 3); then the docs (task 4).
- Story acceptance criteria covered: the bar of a deploy job that ended with success shows "<environment> live"
  (tasks 1 and 3); the header lists each environment that the commit reached, with the time from the first queued run
  (tasks 1 and 2).
- Four tasks are the whole behaviour: one rule of `internal/pipeline` for the environment of a job, one rule that does
  not change for the environments that a commit reached, shown in two places of one page, and the docs.
