package server

import (
	"net/http"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/view"
)

var _ view.Viewers = (*localViewer)(nil)

type localViewer struct {
	repositories view.RepositoryList
	session      *github.Session
}

func newLocalViewer(repositories []github.Repository, session *github.Session) *localViewer {
	sorted := slices.Clone(repositories)
	slices.SortFunc(sorted, github.Repository.CompareFullName)
	return &localViewer{repositories: sorted, session: session}
}

func (v *localViewer) HeaderOf(*http.Request) view.ViewerHeader {
	reason, _ := v.session.TokenProblem()
	return view.ViewerHeader{TokenProblem: reason}
}

func (v *localViewer) ListOrAskToSignIn(http.ResponseWriter, *http.Request) (repositories view.RepositoryList, message string, answered bool) {
	return v.repositories, "", false
}

func (v *localViewer) ListOrRefuse(http.ResponseWriter, *http.Request) (repositories view.RepositoryList, message string, answered bool) {
	return v.repositories, "", false
}

func (v *localViewer) CanRead(r *http.Request) bool {
	_, found := v.repositories.NamedBy(r)
	return found
}
