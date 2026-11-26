//go:build unit

package github_test

import (
	"encoding/json"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestPushChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}

		t.Run("a push to the default branch gives its repository and the commits before and after it", func(t *testing.T) {
			change, found, err := github.ReadPushChange(recordedDelivery(t, "push", "push_to_the_default_branch.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.PushChange{
				Repository: payments,
				Before:     "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
				After:      "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c",
			}, change)
		})

		t.Run("a push that creates the default branch has no commit before it", func(t *testing.T) {
			change, found, err := github.ReadPushChange(recordedPushTo(t, "push_that_creates_a_branch.json", "refs/heads/main"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.PushChange{Repository: payments, After: "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"}, change)
		})

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a push to another branch", delivery: recordedDelivery(t, "push", "push_to_another_branch.json")},
			{name: "a push that creates another branch", delivery: recordedDelivery(t, "push", "push_that_creates_a_branch.json")},
			{name: "a push of a tag with the name of the default branch", delivery: recordedDelivery(t, "push", "push_of_a_tag.json")},
			{name: "a push that deletes a branch", delivery: recordedDelivery(t, "push", "push_that_deletes_a_branch.json")},
			{name: "a push that deletes a branch with the name of the default branch", delivery: recordedPushTo(t, "push_that_deletes_a_branch.json", "refs/heads/main")},
			{name: "a push whose payload has no repository", delivery: github.Delivery{ID: "b4e8d2a6-cb5e-11f0-8c1d-3e7a9f2b5c14", Event: "push", Payload: []byte(`{"ref":"refs/heads/main","after":"9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"}`)}},
			{name: "a workflow_run delivery", delivery: recordedDelivery(t, "workflow_run", "workflow_run_completed.json")},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no commit of the default branch", func(t *testing.T) {
				_, found, err := github.ReadPushChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a push delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadPushChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: "push", Payload: []byte(`{"ref":"refs/heads/main","repository":`)})

			require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not a push payload")
		})
	})
}

func recordedPushTo(t *testing.T, file, ref string) github.Delivery {
	delivery := recordedDelivery(t, "push", file)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(delivery.Payload, &payload))
	payload["ref"] = ref
	var err error
	delivery.Payload, err = json.Marshal(payload)
	require.NoError(t, err)
	return delivery
}
