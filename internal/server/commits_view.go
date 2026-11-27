package server

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/layout"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/rivo/uniseg"
)

const (
	committedAtLayout = "2006-01-02 15:04 UTC"
	noSuchRepository  = "The board has no repository with this name that you can read."
	startPointColumns = 22
	runNameColumns    = 24
	jobNameColumns    = 21
	yamlNameColumns   = 15
	commitsPolicy     = contentPolicy + "; script-src 'self'; connect-src 'self'"
)

//go:embed templates/commits.html
var commitsHTML string

type commitsView struct {
	config        Config
	publicAddress *url.URL
	signIns       *signIns
	store         *store.Store
	scripts       *scripts
	pages         *template.Template
}

func newCommitsView(config Config, publicAddress *url.URL, signIns *signIns, store *store.Store, scripts *scripts) *commitsView {
	return &commitsView{
		config:        config,
		publicAddress: publicAddress,
		signIns:       signIns,
		store:         store,
		scripts:       scripts,
		pages:         template.Must(template.New("commits").Parse(commitsHTML)),
	}
}

func (v *commitsView) show(w http.ResponseWriter, r *http.Request) {
	in := signInOf(r)
	data := struct {
		Viewer           viewerHeader
		Scripts          []string
		FullName         string
		FollowPath       string
		ShownPath        string
		Message          string
		Pushes           []pushRow
		OpenPullRequests []pullRequestRow
		Selected         *selectedCommit
	}{
		Viewer:  in.header(),
		Scripts: []string{v.scripts.pathOf("htmx.min.js"), v.scripts.pathOf("htmx-ext-sse.min.js"), v.scripts.pathOf("board.js")},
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

	repository, found := v.signIns.repositoryOf(r, repositories)
	if !found {
		data.Message = noSuchRepository
		v.render(w, http.StatusNotFound, data)
		return
	}
	data.FullName = repository.FullName()
	data.FollowPath = v.pathOf(repository, "updates")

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
	data.ShownPath = v.pathOf(repository)
	if selectedSHA != "" {
		data.ShownPath = v.pathOf(repository, "commits", selectedSHA)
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
	commits, err := v.store.Commits(ctx, repository.ID, commitsToBackfill)
	if err != nil {
		return nil, nil, err
	}
	runs := map[string][]pipeline.Run{}
	for _, commit := range commits {
		runs[commit.SHA], _, err = v.runsOf(ctx, repository, commit.SHA)
		if err != nil {
			return nil, nil, err
		}
	}
	return pipeline.Pushes(commits, runs, v.config.oldestRunToKeep(now)), runs, nil
}

func (v *commitsView) runsOf(ctx context.Context, repository github.Repository, sha string) ([]pipeline.Run, github.WorkflowFiles, error) {
	runs, err := v.store.Runs(ctx, repository.ID, sha)
	if err != nil {
		return nil, nil, err
	}
	files, err := v.store.WorkflowFiles(ctx, repository.ID, sha)
	if err != nil {
		return nil, nil, err
	}
	return files.GiveUpstreamWorkflows(runs), files, nil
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
		runs, _, err := v.runsOf(ctx, repository, pullRequest.HeadSHA)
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
	held, found, err := v.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}
	if !found {
		return selectedCommit{}, false, nil
	}
	runs, files, err := v.runsOf(ctx, repository, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}

	p := pipeline.New(held.Commit, files.GiveYAMLJobs(runs), nil)
	selected := selectedCommit{
		SHA:       held.SHA,
		Subject:   held.Subject,
		Author:    held.Author,
		RunCount:  p.RunCount(),
		JobCount:  p.JobCount(),
		OtherRuns: newOtherRunRows(p.OtherRuns),
	}
	if pullRequest, found := pipeline.PullRequestOf(sha, pullRequests); found {
		selected.PullRequest = &pullRequest
	}
	if state, ok := p.State(); ok {
		selected.State = shownStates[state]
		selected.Completed = state.Completed()
	}
	if duration, ok := p.Duration(now); ok {
		selected.Duration = newShownDuration(text.Duration(duration), duration, !selected.Completed)
	}
	var startedBy *pipeline.PullRequest
	if !held.OnDefaultBranch {
		startedBy = selected.PullRequest
	}
	selected.Graph = newShownGraph(p, startedBy, now)
	return selected, true, nil
}

func (v *commitsView) commitAddressOf(repository github.Repository, sha string) string {
	return v.publicAddress.JoinPath("repositories", repository.Owner, repository.Name, "commits", sha).String()
}

func (v *commitsView) pathOf(repository github.Repository, below ...string) string {
	return (&url.URL{Path: "/"}).JoinPath(append([]string{"repositories", repository.Owner, repository.Name}, below...)...).String()
}

func (v *commitsView) addressOf(repository github.Repository) string {
	return v.publicAddress.JoinPath("repositories", repository.Owner, repository.Name).String()
}

func (v *commitsView) render(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Security-Policy", commitsPolicy)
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

type shownDuration struct {
	Text     string
	Seconds  int
	CountsUp bool
}

func newShownDuration(text string, duration time.Duration, countsUp bool) shownDuration {
	return shownDuration{Text: text, Seconds: int(max(duration, 0) / time.Second), CountsUp: countsUp}
}

type selectedCommit struct {
	SHA         string
	Subject     string
	Author      string
	PullRequest *pipeline.PullRequest
	State       shownState
	RunCount    int
	JobCount    int
	Duration    shownDuration
	Completed   bool
	Graph       shownGraph
	OtherRuns   []otherRunRow
}

type otherRunRow struct {
	Name    string
	Event   string
	State   shownState
	Address string
}

func newOtherRunRows(runs []pipeline.Run) []otherRunRow {
	var rows []otherRunRow
	for _, run := range runs {
		rows = append(rows, otherRunRow{Name: run.WorkflowName, Event: run.Event, State: shownStates[run.State()], Address: run.URL})
		rows = append(rows, newOtherRunRows(run.Downstream)...)
	}
	return rows
}

type shownGraph struct {
	Width       int
	Height      int
	StartPoints []shownStartPoint
	Lines       []layout.Line
	RunBoxes    []shownRunBox
}

func newShownGraph(p pipeline.Pipeline, startedBy *pipeline.PullRequest, now time.Time) shownGraph {
	graph := layout.Place(p)
	shown := shownGraph{
		Width:  graph.Width,
		Height: graph.Height,
		Lines:  graph.Lines,
	}
	for _, start := range graph.StartPoints {
		shown.StartPoints = append(shown.StartPoints, newShownStartPoint(start, p.Commit, startedBy))
	}
	for _, box := range graph.RunBoxes {
		shown.RunBoxes = append(shown.RunBoxes, newShownRunBox(box, now))
	}
	return shown
}

type shownStartPoint struct {
	X                   int
	Y                   int
	Width               int
	Height              int
	Label               string
	PullRequestTitle    string
	CutPullRequestTitle string
	ShortSHA            string
	Subject             string
	CutSubject          string
	Actor               string
	CutActor            string
}

func newShownStartPoint(start layout.StartPoint, commit pipeline.Commit, startedBy *pipeline.PullRequest) shownStartPoint {
	shown := shownStartPoint{
		X:          start.X,
		Y:          start.Y,
		Width:      start.Width,
		Height:     start.Height,
		Label:      "Push",
		ShortSHA:   commit.ShortSHA(),
		Subject:    commit.Subject,
		CutSubject: cut(commit.Subject, startPointColumns),
	}
	switch {
	case start.Run != nil:
		shown.Label = "Manual run"
		shown.Actor = start.Run.Actor
		shown.CutActor = cut(start.Run.Actor, startPointColumns-len("by "))
	case startedBy != nil:
		shown.Label = fmt.Sprintf("Pull request #%d", startedBy.Number)
		shown.PullRequestTitle = startedBy.Title
		shown.CutPullRequestTitle = cut(startedBy.Title, startPointColumns)
	}
	return shown
}

type shownRunBox struct {
	X                int
	Y                int
	Width            int
	Height           int
	Name             string
	CutName          string
	State            shownState
	RunTime          shownDuration
	UpstreamNotFound bool
	Address          string
	JobBoxes         []shownJobBox
	Lines            []layout.Line
}

func newShownRunBox(box layout.RunBox, now time.Time) shownRunBox {
	runTime, _ := box.Run.RunTime(now)
	shown := shownRunBox{
		X:                box.X,
		Y:                box.Y,
		Width:            box.Width,
		Height:           box.Height,
		Name:             box.Run.WorkflowName,
		CutName:          cut(box.Run.WorkflowName, runNameColumns),
		State:            shownStates[box.Run.State()],
		RunTime:          newShownDuration(text.RunTimeOrStatus(box.Run, now), runTime, box.Run.State() == pipeline.InProgress),
		UpstreamNotFound: box.Run.UpstreamNotFound(),
		Address:          box.Run.URL,
		Lines:            box.Lines,
	}
	for _, jobBox := range box.JobBoxes {
		shown.JobBoxes = append(shown.JobBoxes, newShownJobBox(jobBox, box.Run, now))
	}
	return shown
}

type shownJobBox struct {
	X       int
	Y       int
	Width   int
	Height  int
	Name    string
	CutName string
	State   shownState
	RunTime shownDuration
	Address string
	Icons   []shownIcon
}

func newShownJobBox(box layout.JobBox, run pipeline.Run, now time.Time) shownJobBox {
	addressOf := func(job pipeline.Job) string {
		return run.URL + "/job/" + strconv.FormatInt(job.ID, 10)
	}
	shown := shownJobBox{X: box.X, Y: box.Y, Width: box.Width, Height: box.Height}
	if len(box.Icons) == 0 {
		job := box.Jobs[0]
		shown.Name = job.Name
		shown.CutName = cut(job.Name, jobNameColumns)
		shown.State = shownStates[job.State()]
		runTime, _ := job.RunTime(now)
		shown.RunTime = newShownDuration(text.JobRunTimeOrStatus(job, now), runTime, job.State() == pipeline.InProgress)
		shown.Address = addressOf(job)
		return shown
	}

	shown.Name = box.YAMLJob.Name
	shown.CutName = cut(shown.Name, yamlNameColumns)
	for _, icon := range box.Icons {
		shown.Icons = append(shown.Icons, shownIcon{
			X:            icon.X,
			Y:            icon.Y,
			Width:        icon.Width,
			Height:       icon.Height,
			Name:         icon.Job.Name,
			MatrixValues: icon.Job.MatrixValues,
			State:        shownStates[icon.Job.State()],
			Address:      addressOf(icon.Job),
		})
	}
	return shown
}

type shownIcon struct {
	X            int
	Y            int
	Width        int
	Height       int
	Name         string
	MatrixValues string
	State        shownState
	Address      string
}

func cut(full string, columns int) string {
	if uniseg.StringWidth(full) <= columns {
		return full
	}

	var kept strings.Builder
	width := 0
	graphemes := uniseg.NewGraphemes(full)
	for graphemes.Next() {
		if width+graphemes.Width() > columns-1 {
			break
		}
		kept.WriteString(graphemes.Str())
		width += graphemes.Width()
	}
	return kept.String() + "…"
}
