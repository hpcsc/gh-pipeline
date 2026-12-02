## Contents
1. Task 1: Give a job its wait for approval apart from its wait for a runner
2. Task 2: Show Waits for approval in place of the status of a job that waits for one
3. Task 3: Place the wait for approval of each job on the timeline
4. Task 4: Draw the wait for approval apart from the wait for a runner on the timeline and in the details
5. Task 5: Tell in docs/server.md and docs/design.md how the page shows the wait for approval

## Story Reference

From US-023, "See which approval a run waits for", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-023`).

The page of a commit shows the wait of a job for approval apart from its wait for a runner. A job that waits for the
approval of an environment shows "Waits for approval" in its box, in place of the status `waiting`, and "waits for
approval" in place of the state word "queued". On the timeline, the bar of a job with an approval gets an approval part
before its wait part: from the creation of the job to the time of the review, or to the time of the page while it
waits. The wait part then goes from the review to the start of the job. A job that ended in its wait, for example a run
that a newer run cancelled while it waited, shows its approval part to its end and no run part, and its state in place
of a run time. The details give the wait for a runner after the approval, and the approval gives the wait for approval.

Story acceptance criteria that this change covers:
- A job that waits for the approval of an environment shows "Waits for approval" on the graph, not "Queued".
- The timeline shows the wait for an approval apart from the wait for a runner.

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
- The box of a run, the row of a run on the timeline and the details of a run keep the status `waiting` of a run and its
  state as they are.
- A job that waits for a wait timer or a protection rule of a GitHub App shows "Waits for approval" too, because GitHub
  gives it the same status.
- A job whose approval gives no time of its end keeps the parts of the timeline that it has when this change starts:
  its whole wait shows as a wait for a runner.
- A job that waits for a concurrency group shows as a queued job.
- The icon of a job that waits for approval stays the icon of a queued job.
- The store, the reads of GitHub and the approval in the details do not change, other than the wait that the approval
  gives.
- `gh pipeline`, its JSON document and its watch do not change: `gh pipeline` still counts the wait for approval in the
  wait of a job.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- When this change starts, the run of each job holds the approvals that the board read, and `pipeline.Run.ApprovalOf`
  gives the approval of a job (`internal/pipeline/approval.go`, `internal/pipeline/run.go`). An approval has its
  environment, its reviewers, and its review once a reviewer answered: approved or rejected, the login of the reviewer,
  the comment, and the time of the review when the board found one. The details of a box of jobs show each approval of
  its jobs (`internal/view/job_details.go`).
- A job that waits for approval has the status `waiting`, and GitHub gives it a start time equal to its creation time,
  also when a newer run cancels it in its wait (live: aws/aws-cdk run 46860142745, job 143386970636). So a job cancelled
  in its wait has a run time of its whole wait, and the timeline draws it as a run part.
- `Job.WaitTime` gives the wait from the creation of a job to its start, or to the time given while it has not started,
  with a flag for no wait (`internal/pipeline/job.go:29-41`); `gh pipeline` uses it, so it does not change. Learning
  "A duration of internal/pipeline is named with Time, not Wait or After".
- `newShownJobRunTime` (`internal/view/commits_view.go:527-530`) gives the run time or the status of a job through
  `text.JobRunTimeOrStatus` (`internal/cli/text/text.go:284-298`), which `gh pipeline` shares, so the board makes its own
  text and the CLI keeps its text. `shownStates` (`commits_view.go:489-496`) gives the class and the word of a state.
  The box of a job (`newShownJobBox`, `:725-760`), the row of a job on the timeline (`newShownJobBar`,
  `internal/view/timeline.go:73-84`) and the row of a job in the details (`newJobRow`, `internal/view/job_details.go`)
  each call both; each of them gets the run of the job.
- `layout.PlaceOnTimeline` places the wait part and the run part of each job from its run
  (`internal/layout/timeline.go:79-99`). Tests of internal/layout assert the rules of a placement, not its pixels
  (`internal/layout/timeline_test.go:219-260`; learning "Tests of internal/layout assert the rules of a placement, not
  its pixels").
- The timeline draws each part as a span with inline left and width (`internal/view/templates/commits.html:80`), with a
  note under it (`:81`). The wait part has a hatched pattern that no state has (`internal/view/assets/board.css:214-216`).
- The graph test of the status of a job before it starts expects `production waiting` for a job with the status
  `waiting` (`internal/view/commits_view_test.go:2096-2118`).
- Learning "New data on the jobs of the selected commit reaches the header, the graph, the timeline and the details":
  the text of a job that waits shows in its box, its icon, its row of the timeline and its row of the details.

## Tasks

### Task 1: Give a job its wait for approval apart from its wait for a runner

**Behavior:** `internal/pipeline` says whether a job waits for approval, whether it ended in that wait, how long it
waited for approval, and how long it then waited for a runner, from the job and the approval of its environment.

**Acceptance Criteria:**
- [x] A job with the status `waiting` waits for approval; a job with any other status does not. `Job.WaitsForApproval`
  on main gives this rule, with its tests, and the new methods use it.
- [x] A job ended with no approval when it completed, its start is not after its creation, and its approval has a
  rejected review or no review. A job whose approval has an approving review, a job that has not completed, and a job
  that started after its creation did not.
- [x] The wait for approval goes from the creation of the job: to the time given while the job waits for approval; to
  the time of an approving review; or to the end of the job when it ended with no approval. It never goes past the
  start of a job that started after its creation.
- [x] An approving review with no time, a review before the creation of the job, a skipped job and a job with no
  creation time give no wait for approval.
- [x] The wait for a runner after an approval goes from the end of the wait for approval to the start of the job, or to
  the time given while the job is queued. A job that waits for approval or ended with no approval has none, and a job
  with no wait for approval has the wait that `Job.WaitTime` gives.
- [x] `Job.WaitTime` and `Job.RunTime` give what they gave before, so `gh pipeline` still counts the wait for approval
  in the wait of a job.

**Affected Files/Modules:**
- `internal/pipeline/job.go` — the wait for approval and the wait for a runner after it
- `internal/pipeline/job_test.go` — groups under `TestJob`

**Patterns to Follow:**
- `internal/pipeline/job.go:18-53`
- `internal/pipeline/job_test.go:48-112`

**Testable:** Yes

**Certainty:** medium — `Job.WaitTime` gives a wait with a flag for none; the variation is a wait split at the time of a
review that another value gives, and a job that ended in its wait.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Show Waits for approval in place of the status of a job that waits for one

**Behavior:** A job that waits for approval shows "Waits for approval" in place of its status, and "waits for approval"
in place of the state word "queued", wherever the page shows the job. A job that ended with no approval shows its state
in place of a run time.

**Acceptance Criteria:**
- [x] The box of one job with the status `waiting` shows "Waits for approval" in place of its status, with the icon of a
  queued job, and its title gives the name of the job and "waits for approval", not "queued".
- [x] In a box of more than one job, the title of the icon of such a job gives "waits for approval".
- [x] The row of such a job on the timeline and its row in the details show "Waits for approval" in the column of the
  run time, and "waits for approval" as the label of their icons.
- [x] A job that ended with no approval shows the word of its state, for example "cancelled", in place of a run time in
  its box, its row of the timeline and its row of the details.
- [x] A queued job that does not wait for approval, the box of a run with the status `waiting`, and every other job show
  their status, their state word and their run time as before.
- [x] One helper of internal/view gives the text and the state word of a job for its box, its row of the timeline and
  its row of the details.

**Affected Files/Modules:**
- `internal/view/commits_view.go` — the text and the state word of a job that waits for approval or ended in that wait
- `internal/view/timeline.go` — the row of a job takes that text and that word
- `internal/view/job_details.go` — the row of a job takes that text and that word
- `internal/view/commits_view_test.go` — tests in the groups `graph`, `timeline` and `details`

**Patterns to Follow:**
- `internal/view/commits_view.go:489-496`
- `internal/view/commits_view.go:522-530`
- `internal/view/commits_view.go:725-760`
- `internal/view/commits_view_test.go:2096-2118`
- `internal/view/commits_view_test.go:3061-3092`
- `task:1`

**Testable:** Yes

**Certainty:** high — `newShownJobRunTime` gives the text of a box, and `shownStates` the word of a state, for each place
that shows a job.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Place the wait for approval of each job on the timeline

**Behavior:** `layout.PlaceOnTimeline` gives the bar of a job an approval part before its wait part, from the approval
of its environment in its run.

**Acceptance Criteria:**
- [x] The bar of a job whose approval gives a wait for approval has an approval part from the creation of the job to the
  end of that wait, and its wait part goes from there to the start of the job, where its run part starts.
- [x] The approval part of a job that waits for approval goes to the time given, at the end of the axis, and the job has
  no wait part.
- [x] A job that ended with no approval has an approval part to its end, and no wait part and no run part.
- [x] A job with no approval, and a job whose approval gives no wait for approval, keep their wait part and their run
  part as before.
- [x] Each part stays inside the axis, no part ends before it starts, and the approval part never overlaps the wait
  part or the run part of its job.

**Affected Files/Modules:**
- `internal/layout/timeline.go` — the approval part of the bar of a job
- `internal/layout/timeline_test.go` — tests under `place on timeline`

**Patterns to Follow:**
- `internal/layout/timeline.go:79-109`
- `internal/layout/timeline_test.go:219-260`
- `task:1`

**Testable:** Yes

**Certainty:** high — the wait part of a job is a part of its bar from its creation to its start, with tests of where it
starts and ends.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 4: Draw the wait for approval apart from the wait for a runner on the timeline and in the details

**Behavior:** The timeline draws the approval part of each job before its wait part, with its own look and title, and
the details give the wait for a runner after the approval and the wait for approval of each approval.

**Acceptance Criteria:**
- [x] The bar of a job draws its approval part before its wait part, with a look that neither the wait part nor any
  state has, and the title "waited" with the wait for approval in the format of a run time and "for approval".
- [x] The title of the wait part after an approval gives the wait for a runner after the approval.
- [x] The note under the timeline says which part is the wait for approval, which part the wait for a runner, and which
  part the run time.
- [x] In the details, the wait of a job with a wait for approval is its wait for a runner after the approval, and the
  approval gives its wait for approval in the format of a run time, which counts up while the job waits.
- [x] The timeline and the details are parts that each update swaps, so a review that the board keeps after the page
  loaded shows its split at the next update.

**Affected Files/Modules:**
- `internal/view/timeline.go` — the approval part of the bar of a job, and the titles of its parts
- `internal/view/job_details.go` — the wait for a runner of a row, and the wait for approval of an approval
- `internal/view/templates/commits.html` — the approval part of a bar, and the note under the timeline
- `internal/view/assets/board.css` — the look of the approval part
- `internal/view/commits_view_test.go` — tests in the groups `timeline` and `details`

**Patterns to Follow:**
- `internal/view/timeline.go:64-117`
- `internal/view/templates/commits.html:80-81`
- `internal/view/assets/board.css:214-216`
- `internal/view/commits_view_test.go:3160-3239`
- `internal/view/commits_view_test.go:4078-4141`
- `task:2`
- `task:3`

**Testable:** Yes

**Certainty:** high — the wait part has a title, a hatched rule of the stylesheet and a note, with tests of each; the
approval part follows them.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2, Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the page shows the wait for approval

**Behavior:** The docs say how the graph, the timeline and the details show a job that waits for approval.

**Acceptance Criteria:**
- [ ] "The Graph" of `docs/server.md` says that the box of a job that waits for approval shows "Waits for approval",
  that a job that ended with no approval shows its state in place of a run time, and that the box of a run keeps its
  status.
- [ ] "The Timeline" describes the approval part before the wait part, its title, a job that waits, a job that ended
  with no approval, a job whose approval gives no time, and the note; the sentence that the bar of a job has two parts
  no longer holds and changes.
- [ ] "The Details of a Run or a Job" says that the wait of a job with an approval is its wait for a runner after the
  approval, and that the approval gives the wait for approval.
- [ ] The sentence of `docs/cli.md` that `gh pipeline` counts the wait for an approval in the wait of a job stays, and
  `docs/server.md` says that the board shows it apart because it reads the approvals.
- [ ] The paragraph of the timeline in "The Board" of `docs/design.md` names the approval part.

**Affected Files/Modules:**
- `docs/server.md` — "The Graph", "The Timeline" and "The Details of a Run or a Job"
- `docs/design.md` — "The Board"

**Patterns to Follow:**
- `docs/server.md:1192-1240`
- `docs/server.md:1328-1382`
- `docs/server.md:1383-1455`
- `docs/design.md:452-500`

**Testable:** No

**Certainty:** high — each section describes the parts and the texts of a job in the same way.

**Blast radius:** low

**Verification:** manual wiring check: each sentence matches the code of tasks 1 to 4

**Depends on:** Task 4

## Summary

- 5 tasks. The rules of the two waits come first, because the text of a box and the parts of a bar both use them.
  The text of a job that waits follows, so the graph shows "Waits for approval" before the timeline changes. The
  placement of the approval part comes next, apart from its drawing, so internal/layout lands with its own tests. The
  drawing of the part and the docs end it.
- Story criteria covered: a job that waits for approval shows "Waits for approval" on the graph, not "Queued" (tasks 1
  and 2); the timeline shows the wait for an approval apart from the wait for a runner (tasks 1, 3 and 4).
- Tasks 2 and 4 both change `internal/view/timeline.go` and `internal/view/job_details.go`: task 2 the text and the
  state word of a row, task 4 its parts and its waits. A fix of one does not touch the lines of the other.
- A routine change of one page: no task is low certainty or high blast radius.
