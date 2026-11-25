## Contents
1. Task 1: Read the commit that a ref names from the REST API of a host
2. Task 2: Give a clear error for a repository the token cannot read, an unknown ref, or a rate limit
3. Task 3: Print the commit line of a ref with gh pipeline, through the gh session
4. Task 4: Select the repository with -R, and take HEAD of the local clone when no ref is given
5. Task 5: Describe gh pipeline <ref> in the docs

## Story Reference

From US-001, "List every run and job of a commit in the terminal", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-001`).

`gh pipeline [ref] [-R [HOST/]OWNER/REPO]` finds the commit that a ref names, in a repository on github.com or on a
GitHub Enterprise Server, with the host and the token of the `gh` session. It prints the commit line: the short SHA
and the subject of the commit. A ref that GitHub cannot resolve, a repository that the token cannot read, or a rate
limit gives a clear message on the standard error and a non-zero exit status.

Story acceptance criteria that this change covers:
- `gh pipeline <ref>` takes a full or short SHA, a branch or a tag. Without a ref, it uses `HEAD` of the local clone.
  `-R owner/repo` selects another repository.
- The first line shows the short SHA and the subject of the commit.
- An unknown ref, a repository that the user cannot read, or a rate limit gives a clear message and a non-zero exit
  status. The message for a rate limit tells when the limit resets.
- The command uses the host and the token of the `gh` session, so it works with GitHub Enterprise Server too.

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
- The command prints the commit line only. It does not read the runs or the jobs of the commit.
- A pull request as the input: `--pr` and the URL of a pull request.
- `--watch`, `--json`, `--jq` and `--template`.
- A token from anywhere other than the `gh` session, such as a GitHub App or a flag.
- Hosts of GitHub Enterprise Cloud with data residency (`*.ghe.com`). Every host other than github.com is a GitHub
  Enterprise Server.
- A cache of answers from GitHub.
- A script that records answers from a demo repository. The tests use answers in the form of the REST API, trimmed by
  hand.

**Deferred:**
- The runs and the jobs of the commit under the commit line, and the message for a commit that has no runs.

## Codebase Context

- `internal/cli/root.go:13-20` — `Run` runs the urfave/cli v3 command on `os.Args`. On an error, it prints the message
  in red with fatih/color, to the standard output, and returns 1. `cmd/gh-pipeline/main.go` passes the exit status
  of `Run` to `os.Exit`, with a context that ends on an interrupt.
- `internal/cli/root.go:22-42` — the root command has one subcommand, `version`, whose action writes to the writer of
  the root command. The root command has no action, no argument and no flag yet.
- `internal/cli/version/version.go:23-50` and `version_test.go:13-58` — the only code and tests. The tests are one
  umbrella test per type, with `t.Run` groups and testify `require`. Each test file starts with the `unit` build tag:
  `task test:unit` runs `gotestsum` with `-tags=unit -race`, and a test file without the tag never runs.
- `go.mod` has urfave/cli v3, fatih/color and testify. It has no go-gh and no go-github. `docs/design.md:158-159` and
  `docs/design.md:284-294` choose `google/go-github` for the REST API, with the HTTP client of `cli/go-gh`, which
  holds the host and the token of the `gh` session. The go-gh packages `pkg/repository` (a repository from
  `[HOST/]OWNER/REPO`, or from the local clone and `GH_REPO`), `pkg/api` (an HTTP client for a host) and `pkg/auth`
  (the token for a host) cover the session.
- `docs/design.md:23-34` gives the jobs of the packages: `internal/pipeline` builds the pipeline of a commit from
  plain values and has no I/O; `internal/github` calls the REST API, reads every page and handles rate limits;
  `internal/cli` holds the commands. Neither `internal/pipeline` nor `internal/github` exists yet.
- `docs/design.md:36-50` lists the REST endpoints. A commit by a full SHA, a short SHA, a branch or a tag is one
  endpoint: `GET /repos/{owner}/{repo}/commits/{ref}`. `GET /repos/{owner}/{repo}` gives the default branch, and tells
  a repository that the token cannot read apart from an unknown ref.
- No demo repository exists yet (`docs/proposal.md:133-137`), so no recorded answers exist. The tests serve answers
  in the form that the REST API documents, from `testdata`.
- `docs/proposal.md:51-53` shows the planned commit line: the short SHA of 7 characters, two spaces, the subject.
- `.github/workflows/ci.yml` builds the module, runs the unit tests and runs govulncheck on each push, so each new
  dependency must pass govulncheck.
- Words: `docs/proposal.md:34-46` defines commit, workflow, run, job and pipeline. The story adds ref, subject and the
  `gh` session.

## Tasks

### Task 1: Read the commit that a ref names from the REST API of a host

**Behavior:** A client for one repository on a host reads the commit that a ref names, and gives its full SHA and its
subject. For github.com it calls api.github.com; for any other host it calls the REST API of a GitHub Enterprise
Server on that host.

**Acceptance Criteria:**
- [x] A full SHA, a short SHA, a branch and a tag each give the commit that GitHub resolves them to, with its full SHA.
- [x] The subject of the commit is the first line of its message.
- [x] The short SHA of a commit is the first 7 characters of its SHA.
- [x] For the host github.com, the client calls api.github.com. For any other host, it calls the REST API path of a
  GitHub Enterprise Server on that host.
- [x] `go build ./...` and `task test:vulnerabilities` pass with go-github in `go.mod`.

**Affected Files/Modules:**
- `internal/pipeline/commit.go` — new: the commit, with its SHA, its subject and its short SHA.
- `internal/pipeline/commit_test.go` — new: the short SHA.
- `internal/github/client.go` — new: the client of one repository, its constructor from an HTTP client and a host,
  and the read of a commit.
- `internal/github/client_test.go` — new: the umbrella test of the client, against answers that the test serves.
- `internal/github/testdata/` — new: the answers of the commit endpoint, in the form of the REST API.
- `go.mod`, `go.sum` — add go-github.

**Patterns to Follow:**
- `internal/cli/version/version_test.go:1-58`
- `docs/design.md:36-50`

**Testable:** Yes — the tests are written in this task.

**Certainty:** low — it introduces go-github and the first client of a network API in this repository.

**Blast radius:** low — it only reads, and the client takes its HTTP client from the caller, with no token of its own.

**Verification:** `task test:unit` passes; `go build ./...` succeeds; `task test:vulnerabilities` passes.

**Depends on:** None

### Task 2: Give a clear error for a repository the token cannot read, an unknown ref, or a rate limit

**Behavior:** When GitHub refuses a read, the client gives an error whose message tells a person what went wrong:
the repository does not exist or the token cannot read it; the ref names no commit in the repository; or the token
used up a rate limit, and the limit resets at a given time.

**Acceptance Criteria:**
- [x] A repository that does not exist, or that the token cannot read, gives an error that names the repository and
  says both causes. It is not the error of an unknown ref.
- [x] A ref that GitHub cannot resolve gives an error that names the ref and the repository.
- [x] A refusal for the primary rate limit gives an error whose message tells the time when the limit resets, in the
  local time zone.
- [x] A refusal for the secondary rate limit gives the same kind of error, with the time after the wait that GitHub
  asks for.
- [x] Any other refusal gives the status code and the message of GitHub.

**Affected Files/Modules:**
- `internal/github/client.go` — the errors of the read of a commit.
- `internal/github/rate_limit_error.go` — new: the error of a rate limit, with the time when the limit resets.
- `internal/github/client_test.go` — the refusals of GitHub.
- `internal/github/testdata/` — the answers of the refusals.

**Patterns to Follow:**
- `task:1`
- `internal/cli/version/version_test.go:13-58`

**Testable:** Yes — the tests are written in this task.

**Certainty:** medium — task 1 gives the client and its tests; the refusals of GitHub (404, 422, and 403 or 429 with
the headers of a rate limit) are a variation that no read in task 1 meets.

**Blast radius:** low — it changes only the messages of failed reads.

**Verification:** `task test:unit` passes.

**Depends on:** Task 1

### Task 3: Print the commit line of a ref with gh pipeline, through the gh session

**Behavior:** `gh pipeline <ref>`, in a local clone of a repository, reads the commit with the host and the token
that `gh` holds for the host of that repository, and prints the commit line. A failure prints its message to the
standard error, and the exit status is 1.

**Acceptance Criteria:**
- [x] `gh pipeline <ref>` prints one line: the short SHA, two spaces, and the subject of the commit.
- [x] The repository is the repository of the local clone, or the one that `GH_REPO` names, in the way that other
  `gh` commands find it.
- [x] Each request carries the token that `gh` holds for the host of the repository, and goes only to that host.
- [x] When `gh` holds no token for the host, the command says to run `gh auth login` for that host, and the exit
  status is 1.
- [x] Each error of task 2 prints its message to the standard error, and the exit status is 1. Nothing goes to the
  standard output.
- [x] `gh pipeline version` prints the version as before.
- [x] `go build ./...` and `task test:vulnerabilities` pass with go-gh in `go.mod`.

**Affected Files/Modules:**
- `internal/cli/root.go` — the root command takes a ref and prints the commit line; `Run` prints a failure to the
  standard error.
- `internal/cli/session.go` — new: the HTTP client from the `gh` session for the host of a repository.
- `internal/cli/text/text.go` — new: writes the commit line.
- `internal/cli/text/text_test.go` — new: the commit line.
- `internal/cli/root_test.go` — new: the command against answers that the test serves.
- `cmd/gh-pipeline/main.go` — only if the inputs of `Run` change.
- `go.mod`, `go.sum` — add go-gh.

**Patterns to Follow:**
- `internal/cli/root.go:13-42`
- `internal/cli/version/version_test.go:13-58`
- `task:1`
- `task:2`

**Testable:** Yes — the tests are written in this task, through the command and through the writer of the commit
line.

**Certainty:** low — it introduces go-gh, and it is the first use of a credential in this repository.

**Blast radius:** high — it handles a credential: it takes the token of the `gh` session and sends it with each
request, so a wrong host sends a token to a host that did not issue it.

**Verification:** `task test:unit` passes; `task test:vulnerabilities` passes; manual check: `task cli -- main` in
this clone prints the commit line of the newest commit of `main`.

**Depends on:** Task 2

### Task 4: Select the repository with -R, and take HEAD of the local clone when no ref is given

**Behavior:** `-R [HOST/]OWNER/REPO` (long form `--repo`) selects a repository other than that of the local clone,
also on a GitHub Enterprise Server. Without a ref, the command uses the commit at `HEAD` of the local clone. With
`-R` and no ref, it uses the newest commit of the default branch of the selected repository, because `HEAD` of the
local clone is a commit of another repository.

**Acceptance Criteria:**
- [x] `-R OWNER/REPO` reads the commit from that repository, on the host of the `gh` session.
- [x] `-R HOST/OWNER/REPO` reads the commit from that repository on that host, with the token that `gh` holds for
  that host.
- [x] Without a ref and without `-R`, the command prints the commit line of the commit at `HEAD` of the local clone.
- [x] Without a ref and with `-R`, the command prints the commit line of the newest commit of the default branch of
  that repository.
- [x] Outside a local clone, and without `-R` or `GH_REPO`, the command says to run it in a clone or to give `-R`,
  and the exit status is 1.
- [x] Without a ref and without `-R`, a commit at `HEAD` that GitHub does not have gives a message that the commit
  at `HEAD`, by its short SHA, is not on GitHub, and asks to push it. The exit status is 1.

**Affected Files/Modules:**
- `internal/cli/root.go` — the `-R` flag, the optional ref, and the choice of repository and ref.
- `internal/cli/root_test.go` — the choice of repository and ref, with a local clone in a temporary folder.
- `internal/github/client.go` — the default branch of the repository.
- `internal/github/client_test.go` — the default branch.

**Patterns to Follow:**
- `internal/cli/root.go:22-42`
- `task:3`

**Testable:** Yes — the tests are written in this task, through the command.

**Certainty:** medium — `internal/cli/root.go:22-42` gives the commands; a flag, an optional argument and a call to
git are a variation that no command here has.

**Blast radius:** low — the session of task 3 keeps each token to its own host, whatever repository `-R` selects.

**Verification:** `task test:unit` passes; manual check: `task cli -- -R cli/cli` prints the commit line of the
newest commit of the default branch of cli/cli.

**Depends on:** Task 3

### Task 5: Describe gh pipeline <ref> in the docs

**Behavior:** `docs/cli.md` tells how to give a ref and a repository to `gh pipeline`, and what it prints. The README
layout lists the new packages.

**Acceptance Criteria:**
- [x] `docs/cli.md` shows `gh pipeline [ref] [-R [HOST/]OWNER/REPO]`, the forms of a ref, the choice when no ref is
  given, and the commit line.
- [x] `docs/cli.md` says that the command uses the host and the token of the `gh` session, and works with GitHub
  Enterprise Server.
- [x] The layout table of `README.md` lists `internal/pipeline`, `internal/github` and `internal/cli/text`, each with
  its job.

**Affected Files/Modules:**
- `docs/cli.md` — a section for `gh pipeline <ref>`.
- `README.md` — three rows in the layout table.

**Patterns to Follow:**
- `docs/cli.md:16-27`
- `README.md:42-52`

**Testable:** No — documentation only.

**Certainty:** high — `docs/cli.md:16-27` and `README.md:42-52` give the form of a section and of a layout row.

**Blast radius:** low — documentation only.

**Verification:** manual check: each command in the new section runs as the section says.

**Depends on:** Task 4

## Summary

- 5 tasks.
- Order: the read of a commit first (task 1), because each later task calls it; then the refusals of that read
  (task 2), so that the command of task 3 has clear errors from its first version; then the command with the
  session (task 3); then the choice of repository and ref (task 4); then the docs (task 5).
- Story acceptance criteria covered: the forms of a ref, `HEAD` and `-R` (tasks 1 and 4); the first line (task 3);
  the unknown ref, the repository the user cannot read and the rate limit (tasks 2 and 3); the host and the token of
  the `gh` session and GitHub Enterprise Server (tasks 1 and 3).
- Not covered here: the runs, the jobs and the message for a commit with no runs.
- Assessments: tasks 1 and 3 are low certainty, because each adds a dependency that is new to this repository.
  Task 3 is high blast radius, because it handles the token of the `gh` session.
