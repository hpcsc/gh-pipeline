package pipeline

import (
	"strings"
	"time"
)

type CommitsBehind struct {
	Count    int
	OnBranch bool
}

func (b CommitsBehind) UpToDate() bool {
	return b.OnBranch && b.Count == 0
}

type Deployment struct {
	ID           int64
	Environment  string
	SHA          string
	Ref          string
	CreatedAt    time.Time
	Status       string
	StatusID     int64
	StatusAt     time.Time
	JobID        int64
	JobToRead    bool
	MatrixValues string
	Subject      string
	Behind       *CommitsBehind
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

func (d Deployment) DeployedAt() time.Time {
	if d.inactive() {
		return d.CreatedAt
	}
	return d.StatusAt
}

func (d Deployment) CommitsBehindBranch() (CommitsBehind, bool) {
	if d.Behind == nil || !d.fromBranch() {
		return CommitsBehind{}, false
	}
	return *d.Behind, true
}

func (d Deployment) fromBranch() bool {
	// the client of GitHub takes refs/heads/ out of the ref of a branch, so a ref that keeps refs/ names a tag or a pull request
	if d.Ref == "" || strings.HasPrefix(d.Ref, "refs/") {
		return false
	}
	fullSHA := len(d.Ref) == 40 && strings.Trim(d.Ref, "0123456789abcdef") == ""
	return !fullSHA
}

func (d Deployment) EnvironmentKey() string {
	// GitHub matches the names of environments with no regard to case
	return strings.ToLower(d.Environment)
}

func (d Deployment) succeeded() bool {
	state, _ := d.State()
	return state == Success
}

func (d Deployment) inactive() bool {
	return d.Status == "inactive"
}
