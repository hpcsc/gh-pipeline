## Contents
1. Task 1: Show the commits that the live commit of a first chosen row has and a second row lacks
2. Task 2: List the commits that the second row has and the first lacks under their own heading
3. Task 3: Read each pair of live commits once, within one half of the rate limit
4. Task 4: Tell in docs/server.md and docs/design.md how a viewer compares two rows

## Story Reference

From US-026, "See the commits that an environment does not have yet", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-026`).

A viewer chooses two rows of the environments page, for example `staging` and `production`, in a form of two lists of
the rows. The page then shows the commits that the live commit of the first row has and the live commit of the second
row does not have, and, under their own heading, the commits that the second row has and the first does not have,
when there are any. Each list shows the commits as the list of the commits behind of a row does: newest first, with
the short SHA, the subject, the author and the pull request that merged each commit, links to the board or to GitHub,
and the 100 newest with the count and a link to the comparison on GitHub for a longer list. Two live commits are two
fixed commits, so their comparison never changes: the board reads it from GitHub when a page first asks for it, keeps
it for each pair, and stops at one half of the rate limit. A deploy that changes the live commit of either row gives
the page a new pair, which the next update shows with no reload.

Story acceptance criteria that this change covers:
- A viewer can choose two rows, for example `staging` and `production`, and see the commits that the live commit of the
  first row has and the live commit of the second row does not have. When the second row has commits that the first row
  does not have, the page lists them too, under their own heading.
- Each commit of the lists links to its page on the board, for a commit that the store holds.
- A list of more than 100 commits shows the 100 newest, the total count, and a link to the comparison on GitHub.
- The lists change with no reload when a deploy changes the live commit of a row.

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
- The store does not change, and keeps no comparison: the board keeps the comparisons of pairs in memory, so a restart
  reads each pair again.
- A push changes no comparison of two rows, because a comparison names two commits and no branch.
- The board compares only the live commits of two rows. It compares no newer deploy, no commit of the commits page and
  no branch that a viewer names.
- The reads of a comparison do not count in the note of failed reads from GitHub, and a failed read of a comparison
  marks no repository to backfill.
- A comparison shows at most the 100 newest commits of each list. The link to the comparison on GitHub shows the older
  ones.
- The list of the commits behind of a row, its count and its link do not change.
- `gh pipeline` does not change.

**Deferred:** None. This change ends where its criteria end.

## Codebase Context

- When this change starts, the environments page lists the commits behind of a row that its address names: the type
  `chosenRows` of `internal/view/environments_view.go` holds the query value of that row, `shownCommitList` and
  `shownCommit` show one list of commits with its count, its links and the pull request of each commit, and
  `github.Client.CommitsBehind` gives the count `ahead_by` of a compare for each status, whether the ref holds the
  commit, and its 100 newest commits, newest first.
- A compare of two commits (`compare/{base}...{head}`) gives the commits that the head has and the base does not have,
  also for the status `diverged`; the status `behind` gives none; a 404 means that the two commits have no common
  ancestor, or that GitHub does not know one of them (`internal/github/client.go`, `CommitsBehind`). So the commits that
  the first row has and the second does not have are the commits behind of the live commit of the second row with
  regard to the live commit of the first row, and the other way round for the second list.
- The environments page reads nothing from GitHub today (`docs/server.md:1733`). `view.Config` gets what the pages need
  from `internal/server` as fields, for example the func `MarkBranchToBackfill` (`internal/view/view.go:24-38`), which
  `Server.handleViews` sets for both modes (`internal/server/server.go:317-333`, called at `:153` and `:218`).
- The clients of one repository: `clients` with an installation token of the App (`internal/server/clients.go:13-41`)
  and `sessionClients` with the token of `gh` and a `github.RateLimitStop` (`internal/server/session_clients.go:13-37`).
  Neither guards its map of clients with a lock, because one job uses each. `gitHubCallTimeout` is 10 seconds, one half
  of `shutdownGrace` (`server.go:29-30`). The constructors build clients from `recordingConfig`, which records each read
  in `github.Reads` for the note of failed reads, or from `config`, which records none (`server.go:150-151`, `:213-214`).
- A read of GitHub that a page starts stops at a share of the rate limit: `backfiller.refuseAtHalfOfTheLimit`
  (`internal/server/backfiller.go:215-229`) reads `GET /rate_limit`, which GitHub counts against no limit, refuses with
  `github.RateLimit.Refusal` at one half, and reads on when a GitHub Enterprise Server answers 404.
- A sign-in keeps the list of repositories of its viewer for 10 minutes and reads it again after (`signIn`,
  `internal/server/sign_in.go:30-57`): the one cache of the board that pages read.
- The tests of `internal/server` request the environments page of a running board with `getAs`
  (`internal/server/worker_test.go:1774-1790`), and run a board of the local mode on a fake GitHub with
  `localBackfillingBoard` (`internal/server/backfiller_test.go:2378-2400`, `:3155-3164`). They run in
  `testing/synctest` (learnings: "A test of internal/server runs the board in testing/synctest").
- The page follows the updates of its repository and swaps the parts `#token-problem`, `#read-problem`,
  `#environments` and `#follow` (`internal/view/templates/environments.html:18-19`). An update swaps a form inside those
  parts, and with it a choice that a viewer has not sent.
- The words: `comparison` names what the board shows of two live commits; `compare` is the endpoint of GitHub;
  `selection` is the run or job of the commits page; a row is the page word.

## Tasks

### Task 1: Show the commits that the live commit of a first chosen row has and a second row lacks

**Behavior:** The environments page has a form with two lists of its rows, the first row and the second row, and a
button that compares them. The address with both shows, under a heading that names the two rows, the commits that the
live commit of the first row has and the live commit of the second row does not have, as the list of the commits behind
of a row shows commits. The page gets them through a new field of `view.Config`, which the server gives in both modes:
a reader in `internal/server` that reads the compare of the two live commits through the clients of the board, within
the call timeout.

**Acceptance Criteria:**
- [x] The form stands outside the parts that an update swaps. It sends the query values `first` and `second` with a GET,
  and each of its two lists names each row with a live commit by the name that the page shows, with the rows that the
  address names as chosen.
- [x] A page whose address names two rows with two different live commits shows, in the part `environments`, under a
  heading that names the first and the second row, the commits that the first live commit has and the second does not
  have: their count, the commits newest first with the short SHA, the subject, the author and the pull request that
  merged each, the links to the board or to GitHub of the list of the commits behind, and for more than 100 commits the
  100 newest, the count and a link to `compare/{second}...{first}` on the host of GitHub of the pages.
- [x] The address that the updates fetch keeps `first` and `second`, so after a deploy that changes the live commit of
  either row, an update shows the commits of the new pair.
- [x] The page reads the commits through the field of `view.Config` only for an address that names two rows with two
  different live commits; any other page reads nothing from GitHub.
- [x] In a board with a GitHub App and in a board of the local mode, the read is one compare of the live commit of the
  second row with the live commit of the first row, through an installation token or the token of `gh` for the
  repository, with the call timeout of the board, which is below the grace of a stop.
- [x] The reads of a comparison do not move the time or the note of failed reads from GitHub.
- [x] A read that GitHub refuses, or does not answer within the call timeout, shows in the place of the comparison a
  message with its cause, and the page answers 200 with its rows.
- [x] Two pages that compare at the same time pass under `-race`.

**Affected Files/Modules:**
- `internal/view/view.go` — the field of `Config` that reads the commits behind of one commit with regard to another
- `internal/view/environments_view.go` — the first and the second row of the chosen rows, the form, the comparison
- `internal/view/templates/environments.html` — the form outside the swapped parts, the comparison in the part
  `environments`
- `internal/view/environments_view_test.go` — a group `comparison`, with the read given by the test
- `internal/view/assets/board.css` — the look of the form, at 540 and 1280 pixels
- `internal/server/server.go` — each mode gives `handleViews` the reader of comparisons, with clients that record no
  read, and `handleViews` gives it to `view.Config`
- `internal/server/comparisons.go` — new: the reader of comparisons
- `internal/server/comparisons_test.go` — new: the environments page of a running board with a GitHub App and in the
  local mode, on a fake GitHub

**Patterns to Follow:**
- `internal/view/view.go:24-38`
- `internal/server/server.go:150-153`
- `internal/server/server.go:213-218`
- `internal/server/server.go:317-333`
- `internal/server/clients.go:13-41`
- `internal/server/session_clients.go:20-37`
- `internal/server/worker_test.go:1774-1790`
- `internal/server/backfiller_test.go:2378-2400`
- `internal/view/environments_view.go`
- `internal/view/environments_view_test.go`

**Testable:** Yes

**Certainty:** medium — `view.Config` takes a func of the server for both modes (`internal/view/view.go:24-38`,
`internal/server/server.go:317-333`), and the server tests open the environments page of a running board
(`internal/server/worker_test.go:1774-1790`); the variation is the first page of the board whose answer waits on a read
of GitHub, from handlers that run at the same time.

**Blast radius:** low — reads of GitHub for a repository that the page already lets the viewer read; no write.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/view/... ./internal/server/...` passes.

**Depends on:** None

### Task 2: List the commits that the second row has and the first lacks under their own heading

**Behavior:** When the live commit of the second row has commits that the live commit of the first row does not have,
the page lists them too, under a heading of their own, from the compare the other way round. A page whose address the
board cannot compare says why, and reads nothing from GitHub when it can tell that with no read.

**Acceptance Criteria:**
- [ ] When the second live commit has commits that the first does not have, the page lists them under a heading that
  names the second and the first row, as the first list shows commits, with a link to `compare/{first}...{second}` on
  the host of GitHub of the pages for more than 100 commits; when it has none, the page shows no such heading.
- [ ] Two live commits that diverged show both lists.
- [ ] An address that names one row twice asks the viewer to choose two rows, and reads nothing from GitHub.
- [ ] Two rows that run the same live commit say so, and read nothing from GitHub.
- [ ] An address that names a row with no live commit, or no row of the page, names that row and says that it has no
  live commit, and reads nothing from GitHub.
- [ ] Two live commits with no common ancestor, for which both reads give no commit and neither commit holds the
  other, say that GitHub finds no common ancestor of the two live commits.
- [ ] A refusal for the rate limit names the time when the board reads from GitHub again.

**Affected Files/Modules:**
- `internal/view/environments_view.go` — the second list and the messages of the comparison
- `internal/view/templates/environments.html` — the second heading and the messages
- `internal/view/environments_view_test.go` — tests in the group `comparison`

**Patterns to Follow:**
- `task:1`
- `internal/view/environments_view.go`

**Testable:** Yes

**Certainty:** high — task 1 gives the comparison and its read, and the list of the commits behind of a row says why a
named row has no list (`internal/view/environments_view.go`).

**Blast radius:** low — a page; the reads are those of task 1.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/...` passes.

**Depends on:** Task 1

### Task 3: Read each pair of live commits once, within one half of the rate limit

**Behavior:** The reader of comparisons keeps what GitHub gave for each pair of commits of a repository, so the updates
of a page and the pages of other viewers that compare the same pair read nothing from GitHub. Before a read that it does
not hold, it reads the rate limit, and refuses the read when one half of the limit is used.

**Acceptance Criteria:**
- [ ] A second page of the same pair, also of another viewer, and each update that fetches it, read no compare from
  GitHub.
- [ ] The reader keeps at most 100 pairs for the board; a new pair beyond them drops the pair that it kept first, and a
  page of a dropped pair reads it again.
- [ ] A read that fails is not kept: the next page of the pair reads it again.
- [ ] Before a read that it does not hold, the reader reads the rate limit, which GitHub counts against no limit, and
  when fewer than one half of the calls of the limit are left, the page shows the refusal with the time of the reset and
  the reader reads no compare; a GitHub Enterprise Server that answers the read of the rate limit with 404 reads the
  compare.
- [ ] The reader holds no lock across a call to GitHub: a page of one pair whose read GitHub holds does not stop a page
  of another pair, and the tests pass under `-race` in `testing/synctest`.

**Affected Files/Modules:**
- `internal/server/comparisons.go` — the pairs that the reader keeps, their bound, and the stop at one half
- `internal/server/comparisons_test.go` — tests of the pairs, the bound and the stop through the environments page

**Patterns to Follow:**
- `internal/server/backfiller.go:215-229`
- `internal/server/sign_in.go:30-57`
- `internal/server/clients.go:13-41`
- `task:1`

**Testable:** Yes

**Certainty:** medium — `backfiller.refuseAtHalfOfTheLimit` (`internal/server/backfiller.go:215-229`) stops a read that
a page starts at one half, and a sign-in keeps the list of its viewer for the pages (`internal/server/sign_in.go:30-57`);
the variation is what the board keeps in memory for every viewer, keyed by two commits, with a bound.

**Blast radius:** low — reads of GitHub; the stop at one half bounds the calls that viewers can cause.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/server/...` passes.

**Depends on:** Task 1

### Task 4: Tell in docs/server.md and docs/design.md how a viewer compares two rows

**Behavior:** The documents tell the comparison of two rows, the read of GitHub that it makes, and its cost.

**Acceptance Criteria:**
- [ ] "The Environments Page" of `docs/server.md` tells the form, the address with `first` and `second`, the two
  headings and when the second shows, the messages, the links and the 100 newest, and the comparison after a deploy
  with no reload; the sentence that the page reads nothing from GitHub names the comparison as the one read.
- [ ] It tells that the board reads a pair of live commits once and keeps at most 100 pairs until a stop, that it stops
  at one half of the rate limit of the installation or of the token of `gh`, that a read waits at most the call timeout,
  and that a failed read of a comparison does not show in the note of failed reads.
- [ ] "The Calls to GitHub" of `docs/server.md` gives the cost of a pair that the board does not hold: the read of the
  rate limit, which GitHub does not count, and one compare for each list; and "The Reads of the Local Mode" names the
  comparison among the reads of the local mode.
- [ ] `docs/design.md` has a row for the commits between the live commits of two rows in "The Data From GitHub", with
  no webhook, and names the comparison in the row "Environments" of "The Board".

**Affected Files/Modules:**
- `docs/server.md` — "The Environments Page", "The Calls to GitHub", "The Reads of the Local Mode"
- `docs/design.md` — "The Data From GitHub", "The Board"

**Patterns to Follow:**
- `docs/server.md:1641-1753`
- `docs/server.md:181-236`
- `docs/server.md:2830-3066`
- `docs/design.md:39-66`
- `docs/design.md:498-547`

**Testable:** No

**Certainty:** high — "The Environments Page", "The Reads of the Local Mode" and "The Calls to GitHub" of
`docs/server.md` already tell each page and each read of the board.

**Blast radius:** low — documents.

**Verification:** manual read of the changed sections.

**Depends on:** Task 2, Task 3

## Summary

- 4 tasks. Task 1 is the whole path from the form to GitHub for the first list, so each later task changes a part that
  already runs; task 2 adds the second list and the messages; task 3 bounds the calls; the documents come last.
- Covered: the choice of two rows and both lists (tasks 1, 2); the links and the 100 newest of each list (task 1, through
  the list of the commits behind); the lists after a deploy with no reload (task 1).
- This change stands alone under five tasks: with the list of the commits behind of a row it holds 10 tasks and about 19
  weighted files, above the band, and it is the first page of the board that reads GitHub, which a reviewer judges apart
  from a list that the store keeps.
- No task is high blast radius. Tasks 1 and 3 are medium certainty: the first read of GitHub that a page waits on, and
  the pairs that the board keeps for every viewer.
