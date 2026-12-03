package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"golang.org/x/sync/errgroup"
)

const (
	maxReusableWorkflows = 20
	maxFilteredRuns      = 1000
	maxCallsAtOnce       = 8
	maxReviewTimes       = 10

	maxNewestCommitsBehind = 100

	maxErrorAnnotations = 10
	maxAnnotationText   = 1000
	pathOfNoFile        = ".github"
)

var (
	workflowOfRepository      = regexp.MustCompile(`^\./(\.github/workflows/[^/]+\.ya?ml)$`)
	workflowOfOtherRepository = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/(\.github/workflows/[^/]+\.ya?ml)@(.+)$`)
)

var (
	ErrUnknownRef   = errors.New("names no commit")
	ErrNotChanged   = errors.New("GitHub answered that nothing changed since the answer before")
	ErrNotFound     = errors.New("does not exist")
	ErrTokenRefused = errors.New("refused the token")
	ErrForbidden    = errors.New("answered 403")
)

type Client struct {
	rest  *gogithub.Client
	calls *callCounter
	host  string
	owner string
	name  string
}

func NewClient(httpClient *http.Client, host, owner, name string) (*Client, error) {
	api := apiURLOf(host)
	calls := &callCounter{base: httpClient.Transport, rateLimitPath: api.JoinPath("rate_limit").Path}
	if calls.base == nil {
		calls.base = http.DefaultTransport
	}
	counting := *httpClient
	counting.Transport = calls
	address := api.String()

	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(&counting), gogithub.WithURLs(&address, nil))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of %s: %w", host, err)
	}

	return &Client{rest: rest, calls: calls, host: host, owner: owner, name: name}, nil
}

func (c *Client) CallsCountedSoFar() int {
	return c.calls.total()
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

	return c.commit(commit), nil
}

func (c *Client) DefaultBranch(ctx context.Context) (string, error) {
	repository, _, err := c.rest.Repositories.Get(ctx, c.owner, c.name)
	if err != nil {
		return "", c.explain(err)
	}

	return repository.GetDefaultBranch(), nil
}

func (c *Client) Repository(ctx context.Context) (Repository, error) {
	repository, _, err := c.rest.Repositories.Get(ctx, c.owner, c.name)
	if err != nil {
		return Repository{}, c.explain(err)
	}

	return newRepository(0, repository), nil
}

func (c *Client) Commits(ctx context.Context, branch string, count int) ([]pipeline.Commit, error) {
	var commits []pipeline.Commit
	options := &gogithub.CommitsListOptions{SHA: branch, ListOptions: gogithub.ListOptions{PerPage: min(count, 100)}}
	for commit, err := range c.rest.Repositories.ListCommitsIter(ctx, c.owner, c.name, options) {
		if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusConflict {
			// GitHub answers 409 for a repository with no commits
			return nil, nil
		}
		if err != nil {
			return nil, c.explain(err)
		}
		commits = append(commits, c.commit(commit))
		if len(commits) == count {
			break
		}
	}

	return commits, nil
}

func (c *Client) NewestCommitIfChanged(ctx context.Context, shaBefore string) (string, error) {
	// GitHub resolves HEAD to the newest commit of the default branch
	sha, _, err := c.rest.Repositories.GetCommitSHA1(ctx, c.owner, c.name, "HEAD", shaBefore)
	refusal, refused := errors.AsType[*gogithub.ErrorResponse](err)
	switch {
	case refused && refusal.Response.StatusCode == http.StatusNotModified:
		return "", ErrNotChanged
	case refused && refusal.Response.StatusCode == http.StatusConflict:
		// GitHub answers 409 for a repository with no commits
		return "", nil
	case err != nil:
		return "", c.explain(err)
	}

	return sha, nil
}

func (c *Client) NewestCommitOfBranchIfChanged(ctx context.Context, branch, shaBefore string) (string, error) {
	sha, _, err := c.rest.Repositories.GetCommitSHA1(ctx, c.owner, c.name, "heads/"+branch, shaBefore)
	refusal, refused := errors.AsType[*gogithub.ErrorResponse](err)
	switch {
	case refused && refusal.Response.StatusCode == http.StatusNotModified:
		return "", ErrNotChanged
	case refused && refusal.Response.StatusCode == http.StatusUnprocessableEntity:
		// GitHub answers 422 for a branch that it does not hold
		return "", nil
	case err != nil:
		return "", c.explain(err)
	}

	return sha, nil
}

func (c *Client) CommitsOfPush(ctx context.Context, before, after string) ([]pipeline.Commit, error) {
	if before == "" {
		return c.commitAlone(ctx, after)
	}

	// without a page size, GitHub lists the newest 250 commits of a compare
	comparison, _, err := c.rest.Repositories.CompareCommits(ctx, c.owner, c.name, before, after, nil)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		// GitHub answers 404 when the two commits have no common ancestor
		return c.commitAlone(ctx, after)
	}
	if err != nil {
		return nil, c.explain(err)
	}

	var commits []pipeline.Commit
	for _, commit := range slices.Backward(comparison.Commits) {
		commits = append(commits, c.commit(commit))
	}
	return commits, nil
}

func (c *Client) CommitsBehind(ctx context.Context, base, head string) (pipeline.CommitsBehind, error) {
	// without a page size, GitHub lists the newest 250 commits of a compare
	comparison, _, err := c.rest.Repositories.CompareCommits(ctx, c.owner, c.name, base, head, nil)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		// GitHub answers 404 for a branch or a commit that it does not hold, and when the base and the head have no common ancestor
		return pipeline.CommitsBehind{OnBranch: false}, nil
	}
	if err != nil {
		return pipeline.CommitsBehind{}, c.explain(err)
	}

	behind := pipeline.CommitsBehind{Count: comparison.GetAheadBy(), OnBranch: comparison.GetStatus() == "identical" || comparison.GetStatus() == "ahead"}
	for _, listed := range slices.Backward(comparison.Commits) {
		if len(behind.NewestCommits) == maxNewestCommitsBehind {
			break
		}
		commit := c.commit(listed)
		behind.NewestCommits = append(behind.NewestCommits, pipeline.Commit{SHA: commit.SHA, Subject: commit.Subject, Author: commit.Author})
	}
	return behind, nil
}

func (c *Client) commitAlone(ctx context.Context, sha string) ([]pipeline.Commit, error) {
	commit, err := c.Commit(ctx, sha)
	if err != nil {
		return nil, err
	}
	return []pipeline.Commit{commit}, nil
}

func (c *Client) OpenPullRequests(ctx context.Context, count int) ([]pipeline.PullRequest, error) {
	listed, err := c.pullRequestsUpdatedLast(ctx, "open", count)
	if err != nil {
		return nil, err
	}

	var open []pipeline.PullRequest
	for _, pullRequest := range listed {
		read, _ := pipelinePullRequest(pullRequest)
		open = append(open, read)
	}

	return open, nil
}

func (c *Client) OpenPullRequestsIfChanged(ctx context.Context, etag string) ([]pipeline.PullRequest, string, error) {
	var listed []*gogithub.PullRequest
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/pulls?direction=desc&per_page=100&sort=updated&state=open", c.owner, c.name), etag, &listed)
	if err != nil {
		return nil, "", err
	}

	var open []pipeline.PullRequest
	for _, pullRequest := range listed {
		read, _ := pipelinePullRequest(pullRequest)
		open = append(open, read)
	}

	return open, response.Header.Get("ETag"), nil
}

func (c *Client) PullRequest(ctx context.Context, number int) (pullRequest pipeline.PullRequest, closed bool, err error) {
	read, _, err := c.rest.PullRequests.Get(ctx, c.owner, c.name, number)
	if err != nil {
		return pipeline.PullRequest{}, false, c.explain(err)
	}

	pullRequest, closed = pipelinePullRequest(read)
	return pullRequest, closed, nil
}

func (c *Client) SelectedPullRequest(ctx context.Context, number int) (pipeline.SelectedPullRequest, error) {
	read, _, err := c.rest.PullRequests.Get(ctx, c.owner, c.name, number)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		return pipeline.SelectedPullRequest{}, fmt.Errorf("the pull request #%d %w in the repository %s/%s on %s, or the token cannot read the repository", number, ErrNotFound, c.owner, c.name, c.host)
	}
	if err != nil {
		return pipeline.SelectedPullRequest{}, c.explain(err)
	}

	selected := pipeline.SelectedPullRequest{
		Number:     read.GetNumber(),
		Title:      read.GetTitle(),
		URL:        read.GetHTMLURL(),
		BaseBranch: read.GetBase().GetRef(),
		HeadSHA:    read.GetHead().GetSHA(),
		Closed:     read.GetState() == "closed",
	}
	if read.GetMerged() {
		selected.MergeCommitSHA = read.GetMergeCommitSHA()
	}
	return selected, nil
}

func (c *Client) MergedPullRequests(ctx context.Context, closedCount int) ([]pipeline.PullRequest, error) {
	listed, err := c.pullRequestsUpdatedLast(ctx, "closed", closedCount)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(c.closedOf(listed), func(pullRequest pipeline.PullRequest) bool { return !pullRequest.Merged() }), nil
}

func (c *Client) ClosedPullRequestsIfChanged(ctx context.Context, etag string) ([]pipeline.PullRequest, string, error) {
	var listed []*gogithub.PullRequest
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/pulls?direction=desc&per_page=100&sort=updated&state=closed", c.owner, c.name), etag, &listed)
	if err != nil {
		return nil, "", err
	}

	return c.closedOf(listed), response.Header.Get("ETag"), nil
}

func (c *Client) closedOf(listed []*gogithub.PullRequest) []pipeline.PullRequest {
	var closed []pipeline.PullRequest
	for _, pullRequest := range listed {
		read := pipeline.PullRequest{Number: pullRequest.GetNumber(), Title: pullRequest.GetTitle(), URL: pullRequest.GetHTMLURL()}
		if pullRequest.MergedAt != nil {
			read.MergeCommitSHA = pullRequest.GetMergeCommitSHA()
		}
		closed = append(closed, read)
	}

	return closed
}

func (c *Client) pullRequestsUpdatedLast(ctx context.Context, state string, count int) ([]*gogithub.PullRequest, error) {
	var listed []*gogithub.PullRequest
	options := &gogithub.PullRequestListOptions{State: state, Sort: "updated", Direction: "desc", ListOptions: gogithub.ListOptions{PerPage: min(count, 100)}}
	for pullRequest, err := range c.rest.PullRequests.ListIter(ctx, c.owner, c.name, options) {
		if err != nil {
			return nil, c.explain(err)
		}
		listed = append(listed, pullRequest)
		if len(listed) == count {
			break
		}
	}

	return listed, nil
}

func (c *Client) Runs(ctx context.Context, sha string, createdSince time.Time) ([]pipeline.Run, error) {
	var listed []*gogithub.WorkflowRun
	options := &gogithub.ListWorkflowRunsOptions{HeadSHA: sha, PerPage: 100}
	for run, err := range c.rest.Actions.ListRepositoryWorkflowRunsIter(ctx, c.owner, c.name, options) {
		if err != nil {
			return nil, c.explain(err)
		}
		listed = append(listed, run)
	}

	var runs []pipeline.Run
	for _, listedRun := range listed {
		run := pipelineRun(listedRun)
		if run.CreatedAt.Before(createdSince) {
			continue
		}
		runs = append(runs, run)
	}

	jobsCalls, jobsCtx := errgroup.WithContext(ctx)
	jobsCalls.SetLimit(maxCallsAtOnce)
	for i := range runs {
		jobsCalls.Go(func() error {
			jobs, err := c.Jobs(jobsCtx, runs[i].ID)
			runs[i].Jobs = jobs
			return err
		})
	}
	if err := jobsCalls.Wait(); err != nil {
		return nil, err
	}

	return runs, nil
}

func (c *Client) BranchesOfRunsSince(ctx context.Context, since time.Time) (branches []pipeline.Branch, eventsAtBound []string, err error) {
	newestRunAt := map[string]time.Time{}
	for _, event := range eventsThatNameABranch {
		runs, atBound, err := c.runsOfEventSince(ctx, event, since)
		if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
			return nil, nil, nil
		}
		if err != nil {
			return nil, nil, c.explain(err)
		}
		if atBound {
			eventsAtBound = append(eventsAtBound, event)
		}

		for _, run := range runs {
			branch := branchNamedBy(run)
			if branch != "" && run.GetCreatedAt().After(newestRunAt[branch]) {
				newestRunAt[branch] = run.GetCreatedAt().Time
			}
		}
	}

	for name, at := range newestRunAt {
		branches = append(branches, pipeline.Branch{Name: name, NewestRunAt: at})
	}
	slices.SortFunc(branches, func(a, b pipeline.Branch) int {
		if byTime := b.NewestRunAt.Compare(a.NewestRunAt); byTime != 0 {
			return byTime
		}
		return strings.Compare(a.Name, b.Name)
	})

	return branches, eventsAtBound, nil
}

func (c *Client) runsOfEventSince(ctx context.Context, event string, since time.Time) (runs []*gogithub.WorkflowRun, atBound bool, err error) {
	options := &gogithub.ListWorkflowRunsOptions{Event: event, Created: ">=" + since.UTC().Format(time.RFC3339), ListOptions: gogithub.ListOptions{PerPage: 100}}
	// GitHub answers a filtered list of runs with empty pages after the first 1,000 runs, which fill 10 pages
	for range maxFilteredRuns / options.PerPage {
		listed, response, err := c.rest.Actions.ListRepositoryWorkflowRuns(ctx, c.owner, c.name, options)
		if err != nil {
			return nil, false, err
		}
		runs = append(runs, listed.WorkflowRuns...)
		if response.NextPage == 0 {
			return runs, len(runs) >= maxFilteredRuns, nil
		}
		options.Page = response.NextPage
	}

	return runs, true, nil
}

func (c *Client) WorkflowFiles(ctx context.Context, sha string, paths []string) (WorkflowFiles, error) {
	paths = slices.Compact(slices.Sorted(slices.Values(paths)))
	var locations []fileLocation
	for _, path := range paths {
		locations = append(locations, fileLocation{owner: c.owner, repository: c.name, path: path, ref: sha})
	}

	files := WorkflowFiles{}
	for i, read := range c.workflowFilesAt(ctx, locations) {
		if read.err != nil {
			return nil, read.err
		}
		if read.found {
			files[paths[i]] = read.file
		}
	}

	return files, nil
}

func (c *Client) ReusableWorkflowFiles(ctx context.Context, sha string, uses []string) (ReusableWorkflowFiles, error) {
	var values []string
	var locations []fileLocation
	for _, value := range slices.Compact(slices.Sorted(slices.Values(uses))) {
		location, readable := c.locationOfUses(value, sha)
		if !readable || len(locations) == maxReusableWorkflows {
			continue
		}
		values = append(values, value)
		locations = append(locations, location)
	}

	files := ReusableWorkflowFiles{}
	for i, read := range c.workflowFilesAt(ctx, locations) {
		if errors.Is(read.err, ErrForbidden) {
			continue
		}
		if read.err != nil {
			return nil, read.err
		}
		if read.found {
			files[values[i]] = read.file
		}
	}

	return files, nil
}

type workflowFileRead struct {
	file  WorkflowFile
	found bool
	err   error
}

func (c *Client) workflowFilesAt(ctx context.Context, locations []fileLocation) []workflowFileRead {
	reads := make([]workflowFileRead, len(locations))
	var calls errgroup.Group
	calls.SetLimit(maxCallsAtOnce)
	for i, location := range locations {
		calls.Go(func() error {
			reads[i].file, reads[i].found, reads[i].err = c.workflowFile(ctx, location)
			return nil
		})
	}
	_ = calls.Wait()
	return reads
}

func (c *Client) locationOfUses(uses, sha string) (fileLocation, bool) {
	if strings.Contains(uses, "..") {
		return fileLocation{}, false
	}
	if groups := workflowOfRepository.FindStringSubmatch(uses); groups != nil {
		return fileLocation{owner: c.owner, repository: c.name, path: groups[1], ref: sha}, true
	}
	if groups := workflowOfOtherRepository.FindStringSubmatch(uses); groups != nil && groups[1] != "." && groups[2] != "." {
		return fileLocation{owner: groups[1], repository: groups[2], path: groups[3], ref: groups[4]}, true
	}
	return fileLocation{}, false
}

func (c *Client) workflowFile(ctx context.Context, location fileLocation) (WorkflowFile, bool, error) {
	file, _, _, err := c.rest.Repositories.GetContents(ctx, location.owner, location.repository, location.path, &gogithub.RepositoryContentGetOptions{Ref: location.ref})
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		return WorkflowFile{}, false, nil
	}
	if err != nil {
		return WorkflowFile{}, false, c.explain(err)
	}
	if file == nil {
		return WorkflowFile{}, false, nil
	}

	content, err := file.GetContent()
	if err != nil {
		return WorkflowFile{}, false, nil
	}

	return WorkflowFile{BlobSHA: file.GetSHA(), Content: content}, true, nil
}

func (c *Client) Jobs(ctx context.Context, runID int64) ([]pipeline.Job, error) {
	var jobs []pipeline.Job
	options := &gogithub.ListWorkflowJobsOptions{Filter: "latest", PerPage: 100}
	for job, err := range c.rest.Actions.ListWorkflowJobsIter(ctx, c.owner, c.name, runID, options) {
		if err != nil {
			return nil, c.explain(err)
		}
		jobs = append(jobs, pipelineJob(job))
	}

	return jobs, nil
}

func (c *Client) Job(ctx context.Context, jobID int64) (job JobChange, found bool, err error) {
	read, _, err := c.rest.Actions.GetWorkflowJobByID(ctx, c.owner, c.name, jobID)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		return JobChange{}, false, nil
	}
	if err != nil {
		return JobChange{}, false, c.explain(err)
	}

	return jobChange(read), true, nil
}

func (c *Client) ErrorAnnotations(ctx context.Context, jobID int64) (pipeline.JobAnnotations, error) {
	var listed []struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		Level     string `json:"annotation_level"`
		Message   string `json:"message"`
		BlobHRef  string `json:"blob_href"`
	}
	// GitHub gives the check run of a job the ID of the job
	_, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/check-runs/%d/annotations?per_page=100", c.owner, c.name, jobID), "", &listed)
	if err != nil {
		return pipeline.JobAnnotations{}, err
	}

	read := pipeline.JobAnnotations{JobID: jobID}
	for _, listedAnnotation := range listed {
		if listedAnnotation.Level != "failure" {
			continue
		}
		if len(read.Annotations) == maxErrorAnnotations {
			read.More++
			continue
		}
		annotation := pipeline.Annotation{Message: c.annotationText(listedAnnotation.Message)}
		if listedAnnotation.Path != pathOfNoFile {
			annotation.Path = c.annotationText(listedAnnotation.Path)
			annotation.Line = listedAnnotation.StartLine
			annotation.URL = fmt.Sprintf("%s#L%d", listedAnnotation.BlobHRef, listedAnnotation.StartLine)
		}
		read.Annotations = append(read.Annotations, annotation)
	}
	return read, nil
}

func (c *Client) annotationText(text string) string {
	characters := []rune(text)
	return string(characters[:min(len(characters), maxAnnotationText)])
}

func (c *Client) NewestRunsIfChanged(ctx context.Context, etag string) ([]RunOfCommit, string, error) {
	return c.runsIfChanged(ctx, "per_page=100", etag)
}

func (c *Client) RunsInProgressIfChanged(ctx context.Context, etag string) ([]RunOfCommit, string, error) {
	return c.runsIfChanged(ctx, "per_page=100&status=in_progress", etag)
}

func (c *Client) runsIfChanged(ctx context.Context, query, etag string) ([]RunOfCommit, string, error) {
	var listed gogithub.WorkflowRuns
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/actions/runs?%s", c.owner, c.name, query), etag, &listed)
	if err != nil {
		return nil, "", err
	}

	var runs []RunOfCommit
	for _, run := range listed.WorkflowRuns {
		runs = append(runs, runOfCommit(run))
	}

	return runs, response.Header.Get("ETag"), nil
}

func (c *Client) RunIfChanged(ctx context.Context, runID int64, etag string) (RunOfCommit, string, error) {
	var run gogithub.WorkflowRun
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/actions/runs/%d", c.owner, c.name, runID), etag, &run)
	if err != nil {
		return RunOfCommit{}, "", err
	}

	return runOfCommit(&run), response.Header.Get("ETag"), nil
}

func (c *Client) JobsIfChanged(ctx context.Context, runID int64, etag string) ([]JobChange, string, error) {
	var firstPage gogithub.Jobs
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/actions/runs/%d/jobs?filter=latest&per_page=100", c.owner, c.name, runID), etag, &firstPage)
	if err != nil {
		return nil, "", err
	}

	var jobs []JobChange
	for _, job := range firstPage.Jobs {
		jobs = append(jobs, jobChange(job))
	}
	if response.NextPage == 0 {
		return jobs, response.Header.Get("ETag"), nil
	}

	// GitHub gives each page its own ETag, so a job that changes on a later page leaves the ETag of the first page
	laterPages := &gogithub.ListWorkflowJobsOptions{Filter: "latest", ListOptions: gogithub.ListOptions{Page: response.NextPage, PerPage: 100}}
	for job, err := range c.rest.Actions.ListWorkflowJobsIter(ctx, c.owner, c.name, runID, laterPages) {
		if err != nil {
			return nil, "", c.explain(err)
		}
		jobs = append(jobs, jobChange(job))
	}

	return jobs, "", nil
}

func (c *Client) Environments(ctx context.Context) ([]string, error) {
	var names []string
	options := &gogithub.EnvironmentListOptions{ListOptions: gogithub.ListOptions{PerPage: 100}}
	for environment, err := range c.rest.Repositories.ListEnvironmentsIter(ctx, c.owner, c.name, options) {
		if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
			// GitHub answers 404 for a repository whose plan has no environments
			return nil, nil
		}
		if err != nil {
			return nil, c.explain(err)
		}
		names = append(names, environment.GetName())
	}

	return names, nil
}

func (c *Client) DeploymentsIfChanged(ctx context.Context, environment, etag string) ([]pipeline.Deployment, string, error) {
	query := url.Values{"per_page": {"100"}}
	if environment != "" {
		query.Set("environment", environment)
	}

	var listed []*gogithub.Deployment
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/deployments?%s", c.owner, c.name, query.Encode()), etag, &listed)
	if errors.Is(err, ErrNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}

	var deployments []pipeline.Deployment
	for _, deployment := range listed {
		deployments = append(deployments, pipelineDeployment(deployment))
	}

	return deployments, response.Header.Get("ETag"), nil
}

func (c *Client) DeploymentStatusIfChanged(ctx context.Context, deployment pipeline.Deployment, etag string) (withStatus pipeline.Deployment, found bool, etagOfAnswer string, err error) {
	var newestFirst []*gogithub.DeploymentStatus
	response, err := c.getIfChanged(ctx, fmt.Sprintf("repos/%v/%v/deployments/%d/statuses?per_page=1", c.owner, c.name, deployment.ID), etag, &newestFirst)
	if err != nil {
		return pipeline.Deployment{}, false, "", err
	}
	if len(newestFirst) == 0 {
		return deployment, false, response.Header.Get("ETag"), nil
	}

	return deploymentWithStatus(deployment, newestFirst[0]), true, response.Header.Get("ETag"), nil
}

func (c *Client) Approvals(ctx context.Context, runID int64, sha string) ([]pipeline.Approval, error) {
	var pending []*gogithub.PendingDeployment
	var reviews []struct {
		State   string `json:"state"`
		Comment string `json:"comment"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
		Environments []struct {
			Name string `json:"name"`
		} `json:"environments"`
	}
	reads, readsCtx := errgroup.WithContext(ctx)
	reads.Go(func() error {
		var err error
		pending, _, err = c.rest.Actions.GetPendingDeployments(readsCtx, c.owner, c.name, runID)
		if err != nil {
			return c.explain(err)
		}
		return nil
	})
	reads.Go(func() error {
		_, err := c.getIfChanged(readsCtx, fmt.Sprintf("repos/%v/%v/actions/runs/%d/approvals", c.owner, c.name, runID), "", &reviews)
		return err
	})
	if err := reads.Wait(); err != nil {
		return nil, err
	}

	var approvals []pipeline.Approval
	named := map[string]bool{}
	for _, deployment := range pending {
		approval := pipelineApproval(deployment)
		named[approval.EnvironmentKey()] = true
		approvals = append(approvals, approval)
	}
	var reviewed []pipeline.Approval
	for _, review := range reviews {
		for _, environment := range review.Environments {
			approval := pipeline.Approval{
				Environment: environment.Name,
				Review:      &pipeline.Review{Approved: review.State == "approved", ReviewedBy: review.User.Login, Comment: review.Comment},
			}
			if named[approval.EnvironmentKey()] {
				continue
			}
			named[approval.EnvironmentKey()] = true
			reviewed = append(reviewed, approval)
		}
	}

	timeCalls, timeCtx := errgroup.WithContext(ctx)
	timeCalls.SetLimit(maxCallsAtOnce)
	for _, approval := range reviewed[:min(len(reviewed), maxReviewTimes)] {
		timeCalls.Go(func() error {
			var err error
			approval.Review.ReviewedAt, err = c.reviewTime(timeCtx, runID, sha, approval.Environment)
			return err
		})
	}
	if err := timeCalls.Wait(); err != nil {
		return nil, err
	}

	return append(approvals, reviewed...), nil
}

func (c *Client) reviewTime(ctx context.Context, runID int64, sha, environment string) (time.Time, error) {
	onlyTheNewest := &gogithub.DeploymentsListOptions{SHA: sha, Environment: environment, ListOptions: gogithub.ListOptions{PerPage: 1}}
	newest, _, err := c.rest.Repositories.ListDeployments(ctx, c.owner, c.name, onlyTheNewest)
	if err != nil {
		return time.Time{}, c.explain(err)
	}
	if len(newest) == 0 {
		return time.Time{}, nil
	}

	newestFirst, _, err := c.rest.Repositories.ListDeploymentStatuses(ctx, c.owner, c.name, newest[0].GetID(), &gogithub.ListOptions{PerPage: 100})
	if err != nil {
		return time.Time{}, c.explain(err)
	}
	ofTheRun := slices.ContainsFunc(newestFirst, func(status *gogithub.DeploymentStatus) bool { return namesJobOfRun(status, runID) })
	// GitHub gives a review no time, and the deployment of the waiting job gets its next status when the wait ends
	lastWaiting := slices.IndexFunc(newestFirst, func(status *gogithub.DeploymentStatus) bool { return status.GetState() == "waiting" })
	if !ofTheRun || lastWaiting < 1 {
		return time.Time{}, nil
	}
	return newestFirst[lastWaiting-1].GetCreatedAt().Time, nil
}

func (c *Client) RateLimit(ctx context.Context) (RateLimit, error) {
	limits, _, err := c.rest.RateLimit.Get(ctx)
	if err != nil {
		return RateLimit{}, c.explain(err)
	}

	core := limits.GetCore()
	if core == nil {
		return RateLimit{}, fmt.Errorf("%s gave no rate limit of the REST API", c.host)
	}
	return RateLimit{Limit: core.Limit, Remaining: core.Remaining, Reset: core.Reset.Time}, nil
}

func (c *Client) RateLimitIfAny(ctx context.Context) (limit RateLimit, limited bool, err error) {
	limit, err = c.RateLimit(ctx)
	if errors.Is(err, ErrNotFound) {
		// a GitHub Enterprise Server with no rate limit answers 404
		return RateLimit{}, false, nil
	}
	if err != nil {
		return RateLimit{}, false, err
	}
	return limit, true, nil
}

func (c *Client) RefusalForUnusedShare(ctx context.Context, unusedShare float64) error {
	limit, limited, err := c.RateLimitIfAny(ctx)
	if !limited {
		return err
	}
	if refusal := limit.Refusal(unusedShare, time.Now()); refusal != nil {
		return refusal
	}
	return nil
}

func (c *Client) PushedWith(ctx context.Context, sha string) (*pipeline.Commit, error) {
	branch, err := c.DefaultBranch(ctx)
	if err != nil {
		return nil, err
	}

	// without a page size, GitHub lists the newest 250 commits, and the search needs the oldest
	oldestFirst := &gogithub.ListOptions{PerPage: 100}
	comparison, _, err := c.rest.Repositories.CompareCommits(ctx, c.owner, c.name, sha, branch, oldestFirst)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotFound {
		// GitHub answers 404 when the commit and the branch have no common ancestor
		return nil, nil
	}
	if err != nil {
		return nil, c.explain(err)
	}

	descendants := c.descendants(sha, comparison.Commits)
	if len(descendants) == 0 {
		return nil, nil
	}

	pushedAfter := descendants[0].GetCommit().GetCommitter().GetDate().Time
	runs, err := c.oldestRunsSince(ctx, branch, pushedAfter)
	if err != nil {
		return nil, err
	}

	pushRuns := map[string]*gogithub.WorkflowRun{}
	for _, run := range runs {
		if run.GetEvent() == "push" {
			pushRuns[run.GetHeadSHA()] = run
		}
	}
	for _, descendant := range descendants {
		run, ok := pushRuns[descendant.GetSHA()]
		if !ok {
			continue
		}

		before, err := c.commitBefore(ctx, run)
		if err != nil {
			return nil, err
		}
		pushedEarlier := before == sha || slices.ContainsFunc(descendants, func(d *gogithub.RepositoryCommit) bool { return d.GetSHA() == before })
		if pushedEarlier {
			return nil, nil
		}

		pushedWith := c.commit(descendant)
		return &pushedWith, nil
	}

	return nil, nil
}

func (c *Client) commitBefore(ctx context.Context, pushRun *gogithub.WorkflowRun) (string, error) {
	// the check suite of a push names the commit that the branch pointed to before the push
	suite, _, err := c.rest.Checks.GetCheckSuite(ctx, c.owner, c.name, pushRun.GetCheckSuiteID())
	if err != nil {
		return "", c.explain(err)
	}

	return suite.GetBeforeSHA(), nil
}

func (c *Client) descendants(sha string, commits []*gogithub.RepositoryCommit) []*gogithub.RepositoryCommit {
	reached := map[string]bool{sha: true}
	var descendants []*gogithub.RepositoryCommit
	for _, commit := range commits {
		for _, parent := range commit.Parents {
			if reached[parent.GetSHA()] {
				reached[commit.GetSHA()] = true
				descendants = append(descendants, commit)
				break
			}
		}
	}

	return descendants
}

func (c *Client) oldestRunsSince(ctx context.Context, branch string, since time.Time) ([]*gogithub.WorkflowRun, error) {
	options := &gogithub.ListWorkflowRunsOptions{Branch: branch, Created: ">=" + since.UTC().Format(time.RFC3339), PerPage: 100}
	newest, _, err := c.rest.Actions.ListRepositoryWorkflowRuns(ctx, c.owner, c.name, options)
	if err != nil {
		return nil, c.explain(err)
	}

	lastPage := (newest.GetTotalCount() + options.PerPage - 1) / options.PerPage
	// GitHub answers a filtered list of runs with empty pages after the first 1,000 runs, which fill 10 pages
	if lastPage > 10 {
		return nil, nil
	}

	var oldest []*gogithub.WorkflowRun
	for page := max(lastPage-1, 1); page <= lastPage; page++ {
		if page == 1 {
			oldest = append(oldest, newest.WorkflowRuns...)
			continue
		}

		options.Page = page
		older, _, err := c.rest.Actions.ListRepositoryWorkflowRuns(ctx, c.owner, c.name, options)
		if err != nil {
			return nil, c.explain(err)
		}
		oldest = append(oldest, older.WorkflowRuns...)
	}

	return oldest, nil
}

func (c *Client) commit(commit *gogithub.RepositoryCommit) pipeline.Commit {
	subject, _, _ := strings.Cut(commit.GetCommit().GetMessage(), "\n")
	var parents []string
	for _, parent := range commit.Parents {
		parents = append(parents, parent.GetSHA())
	}

	return pipeline.Commit{
		SHA:         commit.GetSHA(),
		Subject:     subject,
		Author:      commit.GetCommit().GetAuthor().GetName(),
		CommittedAt: commit.GetCommit().GetCommitter().GetDate().Time,
		Parents:     parents,
	}
}

func (c *Client) getIfChanged(ctx context.Context, path, etag string, answer any) (*gogithub.Response, error) {
	request, err := c.rest.NewRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}

	response, err := c.rest.Do(request, answer)
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && refusal.Response.StatusCode == http.StatusNotModified {
		return nil, ErrNotChanged
	}
	if err != nil {
		return nil, c.explain(err)
	}

	return response, nil
}

func (c *Client) explain(err error) error {
	if refusal, limited := rateLimitRefusalOf(err); limited {
		return refusal
	}
	if noToken, ok := errors.AsType[noTokenError](err); ok {
		return noToken
	}

	refusal, ok := errors.AsType[*gogithub.ErrorResponse](err)
	if !ok {
		return err
	}
	if refusal.Response.StatusCode == http.StatusNotFound {
		return fmt.Errorf("the repository %s/%s on %s %w, or the token cannot read it", c.owner, c.name, c.host, ErrNotFound)
	}
	message := refusal.Message
	if message == "" {
		message = http.StatusText(refusal.Response.StatusCode)
	}
	switch refusal.Response.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%s %w: %s", c.host, ErrTokenRefused, message)
	case http.StatusForbidden:
		return fmt.Errorf("%s %w: %s", c.host, ErrForbidden, message)
	}
	return fmt.Errorf("%s answered %d: %s", c.host, refusal.Response.StatusCode, message)
}

func pipelineRun(run *gogithub.WorkflowRun) pipeline.Run {
	var ended time.Time
	if run.GetStatus() == "completed" {
		// GitHub gives a run no end time, and a run that ended was last updated when it ended
		ended = run.GetUpdatedAt().Time
	}

	return pipeline.Run{
		ID:           run.GetID(),
		WorkflowName: run.GetName(),
		RunName:      run.GetDisplayTitle(),
		WorkflowPath: run.GetPath(),
		Event:        run.GetEvent(),
		HeadBranch:   run.GetHeadBranch(),
		Actor:        run.GetActor().GetLogin(),
		Status:       run.GetStatus(),
		Conclusion:   run.GetConclusion(),
		Attempt:      run.GetRunAttempt(),
		URL:          run.GetHTMLURL(),
		CreatedAt:    run.GetCreatedAt().Time,
		StartedAt:    run.GetRunStartedAt().Time,
		EndedAt:      ended,
	}
}

func pipelineJob(job *gogithub.WorkflowJob) pipeline.Job {
	read := pipeline.Job{
		ID:         job.GetID(),
		Name:       job.GetName(),
		Status:     job.GetStatus(),
		Conclusion: job.GetConclusion(),
		CreatedAt:  job.GetCreatedAt().Time,
		StartedAt:  job.GetStartedAt().Time,
		EndedAt:    job.GetCompletedAt().Time,
	}
	if read.Status != "completed" {
		return read
	}

	read.StepCount = len(job.GetSteps())
	for _, step := range job.GetSteps() {
		if step.GetConclusion() == "failure" {
			read.FailedStep = pipeline.Step{Number: int(step.GetNumber()), Name: step.GetName()}
			break
		}
	}
	return read
}

func pipelinePullRequest(pullRequest *gogithub.PullRequest) (read pipeline.PullRequest, closed bool) {
	read = pipeline.PullRequest{Number: pullRequest.GetNumber(), Title: pullRequest.GetTitle(), URL: pullRequest.GetHTMLURL()}
	if pullRequest.GetState() != "closed" {
		read.HeadSHA = pullRequest.GetHead().GetSHA()
		return read, false
	}
	if pullRequest.GetMerged() {
		read.MergeCommitSHA = pullRequest.GetMergeCommitSHA()
	}
	return read, true
}

func pipelineDeployment(deployment *gogithub.Deployment) pipeline.Deployment {
	return pipeline.Deployment{
		ID:          deployment.GetID(),
		Environment: deployment.GetEnvironment(),
		SHA:         deployment.GetSHA(),
		Ref:         strings.TrimPrefix(deployment.GetRef(), "refs/heads/"),
		CreatedAt:   deployment.GetCreatedAt().Time,
	}
}

func pipelineApproval(pending *gogithub.PendingDeployment) pipeline.Approval {
	approval := pipeline.Approval{Environment: pending.GetEnvironment().GetName()}
	for _, required := range pending.Reviewers {
		if team, ok := required.Reviewer.(*gogithub.Team); ok {
			approval.Reviewers = append(approval.Reviewers, pipeline.Reviewer{Name: team.GetName(), Team: true})
			continue
		}
		user, _ := required.Reviewer.(*gogithub.User)
		approval.Reviewers = append(approval.Reviewers, pipeline.Reviewer{Name: user.GetLogin()})
	}
	return approval
}

func deploymentWithStatus(deployment pipeline.Deployment, status *gogithub.DeploymentStatus) pipeline.Deployment {
	deployment.Status = status.GetState()
	deployment.StatusID = status.GetID()
	deployment.StatusAt = status.GetCreatedAt().Time
	deployment.JobID = jobIDOf(status)
	return deployment
}

var jobPath = regexp.MustCompile(`^/[^/]+/[^/]+/actions/runs/([0-9]+)/job/([0-9]+)$`)

func jobIDOf(status *gogithub.DeploymentStatus) int64 {
	match := jobPathOf(status)
	if match == nil {
		return 0
	}
	jobID, err := strconv.ParseInt(match[2], 10, 64)
	if err != nil {
		return 0
	}
	return jobID
}

func namesJobOfRun(status *gogithub.DeploymentStatus, runID int64) bool {
	match := jobPathOf(status)
	return match != nil && match[1] == strconv.FormatInt(runID, 10)
}

func jobPathOf(status *gogithub.DeploymentStatus) []string {
	address := status.GetLogURL()
	if address == "" {
		address = status.GetTargetURL()
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return nil
	}
	return jobPath.FindStringSubmatch(parsed.Path)
}

func apiURLOf(host string) *url.URL {
	if host == "github.com" {
		return &url.URL{Scheme: "https", Host: "api.github.com", Path: "/"}
	}
	return &url.URL{Scheme: "https", Host: host, Path: "/api/v3/"}
}
