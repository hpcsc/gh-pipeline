package pipeline

import (
	"strings"
	"time"
)

type CommitsBehind struct {
	Count    int
	OnBranch bool
}

type Deployment struct {
	ID          int64
	Environment string
	SHA         string
	Ref         string
	CreatedAt   time.Time
	Status      string
	StatusID    int64
	StatusAt    time.Time
	Subject     string
	Behind      *CommitsBehind
}

func (d Deployment) State() (State, bool) {
	switch d.Status {
	case "success":
		return Success, true
	case "in_progress":
		return InProgress, true
	case "queued", "pending", "waiting":
		return Queued, true
	case "failure", "error":
		return Failure, true
	default:
		return "", false
	}
}

func (d Deployment) Commit() Commit {
	return Commit{SHA: d.SHA, Subject: d.Subject}
}

func (d Deployment) environmentKey() string {
	// GitHub matches the names of environments with no regard to case
	return strings.ToLower(d.Environment)
}

func (d Deployment) succeeded() bool {
	state, _ := d.State()
	return state == Success
}
