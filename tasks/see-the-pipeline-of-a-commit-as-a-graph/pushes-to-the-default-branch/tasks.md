## Contents
1. Task 1: Read the author, the time and the parents of each commit
2. Task 2: Keep the author, the time and the parents of each commit, and give the commits newest first
3. Task 3: Rebuild the tables of the backfill when the store holds an older version of them
4. Task 4: Group the commits of one push under its newest commit
5. Task 5: Open the page of a repository that the viewer can read, from the list of /
6. Task 6: List the pushes to the default branch on the page of a repository
7. Task 7: Document the page of a repository and the version of the store

## Story Reference

From US-008, "See the pipeline of a commit as a graph", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-008`).

A signed-in viewer opens the page of a repository from the list of `/`. The page lists the pushes to the default
branch that the store holds, newest first. Each row shows the short SHA and the subject of the newest commit of the
push, the time of that commit, one status icon for each run of the commit, and "+N in push" when N older commits
came in the same push. Only a viewer whose list of repositories from GitHub holds the repository can open its page.

The store keeps the author, the time and the parents of each commit, and gives the commits of a repository newest
first. The store records the version of its tables: a store whose tables an earlier version of the server made
rebuilds the tables that the backfill fills, and keeps its installations, repositories and deliveries.

Story acceptance criteria that this change covers:
- The page of a repository lists the pushes to the default branch, newest first. Each row shows the short SHA, the
  subject, the time, and one status icon for each run. A row shows "+N in push" when N older commits came in the
  same push. (The open pull requests and their rows are not here.)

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
- The open pull requests of a repository, and every commit that is not on the default branch.
- A row selects nothing: the page shows no header of a commit, no graph and no job.
- The page shows what the backfill read. A push after the backfill does not show, a run keeps the state that the
  backfill read, and the page does not change while it is open.
- Branches other than the default branch. The page does not name the default branch, because the store does not
  keep its name.
- Times show in UTC. The time zone of the viewer is out of scope.
- The rule of a push uses the runs and the parents of the commits. The board reads no record of a push: no `push`
  webhook, and no check suite, because the App has no Checks permission.
- The list of repositories that the store keeps from webhooks does not decide who can open a page.
- An upgrade of the store keeps no commit, run or job. The backfill reads them again.
- The page has no script. The content security policy of the server does not change.

**Deferred:**
- None.

## Codebase Context

- `internal/server/server.go:158-171`: `Server.ServeHTTP` sets `Referrer-Policy: no-referrer` and the constant
  `contentPolicy` (`:25`, no script source, inline styles only) on every answer, and `Cache-Control: no-store` on every
  page with a sign-in. `needsSignIn` (`:173-183`) opens only /signin, /signin/done, /webhooks and the setup pages
  before the setup ends. `server.New` registers the routes (`:100-112`).
- `internal/server/repositories_view.go:30-61`: GET / reads the list of repositories of the viewer through
  `signInOf(r).repositories(ctx)` (`internal/server/sign_in.go:38-55`, kept 10 minutes) under `gitHubCallTimeout`,
  ends the sign-in on `github.ErrUserTokenRefused`, and shows other refusals as a message. Its page is
  `internal/server/templates/repositories.html`. `github.Repository` (`internal/github/repository.go`) has `ID`,
  `InstallationID`, `Owner` and `Name`; the store keeps a repository by its ID with the name of the delivery that
  added it (`docs/server.md:368-369`).
- `internal/store/store.go`: the table `commits` (`:42-47`) holds `repository_id`, `sha` and `subject`. `KeepCommit`
  (`:209-225`, statements `:408-430`) keeps a commit with its runs in one step. `Commits` (`:227-246`) orders by rowid,
  so after a partial backfill the order is not newest first (decisions entry 11 of
  `tasks/run-a-board-for-the-repositories-of-a-team/decisions.md`). `Runs` (`:248-260`) gives the runs of a commit
  with their jobs. The schema is a list of `CREATE ... IF NOT EXISTS` (`:21-83`) that each open runs (`:440-447`);
  the store records no version of its tables. Times are TEXT in UTC in one layout (`:19`, `:432-438`).
  Installations and repositories come only from webhooks (`docs/server.md:371-376`).
- `internal/github/client.go:308-311` maps a commit for `Commit` (`:42-54`) and `Commits` (`:65-83`). The answer of
  GitHub holds the author, the committer time and the parents (`internal/github/testdata/commits_of_trunk.json`,
  `commit.json`). `Client.descendants` (`:261-275`) walks commits through their parents.
- `internal/pipeline`: `Commit` (`commit.go:3-10`), `Run` (`run.go:15-31`), `New` (`pipeline.go:17-55`), which puts
  the runs of `issue_comment`, `pull_request_review`, `pull_request_review_comment`, `schedule` and `dynamic` in
  `OtherRuns`. `internal/cli/text/text.go:109-127` turns the conclusion and the start of a run into a mark.
- Tests of a page: `internal/server/repositories_view_test.go:18-28` signs in with the fake GitHub of
  `internal/server/setup_test.go:838-856`; `internal/server/worker_test.go:430-435` opens the store of the data folder
  beside the server; `internal/server/deleter_test.go:85-88` installs repositories in it.
- `docs/prototype/board.html`: the states of a run (`:490-507`), the grouping of the commits of a push
  (`:684-692`), and the rows of the commit list (`:705-721`).
- `tasks/learnings.md`: a handler that calls GitHub has a timeout below the grace of a stop; a page with private data
  needs `no-store`, tested over requests as a browser makes them; a type for one screen of the board is a view
  (`commitsView`, after the Commits view of `docs/design.md:294-298`); a store transaction writes before it reads;
  a test makes the store fail with a trigger or a renamed table; the GitHub cases of a derived link are criteria;
  a change to / runs the tests of `internal/cli`; Go commands run through `mise exec`.
- Words: a "push" is the commits that came to the default branch at one time; its "newest commit" is the commit that
  GitHub runs the workflows of the push on. The "commits view" is the page of one repository. The "version" of the
  store is the version of its tables, and the "tables of the backfill" are the tables that the backfill fills.

## Tasks

### Task 1: Read the author, the time and the parents of each commit

**Behavior:** The client gives each commit with the name of its author, the time of its committer and the SHAs of
its parents, for a commit that it reads alone and for the commits of a branch.

**Acceptance Criteria:**
- [x] Each commit of a branch, and a commit read alone, carries the name of the author in the commit, the time of the
  committer, and the SHA of each parent in the order of the commit.
- [x] A commit with no parent, the first commit of a repository, has no parents.
- [x] The subject stays the first line of the message, and `gh pipeline` prints the same lines as before.

**Affected Files/Modules:**
- `internal/github/client.go` — the map of a commit.
- `internal/github/client_test.go` — the whole commit values of the "commit" and "commits" scenarios.
- `internal/github/testdata/` — a commit with no parent, when no answer has one.

**Patterns to Follow:**
- `internal/github/client.go:308-311`
- `internal/github/client_test.go:202-315`
- `internal/github/client_test.go:30-45`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/github/client.go:308-311` maps a commit, and the new fields come from the same answer.

**Blast radius:** low — a read of one repository.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Keep the author, the time and the parents of each commit, and give the commits newest first

**Behavior:** The store keeps the author, the time and the parents of each commit, and gives the commits of a
repository newest first by their time.

**Acceptance Criteria:**
- [x] The store gives back each commit with the author, the time in UTC and the parents that it kept.
- [x] The commits of a repository come newest first by their time, whatever the order in which the store kept them.
  Commits with the same time come in the order kept.
- [x] A second keep of a commit keeps it once, with the author, the time and the parents of the second keep.
- [x] The commits of another repository do not come with them.

**Affected Files/Modules:**
- `internal/store/store.go` — the table `commits`, `KeepCommit` and `Commits`.
- `internal/store/store_test.go`

**Patterns to Follow:**
- `internal/store/store.go:408-430`
- `internal/store/store.go:227-246`
- `internal/store/store.go:432-438`
- `internal/store/store_test.go:395-539`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/store/store.go:408-430` and `:227-246` keep and read commits, and runs keep their
times in the same layout.

**Blast radius:** low — new columns of a table whose rows the backfill reads again.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Rebuild the tables of the backfill when the store holds an older version of them

**Behavior:** The store records the version of its tables. At open, a store whose tables an earlier version of the
server made drops and creates again the tables that the backfill fills (commits, runs, jobs and backfills). It keeps
its installations, repositories and deliveries, and every repository then needs a backfill. A store that a newer
version of the server made is refused.

**Acceptance Criteria:**
- [x] A new store records the version of its tables.
- [x] A store with the tables that the server made before this change, with rows in each table, opens with its
  installations, repositories and deliveries as they were, no commit, run, job or backfill, and every repository among
  the repositories to backfill.
- [x] A store of the current version keeps every row at open, also its commits, runs and backfills.
- [x] A store whose version is above the version of the server is refused with a message that names the file, and
  the open changes nothing in it.
- [x] A rebuild that fails leaves the store as it was, and the open gives an error that names the file.

**Affected Files/Modules:**
- `internal/store/store.go` — the open and the schema.
- `internal/store/store_test.go`

**Patterns to Follow:**
- `internal/store/store.go:89-119`
- `internal/store/store.go:440-447`
- `internal/store/store_test.go:36-67`
- `internal/store/store_test.go:69-76`

**Testable:** Yes — the tests are written in this task; a test makes the older tables with SQL on a second
connection.

**Certainty:** low — the store has no version of its tables yet, and no open changes a table.

**Blast radius:** high — a destructive write at each start of the server: a wrong rebuild loses the installations and
repositories, which only webhooks bring.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Group the commits of one push under its newest commit

**Behavior:** `pipeline` derives the pushes of the default branch from its commits, newest first, from the runs of
each commit and from the time of the oldest run that the store keeps. Each push has its newest commit and the older
commits that came with it.

**Acceptance Criteria:**
- [x] A commit with a run of an event other than `pull_request` and `pull_request_target` is the newest commit of a
  push.
- [x] A commit with no such run belongs to the push of the oldest newer commit with such a run that has it as an
  ancestor through the parents of the commits given.
- [x] The commits of a side branch that a merge commit brought in belong to the push of the merge commit, also when
  their times fall between the times of older pushes, and also when they have runs of a pull request.
- [x] A commit with no such run that no newer commit with such a run has as an ancestor is a push of its own, for
  example the newest commit before GitHub creates its runs.
- [x] A commit with no run whose time is before the oldest run that the store keeps is a push of its own, because the
  server can have deleted its runs.
- [x] A commit pushed alone with no run, under a push whose newest commit has runs, counts as an older commit of that
  push: with no record of the push, the rule cannot tell them apart.
- [x] A parent that is not among the commits given ends the walk there.
- [x] The pushes come newest first, in the order of their newest commits, and the older commits of a push come newest
  first. A repository with no run at all has one push for each commit.

**Affected Files/Modules:**
- `internal/pipeline/push.go` — new: the push and the rule.
- `internal/pipeline/push_test.go` — new.

**Patterns to Follow:**
- `internal/github/client.go:261-275`
- `docs/prototype/board.html:684-692`
- `internal/pipeline/pipeline.go:17-55`
- `internal/pipeline/pipeline_test.go:13-40`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/client.go:261-275` walks commits through their parents, and the prototype
groups commits by their runs; the variation is a rule with no record of the push, bounded by the oldest kept run.

**Blast radius:** low — a derived grouping on a page.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 5: Open the page of a repository that the viewer can read, from the list of /

**Behavior:** `GET /repositories/{owner}/{name}` answers a signed-in viewer whose list of repositories holds that
repository with the page of the repository. Any other viewer gets an answer that holds no data of the repository.
Each repository in the list of `/` links to its page.

**Acceptance Criteria:**
- [x] A viewer whose list from GitHub holds the repository gets 200 and the page of the repository, which names it.
- [x] A viewer whose list does not hold the repository gets 404, with no data of the repository, also when the store
  holds commits of it. A repository that does not exist gets the same answer.
- [x] The owner and the name match the list with no regard to case.
- [x] The page reads the data of the repository by the ID in the viewer's list, so a repository that changed its name
  on GitHub opens under its new name with the commits that the store keeps under its old name.
- [x] A repository with no commit in the store shows that the board holds no commit of it yet.
- [x] A GET with no sign-in goes to /signin, which keeps the path; the page of a signed-in viewer asks the browser to
  keep no copy, and carries the content security policy and no referrer.
- [x] The read of the list of the viewer uses the list that the sign-in keeps, ends after 10 seconds, ends the sign-in
  and goes to /signin when GitHub refuses the user token, and shows another refusal of GitHub as the page / does.
- [x] Each repository in the list of `/` links to its page.
- [x] The tests of `internal/cli`, which start a board, still pass.

**Affected Files/Modules:**
- `internal/server/server.go` — the route.
- `internal/server/commits_view.go` — new: the view of the page of a repository.
- `internal/server/commits_view_test.go` — new.
- `internal/server/templates/commits.html` — new.
- `internal/server/templates/repositories.html` — the link of each repository.
- `internal/server/repositories_view_test.go`

**Patterns to Follow:**
- `internal/server/repositories_view.go:30-61`
- `internal/server/sign_in.go:38-55`
- `internal/server/server.go:100-112`
- `internal/server/repositories_view_test.go:18-28`
- `internal/server/repositories_view_test.go:113-177`
- `internal/server/deleter_test.go:85-88`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/server/repositories_view.go:30-61` is a signed-in page that reads the viewer's
list; the variation is a path that names one repository and opens only when that list holds it.

**Blast radius:** high — authorization: it decides who can reach the commits and runs of a repository.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 6: List the pushes to the default branch on the page of a repository

**Behavior:** The page of a repository lists the pushes to the default branch, newest first. Each row shows the short
SHA and the subject of the newest commit of the push, its time in UTC, one status icon for each run of that commit,
and "+N in push" when N older commits came with it.

**Acceptance Criteria:**
- [ ] The rows are the pushes of the commits that the store holds for the repository, newest first, from the rule of
  a push with the oldest run that the server keeps for its days to keep runs.
- [ ] A row shows the short SHA, the subject and the time in UTC of the newest commit of the push.
- [ ] A row has one status icon for each run of the pipeline of its newest commit, with the name of the workflow and
  the state as the text of the icon. The other runs on the SHA get no icon.
- [ ] The icons tell success, failure, cancelled, skipped, in progress and queued apart. A run that has not completed
  is in progress when it or one of its jobs started, and queued otherwise.
- [ ] A row shows "+N in push" when N older commits came in the push, and no such mark when none did.
- [ ] A row with no run shows that the commit has no runs.
- [ ] Each subject and workflow name shows as text, never as markup.
- [ ] The page makes no call to GitHub other than the read of the viewer's list.

**Affected Files/Modules:**
- `internal/server/commits_view.go`
- `internal/server/commits_view_test.go`
- `internal/server/templates/commits.html`

**Patterns to Follow:**
- `internal/cli/text/text.go:109-127`
- `docs/prototype/board.html:490-507`
- `docs/prototype/board.html:705-721`
- `internal/store/store.go:248-260`
- `task:4`
- `task:5`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/text/text.go:109-127` maps the state of a run to a mark and the prototype draws
the row; the variation is a page of `html/template` with icons and no script.

**Blast radius:** low — the page of Task 5 decides who reads it.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2, Task 4, Task 5

### Task 7: Document the page of a repository and the version of the store

**Behavior:** `docs/server.md` tells the address of the page of a repository, who can open it, what each row shows,
the rule of a push with its limits, the new columns of the commits, and what the store does with tables of an older
version.

**Acceptance Criteria:**
- [ ] `docs/server.md` names the address of the page of a repository, the viewers who can open it, and what each row
  shows.
- [ ] `docs/server.md` tells the rule of a push and its limits: a commit pushed alone with no run, a commit whose runs
  the server deleted, and the commits of a side branch that a merge commit brought in.
- [ ] The table of the store lists the author, the time and the parents of a commit, the order of the commits is
  newest first, and the store section tells what a store of an older or a newer version does at the start.
- [ ] No sentence of `docs/server.md` still says that no page shows a commit, or that a later version of the server
  can need a new store.

**Affected Files/Modules:**
- `docs/server.md`

**Patterns to Follow:**
- `docs/server.md:183-211`
- `docs/server.md:285-306`
- `docs/server.md:378-382`

**Testable:** No — documentation.

**Certainty:** high — `docs/server.md:285-306` documents the page / and its viewers in the same way.

**Blast radius:** low — documentation.

**Verification:** Read `docs/server.md` against the behaviour of Tasks 1–6.

**Depends on:** Task 3, Task 6

## Summary

- 7 tasks. The data comes first (Tasks 1–3), because the order of the commits and the rule of a push need the time
  and the parents of each commit. The rebuild of an older store (Task 3) lands with the first change of a table, so
  that no store made before it breaks the backfill. The rule of a push (Task 4) has no I/O and comes before the page
  that uses it. The page opens first with its rule of who can read it (Task 5), then lists the pushes (Task 6).
- Story criterion covered: the list of the pushes to the default branch, newest first, with the short SHA, the
  subject, the time, a status icon for each run, and "+N in push". The open pull requests of the same criterion are
  not here.
- Task 3 is `low` certainty and `high` blast radius; Task 5 is `high` blast radius.
