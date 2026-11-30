## Contents
1. Task 1: Give a selected pull request the commit whose pipeline follows it
2. Task 2: Read a pull request by its number, with its head commit in every state
3. Task 3: Select a pull request with --pr
4. Task 4: Select a pull request with its URL
5. Task 5: Document the pipeline of a pull request

## Story Reference

From US-015, "Follow a pull request from review to production", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-015`). Goal G1: one command, or one page, shows the full pipeline of a commit.

As a developer, I want to give the command a pull request, so that I follow my change from review to production.

Story acceptance criteria that this change covers:
- `gh pipeline --pr 54` and `gh pipeline <URL of pull request 54>` select pull request 54.
- Before the merge, the command shows the pipeline of the newest head commit of the pull request.
- An unknown pull request number gives a clear message and a non-zero exit status.

From two more criteria of the story, this change covers the commit that the command shows:
- After the merge, the command shows the pipeline of the commit that the merge put on the base branch of the pull
  request.
- A pull request that was closed with no merge shows the pipeline of its last head commit.

Context from the story: GitHub runs the `pull_request` events of a pull request on its head commit. The deploys run
after the merge, on a commit of the base branch. That is usually the default branch, but it can be a release branch.
The CLI does not take `#54`, because bash reads an unquoted `#` as the start of a comment.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
  - A hosted board. The proposal plans it only when people ask for one.
  - An environments command in the CLI. The environments view is on the board only.
  - A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
  - Any action on GitHub: no start, cancel or re-run of a run.
  - A board for a team that reads with the token of one person. A board that more than one person uses needs the
    GitHub App.
  - Logs. The board and the CLI link to GitHub for them.
  - Alerts, and charts of trends over many weeks.
  - CI systems other than GitHub Actions.
- The output names no pull request. The text output, the JSON document and the watch show the pipeline of the commit
  of the pull request with the same bytes as for a ref of that commit: no line for the pull request, no mark `open`,
  `merged` or `closed`, no head commit beside a merge commit, and no new key in the JSON document.
- The board does not change. `pipeline.PullRequest`, `Client.PullRequest`, `pipelinePullRequest`,
  `github.ReadPullRequestChange` and `pipeline.PullRequestOf` keep a head commit only for an open pull request, and
  give the same values as before.
- `#54` as a ref, and a pull request named by its branch. A ref that names a branch stays a branch.
- The pull request and its commit are read once, at the start. With `--watch`, a push to the pull request or its merge
  during the watch does not move the watch to another commit.
- A draft pull request has no rule of its own: it is open.
- `--jq` and `--template`.
- `gh-pipeline serve` takes no pull request.

**Deferred:**
- The output names the pull request that selected the commit: its number, its title, whether it is open, merged or
  closed, its base branch, and its head commit beside the merge commit after the merge, in the text output, in the
  JSON document and in the watch.

## Codebase Context

- `internal/cli/root.go` — `newCommand` (`:44-77`) has the flags `--repo` (`-R`, also from `GH_REPO`), `--watch` and
  `--json`, and the argument `ref`. `printPipeline` (`:134-187`) finds the repository with `findRepository`
  (`:297-307`: `-R` or `GH_REPO` with `repository.Parse`, else `repository.Current()` of the local clone), takes the
  session HTTP client of the host, makes a `github.Client`, then selects the commit: the ref, else the newest commit
  of the default branch with `-R` or `GH_REPO` (`newestCommitOfDefaultBranch`, `:376-383`), else `HEAD` of the local
  clone (`headCommit`, `:385-397`). It then reads the pipeline of that commit (`readPipeline`, `:201-220`) once, or at
  each refresh of `--watch`, and writes text, `--json` or the watch. `cli.Run` (`:32-42`) prints the error of the
  action to the standard error and returns 1.
- `internal/github/client.go` — `Client.Commit` (`:67-79`) maps the answer 422 to an error that names the ref and the
  repository and wraps `ErrUnknownRef`, before `explain`. `explain` (`:743-768`) maps a rate limit, a missing token,
  401 (`ErrTokenRefused`), 403 (`ErrForbidden`) and 404 (`ErrNotFound`, with the message that the repository does not
  exist or that the token cannot read it). `Client.PullRequest` (`:232-240`) reads `GET pulls/{number}` and maps it
  with `pipelinePullRequest` (`:807-818`), which keeps the head SHA only for an open pull request and the merge commit
  only for a merged one.
- The board relies on that rule. gopls (with `GOFLAGS=-tags=unit`) finds these callers: `Client.PullRequest` is
  called by `internal/poll/repository_poller.go:340`, which compares the read with the pull request that the store
  holds; `pipelinePullRequest` by `OpenPullRequests` (`client.go:209`), `OpenPullRequestsIfChanged` (`:225`),
  `Client.PullRequest` (`:238`) and `ReadPullRequestChange` (`internal/github/pull_request_change.go:37`), the reader of
  `pull_request` deliveries; `pipeline.PullRequestOf` by `internal/view/commits_view.go:339`, and it matches an open
  pull request by `HeadSHA`, so a closed pull request with a head SHA would match its head commit on the board. The
  store keeps `head_sha` in `pull_requests` (`internal/store/store.go:1761-1767`) and deletes an old head commit by it.
  So this change reads the pull request for the CLI with its own mapping and its own type, and changes none of these.
- `internal/pipeline/pull_request.go` — `PullRequest` (number, title, address, head SHA, merge commit SHA) with
  `Merged`, and `PullRequestOf`; `pull_request_test.go` groups `TestPullRequest` by operation.
- `internal/github/testdata/` — `pull_request_open.json`, `pull_request_merged.json` and `pull_request_closed.json`
  are answers of `GET pulls/61` of `octo-org/payments`: open with head `4b3a2f1…`; merged with head `8f7e6d5…` and merge
  commit `a7b6c5d…`; closed with no merge, head `8f7e6d5…`, and a `merge_commit_sha` `d3c2b1a…` of the test merge of
  GitHub. Each has `base.ref` `main`. The group `pull request` of `TestClient` (`client_test.go:2292-2373`) reads them.
- `internal/cli/root_test.go` — `TestRun` serves a fake GitHub on the unix socket of the gh config
  (`newFakeGitHub`, `:2720`), which answers by host and path; `answerRuns` serves `testdata/runs.json` and the jobs;
  `commitBody` (`testdata/commit.json`) answers any commit path; `headSHAsOfRunsRequests` (`:2646-2657`) gives the
  `head_sha` of each read of the runs, as the test at `:482-492` checks the SHA of a ref. `useSession` sets the
  variables of gh, `useLocalClone` (`:2612-2620`) makes a clone with a remote. The groups `repository` (`:714-794`),
  `ref` (`:796-892`), `session` (`:894-961`, the host and the token of each request) and `refusal` (`:963-1022`, a
  table of answers with their messages) are the precedents for the new group.
- `docs/cli.md` — "The Pipeline of a Commit" (`:16`) with its synopsis (`:19`); the list of refs and the rules of the
  repository, the host and the failures (`:311-331`); "Other Runs on This SHA" (`:334-363`); "Watch a Commit"
  (`:365`) with its own synopsis (`:368`). `docs/design.md` — "The Data From GitHub" (`:39-62`) and "The CLI"
  (`:205-227`), which already names `--pr` and the URL of a pull request.
- The gh session of this machine cannot read `hpcsc/gh-pipeline`; a check by hand uses `-R cli/cli`.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: the selected pull request is the one that the person names with `--pr` or its URL; its head commit is the
  newest commit of its branch, in every state; its merge commit is the commit that the merge put on its base branch;
  closed is the state that GitHub gives a pull request that is merged or closed with no merge.

## Tasks

### Task 1: Give a selected pull request the commit whose pipeline follows it

**Behavior:** A pull request that the person selected holds its number, its title, its address, its base branch, its
newest head commit in every state, its merge commit after the merge, and whether GitHub closed it. It gives the SHA of
the commit whose pipeline follows it: after the merge, the commit that the merge put on the base branch; before the
merge and after a close with no merge, the newest head commit.

**Acceptance Criteria:**
- [x] An open pull request gives its newest head commit, and is not merged.
- [x] A merged pull request gives its merge commit, not its head commit, and is merged.
- [x] A pull request closed with no merge gives its last head commit, and is not merged.
- [x] The type is a type of its own: `pipeline.PullRequest` and `pipeline.PullRequestOf` do not change, and their tests
  pass with no change.

**Affected Files/Modules:**
- `internal/pipeline/selected_pull_request.go` (new) — the selected pull request and the rule of its commit.
- `internal/pipeline/selected_pull_request_test.go` (new) — `TestSelectedPullRequest`, grouped by operation.

**Patterns to Follow:**
- `internal/pipeline/pull_request.go:1-22`
- `internal/pipeline/pull_request_test.go:12-66`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/pipeline/pull_request.go:1-22` is a value of a pull request with `Merged`, tested
through its methods in `pull_request_test.go:12-66`.

**Blast radius:** low — a pure value that only the CLI reads.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Read a pull request by its number, with its head commit in every state

**Behavior:** `Client.SelectedPullRequest` reads one pull request of the repository of the client, with one call of
`GET /repos/{owner}/{repo}/pulls/{number}`, and gives it as a selected pull request: the head commit in every state,
the merge commit only when GitHub says that the pull request is merged, the base branch, and whether it is closed. A
number that GitHub answers with 404 gives an error that names the pull request and the repository.

**Acceptance Criteria:**
- [x] An open pull request (`pull_request_open.json`) comes with its number, its title, its address, the base branch
  `main`, the SHA of its head commit, no merge commit, and not closed.
- [x] A merged pull request (`pull_request_merged.json`) comes with the SHA of its last head commit, the SHA of its
  merge commit, and closed.
- [x] A pull request closed with no merge (`pull_request_closed.json`) comes with the SHA of its last head commit, no
  merge commit, and closed, although GitHub names the commit of its test merge in `merge_commit_sha`.
- [x] An answer 404 gives an error that names the pull request as `#<number>`, the repository as `OWNER/REPO` and the
  host, says that the pull request does not exist or that the token cannot read the repository, and is
  `github.ErrNotFound`. GitHub gives the same answer for the number of an issue.
- [x] A rate limit gives the message of the rate limit with the time of the reset, and 401 and 403 give
  `ErrTokenRefused` and `ErrForbidden`, as the other reads of the client do.
- [x] `Client.PullRequest`, `Client.OpenPullRequests`, `Client.OpenPullRequestsIfChanged` and
  `github.ReadPullRequestChange` give the same values as before. Their tests in `client_test.go` and
  `pull_request_change_test.go` pass with no change.

**Affected Files/Modules:**
- `internal/github/client.go` — the read, after `Client.PullRequest`, with its own mapping of the answer and its own
  answer to 404. `pipelinePullRequest` does not change.
- `internal/github/client_test.go` — a group `selected pull request` of `TestClient`, over the three fixtures that
  exist.

**Patterns to Follow:**
- `internal/github/client.go:232-240`
- `internal/github/client.go:67-79`
- `internal/github/client.go:807-818`
- `internal/github/client_test.go:2292-2373`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `Client.PullRequest` (`client.go:232-240`) reads the same endpoint over the same fixtures, and
`Client.Commit` (`:67-79`) maps one answer to its own message before `explain`.

**Blast radius:** low — a read of GitHub; the mapping that the board uses stays as it is.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Select a pull request with --pr

**Behavior:** `gh pipeline --pr 54` reads pull request 54 of the repository of the local clone, of `-R` or of
`GH_REPO`, then the commit whose pipeline follows it, and prints the pipeline of that commit as it does for a ref: as
text, with `--json` or with `--watch`. A use of `--pr` that the command cannot follow, and a number that names no pull
request, give a message on the standard error and the exit status 1.

**Acceptance Criteria:**
- [ ] `gh pipeline --pr 54` reads `GET /repos/OWNER/REPO/pulls/54` once. For an open pull request, it reads the
  commit and the runs of its newest head commit (the `head_sha` of the read of the runs is that full SHA), prints the
  pipeline of that commit, and exits with 0.
- [ ] For a merged pull request, it reads the commit and the runs of the merge commit.
- [ ] For a pull request closed with no merge, it reads the commit and the runs of its last head commit, and not of
  the commit of the test merge that GitHub names.
- [ ] For a pull request from a fork, it reads the head commit and its runs from the repository of the pull request,
  and sends no request for the repository of the fork.
- [ ] With `-R` or `GH_REPO` and no ref, `--pr` reads the pull request of that repository, and does not read the
  default branch.
- [ ] `--pr 54 --json` prints the document of the commit of the pull request. `--pr 54 --watch` reads the pull request
  and the commit once, then watches that commit.
- [ ] A number that GitHub answers with 404 prints the message that names the pull request and the repository to the
  standard error, nothing to the standard output, and exits with 1. A rate limit on the read of the pull request
  prints the message of the rate limit, and exits with 1.
- [ ] `--pr` together with a ref prints a message that the command takes a ref or `--pr`, not both, reads nothing from
  GitHub, and exits with 1.
- [ ] `--pr 0` or a negative number prints a message that the number of a pull request is 1 or more, reads nothing
  from GitHub, and exits with 1. A value that is not a number, such as `#54`, gives the usage error of the flag and
  exits with 1.
- [ ] `--help` lists `--pr`, and says which commit it selects before and after the merge.

**Affected Files/Modules:**
- `internal/cli/root.go` — the flag `--pr`, after `--repo` and apart from `--json`; `printPipeline` takes the
  repository and the commit of a pull request from `internal/cli/pull_request.go`. The read of the pipeline, the JSON
  output and `newWatch` do not change.
- `internal/cli/pull_request.go` (new) — the selection of a pull request and of the commit whose pipeline follows it.
- `internal/cli/root_test.go` — a group `pull request` of `TestRun`, and the refusals of `--pr`.
- `internal/cli/testdata/` — answers of `GET pulls/54` for an open, a merged and a closed pull request, and one from a
  fork, as files or as bodies in the tests.

**Patterns to Follow:**
- `internal/cli/root.go:134-187`
- `internal/cli/root.go:376-397`
- `internal/cli/root_test.go:482-492`
- `internal/cli/root_test.go:851-865`
- `internal/cli/root_test.go:963-1022`
- `internal/cli/root_test.go:1056-1062`
- `internal/cli/root_test.go:2646-2657`
- `task:2`

**Testable:** Yes — the tests are written in this task, through `cli.Run`.

**Certainty:** high — `printPipeline` (`root.go:134-187`) already selects the commit of a ref, of `-R` with no ref and
of `HEAD`, and the refusal table (`root_test.go:963-1022`) checks each message.

**Blast radius:** low — reads of GitHub and text; every failure exits with 1, as before.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Select a pull request with its URL

**Behavior:** `gh pipeline <URL of a pull request>` selects that pull request in the repository and on the host that
the URL names, also outside a local clone, inside a clone of another repository, and with `-R` or `GH_REPO`. It then
prints as `--pr` does. An argument that starts with `http://` or `https://` and names no pull request is refused,
because a ref cannot hold a colon.

**Acceptance Criteria:**
- [ ] `gh pipeline https://github.com/octo-org/payments/pull/54` selects pull request 54 of `octo-org/payments` on
  github.com, and prints the same output as `gh pipeline -R octo-org/payments --pr 54`.
- [ ] A URL with more after the number selects the same pull request: `/pull/54/files`, `/pull/54?w=1`,
  `/pull/54#issuecomment-1`, and a trailing `/`.
- [ ] A URL on a GitHub Enterprise Server host, such as `https://ghe.example.com/octo-org/payments/pull/54`, sends each
  request only to the API of that host, with the token that gh holds for that host, also when the host of the session
  is another host. A host written in capitals or as a subdomain of github.com is github.com.
- [ ] The repository of the URL wins over the repository of the local clone, `-R` and `GH_REPO`. Outside a local
  clone, the URL needs no `-R`.
- [ ] A URL that names no pull request, such as the URL of an issue, of a commit or of a repository, or `/pull/` with
  no number or with a number below 1, prints a message that names the URL and the form of the URL of a pull request,
  reads nothing from GitHub, and exits with 1.
- [ ] A URL together with `--pr` is refused as a ref together with `--pr`.
- [ ] An argument that does not start with `http://` or `https://` stays a ref: the tests of the groups `ref` and
  `repository` pass with no change.

**Affected Files/Modules:**
- `internal/cli/pull_request.go` — the rule of the URL of a pull request, and its repository and host.
- `internal/cli/root.go` — the repository of a URL comes before `findRepository`.
- `internal/cli/root_test.go` — the cases of the URL in the group `pull request`.

**Patterns to Follow:**
- `internal/cli/root.go:297-307`
- `internal/cli/root_test.go:714-794`
- `internal/cli/root_test.go:894-961`
- `task:3`

**Testable:** Yes — the tests are written in this task, through `cli.Run`.

**Certainty:** medium — `findRepository` (`root.go:297-307`) selects the repository and the host of `-R` and of the
clone, and the `session` group (`root_test.go:894-961`) checks the host and the token of each request; the variation is
a repository and a host taken from a URL, a parse that no code of the repository has, which wins over `-R`, `GH_REPO`
and the clone.

**Blast radius:** low — the host of a URL goes through the session client of `-R HOST/OWNER/REPO`, which sends each
host only the token that gh holds for that host.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document the pipeline of a pull request

**Behavior:** `docs/cli.md` gets the section "The Pipeline of a Pull Request", and `docs/design.md` states the commit
of a pull request closed with no merge, the repository of a URL, and the read of one pull request.

**Acceptance Criteria:**
- [ ] `docs/cli.md` has a section "The Pipeline of a Pull Request" after "Other Runs on This SHA" and before "Watch a
  Commit", with its own synopsis for `--pr <number>` and for the URL. It says which commit the command shows before
  the merge, after the merge and after a close with no merge; that the command reads the pull request with one call
  before the commit; that the repository and the host of a URL win over the local clone, `-R` and `GH_REPO`; that
  `--pr` works with `--json` and `--watch`, and that a watch keeps the commit that it selected at its start; each
  refusal and its message; and that the command does not take `#54`.
- [ ] The section says that the output of a pull request is the output of its commit, and names no pull request.
- [ ] The list of refs (`docs/cli.md:311-331`) names the URL of a pull request, with an example. The synopses of
  "The Pipeline of a Commit" (`:19`) and "Watch a Commit" (`:368`) do not change.
- [ ] `docs/design.md` "The CLI" (`:211-215`) says that a pull request closed with no merge gives its last head
  commit, and that a URL selects the repository that it names. "The Data From GitHub" (`:39-62`) has a row for a pull
  request by its number, `GET /repos/{owner}/{repo}/pulls/{number}`, with the webhook `pull_request`.

**Affected Files/Modules:**
- `docs/cli.md` — the new section and the list of refs.
- `docs/design.md` — "The CLI" and "The Data From GitHub".

**Patterns to Follow:**
- `docs/cli.md:311-331`
- `docs/cli.md:365-406`
- `docs/design.md:205-227`

**Testable:** No — documentation.

**Certainty:** high — "Watch a Commit" (`docs/cli.md:365-406`) is a section with its own synopsis and its rules.

**Blast radius:** low — the documentation of a selection of input.

**Verification:** Read the section against the tests of Tasks 3 and 4; `mise exec -- task test:unit` passes.

**Depends on:** Task 4

## Summary

- 5 tasks. The value and its rule come first, then the read that gives it, then the two ways to name a pull request
  on the command line, each with its own refusals, then the documentation.
- Covered: `--pr 54` and the URL of pull request 54 select it (Tasks 3, 4); before the merge, the newest head commit
  (Tasks 1, 2, 3); after the merge, the commit that the merge put on the base branch (Tasks 1, 2, 3); after a close with
  no merge, the last head commit (Tasks 1, 2, 3); an unknown number gives a clear message and the exit status 1
  (Tasks 2, 3).
- Not covered here: the output names no pull request, no head commit beside the merge commit, and no mark `closed`
  (see Boundaries).
