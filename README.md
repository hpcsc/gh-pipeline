# gh-pipeline

A [GitHub CLI](https://cli.github.com/) extension that shows the pipeline of a commit: every GitHub Actions run
that the commit started, in every workflow, and which run started which.

The same binary also runs the board: a web page that shows the pipelines of a team in the browser. For each commit,
the board draws a graph of its runs and jobs. It also shows the live commit in each environment.

## Get Started

### In the Terminal

```sh
gh extension install hpcsc/gh-pipeline
```

In a clone of a repository, `gh pipeline <ref>` prints the pipeline of the commit that the ref names. This example
has made-up data:

```sh
$ gh pipeline 3f2a1c9
3f2a1c9  Add a retry to the payment client

✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642
    1 ✓ build  2m 49s  wait 3s
    2 ✓ test   1m 43s           after build
  └ ✓ Deploy  [workflow_run]  7m 33s  derived  https://github.com/octo-org/payments/actions/runs/30433650
        1 ✓ gate                       5s
        2 ✓ staging                5m 22s               → staging     after gate
          ✓ Deploy  ✓ ✓  2 jobs    1m 59s  wait 1m 05s  → workers     after gate
        3 ✓ production / roll-out  1m 50s  wait 12s     → production  after staging, deploy
      └ ● Notify  [workflow_run]  12s  derived  https://github.com/octo-org/payments/actions/runs/30433677
            1 – slack  skipped
              ● email      12s
⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30433644
    1 ⊘ analyze (go)  40s
○ Release  [workflow_dispatch]  queued  manual run by octocat  https://github.com/octo-org/payments/actions/runs/30433681
    1 ○ release  queued  wait 25s

Live after  workers · api 7m 39s  workers · invoices 8m 26s  staging 11m 36s  production 13m 38s
```

- With no ref, the command shows the commit at `HEAD` of the clone.
- `-R OWNER/REPO` selects another repository, and `--pr <number>` selects a pull request.
- `--watch` shows the pipeline again until it ends.

[docs/cli.md](docs/cli.md) tells each flag and what each line means.

### The Board on Your Machine

```sh
gh pipeline serve
```

In a clone, this starts the board at `http://127.0.0.1:8080` for the repository of the clone. The board reads GitHub
with your `gh` login, and needs no GitHub App. To show other repositories, name them:
`gh pipeline serve octo-org/payments octo-org/ledger`. [The Local Mode](docs/server.md#the-local-mode) tells more.

### The Board for a Team

A board for a team runs on a server, reads GitHub through its own GitHub App, and asks each person to sign in with
GitHub. [docs/setup.md](docs/setup.md) tells how to start the server, create the App and install it.

## Documents

| Document | Tells |
| --- | --- |
| [docs/proposal.md](docs/proposal.md) | Why the tool exists and what it shows. |
| [docs/cli.md](docs/cli.md) | How to install, use, build and release the CLI. |
| [docs/setup.md](docs/setup.md) | How to set up the board for a team. |
| [docs/server.md](docs/server.md) | Each detail of the server: the flags, the data folder, the pages, webhooks and polls. |
| [docs/design.md](docs/design.md) | How the tool finds the links between runs, and how the CLI and the board work. |
| [docs/development.md](docs/development.md) | How to install the tools, run the tests and set up the hook, and where each part of the code is. |
| [docs/prototype/board.html](docs/prototype/board.html) | A prototype of the board, with made-up data. |
