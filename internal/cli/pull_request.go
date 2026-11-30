package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/urfave/cli/v3"
)

var pathOfPullRequest = regexp.MustCompile(`^/([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)/pull/([0-9]+)(?:/.*)?$`)

func pullRequestNumber(cmd *cli.Command) (int, error) {
	if !cmd.IsSet("pr") {
		return 0, nil
	}
	if cmd.StringArg("argument") != "" {
		return 0, errors.New("the command takes a ref, the URL of a pull request or --pr: give only one of them")
	}
	number := cmd.Int("pr")
	if number < 1 {
		return 0, fmt.Errorf("the number of a pull request is 1 or more, not %d", number)
	}
	return number, nil
}

func isURL(argument string) bool {
	lower := strings.ToLower(argument)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func pullRequestOfURL(address string) (repository.Repository, int, error) {
	refusal := fmt.Errorf("%s is not the URL of a pull request: give a URL in the form https://HOST/OWNER/REPO/pull/NUMBER, or a ref", address)
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" {
		return repository.Repository{}, 0, refusal
	}
	match := pathOfPullRequest.FindStringSubmatch(parsed.Path)
	if match == nil || match[2] == "." || match[2] == ".." {
		return repository.Repository{}, 0, refusal
	}
	number, err := strconv.Atoi(match[3])
	if err != nil || number < 1 {
		return repository.Repository{}, 0, refusal
	}
	host := auth.NormalizeHostname(parsed.Hostname())
	if !isHostOfGH(host) {
		return repository.Repository{}, 0, fmt.Errorf("the URL %s names the host %s, which gh does not know, so the command sends it no token: run gh auth login --hostname %s", address, host, host)
	}

	return repository.Repository{Host: host, Owner: match[1], Name: match[2]}, number, nil
}

// go-gh gives GH_ENTERPRISE_TOKEN to every host that is not github.com, also to a host that a pasted URL names
func isHostOfGH(host string) bool {
	return slices.ContainsFunc(auth.KnownHosts(), func(known string) bool {
		return auth.NormalizeHostname(known) == host
	})
}

func readSelectedPullRequest(ctx context.Context, client *github.Client, number int) (*pipeline.SelectedPullRequest, pipeline.Commit, error) {
	pullRequest, err := client.SelectedPullRequest(ctx, number)
	if err != nil {
		return nil, pipeline.Commit{}, err
	}

	commit, err := client.Commit(ctx, pullRequest.PipelineSHA())
	if err != nil {
		return nil, pipeline.Commit{}, err
	}
	return &pullRequest, commit, nil
}
