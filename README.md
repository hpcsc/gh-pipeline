# gh-pipeline

A [GitHub CLI](https://cli.github.com/) extension that shows the pipeline of a commit: every GitHub Actions run
that the commit started, in every workflow, and which run started which.

Install it with `gh extension install hpcsc/gh-pipeline`. [docs/cli.md](docs/cli.md) tells how to install, use,
build and release the CLI.

`gh-pipeline serve` runs the board: a server that shows the pipelines of the repositories of a team. Start it from
the same binary as the CLI, or from the container image `ghcr.io/hpcsc/gh-pipeline`. [docs/server.md](docs/server.md)
tells how to start the board in each way and set up its GitHub App. With no address, `gh-pipeline serve` runs the
board in the local mode, on the machine of a developer: it shows the repositories that the developer names, or the
repository of the clone, with the `gh` login of the developer and no GitHub App.

[docs/proposal.md](docs/proposal.md) tells why the tool exists and what it shows. [docs/design.md](docs/design.md)
tells how it finds the links between runs, and how the CLI and the board work.
[docs/prototype/board.html](docs/prototype/board.html) is a prototype of the board, with made-up data.

## Requirements

[mise](https://mise.jdx.dev/) installs Go and the tools that the tasks use: Task, gotestsum, ShellCheck,
govulncheck and GoReleaser. `mise.toml` gives their versions.

```sh
mise install
```

## Test

```sh
task test:unit              # the unit tests, with the race detector and coverage
task test:shellcheck        # the shell scripts and the hooks
task test:vulnerabilities   # the known vulnerabilities of the module and of its dependencies
```

The unit tests have the `unit` build tag, so `go test ./...` without `-tags unit` runs none of them.

## Set Up the Hook

```sh
task hook:setup
```

Before a push, the hook `hooks/pre-push` runs `task test:shellcheck` when the push changes a shell script or a
hook, and `task hook:validate-go-changes` when the push changes a Go file. For a new branch, it compares the branch
with the main branch. Set `SKIP_PREPUSH_HOOK=true` to skip the hook for one push.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/gh-pipeline` | The entry point of the CLI and of the server. |
| `internal/cli` | The commands, among them `serve`, and the HTTP client of the `gh` session. |
| `internal/cli/text` | The text that the CLI prints, such as the commit line. |
| `internal/cli/version` | The version of a build, and its unit tests. |
| `internal/github` | The client of the REST API of one repository, on github.com or on a GitHub Enterprise Server. It reads a commit and the default branch, and turns each refusal of GitHub into a clear error. It also holds the manifest of the GitHub App of the board, and gets the credentials of the App from GitHub. |
| `internal/server` | The server of the board: the setup page, and the credentials file of the GitHub App in the data folder. |
| `internal/view` | The pages of the board, and the live updates of each page. |
| `internal/pipeline` | The values of a pipeline, such as a commit with its SHA and its subject. It has no I/O. |
| `hooks/pre-push`, `scripts/libs/git-hook-prepush.sh` | The pre-push hook. |
| `.github/workflows/ci.yml` | The CI workflow. On each push, it checks the shell scripts, builds the module, and runs the unit tests and the check for vulnerabilities. On a tag, it publishes a release and the container image. |
| `.goreleaser.yaml` | The release build: the bare binaries of the CLI and the container image of the server. |
| `Dockerfile` | The container image of the server, which GoReleaser builds from the binary of the release. |
| `Taskfile.yml`, `Taskfile.test.yml`, `Taskfile.cli.yml` | The tasks. |
