package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

var ErrUnknownRef = errors.New("names no commit")

type Client struct {
	rest  *gogithub.Client
	host  string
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

	return &Client{rest: rest, host: host, owner: owner, name: name}, nil
}

func (c *Client) Commit(ctx context.Context, ref string) (pipeline.Commit, error) {
	// GitHub sends the changed files of the commit too, and the commit line reads none of them
	onlyOneFile := &gogithub.ListOptions{PerPage: 1}
	commit, _, err := c.rest.Repositories.GetCommit(ctx, c.owner, c.name, url.PathEscape(ref), onlyOneFile)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusUnprocessableEntity {
		return pipeline.Commit{}, fmt.Errorf("the ref %q %w in the repository %s/%s", ref, ErrUnknownRef, c.owner, c.name)
	}
	if err != nil {
		return pipeline.Commit{}, c.explain(err)
	}

	subject, _, _ := strings.Cut(commit.GetCommit().GetMessage(), "\n")
	return pipeline.Commit{SHA: commit.GetSHA(), Subject: subject}, nil
}

func (c *Client) DefaultBranch(ctx context.Context) (string, error) {
	repository, _, err := c.rest.Repositories.Get(ctx, c.owner, c.name)
	if err != nil {
		return "", c.explain(err)
	}

	return repository.GetDefaultBranch(), nil
}

func (c *Client) Runs(ctx context.Context, sha string) ([]pipeline.Run, error) {
	var runs []pipeline.Run
	options := &gogithub.ListWorkflowRunsOptions{HeadSHA: sha, PerPage: 100}
	for run, err := range c.rest.Actions.ListRepositoryWorkflowRunsIter(ctx, c.owner, c.name, options) {
		if err != nil {
			return nil, c.explain(err)
		}
		runs = append(runs, c.run(run))
	}

	for i := range runs {
		jobs, err := c.jobs(ctx, runs[i].ID)
		if err != nil {
			return nil, err
		}
		runs[i].Jobs = jobs
	}

	return runs, nil
}

func (c *Client) jobs(ctx context.Context, runID int64) ([]pipeline.Job, error) {
	var jobs []pipeline.Job
	options := &gogithub.ListWorkflowJobsOptions{Filter: "latest", PerPage: 100}
	for job, err := range c.rest.Actions.ListWorkflowJobsIter(ctx, c.owner, c.name, runID, options) {
		if err != nil {
			return nil, c.explain(err)
		}
		jobs = append(jobs, pipeline.Job{
			Name:       job.GetName(),
			Status:     job.GetStatus(),
			Conclusion: job.GetConclusion(),
			StartedAt:  job.GetStartedAt().Time,
			EndedAt:    job.GetCompletedAt().Time,
		})
	}

	return jobs, nil
}

func (c *Client) run(run *gogithub.WorkflowRun) pipeline.Run {
	var ended time.Time
	if run.GetStatus() == "completed" {
		// the REST API gives a run no end time, and a run that ended was last updated when it ended
		ended = run.GetUpdatedAt().Time
	}

	return pipeline.Run{
		ID:           run.GetID(),
		WorkflowName: run.GetName(),
		Event:        run.GetEvent(),
		Status:       run.GetStatus(),
		Conclusion:   run.GetConclusion(),
		Attempt:      run.GetRunAttempt(),
		URL:          run.GetHTMLURL(),
		CreatedAt:    run.GetCreatedAt().Time,
		StartedAt:    run.GetRunStartedAt().Time,
		EndedAt:      ended,
	}
}

func (c *Client) explain(err error) error {
	if primary, ok := errors.AsType[*gogithub.RateLimitError](err); ok {
		return c.rateLimited(primary.Rate.Reset.Time)
	}

	if secondary, ok := errors.AsType[*gogithub.AbuseRateLimitError](err); ok {
		// GitHub asks for a wait of at least one minute when it gives no wait
		wait := time.Minute
		if secondary.RetryAfter != nil {
			wait = *secondary.RetryAfter
		}
		return c.rateLimited(time.Now().Add(wait))
	}

	refusal, ok := errors.AsType[*gogithub.ErrorResponse](err)
	if !ok {
		return err
	}
	if refusal.Response.StatusCode == http.StatusNotFound {
		return fmt.Errorf("the repository %s/%s on %s does not exist, or the token cannot read it", c.owner, c.name, c.host)
	}
	message := refusal.Message
	if message == "" {
		message = http.StatusText(refusal.Response.StatusCode)
	}
	return fmt.Errorf("%s answered %d: %s", c.host, refusal.Response.StatusCode, message)
}

func (c *Client) rateLimited(reset time.Time) error {
	return fmt.Errorf("the token used up a rate limit of GitHub, which resets at %s", reset.Local().Format("15:04:05 MST"))
}
