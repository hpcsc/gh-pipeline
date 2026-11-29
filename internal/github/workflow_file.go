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

func (f WorkflowFile) GiveYAMLJobs(jobs []pipeline.Job) []pipeline.Job {
	parsed, err := workflow.Parse([]byte(f.Content))
	if err != nil {
		return jobs
	}
	var given []pipeline.Job
	for _, job := range jobs {
		if yamlJob, matrixValues, found := parsed.YAMLJobOf(job.Name); found {
			job.YAMLJob, job.MatrixValues, job.Environment = &yamlJob, matrixValues, parsed.EnvironmentOf(job.Name)
		}
		given = append(given, job)
	}
	return given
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

func (f WorkflowFiles) GiveYAMLJobs(runs []pipeline.Run) []pipeline.Run {
	var given []pipeline.Run
	for _, run := range runs {
		if file, held := f[run.WorkflowPath]; held {
			run.Jobs = file.GiveYAMLJobs(run.Jobs)
		}
		given = append(given, run)
	}
	return given
}

type ReusableWorkflowFiles map[string]WorkflowFile
