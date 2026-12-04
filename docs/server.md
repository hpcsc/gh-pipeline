# The gh-pipeline Server

`gh-pipeline serve` starts the board: the server that shows the pipelines of the repositories of a team. The
server is the same binary as the CLI, `gh-pipeline`. [The design](design.md#the-server) tells how the server works.

The board runs in one of two modes:

- With a public address, the board is a board for a team. It reads GitHub through its own GitHub App, and each viewer
  signs in with GitHub.
- With no public address, the board runs in the local mode, for the person at the machine. It has no GitHub App and no
  sign-in, as [The Local Mode](#the-local-mode) tells.

A statement that holds in one mode only says so.

The server runs on Linux and macOS. It does not run on Windows, because it checks the Unix mode of its credentials
file and of its store. Each release also publishes a container image of the server for Linux, as
[Start the Board From the Image](#start-the-board-from-the-image) tells.

## Start the Board

```shell
gh-pipeline serve --data /var/lib/gh-pipeline --public-address https://board.example.com
```

| Flag | Variable | Default | Value |
| --- | --- | --- | --- |
| `--data` | `GH_PIPELINE_DATA` | In the local mode, the folder `gh-pipeline` in the cache folder of the account. With a public address, none: the command needs it. | The data folder. It holds the store of the board, and with a public address the credentials file of the GitHub App, as [The Data Folder](#the-data-folder) tells. |
| `--public-address` | `GH_PIPELINE_PUBLIC_ADDRESS` | None. A start with no public address runs the local mode. | The https address at which the browsers of the team reach the board, for example `https://board.example.com`. With webhooks, GitHub must reach it too. |
| `--listen` | `GH_PIPELINE_LISTEN` | `127.0.0.1:8080` in the local mode, and `:8080` with a public address. | The address on which the server answers HTTP. In the local mode, it must be a loopback address. |
| `--keep-runs-days` | `GH_PIPELINE_KEEP_RUNS_DAYS` | `90` | The number of days that the server keeps a run, from the time when GitHub created it, as [Old Runs and Deliveries](#old-runs-and-deliveries) tells. |
| `--poll` | `GH_PIPELINE_POLL` | Off: the board learns of changes from webhooks. | The poll mode, in which the board learns of changes by polls of GitHub and not from webhooks, as [A Board That GitHub Cannot Reach](#a-board-that-github-cannot-reach) tells. |

A flag wins over its variable. `gh-pipeline serve --help` lists the flags. An empty `GH_PIPELINE_LISTEN` stops the
start: unset it to get the default. An empty `GH_PIPELINE_KEEP_RUNS_DAYS` gives the default, 90. A number of days
that is not a whole number from 1 to 36500 stops the start. An empty `GH_PIPELINE_POLL` gives the default, webhooks.
A `GH_PIPELINE_POLL` that is not a boolean, such as `true` or `false`, stops the start.

- The server creates a data folder that does not exist, with mode `0700`. The start stops when the server cannot
  create the data folder or write to it.
- The public address starts with `https://` and has a host, with a port or without one. It has no path, no query
  and no fragment: `https://example.com/board` is refused. With a public address, each address that the server sends
  to a browser or to GitHub starts with the public address, never with the host of a request. In the local mode, each
  link of a page is a path from the root of the board, with no host.
- The start stops with a message when a value is missing or wrong, or when another process uses the listen
  address. The command then exits with 1.
- An interrupt (`Ctrl-C`) or a terminate signal (`SIGTERM`) stops the server. The server first lets the requests in
  progress end, for up to 20 seconds, and then closes the store. The command then exits with 0, or with 1 when a
  request is still in progress after the 20 seconds.

### A Board That GitHub Cannot Reach

A board whose public address GitHub cannot reach, for example a board inside a private network, starts with
`--poll`:

```shell
gh-pipeline serve --data /var/lib/gh-pipeline --public-address https://board.internal.example.com --poll
```

The public address is still an https address that the browsers of the team reach. GitHub sends the browser back to
it after the setup and after each sign-in, so the setup and the sign-in work in the poll mode too. In the poll mode,
the setup page creates the App with its webhook turned off, as [The App](#the-app) tells.

These jobs of the server run in each mode:

| Job | With webhooks | In the poll mode | In the local mode |
| --- | --- | --- | --- |
| The receiver of `POST /webhooks` and the worker, as [Webhooks](#webhooks) tells | Yes | Yes | No |
| The backfill, as [The Backfill](#the-backfill) tells | Yes | Yes | Yes, with the token of `gh` |
| The deletion of old runs and deliveries, as [Old Runs and Deliveries](#old-runs-and-deliveries) tells | Yes | Yes | Yes |
| The passes that ask GitHub to send a failed delivery again, as [The Signature](#the-signature) tells | Yes | No | No |
| The reads of the installations of the App and their repositories, as [A Repository That Is Not in the Store](#a-repository-that-is-not-in-the-store) tells | No | Yes | No |
| The passes of the poll that read the pushes, the pull requests, the runs, the jobs, the deployments, the branches of the live deployments and the backfilled branches of each repository, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells | No | Yes | Yes, with the token of `gh` |

With a public address, the log at start names how the board learns of changes:

```
level=INFO msg="the board listens" address=[::]:8080 public_address=https://board.example.com learns_of_changes="from webhooks"
```

In the poll mode, the value is `learns_of_changes="by polls of GitHub"`. To move a board from one mode to the other, follow
[Move a Board Between Webhooks and Polls](#move-a-board-between-webhooks-and-polls). The log line of the local mode is in
[The Local Mode](#the-local-mode).

### The Local Mode

A start with no public address runs the board in the local mode, for the person at the machine. The local mode needs
no GitHub App, no setup page, no address of the board and no certificate. In a clone of a repository, the board shows
that repository:

```shell
gh-pipeline serve
```

Or name the repositories of the board, in the form `[HOST/]OWNER/REPO`, as
[The Repositories of the Local Mode](#the-repositories-of-the-local-mode) tells:

```shell
gh-pipeline serve octo-org/payments octo-org/ledger
```

- The board listens on `127.0.0.1:8080`. `--listen` or `GH_PIPELINE_LISTEN` gives another loopback address.
- The board keeps its data in the folder `gh-pipeline` in the cache folder of the account. `--data` or
  `GH_PIPELINE_DATA` names another data folder. The cache folder is `$HOME/Library/Caches` on macOS, and
  `$XDG_CACHE_HOME`, or `$HOME/.cache`, on Linux.
- An account with no cache folder stops the start, and the message says to give `--data` or to set `GH_PIPELINE_DATA`.
- No page needs a sign-in. The board has no setup page, no sign-in, no sign-out and no receiver of webhooks:
  `/setup`, `/signin`, `/signin/done`, `/signout` and `/webhooks` answer 404.
- The health address `/health` and the metrics address `/metrics` answer as with a public address, with no line of
  failed deliveries in the metrics, and with the lines of the rate limit of the token of `gh` with no label, as
  [Check the Health of the Board](#check-the-health-of-the-board) tells.
- The board shows the repositories that the start names, as
  [The Repositories on the Board](#the-repositories-on-the-board) tells.
- The start reads each repository once from GitHub. After the start, the board backfills each repository and polls it,
  with the token that `gh` holds for its host, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells. So
  an open page changes with no reload. The board runs no worker, no receiver of webhooks and no read of installations.
  `--poll` changes nothing in the local mode.

At start, the log says that the board runs in the local mode, gives the address to open in the browser, names the
repositories of the board, and says that the board learns of changes by polls:

```
level=INFO msg="the board listens" mode=local address=127.0.0.1:8080 address_to_open=http://127.0.0.1:8080 repositories="octo-org/payments, octo-org/ledger" learns_of_changes="by polls of GitHub"
```

The pages of the local mode need no sign-in, so the board keeps out other machines and the web pages of other sites:

- The board answers only on the loopback address: an IP address of `127.0.0.0/8` or `::1`, or the name `localhost`,
  with any port. A listen address that another machine can reach, for example `:8080` or `0.0.0.0:8080`, stops the
  start. The message names the listen address and says why. It also says to give `--listen` with a loopback address,
  or to give the board an address with `--public-address`.
- The board answers a request only when its `Host` header names the loopback address, with a port or without one. A
  request with any other host gets 403 on every path, with a message that names the host and no data of a repository.
  So a web page in another tab of the browser cannot read the board through a name that resolves to `127.0.0.1`.
- A data folder that holds `app.json`, whole or not, stops the start. The message names the file and says that a
  board with a GitHub App needs its address. It also says to give `--public-address` or to set
  `GH_PIPELINE_PUBLIC_ADDRESS`. So a board for a team never starts in the local mode by mistake.

The refusal of the listen address and the refusal of `app.json` stop the start before `gh-pipeline serve` reads
anything from GitHub and before the server opens the store, so the server writes no file in the data folder. When both
apply, the message is the one of `app.json`. The command then exits with 1.

#### The Repositories of the Local Mode

`gh-pipeline serve` takes each argument as a repository of the board, in the form `[HOST/]OWNER/REPO`, as `-R` of the
CLI does. With no host, the repository is on the host of the `gh` session, as with `-R`. With no argument, the board
shows the repository of `-R` or `GH_REPO`, else the repository of the clone in the current folder, as the CLI does:

```shell
gh-pipeline serve -R octo-org/payments
```

Before the board starts, `gh-pipeline serve` reads each repository once from GitHub, with the token that `gh` holds
for its host, as [The Token of the Local Mode](#the-token-of-the-local-mode) tells. The board gets the ID of each
repository, and its owner and name as GitHub gives them: a repository that GitHub renamed shows with its new name. Two
names of one repository, for example its old and its new name, show it once.

Each of these stops the start with a message, and the command exits with 1. The board does not start, and the server
writes no file in the data folder:

| Cause | The message |
| --- | --- |
| No argument, no `-R`, no `GH_REPO`, and a current folder that is not a clone of a GitHub repository | Says to run `gh-pipeline serve` in a clone, or to name the repositories as `[HOST/]OWNER/REPO`. |
| A name that is not in the form `[HOST/]OWNER/REPO` | Names it. |
| Names on two hosts | Names a repository on each host, and both hosts. One board of the local mode shows the repositories of one host: start one board for each host, each with its own `--listen` and `--data`. |
| `gh` holds no token for the host | Names the first repository and the host, says that `gh` holds no token for the host, and says to run `gh auth login --hostname <host>`. The start reads nothing from GitHub. |
| A repository that does not exist, or that the token cannot read | Names the repository and the host, and says to run `gh auth login --hostname <host>` with an account that can read it. |
| GitHub refuses the token | Names the repository and the host, says that the host refused the token, and says to run `gh auth login --hostname <host>`. |
| A policy of the organization refuses the token, for example SAML single sign-on or an IP allow list (GitHub answers 403) | Names the repository and the host, gives the message of GitHub, which names the cause, and says to run `gh auth login --hostname <host>` with an account that can read the repository. |
| A rate limit of GitHub | Names the repository and the host, and the time at which the limit resets. |
| Any other answer of GitHub, or a GitHub that the command cannot reach | Names the repository, the host and the cause. |

The first three causes and a host with no token stop the start before it reads anything from GitHub.

With a public address, `gh-pipeline serve` takes no repository: the board shows the repositories of the installations
of its App. A start with a public address and a name stops, and the message says so.

The store of the local mode holds exactly the repositories that the start names, as [The Store](#the-store) tells. A store
that holds an installation of a GitHub App stops a start with no public address. The message names the store and says
that a board with a GitHub App needs its address, and the store keeps its installations, its repositories and their
data. So a start with no address never removes the repositories of a board for a team, for example after
[Start the Setup Again](#start-the-setup-again) deleted `app.json`. A store that an earlier version of the server made
still gets the tables of this version first, as [The Store](#the-store) tells.

#### The Reads of the Local Mode

After the start, the board reads each repository of the local mode with the token that `gh` holds for its host, as
[The Token of the Local Mode](#the-token-of-the-local-mode) tells.

- The backfill reads each repository that the store holds as not backfilled, as [The Backfill](#the-backfill) tells: at
  start, every hour for a backfill that did not finish, and at once after the poll marks a repository to backfill.
  Each request of the backfill has a timeout of 30 seconds.
- The poll reads each repository of the store at start, and then after its wait, with the reads of the poll mode, as
  [The Poll of the Repositories](#the-poll-of-the-repositories) tells. Each request of the poll has a timeout of 10
  seconds. A new run, a new job, a push to the default branch or to a backfilled branch, a new pull request, a new
  deploy, a new status of a deployment that has not ended and a new count of the commits behind, with its list, after a
  push to the branch of a live deployment show on an open page within 60 seconds after GitHub records them, while a pass
  ends within 44 seconds and the poll waits 15 seconds between two passes.
- The board reads the rate limit of the token one minute after its newest read that succeeded or failed, as
  [The Note of Failed Reads](#the-note-of-failed-reads) tells. While the poll reads every 15 seconds, it makes no such
  read. The request has a timeout of 10 seconds.
- A page that compares two rows of the environments page reads the rate limit of the token and the commits between
  the two live commits, once for each pair of live commits, as
  [The Comparison of Two Rows](#the-comparison-of-two-rows) tells. The reads of one list share a timeout of 10
  seconds.
- A find of the form of the page of a repository reads the rate limit of the token and the commit that its input names,
  or the pull request and its commit, as [The Form That Opens a Commit](#the-form-that-opens-a-commit) tells. The reads
  of one find share a timeout of 10 seconds.

The token of a person has a rate limit of 5,000 calls each hour, and the other `gh` commands of that person use the
same limit. So the board leaves one half of the limit of the token unused, in two ways:

- The poll spreads its calls above that half over the time to the reset, as
  [The Wait Between Two Passes](#the-wait-between-two-passes) tells. With 5 active repositories, it counts at most 2,500
  calls in the hour to the reset, from any number of calls left at the start of the hour. The reads of the deployments,
  of their statuses, of the branches of the live deployments and of the backfilled branches count as the other reads
  of a pass.
- Every read of the board, the backfill too, stops when the calls left reach that half, until the reset. The board reads
  the limit, the calls left and the time of the reset from the headers of each answer of GitHub, an answer of 304 and
  the answer of `GET /rate_limit` too. While the calls left are at or below one half of the limit, the board refuses
  each of its reads itself, before GitHub sees it, until the reset. At the reset, the reads go to GitHub again. An
  answer with no header of the rate limit changes nothing, for example the answer of a GitHub Enterprise Server with
  no rate limit.

The stop holds the backfill, the poll, the reads that the poll makes to keep a change, the reads of a comparison of
two rows and the reads of a find of the form, because they all go through one record of the rate limit of the token. A backfill that reaches the stop stops with the line of
[A Backfill That Stops](#a-backfill-that-stops), whose cause names the time of the reset, and starts again within an
hour:

```
level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=12 runs=40 open_pull_requests=0 error="the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at 15:04:05 AEDT"
```

The poll then waits until the reset, and its line names the host of the token, the time of the reset and the cause:

```
level=WARN msg="a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal" host=github.com repository=octo-org/payments until=2026-11-28T15:04:05.000+11:00 error="the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at 15:04:05 AEDT"
```

A GitHub Enterprise Server with no rate limit answers `GET /rate_limit` with an error. The poll then logs once that it
cannot read the rate limit of the token, and waits 15 seconds between two passes, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells.

No page shows the calls left or the wait of the poll: the log does, and the metrics address gives the calls left and
the time of the reset, as [The Metrics Address](#the-metrics-address) tells. While the stop holds, the pages show the
note of a refusal of the rate limit with the time of the reset, because the stop also refuses the read of the rate
limit that the board makes after each minute with no other read, as [The Note of Failed Reads](#the-note-of-failed-reads)
tells.

#### The Token of the Local Mode

The token of a `gh` session can often write to the repositories of the person. The board uses it only to read. It keeps
the token in its memory, and writes it to no file, no page and no log line.

The board gets the token of the host of its repositories as `gh` does:

1. For github.com, the value of `GH_TOKEN`, else of `GITHUB_TOKEN`. For a GitHub Enterprise Server, the value of
   `GH_ENTERPRISE_TOKEN`, else of `GITHUB_ENTERPRISE_TOKEN`.
2. With no such variable, the output of `gh auth token --hostname <host>`. The board runs the `gh` of `GH_PATH`, else
   the `gh` on the `PATH`, and `gh` gives the token of its keyring or of its config file. A `gh` that fails gives no
   token, and the board writes nothing of its output to the standard error.

The board adds the token only to a request over https for the API of the host: `https://api.github.com` for
github.com, and the host of a GitHub Enterprise Server for its repositories. The HTTP client of the board holds no
token, so a request that GitHub sends on to another host, or to http, carries no token.

The start reads the token once, before it reads the repositories that it names. After the start, the board reads the
token from `gh` again at these times, and at no other time:

- Before its first request to GitHub.
- Before the next request after GitHub answers 401 to the token.
- Before the first request 15 seconds or more after the last read.

Requests at the same time wait for one read. With no token from `gh`, the board sends no request to GitHub.

While GitHub refuses the token, or `gh` holds no token for the host, `/`, the page of each repository, the page of
each commit and the environments page of each repository show the reason above their data, and the data stays as the
store holds it:

| Cause | The message on each page |
| --- | --- |
| GitHub answers 401 to the token, for example after the person revokes it on GitHub | `GitHub refuses the token that gh holds for github.com: run gh auth login --hostname github.com, and the board continues with no restart. For a token of GH_TOKEN or GITHUB_TOKEN, start the board again with a new value.` For a GitHub Enterprise Server, the message names `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN`. |
| `gh` holds no token for the host, for example after `gh auth logout` | `gh holds no token for github.com: run gh auth login --hostname github.com, and the board continues with no restart.` |

The first answer that is not 401 ends the message of a refused token. Each change of the message sends an update to
each open page of each repository, as [Updates With No Reload](#updates-with-no-reload) tells. So an open page of a
repository or of a commit shows the message, and hides it again after a new login, with no reload, and its stream
stays open in between. The list of repositories `/` follows no updates: it shows the message at its next load.

While GitHub refuses the token, or `gh` holds none, the backfill and the poll log each read that fails, with the
cause:

```
level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com refused the token: Bad credentials"
level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 error="gh holds no token for github.com: run gh auth login --hostname github.com"
```

These reads show no note of failed reads: GitHub answers 401 to a refused token, and with no token the board sends no
request, as [The Note of Failed Reads](#the-note-of-failed-reads) tells.

`gh auth login` and `gh auth logout` take effect with no restart:

- After a new `gh auth login`, the board gets the new token at its next read of the token: at the next request after a
  401, or at the first request 15 seconds or more after the last read. The next pass of the poll reads with it. When the board can read again, the
  backfill of each repository that a failed read stopped starts again at once, and does not wait for the hour.
- After `gh auth logout`, `gh` holds no token. The first request 15 seconds or more after the last read of the token
  reads it again and gets none. From that request on, no request carries the old token, also when GitHub still accepts
  it, and each page says that `gh` holds no token.

A token from a variable stays the same while the board runs, because the variables of a process do not change. To
use another token of a variable, start the board again with the new value.

### Start the Board From the Image

Each release publishes the container image `ghcr.io/hpcsc/gh-pipeline` for Linux on amd64 and arm64. The image
starts `gh-pipeline serve` with the data folder `/data` and the listen address `:8080`. Give it the public address
and a named volume for `/data`:

```shell
docker run --detach --name gh-pipeline --restart unless-stopped --stop-timeout 30 \
  --env GH_PIPELINE_PUBLIC_ADDRESS=https://board.example.com \
  --volume gh-pipeline-data:/data \
  --publish 127.0.0.1:8080:8080 \
  ghcr.io/hpcsc/gh-pipeline:latest
```

- The tag `latest` is the last release that is not a prerelease. The tag of a release, for example `v0.2.0`, keeps
  the board on that release.
- `--publish 127.0.0.1:8080:8080` lets only the host reach port 8080. The proxy that holds the certificate runs on
  the host and sends each request to `127.0.0.1:8080`, as
  [The Proxy in Front of the Server](#the-proxy-in-front-of-the-server) tells.
- `docker logs gh-pipeline` shows the log of the server, with the setup link before the setup.
- The image needs the public address. With none, the server starts in the local mode and stops at once, because the
  listen address `:8080` of the image is not a loopback address.
- Give the other flags of the table after the name of the image, for example
  `ghcr.io/hpcsc/gh-pipeline:latest --keep-runs-days 30`, or give their variables with `--env`.
- `docker stop` sends a terminate signal. When the server does not stop within the stop timeout, Docker kills it.
  The stop timeout of Docker is 10 seconds unless you give one, so `--stop-timeout 30` gives the requests in
  progress their 20 seconds.

The server in the image runs as the user `65532`, which is not root, so this user must own the data folder. `/data`
in the image belongs to this user, with mode `0700`, and Docker gives a new named volume the same owner and mode. A
folder of the host in place of the named volume must belong to the user `65532` too. Otherwise the start stops,
because the server cannot write to the data folder:

```shell
sudo install -d -o 65532 -g 65532 -m 0700 /var/lib/gh-pipeline
docker run --detach --name gh-pipeline --restart unless-stopped --stop-timeout 30 \
  --env GH_PIPELINE_PUBLIC_ADDRESS=https://board.example.com \
  --volume /var/lib/gh-pipeline:/data \
  --publish 127.0.0.1:8080:8080 \
  ghcr.io/hpcsc/gh-pipeline:latest
```

The image holds no credentials file and no store. The volume keeps them after a restart and after a change to a new
image, as [The Data Folder](#the-data-folder) tells.

### The Proxy in Front of the Server

The server answers plain HTTP. It does not get or renew a certificate. With a public address, a proxy in front of the
server holds the certificate of the public address and sends each request to the listen address. For example, with
[Caddy](https://caddyserver.com/):

```
board.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

With webhooks, GitHub sends the webhooks of the App to the public address, so GitHub must reach it from the internet.
In the poll mode, only the browsers of the team must reach it. A board in the local mode needs no proxy: the browser on
the machine opens the address of its log.

The proxy must send the stream of updates of a page as the server writes it, with no buffer, as
[Updates With No Reload](#updates-with-no-reload) tells. Caddy sends server-sent events with no buffer. nginx keeps no
buffer for the stream, because the server sends the header `X-Accel-Buffering: no`. A proxy that closes an idle
connection must wait more than 15 seconds, the time between two comment lines of a stream.

Each open page of a repository holds one connection for its stream. Over HTTP/1.1, a browser opens at most six
connections to one host, so a seventh page of the board in the same browser waits. A proxy that answers with HTTP/2, as
Caddy does, puts the streams of a browser on one connection, so the browser can keep more than six pages of the board
open.

## Set Up the GitHub App

A board with a public address reads GitHub through its own GitHub App. The setup page creates the App with one button.
A board in the local mode has no App and no setup page. [Set Up the Board for a Team](setup.md) gives each step in
order, from the start of the server to the first sign-in.

1. Start the server with its public address. Before the setup, the server writes the setup link to its log:

   ```
   level=INFO msg="open the setup link to create the GitHub App of the board" setup_link=https://board.example.com/setup/QFA2NQIOXTOMHCLSBCVKNXKYVO
   ```

   The setup link is the address of the setup page with a random value. The value changes at each start.
2. Open the setup link. The page has one button, **Create the GitHub App**, and a field for the organization that
   owns the App. Without the value of the setup link, the setup page has no button. Before the setup ends, the setup
   pages are open to anyone who reaches the public address, so only the person with the server log can create the
   App.
3. Give the organization of your team, or leave the field empty. Then click the button.
4. GitHub shows the App that the board asks for. Create it on GitHub. GitHub then sends your browser back to the
   board, and the server gets the credentials of the App.
5. The page of the return shows the name of the App, the account that owns it, and a link that installs the App.
   Install the App on the repositories of the team. After the setup, the setup page also needs a sign-in, as
   [Sign In to the Board](#sign-in-to-the-board) tells.

### The Organization That Owns the App

GitHub installs a private App only on the account that owns it. Give the organization of the team, so that the App
can go on the repositories of that organization. You must be an owner or an App manager of the organization to
create an App for it. With an empty field, GitHub creates the App for your own account, and the App can go only on
your own repositories.

An organization name has only letters, digits and hyphens. The page refuses another name, or a form larger than
4 KiB, and sends nothing to GitHub.

### The App

The App is private. Its name is `gh-pipeline` and the host of the public address, for example
`gh-pipeline board.example.com`, cut to the 34 characters that GitHub allows. It reads, and it changes nothing in a
repository:

| Permission | Access |
| --- | --- |
| Actions | Read |
| Checks | Read |
| Contents | Read |
| Deployments | Read |
| Pull requests | Read |
| Metadata | Read |

The board reads the error annotations of a failed job from the check run of the job, and GitHub gives the check runs
of a private repository only to an App with the Checks permission. An App that an earlier version of the setup created
has no Checks permission. To give it the permission, open **Developer settings**, then **GitHub Apps**, then the App,
and under **Permissions & events**, **Repository permissions**, give **Checks** the access **Read-only** and save. The
owner of each installation then accepts the new permission on the page of the installation. Until then, GitHub
answers 403 to the read of the error annotations of a private repository, and the board logs it, as
[The Work of a Delivery](#the-work-of-a-delivery) tells. The other reads work as before.

With webhooks, GitHub sends the webhooks `workflow_run`, `workflow_job`, `push`, `deployment_status` and
`pull_request` to `/webhooks` at the public address. GitHub also sends `installation` and `installation_repositories`
to every App whose webhook is on. [Webhooks](#webhooks) tells what the server does with them. The server also asks
GitHub to send a failed delivery of the webhook of the App again, as [The Signature](#the-signature) tells. That
request needs no permission, and it changes nothing in a repository.

In the poll mode, the App has its webhook turned off and subscribes to no event, so GitHub sends the board no
webhook. The webhook keeps its URL, `/webhooks` at the public address. The server then asks GitHub to send no delivery
again. The setup page shows the same button and the same text in both modes.

GitHub sends a browser back to these addresses at the public address:

| Address | When |
| --- | --- |
| `/setup/done` | After GitHub creates the App |
| `/signin/done` | After a viewer signs in |
| `/` | After a person installs the App |

### The Return From GitHub

The button gives your browser a random state, for one hour. GitHub sends your browser back with that state and a
code, and the server sends the code to GitHub for the credentials of the App. The server takes a return only with a
state that it gave the same browser in the last hour, and it takes each state one time. For another return, the page
shows a message and the server changes no file.

GitHub keeps each code for one hour, and gives the credentials of a code one time. The server waits up to 10 seconds
for the answer of GitHub. When GitHub refuses the code or does not answer, the page shows why. GitHub creates the App
before it sends your browser back, so after a return that fails, GitHub keeps an App that the board does not use.
Delete it as [Start the Setup Again](#start-the-setup-again) tells, then open the setup link again.

The credentials of the App are its ID, its slug, its client ID, its client secret and its private key. A return
without one of them fails. GitHub also gives the webhook secret of the App, which the server needs to check a
delivery:

- In the poll mode, the setup ends also when GitHub gives no webhook secret.
- With webhooks, a return with no webhook secret fails: the server writes no file, and the page says that GitHub gave
  the App no webhook secret and that GitHub keeps the App.

## The Data Folder

| File | Holds |
| --- | --- |
| `app.json` | With a public address, the credentials of the GitHub App, as [The Credentials File](#the-credentials-file) tells. |
| `board.db` | The store: the installations of the App and their repositories, from the deliveries of webhooks or from the reads of the installations in the poll mode, or in the local mode the repositories that the start names; the commits, runs, jobs, workflow files and pull requests that the backfill of each repository and of each branch, the worker and, in the poll mode and the local mode, the poll keep; the deployments, each with its deploy job, that the backfill, the worker and, in the poll mode and the local mode, the poll keep; and each delivery of a webhook, as [The Store](#the-store) tells. |
| `board.db-wal`, `board.db-shm` | The files that SQLite adds beside the store while the server runs. The server removes them when it stops. |

The server gives each of these files mode `0600`, so only the user of the server can read them, and the data folder
has mode `0700` when the server creates it. The credentials file and the store stay after a restart, as
[After a Restart](#after-a-restart) tells.

In the local mode, the data folder holds no credentials file: a data folder with `app.json` stops the start, as
[The Local Mode](#the-local-mode) tells. With no data folder named, the data folder is the folder `gh-pipeline` in the
cache folder of the account. The store of the local mode holds the repositories that the start names and no
installation. The local mode writes no delivery to it. Its backfill, the backfill of its branches and its poll keep the
commits, runs, jobs, workflow files, pull requests and deployments of those repositories, with the commit and the runs
of each live deployment, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells.

### The Credentials File

With a public address, the server writes the credentials of the App to `app.json` in the data folder, with mode `0600`: only the user of
the server can read it. The file holds the ID, the slug, the name and the owner of the App, its client ID, its
client secret, its webhook secret and its private key. The webhook secret is empty when GitHub gave none, as
[The Return From GitHub](#the-return-from-github) tells. The server writes the file in one step, so a stop during the
write leaves no file or the whole file. No page and no log line of the server holds the client secret, the webhook
secret or the private key.

### The Store

The store is a SQLite database in WAL mode, in the file `board.db`. The server creates it at the first start. It has
these tables:

| Table | Key | Holds |
| --- | --- | --- |
| `installations` | `id`, the installation ID | `account`, the login of the account of the installation |
| `repositories` | `id`, the repository ID | `installation_id`, `owner` and `name` |
| `deliveries` | `id`, the delivery ID | `sequence`, the order of receipt; `event`; `payload`; and in UTC the time of receipt `received_at` and the time of the work `worked_at`, which is empty until the worker works the delivery |
| `commits` | `repository_id` and `sha` | `subject`, the first line of the message of the commit; `author`, the name of the author in the commit; `committed_at`, the time of the committer in UTC; `parents`, the SHAs of the parents of the commit in their order, as a JSON list; and `on_default_branch`, 1 for a commit of the default branch and 0 for a commit that the store keeps only as the head commit of a pull request, as the commit of a deployment or as an opened commit |
| `runs` | `id`, the run ID, and `attempt` | `repository_id` and `head_sha`, the commit of the run; `run_name`, the run name that GitHub gives as `display_title`; `workflow_name`; `workflow_path`, the path of the workflow file of the run; `workflow_blob_sha`, the blob SHA of the workflow file at the commit of the run, which the backfill or the worker read, empty when the server got no file; `event`; `head_branch`, the head branch that GitHub gives the run, which is the tag for a run of a tag push; `actor`, `status`, `conclusion` and `url`; and in UTC `created_at`, `started_at` and `ended_at` |
| `jobs` | `id`, the job ID | `run_id` and `run_attempt`, the run of the job; `position`, the order of the job in its run; `name`, `status` and `conclusion`; in UTC `created_at`, the time that GitHub created the job, `started_at` and `ended_at`; `failed_step_number` and `failed_step_name`, the number and the name that GitHub gives the failed step of a completed job, which is the first step, in the order of GitHub, whose conclusion is `failure`, or 0 and empty when no step failed; and `step_count`, the count of the steps that GitHub gives a completed job, 0 for a job that has not completed. The number of a step is not always its place in the list of the steps |
| `job_annotations` | `job_id`, the job ID | `annotations`, the first 10 error annotations that the board read for the job, in the order of GitHub, as a JSON list of objects with `message`, `path`, `line` and `url`, the address of the line on GitHub, where an annotation that names no file has an empty `path` and `url` and the `line` 0; and `more`, the count of the other error annotations of the read. A row says that the board read the error annotations of the job, also when the read gave none. A row goes with its job |
| `approvals` | `run_id` and `run_attempt`, the attempt of a run, and `environment`, the name of an environment that the attempt waits for, with no regard to case | `reviewers`, the people and the teams that can approve the deploy, in the order of GitHub, as a JSON list of objects with `name`, the login of a person or the name of a team, and `team`, true for a team; `pending`, 1 while the newest read of GitHub lists the environment as one that the attempt waits for, and 0 after a read that does not; and of the newest review, once a reviewer answered, `approved`, 1 for an approval and 0 for a rejection, `reviewed_by`, the login of the reviewer, `comment`, and `reviewed_at`, the time of the review in UTC. `approved` is NULL while no reviewer answered |
| `workflow_files` | `repository_id`, `path` and `blob_sha`, the SHA that GitHub gives the content of the file | `content`, the content of the workflow file as GitHub gives it |
| `pull_requests` | `repository_id` and `number` | `title` and `url`, the address of the pull request on GitHub; `head_sha`, the head commit of an open pull request, empty for a merged one; and `merge_commit_sha`, the commit that the merge of a merged pull request put on its base branch, empty for an open one |
| `deployments` | `repository_id` and `id`, the deployment ID | `environment`, the name of the environment of the deployment; `sha`, the commit that it deployed; `ref`, the branch of the deploy with no `refs/heads/`, or a tag or a SHA as GitHub gives it; `created_at` in UTC; and of the newest status that the board read of the deployment `status`, its state as GitHub gives it, `status_id`, its ID, and `status_at`, its time in UTC; and of the commits behind that the board read for the deployment `commits_behind`, the number of commits that the branch of the deploy holds after the commit, and `on_branch`, 1 when the branch holds the commit and 0 when it does not; and of the deploy job of the deployment `job_id`, the ID of the job of GitHub Actions that the newest status names, `job_name`, the name of that job, `run_id`, the run of the job, and `workflow_path` and `workflow_blob_sha`, which name the row of `workflow_files` that holds the workflow file of that run. A deployment of which the board read no status has an empty `status` and the `status_id` 0, and a deployment of which it read no commits behind has an empty `commits_behind` and `on_branch`. A deployment whose status names no job has the `job_id` 0. A deployment whose deploy job is to read has the `job_name` NULL, and a deploy job that GitHub did not give has an empty `job_name` |
| `newest_commits_behind` | `repository_id`, `deployment_id` and `position`, the place of the commit in the list, 0 for the newest | `sha`, `subject`, the first line of the message of the commit, and `author`, the name of the author in the commit, of one of the newest commits that the branch of the deploy holds after the commit of the deployment, as the read of the commits behind gave them. A row goes with its deployment |
| `backfills` | `repository_id` | `finished_at`, the time in UTC when the backfill of the repository finished |
| `branches` | `repository_id` and `name`, the name of the branch with its case | `default_branch`, 1 for the default branch of the repository and 0 for another branch; `newest_run_at`, the time in UTC that GitHub created the newest run of a push or of a manual run of the branch, empty for a default branch with no such run; and `backfill_asked_at` and `backfill_finished_at`, the times in UTC of the newest mark of the branch to backfill and of the end of its newest backfill. `backfill_asked_at` is empty when the branch does not wait for a backfill, and `backfill_finished_at` is empty until the first backfill of the branch finishes |
| `branch_commits` | `repository_id`, `branch` and `sha` | No other column: a row says that the commit `sha` is a commit of the branch `branch`, which the backfill of the branch or a push to the backfilled branch kept. A row goes with its commit and with its branch |
| `opened_commits` | `repository_id` and `sha` | `opened_at`, the time in UTC when a find of the form kept the commit as an opened commit; and `backfill_finished_at`, the time in UTC when the backfill of the opened commit kept its runs, empty while the opened commit waits for its backfill. A row goes with its commit |

A time that GitHub did not give, for example the end of a run in progress, is `0001-01-01T00:00:00.000000000Z`. The
store gives the commits of the default branch of a repository newest first by `committed_at`, and commits with the same
time in the order that it kept them. It gives the commits of a branch in the same way, and commits with the same time in
the order that it kept them as commits of the branch. The head commit of a pull request is not a commit of the default
branch, unless the backfill or a push to the default branch kept it as a commit of the default branch too. A commit that
the store keeps for a deployment and did not hold before is not a commit of the default branch either: the store does
not decide whether the default branch holds it, and a commit that it held keeps its flag. A commit that the backfill of
a branch keeps follows the same rule. The store gives the pull requests of a repository by number, newest first. The
store keeps each workflow file once for its repository, path and blob SHA: the runs of many commits and the deploy jobs
with the same file share one row. A repository that leaves the store takes its commits, their runs, the jobs, the error
annotations of the jobs and the approvals of those runs, its workflow files, its pull requests, its deployments with
their newest commits behind, its branches, the commits of its branches, its opened commits and its backfill with it.
The store keeps a
delivery for 14 days, and a run for the days to keep runs, except a run of a commit that a deployment names, as
[Old Runs and Deliveries](#old-runs-and-deliveries) tells.

The store keeps one default branch for each repository. A keep of another default branch keeps the branch that was the
default as a branch, with the time of its newest run. For each branch, the store keeps the later of the time
of the newest run that it holds and the time of a keep, so the keep of an older run does not move a branch down. A keep
of a branch for a repository that the store does not hold keeps nothing. The store gives the branches whose newest run
is at or after a time, the newest run first, two of the same time in the order of their names, with no default branch.

The store marks a branch other than the default branch to backfill, with the time of the mark, and gives the branches
that wait for a backfill, the oldest mark first. It marks a branch backfilled only when it holds each commit that the
backfill kept as a commit of the branch. Else the repository left the store during the backfill, and the branch is not
marked. A mark to backfill that came after the start of a backfill stays, so the branch waits for a backfill again. A
commit is a commit of a backfilled branch when a branch whose backfill finished holds it. The store keeps the commits
of a push to a branch only when the branch is backfilled, does not wait for a backfill and is not the default branch,
and it checks that in the same write as the keep. It gives the backfilled branches of a repository that do not wait for a backfill, with no
default branch, the newest run first, two of the same time in the order of their names.

The store keeps a commit that a find of the form gives and that it does not hold as an opened commit, with the time of
the open, as [The Form That Opens a Commit](#the-form-that-opens-a-commit) tells. It keeps the commit off the default
branch, with the subject, the author, the time and the parents that the find read. A keep of a commit that the store
holds keeps nothing: the commit keeps its flags, its runs and its jobs, and does not become an opened commit. The store
checks that in the same write as the keep, so a commit that comes into the store between the find and the keep stays
as it is. A keep of an opened commit keeps its time of open and the end of its backfill. An opened commit waits for its
backfill until the backfill keeps its runs, as
[The Backfill of an Opened Commit](#the-backfill-of-an-opened-commit) tells. The store gives the opened commits that
wait, of every repository, the one opened first first, each with its repository. It keeps the runs that the backfill
read, each at the newer state, their jobs, the workflow files and the end of the backfill in one step, and keeps
nothing for an opened commit that it no longer holds when it writes them. The store keeps at most 100 opened commits
for each repository. The keep of the 101st removes the opened commit that a viewer opened first, and also its commit,
with its runs, their jobs and their approvals, when no push, branch, pull request or deployment holds the commit: when
it is not a commit of the default branch, a commit of a branch, the head commit of a pull request or the commit of a
deployment. The opened commits of another repository stay.

The store keeps each commit that a deployment of the store names, with its runs. The removal of the old head commit of
a pull request, the removal of the head commits that no open pull request needs, the trim of old deployments and the
deletion of old runs leave such a commit and its runs. When the trim removes the last deployment that names a commit
that is not a commit of the default branch, and no open pull request names it either, the commit leaves the store with
its runs, their jobs with their error annotations, and their approvals.

The store keeps the approvals of the attempt of a run that it holds, one for each environment. A keep of the approvals
of a run that the store does not hold, or holds at another attempt, keeps nothing. A keep holds what one read of GitHub
gave for the attempt, and the store matches the environments with no regard to case:

- An environment that the read lists as pending takes the people and the teams of the read, and is pending. It keeps
  the review that the store held for it, so a second wait of the environment in the attempt does not erase the review
  of the first.
- An environment that a review names takes that review, and is no longer pending. A review that names no reviewer
  keeps the reviewers that the store held for its environment, so an approval keeps who could approve it after the
  review.
- An environment that the store holds and the read does not name keeps its reviewers and its review, and is no longer
  pending: its wait ended, for example at the end of a wait timer or at a cancel.

A newer attempt of a run removes the approvals of the earlier attempt, as it
removes its jobs, and a run that leaves the store takes its approvals with it: the deletion of old runs, a commit that
leaves the store and a repository that leaves the store remove them.

The store keeps the error annotations that the board read for a job that it holds, in one row for the job. A keep
replaces the row that the store held for the job, and a keep for a job that the store does not hold keeps nothing: the
store checks the job in the same write. The error annotations go with their job: a newer attempt of a run removes them
with the jobs of the earlier attempt, and a run that leaves the store takes them with its jobs. The keep of a job tells
the server to read the error annotations of the job when the job is in the state failure, the store holds no error
annotations of it, and the store holds the error annotations of fewer than 20 jobs of the attempt of its run. After
the keep of a run, the store gives the failed jobs of the attempt whose error annotations it does not hold, in the
order of the jobs, at most as many as bring the jobs of the attempt with error annotations to 20.

The removal of the old head commit of a pull request, the removal of the head commits that no open pull request needs
and the removal of the commits of the trimmed deployments also leave each commit of a branch and each opened commit,
with its runs. The store
removes no commit of a branch: not by its age, not after a force push, and not after GitHub deletes the branch. The
deletion of old runs deletes the old runs of such a commit, as it does for a commit of the default branch.

The store gives the deployments of a repository newest first by ID, each with the subject of the commit that the store
holds for its SHA in that repository, as a commit of the default branch, as the head commit of a pull request, as the
commit of a deployment or as an opened commit, and with its commits behind when the board read them. A deployment that
the store holds takes
the status of a keep only when the ID of that status is greater than the ID of the status that it holds, or when it
holds no status, so an older status never replaces a newer one. A keep of a newer status keeps the commits behind of the
deployment. With the count and whether the branch holds the commit, the store keeps the newest commits behind that the
same read gave, at most 100, newest first, as [The Backfill](#the-backfill) tells. A keep of the commits behind writes
the count and the newest commits behind in one step, in place of the newest commits behind that the deployment held, so
a read that gave no commit leaves the deployment none. The store gives the count, whether the branch holds the commit
and the newest commits behind of one deployment of a repository in one read, the newest first, and none for a deployment
that it does not hold or whose commits behind the board did not read. The store keeps the commit of a deployment, and
its commits behind, only for a deployment that it holds when it writes them, so a deployment that the trim removed
during the reads of the backfill or of the worker gets neither. After each keep, the store trims each environment of the
keep: it holds the 100 newest deployments, by ID, of the environment, and also the newest deployment whose status is
`success` or `inactive` of each of the 100 newest deploy job names of the environment, and deletes the other
deployments, with their newest commits behind. So the deployment of a matrix value that deploys less often than the
other values of its environment stays, with its commit. A job name that changes on each run, for example one that holds
the version of the release, makes each deployment the newest of its name, and the bound of 100 names keeps such an
environment at 200 deployments at most. A deployment with no job name, for example one whose deploy job is to read,
stays only among the 100 newest. The store deletes no deployment by its age: an environment that someone deletes on
GitHub keeps its deployments, and its row on [The Environments Page](#the-environments-page), until its repository
leaves the store or the store rebuilds its tables.

The deploy job of a deployment is the job of GitHub Actions that the newest status of the deployment names: the job of
the path `/<owner>/<name>/actions/runs/<run ID>/job/<job ID>` of the `log_url` of the status, or of its `target_url`
when the `log_url` is empty. GitHub Actions writes one deployment for each job that names an environment, so each value
of a matrix job gets its own deployment and its own deploy job. A status of a tool other than GitHub Actions, whose URL
has another path, names no deploy job. The store keeps the job ID of the first status that names one, and a later
status keeps it. When the store holds that job as a job of a run that it keeps with its workflow file, the keep of the
deployment takes the name of the job, the run and the file in the same step. Else the deploy job is to read: the
backfill, the worker and the poll read it from GitHub, as [The Backfill](#the-backfill) and
[A Deployment Status](#a-deployment-status) tell, and the store keeps the name of the job, its run and the workflow
file of the run. A job, a run or a file that GitHub does not give leaves the deploy job read with no file. The store
keeps a deploy job only for a deployment that it holds when it writes it.

The store also gives the run of the deploy job of each deployment of a repository whose deploy job names a run, newest
first by ID, in a read of its own beside the read of the deployments. It gives the ID of the run, and, when it holds
the run for that repository, whether it holds the run, the workflow name, the event and the URL of the run, and the SHA
of the head commit of the run, which can be another commit than the commit of the deployment. The store holds one row
for each run ID, at the newest attempt that it read, so it gives that attempt also when the deploy job ran in an
earlier attempt. A deployment with no deploy job, with a deploy job that GitHub did not give or with a deploy job to
read gives no run. [The Deploy History](#the-deploy-history) shows these runs.

The store keeps no matrix value. At each read of the deployments, it gives each deployment the matrix values that the
name rule of [The Graph](#the-graph) reads from the name of its deploy job in the workflow file of its run: the same
rule that finds the YAML key and the matrix values of a job on the page of a commit. A job of no matrix, a job that no
YAML job of the file matches, a deploy job with no file and a deployment with no deploy job have no matrix values. The
read parses each workflow file once. The environments page and the Live chips show the matrix values in the name of
each row, as [The Environments Page](#the-environments-page) tells. No page shows the name of a deploy job.

In the local mode, each start makes the store hold exactly the repositories that it names, as
[The Repositories of the Local Mode](#the-repositories-of-the-local-mode) tells, with `installation_id` 0. A repository
that the store holds and that the start names keeps its data, also under a new owner or name. A repository that an
earlier start named and this start does not name leaves the store with its data. The server makes this change in one
step before the board answers a page, so an error leaves the store as it was, and the start stops with a message that
names the file. The same step checks that the store holds no installation, so a store that holds one, also one that
another process writes during the start, stops the start and keeps its repositories.

The store records the version of its tables in the `user_version` of SQLite. At start, the server compares it with
the version of the tables that the server makes:

- A store of the same version keeps all of its rows.
- A store that an earlier version of the server made drops and creates again the tables that the backfill fills:
  `commits`, `runs`, `jobs`, `job_annotations`, `approvals`, `workflow_files`, `pull_requests`, `deployments`,
  `newest_commits_behind`, `backfills`, `branches`, `branch_commits` and `opened_commits`. The store keeps its
  installations, repositories and deliveries, and the backfill reads each repository again, as
  [The Backfill](#the-backfill) tells. The server makes this change in one step, so an error during the change leaves the
  store as it was, and the start stops with a message that names the file. The tables of version 4 are the first with
  `deployments`, the tables of version 5 are the first with the commits behind of a deployment, the tables of
  version 6 are the first with the deploy job of a deployment, the tables of version 7 are the first with the run
  name of a run, the tables of version 8 are the first with the branches of a repository and the commits of a
  branch, the tables of version 9 are the first with the creation time of a job, the tables of version 10 are the
  first with the approvals of a run, the tables of version 11 are the first with the newest commits behind of a
  deployment, the tables of version 12 are the first with the failed step and the count of steps of a job, the
  tables of version 13 are the first with the head branch of a run, the tables of version 14 are the first with the
  error annotations of a job, and the tables of version 15 are the first with the opened commits. So the first start
  of a server with version 15 on a store of version 14 or older backfills each repository again, and the backfill reads
  the head branch of each run, which comes with the runs, the
  failed step and the count of steps of each job, which come with the jobs, the creation time of each job, the default
  branch and the branches of the runs of each repository, the run name of each run, the deploy job of each deployment
  and the commit, the runs and the commits behind of each live deployment with their newest commits, at the cost that
  [The Calls to GitHub](#the-calls-to-github) gives. The backfill reads no approval, as
  [The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells, and no error annotation, as
  [The Work of a Delivery](#the-work-of-a-delivery) tells. The rebuild drops the opened commits too, so the page of a
  commit that a viewer opened before the rebuild answers 404 until a find opens it again. A server of version 14 then
  refuses the store, as the next item tells.
- A store that a newer version of the server made stops the start with a message that names the file, and the server
  changes nothing in it. Start that newer version of the server again.

To look at the deliveries, for example to find why a webhook changed nothing, read the store with `sqlite3`:

```shell
sqlite3 /var/lib/gh-pipeline/board.db 'SELECT id, event, received_at, worked_at FROM deliveries ORDER BY sequence'
```

Do not change the store while the server runs. When the server stops, `board.db` holds all of the data, so a copy
of the data folder after a stop is a whole backup.

## After a Restart

With a public address, at each start the server reads `app.json`. When the file is there, the setup stays: the server writes no setup
link to its log, and the setup page shows a signed-in viewer the App and its install link, with no button. The
sign-ins do not stay: after a restart, each viewer signs in again.

The store stays: the installations, the repositories, the commits, runs, jobs with their error annotations,
approvals and workflow files, the pull requests, the
deployments, the branches, the backfills that finished, and the deliveries. A repository whose backfill finished is not read again, unless the worker
or the poll marked it to backfill, as [A New Run](#a-new-run) and [The Poll of the Repositories](#the-poll-of-the-repositories)
tell. The first start of a server that makes a newer version of the
tables reads every repository again, as [The Store](#the-store) tells. With a GitHub App, at start the worker works each
delivery that it did not work before the stop, in the order received, before the deliveries that come in after the start. A delivery
that the worker worked before the stop is not worked again. With webhooks, at start the server also asks GitHub to
send again each delivery that failed in the last 3 days, for example while the server was stopped, as
[The Signature](#the-signature) tells. In the poll mode, at start the server reads the installations of the App and
their repositories, so a change to an installation while the server was stopped reaches the store at start, as
[A Repository That Is Not in the Store](#a-repository-that-is-not-in-the-store) tells. The first pass of the poll after
the start then reads each repository with no ETag, so the store gets each push, each change of a pull request, of a
run and of a job, each new deployment that the rules of the poll keep and each new status of a deployment that has not
ended, that GitHub made while
the server was stopped, and the poll counts again the commits
behind of each live deployment of a branch, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells.

A stop while the worker works an installation delivery leaves that delivery not worked, or worked with all of its
changes. A stop while the worker works a `workflow_run` or `workflow_job` delivery can come after the store keeps the
run or the job, and before the worker marks the delivery worked. After the start, the worker works that delivery again,
and the run or the job keeps the same state, by the rule of the newer state that
[The Work of a Delivery](#the-work-of-a-delivery) tells.

The start stops with a message that names the file when:

- The group or other users can open `app.json` or `board.db`. Give the file mode `0600`, for example with
  `chmod 600 /var/lib/gh-pipeline/app.json`.
- `app.json` does not hold a whole set of credentials: the ID, the slug, the client ID, the client secret and the
  private key of the App. Start the setup again.
- The server cannot open `board.db`, for example because the file is not a SQLite database.
- A newer version of the server made the tables of `board.db`.
- With webhooks, `app.json` holds no webhook secret, for example after a setup in the poll mode. The server cannot
  check a delivery without it. Start the board with `--poll`, or give the App a webhook, as the steps below tell.

To give the App a webhook, GitHub must reach the public address. Then:

1. Stop the server.
2. In the settings of the account that owns the App, open **Developer settings**, then **GitHub Apps**, then the App.
3. Under **Webhook**, tick **Active**, check that the **Webhook URL** is `/webhooks` at the public address, and give a
   **Webhook secret**: a long random value, for example from `openssl rand -hex 32`.
4. Under **Permissions & events**, then **Subscribe to events**, tick **Workflow run**, **Workflow job**, **Push**,
   **Deployment status** and **Pull request**.
5. Write the same secret as the value of `webhook_secret` in `app.json`. Keep the mode `0600` of the file.
6. Start the server without `--poll`.

In the local mode, the store stays after a restart, and no page needs a sign-in after it. The start stops on
`board.db` as with a public address: when the group or other users can open it, when the server cannot open it, and when
a newer version of the server made its tables.

## Move a Board Between Webhooks and Polls

An operator can move a board with a GitHub App from the poll mode to webhooks, and back. The store keeps every row in both moves, because
the server keeps the same rows in both modes. The board writes nothing to GitHub for a move: you change the settings of
the App on GitHub, in **Developer settings**, then **GitHub Apps**, then the App, and you start the board with or without
`--poll`.

To move a board from the poll mode to webhooks, GitHub must reach the public address. Then:

1. While the board polls, under **Webhook**, tick **Active**, and check that the **Webhook URL** is `/webhooks` at the
   public address, for example `https://board.example.com/webhooks`.
2. Under **Permissions & events**, then **Subscribe to events**, tick **Workflow run**, **Workflow job**, **Push**,
   **Deployment status** and **Pull request**.
3. Wait until a pass of the poll has read each repository after step 2: the time of one pass and the wait before it,
   which is one minute for a board of 20 repositories whose reads take a second each while the poll waits 15 seconds,
   and longer when the rate limit asks for a longer wait, as [The Wait Between Two Passes](#the-wait-between-two-passes)
   tells. GitHub sends a webhook for each change after step 2, and that pass reads each change from before it.
4. Stop the board, and start it without `--poll`.

The board keeps and works each delivery that comes while it still polls, as [The Signature](#the-signature) tells. After
the start with webhooks, the server asks GitHub to send again each delivery that failed while the board was stopped. So
no change is lost between the steps.

A board with webhooks does not start when `app.json` holds no webhook secret, for example after a setup in the poll mode
in which GitHub gave the App none, and a board with no secret refuses each delivery. So give such an App a secret before
the steps above, while the board still polls:

1. Under **Webhook**, keep **Active** clear, and give a **Webhook secret**: a long random value, for example from
   `openssl rand -hex 32`.
2. Stop the board, write the same secret as the value of `webhook_secret` in `app.json`, and keep the mode `0600` of the
   file.
3. Start the board with `--poll` again. The first pass of the poll keeps each change that GitHub made while the board
   was stopped, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells.

Then follow the four steps above. The steps of [After a Restart](#after-a-restart) give the App a webhook too, but they
start the board with webhooks at once, so a change that GitHub makes before the webhook is active reaches the store only
with the next delivery of the same change.

To move a board from webhooks to the poll mode:

1. Stop the board, and start it with `--poll`. The first pass of the poll reads each repository with no ETag, so it keeps
   each change that GitHub made while the board was stopped, as
   [The Poll of the Repositories](#the-poll-of-the-repositories) tells.
2. Under **Webhook**, clear **Active**. Until then, the board keeps and works each delivery that comes.

The App keeps its webhook secret, so the board can move back to webhooks with the first steps.

## Start the Setup Again

The server keeps the App of the first setup. To use another App:

1. Stop the server.
2. Delete the App on GitHub. In the settings of the account that owns the App, open **Developer settings**, then
   **GitHub Apps**, then the App. **Delete GitHub App** is under **Advanced**.
3. Delete `app.json` from the data folder.
4. Start the server with its public address, and open the new setup link from its log.

A return from GitHub after the setup ended changes no file. GitHub keeps the App of that return until you delete it
in the same way.

## Sign In to the Board

With a public address, after the setup, every page of the board needs a sign-in with GitHub, through the App of the
board. In the local mode, no page needs a sign-in, as [The Local Mode](#the-local-mode) tells. A person who signs in is a
viewer. With a public address, these pages need no sign-in:

- `/signin` and `/signin/done`, which sign a viewer in.
- Before the setup ends, the setup pages. After the setup, the setup page needs a sign-in too.
- The assets of the board, under `/assets/`, which hold no data, as [The Graph](#the-graph) tells.
- `/health` and `/metrics`, before and after the setup, which give the tools of an operator the health and the numbers
  of the board and no data of a repository, as [Check the Health of the Board](#check-the-health-of-the-board) tells.
  Only these two exact paths are free: `/healthz` or `/metrics/reads`, for example, needs a sign-in.

A viewer signs in in these steps:

1. The browser opens a page of the board with no sign-in. The server sends it to `/signin`, and keeps the path of
   the page.
2. `/signin` sends the browser to GitHub with a random state, which the server also puts in a cookie of the
   browser for one hour. The first time, GitHub asks the viewer to authorize the App.
3. GitHub sends the browser back to `/signin/done` with a code and the state. The server takes the return only with
   the state of the cookie of the same browser. It sends the code to GitHub, and gets a user token and the login of
   the viewer.
4. The browser goes back to the page that it asked for. A path that is not a path of the board, for example an
   address of another host, sends the browser to `/`.

A request with no sign-in that is not a `GET`, for example a click on a button, gets 401 and changes nothing. The
stream of the updates of a repository also gets 401 with no sign-in, and does not go to `/signin`. When
GitHub refuses the return, for example when the viewer cancels on GitHub, the page shows why, with a link that
signs in again.

The server keeps each sign-in in its memory, behind a random value of 32 bytes in the cookie `gh_pipeline_signin`.
The cookie is `HttpOnly`, `Secure` and `SameSite=Lax`. The server writes the user token to no file, no page and no
log line, and it keeps no record of who signed in.

### The End of a Sign-In

A sign-in ends:

- When the viewer clicks **Sign out**.
- When its user token expires. GitHub gives a user token of the App for 8 hours, unless the owner of the App turned
  off the expiry of user tokens in the settings of the App on GitHub. The server does not renew a user token: the
  viewer signs in again.
- When GitHub refuses its user token, for example after the viewer revokes the App in their settings on GitHub.
  The browser then goes to `/signin`.
- When the server stops. After a restart, each viewer signs in again.

## The Repositories on the Board

With a public address, the page `/` lists the repositories of the installations of the App that GitHub lists for the
user token of the viewer, as `owner/name`, sorted by that name. Each name links to the page of its repository, as
[The Page of a Repository](#the-page-of-a-repository) tells. The page also shows the login of the viewer and a button
that signs out.

The server asks GitHub for this list with the user token of the viewer, and keeps the answer for 10 minutes. A
change on GitHub, for example a new install of the App or a new permission of the viewer, shows on the page within
10 minutes. Each sign-in keeps its own list. With a public address, the server keeps no list of repositories of its own for the
page.

The page does not use the repositories that the store keeps, from deliveries or from the reads of the installations
in the poll mode.

A viewer sees only the repositories that GitHub lists for them. The list shows fewer repositories than the viewer
can read on GitHub, never more:

- An installation that GitHub refuses to list for the viewer adds no repository.
- A public repository on which the viewer has no permission of their own does not show, although the viewer can
  read it on GitHub.

A viewer with no repository in the list sees that the board has no repository that they can read, and the link that
installs the App. When GitHub refuses the list, the page shows why and no repository. For a rate limit of GitHub,
the page tells the time in UTC at which the limit resets.

In the local mode, the page `/` lists the repositories that the start names, as `owner/name` as GitHub gives them,
sorted by that name with no regard to case. Each name links to the page of its repository, and the page shows no login
and no button that signs out. The page reads no list from GitHub, and shows no link that installs an App. The
repositories that the store holds are the same repositories, as [The Store](#the-store) tells.

## The Page of a Repository

The page `/repositories/{owner}/{name}`, for example `https://board.example.com/repositories/octo-org/payments`, shows
the pushes to the shown branch, the default branch when the address names no branch, and the open pull requests of one
repository, and its newest push as the selected commit, as [The Page of a Commit](#the-page-of-a-commit) tells. A branch
selector above the list shows the other branches with recent runs, as [The Branch Selector](#the-branch-selector) tells.
A form above the branch selector opens a commit by its SHA, a pull request number or a tag, as
[The Form That Opens a Commit](#the-form-that-opens-a-commit) tells.
With a public address, only a signed-in viewer whose list from GitHub holds the repository can open it: the list of [The
Repositories on the Board](#the-repositories-on-the-board), which the sign-in keeps for 10 minutes. The owner and the
name match the list with no regard to case. Any other viewer gets the answer 404 with no data of the repository, also
when the store holds commits of it. A repository that does not exist gets the same answer. The repositories that the
store keeps do not decide who can open the page.

In the local mode, the page of a repository that the start names answers each request to the loopback address, with no
sign-in. Any other repository gets the answer 404 with no data of the repository.

The page reads the commits, the runs, the deployments and the branches from the store by the repository ID in the list of the viewer, or in the local mode
in the repositories of the start. A repository that
changes its name on GitHub opens under its new name, with the commits that the store keeps for its ID. With webhooks,
the store keeps the old name of the repository. In the poll mode, the store takes the new name at the next read of the
installations, as [A Repository That Is Not in the Store](#a-repository-that-is-not-in-the-store) tells. With a public
address, the page calls GitHub only to read the list of the viewer and for a find of the form. When GitHub refuses that
list, the page shows why, as the page `/` does. In the local mode, the page calls GitHub only for a find of the form.

A bar at the top of the page names the repository and links to the list of repositories. Its tabs "Commits" and
"Environments" link to the page of the repository and to its environments page, as
[The Environments Page](#the-environments-page) tells, and the tab of the shown page is marked. Under the bar, the list
of the pushes and the open pull requests stands in a card at the left, and the selected commit stands at its right: the
header, the toolbar, the graph or the timeline, and the details. On a narrow screen, the list stands above the selected
commit.

The page lists the pushes of the 50 newest commits of the shown branch that the store holds, newest first: the
number of commits that the backfill reads. [The Branch Selector](#the-branch-selector) tells the list of a branch other
than the default branch. An older commit stays in the store, and its page opens by its address and by the form, as
[The Page of a Commit](#the-page-of-a-commit) tells. Each row shows:

- The short SHA, the time and the subject of the newest commit of the push. The time shows in the time zone of the
  viewer, and in UTC in a browser that runs no script, as [The Graph](#the-graph) tells.
- One icon for each run of the pipeline of that commit, with the name of the workflow and the state as its text. Each
  state has its own icon: success is a green disk with a check mark, failure a red disk with a cross, cancelled a gray
  disk with a bar, skipped a gray ring with a slash, in progress an amber ring that turns, and queued an amber dashed
  ring. The ring of a run in progress does not turn when the browser asks for less motion. A run that
  has not completed is in progress when it or one of its jobs started, and queued when neither started. A run
  downstream of a run of the pipeline gets an icon too. The other runs on the SHA, for example a `schedule` run, get
  no icon, and neither do the runs downstream of them. A commit with only other runs shows "Only other runs on this
  SHA", and a commit with no run shows "No runs".
- "+N in push" when N older commits came in the same push.
- The Live chip, when the newest commit of the push is the live commit of a row of the environments page, as
  [The Environments Page](#the-environments-page) tells. For one or two rows, the chip reads "Live: " and the names of
  the rows in the order of the environments page, for example "Live: production", "Live: production, staging" or
  "Live: workers · invoices". For three or more rows, it reads "Live in N environments", where N counts the rows, so
  three matrix values of one environment count as 3, and its title names each row. The browser shows the title when
  the pointer is on the chip. The commit of a newer deployment that is in progress or failed gets no chip. A live commit
  that is an older commit of a push has no row, so it shows no chip. The header of the selected commit shows no Live
  chip and no other chip: it lists the environments that the commit reached as text, as [The Header](#the-header)
  tells.

Under the pushes, the page lists the open pull requests that the store holds, newest number first, also a draft pull
request. Each row shows:

- The short SHA of the head commit of the pull request, "PR #N" with the number of the pull request in place of the
  time, and the title of the pull request in place of the subject.
- One icon for each run of the pipeline of the head commit, as for a push. A head commit with only other runs shows
  "Only other runs on this SHA", and a head commit with no run shows "No runs".
- The Live chip of the head commit, as for a push, for example when an environment of the pull request deploys it.

The head commit of a pull request is the newest commit of its branch, which its `pull_request` runs run on. It is not
a push: the pushes come only from the commits of the shown branch. A merged pull request has no row, and a
repository with no open pull request shows no section of pull requests. The header of a commit names the merged pull
request whose merge commit it is, as [The Header](#the-header) tells.

A repository with no commit in the store shows that the board holds no commit of it yet. The commits of the default
branch come from the backfill, and from each push to the default branch after it. The commits of another branch come
from the backfill of that branch, as [The Backfill of a Branch](#the-backfill-of-a-branch) tells, and from each push to
the branch after its backfill, as [A Push](#a-push) tells. With webhooks:

- An open page shows a new push at the top of the list within a few seconds after GitHub sends its webhook, as
  [A Push](#a-push) tells. So does an open page of a backfilled branch for a push to that branch.
- An open page lists a pull request that opens or opens again, shows the new head commit or the new title of a pull
  request, and no longer lists a pull request that closes, within a few seconds after GitHub sends the webhook, as
  [A Pull Request](#a-pull-request) tells.
- An open page shows each new run and job of the commits and of the head commits, and the state of each, within a few
  seconds after GitHub sends the webhook, as [The Work of a Delivery](#the-work-of-a-delivery) tells.
- An open page moves the Live chip to a new live commit within a few seconds after GitHub sends its deployment status,
  as [A Deployment Status](#a-deployment-status) tells.

In the poll mode and in the local mode, an open page shows each of these changes after the next pass of the poll that
reads the repository, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells. A pass of 20
repositories whose reads take a second each shows a change within 60 seconds while the poll waits 15 seconds between
two passes. A wait of more than 45 seconds, which the rate limit can ask for, can make a change take longer, and the
log says so, as [The Wait Between Two Passes](#the-wait-between-two-passes) tells.

The page changes with no reload, as [Updates With No Reload](#updates-with-no-reload) tells. The run time of each run
and job in progress counts up each second. While the reads of the board from GitHub fail, the page shows a note above
its data, as [The Note of Failed Reads](#the-note-of-failed-reads) tells.

### The Branch Selector

When the store holds the default branch of the repository, the page shows a branch selector above the list of pushes.
The selector names the shown branch: the branch whose list the page shows. Open the selector to see its list:

- The default branch first.
- Then each branch that a run of the event `push` or `workflow_dispatch` names as its head branch, when GitHub created
  the newest such run in the 30 days before the page, the newest run first. Two branches with the same time come in the
  order of their names. The selector lists at most 100 of these branches.

A run of any other event names no branch. A `pull_request` or `pull_request_target` run names the branch of a pull
request, which the list of open pull requests shows. A `merge_group` run names a branch of the merge queue. A
`schedule` or `workflow_run` run names the default branch.

The selector learns of a branch from the backfill of its repository, as [The Backfill](#the-backfill) tells. After the
backfill, it learns of a branch from each run that the board gets. With webhooks, that is the run of each
`workflow_run` delivery, as [The Work of a Delivery](#the-work-of-a-delivery) tells. In the poll mode and in the local
mode, that is each run of the newest runs or of the runs in progress that a pass keeps, as
[The Poll of the Repositories](#the-poll-of-the-repositories) tells. So the first push to a new release branch puts that
branch in the selector, also when the store holds no commit of it.

Each entry links to the page of the repository with that branch. The address names the branch in its query `branch`,
for example `https://board.example.com/repositories/octo-org/payments?branch=release%2F1.2`, so a link opens the same
branch. The entry of the default branch has no `branch` in its address, and the name of the default branch in the query
shows the default branch too. The page of a commit takes the same query, for example
`/repositories/octo-org/payments/commits/{sha}?branch=release%2F1.2`, and shows that commit with that branch. A name
matches only with its case. A name that is neither the default branch, nor a branch of the selector, nor a backfilled
branch, also a name of the selector in another case, gets the answer 404 with no data of the repository.

The heading of the list names the shown branch, for example "Pushes to main". The open pull requests show under the
list for every branch, and each row links to the page of its head commit with the shown branch in the address. Each
link of the graph to the details of a run or a job keeps the shown branch too, as
[The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells. The list of repositories, the environments page
and the links to GitHub name no branch.

The first page of a branch other than the default branch marks the branch to backfill and starts its backfill, as
[The Backfill of a Branch](#the-backfill-of-a-branch) tells: the page of the repository, of a commit, or of a selected
run or job with that branch. While the branch waits for its backfill, its list shows no push. The list says that the
board reads the last 50 commits of the branch from GitHub and shows them when the read ends, and the page of the
repository selects no commit. A page of a branch that waits marks nothing again. The default branch is never marked:
the backfill of the repository reads it. When the backfill of the branch ends, each open page of the repository gets
an update, so a page that waits shows the pushes with no reload, as [Updates With No Reload](#updates-with-no-reload)
tells.

The list of a backfilled branch shows the pushes of the 50 newest commits of the branch that the store holds, newest
first, in the form of the list of the default branch. Each row shows the short SHA, the time and the subject, one icon
for each run of the pipeline, "+N in push" and the Live chip, as [The Page of a Repository](#the-page-of-a-repository)
tells. The rule of the pushes reads the first-parent chain of the branch, as [The Pushes](#the-pushes) tells. The page
of a backfilled branch selects its newest push, and each row links to the page of its commit with the branch in the
address. After its backfill, the list of a branch follows its pushes, as the list of the default branch does: with
webhooks, an open page shows a push to the branch within a few seconds after GitHub sends its webhook, and in the poll
mode and in the local mode after the next pass of the poll, as [A Push](#a-push) and
[The Poll of the Repositories](#the-poll-of-the-repositories) tell. The page of a commit with the branch marks its row when the list holds it. A commit that the branch shares
with the default branch, for example the commit from which the branch started, shows in the list of each. The list of
a backfilled branch of which GitHub held no branch, for example a tag whose push started a run, says that GitHub held no
branch with this name when the board read it. A backfilled branch whose newest run is older than the 30 days leaves
the selector, and its page still opens by its address, with its list.

The selector needs no script. It stands outside the parts that an update swaps, so an open selector stays open, and it
shows the branches of the time of the page. The keep of a branch sends no update, so a new branch shows at the next load
of the page. A long name wraps inside
the selector. The selector reads the branches and their commits from the store and calls GitHub for nothing more:
the backfill of a branch reads GitHub. A repository whose store
holds no default branch yet, for example before its first backfill, shows no selector, and the heading of its list
reads "Pushes to the default branch". Until the backfill keeps its branches, a name in the query `branch` of its
address gets the answer 404, also the name of the default branch.

The selector has these limits:

- A re-run keeps the time that GitHub created its first attempt, so a re-run does not move its branch up.
- GitHub gives the name of a tag as the head branch of a run of a push of that tag, so the selector lists a tag whose
  push started a run.
- The board reads no list of the branches of GitHub. A branch with no run of a push or of a manual run in the 30 days is
  not in the selector, also when GitHub holds it.
- The backfill reads at most the 1,000 newest runs of each event. A branch whose runs of the 30 days are all older than
  those runs is not in the selector, and the log of the backfill says so.
- The board backfills a branch once. A later page reads nothing from GitHub, and no page asks for a second backfill of
  a branch. A refused read of a push to the branch marks it to backfill again, as [A Push](#a-push) tells.
- A push to a branch while its backfill runs or waits keeps no commit: the backfill reads the newest commits of the
  branch. With webhooks, the push gives the mark of the branch a new time, so a backfill that read the newest commit of
  the branch before the push reads the branch again after it ends, and the list shows the push when that backfill
  ends. In
  the poll mode and in the local mode, the first pass after the backfill keeps the push, because it reads from the
  newest commit of the branch that the store holds.
- The board removes no commit of a backfilled branch: not by its age, not after a force push, and not after GitHub
  deletes the branch.
- Any viewer who can open the page of a repository can start the backfill of each branch of its selector, at the cost
  that [The Calls to GitHub](#the-calls-to-github) gives.

### The Form That Opens a Commit

Above the branch selector, the card of the list holds a form with a text input and the button "Open". The form takes a
full SHA, a short SHA, a pull request number such as `#482`, or a tag, and opens the page of that commit. The page of a
repository, the page of a commit and the page of a run or of a box of jobs of a commit show the form, outside the parts
that an update swaps, so an update does not change what a viewer types. A page whose message takes the place of its
data, for example the answer 404 of a SHA that the store does not hold, shows no form. The environments page has no
form.

The form needs no script. It has no address of its own, so the browser sends its input as the query value `commit`
with a GET to the address that the page shows, for example
`/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b?commit=v1.2.3`. After the script of the
board selects a run or a job, the page shows the address of that run or job, and the form sends its input there. When
the page shows a branch other than the default branch, the form also sends the query value `branch`. Before the
find, the page checks the viewer and the shown branch as it does with no `commit` value: a viewer who cannot read the
repository, and a branch that the page does not list, get the answer 404, and the board finds nothing.

The board finds the commit of an input with the reads and the rule of `gh pipeline`. Spaces at the ends of the input do
not count.

| Input | The commit that the form opens |
| --- | --- |
| The full SHA of a commit that the store holds, 40 hexadecimal characters in any case | That commit, with no read of GitHub |
| Any other full SHA, a short SHA, a tag or a branch name | The commit that GitHub gives for the ref, as `gh pipeline <ref>` reads it. The board sends a full SHA in lower case. |
| `#` and a whole number of 1 or more, for example `#482` | The commit that `gh pipeline --pr 482` opens: the newest head commit of an open pull request, the commit that the merge put on the base branch of a merged pull request, and the last head commit of a pull request that closed with no merge |

The board does not search its store for a short SHA: GitHub decides which commit a short SHA names. The form takes no
address of a pull request, and a number with no `#` is a ref, as for `gh pipeline 482`.

A find that gives a commit answers 303 to the page of that commit, with the query value `branch` of the address, so the
history of the browser holds the page of the commit and not the address of the find. Before the answer, the store
keeps the commit that the find gave as an opened commit when it does not hold it, with the subject, the author, the
time and the parents that the find read, as [The Store](#the-store) tells. So a
commit that the store does not hold opens too: for example a commit older than the 50 newest commits of its branch, or a
commit of a branch that the board does not list. Its page shows a note until the board reads its runs from GitHub, as
[The Header](#the-header) and [The Backfill of an Opened Commit](#the-backfill-of-an-opened-commit) tell. A find of a
commit that the store holds keeps nothing, also for an opened commit, whose time of open stays. When the viewer leaves
the page after the find ends, the board still keeps the opened commit.

The board keeps an opened commit only for a find that comes from a page of the board, from an address that the viewer
typed or from a bookmark. The browser tells where a request comes from in the header `Sec-Fetch-Site`, and the board
keeps an opened commit when the header is `same-origin` or `none`, or when the request has no such header. A find from
another site, for example a link on another site or a page that sends the browser of a viewer to the board, of a commit
that the store does not hold keeps nothing. It shows the page that the address names, with the input in the form and a
message that asks the viewer to select Open, and the page answers 200. Open sends the find from the page of the board,
which keeps the commit. A find from another site of a commit that the store holds opens its page. So a page on another
site cannot make the browser of a viewer keep commits in the store, which would remove the opened commits that viewers
opened.

A keep that the store refuses shows "The board
cannot keep this commit in its store." in place of the data of the page, which answers 500, and the log names the
repository, the SHA and the cause:

```
level=ERROR msg="the board cannot keep an opened commit" repository=octo-org/payments sha=0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b error="the server cannot keep the opened commit 0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b of the repository 718302541: database is locked"
```

A find that fails shows the page that the address names, as the page shows with no `commit` value, and the page answers
200. When that page answers with a message in place of its data, for example 404 for a job that a run of GitHub run
again no longer holds, a find that fails shows that answer, with no form and no message of the find. When the viewer
leaves the page before the find ends, the board writes no page. Otherwise the form keeps the input, and a message under
it names the input and the cause:

| The find | The message |
| --- | --- |
| An input of spaces only | `The board cannot open " ": the form needs a SHA, a pull request number such as #482, or a tag.` |
| An input of more than 255 characters | `The board cannot open "…": the form takes at most 255 characters.` |
| `#` with no number, with a number below 1, or with another character before or after the number | `The board cannot open "#0": a pull request is # and its number, a whole number of 1 or more, such as #482.` |
| `.`, or an input that holds `..`, which git gives no tag or branch | `The board cannot open "..": git gives the name . and a name with two dots to no tag or branch.` The board reads nothing from GitHub for it. |
| A short SHA of 4 to 39 hexadecimal characters that GitHub does not find | `The board cannot open "9171": GitHub finds no commit with this SHA in this repository, and a short SHA that matches more than one commit needs more characters.` GitHub answers a short SHA that matches more than one commit with the same answer 422 as a short SHA that matches none, so the board cannot tell the two apart. |
| A full SHA that GitHub does not find | `The board cannot open "…": GitHub finds no commit with this SHA in this repository.` |
| Any other ref that GitHub does not find | `The board cannot open "v9.9.9": GitHub finds no commit, tag or branch with this name in this repository.` |
| A pull request that GitHub does not hold | `The board cannot open "#482": the pull request #482 does not exist in the repository octo-org/payments on github.com, or the token cannot read the repository.` |
| A refusal for the rate limit, from GitHub or from the stop at one half | `The board cannot open "v1.2.3" now: a rate limit stops its reads from GitHub. The board reads from GitHub again at 2026-12-04 15:00 UTC.`, with the time of the reset in the time zone of the viewer, and in UTC in a browser that runs no script |
| GitHub gives no answer within 10 seconds | `The board cannot open "v1.2.3": GitHub gave no answer within 10s.` |
| Any other refusal of GitHub | `The board cannot open "v1.2.3":` and the cause, for example `github.com answered 502: Bad Gateway.` |
| The store cannot read the commit of a full SHA or of a pull request | `The board cannot open "…": the board cannot read the commits of this repository from its store.` |
| A find from another site of a commit that the store does not hold | `The board cannot open "v1.1.0": a request from another site cannot keep a commit in the store. Select Open to keep it and read its runs from GitHub.` |

The message is not the red note of the board. The address that the updates fetch holds no `commit` value, so an update
makes no find, and the message stays until the next load of the page. When the store cannot read the commit of a full
SHA or of a pull request, the log names the repository, the SHA and the cause:

```
level=ERROR msg="the board cannot read a commit of a repository" repository=octo-org/payments sha=4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b error="the server cannot read the commit 4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b of the repository 718302541: database is locked"
```

#### The Reads of a Find

A find reads GitHub with the installation token of the repository, or with the token of `gh` in the local mode. A ref
is one call, `GET /repos/{owner}/{repo}/commits/{ref}?per_page=1`. A pull request is one call,
`GET /repos/{owner}/{repo}/pulls/{number}`, and one more for its commit when the store does not hold that commit.

Before each of these calls, the board reads the rate limit of the token, which GitHub counts against no limit. When
one half of the calls of the limit or more is used, the find reads nothing more and shows the message of the rate limit.
The stop counts each call of a find and each compare of a comparison that GitHub has not answered yet as a call that
the limit of its installation, or of the token of `gh` in the local mode, already lost, as
[The Reads of a Comparison](#the-reads-of-a-comparison) tells. So finds and comparisons at the same time stop at one
half together, and a call of one installation counts only against the limit of that installation. A GitHub Enterprise
Server with no rate limit answers the read of the rate limit with 404, and the find then reads on. A read of the rate
limit that GitHub refuses ends the find with its message.

All reads of one find share a timeout of 10 seconds, below the 20 seconds that a stop of the board gives the pages in
progress. A read whose page the viewer leaves ends at once, and the find keeps nothing, so the stop at one half of the
rate limit counts its call no longer.

The reads of a find do not count in the note of failed reads: a read that fails does not show the note, a read that
succeeds does not end it, and neither moves the time of the data that the note gives. A find that fails marks no
repository to backfill. A find sends no update, also when it keeps an opened commit, as
[Updates With No Reload](#updates-with-no-reload) tells.

The find is a GET, as the link of a branch in the selector is, so a link can carry a find. Each find reads GitHub
again, because the board keeps no answer of a find in memory, and the stop at one half bounds the calls that finds can
cause. A link from another site that carries a find keeps no commit, and the store keeps at most 100 opened commits for
each repository.

### The Pushes

The store keeps no record of which commits came in one push: the worker keeps the commits of a `push` delivery as
commits of the default branch, or of a backfilled branch, not as one push, and the board reads no check suite. The page
finds the pushes from the runs and the parents of the 50 newest commits of the shown branch that the store holds: the
default branch, or a backfilled branch, as [The Branch Selector](#the-branch-selector) tells.

- Only a commit on the first-parent chain of the shown branch can be the newest commit of a push. The chain starts
  at the commit that no other commit of the store has as a parent, and follows the first parent of each commit.
- A commit on that chain with a run of an event other than `pull_request` and `pull_request_target` is the newest
  commit of a push. GitHub runs the workflows of a push on its newest commit.
- Every other commit belongs to the push whose newest commit is the oldest of the newest commits that have it as an
  ancestor. The walk to the ancestors stops at the newest commit of another push. So the commits of a side branch
  that a merge commit brought in belong to the push of the merge commit, whatever their runs, also when they have
  runs of a pull request or of a push to their branch.
- A commit of the chain that no newest commit has as an ancestor is the newest commit of a push of its own, for
  example the newest commit before GitHub creates its runs. Its push takes the commits that it brought in through a
  merge. A commit outside the chain that no newest commit has as an ancestor is a push of its own.

The rule has these limits:

- A commit pushed alone with no run counts as an older commit of the next push. With no record of the push, the rule
  cannot tell them apart.
- The server deletes each run that GitHub created before the days to keep runs, except a run of a commit that a
  deployment names, as [Old Runs and Deliveries](#old-runs-and-deliveries) tells. A commit on the first-parent chain with no run from
  before that time is a push of its own, because the server can have deleted its runs.
- A branch that comes to the default branch with no merge commit, for example a fast-forward, puts its commits on
  the first-parent chain. A commit of that branch with a `push` run from a push to the branch is the newest commit of
  a push of its own.
- A merge commit whose first parent is not the default branch, for example from `git pull` with a merge, puts the
  earlier newest commit of the default branch on a later parent. That commit and its push then belong to the push of
  the merge commit.
- The page reads the 50 newest commits of the shown branch that the store holds. The parents of the oldest of them
  are not in that read, so the rule does not look past them.
- A push of more than 250 commits brings only its 250 newest commits to the store, because the compare of GitHub lists
  no more. Its older commits are not in the store, unless a backfill read them.
- A force push keeps the commits that it brought. The commits that it took off the branch stay in the store as commits
  of the branch, so the page can still list them as pushes, until 50 newer commits come.

### Updates With No Reload

An open page of a repository, of a commit or of the environments of a repository follows the updates of its
repository. After the worker keeps the change of a run, a job, a push, also a push to a backfilled branch, a pull
request or a deployment status of the repository, the server sends an update to each open page of that repository. It does the same after the worker reads
again the commits behind of the live deployments of the branch of a push, after it keeps the approvals of a run, and
after it keeps the error annotations of a job. In the poll mode and the local mode, the poll sends the update after it
keeps the change of a run, a job, a push, also a
push to a backfilled branch, a pull request or a deployment, after it reads
again the commits behind of the live deployments of a branch whose newest commit changed, after it keeps the
approvals of a run, and after it keeps the error annotations of a job. In the poll mode and in the local mode, a
change shows
after the next pass of the poll that reads the repository: a pass of 20 repositories whose reads take a second each
shows a change within 60 seconds while the poll waits 15 seconds between two passes, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells. An update
carries no data. On each update, the page fetches the address of the run or the job that it selects, the page of the
commit that it shows when it selects no run and no job, or the page of the repository when it shows no commit, with the
rules of the page. The fetch keeps the `branch` of the address, so the page keeps its shown branch. Then it changes
eight parts: the message of a problem with the token of `gh`, which only the local mode shows, the note of failed reads
from GitHub, the list of pushes and open pull requests, the header of the selected commit, the graph, the timeline,
the details of the selected run or job, and the other runs on the SHA. The list holds the Live chips, the header holds the line "Live after", and the timeline
holds the chips of the bars, so a deploy job that ends with success shows in both. It also takes from the fetched page
the address that it fetches on the next
update. The environments page fetches its own address and changes its own parts, as
[The Environments Page](#the-environments-page) tells.

- The selected commit stays the commit that the page shows, and its row stays marked. A new push shows at the top of
  the list. A page that shows no commit shows the newest push, selected, when the first push comes.
- The selected run or job stays selected, and its box stays marked, because the page fetches the address of the
  selection. An answer of 404 to that fetch, for example for a job of an attempt that a re-run replaced, changes
  nothing on the page.
- The zoom, also a free zoom, the switch "Show how links are found" and the scroll of the graph stay, because an update
  does not change the zoom controls, the switch or the frame. A selected commit that gets its first run shows its graph, fitted.
- The choice of the controls "Show", the graph or the timeline, stays, because an update does not change the
  controls. The scroll of the timeline stays too, because an update does not change its frame. Each update draws the
  bars and the axis of the timeline again, as [The Timeline](#the-timeline) tells.
- The branch selector stays as it is, open or closed, because an update does not change it.
- The run time of each run and job in progress, "Running for" in the header, and in the details the wait of a queued
  job and the wait for approval of a job that waits, count up each second from the time of the page. The count adds to
  the seconds that the server gives, so a clock of the viewer that is wrong does not change it.
- The time of the newest commit of each push, the time of each deploy and the start of the axis of the timeline that
  an update brings show in the time zone of the viewer, as at the load of the page.
- An answer other than 200, for example after the sign-in ends, changes nothing on the page.
- A `deployment_status` delivery sends an update after the store keeps the deployment, before any read of GitHub,
  also when its status is older than the status that the store holds. When the worker then reads a new live commit, it
  sends one more update after the reads, as [A Deployment Status](#a-deployment-status) tells.
- A `workflow_job` delivery that reads the approvals of its run sends an update after the store keeps the job, before
  the read of GitHub, and one more after the store keeps the approvals, as
  [The Work of a Delivery](#the-work-of-a-delivery) tells. So an open page shows the new state of the job, and then
  the review, with no reload. A `workflow_job` delivery that reads the error annotations of a failed job sends an update
  after the store keeps the job, before the read of GitHub, and one more after the store keeps the error annotations.
  So an open page shows the failed job, and then its error annotations in the details, with no reload.
- A delivery of a run of a commit that the store does not hold, of a job of a run that the store does not hold, of
  a push whose compare lists no commit, or to a branch that the board did not backfill or that waits for its backfill,
  when its branch has no live deployment that the worker reads again, or of a
  deployment of a repository that the store does not hold, sends no update. The keep of the branch of a run sends no
  update either, also for a run of a commit that the store does not hold. A delivery of an older state of a run or a job that the store holds still sends an update, and the page then
  fetches the same state. The backfill of a repository sends no update: a reload shows what it kept. A read of the
  backfill that starts or ends the note of failed reads sends the update of the note.
- A read of a comparison of two rows sends no update, because the store keeps no comparison. The page that waits for it
  shows it, and an update of another open page of the pair fetches it from the memory of the board.
- A find of the form sends no update, also when it keeps an opened commit: no page of the repository shows an opened
  commit but the page of that commit, which the answer 303 opens.
- The backfill of an opened commit sends an update to each open page of its repository when it finishes. So the page of
  the commit shows its runs with no reload. A backfill of an opened commit that stops or ends sends no update of its
  own. When the read that stops it is a failed read that starts the note of failed reads, that read sends the update of
  the note.
- The backfill of a branch sends an update to each open page of its repository when it finishes, also when GitHub held
  no branch with its name. So the page of the branch shows its pushes, or its note, with no reload. A backfill of a
  branch that stops sends no update of its own. When the read that stops it is a failed read that starts the note of
  failed reads, that read sends the update of the note.
- In the poll mode and in the local mode, a pass sends a repository an update only after it keeps a change, or after a
  read that starts or ends the note of failed reads. A pass in which GitHub answers 304 to each read of the repository sends it no update, and so does a newest commit, a list of
  open pull requests or a list of closed pull requests that holds only what the store holds, a list of the newest
  deployments with no new deployment, or a status of a deployment not ended that did not change. A changed list of runs sends an update when a run of a
  commit that the store holds changed since the answer before; the first pass after a start keeps each such run. A
  changed answer of the jobs of a run sends an update when a job of it is not in the store at the same state.
- In the local mode, each change of the message of a problem with the token of `gh` sends an update to each open
  page of each repository, as [The Token of the Local Mode](#the-token-of-the-local-mode) tells.
- In each mode, each start and each end of the note of failed reads, and each start, end and new time of a refusal of
  the rate limit, sends an update to each open page of each repository, as
  [The Note of Failed Reads](#the-note-of-failed-reads) tells.

The page reads the updates from the stream `/repositories/{owner}/{name}/updates`, as server-sent events:

- With a public address, only a signed-in viewer who can open the page of the repository can open its stream. Any other
  viewer gets 404, also when the store holds the repository. A request with no sign-in gets 401, and does not go to
  `/signin`.
- In the local mode, each request to the loopback address can open the stream of a repository that the start names,
  with no sign-in. The stream of any other repository gets 404.
- The stream sends one update at once. After that, it sends one update after each change of the repository, and at
  most one update each second: the changes of one second give one update.
- The stream sends a comment line every 15 seconds, so that a proxy does not close it as idle.
- With a public address, the stream ends at its next line after the sign-in of its viewer ends, by a sign-out or by
  the expiry of the user token. It also ends at its next line after the list of the viewer, which the board reads from GitHub again after 10
  minutes, no longer holds the repository, or when GitHub refuses that read or fails. In the local mode, a stream stays
  open while the board runs, also while GitHub refuses the token of `gh`. A stop of the server ends each stream at
  once.

When the connection to the board drops, the page shows a note and connects again. When it connects again, the note
goes, and the page shows the newest state, because the stream sends an update at once. While the note stays, reload the
page. With a public address, after a restart of the board, each viewer signs in again, and a reload of the page does
that. This note tells of the connection from the browser to the board. The note of failed reads tells of the
connection from the board to GitHub, as [The Note of Failed Reads](#the-note-of-failed-reads) tells.

### The Note of Failed Reads

While the newest read of the board from GitHub failed, or while a rate limit stops the reads of the board, the page of
each repository, the page of each commit and the environments page of each repository show a note above their data.
The note says that the board cannot reach GitHub, or that a rate limit stops its reads until a time, and gives the time
of the last read that succeeded:

| Case | The note |
| --- | --- |
| A read succeeded after the start of the board | `The board cannot reach GitHub. The data is from 2026-12-02 14:05 UTC.` |
| No read succeeded after the start of the board | `The board cannot reach GitHub. The data is from before the start of the board at 2026-12-02 09:00 UTC.` |
| A rate limit stops the reads | `A rate limit stops the reads of the board from GitHub until 2026-12-02 15:00 UTC. The data is from 2026-12-02 14:05 UTC.` |
| A rate limit stops the reads, and no read succeeded after the start of the board | `A rate limit stops the reads of the board from GitHub until 2026-12-02 10:00 UTC. The data is from before the start of the board at 2026-12-02 09:00 UTC.` |

Each time shows in the time zone of the viewer, and in UTC in a browser that runs no script, as the other times of the
board do. A page with a message, for example the page of a commit that the store does not hold, shows the note too.
The list of repositories `/` shows no note, because it follows no updates. The board has one note for all its
repositories, from the reads of all of them.

The note follows the reads of the data of the repositories, which three jobs make, and a read of the rate limit:

- The backfill, in each mode, also the backfill of a branch.
- The worker, with webhooks and in the poll mode.
- The poll, in the poll mode and in the local mode.
- The read of the rate limit after each minute with no other read, in each mode, below.

With a GitHub App, the request of these jobs for an installation token is a read too. The other reads of the board do
not change the note, and each keeps its own message or log line: the reads of the setup, of the sign-in, of the list of
the repositories of each viewer, of the installations in the poll mode, of the passes that ask GitHub to send a
failed delivery again, of the comparison of two rows of the environments page, as
[The Reads of a Comparison](#the-reads-of-a-comparison) tells, and of a find of the form of the page of a repository, as
[The Reads of a Find](#the-reads-of-a-find) tells.

Each of these reads has one of three outcomes:

| Outcome | The answer | The note |
| --- | --- | --- |
| Success | A status below 400, 304 too, or 404, 409 or 422, which GitHub gives for a branch, a commit or a repository that it does not hold | Goes. The time of the read becomes the time of the last successful read. |
| Failure | No answer, for example a connection that fails or the end of the timeout of the read: 10 seconds, and 30 seconds for the backfill. Or a status of 500 or above. | Shows. |
| Neither | 401, 403, 429 or another status from 400 to 499. A read that the board cancels, for example at a stop. A read of the data that the stop at one half of the rate limit of the local mode refuses before GitHub gets it. | Changes nothing, and the time of the last successful read stays. |

When that stop refuses the read of the rate limit, the board records the refusal, as below.

So the note shows at the first failed read and goes at the next successful read. Each start and each end of the note
sends an update to each open page of each repository, so the note shows and goes with no reload, as
[Updates With No Reload](#updates-with-no-reload) tells. A further failed read while the note shows sends no update,
and so does a further successful read with no note. When only some reads fail, for example the reads of one path of the
API, the note shows at each failed read and goes at each successful one.

In the poll mode and in the local mode, the next pass of the poll shows the note, and the next pass with a successful
read ends it. A read with no answer fails at its timeout of 10 seconds, so an open page shows the note within 2 minutes
after GitHub stops answering.

One minute after the newest read that succeeded or failed, counted from the start of the board, the board reads the rate
limit of GitHub, `GET /rate_limit`, a read that GitHub counts against no limit. It reads with the client of the first
repository of the store, by owner and name: with an installation token of the App, or in the local mode with the token
of `gh`. The outcome of this read counts as the outcome of any other read. So the note shows and goes within 2 minutes,
one minute and the timeout of 10 seconds of the read, also when the board makes no other read: with webhooks and no
delivery, or while the rate limit asks the poll for a wait of more than a minute, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells. A board whose poll reads every 15 seconds makes no
such read. A board with no repository in the store reads nothing, and so does a board whose setup of the App has not
ended. When the store cannot give its repositories, the log says so, and the board tries again a minute later:

```
level=ERROR msg="the board cannot read the repositories of the store to check its connection to GitHub, and tries again in a minute" error="the server cannot read the repositories of the store: SQL logic error: no such table: repositories (1)"
```

The read of the rate limit is also where the board learns that a rate limit stops its reads. The note then says so, and
gives the time when the reads start again: the reset of the limit. The board records a refusal of the rate limit in two
cases:

- In the local mode, the stop at one half of the rate limit of the token refuses the read of the rate limit, as
  [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells.
- The rate limit that the read gives has no calls left above the share of the limit that the board leaves unused. With
  webhooks, the board leaves no share unused, so the note shows when no call is left. In the poll mode, the share is one
  fifth, so the note shows while the poll waits for the reset, as
  [The Wait Between Two Passes](#the-wait-between-two-passes) tells. In the local mode, the share is one half.

With a GitHub App, the board reads the rate limit of one installation only: the installation of the first repository of
the store, by owner and name. So when the App has more than one installation, a used-up limit of another installation
shows no note.

The refusal holds until its time, also through successful reads before that time, for example of the backfill, which no
share stops with a GitHub App. Such a read moves the time of the data in the note. The board makes no read of the rate
limit before that time, so its own reads do not move the time in the note. At that time, the board reads the rate limit
again. The first successful read at or after the time ends the note, also when that time passed a minute before. A
failed read after the time shows the note of failed reads with no refusal. A later reset moves the time in the note.
Each start and each end of a refusal, and each new time of a refusal, sends an update to each open page of each
repository.

An answer of 403 or 429 to a read of the data still changes nothing: the board learns of a refusal of the rate limit
only from the read of the rate limit. The secondary rate limit of GitHub, which refuses reads for about a minute, shows
no note, because the read of the rate limit does not see it. A GitHub Enterprise Server with no rate limit answers the
read of the rate limit with 404, which is a successful read: it ends the note and records no refusal. A refused token
shows its own message and no note, as [The Token of the Local Mode](#the-token-of-the-local-mode) tells.

While the note shows, the runs and the jobs on each page keep the state of the last successful read. The store keeps
what the reads gave before, so the board shows no run as failed and no run as gone, and the run time of a run in
progress keeps its count up. A backfill that a failed read stopped starts again within the hour, as
[A Backfill That Stops](#a-backfill-that-stops) tells, also when the reads succeed again before then.

The board keeps the time of the last successful read and the refusal in its memory. After a start, the note has no time
of a successful read until a read succeeds, and it gives the time of the start. The board writes no log line when the
note or a refusal starts or ends. Each job keeps its own log line of a failed read, and the read of the rate limit
writes none.

The note of a lost connection says "The board lost the connection to this page and connects again". It tells that the
browser cannot reach the board. The note of failed reads names GitHub, and tells that the board cannot reach GitHub.
A page that lost its connection to the board gets no update, so it shows a new note of failed reads only after it
connects again.

## The Page of a Commit

The page `/repositories/{owner}/{name}/commits/{sha}`, for example
`https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b`, shows the
page of the repository with that commit selected. The page of the repository selects the newest push of the shown
branch. A repository with no commit of the default branch in the store selects no commit, and so does a branch that
waits for its backfill. The page `/repositories/{owner}/{name}/commits/{sha}/runs/{run ID}` selects a run of that
commit, and the page `/repositories/{owner}/{name}/commits/{sha}/jobs/{job ID}` selects a box of jobs, as
[The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells. The form above the branch selector opens the page
of a commit by its full SHA, a short SHA, a pull request number or a tag, as
[The Form That Opens a Commit](#the-form-that-opens-a-commit) tells.

Each row of the pushes and of the open pull requests links to the page of its commit, and the row of the selected
commit is marked. An older commit of a push has no row of its own, and neither has a commit older than the 50 newest
commits of the shown branch, and neither has a commit that the store keeps only for a deployment or an opened commit,
so their pages mark no row.

The same viewers can open the page of a commit as the page of its repository: in the local mode, each request to the
loopback address for a repository that the start names. With a public address, a viewer whose list from GitHub does not
hold the repository gets the answer 404 with no data of the commit. The SHA in the path must be the full SHA of a commit
that the store holds for that repository: a commit of the default branch, a commit of a backfilled branch, as
[The Branch Selector](#the-branch-selector) tells, the head commit of an open pull request, the head commit of a merged
pull request that the store still holds, as [A Pull Request](#a-pull-request) tells, the
commit of a deployment, as [The Environments Page](#the-environments-page) tells, or an opened commit, which a find of
the form kept, as [The Form That Opens a Commit](#the-form-that-opens-a-commit) tells. The page of a commit that the
store
keeps only for a deployment, for example a commit of a release branch, shows each run that the store keeps of it, also a
run that GitHub created before the days to keep runs.
Any other SHA gets the answer 404, also a SHA that the store holds for another repository. Only a find keeps an opened
commit, after GitHub found the commit, so the address of the page of a commit that the store does not hold answers 404.
With a public address, a
browser with no sign-in goes to /signin, which keeps the path of the page. In each mode, the page asks the browser to
keep no copy of it.

### The Header

The selected commit shows:

- Its SHA, its subject and its author. The author is the name in the commit, not the GitHub login.
- The pull request of the commit, with a link to it on GitHub: the open pull request whose head commit it is, or the
  merged pull request whose merge commit it is. A commit with neither names no pull request. The head commit of a
  merged pull request is not its merge commit, so it names no pull request.
- The overall state of its pipeline, with its icon.
- The time from the first queued run to the last end of a run or a job. While a run of the pipeline has not completed,
  the time runs to the time of the page, as "Running for", and counts up each second.
- The number of runs and the number of their jobs.
- The line "Live after", with each environment that a deploy job of the pipeline deployed to with success: the name of
  the environment, the matrix values of the job after " · ", and the time from the first queued run to the end of the
  job, in the format of a run time. For example "Live after staging 8m 14s workers · invoices 10m 00s production
  12m 09s". The entries follow the rule of [Live After](cli.md#live-after): one entry for each environment and each set
  of matrix values, sorted by their time, where the deploy jobs of the runs under other runs count and the jobs of the
  other runs on the SHA do not. Each entry is a neutral chip, not a green "Live" chip as in the rows of the list,
  because a later deploy can replace the commit in that environment.
  - A deploy job is a job with an environment. The page finds the environment of a job in the workflow file that the
    store keeps for its run. When the file names none, the page takes the environment of the deployment that GitHub
    wrote for the job: the deployment whose deploy job is that job, as [The Store](#the-store) tells, in the spelling
    of the deployment. This is the case of a job of a reusable workflow whose environment comes from an input of its
    caller job, for example `environment: ${{ inputs.environment }}`: the board keeps no reusable workflow file, so the
    file of the run names no environment for that job.
  - The state of the job decides, not the status of its deployment. A deploy job that failed, was cancelled, was
    skipped or has not ended gives no entry, also when the status of its deployment is `success`. A deploy job that
    ended with success gives an entry, also when GitHub wrote `inactive` on its deployment after a later deployment
    succeeded. A commit with no entry shows no line.
  - A job whose environment comes only from its deployment gives no entry while the store does not hold that
    deployment: before the board reads it, or after the trim of the store deleted it. A backfill reads the 10 newest
    deployments of each environment, as [The Backfill](#the-backfill) tells, so an older commit can show fewer entries
    than `gh pipeline` shows for it.
  - `gh pipeline` reads no deployment. So the board can show an environment that `gh pipeline` does not show: a job
    whose environment comes from an expression that is not an input of its caller job, for example
    `${{ matrix.environment }}`, gets the environment of its deployment on the board, and none in `gh pipeline`.

A commit with no run shows that GitHub has no workflow run for it, no graph, no timeline and no details.

An opened commit that waits for its backfill shows its SHA, its subject, its author and its pull request, and in place
of the state, the times, the counts, the line "Live after" and the text of a commit with no run, the note "The board
reads the runs of this commit from GitHub, and shows them when the read ends.", also when a delivery kept a run of it.
Its page shows no graph, no timeline and no details while the note shows. The end of its backfill sends an update, and
the page then shows the header, the graph and the timeline of its runs, or that GitHub has no workflow run for it, as
[The Backfill of an Opened Commit](#the-backfill-of-an-opened-commit) tells.

The pipeline of a commit holds the runs of the commit and their downstream runs at every depth. The page gives each
`workflow_run` run the upstream workflows of the workflow file that the store keeps for it, and finds its upstream run
with the rule of `gh pipeline`, as [The Upstream Run](cli.md#the-upstream-run) tells, with the same limits. A
`workflow_run` run whose file the store does not hold, or whose file is not YAML, has no upstream workflows, so it has
no upstream run, unless its run name names a run of the commit that GitHub created before it. The other runs on the
SHA, for example a `schedule` run, are not in the pipeline: they do not count for the header, and they show in a list
under the graph, the timeline and the details, as [Other Runs on This SHA](#other-runs-on-this-sha) tells.

The overall state of a pipeline comes from the state of each of its runs:

| Overall state | When |
| --- | --- |
| queued | No run has started, and a run has not completed. |
| in progress | A run has started, and a run has not completed. A run has started when it has completed, when it is in progress, or when one of its jobs started. |
| failure | Every run has completed, and a run has a conclusion other than success, skipped, neutral and cancelled. |
| cancelled | Every run has completed, no run failed, a run was cancelled, and no run succeeded. |
| skipped | Every run has completed with the conclusion skipped or neutral. |
| success | Every run has completed, and none of the rules above applies. |

### The Graph

Under the header, the page draws the graph of the pipeline, or its timeline, as [The Timeline](#the-timeline) tells.
The graph shows:

- The start point of the commit stands at the top left. For a commit of the default branch it reads "Push": also for
  the merge commit of a merged pull request, and for a commit that an open pull request has as its head commit. A
  commit of a backfilled branch reads "Push" too, also when an open pull request has it as its head commit. For the
  head commit of an open pull request that is neither a commit of the default branch nor a commit of a backfilled
  branch, it reads "Pull request #N" with the title of the pull request. A commit that the store keeps only for a
  deployment reads "Push", or "Pull request #N" when it is the merge commit of a merged pull request that the store
  holds. Each start point shows the short SHA and
  the subject of the commit.
- A solid line goes from the start point to the box of each run that the commit started. These boxes stand in the
  first column, one under another, in the order in which GitHub created the runs. A `workflow_run` run with no
  upstream run on the commit starts from the start point of the commit too, with the note "upstream run not found"
  above its box.
- A downstream run stands in the column to the right of its upstream run, level with it or lower, and never above it.
  A dashed line goes from the upstream run to it when the rule finds the link, because GitHub does not record it. A
  solid line goes from the upstream run to it when the run name of the downstream run names the upstream run, as
  [The Upstream Run](cli.md#the-upstream-run) tells. A chain three runs deep takes three columns. The downstream runs
  of one run stand one under another, in the order in which GitHub created them.
- Each manual run, with the event `workflow_dispatch`, has a start point of its own. It reads "Manual run" and "by"
  with the login of the person who started the run, and the short SHA and the subject of the commit. A solid line goes
  from it to the box of the run. The start point, the manual run and the runs downstream of it make a band, which
  stands below the band of the commit, and the next manual run makes the next band. No two bands stand over each
  other, so a band of a manual run does not move the runs of the commit.
- The box of a run shows the icon of its state, the name of its workflow and its run time. A run that has not started
  shows its status, for example "queued" or "waiting", in place of a run time, also a run that waits for an approval.
  A run with the status `pending` shows its wait for a concurrency group in place of its status, as an item below
  tells. In the box of a run with jobs, a rule divides this head from the boxes of the jobs.
- In the box of each run, the page puts the jobs in boxes by their YAML key and their `needs`. It finds the YAML key,
  the `needs` and the matrix values of each job in the workflow file that the store keeps for its run, with the rule
  of [The YAML Key of a Job](design.md#the-yaml-key-of-a-job). The jobs of one YAML key, for example the jobs of one
  matrix, share one box. A box whose jobs need no job of the run stands in the first column. Any other box stands one
  column to the right of the deepest box that it needs, and a solid line goes to it from each box that it needs. A
  `needs` that names a key with no job in the run counts for nothing. The boxes of one column stand one under
  another, in the order of their first jobs in the run.
- A run whose workflow file the store does not hold, or whose file is not YAML, shows each of its jobs in a box of
  its own in the first column. So does a job whose name matches no job of the file.
- A box of one job shows the icon of its state, its name and its run time, or its status before it starts. Its title
  gives the name of the job and the word of its state. A box of more than one job shows the name of its job in the YAML
  with each `${{ … }}` taken out, or its key when that leaves no name, the number of its jobs, and the icon of the state
  of each job, in rows in the order of the run. The title of each icon gives the name of the job, its matrix values and
  the word of its state.
- A job with the status `waiting` waits for approval. Its box shows "Waits for approval" in place of its status, with
  the icon of a queued job, and the word of its state is "waits for approval" in the title of its box or its icon.
  GitHub gives this status to a job that waits for any protection rule of its environment, also a wait timer or a rule
  of a GitHub App, so such a job shows "Waits for approval" too. A job that waits for a runner shows "queued".
- A run or a job with the status `pending` waits for its concurrency group: GitHub runs one run or one job of a group at
  a time, and the others wait. The box of such a run, or of one such job, shows "Waits for" and the name of the group in
  place of its status, for example "Waits for deploy-production", with the icon of a queued run, when the board finds
  the run or the job that holds the group. It shows "Waits for a concurrency group" when the workflow file gives it no
  group, when the board finds no name for the group, or when the board finds no run or job that holds it. The board
  finds the name with the rule of
  [The Concurrency Group of a Run or a Job](design.md#the-concurrency-group-of-a-run-or-a-job), and the holder with the
  rule of [The Run That Holds a Concurrency Group](design.md#the-run-that-holds-a-concurrency-group). The details of
  the run or of the box of the job tell which, as [The Details of a Run or a Job](#the-details-of-a-run-or-a-job)
  tells. The text is cut at 21 columns, so the box shows "Waits for deploy-pro…" for that group, and the title of the
  box gives the whole text on a line after the name and the word of the state, which stays "queued". The title of the
  icon of such a job in a box of more than one job gives the word "queued", and the timeline and the rows of the
  details show the status `pending`.
- A run that completed `cancelled` with no job ended in its wait for its concurrency group: by default, GitHub keeps
  one run of a group waiting, and a newer run of the group cancels it. The box of such a run shows "Replaced by a
  newer run" in place of its run time, with the icon of a cancelled run, when the board finds the newer run with the
  rule of [A Run That a Newer Run Replaced](design.md#a-run-that-a-newer-run-replaced). The text is cut at 21
  columns, so the box shows "Replaced by a newer …", and the title of the box gives the whole text on a line after the
  name and the word of the state, which stays "cancelled". The details of the run link to the newer run, as
  [The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells. A cancelled run with no newer run of its group
  shows its run time, and so does a run that a newer run cancelled after GitHub created a job of it, for example with
  `cancel-in-progress`. The timeline shows the run time of a replaced run.
- A job that ended with no approval shows the word of its state, for example "cancelled", in place of a run time. Such
  a job completed in its wait for approval: it is not skipped, its start is not after its creation, and the approval of
  its environment has a rejected review or no review, as [The Details of a Run or a Job](#the-details-of-a-run-or-a-job)
  tells. GitHub gives it a start at its creation, also when a newer run cancels it in its wait, so the time from its
  start to its end is its wait and not a run time. A completed job with no approval shows its run time.
- Each box of a run links to the details of its run, as
  [The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells. The link ↗ at the top right of the box opens
  the page of the run on GitHub, where the logs are. The box of one job, and the name and the count of a box of more
  than one job, link to the details of the box. Each icon in a box of more than one job links to the page of its job
  on GitHub: the address of its run, `/job/`, and the ID of the job.
- A name too long for its box is cut, with "…" at the end. The name of a run is cut at 21 columns, so that it ends
  before the link ↗. The whole name shows as the title of the box, which the browser shows when the pointer is on the
  box.

The server draws the graph as SVG. Each line is a curve: it leaves its box level, bends halfway, and enters the next box
level, with an arrowhead that points at that box. The graph opens fitted to the width of the page: a graph wider than
the page shrinks to it, and a narrower graph keeps its size. The controls "Zoom" above the graph set the zoom to Fit, or
to 100 %, the natural size of the graph, and mark the control that is on. The graph stands in a frame: a graph larger
than the frame scrolls in both directions inside it, and the page around it does not get wider. Each link of the graph
works at every zoom. Radio buttons and CSS rules set the zoom, so the controls "Zoom" need no script. The page does not
keep the zoom: the next page opens fitted again. An update keeps the zoom, as [Updates With No
Reload](#updates-with-no-reload) tells.

The script of the board adds more ways to move in the graph:

- Ctrl + wheel, Cmd + wheel, or a pinch on a trackpad zooms the graph to any value from 10 % to 400 %, around the point
  under the pointer. The wheel alone scrolls, as on the rest of the page, so a scroll of the page does not stop on the
  graph. While the zoom has a free value, neither Fit nor 100 % is on. Fit or 100 % sets its zoom again.
- The value of the zoom shows at the end of the controls "Zoom" at every zoom, for example "61 %" for a wide graph at
  Fit. With no script, the value does not show.
- While the graph is larger than its frame, the pointer over the frame is a hand, and a drag with the mouse moves the
  graph. A drag that starts on a box does not open the details of the box, and a click with no drag opens them. While
  the graph is larger than its frame, the text of the graph cannot be selected. A drag on a scroll bar of the frame
  scrolls the graph as before. On a touch screen, a finger scrolls the frame, with no script.

The page of a repository, the page of a commit and the environments page run only the scripts of the board: htmx, its
SSE extension, and the script of the board. That script counts the run times, shows the time of the newest commit of
each push, the time of each deploy and the start of the axis of the timeline in the time zone of the viewer, and shows
the note of a lost connection. The server writes each of these times
in UTC, for example `2026-11-20 09:14 UTC`, so a browser that runs no script shows UTC. The script writes each time
again when the page loads and after each update: the date and the time to the minute in the time zone of the browser,
then the short name of that zone that the browser gives in its language, for example `2026-11-20 20:14 AEDT`. A
language with no short name for the zone gives the offset from UTC, for example `GMT+11`. The board keeps no time zone
of a viewer, and a viewer cannot choose another zone. A run time and "Running for" are durations, which have no time
zone.

The server sends each asset from the binary at `/assets/{hash}/{name}`, where the hash comes from the content of the
asset: each script, the stylesheet of the board, and the fonts Inter and JetBrains Mono. The binary holds the license
of each font, the SIL Open Font License 1.1, and sends no copy of it. Both fonts can draw some groups of characters as
one sign, for example `->` as an arrow. The pages turn this off, so a name from GitHub or from a workflow file shows
each of its characters. An asset needs no sign-in, and the
browser keeps it for one year, because a new content gets a new address. Every page of the board, the setup and the
sign-in too, takes its styles and its fonts only from the address of the board (`style-src 'self' 'unsafe-inline';
font-src 'self'`). The inline styles that the policy allows hold the width of the graph and the place of each bar of
the timeline. The page of a commit holds the icons of the states as SVG symbols, and each icon draws one of them, so an
icon needs no image and no request. Each page follows the light or the dark scheme of the browser. The content security policy of these
three pages allows only the scripts of the address of the board and connections to it (`script-src 'self';
connect-src 'self'`), and these pages have no inline script. Of the other
pages, only the setup page allows a script: its one inline script. Every answer of the server carries
`X-Content-Type-Options: nosniff`.

The switch "Show how links are found" stands in the toolbar above the graph, between the controls "Show" and the
controls "Zoom". It is off when a page opens. A legend at the end of the toolbar tells the two kinds of line: a solid
line is recorded, from YAML or exact, and a dashed line is derived.
With the switch on, each line of the graph shows a label that tells how the board found the link of that line:

| Line | Label |
| --- | --- |
| From the start point of a commit or of a manual run to a run | `recorded`: GitHub records the commit, or the person, that started the run. |
| From the start point of the commit to a `workflow_run` run with no upstream run on the commit | `upstream run not found`: another run started the run, and the board did not find which. |
| From a box of jobs to a box that needs it | `from YAML`: the `needs` of the workflow file at the commit. |
| From an upstream run to a run whose run name names it | `exact` |
| From an upstream run that the rule ended last finds | `derived`, and `wait` with the time from the end of the upstream run to the time that GitHub created the run, in the format of a run time, for example `wait 1m 05s` |
| From an upstream run that the rule earlier attempt finds | `derived` and `earlier attempt`, with no wait: the attempt of the upstream run that the board holds ended after GitHub created the run |

`exact`, `derived` and `earlier attempt` are the marks that `gh pipeline` prints after a run, as
[The Upstream Run](cli.md#the-upstream-run) tells. A line marked `exact` shows no wait. Each label stands on its line,
at the middle of the gap to the left of the box that the line goes to, and over no box. The gap between two columns of
runs, and between a start point and its first column, holds the label `earlier attempt`. The gap between two columns
of boxes of jobs holds the label `from YAML`. A label has no link and no title. The note "upstream run not found" above
the box of a run shows with the switch on or off.

With the switch on, each box of jobs also shows its key line: a box of one job in place of its run time, and a box of
more than one job in place of its name. The key line is `jobs.` and the YAML key, then ` · needs ` and the keys that the
YAML job needs, in the order of the YAML job, for example `jobs.package · needs test, lint`. A YAML job that needs no
job shows only `jobs.` and its key. The key line shows at most 10 needs, then `and N more`, because the needs come from a
writer of the repository. A job whose name matches no key of the workflow file shows "no YAML key found", and so does
each job of a run whose workflow file the store does not hold, or whose file is not YAML. No line of a need goes to or
from such a box. A key line too long for its box is cut, with "…" at the end. The title of each box of jobs gives the
whole key line under its first line, with the switch on or off. The board reads no reusable workflow file, so a job of a
called workflow shows the key and the needs of its caller job.

A checkbox and CSS rules set the switch, so the switch needs no script. The page does not keep the switch, and no
address names it: the next page opens with the switch off. An update keeps the switch, as
[Updates With No Reload](#updates-with-no-reload) tells. While the selected commit has no graph, the switch hides with
the controls "Zoom". The switch changes only the graph: the output of `gh pipeline` and of `gh pipeline --json` stays the
same.

### The Timeline

At the start of the toolbar above the graph, the controls "Show" choose what the page shows for the selected commit:
"Graph" or "Timeline". "Graph" is on when a page opens. With "Timeline" on, the page hides the switch "Show how links are
found", the controls "Zoom", the legend and the frame of the graph, and shows the timeline in their place. The controls
"Show" stand outside that part of the toolbar, so they stay on the page. Radio buttons and CSS rules set the choice, so the controls need no script.
The page does not keep the choice, and no address names it: the next page opens with the graph. An update keeps the
choice, as [Updates With No Reload](#updates-with-no-reload) tells. While the selected commit has no graph, the whole
toolbar hides, so the first run of the commit shows the graph.

The timeline puts each run and job of the pipeline on one time axis:

- The axis starts at the time that GitHub created the first run of the pipeline, and ends at the last end of a run or
  a job. While a run has not completed, the axis ends at the time of the page. The axis spans one minute or more.
- The start of the axis shows the date and the time to the minute, as each time of the board, in the time zone of the
  viewer, as [The Graph](#the-graph) tells. Each other tick shows the whole minutes after the start, for example
  `+5m`. The ticks stand at each whole step after the start: the smallest step of 1, 2, 5, 10, 15, 30, 60 or 120
  minutes that gives no more than 10 ticks after the start. For a longer axis, the step is the smallest whole multiple
  of 120 minutes that gives no more than 10 ticks after the start, for example `+240m` on an axis of 30 hours. So an
  axis has 11 ticks at most, also when a manual run comes days after the push.
- Each run of the pipeline at every depth has a row, in the order in which GitHub created the runs: a manual run and a
  run downstream of another run too. Under the row of each run, each of its jobs has a row, in the order of the run.
  The other runs on the SHA have no row: they stay in their list under the timeline.
- Each row shows the icon of the state of its run or job, and its name: the name of the workflow of a run, or the name
  of a job.
- The bar of a run goes from the start of the run to its end, in the color of its state, as the graph colors its
  icon. The bar of a run in progress goes to the end of the axis. A run that has not started has no bar.
- The bar of a job has up to three parts. The approval part goes from the time that GitHub created the job to the end
  of its wait for approval, dotted, and its title gives that wait in the format of a run time, for example "waited
  6m 22s for approval". The wait part goes from there to the start of the job, hatched, and its title gives the wait
  for a runner, for example "waited 1m 05s for a runner". The run part goes from the start of the job to its end, in
  the color of its state. The run part of a job in progress goes to the end of the axis. A queued job shows no run
  part, and its wait part goes to the end of the axis. A skipped job shows no part. A job with no approval part whose
  start is at the time that GitHub created it shows no wait part, and neither does a job that GitHub gave with no
  creation time.
- A job gets an approval part from the approval of its environment in its run, as
  [The Details of a Run or a Job](#the-details-of-a-run-or-a-job) tells. Its wait for approval ends at the time of an
  approving review, and never after the start of a job that started after its creation. A job that waits for approval
  has an approval part to the end of the axis, and no wait part and no run part, also when the board read no approval
  for it. A job that ended with no approval, as [The Graph](#the-graph) tells, has an approval part to its end, and no
  wait part and no run part. Any other job with no approval, and a job whose approval gives no time of the end of its
  wait, show their whole wait as a wait part: for example a job whose approving review has no time, or a review from
  before the job was created. So a job that a newer run cancelled in its wait, with no approval that the board read,
  shows its whole wait as a run part in the color of cancelled, because GitHub gives it a start at its creation. Two
  jobs of one attempt that wait for one environment at different times share its approval and its review, as the
  details tell, so the approval part of the earlier job can go to its start.
- The board reads the approvals of each run, so it shows the wait for approval apart from the wait for a runner.
  `gh pipeline` reads no approval, so it counts the wait for approval in the wait of a job, as
  [The Pipeline of a Commit](cli.md#the-pipeline-of-a-commit) tells.
- A note under the timeline says that the dotted part is the wait for approval, the hatched part the wait for a
  runner, and the solid part the run time.
- The title of a run part gives its run time, for example "run time 6m 30s".
- The bar of each deploy job that ended with success has the chip "<environment> live" at the end of its run part,
  with the matrix values of the job after " · ", for example "production live" or "workers · invoices live". The job
  gets its environment as for the line "Live after" of [The Header](#the-header), from its workflow file or from its
  deployment. Each such job has its own chip, also two jobs that deployed to one environment, which the header lists
  as one entry. A deploy job that failed, was cancelled, was skipped or has not ended has no chip, and neither does a
  job with no environment. The chip says that the job deployed with success: it stays when a later deployment of the
  environment succeeds.
- The chip stands after the end of the run part when the run part ends in the first half of the axis, and before the
  end when it ends later, so it stays inside the axis. A name too long for the room on that side is cut, with "…" at
  the end, and the title of the chip gives the whole text.
- The column at the right shows the run time or the status of each row, as the boxes of the graph do: "Waits for
  approval" for a job that waits for approval, and the word of its state for a job that ended with no approval. A run
  or a job that waits for its concurrency group shows its status `pending` there, not the wait that its box shows. The
  label of the icon of a job that waits for approval is "waits for approval". The run time of a run or a job in
  progress counts up each second.
- A name too long for its column is cut, with "…" at the end. The whole name shows as the title of the row.
- The rows link to nothing: the graph and the details link each run and job to GitHub. The timeline shows no wait
  between two runs, no label of a link and no line between two rows. The controls "Zoom" apply to the graph only.

The timeline fits the width of the page. A page narrower than the least width of the timeline, 600 pixels, scrolls it
sideways inside its frame, and the page around it does not get wider. Between two updates, the bars and the axis stay
as the page drew them, and only the run times count up. Each update draws them again, to the time of that update.

### The Details of a Run or a Job

Under the graph and the timeline, the details show one run or one box of jobs that the viewer selects in the graph.
The address of the page names the selection:

- `/repositories/{owner}/{name}/commits/{sha}/runs/{run ID}`, for example
  `https://board.example.com/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/runs/30433702`,
  selects the box of that run.
- `/repositories/{owner}/{name}/commits/{sha}/jobs/{job ID}` selects the box of jobs that holds that job. The ID of any
  job of a box of more than one job selects that box.

The box of each run, the box of one job, and the name and the count of a box of more than one job link to these
addresses, as [The Graph](#the-graph) tells. Each link keeps the `branch` of the address of the page. The page of a
selection is the page of its commit, with the box of the selection marked. The same viewers can open it as the page of
the commit, as [The Page of a Commit](#the-page-of-a-commit) tells. The ID must be the ID of a run of the pipeline at
every depth, or of a job of such a run. Any other ID gets the answer 404 with no data of the commit, with the message
"The board holds no run with this ID on this commit." or "The board holds no job with this ID on this commit.". So
does an ID that is not a number, the ID of an other run on the SHA or of one of its jobs, and the ID of a run or a job
of another commit. A page of a commit with a graph and no selection shows a hint in the place of the details: select
the box of a run or a job in the graph to see its details. A commit with no run shows no details.

The details of a run show the icon of its state, the name of its workflow, the word of its state, and a link "Open on
GitHub" to the run. Then they tell why the run started:

- For a run with an upstream run, the name of the workflow of the upstream run and "run" with its ID, as a link to the
  details of that run. Then its attempt when it is above 1, its state, and, when it completed, the time of the board
  when it ended. Under it, the wait after the upstream run: the time from the end of the upstream run to the time that
  GitHub created the run, in the format of a run time. An upstream run that has not completed, or that ended after
  GitHub created the run, gives no wait. Under the wait, the marks of the link that `gh pipeline` prints: `exact`,
  `derived`, or `derived` and `earlier attempt`, as [The Upstream Run](cli.md#the-upstream-run) tells. A run of the
  rule earlier attempt shows no wait.
- For any other run, its event, for example `push` or `workflow_dispatch`, and the login of the person who started it.
  A `workflow_run` run with no upstream run on the commit also shows the mark `upstream run not found`.

Under why it started, the details of a run that waits for its concurrency group show "Waits for the concurrency group",
the name of the group and the run that holds it: "Held by", the name of the workflow of the holder and "run" with its
ID, as a link to the details of that run on the page of its commit, with the `branch` of the address of the page. Then
the icon and the word of its state, "commit" with the short SHA of its commit, and "head branch" with its head branch
when GitHub gives one. The holder can be on another commit or another branch, and a holder on the same commit links to
the same page. When a job holds the group, the text is "Held by the job", the name of the job, "of" and the run, the
state is the state of the job, and the link goes to the details of the box of the job. A holder whose event puts it
among the other runs on its SHA, for example a run of the event `schedule`, links to its run on GitHub, or to its job on
GitHub when a job holds the group, because the board shows no details of such a run. The board finds the holder with the
rule of [The Run That Holds a Concurrency Group](design.md#the-run-that-holds-a-concurrency-group). When it finds none,
the details say what it cannot find, with no link:

- "The board does not know the value `<value>` in the concurrency key, so it cannot name the group.", for a key whose
  evaluation reaches a value that the board does not know, for example `vars.region`.
- "The board cannot name the group from the concurrency key.", for a key that gives no name for another reason, for
  example a key that gives an empty text.
- "The board holds no workflow file of this run that it can read.", for a run whose workflow file the store does not
  hold, or whose file is not YAML.
- "The board finds no concurrency key in the workflow file of this run.", for a file with no workflow-level key.
- The name of the group and "The board finds no run that holds the group.", for a group that no run or job holds.

The page reads the runs that can hold a group from the store once, and only when the selected commit has a run or a
job that waits for its concurrency group. It reads nothing from GitHub for them. A holder that completes leaves the
details at the next update of the repository, as [Updates With No Reload](#updates-with-no-reload) tells.

Under why it started, the details of a run that a newer run of its concurrency group replaced show "Waited for the
concurrency group", the name of the group and the newer run: "Replaced by", the name of the workflow of the newer run
and "run" with its ID, as a link to the details of that run on the page of its commit, with the `branch` of the address
of the page. Then the icon and the word of its state, "commit" with the short SHA of its commit, and "head branch" with
its head branch when GitHub gives one. A newer run whose event puts it among the other runs on its SHA, for example a
run of the event `schedule`, links to its run on GitHub. The board finds the newer run with the rule of
[A Run That a Newer Run Replaced](design.md#a-run-that-a-newer-run-replaced). For the runs of the selected commit
that completed `cancelled` with no job and whose group has a name, the page reads from the store the runs of the
repository that GitHub created in the minute before the end of each run, each of them once, and it reads nothing from
GitHub for them.

The details of a run with no wait show no concurrency group, and neither do the details of a cancelled run with no
newer run of its group, of a run that a newer run cancelled after GitHub created a job of it, or of a run whose newer
run is on a commit that the store does not hold.

The details of a box of jobs show the icon of the state of its job when the box holds one job, and the name of the box.
Then they show:

- The name of the workflow of its run, as a link to the details of the run.
- Its YAML key, as `jobs.` and the key, or "no YAML key found".
- The `needs` of its YAML job: each key that it needs, in the order of the YAML job, at most 10 of them and then `and N
  more`, or "none" when it needs no job. This is the bound of the key line of the box, as [The Graph](#the-graph) tells.
  A box with no YAML key shows no `needs`.
- For a box with a job that waits for its concurrency group, "Waits for the concurrency group" with the group of the
  first such job of the box and its holder, or what the board cannot find, as the details of a run show them. The jobs
  of one box share one YAML job and so one key, so two jobs of the box that wait for one group show it once. A job shows
  "The board holds no workflow file of the run that it can read." when the board cannot read the workflow file of its
  run, and "The board knows no concurrency group of the job from the workflow file of the run." when its YAML job names
  no key, when its name matches no YAML job, or when it is a job of a called workflow, whose key the board does not
  read. A box with no job that waits shows no concurrency group.
- A row for each job of the box, in the order of the run, with the icon of its state, its name as a link to the job on
  GitHub, its matrix values and its environment. A job with no matrix values, or no environment, shows "–" there. The
  environment comes from the workflow file of the run, or from the deployment of the job when the file names none, as
  for the line "Live after" of [The Header](#the-header). So a job of a reusable workflow whose environment comes from
  an input of its caller job shows no environment while the store does not hold its deployment.
- In each row, the start of the job as a time of the board, its wait for a runner and its run time. The wait is the
  time from the end of the wait for approval of the job to its start, or from the time that GitHub created the job
  when it has no wait for approval, in the format of a run time, as the wait part of the timeline shows it. A job that
  has not started, a skipped job, and a job that GitHub gave with no start time show "–" for the start. A skipped job,
  a job that GitHub gave with no creation time, a job that started before its creation, a job that waits for approval
  and a job that ended with no approval show "–" for the wait. The run time is the run time or the status of the job,
  as its box shows it: "Waits for approval" for a job that waits for approval, and the word of its state for a job
  that ended with no approval. A job that waits for its concurrency group shows its status `pending`, not the wait
  that its box shows. The label and the title of the icon of a job that waits for approval are "waits for
  approval". The wait of a queued job and the run time of a job in progress count up each second. A table wider than
  the page scrolls sideways inside its frame.
- Under the rows, one entry for each job of the box that failed or that GitHub cancelled, in the order of the jobs,
  named by the name of the job. A job fails when its state is failure: its conclusion is any conclusion other than
  `success`, `skipped`, `neutral` and `cancelled`, for example `failure` or `timed_out`. A failed job shows "Step", the
  number and the name of its failed step, as a link to the log of the job on GitHub at that step: the address of the
  job and the anchor `#step:{number}:1`. The failed step is the first step of the completed job, in the order of
  GitHub, whose conclusion is `failure`. Its number is the number that GitHub gives the step, which is not always its
  place in the list of the steps. A failed job that GitHub gave no step shows "The job failed before its first step.".
  A failed job with steps and no failed step, for example a job whose running step a time limit stopped, shows "GitHub
  names no step of the job that failed.". A job that GitHub cancelled shows "GitHub cancelled the job.", and no step.
  The store keeps the failed step and the count of steps with each job, as [The Store](#the-store) tells. They come
  with each read of a job at no extra call, so the details make no read of GitHub. A job that succeeded, was skipped,
  or has not completed shows no entry. The details of a run, the graph, the timeline and the header show no failed
  step, and `gh pipeline`, its JSON document and its watch show none.

  Under its failed step, a failed job lists the error annotations that the board read for it: the annotations of the
  level `failure` that its steps wrote, at most 10, in the order of GitHub, as
  [The Work of a Delivery](#the-work-of-a-delivery) tells. Each shows its message, with its line breaks, and an
  annotation that names a file shows its path and its line before the message, for example
  `pkg/golinters/depguard/depguard.go:43`. Each is a link: an annotation that names a file links to that line of the
  file at the commit on GitHub, and an annotation that names no file links to the job on GitHub. When the read counted
  more error annotations than the 10, "and N more" follows the list with the count of the others. A failed job whose
  read gave no error annotation shows "GitHub gives no error annotation for this job.". A failed job whose error
  annotations the board did not read shows "The board holds no error annotations of this job.", so the reader opens
  the job on GitHub. That is a job that the backfill kept, a failed job of an attempt when the store holds the error
  annotations of 20 other jobs of that attempt, and a job whose read GitHub refused, for example for an App with no
  Checks permission, as [The App](#the-app) tells. Its error annotations show after a later keep of the job or of its
  run reads them, at the next update of the page. A job that GitHub cancelled shows no error annotation and no
  sentence about them, also when the store holds error annotations of it. The store keeps the error annotations of
  each job, so the details make no read of GitHub for them. The details of a run, the graph, the timeline and the
  header show no annotation, and `gh pipeline`, its JSON document and its watch show none.
- Under the rows and the entries of the failed and cancelled jobs, each approval of the jobs of the box, once, in the
  order of the jobs: two jobs of one environment
  show it once, as the approval of the job of that environment that waits, when one waits. A job takes the approval of its run whose environment is the environment of the job, with no regard to
  case. An approval names its environment, and links to the run on GitHub, where a reviewer approves the deploy. While
  its job has the status `waiting`, it shows "Waits for approval" and who can approve: each person by login, then each
  team by name, each in the order of GitHub, or that GitHub names no reviewer that the board can read. After the wait,
  it shows "Approved by" or "Rejected by" with the login of the reviewer, the time of the review as a time of the
  board, and the comment of the reviewer. A review with no comment shows no comment, and a review with no time shows
  no time. A job that left its wait, whose approval has no review, shows that its wait ended with no review. A box
  whose jobs have no approval shows no approval.
- Under each approval, "Wait for approval" with the wait for approval of a job of the box, in the format of a run time,
  as the approval part of the timeline gives it: the wait of the first job of that environment that waits, and when no
  job waits, the wait of the first job that has a wait for approval. While the job waits, the wait counts up each
  second. An approval whose jobs give no wait for approval shows no wait, and so does an approval whose first waiting
  job has no creation time, also when another job of the box has a wait.

GitHub records no time of a review. The board takes it from the deployment that GitHub Actions writes for the waiting
job: the time of the first status after the last `waiting` status of the newest deployment of the environment on the
commit of the run, when the statuses of that deployment name a job of the run, by the path of
[The Store](#the-store). GitHub gives the status `queued` at an approval, and `error` when a newer run cancels the
waiting run. A review whose environment has no such deployment, or whose deployment has no status after `waiting`,
has no time, and so does a review after the first 10 reviewed environments of one read. The approval shows what the
two lists of GitHub name: the environments that the run waits for, with their reviewers, and the reviews of the run.
It shows no wait timer and no rule of a GitHub App of an environment. A job whose environment the board does not
know, from its workflow file or from its deployment, shows no approval. The two lists of GitHub name no job, so two
jobs of one attempt that wait for one environment at different times share its approval: while the second job waits,
a box that holds only the first job shows the review of its wait, and after the second review both show that review,
the one that GitHub lists first. The backfill reads no approval, so a job that the backfill keeps while it waits shows its approval only
after the next keep of a job of its run by the worker or the poll. The details of a run show no approval, and `gh pipeline`, its JSON document and its watch show none.

Each clock time of the details is a time of the board, in the time zone of the viewer, as [The Graph](#the-graph)
tells. The details show no logs, no annotation other than the error annotations of a failed job, no title and no raw
details of an annotation, and no step of a job other than its failed step: their links to GitHub open them.

A selection is a link to the address of the selection. With the script of the board, a click on a link to a page of the
shown commit, in the graph, in the details or in the list, loads no page. The script fetches the page of the link,
changes the parts of the page that an update changes, and puts the address of the selection in the address bar of the
browser. So the zoom, the scroll of the graph, the switch "Show how links are found" and the controls "Show" stay, and
the box of the selection gets the focus. The Back and Forward buttons of the browser show each earlier selection in the
same way. A click with Ctrl, Cmd, Shift or Alt, or with another button than the main button, does what the browser does
with a link. When the fetch fails, for example with an answer of 404, the browser loads the page of the link. A link to
another commit loads its page, so the zoom and the controls go back to their defaults. With no script, each selection
loads its page in the same way. The details stand outside the wrapper of the graph and the timeline, so the details show
with the graph and with the timeline. An update keeps the selection, as [Updates With No
Reload](#updates-with-no-reload) tells. The page shows no earlier attempt of a run: the details of a run show the
attempt of the upstream run that the store holds, which is its newest attempt. The store holds no job of an earlier
attempt, so the address of such a job gets 404. After a re-run, the jobs of the new attempt have new IDs. The output of
`gh pipeline` stays the same.

### Other Runs on This SHA

GitHub runs some events on the newest commit of the default branch, not on the commit that the event is about: a
comment on a pull request, a schedule, and some GitHub features. These runs have the SHA of the commit, but the commit
did not start them, as [Other Runs on This SHA](cli.md#other-runs-on-this-sha) in the CLI tells. They get no box on the
graph, no row on the timeline and no details. Under the graph, the timeline and the details, the list "Other runs on
this SHA" shows each of them, and each run downstream of one, with:

- The icon of its state, the name of its workflow and its event.
- A link "Open on GitHub" to the page of the run.

A commit with no other run shows no list. A commit with only other runs shows that GitHub has no workflow run for it,
no graph, no timeline, no details, and the list.

## The Environments Page

The page `/repositories/{owner}/{name}/environments`, for example
`https://board.example.com/repositories/octo-org/payments/environments`, shows the live commit of each environment of one
repository, and of each matrix value of a deploy job to it. A deployment is the record that GitHub keeps of one deploy
of a commit to an environment, for example by a job of GitHub Actions that names an environment. The page shows each
deployment that the store holds, also one that a tool other than GitHub Actions created.

The same viewers can open the page as the page of its repository, as
[The Page of a Repository](#the-page-of-a-repository) tells. With a public address, only a signed-in viewer whose list
from GitHub holds the repository can open it, and any other viewer gets the answer 404 with no data of the repository,
also when the store holds deployments of it. A browser with no sign-in goes to /signin, which keeps the path of the
page. In the local mode, the page of a repository that the start names answers each request to the loopback address,
with no sign-in. In each mode, the page asks the browser to keep no copy of it. The bar of the page names the
repository, links to the list of repositories, and has the tabs "Commits" and "Environments", with "Environments"
marked. The tab "Environments" of the page of a repository and of the page of a commit links to it.

The page has one row for each environment and set of matrix values that the deployments in the store name: the row of
a deployment is its environment and the matrix values of its deploy job. The deploy job of a deployment and its matrix
values are the job and the values that [The Store](#the-store) tells: GitHub Actions writes one deployment for each
value of a matrix job, so
`Deploy ${{ matrix.service }} to workers` with the values `emails` and `invoices` gives the rows `workers · emails` and
`workers · invoices`. The rows key by the environment and the matrix values, not by the YAML key or the name of the
job:

- A deployment with no matrix values counts in the row of its environment, also when the environment has rows of
  matrix values. A job of no matrix, a job of a tool other than GitHub Actions and a deploy job that GitHub did not give
  have no matrix values. So two jobs of no matrix that deploy to one environment share the row of the environment.
- Two deployments with the same matrix values share one row, also from two jobs. The matrix values match with regard
  to case, so `API` and `api` are two rows.
- A deployment whose deploy job is to read counts in no row, until the board reads its deploy job, as
  [The Store](#the-store) tells. An environment whose deployments all have their deploy job to read has no row. Its
  status `success` still counts for the rule of the status `inactive` below, as a success outside each row, so each
  row keeps its live commit until the board knows the row of the new deployment.
- The trim of the store keeps the 100 newest deployments of an environment, and the newest deployment with the status
  `success` or `inactive` of each of the 100 newest deploy job names of the environment, as [The Store](#the-store)
  tells. So a matrix value that deploys less often than the other values of its environment keeps its live commit, and
  a matrix value whose deploy job name is not among the 100 newest names of its environment loses its row after the
  trim, when none of its deployments is among the 100 newest. A backfill reads the 10 newest deployments of each
  environment, as [The Backfill](#the-backfill) tells, so a matrix value whose deployments are all older than them gets
  no row from a backfill. Its next deploy gives it one.

The rows are sorted by the name of the environment with no regard to case, then the row with no matrix values first,
then by the matrix values with no regard to case. GitHub matches the names of environments with no regard to case, so
deployments whose environment names differ only in case, for example `Production` and `production`, count in the rows
of one environment, and each of those rows has the name of the newest deployment of the environment whose deploy job
the board read. Each row shows:

- The name of the row: the name of the environment, then ` · ` and the matrix values as the name rule of
  [The Graph](#the-graph) gives them, for example `workers · invoices` or `workers · invoices, eu`. A row with no matrix
  values shows the name of the environment alone. The page has no column of its own for the matrix values. The name
  links to the deploy history of the row, as [The Deploy History](#the-deploy-history) tells.
- The live commit. The live deployment of a row is its newest deployment, by deployment ID, whose newest status is
  `success`. An older deployment does not count, also when GitHub keeps its status `success`, as it does for a
  production environment. A deployment with no status is never the live deployment. A deployment with the status
  `inactive` is the live deployment of its row when it is the newest deployment of the row with the status `success`
  or `inactive`, and another row of its environment, or a deployment of it whose deploy job is to read, holds the
  status `success`. GitHub writes `inactive` on the earlier successful deployments of an environment that is not a
  production one when a new deployment of the environment succeeds, also on the deployments of the other matrix
  values, so without this rule the success of one matrix value takes the live commit from each other row. In an
  environment of one row, a deployment with the status `inactive` is the live deployment only while a success of the
  environment has its deploy job to read. The row shows the short SHA of the commit of the live
  deployment, its subject when the store holds the commit, and the time of the deploy: the time of the status
  `success`, in the time zone of the viewer, and in UTC in a browser that runs no script, as [The Graph](#the-graph)
  tells. The store keeps only the newest status of a deployment, so it keeps no time of the success of a
  live deployment with the status `inactive`, whose status GitHub wrote at the deploy of another row. For such a
  deployment, the row shows the time when GitHub created the deployment, at the start of its deploy. A row with no live
  deployment says "No successful deploy found".
- The branch that the live commit was deployed from: the ref of the live deployment with no `refs/heads/`, or a tag or
  a SHA as GitHub gives it. Beside it, the commits behind: "Up to date" when the live commit is the newest commit of the
  branch, "1 commit behind" or "N commits behind" with the number of commits that the branch holds after the live
  commit, as a link to the list of those commits that
  [The List of the Commits Behind](#the-list-of-the-commits-behind) tells, and "Not on the branch" when the branch does
  not hold the live commit, for example after a force push, or
  when GitHub no longer holds the branch. With webhooks, each push to the branch reads the count again, as
  [A Push](#a-push) tells. In the poll mode and in the local mode, the next pass of the poll after a push to the branch
  reads the count again, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells. A row whose commits behind the board did not read shows the branch alone. A ref that is not a
  branch shows with no count: a ref that GitHub gives with `refs/`, for example `refs/tags/v1.2.0` or
  `refs/pull/58/merge`, and a full SHA. A tag that GitHub gives as a short name, for example `v1.2.0`, and a short SHA
  look like a branch to the board, so the row shows the count of the commits that the tag or the commit holds after
  the live commit, for example "Up to date" for a short SHA of the live commit.
- The newer deploy: the newest deployment of the row after its live deployment, or the newest deployment of the row
  when the row has no live deployment, when it is in progress or failed. "In progress" stands for the statuses `queued`, `pending`,
  `waiting` and `in_progress`, and "Failed" for `failure` and `error`, each with the short SHA of that deployment. A
  newest deployment with the status `inactive`, or with no status, shows no newer deploy.

Each short SHA links to the page of its commit on the board, as [The Page of a Commit](#the-page-of-a-commit) tells,
when the store holds the commit. The backfill reads the commit of each live deployment, and of the deployment that was
live before it, with its runs, and the store keeps it, as [The Backfill](#the-backfill) tells: also a commit of a
release branch, a commit older than the days to keep runs, and a commit that only a deploy names. The worker with
webhooks, and the poll in the poll mode and the local mode, read the commit of a live deployment too, when a deployment
status makes a new live commit, as [A Deployment Status](#a-deployment-status) and
[The Poll of the Repositories](#the-poll-of-the-repositories) tell. So each live commit opens in the commits view
with its runs, and so does the commit of the deploy that was live before it, also right after a backfill, as
[The Deploy History](#the-deploy-history) tells. A short SHA links to the commit on GitHub, on github.com with a public
address or on the host of the local mode, when the store does not hold its commit: a newer deploy whose commit the
store holds for no other reason, and a live commit that the board did not read, for example after a refused read, or a
SHA that GitHub does not know. A live commit that the store does not hold shows no subject. The rows and the deploy
history read nothing from GitHub. The one read of the data of a repository that the page makes from GitHub is the
comparison of two rows, as [The Comparison of Two Rows](#the-comparison-of-two-rows) tells.

A repository with no deployment in the store shows that the board holds no deployment of it. When the store gives an
error, the page shows a message and answers 500, and the log names the repository and the cause:

```
level=ERROR msg="the board cannot read the deployments of a repository" repository=octo-org/payments error="the server cannot read the deployments of the repository 718302541: database is locked"
```

With webhooks, each `deployment_status` delivery changes the rows with no reload, within a few seconds, as fast as a new
job shows, as [A Deployment Status](#a-deployment-status) tells. So a new deploy, a new status of a deployment and a new
live commit with its subject show at once. In the poll mode and in the local mode, the next pass of the poll that reads
the repository changes the rows with no reload, as fast as a new run shows: a new deploy, a new status of a deployment
that has not ended, a new live commit with its subject, and a new count with its list after a push to the branch of a
live deployment, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells. The page follows the updates of
its repository, as [Updates With No Reload](#updates-with-no-reload) tells. On each update, it fetches its own address
and changes four parts: the message of a problem with the token of `gh`, which only the local mode shows, the note of
failed reads from GitHub, as [The Note of Failed Reads](#the-note-of-failed-reads) tells, the table of the environments
with the deploy history, the list of the commits behind and the comparison of two rows, and the address that it fetches on the next update. So a push that brings a live
commit to the store gives its row the subject and the link to the board.

### The Deploy History

The name of each row links to the environments page with the query value `history`, which names the row by the name
that the page shows for it, as the query value `behind` of
[The List of the Commits Behind](#the-list-of-the-commits-behind) does. For example,
`/repositories/octo-org/payments/environments?history=production` names the row `production`, and
`?history=workers+%C2%B7+invoices` names the row `workers · invoices`. Only that exact name opens the history, so
`?history=Production` does not open the history of `production`. The name of a row keeps an open list of the commits
behind and an open comparison of two rows.

That page shows the deploy history of the row in the part of the environments, below the table: the heading
"Deploy history of production", the link "Close the history", and a table with the columns Deployed, Commit, Result
and Run.
Each deployment of the row whose deploy job the board read is one line, newest first by deployment ID, also when the
times of the deploys give another order. The deployments of another row do not show. Each line shows:

- Deployed: the time of the deploy, as the row shows it for a live commit: the time of the newest status of the
  deployment, in the time zone of the viewer, and in UTC in a browser that runs no script. The store keeps only the
  newest status of a deployment. So a deployment with the status `inactive`, whose status GitHub wrote at the deploy of
  another deployment, and a deployment with no status show the time when GitHub created the deployment. The history
  shows one result and one time for each deploy, not each status that the deploy went through.
- Commit: the short SHA of the commit of the deployment, with its subject when the store holds the commit. The short SHA
  links as the short SHAs of the rows do: to the page of the commit on the board when the store holds the commit, and to
  the commit on GitHub when it does not, on github.com with a public address or on the host of the local mode. A deploy
  whose commit the store does not hold shows no subject.
- Result: "Succeeded" for the statuses `success` and `inactive`, because GitHub writes `inactive` only on a deployment
  that succeeded. "Failed" for `failure` and `error`, "In progress" for `queued`, `pending`, `waiting` and
  `in_progress`, and "No status" for a deployment with no status or with a status that the board does not know. Beside
  the result, the live deployment of the row has the chip "Live", and the deployment that was live before it has the
  chip "Live before": the commit to roll back to. The deployment that was live before is the newest deployment of the
  row older than the live deployment whose status is `success` or `inactive`. A failed, an in-progress or a no-status
  deployment between the two does not count. In a production environment, GitHub keeps `success` on the older
  deployments, so it is the newest older deployment with `success`. In a row of matrix values whose older deployments
  are `inactive` because another row succeeded, it is the newest older `inactive` deployment of its own row. A row with
  no live deployment shows neither chip, and a row with no older deployment whose status is `success` or `inactive`
  shows no chip "Live before".
- Run: the run of the deploy job of the deployment, as [The Store](#the-store) tells. A run that the store holds shows
  its workflow name, which links to the run on the page of the head commit of the run, for example
  `/repositories/octo-org/payments/commits/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b/runs/30434043`. That commit can be
  another commit than the commit of the deploy. A run with the event of an other run, for example `schedule` or
  `issue_comment`, has no details on the page of its commit, as [Other Runs on This SHA](#other-runs-on-this-sha)
  tells, so its name links to the run on GitHub. A run that the store does not hold, for example a run older than the
  days to keep runs, shows "Run on GitHub", which links to the run on github.com, for example
  `https://github.com/octo-org/payments/actions/runs/30434041`, or on the host of the local mode. A deployment of a tool
  other than GitHub Actions, or whose deploy job GitHub did not give, shows "–".

The board reads the commit of the live deployment of the row and of the deployment that was live before it, with every
run of its SHA: a running board read each of them when a deployment status made its deployment live, and the backfill
reads each of them that the store does not hold, as [The Backfill](#the-backfill) tells. So the deploy to roll back to
shows its subject and its short SHA links to its page on the board, also right after a backfill. Its run links to the
run on the page of its commit when the run is a run of the commit of the deploy. The backfill reads no commit of an
older deploy, so an older deploy whose commit the store holds for no other reason shows no subject and links to GitHub.

Below the table, a sentence gives the earliest time of the deploys of the history, in the time zone of the viewer, and
in UTC in a browser that runs no script, for example
"The oldest deploy that the board holds for production is from 2026-11-02 09:14 UTC.". So a reader knows how far back
the history goes. The lines are in the order of the deployment IDs, so the earliest time can be on a line above the
last one: a deployment that GitHub created first can have a newest status later than that of the next deployment. The history shows the deployments that the
store holds for the row: at most the 100 newest deployments of its environment, and the newest deployment with the
status `success` or `inactive` of each of the 100 newest deploy job names of the environment, as
[The Store](#the-store) tells. A backfill reads the 10 newest deployments of each environment, as
[The Backfill](#the-backfill) tells, so the history of a row goes back to the deploys of the backfill, and holds each
deploy that the board kept after it. A deployment whose deploy job is to read counts in no row, so it is in no
history until the board reads its deploy job.

The history reads only the store: it reads no commit, no run and no deployment from GitHub, and it keeps nothing. The
page reads the runs of the deployments only for an address that names a row that the page has. The link "Close the
history" goes to the page with no history, which keeps an open list of the commits behind and an open comparison of two
rows. The count of a row, the link "Close the list", the link "Close the comparison" and the form of two rows keep an
open history.

An address that names a row that the page does not have, for example `?history=uat`, shows
"The board holds no deploy history for uat." in place of the history, with the link "Close the history". The page
answers 200 and shows its rows. When the store cannot read a commit of the history or the runs of the deployments, the
page shows "The board cannot read the deploy history of this environment from its store.", answers 500, and the log
names the repository and the cause:

```
level=ERROR msg="the board cannot read the deploy history of a repository" repository=octo-org/payments error="the server cannot read the runs of the deployments of the repository 718302541: database is locked"
```

The address that the updates fetch keeps the query value `history`, so the history stays open, and changes with no
reload when a deploy of the row starts or ends. A new deployment shows first, for example with "In progress". Its
status `success` moves the chip "Live" to it, and the chip "Live before" to the deployment that was live before it.
With webhooks, each `deployment_status` delivery sends the update within a few seconds, as
[A Deployment Status](#a-deployment-status) tells. In the poll mode and in the local mode, the next pass of the poll
that reads the repository sends it, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells. A new
deployment whose deploy job is to read shows once the board read its deploy job.

### The List of the Commits Behind

The count "1 commit behind" or "N commits behind" of a row links to the environments page with the query value
`behind`, which names the row by the name that the page shows for it. For example,
`/repositories/octo-org/payments/environments?behind=production` names the row `production`, and
`?behind=workers+%C2%B7+invoices` names the row `workers · invoices`. Only that exact name opens the list. "Up to
date" and "Not on the branch" are not links. The count of a row keeps an open comparison of two rows and an open deploy
history, as [The Comparison of Two Rows](#the-comparison-of-two-rows) and [The Deploy History](#the-deploy-history)
tell.

That page shows the list of the commits that the branch holds after the live commit of the row, newest first, in the
part of the environments below the table and the deploy history. A heading names the row, the count and the branch, for
example "production: 3 commits behind release/1.2", and the link "Close the list" goes to the page with no list, which
keeps an open comparison of two rows and an open deploy history. Each commit shows:

- Its short SHA. It links to the page of the commit on the board when the store holds the commit, and to the commit on
  GitHub when it does not: on github.com with a public address, or on the host of the local mode. The board keeps no
  commit of a list in the store, and reads no commit and no run for it. So a commit of a list that is not among the
  commits that the store holds, for example a commit of a release branch, links to GitHub, as a live commit that the
  store does not hold does.
- Its subject, the first line of its message, and the name of its author.
- The pull request that merged it: `#` and the number of the merged pull request that the store holds with the commit
  as its merge commit. The number links to the pull request on GitHub, and the title of the pull request is the title
  of the link. The store holds the 100 closed pull requests that GitHub updated last at the backfill, and each merge
  after it, as [The Backfill](#the-backfill) tells. The board reads no pull request of a commit from GitHub. So these
  commits show "–": the commits of a pull request merged with a merge commit, other than the merge commit; the rebased
  commits of a rebase merge, other than the last one; the head commit of an open pull request; and a commit of a merge
  that the store does not hold.

The store keeps the 100 newest commits behind of a live deployment. A row more than 100 commits behind shows the 100
newest, the sentence "The list shows the 100 newest of the N commits behind.", where N is the count of the chip of the
row, and the link "See the comparison on GitHub". The link goes to the compare of the live commit with the branch on
github.com, or on the host of the local mode, for example
`https://github.com/octo-org/payments/compare/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d...release/1.2`. The board has no
page for the older commits: the comparison on GitHub shows them.

The list comes from the same read of GitHub as the count. The compare of the live commit with its branch gives the
count and the newest commits behind, as [The Backfill](#the-backfill) tells, and the store keeps both. So the list
reads nothing from GitHub. The page reads the count of the heading, the list and the need for the link to the
comparison in one read of the store, so the three agree, also when a keep of a new count comes during the load of the
page.

An address that names a row with no list shows a message in place of the list, with the link to the page with no list,
for example "The board holds no list of commits behind for production.". These rows have no list:

- A name that no row has.
- A row with no live deployment.
- A row whose live deployment has a ref that is not a branch.
- A row whose commits behind the board did not read.
- A row whose live commit is not on its branch. The store keeps the count and the commits of a live commit that
  diverged from its branch, but its row shows "Not on the branch" with no list.

A row that is up to date says that it has each commit of its branch, for example "production has each commit of
main.". These pages answer 200, so an update that takes the list from a row shows the message in place of the list.

The address that the updates fetch keeps the query value `behind`, so the list stays open, and changes with no reload
when the count changes:

- After a deploy that makes a new live commit, once the board read its commits behind. With webhooks, the worker reads
  them after the `deployment_status` delivery, as [A Deployment Status](#a-deployment-status) tells. In the poll mode
  and in the local mode, the next pass of the poll reads them, as
  [The Poll of the Repositories](#the-poll-of-the-repositories) tells. Before that read, the page says that it holds
  no list for the row.
- After a push to the branch. With webhooks, the worker reads the count again after the `push` delivery, as
  [A Push](#a-push) tells. In the poll mode and in the local mode, the next pass of the poll that reads the branch
  reads it again.

When the store cannot read the newest commits behind, a commit of the list or the pull requests, the page shows a
message and answers 500, and the log names the repository and the cause:

```
level=ERROR msg="the board cannot read the newest commits behind of a repository" repository=octo-org/payments error="the server cannot read the commits behind of the deployment 1803 of the repository 718302541: database is locked"
```

The store keeps the list of a deployment that is no longer live until the trim of the deployments removes it, as
[The Store](#the-store) tells.

### The Comparison of Two Rows

Above the table, a form with the two lists "First row" and "Second row" and the button "Compare" lets a viewer choose
two rows, for example `staging` and `production`. Each list names each row with a live commit by the name that the
page shows for it. The page shows the form when it has two rows or more with a live commit. The form sends the query
values `first` and `second` to the environments page with a GET, for example
`/repositories/octo-org/payments/environments?first=staging&second=production`, and its lists choose the rows that the
address names. When a list of the commits behind or a deploy history is open, the form also sends its query value
`behind` or `history`, so the list or the history stays open. The form stands outside the parts that an update changes, so an update does not reset a choice that a
viewer has not sent yet.

That page shows the comparison of the live commits of the two rows in the part of the environments, below the table,
the deploy history and the list of the commits behind. A heading names the two rows and a count, for example "staging
has 3 commits that production does not have", and the link "Close the comparison" goes to the page with no comparison,
which keeps an open list of the commits behind and an open deploy history. Below it, the page
lists the commits that the live commit of the first row has and the live commit of the second row does not have,
newest first. When the live commit of the second row has commits that the live commit of the first row does not have,
a second heading lists them too, for example "production has 1 commit that staging does not have":

- Two live commits that diverged show both lists.
- When the live commit of the first row holds the live commit of the second row, the page shows no second heading.
- When the live commit of the second row holds the live commit of the first row, the first heading says so, for
  example "staging has no commit that production does not have", and the second heading lists the commits.

Each list shows its commits as [The List of the Commits Behind](#the-list-of-the-commits-behind) tells: the short SHA,
which links to the page of the commit on the board when the store holds the commit and to the commit on GitHub when it
does not, the subject, the author and the pull request that merged the commit. A list of more than 100 commits shows
the 100 newest, the sentence "The list shows the 100 newest of the N commits behind.", and the link "See the comparison
on GitHub". The link goes to the compare on github.com, or on the host of the local mode: the compare of the live
commit of the second row with the live commit of the first row for the first list, for example
`https://github.com/octo-org/payments/compare/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d...3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b`,
and the other way round for the second list.

The board compares only the live commits of two rows. It compares no newer deploy, no commit of the commits page and no
branch. The address that the updates fetch keeps `first` and `second`, so the comparison stays open. A deploy that
changes the live commit of either row gives the page a new pair of live commits, and the next update shows the
comparison of that pair with no reload, as for the rows. A push changes no comparison, because a comparison names two
commits and no branch.

#### The Reads of a Comparison

A page of the board waits for a read of the data of a repository from GitHub in two cases: a comparison, and a find of
the form, as [The Reads of a Find](#the-reads-of-a-find) tells. With a GitHub App, a page also waits for the list of the
repositories of its viewer when the board read that list more than 10 minutes before, as
[The Repositories on the Board](#the-repositories-on-the-board) tells. Each list is one compare
of the two live
commits, `GET /repos/{owner}/{repo}/compare/{base}...{head}` with no page size: the first list is the compare of the
live commit of the second row with the live commit of the first row, and the second list is the compare the other way
round. The board makes the two reads at the same time, with the installation token of the repository, or with the token
of `gh` in the local mode.

Two live commits are two fixed commits, so their comparison never changes. The board keeps in memory what GitHub gave
for each compare of a repository, at most 200 compares for the whole board: the two compares of each of 100 pairs of
live commits.

- A second page of a pair, also of another viewer, and each update of a page of it, read nothing from GitHub.
- A new compare beyond the 200 compares drops the compare that the board kept first, so a new pair drops the pair that
  the board kept first, and the next page of a dropped pair reads it again. When one compare of a pair failed and a
  later page read it again, or when two pages of two pairs read at the same time, the two compares of one pair are not
  next to each other, and the board can drop one compare of a pair and keep the other.
- The board keeps no read that failed, so the next page of the pair reads it again.
- The store keeps no comparison, so after a stop the board reads each pair again.
- Two pages that read a pair that the board does not hold at the same time each read it from GitHub.

Before a read that it does not hold, the board reads the rate limit of the token, which GitHub counts against no
limit. When one half of the calls of the limit or more is used, the board reads no compare, and the page shows "A rate
limit stops the reads of the board from GitHub for this comparison until 2026-12-02 15:00 UTC.", with the time of the
reset in the time zone of the viewer, and in UTC in a browser that runs no script. The board counts each compare that
it sent and that GitHub did not answer yet as a call that the limit of its installation, or of the token of `gh` in
the local mode, already lost, so pages of new pairs at the same time also stop at one half. The same count holds the
calls of the finds of the form, as [The Reads of a Find](#the-reads-of-a-find) tells, so comparisons and finds at the
same time stop at one half together. For example, from 2,502
calls left of a limit of 5,000, pages that read the rate limit before any of their compares ends send 2 compares. A read
of the rate limit that GitHub answers after it counted the compare of another page, but before that compare ends on
the board, gives one more compare, so the stop can let a few compares through below one half while many pages ask at
the same time. This stop holds with a GitHub App, so the calls that viewers can cause leave one half of the
limit of the installation to the jobs of the board, and in the local mode, where it leaves one half of the limit of the
token to the other `gh` commands, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells. A GitHub
Enterprise Server with no rate limit answers the read of the rate limit with 404, and the board then reads the compare.

The read of the rate limit and the compare of one list share a timeout of 10 seconds, below the 20 seconds that a stop of
the board gives the pages in progress. The two lists read at the same time, so a page waits at most 10 seconds for its
comparison. A read whose page the viewer leaves goes on until GitHub answers or the timeout ends it, so the board keeps
the answer for the next page of the pair.

The reads of a comparison do not count in the note of failed reads: a read that fails does not show the note, a read
that succeeds does not end it, and neither moves the time of the data that the note gives. A read of a comparison that
fails marks no repository to backfill.

#### The Messages of a Comparison

In place of the comparison, an address that the board cannot compare shows a message with the link "Close the
comparison", and reads nothing from GitHub:

| The address | The message |
| --- | --- |
| Names one row twice, or only one row | `Choose two rows to compare.` |
| Names two rows that run the same live commit | `staging and qa run the same live commit 3f2a1c9.` |
| Names a row with no live commit, or a name that no row has | `uat has no live commit.`, or `uat and Production have no live commit.` for two such rows |

A read from GitHub can also end in a message in place of the comparison:

| The read | The message |
| --- | --- |
| Both compares give no commit | `GitHub finds no common ancestor of the live commits of staging and production.` GitHub answers a compare of two commits with no common ancestor, and a compare of a commit that it does not know, with 404. |
| A refusal for the rate limit, from GitHub or from the stop at one half | `A rate limit stops the reads of the board from GitHub for this comparison until 2026-12-02 15:00 UTC.` |
| GitHub gives no answer within 10 seconds | `The board cannot read the comparison of staging and production from GitHub: GitHub gave no answer within 10s.` |
| Any other refusal of GitHub, of either compare | `The board cannot read the comparison of staging and production from GitHub:` and the cause, for example `github.com answered 502: Bad Gateway.` |

These pages answer 200 with their rows. When the store cannot read a commit of a list or the pull requests, the page
shows a message and answers 500, and the log names the repository and the cause:

```
level=ERROR msg="the board cannot read the commits of a comparison" repository=octo-org/payments error="the server cannot read the pull requests of the repository 718302541: database is locked"
```

## Webhooks

GitHub sends the webhooks of the App to `POST /webhooks` at the public address. This address needs no sign-in. A board
in the local mode has no App and no receiver of webhooks, and answers 404 to `/webhooks`. The
server keeps each delivery of a webhook in the store, and a worker in the server then works the deliveries, one at a
time.

### The Signature

GitHub signs each delivery with the webhook secret of the App, and sends the signature in the header
`X-Hub-Signature-256`. The server keeps a delivery only when that header holds the SHA-256 signature of the body
with the webhook secret. These requests get 401, and the store keeps nothing:

- A request with no `X-Hub-Signature-256`, or with only the SHA-1 signature in `X-Hub-Signature`.
- A request with the signature of another secret, or of another body.
- Each request before the setup ends, because the server has no webhook secret then.
- Each request to a board whose App has no webhook secret, for example after a setup in the poll mode.

The server keeps a signed delivery in both modes. In the poll mode, a delivery can still come in, for example one that
GitHub sent before the webhook of the App was turned off, and the worker works it as with webhooks.

GitHub sends a `ping` when it creates the App. When the ping comes in before the setup ends, the server refuses it,
and GitHub shows it as a failed delivery. A ping changes nothing, so the board loses nothing.

The other answers are:

| Answer | When |
| --- | --- |
| 202 | The store keeps the delivery. A delivery whose ID, the value of `X-GitHub-Delivery`, the store holds already gets 202 too, and the store keeps it one time. |
| 400 | A signed request has no `X-GitHub-Delivery` or no `X-GitHub-Event`. |
| 413 | The payload is above 25 MB, the most that GitHub sends. |
| 500 | The store cannot keep the delivery. GitHub shows a failed delivery, and with webhooks the server asks GitHub to send it again. |

GitHub does not send a failed delivery again by itself, so a board with webhooks asks it to. These passes run only
with webhooks: a board in the poll mode does not start them, and asks GitHub for no try. With webhooks, at start and
then every 10 minutes, a pass of the server reads the tries of GitHub to send the deliveries of the App. **Recent Deliveries** on
GitHub shows the same tries. A pass before the end of the setup does nothing. A try failed when it got no answer, for
example after a timeout, or an answer of 500 or above. A pass asks GitHub to send again each delivery that has a
failed try and that the store does not hold:

- After a start, the first pass that reads the tries reads those of the last 3 days. GitHub keeps no older try.
  Each later pass reads back to one minute before the start of the pass before it. A pass that ends on an error
  does not move that time, so the next pass reads the same tries again. A pass that leaves deliveries for the next
  pass moves that time to the failed try of the oldest delivery that it left.
- A pass asks for each delivery one time, also when the delivery has more than one failed try.
- A pass asks for at most 100 deliveries, the oldest first. The next pass asks for the others.
- A delivery that the store holds is not asked for again, for example when a later try delivered it.
- A delivery whose every try got an answer below 500, for example 400, 401 or 413, is not asked for again,
  because the server refused it on purpose.

GitHub then sends the delivery to `/webhooks` again, with the same delivery ID, and the worker works it as any
delivery. So the change of a failed delivery shows on the board within 15 minutes. When a pass asks for one or more
deliveries, the log tells the number:

```
level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=3
```

When GitHub cannot send one delivery again, and answers 400 or 404, the log names the delivery and the cause, and
the pass asks for the next delivery:

```
level=WARN msg="GitHub cannot send a failed delivery again" delivery=7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55 error="GitHub cannot send the delivery again: github.com answered 404: Not Found"
```

When GitHub refuses the read of the tries or another ask, for example with a rate limit, 401, 422 or an answer of 500
or above, or the server cannot reach GitHub, the pass ends. GitHub answers 422 also when it limits the asks. The log
tells the cause and the number of deliveries that the pass asked for before the end, and the next pass tries again:

```
level=WARN msg="the server cannot ask GitHub to send failed deliveries again, and tries again within 10 minutes" deliveries=0 error="github.com answered 500: Server Error"
```

When the store cannot check which deliveries it holds, the log tells the error, and the next pass tries again.

The server reads the tries and asks for a delivery with a token that the private key of the App signs. It sends
that token only to `https://api.github.com`.

These deliveries do not come again: a delivery that GitHub did not try to send, for example during an incident of
GitHub, and a delivery older than 3 days. To send a delivery of the last 3 days again by hand, for example when
GitHub refuses the passes, open the settings of the App on GitHub, then **Advanced**, then **Recent Deliveries**,
and click **Redeliver** on the delivery.

After the setup, the log names the delivery ID of each request that the server refuses. No log line holds the
webhook secret or the payload of a delivery.

### The Work of a Delivery

The worker works the deliveries in the order received. It works a delivery within a few seconds after the store
keeps it. When the store gives an error, the worker logs it and tries the delivery again: first after 1 second, then
after twice the time of the last wait, up to 1 minute, until the store works again. After the worker works a delivery,
the first wait after the next error is 1 second again. A delivery that comes in during a wait ends the wait, and the
worker tries at once. These deliveries change the repositories that the store keeps for each installation of the App:

| Event | Action | Change |
| --- | --- | --- |
| `installation` | `created` | Keeps the installation, with its account, and each of its repositories, with its ID and its full name. |
| `installation` | `deleted` | Removes the installation and its repositories. |
| `installation_repositories` | `added` | Keeps the repositories that the delivery adds. The other repositories of the installation stay. |
| `installation_repositories` | `removed` | Removes the repositories that the delivery removes. The other repositories stay. |

These deliveries change the runs and the jobs of the commits that the store holds:

| Event | Change |
| --- | --- |
| `workflow_run` | Keeps the run at the newer state, with its ID, attempt, run name, workflow name and path, event, head branch, actor, status, conclusion, address and times. A completed run ends at the time when GitHub last updated it. A run that the store did not hold gets its jobs and its workflow file from GitHub, as [A New Run](#a-new-run) tells. |
| `workflow_job` | Keeps the job at the newer state in its run, with its ID, name, status, conclusion and times, and with the failed step and the count of steps of a completed job. A job that the store did not hold comes after the jobs of its run that the store holds. A job that starts or ends a wait for approval reads the approvals of its run, and a job that completes in the state failure reads its error annotations, as the text under this table tells. |

A `push` delivery changes the commits of the default branch, the commits of a backfilled branch and the commits behind
of the live deployments:

| Event | Change |
| --- | --- |
| `push` | A push to the default branch of a repository that the store holds keeps each commit of the push as a commit of the default branch, with its author, its time and its parents. When the store did not hold the newest commit of the push, the worker reads its runs, with their jobs and workflow files, as [A Push](#a-push) tells. A push to a backfilled branch that does not wait for its backfill keeps each commit of the push as a commit of that branch in the same way. A push to any branch, also the default branch, reads again the commits behind of each live deployment of that branch, as [A Push](#a-push) tells. |

A `pull_request` delivery with the action `opened`, `reopened`, `synchronize`, `edited` or `closed` changes the pull
requests of a repository that the store holds. The state of the pull request in the delivery decides the change:

| State | Change |
| --- | --- |
| Open | Keeps the open pull request with its number, title, address and head commit. When the store did not hold the head commit, the worker reads it and its runs, as [A Pull Request](#a-pull-request) tells. A new head commit replaces the old one, and the old one leaves the store with its runs, unless the store needs it for another reason, as [A Pull Request](#a-pull-request) tells. |
| Closed, merged | Keeps the pull request as merged, with its title, address and merge commit, and no head commit. Its head commit stays with its runs. |
| Closed, with no merge | Removes the pull request, and its head commit with its runs, unless the store needs the commit for another reason, as [A Pull Request](#a-pull-request) tells. |

So an `edited` delivery of a merged pull request keeps the new title of the pull request as merged, and an `edited`
delivery of a pull request closed with no merge removes it.

A `deployment_status` delivery changes the deployments of a repository that the store holds:

| Event | Change |
| --- | --- |
| `deployment_status` | Keeps the deployment with the status of the delivery and the job that the status names, also a deployment that the store did not hold. When a deployment of the repository has its deploy job to read, the worker reads that job, its run and its workflow file. Then, when a live deployment has commits behind that the board did not read, for example the deployment that this status made live, the worker reads its commit, its runs and its commits behind, as [A Deployment Status](#a-deployment-status) tells. |

GitHub sends the deliveries of a run and of its jobs in no fixed order, and can send one delivery twice. The store keeps
each run and each job at the newer state, so deliveries that come in any order end at the newest state:

- A run of a higher attempt replaces the run that the store holds, and the jobs of the earlier attempt leave the store.
  A run of a lower attempt changes nothing.
- In one attempt, a run that started does not replace a completed run, and a queued run replaces neither. A run has
  started when its status is `in_progress`, or when its status is `waiting` after a job of it started. A state of the
  same rank replaces the state that the store holds.
- A job follows the same order: completed over in progress, and in progress over queued or waiting.
- A newer state of a run keeps the jobs and the workflow file of the run that the store holds.
- The backfill keeps each run and each job by the same rule. So a backfill that read a run on GitHub before a webhook
  changed it does not put back the older state, and the jobs that the store holds stay.

A `workflow_run` delivery keeps the branch of its run for [The Branch Selector](#the-branch-selector), before the
checks of the commit and of the days to keep runs. A run of the event `push` or `workflow_dispatch` keeps the branch that
it names as its head branch, with the time that GitHub created the run. A run of another event keeps no branch, and
neither does a run that GitHub created more than 30 days before the keep. The keep of the branch sends no update,
and it keeps nothing for a repository that the store does not hold.

A `workflow_run` delivery of a commit that the store does not hold keeps only the branch of its run: a commit comes into
the store only from the backfill, from the backfill of a branch, from a push to the default branch or to a backfilled
branch, as the head commit
of a pull request, as the commit of a live deployment, from the worker with webhooks and from the poll in the poll
mode and the local mode, as [A Deployment Status](#a-deployment-status) tells, and as the commit of the deployment that
was live before a live deployment, from the backfill, as [The Backfill](#the-backfill) tells, and as an opened commit,
from a find of the form, as [The Form That Opens a Commit](#the-form-that-opens-a-commit) tells. So the first push to a
new release branch puts that branch in the selector, and keeps no commit and no run. After a find keeps an opened
commit, a delivery of a run of that commit keeps the run, as for any commit that the store holds. The delivery of a run
that GitHub
created before the days to keep runs keeps no run either. It keeps the branch of the run only when GitHub created the
run in the 30 days before the keep, so only when the days to keep runs are fewer than 30. A `workflow_job` delivery of
a run, or of an attempt of a run, that the store does not hold changes nothing. A reload of the page of a commit shows
each new run and job, and the state of each, within a few seconds after GitHub sends the webhook.

A job that waits for the approval of an environment has the status `waiting`. The keep of a job reads the approvals
of its run from GitHub, as [The Store](#the-store) keeps them: the environments that the run waits for, each with the
people and the teams that can approve the deploy, and the reviews of the run, each with whether the reviewer approved
or rejected the deploy, the login of the reviewer, the comment and the time. The store decides from what it holds for
the attempt of the run after the keep:

- A job of the attempt has the status `waiting`, and the store holds no pending environment for the attempt: the
  board reads the approvals. So the first job that starts to wait reads them, and a job that waits when GitHub listed
  no pending environment at the read before reads them again.
- The store holds a pending environment for the attempt, and no job of it has the status `waiting`: a wait ended, and
  the board reads the review. A read that GitHub refused at the end of a wait, or a job that the backfill moved out of
  `waiting`, is read at the next keep of a job of the attempt.
- The keep moves a job out of `waiting` while the store holds a pending environment for the attempt, or holds no
  review from after the time that GitHub created the job, for example for a job that the backfill kept while it waits,
  or after a read that GitHub refused at the start of the wait: the board reads them.

A second job of the attempt that starts to wait while the store holds a pending environment reads nothing, and so
does a delivery that repeats the status `waiting`. So a job that starts to wait for a second environment while
another environment of the attempt is pending shows its approval only after a later read, for example at the end of
the other wait. A delivery whose state the store refuses by the rule of the newer
state reads nothing. A read costs 2 calls, for the pending list and the reviews, and 2 more for each reviewed
environment, at most 10: the newest deployment of the environment on the commit of the run, and its statuses, which
give the time of the review. The read has no stop at a share of the rate limit. After the keep of the approvals, the
server sends one more update to each open page of the repository. The poll keeps each job as for a `workflow_job`
delivery, so it reads the approvals in the same way.

When GitHub refuses the read of the approvals, or does not answer within 10 seconds, the worker keeps the job as the
delivery gives it, and counts the delivery as worked. It marks no backfill, because the backfill reads no approval. The
log names the repository, the run and the cause:

```
level=WARN msg="the board cannot read the approvals of a run from GitHub, and keeps the run and its jobs as it read them" repository=octo-org/payments run=30433642 error="github.com answered 500: Server Error"
```

The error annotations of a job are the annotations of the level `failure` that its steps wrote, for example with the
command `::error::`. The keep of a job reads them from GitHub when the store tells it to, as [The Store](#the-store)
keeps them: the job is in the state failure, the store holds no error annotations of it, and the store holds the error
annotations of fewer than 20 jobs of the attempt of its run. So a job that succeeded, was skipped or cancelled, or has
not completed reads nothing, a delivery that repeats a failed job whose error annotations the store holds reads
nothing, and the 21st failed job of an attempt reads nothing. The read is of the check run of the job, whose ID is the
ID of the job, and costs 1 call: `GET /repos/{owner}/{repo}/check-runs/{job ID}/annotations?per_page=100`. The board
keeps the first 10 error annotations in the order of GitHub, each with its message and, when it names a file, its path,
its line and its address on GitHub at that line, and the count of the other error annotations of the answer. An
annotation whose path is `.github` names no file. The board cuts each message and each path to its first 1,000
characters. It reads one page of 100 annotations, so a job with more than 100 annotations counts only the error
annotations of that page. It keeps no annotation of the level `notice` or `warning`, and no title or raw details of an
annotation. The read has no stop at a share of the rate limit. After the keep of the error annotations, the server
sends one more update to each open page of the repository. The poll keeps each job as for a `workflow_job` delivery,
so it reads the error annotations in the same way. The backfill reads no error annotation, so a failed job that the
backfill keeps has none until a later keep of the job or of its run by the worker or the poll.

When GitHub refuses the read of the error annotations, or does not answer within 10 seconds, the worker keeps the job
as the delivery gives it, and counts the delivery as worked. It marks no backfill, because the backfill reads no error
annotation. A later keep of the job reads again. An App with no Checks permission gets 403 for each private repository,
as [The App](#the-app) tells. The log names the repository, the run, the job and the cause:

```
level=WARN msg="the board cannot read the error annotations of a job from GitHub, and keeps the job as it read it" repository=octo-org/payments run=30433642 job=86200950 error="github.com answered 403: Resource not accessible by integration"
```

A delivery of another event, for example `ping`, changes nothing, and so does another action of
an installation delivery, for example `suspend`, or of a `pull_request` delivery, for example `labeled`, `assigned`,
`review_requested` or `ready_for_review`. The worker counts the delivery as worked. A
delivery that the worker cannot read counts as worked too, and the log names its delivery ID.

The log names each installation that changes, its account, and the number of repositories that it added and
removed:

```
level=INFO msg="an installation of the App changed" installation=52817394 account=octo-org added=2 removed=0
```

The store keeps a repository by its ID, with the name of the delivery that added it. With webhooks, a repository that
changes its name on GitHub keeps its old name in the store. In the poll mode, the store takes the new name at the next
read of the installations, as [A Repository That Is Not in the Store](#a-repository-that-is-not-in-the-store) tells.

### A New Run

When the worker keeps a run of a commit that the store holds, and the store does not hold the run, or holds an earlier
attempt of it, the worker reads from GitHub:

- The jobs of the last attempt of the run, from every page of the answer. So a `workflow_job` delivery of a new attempt
  that comes before the `workflow_run` delivery of that attempt does not get lost.
- The workflow file of the path of the run at its commit, when the store holds no file of that path for a run of the
  commit. A run whose path has a file in the store shares that file, and the worker reads no file.

So the graph places the jobs of the run by their `needs`, and shows a `workflow_run` run under its upstream run, as
[The Graph](#the-graph) tells. A later delivery of the same attempt of a run reads nothing from GitHub: the jobs of the
run then change with the `workflow_job` deliveries. A new run or a new attempt costs 1 call for its jobs, 1 more for
each 100 jobs after the first 100, and 1 call for its workflow file when the worker reads it.

After each keep of a run, the worker asks the store whether the attempt of the run must read its approvals, by the
first two rules of [The Work of a Delivery](#the-work-of-a-delivery). So a new run or attempt whose jobs hold a job in
the status `waiting` reads them in the same keep, at a cost of 2 calls and 2 more for each reviewed environment, at
most 10, and a try of the delivery again after an error of the store, or after a stop of the server, reads them too.
A refused read of the approvals keeps the run with its jobs, marks no backfill, and gives the log line that
[The Work of a Delivery](#the-work-of-a-delivery) shows.

After each keep of a run, the worker then asks the store for the failed jobs of the attempt whose error annotations it
does not hold, at most as many as bring the jobs of the attempt with error annotations to 20, and reads the error
annotations of each, in the order of the jobs, at a cost of 1 call for each job. So a new run or attempt whose jobs
hold failed jobs reads them in the same keep. A later keep of the run, and a try of the delivery again after an error
of the store or after a stop of the server, reads again each failed job whose error annotations the store does not
hold. The first read that GitHub refuses ends the reads of that keep, keeps the run with its jobs, marks no backfill,
and gives the log line that [The Work of a Delivery](#the-work-of-a-delivery) shows.

The worker reads through an installation token of the App, as the backfill does, and keeps one client for each
repository. So the deliveries of a repository ask GitHub for one installation token for each hour, not one for each
delivery. Each request to GitHub has a timeout of 10 seconds. The worker works one delivery at a time, so the
deliveries after it wait for its reads. A stop of the server ends a read in progress, and the worker works the delivery
again after the next start.

When GitHub refuses a read, or does not answer within 10 seconds, the worker keeps the run as the delivery gives it,
with no jobs, and counts the delivery as worked. It marks the repository to backfill, so the backfill reads the
repository again at once, or within the hour. A mark that comes during a backfill of the repository makes the backfill
read the repository again after that backfill ends. A read with no answer, or with an answer of 500 or above, also
shows the note of failed reads on each page, as [The Note of Failed Reads](#the-note-of-failed-reads) tells, and so does
a read of the worker for a push, a pull request or a deployment status. The log names the repository, the delivery ID
and the cause:

```
level=WARN msg="the worker cannot read the jobs or the workflow file of a run from GitHub, keeps the run as the delivery gives it, and marks the repository to backfill" repository=octo-org/payments delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

### A Push

When a `push` delivery is to the default branch of a repository that the store holds, or to a backfilled branch that
does not wait for its backfill, the worker reads from GitHub:

- The commits of the push: the compare of the commit before the push and the commit after it, with the parents of each
  commit. The worker asks for no page size, so GitHub lists the newest 250 commits of a larger push. A push that
  creates the branch has no commit before it, and GitHub cannot compare two commits with no common ancestor: for these
  pushes, the worker reads the commit after the push alone.
- The runs of the newest commit of the push, the commit after it, with the jobs of the last attempt of each run and the
  workflow file of each path of the runs, as the backfill reads them for a commit. The worker reads them only when the
  store did not hold the newest commit, so a run whose webhooks came before the push is not lost. It keeps no run that
  GitHub created before the days to keep runs. GitHub runs the workflows of a push on its newest commit, so the worker
  reads no runs of the older commits.

The store then keeps each commit of the push as a commit of the default branch, and the runs of the newest commit with
it, in one write: an error of the store or a stop of the server keeps no commit of the push, and the worker works the
delivery again. A newest commit that the store held already, for example as the head commit of a pull request, becomes a commit of
the default branch and keeps its runs, and the worker reads no runs. The later `workflow_run` and `workflow_job`
deliveries of the newest commit change its runs. A reload of the page of the repository shows the push at the top of the
list, selected. When its newest commit has a run of an event other than `pull_request` and `pull_request_target`, the
row shows "+N in push" for its older commits. Before GitHub creates the runs, each commit of the push is a push of its
own, as [The Pushes](#the-pushes) tells. A push whose compare lists no commit, for example a force push back to an older
commit, keeps no commit.

A push to a backfilled branch keeps each commit of the push as a commit of that branch in the same way, with the runs
of the newest commit, in one write. The store checks in that write that the branch is backfilled and does not wait for
its backfill, so a branch that gets a mark to backfill during the reads keeps no commit of the push: the backfill that
the mark starts reads the branch after the push. A commit that the
store held keeps its flag of the default branch, and a new commit is not a commit of the default branch. Then the
server sends an update to each open page of the repository, so the page of the branch shows the push with no reload.
A push to the default branch keeps its commits as commits of the default branch only, also when the default branch
was a backfilled branch.

These pushes keep no commit. They read from GitHub only the commits behind of the live deployments of their branch,
as the text below tells:

- A push to a branch that the board did not backfill. The first selection of the branch reads its commits, as
  [The Branch Selector](#the-branch-selector) tells.
- A push to a branch while it waits for its first backfill or for its backfill again. The worker gives the mark of the
  branch a new time, so a backfill that read the newest commit of the branch before the push reads the branch again
  after it ends. A push to a branch with no mark starts no backfill.
- A push that deletes a branch, also a backfilled branch. The list of the branch keeps the commits that the store
  holds.

These pushes change nothing, read nothing from GitHub, and count as worked:

- A push of a tag, also a tag with the name of the default branch.
- A push to a repository that the store does not hold.

The worker reads with the client of the repository and the timeout of 10 seconds for each request, as for
[A New Run](#a-new-run). When GitHub refuses a read, or does not answer within 10 seconds, the push keeps no commit,
and the worker counts the delivery as worked. It marks the repository to backfill, as for a new run, so the backfill
reads the last 50 commits of the repository again. The log names the repository, the delivery ID and the cause:

```
level=WARN msg="the worker cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill" repository=octo-org/payments delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

For a push to a backfilled branch, the worker marks the branch, not the repository, to backfill, so the backfill of the
branch reads its last 50 commits again, as [The Backfill of a Branch](#the-backfill-of-a-branch) tells. A mark that
comes while the backfill of that branch runs makes the backfiller backfill it again after that backfill. An error of
the store at the keep or at the mark makes the worker try the delivery again. The log names the repository, the
branch, the delivery ID and the cause:

```
level=WARN msg="the worker cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill" repository=octo-org/payments branch=release/1.2 delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

After a push to any branch, also a push that creates or deletes the branch, the worker reads again the commits behind of
each live deployment of that branch. A push to the default branch or to a backfilled branch first keeps its commits, as
the text above tells. For each live deployment whose ref is the branch, the worker reads the compare of its commit with
the branch, as the backfill does, once for each commit, so the rows of matrix values that deploy one commit cost one
compare. The same compare gives the count and the newest commits behind, as [The Backfill](#the-backfill) tells. The
store keeps the new count of each live deployment with its newest commits behind. Then the server sends an update to
each open page of the repository. So with webhooks, the count and the list of the commits behind on
[The Environments Page](#the-environments-page) follow each push to the branch. After a push that deletes the branch,
GitHub answers the compare with 404, and the row shows "Not on the branch".

The worker reads no count for these deployments:

- A deployment that is not live, for example a newer deployment in progress.
- A live deployment of another branch, also of a ref that is not a branch.
- A live deployment whose commits behind the board did not read yet. The read of its live commit reads them, at the
  next deployment status or backfill, as [A Deployment Status](#a-deployment-status) tells.

A push to a branch with no such live deployment reads nothing from GitHub for the count. The worker reads at most 50
live deployments of the branch, the newest first, and the log names the number that it left out:

```
level=WARN msg="the board reads again the commits behind of only some live deployments of a branch: the newest first" repository=octo-org/payments branch=main read=50 left_out=3
```

When GitHub refuses the compare of a live deployment, or does not answer within 10 seconds, that live deployment and
those after it keep their counts and their newest commits behind from before the push. The worker counts the delivery as
worked and marks the repository to backfill, as for a new run. The backfill reads no count of a live deployment that has
one, so the old count stays until the next push to the branch. The log names the repository, the branch, the delivery ID
and the cause:

```
level=WARN msg="the worker cannot read the commits behind of a live deployment of the branch of a push from GitHub, keeps the commits behind before the push, and marks the repository to backfill" repository=octo-org/payments branch=release/1.2 delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

### A Pull Request

When a `pull_request` delivery tells that an open pull request of a repository that the store holds opens, opens again,
or gets a new head commit or a new title, the store keeps the open pull request with its head commit. When the store did
not hold the head commit, the worker reads from GitHub:

- The head commit.
- The runs of the head commit, with the jobs of the last attempt of each run and the workflow file of each path of the
  runs, as the backfill reads them for the head commit of an open pull request. It keeps no run that GitHub created
  before the days to keep runs.

A head commit that the store held, for example a commit of the default branch or the head commit of another open pull
request, is not read again and keeps its runs. So an `edited` delivery of a pull request that the store holds keeps the
new title and reads nothing from GitHub. The later `workflow_run` and `workflow_job` deliveries of the head commit
change its runs. A reload of the page of the repository lists the pull request with its head commit and the icons of its
runs.

A delivery of a closed pull request reads nothing from GitHub. A merged pull request stays in the store as merged, with
its merge commit: the page no longer lists it, and the header of its merge commit names it, as [The Header](#the-header)
tells. GitHub does not open a merged pull request again, so a later delivery that gives it as open, for example a
delivery that GitHub sends again after a failure, changes nothing. A pull request closed with no merge leaves the store.
A `closed` delivery of a pull request that the store does not hold keeps a merged one as merged, and changes nothing for
one closed with no merge.

The head commit of a merged pull request stays in the store with its runs, because the push of the merge can bring that
commit to the default branch, and GitHub can send the `closed` delivery before the `push` delivery. When no push brings
it, for example after a squash merge, the commit stays until the next backfill of the repository, which comes only after
a mark to backfill, as [The Backfill](#the-backfill) tells. No list of the board shows it, and its runs leave after the
days to keep runs, as [Old Runs and Deliveries](#old-runs-and-deliveries) tells. The old head commit of a pull request
with a new head commit, and the head commit of a pull request closed with no merge, leave the store with their runs and
jobs. A head commit that is a commit of the default branch, the head commit of another open pull request, or the commit
of a deployment of the store, stays with its runs. A commit that a deployment names stays also after its pull request
closes, and the deletion of old runs keeps its runs, as [The Store](#the-store) tells.

A later delivery that gives a pull request closed with no merge as open, for example a `synchronize` delivery that
GitHub sends again after the `closed` delivery, keeps the pull request open, because the store keeps no record of the
close. The next delivery or backfill of the pull request corrects it, and in the poll mode and in the local mode so does
the next pass of the poll whose open pull requests leave it out.

A delivery of a repository that the store does not hold changes nothing, reads nothing from GitHub, and counts as
worked.

The worker reads with the client of the repository and the timeout of 10 seconds for each request, as for
[A New Run](#a-new-run). When GitHub refuses a read, or does not answer within 10 seconds, the store does not keep the
pull request, and the worker counts the delivery as worked. It marks the repository to backfill, as for a push. The log
names the repository, the delivery ID and the cause:

```
level=WARN msg="the worker cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill" repository=octo-org/payments delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

A backfill reads the open pull requests and then keeps them one at a time, and the worker works the deliveries during
the backfill. So the backfill does not write a pull request that a delivery changed after the backfill read the open
pull requests, and does not delete it: the change of the delivery stays, also when the delivery opened the pull request
or closed it. The backfill writes a pull request that a delivery changed before that read, because the read is newer.

### A Deployment Status

GitHub sends a `deployment_status` delivery for each new status of a deployment, for example when a job of GitHub
Actions that names an environment starts, waits or ends. The delivery holds the deployment and its new status. When the
store holds the repository of the delivery, the store keeps the deployment with that status, also a deployment that the
store did not hold. It keeps the ID, the environment, the SHA, the ref with no `refs/heads/` and the time of the
deployment, the state, the ID and the time of the status, and the job that the `log_url` or the `target_url` of the
status names, as [The Store](#the-store) tells.

GitHub sends the statuses of a deployment in no fixed order, and can send one delivery twice. The store takes a status
only when its ID is greater than the ID of the status that it holds, as [The Store](#the-store) tells. So an older
status, or one delivery that comes twice, leaves the newer status.

After the keep, the server sends an update to each open page of the repository, before any read of GitHub. So the
environments page shows the new status within a few seconds, as fast as a new job shows, as
[Updates With No Reload](#updates-with-no-reload) tells.

Then the worker reads the deploy job of each deployment of the repository whose deploy job is to read, for example the
deployment of this status, with the same reads as the backfill, as [The Backfill](#the-backfill) tells, and at most 50
deploy jobs, the newest first: the job, and, when the store holds no workflow file of its run, the run and the
workflow file at the head SHA of the run. A deployment whose job the store holds as a job of a run that it keeps with
its workflow file costs no read. The store keeps each deploy job.

After the deploy jobs, the worker takes the live deployments from the deployments that the store holds, as
[The Environments Page](#the-environments-page) tells. For each live deployment whose commits behind the board did not
read, for example the deployment that this status made live, the worker reads the same data as the backfill:

- The commit, when the store does not hold it. A commit that GitHub does not know, which it answers with 404 or 422, is
  not kept.
- Every run of its SHA, when the store holds no run of the commit, with the jobs of the last attempt of each run and the
  workflow file of each path. It also reads a run that GitHub created before the days to keep runs.
- The commits behind of its branch, with the newest commits behind, from one compare.

The store keeps them. After the reads of the deploy jobs and of the live commits, the server sends one more update to
each open page of the repository. So the new live commit opens in the commits view with its runs, and its row on the
environments page shows its subject, its commits behind and their list. The worker reads at most 50 such live
deployments, the newest first, and logs the line of [The Backfill](#the-backfill) when it leaves some out. A status that
makes no deployment live, for example `in_progress`, reads nothing from GitHub when the board read the deploy job of
each deployment and the commits behind of each live deployment.

A delivery of a repository that the store does not hold changes nothing, reads nothing from GitHub, sends no update,
and counts as worked.

The worker reads with the client of the repository and the timeout of 10 seconds for each request, as for
[A New Run](#a-new-run). A job, a run or a workflow file of a deploy job that GitHub answers with 404 leaves the deploy
job read with no file, as in the backfill. When GitHub refuses one of these reads, or does not answer within 10
seconds, the store keeps the deployment as the delivery gives it, and the worker counts the delivery as worked. A
refused read of a deploy job leaves that deploy job to read, and the worker reads no live commit after it. The worker
marks the repository to backfill, as for a new run, so the backfill reads the deploy job and the live commit again. The
log names the repository, the delivery ID and the cause:

```
level=WARN msg="the worker cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment as the delivery gives it, and marks the repository to backfill" repository=octo-org/payments delivery=72d3162e-cc78-11e3-81ab-4c9367dc0958 error="github.com answered 500: Server Error"
```

When the store gives an error, the worker tries the delivery again, as [The Work of a Delivery](#the-work-of-a-delivery)
tells.

### A Repository That Is Not in the Store

With webhooks, the repositories in the store come only from deliveries. The server does not ask GitHub for the
installations of the App or their repositories. When GitHub fails to deliver an `installation` or
`installation_repositories` webhook, for example while the server is stopped, the next pass of the server asks GitHub
to send it again: the pass at start, or a pass within 10 minutes while the server runs. [The Signature](#the-signature)
tells which deliveries a pass asks for.

A failed delivery older than 3 days does not come again, for example after a stop of more than 3 days, because
GitHub keeps no older try, and **Recent Deliveries** does not show it either. Then the store does not hold those
repositories. To bring them to the store, open the installation of the App on GitHub, remove the repositories from
it, and add them again. GitHub then sends a new `installation_repositories` delivery.

In the poll mode, no `installation` or `installation_repositories` webhook comes. After the setup ends, the server reads
the installations of the App and the repositories of each from the REST API, at start and then every minute, and the
store keeps the listed set:

- Each installation that GitHub lists is kept with its account, and each of its repositories with its ID, its owner and
  its name. A repository that the operator renames, or moves to another account on which the App is installed, keeps
  its commits, runs and pull requests.
- Each repository that GitHub no longer lists leaves the store, and so does each installation that GitHub no longer
  lists, with its repositories. A repository that leaves takes its commits, runs, jobs with their error annotations,
  approvals, workflow files, pull
  requests, deployments with their newest commits behind, branches, commits of branches, opened commits and backfill
  with it, as after an installation delivery.
- A suspended installation keeps the repositories that the store holds for it, because GitHub lists no repositories of
  a suspended installation.

So a repository joins the store within a minute after the operator installs the App on it, and leaves the store within
a minute after the operator removes it from the installation. The first read of a board that ran with webhooks before
keeps the repositories that GitHub still lists, with their commits, runs and pull requests, and removes only those that
GitHub no longer lists. A read that adds a repository starts its backfill at once, as [The Backfill](#the-backfill)
tells, so a reload of the page of the repository shows its commits after the backfill.

The log names each installation that gained or lost a repository, or left the store, with its account and the numbers
of repositories added and removed, in the line of an installation delivery. A read that only changes the account of an
installation, or only adds an installation with no repository, writes no line:

```
level=INFO msg="an installation of the App changed" installation=52817394 account=octo-org added=1 removed=0
```

A read that GitHub refuses, a read that gets no answer within 10 seconds, and an error of the store change nothing in
the store. The log tells the cause, and the next read, within a minute, tries again. A refusal for one installation
fails the whole read, so a read never removes the repositories of an installation that it could not read:

```
level=WARN msg="the server cannot read the installations of the App, and tries again within a minute" error="github.com answered 500: Server Error"
```

For an error of the store, the line is `the server cannot keep the installations of the App, and tries again within a
minute`, at level `ERROR`, with the error of the store.

A stop of the server ends a read in progress with no warning, and the next start reads the installations again.

## The Poll of the Repositories

In the poll mode and in the local mode, no webhook tells the server of a push, a pull request, a run, a job or a
deployment status. A pass of
the poll reads each repository of the store from GitHub: at start, and then after a wait that holds the polls of each
token within its rate limit, at least 15 seconds after the end of the pass before it, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells. A board with a GitHub App polls only after its setup
ends, and a board in the local mode polls from its start. A board with webhooks polls no repository.

A pass reads one repository at a time, with one request at a time. The jobs and the workflow files of the runs of a
commit are the exceptions: the pass reads up to 8 of them at the same time. A pass reads in this order:

| Read | Asks with | The poll then |
| --- | --- | --- |
| The SHA of the newest commit of the default branch | The SHA that the pass before read | Keeps the push from the newest commit of the default branch that the store holds to that SHA, as for a `push` delivery, when the two differ. See [A Push](#a-push). |
| The open pull requests, the 100 that GitHub updated last | The ETag of the answer before | Keeps each pull request of the answer, or of the answer before when GitHub answers 304, that the store does not hold at the same state, as for an `opened`, `synchronize` or `edited` delivery. See [A Pull Request](#a-pull-request). |
| The newest 100 runs of the repository | The ETag of the answer before | Keeps each run that changed since the answer before, as for a `workflow_run` delivery. See [The Work of a Delivery](#the-work-of-a-delivery) and [A New Run](#a-new-run). |
| The runs that GitHub lists as in progress, up to 100 | The ETag of the answer before | Keeps each run in the same way. So a run that someone runs again shows its new attempt when a pass reads it in progress, also when it is older than the newest 100 runs, which GitHub lists by the time that it created each run. A new attempt of such a run that waits for an approval, or that starts and ends between two passes, does not show. |
| The run alone, for each run that the store held as not completed at the start of the pass and that neither list holds | The ETag of the answer before | Keeps the run, as for a `workflow_run` delivery. |
| The jobs of the last attempt, for each run that the store held as not completed at the start of the pass | The ETag of the answer before | Keeps each job that the store does not hold at the same state, as for a `workflow_job` delivery. |
| The pull request alone, for each pull request that the store holds as open and that the last answer of the open pull requests left out | Nothing | Keeps a merged one as merged, with its merge commit. Removes one closed with no merge, and one that GitHub answers with 404, with its head commit, as for a `closed` delivery with no merge. Keeps one that is still open as open, and reads it alone no more until the next start. |
| The closed pull requests, the 100 that GitHub updated last | The ETag of the answer before | Keeps each merged one that the store does not hold as merged, with its merge commit. Removes each one closed with no merge that the store holds as open. |
| The SHA of the newest commit of each branch of a live deployment and of each backfilled branch, once for each branch: for each live deployment of the store whose commits behind the board read and whose ref is a branch, and for each backfilled branch that does not wait for its backfill | The SHA that the pass before read | When the SHA changed, reads again the commits behind of each live deployment of that branch, with their newest commits, in the one compare of each commit, and keeps the push from the newest commit of the branch that the store holds to that SHA, as for a `push` delivery to a backfilled branch. See [A Push](#a-push). |
| The newest status of each deployment that the store holds as not ended | The ETag of the answer before | Keeps a status that changed, as for a `deployment_status` delivery. See [A Deployment Status](#a-deployment-status). |
| The 100 newest deployments of the repository | The ETag of the answer before | Reads the newest status of each new deployment, with no ETag, and keeps the deployment with that status, also a deployment with no status, as for a `deployment_status` delivery. |

A run is not completed when its status is not `completed`. The poll keeps the new state of such a run only after it
kept the jobs of the run. So a run that ends between two passes shows its end and the end of each of its jobs, also when
it is no longer among the newest 100 runs, and a run whose jobs the poll cannot read stays not completed until a pass
reads them.

A pass keeps the branch of each run that it keeps, as for a `workflow_run` delivery. A run of a commit that the store
does not hold keeps only its branch. So a new branch shows in the selector at the next load of the page after the pass that keeps its run. A
pass keeps no run that did not change since the answer before, so it does not keep the branch of that run again. GitHub lists
a re-run of an old run at the place of its first attempt, so a re-run that is not among the newest 100 runs and that no
pass reads in progress keeps no branch, as it keeps no run.

The reads of the deployments and of the branches follow these rules:

- A deployment has not ended when it has no status, or when its status is `queued`, `pending`, `waiting` or
  `in_progress`. The poll reads no status of a deployment with the status `success`, `failure`, `error` or `inactive`.
  So a later status of such a deployment does not show in the poll mode and in the local mode, for example the status
  `inactive` that a live deployment gets when someone removes its preview environment: the row keeps that live commit,
  where with webhooks it shows "No successful deploy found". A status with the same ID as the status that the store
  holds keeps nothing and sends no update.
- A listed deployment is new when its ID is greater than the ID of each deployment that the store holds for its
  environment. The names of environments match with no regard to case, as on
  [The Environments Page](#the-environments-page). For an environment of which the store holds no deployment, the 10
  newest listed deployments of that environment are new. So the poll does not read again an older deployment that the
  store does not hold, for example one that the trim of the store removed.
- The poll reads the newest status of each new deployment of one answer before it keeps any of them, so a refused read
  keeps none of the answer, and the next pass reads them again. Then it keeps each of them, oldest first, so a store
  error or a stop during the keeps leaves the newer ones new for the next pass. It keeps also a deployment that is
  older than a newer one of the same environment with the status `success`, because the poll does not know the matrix
  values of a deployment before the keep reads its deploy job, and the older deployment can be the live deployment of
  another matrix value. A new deployment that becomes live in its row when the poll keeps it gets the reads of a new
  live commit, as [A Deployment Status](#a-deployment-status) tells, and these reads count in the pass. So an answer
  with more than one new deployment of one row with the status `success` reads the commits behind of each of them, in
  its own keep.
- Each keep of a deployment, of a new deployment or of a new status, first reads the deploy job of each deployment of
  the repository whose deploy job is to read, at most 50, and then the live commits, as
  [A Deployment Status](#a-deployment-status) tells. These reads count in the pass too.
- The poll reads each branch once in a pass, also when more than one live deployment names it, and also when it is a
  backfilled branch: one new SHA serves the read of the commits behind and the keep of the push. It reads no ref that
  is not a branch, and no branch of a live deployment whose commits behind the board did not read yet: the reads of its
  live commit read that count. A new SHA reads again the commits behind of at most 50 live deployments of the branch,
  the newest first, as for a push.
- The poll reads no backfilled branch that waits for its backfill, because the backfill reads the newest commits of the
  branch, and no backfilled branch that became the default branch, because the read of the default branch keeps its
  pushes. A new SHA keeps the push from the newest commit of the branch that the store holds, so the first pass after
  the backfill of a branch keeps a push that came during the backfill. The first read of a backfilled branch after its
  backfill asks with no SHA before, also when a pass read the branch before as the branch of a live deployment. A backfilled branch of which the store holds no
  commit keeps the commit of the new SHA alone, with its runs.
- A pass follows the statuses of at most the 50 newest deployments not ended of a repository, reads at most 50
  branches of live deployments, those of the newest live deployments first, and reads at most 50 backfilled branches,
  those with the newest runs first. The log tells each bound once for each repository, until the next start:

```
level=WARN msg="the poll follows the statuses of only some deployments not ended of a repository: the newest first" repository=octo-org/payments followed=50 left_out=3
level=WARN msg="the poll reads only some branches of the live deployments of a repository: those of the newest live deployments first" repository=octo-org/payments read=50 left_out=3
level=WARN msg="the poll reads only some backfilled branches of a repository: those with the newest runs first" repository=octo-org/payments read=50 left_out=2
```

In the poll mode and in the local mode, an open pull request that the store holds stays when it is no longer among
the 100 that GitHub updated last: the poll reads it alone once, and the list of the closed pull requests tells when it closes. A backfill keeps only
50 open pull requests and removes the others, and the next pass keeps them again from the answer before. The pull
requests read alone also catch a pull request that a backfill kept as open after it closed, in the next pass.

Each read sends the ETag of the answer before in `If-None-Match`, and the reads of the newest commit of the default
branch, of each branch of a live deployment and of each backfilled branch send the SHA that the pass before read. When nothing changed, GitHub answers 304, and the poll changes nothing. GitHub counts no call
against the rate limit for an answer of 304. The poll uses the ETag of an answer again only after the store kept the
changes of that answer. A run with more than 100 jobs has an ETag for each page of its jobs, and a job that changes on a
later page leaves the ETag of the first page as it was. So the poll reads the jobs of such a run with no ETag, in each
pass.

The first pass after a start asks each read with no ETag. So on a store that a board kept before a stop, with webhooks or
with polls, the first pass keeps each push, each change of a pull request, each change of the newest 100 runs, of the
runs in progress and of each run not completed, each new deployment among the 100 newest that the rules above keep,
and each new status of a
deployment not ended, that GitHub made while the board was stopped. It reads each branch of a live deployment and each
backfilled branch with no SHA before, so it reads again the commits behind of each live deployment of a branch, also
when the board was stopped during a push, and it keeps each push to a backfilled branch that GitHub got while the
board was stopped. A pull request that opened
and merged while the board was stopped is kept as merged when it is among the 100 closed pull requests that GitHub
updated last. A run that someone ran again while the board was stopped, and that is older than the newest 100 runs,
shows its new attempt only when a pass reads it in progress. Every row of the store stays, and each run and job
is kept at the newer state, as [The Work of a Delivery](#the-work-of-a-delivery) tells. The first pass keeps each run
of those lists, so it also reads the error annotations of each failed job of their attempts whose error annotations the
store does not hold, as [A New Run](#a-new-run) tells: 1 call for each such job, at most 20 calls for each attempt. A
job whose read GitHub refused is such a job, and so is each failed job that a backfill kept, because the backfill reads
no error annotation. So after the backfill of a store of a new version, the first pass that keeps those runs, at the
latest the first pass after the next start, reads the failed jobs of the newest 100 runs and of the runs in progress,
at most 20 calls for each of their attempts. A job whose read gave no error annotation holds its read and costs no
call at a later pass. With an App that has no Checks permission, each such run of a private repository costs 1 refused
call and 1 log line at each start, because the first read that GitHub refuses ends the reads of the keep of its run.

A run that the store holds as not completed and that GitHub no longer gives, for example a run that someone deleted on
GitHub, gets the answer 404. The poll reads it no more until the next start, and the store keeps it as it is. The log
tells it once:

```
level=INFO msg="GitHub no longer gives a run that the store holds as not completed, and the poll reads it no more" repository=octo-org/payments run=30433642
```

A deployment not ended whose statuses GitHub answers with 404 is read no more until the next start in the same way.
GitHub answers 422 to the read of a branch that it no longer holds, for example a branch that someone deleted after a
deploy, and 404 to a read of a repository that the token cannot read, which is a refused read of the repository. The poll then reads again the commits behind of each live deployment of that branch, once: GitHub answers the
compare with 404, and the rows show "Not on the branch". GitHub counts an answer of 422 against the rate limit and
gives it no ETag, so the poll reads that branch no more until the next start. When GitHub refuses that compare, the
poll reads the branch again in the next pass, until a compare gives the count. A backfilled branch that GitHub no
longer holds keeps no commit and removes none, and the poll reads it no more until the next start. The log tells each
once, with the line of a live deployment for a branch that is both:

```
level=INFO msg="GitHub no longer gives the statuses of a deployment that the store holds as not ended, and the poll reads them no more" repository=octo-org/payments deployment=1834567890
level=INFO msg="GitHub no longer holds the branch of a live deployment, and the poll reads it no more" repository=octo-org/payments branch=feature/retry
level=INFO msg="GitHub no longer holds a backfilled branch, and the poll reads it no more" repository=octo-org/payments branch=release/1.2
```

With a GitHub App, the poll reads through an installation token of the App, as the backfill does, and keeps one client
for each repository: the reads of a repository ask GitHub for one installation token for each hour. In the local mode,
the poll reads with the token that `gh` holds for the host, as
[The Reads of the Local Mode](#the-reads-of-the-local-mode) tells. Each request to GitHub has a timeout of 10 seconds.
A stop of the server ends a pass in progress with no warning. With a GitHub App, the worker works the deliveries during
a pass: a delivery that comes in the poll mode, as [The Signature](#the-signature) tells, is kept as with webhooks, and
the store keeps each row at the newer state.

When GitHub refuses a read of a repository, or does not answer within 10 seconds, the pass does not read the rest of
that repository and goes on with the next one. The poll keeps no ETag of the answer that it could not read or keep, so
the next pass reads it again. A read with no answer, or with an answer of 500 or above, also shows the note of failed
reads on each page, as [The Note of Failed Reads](#the-note-of-failed-reads) tells. The log names the repository and
the cause once, while the reads of that repository fail:

```
level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"
```

When GitHub refuses a read that the poll makes to keep a change, the poll does what the worker does for a delivery: a
new run keeps the state that the poll read, a push or a pull request keeps none of its commits, a deployment keeps the
status that the poll read, with its deploy job to read when GitHub refused the read of that job, a branch whose newest
commit changed keeps the commits behind and their newest commits from before, and the poll marks
the repository to backfill, so the backfill reads the repository again. A push to a backfilled branch keeps none of
its commits, and the poll marks the branch, not the repository, to backfill, so the backfill of the branch reads its
last 50 commits again. The pass then goes on, and the poll keeps the ETag of
the answer, so the next pass does not mark the repository again for the same change. The log names the repository and
the cause, in the line of the change:

```
level=WARN msg="the poll cannot read the jobs or the workflow file of a run from GitHub, keeps the run as GitHub gives it, and marks the repository to backfill" repository=octo-org/payments error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill" repository=octo-org/payments error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill" repository=octo-org/payments error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment, and marks the repository to backfill" repository=octo-org/payments error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read the commits behind of a live deployment of a branch whose newest commit changed from GitHub, keeps the commits behind before the change, and marks the repository to backfill" repository=octo-org/payments branch=release/1.2 error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill" repository=octo-org/payments branch=release/1.2 error="github.com answered 500: Server Error"
```

The poll keeps the SHA of a branch after a refused compare, as it keeps the SHA of a push. The backfill reads no count
of a live deployment that has one, so the count from before stays until the branch moves again, or until the first pass
after the next start reads the branch with no SHA before.

When the store gives an error, the pass ends, and the next pass tries again. The log tells the error:

```
level=ERROR msg="the poll cannot use the store, ends the pass, and tries again in the next pass" error="the server cannot keep the run 30433642 of the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b: database is locked"
```

A change shows on an open page after the next pass that reads its repository. The time from a change to its update is at
most the time of a pass, plus the wait between two passes, plus the second in which the stream of the page can wait, as
[Updates With No Reload](#updates-with-no-reload) tells. For example, a pass of 20 repositories whose reads take a second
each takes about 20 seconds, so a change shows within 60 seconds while the poll waits 15 seconds between two passes. The
time of a pass grows with the number of repositories, with the runs not completed, with the deployments not ended and
the branches of the live deployments, with the backfilled branches, and with a slow GitHub: each request
can wait for its timeout of 10 seconds. A pass that takes more than 44 seconds can make a change take more than 60
seconds to show, and so can a wait of more than 45 seconds, which the rate limit can ask for.

### The Wait Between Two Passes

With a GitHub App, all the repositories of one installation share the rate limit of the installation, as
[The Calls to GitHub](#the-calls-to-github) tells. In the local mode, all the repositories share the rate limit of the
token of the `gh` session, and the poll reads them as the repositories of one installation. After each pass, the poll
reads the rate limit of each installation whose repositories the pass read, once, with an installation token of that
installation, or in the local mode with the token of the `gh` session. GitHub counts this read against no limit. Then
each installation waits before its next pass: the longest of 15 seconds and the wait that its rate limit gives. A pass
reads only the repositories of the installations whose wait has ended, and the next pass starts when the first of
those waits ends. So an installation that needs a long wait does not hold back the repositories of another
installation.

The wait spreads the calls left over the time to the reset, and leaves a share of the limit unused: one fifth with a
GitHub App, for the backfill and for a pass that counts more calls than the pass before it, for example a pass that
finds new runs, and one half in the local mode, for the other `gh` commands of the developer:

- The calls of a pass are the calls that GitHub counted for the reads of the poll of that installation during the pass:
  each answer except an answer of 304 and the read of the rate limit. The reads of the deployments, of their statuses,
  of the branches of the live deployments and of the backfilled branches count as the other reads of a pass. The calls
  also include the reads that a keep makes, for example the jobs of a new run, the deploy job of a new deployment, the
  commit, the runs and the commits behind of a new live deployment, or the compare and the runs of a push to a
  backfilled branch. They do not include the calls of the backfill or of the worker.
- When a pass counted N calls, and M calls are left above the unused share of the limit, with the time T to the reset,
  the wait is T × N ÷ M, and at most T. So passes that each count N calls use the calls left above the unused share,
  and no more, until the reset.
- When a pass counted calls and no call is left above the unused share, the wait lasts until the reset.
- The first read of a repository asks with no ETag, so its calls tell nothing of the passes after it, and the poll does
  not count them. That read comes in the first pass after a start, or in the first pass that reads a repository that
  joins the store, or that a used-up limit left out of the first pass. When GitHub refuses the first read of a
  repository, or does not answer it, the read stops early, and the next pass reads the rest of the repository with no
  ETag. GitHub counts those calls, and so does the poll.
- A pass that counted no call waits no time, so a pass in which GitHub answers 304 to each read waits 15 seconds, also
  when few calls are left. A pass at or after the time of the reset waits no time too, because GitHub then gives the
  calls of the next hour.

[The Calls to GitHub](#the-calls-to-github) gives an example with 20 repositories.

When the wait that the rate limit gives is more than 45 seconds, the log says so, because a change can then take more
than 60 seconds to show. With a GitHub App, the line names the installation, the calls left, the time of the reset and
the wait. In the local mode, the line names the host of the token in place of an installation. A wait of 45 seconds or
less logs nothing, and a used-up limit logs its own line, below:

```
level=WARN msg="the poll waits more than 45 seconds before its next pass to stay within the rate limit of an installation, so a change can take more than 60 seconds to show" installation=52817394 calls_left=4880 reset=2026-11-28T10:00:00.000+11:00 wait=55s
level=WARN msg="the poll waits more than 45 seconds before its next pass to stay within the part of the rate limit of the token that the board uses, so a change can take more than 60 seconds to show" host=github.com calls_left=2510 reset=2026-11-28T10:00:00.000+11:00 wait=4m53s
```

When a rate limit refuses a read of the poll, the pass reads no other repository of that installation. The next pass of
that installation waits until the time of the refusal: the reset of the limit, or for a secondary limit the end of the
wait that GitHub asks for. With a GitHub App, GitHub gives the refusal when the installation used up a rate limit, and
the log names the installation, the repository and that time. In the local mode, the refusal comes from GitHub or from
the stop of the board at one half of the limit, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells,
and the log names the host of the token, the repository, that time and the cause. When the read of the rate limit at
the end of a pass gets the refusal of the stop, the poll waits until the reset in the same way, and the line names no
repository:

```
level=WARN msg="GitHub refused a read of the poll because an installation used up a rate limit, and the poll reads no repository of the installation until the time that GitHub gives" installation=52817394 repository=octo-org/payments until=2026-11-28T10:00:00.000+11:00
level=WARN msg="a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal" host=github.com repository=octo-org/payments until=2026-11-28T10:00:00.000+11:00 error="the token used up a rate limit of GitHub, which resets at 10:00:00 AEDT"
```

While the poll waits for the reset because no call is left above the unused share, the pages show the note of a
refusal with the time of the reset within 2 minutes: the read of the rate limit after each minute with no other read
finds the refusal, as [The Note of Failed Reads](#the-note-of-failed-reads) tells. With a GitHub App, this holds only
for the installation of the first repository of the store. In the local mode, the stop at one half of the limit
refuses that read, and the note shows in the same way. A refusal for a secondary limit shows no note.

With a GitHub App, the backfill and the reads of the installations do not wait for the poll. The backfill of many
repositories at the first start can use up the limit of an installation, as it can with webhooks, and the poll then
waits for the reset. In the local mode, the stop at one half of the limit holds the backfill too, so the backfill and
the poll together leave one half of the limit of the token unused.

When GitHub refuses the read of the rate limit, or does not answer within 10 seconds, the poll waits as long as after the
pass before of that installation, but not past the reset that the pass before read, or past the time that a refusal for a
used-up limit gave. It waits 15 seconds when no pass of the installation ended before. The next pass then counts only its
own calls. The log tells the cause once, while the reads of the rate limit fail. With a GitHub App, the line names the
installation, and in the local mode the host of the token:

```
level=WARN msg="the poll cannot read the rate limit of an installation from GitHub, and waits as long as after the pass before" installation=52817394 error="github.com answered 500: Server Error"
level=WARN msg="the poll cannot read the rate limit of the token from GitHub, and waits as long as after the pass before" host=github.com error="github.com answered 500: Server Error"
```

## The Backfill

The backfill of a repository is the read of the last 50 commits of its default branch, of its open and merged pull
requests, and of the runs of each of those commits and of the head commit of each open pull request, with their jobs and
their workflow files, of its deployments, with the deploy job of each deployment, the commit, the runs and the commits
behind of each live deployment with their newest commits, and the commit and the runs of the deployment that was live
before each live deployment, and of the branches of its runs of the last 30 days.
[The Page of a Repository](#the-page-of-a-repository) shows the commits, the branches
and the pull requests, and [The Environments Page](#the-environments-page) shows the deployments. No page shows the
state of the backfill of a repository: the log of the server tells the backfill of each repository. The backfill of a
branch reads a branch that a viewer selects, as [The Backfill of a Branch](#the-backfill-of-a-branch) tells, and the
backfill of an opened commit reads the runs of a commit that a find of the form kept, as
[The Backfill of an Opened Commit](#the-backfill-of-an-opened-commit) tells.

With a GitHub App, the server reads a repository through an installation token of the App: a token that GitHub gives
the App for one installation, and that lasts one hour. The App asks GitHub for the token with a token that its private
key signs, and asks for a new token one minute before the old one expires. The server sends the installation token
only to `https://api.github.com`. In the local mode, the server reads a repository with the token that `gh` holds for
its host, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells.

The server reads each repository of the store whose backfill did not finish:

- At start.
- With webhooks, after each delivery that changes the repositories of an installation, so a repository that joins the
  store gets its backfill at once.
- In the poll mode, after each read of the installations of the App that adds a repository to the store, as
  [A Repository That Is Not in the Store](#a-repository-that-is-not-in-the-store) tells. A read that only removes
  repositories starts no backfill.
- After the worker or the poll marks a repository to backfill, because GitHub refused a read of a new run, of a push,
  of a pull request or of a deployment status, as [A New Run](#a-new-run), [A Push](#a-push),
  [A Pull Request](#a-pull-request), [A Deployment Status](#a-deployment-status) and
  [The Poll of the Repositories](#the-poll-of-the-repositories) tell.
- Every hour, for a backfill that did not finish.

It reads one repository at a time, with one request at a time. The jobs and the workflow files of the runs of a
commit are the exceptions: the backfill reads up to 8 of them at the same time. The worker and the poll work during a
backfill.
Each request to GitHub has a timeout of 30 seconds. With a GitHub App, before the setup ends, the server reads no
repository. In the local mode, the backfill reads from the start, and the stop at one half of the rate limit of the
token holds it, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells.

For each repository, the backfill reads the default branch and its last 50 commits, newest first. The store keeps the
name of the default branch before the backfill reads the commits, so a backfill that stops later keeps it. For each commit, it
reads the runs of the commit, and for each run the jobs of its last attempt. For each path of the runs of the commit,
it reads the workflow file at that commit, once for each path, also when more than one run comes from one file. The
store keeps each commit, with its author, its time and its parents, its runs and their jobs, and the workflow files of
the runs in one step. A file that GitHub does not give leaves its runs with no file, and the backfill goes on: a path
that is not at the commit, a path that names a directory, and a file over 1 MB, whose content the contents endpoint
does not give. The backfill keeps no run of these commits that GitHub created before the days to keep runs, and it does
not read the jobs or the workflow file of such a run. Only the reads of the commit of a live deployment, and of the
deployment that was live before it, keep such runs, as the text below tells.

After the commits, the backfill reads the 50 open pull requests that GitHub updated last. For each one, it reads the
head commit and the runs of that commit, with the jobs of each run and the workflow files of the runs, as for a commit
of the default branch. A head commit that the backfill read already, as a commit of the default branch or as the head
commit of another open pull request, is not read again: the backfill uses that commit and its runs, and counts the runs
once. The store keeps each open pull request with its head commit and the runs, jobs and workflow files of that commit
in one step, apart from the commits of the default branch. The rule for old runs is the same as for a commit of the
default branch. A pull request that a delivery changed after the backfill read the open pull requests keeps the change
of the delivery, as [A Pull Request](#a-pull-request) tells.

Then the backfill reads the 100 closed pull requests that GitHub updated last, and the store keeps those that GitHub
merged, each with its merge commit: the commit that its merge put on the base branch. The backfill does not write a
merged pull request that a delivery changed after the read of the open pull requests. A pull request closed with no
merge is not kept. No row shows a merged pull request: the store keeps them so that the header of a commit of the
default branch can name the pull request that brought it, as [The Header](#the-header) tells.

Before the backfill marks the repository, it deletes each pull request of the repository that it did not read, except a
pull request that a delivery changed after the read of the open pull requests. The head commit of a deleted pull request
goes with it, with its runs and their jobs, unless it is a commit of the default branch, the head commit of a pull
request that stays, or the commit of a deployment of the store. So does each other head commit that no open pull request
and no deployment needs, for example the head commit of a merged pull request that no push brought to the default
branch. So after a backfill that finishes, the store holds only
the pull requests that this backfill read and those that deliveries changed during it, also when an earlier backfill
that stopped kept others. An empty repository, a commit with no runs and a repository with no pull request finish their
backfill too.

Then the backfill reads the deployments. It takes the environments that the 100 newest deployments of the repository
name, for example an environment that someone deleted on GitHub, and then the environments that GitHub lists for the
repository, 100 in each call. It reads the deployments of at most 50 of those environments, in that order, so a
repository with many environments, for example one for each pull request, does not use up the rate limit. The log names
the number of environments that it left out. For each environment, it reads the 100 newest deployments, and then the
newest status of each of the 10 newest, newest first, also after a deployment with the status `success`: each matrix
value of a deploy job has its own live deployment, as [The Environments Page](#the-environments-page) tells. An
environment with fewer deployments reads the status of each. The store keeps each deployment that the backfill read a
status of, with that status, and each deployment with no status among them. A deployment whose statuses GitHub answers
with 404 is not kept, and the backfill goes on. A row has no live deployment after the backfill when none of the 10
newest deployments of its environment can be live in it by the rule of
[The Environments Page](#the-environments-page): the status `success`, or the status `inactive` while another row of
the environment holds a success. A matrix value whose deployments are all older than those 10 gets no row from the
backfill, and the store trims the deployments of each environment, as [The Store](#the-store) tells.

GitHub answers 403 to a token that cannot read the environments or the deployments, for example a token whose
permissions leave them out. A 403 of the list of environments gives no environment from that list: the backfill takes
the environments that the deployments name, and the log tells it. A 403 of a read of the deployments or of a status ends
the part of the deployments: the deployments that the store kept before it stay, the log tells it, and the backfill
finishes. A 404 of the list of environments, or of the deployments of the repository or of an environment, gives no
environment or no deployment, and logs nothing, because GitHub can answer 404 for a repository whose plan has no
environments:

```
level=WARN msg="the backfill reads the deployments of only some environments of a repository: first those of its newest deployments, then those that GitHub lists" repository=octo-org/payments read=50 left_out=12
level=WARN msg="the backfill cannot read the environments of a repository, and takes the environments that its deployments name" repository=octo-org/payments error="github.com answered 403: Resource not accessible by integration"
level=WARN msg="the backfill cannot read the deployments of a repository, and reads no more of them" repository=octo-org/payments error="github.com answered 403: Resource not accessible by integration"
```

Then the backfill reads the deploy job of each deployment that the store holds with its deploy job to read, as
[The Store](#the-store) tells, before the live commits:

- The job, by the ID that the newest status of the deployment names. It gives the name of the job and its run. A job
  that GitHub answers with 404 is kept as read with no name and no file, and the backfill reads no run for it.
- The workflow file of the run of the job. The backfill takes it from the store when the store holds it for that run,
  from the runs that it keeps or from the deploy job of another deployment. Else it reads the run, and then the
  workflow file of the path of the run at the head SHA of the run. It reads each run once in one backfill, so two
  deployments of one run, for example two values of one matrix job, cost one read of the run and of the file. A run or
  a file that GitHub answers with 404 leaves the deploy job with no file.

A deployment whose job the store holds as a job of a run that the backfill kept, with its workflow file, takes its
deploy job in the keep of the deployment and costs no read. The store keeps each deploy job, and a deployment that
leaves the store during the reads keeps none. The backfill reads at most 500 deploy jobs in this way, 10 for each of
the 50 environments whose deployments it reads, the newest deployments first, so the deploy job of each deployment
that it read has its read too, and the log names the number that it left out. A refusal of one of these reads stops the backfill
before the live commits, and the deploy jobs that it did not keep stay to read until the backfill starts again, as
[A Backfill That Stops](#a-backfill-that-stops) tells:

```
level=WARN msg="the board reads the deploy jobs of only some deployments of a repository: the newest first" repository=octo-org/payments read=500 left_out=3
```

Then the backfill reads the commit of each live deployment, as [The Environments Page](#the-environments-page) tells.
It takes the live deployments from the deployments that the store holds, and reads each live deployment that has no
commits behind:

- The commit. The backfill takes the commit from the store when the store holds it, and else reads it from GitHub. A
  commit that GitHub does not know, which it answers with 404 or 422, is not kept, and the backfill goes on to the
  commits behind.
- The runs. When the store does not hold the commit, or holds no run of it, the backfill reads every run of its SHA,
  with the jobs of the last attempt of each run, also a run that GitHub created before the days to keep runs, and the
  workflow file of each path of those runs, once for each path. The store keeps the commit with its runs, their jobs and
  the workflow files in one step. A commit that the store did not hold is not a commit of the default branch, as
  [The Store](#the-store) tells. A commit that the store holds with runs, for example one of the last 50 commits, costs
  no read of the commit or of its runs. GitHub gives no run for a SHA that only a deploy names, for example the merge
  SHA that a `pull_request` run deploys, so such a commit opens with no runs.
- The commits behind: a compare of the commit with the ref of the deployment, also when the ref is not a branch and the
  page shows no count for it. The compare asks for no page size, so GitHub lists the newest 250 commits that the ref
  holds after the commit in the same one call. The count is `ahead_by`, the number of all of those commits, also above
  250, and the ref holds the commit when GitHub gives the status `identical` or `ahead`. The newest commits behind are
  the 100 newest commits of the answer, newest first, each with its SHA, the first line of its message as its subject
  and the name of its author. A ref that diverged from the commit gives its count and its commits too, and the store
  keeps them, but its row shows "Not on the branch" with no list. A compare that GitHub answers with 404, for a branch
  that it no longer holds or for a commit with no common ancestor with the branch, gives a commit that is not on the
  branch, with no commit. The backfill reads one compare for each commit and ref, so the live deployments of the matrix
  values that deploy one commit from one branch cost one compare. The store keeps the commits behind of each of them,
  with their newest commits.

A live deployment with commits behind is not read again, so the backfill reads each live deployment once: also after a
backfill that a mark starts again. A live deployment that leaves the store during the reads, because the store trims it,
keeps no commit, no commits behind and no newest commits behind. The backfill reads at most 50 live deployments in this
way, the newest first, and the log names the number that it left out:

```
level=WARN msg="the board reads the commits of only some live deployments of a repository: the newest first" repository=octo-org/payments read=50 left_out=3
```

Then the backfill reads the commit of the deployment that was live before the live deployment of each row: the deploy
to roll back to, which [The Deploy History](#the-deploy-history) marks with the chip "Live before". It takes these
deployments from the deployments that the store holds after the live commits, and reads each one whose commit the store
does not hold, or holds with no run, as it reads a live commit: the commit, and every run of its SHA with the jobs of
the last attempt of each run, also a run that GitHub created before the days to keep runs, and the workflow file of
each path of those runs, once for each path. The store keeps the commit with its runs, their jobs and the workflow files
in one step, with the rules of the commit of a live deployment. So a commit that the backfill read as a live commit, or
for another deployment that was live before, is read once, and its runs count once. A commit that the store holds with
runs, for example one of the last 50 commits, costs no read. A commit for which GitHub gives no run, for example the
merge SHA that a `pull_request` run deploys, costs 1 call more for its runs at each of these reads, because the store
holds it with no run. The backfill reads no commits behind for these
deployments, because the page shows commits behind only for a live commit. A commit that GitHub does not know, which it
answers with 404 or 422, is not kept, and the backfill goes on. A deployment that leaves the store during the reads
keeps no commit. The backfill reads at most 50 of these deployments, the newest first, and the log names the number
that it left out:

```
level=WARN msg="the backfill reads the commits of only some deployments that were live before the live deployments of a repository: the newest first" repository=octo-org/payments read=50 left_out=3
```

The backfill reads no commit of an older deploy of the history. The worker and the poll read no commit of a deployment
that was live before: they read the commit of each new live deployment, as [A Deployment Status](#a-deployment-status)
tells, so a running board holds that commit when the next deploy makes its deployment the one that was live before.

Last, before it marks the repository backfilled, the backfill reads the branches of the runs: the runs of the event
`push`, and then the runs of the event `workflow_dispatch`, that GitHub created in the 30 days before the read, 100 in
each call. The 30 days hold also when the days to keep runs are fewer. The store keeps each branch that those runs
name, with the time that GitHub created its newest run, for [The Branch Selector](#the-branch-selector). GitHub gives a
filtered list of runs as empty pages after its first 1,000 runs, so the backfill reads at most 10 pages of each event.
When the list of an event gives 1,000 runs, the selector can leave out a branch whose runs are all older than those
runs, and the log tells it once for the backfill. A 404 of the read gives no branch and logs nothing. Any other refusal
stops the backfill, as [A Backfill That Stops](#a-backfill-that-stops) tells:

```
level=WARN msg="the backfill reads only the 1,000 newest runs of an event of a repository, so the branch selector can leave out a branch whose runs are all older than those runs" repository=octo-org/payments events=push
```

The backfill reads a repository once, unless the worker or the poll marks it to backfill. The backfill of a
repository, also after a mark to backfill, does not backfill its branches again. After the backfill, each push
to the default branch brings its commits, and so does each push to a backfilled branch after the backfill of that
branch, as [A Push](#a-push) tells, the open pull requests follow their webhooks, as
[A Pull Request](#a-pull-request) tells, and the runs and the jobs of the commits follow their webhooks, as
[The Work of a Delivery](#the-work-of-a-delivery) tells. The deployments follow their `deployment_status` webhooks, as
[A Deployment Status](#a-deployment-status) tells. In the poll mode and in the local mode, the passes of the poll bring
the same changes, also the deployments and the commits behind, as [The Poll of the Repositories](#the-poll-of-the-repositories) tells. After the backfill, each run that a
delivery or a pass of the poll gives adds its branch to the selector, as [The Branch Selector](#the-branch-selector)
tells. The store keeps the last attempt of each run, with
the workflow file at its commit. A repository that leaves the store and joins it again during its backfill is not marked
backfilled, and gets a new backfill of all its commits. A repository that leaves the store during its backfill keeps no
commits, runs, pull requests, deployments or branches in the store, and the log tells it:

```
level=INFO msg="the backfill of a repository ended, because the repository left the store" repository=octo-org/ledger
```

The log names each repository whose backfill finished, with the number of commits, runs, open pull requests and
deployments that it kept. The runs include the runs of the head commits of the open pull requests that are not commits
of the default branch, and the runs that it read for the commits of the live deployments and of the deployments that
were live before them. Each count counts a row once,
after the store kept it:

```
level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=50 runs=260 open_pull_requests=12 deployments=4
```

### The Backfill of a Branch

The backfill of a branch is the read of the last 50 commits of a branch other than the default branch, with their
runs, at the first selection of the branch by any viewer, as [The Branch Selector](#the-branch-selector) tells. The
list of the branch then shows its commits, also commits from before the install of the App or from before the start of
the board. The board backfills a branch once, and again after a refused read of a push to the branch, as
[A Push](#a-push) tells. After its backfill, the pushes to the branch bring its new commits.

The backfiller backfills each branch that waits for its backfill, one at a time, the oldest mark first:

- Before each backfill of a repository, and after the last one. So a branch waits at most for the backfill of one
  repository.
- At start, after each page that marks a branch to backfill, and every hour, for a branch whose backfill did not
  finish.

It reads with the token of the backfill of the repository, one request at a time, but it reads the jobs and the
workflow files of the runs of a commit up to 8 at the same time. Each request has a timeout of 30 seconds. In the
local mode, the stop at one half of the rate limit of the token holds it, as
[The Reads of the Local Mode](#the-reads-of-the-local-mode) tells. For each branch, the backfill reads:

- The rate limit of the token, a read that GitHub counts against no limit. When the token has one half of its limit or
  less left, the branch waits for the next pass, and the backfill reads nothing of it, so the backfill of the branches
  leaves one half of the limit to the other reads of the board, also with a GitHub App. A GitHub Enterprise Server with
  no rate limit answers 404, and the backfill goes on.

- The newest commit of the branch, by its name as a branch: `commits/heads/{name}`, as a SHA. A tag with the same name
  does not answer.
- The last 50 commits from that SHA, newest first.
- For each commit that the store does not hold, the runs of the commit, with the jobs of the last attempt of each run,
  and the workflow file of each path of those runs, once for each path. The backfill keeps no run that GitHub created
  before the days to keep runs, and reads neither the jobs nor the workflow file of such a run. The store keeps the
  commit as a commit of the branch, with its runs, their jobs and the workflow files, in one step. The commit is not a
  commit of the default branch.

A commit that the store holds costs no read, for example the commit of the default branch from which the branch
started. The store keeps it as a commit of the branch, with the runs that it holds, and the commit keeps its flag of
the default branch. When the store holds each commit that the backfill kept, it marks the branch backfilled, as
[The Store](#the-store) tells.

A name of which GitHub holds no branch gets the answer 422, for example a branch that someone deleted after its runs,
or a tag whose push started a run. The backfill keeps no commit of it, marks the branch backfilled, and the log tells
it:

```
level=INFO msg="the backfill of a branch found no branch with its name on GitHub, and keeps no commit" repository=octo-org/payments branch=v1.2.0
```

These stop the backfill of a branch: a refusal of GitHub, a request with no answer within 30 seconds, one half of the
rate limit of the token or less left at the start of the branch, and in the local mode the stop at one half of the rate
limit of the token. The commits that the backfill kept stay, and the branch waits
for its backfill again. A read with no answer, or with an answer of 500 or above, also shows the note of failed reads
on each page, as [The Note of Failed Reads](#the-note-of-failed-reads) tells. The log names the repository, the branch,
the number of commits and runs that the backfill kept, and the cause. The backfiller does not read the branch again in the same pass. A later pass reads the branch
again from its newest commit:

```
level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=12 runs=40 error="github.com answered 500: Server Error"
```

A repository that leaves the store during the backfill of a branch keeps nothing of it, and the log tells it:

```
level=INFO msg="the backfill of a branch ended, because the repository left the store" repository=octo-org/ledger branch=release/2.0
```

A repository that leaves the store and joins it again during the backfill of a branch loses the commits that the
backfill kept, so the backfill ends with the same log line. The branch then does not wait for a backfill, and the next
page of the branch asks for its backfill again.

The log names each branch whose backfill finished, with the number of commits and runs that the backfill kept. Each
count counts a row once, after the store kept it. The runs of a commit that the store held do not count:

```
level=INFO msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=50 runs=180
```

When the backfill of a branch finishes, or finds no branch on GitHub, the server sends an update to each open page of
its repository, as [Updates With No Reload](#updates-with-no-reload) tells. A backfill of a branch that stops sends no
update of its own. When the read that stops it is a failed read that starts the note of failed reads, that read sends
the update of the note. A store that cannot read the branches that wait writes an error to the log, and the backfiller reads them again
within an hour:

```
level=ERROR msg="the server cannot read the branches to backfill, and tries again within an hour" error="the server cannot read the branches to backfill: database is locked"
```

### The Backfill of an Opened Commit

The backfill of an opened commit is the read of the runs of a commit that a find of the form kept in the store, as
[The Form That Opens a Commit](#the-form-that-opens-a-commit) tells. An opened commit is a commit that the store holds
because a viewer opened it with the form, for example a commit older than the 50 newest commits of its branch, or a
commit of a branch that the board does not list. It is not an open pull request. Until its backfill ends, the opened
commit waits for its backfill, and its page shows a note in place of its runs, as [The Header](#the-header) tells.

The backfiller backfills each opened commit that waits for its backfill, one at a time, the one that a viewer opened
first first:

- Before each backfill of a repository, and after the last one, after the branches that wait. So an opened commit waits
  at most for the backfill of one repository.
- At start, after each find that keeps an opened commit, and every hour, for an opened commit whose backfill did not
  finish.

It reads with the token of the backfill of the repository, one request at a time, but it reads the jobs and the
workflow files of the runs up to 8 at the same time. Each request has a timeout of 30 seconds. In the local mode, the
stop at one half of the rate limit of the token holds it, as [The Reads of the Local Mode](#the-reads-of-the-local-mode)
tells. For each opened commit, the backfill reads:

- The rate limit of the token, a read that GitHub counts against no limit. When the token has one half of its limit or
  less left, the opened commit waits for the next pass, and the backfill reads nothing of it, as for a branch. A GitHub
  Enterprise Server with no rate limit answers 404, and the backfill goes on.
- The runs of the commit, with the jobs of the last attempt of each run, and the workflow file of each path of those
  runs at the commit, once for each path. The backfill keeps no run that GitHub created before the days to keep runs,
  and reads neither the jobs nor the workflow file of such a run, as each backfill does. So a commit whose runs are all
  older than the days to keep runs opens with no run. The backfill reads no approval and no error annotation.

The store keeps the runs, their jobs, the workflow files and the end of the backfill in one step, as
[The Store](#the-store) tells. A run that the store holds at a newer state, for example from a delivery that came during
the read, keeps its newer state, as [The Work of a Delivery](#the-work-of-a-delivery) tells. After the backfill, the
runs of the opened commit follow their webhooks, or the passes of the poll, as the runs of any commit that the store
holds, and the server deletes them after the days to keep runs, as any run, as
[Old Runs and Deliveries](#old-runs-and-deliveries) tells. The log names each opened commit whose backfill finished,
with the number of runs that the store kept:

```
level=INFO msg="the backfill of an opened commit finished" repository=octo-org/payments sha=0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b runs=4
```

When the backfill of an opened commit finishes, the server sends an update to each open page of its repository, as
[Updates With No Reload](#updates-with-no-reload) tells, so the page of the commit shows its runs with no reload.

These stop the backfill of an opened commit: a refusal of GitHub, a request with no answer within 30 seconds, one half
of the rate limit of the token or less left at the start of the commit, and in the local mode the stop at one half of
the rate limit of the token. The store keeps no run of it, the opened commit keeps waiting, and its page keeps its note.
A read with no answer, or with an answer of 500 or above, also shows the note of failed reads on each page, as
[The Note of Failed Reads](#the-note-of-failed-reads) tells. The log names the repository, the SHA and the cause. The
backfiller does not read the opened commit again in the same pass, and the other opened commits, the branches and the
repositories go on. A later pass reads the opened commit again, within an hour:

```
level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b error="github.com answered 500: Server Error"
```

An opened commit that leaves the store during its backfill keeps nothing, and the log tells it. The opened commit
leaves the store when its repository leaves the store, or when a keep of newer opened commits removes it, as
[The Store](#the-store) tells. A backfill of an opened commit that stops or ends sends no update of its own:

```
level=INFO msg="the backfill of an opened commit ended, because the opened commit left the store" repository=octo-org/payments sha=0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b
```

A store that cannot read the opened commits that wait writes an error to the log, and the backfiller reads them again
within an hour:

```
level=ERROR msg="the server cannot read the opened commits to backfill, and tries again within an hour" error="the server cannot read the opened commits to backfill: database is locked"
```


### The Calls to GitHub

A backfill of one repository costs these calls to the REST API of GitHub:

| Read | Calls |
| --- | --- |
| The installation token, with a GitHub App | 1, and 1 more for each hour of the backfill. None in the local mode. |
| The default branch | 1 |
| The last 50 commits | 1 |
| The runs of each commit | 1 for each commit, and 1 more for each 100 runs of a commit after the first 100 |
| The open pull requests | 1, for the 50 that GitHub updated last |
| The head commit of each open pull request | 1 for each open pull request whose head commit is not one of the last 50 commits |
| The runs of each head commit | 1 for each open pull request whose head commit is not one of the last 50 commits, and 1 more for each 100 runs of a head commit after the first 100 |
| The merged pull requests | 1, for the 100 closed pull requests that GitHub updated last |
| The jobs of each run | 1 for each run that the backfill keeps, of a commit or of a head commit, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of each commit | 1 for each workflow path of the runs that the backfill keeps of a commit or of a head commit |
| The environments | 1 for each 100 environments that GitHub lists, and 1 for a repository with none |
| The 100 newest deployments of the repository | 1 |
| The 100 newest deployments of each environment | 1 for each environment that GitHub lists or that the 100 newest deployments of the repository name, at most 50 |
| The newest status of each deployment | 1 for each of the 10 newest deployments of each environment, newest first, and 1 for each deployment of an environment with fewer |
| The deploy job of each deployment | 1 for each deployment whose deploy job is to read, at most 500. None for a deployment whose job the store holds as a job of a run that it keeps with its workflow file. |
| The run of each deploy job | 1 for each run of a deploy job whose workflow file the store does not hold, once for each run |
| The workflow file of the run of each deploy job | 1 for each run that the backfill reads for a deploy job |
| The commit of each live deployment | 1 for each live deployment with no commits behind whose commit the store does not hold, at most 50 |
| The runs of each live commit | 1 for each live deployment with no commits behind whose commit the store does not hold or holds with no run, and 1 more for each 100 runs of its commit after the first 100 |
| The jobs of each run of a live commit | 1 for each run that the backfill reads for a live commit, also a run that GitHub created before the days to keep runs, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of each live commit | 1 for each workflow path of the runs that the backfill reads for a live commit |
| The commits behind of each live deployment, with their newest commits | 1 for each commit and ref of the live deployments with no commits behind, of at most 50 live deployments. The one compare gives the count and the newest commits behind. It lists up to 250 commits, so its answer is larger for a commit far behind its branch, at the same cost. |
| The commit of the deployment that was live before each live deployment | 1 for each deployment that was live before whose commit the store does not hold, at most 50 |
| The runs of the commit of each deployment that was live before | 1 for each deployment that was live before whose commit the store does not hold or holds with no run, at most 50, and 1 more for each 100 runs of its commit after the first 100 |
| The jobs of each run of the commit of a deployment that was live before | 1 for each run that the backfill reads for such a commit, also a run that GitHub created before the days to keep runs, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of the commit of each deployment that was live before | 1 for each workflow path of the runs that the backfill reads for such a commit |
| The branches of the runs | 2: 1 for the runs of pushes and 1 for the manual runs of the 30 days, and 1 more for each 100 runs of an event after the first 100, at most 20 |

For example, a repository with 4 runs from 4 workflow files on each of its last 50 commits, with no open pull request
and no deployment, costs about 3 + 50 + 200 + 200 + 2 + 2 + 2 = 459 calls: 3 for the token, the default branch and the
commits, 50 for the runs, 200 for the jobs, 200 for the workflow files, 2 for the pull requests, 2 for the
environments and the deployments, and 2 for the branches of the runs. With 50 open pull requests whose head commits are
not commits of the default branch, each with 4 runs from 4 workflow files on its head commit, the backfill costs 50 +
50 + 200 + 200 = 500 more calls, about 959 in all. A repository with the 3 environments `staging`, `production` and `docs`, each with 10 deployments or
more, costs 3 + 30 = 33 more calls for the deployments: 1 for the newest deployments of each environment, and 1 for the
newest status of each of its 10 newest deployments. The most that the statuses of one backfill cost is 500 calls: 10
for each of 50 environments. The live commits cost more calls, once for each commit of the live deployments. When the live
commits of `staging` and `docs` are among the last 50 commits, the store holds them with their runs, so each costs 1
call for its commits behind. When `production` runs a commit of the branch `release/1.2` with 4 runs from 4 workflow
files, its live commit costs 1 + 1 + 4 + 4 + 1 = 11 calls: the commit, its runs, the jobs of each run, the workflow
files and the commits behind. So the 3 live commits cost 13 calls. Before the live commits, the deploy jobs cost calls
only for a deployment whose job the store does not hold. The deploy jobs of `staging` and `docs` are jobs of runs of
the last 50 commits, which the store holds with their workflow files, so they cost none. The deploy jobs of
`production` are jobs of runs of `release/1.2`, so each costs 1 + 1 + 1 = 3 calls: the job, its run and the workflow
file of the run. Its 10 deployments cost 30 calls when each comes from a run of its own. The most that the deploy jobs
of one backfill cost is 1,500 calls: 500 deploy jobs, each of a run of its own that the store does not keep. The deploy
jobs of the matrix values of one run cost 1 call each, and 2 calls once for the run and its file. The most that the
deployments, their deploy jobs and the live commits of one backfill cost together is about 2 + 50 + 500 + 1,500 + 550
= 2,602 calls, with 1 more for each 100 environments after the first 100 that GitHub lists. The most that the live commits of one
backfill cost is 50 times the cost of one live commit that the store does not hold: about 550 calls when each has 4
runs from 4 workflow files. The live deployments of the matrix values that deploy one commit from one branch cost the
calls of one live commit, because the store holds the commit with its runs after the first of them and the backfill
reads one compare for each commit and ref: for the rows `workers · emails` and `workers · invoices` of a commit of
`release/1.2`, 11 calls, not 22. A live commit with many runs, for
example many `workflow_dispatch` runs on one SHA, costs 1 call for
each 100 runs and 1 call for the jobs of each run, because the backfill reads its runs with no bound by the days to keep
runs. The store
keeps the workflow files and the run name of each run, and the page
finds the upstream run of each `workflow_run` run from them, as the CLI does from the file that it reads and the run
name. The run name comes with the runs, so it costs no call.

The commit of the deployment that was live before a live deployment costs the calls of a live commit with no compare.
When the deployment that was live before in `production` runs a commit of the branch `release/1.1` with 4 runs from 4
workflow files, it costs 1 + 1 + 4 + 4 = 10 calls: the commit, its runs, the jobs of each run and the workflow files.
When the deployments that were live before in `staging` and `docs` run commits among the last 50 commits, or the live
commit of another row, the store holds them with their runs, so they cost no call. The most that these commits of one
backfill cost is about 500 calls: 50 commits of 10 calls each. So the deployments, their deploy jobs, the live commits
and the commits of the deployments that were live before of one backfill cost together at most about 2,602 + 500 =
3,102 calls.

In the local mode, the first backfill of many repositories can reach the stop at one half of the rate limit of the
token. For example, 5 busy repositories of about 959 calls each cost about 4,795 calls, and 2,500 calls are above one
half of a limit of 5,000. The backfill reads the repositories one at a time, so it keeps the first two whole and stops
in the third, when the calls left reach 2,500. The commits, runs and pull requests that it kept stay, and the log says
that the backfill of the third repository stopped and names the time of the reset, as
[A Backfill That Stops](#a-backfill-that-stops) tells. Each other repository that waits for its backfill gets the
same refusal until the reset, and its backfill stops in the same way. The poll also waits until the reset. Within an
hour after the reset, the backfill reads each repository whose backfill did not finish again, from its first commit.
So the first backfill of many busy repositories can take more than one hour, and the board still leaves one half of the
limit to the other `gh` commands of the developer.

One repository can reach the stop alone, because its deployments, its deploy jobs, its live commits and the commits of
its deployments that were live before can cost about 3,102 calls. The backfill after the reset reads its commits, its
pull requests and the statuses of its deployments again, but no deploy job, no live commit and no commit of a deployment
that was live before that the store kept with its runs before the stop. So each try keeps more, and the
backfill ends. For example, a repository with no open pull request reads about 1,000 calls again in each try, so a
backfill of about 3,060 calls stops among its deploy jobs and ends in its second try, after the reset.

The backfill of a branch costs these calls, through the same installation token, or the token of `gh` in the local
mode:

| Read | Calls |
| --- | --- |
| The rate limit of the token | None: GitHub counts no call for it |
| The newest commit of the branch | 1, also for a name of which GitHub holds no branch |
| The last 50 commits of the branch | 1 |
| The runs of each commit that the store does not hold | 1 for each such commit, and 1 more for each 100 runs of a commit after the first 100 |
| The jobs of each run | 1 for each run that the backfill keeps, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of each commit | 1 for each workflow path of the runs that the backfill keeps of a commit |

For example, a branch of 50 commits that the store does not hold, each with 4 runs from 4 workflow files, costs 1 + 1 +
50 + 200 + 200 = 452 calls. A branch with 20 commits of its own, whose 30 older commits are commits of the default
branch that the store holds, costs 1 + 1 + 20 + 80 + 80 = 182 calls, because the commits that the store holds cost no
read. A name of which GitHub holds no branch costs 1 call. Each branch costs its calls once, but any viewer who can
open the page of the repository can start the backfill of each branch of its selector. So the first selection of each
of the 100 branches of a selector can cost about 45,200 calls in all.

The backfill of an opened commit costs these calls, through the same installation token, or the token of `gh` in the
local mode:

| Read | Calls |
| --- | --- |
| The rate limit of the token | None: GitHub counts no call for it |
| The runs of the commit | 1, and 1 more for each 100 runs after the first 100 |
| The jobs of each run | 1 for each run that the backfill keeps, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of the commit | 1 for each workflow path of the runs that the backfill keeps |

For example, an opened commit with 4 runs from 4 workflow files costs 1 + 4 + 4 = 9 calls, and a commit with no run
in the days to keep runs costs 1 call. Each opened commit costs its calls once, and again after a backfill that stops.
Any viewer who can open the page of a repository can open commits with the form, and the store keeps at most 100
opened commits for each repository, so the backfills of the 100 opened commits of a repository with 4 runs from 4
workflow files each cost about 900 calls. The stop at one half of the rate limit holds them, as for the backfill of a
branch.

A comparison of two rows of the environments page costs these calls for a pair of live commits that the board does not
hold, through the installation token of the repository, or the token of `gh` in the local mode, as
[The Reads of a Comparison](#the-reads-of-a-comparison) tells:

| Read | Calls |
| --- | --- |
| The rate limit of the token, before each compare | None: GitHub counts no call for it |
| The commits that the live commit of the first row has and the live commit of the second row does not have | 1 |
| The commits that the live commit of the second row has and the live commit of the first row does not have | 1 |

So a pair costs 2 calls, once until the board drops the pair or stops. Each page of a pair that the board holds, each
update of such a page and each other viewer of the pair cost no call. The board holds 200 compares, the compares of 100
pairs, so they cost 200 calls, and the stop at one half of the rate limit bounds the calls that viewers can cause
beyond them.

A find of the form of the page of a repository costs these calls, through the installation token of the repository, or
the token of `gh` in the local mode, as [The Reads of a Find](#the-reads-of-a-find) tells:

| Input | Calls |
| --- | --- |
| The full SHA of a commit that the store holds | None, and no read of the rate limit |
| An input that the form refuses: spaces only, more than 255 characters, `#` with no whole number of 1 or more, `.`, or an input that holds `..` | None |
| Any other full SHA, a short SHA, a tag or a branch name | 1, also when GitHub finds no commit, because GitHub counts its answer 422 |
| `#` and the number of a pull request | 1 for the pull request, and 1 more for its commit when the store does not hold it |
| The rate limit of the token, before each call | None: GitHub counts no call for it |

The board keeps no answer of a find in memory, so each find of a viewer, and each load of an address that carries a
find, costs its calls again. The stop at one half of the rate limit bounds the calls that finds can cause, together with
the comparisons. A find that keeps an opened commit also starts the backfill of that commit, at the cost of the table
of the backfill of an opened commit above. A later find of the full SHA of an opened commit costs no call, because the
store holds the commit.

A push costs these calls, through the same installation token. Only a push to the default branch, or to a backfilled
branch that does not wait for its backfill, reads its commits and their runs:

| Read | Calls |
| --- | --- |
| The commits of the push | 1 for the compare. A push with no commit before it costs 1 for the commit after it, and a push whose two commits have no common ancestor costs 1 more after the compare. |
| The runs of the newest commit | 1, and 1 more for each 100 runs after the first 100. None when the store held the newest commit. |
| The jobs of each run of the newest commit | 1 for each run, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of the newest commit | 1 for each workflow path of its runs |
| The commits behind of each live deployment of the branch, with their newest commits | 1 for each commit of the live deployments of the branch of the push whose commits behind the board read, of at most 50 live deployments. Also for a push to another branch, and for a push that deletes a branch. |

A pull request that opens, opens again or gets a new head commit costs these calls, through the same installation token:

| Read | Calls |
| --- | --- |
| The head commit | 1. None when the store held the head commit. |
| The runs of the head commit | 1, and 1 more for each 100 runs after the first 100. None when the store held the head commit. |
| The jobs of each run of the head commit | 1 for each run, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of the head commit | 1 for each workflow path of its runs |

An `edited` delivery of an open pull request that the store holds, and a delivery of a closed pull request, cost no
call.

A `deployment_status` delivery costs no call when the board read the deploy job of each deployment of the repository
and the commits behind of each live deployment. Else, it costs these calls through the same installation token: first
for each deployment whose deploy job is to read, at most 50, and then for each live deployment whose commits behind the
board did not read, at most 50:

| Read | Calls |
| --- | --- |
| The deploy job | 1. None when the store holds the job as a job of a run that it keeps with its workflow file. |
| The run of the deploy job | 1 for each run whose workflow file the store does not hold, once for each run |
| The workflow file of that run | 1 for each run that the worker reads for a deploy job |
| The commit | 1. None when the store holds the commit. |
| The runs of the commit | 1, and 1 more for each 100 runs after the first 100. None when the store holds the commit with a run. |
| The jobs of each run of the commit | 1 for each run, also a run that GitHub created before the days to keep runs, and 1 more for each 100 jobs of a run after the first 100 |
| The workflow files of the commit | 1 for each workflow path of its runs |
| The commits behind, with their newest commits | 1 |

For example, the first status of a deploy of a commit of the branch `release/1.2`, for example `queued`, costs 1 + 1 +
1 = 3 calls for its deploy job: the job, its run and the workflow file. The store holds no run of that commit, because
the worker keeps no run of a commit that the store does not hold, as [The Work of a Delivery](#the-work-of-a-delivery)
tells. Its later `in_progress` status costs no call. When its `success` status makes it live, and its commit has 4
runs from 4 workflow files, it costs 1 + 1 + 4 + 4 + 1 = 11 calls. A deploy of a commit that the store holds with its runs, for example the
newest commit of the default branch, costs 1 call for its commits behind, and its deploy job costs none when the store
holds the run of the job with its jobs and its workflow file. The most that one delivery costs is 150 calls
for 50 deploy jobs, each of a run of its own, and the calls of 50 live commits, as for the backfill: after the first
start on tables of a newer version, before the backfill read the deploy jobs.

In the poll mode, each read of the installations of the App costs these calls, at start and then every minute:

| Read | Calls |
| --- | --- |
| The installations of the App | 1 for each 100 installations, with the token that the private key of the App signs |
| The installation token of each installation | 1 for each installation that is not suspended, at the first read and then 1 each hour, because the server keeps each installation token for its hour |
| The repositories of each installation | 1 for each 100 repositories of an installation that is not suspended, with the installation token of that installation |

For example, an App with 2 installations of fewer than 100 repositories each costs 3 calls each minute, 180 each hour,
and 2 calls each hour for the installation tokens. The read of the repositories of an installation uses the rate limit
of that installation: 60 calls each hour for an installation of 100 repositories or fewer.

In the poll mode and in the local mode, each pass of the poll costs these reads for each repository, as
[The Poll of the Repositories](#the-poll-of-the-repositories) tells:

| Read | Reads |
| --- | --- |
| The newest commit of the default branch | 1 |
| The open pull requests | 1 |
| The newest 100 runs | 1 |
| The runs in progress | 1 |
| Each run that the store holds as not completed | 1 for its jobs, and 1 more for the run when neither list of runs holds it |
| The closed pull requests | 1 |
| Each pull request that the store holds as open and that the open pull requests leave out | 1, one time until the next start |
| Each branch of a live deployment or backfilled branch | 1 for each branch of a live deployment whose commits behind the board read and whose ref is a branch, for at most 50 branches, those of the newest live deployments first, and 1 for each backfilled branch that does not wait for its backfill, for at most 50, those with the newest runs first. A branch that both name costs 1. A branch that GitHub no longer holds costs 1, one time until the next start. |
| Each deployment that the store holds as not ended | 1, for the 50 newest |
| The 100 newest deployments | 1 |
| Each new deployment | 1 for its newest status |

GitHub counts none of these reads when it answers 304. The jobs of a run with more than 100 jobs cost 1 call for each
page in each pass, because the poll reads them with no ETag. Each change that a pass finds then costs the calls of a
delivery of the same kind, through the same token: a push, a pull request and a deployment status as in the tables
above, a new SHA of a branch as the commits behind of a push, and for a backfilled branch also as a push to a
backfilled branch, and a new run or a new attempt as
[A New Run](#a-new-run) tells. For example, a board of 20 repositories, each with one live deployment from the branch
`main`, with 3 runs in progress among their newest runs, makes 143 reads in each pass: 6 for each repository, 1 for
the branch of each, and 1 for the jobs of each run in progress. When nothing changed, GitHub counts none of them.
While the 3 runs work, a pass in which their jobs and their runs changed costs about 5 calls.

A deploy costs these calls in the passes of the poll: 1 for the changed list of the newest deployments, 1 for the
newest status of the new deployment, and 1 for each later status that a pass reads, for example `success`. The keep of
the new deployment costs the reads of its deploy job, in the table above: none when the store holds the job with the
workflow file of its run, and else at most 3 calls. When a status makes the deployment live, its live commit costs the
calls of a `deployment_status` delivery, in the table above: 11 calls for a commit of the branch `release/1.2` with 4
runs from 4 workflow files that the store does not
hold, or 1 call for its commits behind when the store holds the commit with its runs. So a deploy of the newest
commit of the default branch costs about 4 calls, and a deploy of a commit of `release/1.2` about 17, with 3 for its
deploy job, because the store holds no run of that commit. A deploy of one commit to the rows of 3 matrix values gives
3 new deployments, and the poll keeps each of them in its own keep: 1 call for the newest status of each, and 1 call
for the commits behind of each that becomes live in its row, after the reads of the commit and its runs by the first
of them. The first deploy from a branch that the poll did not read before costs 2 more calls in the next pass: the
first read of the branch, and the compare of each commit of the live deployments of it. A push to the branch of a live
deployment costs 1 call for the read of the branch, and 1 call for the compare of each commit of the live deployments
of that branch whose commits behind the board read, of at most 50 live deployments. Each compare gives the count and
the newest commits behind. A push to the default branch also
costs the calls of a push, in the table above.

After each pass, the read of the rate limit of each installation costs no call, because GitHub counts no call for
`GET /rate_limit`. The poll holds its calls within the rate limit of each installation, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells: it spreads the calls left above the unused share of
the limit over the time to the reset, and it never starts a pass sooner than 15 seconds after the pass before ends. For
example, take a board with a GitHub App of 20 active repositories whose passes each count 60 calls, at the start of an
hour with all 5,000 calls of the limit left:

- The first pass after the start reads each repository for the first time, so it counts no call, and the poll waits 15
  seconds after it.
- After the second pass, 4,880 calls are left, 3,880 of them above the 1,000 that the poll leaves unused, and the reset
  is about 60 minutes away. The wait is 60 minutes × 60 ÷ 3,880, about 55 seconds, and the log says so.
- Each pass after it that counts 60 calls waits about as long. So the poll counts at most 4,000 calls in the hour, and
  1,000 stay for the backfill and for passes that find more changes.
- A pass that counts 20 calls waits about 18 seconds, and a pass that counts 10 calls waits 15 seconds.

In the local mode, the poll leaves one half of the limit of the token unused. For example, take a board of 5 active
repositories whose passes each count 25 calls, at the start of an hour with all 5,000 calls of the limit left. 2,500
calls are above one half of the limit, so the first wait is about 60 minutes × 25 ÷ 2,500, about 36 seconds, and the
poll counts at most 2,500 calls in the hour. With fewer calls left at the start of the hour, it counts fewer.

In each mode, the read of the rate limit one minute after the newest read that succeeded or failed costs no call,
because GitHub counts no call for `GET /rate_limit`, as [The Note of Failed Reads](#the-note-of-failed-reads) tells. A
board whose poll reads every 15 seconds makes no such read. With a GitHub App, the job of that read keeps its own
installation token for the first repository of the store, so it asks GitHub for 1 installation token each hour while it
reads.

The rate limit of an installation is at least 5,000 calls each hour, and GitHub gives more to an installation on an
organization with many repositories or users. All the repositories of one installation share its limit, so a team
with many repositories can use up the limit at its first start. In the poll mode, the poll then waits for the reset, as
[The Wait Between Two Passes](#the-wait-between-two-passes) tells. The token of a person in the local mode has a limit
of 5,000 calls each hour, which the other `gh` commands of that person share.

### A Backfill That Stops

A rate limit, or any other refusal of GitHub, stops the backfill of that repository. This includes a refusal of the read
of the pull requests, of a head commit or of its runs, a refusal of the read of the environments, of the deployments
or of a status other than the 403 and the 404 that [The Backfill](#the-backfill) tells, a refusal of the read of a
deploy job, of its run or of the workflow file of its run, other than the 404 that [The Backfill](#the-backfill) tells,
and a refusal of the read of the commit of a live deployment, of its runs, of their jobs, of its workflow files or of
its commits behind, other than the 404 and the 422 that [The Backfill](#the-backfill) tells, a refusal of the read of
the commit of a deployment that was live before, of its runs, of their jobs or of its workflow files, other than the 404
and the 422 that [The Backfill](#the-backfill) tells, and a refusal of the read of the branches of the runs, other than
the 404 that [The Backfill](#the-backfill) tells. A deploy job that the
backfill did not keep, and a live deployment whose commits behind the backfill did not keep, are read again by the next
backfill. In the local mode, the stop at one half of the rate limit of the
token stops it too, as [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells. The commits, runs and pull
requests and the deployments that the backfill kept stay in the store, and the backfill of the next repository starts.
The log names the repository, the number of commits, runs, open pull requests and deployments that the backfill kept,
and the cause. A read with no answer, or with an answer of 500 or above, also shows the note of failed reads on each
page, as [The Note of Failed Reads](#the-note-of-failed-reads) tells. For a rate limit, the cause tells the time when
the limit resets:

```
level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=12 runs=40 open_pull_requests=0 deployments=0 error="the token used up a rate limit of GitHub, which resets at 15:04:05 AEDT"
```

The server reads the repository again at the next start, after the next delivery that changes the repositories of an
installation, after the next read of the installations in the poll mode that adds a repository, after the worker or the
poll marks a repository to backfill, or after an hour. That read starts again from the first commit. It keeps each commit and pull
request again in place of the first copy, and each run and job at the newer state, as
[The Work of a Delivery](#the-work-of-a-delivery) tells. A stop of the server during a backfill ends the backfill with no
warning, and the next start reads the repository again.

A refusal of GitHub stops the backfill of a branch and the backfill of an opened commit in the same way, with a log
line of its own, and the backfiller goes on with the next branch, opened commit or repository, as
[The Backfill of a Branch](#the-backfill-of-a-branch) and
[The Backfill of an Opened Commit](#the-backfill-of-an-opened-commit) tell.

## Old Runs and Deliveries

In each mode, at start and every hour, the server deletes:

- Each run that GitHub created more than the days to keep runs before, with its jobs. `--keep-runs-days` sets the
  days, 90 when it is not given. A run created after that time stays, and so does each run of a commit that a
  deployment of the store names, as [The Store](#the-store) tells. The count of the log names only the runs that the
  deletion removed.
- Each delivery that the server received more than 14 days before, worked or not.

The commits, the workflow files, the pull requests and the deployments stay. The poll and the worker, for a run, a
push or a pull request, keep no run that GitHub created before the days to keep runs. The backfill keeps such a run only
for the commit of a live deployment and for the commit of the deployment that was live before it, and the worker and
the poll for a deployment status only for the commit of a live deployment. So a deleted run does not come back, except
in two cases. When a commit of which the store holds no run any more becomes the commit of a live deployment, for
example after a rollback, the backfill, the worker with webhooks, or the poll in the poll mode and the local mode, reads
all of its runs again. When such a commit is the commit of the deployment that was live before a live deployment, the
backfill reads all of its runs again. The deletion keeps
them while a deployment of the store names the commit. A commit that still holds a run gets no read of
its runs, so its deleted runs do not come back. The log tells the number of runs and of deliveries
that each deletion removed:

```
level=INFO msg="the server deleted old runs and deliveries" runs=31 deliveries=420
```

When the store cannot delete, the log tells the error, and the server tries again after an hour.

## Check the Health of the Board

The board answers two addresses for the tools of an operator, in each mode: `GET /health` says whether the board
works, and `GET /metrics` gives the numbers of the board in the text format of Prometheus. Neither address needs a
sign-in, and neither makes a call to GitHub.

### The Health Address

`GET /health` judges two parts of the board, the store and GitHub. It answers with a plain text body of one line for
each part, and each line says `ok` or what failed. The answer is 200 when both parts work, and 503 when one of them
fails:

| Part | Works when | Fails when |
| --- | --- | --- |
| `store` | The board reads the repositories of its store. | The read of the repositories of the store fails. |
| `github` | A read from GitHub succeeded in the last 10 minutes, or the store holds no repository. | More than 10 minutes passed since the newest successful read, and the store holds a repository. |

- A successful read is a success of [The Note of Failed Reads](#the-note-of-failed-reads): a status below 400, or 404,
  409 or 422, of the backfill, the worker, the poll, or the read of the rate limit after each minute with no other
  read. So a board with webhooks and no delivery still gets a successful read each minute while GitHub answers.
- While no read succeeded since the start of the board, the 10 minutes count from the start. So the part of GitHub
  works for the first 10 minutes after a start.
- A board whose store holds no repository reads nothing from GitHub: before the end of the setup, or with no
  installation. Its part of GitHub works at any time.
- When the read of the store fails, the board cannot tell whether the store holds a repository, so the part of GitHub
  judges by the time alone.
- A rate limit that stops the reads makes the board read nothing until the reset: the stop at one half of the rate
  limit in the local mode, the wait of the poll mode while one fifth of the limit or less is left, as
  [The Wait Between Two Passes](#the-wait-between-two-passes) tells, or a used-up limit with webhooks. With no other
  successful read, the part of GitHub fails 10 minutes after the newest successful read, also while calls are left. The health address does not tell a failed read apart from a
  refusal of the rate limit. The note of failed reads on the pages tells them apart.
- The part of GitHub judges all the reads of the board together. With a GitHub App of more than one installation,
  a successful read of one installation makes it work, also while the reads of another installation fail. The counter
  of failed reads of the metrics counts those failures.
- After GitHub answers again, the next successful read, for example the read of the rate limit a minute later, makes
  the answer 200 again.

The body when both parts work:

```
store: ok
github: ok
```

The body when no read succeeded in the last 10 minutes:

```
store: ok
github: no read from GitHub succeeded in the last 10 minutes
```

The body when the read of the store fails:

```
store: the board cannot read its store
github: ok
```

The body holds no text of an error. The health address writes no log line, because a probe comes every few seconds,
and the jobs of the board already log each error of the store, as the read of the rate limit does in
[The Note of Failed Reads](#the-note-of-failed-reads).

### The Metrics Address

`GET /metrics` answers 200 in the text format of Prometheus, version 0.0.4, with the content type
`text/plain; version=0.0.4; charset=utf-8`. Each line of a number follows its `# HELP` and `# TYPE` lines:

| Line | Type | Value |
| --- | --- | --- |
| `gh_pipeline_time_since_last_successful_read_seconds` | gauge | The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded. |
| `gh_pipeline_failed_reads_total` | counter | The reads from GitHub that failed since the start of the board. |
| `gh_pipeline_failed_webhook_deliveries_total` | counter | With a GitHub App, the requests to `/webhooks` after the end of the setup that the board did not answer with 202, since the start of the board. The local mode has no such line. |
| `gh_pipeline_rate_limit_remaining` | gauge | The calls that a rate limit of the board has left until its reset, from the newest answer of GitHub. With a GitHub App, one line for each installation, with the label `installation`. In the local mode, one line for the token of `gh`, with no label. |
| `gh_pipeline_rate_limit_reset_timestamp_seconds` | gauge | The time when that rate limit resets, in Unix seconds, from the newest answer of GitHub. One line for each line of the calls left, with the same label. |

- A successful read and a failed read are those of [The Note of Failed Reads](#the-note-of-failed-reads). A failed
  read is a read with no answer, also at the end of the timeout of the read, or a status of 500 or above. A failed
  read counts also while a rate limit stops the reads and while the note shows. An answer of 401, 403, 429 or another
  status from 400 to 499, a read that the board cancels, and a refusal of the rate limit add nothing.
- A failed delivery is a request to `POST /webhooks` that gets 401 for no valid signature, 413 for a payload above
  25 MB, 400 for a signed request with no delivery ID or no event, or 500 when the store cannot keep the delivery, as
  [The Signature](#the-signature) tells. GitHub records each of these as a failed delivery. A request with no valid
  signature counts also when GitHub did not send it, so a wrong webhook secret shows in the counter. A delivery that
  gets 202, also one whose ID the store already holds, adds nothing.
- A request before the end of the setup adds nothing, because GitHub sends the ping of the creation of the App before
  the board has the webhook secret, as [The Signature](#the-signature) tells.
- A delivery that never reaches the board, for example while the board is down or while GitHub cannot reach it, is not
  a failed delivery of the metrics: only GitHub knows of it. A board with webhooks asks GitHub to send it again, as
  [The Signature](#the-signature) tells. A delivery that the board keeps and the worker later skips is not a failed
  delivery either.
- The board keeps the numbers in its memory, so each counter starts at 0 at each start of the board.

The lines of a rate limit give the rate limits that the board reads the data of its repositories with:

- With a GitHub App, each installation of the App has its own rate limit, because all the repositories of one
  installation share one limit. In the local mode, the board has one rate limit, the one of the token that `gh` holds
  for the host.
- The board learns each number from the `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` headers
  of the answers of GitHub to the reads that it makes anyway: the reads of the backfill, the worker, the poll, a
  comparison of two rows of the environments page, a find of the form of the page of a repository, and the read of the
  rate limit after each minute with no other read. A read of the metrics makes no call to GitHub, and the
  board makes no read to learn a rate limit.
- The App as itself, the read of the installations and the user token of each viewer give no line: the list of the
  installations of the App, the list of the repositories of each installation in the poll mode, the request for an
  installation token, the tries of the webhook, the sign-in and the list of the repositories of a viewer.
- A rate limit shows from its first answer with the headers. A rate limit that no answer gave since the start has no
  line, so after a start, the metrics give no line of a rate limit until the board reads from GitHub.
- A rate limit keeps the numbers of its newest answer until the next start of the board, also after its reset. A time
  of the reset in the past means that no answer came for that rate limit since the reset.
- An answer of 401 gives no numbers, because GitHub gives the answer of a refused token the rate limit of a request with
  no token. A GitHub Enterprise Server with no rate limit sends no such header, so it gives no line. The headers give
  the primary rate limit only, so no line gives the secondary rate limit of GitHub.
- In the local mode, a read that the stop at one half of the rate limit refuses sends no request and gets no answer, so
  the lines keep the numbers of the newest answer until the reset, as
  [The Reads of the Local Mode](#the-reads-of-the-local-mode) tells.
- The label `installation` holds the ID of an installation, a number that names no account and no repository. The
  lines are in the order of the IDs.

An answer of a board with a GitHub App of two installations:

```
# HELP gh_pipeline_time_since_last_successful_read_seconds The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded.
# TYPE gh_pipeline_time_since_last_successful_read_seconds gauge
gh_pipeline_time_since_last_successful_read_seconds 42
# HELP gh_pipeline_failed_reads_total The reads from GitHub that failed since the start of the board.
# TYPE gh_pipeline_failed_reads_total counter
gh_pipeline_failed_reads_total 3
# HELP gh_pipeline_failed_webhook_deliveries_total The requests to /webhooks after the end of the setup that the board did not answer with 202, since the start of the board.
# TYPE gh_pipeline_failed_webhook_deliveries_total counter
gh_pipeline_failed_webhook_deliveries_total 1
# HELP gh_pipeline_rate_limit_remaining The calls that the rate limit of each installation has left until its reset, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_remaining gauge
gh_pipeline_rate_limit_remaining{installation="52817394"} 4880
gh_pipeline_rate_limit_remaining{installation="61029384"} 4990
# HELP gh_pipeline_rate_limit_reset_timestamp_seconds The time when the rate limit of each installation resets, in Unix seconds, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_reset_timestamp_seconds gauge
gh_pipeline_rate_limit_reset_timestamp_seconds{installation="52817394"} 1795586400
gh_pipeline_rate_limit_reset_timestamp_seconds{installation="61029384"} 1795587300
```

An answer of a board in the local mode:

```
# HELP gh_pipeline_time_since_last_successful_read_seconds The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded.
# TYPE gh_pipeline_time_since_last_successful_read_seconds gauge
gh_pipeline_time_since_last_successful_read_seconds 12
# HELP gh_pipeline_failed_reads_total The reads from GitHub that failed since the start of the board.
# TYPE gh_pipeline_failed_reads_total counter
gh_pipeline_failed_reads_total 0
# HELP gh_pipeline_rate_limit_remaining The calls that the rate limit of the token of gh has left until its reset, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_remaining gauge
gh_pipeline_rate_limit_remaining 3120
# HELP gh_pipeline_rate_limit_reset_timestamp_seconds The time when the rate limit of the token of gh resets, in Unix seconds, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_reset_timestamp_seconds gauge
gh_pipeline_rate_limit_reset_timestamp_seconds 1795586400
```

A scrape config of Prometheus for a board with a public address:

```yaml
scrape_configs:
  - job_name: gh-pipeline
    scheme: https
    static_configs:
      - targets: ["board.example.com"]
```

Prometheus reads `/metrics` when the config gives no `metrics_path`. For a board in the local mode, the target is the
listen address, for example `127.0.0.1:8080`, with `scheme: http`.

### What the Two Addresses Show

- Both addresses need no sign-in, before and after the setup, so a tool of an operator reads them with no account.
  Only the two exact paths are free of the sign-in, as [Sign In to the Board](#sign-in-to-the-board) tells.
- Neither address shows a repository name, an account, a host, a token, a delivery ID or data of a commit. A line of a
  rate limit names an installation by its ID only. So a board with a public address gives away nothing about its
  repositories: a reader learns only whether the board works and the numbers above, which tell how many installations
  the board reads with and how many calls each has left.
- Neither address makes a call to GitHub. Each answer comes from the memory of the board, and the health address also
  reads the repositories of the store. The numbers of a rate limit come from the answers to the reads that the board
  makes anyway. So a probe every few seconds uses no call of a rate limit, and a slow GitHub does not make a probe
  wait.
- In the local mode, both addresses answer only at the loopback address, as every path of the local mode does. A
  request with another host gets 403.

With a public address, a proxy in front of the board can keep the two addresses from the internet, and the tools of
the operator then read the listen address of the board from the private network. For example, with Caddy:

```
board.example.com {
	@operator path /health /metrics
	respond @operator 404
	reverse_proxy 127.0.0.1:8080
}
```
