package server

import (
	"net/http"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

var _ viewers = (*localViewer)(nil)

type localViewer struct {
	repositories repositoryList
}

func newLocalViewer(repositories []github.Repository) *localViewer {
	sorted := slices.Clone(repositories)
	slices.SortFunc(sorted, github.Repository.CompareFullName)
	return &localViewer{repositories: sorted}
}

func (v *localViewer) headerOf(*http.Request) viewerHeader {
	return viewerHeader{}
}

func (v *localViewer) listOrAskToSignIn(http.ResponseWriter, *http.Request) (repositories repositoryList, message string, answered bool) {
	return v.repositories, "", false
}

func (v *localViewer) listOrRefuse(http.ResponseWriter, *http.Request) (repositories repositoryList, message string, answered bool) {
	return v.repositories, "", false
}

func (v *localViewer) canRead(r *http.Request) bool {
	_, found := v.repositories.namedBy(r)
	return found
}
