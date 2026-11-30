## Contents
1. Task 1: Name the selected pull request above the commit line
2. Task 2: Give the JSON document the pull request that selected its commit
3. Task 3: Show the selected pull request in each output of gh pipeline
4. Task 4: Document the pull request in the output

## Story Reference

From US-015, "Follow a pull request from review to production", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-015`). Goal G1: one command, or one page, shows the full pipeline of a commit.

As a developer, I want to give the command a pull request, so that I follow my change from review to production.

Story acceptance criteria that this change covers:
- After the merge, the command shows the pipeline of the commit that the merge put on the base branch of the pull
  request. The output names the head commit and that commit.
- A pull request that was closed with no merge shows the pipeline of its last head commit, with the mark "closed".

`gh pipeline --pr 54` and `gh pipeline <URL of pull request 54>` already select pull request 54 and show the pipeline
of the commit that follows it: the newest head commit before the merge, the merge commit after the merge, and the last
head commit after a close with no merge. This change makes each output of the command name that pull request: the text
output, the JSON document, and the watch.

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
- Which commit a pull request selects, the read of the pull request, `--pr`, the URL of a pull request and their
  refusals stay as they are.
- The output of a ref, of `-R` with no ref and of `HEAD` stays as it is: no pull request line, and the JSON document
  has `"pullRequest": null`. The command does not search for the pull request of a commit that a ref names.
- The board does not change, and shows no selected pull request. `pipeline.New` keeps its parameters.
- The watch reads the pull request once, at its start. A push to the pull request or its merge during the watch does
  not change the pull request line or the `pullRequest` object of a later refresh.
- No mark for a draft pull request, no labels, no reviews, no author of the pull request, and no subject of a head
  commit that is not the commit of the pipeline (that would cost one more read).
- `internal/cli/watch` does not change: the pull request reaches each refresh in the pipeline that the read gives.
- `--jq` and `--template`.

**Deferred:** None. This change ends where the story ends.

## Codebase Context

- `internal/pipeline/pipeline.go` — `Pipeline` (`:11-16`) holds `Commit`, `Runs`, `OtherRuns` and `PushedWith`, the
  newer commit of the push of a commit with no run. `New` (`:18-53`) takes the commit, the runs and `PushedWith`; the
  board calls it too, so a new value of the pipeline is a field that the CLI sets, not a new parameter.
- `internal/pipeline/selected_pull_request.go` — `SelectedPullRequest` holds `Number`, `Title`, `URL`, `BaseBranch`,
  `HeadSHA` (the newest head commit in every state), `MergeCommitSHA` (only after the merge) and `Closed` (merged, or
  closed with no merge), with `Merged` and `PipelineSHA`, the SHA of the commit whose pipeline follows the pull
  request. `internal/github/client.go` reads it with `Client.SelectedPullRequest`, and `internal/cli/pull_request.go`
  selects it from `--pr` or from the URL, then reads the commit of `PipelineSHA`.
- `internal/cli/text/text.go` — `Write` (`:17-42`) writes the commit line (`commitLine`, `:44-46`), the runs, the line
  of the newer commit of a push from `PushedWith`, the line `Live after` and the other runs, into one string, with one
  write. `withoutControlCharacters` (`:194-201`) drops each control character of a text that GitHub gives.
  `text_test.go` groups `TestWrite` by behaviour: `commit line` (`:22-47`), `no runs` (`:249-284`).
- `internal/cli/document/document.go` — `document` (`:34-39`) has the keys `commit`, `pushedWith`, `runs` and
  `otherRuns`; `newDocument` (`:41-52`) sets `pushedWith` only from `PushedWith`; `ruleWords` (`:15-19`) holds the
  words that the document owns; `textOrNull` (`:154-159`) gives null for a value that GitHub does not give.
  `document_test.go` compares the whole document in most of its tests (`commit`, `:21-56`; `text of names`,
  `:470-551`).
- Tests that compare a whole document outside `document_test.go`: the group `json` of `TestRun` in
  `internal/cli/root_test.go` (the documents at `:1336`, `:1366`, `:1400`, `:1468` and `:1554`) and the group `output as
  JSON` of `TestWatch` in `internal/cli/watch/watch_test.go` (the documents at `:329`, `:378` and `:400`). A new key in
  every document changes each of them by one line.
- `internal/cli/root.go` — `printPipeline` makes the read function of the pipeline (`:165-167`) that the command calls
  once and the watch calls at each refresh; `readPipeline` (`:201-220`) reads the runs, the workflow files and the newer
  commit of the push, then calls `pipeline.New`. The text output, `--json` and each output of the watch write the
  pipeline that this read gives, so a pull request in that pipeline reaches all of them.
- `internal/cli/root_test.go` — the group `pull request` of `TestRun` selects pull requests with `--pr` and with a URL;
  the group `watch` (`:1036-1281`) serves runs that all ended (`answerChain`, `:1049-1054`), so each watch ends at its
  first refresh; the group `json` (`:1283-1608`).
- `docs/cli.md` — "The Pipeline of a Pull Request" says that the output of a pull request is the output of its commit,
  and names no pull request; "The Pipeline as JSON" (`:497`) with its example (`:503-579`), "The Fields" (`:583`) with
  the table of the document (`:598-603`) and a table for each object.
- The text package owns the marks of the text output (`open`, `merged into`, `closed`), and the document package owns
  the words of the document (`open`, `merged`, `closed`), as `ruleWords` does. `internal/pipeline` holds only the facts
  of GitHub: `Closed` and `Merged`.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: the pull request line is the line above the commit line that names the selected pull request; its mark is
  the word after the title; `state` is the key of the document for open, merged or closed, as `gh pr view --json state`
  gives it.

## Tasks

### Task 1: Name the selected pull request above the commit line

**Behavior:** The pipeline of a commit can hold the pull request that selected its commit. The text output of such a
pipeline starts with the pull request line, then the commit line and the rest as before. The pull request line is
`#<number>`, the title, the mark and the address of the pull request, with two spaces between them. The mark is
`open`; `merged into <base branch>  head <short SHA of the head commit>`; or `closed`. A pipeline with no pull request
writes the same bytes as before.

**Acceptance Criteria:**
- [x] An open pull request writes `#54  Add a retry to the payment client  open
  https://github.com/octo-org/payments/pull/54` (one line, two spaces before the address), then the commit line of its
  head commit.
- [x] A merged pull request writes `#54  Add a retry to the payment client  merged into main  head 5e6f7a8
  https://github.com/octo-org/payments/pull/54` (one line), then the commit line of its merge commit, so the output
  names the head commit and the merge commit. A base branch such as `release/1.2` shows as `merged into release/1.2`.
- [x] A pull request closed with no merge writes the mark `closed` in its pull request line, then the commit line of
  its last head commit.
- [x] The pull request line leaves out each control character of the title, as the commit line does for a subject.
- [x] A pipeline with no pull request writes the same bytes as before: the tests of `text_test.go` that exist pass with
  no change.

**Affected Files/Modules:**
- `internal/pipeline/pipeline.go` — a field of `Pipeline` for the selected pull request, nil for a pipeline that no
  pull request selected, after `PushedWith`. `New` does not change.
- `internal/cli/text/text.go` — the pull request line, before the commit line in `Write`.
- `internal/cli/text/text_test.go` — a group `pull request line` of `TestWrite`.

**Patterns to Follow:**
- `internal/cli/text/text.go:17-46`
- `internal/cli/text/text.go:194-201`
- `internal/cli/text/text_test.go:22-47`
- `internal/cli/text/text_test.go:249-284`
- `internal/pipeline/pipeline.go:11-16`

**Testable:** Yes — the tests are written in this task, through `text.Write`.

**Certainty:** high — `Write` (`text.go:17-46`) already writes a line from an optional field of `Pipeline`, the newer
commit of a push, and drops the control characters of a subject.

**Blast radius:** low — text for a person; `docs/cli.md` sends a script to `--json`.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Give the JSON document the pull request that selected its commit

**Behavior:** The document has the key `pullRequest` first. It is null for a pipeline with no pull request. For a
pipeline that a pull request selected, it is an object with `number`, `title`, `url`, `state`, `baseBranch`, `headSha`
and `mergeCommitSha`. The `commit` object stays the commit of the pipeline.

**Acceptance Criteria:**
- [x] A pipeline with no pull request gives `"pullRequest": null` as the first key of the document, and the rest of the
  document as before.
- [x] An open pull request gives `state` `open`, the full SHA of its head commit in `headSha`, `mergeCommitSha` null,
  and its base branch in `baseBranch`.
- [x] A merged pull request gives `state` `merged`, the full SHA of its head commit in `headSha` and the full SHA of
  its merge commit in `mergeCommitSha`; the `commit` object is the merge commit.
- [x] A pull request closed with no merge gives `state` `closed` and `mergeCommitSha` null.
- [x] A control character of the title is a JSON escape, as in a workflow name.
- [x] Each test that compares a whole document, in `document_test.go`, in the group `json` of `TestRun` and in the
  group `output as JSON` of `TestWatch`, expects `"pullRequest": null` as the first key, and no other change.

**Affected Files/Modules:**
- `internal/cli/document/document.go` — the key `pullRequest`, first in `document`, and the pull request object with
  the words of its state.
- `internal/cli/document/document_test.go` — a group `pull request`, and the new first key in each whole document.
- `internal/cli/root_test.go` — the new first key in the documents of the group `json`.
- `internal/cli/watch/watch_test.go` — the new first key in the documents of the group `output as JSON`.

**Patterns to Follow:**
- `internal/cli/document/document.go:15-19`
- `internal/cli/document/document.go:34-61`
- `internal/cli/document/document.go:154-159`
- `internal/cli/document/document_test.go:21-56`
- `internal/cli/document/document_test.go:470-551`
- `task:1`

**Testable:** Yes — the tests are written in this task, through `document.Write`.

**Certainty:** high — `pushedWith` (`document.go:34-52`) is an optional object of the document that is null when the
pipeline has none, and `ruleWords` (`:15-19`) is a word of the document for a value of `internal/pipeline`.

**Blast radius:** high — the keys of the document and the words of `state` are a contract that scripts outside the
repository read, and `docs/cli.md` promises each key for the life of a major version.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Show the selected pull request in each output of gh pipeline

**Behavior:** The command gives the pipeline of each read the pull request that selected its commit. So
`gh pipeline --pr 54` and the URL of the pull request print the pull request line, `--json` prints the
`pullRequest` object, `--watch` shows the pull request line in each refresh and in the last pipeline, and
`--watch --json` has the object in its one document. A ref, `-R` with no ref and `HEAD` give a pipeline with no pull
request.

**Acceptance Criteria:**
- [x] `gh pipeline --pr 54` for an open pull request prints its pull request line, then the commit line of its head
  commit, then the runs, and exits with 0.
- [x] For a merged pull request, the pull request line names `merged into main` and the short SHA of the head commit,
  and the commit line under it is the merge commit.
- [x] For a pull request closed with no merge, the pull request line has the mark `closed`, and the commit line under
  it is its last head commit.
- [x] The URL of the pull request prints the same output as `--pr`.
- [x] `--pr 54 --json` prints the document with the `pullRequest` object of the pull request.
- [x] `--pr 54 --watch` outside a terminal prints the pipeline once at its end with the pull request line above the
  commit line, and the result line; `--pr 54 --watch --json` prints one document with the `pullRequest` object.
- [x] A ref, `-R` with no ref, and `HEAD` print no pull request line; the tests of `TestRun` for them pass with no
  change.

**Affected Files/Modules:**
- `internal/cli/root.go` — `readPipeline` (`:201-220`) gives its pipeline the selected pull request, and the read
  function (`:165-167`) passes it. The flags, the JSON branch and `newWatch` do not change.
- `internal/cli/pull_request.go` — gives `printPipeline` the selected pull request with its commit, if it does not yet.
- `internal/cli/root_test.go` — the expected output of the tests of the group `pull request`, and tests of `--json`
  and `--watch` with `--pr`.

**Patterns to Follow:**
- `internal/cli/root.go:165-167`
- `internal/cli/root.go:201-220`
- `internal/cli/root_test.go:1036-1055`
- `internal/cli/root_test.go:1120-1167`
- `internal/cli/root_test.go:1388-1453`
- `task:1`
- `task:2`

**Testable:** Yes — the tests are written in this task, through `cli.Run`.

**Certainty:** high — `PushedWith` reaches the text output, the document and the watch in the same way, through the
pipeline that `readPipeline` (`root.go:201-220`) gives.

**Blast radius:** low — it passes a value that Tasks 1 and 2 write; the keys of the document do not change here.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Document the pull request in the output

**Behavior:** `docs/cli.md` shows the pull request line in "The Pipeline of a Pull Request", and lists the
`pullRequest` object in "The Pipeline as JSON".

**Acceptance Criteria:**
- [x] "The Pipeline of a Pull Request" has an example of the output of a merged pull request with its pull request
  line, and says what the line holds for an open, a merged and a closed pull request.
- [x] The sentence of "The Pipeline of a Pull Request" that says that the output of a pull request is the output of
  its commit, and names no pull request, is gone.
- [x] The example of "The Pipeline as JSON" has `"pullRequest": null` as its first key.
- [x] The table of the document in "The Fields" (`:598-603`) has the row `pullRequest`: an object, null when a ref or
  `HEAD` selected the commit. A table of the pull request object lists `number`, `title`, `url`, `state` (`open`,
  `merged` or `closed`), `baseBranch`, `headSha` and `mergeCommitSha` (null before the merge and for a pull request
  closed with no merge), each with its type and when it is null. The row `commit` says that it is the commit of the
  pipeline: the commit that the ref names, or the commit that the pull request selects.
- [x] "Watch a Commit" says that a watch of a pull request shows its pull request line in each refresh.

**Affected Files/Modules:**
- `docs/cli.md` — "The Pipeline of a Pull Request", "Watch a Commit", "The Pipeline as JSON" and "The Fields".

**Patterns to Follow:**
- `docs/cli.md:497-579`
- `docs/cli.md:583-653`

**Testable:** No — documentation.

**Certainty:** high — "The Fields" (`docs/cli.md:583-653`) has a table for the document and for each of its objects.

**Blast radius:** high — the table of the fields promises each key and its null rule to scripts outside the
repository, for the life of a major version.

**Verification:** Read the tables against the tests of Tasks 2 and 3; `mise exec -- task test:unit` passes.

**Depends on:** Task 3

## Summary

- 4 tasks: the text line, then the object of the document, then the command that gives both their pull request, then
  the documentation. Each task stays green: Task 1 and Task 2 change only the output of a pipeline that holds a pull
  request, and every whole document gets its new first key in the task that adds it.
- Covered: after the merge, the output names the head commit and the merge commit (Tasks 1, 2, 3); a pull request
  closed with no merge has the mark `closed` (Tasks 1, 3), and the state `closed` in the document (Task 2).
- The story's other criteria (the selection with `--pr` and with the URL, the commit of each state, and an unknown
  number) are already true of the command, and this change keeps them.
