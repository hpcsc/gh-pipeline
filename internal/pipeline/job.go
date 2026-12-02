package pipeline

import "time"

type Job struct {
	ID           int64
	Name         string
	Status       string
	Conclusion   string
	CreatedAt    time.Time
	StartedAt    time.Time
	EndedAt      time.Time
	YAMLJob      *YAMLJob
	MatrixValues string
	Environment  string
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
	waitEnd := now
	if j.started() {
		waitEnd = j.StartedAt
	}
	if waitEnd.Before(j.CreatedAt) {
		return 0, false
	}
	return waitEnd.Sub(j.CreatedAt), true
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

func (j Job) WaitsForApproval() bool {
	return j.Status == "waiting"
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
