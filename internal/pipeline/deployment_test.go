//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestDeployment(t *testing.T) {
	t.Run("commits behind branch", func(t *testing.T) {
		behind := pipeline.CommitsBehind{Count: 3, OnBranch: true}

		t.Run("a deployment whose ref names a branch, with refs/heads/ taken out, gives the commits behind that the board read", func(t *testing.T) {
			for _, ref := range []string{"main", "release/1.2", "feature/a1b2c3d", "c0ffee", "release-candidate-for-the-payment-retry1"} {
				t.Run(ref, func(t *testing.T) {
					deployment := pipeline.Deployment{ID: 1801, Environment: "production", Ref: ref, Behind: &behind}

					got, found := deployment.CommitsBehindBranch()

					require.True(t, found)
					require.Equal(t, behind, got)
				})
			}
		})

		t.Run("a deployment whose ref is a tag or a pull request with its refs/ prefix, a full SHA, or empty gives none", func(t *testing.T) {
			for _, ref := range []string{"refs/tags/v1.2.0", "refs/pull/58/merge", "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", ""} {
				t.Run(ref, func(t *testing.T) {
					deployment := pipeline.Deployment{ID: 1801, Environment: "production", Ref: ref, Behind: &behind}

					_, found := deployment.CommitsBehindBranch()

					require.False(t, found)
				})
			}
		})

		t.Run("a deployment of a branch whose commits behind the board did not read gives none", func(t *testing.T) {
			deployment := pipeline.Deployment{ID: 1801, Environment: "production", Ref: "main"}

			_, found := deployment.CommitsBehindBranch()

			require.False(t, found)
		})
	})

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

	t.Run("deployed at", func(t *testing.T) {
		createdAt := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		statusAt := time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC)

		t.Run("a deployment with the status success was deployed at the time of that status", func(t *testing.T) {
			deployment := pipeline.Deployment{ID: 1801, Environment: "production", Status: "success", CreatedAt: createdAt, StatusAt: statusAt}

			require.Equal(t, statusAt, deployment.DeployedAt())
		})

		t.Run("a deployment with the status inactive was deployed at the time when GitHub created it, because the board keeps only its newest status, which GitHub wrote when another deployment succeeded", func(t *testing.T) {
			deployment := pipeline.Deployment{ID: 1801, Environment: "workers", MatrixValues: "emails", Status: "inactive", CreatedAt: createdAt, StatusAt: statusAt}

			require.Equal(t, createdAt, deployment.DeployedAt())
		})
	})
}

func TestCommitsBehind(t *testing.T) {
	t.Run("up to date", func(t *testing.T) {
		t.Run("a commit on the branch with no commit after it is up to date", func(t *testing.T) {
			require.True(t, pipeline.CommitsBehind{Count: 0, OnBranch: true}.UpToDate())
		})

		t.Run("a commit on the branch with a commit after it is not up to date", func(t *testing.T) {
			require.False(t, pipeline.CommitsBehind{Count: 1, OnBranch: true}.UpToDate())
		})

		t.Run("a commit that is not on the branch is not up to date", func(t *testing.T) {
			require.False(t, pipeline.CommitsBehind{Count: 0, OnBranch: false}.UpToDate())
		})
	})
}
