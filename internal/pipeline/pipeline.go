package pipeline

import (
	"cmp"
	"slices"
)

type Pipeline struct {
	Commit     Commit
	Runs       []Run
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
		upstream, found := upstreamRun(inCreationOrder[i], inCreationOrder[:i])
		if !found {
			topLevel = append(topLevel, i)
			continue
		}
		inCreationOrder[i].Rule = Derived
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

	var pipelineRuns []Run
	for _, i := range topLevel {
		pipelineRuns = append(pipelineRuns, withDownstream(i))
	}

	return Pipeline{Commit: commit, Runs: pipelineRuns, PushedWith: pushedWith}
}

func upstreamRun(run Run, createdBefore []Run) (int, bool) {
	if run.Event != "workflow_run" {
		return 0, false
	}

	var endedBefore []int
	for i, other := range createdBefore {
		isCandidate := other.Status == "completed" && slices.Contains(run.UpstreamWorkflows, other.WorkflowName)
		if isCandidate && !other.EndedAt.After(run.CreatedAt) {
			endedBefore = append(endedBefore, i)
		}
	}
	if len(endedBefore) == 0 {
		return 0, false
	}

	endedLast := slices.MaxFunc(endedBefore, func(a, b int) int {
		return cmp.Or(createdBefore[a].EndedAt.Compare(createdBefore[b].EndedAt), cmp.Compare(a, b))
	})
	return endedLast, true
}
