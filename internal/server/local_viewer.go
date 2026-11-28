package server

import (
	"net/http"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

var _ viewers = (*localViewer)(nil)

type localViewer struct {
	repositories repositoryList
	session      *github.Session
}

func newLocalViewer(repositories []github.Repository, session *github.Session) *localViewer {
	sorted := slices.Clone(repositories)
	slices.SortFunc(sorted, github.Repository.CompareFullName)
	return &localViewer{repositories: sorted, session: session}
}

func (v *localViewer) headerOf(*http.Request) viewerHeader {
	reason, _ := v.session.TokenProblem()
	return viewerHeader{TokenProblem: reason}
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
