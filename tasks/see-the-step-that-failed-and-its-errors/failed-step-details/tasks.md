## Contents
1. Task 1: Tell whether a job failed before its first step, and give the address of a step on GitHub
2. Task 2: Show the failed step of each failed job, or why it has none, in the details of its box
3. Task 3: Tell in docs/server.md what the details of a box of jobs show of a failed or cancelled job

## Story Reference

From US-025, "See the step that failed and its errors", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-025`).

The details of a box of jobs show, under the rows of its jobs and above its approvals, one entry for each job of the box
that failed or that GitHub cancelled, in the order of the jobs, named by the name of the job:

- A failed job with a failed step shows the number and the name of that step, as a link to the log of the job on
  GitHub at that step: the address of the job and the anchor `#step:{number}:1`.
- A failed job that GitHub gave no step failed before its first step, and says so.
- A failed job with steps and no failed step, for example a job whose running step a time limit stopped, says that
  GitHub names no step of the job that failed.
- A job that GitHub cancelled says so, and names no step.

The store holds the failed step and the count of steps of each completed job, so the details make no read of GitHub. A
job fails when its state is failure: every conclusion other than `success`, `skipped`, `neutral` and `cancelled`
(`internal/pipeline/state.go:16-34`).

Story acceptance criteria that this change covers:
- The details of a failed job name the step that failed.
- The step and each annotation link to their place on GitHub: the step.
- A job that failed before its first step, or that GitHub cancelled, says so in place of a step name.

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
- The details show no error annotation of a job.
- The graph, the timeline, the header and the details of a run show no step. The box of a failed job shows what it
  shows when this change starts.
- A job that succeeded, was skipped, or has not completed shows no entry.
- The details show no step other than the failed step, and no log: the link of the step opens the log on GitHub.
- `gh pipeline`, its JSON document and its watch show no failed step.

**Deferred:** The details of a failed job list no error annotation.

## Codebase Context

- `newJobBoxDetails` (`internal/view/job_details.go:24-53`) builds the details of a box of jobs from the box and the run
  of the box: one `jobRow` for each job, and one `shownApproval` for each approval of its jobs, in the order of the
  jobs (`:93-127`). The template of the details of a box of jobs is `internal/view/templates/commits.html:96-117`: the
  `dl.yaml`, the table of the rows (`:106-111`), then the `dl.approvals` (`:112-117`). Each `dl` of the details takes
  the grid of `.details dl` (`internal/view/assets/board.css:231-233`).
- `pipeline.Job` holds `FailedStep`, a `Step` with its number and its name, and `StepCount`, both set only for a
  completed job. `Job.State` gives `Failure` or `Cancelled` (`internal/pipeline/job.go:40-42`, `state.go:16-34`).
- `Run.JobURL` gives the address of a job on GitHub (`internal/pipeline/run.go:261-263`), tested in the group `job
  address` (`internal/pipeline/run_test.go:206-228`).
- GitHub numbers steps with gaps: astral-sh/uv job 143857943563 has steps 1, 2, 3, 6, 7, and post steps of vercel/next.js
  are numbered 44. The anchor `#step:{number}:1` of the log page is a convention of the web pages of GitHub that the REST
  docs do not name; a person checks it live.
- The tests of the details keep a commit with its runs through `store.KeepCommit` and read the page
  (`internal/view/commits_view_test.go:4578-4800`), with the helpers `partOf`, `textOf` and `approvalsOf`
  (`:5258`, `:5521`, `:5558`). Each text from GitHub shows as text through `html/template` (the markup test at
  `:4785-4812`). Learnings "Plan the template data types of a page of internal/server in its design" and "A planned
  file of template data whose type groups never refer to each other is two files": the new types refer to each other
  and to `jobBoxDetails`, so they stand in `job_details.go`.

## Tasks

### Task 1: Tell whether a job failed before its first step, and give the address of a step on GitHub

**Behavior:** A job says whether it failed before its first step: its state is failure and GitHub gave it no step. A
run gives the address of a step of one of its jobs on GitHub: the address of the job, then `#step:`, the number of the
step and `:1`.

**Acceptance Criteria:**
- [x] A completed job with the conclusion `failure` and the count of steps 0 failed before its first step, and so does a
  job of another failed conclusion, such as `timed_out`, with no step.
- [x] A failed job with steps, a cancelled job with no step, a job that succeeded with no step, and a job that has not
  completed did not fail before their first step.
- [x] The address of step 5 of job 86200950 of a run at `https://github.com/octo-org/payments/actions/runs/30433642` is
  `https://github.com/octo-org/payments/actions/runs/30433642/job/86200950#step:5:1`.
- [x] A step whose number is not its place keeps its number in the address: step 44 gives `#step:44:1`.

**Affected Files/Modules:**
- `internal/pipeline/job.go` — whether a job failed before its first step
- `internal/pipeline/job_test.go` — a group under `TestJob`
- `internal/pipeline/run.go` — the address of a step of a job on GitHub
- `internal/pipeline/run_test.go` — a group under `TestRun`, beside `job address`

**Patterns to Follow:**
- `internal/pipeline/job.go:52-54`
- `internal/pipeline/job_test.go:131-144`
- `internal/pipeline/run.go:261-263`
- `internal/pipeline/run_test.go:206-228`

**Testable:** Yes

**Certainty:** medium — `Run.JobURL` builds the address of a job from the run; the variation is the anchor
`#step:{number}:1` of the log page of GitHub, which the REST docs do not name.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Show the failed step of each failed job, or why it has none, in the details of its box

**Behavior:** The details of a box of jobs show, under the rows of its jobs and above its approvals, one entry for each
job of the box that failed or that GitHub cancelled, in the order of the jobs, named by the name of the job, with its
failed step as a link, or the reason that it has none.

**Acceptance Criteria:**
- [x] A failed job with a failed step shows "Step 5: Run unit and integration tests", with the number and the name of
  the step, as a link to the address of the step on GitHub.
- [x] A failed job that failed before its first step shows "The job failed before its first step."
- [x] A failed job with steps and no failed step shows "GitHub names no step of the job that failed."
- [x] A job that GitHub cancelled shows "GitHub cancelled the job.", and no step.
- [x] A box of more than one job shows one entry for each job that failed or that GitHub cancelled, in the order of the
  jobs, and none for a job of another state: a matrix of three jobs with one success, one failure and one cancelled job
  shows two entries in their order.
- [x] A box whose jobs neither failed nor were cancelled shows no entry, and its details show what they show when this
  change starts.
- [x] The entries stand between the rows of the jobs and the approvals, so a failed deploy job with a rejected review
  shows both.
- [x] Each name of a job and of a step from GitHub shows as text, never as markup.
- [x] The entries stand in the details, which each update swaps, so a job that fails after the page loaded shows its
  entry at the next update.

**Affected Files/Modules:**
- `internal/view/job_details.go` — the entries of the failed and cancelled jobs of the details of a box of jobs, in a
  field of `jobBoxDetails` after `Approvals`, filled at the end of `newJobBoxDetails`
- `internal/view/templates/commits.html` — the entries in the details of a box of jobs, between the rows and the
  approvals
- `internal/view/commits_view_test.go` — tests in the group `details`

**Patterns to Follow:**
- `internal/view/job_details.go:24-53`
- `internal/view/job_details.go:93-127`
- `internal/view/templates/commits.html:96-117`
- `internal/view/commits_view_test.go:4578-4700`
- `internal/view/commits_view_test.go:4771-4812`

**Testable:** Yes

**Certainty:** high — the details of a box of jobs show one entry for each approval of its jobs, in the order of the
jobs, from the run of the box.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Tell in docs/server.md what the details of a box of jobs show of a failed or cancelled job

**Behavior:** "The Details of a Run or a Job" describes the entry of each failed or cancelled job of a box: the failed
step with its link, and the sentence in its place.

**Acceptance Criteria:**
- [ ] The list of what the details of a box of jobs show has an item for the entries: which jobs get one, in which
  order and where, the step with its number and its name as a link to the log of the job on GitHub at that step, and the
  three sentences in place of a step.
- [ ] It says that the failed step is the first step whose conclusion is `failure`, in the order of GitHub, that the
  store keeps it with each job at no extra call, and which conclusions make a job fail.
- [ ] The sentence "The details show no logs, no steps and no annotations of a job: their links to GitHub open them."
  says that the details show no logs, no annotations, and no step other than the failed step.
- [ ] It says that `gh pipeline`, its JSON document and its watch show no failed step.

**Affected Files/Modules:**
- `docs/server.md` — "The Details of a Run or a Job"

**Patterns to Follow:**
- `docs/server.md:1585-1672`

**Testable:** No

**Certainty:** high — the section lists each part of the details of a box of jobs, as it does for the approvals.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 and 2

**Depends on:** Task 2

## Summary

- 3 tasks. The rules of a job and of a run come first, because the details use them. The details follow, and the docs
  come last.
- Story criteria covered: the details of a failed job name the step that failed (tasks 1 and 2); the step links to its
  place on GitHub (tasks 1 and 2); a job that failed before its first step, or that GitHub cancelled, says so in place
  of a step name (tasks 1 and 2).
- Task 1 is medium certainty: the anchor of the step is a convention of the web pages of GitHub, which a person checks
  live.
