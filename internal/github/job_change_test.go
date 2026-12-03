//go:build unit

package github_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestJobChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		t.Run("a workflow_job delivery with the action queued gives the queued job, with its creation time and the ID and the attempt of its run", func(t *testing.T) {
			change, found, err := github.ReadJobChange(recordedDelivery(t, "workflow_job", "workflow_job_queued.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.JobChange{
				RunID:      30433642,
				RunAttempt: 1,
				Job:        pipeline.Job{ID: 86200950, Name: "build", Status: "queued", CreatedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC), StartedAt: time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC)},
			}, change)
		})

		t.Run("a workflow_job delivery with the action completed gives the job with its conclusion, its creation time apart from its start, its end, and the count of its steps with no failed step", func(t *testing.T) {
			change, found, err := github.ReadJobChange(recordedDelivery(t, "workflow_job", "workflow_job_completed.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.JobChange{
				RunID:      30433642,
				RunAttempt: 1,
				Job: pipeline.Job{
					ID:         86200950,
					Name:       "build",
					Status:     "completed",
					Conclusion: "success",
					CreatedAt:  time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC),
					StartedAt:  time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC),
					EndedAt:    time.Date(2026, 11, 26, 10, 8, 41, 0, time.UTC),
					StepCount:  2,
				},
			}, change)
		})

		t.Run("a workflow_job delivery of a completed job that failed gives the job its failed step and the count of its steps", func(t *testing.T) {
			change, found, err := github.ReadJobChange(github.Delivery{ID: "c7d1e5b9-cb5e-11f0-8f4a-2d6c9b1e3a70", Event: "workflow_job", Payload: []byte(`{"action":"completed","workflow_job":{"id":86200950,"run_id":30433642,"run_attempt":1,"name":"build","status":"completed","conclusion":"failure","steps":[` +
				`{"name":"Set up job","status":"completed","conclusion":"success","number":1},` +
				`{"name":"Run go test ./...","status":"completed","conclusion":"failure","number":2},` +
				`{"name":"Complete job","status":"completed","conclusion":"success","number":3}]}}`)})

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.JobChange{
				RunID:      30433642,
				RunAttempt: 1,
				Job:        pipeline.Job{ID: 86200950, Name: "build", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 2, Name: "Run go test ./..."}, StepCount: 3},
			}, change)
		})

		t.Run("a workflow_job delivery of a run attempt after the first gives that attempt", func(t *testing.T) {
			change, found, err := github.ReadJobChange(github.Delivery{ID: "b4e8d2a6-cb5e-11f0-a3c1-8e2f4d6b9a17", Event: "workflow_job", Payload: []byte(`{"action":"queued","workflow_job":{"id":86201377,"run_id":30433642,"run_attempt":2,"name":"build","status":"queued"}}`)})

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, 2, change.RunAttempt)
		})

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a workflow_run delivery", delivery: recordedDelivery(t, "workflow_run", "workflow_run_completed.json")},
			{name: "an installation delivery", delivery: recordedDelivery(t, "installation", "installation_created.json")},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no job", func(t *testing.T) {
				_, found, err := github.ReadJobChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a workflow_job delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadJobChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: "workflow_job", Payload: []byte(`{"action":"queued","workflow_job":`)})

			require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not a workflow_job payload")
		})
	})
}
