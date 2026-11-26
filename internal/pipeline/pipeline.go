package pipeline

import (
	"cmp"
	"slices"
	"time"
)

var otherRunEvents = []string{"issue_comment", "pull_request_review", "pull_request_review_comment", "schedule", "dynamic"}

type Pipeline struct {
	Commit     Commit
	Runs       []Run
	OtherRuns  []Run
	PushedWith *Commit
}

func New(commit Commit, runs []Run, pushedWith *Commit) Pipeline {
	inCreationOrder := slices.Clone(runs)
	slices.SortFunc(inCreationOrder, func(a, b Run) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})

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
	var runs []Run
	var walk func(levelRuns []Run)
	walk = func(levelRuns []Run) {
		for _, run := range levelRuns {
			runs = append(runs, run)
			walk(run.Downstream)
		}
	}
	walk(p.Runs)
	slices.SortStableFunc(runs, func(a, b Run) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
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
		working = working || !states[i].completed()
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

func (p Pipeline) Duration(now time.Time) (time.Duration, bool) {
	runs := p.RunsAtEveryDepth()
	if len(runs) == 0 {
		return 0, false
	}

	firstCreated := runs[0].CreatedAt
	var lastEnded time.Time
	for _, run := range runs {
		if !run.State().completed() {
			return now.Sub(firstCreated), true
		}
		ends := []time.Time{lastEnded, run.EndedAt}
		for _, job := range run.Jobs {
			ends = append(ends, job.EndedAt)
		}
		lastEnded = slices.MaxFunc(ends, time.Time.Compare)
	}
	return lastEnded.Sub(firstCreated), true
}

func upstreamRun(run Run, createdBefore []Run) (int, Rule, bool) {
	if run.Event != "workflow_run" {
		return 0, "", false
	}

	var candidates, endedBefore []int
	for i, earlier := range createdBefore {
		if earlier.Status != "completed" || !slices.Contains(run.UpstreamWorkflows, earlier.WorkflowName) {
			continue
		}
		candidates = append(candidates, i)
		if !earlier.EndedAt.After(run.CreatedAt) {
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
