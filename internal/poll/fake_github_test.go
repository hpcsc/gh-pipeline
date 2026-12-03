//go:build unit

package poll_test

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type fakeAnswer struct {
	status int
	body   string
	header http.Header
}

type installationOfTheApp struct {
	id           int64
	account      string
	token        string
	suspended    bool
	repositories []github.Repository
}

type fakeGitHub struct {
	arrived chan struct{}
	release chan struct{}
	hang    bool

	mu          sync.Mutex
	answers     map[string]fakeAnswer
	received    []string
	receivedAt  []time.Time
	ifNoneMatch []string
	timesLeft   []time.Duration
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{answers: map[string]fakeAnswer{}}
}

func (f *fakeGitHub) answer(request string, status int, body string) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[request] = fakeAnswer{status: status, body: body}
	return f
}

func (f *fakeGitHub) answerWithHeader(request string, status int, body string, header http.Header) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[request] = fakeAnswer{status: status, body: body, header: header}
	return f
}

func (f *fakeGitHub) answerInstallationsOfTheApp(installations ...installationOfTheApp) *fakeGitHub {
	listed := []map[string]any{}
	for _, each := range installations {
		if each.suspended {
			listed = append(listed, map[string]any{"id": each.id, "account": map[string]any{"login": each.account}, "suspended_at": "2026-11-27T05:12:09Z"})
			continue
		}
		listed = append(listed, map[string]any{"id": each.id, "account": map[string]any{"login": each.account}, "suspended_at": nil})
		repositories := []map[string]any{}
		for _, repository := range each.repositories {
			repositories = append(repositories, map[string]any{"id": repository.ID, "name": repository.Name, "full_name": repository.FullName(), "owner": map[string]any{"login": repository.Owner}})
		}
		f.answerInstallationToken(each.id, each.token)
		f.answer(installationRepositoriesRequest+" Bearer "+each.token, http.StatusOK, mustJSON(map[string]any{"total_count": len(repositories), "repositories": repositories}))
	}
	return f.answer(installationsOfTheAppRequest+" signed by the App", http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerSignIn(code, userToken, login string) *fakeGitHub {
	return f.
		answer("POST https://github.com/login/oauth/access_token code="+code, http.StatusOK, `{"access_token":"`+userToken+`","expires_in":28800,"scope":"","token_type":"bearer"}`).
		answer("GET https://api.github.com/user Bearer "+userToken, http.StatusOK, `{"login":"`+login+`","type":"User"}`)
}

func (f *fakeGitHub) answerInstallationToken(installationID int64, token string) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("POST https://api.github.com/app/installations/%d/access_tokens signed by the App", installationID),
		http.StatusCreated,
		mustJSON(map[string]any{"token": token, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}),
	)
}

func (f *fakeGitHub) answerRateLimit(token string, limit, remaining int, reset time.Time) *fakeGitHub {
	core := map[string]any{"limit": limit, "used": limit - remaining, "remaining": remaining, "reset": reset.Unix(), "resource": "core"}
	return f.answer(rateLimitRequest+" Bearer "+token, http.StatusOK, mustJSON(map[string]any{"resources": map[string]any{"core": core}, "rate": core}))
}

func (f *fakeGitHub) answerDefaultBranch(repository github.Repository, token, branch string) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s Bearer %s", repository.FullName(), token),
		http.StatusOK,
		mustJSON(map[string]any{"id": repository.ID, "full_name": repository.FullName(), "default_branch": branch}),
	)
}

func (f *fakeGitHub) answerCommits(repository github.Repository, token, branch string, commits ...pipeline.Commit) *fakeGitHub {
	listed := []map[string]any{}
	for _, commit := range commits {
		listed = append(listed, map[string]any{"sha": commit.SHA, "commit": map[string]any{"message": commit.Subject + "\n\nThe body of the message."}})
	}
	return f.answer(fmt.Sprintf("GET https://api.github.com/repos/%s/commits?per_page=50&sha=%s Bearer %s", repository.FullName(), branch, token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerCommit(repository github.Repository, token string, commit pipeline.Commit) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/commits/%s?per_page=1 Bearer %s", repository.FullName(), commit.SHA, token),
		http.StatusOK,
		mustJSON(map[string]any{"sha": commit.SHA, "commit": map[string]any{"message": commit.Subject + "\n\nThe body of the message."}}),
	)
}

func (f *fakeGitHub) answerCompare(repository github.Repository, token, before, after string, oldestFirst ...pipeline.Commit) *fakeGitHub {
	listed := []map[string]any{}
	for _, commit := range oldestFirst {
		parents := []map[string]any{}
		for _, parent := range commit.Parents {
			parents = append(parents, map[string]any{"sha": parent})
		}
		listed = append(listed, map[string]any{
			"sha": commit.SHA,
			"commit": map[string]any{
				"message":   commit.Subject + "\n\nThe body of the message.",
				"author":    map[string]any{"name": commit.Author, "date": commit.CommittedAt.Add(-time.Minute)},
				"committer": map[string]any{"name": "GitHub", "date": commit.CommittedAt},
			},
			"parents": parents,
		})
	}
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/compare/%s...%s Bearer %s", repository.FullName(), before, after, token),
		http.StatusOK,
		mustJSON(map[string]any{"status": "ahead", "ahead_by": len(listed), "total_commits": len(listed), "commits": listed}),
	)
}

func (f *fakeGitHub) answerCommitsBehind(repository github.Repository, token, sha, branch, status string, aheadBy int) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/compare/%s...%s Bearer %s", repository.FullName(), sha, url.QueryEscape(branch), token),
		http.StatusOK,
		mustJSON(map[string]any{"status": status, "ahead_by": aheadBy, "commits": []any{}}),
	)
}

func (f *fakeGitHub) answerEmptyRepository(repository github.Repository, token string) *fakeGitHub {
	return f.
		answerDefaultBranch(repository, token, "main").
		answer(fmt.Sprintf("GET https://api.github.com/repos/%s/commits?per_page=50&sha=main Bearer %s", repository.FullName(), token), http.StatusConflict, `{"message":"Git Repository is empty.","status":"409"}`).
		answerNoPullRequests(repository, token)
}

func (f *fakeGitHub) answerNoPullRequests(repository github.Repository, token string) *fakeGitHub {
	return f.answerOpenPullRequests(repository, token).answerMergedPullRequests(repository, token)
}

func (f *fakeGitHub) answerOpenPullRequests(repository github.Repository, token string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, map[string]any{
			"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": "open",
			"head": map[string]any{"sha": pullRequest.HeadSHA}, "merged_at": nil, "merge_commit_sha": "c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0",
		})
	}
	return f.answer(fmt.Sprintf("GET %s Bearer %s", openPullRequestsURL(repository), token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerMergedPullRequests(repository github.Repository, token string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, map[string]any{
			"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": "closed",
			"merged_at": "2026-11-20T09:20:01Z", "merge_commit_sha": pullRequest.MergeCommitSHA,
		})
	}
	return f.answer(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(repository), token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerClosedPullRequests(repository github.Repository, token, etag string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		closed := map[string]any{"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": "closed", "merged_at": nil, "merge_commit_sha": "e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2"}
		if pullRequest.Merged() {
			closed["merged_at"], closed["merge_commit_sha"] = "2026-11-20T09:20:01Z", pullRequest.MergeCommitSHA
		}
		listed = append(listed, closed)
	}
	return f.answerWithHeader(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(repository), token), http.StatusOK, mustJSON(listed), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerRuns(repository github.Repository, token, sha string, runs ...pipeline.Run) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(github.RunOfCommit{HeadSHA: sha, Run: run}))
		f.answerJobs(repository, token, run.ID, run.Jobs...)
	}
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?head_sha=%s&per_page=100 Bearer %s", repository.FullName(), sha, token),
		http.StatusOK,
		mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}),
	)
}

func (f *fakeGitHub) answerNewestRuns(repository github.Repository, token, etag string, runs ...github.RunOfCommit) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(run))
	}
	return f.answerWithHeader(newestRunsRequest(repository, token), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerRunsInProgress(repository github.Repository, token, etag string, runs ...github.RunOfCommit) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(run))
	}
	return f.answerWithHeader(runsInProgressRequest(repository, token), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerRun(repository github.Repository, token, etag string, run github.RunOfCommit) *fakeGitHub {
	return f.answerWithHeader(runRequest(repository, token, run.Run.ID), http.StatusOK, mustJSON(runJSON(run)), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerJobsOf(repository github.Repository, token string, run pipeline.Run, etag string) *fakeGitHub {
	listed := []map[string]any{}
	for _, job := range run.Jobs {
		listed = append(listed, jobJSON(run.ID, run.Attempt, job))
	}
	return f.answerWithHeader(jobsRequest(repository, token, run.ID), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "jobs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerNewestCommit(repository github.Repository, token, sha string) *fakeGitHub {
	return f.answerWithHeader(newestCommitRequest(repository, token), http.StatusOK, sha, http.Header{"Etag": {`"` + sha + `"`}})
}

func (f *fakeGitHub) answerDeployments(repository github.Repository, token, etag string, newestFirst ...pipeline.Deployment) *fakeGitHub {
	listed := []map[string]any{}
	for _, deployment := range newestFirst {
		listed = append(listed, map[string]any{"id": deployment.ID, "environment": deployment.Environment, "sha": deployment.SHA, "ref": deployment.Ref, "created_at": deployment.CreatedAt.Format(time.RFC3339)})
		f.answerDeploymentStatus(repository, token, "", deployment)
	}
	return f.answerWithHeader(deploymentsRequest(repository, token), http.StatusOK, mustJSON(listed), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerDeploymentStatus(repository github.Repository, token, etag string, deployment pipeline.Deployment) *fakeGitHub {
	statuses := []map[string]any{}
	if deployment.Status != "" {
		statuses = append(statuses, map[string]any{"id": deployment.StatusID, "state": deployment.Status, "created_at": deployment.StatusAt.Format(time.RFC3339)})
	}
	return f.answerWithHeader(deploymentStatusRequest(repository, token, deployment.ID), http.StatusOK, mustJSON(statuses), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerNewestCommitOfBranch(repository github.Repository, token, branch, sha string) *fakeGitHub {
	return f.answerWithHeader(newestCommitOfBranchRequest(repository, token, branch), http.StatusOK, sha, http.Header{"Etag": {`"` + sha + `"`}})
}

func (f *fakeGitHub) answerPolledPullRequests(repository github.Repository, token, etag string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, pullRequestJSON(pullRequest, "open"))
	}
	return f.answerWithHeader(polledPullRequestsRequest(repository, token), http.StatusOK, mustJSON(listed), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerPullRequest(repository github.Repository, token string, pullRequest pipeline.PullRequest, state string) *fakeGitHub {
	return f.answer(pullRequestRequest(repository, token, pullRequest.Number), http.StatusOK, mustJSON(pullRequestJSON(pullRequest, state)))
}

func (f *fakeGitHub) answerNotChanged(request, etag string) *fakeGitHub {
	return f.answer(request+" If-None-Match "+etag, http.StatusNotModified, "")
}

func (f *fakeGitHub) answerJobs(repository github.Repository, token string, runID int64, jobs ...pipeline.Job) *fakeGitHub {
	listed := []map[string]any{}
	for _, job := range jobs {
		listed = append(listed, jobJSON(runID, 0, job))
	}
	return f.answer(
		jobsRequest(repository, token, runID),
		http.StatusOK,
		mustJSON(map[string]any{"total_count": len(listed), "jobs": listed}),
	)
}

func (f *fakeGitHub) answerWorkflowFile(repository github.Repository, token, sha, path string, file github.WorkflowFile) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/contents/%s?ref=%s Bearer %s", repository.FullName(), path, sha, token),
		http.StatusOK,
		mustJSON(map[string]any{"type": "file", "path": path, "sha": file.BlobSHA, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(file.Content))}),
	)
}

func (f *fakeGitHub) httpClient() *http.Client {
	return &http.Client{Transport: f}
}

func (f *fakeGitHub) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

func (f *fakeGitHub) timesOf(request string) []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	var times []time.Time
	for n, received := range f.received {
		if received == request {
			times = append(times, f.receivedAt[n])
		}
	}
	return times
}

func (f *fakeGitHub) ifNoneMatchOf(request string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var sent []string
	for n, received := range f.received {
		if received == request {
			sent = append(sent, f.ifNoneMatch[n])
		}
	}
	return sent
}

func (f *fakeGitHub) timesLeftOfRequests() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timesLeft
}

func (f *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	var timeLeft time.Duration
	if deadline, set := r.Context().Deadline(); set {
		timeLeft = time.Until(deadline)
	}
	f.mu.Lock()
	f.received = append(f.received, r.Method+" "+r.URL.String())
	f.receivedAt = append(f.receivedAt, time.Now())
	f.ifNoneMatch = append(f.ifNoneMatch, r.Header.Get("If-None-Match"))
	f.timesLeft = append(f.timesLeft, timeLeft)
	f.mu.Unlock()
	if f.release != nil {
		select {
		case f.arrived <- struct{}{}:
		case <-r.Context().Done():
		}
		select {
		case <-f.release:
		case <-r.Context().Done():
		}
	}
	if f.hang {
		<-r.Context().Done()
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	key := f.key(r)
	f.mu.Lock()
	found, ok := f.answers[key+" If-None-Match "+r.Header.Get("If-None-Match")]
	if !ok {
		found, ok = f.answers[key]
	}
	f.mu.Unlock()
	if ok {
		for name, values := range found.header {
			recorder.Header()[name] = values
		}
		recorder.WriteHeader(found.status)
		_, _ = recorder.WriteString(found.body)
	} else {
		recorder.WriteHeader(http.StatusNotFound)
		_, _ = recorder.WriteString(`{"message":"Not Found","status":"404"}`)
	}

	response := recorder.Result()
	response.Request = r
	return response, nil
}

func (f *fakeGitHub) key(r *http.Request) string {
	key := r.Method + " " + r.URL.String()
	if authorization := r.Header.Get("Authorization"); authorization != "" {
		if strings.HasPrefix(r.URL.Path, "/app/") {
			return key + " signed by the App"
		}
		return key + " " + authorization
	}
	if r.Body == nil {
		return key
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return key
	}
	if form, err := url.ParseQuery(string(body)); err == nil && form.Has("code") {
		return key + " code=" + form.Get("code")
	}
	return key
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

const (
	installationsOfTheAppRequest    = "GET https://api.github.com/app/installations?per_page=100"
	rateLimitRequest                = "GET https://api.github.com/rate_limit"
	installationRepositoriesRequest = "GET https://api.github.com/installation/repositories?per_page=100"
)

func runJSON(run github.RunOfCommit) map[string]any {
	return map[string]any{
		"id": run.Run.ID, "display_title": run.Run.RunName, "name": run.Run.WorkflowName, "path": run.Run.WorkflowPath, "event": run.Run.Event, "status": run.Run.Status, "conclusion": run.Run.Conclusion,
		"run_attempt": run.Run.Attempt, "html_url": run.Run.URL, "head_sha": run.HeadSHA, "head_branch": run.Run.HeadBranch, "actor": map[string]any{"login": run.Run.Actor},
		"created_at": run.Run.CreatedAt, "run_started_at": run.Run.StartedAt, "updated_at": run.Run.EndedAt,
	}
}

func jobJSON(runID int64, runAttempt int, job pipeline.Job) map[string]any {
	return map[string]any{
		"id": job.ID, "run_id": runID, "run_attempt": runAttempt, "name": job.Name, "status": job.Status, "conclusion": job.Conclusion, "created_at": job.CreatedAt, "started_at": job.StartedAt, "completed_at": job.EndedAt,
		"steps": stepsJSON(job),
	}
}

func stepsJSON(job pipeline.Job) []any {
	steps := []any{}
	for number := 1; number <= job.StepCount; number++ {
		step := map[string]any{"number": number, "name": fmt.Sprintf("Run step %d", number), "status": "completed", "conclusion": "success"}
		if number == job.FailedStep.Number {
			step["name"], step["conclusion"] = job.FailedStep.Name, "failure"
		}
		steps = append(steps, step)
	}
	return steps
}

func pullRequestJSON(pullRequest pipeline.PullRequest, state string) map[string]any {
	return map[string]any{
		"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": state,
		"head": map[string]any{"sha": pullRequest.HeadSHA}, "merged": pullRequest.Merged(), "merge_commit_sha": cmp.Or(pullRequest.MergeCommitSHA, "c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0"),
	}
}

func newestCommitRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/commits/HEAD Bearer %s", repository.FullName(), token)
}

func deploymentsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments?per_page=100 Bearer %s", repository.FullName(), token)
}

func deploymentStatusRequest(repository github.Repository, token string, deploymentID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments/%d/statuses?per_page=1 Bearer %s", repository.FullName(), deploymentID, token)
}

func newestCommitOfBranchRequest(repository github.Repository, token, branch string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/commits/heads/%s Bearer %s", repository.FullName(), branch, token)
}

func polledPullRequestsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/pulls?direction=desc&per_page=100&sort=updated&state=open Bearer %s", repository.FullName(), token)
}

func pullRequestRequest(repository github.Repository, token string, number int) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/pulls/%d Bearer %s", repository.FullName(), number, token)
}

func newestRunsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?per_page=100 Bearer %s", repository.FullName(), token)
}

func runsInProgressRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?per_page=100&status=in_progress Bearer %s", repository.FullName(), token)
}

func runRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d Bearer %s", repository.FullName(), runID, token)
}

func jobsRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d/jobs?filter=latest&per_page=100 Bearer %s", repository.FullName(), runID, token)
}

func openPullRequestsURL(repository github.Repository) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/pulls?direction=desc&per_page=50&sort=updated&state=open", repository.FullName())
}

func closedPullRequestsURL(repository github.Repository) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/pulls?direction=desc&per_page=100&sort=updated&state=closed", repository.FullName())
}
