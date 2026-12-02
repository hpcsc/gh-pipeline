# Follow One Commit Through Every GitHub Actions Workflow

gh-pipeline shows the pipeline of a commit. That is every GitHub Actions run that the commit started, in every
workflow, and which run started which. It also shows where the commit is live now. It is a GitHub CLI extension
first. A web board that a team hosts itself comes after it.

## The Problem

GitHub Actions shows one run at a time. The page of a run shows its jobs and the `needs` lines between them. It
does not show the runs that other workflows started for the same commit.

Many repositories split their work into more than one workflow. This example repository has three:

| Workflow | Starts on |
| --- | --- |
| `ci.yml` | `push` and `pull_request` |
| `deploy.yml` | `workflow_run` of CI, on the default branch |
| `notify.yml` | `workflow_run` of CI and of Deploy, when one of them fails |

To follow one commit from the merge to production, a person opens the CI run. Then they find the Deploy run in the
list, and then the Notify run. The Actions list shows them as three runs with no link between them. GitHub does not
record which run started a `workflow_run` run.

These questions have no answer on one page:

- Did my commit reach production, and when?
- Which run failed, and did the failure stop the deploy?
- How long did each environment take after the merge, and how much of that time did jobs wait for a runner?
- Which commit is live in staging now, and how many commits is it behind the default branch?

## The Words

gh-pipeline uses the words of GitHub, and adds one word for the one concept that GitHub has no word for.

| Word | Meaning |
| --- | --- |
| commit | One commit, by its SHA. |
| workflow | One YAML file in `.github/workflows`. |
| run | One execution of a workflow. |
| job | One job of a run. A matrix gives one job for each value. |
| environment | A GitHub environment that a job names. |
| upstream run | The run whose end started a `workflow_run` run. |
| pipeline | All the runs that one commit started, their jobs, and the links between them. |

## What gh-pipeline Shows

### In the Terminal

`gh pipeline <ref>` prints the pipeline of a commit, a branch, a tag or a pull request. This is the planned output:

```
$ gh pipeline 3f2a1c9
3f2a1c9  Add a retry to the payment client

✓ CI  [push]  6m 00s
    ✓ build                2m 49s
    ✓ test                 1m 43s
  └ ✓ Deploy  [workflow_run]  7m 33s
        ✓ gate               5s
        ✓ staging        5m 22s  → staging
        ✓ production     5m 50s  → production
  └ – Notify  [workflow_run]  skipped
```

`--watch` prints the pipeline again every 15 seconds, until every run ends. `--json` prints the same data for
scripts. Together, they print one JSON document when the pipeline ends.

### On the Board

The board is a web page that a team hosts itself. It has two views:

- **Commits:** a list of the commits on a branch, with the default branch first, and the open pull requests. For one
  commit, a graph
  shows each run as a box with its jobs inside. A line goes from each run to the run that it started. A timeline
  shows the same runs and jobs on one time axis, with the wait for a runner apart from the run time. A details
  panel tells why each run started and links to it on GitHub.
- **Environments:** the live commit in each environment, and in each matrix value of a deploy job. It also shows
  how many commits each environment is behind the branch that it was deployed from.

A switch on the graph shows the rule that found each link. Then a reader can tell a link that GitHub records from
a link that gh-pipeline derives.

## Goals

- **G1:** One command, or one page, shows the full pipeline of a commit.
- **G2:** Each link between runs shows the rule that found it.
- **G3:** The times show the wait and the run time of each job, and the time from the first run to each
  environment.
- **G4:** It works for any repository, with no configuration file.
- **G5:** It is easy to install: `gh extension install` for the CLI, and one binary or one container for the
  board.
- **G6:** The board shows which commit is live in each environment, and how many commits it is behind the branch
  that it was deployed from.
- **G7:** The board shows the newest state on each open page, and tells when its data is old. An operator can check
  that the board works.

## Non-Goals

- It does not start, cancel or re-run anything. It only reads from GitHub.
- It does not store logs. It links to GitHub for them.
- It supports GitHub Actions only, and no other CI system.
- It sends no alerts.
- The first versions have no charts of trends over many weeks.

## Who Uses It

- A developer who merged a change and wants to know where it is.
- An engineer on call who must know which commit is in production.
- A team that maintains its workflows and wants to see how they connect.

## Other Tools

| Tool | What it shows | What it does not show |
| --- | --- | --- |
| The run page of GitHub Actions | One run, its jobs, and their `needs` | Runs of other workflows |
| The deployments page of GitHub | The deployments to each environment | Runs and jobs |
| Hosted dashboards for GitHub Actions | Runs of many repositories, some grouped by commit | The `workflow_run` links, in the ones we checked |
| The `githubreceiver` of the OpenTelemetry Collector | One trace for each run | A chain of runs, which shows as separate traces |
| Workflow visualizers, such as editors for workflow YAML | The jobs of one workflow file | Run data |

## Plan

Each phase gives a tool that people can use.

1. **The `pipeline` package:** the link rules, with tests on recorded API responses from a public demo
   repository.
2. **The CLI:** `gh pipeline <ref>`, with `--watch` and `--json`. It uses the session of `gh` and needs no
   server.
3. **The board:** `gh-pipeline serve`, with SQLite, a GitHub App, webhooks or polls, and the commits view.
4. **The environments view.**
5. **A hosted board,** if people ask for one.

[design.md](design.md) tells how each part works.

## Open Questions

- The license: MIT or Apache-2.0. actionlint, which gh-pipeline uses to read workflow files, is MIT.
- The demo repository: a public repository with the three workflows of the example. It gives the test data, and
  it lets a new user try the board.
