package github

import (
	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type RunOfCommit struct {
	HeadSHA string
	Run     pipeline.Run
}

func runOfCommit(run *gogithub.WorkflowRun) RunOfCommit {
	return RunOfCommit{HeadSHA: run.GetHeadSHA(), Run: pipelineRun(run)}
}
