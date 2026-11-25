package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/cli/version"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/urfave/cli/v3"
)

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if err := newCommand(stdout, stderr).Run(ctx, args); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}

	return 0
}

func newCommand(stdout, stderr io.Writer) *cli.Command {
	return &cli.Command{
		Name:                  "gh-pipeline",
		Usage:                 "print the commit that a ref names",
		Version:               version.Current(),
		EnableShellCompletion: true,
		Writer:                stdout,
		ErrWriter:             stderr,
		Arguments: []cli.Argument{
			&cli.StringArg{Name: "ref", UsageText: "<ref>", Required: true},
		},
		Action: printCommitLine,
		Commands: []*cli.Command{
			newVersionCommand(),
		},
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

func printCommitLine(ctx context.Context, cmd *cli.Command) error {
	repo, err := repository.Current()
	if err != nil {
		return fmt.Errorf("find the repository: %w", err)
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

	commit, err := client.Commit(ctx, cmd.StringArg("ref"))
	if err != nil {
		return err
	}

	return text.Write(cmd.Root().Writer, commit)
}
