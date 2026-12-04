# How gh-pipeline Finds, Stores and Shows the Runs of a Commit

gh-pipeline is one Go module that builds one binary. The binary has two modes: the CLI (`gh pipeline <ref>`) and
the server of the board (`gh-pipeline serve`). Both modes give GitHub data to one package, `pipeline`, which
finds the links between runs. [proposal.md](proposal.md) tells why the tool exists and defines its words.

## The Parts

```mermaid
flowchart LR
  API[(GitHub REST API)] --> GH["github: REST client"]
  HOOK[GitHub webhooks] --> SRV
  GH --> WF["workflow: reads workflow YAML"]
  GH --> CLI["cli: gh pipeline"]
  GH --> SRV["server: gh-pipeline serve"]
  WF --> PL["pipeline: link rules"]
  CLI --> PL
  SRV --> PL
  SRV --> DB[(SQLite)]
  SRV --> BOARD[The board in a browser]
```

| Package | Job |
| --- | --- |
| `internal/github` | Calls the REST API. Reads every page of a result, and handles rate limits and the token of `gh` or of a GitHub App. |
| `internal/workflow` | Reads a workflow file with actionlint. Finds the YAML key of a job from the name of the job. |
| `internal/pipeline` | Builds the pipeline of a commit from runs, jobs and workflow definitions. It has no I/O. |
| `internal/layout` | Gives each run and job of a pipeline a place on the graph and on the timeline. It has no I/O. |
| `internal/store` | Reads and writes the SQLite database of the server. |
| `internal/server` | Starts the parts of the board for its mode: the webhook receiver, the worker, the backfill, the setup and the sign-in. |
| `internal/view` | The pages of the board, and the live updates of each page. It reads the store, and gets the viewers, the updates and the mark of a branch to backfill from `internal/server`. |
| `internal/poll` | In the poll mode, reads the installations and the repositories of the GitHub App from GitHub, and keeps each change through the keeper of the server. |
| `internal/schedule` | Runs a job of the board at start, on a signal, and again after a fixed wait or after the wait that the job gives. |
| `internal/cli` | The commands. |

`pipeline` and `layout` hold the rules, so they get the most tests. They take plain values and return plain
values. The CLI and the server give them the same input, from the REST API or from the database.

## The Data From GitHub

| Data | REST endpoint | Webhook |
| --- | --- | --- |
| The runs of a commit | `GET /repos/{owner}/{repo}/actions/runs?head_sha={sha}` | `workflow_run` |
| A run, by its ID | `GET /repos/{owner}/{repo}/actions/runs/{run_id}` | `workflow_run` |
| The jobs of a run, each with its steps | `GET /repos/{owner}/{repo}/actions/runs/{run_id}/jobs` | `workflow_job` |
| A job, by its ID, with its steps, for example the deploy job of a deployment | `GET /repos/{owner}/{repo}/actions/jobs/{job_id}` | `workflow_job` |
| The jobs of an earlier attempt, each with its steps | `GET /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{attempt}/jobs` | `workflow_job` |
| A workflow file at a commit | `GET /repos/{owner}/{repo}/contents/{path}?ref={sha}` | None |
| The commits of a push | `GET /repos/{owner}/{repo}/compare/{before}...{after}` | `push` |
| The environments of a repository | `GET /repos/{owner}/{repo}/environments` | `deployment_status`, which names the environment of its deployment |
| The 100 newest deployments of a repository | `GET /repos/{owner}/{repo}/deployments` | `deployment_status` |
| The deployments to an environment | `GET /repos/{owner}/{repo}/deployments?environment={name}` | `deployment_status` |
| The newest status of a deployment | `GET /repos/{owner}/{repo}/deployments/{deployment_id}/statuses?per_page=1` | `deployment_status` |
| The environments that a run waits for, with the people and the teams that can approve each | `GET /repos/{owner}/{repo}/actions/runs/{run_id}/pending_deployments` | `workflow_job`, whose status `waiting` starts the read |
| The reviews of a run: approved or rejected, the reviewer, the comment and the environments, with no time | `GET /repos/{owner}/{repo}/actions/runs/{run_id}/approvals` | `workflow_job`, whose end of `waiting` starts the read |
| The error annotations of a job: the annotations of the level `failure` of the check run of the job, whose ID is the job ID | `GET /repos/{owner}/{repo}/check-runs/{job_id}/annotations?per_page=100` | `workflow_job`, whose completion in the state failure starts the read |
| The statuses of the newest deployment of an environment on a commit, for the time of a review | `GET /repos/{owner}/{repo}/deployments?sha={sha}&environment={name}&per_page=1`, then `GET /repos/{owner}/{repo}/deployments/{deployment_id}/statuses` | None |
| The newest commit of a branch | `GET /repos/{owner}/{repo}/commits/heads/{branch}`, as a SHA | `push` |
| The last commits of a branch, from its newest commit | `GET /repos/{owner}/{repo}/commits?sha={sha}` | `push` |
| The runs of an event since a time, for the branches of the runs | `GET /repos/{owner}/{repo}/actions/runs?event={event}&created=>={time}` | `workflow_run` |
| The commits behind the branch of a deploy, and the 100 newest of them | `GET /repos/{owner}/{repo}/compare/{sha}...{branch}` with no page size: the field `ahead_by` for the count, and the newest 250 commits that GitHub lists, in one call | `push`, which moves the branch |
| The commits between the live commits of two rows of the environments page, and the 100 newest of them, in each direction | `GET /repos/{owner}/{repo}/compare/{base}...{head}` with no page size, once for each direction, when a page asks for it: the field `ahead_by` for the count, and the newest 250 commits that GitHub lists. The board keeps the answers of 200 compares, the two compares of each of 100 pairs of live commits, in memory. | None: two live commits never change, so their comparison never changes |
| The open pull requests | `GET /repos/{owner}/{repo}/pulls` | `pull_request` |
| A pull request, by its number, for `gh pipeline --pr` and for a find of the form of the page of a repository | `GET /repos/{owner}/{repo}/pulls/{number}` | `pull_request` |
| A commit, by a ref: a full SHA, a short SHA, a tag or a branch, for `gh pipeline <ref>`, for the commit of a pull request, and for a find of the form of the page of a repository | `GET /repos/{owner}/{repo}/commits/{ref}?per_page=1`. GitHub answers 422 for a ref that names no commit, and for a short SHA that matches more than one commit. | None |

The CLI uses only the REST API. For one commit with 6 runs of 5 workflows, it makes about 13 calls, and one more for
each reusable workflow that the jobs call, at most 20. That is far below the limit of 5,000 calls each hour for the
token of a user.

## How gh-pipeline Finds Each Link

GitHub records some links. gh-pipeline derives the others from the workflow YAML or from the times of the runs.

| Link | Rule | Kind |
| --- | --- | --- |
| Commit to run | The `head_sha` of the run is the commit, and the event is `push`, `pull_request` or `merge_group`. | Recorded |
| Person to run | The event is `workflow_dispatch`: a person started the run on that commit. | Recorded |
| Run to job | The jobs of the run. | Recorded |
| Job to job | `needs` in the workflow file at the `head_sha` of the run. | From YAML |
| Job to reusable workflow | `uses` in the workflow file. The run lists each reusable workflow in `referenced_workflows`, with its SHA. | From YAML |
| Job to environment | `environment` in the workflow file. See [the environment of a reusable workflow](#the-environment-of-a-reusable-workflow). | From YAML |
| Run or job to concurrency group | `concurrency` in the workflow file, with the values of the run. See [the concurrency group of a run or a job](#the-concurrency-group-of-a-run-or-a-job). | From YAML |
| Waiting run or job to the run or job that holds its group | The newest run or job of the repository, on any commit, whose group has the same name and whose status is `in_progress`, `queued` or `waiting`. See [the run that holds a concurrency group](#the-run-that-holds-a-concurrency-group). | Derived |
| Run cancelled in its wait to the newer run that replaced it | The first run of the repository, on any commit, whose workflow-level group has the same name, created after the run and in the minute before its end. See [a run that a newer run replaced](#a-run-that-a-newer-run-replaced). | Derived |
| Run to run | The run that the text `after run <id>` in the run name of the run names, else the rule in [the upstream run](#the-upstream-run). | Exact, else derived |
| Push to commits | The `push` webhook lists the commits of the push. Only the newest commit gets runs. | Recorded |
| Deployment to job | The `log_url` of the newest status of the deployment, or its `target_url` when the `log_url` is empty, names the deploy job by the path `/<owner>/<name>/actions/runs/<run ID>/job/<job ID>`. | Recorded |
| Environment and matrix values to commit | The newest deployment with the status `success` of the environment and of the matrix values of its deploy job, which the rule of [the YAML key of a job](#the-yaml-key-of-a-job) reads from the name of the job. A deployment with the status `inactive` counts too, when another set of matrix values of the environment, or a deployment of it whose deploy job is to read, holds a deployment with the status `success`, because GitHub writes `inactive` on the earlier successful deployments of the environment. A deployment with no matrix values counts for the environment alone. | From YAML |

The CLI has no `push` webhook. It puts a commit with no runs under the next newer commit that has runs, and marks
that link as derived.

### The YAML Key of a Job

The API gives the name of a job, not its key in the YAML. `workflow` finds the key with these steps:

1. For each job in the YAML, take its `name`, or its key when it has no `name`.
2. Change each `${{ … }}` in the name to a wildcard.
3. For a job of a matrix whose name has no `${{ … }}`, also take the name, a space and a wildcard in brackets.
   GitHub names each job of such a matrix with its matrix values in brackets, for example `analyze (go)` for the
   job `analyze` with `language: [go, javascript]`.
4. For a job that calls a reusable workflow, add ` / ` and a wildcard to each form of steps 2 and 3, and try those
   forms first. GitHub names such a job `<caller name> / <called name>`, and names it `<caller name>` alone when it
   skips the job.
5. The first job, in the order of the YAML, with a form that matches the full name, gives the key. Each character of
   a form other than a wildcard matches only itself.

The wildcards of a job of a matrix also give its matrix values, in the order of the name. The pattern of
`Deploy ${{ matrix.service }} to production` matches the job `Deploy api to production`, so that job has the matrix
value `api`. The wildcard after ` / ` is the name of the job in the called workflow, not a matrix value, and a job
with no matrix has no matrix values. All the jobs of one YAML key, for example the jobs of one matrix, share one box
on the graph and one line in the CLI. A box or a line of more than one job shows the name of the job in the YAML with
each `${{ … }}` taken out, or its key when that leaves no name. A box or a line of one job shows the name that GitHub
gives the job.

The `needs` of a job name keys with no regard to case, as GitHub reads them, and a key named twice counts once.

GitHub keeps the raw name of a matrix job that it skips, for example `Deploy ${{ matrix.service }} to production`.
The pattern still matches that name, and the job has no matrix values.

A job whose name holds only `${{ … }}`, for example `name: ${{ matrix.os }}`, matches every name. The jobs after it in
the YAML then match it first, so they get the key of that job. A job whose name holds more than ten `${{ … }}` matches
no name, so a workflow file cannot make the pattern of a name large.

### The Upstream Run

A run with the event `workflow_run` has an upstream run, but GitHub does not record which run it is. A repository can
name it with the `run-name` of the workflow. GitHub keeps the run name as `display_title`:

```yaml
name: Deploy
run-name: >-
  ${{ github.event_name == 'workflow_run'
      && format('Deploy after run {0}', github.event.workflow_run.id)
      || 'Deploy' }}
```

`pipeline` finds the upstream run with this rule:

1. When the run name holds the lower-case text `after run `, then digits, the first such text names the run with that
   ID. The ID ends at the first character that is not a digit. When the named run has the same `head_sha` and GitHub
   created it before the run, it is the upstream run, whatever its status and its workflow. The rule is "named in
   run name", and the link shows "exact".
2. Else, the candidates are the runs with the same `head_sha` and the status `completed`. Their workflow must be in
   the `on.workflow_run.workflows` list of the workflow of the run.
3. The upstream run is the candidate that ended last, at or before the time when GitHub created the run.
4. When no candidate ended before that time, a person re-ran the upstream run, and the API shows only its last
   attempt. A re-run keeps the `created_at` of its first attempt. The upstream run is then the candidate with an
   attempt above 1 that GitHub created last before the run. The link shows "earlier attempt".
5. When there is no candidate, the run has no upstream run on this commit. The graph puts it at the start, with
   the label "upstream run not found".

Steps 2 to 5 are the derived rule. A run gets the derived rule when its run name holds no `after run ` with digits,
holds the text in another case, or has digits that do not fit an int64. It also gets the derived rule when its run
name names a run of another commit, the run itself, or a run that GitHub created after the run. A link to the run
itself or to a later run can make a loop in the tree. Only a run with the event `workflow_run` reads its run name, so
a `workflow_dispatch` run of the workflow above gets the run name `Deploy` and stays a manual run. A workflow with no
`run-name` gives a `workflow_run` run the workflow name as its run name, not the subject of the commit.

The named run needs no status, so the link holds while a person re-runs the named run. It needs no upstream workflow
either, so the link holds when the workflow file of the run is not at the commit. The store of the board keeps the
run name of each run, so the board links a run to the run that its run name names, as `gh pipeline` does.

A `workflow_run` run has the `head_sha` of its upstream run when the upstream run is on the default branch. When the
upstream run is on another branch, for example the run of a pull request, GitHub gives the `workflow_run` run the SHA
of the newest commit of the default branch. Its run name then names a run of another commit, so the derived rule can
link the run to a run of the newest commit, which did not start it. The tests on the demo repository must check the
case where the default branch gets a newer commit during the upstream run.

The derived rule fails when two candidates end in the same few seconds. The run name makes that link exact.

### The Environment of a Reusable Workflow

A reusable workflow often names its environment from an input, for example
`environment: ${{ inputs.environment }}`. `workflow` then reads the value from the `with` of the caller job. When
the value is also an expression, the job shows no environment.

The CLI reads each reusable workflow that a caller job calls through the contents endpoint, once:

- `./.github/workflows/<file>` from the repository of the run, at the commit.
- `<owner>/<repository>/.github/workflows/<file>@<ref>` from that repository, at that ref, on the host of the session
  and with its token. The CLI does not read `referenced_workflows` of the run, so a tag or a branch that moved after
  the run gives the file as it is now.

A writer of the repository controls the uses values, so the CLI reads no uses value of another form: a path outside
`.github/workflows`, a path with `..`, a file that does not end in `.yml` or `.yaml`, no ref for another repository,
or an owner or a repository with characters other than letters, digits, `-`, `_` and `.`. Of the uses values of the
two forms above, it reads at most 20, the first in sorted order. The called name finds the called job with the rule of
[the YAML key of a job](#the-yaml-key-of-a-job).

### The Concurrency Group of a Run or a Job

A workflow file can name a concurrency group with the key `concurrency`, for the whole workflow or for one job. GitHub
runs one run or one job of a group at a time, and gives the run or the job that waits the status `pending`. GitHub
records no name of a group: no field of a run or a job in the REST API or in the GraphQL API names it. So the board
finds the name in the workflow file that the store keeps for the run, at each read of the page of a commit. The store
keeps no group, and `gh pipeline` shows none.

- The group of a run comes from the workflow-level key `concurrency`, as a text or as its `group`. A file with no such
  key, or a key with no `group`, gives the run no group.
- The group of a job comes from the key `concurrency` of the YAML job that its name matches, with the rule of
  [the YAML key of a job](#the-yaml-key-of-a-job). The workflow-level key gives a job no group.
- The board reads no key `concurrency` of a reusable workflow, so a job of a reusable workflow, for example
  `deploy / roll-out`, gets no group: it can wait for the group of its caller job or for a group of its own. A caller
  job that GitHub names with its name alone, for example `deploy`, gets the group of its key.

`workflow` puts the value of each `${{ … }}` of the key in its place. It knows these values of a run:

| Value | Value of the run |
| --- | --- |
| `github.workflow` | The key `name` of the workflow file, or the path of the file when it has no name |
| `github.event_name` | The event |
| `github.run_id`, `github.run_attempt` | The ID and the attempt |
| `github.actor` | The login of the actor |
| `github.repository`, `github.repository_owner` | The full name of the repository, and its owner |
| `github.sha` | The SHA of the commit, for the events `push` and `workflow_dispatch` |
| `github.job` | The key of the YAML job, in the key of a job |
| `github.ref`, `github.ref_name`, `github.ref_type` | For a run of `push`, `workflow_dispatch`, `schedule` or `workflow_run` with a head branch: `refs/heads/` and the head branch, the head branch, and `branch`. A `push` run of a file whose push trigger names a tag filter and no branch filter gets `refs/tags/` and the head branch, the head branch, and `tag` |
| `github.head_ref`, `github.base_ref` | An empty text, for an event other than `pull_request` and `pull_request_target`. For those two events, `github.head_ref` is the head branch |
| `github.event.pull_request.number`, `github.event.number` | Null, for an event whose name does not start with `pull_request`. The payload of `pull_request_review` and `pull_request_review_comment` holds the pull request too |
| `inputs.<name>` | Null, for an event other than `workflow_dispatch` and `workflow_call` |

`github.workflow` comes from the file, not from the run. The field `name` of a run in the REST API is its run name when
the file sets `run-name`, and the board keeps that field as the name of the workflow of the run.

The store keeps the head branch that GitHub gives each run as `head_branch`, for every event. For a run of a tag push,
GitHub gives the tag as the head branch, and the run gives no ref. So the board takes the head branch of a `push` run
as a tag only when the push trigger of its workflow file names `tags` or `tags-ignore`, and no `branches` or
`branches-ignore`. A run of a tag push whose file also runs for branches, or names no filter, and a manual run on a
tag, get `refs/heads/` and the tag as `github.ref`. With these values, the key
`${{ github.workflow }}-${{ github.head_ref || github.ref }}` gives `CI-feature/retry` for a `pull_request` run of the
head branch `feature/retry`, and `CI-refs/heads/main` for a push on `main`.

The board reads no pull request of a run. So for a `pull_request` run, `github.ref`, which GitHub sets to
`refs/pull/<number>/merge`, and `github.base_ref` stay unknown. For a `pull_request_target` run, `github.ref`, which
is the base branch, and `github.base_ref` stay unknown.

Every other value is unknown, for example `github.ref` of a run of any other event or of a run with no head branch,
`github.sha` of a pull request run, an input of a manual run, `vars`, `secrets`, `matrix`, `needs`, `strategy`, and a
field of `github.event` other than the number of a pull request. An unknown value gives no name only when the evaluation
reaches it: with the event `push`, `${{ github.event.pull_request.number || github.run_id }}` gives the ID of the run. A
group with no name names the first unknown value that the evaluation reaches.

The evaluation follows the expressions of GitHub:

- The literals are a text in single quotes with `''` for one quote, a number, `true`, `false` and `null`.
- `||` gives its first operand that is not `false`, `''`, `0` or `null`, else its last. `&&` gives its first operand
  that is one of these, else its last. `!` gives the negation, and brackets group.
- `==`, `!=`, `<`, `<=`, `>` and `>=` compare two texts with no regard to case, and values of other types as numbers.
  Beside a value that is not a text, a text that is no number makes each comparison false, except `!=`.
- An index in square brackets names a property, as a dot does.
- `format`, `contains`, `startsWith` and `endsWith` work as GitHub documents them, the last three with no regard to
  case. Any other function, a format with a brace that is not closed or a place with no argument, and a function with
  the wrong count of arguments give no name.
- A number shows as GitHub writes it, with at most 15 significant digits, for example `1E+20`. `true` and `false` show
  as `true` and `false`, and null as an empty text.

Any writer of a repository controls its workflow files, and the board evaluates the keys at each read of a page. So a
key longer than 1,000 bytes gives no name, and an evaluation that makes a text longer than 1,000 bytes stops, and the
group has no name. A key that actionlint cannot parse, and a key that gives an empty text, give no name either.

### The Run That Holds a Concurrency Group

GitHub records no run that holds a concurrency group. A run or a job that waits has the status `pending`, and no field
of a run or a job in the REST API or in the GraphQL API names the run or the job that it waits for. The docs of GitHub
say that one run or one job of a group runs at a time, and that a group name has no regard to case. So the board finds
the holder with a rule of its own, in `pipeline`:

1. The candidates are the runs of the repository that the store holds, on any commit and any branch, with the status
   `in_progress`, `queued` or `waiting`: the runs that passed their wait. The store gives the 100 newest of them by
   creation, each with its jobs and with the groups that the workflow file kept for the run gives the run and its jobs,
   with the values of the run on its own commit.
2. A candidate run holds the group of a wait when its workflow-level group has the same name, with no regard to case.
   A job of a candidate holds it when its own group has that name and its status is `in_progress`, `queued` or
   `waiting`. The docs of GitHub do not say that a workflow-level group and a job-level group of the same name are one
   group; the rule takes them as one, so a run can hold the group of a job, and a job the group of a run.
3. A waiting run never holds its own group, and no job of it does. A waiting job never holds its own group, and its run
   does not hold it through its workflow-level group, but another job of its run can.
4. Of more than one run or job that holds the group, the holder is the one that GitHub created last: the creation time
   of the job for a job, and of the run for a run, then the higher ID.
5. A group with no name, and a run or a job with no group, have no holder. A job of a reusable workflow has no group,
   as the section above tells, so it holds none.

The board reads the candidates from its store, once for each read of the page of a commit, and only when the selected
commit has a run or a job that waits. It reads nothing new from GitHub. So a run that holds the group on a commit that
the store does not hold, for example on a branch that the board does not keep, is not found, and neither is a run
beyond the 100 newest runs of the repository that passed their wait. The wait then shows "Waits for a concurrency
group". A job that GitHub cancelled in its wait shows its state, with no link to another run. A run that GitHub
cancelled in its wait links to the newer run that replaced it, as the next section tells. `gh pipeline` shows no holder.

The board shows no details of the other runs on a SHA, so a holder whose event puts it among them, for example a
`schedule` run, links to its run on GitHub, or to its job on GitHub when a job holds the group. A `workflow_run` run
that such a run started is among the other runs too, but the board reads no other run of the commit of a holder, so it
links such a run, or a job of it, to its details, and the page of its commit answers that address with 404.

#### A Run That a Newer Run Replaced

By default, GitHub keeps at most one run of a concurrency group in the status `pending`, and a newer run of the group
cancels it. GitHub records no reason for that cancel. The cancelled run has the conclusion `cancelled` and no job, so
it has no check run and no annotation, and no field of the run names the newer run. So the board finds the newer run,
the replacement, with a rule of its own, in `pipeline`, from the times that GitHub gives the runs:

1. A run that completed `cancelled` with no job ended in its wait for its concurrency group. A run with a job, a run
   that did not end `cancelled`, and a run whose group has no name have no replacement.
2. The replacement is the first run of the repository by creation, on any commit and in any state, whose
   workflow-level group has the same name with no regard to case, that GitHub created after the run, at or before its
   end, and at most one minute before its end. Of two runs created at the same time, the one with the lower ID comes
   first, and it comes after the run only when its ID is higher. A job-level group of the same name does not make a
   run the replacement.
3. The span of a run that ended in its wait and whose group has a name goes from one minute before its end, or from
   its creation when that is later, to its end. For the runs of the selected commit that have a span, the board reads
   the candidates from its store: the 100 newest runs of the repository that GitHub created in the span of each run.
   It reads each candidate once, also a run in the spans of two runs, each with the groups that the workflow file kept
   for it gives it, with the values of the run on its own commit.

The minute is the board's own bound, from the runs that GitHub cancelled in their wait on PostHog/posthog on
2026-12-03: each ended 1 to 2 seconds after GitHub created the next run of its group. A newer run on a commit that the
store does not hold is not found, and neither is a newer run beyond the 100 newest runs of the span of the run. The
run then shows its run time, with no link.

The board does not read the key `queue`. With `queue: max`, GitHub keeps up to 100 runs of a group `pending` and
cancels none for a newer run, so a run of such a group that a person cancelled in its wait, in the minute after GitHub
created a newer run of its group, shows "Replaced by a newer run" all the same. A run that a newer run cancelled after
GitHub created a job of it, for example with `cancel-in-progress`, has a job, so it shows "cancelled": the board reads
no annotation of its jobs. The board shows no details of the other runs on a SHA, so a replacement whose event puts it
among them, for example a `schedule` run, links to its run on GitHub. A `workflow_run` run that such a run started links
to its details, and the page of its commit answers that address with 404, as for a holder. `gh pipeline` shows no
replacement.

### Runs That Have the SHA but Do Not Belong to the Pipeline

GitHub runs some events on the newest commit of the default branch, not on the commit that the event is about. A comment
on a pull request starts an `issue_comment` run with the SHA of the default branch, not the SHA of the pull
request. These events go to a separate list, "other runs on this SHA":

- `issue_comment`, `pull_request_review`, `pull_request_review_comment`
- `schedule`
- `dynamic`, which GitHub uses for Dependabot and for the default setup of code scanning

### Re-runs

A re-run keeps the ID of the run and adds an attempt. The list of runs shows only the last attempt. The CLI shows
that attempt and its number. The server keeps every attempt, because each attempt sends its own `workflow_run`
webhook.

### Links That GitHub Does Not Give

A run that another repository starts, through `repository_dispatch` or through the API, has no link to the run
that started it. gh-pipeline shows such a run with its event, and no upstream run.

A reusable workflow in another repository needs read access to that repository. Without access, GitHub answers 404,
or 403 for a policy of the organization, and the job shows no environment.

## The CLI

```
gh pipeline [ref | <URL of a pull request> | --pr <number>] [--watch] [--json] [--jq <expression> | --template <template>]
```

- A ref is a SHA, a branch or a tag. Without a ref, a URL or `--pr`, the CLI uses `HEAD` of the local repository.
  `--pr` takes the number of a pull request. The CLI does not take `#54`, because bash reads an unquoted `#` as the
  start of a comment.
- The URL of a pull request selects the repository and the host that it names, over the local clone, `-R` and
  `GH_REPO`. The host must be a host that `gh` knows, because `gh` gives `GH_ENTERPRISE_TOKEN` to every host that is
  not `github.com`. `--pr` reads the pull request in the repository of the local clone, of `-R` or of `GH_REPO`.
- Before the merge, a pull request gives its newest head commit. After the merge, it gives the commit that the
  merge put on the base branch of the pull request, and the output names both commits. A pull request closed with no
  merge gives its last head commit.
- The CLI uses [go-gh](https://github.com/cli/go-gh) for the host and the token of the `gh` session, so it works
  with GitHub Enterprise Server too. It gives the HTTP client of go-gh to go-github.
- The CLI keeps each parsed workflow file in the cache folder of the user, by the SHA of the file.
- `--watch` prints the pipeline again every 15 seconds. It ends after three refreshes in a row with no run queued or
  in progress. One refresh is not enough, because GitHub creates a `workflow_run` run some seconds after its upstream
  run ends. When every run ended more than one minute before a refresh, it ends at once.
- While the commit has no run, `--watch` waits up to 5 minutes for the first run.
- At its end, `--watch` prints the result of the pipeline and the time from the first queued run to the end of the
  last job. The exit status is 1 when a run failed or was cancelled, and 0 when every run passed or was skipped, or
  when the commit has no run. The other runs on the SHA do not count.
- `--json` together with `--watch` prints one JSON document, when the pipeline ends. `--jq` and `--template` filter
  the JSON with the jq and template packages of go-gh, as other `gh` commands do.

## The Server

`gh-pipeline serve` starts the board. The address of the board selects how the board reads GitHub:

| `serve` gets | The board reads GitHub with | It learns of changes from |
| --- | --- | --- |
| An address that GitHub reaches | The GitHub App of the board | Webhooks |
| An address that only the browsers of the team reach | The GitHub App of the board | Polls, as [poll mode](#poll-mode) tells |
| No address | The token of the `gh` session | Polls, as [local mode](#local-mode) tells |

A board with a GitHub App always needs an address, because GitHub sends the browser back to that address after the
setup and after each sign-in. So a start with no address is the local mode. With an address, the operator selects
webhooks or polls, and can change the choice later with no loss of data. A board with a GitHub App keeps its data in
a folder that the operator names.

### The GitHub App

Each board with an address uses its own GitHub App. The App has read-only permissions:

| Permission | Use |
| --- | --- |
| Actions | Runs, jobs, and the `workflow_run` and `workflow_job` webhooks |
| Checks | The error annotations of a failed job, from the check run of the job |
| Contents | Workflow files, compares, and the `push` webhook |
| Deployments | Deployments, and the `deployment_status` webhook |
| Pull requests | Open pull requests, and the `pull_request` webhook |
| Metadata | Repositories, which every App needs |

The setup page of the server uses the
[manifest flow](https://docs.github.com/en/apps/sharing-github-apps/registering-a-github-app-from-a-manifest).
Before the setup, the server writes a setup link to its log: the address of the setup page with a random value that
changes at each start. Only the setup link shows the button of the setup page, because the pages are open to
anyone who reaches the address of the board before viewers sign in. The user clicks one button, and GitHub creates a
private App with these permissions and webhooks.

GitHub installs a private App only on the account that owns it. A field of the setup page names the organization
that owns the App. Without an organization, GitHub creates the App for the account of the user who clicks.

GitHub then sends the browser back to the server with a code. The server sends the code to GitHub and gets the ID,
the slug, the client ID, the client secret, the private key and the webhook secret of the App. The server writes them
to `app.json` in its data folder, with mode `0600`. At each start, the server reads `app.json`, and the setup stays.
A board with webhooks needs the webhook secret to check a delivery, so its setup does not end without one, and its
start stops when `app.json` holds none. A board in poll mode needs no webhook secret.
[server.md](server.md) tells an operator how to start the server and set up the App.

### Webhooks

```mermaid
sequenceDiagram
  participant GitHub
  participant Receiver
  participant Store
  participant Worker
  participant Board
  GitHub->>Receiver: POST /webhooks
  Receiver->>Receiver: check X-Hub-Signature-256
  Receiver->>Store: write the delivery
  Receiver-->>GitHub: 202 Accepted
  Worker->>Store: read the next delivery
  Worker->>Store: write the run, job, push or deployment
  Worker->>Board: send an update to the pages of that repository
```

- The receiver refuses a delivery with no valid signature.
- The worker writes each change only once. The key is the delivery ID, and then the run ID and attempt, the job
  ID, or the deployment ID.
- GitHub can send events out of order. A write keeps the newer state: `completed` wins over `in_progress`, and
  `in_progress` wins over `queued`.
- GitHub does not send a failed delivery again by itself. At start and every 10 minutes, the server reads the
  tries of GitHub to send the deliveries of the App, and asks GitHub to send again each failed delivery that the
  store does not hold.
- When a user installs the App on a repository, the worker reads the last 50 commits of the default branch. It
  also reads their runs through the REST API.
- When a viewer selects a branch other than the default branch for the first time, the backfill of the branch reads
  the last 50 commits of that branch, with their runs, and keeps them as the commits of the branch. Commits from before the install
  of the App then show too.
- Every 5 minutes, the worker reads again each run that stays `queued` or `in_progress` for more than one hour.

### Poll Mode

A server inside a private network gets no webhooks, because GitHub cannot reach it. The board still has an address
that the browsers of the team reach. The setup and the sign-in work, because GitHub sends both back to that address
through the browser of the user. The operator starts such a board with `gh-pipeline serve --poll`. In poll mode, the
setup page creates the App with its webhook turned off and with no event, and the server does not ask GitHub to send
a failed delivery again. The receiver still keeps a signed delivery, so a delivery that comes in is not lost.

- At start and every minute, the server reads the installations of the App and the repositories of each from the
  REST API, because no `installation` or `installation_repositories` webhook comes. The store keeps the listed set: a
  repository that GitHub no longer lists leaves the store, and a read that fails changes nothing. A read that adds a
  repository starts its backfill at once.

- A pass of the poll reads each repository of the store, one at a time and one request at a time, except the jobs
  and the workflow files of the runs of a commit, which it reads up to 8 at the same time. It starts a pass at start,
  and then after a wait, at least 15 seconds after the end of the pass before it. For each repository, it reads the SHA of
  the newest commit of the default branch, with the SHA that it read before; the 100 open pull requests that GitHub
  updated last; the newest 100 runs, and the runs in progress, which hold a run that someone runs again; for each run
  that the store holds as not completed, the jobs of its last attempt, and the run itself when neither list holds it;
  each open pull request of the store that the open list leaves out, alone, one time; the 100 closed pull requests
  that GitHub updated last; the SHA of the newest commit of each branch of a live deployment, with the SHA that it read
  before; the newest status of each deployment that has not ended; and the 100 newest deployments. Each list asks with
  the ETag of the answer before. When nothing changed, GitHub answers 304,
  and a 304 answer does not count against the rate limit. The first pass after a start asks with no ETag, so it gets
  what changed while the board was stopped.
- When an answer changed, the poll keeps the change as the worker keeps the change of a delivery: a push from the
  newest commit that the store holds, a pull request that opens, changes, closes or merges, each run and job at the
  newer state, a new deployment and a new status, with the reads of a new live commit, and a new count of the commits
  behind of the live deployments of a branch whose newest commit changed. The new state of a run not completed waits for
  the keep of its jobs. A refused read that a change needs
  marks the repository to backfill, as for a delivery. Every page gets the same updates as with webhooks, within 60
  seconds while a pass ends within 44 seconds and the poll waits 15 seconds between two passes.
- The poll stays within the rate limit of each installation, which all its repositories share. After each pass, it reads
  the rate limit of each installation whose repositories it read, a read that GitHub counts against no limit, and counts
  the calls that GitHub counted for the reads of that installation in the pass. Each installation then waits the longest
  of 15 seconds and the time that spreads the calls left above one fifth of its limit over the time to the reset, if
  each next pass counts as many calls, and a pass reads only the installations whose wait has ended. The first read of a
  repository asks with no ETag, so its calls do not count. The fifth that the poll leaves unused is for the backfill and
  for a pass that finds more changes. A refusal for a used-up limit stops the reads of that installation until the time
  that GitHub gives, and the other installations go on. A wait of more than 45 seconds goes to the log, because a change
  can then take more than 60 seconds to show.
- The poll reads the deployments of each repository. A deployment of the 100 newest is new when its ID is greater than
  the ID of each deployment that the store holds for its environment, or, for an environment of which the store holds
  none, when it is among the 10 newest of it. The poll reads the newest status of each new deployment, keeps each of
  them, oldest first, also one older than a newer success of its environment, because each matrix value of a deploy
  job has its own live deployment, and then follows
  the newest status of each deployment that has not ended, with an ETag of its own: one with no status, or with the
  status `queued`, `pending`, `waiting` or `in_progress`. For each branch of a live deployment, it reads the SHA of the
  newest commit, and a new SHA reads again the commits behind of each live deployment of that branch, as a push
  delivery does. A pass follows at most 50 deployments not ended and reads at most 50 branches, the newest first. The
  poll reads no later status of a deployment that ended, for example `inactive` after `success`, so in poll mode and
  in local mode such a status does not show, where with webhooks it does.
- The backfill and the repair of stuck runs work in the same way with webhooks, in poll mode and in local mode.

### Local Mode

A developer who runs the board on their own machine needs no GitHub App, no address and no certificate. With no
address, `gh-pipeline serve` starts the local mode:

- The board shows the repositories that the developer names at the start. With no name, it shows the repository of
  the clone in the current folder, as the CLI does.
- One board of the local mode shows the repositories of one host. The store keys a repository by its ID and the
  pages key it by owner and name, and two hosts can give the same ID or the same owner and name. Names on two hosts
  stop the start.
- The server reads each repository with the token that `gh` holds for the host, as the CLI does, and sends the
  token only to the API of that host. When `gh` holds no token for the host, or the token cannot read a repository,
  the server does not start. The server keeps the token in its memory and reads it from `gh` again before its next
  request after GitHub refuses it, and before the first request 15 seconds or more after the last read. While GitHub
  refuses the token, or `gh` holds none, each page says so. So a new `gh auth login` takes effect with no restart, and
  so does a `gh auth logout`, also when GitHub keeps accepting the token that `gh` no longer holds. The server runs
  `gh auth token` for each read, because go-gh reads the config file of `gh` once in a process.
- The board backfills each repository, and polls it as in [poll mode](#poll-mode), with the token that `gh` holds for
  the host. The pages get the same updates: a new run or job shows on an open page within 60 seconds after GitHub
  records it.
- The token of a person has a rate limit of 5,000 requests each hour, and the other `gh` commands of that person
  use the same limit. So the board leaves one half of the limit unused. The poll spreads its calls above that half
  over the time to the reset, as the poll mode does with one fifth. Every read of the board, the backfill too, stops
  when the calls left reach that half, until the reset: the board reads the rate limit from the headers of each answer
  of GitHub, and refuses its own reads before GitHub sees them. The backfill is not paced, so without the stop the
  first backfill of a few busy repositories could use more than half of the limit.
- The server answers only on the loopback address. It refuses to start on a listen address that another machine
  can reach.
- No viewer signs in, and the board has no setup page.
- With no data folder named, the server keeps its data in the folder `gh-pipeline` of the cache folder of the
  account (`os.UserCacheDir`). The store of the local mode holds only data that the backfill can read again, so a
  cache folder is enough.
- When the data folder holds `app.json` and the start has no address, the server does not start, and the message
  says that the board needs its address. So a board for a team never starts in the local mode by mistake.
- The store of the local mode holds exactly the repositories that the start names, so a repository that the start no
  longer names leaves the store with its data. A store that holds an installation of a GitHub App also stops a start
  with no address. `app.json` can be gone while the store of a team stays, for example after a new setup, and a start
  in the local mode would then remove the repositories of the team.

### The Store

The store keeps only what GitHub sent. `pipeline` derives every link each time a page asks for a commit. Then a
change to a rule applies to old data too. In the same way, the store keeps the name of the deploy job of a deployment
and the workflow file of its run, and no matrix value: each read of the deployments gives each deployment its matrix
values, with the rule that finds the YAML key of a job.

The store keeps the newest state of each run, job and deployment. It is not a log of events, for three reasons:

- GitHub keeps the facts, and the board makes no decisions of its own. A log of events adds no record that GitHub
  does not have.
- The poll mode and the backfill read states from the REST API, not events. A log then holds events that the
  worker derives from the difference between two states.
- Webhooks come in no fixed order, and can come twice. A write that keeps the newer state handles both cases, as
  [Webhooks](#webhooks) tells.

The board can later record actions of its own users, for example a note on a run. Only the board knows those
decisions, so an event log is then a good record for them.

| Table | Key | Holds |
| --- | --- | --- |
| `installations` | installation ID | The account |
| `repositories` | repository ID | The installation, the full name, the default branch |
| `pushes` | repository, `after` SHA | The `before` SHA, the ref, the SHAs of the commits |
| `commits` | repository, SHA | The subject, the author, the time |
| `workflows` | repository, path, SHA of the file | The parsed workflow file |
| `runs` | run ID, attempt | The workflow path, `head_sha`, event, head branch, status, conclusion, times, run name, actor |
| `jobs` | job ID | The run and attempt, the name, status, conclusion, the time that GitHub created the job, the times of its start and its end, and of a completed job the number and the name of its failed step and the count of its steps |
| `job_annotations` | job ID | The first 10 error annotations that the board read for the job, each with its message, and its path, line and address when it names a file, and the count of the other error annotations of the read |
| `approvals` | run ID, attempt, environment | The people and the teams that can approve the deploy, whether the newest read lists the environment as pending, and the newest review: approved or rejected, the reviewer, the comment and the time |
| `deployments` | repository, deployment ID | `environment`, `sha`, `ref`, `created_at`; of the newest status, `status`, `status_id` and `status_at`; of the commits behind the branch, `commits_behind` and `on_branch`; and of the deploy job, `job_id`, `job_name`, `run_id`, `workflow_path` and `workflow_blob_sha` |
| `newest_commits_behind` | repository, deployment ID, position | The SHA, the subject and the author of one of the 100 newest commits behind of the deployment, newest first, from the read that counted them |
| `deliveries` | delivery ID | The event, the payload, the time of receipt and of the work |
| `branches` | repository, name | Whether it is the default branch, the time of its newest run of a push or a manual run, and the time of the newest mark of the branch to backfill and the time that its newest backfill finished |
| `branch_commits` | repository, branch, SHA | Nothing more: the commit is a commit of the branch, which the backfill of the branch kept |
| `opened_commits` | repository, SHA | The time that a find of the form kept the commit as an opened commit, and the time that the backfill of the commit kept its runs. The store keeps at most 100 for each repository, and the removals of commits leave them |

The database is SQLite in WAL mode, through `modernc.org/sqlite`. That driver needs no cgo, so the release
binaries stay static. The server deletes runs older than 90 days. A flag changes that number.

The server keeps each delivery for 14 days, and then deletes it. The deliveries help to debug a webhook, and to
process the payloads again after a fix in the worker.

### Who Can See a Repository

A viewer signs in with GitHub, through the same App. The server shows a repository only when the API lists it for
that user in the installation. The server keeps that answer for 10 minutes.

In local mode, no viewer signs in. Only the person at the machine reaches the loopback address, and the board shows
only the repositories that the token of that person can read.

### The Note of Failed Reads

The board records the outcome of each read that its backfill, its worker, its poll and its read of the rate limit make
from GitHub. The record, `github.Reads`, gives a transport for the HTTP client of these jobs, and sorts each answer
that comes through that transport into one of three outcomes:

- A success: a status below 400, or 404, 409 or 422. GitHub gives 404, 409 and 422 for a branch, a commit or a
  repository that it does not hold, so GitHub answered.
- A failure: no answer, also at the end of the timeout of the read, or a status of 500 or above.
- Neither: any other status, and a read that the board cancels.

While the newest success or failure is a failure, or while a rate limit stops the reads, each page of a repository
shows a note with the time of the last success. Each start and each end of that state, and each new time of a refusal,
sends an update to each open page of each repository, as the message of a problem with the token of `gh` does.

- The transport of the record sits under the token transports and under the stop of the local mode at one half of the
  rate limit. So a missing token and a refusal of that stop never reach it. A refused token reaches it as an answer of
  401, which changes nothing. A refused token has its own message, and a rate limit is not a failure of the
  connection.
- The reads of the setup, the sign-in, the list of the repositories of each viewer, the installations, the
  redelivery, the comparison of two rows and the find of the form of the page of a repository stay outside the record. Each has its own message or log line, and a refusal of the token of a viewer or
  of the App says nothing about the data of a repository.
- The board has one record for all its repositories, because their reads go to one API host, with one App or one
  token.
- The record keeps its times, a flag and a refusal in the memory of the board, and nothing in the store. After a start,
  the note gives the time of the start until a read succeeds.
- With webhooks, the board reads only when a delivery or a backfill needs it. So `connectionChecker`, a job in its own
  `schedule.Loop`, reads `GET /rate_limit` one minute after the newest read that succeeded or failed, counted from the
  start, with the client of the first repository of the store and through the transport of the record. GitHub counts
  that read against no limit. The loop takes its wait from the time of the newest read, so a board whose poll reads
  every 15 seconds makes no such read, and a board with webhooks and no delivery shows and ends the note within 2
  minutes.
- That read is also where the board learns of a refusal of the rate limit. GitHub refuses a read of the data with 403 or
  429, and go-github then refuses the later requests of the same client before its transport, so the record sees few of
  those refusals and they change nothing. The job records the refusal with `Reads.RecordRefusal` when the stop of the
  local mode refuses its read, or when the rate limit that it reads has no calls left above the share that the board
  leaves unused: none with webhooks, one fifth in the poll mode and one half in the local mode, the shares of the pace
  of the poll and of the stop of the local mode. The refusal holds until its time, also through successful reads before
  it, and the note gives that time. The job makes no read before that time, so its reads of the rate limit, which hold
  no data, do not move the time of the data in the note. With a GitHub App, the job reads the rate limit of the
  installation of the first repository only, so a used-up limit of another installation shows no note.

### The Health and the Metrics

- `health` answers `GET /health` and `metrics` answers `GET /metrics`, in each mode. `Server` adds both routes in each
  constructor, and with a GitHub App `needsSignIn` frees the two exact paths from the sign-in. In the local mode,
  `ServeHTTP` refuses a host that is not a loopback host before any route, as for every path.
- `health` reads the repositories of the store with `Store.Repositories`, and `Reads.TimeSinceLastSuccess`: the time since
  the newest success of the record, or since the start of the board while no read succeeded. The part of GitHub works
  when that time is 10 minutes or less, or when the store reads and holds no repository, because such a board reads
  nothing. The store runs in WAL mode, so the read does not wait for a write.
- `metrics` writes the text format of Prometheus 0.0.4 with no new module: `Reads.TimeSinceLastSuccess` in whole seconds,
  `Reads.FailureCount`, the failures of the record since the start, and with a GitHub App the count of failed
  deliveries of the `receiver`. The receiver counts each request after the end of the setup that it does not answer
  with 202, with an atomic counter that the metrics read from another goroutine. The local mode has no receiver, so
  its metrics have no line of failed deliveries.
- `metrics` also writes the calls left and the reset of each rate limit that the board reads the data of its
  repositories with. With a GitHub App, `github.RateLimits` keeps the newest rate limit of each installation.
  `clients.ForRepository` puts the transport of that record for the installation of the repository under the transport
  of the installation token, and over the transport of the record of the reads. So the record sees each answer of the
  backfill, the worker, the poll, `connectionChecker` and `onDemandCalls`, which makes the calls of the comparisons and of
  the finds, with the installation of the client, and the five builders of clients share it. The transport reads the `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset`
  headers of each answer by the one rule that `RateLimitStop` also uses, and reads no request header and no body.
- ghinstallation sends its request for an installation token through the same transport, to
  `/app/installations/{id}/access_tokens`, signed by the key of the App and not with the token of the installation.
  So the record skips each request under `/app/`. It also skips each answer of 401, as the stop of the local mode does,
  because GitHub gives the answer of a refused token the rate limit of a request with no token.
- The local mode has one token, and its stop at one half of the rate limit already reads the headers of each answer of
  that token. So `metrics` reads `RateLimitStop.Newest`, and its lines have no label.
- Both records keep the newest answer in the memory of the board until the next start, also after the reset, and make
  no call to learn a rate limit. So a rate limit that no answer gave has no line. The App as itself, the read of the
  installations and the user token of each viewer read outside these transports, and give no line. The label names an
  installation by its ID only.
- The record counts a failure under the lock of its times. Neither number calls `changed`, so a read of the metrics or
  of the health sends no update to a page.
- Neither address makes a call to GitHub. A probe comes every few seconds, and a call at each probe would use the rate
  limit, would be a read that moves the time that the health address judges, and would make the probe wait for GitHub.
  So each answer comes from the memory of the board, and the health address also reads the store once.
- The numbers stay in the memory of the board, as the times of the record do, so each counter starts at 0 at each
  start.

## The Board

The server makes the pages as HTML with `html/template`, and sends the updates as server-sent events. The pages share
one stylesheet, with the design of [the prototype](prototype/board.html) in a light and a dark scheme. The prototype
uses IBM Plex, and the board uses the fonts Inter and JetBrains Mono, which the binary holds under the SIL Open Font
License 1.1. The licenses of Inter and JetBrains Mono reserve no font name, so a changed copy of a font, for example a
copy with fewer characters, can keep its name. An update carries no data. On each update, the page fetches the page that
it shows, and htmx changes the parts that the update touches. So the page shows only what the rules of the page let its
viewer see. Plain JavaScript shows times in the time zone of the viewer. The zoom controls of the graph need no script:
radio buttons and CSS rules set the zoom. The script of the board adds a free zoom with Ctrl + wheel or a pinch, and a
drag with the mouse that moves the graph. With no script, the frame of the graph scrolls, and the zoom controls work.
The switch "Show how links are found" needs no script either: a checkbox and CSS rules of its id show the labels of the
lines and the key lines of the boxes of jobs. The controls "Show" choose the graph or the timeline of a commit with no
script: radio buttons and CSS rules of their ids hide one of the two. The details of a selected run or job come from the
address of the page: each box of the graph links to the address of its details. With no script, that link loads the
page. With the script of the board, a link to a page of the shown commit fetches that page, changes only the parts that
an update changes, and puts the address in the history of the browser, so the zoom and the scroll of the graph stay. The
board has no build step for the frontend: htmx, its SSE extension and the script of the board come from the binary.

[prototype/board.html](prototype/board.html) is a prototype of the board, with made-up data for an example
repository. Open the file in a browser to try the views.

| View | Contents |
| --- | --- |
| Commits | The commits of a branch and the open pull requests. A branch selector lists the default branch first, then each branch with a run in the last 30 days. A form above the selector opens a commit by its full SHA, a short SHA, a pull request number such as `#482`, or a tag, which the board finds with the reads and the rule of `gh pipeline`. A commit that the store does not hold opens too: the board keeps it as an opened commit, the backfiller reads its runs from GitHub, and its page shows a note until the read ends. For one commit: the graph, the timeline, and the details of a run or a job. |
| Environments | The live commit in each environment and each matrix value, the time of the deploy, and the commits behind the branch that it was deployed from. The count of a row opens the list of those commits, newest first, with the pull request that merged each. The name of a row opens its deploy history: each deploy of the row that the store holds, newest first, with its time, its commit, its result and the run that made it, the chip Live on the live deploy and the chip Live before on the deploy that was live before it, which is the commit to roll back to. A form of two rows opens the comparison of their live commits: the commits that the live commit of each row has and the other does not have, which the board reads from GitHub when a page asks for them. |
| Setup | The manifest flow of the GitHub App, and the repositories of the installation. The local mode has no setup page. |

`layout` places the graph:

- Each start point gets its own band: the commit, and each manual run on the commit. A wide manual run then does
  not push the runs of the commit to the right.
- In a band, the depth of a run gives its column. A run that the commit started has depth 0. A run that a depth 0
  run started has depth 1.
- In a run, each job group gets one box: the jobs of one YAML key, or one job with no YAML key. `pipeline` gives the
  job groups of a run and the stage of each, its `needs` depth in the run from 1, and a box of stage N stands in
  column N. A matrix gives one box, with one status for each job. The CLI writes the jobs of a run in the order of
  the same stages, and a job group of more than one job as one line, with one icon for each job.
- A line from an upstream run to the run that it started is dashed when the link is derived, and solid when the link
  is exact: the run name of the run names the upstream run. With the switch on, each line shows the label of the kind
  of its link in [How gh-pipeline Finds Each Link](#how-gh-pipeline-finds-each-link): `recorded` from a start point,
  `from YAML` for a need, and `exact` or `derived` from an upstream run. The line from the start point to a
  `workflow_run` run whose upstream run the board did not find shows `upstream run not found`. A derived line also shows the wait after the
  upstream run, or the mark `earlier attempt`. Each label stands in the gap that its line crosses, so the gap between
  two columns of boxes of jobs holds the label `from YAML`.

`layout` also places the timeline. It puts every run and job of the commit on one time axis, and gives each part of a
bar as a share of the axis, so the page draws the timeline at any width. The bar of a job has up to three parts: the
approval part, the wait for approval, from `created_at` to the review of the approval of its environment, or to the end
of a job that ended in that wait; the wait for a runner, from there to `started_at`; and the run time, from
`started_at` to `completed_at`. A job with no approval part waits for a runner from `created_at`. `pipeline` gives
each wait, and `layout` places the parts.

## The Stack

| Layer | Choice |
| --- | --- |
| Language | Go |
| Commands | `urfave/cli` v3 |
| GitHub API | `google/go-github`, with `cli/go-gh` for the token of `gh` (the CLI and the local mode) and `bradleyfalzon/ghinstallation` for the App |
| Workflow files | `rhysd/actionlint`, pinned to one exact version, because its library API does not follow semantic versions |
| Database | SQLite, through `modernc.org/sqlite` |
| Pages | `html/template`, server-sent events, and htmx with its SSE extension (`htmx-ext-sse`), served from the binary |
| Release | GoReleaser: bare binaries for `gh extension install`, and a container image for the server |

## Tests

- `pipeline`, `layout` and `workflow` get unit tests with recorded API responses and recorded webhook payloads.
  No test calls GitHub.
- A script records the responses from a public demo repository. The demo repository has these cases:

  | Case | What the test checks |
  | --- | --- |
  | CI, then Deploy, then Notify | The upstream run of each `workflow_run` run |
  | A failed CI run, then a re-run that passes | A skipped Deploy run that links to the earlier attempt |
  | A push of three commits | The two older commits go under the newest one |
  | A new push that cancels CI | The older commit has no Deploy run |
  | A manual run on the same commit | Its own band, with the person who started it |
  | A comment on a pull request | The run goes to "other runs on this SHA" |
  | A matrix with skipped jobs | One box, and the raw name still matches |
  | A reusable workflow with an input for its environment | The environment of the caller job |

- The server gets tests for the receiver and the worker, with recorded payloads and a temporary SQLite file.

## Security

- The App asks only for read permissions. gh-pipeline changes nothing in a repository. Only with webhooks, the server
  asks GitHub to send a failed delivery of the webhook of the App again, with a token that the private key of the App
  signs, and sends that token only to `https://api.github.com`. In poll mode, the server asks GitHub to send no
  delivery again.
- The receiver refuses a webhook with no valid signature.
- The private key and the webhook secret stay in a file with mode `0600`, not in the database.
- With a GitHub App, every page needs a signed-in viewer who can read the repository. `/health` and `/metrics` need no
  sign-in, before and after the setup, and only these two exact paths. They show whether the board works, the
  numbers of its reads and its failed deliveries, and the calls left and the reset of each rate limit that it reads
  with, with no repository name, no account, no token, no delivery ID and no data of a commit. A line of a rate limit
  names an installation by its ID only. They make no call to GitHub.
- In local mode, the token of the `gh` session can often also write. The server uses it only to read, and keeps it
  only in its memory: it writes it to no file, no page and no log line. It adds the token only to a request over
  https for the API of the host of the token, so a request that GitHub sends on to another host, or to http, carries
  no token. The HTTP client of the server holds no token.
- In local mode, the pages need no sign-in, so the loopback address is their only protection. The server refuses
  each request whose `Host` header does not name the loopback address, so a web page in another tab cannot read the
  board through DNS rebinding. Other accounts on the same machine can also reach the loopback address, so the local
  mode is for a machine that one person uses.
- gh-pipeline does not read logs, so a secret that a job prints stays on GitHub.
