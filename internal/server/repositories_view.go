package server

import (
	"context"
	_ "embed"
	"errors"
	"html/template"
	"net/http"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

//go:embed templates/repositories.html
var repositoriesHTML string

type repositoriesView struct {
	setup   *setup
	signIns *signIns
	pages   *template.Template
}

func newRepositoriesView(setup *setup, signIns *signIns) *repositoriesView {
	return &repositoriesView{
		setup:   setup,
		signIns: signIns,
		pages:   template.Must(template.New("repositories").Parse(repositoriesHTML)),
	}
}

func (v *repositoriesView) show(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	app, _ := v.setup.gitHubApp()
	data := struct {
		Viewer         viewerHeader
		InstallAddress string
		Repositories   []string
		Message        string
	}{
		Viewer:         in.header(),
		InstallAddress: app.InstallAddress(),
	}

	call, cancel := context.WithTimeout(r.Context(), gitHubCallTimeout)
	defer cancel()
	repositories, err := in.repositories(call)
	if errors.Is(err, github.ErrUserTokenRefused) {
		v.signIns.end(w, in)
		v.signIns.ask(w, r)
		return
	}
	if err != nil {
		data.Message = "The board cannot read your repositories from GitHub: " + err.Error()
		v.render(w, http.StatusBadGateway, data)
		return
	}

	for _, repository := range repositories {
		data.Repositories = append(data.Repositories, repository.FullName())
	}
	v.render(w, http.StatusOK, data)
}

func (v *repositoriesView) render(w http.ResponseWriter, status int, data any) {
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "repositories", data)
}
