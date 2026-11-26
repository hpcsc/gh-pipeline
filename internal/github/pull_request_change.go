package github

import (
	"encoding/json"
	"fmt"

	gogithub "github.com/google/go-github/v93/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type PullRequestChange struct {
	Repository  Repository
	PullRequest pipeline.PullRequest
	Closed      bool
}

func ReadPullRequestChange(delivery Delivery) (PullRequestChange, bool, error) {
	if delivery.Event != "pull_request" {
		return PullRequestChange{}, false, nil
	}

	var event gogithub.PullRequestEvent
	if err := json.Unmarshal(delivery.Payload, &event); err != nil {
		return PullRequestChange{}, false, fmt.Errorf("the payload of the delivery %s is not a pull_request payload: %w", delivery.ID, err)
	}
	reported := event.GetPullRequest()
	if reported == nil {
		return PullRequestChange{}, false, nil
	}

	change := PullRequestChange{
		Repository:  newRepository(event.GetInstallation().GetID(), event.GetRepo()),
		PullRequest: pipeline.PullRequest{Number: reported.GetNumber(), Title: reported.GetTitle(), URL: reported.GetHTMLURL()},
	}
	switch event.GetAction() {
	case "opened", "reopened", "synchronize", "edited", "closed":
	default:
		return PullRequestChange{}, false, nil
	}
	if reported.GetState() == "closed" {
		change.Closed = true
		if reported.GetMerged() {
			change.PullRequest.MergeCommitSHA = reported.GetMergeCommitSHA()
		}
		return change, true, nil
	}
	change.PullRequest.HeadSHA = reported.GetHead().GetSHA()
	return change, true, nil
}
