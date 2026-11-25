# The gh-pipeline CLI

## Install

gh-pipeline is a [GitHub CLI](https://cli.github.com/) extension. `gh` installs it and updates it:

```shell
gh extension install hpcsc/gh-pipeline
gh extension upgrade pipeline
gh pipeline version
```

`gh` downloads the release asset for your platform, for example `gh-pipeline-darwin-arm64`. To install a
prerelease or an older release, add `--pin <tag>` to `gh extension install`.

## The Commit of a Ref

```shell
gh pipeline [ref] [-R [HOST/]OWNER/REPO]
```

The command prints the commit line of the commit that the ref names: the short SHA of 7 characters, two spaces,
and the subject of the commit.

```shell
$ gh pipeline -R cli/cli v2.60.0
44ee177  Merge pull request #9813 from cli/wm/update-acceptance-test-redaction
```

A ref is a full or a short SHA, a branch or a tag:

```shell
gh pipeline -R cli/cli 44ee177    # a short SHA
gh pipeline -R cli/cli trunk      # a branch
gh pipeline -R cli/cli v2.60.0    # a tag
gh pipeline -R cli/cli            # no ref: the newest commit of the default branch of cli/cli
gh pipeline main                  # a branch of the repository of the local clone
gh pipeline                       # no ref: the commit at HEAD of the local clone
```

- The repository is that of the local clone, which the command finds as other `gh` commands do. `-R` (long form
  `--repo`) or `GH_REPO` selects another repository. Outside a local clone, the command needs `-R` or `GH_REPO`.
- Without a ref, the command uses the commit at `HEAD` of the local clone. With `-R` or `GH_REPO` and no ref, it
  uses the newest commit of the default branch of that repository, because `HEAD` of the local clone is a commit of
  another repository.
- The command uses the host and the token of the `gh` session, so it works with GitHub Enterprise Server too.
  `OWNER/REPO` takes the host of the session. `HOST/OWNER/REPO` takes that host, and the token that `gh` holds for
  that host. Each request goes only to that host. When `gh` holds no token for the host, run
  `gh auth login --hostname <host>`.
- A failure prints a message to the standard error, and the exit status is 1. The message names the cause: a ref
  that names no commit, a repository that does not exist or that the token cannot read, a commit at `HEAD` that is
  not on GitHub yet, or a rate limit, with the time when the limit resets.

## Build

```shell
task build             # build ./bin/gh-pipeline
task cli -- --help     # run the CLI from the source, with the arguments after --
```

## Version

```shell
gh pipeline version    # the tag of a release, or the commit of any other build
```

`internal/cli/version` reports the version. A release build gets its tag from GoReleaser, through
`-ldflags -X .../internal/cli/version.releaseTag`. Any other build reports the short commit SHA that Go
keeps in the build information, with `-dirty` after it when the working tree had changes.

## Release

GoReleaser builds the releases from `.goreleaser.yaml`. The CI workflow, `.github/workflows/ci.yml`,
publishes a release when you push a tag `v<major>.<minor>.<patch>` and the job `test` passes.

```shell
git tag vX.X.X
git push origin vX.X.X
```

Each release asset is a bare binary named `gh-pipeline-<os>-<arch>`, with `.exe` on Windows. `gh extension
install` finds the asset for a platform by that end of the name, and it does not unpack an archive.

A tag with a prerelease part, such as `v0.2.0-rc.1`, gives a prerelease. `gh extension install` skips a
prerelease unless you pin its tag.

`task release:local` makes a snapshot build in `dist/`, and publishes nothing.
