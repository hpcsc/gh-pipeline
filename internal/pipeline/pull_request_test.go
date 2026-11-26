//go:build unit

package pipeline_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestPullRequest(t *testing.T) {
	t.Run("merged", func(t *testing.T) {
		t.Run("a pull request with a merge commit is merged", func(t *testing.T) {
			pullRequest := pipeline.PullRequest{Number: 54, MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"}

			require.True(t, pullRequest.Merged())
		})

		t.Run("an open pull request, with a head commit and no merge commit, is not merged", func(t *testing.T) {
			pullRequest := pipeline.PullRequest{Number: 58, HeadSHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b"}

			require.False(t, pullRequest.Merged())
		})
	})

	t.Run("pull request of", func(t *testing.T) {
		const sha = "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b"

		t.Run("the pull request of a commit is the open pull request whose head commit it is", func(t *testing.T) {
			ledger := pipeline.PullRequest{Number: 60, HeadSHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b"}
			refundRetry := pipeline.PullRequest{Number: 58, HeadSHA: sha}

			pullRequest, found := pipeline.PullRequestOf(sha, []pipeline.PullRequest{ledger, refundRetry})

			require.True(t, found)
			require.Equal(t, refundRetry, pullRequest)
		})

		t.Run("the pull request of a commit is the merged pull request whose merge commit it is", func(t *testing.T) {
			ledger := pipeline.PullRequest{Number: 60, HeadSHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b"}
			firstRetry := pipeline.PullRequest{Number: 54, HeadSHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", MergeCommitSHA: sha}

			pullRequest, found := pipeline.PullRequestOf(sha, []pipeline.PullRequest{ledger, firstRetry})

			require.True(t, found)
			require.Equal(t, firstRetry, pullRequest)
		})

		t.Run("a commit that is only the head commit of a merged pull request has no pull request", func(t *testing.T) {
			firstRetry := pipeline.PullRequest{Number: 54, HeadSHA: sha, MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"}

			_, found := pipeline.PullRequestOf(sha, []pipeline.PullRequest{firstRetry})

			require.False(t, found)
		})

		t.Run("a commit that no pull request names has no pull request", func(t *testing.T) {
			ledger := pipeline.PullRequest{Number: 60, HeadSHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b"}

			_, found := pipeline.PullRequestOf(sha, []pipeline.PullRequest{ledger})

			require.False(t, found)
		})
	})
}
