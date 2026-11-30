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
gh pipeline [ref] [-R [HOST/]OWNER/REPO] [--json] [--jq <expression> | --template <template>]
```

The command prints the pipeline of the commit that the ref names:

```shell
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

- The first line is the commit line: the short SHA of 7 characters, two spaces, and the subject of the commit.
- After a blank line, each run of the commit has a line, in the order in which GitHub created the runs. A run line
  shows the status icon, the workflow name, the event in brackets, the run time and the URL of the run. A run with an
  attempt above 1 also shows its attempt number. The run shows only its last attempt.
- The jobs of the last attempt of a run are under the run. A job line shows the stage number, the status icon, the
  name of the job and its run time. The run times of the jobs of one run are in one column.
- The stage of a job is its `needs` depth in the workflow file of its run, from 1. A job that needs no job of the run
  is stage 1, and a job that needs a stage 1 job is stage 2. The rule of
  [the YAML key of a job](design.md#the-yaml-key-of-a-job) finds the job of the file, and a need of a key with no job
  in the run counts for nothing.
- The jobs of a run show in the order of their stages. In one stage, the YAML keys follow the order of their first
  jobs in the run. The stage number stands at the left of the first line of each stage, in a column as wide as the
  largest stage number of the run. The graph of the board puts the boxes of jobs in columns by the same rule.
- When a YAML key has more than one job, its jobs show as one line, the group line. The graph of the board shows them
  as one box. Examples are the jobs of a matrix, and the jobs of a reusable workflow that one caller job calls. In
  the example, `Deploy  ✓ ✓  2 jobs` is the group line of the matrix `Deploy ${{ matrix.service }}`, with the jobs
  `Deploy api` and `Deploy invoices`.
- A group line shows, in this order:
  - the stage number, the icon of its state and the name of its YAML job
  - the icon of each of its jobs in the order of the run, and the number of its jobs, for example `2 jobs`
  - the time from the start of its first job to the end of its last job. A skipped job does not count. While a job
    of the line has not ended, the time goes to the time of the read.
  - `wait` and the longest wait of its jobs, when that wait is 2 seconds or more
  - `→` and the names of the environments of its deploy jobs
  - `after` and the YAML keys that its YAML job needs
- The name of a group line is the `name` of its job in the workflow file with each `${{ … }}` taken out, or its key
  when that leaves no name. The run time, the wait, the environments and `after` of a group line stand in the columns
  of its run. A YAML key with one job, also a matrix of one value, shows a job line with the name that GitHub gives the
  job.
- The icon of a group line follows from the states of its jobs. While a job of the line has not ended, the icon is
  `○` when every job of the line waits to start, and `●` in all other cases. When every job ended, the icon is `✗`
  when a job failed. Else it is `⊘` when a job was cancelled, `–` when every job was skipped or neutral, and `✓` in
  all other cases.
- A group line whose jobs were all skipped shows `skipped` in place of a run time. A group line whose jobs wait to
  start or were skipped shows the status of its first job that was not skipped, for example `queued`.
- Under a group line, each job of the line whose icon is `✗` shows on a line of its own, two columns further in. That
  line shows the name that GitHub gives the job, its run time, its wait and its environment with its matrix values,
  in the columns of the run. It shows no stage number and no `after`. A job that was cancelled or skipped, or that
  has not ended, shows only as its icon on the group line:

  ```text
  ✗ CI  [push]  4m 40s  https://github.com/octo-org/payments/actions/runs/30433712
      1 ✓ build                  2m 49s
      2 ✗ test  ✓ ✓ ✗ ✓  4 jobs  1m 43s  after build
          ✗ test (1.27, macos)   1m 21s
  ```
- A job with no YAML key, in a run whose workflow file the command read, is stage 1. For example, a job whose name
  matches no job of the file has no YAML key.
- A run whose workflow file the command cannot read, because the file is not at the commit or is not YAML, shows its
  jobs in the order that GitHub gives, with no stage numbers and no `after`. So does a run in which no job matches a
  job of the file.
- A job whose YAML job has `needs` shows `after` and the YAML keys that it needs, in the order of the file, for
  example `after staging, deploy`. `after` stands after the run time, the wait and the environment, and the `after`
  parts of the lines of one run are in one column. A group line shows the `after` of its YAML job.
- A job line shows `wait` and the wait of the job after its run time, for example `wait 1m 05s`, when the wait is 2
  seconds or more. The wait is the time from the creation of the job to its start, in which the job waits for a
  runner. A job that has not started shows its wait so far, at the time when the command reads it. A skipped job shows
  no wait. The waits of the jobs of one run are in one column.
- The wait includes the time in which a job waits for the approval of its environment, because GitHub gives a job no
  time of the approval. So a deploy job that waited 20 minutes for a reviewer shows a wait of 20 minutes.
- A deploy job is a job whose workflow file names an environment, as `environment: production` or as a map with a
  `name`. Its job line shows `→` and the name of the environment after the run time and the wait, in the spelling of
  the file. The job line of a job of a matrix also shows its matrix values after ` · `, for example
  `→ workers · invoices`. The rule of [the YAML key of a job](design.md#the-yaml-key-of-a-job) finds the job of the
  file and reads the matrix values from the name that GitHub gives the job. The environments of the lines of one run
  are in one column. A skipped deploy job shows `skipped` and its environment.
- A group line shows only the names of the environments of its deploy jobs, for example `→ workers`. Each name shows
  once, with no regard to case, and a comma and a space stand between two names. The matrix values of each deploy job
  that passed show in the line `Live after`.
- A job whose environment name holds an expression, for example `environment: ${{ matrix.env }}`, shows no
  environment, because GitHub gives the name its value only when the job runs.
- A caller job calls a reusable workflow with `uses`, and GitHub names each job of the reusable workflow
  `<caller name> / <called name>`, for example `production / roll-out`. Such a job shows the environment that the
  called job names in the reusable workflow. When the called job names its environment from an input, as
  `environment: ${{ inputs.environment }}`, the job shows the value that the caller job sends for that input in its
  `with`. The rule of the YAML key finds the caller job by the caller name, and the called job by the called name. A
  skipped caller job, which GitHub names with the caller name alone, shows `skipped` and the first environment of its
  reusable workflow, in the order of the file.
- The command reads a reusable workflow of the repository, `./.github/workflows/<file>`, at the commit. It reads a
  reusable workflow of another repository, `<owner>/<repository>/.github/workflows/<file>@<ref>`, from that
  repository at that ref, on the host of the session and with the token that `gh` holds for that host. A tag or a
  branch that moved after the run gives the file as it is now. The command reads each reusable workflow once, and it
  reads no uses value of another form. Of the uses values of these two forms, it reads the first 20 in sorted order.
- A job of a reusable workflow shows no environment when the `with` value of its caller job holds an expression, when
  the caller job does not send the input (also when the reusable workflow gives the input a default), when the token
  cannot read the reusable workflow, and when the reusable workflow is not one of the 20 that the command reads. A job
  of a reusable workflow that another reusable workflow calls, which GitHub names with two ` / `, shows no
  environment either. GitHub answers 404 or 403 for a reusable workflow that the token cannot read, and the command
  then shows the jobs with no environment, with an exit status of 0.
- The command reads the workflow file of each run of the commit at the commit, and of each other run on the SHA. It
  reads a path once when more than one run has it. A job whose run has no workflow file at the commit, or a file that
  is not YAML, shows no environment.
- A run with the event `workflow_run` shows under its upstream run, the run whose end started it. It comes after the
  jobs of its upstream run, one level further in, with `└` before its status icon, and its own jobs are under it. A
  chain of runs, such as CI, then Deploy, then Notify, shows as a tree. The runs under one run are in the order in
  which GitHub created them.
- GitHub does not record which run started a `workflow_run` run. The command finds the upstream run with a rule, so
  each run under another run has the mark `derived`, or `exact` when its run name names its upstream run.
  [The upstream run](#the-upstream-run) gives the rule.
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

### Colors

In a terminal, the command shows the parts of the pipeline in colors. The output is a terminal when the standard
output is a terminal, or when `GH_FORCE_TTY` is set, as for [`--watch`](#watch-a-commit). The command writes no color
when `NO_COLOR` is set or `CLICOLOR` is 0. It writes no color outside a terminal either, for example in a pipe, in a
file or in the log of a CI job.

| Part | Color |
| --- | --- |
| The status icon of a run, a job or a group line, and the result line of the watch | The color of the state, as on the board: green for `✓`, red for `✗`, yellow for `●` and `○`, and gray for `⊘` and `–` |
| The run time or the status of a run, a job or a group line | The color of the state, but no color for a run or a job that passed |
| The short SHA of the commit line | Yellow |
| The subject of the commit, the workflow name of a run, and the lines `Live after` and `Other runs on this SHA` | Bold |
| The event in brackets, each URL, the marks `derived`, `exact`, `earlier attempt` and `upstream run not found`, `manual run by <login>`, `└`, the stage number, `wait` and `after` | Dim |
| `→` and the environment of a job line or a group line | Cyan |
| Each environment in the line `Live after` | Green |

The command uses the 16 basic colors of the terminal, so the theme of the terminal sets the exact shades. The colors
do not move the columns of a run.

### Live After

After the runs of the commit and a blank line, the line `Live after` lists each environment that a deploy job of the
pipeline deployed to with success, with the time from the first queued run. The example at the top of this section
shows it:

```text
Live after  workers · api 7m 39s  workers · invoices 8m 26s  staging 11m 36s  production 13m 38s
```

- Each entry is an environment, with the matrix values of its deploy job after ` · `, and a time in the format of a
  run time. The time is from the creation of the first run of the pipeline to the end of the deploy job.
- One entry stands for each environment and each set of matrix values. GitHub matches environment names with no
  regard to case, so `Production` and `production` give one entry. When more than one deploy job of an entry passed,
  for example in a run and in a later run, the entry takes the time and the spelling of the job that ended last.
- The entries sort by their time, then by the name of the environment with no regard to case, then by the matrix
  values.
- The deploy jobs of the runs under other runs count, at every level of the tree. The jobs of the
  [other runs on this SHA](#other-runs-on-this-sha) do not count.
- A deploy job that failed, was cancelled, was skipped or has not ended gives no entry.
- A deploy job is a job whose environment the command finds in the workflow files, as the job lines show it. The
  command reads no deployment record of GitHub.

When every run of the pipeline has completed, the pipeline has a deploy job, and no deploy job passed, the same place
says that the commit reached no environment:

```shell
$ gh pipeline 8e9f0a1
8e9f0a1  Read the retry limit from the config

✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433688
    1 ✓ build  2m 49s  wait 3s
    2 ✓ test   1m 43s           after build
  └ ✗ Deploy  [workflow_run]  3m 05s  derived  https://github.com/octo-org/payments/actions/runs/30433690
        1 ✓ gate             5s
        2 ✗ staging      2m 56s  → staging     after gate
        3 – production  skipped  → production  after staging

This commit reached no environment, because each deploy job failed, was cancelled or was skipped.
```

- While a run of the pipeline has not completed and no deploy job passed, the output shows neither line, because a
  run that has not completed can still get a deploy job, for example a queued run whose jobs GitHub does not list
  yet.
- A pipeline with no deploy job, for example that of a pull request, shows neither line.
- Both lines read only the runs that GitHub created at the time of the read. A run that GitHub creates later, for
  example a deploy after CI, is not in them until the next read.

### The Upstream Run

A workflow can name the upstream run of each of its `workflow_run` runs in its `run-name`. This workflow starts at
the end of a CI run, and a person can also start it by hand:

```yaml
name: Deploy
run-name: >-
  ${{ github.event_name == 'workflow_run'
      && format('Deploy after run {0}', github.event.workflow_run.id)
      || 'Deploy' }}
on:
  workflow_run:
    workflows: [CI]
    types: [completed]
  workflow_dispatch:
```

A `workflow_run` run of this workflow gets the run name `Deploy after run <id>`, with the ID of the run whose end
started it. A `workflow_dispatch` run gets the run name `Deploy`, and stays a manual run. GitHub shows the run name in
its list of runs.

The workflows in the `on.workflow_run.workflows` list of the workflow file of a `workflow_run` run, at the commit, are
the upstream workflows of the run. Then the command finds the upstream run with
the rule in [the design](design.md#the-upstream-run):

1. When the run name holds the lower-case text `after run <id>`, the first such text names the run `<id>`. When that
   run is a run of the commit that GitHub created before the run, it is the upstream run, whatever its status and its
   workflow. The run line has the mark `exact`.
2. Else, the candidates are the completed runs of the commit whose workflow is an upstream workflow of the run.
3. The upstream run is the candidate that ended last, at or before the time when GitHub created the run. The run line
   has the mark `derived`.
4. When no candidate ended by then, a person re-ran the upstream run, and GitHub shows only its last attempt. The
   upstream run is then the candidate with an attempt above 1 that GitHub created last before the run. The run line
   also has the mark `earlier attempt`.

In this example, the run name of Deploy is `Deploy after run 30460311`:

```shell
$ gh pipeline 9a0b1c2
9a0b1c2  Retry the refund client on a timeout

✓ CI  [push]  5m 52s  https://github.com/octo-org/payments/actions/runs/30460311
    1 ✓ build  2m 41s
    2 ✓ test   1m 47s  after build
  └ ✓ Deploy  [workflow_run]  6m 12s  exact  https://github.com/octo-org/payments/actions/runs/30460342
        1 ✓ gate            4s
        2 ✓ staging     2m 08s  → staging     after gate
        3 ✓ production  3m 51s  → production  after staging

Live after  staging 8m 14s  production 12m 09s
```

- The text `after run` with no digits after it, or in another case, names no run. The ID ends at the first character
  that is not a digit.
- A run name that names a run that is not a run of the commit, the run itself, or a run that GitHub created after the
  run, gives the rule of steps 2 to 4.
- Only a run with the event `workflow_run` reads its run name. A workflow with no `run-name` gives each of its
  `workflow_run` runs the workflow name as its run name.

In the next example, Deploy has no `run-name`. The first attempt of Deploy failed, and its end started a Notify run,
which skipped its job. A person re-ran Deploy. The second attempt passed and started a second Notify run:

```shell
$ gh pipeline 7b8c9d0
7b8c9d0  Raise the timeout of the payment client

✓ CI  [push]  5m 48s  https://github.com/octo-org/payments/actions/runs/30440101
    1 ✓ build  2m 37s
    2 ✓ test   1m 51s  after build
  └ ✓ Deploy  [workflow_run]  6m 20s  attempt 2  derived  https://github.com/octo-org/payments/actions/runs/30440120
        1 ✓ gate            4s
        2 ✓ staging     2m 10s  → staging     after gate
        3 ✓ production  3m 58s  → production  after staging
      └ – Notify  [workflow_run]  skipped  derived  earlier attempt  https://github.com/octo-org/payments/actions/runs/30440187
            1 – notify  skipped
      └ ✓ Notify  [workflow_run]  9s  derived  https://github.com/octo-org/payments/actions/runs/30440263
            1 ✓ notify  7s

Live after  staging 22m 17s  production 26m 18s
```

A `workflow_run` run with no upstream run on the commit shows at the top level, with the mark
`upstream run not found`. In this example, the workflow file of Deploy names CI as its upstream workflow, and CI has
no completed run on the commit:

```shell
$ gh pipeline 5d6e7f8
5d6e7f8  Bump the version of the payment client

⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30450210
    1 ⊘ analyze (go)  40s
✗ Deploy  [workflow_run]  1h 07m  upstream run not found  https://github.com/octo-org/payments/actions/runs/30450236
    1 ✓ gate            5s
    2 ✓ staging     5m 22s  → staging     after gate
    3 ✗ production  1h 01m  → production  after staging

Live after  staging 5m 35s
```

- A `workflow_run` run whose run name names no run of the commit before it gets the mark `upstream run not found` when
  no completed run of its upstream workflows is on the commit, when its workflow file is not at the commit or is not
  YAML, and when its candidates all ended after GitHub created it at attempt 1. A run with another event does not get
  this mark.
- While a person re-runs the upstream run, its last attempt is not completed, so it is not a candidate. The run that
  an earlier attempt started shows at the top level, with the mark `upstream run not found`, until the re-run ends. A
  run whose run name names the upstream run stays under it, with the mark `exact`.
- The command reads the workflow files each time it runs. It keeps no copy of them.
- A `workflow_run` run that a run of another commit started, for example a run of a pull request, has the SHA of the
  newest commit of the default branch. The command can then show it under a run of that commit, with the mark
  `derived` or `earlier attempt`, or at the top level, with the mark `upstream run not found`. Its run name names the
  run of the other commit, which the command does not read, so the rule of steps 2 to 4 finds its upstream run.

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

A ref is a full or a short SHA, a branch or a tag. In place of a ref, the command also takes the URL of a pull
request, as [The Pipeline of a Pull Request](#the-pipeline-of-a-pull-request) tells:

```shell
gh pipeline -R cli/cli 44ee177    # a short SHA
gh pipeline -R cli/cli trunk      # a branch
gh pipeline -R cli/cli v2.60.0    # a tag
gh pipeline -R cli/cli            # no ref: the newest commit of the default branch of cli/cli
gh pipeline main                  # a branch of the repository of the local clone
gh pipeline                       # no ref: the commit at HEAD of the local clone
gh pipeline https://github.com/cli/cli/pull/15173   # the URL of a pull request: the commit of the pull request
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
  not on GitHub yet, a pull request that does not exist, or a rate limit, with the time when the limit resets.

### Other Runs on This SHA

GitHub runs some events on the newest commit of the default branch, not on the commit that the event is about. For
example, a comment on a pull request starts an `issue_comment` run with the SHA of the newest commit of the default
branch. Such a run has the SHA of the commit, but the commit did not start it. The command prints these runs after
the runs of the commit, in a list of their own:

```shell
$ gh pipeline 8e9f0a1
8e9f0a1  Log the refund of the payment client

✓ CI  [push]  5m 52s  https://github.com/octo-org/payments/actions/runs/30461305
    1 ✓ build  2m 41s
    2 ✓ test   1m 39s  after build

Other runs on this SHA
GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.
✓ Triage  [issue_comment]  12s  https://github.com/octo-org/payments/actions/runs/30461377
    1 ✓ label  10s
✗ Nightly  [schedule]  9m 00s  https://github.com/octo-org/payments/actions/runs/30461402
    1 ✗ e2e  8m 51s
```

- The list holds the runs of the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`,
  `schedule` and `dynamic`. GitHub uses `dynamic` for Dependabot and for the default setup of code scanning.
- The other runs are in the order in which GitHub created them, each with its jobs under it. A `workflow_run` run
  whose upstream run is an other run shows under it, in this list.
- A commit with no other runs prints no such list.
- A commit whose only runs are other runs prints `GitHub has no workflow run for this commit yet.`, and then the
  list. The command does not search for a newer commit of its push.

### The Pipeline of a Pull Request

```shell
gh pipeline --pr <number> [-R [HOST/]OWNER/REPO] [--watch] [--json] [--jq <expression> | --template <template>]
gh pipeline <URL of a pull request> [--watch] [--json] [--jq <expression> | --template <template>]
```

`--pr` and the URL of a pull request select a pull request. The command prints the pipeline of the commit of the
pull request:

| The pull request | The commit |
| --- | --- |
| Open, also as a draft | Its newest head commit. GitHub runs the `pull_request` events of the pull request on this commit. |
| Merged | The commit that the merge put on the base branch of the pull request: a merge commit, a squash commit or the last commit of a rebase. The deploys after the merge run on this commit. |
| Closed with no merge | Its last head commit |

The output starts with the pull request line, which names the pull request. The output of its commit comes under it,
as for a ref of that commit. After the merge, the output names the head commit in the pull request line and the
merge commit in the commit line:

```shell
$ gh pipeline --pr 54
#54  Add a retry to the payment client  merged into main  head 5e6f7a8  https://github.com/octo-org/payments/pull/54
9b8c7d6  Add a retry to the payment client (#54)

✓ CI  [push]  5m 58s  https://github.com/octo-org/payments/actions/runs/30440311
    1 ✓ build  2m 47s
    2 ✓ test   1m 45s  after build
  └ ✓ Deploy  [workflow_run]  6m 15s  derived  https://github.com/octo-org/payments/actions/runs/30440342
        1 ✓ staging     2m 09s  → staging
        2 ✓ production  3m 55s  → production  after staging

Live after  staging 8m 20s  production 12m 16s
```

- The pull request line is `#` and the number, the title, the mark and the address of the pull request, with two
  spaces between them. The line leaves out each control character of the title, as the commit line does for a
  subject.
- The mark tells the state of the pull request:

| The pull request | The mark | The commit line under it |
| --- | --- | --- |
| Open, also as a draft | `open` | Its newest head commit |
| Merged | `merged into <base branch>  head <short SHA>`, with the short SHA of its newest head commit | The commit that the merge put on the base branch |
| Closed with no merge | `closed` | Its last head commit |

```shell
gh pipeline --pr 54                                           # pull request 54 of the repository of the local clone
gh pipeline -R cli/cli --pr 15173                             # pull request 15173 of cli/cli
gh pipeline https://github.com/cli/cli/pull/15173             # the same pull request, from its URL
gh pipeline https://github.com/cli/cli/pull/15173/files       # the URL of a tab of the pull request
gh pipeline https://ghe.example.com/octo-org/payments/pull/54 # a pull request on a GitHub Enterprise Server
```

- The command reads the pull request with one call, `GET /repos/{owner}/{repo}/pulls/{number}`, before it reads the
  commit. Then it reads the pipeline of that commit as it does for a ref.
- Each output names the pull request: the text output and each refresh of `--watch` with the pull request line, and
  the JSON document with [the `pullRequest` object](#the-fields). The rest of the output is that of a ref of the
  commit.
- A ref, `-R` with no ref and `HEAD` give no pull request line, and the JSON document has `"pullRequest": null`. The
  command does not search for the pull request of a commit that a ref names.
- `--pr` reads the pull request in the repository of the local clone, of `-R` or of `GH_REPO`. With `-R` or
  `GH_REPO`, `--pr` does not read the default branch of the repository.
- The URL selects the repository and the host that it names, as `gh pr view <URL>` does. They win over the repository
  of the local clone, `-R` and `GH_REPO`, so outside a local clone the URL needs no `-R`. The command sends each request
  only to the host of the URL, with the token that `gh` holds for that host. A host in capitals or a subdomain of
  `github.com` is `github.com`.
- The host of a URL must be a host that `gh` knows: a host of `gh auth login`, the host of `GH_HOST`, or `github.com`
  when `GH_TOKEN` or `GITHUB_TOKEN` is set. `gh` gives `GH_ENTERPRISE_TOKEN` to every host that is not `github.com`,
  and without this rule a pasted URL on another host gets that token. The command refuses such a URL before any
  request.
- The form of the URL is `https://HOST/OWNER/REPO/pull/NUMBER`, and the command also takes `http://`. The URL can have
  more after the number, such as `/files`, `?w=1` or `#issuecomment-1`.
- An argument that starts with `http://` or `https://` is a URL, because a ref cannot hold a colon. Another argument
  is a ref. A ref that names a branch stays a branch, also when the branch has a pull request.
- The command does not take `#54`, because bash reads an unquoted `#` as the start of a comment.
- A pull request from a fork has its head commit and its runs in the repository of the pull request. The command
  sends no request for the repository of the fork.
- `--pr` and the URL work with `--json`, `--jq`, `--template` and `--watch`. The command reads the pull request and its
  commit one time, at the start. The watch keeps that commit and that read of the pull request: a push to the pull
  request or its merge during the watch does not move the watch to another commit, and does not change the pull
  request line or the `pullRequest` object.
- A pull request costs one call more than a ref of its commit. With `--watch`, the command reads the pull request
  only at the start, and each refresh costs the calls of a ref.

Each refusal prints its message to the standard error and nothing to the standard output, and the exit status is 1:

| Input | Message | Reads GitHub |
| --- | --- | --- |
| `--pr` together with a ref or a URL | `the command takes a ref, the URL of a pull request or --pr: give only one of them` | No |
| `--pr 0` or a negative number | `the number of a pull request is 1 or more, not 0` | No |
| `--pr` with a value that is not a number, such as `#54` | The usage error of the flag, `invalid value "#54" for flag -pr`, and the help of the command on the standard output | No |
| A URL that names no pull request, such as the URL of an issue, of a commit or of a repository, `/pull/` with no number or with a number below 1, or an owner or a name with a character that GitHub does not allow there | `<URL> is not the URL of a pull request: give a URL in the form https://HOST/OWNER/REPO/pull/NUMBER, or a ref` | No |
| A URL on a host that `gh` does not know | `the URL <URL> names the host <host>, which gh does not know, so the command sends it no token: run gh auth login --hostname <host>` | No |
| A number that GitHub answers with 404 | `the pull request #54 does not exist in the repository octo-org/payments on github.com, or the token cannot read the repository` | Yes |

GitHub answers 404 for a number that names no pull request, for the number of an issue, and for a repository that
the token cannot read. The command makes no second call to tell them apart. A rate limit, a token that GitHub
refuses and an answer 403 give the same messages as for a ref.

### Watch a Commit

```shell
gh pipeline --watch [ref] [-R [HOST/]OWNER/REPO] [--json] [--jq <expression> | --template <template>]
```

`--watch` shows the pipeline of the commit again every 15 seconds, until the pipeline ends. Then it prints the result
of the pipeline, and its exit status follows the result. The command reads the commit of the ref one time, as without
`--watch`. Then the watch reads the pipeline at its start, and again 15 seconds after the end of each read. A refresh
is one such read and what the watch writes of it. A read that takes long moves the next read, so two reads never
overlap.

```shell
$ gh pipeline --watch 9e0f1a2
9e0f1a2  Retry the refund of the payment client

✓ CI  [push]  5m 40s  https://github.com/octo-org/payments/actions/runs/30470102
    1 ✓ build  2m 38s
    2 ✓ test   1m 51s  after build
  └ ✓ Deploy  [workflow_run]  6m 20s  derived  https://github.com/octo-org/payments/actions/runs/30470120
        1 ✓ gate            4s
        2 ✓ staging     2m 10s  → staging     after gate
        3 ✓ production  3m 58s  → production  after staging

Live after  staging 8m 02s  production 12m 05s

✓ success  First queued run to last job: 12m 05s
```

- The pipeline of a refresh is the output of the command without `--watch` at the time of that read. A run that
  starts after the watch starts, for example a deploy after CI, shows at the next refresh.
- A watch of a pull request, with `--pr` or its URL, shows the pull request line above the commit line in each
  refresh, and in the pipeline that it writes at its end. The line keeps the mark of the read at the start.
- In a terminal, the watch draws each refresh on the alternate screen of the terminal, in place of the refresh
  before. When the watch ends, for any reason, it leaves the alternate screen. Then it writes the pipeline of the last
  refresh one time on the normal screen, so the pipeline stays in the scrollback. The output is a terminal when the
  standard output is a terminal, or when `GH_FORCE_TTY` is set, as for other `gh` commands.
- Outside a terminal, for example in the log of a CI job, the watch writes nothing to the standard output until it
  ends. Then it writes the pipeline of its last refresh one time.
- A failure at the read of the commit, before the first refresh, gives the message and the exit status 1 of the
  command without `--watch`.
- The watch has no limit on its time while a run of the pipeline is queued or in progress, for example a run that
  waits for an approval. It has no limit on the number of refreshes in a row that cannot reach GitHub. An interrupt
  ends it.

#### The End of the Watch

The watch ends after three refreshes in a row in which no run of the pipeline is queued or in progress, at any level
of the tree. The first refresh counts. One refresh is not enough: GitHub creates a `workflow_run` run some seconds
after its upstream run ends, so a refresh between the two sees no run queued or in progress while a run of the
pipeline is still to come.

- A refresh with a run queued or in progress starts the row again, and so does a refresh that cannot reach GitHub.
  A `workflow_run` run that a refresh gives within the row shows, and the watch goes on with it.
- When every run of the pipeline has completed, and the latest end of a run or a job is more than one minute before a
  refresh, the watch ends at once at that refresh. So a watch of a commit whose runs ended an hour ago ends at its
  first refresh.
- While the commit has no run, for example right after a push, the watch waits up to 5 minutes from its start for the
  first run, with a refresh every 15 seconds. A run that shows in that time starts the rules above. After 5 minutes
  with no run, the watch ends with the output of the command for a commit with no run.
- A commit that came in one push with a newer commit ends the watch at once, at the first refresh that names the
  newer commit, with the output of the command for it.
- The runs in the list of other runs on this SHA do not count. They do not keep the watch going, and they do not end
  the wait for the first run.
- A `workflow_run` run that a run of another commit started, and that shows in the pipeline of the newest commit of
  the default branch, counts for the end like any run of the pipeline.

#### The Result

When the pipeline ends, the watch writes the result line under the pipeline, after a blank line. The line shows the
status icon of the result, the result, and the time from the first queued run to the end of the last job, in the
format of a run time:

```text
✗ failure  First queued run to last job: 1h 24m
```

- The time runs from the time when GitHub created the first run of the pipeline to the latest end of a run or a job,
  at any level of the tree. The board header shows the same time, with the same words.
- In a terminal, the result line is on the normal screen, under the pipeline of the last refresh. Outside a
  terminal, it comes after that pipeline on the standard output.
- The runs in the list of other runs on this SHA do not count for the result. A failed `issue_comment` run does not
  make the exit status 1.
- A cancelled run beside a run that succeeded gives the result cancelled and the exit status 1, so that a script
  stops. The [header of the board](server.md#the-header) shows success for the same pipeline.
- A result of failure or cancelled writes nothing to the standard error, because the result line says it.

| The watch ends | Result line | Exit status |
| --- | --- | --- |
| With the result success: every run completed, and none of the rules below applies | Yes | 0 |
| With the result skipped: every run was skipped or neutral | Yes | 0 |
| With the result failure: a run has a conclusion other than success, skipped, neutral and cancelled, for example `failure` or `timed_out` | Yes | 1 |
| With the result cancelled: no run failed, and a run was cancelled | Yes | 1 |
| With no run of the commit, after 5 minutes or for a commit that came in one push with a newer commit | No | 0 |
| At an answer of GitHub that ends the watch | No: its message goes to the standard error | 1 |
| At an interrupt or a terminate signal | No: its message goes to the standard error | 1 |

The command without `--watch` prints no result line, and its exit status is 0 for any pipeline.

#### A Refresh That Cannot Reach GitHub

When a refresh cannot reach GitHub, for example after an error of the connection, a timeout or an answer 5xx, the
watch shows one line with the time of the refresh and the error. The next refresh tries again 15 seconds later.

```text
09:14:27  the refresh cannot reach GitHub: github.com answered 502: Bad Gateway; the next refresh tries again in 15s
```

- In a terminal, the line is under the pipeline of the last refresh that read it, and the next refresh that reads
  replaces both. Outside a terminal, the line goes to the standard error at once.
- An answer that the next refresh gets again ends the watch with its message and the exit status 1: a token that
  GitHub refuses (401), an answer 403 that is not a rate limit, an answer 404 (a repository that does not exist or
  that the token cannot read), and a rate limit, with the time when the limit resets. The watch first writes the
  pipeline of the last refresh that read it, when one did.
- An interrupt (Ctrl-C) or a terminate signal ends the watch at once, during a read or during a wait. The watch
  writes the pipeline of the last refresh that read it, when one did, and the message
  `the watch stopped before the pipeline ended`. The exit status is 1.

#### The Calls of a Refresh

Each GET that the command made before goes to GitHub again with the ETag of the answer before, in `If-None-Match`.
When nothing changed, GitHub answers 304, the command uses the answer before, and GitHub counts no call of the rate
limit. The command keeps these answers in memory for one run of the command, and writes none of them to disk.

- The first refresh costs the calls of the command without `--watch`. Each later refresh costs one call for each
  answer that changed.
- For a commit with one run in progress, the list of the runs of the commit and the jobs of that run change, so a
  refresh costs about 2 calls. That is about 8 calls a minute, and about 480 calls an hour, of the 5,000 calls an hour
  of a user token.
- A deploy that waits for an approval, while nothing else changes, costs no call.
- While the watch waits for the first run, each refresh reads the runs of the commit and searches for a newer commit
  of its push, as the command without `--watch` does. Each of these reads also goes with the ETag of the answer
  before.

### The Pipeline as JSON

`--json` prints the pipeline of the commit as one JSON document, for a script to read. The document holds the pull
request that selected the commit, the commit, its runs with their jobs, the link of each run to its upstream run, and
the other runs on the SHA. The command prints the document and a newline, and nothing else, to the standard output:

```shell
$ gh pipeline --json 3f2a1c9
{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": null,
  "runs": [
    {
      "id": 30433701,
      "workflowName": "CI",
      "workflowPath": ".github/workflows/ci.yml",
      "event": "push",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433701",
      "createdAt": "2026-11-20T09:14:10Z",
      "startedAt": "2026-11-20T09:14:15Z",
      "endedAt": "2026-11-20T09:16:10Z",
      "upstream": null,
      "jobs": [
        {
          "id": 86201101,
          "name": "build",
          "yamlKey": "build",
          "matrixValues": null,
          "environment": null,
          "status": "completed",
          "conclusion": "success",
          "url": "https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
          "createdAt": "2026-11-20T09:14:12Z",
          "startedAt": "2026-11-20T09:14:15Z",
          "endedAt": "2026-11-20T09:16:20Z"
        }
      ]
    },
    {
      "id": 30433705,
      "workflowName": "Deploy",
      "workflowPath": ".github/workflows/deploy.yml",
      "event": "workflow_run",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433705",
      "createdAt": "2026-11-20T09:17:10Z",
      "startedAt": "2026-11-20T09:17:10Z",
      "endedAt": "2026-11-20T09:18:10Z",
      "upstream": {
        "runId": 30433701,
        "rule": "derived"
      },
      "jobs": []
    }
  ],
  "otherRuns": []
}
```

- `runs` holds each run of the commit, and `otherRuns` holds each [other run on this SHA](#other-runs-on-this-sha).
  Each list is flat: a run under another run is in the same list as that run, and its `upstream` holds the ID of
  that run. So a script finds a run with one filter and no walk of a tree. A `workflow_run` run under an other run
  is in `otherRuns`.
- Each list is in the order in which GitHub created the runs, at every level of the tree. A list with no run is
  `[]`.
- The document is indented with two spaces, also in a terminal.
- A failure prints its message to the standard error and no document, and the exit status is 1, as without
  `--json`.
- The document holds no login of the person who started a manual run, no mark `upstream run not found`, no result, no
  time from the first queued run, no `Live after` and no waits or run times. A `workflow_run` run whose upstream run
  the command did not find has the event `workflow_run` and an `upstream` of null.

For example, this command prints the conclusion of each Deploy run of the commit, with the jq expression of
[`--jq`](#filter-the-document):

```shell
gh pipeline --json --jq '.runs[] | select(.workflowName == "Deploy") | .conclusion' 3f2a1c9
```

#### The Fields

A field keeps its name and its type for the life of a major version. A later release of the same major version can
add a field, and does not rename or remove one. So a script must not fail on a key that it does not know.

A value that GitHub does not give, or that the command did not find, is `null`, never an empty string or a zero time.
Each time is a string in the RFC 3339 form, in UTC, for example `2026-11-20T09:14:10Z`. A name, a subject or a title
keeps `<`, `>` and `&` as they are. The command reads GitHub through the HTTP client of `gh`, which shows each control
character of an answer as caret text, for example `^[` for ESC, as other `gh` commands do. That client keeps tab,
line feed, vertical tab, carriage return and DEL. Each control character that is left, also one from a workflow file
in `yamlKey` or `environment`, is a JSON escape, for example `\t` or `\u007f`, so that the document cannot move the
cursor or write to a terminal that shows it. A JSON decoder gives back the text that the command read.

The document:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `pullRequest` | object | A ref, `-R` with no ref or `HEAD` selected the commit | The pull request that selected the commit, with `--pr` or its URL, as a pull request object |
| `commit` | object | Never | The commit of the pipeline, as a commit object: the commit that the ref names, or the commit that the pull request selects |
| `pushedWith` | object | The commit has a run, or it did not come in one push with a newer commit | For a commit with no run that came in one push with a newer commit, that newer commit, as a commit object. The text output names the same commit. |
| `runs` | list of run objects | Never | The runs of the commit |
| `otherRuns` | list of run objects | Never | The other runs on the SHA |

A commit object:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `sha` | string | Never | The full SHA of the commit, 40 characters |
| `subject` | string | Never | The first line of the message of the commit |

A pull request object:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `number` | number | Never | The number of the pull request |
| `title` | string | Never | The title of the pull request |
| `url` | string | Never | The address of the pull request on GitHub |
| `state` | string | Never | `open`, `merged` or `closed`, the words of `gh pr view --json state` in lower case. `merged` is after the merge, `closed` is after a close with no merge, and `open` is for an open pull request, also a draft. |
| `baseBranch` | string | Never | The branch that the pull request merges into, for example `main` |
| `headSha` | string | Never | The full SHA of the newest head commit of the pull request, in each state. For an open pull request and for one closed with no merge, it is the `sha` of `commit`. |
| `mergeCommitSha` | string | The pull request is open, or closed with no merge | The full SHA of the commit that the merge put on the base branch, which is the `sha` of `commit` |

A run object:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `id` | number | Never | The ID of the run on GitHub |
| `workflowName` | string | Never | The name of the workflow of the run |
| `workflowPath` | string | Never | The path of the workflow file in the repository, for example `.github/workflows/deploy.yml` |
| `event` | string | Never | The event that started the run, for example `push`, `workflow_run` or `workflow_dispatch` |
| `status` | string | Never | The status that GitHub gives the run, for example `queued`, `waiting`, `in_progress` or `completed` |
| `conclusion` | string | The run has not completed | The conclusion that GitHub gives the run, for example `success`, `failure`, `cancelled` or `skipped` |
| `attempt` | number | Never | The number of the last attempt of the run, from 1. The document holds only the last attempt. |
| `url` | string | Never | The address of the run on GitHub |
| `createdAt` | string | GitHub gives no time | The time when GitHub created the run |
| `startedAt` | string | GitHub gives no time | The time when the last attempt of the run started |
| `endedAt` | string | The run has not completed | The time when GitHub last updated the completed run. GitHub gives a run no end time, and a run that ended was last updated when it ended. |
| `upstream` | object | The run is not under another run | The link of the run to its upstream run, as an upstream object |
| `jobs` | list of job objects | Never | The jobs of the last attempt of the run, in the order in which GitHub lists them |

An upstream object:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `runId` | number | Never | The ID of the upstream run, which is in the same list as the run |
| `rule` | string | Never | The word of the rule that found the link, as [The Rule of a Link](#the-rule-of-a-link) lists it |

A job object:

| Field | Type | Null when | Holds |
| --- | --- | --- | --- |
| `id` | number | Never | The ID of the job on GitHub |
| `name` | string | Never | The name that GitHub gives the job, with its matrix values or the name of its caller job |
| `yamlKey` | string | The command found no job of the workflow file for it, also for a job of a run with no workflow file at the commit | The key of the job in the workflow file, from [the YAML key of a job](design.md#the-yaml-key-of-a-job) |
| `matrixValues` | string | The job is not a job of a matrix, or the command found no matrix values | The matrix values of the job, which the rule of the YAML key reads from the name that GitHub gives the job, for example `1.27, macos`. The job line of a deploy job shows them after ` · `. |
| `environment` | string | The command found no environment for the job | The environment of a deploy job, as the job line shows it after `→`, in the spelling of the file |
| `status` | string | Never | The status that GitHub gives the job, for example `queued`, `waiting`, `in_progress` or `completed` |
| `conclusion` | string | The job has not completed | The conclusion that GitHub gives the job, for example `success`, `failure`, `cancelled` or `skipped` |
| `url` | string | Never | The address of the job on GitHub: the `url` of its run, `/job/` and the `id` of the job |
| `createdAt` | string | GitHub gives no time | The time when GitHub created the job |
| `startedAt` | string | GitHub gives no time | The time when the job started |
| `endedAt` | string | The job has not completed | The time when the job completed |

#### The Rule of a Link

The `rule` of an upstream object is one word for each rule of [the upstream run](#the-upstream-run):

| `rule` | The rule that found the upstream run |
| --- | --- |
| `exact` | Step 1: the run name holds `after run <id>`, and `<id>` is a run of the commit that GitHub created before the run |
| `derived` | Step 3: the candidate that ended last, at or before the time when GitHub created the run |
| `earlier attempt` | Step 4: no candidate ended by then, so the upstream run is the candidate with an attempt above 1 that GitHub created last before the run |

The text output shows the mark `exact` for the first rule, and the mark `derived` for the two others, with the mark
`earlier attempt` beside it for the third. The document gives one word for each rule, so a script can tell apart the
two rules that the mark `derived` shows.

#### Watch a Commit as JSON

```shell
gh pipeline --watch --json --jq '.runs[] | select(.workflowName == "Deploy") | .conclusion' main
```

`--watch --json` prints one document when the pipeline ends, and nothing before it. The watch ends by the rules of
[the end of the watch](#the-end-of-the-watch), and the document is that of its last refresh, with no result line.

- In a terminal too, the watch writes only the document: it does not use the alternate screen and writes no control
  sequence of a terminal.
- A watch that ends with no run of the commit prints the document of its last refresh: with `pushedWith` for a commit
  that came in one push with a newer commit, else with empty lists of runs.
- A refresh that cannot reach GitHub writes its line to the standard error at once, as outside a terminal.
- A watch that stops, at an interrupt or at an answer of GitHub that ends it, prints no document, because a script
  reads a document as the end of the pipeline. Its message goes to the standard error.
- The exit status is that of `--watch`, as [The Result](#the-result) lists it: 1 for the result failure or cancelled,
  and for a watch that stops.

#### Filter the Document

```shell
gh pipeline --json --jq <expression> [ref]
gh pipeline --json --template <template> [ref]
```

`--jq` (`-q`) applies a jq expression to the document and prints what the expression gives. `--template` (`-t`)
formats the document with a Go template. So a script needs no other tool. The command uses the jq and template
packages of [go-gh](https://github.com/cli/go-gh), which are the code of `--jq` and `--template` in `gh`. So an
expression or a template works as with `gh run list --json`, and
[`gh help formatting`](https://cli.github.com/manual/gh_help_formatting) applies. An expression or a template reads
the keys that [The Fields](#the-fields) lists.

```shell
$ gh pipeline --json --jq '.runs[] | select(.workflowName == "Deploy") | .upstream.rule' main
derived
```

```shell
$ gh pipeline --json --template '{{range .runs}}{{tablerow .workflowName (or .conclusion .status) .id}}{{end}}' main
CI       success    30433642
CodeQL   cancelled  30433644
Deploy   failure    30433650
Notify   skipped    30433677
Release  queued     30433681
```

- `--jq` and `--template` need `--json`. With no `--json`, the command prints
  `--jq filters the JSON document, so it needs --json` or `--template formats the JSON document, so it needs --json`
  to the standard error, and exits with 1. With both flags and no `--json`, it prints the message of `--jq`.
- `--jq` and `--template` do not go together. With both, the command prints `give --jq or --template, not both`, and
  exits with 1.
- The command checks the expression or the template before it reads GitHub, also with `--watch`. So a mistake costs
  no call and no wait. An expression that is not valid prints `the jq expression of --jq is not valid: ` and the
  error of jq, and a template that is not valid prints `the template of --template is not valid: ` and the error of
  the parse. The exit status is 1.
- A filter that fails on the document, for example `.runs.id`, prints
  `the jq expression of --jq failed on the document: ` or `the template of --template failed on the document: `
  and the error to the standard error. It prints nothing to the standard output, also not the text that the filter
  made before the error, and the exit status is 1.

A jq expression prints each value that it gives on its own line:

- A string, a number, a boolean or null is raw text, as `jq -r` prints it. Null is an empty line. A whole number prints
  in full, so `.runs[0].id` prints `30433642`.
- An object or a list is JSON. Outside a terminal, each JSON value is on one line with no color. In a terminal, it is
  indented with two spaces and colored, unless `NO_COLOR` is set or `CLICOLOR` is 0. The output is a terminal when
  the standard output is a terminal, or when `GH_FORCE_TTY` is set, as for [`--watch`](#watch-a-commit).

A template prints its text as it is, with the functions that `gh` gives a template: `tablerow`, `tablerender`,
`timeago`, `timefmt`, `truncate`, `hyperlink`, `color`, `autocolor`, `join` and `pluck`, and `contains`, `hasPrefix`,
`hasSuffix`, `regexMatch` and `replace` from sprig.

- `tablerow` fits its table to the width of the terminal, and to 80 columns outside a terminal. A whole number in
  `GH_FORCE_TTY` is the width, for example `GH_FORCE_TTY=120`. A table that the template does not end with
  `tablerender` prints at the end.
- `autocolor` colors only in a terminal that shows color. `color` and `hyperlink` always write their control
  sequences, as in `gh`.
- `timeago` counts from the time when the command prints the text.
- A template reads each number of the document as a float, as in `gh`. So `{{.id}}` of a run prints
  `3.0433642e+07`. `{{printf "%.0f" .id}}`, `tablerow` and `join` print the full ID, `30433642`.

A filter reads the document with each control character of a value as caret text, for example `^[` for ESC, as the
HTTP client of `gh` gives the text of an answer. Tab, line feed, vertical tab, carriage return and DEL stay. So a raw
string of `--jq`, or the text of a template, cannot write an ESC from a workflow file to a terminal. `--json` with no
filter keeps the JSON escapes that [The Fields](#the-fields) tells of.

With `--watch --json`, the filter applies to the document of the last refresh:

- The command prints the filtered text once, when the pipeline ends, and nothing before it.
- A watch that stops, at an interrupt or at an answer of GitHub that ends it, prints nothing to the standard output.
- The exit status is that of `--watch`, as [The Result](#the-result) lists it, or 1 when the filter fails on the
  document.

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
