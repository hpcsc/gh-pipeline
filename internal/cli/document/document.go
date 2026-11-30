package document

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

var ruleWords = map[pipeline.Rule]string{
	pipeline.NamedInRunName: "exact",
	pipeline.EndedLast:      "derived",
	pipeline.EarlierAttempt: "earlier attempt",
}

var stateWords = map[pipeline.PullRequestPhase]string{
	pipeline.PullRequestOpen:              "open",
	pipeline.PullRequestMerged:            "merged",
	pipeline.PullRequestClosedWithNoMerge: "closed",
}

func Write(w io.Writer, p pipeline.Pipeline) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(newDocument(p)); err != nil {
		return fmt.Errorf("encode the document of the pipeline: %w", err)
	}

	_, err := io.WriteString(w, withControlCharactersEscaped(encoded.String()))
	return err
}

type document struct {
	PullRequest *pullRequestObject `json:"pullRequest"`
	Commit      commitObject       `json:"commit"`
	PushedWith  *commitObject      `json:"pushedWith"`
	Runs        []runObject        `json:"runs"`
	OtherRuns   []runObject        `json:"otherRuns"`
}

func newDocument(p pipeline.Pipeline) document {
	object := document{
		Commit:    newCommitObject(p.Commit),
		Runs:      newRunObjects(p.RunsAtEveryDepth()),
		OtherRuns: newRunObjects(p.OtherRunsAtEveryDepth()),
	}
	if p.SelectedPullRequest != nil {
		pullRequest := newPullRequestObject(*p.SelectedPullRequest)
		object.PullRequest = &pullRequest
	}
	if p.PushedWith != nil {
		pushedWith := newCommitObject(*p.PushedWith)
		object.PushedWith = &pushedWith
	}
	return object
}

type pullRequestObject struct {
	Number         int     `json:"number"`
	Title          string  `json:"title"`
	URL            string  `json:"url"`
	State          string  `json:"state"`
	BaseBranch     string  `json:"baseBranch"`
	HeadSHA        string  `json:"headSha"`
	MergeCommitSHA *string `json:"mergeCommitSha"`
}

func newPullRequestObject(pullRequest pipeline.SelectedPullRequest) pullRequestObject {
	return pullRequestObject{
		Number:         pullRequest.Number,
		Title:          pullRequest.Title,
		URL:            pullRequest.URL,
		State:          stateWords[pullRequest.Phase()],
		BaseBranch:     pullRequest.BaseBranch,
		HeadSHA:        pullRequest.HeadSHA,
		MergeCommitSHA: textOrNull(pullRequest.MergeCommitSHA),
	}
}

type commitObject struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

func newCommitObject(commit pipeline.Commit) commitObject {
	return commitObject{SHA: commit.SHA, Subject: commit.Subject}
}

type runObject struct {
	ID           int64           `json:"id"`
	WorkflowName string          `json:"workflowName"`
	WorkflowPath string          `json:"workflowPath"`
	Event        string          `json:"event"`
	Status       string          `json:"status"`
	Conclusion   *string         `json:"conclusion"`
	Attempt      int             `json:"attempt"`
	URL          string          `json:"url"`
	CreatedAt    *string         `json:"createdAt"`
	StartedAt    *string         `json:"startedAt"`
	EndedAt      *string         `json:"endedAt"`
	Upstream     *upstreamObject `json:"upstream"`
	Jobs         []jobObject     `json:"jobs"`
}

func newRunObjects(runs []pipeline.Run) []runObject {
	upstreamOf := map[int64]*upstreamObject{}
	for _, run := range runs {
		for _, downstream := range run.Downstream {
			upstreamOf[downstream.ID] = &upstreamObject{RunID: run.ID, Rule: ruleWords[downstream.Rule]}
		}
	}

	objects := make([]runObject, 0, len(runs))
	for _, run := range runs {
		objects = append(objects, newRunObject(run, upstreamOf[run.ID]))
	}
	return objects
}

func newRunObject(run pipeline.Run, upstream *upstreamObject) runObject {
	jobs := make([]jobObject, 0, len(run.Jobs))
	for _, job := range run.Jobs {
		jobs = append(jobs, newJobObject(job, run.JobURL(job)))
	}
	return runObject{
		ID:           run.ID,
		WorkflowName: run.WorkflowName,
		WorkflowPath: run.WorkflowPath,
		Event:        run.Event,
		Status:       run.Status,
		Conclusion:   textOrNull(run.Conclusion),
		Attempt:      run.Attempt,
		URL:          run.URL,
		CreatedAt:    timeOrNull(run.CreatedAt),
		StartedAt:    timeOrNull(run.StartedAt),
		EndedAt:      timeOrNull(run.EndedAt),
		Upstream:     upstream,
		Jobs:         jobs,
	}
}

type upstreamObject struct {
	RunID int64  `json:"runId"`
	Rule  string `json:"rule"`
}

type jobObject struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	YAMLKey      *string `json:"yamlKey"`
	MatrixValues *string `json:"matrixValues"`
	Environment  *string `json:"environment"`
	Status       string  `json:"status"`
	Conclusion   *string `json:"conclusion"`
	URL          string  `json:"url"`
	CreatedAt    *string `json:"createdAt"`
	StartedAt    *string `json:"startedAt"`
	EndedAt      *string `json:"endedAt"`
}

func newJobObject(job pipeline.Job, url string) jobObject {
	object := jobObject{
		ID:           job.ID,
		Name:         job.Name,
		MatrixValues: textOrNull(job.MatrixValues),
		Environment:  textOrNull(job.Environment),
		Status:       job.Status,
		Conclusion:   textOrNull(job.Conclusion),
		URL:          url,
		CreatedAt:    timeOrNull(job.CreatedAt),
		StartedAt:    timeOrNull(job.StartedAt),
		EndedAt:      timeOrNull(job.EndedAt),
	}
	if job.YAMLJob != nil {
		object.YAMLKey = &job.YAMLJob.Key
	}
	return object
}

func textOrNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func timeOrNull(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	return textOrNull(t.UTC().Format(time.RFC3339))
}

func withControlCharactersEscaped(encoded string) string {
	var escaped strings.Builder
	for _, r := range encoded {
		if unicode.IsControl(r) && r != '\n' {
			fmt.Fprintf(&escaped, `\u%04x`, r)
			continue
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}
