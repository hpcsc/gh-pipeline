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
