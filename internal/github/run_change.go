package github

import (
	"encoding/json"
	"fmt"

	gogithub "github.com/google/go-github/v93/github"
)

type RunChange struct {
	Repository Repository
	RunOfCommit
}

func ReadRunChange(delivery Delivery) (RunChange, bool, error) {
	if delivery.Event != "workflow_run" {
		return RunChange{}, false, nil
	}

	var event gogithub.WorkflowRunEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return RunChange{}, false, fmt.Errorf("the payload of the delivery %s is not a workflow_run payload: %w", delivery.ID, err)
	}

	return RunChange{
		Repository:  newRepository(event.GetInstallation().GetID(), event.GetRepo()),
		RunOfCommit: runOfCommit(event.GetWorkflowRun()),
	}, true, nil
}
