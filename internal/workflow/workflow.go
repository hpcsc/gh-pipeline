package workflow

import (
	"fmt"

	"github.com/rhysd/actionlint"
)

type Workflow struct {
	UpstreamWorkflows []string
}

func Parse(content []byte) (Workflow, error) {
	parsed, errs := actionlint.Parse(content)
	if parsed == nil {
		return Workflow{}, fmt.Errorf("the workflow file is not YAML: %v", errs)
	}

	for _, event := range parsed.On {
		if webhook, ok := event.(*actionlint.WebhookEvent); ok && webhook.EventName() == "workflow_run" {
			var upstream []string
			for _, name := range webhook.Workflows {
				upstream = append(upstream, name.Value)
			}
			return Workflow{UpstreamWorkflows: upstream}, nil
		}
	}

	return Workflow{}, nil
}
