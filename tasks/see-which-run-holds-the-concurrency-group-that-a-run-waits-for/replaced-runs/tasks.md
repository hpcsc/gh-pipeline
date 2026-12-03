## Contents
1. Task 1: Read the runs of a repository that GitHub created in a span of time
2. Task 2: Find the newer run that replaced a run cancelled in its wait
3. Task 3: Show that a newer run replaced a run in its box and its details
4. Task 4: Tell in docs/server.md and docs/design.md how the board finds the run that replaced a run

## Story Reference

From US-024, "See which run holds the concurrency group that a run waits for", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-024`).

A run that a newer run of its concurrency group replaced links to that newer run. GitHub keeps at most one run of a
group in the status `pending`, and a newer run of the group cancels it. GitHub records no reason for the cancel: the
cancelled run has no job, so it has no check run and no annotation. The board finds the newer run itself: a run that
ended `cancelled` with no job ended in its wait, and the newer run of the same group that GitHub created after it,
in the minute before its end, replaced it. The box of the run then shows "Replaced by a newer run" in place of its run
time, and its details link to the details of the newer run on the page of its commit.

Live on PostHog/posthog on 2026-12-03 (Python CI, push on master, group `Python CI-refs/heads/master`), each run that
GitHub cancelled in its wait had 0 jobs, and ended 1 to 2 seconds after GitHub created the next run of the group:

| Cancelled run | Created | Ended | Next run of the group, created |
| --- | --- | --- | --- |
| 47090877663 | 10:55:29 | 10:55:40 | 47090904232, 10:55:39 |
| 47090904232 | 10:55:39 | 10:55:51 | 47090932459, 10:55:49 |
| 47090932459 | 10:55:49 | 10:56:02 | 47090962199, 10:56:00 |
| 47090962199 | 10:56:00 | 10:56:12 | 47090991426, 10:56:11 |

Story acceptance criterion that this change covers:
- A run that GitHub cancelled because a newer run of the group replaced it shows "Replaced by a newer run", and links
  to that run.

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
- A run that a newer run cancelled after GitHub created a job of it, with `cancel-in-progress`, shows "cancelled" as
  before. The board reads no annotation "Canceling since a higher priority waiting request for … exists", which GitHub
  writes on such a job (live: PostHog/posthog run 47089153117, job 144193336563).
- A job that a newer job of its own concurrency group replaced shows its state as before.
- A run whose group has no name, and a run whose newer run is on a commit that the store does not hold, show
  "cancelled" as before, with no link.
- The board does not read the key `queue`. In a group with `queue: max`, GitHub keeps up to 100 runs `pending` and
  cancels none for a newer run, so a run of such a group that a person cancelled in its wait, in the minute after
  GitHub created a newer run of its group, shows "Replaced by a newer run".
- The timeline shows the bar of a replaced run as before.
- `gh pipeline`, its JSON document and its watch do not change.

**Deferred:** None. This change ends where its criterion ends.

## Codebase Context

- A run that GitHub cancelled in its wait has the status `completed`, the conclusion `cancelled`, no job, and a check
  suite with no check run (live: PostHog/posthog run 47090962199, check suite 127355031340). Its start is its creation,
  and the board takes its end from `updated_at` (`internal/github/client.go:951-956`), so its box shows its wait as a
  run time, with the icon of a cancelled run (`text.RunTimeOrStatus`, `internal/cli/text/text.go:278-296`).
- The docs of GitHub: "By default, any existing `pending` job or workflow in the same concurrency group will be
  canceled", and with `queue: max` "Up to 100 jobs or workflow runs can be `pending`", the next ones cancelled.
- The runs that can hold a concurrency group come from one store read on every commit, with the groups of their
  workflow files (`Store.RunsThatCanHoldConcurrencyGroups`), and the details of a wait show its group and a link to a
  run of the group on the page of its commit (`internal/view/concurrency_group.go`, `run_details.go`). The rule of the
  holder is a method of `pipeline.Run` (`internal/pipeline/run.go`).
- `Store.RunsNotCompleted` is the pattern of a read of the runs of a repository on every commit
  (`internal/store/store.go:995-1028`).
- The box of a run shows `newShownRunTime` (`internal/view/commits_view.go:532-535`); the right column of the timeline
  shows it too, and holds about 18 characters (learning "The right column of the timeline has a fixed width").

## Tasks

### Task 1: Read the runs of a repository that GitHub created in a span of time

**Behavior:** The store gives the runs of a repository, on every commit, that GitHub created in a span of time, each
with its head SHA, its head branch, its jobs and the concurrency groups of its workflow file. The read is bounded.

**Acceptance Criteria:**
- [x] The read gives each run of the repository, on any commit and in any state, whose creation is at or after the
  start of the span and at or before its end, oldest first by creation, and no run of another repository.
- [x] Each run has its head SHA, its head branch, its jobs, and the concurrency groups that the workflow file kept for
  it gives the run and its jobs.
- [x] The read gives at most 100 runs, and a test holds 101 runs in the span.

**Affected Files/Modules:**
- `internal/store/store.go` — the new read, after the read of the runs that can hold a concurrency group
- `internal/store/store_test.go` — a group "runs created between" of `TestStore`

**Patterns to Follow:**
- `internal/store/store.go:995-1028`
- `internal/store/store_test.go:3019-3124`

**Testable:** Yes

**Certainty:** high — the read of the runs that can hold a concurrency group reads runs on every commit with their
groups, and `RunsNotCompleted` before it (`store.go:995-1028`).

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Find the newer run that replaced a run cancelled in its wait

**Behavior:** `pipeline.Run` finds, among the runs that the store gave, the newer run that replaced it. A run ended
in its wait for its concurrency group when it completed `cancelled` with no job. The newer run that replaced it is the
first run, by creation, whose group has the same name with no regard to case, that GitHub created after it, and in
the minute before its end.

**Acceptance Criteria:**
- [x] A run that completed `cancelled` with no job, whose group has a name, takes as its replacement the first other
  run by creation whose workflow-level group has the same name with no regard to case, created after the run, at or
  before its end, and at most one minute before its end. The four runs of the Story Reference each find the next run of
  their row.
- [x] A run with a job, a run that did not end `cancelled`, a run whose group has no name, and a run with no group have
  no replacement.
- [x] A run of the group created more than one minute before the end, or after the end, and a run of a group with
  another name, are not a replacement.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the method that finds the replacement, after the methods of the holder
- `internal/pipeline/run_test.go` — a group "replacement" of `TestRun`, after the group "holder of a concurrency
  group"

**Patterns to Follow:**
- `internal/pipeline/run.go:126-131`
- `internal/pipeline/run_test.go:149-205`

**Testable:** Yes

**Certainty:** low — the design is itself what the task decides: GitHub records no reason for the cancel, so the rule
of the times is the board's own, seen live on four runs of one repository.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Show that a newer run replaced a run in its box and its details

**Behavior:** When the selected commit has a run that completed `cancelled` with no job, the page reads the runs of
the repository created in the span that `Run.ReplacementSpan` gives it (the minute before its end, from its creation
at the earliest), once for each such run whose group has a name, and finds its replacement. The box of a
replaced run shows "Replaced by a newer run" in place of its run time, and the details of the run tell, under why the
run started, the group and the newer run as a link to its details on the page of its commit.

**Acceptance Criteria:**
- [x] The box of a replaced run shows "Replaced by a newer run" with the icon of a cancelled run, cut to fit its box
  with the whole text in its title, and the word of its state stays "cancelled".
- [x] The details of a replaced run name its group and link to the details of the newer run at the address of the page
  of its commit with `runs/` and its ID, with the shown branch of the page, and show the name of its workflow, "run"
  with its ID, its state, the short SHA of its commit and its head branch.
- [x] A cancelled run with no replacement shows its run time and no concurrency group, as before.
- [x] A page whose selected commit has no run that completed `cancelled` with no job reads no runs created in a span.
- [x] Each name and branch from GitHub or from a workflow file shows as text, never as markup.

**Affected Files/Modules:**
- `internal/view/concurrency_group.go` — the newer run of a replaced run
- `internal/view/group_run_finder.go` — the finder that gives the box and the details of a run its concurrency group
- `internal/view/run_details.go` — the replacement in the details of a run
- `internal/view/commits_view.go` — the read in `selectedCommitOf`, and the text of the box of a run
- `internal/view/templates/commits.html` — the box of a run (`:72`) and the details of a run
- `internal/view/commits_view_test.go` — the groups "graph" and "details" of `TestCommitsView`

**Patterns to Follow:**
- `internal/view/run_details.go:19-60`
- `internal/view/commits_view.go:701-723`
- `internal/view/commits_view_test.go:4096-4206`

**Testable:** Yes

**Certainty:** medium — the details of a wait link to its holder on the page of its commit; the variation is a run
that completed, whose box shows a text in place of its run time.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2

### Task 4: Tell in docs/server.md and docs/design.md how the board finds the run that replaced a run

**Behavior:** The docs tell what the box and the details of a replaced run show, and the rule of the replacement with
its limits.

**Acceptance Criteria:**
- [ ] "The Graph" and "The Details of a Run or a Job" of `docs/server.md` tell what a replaced run shows, and that a
  run that a newer run cancelled after a job of it started shows "cancelled".
- [ ] "The Run That Holds a Concurrency Group" of `docs/design.md` tells the rule of the replacement, why it is the
  board's own, the minute, and the gap of a group with `queue: max`.

**Affected Files/Modules:**
- `docs/server.md` — "The Graph" (`:1364-1510`) and "The Details of a Run or a Job" (`:1585-1688`)
- `docs/design.md` — "How gh-pipeline Finds Each Link"

**Patterns to Follow:**
- `docs/server.md:1606-1616`
- `docs/design.md:121-167`

**Testable:** No

**Certainty:** high — the docs of the holder of a group, in the same sections.

**Blast radius:** low

**Verification:** manual check of the docs against the page and the code

**Depends on:** Task 3

## Summary

- 4 tasks: the read, the rule, the page, the docs.
- This change stands alone with 4 tasks because joined with the details of a wait it makes 9 tasks and 4 criteria,
  above the bounds of 7 tasks and 3 criteria; it changes an observable behaviour alone.
- Covered: criterion 4.
- Task 2 is low certainty: the rule of the times is the board's own, from GitHub's docs and four live runs.
