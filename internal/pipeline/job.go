package pipeline

import "time"

type Job struct {
	ID               int64
	Name             string
	Status           string
	Conclusion       string
	CreatedAt        time.Time
	StartedAt        time.Time
	EndedAt          time.Time
	YAMLJob          *YAMLJob
	ConcurrencyGroup *ConcurrencyGroup
	MatrixValues     string
	Environment      string
	FailedStep       Step
	StepCount        int
}

func (j Job) RunTime(now time.Time) (time.Duration, bool) {
	switch j.Status {
	case "completed":
		return j.EndedAt.Sub(j.StartedAt), true
	case "in_progress":
		return now.Sub(j.StartedAt), true
	default:
		return 0, false
	}
}

func (j Job) WaitTime(now time.Time) (time.Duration, bool) {
	if j.Skipped() || j.CreatedAt.IsZero() {
		return 0, false
	}
	end := j.waitEnd(now)
	if end.Before(j.CreatedAt) {
		return 0, false
	}
	return end.Sub(j.CreatedAt), true
}

func (j Job) State() State {
	return newState(j.Conclusion, j.started())
}

func (j Job) started() bool {
	return j.Status == "in_progress" || j.Status == "completed"
}

func (j Job) Skipped() bool {
	return j.Conclusion == "skipped"
}

func (j Job) WaitsForConcurrencyGroup() bool {
	return j.Status == "pending"
}

func (j Job) WaitsForApproval() bool {
	return j.Status == "waiting"
}

func (j Job) FailedBeforeFirstStep() bool {
	return j.State() == Failure && j.StepCount == 0
}

func (j Job) endedWithNoApproval(approval Approval) bool {
	return j.Status == "completed" && !j.Skipped() && !j.CreatedAt.IsZero() && !j.StartedAt.After(j.CreatedAt) && !approval.approved()
}

func (j Job) approvalWaitTime(approval Approval, now time.Time) (time.Duration, bool) {
	if j.Skipped() || j.CreatedAt.IsZero() {
		return 0, false
	}
	end, ended := j.approvalEnd(approval, now)
	if !ended || end.Before(j.CreatedAt) {
		return 0, false
	}
	return end.Sub(j.CreatedAt), true
}

func (j Job) runnerWaitTime(approval Approval, now time.Time) (time.Duration, bool) {
	if j.WaitsForApproval() || j.endedWithNoApproval(approval) {
		return 0, false
	}
	approvalWait, waited := j.approvalWaitTime(approval, now)
	if !waited {
		return j.WaitTime(now)
	}
	runnerWait := j.waitEnd(now).Sub(j.CreatedAt.Add(approvalWait))
	if runnerWait < 0 {
		return 0, false
	}
	return runnerWait, true
}

func (j Job) approvalEnd(approval Approval, now time.Time) (time.Time, bool) {
	switch {
	case j.WaitsForApproval():
		return now, true
	case j.endedWithNoApproval(approval):
		return j.EndedAt, true
	case !approval.approved() || approval.Review.ReviewedAt.IsZero():
		return time.Time{}, false
	case !j.started():
		return approval.Review.ReviewedAt, true
	case !j.StartedAt.After(j.CreatedAt):
		return time.Time{}, false
	case approval.Review.ReviewedAt.After(j.StartedAt):
		return j.StartedAt, true
	default:
		return approval.Review.ReviewedAt, true
	}
}

func (j Job) waitEnd(now time.Time) time.Time {
	if j.started() {
		return j.StartedAt
	}
	return now
}

func (j Job) EnvironmentWithMatrixValues() (Environment, bool) {
	if j.Environment == "" {
		return Environment{}, false
	}
	return Environment{Name: j.Environment, MatrixValues: j.MatrixValues}, true
}

func (j Job) Reached() (Environment, bool) {
	if environment, deployJob := j.EnvironmentWithMatrixValues(); deployJob && j.State() == Success {
		return environment, true
	}
	return Environment{}, false
}
