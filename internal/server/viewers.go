package server

import (
	"net/http"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type viewers interface {
	headerOf(r *http.Request) viewerHeader
	listOrAskToSignIn(w http.ResponseWriter, r *http.Request) (repositories repositoryList, message string, answered bool)
	listOrRefuse(w http.ResponseWriter, r *http.Request) (repositories repositoryList, message string, answered bool)
	canRead(r *http.Request) bool
}

type repositoryList []github.Repository

func (l repositoryList) namedBy(r *http.Request) (github.Repository, bool) {
	found := slices.IndexFunc(l, func(repository github.Repository) bool {
		return repository.Named(r.PathValue("owner"), r.PathValue("name"))
	})
	if found < 0 {
		return github.Repository{}, false
	}
	return l[found], true
}
