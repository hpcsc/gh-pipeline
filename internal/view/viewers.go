package view

import (
	"net/http"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type Viewers interface {
	HeaderOf(r *http.Request) ViewerHeader
	ListOrAskToSignIn(w http.ResponseWriter, r *http.Request) (repositories RepositoryList, message string, answered bool)
	ListOrRefuse(w http.ResponseWriter, r *http.Request) (repositories RepositoryList, message string, answered bool)
	CanRead(r *http.Request) bool
}

type ViewerHeader struct {
	Login          string
	SignOutAddress string
	TokenProblem   string
}

type RepositoryList []github.Repository

func (l RepositoryList) NamedBy(r *http.Request) (github.Repository, bool) {
	found := slices.IndexFunc(l, func(repository github.Repository) bool {
		return repository.Named(r.PathValue("owner"), r.PathValue("name"))
	})
	if found < 0 {
		return github.Repository{}, false
	}
	return l[found], true
}
