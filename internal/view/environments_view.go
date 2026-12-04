package view

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"golang.org/x/sync/errgroup"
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
		Viewer                  ViewerHeader
		ReadProblem             *shownReadProblem
		Scripts                 []string
		Tab                     string
		FullName                string
		CommitsAddress          string
		EnvironmentsAddress     string
		AddressWithNoList       string
		AddressWithNoComparison string
		AddressWithNoHistory    string
		ListedRowName           string
		HistoryRowName          string
		FollowPath              string
		ShownPath               string
		Message                 string
		Environments            []environmentRow
		DeployHistory           *shownDeployHistory
		CommitsBehind           *shownCommitsBehind
		LiveRowNames            []string
		FirstRowName            string
		SecondRowName           string
		Comparison              *shownComparison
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
	pageAddress := v.commitsView.addressOf(repository, "environments")
	chosen := chosenRowsOf(pageAddress, r.URL.Query())
	data.EnvironmentsAddress = pageAddress
	data.AddressWithNoList, data.AddressWithNoComparison, data.AddressWithNoHistory = chosen.addressWithNoList(), chosen.addressWithNoComparison(), chosen.addressWithNoHistory()
	data.ListedRowName, data.HistoryRowName = chosen.listedRowName, chosen.historyRowName

	deployments, err := v.store.Deployments(r.Context(), repository.ID)
	environments := pipeline.Environments(deployments)
	var rows []environmentRow
	if err == nil {
		rows, err = v.rowsOf(r.Context(), repository, environments, chosen)
	}
	if err != nil {
		v.config.Log.Error("the board cannot read the deployments of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the deployments of this repository from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	deployHistory, err := v.deployHistoryOf(r.Context(), repository, environments, chosen)
	if err != nil {
		v.config.Log.Error("the board cannot read the deploy history of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the deploy history of this environment from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	commitsBehind, err := v.commitsBehindOf(r.Context(), repository, environments, chosen)
	if err != nil {
		v.config.Log.Error("the board cannot read the newest commits behind of a repository", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the commits behind of this environment from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	comparison, err := v.comparisonOf(r.Context(), repository, environments, chosen)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		v.config.Log.Error("the board cannot read the commits of a comparison", "repository", repository.FullName(), "error", err)
		data.Message = "The board cannot read the commits of this comparison from its store."
		v.render(w, http.StatusInternalServerError, data)
		return
	}
	data.FollowPath = v.commitsView.pathOf(repository, "updates")
	data.ShownPath = v.commitsView.pathOf(repository, "environments") + chosen.query()
	data.Environments = rows
	data.DeployHistory = deployHistory
	data.CommitsBehind = commitsBehind
	data.LiveRowNames = v.liveRowNamesOf(rows)
	data.FirstRowName, data.SecondRowName = chosen.firstRowName, chosen.secondRowName
	data.Comparison = comparison
	v.render(w, http.StatusOK, data)
}

func (v *environmentsView) rowsOf(ctx context.Context, repository github.Repository, environments []pipeline.Environment, chosen chosenRows) ([]environmentRow, error) {
	var rows []environmentRow
	for _, environment := range environments {
		row := environmentRow{Name: environment.NameWithMatrixValues()}
		row.HistoryAddress = chosen.historyAddressOf(row.Name)
		if live := environment.Live; live != nil {
			address, err := v.addressOfCommit(ctx, repository, live.SHA)
			if err != nil {
				return nil, err
			}
			row.Live = &shownLiveCommit{ShortSHA: live.Commit().ShortSHA(), Subject: live.Subject, Address: address, DeployedAt: newShownTime(live.DeployedAt()), Ref: live.Ref}
			if behind, found := live.CommitsBehindBranch(); found {
				row.Live.Behind = v.wordsOf(behind)
				row.Live.UpToDate = behind.UpToDate()
				if v.listsCommitsOf(behind) {
					row.Live.BehindAddress = chosen.listAddressOf(row.Name)
				}
			}
		}
		if newer := environment.Newer; newer != nil {
			address, err := v.addressOfCommit(ctx, repository, newer.SHA)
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

func (v *environmentsView) deployHistoryOf(ctx context.Context, repository github.Repository, environments []pipeline.Environment, chosen chosenRows) (*shownDeployHistory, error) {
	if !chosen.opensHistory() {
		return nil, nil
	}

	shown := &shownDeployHistory{RowName: chosen.historyRowName}
	row, found := chosen.historyRowOf(environments)
	if !found {
		shown.Message = fmt.Sprintf("The board holds no deploy history for %s.", chosen.historyRowName)
		return shown, nil
	}
	runs, err := v.store.RunsOfDeployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	runOfDeployment := map[int64]store.RunOfDeployment{}
	for _, ofDeployment := range runs {
		runOfDeployment[ofDeployment.DeploymentID] = ofDeployment
	}
	for _, deployment := range row.Deployments {
		address, err := v.addressOfCommit(ctx, repository, deployment.SHA)
		if err != nil {
			return nil, err
		}
		line := shownDeployment{
			DeployedAt:    newShownTime(deployment.DeployedAt()),
			ShortSHA:      deployment.Commit().ShortSHA(),
			CommitAddress: address,
			Subject:       deployment.Subject,
			Live:          row.Live != nil && row.Live.ID == deployment.ID,
			LiveBefore:    row.LiveBefore != nil && row.LiveBefore.ID == deployment.ID,
		}
		line.Result, line.ResultClass = v.resultOf(deployment)
		if ofDeployment, found := runOfDeployment[deployment.ID]; found {
			line.WorkflowName, line.RunAddress = v.runOf(repository, ofDeployment)
		}
		shown.Deployments = append(shown.Deployments, line)
	}
	earliest := row.Deployments[0].DeployedAt()
	for _, deployment := range row.Deployments {
		if deployment.DeployedAt().Before(earliest) {
			earliest = deployment.DeployedAt()
		}
	}
	shown.OldestAt = newShownTime(earliest)
	return shown, nil
}

func (v *environmentsView) commitsBehindOf(ctx context.Context, repository github.Repository, environments []pipeline.Environment, chosen chosenRows) (*shownCommitsBehind, error) {
	if !chosen.opensList() {
		return nil, nil
	}

	shown := &shownCommitsBehind{RowName: chosen.listedRowName}
	noList := fmt.Sprintf("The board holds no list of commits behind for %s.", chosen.listedRowName)
	live := chosen.listedLiveOf(environments)
	if live == nil {
		shown.Message = noList
		return shown, nil
	}
	if _, found := live.CommitsBehindBranch(); !found {
		shown.Message = noList
		return shown, nil
	}
	behind, err := v.store.CommitsBehind(ctx, repository.ID, live.ID)
	if err != nil {
		return nil, err
	}
	switch {
	case behind.UpToDate():
		shown.Message = fmt.Sprintf("%s has each commit of %s.", chosen.listedRowName, live.Ref)
		return shown, nil
	case !v.listsCommitsOf(behind):
		shown.Message = noList
		return shown, nil
	}

	mergedBy, err := v.mergedPullRequestsOf(ctx, repository)
	if err != nil {
		return nil, err
	}
	shown.Branch = live.Ref
	shown.List, err = v.commitListOf(ctx, repository, mergedBy, live.SHA, live.Ref, behind)
	if err != nil {
		return nil, err
	}
	return shown, nil
}

func (v *environmentsView) comparisonOf(ctx context.Context, repository github.Repository, environments []pipeline.Environment, chosen chosenRows) (*shownComparison, error) {
	if !chosen.comparesRows() {
		return nil, nil
	}
	shown := &shownComparison{FirstRowName: chosen.firstRowName, SecondRowName: chosen.secondRowName}
	if !chosen.namesTwoRows() {
		shown.Message = "Choose two rows to compare."
		return shown, nil
	}
	first, second := chosen.comparedLivesOf(environments)
	switch {
	case first == nil && second == nil:
		shown.Message = fmt.Sprintf("%s and %s have no live commit.", chosen.firstRowName, chosen.secondRowName)
		return shown, nil
	case first == nil:
		shown.Message = fmt.Sprintf("%s has no live commit.", chosen.firstRowName)
		return shown, nil
	case second == nil:
		shown.Message = fmt.Sprintf("%s has no live commit.", chosen.secondRowName)
		return shown, nil
	case first.SHA == second.SHA:
		shown.Message = fmt.Sprintf("%s and %s run the same live commit %s.", chosen.firstRowName, chosen.secondRowName, first.Commit().ShortSHA())
		return shown, nil
	}

	firstHas, secondHas, err := v.commitsBehindEachOther(ctx, repository, first.SHA, second.SHA)
	if refusal, refused := errors.AsType[*github.RateLimitRefusal](err); refused {
		startsAgainAt := newShownTime(refusal.Until)
		shown.StartsAgainAt = &startsAgainAt
		return shown, nil
	}
	if err != nil {
		shown.Message = fmt.Sprintf("The board cannot read the comparison of %s and %s from GitHub: %v.", chosen.firstRowName, chosen.secondRowName, err)
		return shown, nil
	}
	if firstHas.Count == 0 && secondHas.Count == 0 {
		shown.Message = fmt.Sprintf("GitHub finds no common ancestor of the live commits of %s and %s.", chosen.firstRowName, chosen.secondRowName)
		return shown, nil
	}

	mergedBy, err := v.mergedPullRequestsOf(ctx, repository)
	if err != nil {
		return nil, err
	}
	shown.FirstHas, err = v.commitListOf(ctx, repository, mergedBy, second.SHA, first.SHA, firstHas)
	if err != nil {
		return nil, err
	}
	shown.SecondHas, err = v.commitListOf(ctx, repository, mergedBy, first.SHA, second.SHA, secondHas)
	if err != nil {
		return nil, err
	}
	return shown, nil
}

func (v *environmentsView) commitsBehindEachOther(ctx context.Context, repository github.Repository, firstSHA, secondSHA string) (firstHas, secondHas pipeline.CommitsBehind, err error) {
	var reads errgroup.Group
	reads.Go(func() (err error) {
		firstHas, err = v.config.CommitsBehind(ctx, repository, secondSHA, firstSHA)
		return err
	})
	reads.Go(func() (err error) {
		secondHas, err = v.config.CommitsBehind(ctx, repository, firstSHA, secondSHA)
		return err
	})
	err = reads.Wait()
	return firstHas, secondHas, err
}

func (v *environmentsView) mergedPullRequestsOf(ctx context.Context, repository github.Repository) (map[string]pipeline.PullRequest, error) {
	pullRequests, err := v.store.PullRequests(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	mergedBy := map[string]pipeline.PullRequest{}
	for _, pullRequest := range pullRequests {
		if pullRequest.Merged() {
			mergedBy[pullRequest.MergeCommitSHA] = pullRequest
		}
	}
	return mergedBy, nil
}

func (v *environmentsView) commitListOf(ctx context.Context, repository github.Repository, mergedBy map[string]pipeline.PullRequest, base, head string, behind pipeline.CommitsBehind) (shownCommitList, error) {
	list := shownCommitList{Count: behind.Count}
	for _, commit := range behind.NewestCommits {
		address, err := v.addressOfCommit(ctx, repository, commit.SHA)
		if err != nil {
			return shownCommitList{}, err
		}
		listed := shownCommit{ShortSHA: commit.ShortSHA(), Address: address, Subject: commit.Subject, Author: commit.Author}
		if pullRequest, merged := mergedBy[commit.SHA]; merged {
			listed.PullRequestNumber, listed.PullRequestAddress, listed.PullRequestTitle = pullRequest.Number, pullRequest.URL, pullRequest.Title
		}
		list.Commits = append(list.Commits, listed)
	}
	if list.Count > len(list.Commits) {
		list.CompareAddress = v.addressOfComparison(repository, base, head)
	}
	return list, nil
}

func (v *environmentsView) liveRowNamesOf(rows []environmentRow) []string {
	var names []string
	for _, row := range rows {
		if row.Live != nil {
			names = append(names, row.Name)
		}
	}
	return names
}

func (v *environmentsView) addressOfCommit(ctx context.Context, repository github.Repository, sha string) (string, error) {
	_, held, err := v.store.Commit(ctx, repository.ID, sha)
	if err != nil {
		return "", err
	}
	if held {
		return v.commitsView.commitAddressOf(repository, sha), nil
	}

	return (&url.URL{Scheme: "https", Host: v.config.GitHubHost}).JoinPath(repository.Owner, repository.Name, "commit", sha).String(), nil
}

func (v *environmentsView) listsCommitsOf(behind pipeline.CommitsBehind) bool {
	return behind.OnBranch && !behind.UpToDate()
}

func (v *environmentsView) addressOfComparison(repository github.Repository, base, head string) string {
	return (&url.URL{Scheme: "https", Host: v.config.GitHubHost, Path: "/" + repository.Owner + "/" + repository.Name + "/compare/" + base + "..." + head}).String()
}

func (v *environmentsView) runOf(repository github.Repository, ofDeployment store.RunOfDeployment) (workflowName, address string) {
	run := ofDeployment.Run
	switch {
	case !ofDeployment.Held:
		return "", (&url.URL{Scheme: "https", Host: v.config.GitHubHost}).JoinPath(repository.Owner, repository.Name, "actions", "runs", strconv.FormatInt(run.ID, 10)).String()
	case run.HasOtherRunEvent():
		return run.WorkflowName, run.URL
	default:
		return run.WorkflowName, v.commitsView.detailsAddressesOf(repository, ofDeployment.HeadSHA, "").runDetailsAddressOf(run)
	}
}

func (v *environmentsView) resultOf(deployment pipeline.Deployment) (words, class string) {
	state, found := deployment.State()
	switch {
	case deployment.WasLive():
		return "Succeeded", "live"
	case !found:
		return "No status", ""
	case state == pipeline.Failure:
		return "Failed", "bad"
	default:
		return "In progress", "warn"
	}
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
	Name           string
	HistoryAddress string
	Live           *shownLiveCommit
	Newer          *shownNewerDeployment
}

type shownLiveCommit struct {
	ShortSHA      string
	Subject       string
	Address       string
	DeployedAt    shownTime
	Ref           string
	Behind        string
	UpToDate      bool
	BehindAddress string
}

type shownNewerDeployment struct {
	ShortSHA string
	Address  string
	Failed   bool
}

type shownCommitsBehind struct {
	RowName string
	Branch  string
	Message string
	List    shownCommitList
}

type shownComparison struct {
	FirstRowName  string
	SecondRowName string
	Message       string
	StartsAgainAt *shownTime
	FirstHas      shownCommitList
	SecondHas     shownCommitList
}

type shownCommitList struct {
	Count          int
	Commits        []shownCommit
	CompareAddress string
}

type shownCommit struct {
	ShortSHA           string
	Address            string
	Subject            string
	Author             string
	PullRequestNumber  int
	PullRequestAddress string
	PullRequestTitle   string
}
