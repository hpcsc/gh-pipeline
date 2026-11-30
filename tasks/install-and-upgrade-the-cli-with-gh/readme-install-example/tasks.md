## Contents
1. Task 1: Show the gh install and an example of the output in the README

## Story Reference

From US-006, "Install and upgrade the CLI with gh", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-006`).
Goal G5: it is easy to install, with `gh extension install` for the CLI.

As a developer, I want to install the CLI with one `gh` command, so that I can use it with no manual download.

The README shows the commands that install the CLI with `gh`, upgrade it and print its version, the platforms that a
release serves, and an example of what `gh pipeline <ref>` prints. A check of the release config in the working tree
shows that the statements of the README about the install hold for the release that a tag builds.

Story acceptance criteria that this change covers:
- The README shows the install command and an example of the output.

Story acceptance criteria that the release config and the CI workflow already meet, and that this change checks as
far as a build in the working tree can show them:
- `gh extension install hpcsc/gh-pipeline` installs the CLI on macOS, Linux and Windows, on amd64 and arm64: a snapshot
  build gives one bare asset for each of the six platforms, with the name whose end `gh extension install` matches.
- `gh pipeline version` prints the tag of the release: the binary of a snapshot build prints the tag of the snapshot.
- A push of a version tag publishes a release when the tests pass: `goreleaser check` passes on the release config.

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
- A push of a tag or a branch, and a published release. No command of this change writes to GitHub.
- Any change to the release build, the CI workflow, the `version` command or the Go code: they stay as they are.
- A check of the release config on each push in CI, and a pin of the GoReleaser version that the release job runs.
- Any change to `docs/cli.md`. Its Install, Version and Release sections already tell the install, the upgrade, the
  version and the release.
- Any change to what `gh pipeline` prints. The example shows the output and changes none of it.
- Other ways to install: a package manager, an install script or `go install`.
- The board, the container image and `docs/server.md`.

**Deferred:**
- The checks that need a published release on GitHub: `gh extension install hpcsc/gh-pipeline` on each of the six
  platforms, `gh extension upgrade pipeline` from one release to a newer one, `gh pipeline version` of an installed
  release, and the release that the CI workflow publishes for a pushed tag. A person makes them after a push of a
  version tag; this change pushes nothing.

## Codebase Context

- `README.md:1-17` names the install inline (`:6-7`: "Install it with `gh extension install hpcsc/gh-pipeline`") and
  links to `docs/cli.md` for the install, the use, the build and the release. It has no Install heading, no upgrade
  command, no version command and no example of the output. The rest of the README is the board (`:9-13`), the
  documents (`:15-17`), Requirements, Test, Set Up the Hook and Layout.
- `docs/cli.md:3-14` is the Install section: a shell block of `gh extension install hpcsc/gh-pipeline`,
  `gh extension upgrade pipeline` and `gh pipeline version`, then the release asset for each platform and `--pin` for
  a prerelease or an older release.
- `docs/cli.md:16-46` is "The Pipeline of a Commit": the synopsis, then an example of `gh pipeline 3f2a1c9` with
  made-up data (`octo-org/payments`): the commit line, the runs with their jobs, waits and environments, runs under
  their upstream run, and the line `Live after`. The bullets after it (`:48` onward) tell what each line means.
- `docs/cli.md:769-803` are the Version and Release sections: a release build gets its tag through `-ldflags -X`, and
  a tag `v<major>.<minor>.<patch>` publishes the release after the job `test`.
- `.goreleaser.yaml:6-18` builds `./cmd/gh-pipeline` with `CGO_ENABLED=0` for linux, darwin and windows on amd64 and
  arm64, and sets `internal/cli/version.releaseTag` to the tag (`:18`). `:19-24` publishes each as a bare binary named
  `gh-pipeline-<os>-<arch>`, `.exe` on Windows, because `gh extension install` takes the asset whose name ends with
  `<os>-<arch>` and does not unpack an archive. `:25-33` builds the container image, `:34-35` writes `checksums.txt`,
  and `release.prerelease: auto` (`:44-49`) makes a tag with a prerelease part a prerelease.
- `.github/workflows/ci.yml:3-4` runs on every push, tags included; the job `release` (`:33-66`) runs only for
  `refs/tags/v*`, after the job `test`, with `goreleaser release --clean`.
- `internal/cli/root.go:133-141` is the command `version`, which prints `version.Current()`;
  `internal/cli/version/version.go` gives the tag of a release build first. `internal/cli/version/version_test.go` and
  the group `version` of `TestRun` (`internal/cli/root_test.go:2565-2572`) test it.
- Checked on main at bc6269a: `mise exec -- goreleaser check` passes. `mise exec -- goreleaser release --snapshot
  --clean --skip=docker,before`, in a detached worktree, built the six targets in 16 seconds and wrote a
  `checksums.txt` of six assets: `gh-pipeline-darwin-amd64`, `gh-pipeline-darwin-arm64`, `gh-pipeline-linux-amd64`,
  `gh-pipeline-linux-arm64`, `gh-pipeline-windows-amd64.exe` and `gh-pipeline-windows-arm64.exe`. `file` showed each
  binary as an executable of its system and architecture. The darwin-arm64 binary printed `v0.0.0` for `version` and
  `gh-pipeline version v0.0.0` for `--version`: GoReleaser gives a snapshot of a repository with no tag the tag
  `v0.0.0`.
- `mise.toml` pins GoReleaser 2.18.2. The docker CLI of this machine has no buildx, which the image of GoReleaser needs
  (`tasks/learnings.md`, "Docker on this machine has buildx only inside the colima VM"), so a snapshot build here skips
  the image with `--skip=docker`. `--skip=before` keeps `go mod tidy` from running in the worktree. `dist/` is in
  `.gitignore`.
- Run every Go and GoReleaser command through `mise exec` (`tasks/learnings.md`, "Run clerk and the test suite through
  mise exec"). The gh session of this machine cannot read `hpcsc/gh-pipeline`; a live run of the CLI uses `-R cli/cli`
  and an older commit of trunk with about 25 runs (`tasks/learnings.md`, "The gh session on this machine cannot read
  hpcsc/gh-pipeline").
- The audit of a diff with no Go code still needs one recorded audit round (`tasks/learnings.md`, "clerk audit accept
  --early needs one recorded audit round").
- Words: "release" is a GitHub release that a pushed tag publishes; "asset" is a file of a release; "the output" is the
  text that `gh pipeline <ref>` prints.

## Tasks

### Task 1: Show the gh install and an example of the output in the README

**Behavior:** Near its top, the README shows the commands that install the CLI with `gh`, upgrade it and print its
version, says which platforms a release serves, and shows an example of what `gh pipeline <ref>` prints, with a link
to the section of `docs/cli.md` that tells what each line means.

**Acceptance Criteria:**
- [ ] `README.md` shows the install command `gh extension install hpcsc/gh-pipeline` in a shell block, with
  `gh extension upgrade pipeline` and `gh pipeline version`: the same three commands as the Install section of
  `docs/cli.md`.
- [ ] `README.md` says that the install works on macOS, Linux and Windows, on amd64 and arm64, that the upgrade
  installs the newest release, and that `gh pipeline version` prints the tag of the installed release.
- [ ] `README.md` shows an example of the output of `gh pipeline <ref>`: the command, the commit line, run lines with
  their job lines, and at least one run under its upstream run. Each line of the example is a line of the example of
  "The Pipeline of a Commit" in `docs/cli.md`, with the same commit and the same made-up data, so the two documents
  show the same output.
- [ ] `README.md` links to "The Pipeline of a Commit" in `docs/cli.md` for the meaning of each line, and keeps its link
  to `docs/cli.md` for the install, the use, the build and the release.
- [ ] The statements of the README about the install hold for the release config of the working tree:
  `goreleaser check` passes, and a snapshot build with no image writes a `checksums.txt` that lists the six bare assets
  `gh-pipeline-<os>-<arch>` for darwin, linux and windows on amd64 and arm64, with `.exe` for windows. `file` shows
  each binary for its system and architecture, and the binary for this machine prints the tag of the snapshot with
  `version`.

**Affected Files/Modules:**
- `README.md` — the install, the upgrade and the version commands with the platforms, and the example of the output.

**Patterns to Follow:**
- `docs/cli.md:3-14`
- `docs/cli.md:16-46`
- `README.md:1-17`

**Testable:** No — the change is documentation; the checks of the release config are by hand with GoReleaser.

**Certainty:** high — the Install section and the example of `docs/cli.md:3-46` hold the commands and the output that
the README shows.

**Blast radius:** low — documentation only; the release config, the CI workflow and the code stay as they are.

**Verification:** Read `README.md` against `docs/cli.md:3-46`. `mise exec -- goreleaser check` passes. `mise exec --
goreleaser release --snapshot --clean --skip=docker,before` lists the six assets in `dist/checksums.txt`; `file` on
each binary under `dist/` and `version` of the binary for this machine give what the last criterion says; then delete
`dist/`. `mise exec -- go run ./cmd/gh-pipeline -R cli/cli <an older commit of trunk>` prints a commit line, run lines
and job lines of the same form as the example.

**Depends on:** None

## Summary

- 1 task. The release config, the CI workflow, the `version` command and the Install section of `docs/cli.md` already
  exist, so the README is the one file that changes.
- Story acceptance criteria covered: the README shows the install command and an example of the output. The task also
  checks, with a snapshot build in the working tree, the parts of the install on six platforms, of `gh pipeline
  version` and of the publish of a release that a build without a tag can show.
- Deferred: the install with `gh` on each platform, the upgrade, the version of an installed release and the publish
  of a release by a pushed tag need a published release on GitHub (see Boundaries).
- Assessments: no task is low certainty and no task is high blast radius.
