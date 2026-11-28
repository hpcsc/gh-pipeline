//go:build unit

package pipeline_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestDeployment(t *testing.T) {
	t.Run("state", func(t *testing.T) {
		for _, scenario := range []struct {
			status string
			state  pipeline.State
		}{
			{status: "success", state: pipeline.Success},
			{status: "in_progress", state: pipeline.InProgress},
			{status: "queued", state: pipeline.Queued},
			{status: "pending", state: pipeline.Queued},
			{status: "waiting", state: pipeline.Queued},
			{status: "failure", state: pipeline.Failure},
			{status: "error", state: pipeline.Failure},
		} {
			t.Run("a deployment with the status "+scenario.status+" has the state "+string(scenario.state), func(t *testing.T) {
				deployment := pipeline.Deployment{ID: 1801, Environment: "production", Status: scenario.status}

				state, found := deployment.State()

				require.True(t, found)
				require.Equal(t, scenario.state, state)
			})
		}

		t.Run("a deployment that is inactive, that has no status, or that has a status the board does not know has no state", func(t *testing.T) {
			for _, status := range []string{"inactive", "", "archived"} {
				t.Run(status, func(t *testing.T) {
					deployment := pipeline.Deployment{ID: 1801, Environment: "production", Status: status}

					_, found := deployment.State()

					require.False(t, found)
				})
			}
		})
	})

	t.Run("commit", func(t *testing.T) {
		t.Run("the commit of a deployment has its SHA and the subject that the store gave", func(t *testing.T) {
			deployment := pipeline.Deployment{
				ID:          1801,
				Environment: "production",
				SHA:         "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
				Subject:     "Retry the refund once",
			}

			commit := deployment.Commit()

			require.Equal(t, pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry the refund once"}, commit)
			require.Equal(t, "4a5b6c7", commit.ShortSHA())
		})
	})
}
