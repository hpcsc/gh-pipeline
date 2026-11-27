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
	signIns     *signIns
	commitsView *commitsView
	pages       *template.Template
}

func newRepositoriesView(setup *setup, signIns *signIns, commitsView *commitsView) *repositoriesView {
	return &repositoriesView{
		setup:       setup,
		signIns:     signIns,
		commitsView: commitsView,
		pages:       template.Must(template.New("repositories").Parse(repositoriesHTML)),
	}
}

func (v *repositoriesView) show(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	app, _ := v.setup.gitHubApp()
	data := struct {
		Viewer         viewerHeader
		InstallAddress string
		Repositories   []listedRepository
		Message        string
	}{
		Viewer:         in.header(),
		InstallAddress: app.InstallAddress(),
	}

	repositories, message, signedIn := v.signIns.listOrEndSignIn(w, r)
	if !signedIn {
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
