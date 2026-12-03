package view

import (
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type groupRunFinder struct {
	files              github.WorkflowFiles
	runsThatCanHold    []pipeline.Run
	runsCreatedInSpans []pipeline.Run
	headSHAs           map[int64]string
	addressesOf        func(sha string) detailsAddresses
}

func newGroupRunFinder(files github.WorkflowFiles, runsThatCanHold, runsCreatedInSpans []github.RunOfCommit, addressesOf func(sha string) detailsAddresses) groupRunFinder {
	finder := groupRunFinder{files: files, headSHAs: map[int64]string{}, addressesOf: addressesOf}
	runsOf := func(candidates []github.RunOfCommit) []pipeline.Run {
		var runs []pipeline.Run
		for _, candidate := range candidates {
			runs = append(runs, candidate.Run)
			finder.headSHAs[candidate.Run.ID] = candidate.HeadSHA
		}
		return runs
	}
	finder.runsThatCanHold = runsOf(runsThatCanHold)
	finder.runsCreatedInSpans = runsOf(runsCreatedInSpans)
	return finder
}

func (f groupRunFinder) shownGroupOfRun(run pipeline.Run) (shownConcurrencyGroup, bool) {
	if run.WaitsForConcurrencyGroup() {
		return f.shownWaitOfRun(run), true
	}
	replacement, replaced := run.ReplacementAmong(f.runsCreatedInSpans)
	if !replaced {
		return shownConcurrencyGroup{}, false
	}
	return shownConcurrencyGroup{Name: run.ConcurrencyGroup.Name, Replacement: f.shownGroupRunOf(replacement, nil)}, true
}

func (f groupRunFinder) shownWaitOfRun(run pipeline.Run) shownConcurrencyGroup {
	switch {
	case run.ConcurrencyGroup != nil:
		holder, found := run.HolderAmong(f.runsThatCanHold)
		return f.shownWait(*run.ConcurrencyGroup, holder, found)
	case !f.files.Readable(run.WorkflowPath):
		return shownConcurrencyGroup{WhyNoHolder: "The board holds no workflow file of this run that it can read."}
	default:
		return shownConcurrencyGroup{WhyNoHolder: "The board finds no concurrency key in the workflow file of this run."}
	}
}

func (f groupRunFinder) shownWaitOfJob(job pipeline.Job, run pipeline.Run) shownConcurrencyGroup {
	switch {
	case job.ConcurrencyGroup != nil:
		holder, found := run.HolderOfJobAmong(job, f.runsThatCanHold)
		return f.shownWait(*job.ConcurrencyGroup, holder, found)
	case !f.files.Readable(run.WorkflowPath):
		return shownConcurrencyGroup{WhyNoHolder: "The board holds no workflow file of the run that it can read."}
	default:
		return shownConcurrencyGroup{WhyNoHolder: "The board knows no concurrency group of the job from the workflow file of the run."}
	}
}

func (f groupRunFinder) shownWait(group pipeline.ConcurrencyGroup, holder pipeline.Holder, found bool) shownConcurrencyGroup {
	switch {
	case group.Unknown != "":
		return shownConcurrencyGroup{WhyNoHolder: "The board does not know the value " + group.Unknown + " in the concurrency key, so it cannot name the group."}
	case group.Name == "":
		return shownConcurrencyGroup{WhyNoHolder: "The board cannot name the group from the concurrency key."}
	case !found:
		return shownConcurrencyGroup{Name: group.Name, WhyNoHolder: "The board finds no run that holds the group."}
	}
	return shownConcurrencyGroup{Name: group.Name, Holder: f.shownGroupRunOf(holder.Run, holder.Job)}
}

func (f groupRunFinder) shownGroupRunOf(run pipeline.Run, job *pipeline.Job) *shownGroupRun {
	addresses := f.addressesOf(f.headSHAs[run.ID])
	shown := &shownGroupRun{
		WorkflowName: run.WorkflowName,
		RunID:        run.ID,
		State:        shownStates[run.State()],
		ShortSHA:     pipeline.Commit{SHA: f.headSHAs[run.ID]}.ShortSHA(),
		HeadBranch:   run.HeadBranch,
	}
	if job != nil {
		shown.JobName = job.Name
		shown.State = newShownJobState(*job)
	}
	switch {
	case run.HasOtherRunEvent() && job != nil:
		shown.Address = run.JobURL(*job)
	case run.HasOtherRunEvent():
		shown.Address = run.URL
	case job != nil:
		shown.Address = addresses.jobBoxDetailsAddressOf(*job)
	default:
		shown.Address = addresses.runDetailsAddressOf(run)
	}
	return shown
}
