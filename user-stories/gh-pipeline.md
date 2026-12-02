# gh-pipeline

**Proposal:** `docs/proposal.md`

## Overview

GitHub Actions shows one run at a time. A commit can start runs in more than one workflow, and one workflow can start
another through `workflow_run`. To follow the commit from the merge to production, a person must open each run.

gh-pipeline shows the pipeline of a commit in one place. It shows every run that the commit started, and which run
started which. It also shows how long each job waited and ran, and where the commit is live now.

The stories have four kinds of user:

| User | Need |
| --- | --- |
| Developer | Merged a change, and wants to know where it is and whether it passed. |
| On-call engineer | Must know which commit is live in each environment. |
| Workflow maintainer | Maintains the workflows of a repository, and wants to see how they connect. |
| Operator | Runs the board server for a team. |

The stories follow the plan in the proposal:

| Phase | Stories |
| --- | --- |
| The CLI | US-001 to US-006, US-015, US-016, US-020 |
| The board | US-007 to US-012, US-017 to US-019, US-021 to US-025, US-028 to US-030 |
| The environments view | US-013, US-014, US-026, US-027 |

The `pipeline` package of phase 1 has no user of its own, so it is part of the first CLI stories.
[docs/prototype/board.html](../docs/prototype/board.html) shows the board views that the board stories describe.

## Goals

The goals are G1 to G7 in [the proposal](../docs/proposal.md). They ask for the full pipeline in one place, the rule
behind each link, and the wait and run times. They also ask for no configuration file, an easy install, the live
commit of each environment, and a board that tells when its data is old.

## Delivery Order

```mermaid
flowchart LR
    A["US-001<br/>List runs of a commit"]
    B["US-002<br/>Which run started which"]
    O["US-015<br/>A pull request as input"]
    C["US-003<br/>Watch a commit"]
    D["US-004<br/>JSON output"]
    P["US-016<br/>jq and templates"]
    E["US-005<br/>Waits and environments"]
    F["US-006<br/>Install with gh"]
    G["US-007<br/>Run a board"]
    H["US-008<br/>Pipeline graph"]
    T["US-020<br/>Jobs by needs in the CLI"]
    I["US-009<br/>Live updates"]
    Q["US-017<br/>Poll mode"]
    S["US-019<br/>Local mode"]
    J["US-010<br/>Why each run started"]
    K["US-011<br/>Timeline"]
    L["US-012<br/>Exact link from run name"]
    R["US-018<br/>Branch selector"]
    M["US-013<br/>Live commit per environment"]
    N["US-014<br/>Live commit per matrix value"]
    AB["US-028<br/>Age of the data"]
    AC["US-029<br/>Health of the board"]
    Z["US-026<br/>Commits to ship"]
    W["US-023<br/>Wait for an approval"]
    X["US-024<br/>Wait for a concurrency group"]
    Y["US-025<br/>Step that failed"]
    V["US-022<br/>Open any commit"]
    AA["US-027<br/>Deploy history"]
    U["US-021<br/>State in the browser tab"]
    AD["US-030<br/>Many tabs"]

    A --> B
    A --> O
    A --> C
    A --> E
    A --> F
    B --> D
    C --> D
    D --> P
    B --> H
    B --> L
    G --> H
    H --> I
    I --> Q
    Q --> S
    H --> J
    L --> J
    H --> K
    E --> K
    H --> R
    H --> T
    H --> M
    M --> N
    Q --> AB
    AB --> AC
    M --> Z
    J --> W
    K --> W
    W --> X
    J --> Y
    H --> V
    M --> AA
    I --> U
    I --> AD

    classDef critical fill:#fde68a,stroke:#b45309,stroke-width:2px,color:#1f2937
    class A,B,H,I,Q,AB,AC critical
```

28 of the other 29 stories wait for US-001, because they show the runs that it lists. 19 stories wait for US-008,
the graph: 18 on the board, and US-020, which puts the jobs of the CLI in the same order as the graph. So US-008 is
the story to start first after the CLI. US-007, the board server, has no prerequisite, so it can start at the same
time as the CLI.

The critical path is seven stories long: US-001, US-002, US-008, live updates, the poll mode, the age of the data
and the health of the board. Two chains are one story shorter: the local mode after the poll mode, and the two waits
of US-023 and US-024 after the details panel. The chains of the environments view are two stories shorter: after
US-008, they add the live commit of each environment, then the live commit of each matrix value, the commits to ship
or the deploy history.

## User Stories

### US-001: List every run and job of a commit in the terminal

**Goals:** G1, G4

**Description:** As a developer, I want one command to list every run and job of a commit, so that I do not open
each run.

**Acceptance Criteria:**
- [ ] `gh pipeline <ref>` takes a full or short SHA, a branch or a tag. Without a ref, it uses `HEAD` of the local
  clone. `-R owner/repo` selects another repository. Outside a clone, the command needs `-R`.
- [ ] The output starts with the short SHA and the subject of the commit. Then each run shows its workflow name,
  event, status, run time and URL. A run with an attempt above 1 also shows its attempt number. The runs are in the
  order in which GitHub created them.
- [ ] When `HEAD` is a local commit that is not on GitHub yet, the command says that the commit is not pushed.
- [ ] Under each run, each job shows its status and its run time. A skipped job shows "skipped". A job in progress
  shows its run time so far.
- [ ] A commit can have no runs because it came in one push with a newer commit. The output then names that newer
  commit. Otherwise it says that GitHub has no workflow run for this commit yet.
- [ ] An unknown ref, a repository that the user cannot read, or a rate limit gives a clear message and a non-zero
  exit status. The message for a rate limit tells when the limit resets.
- [ ] The command uses the host and the token of the `gh` session, so it works with GitHub Enterprise Server too.

**Context:** A push of several commits gives runs only to the newest commit. The command needs no configuration file
in the repository.

### US-002: Show which run started which

**Goals:** G1, G2

**Description:** As a developer, I want each run to show under the run that started it, so that I can follow a
commit through one tree.

**Acceptance Criteria:**
- [ ] A run with the event `workflow_run` shows under its upstream run. The upstream run has the same SHA, and its
  workflow is in the `on.workflow_run.workflows` list of the run. Of these runs, it ended last before GitHub created
  the run.
- [ ] A chain of CI, then Deploy, then Notify shows as a tree three levels deep.
- [ ] A person can re-run the upstream run. The run that the failed attempt started then still shows under it, with
  the mark "earlier attempt".
- [ ] A `workflow_run` run with no upstream run on the commit shows at the top level, with the mark "upstream run not
  found".
- [ ] A `workflow_dispatch` run shows at the top level as a manual run, with the login of the person who started it.
- [ ] Runs with the events `issue_comment`, `pull_request_review`, `pull_request_review_comment`, `schedule` and
  `dynamic` show in a separate list, "Other runs on this SHA". One line tells why.
- [ ] Each run that shows under another run has the mark "derived", because GitHub does not record that link.

**Context:** GitHub runs some events on the newest commit of the default branch. A comment on a pull request then
starts a run with the SHA of the default branch, but that commit did not start it. `docs/design.md` gives the rule
for the upstream run in full.

**Depends on:** US-001

### US-015: Follow a pull request from review to production

**Goals:** G1

**Description:** As a developer, I want to give the command a pull request, so that I follow my change from review
to production.

**Acceptance Criteria:**
- [ ] `gh pipeline --pr 54` and `gh pipeline <URL of pull request 54>` select pull request 54.
- [ ] Before the merge, the command shows the pipeline of the newest head commit of the pull request.
- [ ] After the merge, the command shows the pipeline of the commit that the merge put on the base branch of the
  pull request. The output names the head commit and that commit.
- [ ] A pull request that was closed with no merge shows the pipeline of its last head commit, with the mark
  "closed".
- [ ] An unknown pull request number gives a clear message and a non-zero exit status.

**Context:** GitHub runs the `pull_request` events of a pull request on its head commit. The deploys run after the
merge, on a commit of the base branch. That is usually the default branch, but it can be a release branch. The CLI does not take `#54`, because bash reads an unquoted `#` as the
start of a comment.

**Depends on:** US-001

### US-003: Watch a commit until its pipeline ends

**Goals:** G1, G3

**Description:** As a developer, I want the command to follow a commit until its runs end, so that I see each new
run and the result.

**Acceptance Criteria:**
- [ ] `--watch` shows the pipeline again every 15 seconds. In a terminal, each refresh replaces the output before it.
  Outside a terminal, for example in a CI log, the watch prints the pipeline only when it ends.
- [ ] When the commit has no run yet, for example right after a push, the watch waits up to 5 minutes for the first
  run.
- [ ] A run that starts after the watch starts, for example a deploy after CI, shows at the next refresh.
- [ ] The watch stops after three refreshes in a row with no run queued or in progress. When every run ended more
  than one minute before, it stops at once. It then prints the result of the pipeline, and the time from the first
  queued run to the end of the last job.
- [ ] The exit status is 0 when every run passed or was skipped. It is 1 when a run failed or was cancelled. A run
  that the commit did not start, for example a run from a comment on a pull request, does not count.
- [ ] When one refresh cannot reach GitHub, the output says so, and the next refresh tries again.

**Depends on:** US-001

### US-004: Get the pipeline as JSON

**Goals:** G1, G2

**Description:** As a workflow maintainer, I want the pipeline as JSON, so that a script can read it. For example, a
script can wait for a deploy.

**Acceptance Criteria:**
- [ ] `--json` prints one JSON document with the commit, its runs, their jobs and the links. It prints nothing else
  to the standard output. The runs that the commit did not start are in a separate list.
- [ ] Each run has its ID, workflow name, file path, event, status, conclusion, attempt, URL, and times of creation,
  start and end. A run with an upstream run has the ID of that run. It also has the rule that found the link:
  `derived`, `earlier attempt` or `exact`.
- [ ] Each job has its ID, name, YAML key, matrix values, environment, status, conclusion, URL, and times of
  creation, start and end.
- [ ] `docs/cli.md` lists every field. A field keeps its name for the life of a major version.
- [ ] `--json` together with `--watch` prints one JSON document when the pipeline ends, and nothing before it. The
  exit status is the same as for `--watch` alone.

**Depends on:** US-002, US-003

### US-016: Filter the JSON output with jq or a template

**Goals:** G1

**Description:** As a workflow maintainer, I want to filter the JSON output in the command, so that a script needs
no other tool.

**Acceptance Criteria:**
- [ ] `--jq <expression>` applies a jq expression to the JSON output, and prints the result.
- [ ] `--template <template>` formats the JSON output with a Go template, with the same functions as other `gh`
  commands.
- [ ] `--jq` and `--template` need `--json`. The command says so when one of them comes alone.
- [ ] An expression or a template that is not valid gives a clear message and a non-zero exit status.
- [ ] Both options also work with `--watch --json`.

**Context:** Other `gh` commands have the same two options, so a user of `gh` already knows them.

**Depends on:** US-004

### US-005: See the waits and the environments of a commit in the terminal

**Goals:** G3

**Description:** As a developer, I want the wait of each job and the time to each environment, so that I know where
the time went.

**Acceptance Criteria:**
- [ ] Each job shows its wait for a runner apart from its run time, when the wait is 2 seconds or more.
- [ ] A job that names an environment is a deploy job, and shows the name of the environment. A job that calls a
  reusable workflow shows the environment that the caller job sends as an input.
- [ ] A matrix job shows its matrix value next to the environment, for example `workers · invoices`.
- [ ] A line "Live after" lists each environment that a job of the pipeline deployed to with success. Each entry
  gives the time from the first queued run to the end of that job.
- [ ] A pipeline can have deploy jobs that all failed or were skipped. The output then says that the commit did not
  reach an environment. A pipeline with no deploy job, for example that of a pull request, shows no such line.

**Context:** A reusable workflow often names its environment from an input, for example
`environment: ${{ inputs.environment }}`. The value is then in the `with` of the caller job.

**Depends on:** US-001

### US-006: Install and upgrade the CLI with gh

**Goals:** G5

**Description:** As a developer, I want to install the CLI with one `gh` command, so that I can use it with no
manual download.

**Acceptance Criteria:**
- [ ] `gh extension install hpcsc/gh-pipeline` installs the CLI on macOS, Linux and Windows, on amd64 and arm64.
- [ ] `gh extension upgrade pipeline` installs the newest release.
- [ ] `gh pipeline version` prints the tag of the release.
- [ ] A push of a version tag publishes a release when the tests pass.
- [ ] The README shows the install command and an example of the output.

**Depends on:** US-001

### US-007: Run a board for the repositories of a team

**Goals:** G4, G5

**Description:** As an operator, I want to start a board with one command and a few clicks, so that my team sees its
pipelines.

**Acceptance Criteria:**
- [ ] `gh-pipeline serve` starts the board from the binary or from the container image. It needs only a data folder
  and a public HTTPS address.
- [ ] On the first visit, a setup page has one button. The button creates a GitHub App with read-only permissions
  and the webhooks that the board needs. The server keeps the credentials of the App in a file that only its own
  user can read.
- [ ] After the operator installs the App on repositories, the board lists them. For each repository, it reads the
  last 50 commits of the default branch and their runs.
- [ ] Every page needs a sign-in with GitHub. A viewer sees only the repositories that the viewer can read on GitHub.
- [ ] The server refuses a webhook with no valid signature.
- [ ] After a restart, the setup and the data stay.
- [ ] The server deletes runs older than 90 days. A flag changes the number of days.

**Context:** Each board uses its own GitHub App, so the operator needs no help from the authors of gh-pipeline.
US-017 makes the public HTTPS address optional.

### US-008: See the pipeline of a commit as a graph

**Goals:** G1

**Description:** As a developer, I want a graph of every run of a commit, so that I see the whole pipeline and
where it stopped.

**Acceptance Criteria:**
- [ ] The page of a repository lists the pushes to the default branch, newest first, and the open pull requests.
  Each row shows the short SHA, the subject, the time or the pull request number, and one status icon for each run.
  A row shows "+N in push" when N older commits came in the same push.
- [ ] A selected commit shows its SHA, subject, author, pull request, overall status, and number of runs and jobs.
  It also shows the time from the first queued run to the last job.
- [ ] The graph starts at the push or the pull request. Each run that it started is a box, with its jobs in columns
  in the order of `needs`, and a line for each `needs`. The jobs of one matrix share one box, with the number of
  jobs and the status of each.
- [ ] A `workflow_run` run shows to the right of its upstream run, with a dashed line between them.
- [ ] A manual run starts from its own start point, with the person who started it. Runs that have the SHA but that
  the commit did not start show in a list under the graph.
- [ ] Each run and each job links to its page on GitHub, where the logs are.
- [ ] The graph fits the width of the page. The viewer can zoom in and out, and scroll a large graph.

**Depends on:** US-002, US-007

### US-020: See the jobs of each run in the order of their needs in the terminal

**Goals:** G1

**Description:** As a developer, I want the CLI to show the jobs of each run in the order of their `needs`, with
each matrix on one line, so that I see in the terminal which job waits for which, as on the board.

**Acceptance Criteria:**
- [ ] The jobs of a run show in the order of their stages. The stage of a job is its `needs` depth in the workflow
  file: a job with no `needs` is stage 1, and a job that needs a stage 1 job is stage 2. The number of the stage
  shows at the left of the first job of each stage, for example `1 ✓ build` and then `2 ✓ test`.
- [ ] A job with `needs` shows `after` and the names of the jobs that it needs, for example `after build`.
- [ ] The jobs of one matrix show as one line: the name of the job in the workflow file, one status icon for each job
  of the matrix, the number of jobs, and the time from the start of the first job to the end of the last job, for
  example `2 ✓ test  ✓ ✓ ✓ ✓  4 jobs  1m 43s  after build`.
- [ ] Each job of a matrix that failed also shows on its own line under the matrix line, with its full name and its
  run time, for example `✗ test (1.27, macos)  1m 21s`.
- [ ] When the command cannot read the workflow file of a run, the jobs of that run show in the order that GitHub
  gives, with no stage numbers.
- [ ] The run lines, their marks, the tree of runs and the URLs stay as they are.
- [ ] The command reads each workflow file of the commit at most once, also when more than one run uses it.

**Context:** The graph of the board puts the jobs of a run in columns by their `needs`, and the jobs of one matrix
in one box (US-008). The CLI uses the same rule, so the terminal and the board show the same order.
[The YAML Key of a Job](../docs/design.md#the-yaml-key-of-a-job) applies here too, with its limits: for example, a
job name that holds only `${{ }}` matches every name. A tree of text fits a narrow terminal, where a graph of boxes
does not.

**Depends on:** US-008

### US-009: See the board change while runs work

**Goals:** G1

**Description:** As a developer, I want the page to change with no reload, so that I can keep it open after a merge.

**Acceptance Criteria:**
- [ ] A new run or job shows on an open page within 10 seconds after GitHub sends its webhook.
- [ ] Status icons change, and the run times of runs in progress count up, with no reload.
- [ ] A new push shows at the top of the commit list.
- [ ] When GitHub fails to deliver a webhook, the board shows the change within 15 minutes.
- [ ] When the connection to the server drops, the page connects again and shows the newest state.

**Depends on:** US-008

### US-017: Run a board with no public address

**Goals:** G5

**Description:** As an operator, I want to run the board inside a private network, so that my team can use it with
no public address.

**Acceptance Criteria:**
- [ ] `gh-pipeline serve` starts with an address that the browsers of the team reach and GitHub does not reach. The
  setup page then creates the GitHub App with its webhook turned off.
- [ ] With no webhook, a new run or job shows on an open page within 60 seconds after GitHub records it.
- [ ] Each page that changes with no reload when webhooks arrive also changes in the poll mode, within 60 seconds.
- [ ] With 20 active repositories, the board stays within the API rate limit of the App.
- [ ] An operator can move a board from the poll mode to webhooks, and back, with no loss of data.

**Context:** A private network stops the webhooks of GitHub. The setup and the sign-in still work, because GitHub
sends both back through the browser of the user.

**Depends on:** US-009

### US-019: Run the board on my own machine with my gh login

**Goals:** G5

**Description:** As a developer, I want `gh-pipeline serve` with no arguments to start the board on my own machine
with the login of my `gh` session, so that I can see the pipelines of my repositories on the board with no setup.

**Acceptance Criteria:**
- [ ] `gh-pipeline serve` with no arguments starts the board in the local mode. The local mode needs no GitHub App,
  no setup page, no address of the board and no certificate. With no data folder named, the board keeps its data in
  a folder of the account of the developer. The log says that the board runs in the local mode, and gives the
  address to open.
- [ ] The board starts with a GitHub App only when the operator gives the address of the board. When the data
  folder holds the credentials of a GitHub App and no address is given, the board does not start, and the message
  says that the board needs its address. So a board for a team never starts in the local mode by mistake.
- [ ] The board shows the repositories that the developer names when the board starts. With no name, it shows the
  repository of the clone in the current folder, as the CLI does. It reads each repository with the token that `gh`
  holds for its host. When `gh` holds no token for a host, or the token cannot read a repository, the board does not
  start, and the message names the repository and the command to run, for example `gh auth login --hostname <host>`.
- [ ] The board answers only on the loopback address of the machine. A start with a listen address that another
  machine can reach fails with a message that says why.
- [ ] The pages need no sign-in. They change with no reload as in the poll mode of US-017: a new run or job shows on
  an open page within 60 seconds after GitHub records it.
- [ ] With 5 active repositories, the board uses at most half of the hourly API rate limit of the token, so that the
  other `gh` commands of the developer keep working.
- [ ] The board writes the token to no file, no page and no log line. When GitHub refuses the token, for example
  after `gh auth logout`, each page says so and names `gh auth login`. After a new login, the board continues with
  no restart.

**Context:** A board for a team uses a GitHub App: the App has read-only permissions, each viewer signs in, and each
installation has its own rate limit. For one person on one machine, the App, the public address and the certificate
cost time and give nothing, for example to try the board or to work on gh-pipeline itself. The token of a `gh`
session can often write to the repositories, and the other `gh` commands of the person share its rate limit. So the
local mode serves only the person at the machine. The local mode is the default, because a board with a GitHub App
always needs an address: GitHub sends the browser back to that address after the setup and the sign-in.

**Depends on:** US-017

### US-010: See why each run started and how the board found each link

**Goals:** G2

**Description:** As a workflow maintainer, I want to see the rule behind each line of the graph, so that I know which
lines I can trust.

**Acceptance Criteria:**
- [ ] A selected run shows why it started. That is its event and the person who started it, or its upstream run.
  For an upstream run, it shows when that run ended and how long this run waited. The marks "earlier attempt" and
  "upstream run not found" show here too.
- [ ] A selected job shows its YAML key, its `needs`, its environment and its matrix values. It also lists each job
  of the matrix with its start time, wait, run time and a link to GitHub.
- [ ] A switch, "Show how links are found", labels each line as recorded, from YAML, derived or exact. A derived
  line also shows the wait between the two runs.
- [ ] With the switch on, each job shows its YAML key and its `needs`.
- [ ] A job whose name matches no key in the YAML shows "no YAML key found", and has no `needs` lines.

**Depends on:** US-008, US-012

### US-011: See the runs of a commit on a timeline

**Goals:** G3

**Description:** As a developer, I want every run and job of a commit on one time axis, so that I see where the time
went.

**Acceptance Criteria:**
- [ ] A timeline view puts every run and job of the commit on one axis, from the first queued run. The axis shows
  the clock time at the start and the minutes after it.
- [ ] Each job bar has two parts: the wait for a runner, and the run time in the color of its status. A job in
  progress extends to the current time.
- [ ] The bar of a deploy job that ended with success shows "<environment> live".
- [ ] The header of the commit lists each environment that the commit reached, with the time from the first queued
  run.
- [ ] All times show in the time zone of the viewer.

**Depends on:** US-005, US-008

### US-012: Make the link between two runs exact with the run name

**Goals:** G2

**Description:** As a workflow maintainer, I want to name the upstream run in the run name, so that gh-pipeline links
the two runs with no guess.

**Acceptance Criteria:**
- [ ] A `workflow_run` run can have `after run <id>` in its run name. When run `<id>` has the same SHA, the two runs
  link with the mark "exact".
- [ ] When run `<id>` does not have the same SHA, gh-pipeline uses the derived rule for that run.
- [ ] `docs/cli.md` shows a `run-name` that works for a workflow that starts on `workflow_run` and on
  `workflow_dispatch`.
- [ ] A run name with no `after run <id>` gives the same result as before this story.

**Context:** The derived rule can pick the wrong run when two upstream runs end in the same few seconds. GitHub keeps
the run name of a run as `display_title`.

**Depends on:** US-002

### US-018: Choose the branch on the board

**Goals:** G1

**Description:** As a developer, I want the commits of a release branch or a hotfix branch, so that I follow deploys
from other branches.

**Acceptance Criteria:**
- [ ] A branch selector lists the default branch first. Then it lists each branch with a run in the last 30 days,
  the branch with the newest run first.
- [ ] A selected branch shows its pushes in the commit list, in the same form as the default branch.
- [ ] When a viewer selects a branch for the first time, the board reads its last 50 commits and their runs. Commits
  from before the install of the App then show too.
- [ ] The address of the page names the branch, so a link opens the same branch.
- [ ] The open pull requests stay in the list for every branch.

**Context:** Some teams deploy from a release branch, or from one branch for each environment. The CLI already takes
any branch. The selector lists branches from their runs, so it needs no configuration.

**Depends on:** US-008

### US-013: See which commit is live in each environment

**Goals:** G6

**Description:** As an on-call engineer, I want one page with the live commit of each environment, so that I know
what runs in production.

**Acceptance Criteria:**
- [ ] An environments page lists each environment that a job of the repository deployed to. Each row shows the live
  commit, which is the commit of the last successful deploy. The row gives its short SHA, its subject and the time
  of the deploy.
- [ ] Each row names the branch that the live commit was deployed from. It shows how many commits the live commit is
  behind that branch, or "Up to date" when it is the newest commit of the branch.
- [ ] A newer deploy to the environment can be in progress or failed. The row then shows "In progress" or "Failed",
  with the SHA of that deploy.
- [ ] A selected live commit opens in the commits view.
- [ ] The commit list marks each commit that is live in an environment, for example "Live: production".
- [ ] When a deployment status changes on GitHub, the page changes with no reload, as fast as the commits view.

**Context:** A release branch moves apart from the default branch. For an environment that a release branch
deploys, a count of the commits behind the default branch means little. Each deployment record holds the branch of
the deploy.

**Depends on:** US-008

### US-014: See the live commit for each matrix value

**Goals:** G6

**Description:** As an on-call engineer, I want one row for each matrix value of a deploy job, so that I know the
commit of each service.

**Acceptance Criteria:**
- [ ] When a matrix job deploys to an environment, each matrix value gets its own row, for example
  `workers · invoices`.
- [ ] The board reads the matrix value from the job name, with the same name rule that finds the YAML key.
- [ ] A deploy job with no matrix value keeps one row for its environment.

**Context:** GitHub writes one deployment record for each job that names an environment. A matrix of three workers
that deploys to one environment therefore writes three records, one for each worker.

**Depends on:** US-013

### US-028: See how old the data on the board is

**Goals:** G7

**Description:** As a developer, I want the page to tell me when the board cannot read from GitHub, so that I do not
take old data for the newest state.

**Acceptance Criteria:**
- [ ] When the reads of the board from GitHub fail, the page of each repository and its environments page show a
  note. The note says that the board cannot reach GitHub, and it gives the time of the last successful read, for
  example "The board cannot reach GitHub. The data is from 14:05."
- [ ] The note shows within 2 minutes after the reads start to fail. It goes away with no reload after the next
  successful read.
- [ ] When a rate limit stops the reads, the note says so, and it gives the time when the reads start again.
- [ ] The note is different from the note that the browser lost the connection to the board. So a viewer can tell
  which connection failed: from the browser to the board, or from the board to GitHub.
- [ ] The runs and the jobs on the page keep the state of the last successful read. The board does not show them as
  failed or as gone.

**Context:** A failed read from GitHub writes only a line to the log of the server, and the page keeps the old data
with no note. So in the local mode, a machine with no internet shows an old pipeline, and nothing on the page tells
the viewer that it is old. A viewer sees a note only when the browser loses the connection to the board, or when
GitHub refuses the token.

**Depends on:** US-017

### US-029: Check the health of the board

**Goals:** G7

**Description:** As an operator, I want an address that tells whether the board works, and numbers about its reads
from GitHub, so that I know that the board stopped before my team sees old data.

**Acceptance Criteria:**
- [ ] A health address answers `200` when the board works. It answers `503` when the store fails, or when no read
  from GitHub succeeded in the last 10 minutes. The body of the answer names the check that failed.
- [ ] A metrics address gives, for each rate limit that the board uses, the API calls left and the time when the
  limit resets.
- [ ] The metrics also give the time since the last successful read from GitHub, the number of reads that failed,
  and the number of webhook deliveries that failed.
- [ ] Both addresses answer with no sign-in. They show no repository name, no token and no data of a commit, so a
  board with a public address gives away nothing about its repositories.
- [ ] A check of the health address, or a read of the metrics, makes no call to GitHub.

**Context:** An operator now learns that the board stopped only when a person of the team sees old data. The log has
a line for each failed read, but a log line alerts nobody. All the repositories of one installation of the App share
one rate limit, so one busy repository can stop the reads of the others.

**Depends on:** US-028

### US-026: See the commits that an environment does not have yet

**Goals:** G6

**Description:** As an on-call engineer, I want the list of the commits between the live commit of an environment and
the head of its branch, so that I know what the next deploy brings.

**Acceptance Criteria:**
- [ ] On the environments page, a selected "N commits behind" opens the list of those N commits, the newest first.
  Each commit shows its short SHA, its subject, its author, and the pull request that merged it when there is one.
- [ ] Each commit of the list links to its page on the board.
- [ ] A viewer can choose two rows, for example `staging` and `production`, and see the commits that the live commit
  of the first row has and the live commit of the second row does not have. When the second row has commits that the
  first row does not have, the page lists them too, under their own heading.
- [ ] A list of more than 100 commits shows the 100 newest, the total count, and a link to the comparison on GitHub.
- [ ] The list changes with no reload when a deploy changes the live commit of a row, or when a push changes the head
  of the branch.

**Context:** Each row of the environments page shows how many commits it is behind its branch, but not which
commits. Before a deploy to production, the on-call engineer must know which changes the deploy brings, and whom to
ask when the deploy fails.

**Depends on:** US-013

### US-023: See which approval a run waits for

**Goals:** G3

**Description:** As a developer, I want to see when a job waits for the approval of an environment, and who can
approve it, so that I know whom to ask.

**Acceptance Criteria:**
- [ ] A job that waits for the approval of an environment shows "Waits for approval" on the graph, not "Queued".
- [ ] The details of the job name the environment, and the people and the teams that can approve the deploy. They
  link to the run on GitHub, where a reviewer approves it.
- [ ] After a reviewer approves or rejects the deploy, the job shows its new state with no reload. The details give
  the name of the reviewer, the time, and the comment of the reviewer.
- [ ] The timeline shows the wait for an approval apart from the wait for a runner.

**Context:** A job that names an environment with required reviewers waits until a reviewer approves the deploy. The
board now gives such a job the state of a job that waits for a runner. GitHub records who can approve a deploy and
who approved it. An approval from the board is a non-goal: the board only shows it.

**Depends on:** US-010, US-011

### US-024: See which run holds the concurrency group that a run waits for

**Goals:** G3

**Description:** As a workflow maintainer, I want to see which run holds the concurrency group that a run waits for,
so that I know why a deploy does not start.

**Acceptance Criteria:**
- [ ] A run that waits for its concurrency group shows "Waits for <group>" on the graph, for example "Waits for
  deploy-production".
- [ ] The details of the run link to the run that holds the group, also when that run belongs to another commit or
  another branch.
- [ ] A job with its own concurrency group shows its wait in the same way.
- [ ] A run that GitHub cancelled because a newer run of the group replaced it shows "Replaced by a newer run", and
  links to that run.
- [ ] When the board cannot find the name of the group, or the run that holds it, the run shows "Waits for a
  concurrency group" with no link. The details say what the board cannot find.

**Context:** A workflow or a job can name a `concurrency` group. GitHub then runs one run of the group at a time,
and keeps at most one other run in the state `pending`. A newer run cancels the run in the state `pending`. GitHub
does not record which run holds the group. The name of the group comes from the `concurrency` key of the workflow
file, and the key can hold expressions, for example `deploy-${{ github.ref }}`. This story comes after US-023 for two
reasons. GitHub gives the data of an approval directly, and the data of this story has a risk. Also, this story shows
its wait in the same places as US-023.

**Depends on:** US-023

### US-025: See the step that failed and its errors

**Goals:** G1

**Description:** As a developer, I want to see the step that failed and its error messages on the board, so that I
know the cause of a failure before I open the log on GitHub.

**Acceptance Criteria:**
- [ ] The details of a failed job name the step that failed.
- [ ] The details list the error annotations of the job: the message, and the file and the line when the annotation
  names them. They show at most 10 annotations, and the count of the others.
- [ ] The step and each annotation link to their place on GitHub.
- [ ] A job that failed before its first step, or that GitHub cancelled, says so in place of a step name.

**Context:** To see why a job failed, a reader now opens the run on GitHub, then the job, then the log. GitHub gives
the steps of each job with the result of each step, and the error annotations that a step writes, for example with
`::error::`. These are not logs: the board still links to GitHub for the log, as the non-goals say.

**Depends on:** US-010

### US-022: Open any commit by its SHA, pull request or tag

**Goals:** G1

**Description:** As a developer, I want to open the pipeline of any commit by its SHA, its pull request or a tag, so
that I can follow a commit that is not in the list.

**Acceptance Criteria:**
- [ ] A box on the page of a repository takes a full or short SHA, a pull request number such as `#482`, or a tag.
  It opens the page of the commit.
- [ ] A pull request opens the same commit as in the CLI: the newest head commit of an open pull request, and the
  commit that the merge put on the base branch of a merged pull request.
- [ ] A commit that the store does not hold opens too. The board reads the commit and its runs from GitHub, and the
  page shows a note until the read ends.
- [ ] An input that matches no commit gives a message that names the input, and the page stays as it was. A short
  SHA that matches more than one commit asks for more characters.

**Context:** The board lists the last 50 commits of a branch and the open pull requests. For a commit that the store
does not hold, the page of the commit says "The board holds no commit with this SHA in this repository." The CLI
already takes a SHA, a tag or a pull request.

**Depends on:** US-008

### US-027: See the deploy history of an environment

**Goals:** G6

**Description:** As an on-call engineer, I want the list of the deploys of an environment, so that I know which
commit was live before the last deploy, and can roll back to it.

**Acceptance Criteria:**
- [ ] A selected row of the environments page opens the deploy history of the row. Each deploy shows its time, the
  short SHA and the subject of its commit, its result, and the run that made it.
- [ ] The newest deploy is first. The history marks the live deploy, and the deploy that was live before it.
- [ ] Each commit links to its page on the board, and each run links to the run on the page of its commit.
- [ ] The history gives the date of its oldest deploy, so a reader knows how far back it goes.
- [ ] The history changes with no reload when a deploy of the row starts or ends.

**Context:** The store keeps the 100 newest deployments of each environment, but the environments page shows only
the live one. To roll back, an on-call engineer needs the commit that was live before the last deploy.

**Depends on:** US-013

### US-021: See the state of a commit in the browser tab

**Goals:** G1

**Description:** As a developer, I want the browser tab of a commit to show the state of its pipeline, so that I see
when the pipeline ends while I work in another tab.

**Acceptance Criteria:**
- [ ] The title of the page of a commit starts with the state of its pipeline, then the short SHA and the name of
  the repository, for example `✓ 3f2a1c9 · payments`. The state uses the marks of the CLI, for example ✓ when the
  pipeline passed, ✗ when it failed, and ● when a run is in progress.
- [ ] The icon of the tab shows the same state in color.
- [ ] The title and the icon change with no reload, at the same time as the graph.
- [ ] A page with no selected commit keeps the title and the icon of the board.

**Context:** A developer who merged a change keeps the board open in a tab, and works in another tab. Of the whole
page, only the tab stays in sight. This is not an alert: the board sends no notification.

**Depends on:** US-009

### US-030: Open many tabs of the board

**Goals:** G7

**Description:** As a developer, I want to open many tabs of the board at the same time, so that I follow more than
one repository or commit.

**Acceptance Criteria:**
- [ ] A viewer can open 20 tabs of the board in one browser, on the pages of different repositories and commits.
  Each tab loads, and each tab changes with no reload.
- [ ] This also works on the plain HTTP address of the local mode, with no proxy and no certificate.
- [ ] A tab in the background shows the newest state, with no reload, when the viewer brings it to the front.

**Context:** Over plain HTTP, a browser opens at most about 6 connections at the same time to one address. Each open
page of the board keeps one connection for its updates. So with 6 pages of the board open, the next page does not
load until the viewer closes one. A board behind a proxy that uses HTTP/2 does not have this limit, but the local
mode has no proxy.

**Depends on:** US-009

## Non-Goals

- A hosted board. The proposal plans it only when people ask for one.
- An environments command in the CLI. The environments view is on the board only.
- A stream of one JSON document for each refresh of `--watch`. A later version can add it when people ask for it.
- Any action on GitHub: no start, cancel or re-run of a run, and no approval of a deploy.
- A board for a team that reads with the token of one person. A board that more than one person uses needs the
  GitHub App.
- Logs. The board and the CLI link to GitHub for them. The error annotations of US-025 are not logs.
- Alerts, and charts of trends over many weeks. US-029 gives numbers to the tools of an operator, and the board
  itself sends no alert.
- CI systems other than GitHub Actions.

## Open Questions

- US-019 shows only the repositories that the developer names, or the repository of the current clone. Must the
  local mode also find repositories from the token, for example each repository of an organization?
- US-019 keeps the board within half of the rate limit of the token for 5 active repositories. Is 5 the right number
  for one developer?
- US-028 and US-029: a board with webhooks reads from GitHub mostly when a delivery arrives. With no delivery for an
  hour, the board cannot tell a quiet repository from a lost connection. Must the board then read from GitHub only
  to check the connection?
- US-029: which format must the metrics use, for example the text format of Prometheus?
- US-023 and US-025 change only the board. Must the CLI also show the wait for an approval and the step that failed?
