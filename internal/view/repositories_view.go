package view

import (
	_ "embed"
	"html/template"
	"net/http"
)

//go:embed templates/repositories.html
var repositoriesHTML string

type repositoriesView struct {
	installAddress func() string
	viewers        Viewers
	commitsView    *commitsView
	pages          *template.Template
}

func newRepositoriesView(config Config, commitsView *commitsView) *repositoriesView {
	return &repositoriesView{
		installAddress: config.InstallAddress,
		viewers:        config.Viewers,
		commitsView:    commitsView,
		pages:          template.Must(template.New("repositories").Parse(repositoriesHTML)),
	}
}

func (v *repositoriesView) show(w http.ResponseWriter, r *http.Request) {
	data := struct {
		Viewer         ViewerHeader
		InstallAddress string
		Repositories   []listedRepository
		Message        string
	}{
		Viewer: v.viewers.HeaderOf(r),
	}
	if v.installAddress != nil {
		data.InstallAddress = v.installAddress()
	}

	repositories, message, answered := v.viewers.ListOrAskToSignIn(w, r)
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
