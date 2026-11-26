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

func PullRequestOf(sha string, pullRequests []PullRequest) (PullRequest, bool) {
	for _, pullRequest := range pullRequests {
		if (!pullRequest.Merged() && pullRequest.HeadSHA == sha) || pullRequest.MergeCommitSHA == sha {
			return pullRequest, true
		}
	}
	return PullRequest{}, false
}
