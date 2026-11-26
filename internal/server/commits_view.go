package server

import (
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const committedAtLayout = "2006-01-02 15:04 UTC"

//go:embed templates/commits.html
var commitsHTML string

type commitsView struct {
	config        Config
	publicAddress *url.URL
	signIns       *signIns
	store         *store.Store
	pages         *template.Template
}

func newCommitsView(config Config, publicAddress *url.URL, signIns *signIns, store *store.Store) *commitsView {
	return &commitsView{
		config:        config,
		publicAddress: publicAddress,
		signIns:       signIns,
		store:         store,
		pages:         template.Must(template.New("commits").Parse(commitsHTML)),
	}
}

func (v *commitsView) show(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	data := struct {
		Viewer           viewerHeader
		FullName         string
		Message          string
		Pushes           []pushRow
		OpenPullRequests []pullRequestRow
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

	pushes, err := v.pushesOf(r.Context(), repository)
	if err != nil {
		v.config.Log.Error("the board cannot read the commits of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the commits of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	openPullRequests, err := v.openPullRequestsOf(r.Context(), repository)
	if err != nil {
		v.config.Log.Error("the board cannot read the pull requests of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the pull requests of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.Pushes = pushes
	data.OpenPullRequests = openPullRequests
	v.render(w, http.StatusOK, data)
}

func (v *commitsView) pushesOf(ctx context.Context, repository github.Repository) ([]pushRow, error) {
	commits, err := v.store.Commits(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	runs := map[string][]pipeline.Run{}
	for _, commit := range commits {
		runs[commit.SHA], err = v.store.Runs(ctx, repository.ID, commit.SHA)
		if err != nil {
			return nil, err
		}
	}

	now := time.Now()
	var rows []pushRow
	for _, push := range pipeline.Pushes(commits, runs, v.config.oldestRunToKeep(now)) {
		rows = append(rows, pushRow{
			Pipeline:    newShownPipeline(pipeline.New(push.Newest, runs[push.Newest.SHA], nil), now),
			Subject:     push.Newest.Subject,
			CommittedAt: push.Newest.CommittedAt.UTC().Format(committedAtLayout),
			OlderCount:  len(push.Older),
		})
	}
	return rows, nil
}

func (v *commitsView) openPullRequestsOf(ctx context.Context, repository github.Repository) ([]pullRequestRow, error) {
	pullRequests, err := v.store.PullRequests(ctx, repository.ID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	var rows []pullRequestRow
	for _, pullRequest := range pullRequests {
		if pullRequest.Merged() {
			continue
		}
		runs, err := v.store.Runs(ctx, repository.ID, pullRequest.HeadSHA)
		if err != nil {
			return nil, err
		}
		rows = append(rows, pullRequestRow{
			Pipeline: newShownPipeline(pipeline.New(pipeline.Commit{SHA: pullRequest.HeadSHA}, runs, nil), now),
			Number:   pullRequest.Number,
			Title:    pullRequest.Title,
		})
	}
	return rows, nil
}

func (v *commitsView) addressOf(repository github.Repository) string {
	return v.publicAddress.JoinPath("repositories", repository.Owner, repository.Name).String()
}

func (v *commitsView) render(w http.ResponseWriter, status int, data any) {
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "commits", data)
}

type pushRow struct {
	Pipeline    shownPipeline
	Subject     string
	CommittedAt string
	OlderCount  int
}

type pullRequestRow struct {
	Pipeline shownPipeline
	Number   int
	Title    string
}

type shownPipeline struct {
	ShortSHA     string
	Runs         []shownRun
	HasOtherRuns bool
}

func newShownPipeline(p pipeline.Pipeline, now time.Time) shownPipeline {
	return shownPipeline{
		ShortSHA:     p.Commit.ShortSHA(),
		Runs:         newShownRuns(p.Runs, now),
		HasOtherRuns: len(p.OtherRuns) > 0,
	}
}

type shownRun struct {
	State string
	Icon  string
	Text  string
}

func newShownRun(run pipeline.Run, now time.Time) shownRun {
	_, started := run.RunTime(now)
	var shown shownRun
	switch {
	case run.Conclusion == "" && started:
		shown = shownRun{State: "in-progress", Icon: "●", Text: "in progress"}
	case run.Conclusion == "":
		shown = shownRun{State: "queued", Icon: "○", Text: "queued"}
	case run.Conclusion == "success":
		shown = shownRun{State: "success", Icon: "✓", Text: "success"}
	case run.Conclusion == "skipped" || run.Conclusion == "neutral":
		shown = shownRun{State: "skipped", Icon: "–", Text: "skipped"}
	case run.Conclusion == "cancelled":
		shown = shownRun{State: "cancelled", Icon: "⊘", Text: "cancelled"}
	default:
		shown = shownRun{State: "failure", Icon: "✗", Text: "failure"}
	}
	shown.Text = run.WorkflowName + ": " + shown.Text
	return shown
}

func newShownRuns(runs []pipeline.Run, now time.Time) []shownRun {
	var shown []shownRun
	for _, run := range runs {
		shown = append(shown, newShownRun(run, now))
		shown = append(shown, newShownRuns(run.Downstream, now)...)
	}
	return shown
}
