package server

import (
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

//go:embed templates/commits.html
var commitsHTML string

type commitsView struct {
	publicAddress *url.URL
	signIns       *signIns
	store         *store.Store
	log           *slog.Logger
	pages         *template.Template
}

func newCommitsView(publicAddress *url.URL, signIns *signIns, store *store.Store, log *slog.Logger) *commitsView {
	return &commitsView{
		publicAddress: publicAddress,
		signIns:       signIns,
		store:         store,
		log:           log,
		pages:         template.Must(template.New("commits").Parse(commitsHTML)),
	}
}

func (v *commitsView) show(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	data := struct {
		Viewer   viewerHeader
		FullName string
		Message  string
		NoCommit bool
	}{
		Viewer: in.header(),
	}

	repositories, message, signedIn := v.signIns.readList(w, r)
	if !signedIn {
		return
	}
	if message != "" {
		data.Message = message
		v.render(w, http.StatusBadGateway, data)
		return
	}

	found := slices.IndexFunc(repositories, func(repository github.Repository) bool {
		return repository.Named(r.PathValue("owner"), r.PathValue("name"))
	})
	if found < 0 {
		data.Message = "The board has no repository with this name that you can read."
		v.render(w, http.StatusNotFound, data)
		return
	}
	repository := repositories[found]
	data.FullName = repository.FullName()

	commits, err := v.store.Commits(r.Context(), repository.ID)
	if err != nil {
		v.log.Error("the board cannot read the commits of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the commits of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.NoCommit = len(commits) == 0
	v.render(w, http.StatusOK, data)
}

func (v *commitsView) addressOf(repository github.Repository) string {
	return v.publicAddress.JoinPath("repositories", repository.Owner, repository.Name).String()
}

func (v *commitsView) render(w http.ResponseWriter, status int, data any) {
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "commits", data)
}
