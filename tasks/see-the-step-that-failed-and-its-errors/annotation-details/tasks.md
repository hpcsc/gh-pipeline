## Contents
1. Task 1: Give each job of a run the error annotations that the board read for it
2. Task 2: List the error annotations of each failed job in its entry of the details
3. Task 3: Tell in docs/server.md what the details of a failed job show of its error annotations

## Story Reference

From US-025, "See the step that failed and its errors", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-025`).

The details of a box of jobs show, under the failed step of each failed job of the box, the error annotations that the
board read for that job: at most 10, in the order of GitHub, each with its message, and with the file and the line when
the annotation names a file, and then the count of the others. An annotation that names a file links to that line of
the file at the commit on GitHub; an annotation that names no file links to the job on GitHub. A failed job whose read
gave no error annotation says that GitHub gives none, and a failed job whose annotations the board did not read says
that the board holds none, so the reader knows to open the job on GitHub.

The store holds the error annotations of each failed job that the worker or the poll kept, as `pipeline.JobAnnotations`
on the run of the job, so the details make no read of GitHub.

Story acceptance criteria that this change covers:
- The details list the error annotations of the job: the message, and the file and the line when the annotation names
  them. They show at most 10 annotations, and the count of the others.
- The step and each annotation link to their place on GitHub: each annotation.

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
- A cancelled job shows no annotation, and no sentence about annotations.
- The details show no annotation of the level `notice` or `warning`, no title and no raw details of an annotation, and
  no log.
- The graph, the timeline, the header and the details of a run show no annotation.
- The page makes no read of GitHub: a failed job whose annotations the board did not read keeps that sentence until a
  keep of the job reads them.
- `gh pipeline`, its JSON document and its watch show no annotation.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- `Run.ApprovalOf` (`internal/pipeline/run.go:152-160`) gives a job the record of its run that matches it, tested in the
  group `approval of a job` (`internal/pipeline/run_test.go:311-370`); learning "A rule of internal/pipeline over a job
  and a record of its run is a method of Run that takes the job". `Run.JobURL` (`:144-146`) gives the address of a job.
- `pipeline.Run.JobAnnotations` holds a `pipeline.JobAnnotations` for each job whose annotations the board read: its job
  ID, at most 10 `pipeline.Annotation` with `Message`, `Path`, `Line` and `URL`, and `More`, the count of the others.
  An annotation that names no file has no path, no line and no address. A read that gave no error annotation is a
  `JobAnnotations` with none.
- The details of a box of jobs (`internal/view/job_details.go:25-59`) hold one `shownFailedOrCancelledJob` for each job
  of the box that failed or that GitHub cancelled, with its failed step, in `jobBoxDetails.FailedOrCancelledJobs`; the
  template shows them between the rows and the approvals of the details of a box of jobs
  (`internal/view/templates/commits.html:96-121`). `shownApproval` (`job_details.go:99-174`) is the pattern of a part
  with text from GitHub and a link.
- Each `dl` of the details takes the grid of `.details dl`, and `.details dd` wraps a long word
  (`internal/view/assets/board.css:229-239`). A message can hold line breaks, for example the output of a test.
- The tests of the details keep a commit with its runs through `store.KeepCommit`, and the annotations through
  `store.KeepAnnotations`, and read the page (`internal/view/commits_view_test.go:5117-5245`), with the helpers
  `partOf`, `textOf` and `failedOrCancelledJobsOf` (`:5559`, `:5863`, `:5838`). Each text from GitHub shows as text through
  `html/template` (the markup test at `:5214-5227`). Learning "A text of a job from its status and a part from a record
  that a later read keeps must agree while the record is missing": a failed job with no annotations held says so.

## Tasks

### Task 1: Give each job of a run the error annotations that the board read for it

**Behavior:** A run gives a job the error annotations that the board read for it, by its job ID, and says when the board
read none. Each annotation that names no file takes the address of the job on GitHub, so each annotation has a place to
link to.

**Acceptance Criteria:**
- [x] A job takes the error annotations of its run whose job ID is its ID, with their count of the others; another job
  of the run takes none.
- [x] A job whose read gave no error annotation takes a read with no annotation, apart from a job that the board did not
  read, which takes none.
- [x] An annotation that names a file keeps its address, the line of the file at the commit on GitHub; an annotation
  that names no file takes the address of the job on GitHub.
- [x] A run with no annotations gives none to any of its jobs.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the error annotations of a job of a run, with the address of each
- `internal/pipeline/run_test.go` — a group under `TestRun`, beside `approval of a job`

**Patterns to Follow:**
- `internal/pipeline/run.go:144-160`
- `internal/pipeline/run_test.go:311-370`

**Testable:** Yes

**Certainty:** high — `Run.ApprovalOf` gives a job the record of its run that matches it, and `Run.JobURL` gives the
address of a job.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: List the error annotations of each failed job in its entry of the details

**Behavior:** Under the failed step of each failed job of a box, the details list its error annotations, each with its
message, its path and line when it names a file, and a link to its place on GitHub, then the count of the others; or a
sentence that says that GitHub gives none, or that the board holds none.

**Acceptance Criteria:**
- [ ] A failed job with error annotations lists each, at most 10 in the order of GitHub: its message, and for an
  annotation that names a file, its path and its line, for example `pkg/golinters/depguard/depguard.go:43`, as a link to
  that line of the file on GitHub.
- [ ] An annotation that names no file shows its message, as a link to the job on GitHub, and no path and no line.
- [ ] A count of the others above 0 shows "and 3 more" after the list; a count of 0 shows nothing.
- [ ] A failed job whose read gave no error annotation shows "GitHub gives no error annotation for this job."
- [ ] A failed job whose annotations the board did not read, for example a job that the backfill kept, or a job whose
  read GitHub refused, shows "The board holds no error annotations of this job." with its failed step as before.
- [ ] A cancelled job shows no annotation and no sentence about annotations, also when the store holds annotations
  for it.
- [ ] A box of more than one job lists the annotations of each failed job under its own entry.
- [ ] A message keeps its line breaks on the page, and a long message or path wraps inside the details.
- [ ] Each message and path from GitHub shows as text, never as markup.
- [ ] The annotations stand in the details, which each update swaps, so annotations that the board keeps after the page
  loaded show at the next update.

**Affected Files/Modules:**
- `internal/view/job_details.go` — the error annotations of the entry of a failed job
- `internal/view/templates/commits.html` — the list of the annotations in the entry of a failed job
- `internal/view/commits_view_test.go` — tests in the group `details`
- `internal/view/assets/board.css` — the line breaks of a message in the details

**Patterns to Follow:**
- `internal/view/job_details.go:25-59`
- `internal/view/job_details.go:99-174`
- `internal/view/templates/commits.html:96-121`
- `internal/view/commits_view_test.go:5117-5166`
- `internal/view/commits_view_test.go:5214-5244`
- `internal/view/assets/board.css:229-239`

**Testable:** Yes

**Certainty:** high — the details of a box of jobs show text from GitHub with a link for each approval of its jobs,
from the run of the box.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Tell in docs/server.md what the details of a failed job show of its error annotations

**Behavior:** "The Details of a Run or a Job" describes the error annotations under the failed step of a failed job, and
when the board holds none.

**Acceptance Criteria:**
- [ ] The item of the entries of failed and cancelled jobs says that a failed job lists its error annotations: which
  annotations, at most 10 in the order of GitHub, the message, the path and the line of an annotation that names a file,
  where each links to, and the count of the others.
- [ ] It says when a failed job shows that GitHub gives no error annotation, and when it shows that the board holds
  none: a job that the backfill kept, a job of an attempt whose first 20 failed jobs have their annotations, or a read
  that GitHub refused, for example with an App with no Checks permission, as "The App" tells.
- [ ] The sentence that says what the details do not show says that they show no logs, and no annotation other than
  the error annotations of a failed job.
- [ ] It says that `gh pipeline`, its JSON document and its watch show no annotation.

**Affected Files/Modules:**
- `docs/server.md` — "The Details of a Run or a Job"

**Patterns to Follow:**
- `docs/server.md:1622-1741`

**Testable:** No

**Certainty:** high — the section lists each part of the details of a box of jobs, and when each shows nothing.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 and 2

**Depends on:** Task 2

## Summary

- 3 tasks. The rule of a job and its annotations comes first, because the details use it. The details follow, and the
  docs come last.
- Story criteria covered: the details list the error annotations of the job, the message, and the file and the line when
  the annotation names them, at most 10 and the count of the others (tasks 1 and 2); each annotation links to its place
  on GitHub (tasks 1 and 2).
