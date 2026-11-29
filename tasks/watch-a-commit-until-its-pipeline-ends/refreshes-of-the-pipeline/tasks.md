## Contents
1. Task 1: Ask GitHub again for each read of the CLI only if its answer changed
2. Task 2: Show the pipeline again every 15 seconds until no run of it is queued or in progress
3. Task 3: Replace the output of the refresh before in a terminal
4. Task 4: Follow the commit of a ref with gh pipeline --watch
5. Task 5: Document gh pipeline --watch in docs/cli.md

## Story Reference

From US-003, "Watch a commit until its pipeline ends", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-003`).

`gh pipeline --watch [ref]` reads the commit of the ref once, then shows its pipeline again every 15 seconds. In a
terminal, each refresh replaces the output before it. Outside a terminal, for example in a CI log, the watch prints the
pipeline once, when it ends. A run that starts after the watch starts shows at the next refresh. A refresh that cannot
reach GitHub says so, and the next refresh tries again. The watch ends at the first refresh in which no run of the
pipeline is queued or in progress. Each refresh asks GitHub for each answer with the ETag of the answer before, so an
answer that did not change costs no call of the rate limit.

Story acceptance criteria that this change covers:
- `--watch` shows the pipeline again every 15 seconds. In a terminal, each refresh replaces the output before it.
  Outside a terminal, for example in a CI log, the watch prints the pipeline only when it ends.
- A run that starts after the watch starts, for example a deploy after CI, shows at the next refresh.
- When one refresh cannot reach GitHub, the output says so, and the next refresh tries again.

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
- The output of each refresh is the output of the command without `--watch`, at the time of its read. The watch adds
  nothing to a run line or a job line.
- The watch ends at the first refresh in which no run of the pipeline is queued or in progress, also for a commit with
  no run. It does not wait for a first run, and a `workflow_run` run that GitHub creates after every other run of the
  pipeline completed can come after the watch ended.
- A watch that ends exits with 0, whatever the conclusions of its runs, as the command without `--watch` does. Only an
  answer of GitHub that ends the watch, or an interrupt, exits with 1.
- At its end, the watch prints no result of the pipeline and no time of the pipeline.
- No bound on the time of a watch, or on the number of refreshes in a row that cannot reach GitHub. An interrupt ends
  it.
- No copy of an answer of GitHub on disk. The answers that the CLI keeps for their ETags live in memory for one run of
  the command.
- No colour, no line of the watch between refreshes (such as the time of the next refresh), and no other interval
  than 15 seconds.
- `--json`, `--jq`, `--template` and `--pr`.

**Deferred:**
- The end of the watch after three refreshes in a row with no run queued or in progress, the end at once when every run
  ended more than one minute before, the wait of up to 5 minutes for the first run, the result of the pipeline and its
  time at the end, and the exit status that follows the result.

## Codebase Context

- `internal/cli/root.go:118-174` — `printPipeline` reads the commit of the ref (a ref, the newest commit of the default
  branch with `-R` and no ref, or `HEAD`), then the runs of its SHA with their jobs (`Client.Runs`), the workflow file of
  each `workflow_run` run (`Client.WorkflowFiles`), gives the runs their upstream workflows
  (`WorkflowFiles.GiveUpstreamWorkflows`), and with no run searches for the newer commit of the push
  (`Client.PushedWith`). It writes `text.Write` at `time.Now`. `cli.Run` (`root.go:27-34`) prints the error of the action
  to the standard error and returns 1. `newCommand` (`root.go:36-61`) holds the root flags; `--poll` of serve
  (`root.go:98-102`) is a bool flag.
- `cmd/gh-pipeline/main.go` — the context of `cli.Run` ends at an interrupt or a terminate signal.
- `internal/cli/session.go:17-30` — `sessionHTTPClient` builds the HTTP client of the gh session with go-gh, with a
  timeout of 30 seconds for each request. Only `gh pipeline [ref]` uses it.
- `internal/github/client.go` — `explain` (`:643-669`) turns a 404 into `ErrNotFound`, a 401 into `ErrTokenRefused`, a
  403 that is not a rate limit into `ErrForbidden`, a rate limit into `*RateLimitRefusal`, and any other answer into
  "<host> answered <code>"; an error of the connection comes back as the HTTP client gives it. `getIfChanged`
  (`:623-641`) sends If-None-Match and reads a 304 as `ErrNotChanged`. `callCounter` (`call_counter.go`) is a
  RoundTripper over a base, and counts no answer 304.
- `internal/github/client_test.go:2700-2808` — the fake GitHub of the package is a RoundTripper with answers by URL, the
  URLs and headers of its requests, and `answerNotChanged` for a 304.
- `internal/pipeline` — `Pipeline.State` (`pipeline.go:69-97`) is queued or in progress while a run of the pipeline at
  any depth has not completed, and gives nothing for a pipeline with no run; `State.Completed` (`state.go:34-36`). The
  other runs on the SHA are in `OtherRuns`, apart from `Runs`.
- `internal/schedule/loop.go:1-40` and `loop_test.go:17-100` — a loop that waits with `time.After`; its tests run in
  `testing/synctest`, sleep on the fake clock, and call `synctest.Wait` before each assertion.
- `internal/cli/text/text.go` — `Write` (`:15-39`) writes the pipeline at a time that the caller gives;
  `withoutControlCharacters` (`:157-163`) strips the control characters of names and subjects, so that a commit cannot
  move the cursor (`text_test.go:32-40`).
- `internal/cli/root_test.go` — `TestMain` gives the gh config a unix socket (`:41-68`); `newFakeGitHub` serves answers
  on it and records each request without its headers (`:1789-1868`); `run` calls `cli.Run` with buffers (`:1464-1468`).
  A goroutine that waits on a socket read is not durably blocked in `testing/synctest`, so these tests cannot move a fake
  clock, and a test of a second refresh through `cli.Run` would wait 15 real seconds. `runs_of_a_chain.json` holds three
  runs that all completed on 2026-11-20 (`root_test.go:127-148`).
- go-gh v2.17.0 `pkg/term` — `IsTerminal(*os.File)`; `FromEnv` treats `GH_FORCE_TTY` as a terminal, and reads
  `os.Stdout`, not the writer that `cli.Run` gets.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: a refresh is one read of the pipeline by the watch and what the watch writes of it; "if changed" names a read
  that sends the ETag of the answer before, as `getIfChanged` and `RunIfChanged` do. `poll` and `pass` are words of the
  poll mode of the board.

## Tasks

### Task 1: Ask GitHub again for each read of the CLI only if its answer changed

**Behavior:** Each GET that `gh pipeline` made before goes to GitHub again with the ETag of the answer before. When
GitHub answers that nothing changed, the command uses the answer before, and GitHub counts no call of the rate limit. A
read of the CLI that repeats then costs one call only when its answer changed.

**Acceptance Criteria:**
- [x] The transport keeps each answer 200 with an ETag to a GET, by its URL with its query. The next GET of that URL
  carries the ETag in If-None-Match.
- [x] An answer 304 to such a GET gives the kept answer: its status 200, its headers and its whole body, which the caller
  can read in full each time.
- [x] An answer 200 to such a GET replaces the kept answer and its ETag.
- [x] An answer with no ETag is not kept, and the next GET of its URL carries no If-None-Match.
- [x] Any other answer, such as a 404, a 5xx or a rate limit, and an error of the connection pass through to the caller,
  and the kept answer stays for the next GET of its URL.
- [x] A request that is not a GET, and a GET that already carries If-None-Match, pass through as they are and change no
  kept answer.
- [x] Two URLs keep two answers. Reads from more than one goroutine at a time are safe under `-race`.
- [x] The HTTP client of the gh session of `gh pipeline` goes through the transport: with `GH_REPO`, no ref and a commit
  with no run, the second read of the repository carries the ETag of the first, and an answer 304 to it gives the same
  output as an answer 200.
- [x] Each request still carries the token that gh holds for its host, and goes only to that host.

**Affected Files/Modules:**
- `internal/github/if_changed_transport.go` — new: the transport that keeps answers and asks again with their ETags.
- `internal/github/if_changed_transport_test.go` — new.
- `internal/cli/session.go` — the HTTP client of the session goes through the transport.
- `internal/cli/root_test.go` — the fake GitHub records If-None-Match and answers 304 to a GET that carries a registered
  ETag; the test of the second read of the repository.

**Patterns to Follow:**
- `internal/github/call_counter.go:1-25`
- `internal/github/client.go:623-641`
- `internal/github/client_test.go:1749-1775`
- `internal/github/client_test.go:2700-2808`
- `internal/cli/session.go:17-30`
- `internal/cli/root_test.go:284-310`
- `internal/cli/root_test.go:582-631`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/github/call_counter.go` is a RoundTripper over a base and `client.go:623-641` sends
If-None-Match for one read; a transport that keeps answers between reads and gives a kept body again is a variation
that neither has.

**Blast radius:** low — every read of `gh pipeline` goes through it, but it only reads, keeps the answers in memory for
one run of the command, and keeps no header of a request.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Show the pipeline again every 15 seconds until no run of it is queued or in progress

**Behavior:** A watch reads the pipeline of one commit at its start, and again 15 seconds after the end of each read.
It ends at the first refresh in which no run of the pipeline is queued or in progress. Outside a terminal, it writes
the pipeline of its last refresh once, at its end. A refresh that cannot reach GitHub writes one line to the standard
error, and the next refresh tries again. An answer that the next refresh would get again ends the watch, and so does an
interrupt.

**Acceptance Criteria:**
- [x] The watch reads at its start, and again 15 seconds after the end of each read, not sooner. A read that takes long
  moves the next read; two reads never overlap.
- [x] A run that a later read gives, at any depth, is in the pipeline of that refresh.
- [x] The watch ends at the first refresh in which no run of the pipeline is queued or in progress, at any depth. A
  commit with no run ends the watch at its first refresh. A run that waits for an approval keeps the watch going.
- [x] The other runs on this SHA do not keep the watch going.
- [x] Outside a terminal, the watch writes nothing to the output until it ends. It then writes the pipeline of its last
  refresh once, as `text.Write` writes it at the time of that read, and gives that pipeline to its caller.
- [x] A refresh that cannot reach GitHub (an error of the connection, a timeout, an answer 5xx, or any error not in the
  next criterion) writes one line to the standard error at once. The line names the time of the refresh and the error,
  holds no control character, and says that the next refresh tries again in 15 seconds. The next read is 15 seconds
  later, and the pipeline of the last refresh that read it stays the pipeline of the watch.
- [x] An answer of GitHub that the next refresh would get again ends the watch with its error: a 401
  (`ErrTokenRefused`), a 403 that is not a rate limit (`ErrForbidden`), a 404 (`ErrNotFound`), and a rate limit
  (`*RateLimitRefusal`), whose message tells when the limit resets. Outside a terminal, the watch then writes the
  pipeline of the last refresh that read it, if one did.
- [x] An interrupt (the end of the context) during a read or during a wait ends the watch at once. Outside a terminal,
  the watch then writes the pipeline of the last refresh that read it, if one did, and gives an error that says that the
  watch stopped before the pipeline ended.
- [x] Each test runs in `testing/synctest` with a read that does no network I/O, so no test waits 15 real seconds.

**Affected Files/Modules:**
- `internal/cli/watch/watch.go` — new: the watch, its refreshes, its end and its output outside a terminal.
- `internal/cli/watch/watch_test.go` — new: `TestWatch`, with the fake read, the pipelines and the helpers that the
  later groups of this umbrella use.
- `internal/cli/text/refresh_error.go` — new: the line of a refresh that cannot reach GitHub.
- `internal/cli/text/refresh_error_test.go` — new.

**Patterns to Follow:**
- `internal/schedule/loop.go:31-40`
- `internal/schedule/loop_test.go:17-100` — the tests run in `testing/synctest`, as this task's tests do.
- `internal/pipeline/pipeline.go:69-97`
- `internal/cli/text/text.go:15-39`
- `internal/cli/text/text.go:157-163`
- `internal/cli/text/text_test.go:22-47`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/schedule/loop.go:31-40` is a loop that waits on `time.After` and ends with its
context, tested in `testing/synctest`; a loop that ends on what it read, and that tells an error to retry from one
that ends it, is a variation that it does not have.

**Blast radius:** low — reads through the function that its caller gives, and writes text.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 3: Replace the output of the refresh before in a terminal

**Behavior:** When the output of the watch is a terminal, each refresh is drawn on the alternate screen of the terminal
in place of the refresh before. When the watch ends, for any reason, it leaves the alternate screen and writes the
pipeline of its last refresh once on the normal screen, so that the pipeline stays in the scrollback. A refresh that
cannot reach GitHub keeps the last pipeline on the screen, with the line of the error under it. The read loop of
Task 2 stays as it is: this task adds the output in a terminal beside the output outside one.

**Acceptance Criteria:**
- [x] The output is a terminal when the writer of the output is a file that a terminal holds, or when `GH_FORCE_TTY`
  is set, as for other gh commands. A file that a terminal does not hold, and any other writer, is not a terminal.
- [x] In a terminal, the watch writes each refresh on the alternate screen, from its top left, and erases what the
  refresh before left below it.
- [x] In a terminal, a refresh that cannot reach GitHub keeps the pipeline of the last refresh that read it on the
  screen, with the line of `text.WriteRefreshError` under it. The next refresh that reads replaces both. Nothing goes to
  the standard error for it.
- [x] When the watch ends at a refresh with no run queued or in progress, at an answer that ends it, or at an
  interrupt during a read or a wait, it leaves the alternate screen, then writes the pipeline of the last refresh that
  read it once on the normal screen, if one did.
- [x] A watch whose first read fails with an answer that ends it leaves the alternate screen and writes no pipeline.
- [x] Each test runs in `testing/synctest` with a read that does no network I/O; the tests of a terminal make the
  watch with `watch.InTerminal` and set no environment variable.

**Affected Files/Modules:**
- `internal/cli/watch/watch.go` — the constructors `InTerminal` and `OutsideTerminal`, one for each output.
- `internal/cli/watch/terminal_output.go` — new: the output in a terminal.
- `internal/cli/watch/outside_terminal_output.go` — new: the output outside a terminal.
- `internal/cli/watch/watch_test.go` — a group of `TestWatch` for the output in a terminal.
- The choice of the output from the writer is `newWatch` in `internal/cli/root.go`, which Task 4 adds, so that the
  watch reads no process environment.

**Patterns to Follow:**
- `task:2`
- `internal/schedule/loop_test.go:17-100` — the tests run in `testing/synctest`, as this task's tests do.
- `internal/cli/text/text_test.go:32-40`

**Testable:** Yes — the tests are written in this task. The branch of a file that a terminal holds, in `newWatch`,
has no test, because no test of the repo opens a terminal: check it by hand in a terminal, and accept its mutants
with that check.

**Certainty:** low — no code of the repo checks for a terminal or draws on its alternate screen.

**Blast radius:** low — text on the terminal of the person who runs the command; a fault leaves a terminal in the
alternate screen until the person resets it.

**Verification:** `mise exec -- task test:unit` passes, and `go run ./cmd/gh-pipeline -R cli/cli trunk --watch` in a
terminal draws each refresh in place of the one before and leaves the last pipeline in the scrollback, also after
Ctrl-C.

**Depends on:** Task 2

### Task 4: Follow the commit of a ref with gh pipeline --watch

**Behavior:** `gh pipeline --watch [ref]` reads the commit of the ref once, as without `--watch`, then hands the
reads of its pipeline to the watch, which makes them again at each refresh. The command without `--watch` makes the
same reads once, through the same function, and prints what it prints today.

**Acceptance Criteria:**
- [x] `gh pipeline --help` lists `--watch`, with a use that says that it shows the pipeline again every 15 seconds
  until no run of it is queued or in progress.
- [x] `gh pipeline --watch [ref]` reads the commit once, as without `--watch` (a ref, the newest commit of the default
  branch with `-R` or `GH_REPO` and no ref, or `HEAD`), and gives the watch one function that makes, at each refresh,
  the reads of the command after the commit: the runs, their jobs, the workflow files of the `workflow_run` runs, and
  with no run the newer commit of the push.
- [x] The command without `--watch` makes those reads once through the same function, and its output, its requests
  and its exit status are the same as before (the tests of the groups runs, no runs and other runs hold).
- [x] With `--watch`, a commit whose runs have all completed prints, outside a terminal, the same pipeline as without
  `--watch`, once, and exits with 0.
- [x] With `--watch`, a ref that names no commit, a repository that the token cannot read, or a commit at `HEAD` that is
  not on GitHub gives its message and exits with 1, as without `--watch`, before any refresh.
- [x] With `--watch`, a 404 on the runs at the first refresh prints the message of a repository that the token cannot
  read to the standard error, nothing to the standard output, and exits with 1.
- [x] An interrupt ends the command with exit status 1 and the message of the watch.
- [x] No test of `internal/cli` waits for a refresh: each `--watch` test answers runs that all completed more than one
  minute before the clock of the test, and none answers a commit with no run, a run not completed, or an error that
  the watch tries again.

**Affected Files/Modules:**
- `internal/cli/root.go` — the flag `--watch`, the function of the reads after the commit, and the watch.
- `internal/cli/root_test.go` — a group `watch` of `TestRun`.
- `internal/cli/testdata/` — a fixture of runs that all completed, if the group needs one beside
  `runs_of_a_chain.json`.

**Patterns to Follow:**
- `internal/cli/root.go:98-102`
- `internal/cli/root.go:118-174`
- `internal/cli/root.go:176-234`
- `internal/cli/root_test.go:127-148`
- `internal/cli/root_test.go:633-692`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/cli/root.go:98-102` is a bool flag and `root.go:176-234` an action that builds a
long-running part from the flags, runs it with the context, and returns its error.

**Blast radius:** low — the reads and the output of the command without `--watch` stay the same; the new flag only
reads.

**Verification:** `mise exec -- task test:unit` passes, and `go run ./cmd/gh-pipeline -R cli/cli trunk --watch` follows
a commit of cli/cli.

**Depends on:** Task 1, Task 3

### Task 5: Document gh pipeline --watch in docs/cli.md

**Behavior:** `docs/cli.md` tells how `gh pipeline --watch` follows a commit: the refreshes, the output in a terminal
and outside one, a refresh that cannot reach GitHub, the answers and the interrupt that end it, its end and its exit
status, and the calls that each refresh costs.

**Acceptance Criteria:**
- [x] A section "Watch a Commit" after "Other Runs on This SHA" gives the usage, and tells that the watch reads the
  commit once, then reads the pipeline at its start and 15 seconds after the end of each read.
- [x] It tells the output in a terminal (each refresh on the alternate screen in place of the one before, the last
  pipeline on the normal screen at the end, `GH_FORCE_TTY`) and outside a terminal (the last pipeline once, at the end).
- [x] It tells what a refresh that cannot reach GitHub shows in a terminal and outside one, which answers of GitHub end
  the watch, and what an interrupt does, with the exit status of each.
- [x] It tells that the watch ends at the first refresh in which no run of the pipeline is queued or in progress, that
  the other runs on this SHA do not count, and that a watch that ends exits with 0.
- [x] It tells that each read of the CLI that repeats asks with the ETag of the answer before, so a refresh costs one
  call of the rate limit for each answer that changed, with the numbers for a commit with a run in progress and for a
  deploy that waits for an approval.
- [x] Each statement matches the code and the tests of Tasks 1 to 4.

**Affected Files/Modules:**
- `docs/cli.md` — the section "Watch a Commit".

**Patterns to Follow:**
- `docs/cli.md:16-72`
- `docs/cli.md:193-222`

**Testable:** No — documentation.

**Certainty:** high — `docs/cli.md:193-222` is a section of the same page about one behaviour of the command, with an
example and its rules as bullets.

**Blast radius:** low — documentation.

**Verification:** Read the section against the tests of Tasks 1 to 4.

**Depends on:** Task 4

## Summary

- 5 tasks. Task 1 comes first because the watch repeats every read of the command, and its cost holds only once each
  repeated read asks with the ETag of the answer before. Tasks 2 and 3 build the watch on a read that does no network
  I/O, so their tests move the fake clock of `testing/synctest`. Task 4 connects the watch to the command and keeps
  every CLI test at one refresh. Task 5 documents what Tasks 1 to 4 built.
- Story criteria covered: `--watch` shows the pipeline again every 15 seconds, in a terminal in place of the output
  before and outside a terminal once at the end (Tasks 2, 3, 4); a run that starts after the watch starts shows at the
  next refresh (Task 2), while the watch goes on; a refresh that cannot reach GitHub says so, and the next refresh tries
  again (Tasks 2, 3).
- Deferred: the end rules of the story (three refreshes in a row, one minute, 5 minutes for the first run), the result
  and its time at the end, and the exit status that follows the result. Until then, a deploy that GitHub creates after
  the last run in progress ended can come after the watch ended.
