package view

import (
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type holderFinder struct {
	files       github.WorkflowFiles
	runs        []pipeline.Run
	headSHAs    map[int64]string
	addressesOf func(sha string) detailsAddresses
}

func newHolderFinder(files github.WorkflowFiles, candidates []github.RunOfCommit, addressesOf func(sha string) detailsAddresses) holderFinder {
	finder := holderFinder{files: files, headSHAs: map[int64]string{}, addressesOf: addressesOf}
	for _, candidate := range candidates {
		finder.runs = append(finder.runs, candidate.Run)
		finder.headSHAs[candidate.Run.ID] = candidate.HeadSHA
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

func (f holderFinder) shownGroupOfJob(job pipeline.Job, run pipeline.Run) shownConcurrencyGroup {
	switch {
	case job.ConcurrencyGroup != nil:
		holder, found := run.HolderOfJobAmong(job, f.runs)
		return f.shownGroup(*job.ConcurrencyGroup, holder, found)
	case !f.files.Readable(run.WorkflowPath):
		return shownConcurrencyGroup{WhyNoHolder: "The board holds no workflow file of the run that it can read."}
	default:
		return shownConcurrencyGroup{WhyNoHolder: "The board knows no concurrency group of the job from the workflow file of the run."}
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
	addresses := f.addressesOf(f.headSHAs[holder.Run.ID])
	shown := &shownHolder{
		WorkflowName: holder.Run.WorkflowName,
		RunID:        holder.Run.ID,
		State:        shownStates[holder.Run.State()],
		ShortSHA:     pipeline.Commit{SHA: f.headSHAs[holder.Run.ID]}.ShortSHA(),
		HeadBranch:   holder.Run.HeadBranch,
	}
	if holder.Job != nil {
		shown.JobName = holder.Job.Name
		shown.State = newShownJobState(*holder.Job)
	}
	switch {
	case holder.Run.HasOtherRunEvent() && holder.Job != nil:
		shown.Address = holder.Run.JobURL(*holder.Job)
	case holder.Run.HasOtherRunEvent():
		shown.Address = holder.Run.URL
	case holder.Job != nil:
		shown.Address = addresses.jobBoxDetailsAddressOf(*holder.Job)
	default:
		shown.Address = addresses.runDetailsAddressOf(holder.Run)
	}
	return shown
}
