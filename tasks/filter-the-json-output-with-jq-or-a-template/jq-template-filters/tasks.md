## Contents
1. Task 1: Filter the JSON document with a jq expression or a Go template
2. Task 2: End a watch with the filtered text of its last refresh
3. Task 3: Print the filtered document with --jq or --template
4. Task 4: Document --jq and --template

## Story Reference

From US-016, "Filter the JSON output with jq or a template", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-016`). Goal G1: one command, or one page, shows the full pipeline of a commit.

As a workflow maintainer, I want to filter the JSON output in the command, so that a script needs no other tool.

Story acceptance criteria that this change covers:
- `--jq <expression>` applies a jq expression to the JSON output, and prints the result.
- `--template <template>` formats the JSON output with a Go template, with the same functions as other `gh`
  commands.
- `--jq` and `--template` need `--json`. The command says so when one of them comes alone.
- An expression or a template that is not valid gives a clear message and a non-zero exit status.
- Both options also work with `--watch --json`.

Other `gh` commands have the same two options, so a user of `gh` already knows them. The command uses the jq and
template packages of go-gh, the code of those options in `gh`.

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
- `--pr` and the selection of a pull request.
- The keys and the values of the document. `--jq` and `--template` read the document that `--json` prints, and add,
  rename or remove no key.
- A choice of fields on the command line, as `gh run view --json <fields>` takes. `--json` takes no value.
- Arguments of a jq expression, such as `--arg`, and an expression or a template read from a file.
- The text output of `gh pipeline`, and the output of `--watch` without `--json`.
- Color outside a terminal: `CLICOLOR_FORCE` is not read. A width in percent in `GH_FORCE_TTY`: a value that is not a
  whole number gives the width of the terminal.
- The control sequences that a filter writes on purpose, such as those of `color`, `hyperlink` or the color of a jq
  value in a terminal: the filter changes only the text of the values of the document.
- No new call of GitHub.

**Deferred:** none.

## Codebase Context

- `internal/cli/document/document.go` — `Write` (`:21-32`) encodes the document of a pipeline, indented with two spaces,
  with each control character of a value as a `\u` escape (`withControlCharactersEscaped`, `:168-178`), and writes it
  with a newline. The objects of the document are unexported types of the same file.
- `internal/cli/document/document_test.go` — `TestWrite`, groups by part of the document; `writtenDocument` (`:631`)
  and `closedPipe` (`:640`) are its helpers.
- `internal/cli/watch/watch.go` — `Watch` reads through the function of its caller and writes through an `output`
  (`:55-61`); `AsJSON` (`:76-78`) makes the watch whose output is `jsonOutput`.
- `internal/cli/watch/json_output.go` — writes nothing until the end, then `document.Write` of the last refresh
  (`:26-28`); a refresh that cannot reach GitHub writes its line to the error output (`:22-24`); a stop writes nothing.
- `internal/cli/watch/watch_test.go` — `TestWatch` runs each case in `testing/synctest` with the fake read
  (`fakeRead`, `:800`); the group `output as JSON` is at `:320-470`, and `startWatchAsJSON` at `:864-868`.
- `internal/cli/root.go` — the flags `--repo`, `--watch` and `--json` (`:52-67`); `printPipeline` (`:134-187`) finds the
  repository, reads the commit, then runs the watch or writes the document or the text; `newWatch` (`:189-199`)
  chooses the JSON output, or the terminal output from `GH_FORCE_TTY` and the writer.
- `internal/cli/root_test.go` — `TestRun`. The refusal table at `:963-1022`; the group `json` at `:1283-1609`, with
  `answerChain` (`:1358`, the chain of `testdata/runs_of_a_chain.json`, whose Deploy failed) and `answerPushedWith`
  (`:1370`); `useSession` (`:2545-2553`) clears the gh variables of the process.
- go-gh v2.17.0 — `pkg/jq` (`Evaluate`, `EvaluateFormatted`: parses and compiles the expression with gojq at each
  call, then reads the input), `pkg/template` (`New(w, width, colorEnabled)`, `Parse`, `Execute`, `Flush`; `Parse`
  fixes the time of `timeago`), `pkg/asciisanitizer` (`Sanitizer` with `JSON` on, the transform of the HTTP client of
  gh), `pkg/term` (`IsTerminal`, `IsColorDisabled`). None of `jq`, `template` and `asciisanitizer` is imported yet.
- `docs/cli.md` — "The Pipeline of a Commit" (synopsis `:19`), "Watch a Commit" (synopsis `:368`), "The Pipeline as
  JSON" (`:497-685`) with "Watch a Commit as JSON" (`:667-685`), then "Build" (`:686`).
- `docs/design.md:208` and `:226-227` already name `--jq` and `--template` as alternatives that use go-gh.
- Each test file starts with the `unit` build tag. Run the suite with `mise exec -- task test:unit`.
- Words: a filter is the jq expression or the Go template that the command applies to the document; the filtered text
  is what a filter writes from the document. The result is the result of the pipeline (the result line of the
  watch), never the text of a filter.

## Tasks

### Task 1: Filter the JSON document with a jq expression or a Go template

**Behavior:** A filter turns the document of a pipeline into the text that `gh pipeline` prints: the whole document
when it has no expression and no template, what a jq expression gives from the document, or the text of a Go template
over the document with the template functions of `gh`. An expression or a template that is not valid is refused when
the filter is made, before any write, so that the command can refuse it before it reads GitHub.

**Acceptance Criteria:**
- [x] A filter with no expression and no template writes the same bytes as `document.Write` for the same pipeline.
  The test compares the two outputs, not a literal document.
- [x] A jq filter writes what the jq package of go-gh gives from the document: a string, a number, a boolean or null
  at the top level is raw text on its own line, as `jq -r` writes it, and each other value is JSON on its own line.
  `.runs[] | select(.workflowName == "Deploy") | .conclusion` writes the conclusion of each Deploy run, and
  `.runs[0].id` writes the full ID of the run.
- [x] With a terminal, each JSON value of a jq filter is indented with two spaces, and colored when the terminal shows
  color. With no terminal, each JSON value is on one line with no color.
- [x] A template filter writes the text of the Go template over the document, with the functions that the template
  package of go-gh gives, as `gh` does: `tablerow`, `tablerender`, `timeago`, `timefmt`, `truncate`, `hyperlink`,
  `color`, `autocolor`, `join`, `pluck`, and the functions of sprig that go-gh adds. A table that `tablerow` starts and
  the template does not render is written at the end. `{{range .runs}}{{tablerow .workflowName .id}}{{end}}` writes the
  full ID of each run.
- [x] A template gets the width of the terminal, or 80 with no terminal, so `tablerow` and `truncate` fit that width.
  `autocolor` colors only when the terminal shows color.
- [x] `timeago` counts from the time of the write, also when the filter was made two hours before the write.
- [x] An expression that gojq cannot parse or compile, such as `.runs[` or `nosuch(1)`, is refused when the filter is
  made, with an error that starts `the jq expression of --jq is not valid: ` and holds the error of gojq. A template
  that does not parse, such as `{{.runs` or `{{nosuch}}`, is refused with an error that starts
  `the template of --template is not valid: ` and holds the error of the parse.
- [x] A valid expression that gives an error only on some documents, such as `.runs[0].jobs[]`, is not refused when
  the filter is made.
- [x] An expression or a template that fails on the document, such as `.runs.id` or `{{.runs.id}}`, writes nothing to
  the writer, and gives an error that starts `the jq expression of --jq failed on the document: ` or
  `the template of --template failed on the document: `, with the error of jq or of the template.
- [x] The expression and the template read the document with each control character of a value as caret text, as the
  HTTP client of `gh` gives the text of an API answer: a job whose environment holds ESC gives `^[` in its place, from
  `.runs[0].jobs[0].environment` and from a template that writes the environment.
- [x] A writer that fails gives its error.

**Affected Files/Modules:**
- `internal/cli/document/filter.go` — new: the filter, the terminal that it writes for, and the two functions that
  make a filter from an expression or a template.
- `internal/cli/document/filter_test.go` — new: `TestFilter`, with groups for no filter, jq, template, terminal, and
  the text of values.
- `go.mod` — `github.com/itchyny/gojq` as a direct require; the modules that the jq and template packages of go-gh
  bring in.
- `go.sum` — the sums of those modules (written by `go mod tidy`).

**Patterns to Follow:**
- `internal/cli/document/document.go:21-32`
- `internal/cli/document/document_test.go:17-60`
- `internal/cli/document/document_test.go:631-643`
- `internal/cli/session.go:19-33`
- `internal/cli/text/text_test.go:32-47`
- `internal/cli/watch/watch_test.go:351-363` — the test of `timeago` runs in `testing/synctest`, as `TestWatch`
  does: the filter waits on no network, so the fake clock moves the two hours with no real wait, and the design names
  no clock.

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — `internal/cli/document/document.go:21-32` encodes the document that the filter reads, and
`internal/cli/session.go:19-33` wraps a package of go-gh for the CLI; the variation is the jq and template packages of
go-gh, which no code of the repo uses: the check with gojq when the filter is made, a template parsed again at each
write, and the caret text of the sanitizer.

**Blast radius:** high — the filtered text is what scripts outside the repository read; a filter that fails with no
error, or a raw string written as JSON, lets a script act on wrong text.

**Verification:** `mise exec -- task test:unit` passes, and `mise exec -- go mod tidy` changes neither `go.mod` nor
`go.sum` after the task.

**Depends on:** None

### Task 2: End a watch with the filtered text of its last refresh

**Behavior:** A watch whose caller asks for the JSON document writes the document of its last refresh through the
filter that its caller gives, once, when the pipeline ends. With a filter that has no expression and no template, the
watch writes the whole document, as it does now.

**Acceptance Criteria:**
- [x] The watch with the JSON output takes a filter from its caller. With a filter that has no expression and no
  template, each test of the group `output as JSON` of `TestWatch` passes with only the change of the call.
- [x] With a jq filter, the watch writes nothing to its output before the pipeline ends, then the filtered text of the
  pipeline of the last refresh once, with no result line, and gives its caller that pipeline.
- [x] With a template filter, the watch writes the text of the template over the pipeline of the last refresh once,
  at the end.
- [x] A filter that fails on the document at the end gives its error to the caller of the watch, and the watch writes
  nothing to its output.
- [x] A watch with a filter that stops at an interrupt or at an answer of GitHub that ends it writes nothing to its
  output.
- [x] `internal/cli/root.go` gives the watch a filter with no expression and no template, so `gh pipeline --watch
  --json` prints the whole document as before, and the `--watch` tests of `TestRun` pass with no change.

**Affected Files/Modules:**
- `internal/cli/watch/watch.go` — the constructor of a watch with the JSON output takes the filter.
- `internal/cli/watch/json_output.go` — writes the pipeline of the last refresh through the filter.
- `internal/cli/watch/watch_test.go` — cases of the group `output as JSON` with a jq filter, a template filter and a
  filter that fails; `startWatchAsJSON` and the test of a writer that fails give a filter with no expression and no
  template.
- `internal/cli/root.go` — only the call of the constructor in `newWatch`.

**Patterns to Follow:**
- `internal/cli/watch/json_output.go:26-28`
- `internal/cli/watch/watch.go:76-78`
- `internal/cli/watch/watch_test.go:320-470` — each case runs in `testing/synctest` with `fakeRead`, so no test waits
  on the real clock.
- `internal/cli/watch/watch_test.go:864-868`
- `task:1`

**Testable:** Yes — the tests are written in this task.

**Certainty:** high — `internal/cli/watch/json_output.go:26-28` writes the document at the end of a watch, and
`internal/cli/watch/watch_test.go:320-470` tests that output in `testing/synctest`.

**Blast radius:** low — the watch passes the filter and its error through, as it passes the error of a writer at its
end now (`internal/cli/watch/watch_test.go:458-468`).

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 1

### Task 3: Print the filtered document with --jq or --template

**Behavior:** `gh pipeline --json --jq <expression>` prints what the jq expression gives from the document, and
`gh pipeline --json --template <template>` prints the text of the Go template over it. With `--watch`, the command
prints that text once, when the pipeline ends. Each flag needs `--json`, and the two do not go together. The command
checks the flags, the expression and the template before it reads GitHub.

**Acceptance Criteria:**
- [ ] `--help` lists `--jq` with the short name `-q` and `--template` with the short name `-t`, each with a usage that
  says that it filters or formats the JSON document and needs `--json`.
- [ ] `gh pipeline --json --jq '.runs[] | select(.workflowName == "Deploy") | .upstream.rule' main` with the runs of
  `testdata/runs.json` prints `derived` and a newline, nothing to the standard error, and exits with 0.
- [ ] `gh pipeline --json --template` with a template that writes the workflow name and the conclusion of each run,
  over the same runs, prints one line for each run, nothing to the standard error, and exits with 0.
- [ ] `--jq` with no `--json` prints `--jq filters the JSON document, so it needs --json` to the standard error,
  nothing to the standard output, exits with 1, and sends no request to GitHub. `--template` with no `--json` prints
  `--template formats the JSON document, so it needs --json` in the same way. Both hold with `--watch` too. With both
  flags and no `--json`, the command prints the message of `--jq`.
- [ ] `--jq` and `--template` together with `--json` print `give --jq or --template, not both`, exit with 1, and send
  no request to GitHub.
- [ ] An expression or a template that is not valid prints the message of the filter to the standard error, nothing to
  the standard output, exits with 1, and sends no request to GitHub, also with `--watch`.
- [ ] An expression that fails on the document, such as `.runs.id`, prints its message to the standard error, nothing
  to the standard output, and exits with 1.
- [ ] Outside a terminal, a JSON value of `--jq` is on one line with no color, and a template gets the width 80. With
  `GH_FORCE_TTY`, a JSON value is indented with two spaces and colored; with `NO_COLOR` set, or `CLICOLOR=0`, it has no
  color. With `GH_FORCE_TTY=30`, a template gets the width 30.
- [ ] One rule of `internal/cli` decides whether the standard output is a terminal, for the watch and for the filter,
  and the tests of the watch in a terminal pass with no change.
- [ ] `--watch --json --jq` outside a terminal prints the filtered text of the last refresh once, with no result line
  and nothing to the standard error. It exits with 1 for the pipeline of `testdata/runs_of_a_chain.json`, whose Deploy
  failed, and with 0 for the pipeline of `testdata/runs_that_passed.json`.
- [ ] `--watch --json --jq` with an expression that fails on the document prints its message to the standard error at
  the end, nothing to the standard output, and exits with 1.
- [ ] `--watch --json --template` prints the text of the template once, at the end.
- [ ] Each test of a filter compares the text of an expression or a template that names its fields, never a whole
  document, so a later field of the document changes none of them.
- [ ] `useSession` clears `NO_COLOR` and `CLICOLOR`, so a test sees only the color variables that it sets.
- [ ] The tests of `--json` with no filter, and of `--watch`, pass with no change.

**Affected Files/Modules:**
- `internal/cli/root.go` — the flags `--jq` and `--template`; at the top of `printPipeline`, the checks of the flags and
  the filter, made before the command finds the repository; the terminal of the standard output for the filter, from
  the same rule as the watch; the filter for `--json` alone and for the watch.
- `internal/cli/root_test.go` — a group `filter` at the end of the group `json` of `TestRun`, which reuses
  `answerChain` and `answerPushedWith`; `NO_COLOR` and `CLICOLOR` in the list of `useSession`.

**Patterns to Follow:**
- `internal/cli/root.go:59-66`
- `internal/cli/root.go:134-199`
- `internal/cli/root_test.go:963-1022`
- `internal/cli/root_test.go:1358-1378`
- `internal/cli/root_test.go:1380-1386`
- `internal/cli/root_test.go:1530-1580`
- `internal/cli/root_test.go:2545-2553`
- `task:2`

**Testable:** Yes — the tests are written in this task. The `--watch` tests serve runs that ended in 2026-11, so each
watch ends at its first refresh and no test waits. A test that must see no color variable unsets it with `t.Setenv`
and then `os.Unsetenv`.

**Certainty:** medium — `internal/cli/root.go:59-66` and `:183-199` add `--json` and choose the output of the watch
from `GH_FORCE_TTY` and the writer, and `internal/cli/root_test.go:963-1022` tests refusals through `cli.Run`; the
variation is a check of flags before the first read, and the width and the color of a terminal, which no code of the
repo decides.

**Blast radius:** high — the flags, their refusals and the exit status of a filter that fails are a contract that
scripts outside the repository read.

**Verification:** `mise exec -- task test:unit` passes.

**Depends on:** Task 2

### Task 4: Document --jq and --template

**Behavior:** `docs/cli.md` tells how to filter the document with a jq expression or a Go template, also with
`--watch`, and what the command prints when a filter is not valid or fails.

**Acceptance Criteria:**
- [ ] The synopses of "The Pipeline of a Commit" and "Watch a Commit" show `[--jq <expression> | --template
  <template>]` after `[--json]`.
- [ ] A section "Filter the Document", after "Watch a Commit as JSON" and before "Build", says that `--jq` (`-q`) and
  `--template` (`-t`) need `--json` and do not go together, with the message of each refusal, and shows an example of
  each flag with the text that it prints, from the tests of `gh pipeline --json --jq` and `--template`.
- [ ] The section says that the command uses the jq and template packages of go-gh, as `gh` does, so an expression or
  a template works as with `gh run list --json`. It lists the template functions, and links to the formatting help of
  `gh` (`gh help formatting`).
- [ ] The section says how the output looks: a string, a number, a boolean or null of a jq output is raw text; outside
  a terminal each JSON value is on one line with no color; in a terminal it is indented with two spaces and colored,
  unless `NO_COLOR` is set or `CLICOLOR` is 0; a template gets the width of the terminal, and 80 outside a terminal.
- [ ] The section says that the command checks the expression or the template before it reads GitHub, also with
  `--watch`, so a mistake costs no call and no wait; and that a filter that fails on the document prints its message to
  the standard error and nothing to the standard output, with the exit status 1.
- [ ] The section says that a filter reads each control character of a value as caret text, as the HTTP client of
  `gh` gives the text of the API, while `--json` with no filter keeps the `\u` escapes.
- [ ] The section says that a template reads each number of the document as a float, as in `gh`, so `{{.id}}` of a
  run prints in exponent form, and shows a form that prints the full ID.
- [ ] The section says that with `--watch --json`, the filter applies to the document of the last refresh, nothing
  is printed before it, a watch that stops prints nothing, and the exit status is that of `--watch`, or 1 when the
  filter fails.
- [ ] The two examples that pipe the document to `jq` ("The Pipeline as JSON" and "Watch a Commit as JSON") use `--jq`
  in its place.
- [ ] `docs/design.md:208` and `:226-227` agree with the section.

**Affected Files/Modules:**
- `docs/cli.md` — the synopses, the two examples, and the new section.

**Patterns to Follow:**
- `docs/cli.md:497-582`
- `docs/cli.md:653-685`
- `docs/cli.md:430-461`

**Testable:** No — a documentation change.

**Certainty:** high — `docs/cli.md:497-582` and `:667-685` tell a flag of the JSON output with its examples and its
rules, and `:430-461` lists outcomes with their exit status.

**Blast radius:** high — the section states the contract of the flags and of their output that scripts outside the
repository read.

**Verification:** Manual check: each flag, message and example of the section matches the tests of
`internal/cli/root_test.go` and `internal/cli/document/filter_test.go`, and the form of `{{.id}}` matches a run of the
template package.

**Depends on:** Task 3

## Summary

- 4 tasks. The filter comes first, because the watch and the flags both use it. The watch comes next, so that the task
  of the flags changes `internal/cli/root.go` and `root_test.go` for both modes at once; the watch task changes only
  the one call of its constructor there. The docs come last, from the messages and the output that the tests give.
- Story criteria covered: all five. Criterion 1 by Tasks 1 and 3; criterion 2 by Tasks 1 and 3; criterion 3 by Task 3;
  criterion 4 by Tasks 1 and 3; criterion 5 by Tasks 2 and 3. Task 4 documents all five.
