package pipeline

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

func (p SelectedPullRequest) PipelineSHA() string {
	if p.Merged() {
		return p.MergeCommitSHA
	}
	return p.HeadSHA
}
