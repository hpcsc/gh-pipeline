package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/urfave/cli/v3"
)

func pullRequestNumber(cmd *cli.Command) (int, error) {
	if !cmd.IsSet("pr") {
		return 0, nil
	}
	if cmd.StringArg("ref") != "" {
		return 0, errors.New("the command takes a ref or --pr, not both: give one of them")
	}
	number := cmd.Int("pr")
	if number < 1 {
		return 0, fmt.Errorf("the number of a pull request is 1 or more, not %d", number)
	}
	return number, nil
}

func commitOfPullRequest(ctx context.Context, client *github.Client, number int) (pipeline.Commit, error) {
	pullRequest, err := client.SelectedPullRequest(ctx, number)
	if err != nil {
		return pipeline.Commit{}, err
	}

	return client.Commit(ctx, pullRequest.PipelineSHA())
}
