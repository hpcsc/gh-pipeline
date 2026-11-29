## Contents
1. Task 1: Give the address of each job of a run from the address of the run
2. Task 2: Write the pipeline of a commit as one JSON document
3. Task 3: End a watch with the JSON document of its last refresh
4. Task 4: Print the JSON document with --json, also at the end of --watch
5. Task 5: Document every field of the JSON document

## Story Reference

From US-004, "Get the pipeline as JSON", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-004`). Goals G1 (one
command shows the full pipeline of a commit) and G2 (each link between runs shows the rule that found it).

As a workflow maintainer, I want the pipeline as JSON, so that a script can read it. For example, a script can wait
for a deploy.

Story acceptance criteria that this change covers:
- `--json` prints one JSON document with the commit, its runs, their jobs and the links. It prints nothing else to the
  standard output. The runs that the commit did not start are in a separate list.
- Each run has its ID, workflow name, file path, event, status, conclusion, attempt, URL, and times of creation, start
  and end. A run with an upstream run has the ID of that run. It also has the rule that found the link: `derived`,
  `earlier attempt` or `exact`.
- Each job has its ID, name, YAML key, matrix values, environment, status, conclusion, URL, and times of creation,
  start and end.
- `docs/cli.md` lists every field. A field keeps its name for the life of a major version.
- `--json` together with `--watch` prints one JSON document when the pipeline ends, and nothing before it. The exit
  status is the same as for `--watch` alone.

The rule `exact` comes from a link that the run name names. The document gives that word for each such link that the
command finds. See Boundaries.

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
- `--jq`, `--template` and `--pr`. A choice of fields on the command line, as `gh run view --json <fields>` takes.
- The text output of `gh pipeline` and of `gh pipeline --watch` stays as it is, also in a terminal.
- The pages of the board show what they show now. Only the rule of the address of a job moves to `pipeline.Run`.
- The document holds only the fields that the story names, and the newer commit of the push of a commit with no run.
  It has no login of the person who started a run, no field for the mark `upstream run not found`, no result of the
  pipeline and no time from the first queued run, no line `Live after`, no wait or run time, no `needs` of a job, and no
  version of its own form.
- `--watch --json` writes no document at a refresh, and none when the watch stops at an interrupt or at an answer of
  GitHub that ends it.
- The document reads nothing from GitHub that the text output does not read. No new call.

**Deferred:**
- The rule `exact`: the document gives it only to a link that the command finds from the run name. While the command
  does not read the run name, no run has the rule `exact`.

## Codebase Context

- `internal/pipeline/pipeline.go` — `Pipeline` holds `Commit`, `Runs` (the runs of the commit as a tree: each
  `workflow_run` run is in the `Downstream` of its upstream run), `OtherRuns` (the runs of the events that GitHub runs
  on the newest commit of the default branch, also as a tree) and `PushedWith` (the newer commit of the push of a
  commit with no run). `RunsAtEveryDepth` (`:55-67`) walks `Runs` only, and sorts by `Run.CompareCreation`.
  `New` and `upstreamRun` derive the links; this change does not change that file.
- `internal/pipeline/run.go` — `Run` has `ID`, `WorkflowName`, `WorkflowPath`, `Event`, `Actor`, `Status`,
  `Conclusion`, `Attempt`, `URL`, `CreatedAt`, `StartedAt`, `EndedAt`, `Jobs`, `Rule` and `Downstream`. `Rule` is
  `EndedLast` ("ended last") or `EarlierAttempt` ("earlier attempt"), and empty for a run with no upstream run. A run
  holds no ID of its upstream run: the tree gives it. `internal/github/client.go:714-736` sets `EndedAt` only for a
  completed run, from the time when GitHub last updated it.
- `internal/pipeline/job.go` — `Job` has `ID`, `Name`, `Status`, `Conclusion`, `CreatedAt`, `StartedAt`, `EndedAt`,
  `YAMLJob` (a pointer, nil when the command found no job of the workflow file; its `Key` is the YAML key),
  `MatrixValues` and `Environment` (both strings, empty when the command found none). `Job` has no address.
- `internal/server/commits_view.go:504-507` — the board makes the address of a job from the address of its run,
  `/job/` and the ID of the job; `internal/server/commits_view_test.go:1412-1436` checks it.
- `internal/cli/text/text.go` — `Write` (`:17-42`) writes the commit line, the runs, the newer commit of the push, the
  line `Live after` and the other runs, into one string, and writes it with one call. `runLines` (`:48-55`) walks the
  tree. `withoutControlCharacters` (`:187-194`) drops each control character from a name, so that a workflow file
  cannot move the cursor or write to the terminal.
- `internal/cli/watch/` — `Watch` reads through the function that its caller gives, and writes each refresh through an
  `output`: `terminalOutput` and `outsideTerminalOutput` (`outside_terminal_output.go`, the whole file). `end` writes
  the pipeline of the last refresh and the result line; `stop` writes the pipeline of the last refresh, when one read
  it. `Run` gives its caller the pipeline of the last refresh. `TestWatch` (`watch_test.go`) runs each case in
  `testing/synctest` with a fake read; the group `output outside a terminal` is at `:253-318`.
- `internal/cli/root.go` — the `--watch` flag (`:58-61`); `printPipeline` (`:129-179`) reads the commit, then the
  pipeline, and runs the watch or writes the text; after the watch, it returns `errFailedOrCancelled` for the result
  failure or cancelled, which gives the exit status 1. `newWatch` (`:181-187`) picks the terminal output from
  `GH_FORCE_TTY` and the standard output.
- `internal/cli/root_test.go` — `TestRun`. The group `runs` (`:100-125`) serves `testdata/runs.json` with
  `answerRuns`: CI, Deploy at attempt 2 under CI, Notify under Deploy with the rule earlier attempt, CodeQL, and the
  manual run Release; `testdata/workflows/deploy.yml` and `notify.yml` give the YAML keys of their jobs. The group
  `other runs` (`:640-686`) serves an `issue_comment` run. The group `no runs` (`:570-638`) serves a commit of a push
  with a newer commit. The group `watch` (`:1010-1255`) serves runs that ended in 2026-11, so each watch ends at its
  first refresh; `interruptAtWrite` (`:2116-2124`) cancels the context of the command at its first write to the
  standard error.
- `docs/cli.md` — "The Pipeline of a Commit" (`:16`), its sections "The Upstream Run" (`:161`), "Other Runs on This
  SHA" (`:284`) and "Watch a Commit" (`:315-446`), then "Build" (`:447`).
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: the document is the JSON form of the pipeline that `--json` prints; an object is the JSON value of the commit,
  a run, the link of a run or a job; the rule is the word for what linked a run to its upstream run.

## Tasks

### Task 1: Give the address of each job of a run from the address of the run

**Behavior:** A run gives the address on GitHub of each of its jobs: the address of the run, `/job/` and the ID of the
job. The commits view of the board links its job boxes and job icons through that rule, with no change to what a page
shows.

**Acceptance Criteria:**
- [x] The address of a job of a run is the address of the run, `/job/` and the ID of the job, also for a run at an
  attempt above 1 and for a run on a GitHub Enterprise Server host.
- [x] The commits view of the board has no rule of its own for the address of a job, and each job box and each job
  icon of the graph links to the same address as before.
- [x] The test of the commits view at `internal/server/commits_view_test.go:1412-1436` passes with no change.

**Affected Files/Modules:**
- `internal/pipeline/run.go` — the address of a job of a run. Put the method at the end of the file, after
  `UpstreamNotFound`, apart from the `Rule` constants and the fields of `Run`.
- `internal/pipeline/run_test.go` — a group of `TestRun` for the address of a job.
- `internal/server/commits_view.go` — the job boxes and icons of the graph use the address of the run.

**Patterns to Follow:**
- `internal/server/commits_view.go:504-507`
- `internal/server/commits_view_test.go:1412-1436`
- `internal/pipeline/run.go:74-76`
- `internal/pipeline/run_test.go:121-147`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/server/commits_view.go:504-507` holds the rule, and
`internal/server/commits_view_test.go:1412-1436` checks the addresses that it gives.

**Blast radius:** low — a pure value; the page of the board keeps the same links.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** None

### Task 2: Write the pipeline of a commit as one JSON document

**Behavior:** A writer gives the pipeline of a commit as one JSON document: the commit, the runs of the commit, the
other runs on the SHA in a separate list, the jobs of each run, and the link of each run to its upstream run with the
rule that found it. A script can find a run with one filter over a list, with no walk of a tree.

**Acceptance Criteria:**
- [ ] The document is one JSON object with the keys `commit`, `pushedWith`, `runs` and `otherRuns`. `commit` has `sha`
  (the full SHA) and `subject`. `pushedWith` has the same two keys for the newer commit of the push of a commit with no
  run, and is null for any other commit.
- [ ] `runs` holds each run of the commit at every depth of its tree, and `otherRuns` each other run on the SHA at every
  depth of its tree. Each list is in the order in which GitHub created the runs, and is an empty list when it holds no
  run. A `workflow_run` run under an other run is in `otherRuns`.
- [ ] Each run object has the keys `id`, `workflowName`, `workflowPath`, `event`, `status`, `conclusion`, `attempt`,
  `url`, `createdAt`, `startedAt`, `endedAt`, `upstream` and `jobs`, with the values that GitHub gives. `conclusion` is
  null for a run that has not completed, and `endedAt` is null for a run that has not completed.
- [ ] A run under another run has `upstream` with `runId`, the ID of the run that it is under, and `rule`. The rule is
  `derived` for `pipeline.EndedLast` and `earlier attempt` for `pipeline.EarlierAttempt`. When `internal/pipeline` has
  a rule for a link that the run name names (planned as `pipeline.NamedInRunName`), its word is `exact`. A run with no upstream run, also a `workflow_run` run
  whose upstream run the command did not find, has `upstream` null.
- [ ] A run that an earlier attempt of its upstream run started has `upstream` with the ID of that upstream run and the
  rule `earlier attempt`.
- [ ] Each job object, in the order in which GitHub lists the jobs of the run, has the keys `id`, `name`, `yamlKey`,
  `matrixValues`, `environment`, `status`, `conclusion`, `url`, `createdAt`, `startedAt` and `endedAt`. `url` is the
  address that the run gives for the job (Task 1). `yamlKey`, `matrixValues` and `environment` are null when the
  command found none, also for a job of a run with no workflow file. `conclusion` is null for a job that has not
  completed.
- [ ] Each time is a string in RFC 3339 form in UTC, for example `2026-11-20T09:14:10Z`, and a time that GitHub does not
  give is null. No value is an empty string or a zero time in place of null.
- [ ] A name or a subject keeps the characters `<`, `>` and `&`. Each control character of a name or a subject, also
  DEL and the range of C1, is written as a `\u` escape, so that the document cannot move the cursor or write to a
  terminal that shows it, and a script that decodes it gets the text that GitHub gives.
- [ ] The document is indented with two spaces, in the same form for a terminal and for a pipe. The writer writes the
  document and a newline with one call, and a writer that fails gives its error.

**Affected Files/Modules:**
- `internal/cli/document/document.go` — new: the document and its objects, and the function that writes it.
- `internal/cli/document/document_test.go` — new: `TestWrite`, with groups by part of the document (commit, runs,
  upstream, other runs, jobs, times, text of names, writer). Each test compares the whole document.

**Patterns to Follow:**
- `internal/cli/text/text.go:17-55`
- `internal/pipeline/pipeline.go:55-67`
- `internal/cli/text/text.go:187-194`
- `internal/cli/text/text_test.go:17-47`
- `internal/github/manifest.go:67-70`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/text/text.go:17-55` walks the same tree of runs, other runs and newer commit,
and `internal/pipeline/pipeline.go:55-67` gives the order; the variation is a document that a reader outside the
repository decodes: the ID of the upstream run from the tree, null for each value that GitHub does not give, and the
escapes of control characters.

**Blast radius:** high — the keys and the words of the rule become a contract that scripts outside the repository read,
and `docs/cli.md` promises each key for the life of a major version.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: End a watch with the JSON document of its last refresh

**Behavior:** A watch whose caller asks for the JSON document writes nothing to its output while the pipeline runs.
When the pipeline ends, it writes the document of the last refresh once, with no result line. A refresh that cannot
reach GitHub still writes its line to the error output at once.

**Acceptance Criteria:**
- [ ] With the JSON output, the watch writes nothing to its output before the pipeline ends. At its end, it writes the
  document of the pipeline of the last refresh once, and no result line.
- [ ] A watch that ends with no run of the commit, after 5 minutes or for a commit that came in one push with a newer
  commit, writes the document of its last refresh: with `pushedWith` for the newer commit, else with no run.
- [ ] A refresh that cannot reach GitHub writes its line to the error output at once, and nothing to the output.
- [ ] A watch that stops at an interrupt or at an answer of GitHub that ends it writes no document, also when a refresh
  read the pipeline before, and gives the same error as a watch outside a terminal.
- [ ] The JSON output writes no control sequence of a terminal.
- [ ] The watch gives its caller the pipeline of its last refresh, as it does for the other outputs.
- [ ] A writer that fails at the end gives its error.
- [ ] The tests of the terminal output and of the output outside a terminal pass with no change.

**Affected Files/Modules:**
- `internal/cli/watch/watch.go` — the constructor of a watch with the JSON output.
- `internal/cli/watch/json_output.go` — new: the JSON output of a watch.
- `internal/cli/watch/watch_test.go` — a group of `TestWatch` for the JSON output, in `testing/synctest`.

**Patterns to Follow:**
- `internal/cli/watch/outside_terminal_output.go:1-34`
- `internal/cli/watch/watch.go:35-41`
- `internal/cli/watch/watch_test.go:253-318`
- `internal/cli/watch/watch_test.go:639-720`
- `task:2`

**Testable:** Yes — the tests are written in this task. They run in `testing/synctest` with the fake read of
`watch_test.go`, as the other groups of `TestWatch` do, so no test waits on the real clock.

**Certainty:** high — `internal/cli/watch/outside_terminal_output.go:1-34` is an output that writes nothing until the
end and its refresh errors to the error output, and `internal/cli/watch/watch_test.go:253-318` tests it.

**Blast radius:** low — output of the watch on the standard output and the standard error; the watch reads as before.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Print the JSON document with --json, also at the end of --watch

**Behavior:** `gh pipeline --json` prints the document of the pipeline and nothing else to the standard output.
`gh pipeline --watch --json` prints one document when the pipeline ends, and nothing before it, in a terminal too. Its
exit status is the same as for `--watch` alone.

**Acceptance Criteria:**
- [ ] `--help` lists `--json`, with a usage that says it prints the pipeline as one JSON document, and with `--watch`
  prints it once when the pipeline ends.
- [ ] `gh pipeline --json main` with the runs of `testdata/runs.json` prints the whole document of that pipeline (the
  test compares all of it), nothing to the standard error, and exits with 0. The document links Deploy to CI with the
  rule `derived`, and Notify to Deploy with the rule `earlier attempt`, and gives the YAML keys of the jobs of Deploy
  and Notify from their workflow files.
- [ ] An `issue_comment` run is in `otherRuns` and not in `runs`.
- [ ] A commit with no run and a newer commit of its push prints the document with `pushedWith`, and exits with 0.
- [ ] A rate limit while the command reads the runs prints nothing to the standard output, the message of the rate
  limit to the standard error, and exits with 1.
- [ ] `--watch --json` outside a terminal prints the document of the last refresh once, with no result line and nothing
  to the standard error. It exits with 1 for the pipeline of `testdata/runs_of_a_chain.json`, whose Deploy failed, and
  with 0 for the pipeline of `testdata/runs_that_passed.json`.
- [ ] `--watch --json` with `GH_FORCE_TTY` writes no control sequence of a terminal, and only the document.
- [ ] `--watch --json` with a refresh that cannot reach GitHub writes its line to the standard error and nothing to the
  standard output, and an interrupt in the wait after it ends the command with exit status 1.
- [ ] `--watch --json` for a commit with no run that came in one push with a newer commit prints the document with
  `pushedWith` at the first refresh, and exits with 0.
- [ ] The tests of the text output and of `--watch` without `--json` pass with no change.

**Affected Files/Modules:**
- `internal/cli/root.go` — the `--json` flag; `printPipeline` writes the document, or starts the watch with the JSON
  output.
- `internal/cli/root_test.go` — a group `json` of `TestRun`.

**Patterns to Follow:**
- `internal/cli/root.go:58-61`
- `internal/cli/root.go:129-187`
- `internal/cli/root_test.go:100-125`
- `internal/cli/root_test.go:1010-1255`
- `internal/cli/root_test.go:2116-2124`
- `task:3`

**Testable:** Yes — the tests are written in this task. They serve runs that ended in 2026-11, so each watch ends at its
first refresh; the test of a refresh that cannot reach GitHub uses `interruptAtWrite`.

**Certainty:** high — `internal/cli/root.go:58-61` and `:129-187` add `--watch` and choose its output, and
`internal/cli/root_test.go:1010-1255` tests the output and the exit status of each case through `cli.Run`.

**Blast radius:** low — a flag of the CLI that reads as the command without it; the keys are fixed in Task 2.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 3

### Task 5: Document every field of the JSON document

**Behavior:** `docs/cli.md` tells how to get the pipeline as JSON, lists every field of the document, and says that a
field keeps its name for the life of a major version.

**Acceptance Criteria:**
- [ ] The synopses of "The Pipeline of a Commit" and "Watch a Commit" show `[--json]`.
- [ ] A section of "The Pipeline of a Commit", after "Watch a Commit" and before "Build", tells what `--json` prints and
  shows an example document of a short pipeline, with a run under another run, with the keys and values that the tests
  of the document give.
- [ ] The section lists every field of the document, of the commit, of a run, of the upstream link and of a job: its
  name, its type, when it is null, and what it holds. Each key that `internal/cli/document/document.go` writes is in the
  list, and the list has no other key.
- [ ] The section lists each word of the rule with the rule that gives it: `derived` and `earlier attempt`, with the
  rules of "The Upstream Run". When the command finds links from the run name, the list has `exact` too, else the list
  does not name `exact`. It says that the text output shows the mark `derived` for both rules, and the document tells
  them apart.
- [ ] The section says that `endedAt` of a run is the time when GitHub last updated a completed run, because GitHub
  gives a run no end time, and that `url` of a job is the address of its run, `/job/` and its ID.
- [ ] The section says that a field keeps its name and its type for the life of a major version: a later release of
  the same major version can add a field, and does not rename or remove one.
- [ ] The section says that `--watch --json` prints one document when the pipeline ends and nothing before it, in a
  terminal too; that a refresh that cannot reach GitHub writes its line to the standard error; that a watch that stops
  prints no document; and that the exit status is that of `--watch`, as "The Result" lists it.
- [ ] No sentence of `docs/cli.md` says that the command has no JSON output, and `docs/design.md:190-209` agrees with
  the section.

**Affected Files/Modules:**
- `docs/cli.md` — the synopses, and the new section.

**Patterns to Follow:**
- `docs/cli.md:104-111`
- `docs/cli.md:380-410`
- `docs/cli.md:315-357`

**Testable:** No — a documentation change.

**Certainty:** high — `docs/cli.md:104-111` and `:380-410` list values and outcomes in tables, and `:315-357` tells a
flag with its example.

**Blast radius:** high — the section states the contract of the keys that scripts outside the repository read.

**Verification:** Manual check: each key that `internal/cli/document/document.go` writes is in the list of the
section, and the example document decodes with `jq .`.

**Depends on:** Task 4

## Summary

- 5 tasks. The address of a job comes first, because the document and the board both read it. The document comes
  next, because the watch and the flag write it. The watch output comes before the flag, so that the flag task changes
  `internal/cli/root.go` and `root_test.go` once, for both modes. The docs come last, from the keys that the code
  writes.
- Story criteria covered: all five. Criterion 1 by Tasks 2 and 4; criterion 2 by Task 2, with `exact` only for the
  links that the command finds from the run name (see Deferred); criterion 3 by Tasks 1 and 2; criterion 4 by Task 5;
  criterion 5 by Tasks 3 and 4.
