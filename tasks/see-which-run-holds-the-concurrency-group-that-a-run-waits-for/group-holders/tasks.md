## Contents
1. Task 1: Read the runs of a repository that can hold a concurrency group
2. Task 2: Find the run or the job that holds the concurrency group of a wait
3. Task 3: Show the concurrency group of a waiting run and its holder in the details of the run
4. Task 4: Show the concurrency group of each waiting job and its holder in the details of its box
5. Task 5: Tell in docs/server.md and docs/design.md how the board finds the run that holds a concurrency group

## Story Reference

From US-024, "See which run holds the concurrency group that a run waits for", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-024`).

The details of a wait for a concurrency group link to the run that holds the group. GitHub does not record which run
holds a group, so the board finds it: among the runs of the repository that the store holds, on any commit and any
branch, the run whose workflow-level group has the same name, with no regard to case, and that has passed its wait:
its status is `in_progress`, `queued` or `waiting`. A job whose own key gives the group can hold it too. The details of
a run that waits for its group then name the group and link to the details of the run that holds it, on the page of
its commit, with its state, its commit and its head branch. The details of a box of jobs do the same for each job of
the box that waits for its own group.

When the board finds no name of the group, or no run that holds it, the box shows "Waits for a concurrency group",
and the details say what the board cannot find: the value of the key that it does not know, that it holds no
workflow file of the run, or that it holds no run that holds the group.

The board reads these runs from its store, and only for a page whose selected commit has a run or a job that waits
for its concurrency group. It reads nothing new from GitHub.

Story acceptance criteria that this change covers:
- The details of the run link to the run that holds the group, also when that run belongs to another commit or
  another branch.
- A job with its own concurrency group shows its wait in the same way: in the details of its box.
- When the board cannot find the name of the group, or the run that holds it, the run shows "Waits for a concurrency
  group" with no link. The details say what the board cannot find.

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
- A run that holds the group on a commit that the store does not hold, for example on a branch that the board does not
  keep, is not found, and neither is a run beyond the 100 newest runs of the repository that have passed their wait.
  The wait then shows "Waits for a concurrency group".
- A run or a job that GitHub cancelled in its wait shows its state as before, with no link to another run.
- The board reads nothing new from GitHub: no list of the runs in progress of a repository, and no annotation of a
  cancelled job.
- The timeline, the rows of the jobs in the details, the list of commits and the pull requests show a wait for a
  concurrency group as before: the status `pending`, and the word of the state "queued".
- `gh pipeline`, its JSON document and its watch do not change.

**Deferred:** The run that replaced a run that GitHub cancelled in its wait.

## Codebase Context

- Live on PostHog/posthog on 2026-12-03: run 47090991426 (Python CI, push on master) waited with the status `pending`
  while run 47090851150 (Python CI, push on master, commit e5807248) was `in_progress`; both have the group
  `Python CI-refs/heads/master`. The holder completed at 10:58:18 UTC. The docs of GitHub say that one run or job of a
  group runs at a time, that a group name has no regard to case, and that the run or job that waits is `pending`; they
  do not say that a job-level group and a workflow-level group of the same name are one group, and they say that names
  must differ across workflows so that one does not cancel the other.
- `Store.RunsNotCompleted` reads the runs of a repository on every commit (`internal/store/store.go:995-1028`), and
  `Store.Deployments` gives each deployment what the workflow file of its run says, from the files that the store
  keeps by blob SHA (`:1355-1420`, `contentsOfFiles` at `:1422-`). `github.WorkflowFiles.GiveConcurrencyGroups` gives
  the runs and the jobs of a commit their groups.
- `selectedCommitOf` reads the runs and the files of the selected commit and builds the graph and the details
  (`internal/view/commits_view.go:318-373`). The details of a run name the upstream run as a link to its details
  (`run_details.go:19-60`); the details of a box of jobs show each approval of its jobs once
  (`job_details.go:24-52`, template `templates/commits.html:85-117`). `commitAddressOf` gives the address of the page
  of any commit (`commits_view.go:375-377`), and `selection` the addresses below a commit
  (`selection.go:45-63`).
- Learning "A planned file of template data whose type groups never refer to each other is two files": the template
  data of a wait for a concurrency group is used by the details of a run and of a box of jobs, so it stands in a file
  of its own.
- Learning "A rule of internal/pipeline over a job and a record of its run is a method of Run that takes the job".
- Learning "A page part that shows a count and its list reads both in one store read": the holders come from one read.
- The page fetches itself on each update of its repository (learning "New data on the jobs of the selected commit
  reaches the header, the graph, the timeline and the details"), so a holder that completes, which the worker or the
  poll keeps with an update of the same repository, leaves the details of the wait with no reload.

## Tasks

### Task 1: Read the runs of a repository that can hold a concurrency group

**Behavior:** The store gives the runs of a repository, on every commit, that have passed their wait for a
concurrency group: their status is `in_progress`, `queued` or `waiting`. Each run comes with its head SHA, its head
branch, its jobs, and the concurrency groups of the run and of its jobs from the workflow file that the store keeps
for it. The read is bounded.

**Acceptance Criteria:**
- [x] The read gives each run of the repository whose status is `in_progress`, `queued` or `waiting`, on any commit,
  with its head SHA, and no run of another repository, no `pending` run and no completed run.
- [x] Each run has its jobs and its head branch, and the run and each of its jobs have the concurrency group that the
  workflow file kept for the run gives them; a run whose file the store does not hold has none.
- [x] The read gives at most 100 runs, the newest first by creation, and a test holds 101 such runs.
- [x] The read is one store method, and a store error names the repository.

**Affected Files/Modules:**
- `internal/store/store.go` — the new read, after `runsNotCompleted`
- `internal/store/store_test.go` — a group "runs that can hold concurrency groups" of `TestStore`, after "runs not
  completed"

**Patterns to Follow:**
- `internal/store/store.go:995-1028`
- `internal/store/store.go:1355-1420`
- `internal/store/store_test.go:3019-3124`

**Testable:** Yes

**Certainty:** medium — `RunsNotCompleted` reads runs on every commit and `Deployments` gives values from the kept
files at read (`store.go:995-1028`, `:1355-1420`); the variation is to give each run the groups of the files of its
own commit.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Find the run or the job that holds the concurrency group of a wait

**Behavior:** `pipeline.Run` finds, among the runs that the store gave, the holder of its concurrency group, and the
holder of the group of one of its jobs. A holder is a run whose workflow-level group has the same name, or a job whose
own group has the same name, with no regard to case, whose status is `in_progress`, `queued` or `waiting`. A group
with no name has no holder.

**Acceptance Criteria:**
- [x] The holder of the group of a run is another run whose group has the same name with no regard to case, and whose
  status is `in_progress`, `queued` or `waiting`; or a job of such a run whose own group has the same name and whose
  status is one of these. The holder can belong to another commit or another branch.
- [x] The holder of the group of a job is found in the same way, and is never that job; another job of the same run
  can hold it.
- [x] A `pending` run or job, a completed run or job, and a run or job of a group with another name hold nothing.
- [x] When more than one run or job matches, the holder is the one that GitHub created last.
- [x] A run or a job with no group, or whose group has no name, has no holder, and so has a group that no run holds.

**Affected Files/Modules:**
- `internal/pipeline/holder.go` — new: the type `Holder`
- `internal/pipeline/run.go` — the two methods that find the holder, after `UpstreamNotFound` (`:133-135`)
- `internal/pipeline/run_test.go` — a group "holder of a concurrency group" of `TestRun`, after "wait after the
  upstream run" (`:149-205`)

**Patterns to Follow:**
- `internal/pipeline/run.go:141-149`
- `internal/pipeline/run_test.go:276-336`

**Testable:** Yes

**Certainty:** low — the design is itself what the task decides: GitHub records no holder of a group, so this rule is
the board's own.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Show the concurrency group of a waiting run and its holder in the details of the run

**Behavior:** When the selected commit has a run or a job that waits for its concurrency group, the page reads the
runs that can hold a group once, and finds the holder of each wait. The box of a run that waits shows "Waits for" and
the name of its group only when the board finds a holder, and "Waits for a concurrency group" when it finds no name or
no holder. The details of the run tell, under why the run started, the group that it waits for and the run that holds
it, as a link to the details of that run on the page of its commit, or what the board cannot find.

**Acceptance Criteria:**
- [x] The details of a run that waits name its group and link to the details of the holder at the address of the
  page of the commit of the holder with `runs/` and its ID, with the shown branch of the page; they show the name of
  the workflow of the holder and "run" with its ID, its state, the short SHA of its commit and its head branch. A
  holder on the same commit links to the same page.
- [x] A holder that is a job shows the name of the job too, and links to the details of its box at the address with
  `jobs/` and its ID.
- [x] A run whose group has no name shows "Waits for a concurrency group" in its box, and its details name the value
  of the key that the board does not know; a run with no group say that the board holds no workflow file of the run,
  or that the file names no concurrency key; a group with no holder names the group and says that the board holds no
  run that holds it. None of these shows a link to another run.
- [x] A page whose selected commit has no run or job that waits reads no runs of other commits, and its details show
  no concurrency group.
- [x] Each name, branch and login from GitHub or from a workflow file shows as text, never as markup.

**Affected Files/Modules:**
- `internal/view/concurrency_group.go` — new: the template data of a wait for a concurrency group and of its holder
- `internal/view/run_details.go` — the field of the wait of a run
- `internal/view/commits_view.go` — `selectedCommitOf` reads the runs that can hold a group, and the text of the box
  of a run
- `internal/view/templates/commits.html` — the details of a run, after "Link to the upstream run" (`:93-95`)
- `internal/view/commits_view_test.go` — the group "details" of `TestCommitsView`, after "each name, event and login
  from GitHub in why the run started shows as text" (`:4187-4206`), and the group "graph"

**Patterns to Follow:**
- `internal/view/run_details.go:19-60`
- `internal/view/commits_view.go:318-373`
- `internal/view/commits_view_test.go:4096-4206`

**Testable:** Yes

**Certainty:** medium — the details of a run link to the details of its upstream run (`run_details.go:19-60`); the
variation is a link to a run of another commit, through the address of that commit.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2

### Task 4: Show the concurrency group of each waiting job and its holder in the details of its box

**Behavior:** The box of one job that waits for its own concurrency group shows its name only when the board finds a
holder, as the box of a run does. The details of a box of jobs show, above the table of its jobs, each group that a job
of the box waits for, once, in the order of the jobs, with its holder or what the board cannot find.

**Acceptance Criteria:**
- [x] The details of a box with a job that waits show its group and its holder in the same way as the details of a
  run, above the table of the jobs; two jobs of the box that wait for one group show it once.
- [x] The box of one job that waits shows "Waits for a concurrency group" when the board finds no name or no holder.
- [x] A box of jobs with no job that waits shows no concurrency group, and its approvals show as before.

**Affected Files/Modules:**
- `internal/view/job_details.go` — the field of the waits of the jobs of a box, after `MoreNeeds`, and the statement
  that fills it, after the YAML key and the needs (`:32-35`)
- `internal/view/commits_view.go` — the text of the box of one job
- `internal/view/templates/commits.html` — the details of a box of jobs, between the YAML key (`:98-105`) and the
  table (`:106`)
- `internal/view/commits_view_test.go` — the group "details", after "a box with no YAML key shows no YAML key found,
  and no needs" (`:4363-4377`)

**Patterns to Follow:**
- `task:3`
- `internal/view/job_details.go:24-52`
- `internal/view/commits_view_test.go:4310-4377`

**Testable:** Yes

**Certainty:** high — the details of a box of jobs show each approval of its jobs once (`job_details.go:24-52`), and
Task 3 makes the data of a wait.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the board finds the run that holds a concurrency group

**Behavior:** The docs tell what the details of a wait show, when the box shows "Waits for a concurrency group", and
how the board finds the run that holds a group.

**Acceptance Criteria:**
- [ ] "The Details of a Run or a Job" of `docs/server.md` tells what the details of a run and of a box of jobs show
  for a wait for a concurrency group, the link, and each text of what the board cannot find.
- [ ] "The Graph" of `docs/server.md` tells that the box names the group only when the board finds its holder.
- [ ] A new section "The Run That Holds a Concurrency Group" under "How gh-pipeline Finds Each Link" of
  `docs/design.md`, after "The Concurrency Group of a Run or a Job", tells the rule of the holder, why it is the
  board's own, the bound of 100 runs, and that a run on a commit that the store does not hold is not found.

**Affected Files/Modules:**
- `docs/server.md` — "The Graph" (`:1364-1510`) and "The Details of a Run or a Job" (`:1585-1688`)
- `docs/design.md` — "How gh-pipeline Finds Each Link"

**Patterns to Follow:**
- `docs/server.md:1606-1616`
- `docs/design.md:121-167`

**Testable:** No

**Certainty:** high — the docs of the upstream run, a link that GitHub does not record, in the same sections.

**Blast radius:** low

**Verification:** manual check of the docs against the page and the code

**Depends on:** Task 4

## Summary

- 5 tasks: the read, the rule, the details of a run, the details of a box of jobs, the docs. The rule comes before
  the page, and the run before the job, whose details reuse the data of Task 3.
- Covered: the link to the holder (criterion 2), the details of a job that waits (criterion 3, details), and the
  texts when the board finds no name or no holder (criterion 5).
- Task 2 is low certainty: the rule of the holder is the board's own, because GitHub records none.
