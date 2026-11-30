# Set Up the Board for a Team

This guide starts the board on a server, creates the GitHub App of the board, and installs the App on the
repositories of a team. At the end, each person of the team signs in with GitHub and sees the pipelines of the
repositories that they can read.

[The gh-pipeline Server](server.md) tells each step in full. To run the board on your own machine with no GitHub App,
see [The Local Mode](server.md#the-local-mode).

## What You Need

- A Linux host with Docker, or a Linux or macOS host for the binary. The server does not run on Windows.
- The public address of the board: an https address that the browsers of the team reach, for example
  `https://board.example.com`.
- A proxy that holds the certificate of the public address. The server answers plain HTTP only.
- An account on github.com. The setup creates the App on github.com.
- To create the App for an organization, you must be an owner or an App manager of that organization.

Select how the board learns of changes:

| GitHub can reach the public address | The board learns of changes | Start the server |
| --- | --- | --- |
| Yes | From webhooks | Without `--poll` |
| No, for example a board inside a private network | By polls of GitHub | With `--poll`, or with `GH_PIPELINE_POLL=true` |

In both modes, the browsers of the team must reach the public address, because GitHub sends each browser back to it
after the setup and after each sign-in. You can change the mode later with no loss of data, as
[Move a Board Between Webhooks and Polls](server.md#move-a-board-between-webhooks-and-polls) tells.

## 1. Start the Server

Start the container image:

```shell
docker run --detach --name gh-pipeline --restart unless-stopped --stop-timeout 30 \
  --env GH_PIPELINE_PUBLIC_ADDRESS=https://board.example.com \
  --volume gh-pipeline-data:/data \
  --publish 127.0.0.1:8080:8080 \
  ghcr.io/hpcsc/gh-pipeline:latest
```

- For the poll mode, add `--env GH_PIPELINE_POLL=true`.
- The volume `gh-pipeline-data` holds the credentials of the App and the store. Keep it. A board with a new volume
  needs a new setup.
- `--publish 127.0.0.1:8080:8080` lets only the host reach the server. The proxy of the next step sends each request
  to it.
- To use a folder of the host in place of the volume, give the folder to the user `65532`, as
  [Start the Board From the Image](server.md#start-the-board-from-the-image) tells.

Or download the binary for the host and start it:

```shell
gh release download --repo hpcsc/gh-pipeline --pattern gh-pipeline-linux-amd64 --output gh-pipeline
chmod +x gh-pipeline
./gh-pipeline serve --data /var/lib/gh-pipeline --public-address https://board.example.com
```

For the poll mode, add `--poll`. The server listens on `:8080`. It creates the data folder with mode `0700` when the
folder does not exist. [Start the Board](server.md#start-the-board) lists the other flags.

## 2. Put a Proxy in Front of the Server

The proxy holds the certificate of the public address and sends each request to the server. For example, with
[Caddy](https://caddyserver.com/):

```
board.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

- Set up the proxy before the next step. At the end of the setup, GitHub sends your browser back to the public
  address.
- The proxy must send the stream of updates of a page with no buffer. Caddy does this. nginx does this too, because
  the server sends the header `X-Accel-Buffering: no`.
- A proxy that closes an idle connection must wait more than 15 seconds.

## 3. Create the GitHub App

1. Get the setup link from the log of the server. With the container image, run `docker logs gh-pipeline`:

   ```
   level=INFO msg="open the setup link to create the GitHub App of the board" setup_link=https://board.example.com/setup/QFA2NQIOXTOMHCLSBCVKNXKYVO
   ```

   The setup link changes at each start of the server. Use the link of the last start.
2. Open the setup link in your browser. The page shows the button **Create the GitHub App** and a field for the
   organization that owns the App.
3. Type the organization of the team. To create the App for your own account, leave the field empty.
4. Click **Create the GitHub App**.
5. GitHub shows the App that the board asks for. Create the App on GitHub.
6. GitHub sends your browser back to the board. The page shows the name of the App, the account that owns it, and
   the install link.

GitHub installs a private App only on the account that owns it. An App of your own account can go only on your own
repositories, so give the organization of the team.

The server writes the credentials of the App to `app.json` in the data folder. The setup stays after a restart, and
the server writes no setup link again.

The App is private, and it changes nothing in a repository. Its name is `gh-pipeline` and the host of the public
address, for example `gh-pipeline board.example.com`. It has these permissions:

| Permission | Access |
| --- | --- |
| Actions | Read |
| Contents | Read |
| Deployments | Read |
| Pull requests | Read |
| Metadata | Read |

With webhooks, GitHub sends the events `workflow_run`, `workflow_job`, `push`, `deployment_status` and
`pull_request` to `/webhooks` at the public address. In the poll mode, the App has its webhook turned off.

When the return from GitHub fails, the page shows why. GitHub keeps the App that it created, and the board does not
use it. Delete that App, then open the setup link again:

1. In the settings of the account that owns the App, open **Developer settings**, then **GitHub Apps**, then the App.
2. Under **Advanced**, click **Delete GitHub App**.

## 4. Install the App

1. Click the install link on the page of the return.
2. On GitHub, select the repositories of the team, and install the App.
3. GitHub sends your browser back to the board.

The board then reads the last 50 commits of the default branch of each repository, with their runs, the pull
requests and the deployments. This read is the backfill, and the log of the server tells the backfill of each
repository. With webhooks, a repository joins the board when its `installation` webhook comes. In the poll mode, a
repository joins the board within a minute.

To add or remove repositories later, change the installation of the App on GitHub. After a sign-in, the page
`/setup` of the board shows the install link.

## 5. Sign In

Open the public address, for example `https://board.example.com`. The board sends you to GitHub. The first time,
GitHub asks you to authorize the App. Then the page `/` lists the repositories of the installations of the App.

- Each person of the team signs in with their own GitHub account.
- A person sees only the repositories that GitHub lists for them, so a person sees no repository that they cannot
  read on GitHub.
- A new install, or a new permission of a person, shows on the list within 10 minutes.
- A sign-in ends after 8 hours, when the user token of GitHub expires. It also ends when the server stops.

## Keep the Board

- **Backup:** the data folder holds `app.json`, the credentials of the App, and `board.db`, the store. A copy of the
  data folder after the server stops is a whole backup. `app.json` holds the private key of the App, so keep the
  copy private.
- **Upgrade:** start the new image or binary with the same data folder. The setup and the store stay. When the new
  version has new tables in the store, the board reads each repository from GitHub again. An older version does not
  start on the store of a newer version.
- **Webhooks or polls:** [Move a Board Between Webhooks and Polls](server.md#move-a-board-between-webhooks-and-polls)
  tells how to change the mode.
- **Another App:** [Start the Setup Again](server.md#start-the-setup-again) tells how to replace the App.

## When Something Goes Wrong

| What you see | Cause | What to do |
| --- | --- | --- |
| The log has no setup link. | The data folder holds `app.json`, so the setup is done. | Open the public address and sign in. |
| The setup page has no button. | The address has no value of the setup link, or the value of an earlier start. | Open the setup link of the last start. |
| The container stops at once. | The image has no public address, so the server starts in the local mode. The local mode refuses the listen address `:8080`. | Give `GH_PIPELINE_PUBLIC_ADDRESS`. |
| The start stops, and the message says that the server cannot write to the data folder. | A folder of the host belongs to another user. | Give the folder to the user `65532`. |
| The start stops, and the message says that `app.json` holds no webhook secret. | The setup ran in the poll mode, and the server starts with webhooks. | Start the server with `--poll`, or give the App a webhook as [After a Restart](server.md#after-a-restart) tells. |
| The list of repositories is empty. | The App is not on the repositories, or you cannot read them on GitHub. | Install the App on the repositories. The list changes within 10 minutes. |
| A page changes only after a reload. | The proxy keeps the stream of updates in a buffer. | Turn off the buffer of the proxy for the board. |
