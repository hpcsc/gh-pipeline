package pipeline

type PullRequest struct {
	Number         int
	Title          string
	URL            string
	HeadSHA        string
	MergeCommitSHA string
}

func (p PullRequest) Merged() bool {
	return p.MergeCommitSHA != ""
}
