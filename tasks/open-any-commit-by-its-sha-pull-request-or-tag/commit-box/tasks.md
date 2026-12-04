## Contents
1. Task 1: Open the page of a commit that the store holds from a box on the page of a repository
2. Task 2: Find a commit by a short SHA, a full SHA or a tag through GitHub
3. Task 3: Open the commit of a pull request by its number
4. Task 4: Stop the reads of a find at one half of the rate limit, counted with the reads of the comparisons
5. Task 5: Tell in docs/server.md and docs/design.md how the box opens a commit

## Story Reference

From US-022, "Open any commit by its SHA, pull request or tag", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-022`).

The page of a repository lists the last 50 commits of a branch and the open pull requests. A developer who wants the
pipeline of another commit types its SHA, a short SHA, a pull request number such as `#482`, or a tag in a box on the
page, and the board opens the page of that commit. The board finds the commit with the reads and the rule of
`gh pipeline`: a ref through the commit endpoint of GitHub, and a pull request through its number, which gives the
newest head commit of an open pull request and the commit that the merge put on the base branch of a merged pull
request. An input that matches no commit gives a message that names the input, and the page stays as it was. A short
SHA that GitHub does not find asks for more characters, because GitHub gives one answer for no commit and for more than
one. The reads of a find stop at one half of the rate limit, counted together with the reads of the comparisons of two
rows.

Story acceptance criteria that this change covers:
- A box on the page of a repository takes a full or short SHA, a pull request number such as `#482`, or a tag. It
  opens the page of the commit.
- A pull request opens the same commit as in the CLI: the newest head commit of an open pull request, and the commit
  that the merge put on the base branch of a merged pull request.
- An input that matches no commit gives a message that names the input, and the page stays as it was. A short SHA that
  matches more than one commit asks for more characters.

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
- The store does not change. A find keeps nothing, so the store holds the same commits after a find as before it.
- The board does not search its store for a short SHA: GitHub decides which commit a short SHA names.
- The box takes no address of a pull request, and no number without `#`.
- The environments page has no box.
- `gh pipeline` does not change.

**Deferred:**
- A commit that GitHub finds and the store does not hold opens its page, which says that the board holds no commit with
  this SHA in this repository: the find reads no run of it and keeps nothing of it.

## Codebase Context

- `gh pipeline` finds a commit with two reads of `github.Client` and no rule of its own: a ref is one call of
  `Client.Commit` (`internal/cli/root.go:186-196`, `internal/github/client.go:76-88`), which maps the 422 of GitHub to
  `github.ErrUnknownRef`; a pull request is `Client.SelectedPullRequest`, which maps a 404 to `github.ErrNotFound`, and
  then `pipeline.SelectedPullRequest.PipelineSHA` and `Client.Commit` of that SHA (`internal/cli/pull_request.go:70-82`,
  `internal/pipeline/selected_pull_request.go:36-41`, `internal/github/client.go:254-275`). `PipelineSHA` gives the head
  commit of an open pull request, the merge commit of a merged one, and the last head commit of one that closed with no
  merge.
- GitHub answers an ambiguous short SHA with the same 422 "No commit found for SHA" as a SHA that matches no commit
  (checked live on 2026-12-04 on octocat/Hello-World and cli/cli), and a 422 counts against the rate limit.
- The page of a repository and the page of a commit are one handler, `commitsView.show`
  (`internal/view/commits_view.go:60-232`), for the routes of `internal/view/view.go:53-57`. It checks the viewer and
  the repository first (`:84-100`), then the shown branch (`:106-132`). The updates fetch `ShownPath` (`:212-215`,
  `internal/view/templates/commits.html:20`). The branch selector stands outside the parts that an update swaps
  (`commits.html:22-28`), so an update does not close it. A page whose `Message` is set shows no data
  (`commits.html:17-18`). The page of a commit that the store does not hold answers 404 with "The board holds no commit
  with this SHA in this repository." (`commits_view.go:195-199`).
- `view.Config` gets what the pages need from `internal/server` as funcs, for example `CommitsBehind`
  (`internal/view/view.go:24-39`), which `Server.handleViews` sets for both modes (`internal/server/server.go:329-346`,
  called at `:159` and `:228`).
- The comparison of two rows is the precedent of a page that waits on a read of GitHub: `comparisons`
  (`internal/server/comparisons.go`) reads through clients that record no read (`server.go:158`, `:227`), under
  `gitHubCallTimeout` with `context.WithoutCancel` (`:37-57`), locks its clients map (`:111-115`), and before a read
  reads the rate limit and refuses at one half, counting the compares that GitHub has not answered for each installation
  (`:59-88`). The environments page words a refusal with the time of the reset (`internal/view/environments_view.go:
  228-237`). The form of two rows sends a GET and keeps a query value with a hidden input
  (`internal/view/templates/environments.html:20-26`), and `chosenRows` holds the query values of that control
  (`internal/view/chosen_rows.go`).
- The tests of the commits page use `newPages` with a change of `view.Config` for each test (`internal/view/view_test.go:
  94-120`, `withReadProblem` at `internal/view/commits_view_test.go:6363`). The tests of `internal/server` request a
  page of a running board on a fake GitHub (`internal/server/comparisons_test.go`), in `testing/synctest`.
- `board.css` gives the class `message` the red box of the notes of the board (learning "In internal/view, the class
  message is the note of the board").
- Words: `box` is the form, `input` is its text, `find` is the read that gives the commit of an input, and a page
  `opens` a commit. `PullRequest` is the pull request of the board, and the pull request of a number is
  `SelectedPullRequest`.

## Tasks

### Task 1: Open the page of a commit that the store holds from a box on the page of a repository

**Behavior:** The page of a repository and the page of a commit show a box with a button in the card of the list, above
the branch selector. The box sends its input as the query value `commit` with a GET to the path of the shown page. An
address whose input is the full SHA of a commit that the store holds answers 303 to the page of that commit. Any other
input shows the page that the address names, with a message beside the box that names the input. The page gets the
commit through a new field of `view.Config`, which the server gives in both modes: a finder in `internal/server` that
answers a full SHA of the store with no read of GitHub.

**Acceptance Criteria:**
- [x] The page of a repository, the page of a commit, and the page of a run or of a box of jobs of a commit show the
  box outside the parts that an update swaps. Its form sends the query value `commit` with a GET to the path of the
  shown page, and the query value `branch` when the page shows a branch other than the default branch. A page whose
  message takes the place of its data shows no box.
- [x] An address whose `commit` value is the full SHA of a commit that the store holds for the repository, in lower or
  upper case and with spaces at its ends, answers 303 to the page of that commit with the query value `branch` of the
  address.
- [x] An address whose find fails shows the page that the address names as it shows with no `commit` value, with a
  message beside the box that names the input and the cause, and the input in the box. The page answers 200.
- [x] A refusal of the rate limit gives a message with the time when the board reads from GitHub again, in the time zone
  of the viewer, and in UTC in a browser that runs no script.
- [x] The address that the updates fetch holds no `commit` value.
- [x] A viewer who cannot read the repository gets 404 with no data of it, and the page calls no find.
- [x] With a GitHub App and in the local mode, the full SHA of a commit that the store holds opens its page through the
  finder of the server, with no request to GitHub.
- [x] The message does not take the class `message`, which is the note of the board.

**Affected Files/Modules:**
- `internal/view/view.go` — the field of `Config` that finds the commit of an input in one repository
- `internal/view/commit_box.go` — new: the values of the box and the words of its message
- `internal/view/commits_view.go` — the find before the reads of the page, the answer 303, the box of the page
- `internal/view/templates/commits.html` — the box above the branch selector, outside the swapped parts
- `internal/view/assets/board.css` — the look of the box and its message, at 540 and 1280 pixels
- `internal/view/commits_view_test.go` — a group `commit box`, with the find given by the test
- `internal/server/commit_finder.go` — new: the finder, with the rule for a full SHA that the store holds
- `internal/server/commit_finder_test.go` — new: the page of a running board with a GitHub App and in the local mode
- `internal/server/server.go` — each mode makes the finder with clients that record no read, and `handleViews` gives
  it to `view.Config`

**Patterns to Follow:**
- `internal/view/view.go:24-39`
- `internal/server/server.go:329-346`
- `internal/server/server.go:157-159`
- `internal/server/server.go:226-228`
- `internal/server/comparisons.go:25-57`
- `internal/view/chosen_rows.go:9-76`
- `internal/view/templates/environments.html:20-26`
- `internal/view/templates/commits.html:20-28`
- `internal/view/environments_view.go:228-237`
- `internal/view/environments_view_test.go:903-1272`
- `internal/view/commits_view_test.go:843-1113`
- `internal/server/comparisons_test.go:92-223`

**Testable:** Yes

**Certainty:** medium — the comparison of two rows gives a page a func of the server for both modes and a form that
keeps a query value (`internal/view/view.go:24-39`, `internal/server/server.go:329-346`,
`internal/view/templates/environments.html:20-26`); the variation is a page handler that answers 303, and a failure that
keeps the shown page with its message.

**Blast radius:** low — a page and a read of the store for a repository that the viewer can read; no write.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/view/... ./internal/server/...` passes.

**Depends on:** None

### Task 2: Find a commit by a short SHA, a full SHA or a tag through GitHub

**Behavior:** The finder reads from GitHub each input that is not a number of a pull request and not the full SHA of a
commit that the store holds, with `github.Client.Commit`, the read of `gh pipeline` for a ref. A commit that GitHub
gives opens its page. An input that GitHub does not find gives a message that names it, and a short SHA asks for more
characters. An empty input and a very long input read nothing.

**Acceptance Criteria:**
- [ ] With a GitHub App and in the local mode, a short SHA, a full SHA that the store does not hold, a tag and a branch
  name each read `GET /repos/{owner}/{repo}/commits/{input}?per_page=1` once, with the token of the repository, and the
  page answers 303 to the page of the commit that GitHub gives, with the query value `branch` of the address, also when
  the store does not hold that commit.
- [ ] An input that GitHub does not find shows a message that names the input. For a short SHA of 4 to 39 hexadecimal
  characters, the message also says that a short SHA that matches more than one commit needs more characters.
- [ ] An input of spaces only, and an input of more than 255 characters, show a message and read nothing from GitHub.
- [ ] A read that GitHub refuses, for example a 404 of the repository, a 401 or a 500, or does not answer within the
  call timeout of the board, shows a message with its cause, and the page answers 200 with its data.
- [ ] All reads of one find share the call timeout of the board, which is below the grace of a stop.
- [ ] The reads of a find do not move the time or the note of failed reads, and a find that fails marks no repository
  to backfill.
- [ ] Two finds at the same time pass under `-race`.

**Affected Files/Modules:**
- `internal/server/commit_finder.go` — the read of a ref, the kinds of input, the errors that name the input
- `internal/server/commit_finder_test.go` — a group `find`
- `internal/server/setup_test.go` — a helper of `fakeGitHub` that answers the commit of a ref

**Patterns to Follow:**
- `task:1`
- `internal/cli/root.go:186-196`
- `internal/github/client.go:76-88`
- `internal/server/comparisons.go:37-57`
- `internal/server/comparisons.go:111-115`
- `internal/server/comparisons_test.go:92-223`
- `internal/server/setup_test.go:1042-1048`

**Testable:** Yes

**Certainty:** high — `gh pipeline` reads a ref with `Client.Commit`, which maps the 422 to `ErrUnknownRef`
(`internal/cli/root.go:186-196`, `internal/github/client.go:76-88`), and `comparisons` reads GitHub for a page under the
call timeout with clients that record no read (`internal/server/comparisons.go:37-57`).

**Blast radius:** low — reads of GitHub for a repository that the viewer can read; no write.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/server/...` passes.

**Depends on:** Task 1

### Task 3: Open the commit of a pull request by its number

**Behavior:** An input of `#` and a number opens the commit that `gh pipeline --pr` opens for that pull request: the
finder reads the pull request with `github.Client.SelectedPullRequest`, takes `PipelineSHA`, and reads that commit from
GitHub only when the store does not hold it.

**Acceptance Criteria:**
- [ ] `#N` reads `GET /repos/{owner}/{repo}/pulls/{N}` once, and opens the page of the newest head commit of an open
  pull request, of the merge commit of a merged pull request, and of the last head commit of a pull request that closed
  with no merge.
- [ ] When the store holds that commit, the find reads nothing more from GitHub. When it does not hold it, the find
  reads the commit once.
- [ ] A pull request that GitHub does not hold shows a message that names the input, for example `#482`.
- [ ] `#` with no number, with a number below 1, or with any character after the number, shows a message and reads
  nothing from GitHub.

**Affected Files/Modules:**
- `internal/server/commit_finder.go` — the input of a pull request, and its read
- `internal/server/commit_finder_test.go` — a group `pull request`
- `internal/server/setup_test.go` — a helper of `fakeGitHub` that answers one pull request by its number

**Patterns to Follow:**
- `task:2`
- `internal/cli/pull_request.go:70-82`
- `internal/pipeline/selected_pull_request.go:36-41`
- `internal/github/client.go:254-275`
- `internal/cli/root_test.go:977-990`

**Testable:** Yes

**Certainty:** high — `gh pipeline` opens the commit of a pull request with `Client.SelectedPullRequest` and
`PipelineSHA` (`internal/cli/pull_request.go:70-82`, `internal/pipeline/selected_pull_request.go:36-41`).

**Blast radius:** low — reads of GitHub for a repository that the viewer can read; no write.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/server/...` passes.

**Depends on:** Task 2

### Task 4: Stop the reads of a find at one half of the rate limit, counted with the reads of the comparisons

**Behavior:** Before its reads, a find reads the rate limit, and reads nothing when one half of the calls of the limit
or more is used. The count of the calls that GitHub has not answered, which the comparisons keep for each installation,
moves into a stop that the finds and the comparisons share, so pages of both at the same time also stop at one half.

**Acceptance Criteria:**
- [ ] With a GitHub App and in the local mode, a find reads the rate limit before its first read, and when one half of
  the calls of the limit or more is used, reads nothing more and shows the message with the time of the reset.
- [ ] The full SHA of a commit that the store holds reads no rate limit.
- [ ] Each call of a find or of a comparison that GitHub has not answered counts as a used call of the installation of
  its repository, or of the token of `gh` in the local mode, so finds and comparisons at the same time send no more calls
  than the calls left above one half.
- [ ] A call that GitHub has not answered counts only against the rate limit of its own installation.
- [ ] A GitHub Enterprise Server that answers the read of the rate limit with 404 lets the find read on.
- [ ] A read of the rate limit that GitHub refuses shows its message, and the find reads nothing more.
- [ ] The tests of the comparisons pass with no change.

**Affected Files/Modules:**
- `internal/server/page_read_stop.go` — new: the stop at one half for the reads that pages start, with the count of the
  calls that GitHub has not answered for each installation
- `internal/server/comparisons.go` — its count moves into the stop that it gets
- `internal/server/commit_finder.go` — the read of the rate limit and the stop before each call
- `internal/server/commit_finder_test.go` — a group `rate limit`
- `internal/server/server.go` — each mode makes one stop for the comparisons and the finder

**Patterns to Follow:**
- `task:2`
- `internal/server/comparisons.go:59-88`
- `internal/server/comparisons_test.go:398-608`

**Testable:** Yes

**Certainty:** high — `comparisons.read`, `startCompare` and `endCompare` are the stop and the count that move
(`internal/server/comparisons.go:59-88`), with their tests (`internal/server/comparisons_test.go:398-608`).

**Blast radius:** low — a stop of reads; a fault lets a few more reads through or refuses a few, and changes no data.

**Verification:** `mise exec -- go test -race -tags=unit ./internal/server/...` passes.

**Depends on:** Task 3

### Task 5: Tell in docs/server.md and docs/design.md how the box opens a commit

**Behavior:** The documents tell where the box stands, what it takes, how the board finds the commit of each kind of
input, what each message says, what each find costs, and how the stop at one half counts the finds and the comparisons
together.

**Acceptance Criteria:**
- [ ] "The Page of a Repository" of `docs/server.md` tells the box, the kinds of input and the rule of `gh pipeline`
  for each, the answer 303, the messages, the short SHA that GitHub does not find, and the page that a commit that the
  store does not hold opens.
- [ ] The sentences of `docs/server.md` that say that the page of a repository calls GitHub only for the list of the
  viewer, and for nothing in the local mode, name the find.
- [ ] "The Page of a Commit" names the box as a way to open a commit by a short SHA, a pull request or a tag.
- [ ] "The Reads of a Comparison" no longer calls the comparison the one read of data that a page waits for, and tells
  the count of unanswered calls that the comparisons and the finds share.
- [ ] "The Reads of the Local Mode" and "The Calls to GitHub" tell the reads of a find and their cost.
- [ ] "The Data From GitHub" of `docs/design.md` has a row for a commit by a ref, and the row of a pull request by its
  number names the find; "The Board" names the box in the row of the view Commits.
- [ ] A search of `docs/server.md` for "the page of each", "only the local mode shows", "sends no update" and "calls
  GitHub" finds no list that the box makes false.

**Affected Files/Modules:**
- `docs/server.md` — "The Page of a Repository", "The Page of a Commit", "The Reads of a Comparison", "The Reads of
  the Local Mode", "The Calls to GitHub"
- `docs/design.md` — "The Data From GitHub", "The Board"

**Patterns to Follow:**
- `docs/server.md:874-968`
- `docs/server.md:2066-2112`
- `docs/server.md:184-245`
- `docs/server.md:3264-3515`
- `docs/design.md:39-66`
- `docs/design.md:684-736`

**Testable:** No

**Certainty:** high — "The Comparison of Two Rows" and its reads in `docs/server.md` tell the precedent page that reads
GitHub, and "The Calls to GitHub" lists each read of the board.

**Blast radius:** low — documents.

**Verification:** manual read of the changed sections.

**Depends on:** Task 4

## Summary

- 5 tasks. Task 1 is the whole path from the box to the page of a commit for the one input that needs no read of
  GitHub, so each later task adds a kind of input or a bound to a path that already runs; task 2 adds the refs, task 3
  the pull requests, task 4 the stop at one half; the documents come last.
- Covered: the box and its kinds of input (tasks 1, 2, 3), the commit of a pull request as in the CLI (task 3), the
  message that names the input with the page as it was, and more characters for a short SHA (tasks 1, 2).
- No task is high blast radius. Task 1 is medium certainty: the first page handler of the board that answers 303.
