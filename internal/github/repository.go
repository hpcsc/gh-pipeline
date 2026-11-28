package github

import (
	"strings"

	gogithub "github.com/google/go-github/v93/github"
)

type Repository struct {
	ID             int64
	InstallationID int64
	Owner          string
	Name           string
}

func newRepository(installationID int64, repository *gogithub.Repository) Repository {
	owner, name, _ := strings.Cut(repository.GetFullName(), "/")
	return Repository{ID: repository.GetID(), InstallationID: installationID, Owner: owner, Name: name}
}

func (r Repository) FullName() string {
	return r.Owner + "/" + r.Name
}

func (r Repository) CompareFullName(other Repository) int {
	return strings.Compare(strings.ToLower(r.FullName()), strings.ToLower(other.FullName()))
}

func (r Repository) Named(owner, name string) bool {
	return strings.EqualFold(r.Owner, owner) && strings.EqualFold(r.Name, name)
}
