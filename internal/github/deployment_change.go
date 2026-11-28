package github

import (
	"encoding/json"
	"fmt"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type DeploymentChange struct {
	Repository Repository
	Deployment pipeline.Deployment
}

func ReadDeploymentChange(delivery Delivery) (DeploymentChange, bool, error) {
	if delivery.Event != "deployment_status" {
		return DeploymentChange{}, false, nil
	}

	var event gogithub.DeploymentStatusEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return DeploymentChange{}, false, fmt.Errorf("the payload of the delivery %s is not a deployment_status payload: %w", delivery.ID, err)
	}
	if event.GetRepo() == nil || event.GetDeployment() == nil || event.GetDeploymentStatus() == nil {
		return DeploymentChange{}, false, nil
	}

	return DeploymentChange{
		Repository: newRepository(event.GetInstallation().GetID(), event.GetRepo()),
		Deployment: deploymentWithStatus(pipelineDeployment(event.GetDeployment()), event.GetDeploymentStatus()),
	}, true, nil
}
