package github

import (
	"encoding/json"
	"fmt"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type JobChange struct {
	RunID      int64
	RunAttempt int
	Job        pipeline.Job
}

func jobChange(job *gogithub.WorkflowJob) JobChange {
	return JobChange{RunID: job.GetRunID(), RunAttempt: int(job.GetRunAttempt()), Job: pipelineJob(job)}
}

func ReadJobChange(delivery Delivery) (JobChange, bool, error) {
	if delivery.Event != "workflow_job" {
		return JobChange{}, false, nil
	}

	var event gogithub.WorkflowJobEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return JobChange{}, false, fmt.Errorf("the payload of the delivery %s is not a workflow_job payload: %w", delivery.ID, err)
	}

	return jobChange(event.GetWorkflowJob()), true, nil
}
