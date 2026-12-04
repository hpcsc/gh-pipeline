package view

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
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
	shownTimeLayout        = "2006-01-02 15:04 UTC"
	noSuchRepository       = "The board has no repository with this name that you can read."
	startPointColumns      = 22
	workflowNameColumns    = 21
	jobNameColumns         = 21
	yamlNameColumns        = 15
	oneJobKeyLineColumns   = 25
	manyJobsKeyLineColumns = 17
	mostNeedsShown         = 10
	branchesInSelector     = 100
)

//go:embed templates/commits.html
var commitsHTML string

//go:embed templates/icons.html
var iconsHTML string

type commitsView struct {
	config    Config
	linksFrom *url.URL
	viewers   Viewers
	store     *store.Store
	assets    *assets
	pages     *template.Template
}

func newCommitsView(config Config, assets *assets) *commitsView {
	return &commitsView{
		config:    config,
		linksFrom: config.LinksFrom,
		viewers:   config.Viewers,
		store:     config.Store,
		assets:    assets,
		pages:     template.Must(pagesOf("commits", commitsHTML).Parse(iconsHTML)),
	}
}

func (v *commitsView) show(w http.ResponseWriter, r *http.Request) {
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
		ShownBranch         string
		ShowsOtherBranch    bool
		Backfilled          bool
		Branches            []selectorEntry
		CommitForm          commitForm
		Pushes              []pushRow
		OpenPullRequests    []pullRequestRow
		Selected            *selectedCommit
	}{
		Viewer:      v.viewers.HeaderOf(r),
		ReadProblem: newShownReadProblem(v.config.ReadProblem),
		Scripts:     []string{v.assets.pathOf("htmx.min.js"), v.assets.pathOf("htmx-ext-sse.min.js"), v.assets.pathOf("board.js")},
		Tab:         "commits",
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
	data.CommitsAddress = v.addressOf(repository)
	data.EnvironmentsAddress = v.addressOf(repository, "environments")
	data.FollowPath = v.pathOf(repository, "updates")

	now := time.Now()
	branches, err := v.branchesOf(r.Context(), repository, now)
	if err != nil {
		v.config.Log.Error("the board cannot read the branches of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the branches of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	shown := branches.shownBranchOf(r.URL.Query().Get("branch"))
	served := branches.lists(shown)
	var held store.HeldBranch
	if !branches.isDefault(shown) {
		held, _, err = v.store.Branch(r.Context(), repository.ID, shown)
		if err != nil {
			v.config.Log.Error("the board cannot read the branches of a repository", "repository", repository.FullName(), "error", err)
			data.Message = "The board cannot read the branches of this repository from its store."
			v.render(w, http.StatusInternalServerError, data)
			return
		}
		served = served || held.Backfilled
	}
	if !served {
		data.Message = "The board lists no branch with this name in this repository."
		v.render(w, http.StatusNotFound, data)
		return
	}
	query := branches.queryOf(shown)
	input := r.URL.Query().Get("commit")
	var openFailure error
	if r.URL.Query().Has("commit") {
		found, err := v.config.FindCommit(r.Context(), repository, input)
		if err == nil {
			opens, openErr := v.openFoundCommit(context.WithoutCancel(r.Context()), r, repository, found)
			if openErr != nil {
				v.config.Log.Error("the board cannot keep an opened commit", "repository", repository.FullName(), "sha", found.SHA, "error", openErr)
				data.Message = "The board cannot keep this commit in its store."
				v.render(w, http.StatusInternalServerError, data)
				return
			}
			if opens {
				http.Redirect(w, r, v.commitAddressOf(repository, found.SHA)+query, http.StatusSeeOther)
				return
			}
			err = errors.New("a request from another site cannot keep a commit in the store. Select Open to keep it and read its runs from GitHub")
		}
		if r.Context().Err() != nil {
			return
		}
		openFailure = err
	}
	data.ShownBranch = shown
	data.ShowsOtherBranch = !branches.isDefault(shown)
	data.Branches = v.branchSelectorOf(repository, branches, shown)

	if data.ShowsOtherBranch && !held.Backfilled && !held.ToBackfill {
		if err := v.config.MarkBranchToBackfill(r.Context(), repository.ID, shown); err != nil {
			v.config.Log.Error("the board cannot mark a branch to backfill", "repository", repository.FullName(), "branch", shown, "error", err)
			data.Message = "The board cannot ask for the commits of this branch in its store."
			v.render(w, http.StatusInternalServerError, data)
			return
		}
	}
	data.Backfilled = held.Backfilled

	var commits []pipeline.Commit
	switch {
	case !data.ShowsOtherBranch:
		commits, err = v.store.Commits(r.Context(), repository.ID, v.config.CommitsShown)
	case held.Backfilled:
		commits, err = v.store.BranchCommits(r.Context(), repository.ID, shown, v.config.CommitsShown)
	}
	var pushes []pipeline.Push
	var runs map[string][]pipeline.Run
	if err == nil {
		pushes, runs, err = v.pushesOf(r.Context(), repository, commits, now)
	}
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
	deployments, err := v.store.Deployments(r.Context(), repository.ID)
	if err != nil {
		v.config.Log.Error("the board cannot read the deployments of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the deployments of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	liveIn := v.liveEnvironmentsOf(deployments)

	selectedSHA := r.PathValue("sha")
	if selectedSHA == "" && len(pushes) > 0 {
		selectedSHA = pushes[0].Newest.SHA
	}
	selection := selection{addresses: v.detailsAddressesOf(repository, selectedSHA, query), runID: r.PathValue("run"), jobID: r.PathValue("job")}
	if selectedSHA != "" {
		selected, found, err := v.selectedCommitOf(r.Context(), repository, selectedSHA, pullRequests, deployments, selection, now)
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
		if selection.namesRun() && selected.Run == nil {
			data.Message = "The board holds no run with this ID on this commit."
			v.render(w, http.StatusNotFound, data)
			return
		}
		if selection.namesJob() && selected.JobBox == nil {
			data.Message = "The board holds no job with this ID on this commit."
			v.render(w, http.StatusNotFound, data)
			return
		}
		data.Selected = &selected
	}
	data.ShownPath = v.pathOf(repository) + query
	if selectedSHA != "" {
		data.ShownPath = v.pathOf(repository, append([]string{"commits", selectedSHA}, selection.belowCommit()...)...) + query
	}
	formBranch := ""
	if data.ShowsOtherBranch {
		formBranch = shown
	}
	data.CommitForm = newCommitForm(formBranch, input, openFailure)

	openPullRequests, err := v.openPullRequestRowsOf(r.Context(), repository, pullRequests, selectedSHA, liveIn, query)
	if err != nil {
		v.config.Log.Error("the board cannot read the pull requests of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the pull requests of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.Pushes = v.pushRowsOf(repository, pushes, runs, selectedSHA, liveIn, query)
	data.OpenPullRequests = openPullRequests
	v.render(w, http.StatusOK, data)
}

func (v *commitsView) openFoundCommit(ctx context.Context, r *http.Request, repository github.Repository, commit pipeline.Commit) (opens bool, err error) {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true, v.config.KeepOpenedCommit(ctx, repository.ID, commit)
	}
	_, held, err := v.store.Commit(ctx, repository.ID, commit.SHA)
	return held, err
}

func (v *commitsView) branchesOf(ctx context.Context, repository github.Repository, now time.Time) (selectorBranches, error) {
	defaultBranch, found, err := v.store.DefaultBranch(ctx, repository.ID)
	if err != nil {
		return selectorBranches{}, err
	}
	if !found {
		return selectorBranches{}, nil
	}
	otherBranches, err := v.store.OtherBranchesWithRunsSince(ctx, repository.ID, now.Add(-v.config.BranchSelectorPeriod), branchesInSelector)
	if err != nil {
		return selectorBranches{}, err
	}
	return selectorBranches{defaultBranch: defaultBranch, otherBranches: otherBranches}, nil
}

func (v *commitsView) branchSelectorOf(repository github.Repository, branches selectorBranches, shown string) []selectorEntry {
	var entries []selectorEntry
	for _, name := range branches.names() {
		entries = append(entries, selectorEntry{Name: name, Address: v.addressOf(repository) + branches.queryOf(name), Shown: name == shown})
	}
	return entries
}

func (v *commitsView) pushesOf(ctx context.Context, repository github.Repository, commits []pipeline.Commit, now time.Time) ([]pipeline.Push, map[string][]pipeline.Run, error) {
	var err error
	runs := map[string][]pipeline.Run{}
	for _, commit := range commits {
		runs[commit.SHA], _, err = v.runsOf(ctx, repository, commit.SHA)
		if err != nil {
			return nil, nil, err
		}
	}
	return pipeline.Pushes(commits, runs, v.config.OldestRunToKeep(now)), runs, nil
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

func (v *commitsView) liveEnvironmentsOf(deployments pipeline.Deployments) map[string][]string {
	liveIn := map[string][]string{}
	for _, environment := range pipeline.Environments(deployments) {
		if environment.Live != nil {
			liveIn[environment.Live.SHA] = append(liveIn[environment.Live.SHA], environment.NameWithMatrixValues())
		}
	}
	return liveIn
}

func (v *commitsView) pushRowsOf(repository github.Repository, pushes []pipeline.Push, runs map[string][]pipeline.Run, selectedSHA string, liveIn map[string][]string, query string) []pushRow {
	var rows []pushRow
	for _, push := range pushes {
		rows = append(rows, pushRow{
			Pipeline:    newShownPipeline(pipeline.New(push.Newest, runs[push.Newest.SHA], nil), v.commitAddressOf(repository, push.Newest.SHA)+query, push.Newest.SHA == selectedSHA, liveIn[push.Newest.SHA]),
			Subject:     push.Newest.Subject,
			CommittedAt: newShownTime(push.Newest.CommittedAt),
			OlderCount:  len(push.Older),
		})
	}
	return rows
}

func (v *commitsView) openPullRequestRowsOf(ctx context.Context, repository github.Repository, pullRequests []pipeline.PullRequest, selectedSHA string, liveIn map[string][]string, query string) ([]pullRequestRow, error) {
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
			Pipeline: newShownPipeline(pipeline.New(pipeline.Commit{SHA: pullRequest.HeadSHA}, runs, nil), v.commitAddressOf(repository, pullRequest.HeadSHA)+query, pullRequest.HeadSHA == selectedSHA, liveIn[pullRequest.HeadSHA]),
			Number:   pullRequest.Number,
			Title:    pullRequest.Title,
		})
	}
	return rows, nil
}

func (v *commitsView) selectedCommitOf(ctx context.Context, repository github.Repository, sha string, pullRequests []pipeline.PullRequest, deployments pipeline.Deployments, selection selection, now time.Time) (selectedCommit, bool, error) {
	held, found, err := v.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}
	if !found {
		return selectedCommit{}, false, nil
	}
	selected := selectedCommit{SHA: held.SHA, Subject: held.Subject, Author: held.Author, ToBackfill: held.ToBackfill}
	if pullRequest, found := pipeline.PullRequestOf(sha, pullRequests); found {
		selected.PullRequest = &pullRequest
	}
	if held.ToBackfill {
		return selected, true, nil
	}
	runs, files, err := v.runsOf(ctx, repository, sha)
	if err != nil {
		return selectedCommit{}, false, err
	}

	p := pipeline.New(held.Commit, files.GiveConcurrencyGroups(files.Give(runs, nil, deployments), repository, sha), nil)
	finder, err := v.groupRunFinderOf(ctx, repository, p, files, selection.addresses.query)
	if err != nil {
		return selectedCommit{}, false, err
	}
	selected.RunCount = p.RunCount()
	selected.JobCount = p.JobCount()
	selected.ReachedEnvironments = newShownReachedEnvironments(p.ReachedEnvironments())
	selected.OtherRuns = newOtherRunRows(p.OtherRuns)
	if state, ok := p.State(); ok {
		selected.State = shownStates[state]
		selected.Completed = state.Completed()
	}
	if duration, ok := p.Duration(now); ok {
		selected.Duration = newShownDuration(text.Duration(duration), duration, !selected.Completed)
	}
	var startedBy *pipeline.PullRequest
	if !held.OnDefaultBranch && !held.OnBackfilledBranch {
		startedBy = selected.PullRequest
	}
	graph := layout.Place(p)
	selected.Graph = newShownGraph(graph, p.Commit, startedBy, selection, finder, now)
	selected.Timeline = newShownTimeline(p, now)
	for _, run := range p.RunsAtEveryDepth() {
		if selection.selects(run) {
			details := newRunDetails(run, p, selection, finder)
			selected.Run = &details
		}
	}
	for _, runBox := range graph.RunBoxes {
		for _, jobBox := range runBox.JobBoxes {
			if selection.selectsBoxOf(jobBox.Jobs) {
				details := newJobBoxDetails(jobBox, runBox.Run, selection, finder, now)
				selected.JobBox = &details
			}
		}
	}
	return selected, true, nil
}

func (v *commitsView) groupRunFinderOf(ctx context.Context, repository github.Repository, p pipeline.Pipeline, files github.WorkflowFiles, query string) (groupRunFinder, error) {
	var runsThatCanHold []github.RunOfCommit
	if p.WaitsForConcurrencyGroup() {
		var err error
		if runsThatCanHold, err = v.store.RunsThatCanHoldConcurrencyGroups(ctx, repository.ID); err != nil {
			return groupRunFinder{}, err
		}
	}
	var spans []store.Span
	for _, run := range p.RunsAtEveryDepth() {
		if from, to, canBeReplaced := run.ReplacementSpan(); canBeReplaced {
			spans = append(spans, store.Span{From: from, To: to})
		}
	}
	runsCreatedInSpans, err := v.store.RunsCreatedIn(ctx, repository.ID, spans)
	if err != nil {
		return groupRunFinder{}, err
	}
	return newGroupRunFinder(files, runsThatCanHold, runsCreatedInSpans, func(sha string) detailsAddresses {
		return v.detailsAddressesOf(repository, sha, query)
	}), nil
}

func (v *commitsView) commitAddressOf(repository github.Repository, sha string) string {
	return v.linksFrom.JoinPath("repositories", repository.Owner, repository.Name, "commits", sha).String()
}

func (v *commitsView) detailsAddressesOf(repository github.Repository, sha, query string) detailsAddresses {
	return detailsAddresses{commitAddress: v.commitAddressOf(repository, sha), query: query}
}

func (v *commitsView) pathOf(repository github.Repository, below ...string) string {
	return (&url.URL{Path: "/"}).JoinPath(append([]string{"repositories", repository.Owner, repository.Name}, below...)...).String()
}

func (v *commitsView) addressOf(repository github.Repository, below ...string) string {
	return v.linksFrom.JoinPath(append([]string{"repositories", repository.Owner, repository.Name}, below...)...).String()
}

func (v *commitsView) render(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Security-Policy", v.config.policyWithScripts())
	w.WriteHeader(status)
	_ = v.pages.ExecuteTemplate(w, "commits", data)
}

type selectorEntry struct {
	Name    string
	Address string
	Shown   bool
}

type selectorBranches struct {
	defaultBranch string
	otherBranches []pipeline.Branch
}

func (b selectorBranches) shownBranchOf(asked string) string {
	if asked == "" {
		return b.defaultBranch
	}
	return asked
}

func (b selectorBranches) lists(name string) bool {
	if name == b.defaultBranch {
		return true
	}
	for _, other := range b.otherBranches {
		if other.Name == name {
			return true
		}
	}
	return false
}

func (b selectorBranches) isDefault(name string) bool {
	return name == b.defaultBranch
}

func (b selectorBranches) queryOf(name string) string {
	if b.isDefault(name) {
		return ""
	}
	return "?" + url.Values{"branch": {name}}.Encode()
}

func (b selectorBranches) names() []string {
	if b.defaultBranch == "" {
		return nil
	}
	names := []string{b.defaultBranch}
	for _, other := range b.otherBranches {
		names = append(names, other.Name)
	}
	return names
}

type pushRow struct {
	Pipeline    shownPipeline
	Subject     string
	CommittedAt shownTime
	OlderCount  int
}

type pullRequestRow struct {
	Pipeline shownPipeline
	Number   int
	Title    string
}

type shownPipeline struct {
	ShortSHA         string
	Runs             []shownRun
	HasOtherRuns     bool
	Address          string
	Selected         bool
	LiveChip         string
	LiveEnvironments string
}

func newShownPipeline(p pipeline.Pipeline, address string, selected bool, liveIn []string) shownPipeline {
	shown := shownPipeline{
		ShortSHA:         p.Commit.ShortSHA(),
		Runs:             newShownRuns(p.Runs),
		HasOtherRuns:     len(p.OtherRuns) > 0,
		Address:          address,
		Selected:         selected,
		LiveEnvironments: strings.Join(liveIn, ", "),
	}
	switch {
	case len(liveIn) > 2:
		shown.LiveChip = fmt.Sprintf("Live in %d environments", len(liveIn))
	case len(liveIn) > 0:
		shown.LiveChip = "Live: " + shown.LiveEnvironments
	}
	return shown
}

type shownState struct {
	Class string
	Text  string
}

var shownStates = map[pipeline.State]shownState{
	pipeline.InProgress: {Class: "in-progress", Text: "in progress"},
	pipeline.Queued:     {Class: "queued", Text: "queued"},
	pipeline.Success:    {Class: "success", Text: "success"},
	pipeline.Skipped:    {Class: "skipped", Text: "skipped"},
	pipeline.Cancelled:  {Class: "cancelled", Text: "cancelled"},
	pipeline.Failure:    {Class: "failure", Text: "failure"},
}

func newShownJobState(job pipeline.Job) shownState {
	state := shownStates[job.State()]
	if job.WaitsForApproval() {
		state.Text = "waits for approval"
	}
	return state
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

func newShownRunTime(run pipeline.Run, now time.Time) shownDuration {
	runTime, _ := run.RunTime(now)
	return newShownDuration(text.RunTimeOrStatus(run, now), runTime, run.State() == pipeline.InProgress)
}

func newShownJobRunTime(job pipeline.Job, run pipeline.Run, now time.Time) shownDuration {
	switch {
	case job.WaitsForApproval():
		return shownDuration{Text: "Waits for approval"}
	case run.JobEndedWithNoApproval(job):
		return shownDuration{Text: newShownJobState(job).Text}
	}
	runTime, _ := job.RunTime(now)
	return newShownDuration(text.JobRunTimeOrStatus(job, now), runTime, job.State() == pipeline.InProgress)
}

type shownTime struct {
	Datetime string
	Text     string
}

func newShownTime(at time.Time) shownTime {
	return shownTime{Datetime: at.UTC().Format(time.RFC3339), Text: at.UTC().Format(shownTimeLayout)}
}

type selectedCommit struct {
	SHA                 string
	Subject             string
	Author              string
	PullRequest         *pipeline.PullRequest
	ToBackfill          bool
	State               shownState
	RunCount            int
	JobCount            int
	Duration            shownDuration
	Completed           bool
	ReachedEnvironments []shownReachedEnvironment
	Graph               shownGraph
	Timeline            shownTimeline
	Run                 *runDetails
	JobBox              *jobBoxDetails
	OtherRuns           []otherRunRow
}

type shownReachedEnvironment struct {
	Name        string
	TimeToReach string
}

func newShownReachedEnvironments(reached []pipeline.ReachedEnvironment) []shownReachedEnvironment {
	var shown []shownReachedEnvironment
	for _, entry := range reached {
		shown = append(shown, shownReachedEnvironment{Name: entry.Environment.NameWithMatrixValues(), TimeToReach: text.Duration(entry.TimeToReach)})
	}
	return shown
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
	Lines       []shownLine
	RunBoxes    []shownRunBox
}

func newShownGraph(graph layout.Graph, commit pipeline.Commit, startedBy *pipeline.PullRequest, selection selection, finder groupRunFinder, now time.Time) shownGraph {
	shown := shownGraph{
		Width:  graph.Width,
		Height: graph.Height,
	}
	for _, line := range graph.Lines {
		shown.Lines = append(shown.Lines, newShownLine(line, labelOfRunLink(line.RunLink)...))
	}
	for _, start := range graph.StartPoints {
		shown.StartPoints = append(shown.StartPoints, newShownStartPoint(start, commit, startedBy))
	}
	for _, box := range graph.RunBoxes {
		shown.RunBoxes = append(shown.RunBoxes, newShownRunBox(box, selection, finder, now))
	}
	return shown
}

type shownLine struct {
	FromX   int
	FromY   int
	ToX     int
	ToY     int
	MiddleX int
	Dashed  bool
	LabelX  int
	LabelY  int
	Label   []string
}

func newShownLine(line layout.Line, label ...string) shownLine {
	return shownLine{FromX: line.FromX, FromY: line.FromY, ToX: line.ToX, ToY: line.ToY, MiddleX: (line.FromX + line.ToX) / 2, Dashed: line.Dashed, LabelX: line.LabelX, LabelY: line.LabelY, Label: label}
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
	X                    int
	Y                    int
	Width                int
	Height               int
	Name                 string
	CutName              string
	State                shownState
	RunTime              shownDuration
	ConcurrencyGroupText string
	UpstreamNotFound     bool
	Address              string
	DetailsAddress       string
	Selected             bool
	JobBoxes             []shownJobBox
	Lines                []shownLine
}

func newShownRunBox(box layout.RunBox, selection selection, finder groupRunFinder, now time.Time) shownRunBox {
	shown := shownRunBox{
		X:                box.X,
		Y:                box.Y,
		Width:            box.Width,
		Height:           box.Height,
		Name:             box.Run.WorkflowName,
		CutName:          cut(box.Run.WorkflowName, workflowNameColumns),
		State:            shownStates[box.Run.State()],
		RunTime:          newShownRunTime(box.Run, now),
		UpstreamNotFound: box.Run.UpstreamNotFound(),
		Address:          box.Run.URL,
		DetailsAddress:   selection.runDetailsAddressOf(box.Run),
		Selected:         selection.selects(box.Run),
	}
	if group, found := finder.shownGroupOfRun(box.Run); found {
		shown.ConcurrencyGroupText = group.boxText()
		shown.RunTime = shownDuration{Text: cut(shown.ConcurrencyGroupText, workflowNameColumns)}
	}
	for _, line := range box.Lines {
		shown.Lines = append(shown.Lines, newShownLine(line, "from YAML"))
	}
	for _, jobBox := range box.JobBoxes {
		shown.JobBoxes = append(shown.JobBoxes, newShownJobBox(jobBox, box.Run, selection, finder, now))
	}
	return shown
}

type shownJobBox struct {
	X                    int
	Y                    int
	Width                int
	Height               int
	Name                 string
	CutName              string
	KeyLine              string
	CutKeyLine           string
	State                shownState
	RunTime              shownDuration
	ConcurrencyGroupText string
	DetailsAddress       string
	Selected             bool
	Icons                []shownIcon
}

func newShownJobBox(box layout.JobBox, run pipeline.Run, selection selection, finder groupRunFinder, now time.Time) shownJobBox {
	shown := shownJobBox{
		X:              box.X,
		Y:              box.Y,
		Width:          box.Width,
		Height:         box.Height,
		KeyLine:        keyLineOf(box.YAMLJob),
		DetailsAddress: selection.jobBoxDetailsAddressOf(box.Jobs[0]),
		Selected:       selection.selectsBoxOf(box.Jobs),
	}
	if len(box.Icons) == 0 {
		job := box.Jobs[0]
		shown.Name = job.Name
		shown.CutName = cut(job.Name, jobNameColumns)
		shown.CutKeyLine = cut(shown.KeyLine, oneJobKeyLineColumns)
		shown.State = newShownJobState(job)
		shown.RunTime = newShownJobRunTime(job, run, now)
		if job.WaitsForConcurrencyGroup() {
			shown.ConcurrencyGroupText = finder.shownWaitOfJob(job, run).boxText()
			shown.RunTime = shownDuration{Text: cut(shown.ConcurrencyGroupText, jobNameColumns)}
		}
		return shown
	}

	shown.Name = box.YAMLJob.Name
	shown.CutName = cut(shown.Name, yamlNameColumns)
	shown.CutKeyLine = cut(shown.KeyLine, manyJobsKeyLineColumns)
	for _, icon := range box.Icons {
		shown.Icons = append(shown.Icons, shownIcon{
			X:            icon.X,
			Y:            icon.Y,
			Width:        icon.Width,
			Height:       icon.Height,
			Name:         icon.Job.Name,
			MatrixValues: icon.Job.MatrixValues,
			State:        newShownJobState(icon.Job),
			Address:      run.JobURL(icon.Job),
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

func keyLineOf(yamlJob *pipeline.YAMLJob) string {
	if yamlJob == nil {
		return "no YAML key found"
	}
	keyLine := "jobs." + yamlJob.Key
	if len(yamlJob.Needs) == 0 {
		return keyLine
	}
	shownNeeds, moreNeeds := needsShownOf(yamlJob)
	keyLine += " · needs " + strings.Join(shownNeeds, ", ")
	if moreNeeds > 0 {
		keyLine += fmt.Sprintf(" and %d more", moreNeeds)
	}
	return keyLine
}

func needsShownOf(yamlJob *pipeline.YAMLJob) ([]string, int) {
	shown := yamlJob.Needs[:min(len(yamlJob.Needs), mostNeedsShown)]
	return shown, len(yamlJob.Needs) - len(shown)
}

func labelOfRunLink(link *layout.RunLink) []string {
	if link.Upstream == nil {
		if link.Run.UpstreamNotFound() {
			return []string{"upstream run", "not found"}
		}
		return []string{"recorded"}
	}
	label := text.UpstreamMarks(link.Run)
	if wait, ok := link.Run.UpstreamWaitTime(*link.Upstream); ok && link.Run.Rule == pipeline.EndedLast {
		label = append(label, "wait "+text.Duration(wait))
	}
	return label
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
