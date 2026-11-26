//go:build unit

package github_test

import (
	"encoding/json"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestPullRequestChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}

		opened := []struct {
			name     string
			delivery github.Delivery
			want     pipeline.PullRequest
		}{
			{
				name:     "an opened pull request",
				delivery: recordedDelivery(t, "pull_request", "pull_request_opened.json"),
				want:     pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a"},
			},
			{
				name:     "a pull request that opens again",
				delivery: recordedPullRequestWithAction(t, "pull_request_opened.json", "reopened"),
				want:     pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a"},
			},
			{
				name:     "a pull request with a new head commit",
				delivery: recordedDelivery(t, "pull_request", "pull_request_synchronize.json"),
				want:     pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e"},
			},
			{
				name:     "a pull request with a new title",
				delivery: recordedDelivery(t, "pull_request", "pull_request_edited.json"),
				want:     pipeline.PullRequest{Number: 61, Title: "Send the refund receipt to the card holder", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e"},
			},
			{
				name: "an opened draft pull request",
				delivery: recordedPullRequestWith(t, "pull_request_opened.json", func(payload map[string]any) {
					payload["pull_request"].(map[string]any)["draft"] = true
				}),
				want: pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a"},
			},
		}
		for _, pullRequest := range opened {
			t.Run(pullRequest.name+" gives its repository and the open pull request with its head commit and no merge commit", func(t *testing.T) {
				change, found, err := github.ReadPullRequestChange(pullRequest.delivery)

				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, github.PullRequestChange{Repository: payments, PullRequest: pullRequest.want}, change)
			})
		}

		merged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a merged pull request", delivery: recordedDelivery(t, "pull_request", "pull_request_closed_merged.json")},
			{name: "a merged pull request with a new title", delivery: recordedPullRequestWithAction(t, "pull_request_closed_merged.json", "edited")},
		}
		for _, pullRequest := range merged {
			t.Run(pullRequest.name+" gives the closed pull request with its merge commit and no head commit", func(t *testing.T) {
				change, found, err := github.ReadPullRequestChange(pullRequest.delivery)

				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, github.PullRequestChange{
					Repository:  payments,
					PullRequest: pipeline.PullRequest{Number: 61, Title: "Send the refund receipt to the card holder", URL: "https://github.com/octo-org/payments/pull/61", MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8"},
					Closed:      true,
				}, change)
			})
		}

		closedWithNoMerge := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a pull request closed with no merge", delivery: recordedDelivery(t, "pull_request", "pull_request_closed_with_no_merge.json")},
			{name: "a pull request closed with no merge that gets a new title", delivery: recordedPullRequestWithAction(t, "pull_request_closed_with_no_merge.json", "edited")},
			{name: "a merged pull request with no merge commit", delivery: recordedPullRequestWithNoMergeCommit(t, "pull_request_closed_merged.json")},
		}
		for _, pullRequest := range closedWithNoMerge {
			t.Run(pullRequest.name+" gives the closed pull request with no head commit and no merge commit", func(t *testing.T) {
				change, found, err := github.ReadPullRequestChange(pullRequest.delivery)

				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, github.PullRequestChange{
					Repository:  payments,
					PullRequest: pipeline.PullRequest{Number: 61, Title: "Send the refund receipt to the card holder", URL: "https://github.com/octo-org/payments/pull/61"},
					Closed:      true,
				}, change)
			})
		}

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "a pull_request delivery with the action labeled", delivery: recordedDelivery(t, "pull_request", "pull_request_labeled.json")},
			{name: "a pull_request delivery with the action assigned", delivery: recordedPullRequestWithAction(t, "pull_request_labeled.json", "assigned")},
			{name: "a pull_request delivery with the action review_requested", delivery: recordedPullRequestWithAction(t, "pull_request_labeled.json", "review_requested")},
			{name: "a pull_request delivery with the action ready_for_review", delivery: recordedPullRequestWithAction(t, "pull_request_labeled.json", "ready_for_review")},
			{name: "a pull_request delivery whose payload has no pull request", delivery: github.Delivery{ID: "c2f7a9e4-cb5e-11f0-8a3b-1d6e4f9c2b81", Event: "pull_request", Payload: []byte(`{"action":"opened","number":61,"repository":{"id":718302541,"full_name":"octo-org/payments"},"installation":{"id":52817394}}`)}},
			{name: "a push delivery", delivery: recordedDelivery(t, "push", "push_to_the_default_branch.json")},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no pull request", func(t *testing.T) {
				_, found, err := github.ReadPullRequestChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		t.Run("a pull_request delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
			_, _, err := github.ReadPullRequestChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: "pull_request", Payload: []byte(`{"action":"opened","pull_request":`)})

			require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not a pull_request payload")
		})
	})
}

func recordedPullRequestWithAction(t *testing.T, file, action string) github.Delivery {
	return recordedPullRequestWith(t, file, func(payload map[string]any) {
		payload["action"] = action
	})
}

func recordedPullRequestWithNoMergeCommit(t *testing.T, file string) github.Delivery {
	return recordedPullRequestWith(t, file, func(payload map[string]any) {
		payload["pull_request"].(map[string]any)["merge_commit_sha"] = nil
	})
}

func recordedPullRequestWith(t *testing.T, file string, set func(payload map[string]any)) github.Delivery {
	delivery := recordedDelivery(t, "pull_request", file)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(delivery.Payload, &payload))
	set(payload)
	var err error
	delivery.Payload, err = json.Marshal(payload)
	require.NoError(t, err)
	return delivery
}
