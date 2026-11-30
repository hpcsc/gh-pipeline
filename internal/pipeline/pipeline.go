package pipeline

import (
	"cmp"
	"slices"
	"time"
)

var otherRunEvents = []string{"issue_comment", "pull_request_review", "pull_request_review_comment", "schedule", "dynamic"}

type Pipeline struct {
	Commit              Commit
	Runs                []Run
	OtherRuns           []Run
	PushedWith          *Commit
	SelectedPullRequest *SelectedPullRequest
}

func New(commit Commit, runs []Run, pushedWith *Commit) Pipeline {
	inCreationOrder := slices.SortedFunc(slices.Values(runs), Run.CompareCreation)

	var topLevel []int
	downstreamOf := map[int][]int{}
	for i := range inCreationOrder {
		upstream, rule, found := upstreamRun(inCreationOrder[i], inCreationOrder[:i])
		if !found {
			topLevel = append(topLevel, i)
			continue
		}
		inCreationOrder[i].Rule = rule
		downstreamOf[upstream] = append(downstreamOf[upstream], i)
	}

	var withDownstream func(i int) Run
	withDownstream = func(i int) Run {
		run := inCreationOrder[i]
		for _, downstream := range downstreamOf[i] {
			run.Downstream = append(run.Downstream, withDownstream(downstream))
		}
		return run
	}

	var pipelineRuns, otherRuns []Run
	for _, i := range topLevel {
		run := withDownstream(i)
		if slices.Contains(otherRunEvents, run.Event) {
			otherRuns = append(otherRuns, run)
			continue
		}
		pipelineRuns = append(pipelineRuns, run)
	}

	return Pipeline{Commit: commit, Runs: pipelineRuns, OtherRuns: otherRuns, PushedWith: pushedWith}
}

func (p Pipeline) RunsAtEveryDepth() []Run {
	return p.atEveryDepth(p.Runs)
}

func (p Pipeline) OtherRunsAtEveryDepth() []Run {
	return p.atEveryDepth(p.OtherRuns)
}

func (p Pipeline) UpstreamOf(run Run) (Run, bool) {
	for _, upstream := range append(p.RunsAtEveryDepth(), p.OtherRunsAtEveryDepth()...) {
		if slices.ContainsFunc(upstream.Downstream, func(downstream Run) bool { return downstream.ID == run.ID }) {
			return upstream, true
		}
	}
	return Run{}, false
}

func (p Pipeline) atEveryDepth(tree []Run) []Run {
	var runs []Run
	var walk func(levelRuns []Run)
	walk = func(levelRuns []Run) {
		for _, run := range levelRuns {
			runs = append(runs, run)
			walk(run.Downstream)
		}
	}
	walk(tree)
	slices.SortStableFunc(runs, Run.CompareCreation)
	return runs
}

func (p Pipeline) State() (State, bool) {
	runs := p.RunsAtEveryDepth()
	if len(runs) == 0 {
		return "", false
	}

	states := make([]State, len(runs))
	var started, working bool
	for i, run := range runs {
		states[i] = run.State()
		started = started || states[i] != Queued
		working = working || !states[i].Completed()
	}

	switch {
	case working && started:
		return InProgress, true
	case working:
		return Queued, true
	case slices.Contains(states, Failure):
		return Failure, true
	case slices.Contains(states, Cancelled) && !slices.Contains(states, Success):
		return Cancelled, true
	case !slices.ContainsFunc(states, func(state State) bool { return state != Skipped }):
		return Skipped, true
	default:
		return Success, true
	}
}

func (p Pipeline) Result() (State, bool) {
	runs := p.RunsAtEveryDepth()
	if len(runs) == 0 {
		return "", false
	}

	states := make([]State, len(runs))
	for i, run := range runs {
		states[i] = run.State()
		if !states[i].Completed() {
			return "", false
		}
	}

	switch {
	case slices.Contains(states, Failure):
		return Failure, true
	case slices.Contains(states, Cancelled):
		return Cancelled, true
	case !slices.ContainsFunc(states, func(state State) bool { return state != Skipped }):
		return Skipped, true
	default:
		return Success, true
	}
}

func (p Pipeline) RunCount() int {
	return len(p.RunsAtEveryDepth())
}

func (p Pipeline) JobCount() int {
	var count int
	for _, run := range p.RunsAtEveryDepth() {
		count += len(run.Jobs)
	}
	return count
}

func (p Pipeline) EndedAt() (time.Time, bool) {
	runs := p.RunsAtEveryDepth()
	if len(runs) == 0 {
		return time.Time{}, false
	}

	var lastEnded time.Time
	for _, run := range runs {
		if !run.State().Completed() {
			return time.Time{}, false
		}
		ends := []time.Time{lastEnded, run.EndedAt}
		for _, job := range run.Jobs {
			ends = append(ends, job.EndedAt)
		}
		lastEnded = slices.MaxFunc(ends, time.Time.Compare)
	}
	return lastEnded, true
}

func (p Pipeline) Duration(now time.Time) (time.Duration, bool) {
	runs := p.RunsAtEveryDepth()
	if len(runs) == 0 {
		return 0, false
	}

	firstCreated := runs[0].CreatedAt
	if ended, ok := p.EndedAt(); ok {
		return ended.Sub(firstCreated), true
	}
	return now.Sub(firstCreated), true
}

func (p Pipeline) ReachedEnvironments() []ReachedEnvironment {
	succeeded := slices.DeleteFunc(p.deployJobs(), func(job Job) bool {
		_, reached := job.Reached()
		return !reached
	})
	if len(succeeded) == 0 {
		return nil
	}
	firstCreated := p.RunsAtEveryDepth()[0].CreatedAt
	endedLastFirst := slices.SortedStableFunc(slices.Values(succeeded), func(a, b Job) int { return b.EndedAt.Compare(a.EndedAt) })

	type nameAndMatrixValues struct{ name, matrixValues string }
	found := map[nameAndMatrixValues]bool{}
	var reached []ReachedEnvironment
	for _, job := range endedLastFirst {
		environment, _ := job.Reached()
		key := nameAndMatrixValues{environment.nameKey(), environment.MatrixValues}
		if found[key] {
			continue
		}
		found[key] = true
		reached = append(reached, ReachedEnvironment{Environment: environment, TimeToReach: job.EndedAt.Sub(firstCreated)})
	}

	slices.SortFunc(reached, func(a, b ReachedEnvironment) int {
		return cmp.Or(
			cmp.Compare(a.TimeToReach, b.TimeToReach),
			cmp.Compare(a.Environment.nameKey(), b.Environment.nameKey()),
			cmp.Compare(a.Environment.MatrixValues, b.Environment.MatrixValues),
		)
	})
	return reached
}

func (p Pipeline) EndedWithOnlyUnsuccessfulDeployJobs() bool {
	if slices.ContainsFunc(p.RunsAtEveryDepth(), func(run Run) bool { return !run.State().Completed() }) {
		return false
	}
	deployJobs := p.deployJobs()
	return len(deployJobs) > 0 && !slices.ContainsFunc(deployJobs, func(job Job) bool {
		_, reached := job.Reached()
		return reached || !job.State().Completed()
	})
}

func (p Pipeline) deployJobs() []Job {
	var deployJobs []Job
	for _, run := range p.RunsAtEveryDepth() {
		for _, job := range run.Jobs {
			if _, deployJob := job.EnvironmentWithMatrixValues(); deployJob {
				deployJobs = append(deployJobs, job)
			}
		}
	}
	return deployJobs
}

func upstreamRun(run Run, createdBefore []Run) (int, Rule, bool) {
	if !run.StartedByAnotherRun() {
		return 0, "", false
	}

	if id, ok := run.upstreamRunIDInRunName(); ok {
		if named := slices.IndexFunc(createdBefore, func(earlier Run) bool { return earlier.ID == id }); named >= 0 {
			return named, NamedInRunName, true
		}
	}

	var candidates, endedBefore []int
	for i, earlier := range createdBefore {
		if earlier.Status != "completed" || !slices.Contains(run.UpstreamWorkflows, earlier.WorkflowName) {
			continue
		}
		candidates = append(candidates, i)
		if _, waited := run.UpstreamWaitTime(earlier); waited {
			endedBefore = append(endedBefore, i)
		}
	}

	if len(endedBefore) > 0 {
		endedLast := slices.MaxFunc(endedBefore, func(a, b int) int {
			return cmp.Or(createdBefore[a].EndedAt.Compare(createdBefore[b].EndedAt), cmp.Compare(a, b))
		})
		return endedLast, EndedLast, true
	}

	for _, i := range slices.Backward(candidates) {
		if createdBefore[i].Attempt > 1 {
			return i, EarlierAttempt, true
		}
	}

	return 0, "", false
}
