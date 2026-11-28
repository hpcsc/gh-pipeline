package github

import (
	"encoding/json"
	"fmt"
	"strings"

	gogithub "github.com/google/go-github/v93/github"
)

type BranchChange struct {
	Repository Repository
	Branch     string
}

func ReadBranchChange(delivery Delivery) (BranchChange, bool, error) {
	if delivery.Event != "push" {
		return BranchChange{}, false, nil
	}

	var event gogithub.PushEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return BranchChange{}, false, fmt.Errorf("the payload of the delivery %s is not a push payload: %w", delivery.ID, err)
	}
	branch, ofBranch := strings.CutPrefix(event.GetRef(), "refs/heads/")
	pushed := event.GetRepo()
	if !ofBranch || pushed == nil {
		return BranchChange{}, false, nil
	}

	return BranchChange{
		Repository: newRepository(event.GetInstallation().GetID(), &gogithub.Repository{ID: gogithub.Ptr(pushed.GetID()), FullName: gogithub.Ptr(pushed.GetFullName())}),
		Branch:     branch,
	}, true, nil
}
