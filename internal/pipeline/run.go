package pipeline

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"time"
)

var upstreamRunInRunName = regexp.MustCompile(`after run (\d+)`)

type Rule string

const (
	EndedLast      Rule = "ended last"
	EarlierAttempt Rule = "earlier attempt"
	NamedInRunName Rule = "named in run name"
)

type Run struct {
	ID                int64
	WorkflowName      string
	RunName           string
	WorkflowPath      string
	Event             string
	Actor             string
	Status            string
	Conclusion        string
	Attempt           int
	URL               string
	CreatedAt         time.Time
	StartedAt         time.Time
	EndedAt           time.Time
	Jobs              []Job
	UpstreamWorkflows []string
	Rule              Rule
	Downstream        []Run
}

func (r Run) CompareCreation(other Run) int {
	return cmp.Or(r.CreatedAt.Compare(other.CreatedAt), cmp.Compare(r.ID, other.ID))
}

func (r Run) RunTime(now time.Time) (time.Duration, bool) {
	switch {
	case r.Status == "completed":
		return r.EndedAt.Sub(r.StartedAt), true
	case r.started():
		return now.Sub(r.StartedAt), true
	default:
		return 0, false
	}
}

func (r Run) State() State {
	return newState(r.Conclusion, r.started())
}

func (r Run) started() bool {
	return r.Status == "in_progress" || r.hasStartedJob()
}

func (r Run) hasStartedJob() bool {
	return slices.ContainsFunc(r.Jobs, Job.started)
}

func (r Run) Skipped() bool {
	return r.Conclusion == "skipped"
}

func (r Run) Manual() bool {
	return r.Event == "workflow_dispatch"
}

func (r Run) StartedByAnotherRun() bool {
	return r.Event == "workflow_run"
}

func (r Run) upstreamRunIDInRunName() (int64, bool) {
	match := upstreamRunInRunName.FindStringSubmatch(r.RunName)
	if match == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	return id, err == nil
}

func (r Run) UpstreamWaitTime(upstream Run) (time.Duration, bool) {
	if upstream.Status != "completed" || upstream.EndedAt.After(r.CreatedAt) {
		return 0, false
	}
	return r.CreatedAt.Sub(upstream.EndedAt), true
}

func (r Run) UpstreamNotFound() bool {
	return r.StartedByAnotherRun() && r.Rule == ""
}

func (r Run) JobURL(job Job) string {
	return r.URL + "/job/" + strconv.FormatInt(job.ID, 10)
}
