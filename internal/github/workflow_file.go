package github

import (
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/workflow"
)

type WorkflowFile struct {
	BlobSHA string
	Content string
}

func (f WorkflowFile) upstreamWorkflows() []string {
	parsed, err := workflow.Parse([]byte(f.Content))
	if err != nil {
		return nil
	}
	return parsed.UpstreamWorkflows
}

type WorkflowFiles map[string]WorkflowFile

func (f WorkflowFiles) GiveUpstreamWorkflows(runs []pipeline.Run) []pipeline.Run {
	var given []pipeline.Run
	for _, run := range runs {
		if file, held := f[run.WorkflowPath]; held && run.StartedByAnotherRun() {
			run.UpstreamWorkflows = file.upstreamWorkflows()
		}
		given = append(given, run)
	}
	return given
}
