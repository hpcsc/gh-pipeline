package server

import (
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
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
		Selected         *selectedCommit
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

	now := time.Now()
	pushes, runs, err := v.pushesOf(r.Context(), repository, now)
	if err != nil {
		v.config.Log.Error("the board cannot read the commits of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the commits of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	pullRequests, err := v.store.PullRequests(r.Context(), repository.ID)
	if err != nil {
		v.config.Log.Error("the board cannot read the pull requests of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the pull requests of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}

	selectedSHA := r.PathValue("sha")
	if selectedSHA == "" && len(pushes) > 0 {
		selectedSHA = pushes[0].Newest.SHA
	}
	if selectedSHA != "" {
		selected, found, err := v.selectedCommitOf(r.Context(), repository, selectedSHA, pullRequests, now)
		if err != nil {
			v.config.Log.Error("the board cannot read the selected commit of a repository", "repository", repository.FullName(), "sha", selectedSHA, "error", err)
			data.Message = "The board cannot read this commit from its store."
			v.render(w, http.StatusInternalServerError, data)
			return
		}
		if !found {
			data.Message = "The board holds no commit with this SHA in this repository."
			v.render(w, http.StatusNotFound, data)
			return
		}
		data.Selected = &selected
	}

	openPullRequests, err := v.openPullRequestRowsOf(r.Context(), repository, pullRequests, selectedSHA)
	if err != nil {
		v.config.Log.Error("the board cannot read the pull requests of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the pull requests of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.Pushes = v.pushRowsOf(repository, pushes, runs, selectedSHA)
	data.OpenPullRequests = openPullRequests
	v.render(w, http.StatusOK, data)
}

func (v *commitsView) pushesOf(ctx context.Context, repository github.Repository, now time.Time) ([]pipeline.Push, map[string][]pipeline.Run, error) {
	commits, err := v.store.Commits(ctx, repository.ID)
	if err != nil {
		return nil, nil, err
	}
	runs := map[string][]pipeline.Run{}
	for _, commit := range commits {
		runs[commit.SHA], err = v.store.Runs(ctx, repository.ID, commit.SHA)
		if err != nil {
			return nil, nil, err
		}
	}
	return pipeline.Pushes(commits, runs, v.config.oldestRunToKeep(now)), runs, nil
}

func (v *commitsView) pushRowsOf(repository github.Repository, pushes []pipeline.Push, runs map[string][]pipeline.Run, selectedSHA string) []pushRow {
	var rows []pushRow
	for _, push := range pushes {
		rows = append(rows, pushRow{
			Pipeline:    newShownPipeline(pipeline.New(push.Newest, runs[push.Newest.SHA], nil), v.commitAddressOf(repository, push.Newest.SHA), push.Newest.SHA == selectedSHA),
			Subject:     push.Newest.Subject,
			CommittedAt: push.Newest.CommittedAt.UTC().Format(committedAtLayout),
			OlderCount:  len(push.Older),
		})
	}
	return rows
}

func (v *commitsView) openPullRequestRowsOf(ctx context.Context, repository github.Repository, pullRequests []pipeline.PullRequest, selectedSHA string) ([]pullRequestRow, error) {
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
			Pipeline: newShownPipeline(pipeline.New(pipeline.Commit{SHA: pullRequest.HeadSHA}, runs, nil), v.commitAddressOf(repository, pullRequest.HeadSHA), pullRequest.HeadSHA == selectedSHA),
			Number:   pullRequest.Number,
			Title:    pullRequest.Title,
		})
	}
	return rows, nil
}

func (v *commitsView) selectedCommitOf(ctx context.Context, repository github.Repository, sha string, pullRequests []pipeline.PullRequest, now time.Time) (selectedCommit, bool, error) {
	commit, found, err := v.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}
	if !found {
		return selectedCommit{}, false, nil
	}
	runs, err := v.store.Runs(ctx, repository.ID, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}

	p := pipeline.New(commit, runs, nil)
	selected := selectedCommit{
		SHA:      commit.SHA,
		Subject:  commit.Subject,
		Author:   commit.Author,
		RunCount: p.RunCount(),
		JobCount: p.JobCount(),
	}
	if pullRequest, found := pipeline.PullRequestOf(sha, pullRequests); found {
		selected.PullRequest = &pullRequest
	}
	if state, ok := p.State(); ok {
		selected.State = shownStates[state]
		selected.Completed = state.Completed()
	}
	if duration, ok := p.Duration(now); ok {
		selected.Duration = text.Duration(duration)
	}
	return selected, true, nil
}

func (v *commitsView) commitAddressOf(repository github.Repository, sha string) string {
	return v.publicAddress.JoinPath("repositories", repository.Owner, repository.Name, "commits", sha).String()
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
	Address      string
	Selected     bool
}

func newShownPipeline(p pipeline.Pipeline, address string, selected bool) shownPipeline {
	return shownPipeline{
		ShortSHA:     p.Commit.ShortSHA(),
		Runs:         newShownRuns(p.Runs),
		HasOtherRuns: len(p.OtherRuns) > 0,
		Address:      address,
		Selected:     selected,
	}
}

type shownState struct {
	Class string
	Icon  string
	Text  string
}

var shownStates = map[pipeline.State]shownState{
	pipeline.InProgress: {Class: "in-progress", Icon: text.Icon(pipeline.InProgress), Text: "in progress"},
	pipeline.Queued:     {Class: "queued", Icon: text.Icon(pipeline.Queued), Text: "queued"},
	pipeline.Success:    {Class: "success", Icon: text.Icon(pipeline.Success), Text: "success"},
	pipeline.Skipped:    {Class: "skipped", Icon: text.Icon(pipeline.Skipped), Text: "skipped"},
	pipeline.Cancelled:  {Class: "cancelled", Icon: text.Icon(pipeline.Cancelled), Text: "cancelled"},
	pipeline.Failure:    {Class: "failure", Icon: text.Icon(pipeline.Failure), Text: "failure"},
}

type shownRun struct {
	Name  string
	State shownState
}

func newShownRuns(runs []pipeline.Run) []shownRun {
	var shown []shownRun
	for _, run := range runs {
		shown = append(shown, shownRun{Name: run.WorkflowName, State: shownStates[run.State()]})
		shown = append(shown, newShownRuns(run.Downstream)...)
	}
	return shown
}

type selectedCommit struct {
	SHA         string
	Subject     string
	Author      string
	PullRequest *pipeline.PullRequest
	State       shownState
	RunCount    int
	JobCount    int
	Duration    string
	Completed   bool
}
