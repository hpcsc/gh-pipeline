## Contents
1. Task 1: Build a container image that starts gh-pipeline serve
2. Task 2: Publish the container image with each release
3. Task 3: Document the container image

## Story Reference

From US-007, "Run a board for the repositories of a team", in `user-stories/gh-pipeline.md` (key
`gh-pipeline/US-007`).

GoReleaser builds a container image of gh-pipeline for linux on amd64 and arm64. The image starts
`gh-pipeline serve` as a user that is not root, with its data folder on a volume. A release tag publishes the image
to the GitHub container registry, next to the bare binaries of the CLI.

Story acceptance criteria that this change covers:
- `gh-pipeline serve` starts the board from the container image. It needs only a data folder and a public HTTPS
  address. (The start from the binary is not here.)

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
- An image for Windows or for macOS. The image is for linux only.
- A Helm chart, a Compose file, or a proxy that holds the certificate of the public address.
- A health check in the image.
- Any change to the Go code, to the bare binaries of the CLI, or to their names.

**Deferred:**
- The check that the server in the image writes `app.json` to the volume after the setup, which is the open part of
  a criterion of task 1. The setup creates a GitHub App on GitHub, so the run did not do it. The run checked that the
  server in the image, as the user 65532, writes `board.db` to a new named volume and to a host folder. The setup
  writes `app.json` to the same data folder.

## Codebase Context

- `.goreleaser.yaml:1-40` builds `./cmd/gh-pipeline` with `CGO_ENABLED=0` for linux, darwin and windows on amd64 and
  arm64, and publishes each as a bare binary named `gh-pipeline-<os>-<arch>`, because `gh extension install` takes
  the asset by that end of its name (`.goreleaser.yaml:19-24`).
- `.github/workflows/ci.yml:33-56`: the job `release` runs on a tag `v*` after the job `test`, with the permission
  `contents: write`, and runs GoReleaser with `GITHUB_TOKEN`.
- `mise.toml` pins GoReleaser 2.18.2. Docker is on the machine of this repository (server 29.5.2).
- `gh-pipeline serve` takes `--data`, `--public-address` and `--listen` (default `:8080`), with the sources
  `GH_PIPELINE_DATA`, `GH_PIPELINE_PUBLIC_ADDRESS` and `GH_PIPELINE_LISTEN`. It stops on an interrupt or a terminate
  signal, after the requests in progress. It creates a missing data folder with mode `0700`, and keeps `app.json` and
  its SQLite database there; the database and the files that SQLite adds beside it can be read only by its user. It
  calls github.com and api.github.com over HTTPS. `docs/server.md` documents the server. Find these in
  `internal/cli/root.go` and `internal/server`.
- `docs/design.md:170-174` and `docs/design.md:313`: GoReleaser makes bare binaries for `gh extension install`, and a
  container image for the server. Goal G5 asks for one binary or one container for the board.
- `README.md` shows the install of the CLI and an example of its output.
- Words: "image" is the container image of gh-pipeline; "data folder" is the folder that holds the credentials file
  and the database of the board.

## Tasks

### Task 1: Build a container image that starts gh-pipeline serve

**Behavior:** GoReleaser builds a container image for linux on amd64 and arm64 from the binary that it already
builds. The image starts `gh-pipeline serve` as a user that is not root, with the data folder `/data` on a volume
that this user owns.

**Acceptance Criteria:**
- [x] `goreleaser release --snapshot --clean` builds the image for linux/amd64 and for linux/arm64, from the binary
  of that build, and the bare binaries keep their names.
- [x] The image starts `gh-pipeline serve` with the data folder `/data`, which is a volume, and the listen address
  `:8080`. The public address comes from `GH_PIPELINE_PUBLIC_ADDRESS`.
- [x] The server in the image runs as a user that is not root, and that user owns `/data` with mode `0700`.
- [x] The image holds the CA certificates that the calls to GitHub over HTTPS need.
- [x] The image holds no credentials file and no database.
- [ ] `docker run` of the image with a public address and a named volume answers on port 8080 with the setup page,
  and writes `app.json` and the database to the volume after the setup.
- [x] `docker stop` stops the container with exit status 0, within the grace period of Docker.

**Affected Files/Modules:**
- `Dockerfile` — new: the image of the server.
- `.goreleaser.yaml` — the image for linux on amd64 and arm64.

**Patterns to Follow:**
- `.goreleaser.yaml:1-40`
- `Taskfile.cli.yml:15-17`

**Testable:** No — the image is checked by hand with GoReleaser and Docker.

**Certainty:** medium — `.goreleaser.yaml:1-40` is the release config; a container image for two architectures,
which it has never built, is the variation.

**Blast radius:** low — the image holds the binary of a release and no credential; the data folder is a volume.

**Verification:** `goreleaser check` passes. `goreleaser release --snapshot --clean` builds both images. `docker
run` of the amd64 image on this machine shows the setup page on port 8080, and `docker stop` exits with 0.

**Depends on:** None

### Task 2: Publish the container image with each release

**Behavior:** A tag `v<major>.<minor>.<patch>` publishes the image to `ghcr.io/hpcsc/gh-pipeline` with the tag of the
release, for both architectures, after the job `test` passes.

**Acceptance Criteria:**
- [x] A release tag publishes the image to `ghcr.io/hpcsc/gh-pipeline`, with the tag of the release, as one image for
  linux/amd64 and linux/arm64.
- [x] The tag `latest` moves only for a release that is not a prerelease.
- [x] The job `release` gets the permission `packages: write`, and logs in to `ghcr.io` with the token of the job.
  The job `test` keeps its permissions.
- [x] The release still publishes the bare binaries and `checksums.txt` as before.
- [x] `goreleaser check` passes.

**Affected Files/Modules:**
- `.github/workflows/ci.yml` — the login to the registry, the builder for two architectures, and the permission of
  the job `release`.
- `.goreleaser.yaml` — the registry, the name and the tags of the image.

**Patterns to Follow:**
- `.github/workflows/ci.yml:33-56`
- `.goreleaser.yaml:35-40`

**Testable:** No — the publish runs only on a release tag.

**Certainty:** medium — `.github/workflows/ci.yml:33-56` is the release job; a login to a registry and an image for
two architectures on the runner are the variation.

**Blast radius:** low — the token of the job gets write access only to the packages of this repository, and the image
is new, so no operator depends on it yet.

**Verification:** `goreleaser check` passes. Read the job `release` against the docs of GoReleaser for a container
image on `ghcr.io`.

**Depends on:** Task 1

### Task 3: Document the container image

**Behavior:** `docs/server.md` tells how to run the board from the image, and `README.md` tells that the board exists,
with its two ways to start.

**Acceptance Criteria:**
- [x] `docs/server.md` gives a `docker run` of `ghcr.io/hpcsc/gh-pipeline` with a named volume for `/data`, the public
  address, and port 8080 behind the proxy that holds the certificate.
- [x] `docs/server.md` tells that the server in the image runs as a user that is not root, which must own the volume.
- [x] `README.md` tells that `gh-pipeline serve` runs a board for a team, from the binary or from the image, and
  links to `docs/server.md`.

**Affected Files/Modules:**
- `docs/server.md` — the container image.
- `README.md` — the board.

**Patterns to Follow:**
- `docs/cli.md:1-15`

**Testable:** No

**Certainty:** high — `docs/cli.md:1-15` is the precedent for the install of a mode of the binary.

**Blast radius:** low — documentation only.

**Verification:** Run the `docker run` of `docs/server.md` with the snapshot image.

**Depends on:** Task 2

## Summary

- 3 tasks.
- Order: the image first (task 1), checked with a snapshot build on this machine; then its publish on a release tag
  (task 2); then the docs (task 3).
- Story acceptance criteria covered: `gh-pipeline serve` starts the board from the container image, with only a data
  folder and a public HTTPS address (tasks 1 and 3).
- Assessments: no task is low certainty, because the release config is the precedent for each. No task is high blast
  radius: the image holds no credential, and the release job gets write access only to its own package.
