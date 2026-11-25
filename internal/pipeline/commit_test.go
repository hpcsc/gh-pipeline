//go:build unit

package pipeline_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestCommit(t *testing.T) {
	t.Run("short sha", func(t *testing.T) {
		t.Run("is the first 7 characters of the sha", func(t *testing.T) {
			commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}

			require.Equal(t, "3f2a1c9", commit.ShortSHA())
		})
	})
}
