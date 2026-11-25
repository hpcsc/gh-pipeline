package server

import (
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
)

//go:embed templates/repositories.html
var repositoriesHTML string

type repositoriesView struct {
	publicAddress *url.URL
	setup         *setup
	signIns       *signIns
	pages         *template.Template
}

func newRepositoriesView(publicAddress *url.URL, setup *setup, signIns *signIns) *repositoriesView {
	return &repositoriesView{
		publicAddress: publicAddress,
		setup:         setup,
		signIns:       signIns,
		pages:         template.Must(template.New("repositories").Parse(repositoriesHTML)),
	}
}

func (v *repositoriesView) show(w http.ResponseWriter, r *http.Request) {
	in := v.signIns.attached(r)
	app, _ := v.setup.gitHubApp()
	data := struct {
		Login          string
		SignOutAddress string
		InstallAddress string
		Repositories   []string
		Message        string
	}{
		Login:          in.viewer.Login,
		SignOutAddress: v.publicAddress.JoinPath("/signout").String(),
		InstallAddress: app.InstallAddress(),
	}

	call, cancel := context.WithTimeout(r.Context(), gitHubCallTimeout)
	defer cancel()
	repositories, err := in.repositories(call)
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
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "repositories", data)
}
