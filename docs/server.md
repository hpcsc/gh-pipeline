# The gh-pipeline Server

`gh-pipeline serve` starts the board: the server that shows the pipelines of the repositories of a team. The
server is the same binary as the CLI, `gh-pipeline`. [The design](design.md#the-server) tells how the server works.

The server runs on Linux and macOS. It does not run on Windows, because it checks the Unix mode of its credentials
file.

## Start the Board

```shell
gh-pipeline serve --data /var/lib/gh-pipeline --public-address https://board.example.com
```

| Flag | Variable | Default | Value |
| --- | --- | --- | --- |
| `--data` | `GH_PIPELINE_DATA` | None. The command needs it. | The data folder. It holds the credentials file of the GitHub App of the board. |
| `--public-address` | `GH_PIPELINE_PUBLIC_ADDRESS` | None. The command needs it. | The https address at which GitHub and the browsers of the team reach the board, for example `https://board.example.com`. |
| `--listen` | `GH_PIPELINE_LISTEN` | `:8080` | The address on which the server answers HTTP. |

A flag wins over its variable. `gh-pipeline serve --help` lists the flags. An empty `GH_PIPELINE_LISTEN` stops the
start: unset it to get the default.

- The server creates a data folder that does not exist, with mode `0700`. The start stops when the server cannot
  create the data folder or write to it.
- The public address starts with `https://` and has a host, with a port or without one. It has no path, no query
  and no fragment: `https://example.com/board` is refused. Each address that the server sends to a browser or to
  GitHub starts with the public address, never with the host of a request.
- The start stops with a message when a value is missing or wrong, or when another process uses the listen
  address. The command then exits with 1.
- An interrupt (`Ctrl-C`) or a terminate signal (`SIGTERM`) stops the server. The server first lets the requests in
  progress end, for up to 20 seconds. The command then exits with 0, or with 1 when a request is still in progress
  after the 20 seconds.

### The Proxy in Front of the Server

The server answers plain HTTP. It does not get or renew a certificate. A proxy in front of the server holds the
certificate of the public address and sends each request to the listen address. For example, with
[Caddy](https://caddyserver.com/):

```
board.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

GitHub sends the webhooks of the App to the public address, so GitHub must reach it from the internet.

## Set Up the GitHub App

The board reads GitHub through its own GitHub App. The setup page creates the App with one button.

1. Start the server. Before the setup, the server writes the setup link to its log:

   ```
   level=INFO msg="open the setup link to create the GitHub App of the board" setup_link=https://board.example.com/setup/QFA2NQIOXTOMHCLSBCVKNXKYVO
   ```

   The setup link is the address of the setup page with a random value. The value changes at each start.
2. Open the setup link. The page has one button, **Create the GitHub App**, and a field for the organization that
   owns the App. Without the value of the setup link, the setup page has no button. Every page of the server is open
   to anyone who reaches the public address, so only the person with the server log can create the App.
3. Give the organization of your team, or leave the field empty. Then click the button.
4. GitHub shows the App that the board asks for. Create it on GitHub. GitHub then sends your browser back to the
   board, and the server gets the credentials of the App.
5. The setup page shows the name of the App, the account that owns it, and a link that installs the App. Install
   the App on the repositories of the team.

### The Organization That Owns the App

GitHub installs a private App only on the account that owns it. Give the organization of the team, so that the App
can go on the repositories of that organization. You must be an owner or an App manager of the organization to
create an App for it. With an empty field, GitHub creates the App for your own account, and the App can go only on
your own repositories.

An organization name has only letters, digits and hyphens. The page refuses another name, or a form larger than
4 KiB, and sends nothing to GitHub.

### The App

The App is private. Its name is `gh-pipeline` and the host of the public address, for example
`gh-pipeline board.example.com`, cut to the 34 characters that GitHub allows. It reads, and it cannot change
anything on GitHub:

| Permission | Access |
| --- | --- |
| Actions | Read |
| Contents | Read |
| Deployments | Read |
| Pull requests | Read |
| Metadata | Read |

GitHub sends the webhooks `workflow_run`, `workflow_job`, `push`, `deployment_status` and `pull_request` to
`/webhooks` at the public address. GitHub sends a browser back to these addresses at the public address:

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

## The Credentials File

The server writes the credentials of the App to `app.json` in the data folder, with mode `0600`: only the user of
the server can read it. The file holds the ID, the slug, the name and the owner of the App, its client ID, its
client secret, its webhook secret and its private key. The server writes the file in one step, so a stop during the
write leaves no file or the whole file. No page and no log line of the server holds the client secret, the webhook
secret or the private key.

## After a Restart

At each start, the server reads `app.json`. When the file is there, the setup stays: the server writes no setup
link to its log, and the setup page shows the App and its install link, with no button.

The start stops with a message that names the file when:

- The group or other users can open the file. Give it mode `0600`, for example with
  `chmod 600 /var/lib/gh-pipeline/app.json`.
- The file does not hold a whole set of credentials. Start the setup again.

## Start the Setup Again

The server keeps the App of the first setup. To use another App:

1. Stop the server.
2. Delete the App on GitHub. In the settings of the account that owns the App, open **Developer settings**, then
   **GitHub Apps**, then the App. **Delete GitHub App** is under **Advanced**.
3. Delete `app.json` from the data folder.
4. Start the server, and open the new setup link from its log.

A return from GitHub after the setup ended changes no file. GitHub keeps the App of that return until you delete it
in the same way.
