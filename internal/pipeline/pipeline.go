package pipeline

import (
	"cmp"
	"slices"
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
