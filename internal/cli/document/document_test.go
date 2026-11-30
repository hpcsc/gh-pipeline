//go:build unit

package document_test

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	created := time.Date(2026, 11, 20, 9, 14, 10, 0, time.UTC)

	t.Run("commit", func(t *testing.T) {
		t.Run("a commit with no run has its full SHA and its subject, no newer commit of its push, and empty lists of runs and other runs", func(t *testing.T) {
			written := writtenDocument(t, pipeline.Pipeline{Commit: commit})

			require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": null,
  "runs": [],
  "otherRuns": []
}
`, written)
		})

		t.Run("a commit with no run that came in one push with a newer commit names the newer commit in pushedWith", func(t *testing.T) {
			newer := pipeline.Commit{SHA: "9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a4f3e2d1c0b", Subject: "Log the retries of the payment client"}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, PushedWith: &newer})

			require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": {
    "sha": "9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a4f3e2d1c0b",
    "subject": "Log the retries of the payment client"
  },
  "runs": [],
  "otherRuns": []
}
`, written)
		})
	})

	t.Run("pull request", func(t *testing.T) {
		const address = "https://github.com/octo-org/payments/pull/54"
		const headSHA = "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"

		t.Run("an open pull request is the first key, with its number, title, address, the state open, its base branch, the full SHA of its head commit and no merge commit", func(t *testing.T) {
			headCommit := pipeline.Commit{SHA: headSHA, Subject: "Retry once on a 503"}
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "main", HeadSHA: headSHA}

			written := writtenDocument(t, pipeline.Pipeline{Commit: headCommit, SelectedPullRequest: &pullRequest})

			require.Equal(t, `{
  "pullRequest": {
    "number": 54,
    "title": "Retry the payment client on a 503",
    "url": "https://github.com/octo-org/payments/pull/54",
    "state": "open",
    "baseBranch": "main",
    "headSha": "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f",
    "mergeCommitSha": null
  },
  "commit": {
    "sha": "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f",
    "subject": "Retry once on a 503"
  },
  "pushedWith": null,
  "runs": [],
  "otherRuns": []
}
`, written)
		})

		t.Run("a merged pull request has the state merged, the full SHA of its head commit and the full SHA of its merge commit, which is the commit of the document", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "main", HeadSHA: headSHA, MergeCommitSHA: commit.SHA, Closed: true}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest})

			require.JSONEq(t, `{
				"pullRequest": {
					"number": 54, "title": "Retry the payment client on a 503", "url": "https://github.com/octo-org/payments/pull/54",
					"state": "merged", "baseBranch": "main",
					"headSha": "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", "mergeCommitSha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
				},
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [],
				"otherRuns": []
			}`, written)
		})

		t.Run("a pull request closed with no merge has the state closed and no merge commit", func(t *testing.T) {
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: "Retry the payment client on a 503", URL: address, BaseBranch: "release/1.2", HeadSHA: commit.SHA, Closed: true}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, SelectedPullRequest: &pullRequest})

			require.JSONEq(t, `{
				"pullRequest": {
					"number": 54, "title": "Retry the payment client on a 503", "url": "https://github.com/octo-org/payments/pull/54",
					"state": "closed", "baseBranch": "release/1.2",
					"headSha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "mergeCommitSha": null
				},
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [],
				"otherRuns": []
			}`, written)
		})
	})

	t.Run("runs", func(t *testing.T) {
		t.Run("each run has its ID, workflow name, file path, event, status, conclusion, attempt, address and times as GitHub gives them, and no upstream run", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created.Add(5 * time.Second), EndedAt: created.Add(6 * time.Minute)}
			lint := pipeline.Run{ID: 30433703, WorkflowName: "Lint", WorkflowPath: ".github/workflows/lint.yml", Event: "pull_request", Status: "completed", Conclusion: "failure", Attempt: 2, URL: "https://github.com/octo-org/payments/actions/runs/30433703", CreatedAt: created.Add(time.Second), StartedAt: created.Add(12 * time.Second), EndedAt: created.Add(50 * time.Second)}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:15Z", "endedAt": "2026-11-20T09:20:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433703, "workflowName": "Lint", "workflowPath": ".github/workflows/lint.yml", "event": "pull_request",
						"status": "completed", "conclusion": "failure", "attempt": 2,
						"url": "https://github.com/octo-org/payments/actions/runs/30433703",
						"createdAt": "2026-11-20T09:14:11Z", "startedAt": "2026-11-20T09:14:22Z", "endedAt": "2026-11-20T09:15:00Z",
						"upstream": null, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("the runs at every depth of the tree are in one list, in the order in which GitHub created them", func(t *testing.T) {
			notify := pipeline.Run{ID: 30433709, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433709", CreatedAt: created.Add(9 * time.Minute), StartedAt: created.Add(9 * time.Minute), EndedAt: created.Add(10 * time.Minute), Rule: pipeline.EndedLast}
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(6 * time.Minute), StartedAt: created.Add(6 * time.Minute), EndedAt: created.Add(8 * time.Minute), Rule: pipeline.EndedLast, Downstream: []pipeline.Run{notify}}
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(5 * time.Minute), Downstream: []pipeline.Run{deploy}}
			lint := pipeline.Run{ID: 30433703, WorkflowName: "Lint", WorkflowPath: ".github/workflows/lint.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433703", CreatedAt: created.Add(time.Second), StartedAt: created.Add(time.Second), EndedAt: created.Add(time.Minute)}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, lint}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:19:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433703, "workflowName": "Lint", "workflowPath": ".github/workflows/lint.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433703",
						"createdAt": "2026-11-20T09:14:11Z", "startedAt": "2026-11-20T09:14:11Z", "endedAt": "2026-11-20T09:15:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:20:10Z", "startedAt": "2026-11-20T09:20:10Z", "endedAt": "2026-11-20T09:22:10Z",
						"upstream": {"runId": 30433701, "rule": "derived"}, "jobs": []
					},
					{
						"id": 30433709, "workflowName": "Notify", "workflowPath": ".github/workflows/notify.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433709",
						"createdAt": "2026-11-20T09:23:10Z", "startedAt": "2026-11-20T09:23:10Z", "endedAt": "2026-11-20T09:24:10Z",
						"upstream": {"runId": 30433705, "rule": "derived"}, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

	})

	t.Run("upstream", func(t *testing.T) {
		t.Run("a run that the rule ended last linked to its upstream run has upstream with the ID of that run and the rule derived", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(6 * time.Minute), StartedAt: created.Add(6 * time.Minute), EndedAt: created.Add(8 * time.Minute), Rule: pipeline.EndedLast}
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(5 * time.Minute), Downstream: []pipeline.Run{deploy}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:19:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:20:10Z", "startedAt": "2026-11-20T09:20:10Z", "endedAt": "2026-11-20T09:22:10Z",
						"upstream": {"runId": 30433701, "rule": "derived"}, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("a run that an earlier attempt of its upstream run started has upstream with the ID of that run and the rule earlier attempt", func(t *testing.T) {
			notify := pipeline.Run{ID: 30433709, WorkflowName: "Notify", WorkflowPath: ".github/workflows/notify.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433709", CreatedAt: created.Add(9 * time.Minute), StartedAt: created.Add(9 * time.Minute), EndedAt: created.Add(10 * time.Minute), Rule: pipeline.EarlierAttempt}
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 2, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created, StartedAt: created.Add(20 * time.Minute), EndedAt: created.Add(25 * time.Minute), Downstream: []pipeline.Run{notify}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 2,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:34:10Z", "endedAt": "2026-11-20T09:39:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433709, "workflowName": "Notify", "workflowPath": ".github/workflows/notify.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433709",
						"createdAt": "2026-11-20T09:23:10Z", "startedAt": "2026-11-20T09:23:10Z", "endedAt": "2026-11-20T09:24:10Z",
						"upstream": {"runId": 30433705, "rule": "earlier attempt"}, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("a run whose run name names its upstream run has upstream with the ID of that run and the rule exact", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", RunName: "Deploy after run 30433701", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(6 * time.Minute), StartedAt: created.Add(6 * time.Minute), EndedAt: created.Add(8 * time.Minute), Rule: pipeline.NamedInRunName}
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(5 * time.Minute), Downstream: []pipeline.Run{deploy}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:19:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:20:10Z", "startedAt": "2026-11-20T09:20:10Z", "endedAt": "2026-11-20T09:22:10Z",
						"upstream": {"runId": 30433701, "rule": "exact"}, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("each run that one run started has upstream with the ID of that run", func(t *testing.T) {
			docs := pipeline.Run{ID: 30433707, WorkflowName: "Docs", WorkflowPath: ".github/workflows/docs.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433707", CreatedAt: created.Add(7 * time.Minute), StartedAt: created.Add(7 * time.Minute), EndedAt: created.Add(8 * time.Minute), Rule: pipeline.EndedLast}
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(6 * time.Minute), StartedAt: created.Add(6 * time.Minute), EndedAt: created.Add(9 * time.Minute), Rule: pipeline.EndedLast}
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(5 * time.Minute), Downstream: []pipeline.Run{deploy, docs}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:19:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:20:10Z", "startedAt": "2026-11-20T09:20:10Z", "endedAt": "2026-11-20T09:23:10Z",
						"upstream": {"runId": 30433701, "rule": "derived"}, "jobs": []
					},
					{
						"id": 30433707, "workflowName": "Docs", "workflowPath": ".github/workflows/docs.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433707",
						"createdAt": "2026-11-20T09:21:10Z", "startedAt": "2026-11-20T09:21:10Z", "endedAt": "2026-11-20T09:22:10Z",
						"upstream": {"runId": 30433701, "rule": "derived"}, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("a workflow_run run whose upstream run the command did not find has upstream null", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created, StartedAt: created, EndedAt: created.Add(2 * time.Minute), UpstreamWorkflows: []string{"CI"}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:16:10Z",
						"upstream": null, "jobs": []
					}
				],
				"otherRuns": []
			}`, written)
		})
	})

	t.Run("other runs", func(t *testing.T) {
		t.Run("the other runs on the SHA are in otherRuns and not in runs, at every depth of their tree, in the order in which GitHub created them", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(5 * time.Minute)}
			label := pipeline.Run{ID: 30433715, WorkflowName: "Label", WorkflowPath: ".github/workflows/label.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433715", CreatedAt: created.Add(3 * time.Minute), StartedAt: created.Add(3 * time.Minute), EndedAt: created.Add(4 * time.Minute), Rule: pipeline.EndedLast}
			comment := pipeline.Run{ID: 30433711, WorkflowName: "Comment", WorkflowPath: ".github/workflows/comment.yml", Event: "issue_comment", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433711", CreatedAt: created.Add(time.Minute), StartedAt: created.Add(time.Minute), EndedAt: created.Add(2 * time.Minute), Downstream: []pipeline.Run{label}}
			nightly := pipeline.Run{ID: 30433713, WorkflowName: "Nightly", WorkflowPath: ".github/workflows/nightly.yml", Event: "schedule", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433713", CreatedAt: created.Add(2 * time.Minute), StartedAt: created.Add(2 * time.Minute), EndedAt: created.Add(150 * time.Second)}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}, OtherRuns: []pipeline.Run{comment, nightly}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:19:10Z",
						"upstream": null, "jobs": []
					}
				],
				"otherRuns": [
					{
						"id": 30433711, "workflowName": "Comment", "workflowPath": ".github/workflows/comment.yml", "event": "issue_comment",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433711",
						"createdAt": "2026-11-20T09:15:10Z", "startedAt": "2026-11-20T09:15:10Z", "endedAt": "2026-11-20T09:16:10Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433713, "workflowName": "Nightly", "workflowPath": ".github/workflows/nightly.yml", "event": "schedule",
						"status": "completed", "conclusion": "failure", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433713",
						"createdAt": "2026-11-20T09:16:10Z", "startedAt": "2026-11-20T09:16:10Z", "endedAt": "2026-11-20T09:16:40Z",
						"upstream": null, "jobs": []
					},
					{
						"id": 30433715, "workflowName": "Label", "workflowPath": ".github/workflows/label.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433715",
						"createdAt": "2026-11-20T09:17:10Z", "startedAt": "2026-11-20T09:17:10Z", "endedAt": "2026-11-20T09:18:10Z",
						"upstream": {"runId": 30433711, "rule": "derived"}, "jobs": []
					}
				]
			}`, written)
		})
	})

	t.Run("jobs", func(t *testing.T) {
		t.Run("each job of a run has its ID, name, YAML key, matrix values, environment, status, conclusion, address and times, in the order in which GitHub lists them", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Status: "completed", Conclusion: "failure", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created, StartedAt: created, EndedAt: created.Add(4 * time.Minute), Jobs: []pipeline.Job{
				{ID: 86201104, Name: "production (1.27, macos)", Status: "completed", Conclusion: "success", CreatedAt: created.Add(time.Minute), StartedAt: created.Add(80 * time.Second), EndedAt: created.Add(3 * time.Minute), YAMLJob: &pipeline.YAMLJob{Key: "deploy-production", Name: "production"}, MatrixValues: "1.27, macos", Environment: "production"},
				{ID: 86201102, Name: "staging (1.26, linux)", Status: "completed", Conclusion: "failure", CreatedAt: created.Add(2 * time.Second), StartedAt: created.Add(9 * time.Second), EndedAt: created.Add(50 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "deploy-staging", Name: "staging"}, MatrixValues: "1.26, linux", Environment: "staging"},
			}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "push",
						"status": "completed", "conclusion": "failure", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:18:10Z",
						"upstream": null,
						"jobs": [
							{
								"id": 86201104, "name": "production (1.27, macos)", "yamlKey": "deploy-production",
								"matrixValues": "1.27, macos", "environment": "production",
								"status": "completed", "conclusion": "success",
								"url": "https://github.com/octo-org/payments/actions/runs/30433705/job/86201104",
								"createdAt": "2026-11-20T09:15:10Z", "startedAt": "2026-11-20T09:15:30Z", "endedAt": "2026-11-20T09:17:10Z"
							},
							{
								"id": 86201102, "name": "staging (1.26, linux)", "yamlKey": "deploy-staging",
								"matrixValues": "1.26, linux", "environment": "staging",
								"status": "completed", "conclusion": "failure",
								"url": "https://github.com/octo-org/payments/actions/runs/30433705/job/86201102",
								"createdAt": "2026-11-20T09:14:12Z", "startedAt": "2026-11-20T09:14:19Z", "endedAt": "2026-11-20T09:15:00Z"
							}
						]
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("a job with no YAML key, no matrix values and no environment, as a job of a run with no workflow file has, has null for each", func(t *testing.T) {
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(2 * time.Minute), Jobs: []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: created.Add(time.Second), StartedAt: created.Add(4 * time.Second), EndedAt: created.Add(90 * time.Second)},
			}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:10Z", "endedAt": "2026-11-20T09:16:10Z",
						"upstream": null,
						"jobs": [
							{
								"id": 86201101, "name": "build", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "completed", "conclusion": "success",
								"url": "https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
								"createdAt": "2026-11-20T09:14:11Z", "startedAt": "2026-11-20T09:14:14Z", "endedAt": "2026-11-20T09:15:40Z"
							}
						]
					}
				],
				"otherRuns": []
			}`, written)
		})

	})

	t.Run("times", func(t *testing.T) {
		t.Run("each time is in RFC 3339 form in UTC, also a time in another zone", func(t *testing.T) {
			sydney := time.FixedZone("AEDT", 11*60*60)
			createdInSydney := created.In(sydney)
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: createdInSydney, StartedAt: createdInSydney.Add(time.Second), EndedAt: createdInSydney.Add(2 * time.Minute), Jobs: []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: createdInSydney.Add(2 * time.Second), StartedAt: createdInSydney.Add(3 * time.Second), EndedAt: createdInSydney.Add(time.Minute)},
			}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433701, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433701",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:11Z", "endedAt": "2026-11-20T09:16:10Z",
						"upstream": null,
						"jobs": [
							{
								"id": 86201101, "name": "build", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "completed", "conclusion": "success",
								"url": "https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
								"createdAt": "2026-11-20T09:14:12Z", "startedAt": "2026-11-20T09:14:13Z", "endedAt": "2026-11-20T09:15:10Z"
							}
						]
					}
				],
				"otherRuns": []
			}`, written)
		})

		t.Run("a run and a job that have not completed have a null conclusion and a null end, and each time that GitHub does not give is null, not a zero time", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "push", Status: "queued", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created, Jobs: []pipeline.Job{
				{ID: 86201104, Name: "production", Status: "queued"},
			}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{deploy}})

			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": {"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"},
				"pushedWith": null,
				"runs": [
					{
						"id": 30433705, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "push",
						"status": "queued", "conclusion": null, "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433705",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": null, "endedAt": null,
						"upstream": null,
						"jobs": [
							{
								"id": 86201104, "name": "production", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "queued", "conclusion": null,
								"url": "https://github.com/octo-org/payments/actions/runs/30433705/job/86201104",
								"createdAt": null, "startedAt": null, "endedAt": null
							}
						]
					}
				],
				"otherRuns": []
			}`, written)
		})
	})

	t.Run("text of names", func(t *testing.T) {
		t.Run("a subject keeps the characters <, > and &", func(t *testing.T) {
			written := writtenDocument(t, pipeline.Pipeline{Commit: pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Retry <payments> & refunds"}})

			require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Retry <payments> & refunds"
  },
  "pushedWith": null,
  "runs": [],
  "otherRuns": []
}
`, written)
		})

		t.Run("each control character of a subject, a title or a name, also DEL and C1, is an escape, so that the document cannot write to a terminal and a script decodes the text of the pipeline", func(t *testing.T) {
			subject := "Add a retry\r\x1b[2K\u009b2Jdeadbee\x7f"
			title := "Retry\x1b[2K the payment client\x07"
			workflowName := "CI\x1b]0;owned\x07"
			jobName := "build\u0085\x00"
			pullRequest := pipeline.SelectedPullRequest{Number: 54, Title: title, URL: "https://github.com/octo-org/payments/pull/54", BaseBranch: "main", HeadSHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}
			ci := pipeline.Run{ID: 30433701, WorkflowName: workflowName, WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created, EndedAt: created.Add(time.Minute), Jobs: []pipeline.Job{
				{ID: 86201101, Name: jobName, Status: "completed", Conclusion: "success", CreatedAt: created, StartedAt: created, EndedAt: created.Add(time.Minute)},
			}}

			written := writtenDocument(t, pipeline.Pipeline{Commit: pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: subject}, Runs: []pipeline.Run{ci}, SelectedPullRequest: &pullRequest})

			require.Equal(t, `{
  "pullRequest": {
    "number": 54,
    "title": "Retry\u001b[2K the payment client\u0007",
    "url": "https://github.com/octo-org/payments/pull/54",
    "state": "open",
    "baseBranch": "main",
    "headSha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "mergeCommitSha": null
  },
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry\r\u001b[2K\u009b2Jdeadbee\u007f"
  },
  "pushedWith": null,
  "runs": [
    {
      "id": 30433701,
      "workflowName": "CI\u001b]0;owned\u0007",
      "workflowPath": ".github/workflows/ci.yml",
      "event": "push",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433701",
      "createdAt": "2026-11-20T09:14:10Z",
      "startedAt": "2026-11-20T09:14:10Z",
      "endedAt": "2026-11-20T09:15:10Z",
      "upstream": null,
      "jobs": [
        {
          "id": 86201101,
          "name": "build\u0085\u0000",
          "yamlKey": null,
          "matrixValues": null,
          "environment": null,
          "status": "completed",
          "conclusion": "success",
          "url": "https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
          "createdAt": "2026-11-20T09:14:10Z",
          "startedAt": "2026-11-20T09:14:10Z",
          "endedAt": "2026-11-20T09:15:10Z"
        }
      ]
    }
  ],
  "otherRuns": []
}
`, written)
			var decoded struct {
				PullRequest struct {
					Title string `json:"title"`
				} `json:"pullRequest"`
				Commit struct {
					Subject string `json:"subject"`
				} `json:"commit"`
				Runs []struct {
					WorkflowName string `json:"workflowName"`
					Jobs         []struct {
						Name string `json:"name"`
					} `json:"jobs"`
				} `json:"runs"`
			}
			require.NoError(t, json.Unmarshal([]byte(written), &decoded))
			require.Equal(t, []string{subject, title, workflowName, jobName}, []string{decoded.Commit.Subject, decoded.PullRequest.Title, decoded.Runs[0].WorkflowName, decoded.Runs[0].Jobs[0].Name})
		})
	})

	t.Run("writer", func(t *testing.T) {
		t.Run("the document is indented with two spaces and ends with a newline", func(t *testing.T) {
			deploy := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", WorkflowPath: ".github/workflows/deploy.yml", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(3 * time.Minute), StartedAt: created.Add(3 * time.Minute), EndedAt: created.Add(4 * time.Minute), Rule: pipeline.EndedLast}
			ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", WorkflowPath: ".github/workflows/ci.yml", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created, StartedAt: created.Add(5 * time.Second), EndedAt: created.Add(2 * time.Minute), Downstream: []pipeline.Run{deploy}, Jobs: []pipeline.Job{
				{ID: 86201101, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: created.Add(2 * time.Second), StartedAt: created.Add(5 * time.Second), EndedAt: created.Add(130 * time.Second), YAMLJob: &pipeline.YAMLJob{Key: "build", Name: "build"}},
			}}
			var out bytes.Buffer

			err := document.Write(&out, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci}})

			require.NoError(t, err)
			require.Equal(t, `{
  "pullRequest": null,
  "commit": {
    "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "subject": "Add a retry to the payment client"
  },
  "pushedWith": null,
  "runs": [
    {
      "id": 30433701,
      "workflowName": "CI",
      "workflowPath": ".github/workflows/ci.yml",
      "event": "push",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433701",
      "createdAt": "2026-11-20T09:14:10Z",
      "startedAt": "2026-11-20T09:14:15Z",
      "endedAt": "2026-11-20T09:16:10Z",
      "upstream": null,
      "jobs": [
        {
          "id": 86201101,
          "name": "build",
          "yamlKey": "build",
          "matrixValues": null,
          "environment": null,
          "status": "completed",
          "conclusion": "success",
          "url": "https://github.com/octo-org/payments/actions/runs/30433701/job/86201101",
          "createdAt": "2026-11-20T09:14:12Z",
          "startedAt": "2026-11-20T09:14:15Z",
          "endedAt": "2026-11-20T09:16:20Z"
        }
      ]
    },
    {
      "id": 30433705,
      "workflowName": "Deploy",
      "workflowPath": ".github/workflows/deploy.yml",
      "event": "workflow_run",
      "status": "completed",
      "conclusion": "success",
      "attempt": 1,
      "url": "https://github.com/octo-org/payments/actions/runs/30433705",
      "createdAt": "2026-11-20T09:17:10Z",
      "startedAt": "2026-11-20T09:17:10Z",
      "endedAt": "2026-11-20T09:18:10Z",
      "upstream": {
        "runId": 30433701,
        "rule": "derived"
      },
      "jobs": []
    }
  ],
  "otherRuns": []
}
`, out.String())
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := document.Write(closedPipe{}, pipeline.Pipeline{Commit: commit})

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})
}

func writtenDocument(t *testing.T, p pipeline.Pipeline) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, document.Write(&out, p))
	return out.String()
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}
