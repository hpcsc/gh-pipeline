package pipeline

type PullRequest struct {
	Number         int
	Title          string
	URL            string
	HeadSHA        string
	MergeCommitSHA string
}
