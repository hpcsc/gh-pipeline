package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/cli/go-gh/v2/pkg/term"
	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/cli/version"
	"github.com/hpcsc/gh-pipeline/internal/cli/watch"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/urfave/cli/v3"
)

var errFailedOrCancelled = errors.New("a run of the watched pipeline failed or was cancelled")

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	switch err := newCommand(stdout, stderr).Run(ctx, args); {
	case errors.Is(err, errFailedOrCancelled):
		return 1
	case err != nil:
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}

	return 0
}

func newCommand(stdout, stderr io.Writer) *cli.Command {
	return &cli.Command{
		Name:                  "gh-pipeline",
		Usage:                 "print the pipeline of the commit that a ref names",
		Version:               version.Current(),
		EnableShellCompletion: true,
		Writer:                stdout,
		ErrWriter:             stderr,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "repo",
				Aliases: []string{"R"},
				Usage:   "select another repository using the [HOST/]OWNER/REPO format",
				Sources: cli.EnvVars("GH_REPO"),
			},
			&cli.IntFlag{
				Name:  "pr",
				Usage: "select the pull request with this number, and print the pipeline of its merge commit after the merge, else of its newest head commit",
			},
			&cli.BoolFlag{
				Name:  "watch",
				Usage: "show the pipeline again every 15 seconds until it ends, then print its result; exit with 1 when a run failed or was cancelled",
			},
			&cli.BoolFlag{
				Name:  "json",
				Usage: "print the pipeline as one JSON document; with --watch, print it once when the pipeline ends",
			},
			&cli.StringFlag{
				Name:    "jq",
				Aliases: []string{"q"},
				Usage:   "filter the JSON document with a jq expression; needs --json",
			},
			&cli.StringFlag{
				Name:    "template",
				Aliases: []string{"t"},
				Usage:   "format the JSON document with a Go template; needs --json",
			},
		},
		Arguments: []cli.Argument{
			&cli.StringArg{Name: "argument"},
		},
		Action: printPipeline,
		Commands: []*cli.Command{
			newServeCommand(),
			newVersionCommand(),
		},
	}
}

const (
	localListen  = "127.0.0.1:8080"
	publicListen = ":8080"
)

func newServeCommand() *cli.Command {
	return &cli.Command{
		Name:      "serve",
		Usage:     "start the board, the server that shows the pipelines of repositories; with no public address, the board starts in the local mode, for the person at this machine, with no GitHub App and no sign-in, and shows the repositories that the arguments name, and with no repository, the repository of -R, GH_REPO or the local clone",
		ArgsUsage: "[[HOST/]OWNER/REPO...]",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:        "data",
				Usage:       "the folder that holds the store of the board, and with a public address the credentials of its GitHub App",
				DefaultText: "the folder gh-pipeline in the cache folder of the account in the local mode, and none with a public address",
				Sources:     cli.EnvVars("GH_PIPELINE_DATA"),
			},
			&cli.StringFlag{
				Name:    "public-address",
				Usage:   "the https address at which the browsers of the team reach the board, for example https://board.example.com; with webhooks, GitHub must reach it too",
				Sources: cli.EnvVars("GH_PIPELINE_PUBLIC_ADDRESS"),
			},
			&cli.StringFlag{
				Name:        "listen",
				Usage:       "the address on which the server answers HTTP; in the local mode, a loopback address",
				DefaultText: localListen + " in the local mode, and " + publicListen + " with a public address",
				Sources:     cli.EnvVars("GH_PIPELINE_LISTEN"),
			},
			&cli.IntFlag{
				Name:    "keep-runs-days",
				Usage:   "the number of days that the board keeps a run, from the time when GitHub created it",
				Value:   90,
				Sources: cli.EnvVars("GH_PIPELINE_KEEP_RUNS_DAYS"),
			},
			&cli.BoolFlag{
				Name:    "poll",
				Usage:   "learn of changes by polls of GitHub, not from webhooks, for a board whose public address GitHub cannot reach",
				Sources: cli.EnvVars("GH_PIPELINE_POLL"),
			},
		},
		Action: serve,
	}
}

func newVersionCommand() *cli.Command {
	return &cli.Command{
		Name:  "version",
		Usage: "print the tag gh-pipeline was built from, or its commit when it has no tag",
		Action: func(_ context.Context, cmd *cli.Command) error {
			_, err := fmt.Fprintln(cmd.Root().Writer, version.Current())
			return err
		},
	}
}

func printPipeline(ctx context.Context, cmd *cli.Command) error {
	terminal := terminalOf(cmd.Root().Writer)
	filter, err := newFilter(cmd, terminal)
	if err != nil {
		return err
	}

	number, err := pullRequestNumber(cmd)
	if err != nil {
		return err
	}

	argument := cmd.StringArg("argument")
	selected := cmd.String("repo")
	var repo repository.Repository
	var ref string
	if isURL(argument) {
		repo, number, err = pullRequestOfURL(argument)
	} else {
		ref = argument
		repo, err = findRepository(selected)
	}
	if err != nil {
		return err
	}

	host := auth.NormalizeHostname(repo.Host)
	httpClient, err := sessionHTTPClient(host)
	if err != nil {
		return err
	}

	client, err := github.NewClient(httpClient, host, repo.Owner, repo.Name)
	if err != nil {
		return err
	}

	var commit pipeline.Commit
	var pullRequest *pipeline.SelectedPullRequest
	switch {
	case number != 0:
		pullRequest, commit, err = readSelectedPullRequest(ctx, client, number)
	case ref != "":
		commit, err = client.Commit(ctx, ref)
	case selected != "":
		commit, err = newestCommitOfDefaultBranch(ctx, client)
	default:
		commit, err = headCommit(ctx, client)
	}
	if err != nil {
		return err
	}

	read := func(ctx context.Context) (pipeline.Pipeline, error) {
		return readPipeline(ctx, client, commit, pullRequest)
	}
	if cmd.Bool("watch") {
		watched, err := newWatch(cmd, read, filter, terminal).Run(ctx)
		if err != nil {
			return err
		}
		if result, _ := watched.Result(); result == pipeline.Failure || result == pipeline.Cancelled {
			return errFailedOrCancelled
		}
		return nil
	}

	pipelineOfCommit, err := read(ctx)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return filter.Write(cmd.Root().Writer, pipelineOfCommit)
	}
	return text.Write(cmd.Root().Writer, pipelineOfCommit, time.Now(), colorsOf(terminal))
}

func newFilter(cmd *cli.Command, terminal *document.Terminal) (document.Filter, error) {
	jq, template := cmd.IsSet("jq"), cmd.IsSet("template")
	switch {
	case jq && !cmd.Bool("json"):
		return document.Filter{}, errors.New("--jq filters the JSON document, so it needs --json")
	case template && !cmd.Bool("json"):
		return document.Filter{}, errors.New("--template formats the JSON document, so it needs --json")
	case jq && template:
		return document.Filter{}, errors.New("give --jq or --template, not both")
	case jq:
		return document.JQFilter(cmd.String("jq"), terminal)
	case template:
		return document.TemplateFilter(cmd.String("template"), terminal)
	default:
		return document.Filter{}, nil
	}
}

func terminalOf(out io.Writer) *document.Terminal {
	file, isFile := out.(*os.File)
	if os.Getenv("GH_FORCE_TTY") == "" && !(isFile && term.IsTerminal(file)) {
		return nil
	}
	width, _, err := term.FromEnv().Size()
	if err != nil {
		width = 80
	}
	return &document.Terminal{Width: width, Color: !term.IsColorDisabled()}
}

func colorsOf(terminal *document.Terminal) text.Colors {
	if terminal != nil && terminal.Color {
		return text.TerminalColors
	}
	return text.NoColors
}

func newWatch(cmd *cli.Command, read func(context.Context) (pipeline.Pipeline, error), filter document.Filter, terminal *document.Terminal) *watch.Watch {
	out, errOut := cmd.Root().Writer, cmd.Root().ErrWriter
	if cmd.Bool("json") {
		return watch.AsJSON(read, filter, out, errOut)
	}
	if terminal != nil {
		return watch.InTerminal(read, out, colorsOf(terminal))
	}
	return watch.OutsideTerminal(read, out, errOut)
}

func readPipeline(ctx context.Context, client *github.Client, commit pipeline.Commit, pullRequest *pipeline.SelectedPullRequest) (pipeline.Pipeline, error) {
	runs, err := client.Runs(ctx, commit.SHA, time.Time{})
	if err != nil {
		return pipeline.Pipeline{}, err
	}
	runs, err = runsWithWorkflowFiles(ctx, client, commit.SHA, runs)
	if err != nil {
		return pipeline.Pipeline{}, err
	}

	var pushedWith *pipeline.Commit
	if len(runs) == 0 {
		pushedWith, err = client.PushedWith(ctx, commit.SHA)
		if err != nil {
			return pipeline.Pipeline{}, err
		}
	}

	pipelineOfCommit := pipeline.New(commit, runs, pushedWith)
	pipelineOfCommit.SelectedPullRequest = pullRequest
	return pipelineOfCommit, nil
}

func serve(ctx context.Context, cmd *cli.Command) error {
	config := server.Config{
		DataFolder:    cmd.String("data"),
		PublicAddress: cmd.String("public-address"),
		Listen:        cmd.String("listen"),
		KeepRunsDays:  cmd.Int("keep-runs-days"),
		Log:           slog.New(slog.NewTextHandler(cmd.Root().ErrWriter, nil)),
		HTTPClient:    &http.Client{},
		Poll:          cmd.Bool("poll"),
	}
	names := cmd.Args().Slice()
	if !config.InLocalMode() && len(names) > 0 {
		return fmt.Errorf("a board with a GitHub App shows the repositories of the installations of its App, and not %s: remove the names, or start the board with no public address", strings.Join(names, ", "))
	}
	defaultListen := publicListen
	if config.InLocalMode() {
		defaultListen = localListen
	}
	if !cmd.IsSet("listen") {
		config.Listen = defaultListen
	}
	if config.DataFolder == "" && !config.InLocalMode() {
		return errors.New("gh-pipeline serve needs a data folder: give --data or set GH_PIPELINE_DATA")
	}
	if config.DataFolder == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return fmt.Errorf("gh-pipeline serve finds no cache folder of the account for the data of the board: give --data or set GH_PIPELINE_DATA: %w", err)
		}
		config.DataFolder = filepath.Join(cache, "gh-pipeline")
	}
	if config.Listen == "" {
		return fmt.Errorf("gh-pipeline serve needs a listen address: give --listen or set GH_PIPELINE_LISTEN, or unset GH_PIPELINE_LISTEN for %s", defaultListen)
	}
	if config.InLocalMode() {
		if err := config.CheckLocalMode(); err != nil {
			return explainRefusedStart(err)
		}
		named, err := namedRepositories(names, cmd.String("repo"))
		if err != nil {
			return err
		}
		if config.Host, err = hostOfAll(named); err != nil {
			return err
		}
		config.HTTPClient = httpClientWithNoToken()
		config.ReadToken = tokenOfGH
		atStart := github.NewSession(config.Host, config.ReadToken, func() {})
		if config.Repositories, err = readRepositoriesOfLocalMode(ctx, atStart, config.HTTPClient, config.Host, named); err != nil {
			return err
		}
	}

	board, err := server.New(config)
	if err != nil {
		return explainRefusedStart(err)
	}
	return errors.Join(board.Run(ctx), board.Close())
}

func explainRefusedStart(err error) error {
	switch {
	case errors.Is(err, server.ErrKeepRunsDays):
		return fmt.Errorf("%w: give --keep-runs-days or set GH_PIPELINE_KEEP_RUNS_DAYS to a number in that range, or unset GH_PIPELINE_KEEP_RUNS_DAYS for 90", err)
	case errors.Is(err, server.ErrNoWebhookSecret):
		return fmt.Errorf(`%w: start the board in the poll mode with --poll or GH_PIPELINE_POLL=true, or give the App a webhook as "After a Restart" in docs/server.md tells`, err)
	case errors.Is(err, server.ErrListenNotLoopback):
		return fmt.Errorf("%w: give --listen with a loopback address, or give the board an address with --public-address", err)
	case errors.Is(err, server.ErrNeedsPublicAddress):
		return fmt.Errorf("%w: give --public-address or set GH_PIPELINE_PUBLIC_ADDRESS", err)
	default:
		return err
	}
}

func findRepository(selected string) (repository.Repository, error) {
	if selected != "" {
		return repository.Parse(selected)
	}

	repo, err := repository.Current()
	if err != nil {
		return repository.Repository{}, fmt.Errorf("run the command in a local clone of a GitHub repository, or select the repository with -R [HOST/]OWNER/REPO: %w", err)
	}
	return repo, nil
}

func readRepositoriesOfLocalMode(ctx context.Context, session *github.Session, httpClient *http.Client, host string, named []repository.Repository) ([]github.Repository, error) {
	var repositories []github.Repository
	for _, repo := range named {
		read, err := readRepository(ctx, session, httpClient, host, repo)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(repositories, func(kept github.Repository) bool { return kept.ID == read.ID }) {
			repositories = append(repositories, read)
		}
	}
	return repositories, nil
}

func namedRepositories(names []string, selected string) ([]repository.Repository, error) {
	if len(names) == 0 && selected == "" {
		repo, err := repository.Current()
		if err != nil {
			return nil, fmt.Errorf("run gh-pipeline serve in a local clone of a GitHub repository, or name the repositories of the board as [HOST/]OWNER/REPO: %w", err)
		}
		return []repository.Repository{repo}, nil
	}
	if len(names) == 0 {
		names = []string{selected}
	}

	var named []repository.Repository
	for _, name := range names {
		repo, err := repository.Parse(name)
		if err != nil {
			return nil, fmt.Errorf("the repository %q is not in the form [HOST/]OWNER/REPO: %w", name, err)
		}
		named = append(named, repo)
	}
	return named, nil
}

func hostOfAll(named []repository.Repository) (string, error) {
	host := auth.NormalizeHostname(named[0].Host)
	for _, repo := range named[1:] {
		if other := auth.NormalizeHostname(repo.Host); other != host {
			return "", fmt.Errorf("%s/%s is on %s and %s/%s is on %s, and one board of the local mode shows the repositories of one host: start one board for each host, each with its own --listen and --data", named[0].Owner, named[0].Name, host, repo.Owner, repo.Name, other)
		}
	}
	return host, nil
}

func readRepository(ctx context.Context, session *github.Session, httpClient *http.Client, host string, repo repository.Repository) (github.Repository, error) {
	client, err := session.Client(httpClient, repo.Owner, repo.Name)
	if err != nil {
		return github.Repository{}, err
	}

	read, err := client.Repository(ctx)
	switch {
	case errors.Is(err, github.ErrNotFound):
		return github.Repository{}, fmt.Errorf("%w: run gh auth login --hostname %s with an account that can read it", err, host)
	case errors.Is(err, github.ErrForbidden):
		return github.Repository{}, fmt.Errorf("the board cannot read the repository %s/%s on %s: %w: run gh auth login --hostname %s with an account that can read it", repo.Owner, repo.Name, host, err, host)
	case errors.Is(err, github.ErrTokenRefused):
		return github.Repository{}, fmt.Errorf("the board cannot read the repository %s/%s on %s: %w: run gh auth login --hostname %s", repo.Owner, repo.Name, host, err, host)
	case err != nil:
		return github.Repository{}, fmt.Errorf("the board cannot read the repository %s/%s on %s: %w", repo.Owner, repo.Name, host, err)
	}
	return read, nil
}

func newestCommitOfDefaultBranch(ctx context.Context, client *github.Client) (pipeline.Commit, error) {
	branch, err := client.DefaultBranch(ctx)
	if err != nil {
		return pipeline.Commit{}, err
	}

	return client.Commit(ctx, branch)
}

func headCommit(ctx context.Context, client *github.Client) (pipeline.Commit, error) {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", "HEAD^{commit}").Output()
	if err != nil {
		return pipeline.Commit{}, errors.New("the local clone has no commit at HEAD: give a ref, or select a repository with -R")
	}

	head := strings.TrimSpace(string(out))
	commit, err := client.Commit(ctx, head)
	if errors.Is(err, github.ErrUnknownRef) {
		return pipeline.Commit{}, fmt.Errorf("the commit %s at HEAD is not on GitHub: push it, then run the command again", pipeline.Commit{SHA: head}.ShortSHA())
	}
	return commit, err
}
