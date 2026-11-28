//go:build unit

package github_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestDeploymentChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
		deployedToProduction := pipeline.Deployment{
			ID:          1807,
			Environment: "production",
			SHA:         "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d",
			Ref:         "release/1.2",
			CreatedAt:   time.Date(2026, 11, 27, 3, 10, 2, 0, time.UTC),
			Status:      "success",
			StatusID:    52005807,
			StatusAt:    time.Date(2026, 11, 27, 3, 12, 41, 0, time.UTC),
		}

		t.Run("a deployment_status delivery gives its repository with its installation, and the deployment with the state, ID and creation time of the status of the delivery", func(t *testing.T) {
			change, found, err := github.ReadDeploymentChange(recordedDelivery(t, "deployment_status", "deployment_status_success.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.DeploymentChange{Repository: payments, Deployment: deployedToProduction}, change)
		})

		t.Run("a deployment whose ref names a branch with refs/heads/ gives the branch with no refs/heads/", func(t *testing.T) {
			change, found, err := github.ReadDeploymentChange(recordedDeploymentStatusWith(t, func(payload map[string]any) {
				payload["deployment"].(map[string]any)["ref"] = "refs/heads/release/1.2"
			}))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, "release/1.2", change.Deployment.Ref)
		})

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a deployment_status delivery whose payload has no deployment", delivery: recordedDeploymentStatusWith(t, func(payload map[string]any) { delete(payload, "deployment") })},
			{name: "a deployment_status delivery whose payload has no status", delivery: recordedDeploymentStatusWith(t, func(payload map[string]any) { delete(payload, "deployment_status") })},
			{name: "a deployment_status delivery whose payload has no repository", delivery: recordedDeploymentStatusWith(t, func(payload map[string]any) { delete(payload, "repository") })},
			{name: "a push delivery", delivery: recordedDelivery(t, "push", "push_to_the_default_branch.json")},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no deployment", func(t *testing.T) {
				_, found, err := github.ReadDeploymentChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a deployment_status delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadDeploymentChange(github.Delivery{ID: "c7d1e5a9-cc4f-11f0-9a3e-2b6f8d4c1e70", Event: "deployment_status", Payload: []byte(`{"deployment_status":`)})

			require.ErrorContains(t, err, "the payload of the delivery c7d1e5a9-cc4f-11f0-9a3e-2b6f8d4c1e70 is not a deployment_status payload")
		})
	})
}

func recordedDeploymentStatusWith(t *testing.T, set func(payload map[string]any)) github.Delivery {
	delivery := recordedDelivery(t, "deployment_status", "deployment_status_success.json")
	var payload map[string]any
	require.NoError(t, json.Unmarshal(delivery.Payload, &payload))
	set(payload)
	var err error
	delivery.Payload, err = json.Marshal(payload)
	require.NoError(t, err)
	return delivery
}
