## Contents
1. Task 1: Give each job the time when GitHub created it
2. Task 2: Give each job its wait for a runner
3. Task 3: Show the wait of each job on its job line
4. Task 4: Give the environments that a pipeline reached, with the time to each, or tell that it reached none
5. Task 5: Print the line Live after, or the line that the commit reached no environment
6. Task 6: Tell in docs/cli.md how the waits and the line Live after show where the time went

## Story Reference

From US-005, "See the waits and the environments of a commit in the terminal", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-005`).

`gh pipeline <ref>` shows where the time went from the first queued run to each environment. Each job line shows the
wait of the job for a runner apart from its run time. After the runs, a line "Live after" lists each environment that a
deploy job of the pipeline deployed to with success, with the time from the first queued run to the end of that job. A
pipeline whose deploy jobs all ended with no success says that the commit reached no environment, and a pipeline with
no deploy job shows no such line.

Story acceptance criteria that this change covers:
- Each job shows its wait for a runner apart from its run time, when the wait is 2 seconds or more.
- A line "Live after" lists each environment that a job of the pipeline deployed to with success. Each entry gives the
  time from the first queued run to the end of that job.
- A pipeline can have deploy jobs that all failed or were skipped. The output then says that the commit did not reach an
  environment. A pipeline with no deploy job, for example that of a pull request, shows no such line.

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
- The wait of a job includes the time that the job waits for the approval of its environment: GitHub gives a job no
  time of the approval, so the wait is not parted into the approval and the runner.
- The store of the board keeps no creation time of a job, and no page of the board shows a wait or a time to an
  environment.
- The line "Live after" and the line of no environment read only the runs that GitHub created at the time of the read.
  A run that GitHub creates later, for example a deploy after CI, is not in them.
- The command reads no deployment record of GitHub: a deploy job is a job whose environment the command finds in the
  workflow files, and the other runs on the SHA do not count.
- The environments of the job lines, the order of the jobs, the run lines, their marks and the tree of runs stay as
  they are.
- `--watch`, `--json`, `--jq`, `--template` and `--pr`.

**Deferred:** None. This change ends where the three criteria end.

## Codebase Context

- `internal/github/client.go:694-703`: `pipelineJob` maps the ID, the name, the status, the conclusion, `started_at` and
  `completed_at` of a job; it maps no `created_at`. It maps the jobs of `Client.Runs`, `Client.Jobs`,
  `Client.JobsIfChanged` and `Client.Job`, and `jobChange` (`internal/github/job_change.go:17-19`) maps the job of a
  `workflow_job` delivery with it. The fixtures of `internal/github/testdata` (`jobs_30433642.json`,
  `jobs_30433650_page_*.json`, `workflow_job_*.json`) hold `created_at`, so the full-struct tests of
  `internal/github/client_test.go` (runs `:484-648`, jobs `:649-707`, jobs if changed `:1636-1694`) and
  `internal/github/job_change_test.go` change with the new field (learning "A new field of a run from the API goes in
  the full-struct runs test"). The store keeps no creation time, and `RepositoryPoller.pollJobs`
  (`internal/poll/repository_poller.go`) skips a job only when the job that the store holds equals the job that GitHub
  gave, so the poll compares a job from GitHub as the store keeps it. The fake of `internal/poll` serves `created_at`,
  as GitHub does; the fake of `internal/server` serves jobs with no `created_at`, so its tests do not change.
- Checked live on cli/cli run 46219607881 on 2026-11-29: the job `no-response / noResponse` has `created_at` 03:16:33
  and `started_at` 03:16:35; the skipped jobs `stale` and `pitch-surface` have `created_at` equal to `started_at`, and
  `pitch-surface` has `completed_at` before `created_at`.
- `internal/pipeline/job.go`: `Job.RunTime` (`:16-25`) gives a time from two fields of a job, or up to the time that the
  caller gives for a job in progress. On main before this change, `pipeline.Job.Environment` holds the environment that
  the workflow file names for a job, a job with an environment is a deploy job, and the job gives its environment with
  its matrix values as one `pipeline.Environment`, which names itself with `NameWithMatrixValues`
  (`internal/pipeline/environment.go:33-38`).
- `internal/pipeline/pipeline.go`: `RunsAtEveryDepth` (`:55-67`) gives the runs of the pipeline and their downstream
  runs, not the other runs on the SHA, in the order of their creation times; `Duration` (`:111-130`) measures from the
  creation of the first of them. GitHub matches environment names with no regard to case: `Deployment.EnvironmentKey`
  (`internal/pipeline/deployment.go:75-78`). Put the new methods of `Pipeline` and the new type in a new file of
  `internal/pipeline`, and their tests under `TestPipeline` in `internal/pipeline/pipeline_test.go`, one group for each
  operation; another story can change `pipeline.go` at the same time.
- `internal/cli/text/text.go`: `Write` (`:15-39`) prints the commit line, the runs, then the other runs after a blank
  line; `jobLines` (`:85-105`) prints the icon, the name, the run time in one column, then the environment of a deploy
  job in one column; `Duration` (`:145-155`) formats a run time. `internal/cli/text` owns the marks and the times that
  the CLI prints (learning "internal/cli/text owns the marks that gh pipeline and the board share").
- Another story changes `internal/cli/text/text.go`, `text_test.go`, `internal/cli/root_test.go` and `docs/cli.md` at
  the same time, and is expected to add its own line after the runs. Keep this change to `jobLines` and to one place in
  `Write`, and change no shared fixture of `internal/cli/testdata`: each new test serves its own runs, jobs and workflow
  files. The jobs of the shared fixtures have no `created_at`, so their lines show no wait and do not change.
- `internal/cli/root_test.go:215-228` sets the times of a run and a job relative to `time.Now`, for a time that the
  command measures up to the read.
- From `tasks/learnings.md`: name a pipeline value for its rule, not for the mark that shows it, so the pipeline says
  reached environment, and "Live after" is the text of the line only; scenarios of one operation of a type stay under
  one group of its umbrella test; run the suite through `mise exec -- task test:unit`; each test file starts with the
  `unit` build tag; a manual check uses `-R cli/cli`.
- Words: "wait" is the time from the creation of a job to its start. A "reached environment" is an environment, with
  the matrix values of its deploy job, that a deploy job of the pipeline deployed to with success, with the time from
  the first queued run.

## Tasks

### Task 1: Give each job the time when GitHub created it

**Behavior:** Each job that the client reads, and the job of a `workflow_job` delivery, has the time when GitHub created
it. A job that GitHub gives no creation time has none.

**Acceptance Criteria:**
- [x] The jobs of the runs of a commit, of a read of the jobs of a run, and of a read of a job by its ID each have the
  creation time that GitHub gives; the full-struct tests of the runs and the jobs give each job its creation time from
  the fixtures.
- [x] The job of a `workflow_job` delivery has its creation time.
- [x] A job that GitHub gives no `created_at` has no creation time.
- [x] A job that differs from the job that the store holds only by its creation time causes no keep and no update of
  the poll; no test of `internal/server` changes.

**Affected Files/Modules:**
- `internal/pipeline/job.go` — the creation time of a job.
- `internal/github/client.go` — the creation time in the map of a job.
- `internal/github/client_test.go` — the creation time in the full-struct tests of the runs and the jobs.
- `internal/github/job_change_test.go` — the creation time of the job of a delivery.

**Patterns to Follow:**
- `internal/github/client.go:694-703`
- `internal/github/client_test.go:484-648`
- `internal/github/job_change_test.go:15-45`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `pipelineJob` at `internal/github/client.go:694-703` maps each time of a job from the API, and
the full-struct tests at `internal/github/client_test.go:484-707` compare every field of the jobs.

**Blast radius:** low — the job of a delivery and of a poll gets the creation time too, and the store keeps none.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Give each job its wait for a runner

**Behavior:** A job gives its wait for a runner: from its creation to its start for a job that started, and from its
creation to the time that the caller gives for a job that has not started. A skipped job, a job with no creation time
and a job whose start is before its creation have no wait.

**Acceptance Criteria:**
- [x] A job in progress or completed waits from its creation to its start.
- [x] A queued, waiting, requested or pending job waits from its creation to the time that the caller gives.
- [x] A skipped job has no wait.
- [x] A job with no creation time, and a job whose start is before its creation, have no wait.

**Affected Files/Modules:**
- `internal/pipeline/job.go` — the wait of a job.
- `internal/pipeline/job_test.go` — the cases, in a group of their own under `TestJob`.

**Patterns to Follow:**
- `internal/pipeline/job.go:16-25`
- `internal/pipeline/job_test.go:16-46`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Job.RunTime` at `internal/pipeline/job.go:16-25` gives a time from two fields of a job, or up to
the time that the caller gives for a job that has not ended.

**Blast radius:** low — plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show the wait of each job on its job line

**Behavior:** A job line shows the wait of the job after its run time, as `wait` and a duration, when the wait is 2
seconds or more. The waits of the jobs of one run are in one column, between the run times and the environments.

**Acceptance Criteria:**
- [x] After the run time come two spaces, `wait `, and the wait in the format of a run time; a wait under 2 seconds
  shows nothing.
- [x] A job that has not started shows its status in place of a run time, and its wait so far, up to the time of the
  read.
- [x] The waits of the jobs of one run are in one column, and the environments of the deploy jobs stay in one column
  after them. A line ends at its last field, with no space after it.
- [x] `gh pipeline <ref>` prints the waits of jobs whose creation time GitHub gives, and no wait for a job that started
  less than 2 seconds after its creation. The test serves its own runs and jobs, and no shared fixture of
  `internal/cli/testdata` changes.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the wait column of the job lines.
- `internal/cli/text/text_test.go` — the column.
- `internal/cli/root_test.go` — the waits in the output of the command.

**Patterns to Follow:**
- `internal/cli/text/text.go:85-105`
- `internal/cli/text/text_test.go:317-425`
- `internal/cli/root_test.go:215-228`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `jobLines` at `internal/cli/text/text.go:85-105` lines up the run times of the jobs of a run in
one column, and `Duration` at `:145-155` formats a time.

**Blast radius:** low — output for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Give the environments that a pipeline reached, with the time to each, or tell that it reached none

**Behavior:** A pipeline gives each environment that a deploy job of its runs deployed to with success, with the matrix
values of the job and the time from the creation of the first run of the pipeline to the end of the last such deploy
job. It also tells whether it ended with only unsuccessful deploy jobs: every run at every depth completed, it has a
deploy job, every deploy job ended, and none ended with success.

**Acceptance Criteria:**
- [x] The pipeline gives one reached environment for each environment, with no regard to case, and each set of matrix
  values; a reached environment takes the spelling of the deploy job that ended last.
- [x] The time of a reached environment is from the creation of the first run of the pipeline, at every depth, to the
  end of the last deploy job of that environment and matrix values that ended with success.
- [x] The reached environments come in the order of their times, then by name with no regard to case, then by matrix
  values.
- [x] A deploy job that failed, was cancelled, was skipped or has not ended gives no reached environment. A job that is
  not a deploy job never counts. The deploy jobs of downstream runs at every depth count, and the jobs of the other runs
  on the SHA do not.
- [x] The pipeline ended with only unsuccessful deploy jobs when every run at every depth completed, it has a deploy
  job, every deploy job ended, and none ended with success. For a pipeline with a run that has not completed, with no
  deploy job, with a deploy job that has not ended, or with a reached environment, the rule gives false.

**Affected Files/Modules:**
- `internal/pipeline/reached_environment.go` — new: the reached environment, and the two methods of the pipeline.
- `internal/pipeline/pipeline_test.go` — a group for each method under `TestPipeline`.

**Patterns to Follow:**
- `internal/pipeline/pipeline.go:55-67`
- `internal/pipeline/pipeline.go:111-130`
- `internal/pipeline/pipeline_test.go:429-470`
- `internal/pipeline/deployment.go:75-78`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `Pipeline.Duration` at `internal/pipeline/pipeline.go:111-130` measures from the first created
run of `RunsAtEveryDepth` (`:55-67`), and `Deployment.EnvironmentKey` at `internal/pipeline/deployment.go:75-78` keys
environments with no regard to case; the variation is a group of deploy jobs by environment and matrix values that
keeps the last end, and a rule of no environment that waits while a deploy job has not ended.

**Blast radius:** low — plain values.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Print the line Live after, or the line that the commit reached no environment

**Behavior:** After the runs of the commit and a blank line, the output prints `Live after` and each reached
environment with its time. When the pipeline reached no environment, it prints a line that says that this commit
reached no environment, because each deploy job failed, was cancelled or was skipped. A pipeline with no deploy job
prints neither line.

**Acceptance Criteria:**
- [x] After the runs of the commit and a blank line, and before the other runs, the line starts with `Live after`;
  each reached environment follows after two spaces, as its name with its matrix values (`workers · invoices`), a space
  and its time in the format of a run time.
- [x] A pipeline that reached no environment prints, in the same place, a line that says that this commit reached no
  environment, because each deploy job failed, was cancelled or was skipped.
- [x] A pipeline with no deploy job, a pipeline with a deploy job that has not ended and no reached environment, and a
  commit with no runs print neither line.
- [x] The control characters of an environment and of matrix values are left out of the line.
- [x] `gh pipeline <ref>` prints the line `Live after` for a pipeline whose deploy job of a downstream run passed, and
  the line of no environment for a pipeline whose deploy jobs failed or were skipped. The tests serve their own runs,
  jobs and workflow files.

**Affected Files/Modules:**
- `internal/cli/text/text.go` — the line after the runs.
- `internal/cli/text/text_test.go` — the two lines and the cases with neither.
- `internal/cli/root_test.go` — the two lines in the output of the command.

**Patterns to Follow:**
- `internal/cli/text/text.go:15-39`
- `internal/cli/text/text_test.go:272-315`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Write` at `internal/cli/text/text.go:15-39` prints the list of other runs after the runs, with a
blank line and a heading, only when the pipeline has such runs.

**Blast radius:** low — output for a person.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 4

### Task 6: Tell in docs/cli.md how the waits and the line Live after show where the time went

**Behavior:** `docs/cli.md` shows the waits of jobs and the line `Live after` in an example of the output, and tells how
the command measures each and when the line of no environment shows.

**Acceptance Criteria:**
- [x] An example of the output shows jobs with their waits, deploy jobs with their environments, and the line
  `Live after`.
- [x] The notes say that the wait is from the creation of a job to its start, that it shows from 2 seconds, that a job
  that has not started shows its wait so far, and that the wait includes the time that a job waits for the approval of
  its environment.
- [x] The notes say what each entry of `Live after` measures, that one entry stands for each environment and matrix
  values, how the entries sort, when the line of no environment shows, and that a pipeline with no deploy job shows
  neither line.

**Affected Files/Modules:**
- `docs/cli.md` — the section "The Pipeline of a Commit".

**Patterns to Follow:**
- `docs/cli.md:16-73`

**Testable:** No — documentation only.

**Certainty:** high — the section "The Pipeline of a Commit" of `docs/cli.md` gives the form of an example of the
output and of the notes under it.

**Blast radius:** low — documentation only.

**Verification:** manual check: the example matches the form of the output of
`mise exec -- go run ./cmd/gh-pipeline -R cli/cli trunk`, apart from the SHAs, names and times.

**Depends on:** Task 5

## Summary

- 6 tasks.
- Order: the creation time from GitHub first (task 1), with the full-struct tests that it changes; then the wait of a
  job (task 2) and its column (task 3); then the rule of the reached environments (task 4) and its line (task 5); then
  the docs (task 6).
- Story acceptance criteria covered: the wait of each job (tasks 1 to 3), the line `Live after` (tasks 4 and 5), and
  the line of no environment, with no line for a pipeline with no deploy job (tasks 4 and 5).
- Assessments: task 4 is medium certainty, with its precedent and its variation named; every other task is high. No
  task is high blast radius: the creation time reaches the jobs of the board in memory only, and the output is for a
  person.
