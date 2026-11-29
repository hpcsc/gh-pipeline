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

## The Pipeline of a Commit

```shell
gh pipeline [ref] [-R [HOST/]OWNER/REPO]
```

The command prints the pipeline of the commit that the ref names:

```shell
$ gh pipeline 3f2a1c9
3f2a1c9  Add a retry to the payment client

✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642
    ✓ build  2m 49s
    ✓ test   1m 43s
  └ ✓ Deploy  [workflow_run]  7m 33s  derived  https://github.com/octo-org/payments/actions/runs/30433650
        ✓ gate                 5s
        ✓ staging          5m 22s  → staging
        ✓ Deploy api       1m 12s  → workers · api
        ✓ Deploy invoices  1m 08s  → workers · invoices
        ✓ production       1m 50s  → production
      └ ● Notify  [workflow_run]  12s  derived  https://github.com/octo-org/payments/actions/runs/30433677
            – slack  skipped
            ● email      12s
⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30433644
    ⊘ analyze (go)  40s
○ Release  [workflow_dispatch]  queued  manual run by octocat  https://github.com/octo-org/payments/actions/runs/30433681
    ○ release  queued
```

- The first line is the commit line: the short SHA of 7 characters, two spaces, and the subject of the commit.
- After a blank line, each run of the commit has a line, in the order in which GitHub created the runs. A run line
  shows the status icon, the workflow name, the event in brackets, the run time and the URL of the run. A run with an
  attempt above 1 also shows its attempt number. The run shows only its last attempt.
- The jobs of the last attempt of a run are under the run. A job line shows the status icon, the name of the job and
  its run time. The run times of the jobs of one run are in one column.
- A deploy job is a job whose workflow file names an environment, as `environment: production` or as a map with a
  `name`. Its job line shows `→` and the name of the environment after the run time, in the spelling of the file. A
  job of a matrix also shows its matrix values after ` · `, for example `→ workers · invoices`. The rule of
  [the YAML key of a job](design.md#the-yaml-key-of-a-job) finds the job of the file and reads the matrix values from
  the name that GitHub gives the job. The environments of the jobs of one run are in one column. A skipped deploy
  job shows `skipped` and its environment.
- A job whose environment name holds an expression, for example `environment: ${{ matrix.env }}`, shows no
  environment, because GitHub gives the name its value only when the job runs. A job that calls a reusable workflow
  names no environment of its own, so it and the jobs of the reusable workflow show no environment.
- The command reads the workflow file of each run of the commit at the commit, and of each other run on the SHA. It
  reads a path once when more than one run has it. A job whose run has no workflow file at the commit, or a file that
  is not YAML, shows no environment.
- A run with the event `workflow_run` shows under its upstream run, the run whose end started it. It comes after the
  jobs of its upstream run, one level further in, with `└` before its status icon, and its own jobs are under it. A
  chain of runs, such as CI, then Deploy, then Notify, shows as a tree. The runs under one run are in the order in
  which GitHub created them.
- GitHub does not record which run started a `workflow_run` run. The command finds the upstream run with a rule, so
  each run under another run has the mark `derived`. [The upstream run](#the-upstream-run) gives the rule.
- A run with the event `workflow_dispatch` is a manual run: a person started it on the commit. Its run line has the
  mark `manual run by <login>`, with the login of the person who started the run. When another person re-runs it,
  the login stays that of the person who started the first attempt.
- A run time under a minute shows seconds (`5s`). From a minute, it shows minutes and seconds (`6m 00s`). From an
  hour, it shows hours and minutes (`1h 07m`).
- A run or a job in progress shows its run time so far, at the time when the command reads it. A skipped run or job
  shows `skipped` in place of a run time. A run or a job that has not started shows its status, for example `queued`
  or `waiting`.

| Icon | Status |
| --- | --- |
| `✓` | Success |
| `✗` | Failure, and every other conclusion that is not in this table, for example `timed_out` |
| `⊘` | Cancelled |
| `–` | Skipped, or neutral |
| `●` | In progress, also a run that waits for an approval after one of its jobs started or ended |
| `○` | Not started: queued, waiting, requested or pending |

### The Upstream Run

The workflows in the `on.workflow_run.workflows` list of the workflow file of a `workflow_run` run, at the commit, are
the upstream workflows of the run. Then the command finds the upstream run with
the rule in [the design](design.md#the-upstream-run):

1. The candidates are the completed runs of the commit whose workflow is an upstream workflow of the run.
2. The upstream run is the candidate that ended last, at or before the time when GitHub created the run.
3. When no candidate ended by then, a person re-ran the upstream run, and GitHub shows only its last attempt. The
   upstream run is then the candidate with an attempt above 1 that GitHub created last before the run. The run line
   also has the mark `earlier attempt`.

In this example, the first attempt of Deploy failed, and its end started a Notify run, which skipped its job. A
person re-ran Deploy. The second attempt passed and started a second Notify run:

```shell
$ gh pipeline 7b8c9d0
7b8c9d0  Raise the timeout of the payment client

✓ CI  [push]  5m 48s  https://github.com/octo-org/payments/actions/runs/30440101
    ✓ build  2m 37s
    ✓ test   1m 51s
  └ ✓ Deploy  [workflow_run]  6m 20s  attempt 2  derived  https://github.com/octo-org/payments/actions/runs/30440120
        ✓ gate            4s
        ✓ staging     2m 10s  → staging
        ✓ production  3m 58s  → production
      └ – Notify  [workflow_run]  skipped  derived  earlier attempt  https://github.com/octo-org/payments/actions/runs/30440187
            – notify  skipped
      └ ✓ Notify  [workflow_run]  9s  derived  https://github.com/octo-org/payments/actions/runs/30440263
            ✓ notify  7s
```

A `workflow_run` run with no upstream run on the commit shows at the top level, with the mark
`upstream run not found`. In this example, the workflow file of Deploy names CI as its upstream workflow, and CI has
no completed run on the commit:

```shell
$ gh pipeline 5d6e7f8
5d6e7f8  Bump the version of the payment client

⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30450210
    ⊘ analyze (go)  40s
✗ Deploy  [workflow_run]  1h 07m  upstream run not found  https://github.com/octo-org/payments/actions/runs/30450236
    ✓ gate            5s
    ✓ staging     5m 22s  → staging
    ✗ production  1h 01m  → production
```

- A `workflow_run` run gets the mark `upstream run not found` when no completed run of its upstream workflows is on
  the commit, when its workflow file is not at the commit or is not YAML, and when its candidates all ended after
  GitHub created it at attempt 1. A run with another event does not get this mark.
- While a person re-runs the upstream run, its last attempt is not completed, so it is not a candidate. The run that
  an earlier attempt started shows at the top level, with the mark `upstream run not found`, until the re-run ends.
- The command reads the workflow files each time it runs. It keeps no copy of them.
- A `workflow_run` run that a run of another commit started, for example a run of a pull request, has the SHA of the
  newest commit of the default branch. The command can then show it under a run of that commit, with the mark
  `derived` or `earlier attempt`, or at the top level, with the mark `upstream run not found`. The design gives a way
  to make the link exact: the text `after run <id>` in the run name of the workflow
  ([the upstream run](design.md#the-upstream-run)). The command does not read that text yet.

GitHub runs the workflows of a push for the newest commit of the push only. When a commit has no runs, the command
prints why, and the exit status is 0. A commit that came in one push with a newer commit gets the commit line of that
newer commit:

```shell
$ gh pipeline 2c3d4e5
2c3d4e5  Log the retry of the payment client

This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:
3f2a1c9  Add a retry to the payment client
```

Any other commit with no runs gets this message:

```shell
$ gh pipeline 9a8b7c6
9a8b7c6  Try a new name for the retry option

GitHub has no workflow run for this commit yet.
```

- Of the commits of the default branch that descend from the commit, the command takes the oldest that has a `push`
  run. The check suite of that run names the commit that the branch pointed to before the push. When that commit is
  the commit itself or one of its descendants, the commit came in an earlier push, and the command prints the second
  message.
- A commit that is not on the default branch, or that is its newest commit, gets the second message.
- The search costs at most six reads. Therefore it has these limits, and outside them the command prints the second
  message:
  - It reads the 100 oldest commits of the default branch after the commit.
  - It reads the runs of the default branch that GitHub created after the commit date of the oldest of those commits
    that descends from the commit. It reads only the two pages of the oldest runs, at 100 runs on each page. When the push came after more runs than that, the command does
    not find the newer commit.
  - GitHub lists at most 1,000 runs for this search. When more runs are in that time, the command does not find the
    newer commit.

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

### Other Runs on This SHA

GitHub runs some events on the newest commit of the default branch, not on the commit that the event is about. For
example, a comment on a pull request starts an `issue_comment` run with the SHA of the newest commit of the default
branch. Such a run has the SHA of the commit, but the commit did not start it. The command prints these runs after
the runs of the commit, in a list of their own:

```shell
$ gh pipeline 8e9f0a1
8e9f0a1  Log the refund of the payment client

✓ CI  [push]  5m 52s  https://github.com/octo-org/payments/actions/runs/30461305
    ✓ build  2m 41s
    ✓ test   1m 39s

Other runs on this SHA
GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.
✓ Triage  [issue_comment]  12s  https://github.com/octo-org/payments/actions/runs/30461377
    ✓ label  10s
✗ Nightly  [schedule]  9m 00s  https://github.com/octo-org/payments/actions/runs/30461402
    ✗ e2e  8m 51s
```

- The list holds the runs of the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`,
  `schedule` and `dynamic`. GitHub uses `dynamic` for Dependabot and for the default setup of code scanning.
- The other runs are in the order in which GitHub created them, each with its jobs under it. A `workflow_run` run
  whose upstream run is an other run shows under it, in this list.
- A commit with no other runs prints no such list.
- A commit whose only runs are other runs prints `GitHub has no workflow run for this commit yet.`, and then the
  list. The command does not search for a newer commit of its push.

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

Each release also publishes the container image of the server to `ghcr.io/hpcsc/gh-pipeline`, as one image for
linux/amd64 and linux/arm64, with the tag of the release, for example `v0.2.0`. The tag `latest` moves to each
release that is not a prerelease. [docs/server.md](server.md#start-the-board-from-the-image) tells how to run the
image. GitHub makes a new package private, so after the first release, make the package `gh-pipeline` public in its
settings on GitHub. Then a server can pull the image with no sign-in.

`task release:local` makes a snapshot build in `dist/`, and publishes nothing. It also builds the image for each
platform and loads it into Docker as `ghcr.io/hpcsc/gh-pipeline:v<version>-<arch>`, so it needs Docker with
buildx.
