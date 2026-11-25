package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type Client struct {
	rest  *gogithub.Client
	owner string
	name  string
}

func NewClient(httpClient *http.Client, host, owner, name string) (*Client, error) {
	options := []gogithub.ClientOptionsFunc{gogithub.WithHTTPClient(httpClient)}
	if host != "github.com" {
		enterpriseURL := (&url.URL{Scheme: "https", Host: host, Path: "/api/v3/"}).String()
		options = append(options, gogithub.WithURLs(&enterpriseURL, nil))
	}

	rest, err := gogithub.NewClient(options...)
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of %s: %w", host, err)
	}

	return &Client{rest: rest, owner: owner, name: name}, nil
}

func (c *Client) Commit(ctx context.Context, ref string) (pipeline.Commit, error) {
	// GitHub sends the changed files of the commit too, and the commit line reads none of them
	onlyOneFile := &gogithub.ListOptions{PerPage: 1}
	commit, _, err := c.rest.Repositories.GetCommit(ctx, c.owner, c.name, url.PathEscape(ref), onlyOneFile)
	if err != nil {
		return pipeline.Commit{}, err
	}

	subject, _, _ := strings.Cut(commit.GetCommit().GetMessage(), "\n")
	return pipeline.Commit{SHA: commit.GetSHA(), Subject: subject}, nil
}
