## Contents
1. Task 1: Give each row its deployments and the deployment that was live before its live one
2. Task 2: Open the deploy history of a row from its name
3. Task 3: Read the run of the deploy job of each deployment
4. Task 4: Show the run that made each deploy, with a link to the run
5. Task 5: Tell in docs/server.md and docs/design.md how a row opens its deploy history

## Story Reference

From US-027, "See the deploy history of an environment", in `user-stories/gh-pipeline.md` (key `gh-pipeline/US-027`).

An on-call engineer selects a row of the environments page, for example `production` or `workers · invoices`, and the
page shows the deploy history of that row: each deploy that the store holds for the row, newest first. Each deploy
shows the time of the deploy, the short SHA and the subject of its commit, its result, and the run that made it. The
history marks the live deploy and the deploy that was live before it, which is the commit to roll back to. Each commit
links to its page on the board, and each run to the run on the page of its commit. A sentence gives the time of the
oldest deploy that the board holds for the row, so the engineer knows how far back the history goes. The history stays
open through the updates of the page, so a deploy of the row that starts or ends shows with no reload.

Story acceptance criteria that this change covers:
- A selected row of the environments page opens the deploy history of the row. Each deploy shows its time, the short
  SHA and the subject of its commit, its result, and the run that made it.
- The newest deploy is first. The history marks the live deploy, and the deploy that was live before it.
- Each commit links to its page on the board, and each run links to the run on the page of its commit.
- The history gives the date of its oldest deploy, so a reader knows how far back it goes.
- The history changes with no reload when a deploy of the row starts or ends.

## Boundaries

**Out of scope:**
- The non-goals of the stories file, verbatim:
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
- The history does not roll back. It shows the deploy to roll back to, and the engineer rolls back with the tools of
  the team.
- The history reads only the store. It reads no commit, no run and no deployment from GitHub, and it keeps nothing.
- The history shows the deployments that the store holds: at most the 100 newest of the environment of the row, and
  the kept live deployments of its deploy job names. The board reads no older deployment for it.
- A deployment whose deploy job is to read is in no row, so it is in no history until the board reads its deploy job.
- A deploy whose commit the store does not hold shows no subject, and its short SHA links to the commit on GitHub. A
  run that the store does not hold links to the run on GitHub.
- The store keeps only the newest status of a deployment, so the history shows one result and one time for each
  deploy, not each status that the deploy went through.
- The store does not change its tables, and `const version` stays.
- The rows of the environments page, their live commit, their newer deploy, the list of the commits behind and the
  comparison of two rows show what they show now. The name of a row becomes a link.
- The history has no page of its own and no route: it is a part of the environments page.
- `gh pipeline` does not change.

**Deferred:**
- A read from GitHub of the commit and the runs of a deploy whose commit the store does not hold.

## Codebase Context

- `pipeline.Environments` (`internal/pipeline/environment.go:16-75`) sorts the deployments of a repository by
  environment, by matrix values and newest first by ID, groups them into rows, and keeps of each row only `Live` and
  `Newer`. `environmentOf` (`:62-75`) finds the live deployment: the newest deployment with the status `success`, or
  with the status `inactive` when another row or a deployment whose deploy job is to read holds a success. A
  deployment whose deploy job is to read (`JobToRead`) counts in no row. In `internal/pipeline`, one environment and one
  set of matrix values is an `Environment`; row is the word of the page (learnings: "In internal/pipeline, one
  environment and one set of matrix values is an Environment").
- GitHub writes `inactive` only on a deployment that had the status `success`, when a new deployment of a
  non-production environment succeeds. A production environment keeps `success` on its older deployments.
- `pipeline.Deployment` (`internal/pipeline/deployment.go`): `State` (`:34-47`) maps the status to a `pipeline.State`
  and gives no state for `inactive` or no status; `DeployedAt` (`:53-58`) gives `StatusAt`, or `CreatedAt` for an
  inactive deployment, because the store keeps only the newest status (learnings: "The store keeps only the newest
  status of a deployment").
- `Store.Deployments` (`internal/store/store.go:1634-1698`) gives each deployment of a repository newest first by ID,
  with the subject of its commit when the store holds the commit. It does not select `run_id`. The deploy job read
  writes `job_name` and `run_id` together (`KeepDeployJob`, `store.go:1521-1541`, and the join of `KeepDeployments`,
  `:1480-1484`). The store keeps one row of `runs` for each run ID (`keepRun`, `:629-659`). `RunsNotCompleted`
  (`:1098-1132`) reads runs with their head SHA as `github.RunOfCommit`. 56 tests of `internal/server` and
  `internal/poll` compare whole deployments from `Store.Deployments`, so this change adds no field that
  `Store.Deployments` fills.
- The environments page (`internal/view/environments_view.go:41-129`) reads `Store.Deployments` once, makes the rows,
  and shows the list of the commits behind and the comparison of two rows from query values that `chosenRows`
  (`internal/view/chosen_rows.go`) holds: `behind`, `first` and `second`. `queryWith` (`chosen_rows.go:65-76`) builds
  each address, and the follow address keeps the query (`environments_view.go:122`). A link that opens or closes one
  part keeps the others.
- `environmentsView.addressOfCommit` (`environments_view.go:315-325`) gives the page of a commit on the board when the
  store holds the commit, and the commit on the host of GitHub of the pages when it does not. Every commit link of the
  page goes through it.
- The template (`internal/view/templates/environments.html`) has the form of two rows outside the parts that an update
  swaps (`:20-25`), the table (`:28-41`), and the parts `commits-behind` (`:43-47`) and `comparison` (`:48-55`) inside
  the section `environments`. The class `.chip` with `live`, `warn` and `bad`, and the classes of `table.envs`, are in
  `internal/view/assets/board.css:73-76` and `:251-263`.
- A run of another commit links to its details with `detailsAddresses.runDetailsAddressOf`
  (`internal/view/details_addresses.go:15-17`) on the address of its head commit
  (`commitsView.detailsAddressesOf`, `internal/view/commits_view.go:406-408`). The page of a commit answers 404 for a
  run with the event of an other run, so `groupRunFinder.shownGroupRunOf` (`internal/view/group_run_finder.go:78-101`)
  links such a run to its URL on GitHub (learnings: "A link to the details of a run that the board found outside the
  pipeline of the selected commit answers 404").
- The view tests run the page on a real store in a temporary folder: `keepDeployments`, `deployed`, `liveOn`,
  `byDeployJob` and `keepDeployJob` (`internal/view/environments_view_test.go:27-56`, `:1466-1480`). The local mode has
  its own group (`:578-636`). `internal/server/server_test.go:1111` checks the exact links of the part `environments`
  in the local mode.
- The words: a row is the page word; `live` is the deployment that a row runs now (learnings: "In gh-pipeline, live is
  the live commit of an environment now"); `chip` is a label on a row (learnings: "In internal/server, mark is
  taken"); a field that holds the name of a row is named for the name (learnings: "A field of internal/view that holds
  the name of a row is named for the name"). The class `message` is the note of the board (learnings: "In
  internal/view, the class message is the note of the board").

## Tasks

### Task 1: Give each row its deployments and the deployment that was live before its live one

**Behavior:** `pipeline.Environments` gives each row its deployments, newest first by ID, and the deployment that was
live before its live one. A deployment has a result: success also for `inactive`, because GitHub writes `inactive` only
on a deployment that succeeded. The deployment that was live before is the newest deployment of the row older than the
live one whose result is success. A deployment with no status was deployed at the time when GitHub created it.

**Acceptance Criteria:**
- [ ] Each row gives the deployments of the row whose deploy job the board read, newest first by ID, also when the
  creation times give another order. A deployment of another row, of another environment, or whose deploy job is to
  read is not among them.
- [ ] The deployment that was live before is the newest deployment of the row older than the live deployment with the
  status `success` or `inactive`. A failed, an in-progress or a no-status deployment between the two does not count.
- [ ] In a production environment, where older deployments keep the status `success`, the deployment that was live
  before is the newest older one with `success`. In a row of matrix values whose older deployments are `inactive`
  because another row succeeded, it is the newest older `inactive` one of its own row.
- [ ] A row with no live deployment, or with no older deployment of result success, has no deployment that was live
  before.
- [ ] The result of a deployment: success for `success` and `inactive`; failure for `failure` and `error`; in progress
  for `in_progress`; queued for `queued`, `pending` and `waiting`; none for no status and for a status that the board
  does not know.
- [ ] A deployment with no status was deployed at the time when GitHub created it. The time of the other statuses does
  not change.
- [ ] The live deployment and the newer deployment of each row do not change. The existing scenarios of the
  environments assert whole rows, so each gains the deployments of its row.

**Affected Files/Modules:**
- `internal/pipeline/environment.go` — the deployments of a row and the deployment that was live before
- `internal/pipeline/environment_test.go` — the scenarios of the new fields in the group `environments`, and the
  deployments of each row in the existing scenarios
- `internal/pipeline/deployment.go` — the result of a deployment, and the time of a deployment with no status
- `internal/pipeline/deployment_test.go` — a group `result`, and the case of no status in the group `deployed at`

**Patterns to Follow:**
- `internal/pipeline/environment.go:45-75`
- `internal/pipeline/deployment.go:34-58`
- `internal/pipeline/environment_test.go:106-178`
- `internal/pipeline/environment_test.go:223-300`
- `internal/pipeline/deployment_test.go:51-121`

**Testable:** Yes

**Certainty:** high — `environmentOf` (`internal/pipeline/environment.go:62-75`) finds the live deployment with the
same kind of scan over the newest-first deployments of a row, and `State` (`deployment.go:34-47`) maps the statuses.

**Blast radius:** low — a new rule over data that the page already reads; the live and newer deployments of a row stay
as they are.

**Verification:** `mise exec -- go test -tags=unit ./internal/pipeline/...` passes.

**Depends on:** None

### Task 2: Open the deploy history of a row from its name

**Behavior:** The name of each row links to the environments page with the query value `history`, which names the row
by the name that the page shows for it, as `behind` does. That page shows the deploy history of the row in the part
`environments`, below the table: a heading that names the row, and each deploy of the row newest first, with the time
of the deploy, the short SHA of its commit with a link, the subject of its commit, its result, and the chips Live and
Live before. A sentence below the deploys gives the time of the oldest deploy. The address that the updates fetch keeps
`history`, so the history changes with no reload when a deploy of the row starts or ends.

**Acceptance Criteria:**
- [ ] The name of each row links to the environments page with the query value `history` and the exact name of the
  row, for example `?history=production` and `?history=workers+%C2%B7+invoices`. The link keeps an open list of the
  commits behind and an open comparison of two rows.
- [ ] The page with `history` shows, in the part `environments` below the table, the heading "Deploy history of
  production" and a table with the columns Deployed, Commit, Result and Run. Each deploy of the row is one line, newest
  first, and the deploys of another row do not show. The column Run shows "–" in this task.
- [ ] Each deploy shows the time that the row shows for a live commit: in UTC in the layout of the board, with the time
  in RFC 3339 for the script of the board. It shows the short SHA of its commit, and the subject when the store holds
  the commit.
- [ ] The short SHA links to the page of its commit on the board when the store holds the commit, and to the commit on
  the host of GitHub of the pages when it does not, through the address rule of the rows (`addressOfCommit`).
- [ ] The result shows "Succeeded" for the result success, "Failed" for failure, "In progress" for in progress and
  queued, and "No status" for none, each as a chip with the classes of the board for those states.
- [ ] The live deployment of the row has the chip "Live", and the deployment that was live before has the chip "Live
  before". A row with no live deployment shows no chip.
- [ ] Below the deploys, the sentence "The oldest deploy that the board holds for production is from 2026-11-02 09:14
  UTC." gives the time of the oldest deploy of the history, as a time for the script of the board.
- [ ] The link "Close the history" goes to the page with no history, and keeps an open list and an open comparison. The
  count of a row, the link that closes the list, the link that closes the comparison and the form of two rows keep an
  open history.
- [ ] An address that names a row that the page does not have shows "The board holds no deploy history for uat." with
  the link "Close the history", answers 200, and shows its rows.
- [ ] The address that the updates of the page fetch keeps `history`. A fetch after a new deployment of the row with the
  status `in_progress` shows it first with "In progress"; a fetch after its status `success` shows "Succeeded" with the
  chip Live, and the chip Live before on the deploy that was live before it.
- [ ] When the store cannot read a commit of the history, the page shows "The board cannot read the deploy history of
  this environment from its store.", answers 500, and the log names the repository and the cause.
- [ ] In the local mode, the links of the history into the board are paths from the root of the board, and a commit
  that the store does not hold links to the host of GitHub that the pages get.
- [ ] The link lists of the part `environments` in the existing tests, and in `internal/server/server_test.go:1111`,
  gain the link of each row name.

**Affected Files/Modules:**
- `internal/view/chosen_rows.go` — the query value `history`, the address of the history of a row, the address with no
  history, and the other addresses that keep it
- `internal/view/environments_view.go` — the link of each row name, and the deploy history of the named row
- `internal/view/deploy_history.go` — new: the template data of the deploy history and of one deploy
- `internal/view/templates/environments.html` — the link of the row name, the part `deploy-history` in the section
  `environments`, and the field `history` of the form of two rows
- `internal/view/environments_view_test.go` — a group `deploy history`, the update of an open history in the group
  `updates`, the local mode, and the link lists that gain the row names
- `internal/server/server_test.go` — the links of the part `environments` in the local mode

**Patterns to Follow:**
- `internal/view/chosen_rows.go:16-76`
- `internal/view/environments_view.go:131-201`
- `internal/view/environments_view.go:315-325`
- `internal/view/environments_view.go:354-407`
- `internal/view/templates/environments.html:20-47`
- `internal/view/environments_view_test.go:540-564`
- `internal/view/environments_view_test.go:637-700`
- `internal/view/environments_view_test.go:1008-1020`
- `internal/view/environments_view_test.go:1290-1310`
- `internal/view/environments_view_test.go:578-636`
- `task:1`

**Testable:** Yes

**Certainty:** high — the list of the commits behind opens from a query value of `chosenRows`, stands in the section
`environments`, closes with a link that keeps the other parts, and stays open through the follow address
(`internal/view/chosen_rows.go`, `environments_view.go:162-201`, `templates/environments.html:43-47`).

**Blast radius:** low — a read of the store for the viewers who already see the rows of the repository.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/... ./internal/server/...` passes, and the page with
a history of 100 deploys, a list and a comparison open looks right in a browser at 540 and 1280 pixels (learnings:
"Look at a page of internal/server with a dump test and headless Chrome").

**Depends on:** Task 1

### Task 3: Read the run of the deploy job of each deployment

**Behavior:** The store gives, for each deployment of a repository whose deploy job names a run, the deployment ID and
the run ID, and, when the store holds the run, the run with its workflow name, its event and its URL, and the head
commit of the run. It is a second read beside `Store.Deployments`, so no existing reader of the deployments changes.

**Acceptance Criteria:**
- [ ] A deployment whose run the store holds gives the run, with its workflow name, its event and its URL, and the SHA
  of the commit of the run, marked as held. The run can be of another commit than the deployment.
- [ ] A deployment whose deploy job names a run that the store does not hold gives the run ID only, marked as not held.
- [ ] A deployment with no run, of a tool other than GitHub Actions, of a deploy job that GitHub did not give, or whose
  deploy job is to read, gives nothing.
- [ ] The read gives only the deployments of the repository, and no run that the store holds for another repository.
- [ ] A run that the store holds at a later attempt than the attempt of the deploy job gives the run as the store holds
  it.
- [ ] The read gives the deployments in the order of their IDs, newest first.
- [ ] A store that cannot read, or that fails on a later row, gives an error that names the repository, and no runs.
- [ ] The tables of the store and `const version` do not change.

**Affected Files/Modules:**
- `internal/store/run_of_deployment.go` — new: the run of the deploy job of one deployment, and whether the store holds
  it
- `internal/store/store.go` — `RunsOfDeployments`, beside `Deployments`
- `internal/store/store_test.go` — a group `runs of deployments`

**Patterns to Follow:**
- `internal/store/store.go:1098-1132`
- `internal/store/run_of_kept_job.go:1-11`
- `internal/store/store.go:1521-1541`
- `internal/store/store.go:1634-1698`
- `internal/store/store_test.go:5750-5770`
- `internal/store/store_test.go:5852-5910`
- `internal/store/store_test.go:5915-5950`

**Testable:** Yes

**Certainty:** high — `RunsNotCompleted` (`internal/store/store.go:1098-1132`) reads held runs with their head SHA, and
`RunOfKeptJob` (`internal/store/run_of_kept_job.go`) marks whether the store holds a run.

**Blast radius:** low — a read: no table, no index and no version changes.

**Verification:** `mise exec -- go test -tags=unit ./internal/store/...` passes.

**Depends on:** None

### Task 4: Show the run that made each deploy, with a link to the run

**Behavior:** Each deploy of the history shows the run of its deploy job in the column Run. A run that the store holds
shows its workflow name and links to the run on the page of the head commit of the run. A run with the event of an
other run links to the run on GitHub, because the page of its commit has no details for it. A run that the store does
not hold shows "Run on GitHub" and links to the run on the host of GitHub of the pages. A deploy with no run shows "–".

**Acceptance Criteria:**
- [ ] A deploy whose run the store holds shows the workflow name of the run, which links to
  `/repositories/{owner}/{name}/commits/{head SHA of the run}/runs/{run ID}` on the address of the board.
- [ ] A deploy whose run the store holds with the event `schedule`, `issue_comment` or another event of the other runs
  links to the URL of the run on GitHub.
- [ ] A deploy whose run the store does not hold shows "Run on GitHub", which links to
  `https://{host of GitHub of the pages}/{owner}/{name}/actions/runs/{run ID}`.
- [ ] A deploy with no run shows "–".
- [ ] In the local mode, the link to the run on the page of its commit is a path from the root of the board, and the
  link to a run that the store does not hold goes to the host of GitHub that the pages get.
- [ ] When the store cannot read the runs of the deployments, the page shows "The board cannot read the deploy history
  of this environment from its store.", answers 500, and the log names the repository and the cause.
- [ ] The page reads the runs of the deployments only for an address that names a row of the history.

**Affected Files/Modules:**
- `internal/view/environments_view.go` — the run of each deploy of the history
- `internal/view/deploy_history.go` — the name and the address of the run of a deploy
- `internal/view/templates/environments.html` — the column Run of the history
- `internal/view/environments_view_test.go` — the run of each deploy in the group `deploy history`, with runs that the
  store holds through `KeepCommit` and deploy jobs through `keepDeployJob`, and the local mode

**Patterns to Follow:**
- `internal/view/group_run_finder.go:78-101`
- `internal/view/details_addresses.go:15-17`
- `internal/view/commits_view.go:402-408`
- `internal/view/environments_view.go:315-325`
- `internal/view/environments_view_test.go:1466-1480`
- `internal/view/environments_view_test.go:845-900`
- `task:2`
- `task:3`

**Testable:** Yes

**Certainty:** medium — `groupRunFinder.shownGroupRunOf` (`internal/view/group_run_finder.go:78-101`) links a run of
another commit to its details or, for an event of the other runs, to GitHub; the variation is a run that the store does
not hold, of which the page knows only the ID, which no link of the board covers.

**Blast radius:** low — links on a page that reads the store; no write.

**Verification:** `mise exec -- go test -tags=unit ./internal/view/...` passes.

**Depends on:** Task 2, Task 3

### Task 5: Tell in docs/server.md and docs/design.md how a row opens its deploy history

**Behavior:** `docs/server.md` gets the section "The Deploy History" under "The Environments Page", and the sentences
outside it that list the parts and the reads of the page name the history. `docs/design.md` names the history in the
row Environments of the table of views.

**Acceptance Criteria:**
- [ ] "The Deploy History" tells: the link of the row name and the query value `history`, with examples for a row of
  matrix values; the heading, the columns and the order; the time of each deploy and the time of a deploy with no
  status; the subject and the links of a commit; the results and their statuses; the chips Live and Live before and
  their rules, with `inactive`; the run and its links, with the other runs and a run that the store does not hold; the
  sentence of the oldest deploy; how far back the store holds deploys (the 100 newest of the environment, the kept live
  deployments of its deploy job names, and the 10 of a backfill); the messages and the answer 500 with its log line;
  and the updates with webhooks, in the poll mode and in the local mode.
- [ ] "The Environments Page" says that the name of each row links to its deploy history, and the list of the parts
  that an update changes names the history.
- [ ] "The Store" says that the store gives the run of the deploy job of each deployment, and whether it holds the run.
- [ ] Each sentence of `docs/server.md` that lists every part of the environments page, or every read of the
  deployments, names the history (learnings: "A new page or table of the board makes the lists of docs/server.md
  short").
- [ ] The row Environments of the table of views in "The Board" of `docs/design.md` names the deploy history of a row.
- [ ] The examples of the docs give the texts of the page as the tests of tasks 2 and 4 give them.

**Affected Files/Modules:**
- `docs/server.md` — "The Deploy History", "The Environments Page", "The Store"
- `docs/design.md` — "The Board"

**Patterns to Follow:**
- `docs/server.md:1951-2026`
- `docs/server.md:1834-1950`
- `docs/server.md:590-600`
- `docs/design.md:704-710`

**Testable:** No

**Certainty:** high — "The List of the Commits Behind" (`docs/server.md:1951-2026`) tells a part of the same page that
a query value opens, with its messages and its updates.

**Blast radius:** low — documents only.

**Verification:** Each text, address and message that the docs give matches the tests of tasks 2 and 4.

**Depends on:** Task 2, Task 4

## Summary

- 5 tasks. The rule of the rows comes first, because the history shows what it gives; the history opens with its
  deploys and its commit links before the run column, which needs the store read of task 3; the documents come last.
- Covered: the history that a row opens, with the time, the commit, the subject and the result of each deploy (tasks
  1, 2), and the run that made it (tasks 3, 4); the order and the chips Live and Live before (tasks 1, 2); the links of
  each commit (task 2) and of each run (task 4); the time of the oldest deploy (task 2); the history after a deploy
  that starts or ends, with no reload (task 2).
- Not here: a read from GitHub of a commit that the store does not hold.
- No task is high blast radius. Task 4 is medium certainty: a link to a run of which the store holds only the ID.
