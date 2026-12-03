## Contents
1. Task 1: Read the newest commits that a branch holds after a deployed commit
2. Task 2: Keep the newest commits behind of each live deployment
3. Task 3: Open the list of the commits behind of a row from its count
4. Task 4: Name the pull request that merged each commit of the list
5. Task 5: Show the count and a link to GitHub for a list of more than 100 commits
6. Task 6: Tell in docs/server.md and docs/design.md how the page lists the commits behind

## Story Reference

From US-026, "See the commits that an environment does not have yet", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-026`).

On the environments page, the count "N commits behind" of a row opens the list of those N commits, newest first. Each
commit shows its short SHA, its subject, its author, and the pull request that merged it when the store holds one. Each
short SHA links to the page of its commit on the board when the store holds the commit, and to the commit on GitHub when
it does not. A list of more than 100 commits shows the 100 newest, the count of all of them, and a link to the
comparison on GitHub. The list comes from the same read of GitHub that counts the commits behind: the compare of the
live commit with its branch gives the count and the newest commits, and the store keeps both. So the page still reads
nothing from GitHub, and the list changes with no reload whenever the count changes: after a deploy that makes a new
live commit, and after a push to the branch.

Story acceptance criteria that this change covers:
- On the environments page, a selected "N commits behind" opens the list of those N commits, the newest first. Each
  commit shows its short SHA, its subject, its author, and the pull request that merged it when there is one.
- Each commit of the list links to its page on the board, for a commit that the store holds.
- A list of more than 100 commits shows the 100 newest, the total count, and a link to the comparison on GitHub.
- The list changes with no reload when a deploy changes the live commit of a row, or when a push changes the head of
  the branch.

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
- The page offers no choice of two rows, and shows no commits between the live commits of two rows.
- The page reads nothing from GitHub. The list comes only from the store, and the board makes no read of GitHub that
  it did not make before: the compare that counts the commits behind gives the list too.
- The board keeps no commit of a list in the commits table, and reads no commit and no run for it. A commit of the list
  that the store does not hold links to the commit on GitHub, as the live commit of a row does.
- The board reads no pull request of a commit from GitHub. The pull request of a commit is a merged pull request that
  the store holds with that commit as its merge commit. The other commits of a pull request merged with a merge commit,
  and the rebased commits of a rebase merge other than the last one, show no pull request.
- A row that is up to date, not on its branch, deployed from a ref that is not a branch, or whose commits behind the
  board did not read, has no list. Its count is not a link.
- The board shows at most the 100 newest commits of a list. It has no page for the older ones: the link to the
  comparison on GitHub shows them.
- A diverged live commit keeps a count and its commits in the store, and its row still shows "Not on the branch" with
  no list.
- The store keeps the list of a deployment that is no longer live until the trim of deployments removes it.
- `internal/view/assets/board.css` does not change: the list takes the classes that the table of the environments
  already has.
- `gh pipeline` does not change.

**Deferred:**
- The commits that the live commit of one row has and the live commit of another row does not have.

## Codebase Context

- `github.Client.CommitsBehind` (`internal/github/client.go:177-194`) reads `compare/{sha}...{branch}` with a page size
  of 1, and gives `pipeline.CommitsBehind{Count, OnBranch}` (`internal/pipeline/deployment.go:8-15`): `ahead_by` for
  the status `identical` or `ahead`, and not on the branch for `behind`, `diverged` and a 404.
  `Client.CommitsOfPush` (`client.go:155-175`) reads a compare with no page size, which lists the newest 250 commits
  (learnings: "GitHub answers of runs, compare and check suites, checked live"), and gives them newest first through
  `Client.commit` (`client.go:859-873`), which maps the SHA, the subject, the author name, the time and the parents.
- Every read of the count goes through `liveCommits.keepCommitsBehind` (`internal/server/live_commits.go:75-93`), which
  passes the value that the client gives to `Store.KeepCommitsBehind` (`internal/store/store.go:1276-1285`) unchanged:
  the backfill and the keep of a new live deployment through `liveCommits.keep`, and a push to any branch, with webhooks
  and with polls, through `keeper.KeepCommitsBehind` (`internal/server/keeper.go:395-418`), which sends an update after
  the keep. So no code of `internal/server` or `internal/poll` changes, only the fakes of their tests.
- The fakes answer the compare of the count by the exact request with `?per_page=1`: `commitsBehindRequest` and
  `fakeGitHub.answerCommitsBehind` (`internal/server/setup_test.go:1260-1262`, `:1534-1536`), three literal requests in
  `internal/server/backfiller_test.go` (`:731`, `:788`, `:989`), `fakeGitHub.answerCommitsBehind`
  (`internal/poll/fake_github_test.go:153-159`) and one literal request in `internal/poll/repository_poller_test.go`
  (`:1222`). `worker_test.go` builds its compare requests from `commitsBehindRequest` (`:1666-1668`).
- `Store.KeepCommitsBehind` is one `UPDATE` of the columns `commits_behind` and `on_branch` of `deployments`.
  `Store.Deployments` gives `Deployment.Behind` from those columns (`store.go:1287-1352`). The store is at version 10
  (`store.go:26`); a new table is one more version, and `rebuildOlderTablesIn` (`store.go:1960-1980`) drops and creates
  the tables of `backfillTables` (`store.go:44`). The table `approvals` under `runs` (`store.go:114-126`) and
  `Store.KeepApprovals` (`store.go:734-783`) are the newest table under a parent row. `KeepDeployedCommit`
  (`store.go:1215-1230`) checks the deployment inside `writeLocked` (`store.go:1831-1850`).
- `environmentsView.rowsOf` (`internal/view/environments_view.go:92-123`) builds one `environmentRow` for each
  `pipeline.Environment`, and `wordsOf` (`:137-148`) gives the words of the count. `addressOfDeployedCommit`
  (`:125-135`) links a commit to the board when `Store.Commit` finds it, and to `GitHubHost` when it does not. The
  template (`internal/view/templates/environments.html:22-37`) shows the count as a chip in the column Branch.
- The page follows the updates of its repository and swaps `#token-problem`, `#read-problem`, `#environments` and
  `#follow`; `#follow` fetches `ShownPath`, which the page sets (`environments_view.go:87-88`). The commits page keeps
  its query and the path below a commit in `ShownPath` (`internal/view/commits_view.go:212-215`), so an update keeps the
  details of a run open. Its control values live on one type each: `selection` (`internal/view/selection.go:11-63`)
  and `selectorBranches` (`commits_view.go:399-443`).
- `pipeline.PullRequestOf` (`internal/pipeline/pull_request.go:15-22`) gives the pull request whose merge commit is a
  SHA, or an open pull request whose head is the SHA. The commits page leaves out merged pull requests from its open
  rows (`commits_view.go:296-317`) and finds the pull request of its start point with `PullRequestOf` (`:341-343`).
  `PullRequest.URL` is the address of the pull request on GitHub (`internal/github/client.go:959-969`).
- `TestEnvironmentsView` (`internal/view/environments_view_test.go`) groups its tests as `open`, `rows`, `links`,
  `local mode` and `updates`; the count tests are at `:313-372`, the link tests at `:465-532`, the update tests at
  `:567-604`.
- The words: a row is the page word (`environmentRow`); `selection` and `selected` are the run or job of the commits
  page; `details` is the details panel; `mark` is taken and a label on a row is a chip (learnings).

## Tasks

### Task 1: Read the newest commits that a branch holds after a deployed commit

**Behavior:** `Client.CommitsBehind` gives, with the count, the newest commits that the ref holds after the commit,
newest first, from one compare that asks with no page size. The count is `ahead_by` for each answer of the compare, and
the ref holds the commit for the status `identical` or `ahead`. The fakes of the board answer the new request, and each
count of the board stays as it was.

**Acceptance Criteria:**
- [x] A compare with the status `ahead` gives the count `ahead_by`, on the branch, and the commits of the answer newest
  first, each with its SHA, the first line of its message as its subject, and the name of its author.
- [x] An answer that lists more than 100 commits gives its 100 newest commits, newest first, and the count `ahead_by`,
  also when `ahead_by` is above the 250 commits that GitHub lists.
- [x] The status `identical` gives the count 0, on the branch, and no commit.
- [x] The status `diverged` gives the count `ahead_by` and its commits, not on the branch; the status `behind` gives the
  count 0, not on the branch, and no commit.
- [x] A 404 still gives no commit, not on the branch, and no error; a branch whose name holds a slash is still compared as
  one branch; a refusal for the rate limit still gives a `RateLimitRefusal`.
- [x] The read is one request: the compare with no page size.
- [x] `commitsBehindRequest` in `internal/server/setup_test.go`, the compare requests of
  `internal/server/backfiller_test.go`, `answerCommitsBehind` in `internal/poll/fake_github_test.go` and the compare
  request of `internal/poll/repository_poller_test.go` name the new request, and every test of `internal/server` and
  `internal/poll` passes with no other change.

**Affected Files/Modules:**
- `internal/pipeline/deployment.go` — the newest commits of `CommitsBehind`
- `internal/github/client.go` — `CommitsBehind`
- `internal/github/client_test.go` — the group `commits behind`; the answer of more than 100 commits is built in the
  test, with no new file of `testdata`
- `internal/server/setup_test.go` — the request of `commitsBehindRequest`, and `answerCommitsBehind` answers the
  commits that a test gives it, so that no later task of this change touches the file
- `internal/server/backfiller_test.go` — the three compare requests that the tests name
- `internal/poll/fake_github_test.go` — the request of `answerCommitsBehind`
- `internal/poll/repository_poller_test.go` — the compare request that the test names

**Patterns to Follow:**
- `internal/github/client.go:155-175`
- `internal/github/client.go:177-194`
- `internal/github/client_test.go:1687-1770`
- `internal/server/setup_test.go:1260-1262`
- `internal/server/setup_test.go:1534-1536`
- `internal/poll/fake_github_test.go:153-159`

**Testable:** Yes

**Certainty:** high — `Client.CommitsOfPush` (`internal/github/client.go:155-175`) reads a compare with no page size and
gives its commits newest first.

**Blast radius:** low — a read of GitHub that the board makes already; what the store keeps does not change yet.

**Verification:** `mise exec -- go test -tags=unit ./internal/pipeline/... ./internal/github/... ./internal/server/... ./internal/poll/...` passes.

**Depends on:** None

### Task 2: Keep the newest commits behind of each live deployment

**Behavior:** The store keeps, with the count of a deployment, the newest commits behind that the read gave, in a new
table of version 11 of the tables, in place of the commits that it held for that deployment.
`Store.CommitsBehind` gives the count, whether the ref holds the commit and the newest commits behind of one deployment
from one read, newest first. A push to the branch of a live deployment, a new live deployment
and a backfill keep the list that their compare gave, because each passes the read to the keep.

**Acceptance Criteria:**
- [x] The tables of version 11 hold the newest commits behind of each deployment: the SHA, the subject and the author of
  each, in the order of the read. A store of version 10 or older drops and creates the tables of the backfill, the new
  table among them, and keeps its installations, repositories and deliveries.
- [x] `KeepCommitsBehind` keeps the count, whether the ref holds the commit, and the newest commits behind of the
  deployment in one write, in place of the newest commits behind that the deployment held; a keep with no commit leaves
  the deployment none.
- [x] `CommitsBehind` gives the count, whether the ref holds the commit and the newest commits behind of one deployment
  of a repository from one read, the commits newest first, as kept; a deployment with no commit gives its count with
  none, and a deployment that the store does not hold, or whose commits behind the board did not read, gives none.
- [x] A deployment that the store does not hold, or holds only for another repository, keeps nothing and gives no error,
  and the check of the deployment runs inside the write lock: a deployment that another connection removes while the
  keep waits for the write lock keeps nothing.
- [x] The trim of the deployments of an environment and a repository that leaves the store take the newest commits
  behind of their deployments with them.
- [x] A keep that the store refuses gives an error that names the deployment and the repository, and the deployment
  keeps the count and the newest commits behind that it held.
- [x] After a push to the branch of a live deployment, the store holds the newest commits behind that the new compare
  gave, and the open pages of the repository get an update.

**Affected Files/Modules:**
- `internal/store/store.go` — the new table, version 11, `KeepCommitsBehind` and `CommitsBehind`
- `internal/store/store_test.go` — the group `keep commits behind`, and a group for the read of the newest commits behind
- `internal/server/worker_test.go` — the test of a push to the branch of a live deployment gives the compare commits
  through `answerCommitsBehind`, and checks the newest commits behind that the store holds

**Patterns to Follow:**
- `internal/store/store.go:114-126`
- `internal/store/store.go:734-783`
- `internal/store/store.go:1215-1230`
- `internal/store/store.go:1276-1285`
- `internal/store/store.go:1831-1850`
- `internal/store/store.go:1956-1980`
- `internal/store/store_test.go:5185-5250`
- `internal/server/worker_test.go:1670-1700`
- `task:1`

**Testable:** Yes

**Certainty:** high — the table `approvals` under `runs` (`internal/store/store.go:114-126`, `:734-783`) came with the
version step of version 10, and `KeepDeployedCommit` (`:1215-1230`) checks its deployment inside the write lock.

**Blast radius:** high — a schema migration: the first start of each board on version 11 drops and creates the tables
of the backfill and backfills every repository again, at the cost of calls to GitHub, and a server of version 10 then
refuses the store.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/... ./internal/server/... ./internal/poll/...` passes.

**Depends on:** Task 1

### Task 3: Open the list of the commits behind of a row from its count

**Behavior:** On the environments page, the count "1 commit behind" or "N commits behind" of a row links to the address
of the page that names the row. That page shows, in the part of the environments, the list of those commits, newest
first, under a heading that names the row and its branch, with a link that closes the list. Each commit shows its short
SHA, its subject and its author. Each short SHA links to the page of its commit on the board when the store holds the
commit, and to the commit on GitHub when it does not. The updates keep the list open and show the newest commits behind
that the store holds for the live deployment of the row.

**Acceptance Criteria:**
- [x] The count "1 commit behind" and "N commits behind" of a row is a link to the environments page with a query value
  that names the row by the name that the page shows for it; "Up to date" and "Not on the branch" are not links.
- [x] The page whose address names a row with N commits behind shows the newest commits behind of its live deployment
  newest first, each with its short SHA, its subject and its author, under a heading that names the row, its branch and
  the count, and a link to the page with no list.
- [x] The short SHA of a commit that the store holds links to the page of that commit on the board; the short SHA of a
  commit that the store does not hold links to the commit on github.com, and in the local mode to the commit on the
  host of GitHub that the pages get.
- [x] A row of matrix values has its own list, and the address of its list names the environment and the matrix values
  as the row does.
- [x] The address that the updates fetch keeps the query value, so an update shows the list that the store holds after
  a push to the branch, and the list of the new live commit of the row after the board read its count.
- [x] An address that names a row with no list says that the board holds no list of commits behind for it and names the
  row: no row of that name, no live deployment, a ref that is not a branch, a count not read, or not on the branch. A
  row that is up to date says that it has each commit of its branch.
- [x] A store that cannot read the newest commits behind shows a message, answers 500, and writes the error to the log
  with the repository, as a store that cannot read the deployments does.
- [x] One type of `internal/view` holds the rows that the address of the environments page chooses, and gives the
  address that opens the list of a row and the address with no list.

**Affected Files/Modules:**
- `internal/view/environments_view.go` — the chosen rows, the list of the named row, the link of the count
- `internal/view/templates/environments.html` — the link of the count, and the list in the part `environments`
- `internal/view/environments_view_test.go` — tests in the groups `rows`, `links`, `local mode` and `updates`, and a
  group `commits behind`

**Patterns to Follow:**
- `internal/view/environments_view.go:92-148`
- `internal/view/templates/environments.html:22-37`
- `internal/view/selection.go:11-63`
- `internal/view/commits_view.go:399-443`
- `internal/view/commits_view.go:212-215`
- `internal/view/environments_view_test.go:313-372`
- `internal/view/environments_view_test.go:465-532`
- `internal/view/environments_view_test.go:567-604`

**Testable:** Yes

**Certainty:** medium — the details of the commits page come from the address and stay open through the updates
(`internal/view/selection.go:11-63`, `internal/view/commits_view.go:212-215`); the variation is a part that a query
value opens by the name of a row of the environments rule, whose live deployment changes under it.

**Blast radius:** low — a page that reads the store; the viewers who can open it do not change.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/...` passes.

**Depends on:** Task 2

### Task 4: Name the pull request that merged each commit of the list

**Behavior:** Each commit of the list that is the merge commit of a merged pull request that the store holds shows the
number of that pull request, which links to the pull request on GitHub.

**Acceptance Criteria:**
- [x] A commit that is the merge commit of a merged pull request of the store shows `#` and its number, which links to
  the address of the pull request that the store holds, with the title of the pull request as the title of the link.
- [x] A commit that is the head commit of an open pull request, and a commit that no pull request of the store merged,
  show no pull request.
- [x] A store that cannot read the pull requests shows a message, answers 500, and writes the error to the log with the
  repository.

**Affected Files/Modules:**
- `internal/view/environments_view.go` — the pull request of each commit of the list
- `internal/view/templates/environments.html` — the pull request in the list
- `internal/view/environments_view_test.go` — tests in the group `commits behind`

**Patterns to Follow:**
- `internal/pipeline/pull_request.go:15-22`
- `internal/view/commits_view.go:296-317`
- `internal/view/commits_view.go:341-343`
- `task:3`

**Testable:** Yes

**Certainty:** high — the commits page finds the pull request of a commit with `pipeline.PullRequestOf`
(`internal/view/commits_view.go:341-343`) and tells merged pull requests from open ones (`:296-317`).

**Blast radius:** low — a page that reads the store.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/...` passes.

**Depends on:** Task 3

### Task 5: Show the count and a link to GitHub for a list of more than 100 commits

**Behavior:** A row more than 100 commits behind shows the 100 newest commits that the store holds, says that they are
the 100 newest of the count of the row, and links to the comparison of its live commit with its branch on GitHub.

**Acceptance Criteria:**
- [x] A row 101 or more commits behind shows the 100 newest commits, the sentence that they are the 100 newest of the
  count of the row, which is the number of its chip, and a link to the compare of the live commit with the branch on
  github.com, or in the local mode on the host of GitHub that the pages get.
- [x] A branch whose name holds a slash keeps it in the address of the comparison.
- [x] A row 100 or fewer commits behind shows no such sentence and no link to the comparison.

**Affected Files/Modules:**
- `internal/view/environments_view.go` — the count and the address of the comparison
- `internal/view/templates/environments.html` — the sentence and the link
- `internal/view/environments_view_test.go` — tests in the groups `commits behind` and `local mode`

**Patterns to Follow:**
- `internal/view/environments_view.go:125-135`
- `task:3`

**Testable:** Yes

**Certainty:** high — `addressOfDeployedCommit` (`internal/view/environments_view.go:125-135`) builds an address on the
host of GitHub that the pages get.

**Blast radius:** low — a page that reads the store.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/...` passes.

**Depends on:** Task 3

### Task 6: Tell in docs/server.md and docs/design.md how the page lists the commits behind

**Behavior:** The documents tell the list of the commits behind of a row, where it comes from, and the version of the
tables that keeps it.

**Acceptance Criteria:**
- [x] "The Environments Page" of `docs/server.md` tells the link of the count, the list with its order and its columns,
  the links to the board or to GitHub, the rule of the pull request, the 100 newest with the count and the link to the
  comparison, a row with no list, and the list after a deploy and after a push with no reload, in each mode.
- [x] "The Store" of `docs/server.md` has a row for the new table, and its item of the versions names version 11 as the
  first with the newest commits behind of a deployment, the backfill of each repository at the first start, and a
  server of version 10 that then refuses the store.
- [x] Each sentence of `docs/server.md` that tells what the compare of the commits behind gives, in "A Push", "A
  Deployment Status", "The Poll of the Repositories", "The Backfill" and "The Calls to GitHub", says that it gives the
  newest commits too, in the same one call.
- [x] Each list of `docs/server.md` of what a repository or a deployment takes with it names the newest commits behind:
  the search for "takes its commits", "takes", "the page of each" and "sends no update" finds no list that leaves them
  out.
- [x] `docs/design.md` names the newest commits in the row "The commits behind the branch of a deploy" of "The Data
  From GitHub", the new table in "The Store", and the list in the row "Environments" of "The Board".
- [x] The sentence that the page reads nothing from GitHub stays true and stays.

**Affected Files/Modules:**
- `docs/server.md` — "The Environments Page", "The Store", "A Push", "A Deployment Status", "The Poll of the
  Repositories", "The Backfill", "The Calls to GitHub"
- `docs/design.md` — "The Data From GitHub", "The Store", "The Board"

**Patterns to Follow:**
- `docs/server.md:1641-1753`
- `docs/server.md:485-630`
- `docs/server.md:2076-2110`
- `docs/design.md:39-66`
- `docs/design.md:408-447`

**Testable:** No

**Certainty:** high — "The Environments Page" and "The Store" of `docs/server.md` (`:1641-1753`, `:485-630`) already
tell the count and each version of the tables.

**Blast radius:** low — documents.

**Verification:** manual read of the changed sections, and an `rg` of `docs/server.md` for the phrases of the lists.

**Depends on:** Task 2, Task 3, Task 4, Task 5

## Summary

- 6 tasks. The read comes first, because the store keeps what it gives; the keep comes before the page, because the page
  reads only the store; the pull request and the 100 newest each add one part to the list of task 3; the documents come
  last.
- Covered: the list that the count opens, its order and its columns with the pull request (tasks 3, 4); the links of each
  commit (task 3); more than 100 commits (tasks 1, 5); the list after a deploy and after a push with no reload (tasks 2,
  3).
- Not here: the commits between the live commits of two rows that a viewer chooses.
- Only task 2 is high blast radius: the version step of the tables.
