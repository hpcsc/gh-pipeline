//go:build unit

package pipeline_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestSelectedPullRequest(t *testing.T) {
	const (
		headSHA        = "8f7e6d5c4b3a29180f1e2d3c4b5a69788f7e6d5c"
		mergeCommitSHA = "a7b6c5d4e3f20918a7b6c5d4e3f20918a7b6c5d4"
	)

	t.Run("merged", func(t *testing.T) {
		t.Run("a pull request with a merge commit is merged", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, MergeCommitSHA: mergeCommitSHA, Closed: true}

			require.True(t, pullRequest.Merged())
		})

		t.Run("an open pull request is not merged", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA}

			require.False(t, pullRequest.Merged())
		})

		t.Run("a pull request closed with no merge is not merged", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, Closed: true}

			require.False(t, pullRequest.Merged())
		})
	})

	t.Run("phase", func(t *testing.T) {
		t.Run("an open pull request is open", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA}

			require.Equal(t, pipeline.PullRequestOpen, pullRequest.Phase())
		})

		t.Run("a merged pull request, which GitHub also calls closed, is merged", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, MergeCommitSHA: mergeCommitSHA, Closed: true}

			require.Equal(t, pipeline.PullRequestMerged, pullRequest.Phase())
		})

		t.Run("a pull request closed with no merge is closed with no merge", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, Closed: true}

			require.Equal(t, pipeline.PullRequestClosedWithNoMerge, pullRequest.Phase())
		})
	})

	t.Run("pipeline SHA", func(t *testing.T) {
		t.Run("an open pull request gives its newest head commit", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA}

			require.Equal(t, headSHA, pullRequest.PipelineSHA())
		})

		t.Run("a merged pull request gives its merge commit, not its head commit", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, MergeCommitSHA: mergeCommitSHA, Closed: true}

			require.Equal(t, mergeCommitSHA, pullRequest.PipelineSHA())
		})

		t.Run("a pull request closed with no merge gives its last head commit", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, HeadSHA: headSHA, Closed: true}

			require.Equal(t, headSHA, pullRequest.PipelineSHA())
		})
	})
}
