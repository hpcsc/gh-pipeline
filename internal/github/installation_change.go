package github

import (
	"encoding/json"
	"fmt"
	"strings"

	gogithub "github.com/google/go-github/v93/github"
)

type InstallationChange struct {
	InstallationID int64
	Account        string
	Added          []Repository
	Removed        []Repository
	Deleted        bool
}

func ReadInstallationChange(delivery Delivery) (InstallationChange, bool, error) {
	switch delivery.Event {
	case "installation":
		var event gogithub.InstallationEvent
		if err := json.Unmarshal(delivery.Payload, &event); err != nil {
			return InstallationChange{}, false, fmt.Errorf("the payload of the delivery %s is not an installation payload: %w", delivery.ID, err)
		}

		change := InstallationChange{InstallationID: event.GetInstallation().GetID(), Account: event.GetInstallation().GetAccount().GetLogin()}
		switch event.GetAction() {
		case "created":
			change.Added = change.repositories(event.Repositories)
			return change, true, nil
		case "deleted":
			change.Removed = change.repositories(event.Repositories)
			change.Deleted = true
			return change, true, nil
		}

	case "installation_repositories":
		var event gogithub.InstallationRepositoriesEvent
		if err := json.Unmarshal(delivery.Payload, &event); err != nil {
			return InstallationChange{}, false, fmt.Errorf("the payload of the delivery %s is not an installation_repositories payload: %w", delivery.ID, err)
		}

		change := InstallationChange{InstallationID: event.GetInstallation().GetID(), Account: event.GetInstallation().GetAccount().GetLogin()}
		switch event.GetAction() {
		case "added":
			change.Added = change.repositories(event.RepositoriesAdded)
			return change, true, nil
		case "removed":
			change.Removed = change.repositories(event.RepositoriesRemoved)
			return change, true, nil
		}
	}

	return InstallationChange{}, false, nil
}

func (c InstallationChange) repositories(listed []*gogithub.Repository) []Repository {
	var repositories []Repository
	for _, repository := range listed {
		owner, name, _ := strings.Cut(repository.GetFullName(), "/")
		repositories = append(repositories, Repository{ID: repository.GetID(), InstallationID: c.InstallationID, Owner: owner, Name: name})
	}
	return repositories
}
