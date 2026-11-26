package github

import (
	"encoding/json"
	"fmt"

	gogithub "github.com/google/go-github/v93/github"
)

type PushChange struct {
	Repository Repository
	Before     string
	After      string
}

func ReadPushChange(delivery Delivery) (PushChange, bool, error) {
	if delivery.Event != "push" {
		return PushChange{}, false, nil
	}

	var event gogithub.PushEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return PushChange{}, false, fmt.Errorf("the payload of the delivery %s is not a push payload: %w", delivery.ID, err)
	}
	pushed := event.GetRepo()
	if event.GetDeleted() || event.GetRef() != "refs/heads/"+pushed.GetDefaultBranch() {
		return PushChange{}, false, nil
	}

	change := PushChange{
		Repository: newRepository(event.GetInstallation().GetID(), &gogithub.Repository{ID: gogithub.Ptr(pushed.GetID()), FullName: gogithub.Ptr(pushed.GetFullName())}),
		After:      event.GetAfter(),
	}
	if !event.GetCreated() {
		change.Before = event.GetBefore()
	}
	return change, true, nil
}
