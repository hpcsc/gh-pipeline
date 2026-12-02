package view

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

//go:embed templates/environments.html
var environmentsHTML string

type environmentsView struct {
	config      Config
	viewers     Viewers
	store       *store.Store
	assets      *assets
	commitsView *commitsView
	pages       *template.Template
}

func newEnvironmentsView(config Config, assets *assets, commitsView *commitsView) *environmentsView {
	return &environmentsView{
		config:      config,
		viewers:     config.Viewers,
		store:       config.Store,
		assets:      assets,
		commitsView: commitsView,
		pages:       pagesOf("environments", environmentsHTML),
	}
}

func (v *environmentsView) show(w http.ResponseWriter, r *http.Request) {
	data := struct {
		Viewer              ViewerHeader
		ReadProblem         *shownReadProblem
		Scripts             []string
		Tab                 string
		FullName            string
		CommitsAddress      string
		EnvironmentsAddress string
		FollowPath          string
		ShownPath           string
		Message             string
		Environments        []environmentRow
	}{
		Viewer:      v.viewers.HeaderOf(r),
		ReadProblem: newShownReadProblem(v.config.ReadProblem),
		Scripts:     []string{v.assets.pathOf("htmx.min.js"), v.assets.pathOf("htmx-ext-sse.min.js"), v.assets.pathOf("board.js")},
		Tab:         "environments",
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

	repository, found := repositories.NamedBy(r)
	if !found {
		data.Message = noSuchRepository
		v.render(w, http.StatusNotFound, data)
		return
	}
	data.FullName = repository.FullName()
	data.CommitsAddress = v.commitsView.addressOf(repository)
	data.EnvironmentsAddress = v.commitsView.addressOf(repository, "environments")

	rows, err := v.rowsOf(r.Context(), repository)
	if err != nil {
		v.config.Log.Error("the board cannot read the deployments of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the deployments of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.FollowPath = v.commitsView.pathOf(repository, "updates")
	data.ShownPath = v.commitsView.pathOf(repository, "environments")
	data.Environments = rows
	v.render(w, http.StatusOK, data)
}

func (v *environmentsView) rowsOf(ctx context.Context, repository github.Repository) ([]environmentRow, error) {
	deployments, err := v.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}

	var rows []environmentRow
	for _, environment := range pipeline.Environments(deployments) {
		row := environmentRow{Name: environment.NameWithMatrixValues()}
		if live := environment.Live; live != nil {
			address, err := v.addressOfDeployedCommit(ctx, repository, live.SHA)
			if err != nil {
				return nil, err
			}
			row.Live = &shownLiveCommit{ShortSHA: live.Commit().ShortSHA(), Subject: live.Subject, Address: address, DeployedAt: newShownTime(live.DeployedAt()), Ref: live.Ref}
			if behind, found := live.CommitsBehindBranch(); found {
				row.Live.Behind = v.wordsOf(behind)
				row.Live.UpToDate = behind.UpToDate()
			}
		}
		if newer := environment.Newer; newer != nil {
			address, err := v.addressOfDeployedCommit(ctx, repository, newer.SHA)
			if err != nil {
				return nil, err
			}
			state, _ := newer.State()
			row.Newer = &shownNewerDeployment{ShortSHA: newer.Commit().ShortSHA(), Address: address, Failed: state == pipeline.Failure}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (v *environmentsView) addressOfDeployedCommit(ctx context.Context, repository github.Repository, sha string) (string, error) {
	_, held, err := v.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		return "", err
	}
	if held {
		return v.commitsView.commitAddressOf(repository, sha), nil
	}

	return (&url.URL{Scheme: "https", Host: v.config.GitHubHost}).JoinPath(repository.Owner, repository.Name, "commit", sha).String(), nil
}

func (v *environmentsView) wordsOf(behind pipeline.CommitsBehind) string {
	switch {
	case !behind.OnBranch:
		return "Not on the branch"
	case behind.UpToDate():
		return "Up to date"
	case behind.Count == 1:
		return "1 commit behind"
	default:
		return fmt.Sprintf("%d commits behind", behind.Count)
	}
}

func (v *environmentsView) render(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Security-Policy", v.config.policyWithScripts())
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "environments", data)
}

type environmentRow struct {
	Name  string
	Live  *shownLiveCommit
	Newer *shownNewerDeployment
}

type shownLiveCommit struct {
	ShortSHA   string
	Subject    string
	Address    string
	DeployedAt shownTime
	Ref        string
	Behind     string
	UpToDate   bool
}

type shownNewerDeployment struct {
	ShortSHA string
	Address  string
	Failed   bool
}
