## Contents
1. Task 1: Read the head branch of each run from GitHub
2. Task 2: Keep the head branch of each run in the store
3. Task 3: Name the ref of a run in a concurrency key from its head branch
4. Task 4: Tell in docs/server.md and docs/design.md that the store keeps the head branch of a run

## Story Reference

From US-024, "See which run holds the concurrency group that a run waits for", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-024`).

The board names a concurrency group from the head branch of its run. Most concurrency keys name the branch of the run,
for example `deploy-${{ github.ref }}` or `${{ github.workflow }}-${{ github.head_ref || github.ref }}`. GitHub gives
each run a head branch, `head_branch`, and the board does not keep it. The board now reads the head branch of each
run, keeps it in the store, and gives the expressions of a concurrency key `github.ref`, `github.ref_name`,
`github.ref_type` and `github.head_ref` from it. So the box of a run or a job that waits for such a group shows the
name of the group, where it showed "Waits for a concurrency group".

GitHub gives the name of a tag as the head branch of a run of a tag push (live: rhysd/actionlint run 23759174226,
Release, head branch `v1.7.12`; junegunn/fzf run 42370481911, `v0.75.0`; BurntSushi/ripgrep run 45080355946, `16.0.0`).
The run gives no ref. The board takes the head branch of a push run as a tag only when the push trigger of its
workflow file names tags and no branches.

The store keeps the head branch in a new column of the table `runs`, so the tables get the next version: a store of
the version before drops and creates the tables of the backfill at its first open, and every repository backfills
again.

Story acceptance criterion that this change covers:
- A run that waits for its concurrency group shows "Waits for <group>" on the graph, for example "Waits for
  deploy-production": now also for a group whose key names the branch of the run.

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
- The board reads no pull request of a run. For a `pull_request` run, `github.ref` (`refs/pull/N/merge`),
  `github.base_ref`, `github.event.pull_request.number` and `github.event.number` stay unknown; for a
  `pull_request_target` run, `github.ref` and `github.base_ref` stay unknown. The list `pull_requests` of a run is not
  read: it can name pull requests of other repositories (live: PostHog/posthog run 47091345602, a push on master,
  lists 7 pull requests of forks), and it names none for a pull request from a fork.
- A run of a tag push whose workflow file also runs for branches, or names no filter, and a manual run on a tag, get
  `refs/heads/` and the tag as `github.ref`, because the run does not say that its head branch is a tag.
- `github.ref` stays unknown for a run of an event other than `push`, `workflow_dispatch`, `schedule` and
  `workflow_run`, and for a run with no head branch.
- The page shows no head branch, and no text of the page changes apart from the names of the groups.
- The CLI reads the head branch of a run and shows nothing new: `gh pipeline`, its JSON document and its watch do not
  change.

**Deferred:** None. This change ends where its criterion ends.

## Codebase Context

- `pipelineRun` maps a run of the REST API, of a `workflow_run` payload and of the poll to `pipeline.Run`
  (`internal/github/client.go:951-973`); `runOfCommit` keeps the head branch only for the events `push` and
  `workflow_dispatch`, as the branch of the branch selector (`internal/github/run_of_commit.go:18-27`). The fixtures
  of the runs already carry `head_branch` (`internal/github/testdata/runs_page_1.json`,
  `workflow_run_requested.json`). The test "gives every run whose head sha is the commit…" compares the whole runs
  (`internal/github/client_test.go:483-560`), and `TestRunChange` the whole change (`run_change_test.go:14-57`):
  learning "A new field of a run from the API goes in the full-struct runs test".
- The store keeps a run in `keepRun` and `keepNewerState` (`internal/store/store.go:592-645`), with the columns of
  `runs` at `:79-97`, and gives runs in `runsWithoutJobs` (`:969-993`) and `runsNotCompleted` (`:1003-1028`). The
  store is at version 11 (`store.go:26`). A new column takes the next version, which drops and creates the tables of
  the backfill (`rebuildOlderTables`, `:2024-`), as the run name did (commit 8d1ca79, version 7) and the newest
  commits behind did (commit c4caa91, version 11). The tests of the versions are in the group "open" of `TestStore`
  (`internal/store/store_test.go:81-430`).
- Learning "A field that the store keeps for a run needs a value in the run fixtures of each writer of runs": the
  worker keeps the run of a `workflow_run` delivery (`recordedCI`, `internal/server/worker_test.go:4250-4264`), the
  backfill the runs of the REST API (`ciRunAt`, `internal/server/backfiller_test.go:3174-3194`), and the poll the
  runs of its lists (`internal/poll/repository_poller_test.go:3756-3770`). The fakes serve `head_branch` from
  `RunOfCommit.Branch` (`internal/server/setup_test.go:1455-1461`, `internal/poll/fake_github_test.go:435-441`), so a
  fixture gives a run a head branch through `Branch`, with no change of the fakes.
- The values of a concurrency key stand in `internal/workflow/expression.go`, and the push trigger of a file is in the
  parse of actionlint (`WebhookEvent` with the filters `Branches`, `BranchesIgnore`, `Tags` and `TagsIgnore`), which
  `workflow.Parse` reads for `workflow_run` (`internal/workflow/workflow.go:31-53`).
- `head_branch` of a `workflow_run` run is the default branch (live: home-assistant/core runs 47092264232 and
  47092096427, head branch `dev`), and so is `github.ref` of such a run, as GitHub documents. `head_branch` of a
  `pull_request_target` run is the head branch of its pull request (live: aws/aws-cdk run 46860142745,
  `ibabalau/codebuild-service-role-override`), while `github.ref` of that event is the base branch.

## Tasks

### Task 1: Read the head branch of each run from GitHub

**Behavior:** Each run that the GitHub client reads, from the REST API, from a `workflow_run` payload and from the
lists of the poll, carries its head branch as GitHub gives it in `head_branch`, for every event. The branch of the
branch selector stays as it is.

**Acceptance Criteria:**
- [ ] `pipeline.Run` holds the head branch of the run, also for a `pull_request` run, a `workflow_run` run and a run
  of a tag push, whose head branch is the tag.
- [ ] The runs of a commit, a run by its ID, the newest runs, the runs in progress and a `workflow_run` delivery give
  the head branch, and the full-struct tests of the runs and of a run change hold it.
- [ ] `RunOfCommit.Branch` still names a branch only for `push` and `workflow_dispatch`.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the field of the head branch, after `Event` (`:26`)
- `internal/github/client.go` — `pipelineRun`
- `internal/github/client_test.go` — the groups "runs" and the reads of the poll lists
- `internal/github/run_change_test.go` — the run of a delivery

**Patterns to Follow:**
- `internal/github/client.go:951-973`
- `internal/github/client_test.go:483-560`
- `internal/github/run_change_test.go:14-57`

**Testable:** Yes

**Certainty:** high — `pipelineRun` maps each field of a run (`client.go:951-973`), and the run name came in the same
way.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** None

### Task 2: Keep the head branch of each run in the store

**Behavior:** The store keeps the head branch of each run in a new column of `runs`, writes it when it first keeps a
run and at each newer state, and gives it back with the runs of a commit and the runs that have not completed. The
tables take the next version, so a store of an earlier version drops and creates the tables of the backfill at its
first open, and the backfill reads the head branch of each run again.

**Acceptance Criteria:**
- [ ] The store gives each run the head branch that it kept, also after a newer state or a later attempt of the run.
- [ ] The worker keeps the head branch of the run of a `workflow_run` delivery, the backfill the head branch of each
  run that it reads, and the poll the head branch of each run of its lists: each path has a test with a run whose head
  branch is not empty.
- [ ] `const version` moves to the version after the one on `main` when this change starts (12 on `main` at e939ec1).
  A store of the version before opens with no commit, run, job or approval, and every repository to backfill, as the
  tests of the earlier versions say; a store of the new version keeps its rows, its head branches too.

**Affected Files/Modules:**
- `internal/store/store.go` — the column, the version, the keep and the reads of runs
- `internal/store/store_test.go` — the groups "open", "keep run", "runs" and "runs not completed" of `TestStore`
- `internal/server/worker_test.go` — the head branch of the run of a delivery
- `internal/server/backfiller_test.go` — the head branch of a run of the backfill
- `internal/poll/repository_poller_test.go` — the head branch of a run of the poll

**Patterns to Follow:**
- `internal/store/store.go:79-97`
- `internal/store/store.go:592-645`
- `internal/store/store.go:969-1028`
- `internal/store/store_test.go:395-430`
- `internal/server/worker_test.go:4250-4264`
- `internal/server/backfiller_test.go:3174-3194`

**Testable:** Yes

**Certainty:** high — the run name was kept in the same way, with a new version (`store.go:79-97`, `:592-645`; commit
8d1ca79).

**Blast radius:** high — a schema migration: the first start of a board on the new version drops and creates the
tables of the backfill and backfills every repository again, at the cost in calls of each version change, and a
server of version 11 then refuses the store.

**Verification:** tests pass

**Depends on:** Task 1

### Task 3: Name the ref of a run in a concurrency key from its head branch

**Behavior:** A concurrency key can name the branch of its run. The board gives `github.ref`, `github.ref_name` and
`github.ref_type` of a run of the events `push`, `workflow_dispatch`, `schedule` and `workflow_run` from its head
branch, and `github.head_ref` of a `pull_request` or `pull_request_target` run. So the PostHog key of Python CI gives
`Python CI-refs/heads/master` for a push on master, as GitHub names it.

**Acceptance Criteria:**
- [ ] For a run of `push`, `workflow_dispatch`, `schedule` or `workflow_run` with a head branch, `github.ref` is
  `refs/heads/` and the head branch, `github.ref_name` is the head branch and `github.ref_type` is `branch`.
- [ ] For a `push` run whose workflow file has a push trigger that names `tags` or `tags-ignore` and no `branches` or
  `branches-ignore`, `github.ref` is `refs/tags/` and the head branch, and `github.ref_type` is `tag`.
- [ ] For a `pull_request` or `pull_request_target` run, `github.head_ref` is the head branch.
- [ ] `github.ref`, `github.ref_name` and `github.ref_type` stay unknown for a run of any other event and for a run
  with no head branch, and `github.base_ref` of a pull request run stays unknown.
- [ ] A key `${{ github.workflow }}-${{ github.head_ref || github.ref }}` gives `CI-feature/retry` for a
  `pull_request` run of the head branch `feature/retry`, and `CI-refs/heads/main` for a push on `main`.

**Affected Files/Modules:**
- `internal/workflow/expression.go` — the values of the branch of a run
- `internal/workflow/workflow.go` — whether the push trigger of the file names only tags
- `internal/workflow/workflow_test.go` — the group "concurrency group" of `TestWorkflow`

**Patterns to Follow:**
- `internal/workflow/workflow.go:31-53`
- `internal/workflow/workflow_test.go:16-73`

**Testable:** Yes

**Certainty:** medium — `workflow.Parse` reads the trigger `workflow_run` of the file (`workflow.go:31-53`); the
variation is a value of a run whose meaning GitHub changes with the event and with the filters of the trigger.

**Blast radius:** low

**Verification:** tests pass

**Depends on:** Task 2

### Task 4: Tell in docs/server.md and docs/design.md that the store keeps the head branch of a run

**Behavior:** The docs tell that the store keeps the head branch of each run, that the tables have a new version with
its backfill, and which values of the branch a concurrency key gets.

**Acceptance Criteria:**
- [ ] The row of `runs` in "The Store" of `docs/server.md` names `head_branch`, and the list of versions says that the
  tables of the new version are the first with the head branch of a run, and what the first start on it backfills.
- [ ] The row of `runs` in "The Store" of `docs/design.md` names the head branch.
- [ ] "The Concurrency Group of a Run or a Job" of `docs/design.md` names the values of the branch, the rule of a tag
  push, and the values that stay unknown for a pull request run.

**Affected Files/Modules:**
- `docs/server.md` — "The Store" (`:494-656`)
- `docs/design.md` — "The Store" (`:409-449`) and "The Concurrency Group of a Run or a Job"

**Patterns to Follow:**
- `docs/server.md:505`
- `docs/server.md:620-640`
- `docs/design.md:435`

**Testable:** No

**Certainty:** high — the same rows and the same list name the run name and the newest commits behind.

**Blast radius:** low

**Verification:** manual check of the docs against the code

**Depends on:** Task 3

## Summary

- 4 tasks: the read, the keep with its version, the values, the docs. The order follows the data from GitHub to the
  key.
- This change stands alone with 4 tasks because it holds the schema migration of the story. With the names of the
  graph it makes 23 weighted files and 10 tasks, and with the details of a wait 22 files and 9 tasks, both above the
  bounds of 15 files and 7 tasks.
- Covered: criterion 1 for a group whose key names the branch of its run.
- Task 2 is high blast radius: a schema migration with a backfill of every repository.
