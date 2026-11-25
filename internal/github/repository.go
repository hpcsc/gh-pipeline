package github

import "strings"

type Repository struct {
	ID             int64
	InstallationID int64
	Owner          string
	Name           string
}

func (r Repository) FullName() string {
	return r.Owner + "/" + r.Name
}

func (r Repository) Named(owner, name string) bool {
	return strings.EqualFold(r.Owner, owner) && strings.EqualFold(r.Name, name)
}
