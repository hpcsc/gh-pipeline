//go:build unit

package github_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestRunChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
		requestedCI := pipeline.Run{
			ID:           30433642,
			WorkflowName: "CI",
			RunName:      "Add a retry to the payment client",
			WorkflowPath: ".github/workflows/ci.yml",
			Event:        "push",
			HeadBranch:   "main",
			Actor:        "mona",
			Status:       "queued",
			Attempt:      1,
			URL:          "https://github.com/octo-org/payments/actions/runs/30433642",
			CreatedAt:    time.Date(2026, 11, 26, 10, 2, 11, 0, time.UTC),
			StartedAt:    time.Date(2026, 11, 26, 10, 2, 11, 0, time.UTC),
		}

		t.Run("a workflow_run delivery with the action requested gives the queued run, with its repository, its run name, its head branch, the head SHA of the run and the head branch that a run of a push names as its branch", func(t *testing.T) {
			change, found, err := github.ReadRunChange(recordedDelivery(t, "workflow_run", "workflow_run_requested.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.RunChange{Repository: payments, RunOfCommit: github.RunOfCommit{HeadSHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Branch: "main", Run: requestedCI}}, change)
		})

		t.Run("a workflow_run delivery with the action completed gives the run with its conclusion, ended at the time when GitHub last updated it", func(t *testing.T) {
			change, found, err := github.ReadRunChange(recordedDelivery(t, "workflow_run", "workflow_run_completed.json"))

			require.NoError(t, err)
			require.True(t, found)
			completed := requestedCI
			completed.Status = "completed"
			completed.Conclusion = "success"
			completed.EndedAt = time.Date(2026, 11, 26, 10, 8, 47, 0, time.UTC)
			require.Equal(t, github.RunChange{Repository: payments, RunOfCommit: github.RunOfCommit{HeadSHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Branch: "main", Run: completed}}, change)
		})

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a workflow_job delivery", delivery: recordedDelivery(t, "workflow_job", "workflow_job_completed.json")},
			{name: "an installation delivery", delivery: recordedDelivery(t, "installation", "installation_created.json")},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_job delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_job", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no run", func(t *testing.T) {
				_, found, err := github.ReadRunChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a workflow_run delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadRunChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: "workflow_run", Payload: []byte(`{"action":"completed","workflow_run":`)})

			require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not a workflow_run payload")
		})
	})
}
