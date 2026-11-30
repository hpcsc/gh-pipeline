package pipeline

type PullRequestPhase string

const (
	PullRequestOpen              PullRequestPhase = "open"
	PullRequestMerged            PullRequestPhase = "merged"
	PullRequestClosedWithNoMerge PullRequestPhase = "closed with no merge"
)

type SelectedPullRequest struct {
	Number         int
	Title          string
	URL            string
	BaseBranch     string
	HeadSHA        string
	MergeCommitSHA string
	Closed         bool
}

func (p SelectedPullRequest) Merged() bool {
	return p.MergeCommitSHA != ""
}

func (p SelectedPullRequest) Phase() PullRequestPhase {
	switch {
	case p.Merged():
		return PullRequestMerged
	case p.Closed:
		return PullRequestClosedWithNoMerge
	default:
		return PullRequestOpen
	}
}

func (p SelectedPullRequest) PipelineSHA() string {
	if p.Merged() {
		return p.MergeCommitSHA
	}
	return p.HeadSHA
}
