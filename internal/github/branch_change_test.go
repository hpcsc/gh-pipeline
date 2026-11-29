//go:build unit

package github_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestBranchChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}

		changed := []struct {
			name     string
			delivery github.Delivery
			change   github.BranchChange
		}{
			{
				name:     "a push to the default branch",
				delivery: recordedDelivery(t, "push", "push_to_the_default_branch.json"),
				change:   github.BranchChange{Repository: payments, Branch: "main", Before: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", After: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"},
			},
			{
				name:     "a push to another branch",
				delivery: recordedDelivery(t, "push", "push_to_another_branch.json"),
				change:   github.BranchChange{Repository: payments, Branch: "retry-declined-cards", Before: "5b4a3f2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a", After: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"},
			},
			{
				name:     "a push that creates a branch",
				delivery: recordedDelivery(t, "push", "push_that_creates_a_branch.json"),
				change:   github.BranchChange{Repository: payments, Branch: "retry-declined-cards", After: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"},
			},
			{
				name:     "a push that deletes a branch",
				delivery: recordedDelivery(t, "push", "push_that_deletes_a_branch.json"),
				change:   github.BranchChange{Repository: payments, Branch: "retry-declined-cards", Before: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"},
			},
			{
				name:     "a push to a branch whose name holds a slash",
				delivery: recordedPushTo(t, "push_to_another_branch.json", "refs/heads/release/1.2"),
				change:   github.BranchChange{Repository: payments, Branch: "release/1.2", Before: "5b4a3f2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a", After: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"},
			},
		}
		for _, push := range changed {
			t.Run(push.name+" gives its repository with its installation, the branch with no refs/heads/, and the commits before and after the push", func(t *testing.T) {
				change, found, err := github.ReadBranchChange(push.delivery)

				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, push.change, change)
			})
		}

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a push of a tag", delivery: recordedDelivery(t, "push", "push_of_a_tag.json")},
			{name: "a push whose payload has no repository", delivery: github.Delivery{ID: "b4e8d2a6-cb5e-11f0-8c1d-3e7a9f2b5c14", Event: "push", Payload: []byte(`{"ref":"refs/heads/main","after":"9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"}`)}},
			{name: "a deployment_status delivery", delivery: recordedDelivery(t, "deployment_status", "deployment_status_success.json")},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no branch", func(t *testing.T) {
				_, found, err := github.ReadBranchChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a push delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadBranchChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: "push", Payload: []byte(`{"ref":"refs/heads/main","repository":`)})

			require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not a push payload")
		})
	})
}
