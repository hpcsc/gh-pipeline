package github

import (
	"slices"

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

func (f WorkflowFile) GiveConcurrencyGroups(runs []RunOfCommit, repository Repository) []RunOfCommit {
	parsed, err := workflow.Parse([]byte(f.Content))
	if err != nil {
		return runs
	}
	var given []RunOfCommit
	for _, run := range runs {
		run.Run = parsed.GiveConcurrencyGroups(run.Run, repository.FullName(), run.HeadSHA)
		given = append(given, run)
	}
	return given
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

func (f WorkflowFiles) GiveConcurrencyGroups(runs []pipeline.Run, repository Repository, sha string) []pipeline.Run {
	workflows := f.parsed()
	var given []pipeline.Run
	for _, run := range runs {
		if workflowOfRun, held := workflows[run.WorkflowPath]; held {
			run = workflowOfRun.GiveConcurrencyGroups(run, repository.FullName(), sha)
		}
		given = append(given, run)
	}
	return given
}

func (f WorkflowFiles) Give(runs []pipeline.Run, reusable ReusableWorkflowFiles, deployments pipeline.Deployments) []pipeline.Run {
	return deployments.GiveEnvironments(reusable.GiveEnvironments(f, f.GiveYAMLJobs(f.GiveUpstreamWorkflows(runs))))
}

func (f WorkflowFiles) Readable(path string) bool {
	file, found := f[path]
	if !found {
		return false
	}
	_, err := workflow.Parse([]byte(file.Content))
	return err == nil
}

func (f WorkflowFiles) Uses() []string {
	var uses []string
	for _, parsed := range f.parsed() {
		uses = append(uses, parsed.Uses()...)
	}
	slices.Sort(uses)
	return slices.Compact(uses)
}

func (f WorkflowFiles) parsed() map[string]workflow.Workflow {
	parsed := map[string]workflow.Workflow{}
	for key, file := range f {
		if parsedFile, err := workflow.Parse([]byte(file.Content)); err == nil {
			parsed[key] = parsedFile
		}
	}
	return parsed
}

type ReusableWorkflowFiles map[string]WorkflowFile

func (r ReusableWorkflowFiles) GiveEnvironments(files WorkflowFiles, runs []pipeline.Run) []pipeline.Run {
	workflows := files.parsed()
	reusableWorkflows := WorkflowFiles(r).parsed()
	var given []pipeline.Run
	for _, run := range runs {
		if workflowOfRun, held := workflows[run.WorkflowPath]; held {
			var jobs []pipeline.Job
			for _, job := range run.Jobs {
				if job.Environment == "" {
					job.Environment = workflowOfRun.EnvironmentOfCalledJob(job.Name, reusableWorkflows)
				}
				jobs = append(jobs, job)
			}
			run.Jobs = jobs
		}
		given = append(given, run)
	}
	return given
}
