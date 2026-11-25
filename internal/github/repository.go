package github

type Repository struct {
	ID             int64
	InstallationID int64
	Owner          string
	Name           string
}

func (r Repository) FullName() string {
	return r.Owner + "/" + r.Name
}
