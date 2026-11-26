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
}
