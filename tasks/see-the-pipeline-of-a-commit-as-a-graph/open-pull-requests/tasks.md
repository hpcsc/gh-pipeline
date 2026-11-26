## Contents
1. Task 1: Read the open pull requests and the merged pull requests of a repository
2. Task 2: Keep the pull requests of a repository with the runs of each open one
3. Task 3: Read the pull requests of a repository in its backfill
4. Task 4: List the open pull requests on the page of a repository
5. Task 5: Document the pull requests on the board

## Story Reference

From US-008, "See the pipeline of a commit as a graph", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-008`).

The backfill of a repository reads its open pull requests: the 50 that GitHub updated last, each with its head
commit and the runs of that commit with their jobs. It also reads the pull requests that GitHub merged among the 100
closed pull requests that it updated last, each with the commit that its merge put on the base branch, so that a
commit of the default branch can name the pull request that brought it. The page of a repository lists the open pull
requests under the pushes. Each row shows the short SHA of the head commit, the title of the pull request, its
number, and one status icon for each run of the head commit.

Story acceptance criteria that this change covers:
- The page of a repository lists the open pull requests. Each row shows the short SHA, the subject (the title of the
  pull request), the pull request number, and one status icon for each run. (The pushes to the default branch are
  not here.)

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run.
  - Logs. The board and the CLI link to GitHub for them.
  - Alerts, and charts of trends over many weeks.
  - CI systems other than GitHub Actions.
- No page shows a merged pull request. The store keeps the merged pull requests only to name the pull request of a
  commit.
- The pull requests are as the backfill read them. A pull request that opens, closes or gets a new head commit after
  the backfill does not change on the page; the `pull_request` webhook still changes nothing.
- Earlier head commits of a pull request, and its runs on them.
- A pull request closed with no merge.
- The base branch of a pull request does not filter the list: every open pull request shows.
- A row selects nothing: the page shows no header of a commit and no graph.
- The page has no script. The content security policy of the server does not change.

**Deferred:**
- None.

## Codebase Context

- `internal/github/client.go`: `Commits` (`:65-83`) reads a list over pages and stops at the number asked for, with
  the error map of `explain` (`:313-330`). `Commit` (`:42-54`) reads one commit with its author, time and parents.
  `Runs` (`:85-126`) reads the runs of a SHA with their jobs. The App has the Pull requests read permission
  (`docs/server.md:133-139`).
- `internal/store/store.go`: `KeepCommit` (`:209-225`, statements `:408-430`) keeps a commit with its runs and jobs
  in one step; `Commits` gives the commits of the default branch that the backfill kept, newest first;
  `MarkBackfilled` (`:174-207`) checks the kept rows before it marks a repository. A repository that leaves the store
  takes its rows with it through `ON DELETE CASCADE` (`:42-82`). The store records the version of its tables and, at
  open, rebuilds the tables of the backfill of an older version.
- `internal/server/backfiller.go:65-94` reads the default branch, its commits and the runs of each commit, and keeps
  each commit in one step; a refusal stops the backfill of that repository (`:49-63`). Its tests use the fake GitHub
  of `internal/server/setup_test.go:866-911` and `backfillingBoard` (`internal/server/backfiller_test.go:467-475`).
- The page of a repository is `commitsView` in `internal/server/commits_view.go` with
  `internal/server/templates/commits.html`, after `internal/server/repositories_view.go:30-61`. It lists the pushes
  with a status icon for each run.
- `docs/prototype/board.html:705-721`: the section "Open pull requests" under the pushes, with "PR #N" in place of
  the time and the title of the pull request.
- `tasks/learnings.md`: a read of `github.Client` and its errors is one task, with a test of each branch in
  `internal/github/client_test.go`; a store transaction writes before it reads; the backfill of a repository runs
  once; Go commands run through `mise exec`.
- Words: the "head commit" of a pull request is the newest commit of its branch, which its `pull_request` runs run on.
  The "merge commit" of a merged pull request is the commit that its merge put on the base branch (`merge_commit_sha`
  of GitHub).

## Tasks

### Task 1: Read the open pull requests and the merged pull requests of a repository

**Behavior:** The client reads the open pull requests of a repository and the pull requests that GitHub merged among
the closed ones, each with its number, its title, its address on GitHub, and its head commit or its merge commit.

**Acceptance Criteria:**
- [x] The client gives the open pull requests that GitHub updated last, at most 50, each with its number, its title,
  its address on GitHub and the SHA of its head commit. An open pull request has no merge commit.
- [x] The client gives the merged pull requests among the 100 closed pull requests that GitHub updated last, each
  with the SHA of its merge commit. A pull request closed with no merge is not among them.
- [x] A repository with no pull request gives none, and no error.
- [x] A refusal for the rate limit tells when the limit resets. Any other refusal gives the error of the other reads
  of the client.

**Affected Files/Modules:**
- `internal/github/client.go` — the reads of the pull requests.
- `internal/github/client_test.go`
- `internal/github/testdata/` — trimmed answers of GitHub for the open and the closed pull requests.
- `internal/pipeline/pull_request.go` — new: the pull request.

**Patterns to Follow:**
- `internal/github/client.go:65-83`
- `internal/github/client.go:313-330`
- `internal/github/client_test.go:202-315`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/client.go:65-83` reads a list over pages up to a count with the same error map.

**Blast radius:** low — a read of one repository.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the pull requests of a repository with the runs of each open one

**Behavior:** The store keeps an open pull request with its head commit, the runs of that commit and their jobs, in
one step, and keeps the merged pull requests of a repository. It gives the pull requests of a repository back. The
head commit of a pull request is not a commit of the default branch.

**Acceptance Criteria:**
- [ ] The store keeps an open pull request with its head commit and the runs and jobs of that commit in one step, and
  gives back the runs of the head commit as it does for a commit of the default branch.
- [ ] The store keeps the merged pull requests of a repository, each with its merge commit.
- [ ] The store gives the pull requests of a repository, the open ones by number, newest first, and not the pull
  requests of another repository.
- [ ] The head commit of an open pull request is not among the commits of the default branch, unless the backfill
  kept it as a commit of the default branch too, and a later keep of it as a head commit does not take it off the
  default branch.
- [ ] A second keep of a pull request keeps it once, with what the second keep holds.
- [ ] A repository that leaves the store takes its pull requests with it.
- [ ] The version of the tables goes up: a store of the earlier version opens with no pull request, its
  installations, repositories and deliveries as they were, and every repository among the repositories to backfill.
- [ ] A pull request that the store refuses gives an error that names it, and the store keeps nothing of it.

**Affected Files/Modules:**
- `internal/store/store.go` — the table of pull requests and the commits of the default branch.
- `internal/store/store_test.go`

**Patterns to Follow:**
- `internal/store/store.go:209-225`
- `internal/store/store.go:408-430`
- `internal/store/store.go:174-207`
- `internal/store/store_test.go:395-539`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/store/store.go:209-225` keeps a commit with its runs in one step; the variation is a
commit kept as the head of a pull request, apart from the commits of the default branch.

**Blast radius:** low — a new table whose rows the backfill reads again; the rebuild of an older store is the one the
store already has.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Read the pull requests of a repository in its backfill

**Behavior:** After the commits of the default branch, the backfill reads the open pull requests, and for each one its
head commit and the runs of that commit with their jobs, and keeps each in one step. Then it reads and keeps the
merged pull requests.

**Acceptance Criteria:**
- [ ] The backfill keeps each open pull request with its head commit and the runs and jobs of that commit, and then
  the merged pull requests.
- [ ] The backfill keeps no run of a head commit that GitHub created before the days to keep runs.
- [ ] A refusal of GitHub while the backfill reads the pull requests, a head commit or its runs stops the backfill
  of that repository as other refusals do, and what it kept stays.
- [ ] After a backfill that finishes, the store holds only the pull requests that this backfill read: a pull request
  that an earlier backfill kept and that is no longer open is gone.
- [ ] A repository with no pull request finishes its backfill.
- [ ] The log line of a finished backfill names the number of open pull requests that it kept.

**Affected Files/Modules:**
- `internal/server/backfiller.go`
- `internal/server/backfiller_test.go`
- `internal/server/setup_test.go` — the answers of the fake GitHub for the pull requests and a commit read alone.

**Patterns to Follow:**
- `internal/server/backfiller.go:65-94`
- `internal/server/backfiller_test.go:36-56`
- `internal/server/backfiller_test.go:120-133`
- `internal/server/setup_test.go:874-911`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/backfiller.go:65-94` reads commits and runs in the same way and keeps each
commit in one step.

**Blast radius:** low — reads of the repositories of the installation, with the token that the backfill uses.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: List the open pull requests on the page of a repository

**Behavior:** Under the pushes, the page of a repository lists its open pull requests, newest number first. Each row
shows the short SHA of the head commit, the title of the pull request, its number, and one status icon for each run
of the head commit.

**Acceptance Criteria:**
- [ ] The page lists the open pull requests of the repository under the pushes, newest number first.
- [ ] A row shows the short SHA of the head commit, the title of the pull request, its number in place of the time,
  and one status icon for each run of the pipeline of the head commit, as the rows of the pushes do.
- [ ] The head commit of a pull request does not show as a push.
- [ ] A merged pull request does not show.
- [ ] A repository with no open pull request shows no section of pull requests.
- [ ] Each title shows as text, never as markup.

**Affected Files/Modules:**
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `docs/prototype/board.html:705-721`
- `internal/server/repositories_view.go:30-61`
- `internal/server/templates/repositories.html`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — the prototype draws this section (`docs/prototype/board.html:705-721`) and the rows of the
pushes are on the same page; the variation is a row that shows the number of a pull request in place of a time.

**Blast radius:** low — the page keeps its rule of who can open it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 5: Document the pull requests on the board

**Behavior:** `docs/server.md` tells which pull requests the backfill reads and keeps, the calls that this costs, and
what the page of a repository shows of them.

**Acceptance Criteria:**
- [ ] The table of the store in `docs/server.md` lists the table of pull requests, and says that the head commit of a
  pull request is not a commit of the default branch.
- [ ] The section of the backfill tells which pull requests it reads, and the table of calls counts the reads of the
  pull requests, of each head commit, and of its runs and jobs, with a worked example.
- [ ] The section of the page of a repository tells what a row of a pull request shows, and that the pull requests
  stay as the backfill read them.
- [ ] The example log line of a finished backfill matches the log line of the server.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:183-211`
- `docs/server.md:378-455`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:420-439` counts the calls of the backfill in the same way.

**Blast radius:** low — documentation.

**Verification:** Read `docs/server.md` against the behaviour of Tasks 1–4.

**Depends on:** Task 3, Task 4

## Summary

- 5 tasks. The read comes first (Task 1), then the store (Task 2), the backfill that fills it (Task 3), and the page
  (Task 4), which needs only the store. The documentation closes it (Task 5).
- Story criterion covered: the open pull requests of the list of the page of a repository, with the short SHA, the
  subject, the pull request number and a status icon for each run.
- The merged pull requests ride with the same read and table; no page shows them here, and they let a commit name the
  pull request that brought it.
- No task is `high` blast radius or `low` certainty.
