package server

import (
	_ "embed"
	"html/template"
	"net/http"
)

//go:embed templates/repositories.html
var repositoriesHTML string

type repositoriesView struct {
	setup       *setup
	viewers     viewers
	commitsView *commitsView
	pages       *template.Template
}

func newRepositoriesView(setup *setup, viewers viewers, commitsView *commitsView) *repositoriesView {
	return &repositoriesView{
		setup:       setup,
		viewers:     viewers,
		commitsView: commitsView,
		pages:       template.Must(template.New("repositories").Parse(repositoriesHTML)),
	}
}

func (v *repositoriesView) show(w http.ResponseWriter, r *http.Request) {
	data := struct {
		Viewer         viewerHeader
		InstallAddress string
		Repositories   []listedRepository
		Message        string
	}{
		Viewer: v.viewers.headerOf(r),
	}
	if v.setup != nil {
		app, _ := v.setup.gitHubApp()
		data.InstallAddress = app.InstallAddress()
	}

	repositories, message, answered := v.viewers.listOrAskToSignIn(w, r)
	if answered {
		return
	}
	if message != "" {
		data.Message = message
		v.render(w, http.StatusBadGateway, data)
		return
	}

	for _, repository := range repositories {
		data.Repositories = append(data.Repositories, listedRepository{FullName: repository.FullName(), CommitsViewAddress: v.commitsView.addressOf(repository)})
	}
	v.render(w, http.StatusOK, data)
}

func (v *repositoriesView) render(w http.ResponseWriter, status int, data any) {
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "repositories", data)
}

type listedRepository struct {
	FullName           string
	CommitsViewAddress string
}
