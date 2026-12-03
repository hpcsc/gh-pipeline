package view

import (
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type holderFinder struct {
	files      github.WorkflowFiles
	runs       []pipeline.Run
	headSHAs   map[int64]string
	selections map[int64]selection
}

func newHolderFinder(files github.WorkflowFiles, candidates []github.RunOfCommit, shown selection, commitAddressOf func(sha string) string) holderFinder {
	finder := holderFinder{files: files, headSHAs: map[int64]string{}, selections: map[int64]selection{}}
	for _, candidate := range candidates {
		finder.runs = append(finder.runs, candidate.Run)
		finder.headSHAs[candidate.Run.ID] = candidate.HeadSHA
		finder.selections[candidate.Run.ID] = shown.ofCommit(commitAddressOf(candidate.HeadSHA))
	}
	return finder
}

func (f holderFinder) shownGroupOfRun(run pipeline.Run) shownConcurrencyGroup {
	switch {
	case run.ConcurrencyGroup != nil:
		holder, found := run.HolderAmong(f.runs)
		return f.shownGroup(*run.ConcurrencyGroup, holder, found)
	case !f.files.Readable(run.WorkflowPath):
		return shownConcurrencyGroup{WhyNoHolder: "The board holds no workflow file of this run that it can read."}
	default:
		return shownConcurrencyGroup{WhyNoHolder: "The board finds no concurrency key in the workflow file of this run."}
	}
}

func (f holderFinder) shownGroup(group pipeline.ConcurrencyGroup, holder pipeline.Holder, found bool) shownConcurrencyGroup {
	switch {
	case group.Unknown != "":
		return shownConcurrencyGroup{WhyNoHolder: "The board does not know the value " + group.Unknown + " in the concurrency key, so it cannot name the group."}
	case group.Name == "":
		return shownConcurrencyGroup{WhyNoHolder: "The board cannot name the group from the concurrency key."}
	case !found:
		return shownConcurrencyGroup{Name: group.Name, WhyNoHolder: "The board finds no run that holds the group."}
	}
	return shownConcurrencyGroup{Name: group.Name, Holder: f.shownHolderOf(holder)}
}

func (f holderFinder) shownHolderOf(holder pipeline.Holder) *shownHolder {
	selection := f.selections[holder.Run.ID]
	shown := &shownHolder{
		WorkflowName:   holder.Run.WorkflowName,
		ID:             holder.Run.ID,
		State:          shownStates[holder.Run.State()],
		ShortSHA:       pipeline.Commit{SHA: f.headSHAs[holder.Run.ID]}.ShortSHA(),
		HeadBranch:     holder.Run.HeadBranch,
		DetailsAddress: selection.runDetailsAddressOf(holder.Run),
	}
	if holder.Job != nil {
		shown.JobName = holder.Job.Name
		shown.State = newShownJobState(*holder.Job)
		shown.DetailsAddress = selection.jobBoxDetailsAddressOf(*holder.Job)
	}
	return shown
}
