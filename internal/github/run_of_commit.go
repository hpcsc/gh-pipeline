package github

import (
	"slices"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

var eventsThatNameABranch = []string{"push", "workflow_dispatch"}

type RunOfCommit struct {
	HeadSHA string
	Branch  string
	Run     pipeline.Run
}

func runOfCommit(run *gogithub.WorkflowRun) RunOfCommit {
	return RunOfCommit{HeadSHA: run.GetHeadSHA(), Branch: branchNamedBy(run), Run: pipelineRun(run)}
}

func branchNamedBy(run *gogithub.WorkflowRun) string {
	if !slices.Contains(eventsThatNameABranch, run.GetEvent()) {
		return ""
	}
	return run.GetHeadBranch()
}
