package pipeline

import (
	"slices"
	"time"
)

type JobGroup struct {
	YAMLJob *YAMLJob
	Jobs    []Job
	Stage   int
}

func (g JobGroup) Needs() []string {
	if g.YAMLJob == nil {
		return nil
	}
	return g.YAMLJob.Needs
}

func (g JobGroup) State() State {
	states := make([]State, len(g.Jobs))
	var started, working bool
	for i, job := range g.Jobs {
		states[i] = job.State()
		started = started || states[i] != Queued
		working = working || !states[i].Completed()
	}

	switch {
	case working && started:
		return InProgress
	case working:
		return Queued
	default:
		return resultOf(states)
	}
}

func (g JobGroup) Skipped() bool {
	return !slices.ContainsFunc(g.Jobs, func(job Job) bool { return !job.Skipped() })
}

func (g JobGroup) Status() string {
	for _, job := range g.Jobs {
		if !job.Skipped() {
			return job.Status
		}
	}
	return ""
}

func (g JobGroup) RunTime(now time.Time) (time.Duration, bool) {
	ran := slices.DeleteFunc(slices.Clone(g.Jobs), func(job Job) bool { return !job.started() || job.Skipped() })
	if len(ran) == 0 {
		return 0, false
	}

	firstStart := slices.MinFunc(ran, func(a, b Job) int { return a.StartedAt.Compare(b.StartedAt) }).StartedAt
	if slices.ContainsFunc(g.Jobs, func(job Job) bool { return !job.State().Completed() }) {
		return now.Sub(firstStart), true
	}
	lastEnd := slices.MaxFunc(ran, func(a, b Job) int { return a.EndedAt.Compare(b.EndedAt) }).EndedAt
	return lastEnd.Sub(firstStart), true
}

func (g JobGroup) WaitTime(now time.Time) (time.Duration, bool) {
	var longest time.Duration
	var waited bool
	for _, job := range g.Jobs {
		if wait, ok := job.WaitTime(now); ok {
			longest = max(longest, wait)
			waited = true
		}
	}
	return longest, waited
}

func (g JobGroup) EnvironmentNames() []string {
	var names []string
	found := map[string]bool{}
	for _, job := range g.Jobs {
		environment, deployJob := job.EnvironmentWithMatrixValues()
		if !deployJob || found[environment.nameKey()] {
			continue
		}
		found[environment.nameKey()] = true
		names = append(names, environment.Name)
	}
	return names
}
