//go:build unit

package server_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBackfiller(t *testing.T) {
	t.Run("backfill", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
		addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
		yesterday := fakeClockStart.Add(-24 * time.Hour)
		refundRetryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry the refund client on a timeout"}
		refundLedgerHead := pipeline.Commit{SHA: "6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b", Subject: "Show refunds in the ledger"}
		refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: refundRetryHead.SHA}
		refundLedger := pipeline.PullRequest{Number: 56, Title: "Show refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/56", HeadSHA: refundLedgerHead.SHA}
		paymentRetry := pipeline.PullRequest{Number: 54, Title: "Add a retry to the payment client", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetry.SHA}
		paymentLog := pipeline.PullRequest{Number: 49, Title: "Log the retry of the payment client", URL: "https://github.com/octo-org/payments/pull/49", MergeCommitSHA: logRetry.SHA}
		gitHubWithPullRequests := func() *fakeGitHub {
			return newFakeGitHub().
				answerInstallationToken(52817394, tokenOfOctoOrg).
				answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
				answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
				answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry, refundLedger).
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ciRunAt(30433900, yesterday.Add(2*time.Hour)), deployRunAt(30433910, yesterday.Add(2*time.Hour))).
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundLedgerHead).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundLedgerHead.SHA, ciRunAt(30433800, yesterday.Add(time.Hour))).
				answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, paymentRetry, paymentLog).
				answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
		}

		t.Run("after the commits, the backfill keeps each open pull request with the runs and jobs of its head commit, and then the merged pull requests, and the log names the number of open pull requests", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHubWithPullRequests().httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=4 open_pull_requests=2`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{refundRetry, refundLedger, paymentRetry, paymentLog}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433900, yesterday.Add(2*time.Hour)), deployRunAt(30433910, yesterday.Add(2*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, refundRetryHead.SHA))
				require.Equal(t, []pipeline.Run{ciRunAt(30433800, yesterday.Add(time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, refundLedgerHead.SHA))
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("the backfill keeps the failed step and the count of steps of each job of the runs that it reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				failedCI := ciRunAt(30433642, yesterday)
				failedCI.Conclusion = "failure"
				failedCI.Jobs = []pipeline.Job{
					{ID: 304336421, Name: "build", Status: "completed", Conclusion: "failure", CreatedAt: yesterday.Add(3 * time.Second), StartedAt: yesterday.Add(5 * time.Second), EndedAt: yesterday.Add(5 * time.Minute), FailedStep: pipeline.Step{Number: 6, Name: "Run go test ./..."}, StepCount: 7},
					{ID: 304336422, Name: "lint", Status: "completed", Conclusion: "success", CreatedAt: yesterday.Add(3 * time.Second), StartedAt: yesterday.Add(6 * time.Second), EndedAt: yesterday.Add(2 * time.Minute), StepCount: 4},
				}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, failedCI).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0`)
				require.Equal(t, []pipeline.Run{failedCI}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetry.SHA))
			})
		})

		t.Run("the backfill keeps the workflow files of the runs of the head commit of an open pull request, read at that commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ciAtRefundRetry := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: [push, pull_request]\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
				gitHub := gitHubWithPullRequests().answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ".github/workflows/ci.yml", ciAtRefundRetry)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=4 open_pull_requests=2`)
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtRefundRetry}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, refundRetryHead.SHA))
			})
		})

		t.Run("an open pull request whose head commit is a commit of the default branch keeps that commit among the commits of the default branch, with the runs that the backfill read once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				releaseRetry := pipeline.PullRequest{Number: 60, Title: "Release the retry of the payment client", URL: "https://github.com/octo-org/payments/pull/60", HeadSHA: addRetry.SHA}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, releaseRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=1`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.PullRequest{releaseRetry}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/commits/"+addRetry.SHA+"?per_page=1")
				require.Equal(t, 1, strings.Count(strings.Join(gitHub.requests(), "\n"), "actions/runs?head_sha="+addRetry.SHA))
			})
		})

		t.Run("two open pull requests with one head commit read that commit and its runs once, and count the runs once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				sameBranch := pipeline.PullRequest{Number: 57, Title: "Retry the refund client on a timeout, for the release branch", URL: "https://github.com/octo-org/payments/pull/57", HeadSHA: refundRetryHead.SHA}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry, sameBranch).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ciRunAt(30433900, yesterday.Add(2*time.Hour))).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=2`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.PullRequest{refundRetry, sameBranch}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433900, yesterday.Add(2*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, refundRetryHead.SHA))
				requests := strings.Join(gitHub.requests(), "\n")
				require.Equal(t, 1, strings.Count(requests, "commits/"+refundRetryHead.SHA+"?per_page=1"))
				require.Equal(t, 1, strings.Count(requests, "actions/runs?head_sha="+refundRetryHead.SHA))
			})
		})

		t.Run("the backfill keeps no run of a head commit that GitHub created before the days to keep runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				now := time.Now().UTC().Truncate(time.Second)
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ciRunAt(30433900, now.Add(-29*24*time.Hour)), ciRunAt(30433890, now.Add(-31*24*time.Hour))).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 30)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=0 runs=1 open_pull_requests=1`)
				require.Equal(t, []pipeline.Run{ciRunAt(30433900, now.Add(-29*24*time.Hour))}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, refundRetryHead.SHA))
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/actions/runs/30433890/jobs?filter=latest&per_page=100")
			})
		})

		t.Run("the backfill reads the merged pull requests among the 100 closed pull requests that GitHub updated last, and no later page", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				var closed []map[string]any
				var merged []pipeline.PullRequest
				for number := 200; number > 100; number-- {
					closed = append(closed, map[string]any{"number": number, "title": fmt.Sprintf("Change %d", number), "state": "closed", "merged_at": "2026-11-20T09:20:01Z", "merge_commit_sha": addRetry.SHA})
					merged = append(merged, pipeline.PullRequest{Number: number, Title: fmt.Sprintf("Change %d", number), MergeCommitSHA: addRetry.SHA})
				}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerWithHeader("GET "+closedPullRequestsURL(paymentsOfOctoOrg)+" Bearer "+tokenOfOctoOrg, http.StatusOK, mustJSON(closed), http.Header{
						"Link": {`<https://api.github.com/repositories/718302541/pulls?direction=desc&page=2&per_page=100&sort=updated&state=closed>; rel="next"`},
					}).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0`)
				require.Equal(t, merged, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a merged pull request with no merge commit is not kept, and the backfill finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				noMergeCommit := []map[string]any{
					{"number": 54, "title": paymentRetry.Title, "html_url": paymentRetry.URL, "state": "closed", "merged_at": "2026-11-20T09:20:01Z", "merge_commit_sha": paymentRetry.MergeCommitSHA},
					{"number": 12, "title": "Add the first ledger", "html_url": "https://github.com/octo-org/payments/pull/12", "state": "closed", "merged_at": "2012-03-01T10:00:00Z", "merge_commit_sha": nil},
				}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answer("GET "+closedPullRequestsURL(paymentsOfOctoOrg)+" Bearer "+tokenOfOctoOrg, http.StatusOK, mustJSON(noMergeCommit)).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0`)
				require.Equal(t, []pipeline.PullRequest{paymentRetry}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		pullRequestRefusals := []struct {
			read             string
			request          string
			runs             int
			openPullRequests int
			kept             []pipeline.PullRequest
		}{
			{read: "the open pull requests", request: "GET " + openPullRequestsURL(paymentsOfOctoOrg), runs: 1, openPullRequests: 0},
			{read: "a head commit", request: "GET https://api.github.com/repos/octo-org/payments/commits/" + refundLedgerHead.SHA + "?per_page=1", runs: 3, openPullRequests: 1, kept: []pipeline.PullRequest{refundRetry}},
			{read: "the runs of a head commit", request: "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=" + refundLedgerHead.SHA + "&per_page=100", runs: 3, openPullRequests: 1, kept: []pipeline.PullRequest{refundRetry}},
			{read: "a workflow file of a head commit", request: "GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=" + refundLedgerHead.SHA, runs: 3, openPullRequests: 1, kept: []pipeline.PullRequest{refundRetry}},
			{read: "the merged pull requests", request: "GET " + closedPullRequestsURL(paymentsOfOctoOrg), runs: 4, openPullRequests: 2, kept: []pipeline.PullRequest{refundRetry, refundLedger}},
		}
		for _, refusal := range pullRequestRefusals {
			t.Run("a refusal of GitHub while the backfill reads "+refusal.read+" stops the backfill of that repository, and the commits, runs and pull requests that it kept stay", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithPullRequests().answer(refusal.request+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, fmt.Sprintf(`level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=%d open_pull_requests=%d deployments=0 error="github.com answered 500: Server Error"`, refusal.runs, refusal.openPullRequests))
					opened := storeIn(t, dataFolder)
					require.Equal(t, refusal.kept, pullRequestsIn(t, opened, paymentsOfOctoOrg))
					require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("after a backfill that finishes, the store holds only the pull requests that it read, and a pull request that an earlier backfill kept and that is no longer open is gone", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				firstLog := &runningLog{}
				refusing := gitHubWithPullRequests().answer("GET "+closedPullRequestsURL(paymentsOfOctoOrg)+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				first := backfillingBoard(t, dataFolder, refusing.httpClient(), firstLog, 90)
				stopFirst := runUntilStopped(t, first)
				postRecorded(t, first, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, firstLog, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				requireLogged(t, firstLog, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				stopFirst()
				require.NoError(t, first.Close())
				answering := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ciRunAt(30433900, yesterday.Add(2*time.Hour))).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, paymentRetry)
				restartLog := &runningLog{}

				run(t, backfillingBoard(t, dataFolder, answering.httpClient(), restartLog, 90))

				requireLogged(t, restartLog, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=1`)
				require.Equal(t, []pipeline.PullRequest{refundRetry, paymentRetry}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a store that cannot delete a pull request that the backfill did not read stops the backfill, and the repository needs a backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				firstLog := &runningLog{}
				refusing := gitHubWithPullRequests().answer("GET "+closedPullRequestsURL(paymentsOfOctoOrg)+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				first := backfillingBoard(t, dataFolder, refusing.httpClient(), firstLog, 90)
				stopFirst := runUntilStopped(t, first)
				postRecorded(t, first, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, firstLog, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				requireLogged(t, firstLog, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				stopFirst()
				require.NoError(t, first.Close())
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse_delete BEFORE DELETE ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`)
				answering := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA, ciRunAt(30433900, yesterday.Add(2*time.Hour))).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, paymentRetry)
				restartLog := &runningLog{}

				run(t, backfillingBoard(t, dataFolder, answering.httpClient(), restartLog, 90))

				requireLogged(t, restartLog, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=2 open_pull_requests=1 deployments=0 error="the server cannot delete the pull requests of the repository 718302541`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		storeRefusals := []struct {
			refused          string
			trigger          string
			runs             int
			openPullRequests int
			number           int
		}{
			{refused: "an open pull request", trigger: `CREATE TRIGGER refuse_open BEFORE INSERT ON pull_requests WHEN NEW.head_sha != '' BEGIN SELECT RAISE(ABORT, 'the store refuses open pull requests'); END`, runs: 1, openPullRequests: 0, number: 58},
			{refused: "a merged pull request", trigger: `CREATE TRIGGER refuse_merged BEFORE INSERT ON pull_requests WHEN NEW.merge_commit_sha != '' BEGIN SELECT RAISE(ABORT, 'the store refuses merged pull requests'); END`, runs: 4, openPullRequests: 2, number: 54},
		}
		for _, refusal := range storeRefusals {
			t.Run("a store that refuses "+refusal.refused+" stops the backfill, the log names the pull request and counts only what the store kept, and the repository needs a backfill again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := backfillingBoard(t, dataFolder, gitHubWithPullRequests().httpClient(), log, 90)
					execute(t, asOperator(t, dataFolder), refusal.trigger)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
					requireLogged(t, log, fmt.Sprintf(`repository=octo-org/payments commits=1 runs=%d open_pull_requests=%d deployments=0 error="the server cannot keep the pull request #%d of the repository 718302541`, refusal.runs, refusal.openPullRequests, refusal.number))
					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		deployment := func(id int64, environment, status string) pipeline.Deployment {
			createdAt := yesterday.Add(time.Duration(id-1800) * time.Minute)
			deployed := pipeline.Deployment{ID: id, Environment: environment, SHA: addRetry.SHA, Ref: "trunk", CreatedAt: createdAt}
			if status != "" {
				deployed.Status = status
				deployed.StatusID = 52004000 + id
				deployed.StatusAt = createdAt.Add(2 * time.Minute)
			}
			return deployed
		}
		gitHubWithDeployments := func(environments []string, newestFirst ...pipeline.Deployment) *fakeGitHub {
			gitHub := newFakeGitHub().
				answerInstallationToken(52817394, tokenOfOctoOrg).
				answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
				answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
				answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
				answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
				answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, "trunk", "identical", 0)
			return gitHub.answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, environments, newestFirst...)
		}
		withSubjectOfAddRetry := func(deployments ...pipeline.Deployment) []pipeline.Deployment {
			var withSubject []pipeline.Deployment
			for _, deployed := range deployments {
				deployed.Subject = addRetry.Subject
				withSubject = append(withSubject, deployed)
			}
			return withSubject
		}
		upToDate := func(live pipeline.Deployment) pipeline.Deployment {
			live.Behind = &pipeline.CommitsBehind{Count: 0, OnBranch: true}
			return live
		}

		t.Run("after the pull requests, the backfill reads the deployments of each environment and the newest status of each, newest first, also after a deployment with the status success, the store keeps each deployment that the backfill read, and the log names the number of deployments", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				inProgress := deployment(1805, "production", "in_progress")
				live := deployment(1803, "production", "success")
				olderSuccess := deployment(1801, "production", "success")
				staging := deployment(1802, "staging", "success")
				gitHub := gitHubWithDeployments([]string{"production", "staging"}, inProgress, live, staging, olderSuccess)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=4`)
				require.Equal(t, withSubjectOfAddRetry(inProgress, upToDate(live), upToDate(staging), olderSuccess), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Contains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/deployments/1801/statuses?per_page=1")
				requests := gitHub.requests()
				require.Less(t, slices.Index(requests, "GET "+closedPullRequestsURL(paymentsOfOctoOrg)), slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments/environments?per_page=100"))
			})
		})

		t.Run("the backfill reads the newest status of each of the 10 newest deployments of an environment, also when each of them has the status success", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				var succeeded []pipeline.Deployment
				for id := int64(1812); id >= 1801; id-- {
					succeeded = append(succeeded, deployment(id, "production", "success"))
				}
				gitHub := gitHubWithDeployments([]string{"production"}, succeeded...)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=10`)
				require.Equal(t, withSubjectOfAddRetry(append([]pipeline.Deployment{upToDate(succeeded[0])}, succeeded[1:10]...)...), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 10, strings.Count(strings.Join(gitHub.requests(), "\n"), "/statuses?per_page=1"))
			})
		})

		t.Run("the backfill also reads the deployments of each environment that only the 100 newest deployments of the repository name", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				previewOf61 := deployment(1805, "preview-61", "success")
				production := deployment(1803, "production", "success")
				previewOf58 := deployment(1801, "preview-58", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, previewOf61, production, previewOf58)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=3`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(previewOf61), upToDate(production), upToDate(previewOf58)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("the backfill reads the statuses of at most the 10 newest deployments of an environment, and an environment with no success among them has no live deployment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				var failed []pipeline.Deployment
				for id := int64(1812); id >= 1801; id-- {
					failed = append(failed, deployment(id, "production", "failure"))
				}
				gitHub := gitHubWithDeployments([]string{"production"}, failed...)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=10`)
				kept := deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				require.Equal(t, withSubjectOfAddRetry(failed[:10]...), kept)
				require.Equal(t, 10, strings.Count(strings.Join(gitHub.requests(), "\n"), "/statuses?per_page=1"))
			})
		})

		t.Run("a deployment with no status is kept with no status", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				noStatus := deployment(1804, "production", "")
				live := deployment(1803, "production", "success")
				board := backfillingBoard(t, dataFolder, gitHubWithDeployments([]string{"production"}, noStatus, live).httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				require.Equal(t, withSubjectOfAddRetry(noStatus, upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a deployment whose statuses GitHub answers with 404 is not kept, and the backfill goes on to the next deployment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gone := deployment(1804, "production", "in_progress")
				live := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, gone, live).
					answer(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, gone.ID), http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a 403 of the list of environments gives no environment from that list: the backfill takes the environments of the deployments alone, logs a warning that names the repository and the cause, and finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				production := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production", "staging"}, production).
					answer(environmentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill cannot read the environments of a repository, and takes the environments that its deployments name" repository=octo-org/payments error="github.com answered 403: Resource not accessible by integration"`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(production)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/deployments?environment=staging&per_page=100")
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		forbiddenReads := map[string]string{
			"the deployments of the repository":              deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ""),
			"the deployments of the first environment":       deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "production"),
			"the status of a deployment of that environment": deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 1803),
		}
		for read, request := range forbiddenReads {
			t.Run("a 403 of "+read+" ends the part of the deployments with a warning that names the repository and the cause, reads no other environment, and the backfill finishes", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithDeployments([]string{"production", "staging"}, deployment(1803, "production", "success"), deployment(1802, "staging", "success")).
						answer(request, http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0`)
					require.Equal(t, 1, strings.Count(log.String(), `level=WARN msg="the backfill cannot read the deployments of a repository, and reads no more of them" repository=octo-org/payments error="github.com answered 403: Resource not accessible by integration"`))
					require.Empty(t, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
					requests := strings.Join(gitHub.requests(), "\n")
					require.NotContains(t, requests, "environment=staging")
					require.NotContains(t, requests, "deployments/1802/statuses")
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("an environment that GitHub lists and that no deployment among the 100 newest of the repository names gets its deployments read too", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				preview := deployment(1805, "preview-61", "success")
				production := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, preview, production).
					answer(deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ""), http.StatusOK, deploymentsJSON(preview))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(preview), upToDate(production)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("the backfill reads the deployments of at most 50 environments, first those that the 100 newest deployments of the repository name, then those that GitHub lists, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				var listed []string
				for n := 1; n <= 49; n++ {
					listed = append(listed, fmt.Sprintf("pr-%02d", n))
				}
				gitHub := gitHubWithDeployments(listed, deployment(1804, "staging", "success"), deployment(1803, "production", "success"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill reads the deployments of only some environments of a repository: first those of its newest deployments, then those that GitHub lists" repository=octo-org/payments read=50 left_out=1`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				var readEnvironments []string
				for _, request := range gitHub.requests() {
					if found := regexp.MustCompile(`/deployments\?environment=([^&]+)&`).FindStringSubmatch(request); found != nil {
						readEnvironments = append(readEnvironments, found[1])
					}
				}
				require.Equal(t, append([]string{"staging", "production"}, listed[:48]...), readEnvironments)
			})
		})

		t.Run("a 404 of the environments and of the deployments of the repository gives no deployment, and the backfill finishes with no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployments(nil).
					answer(environmentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusNotFound, `{"message":"Not Found","status":"404"}`).
					answer(deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ""), http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0`)
				require.NotContains(t, log.String(), "the backfill cannot read")
				require.Empty(t, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a 404 of the environments alone gives no environment from that list, and the backfill takes the environments of the deployments with no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				production := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments(nil, production).
					answer(environmentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				require.NotContains(t, log.String(), "the backfill cannot read")
				require.Equal(t, withSubjectOfAddRetry(upToDate(production)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		refusedReads := []struct {
			read        string
			request     string
			deployments int
		}{
			{read: "the environments", request: environmentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), deployments: 0},
			{read: "the deployments of the repository", request: deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ""), deployments: 0},
			{read: "the deployments of an environment", request: deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "staging"), deployments: 1},
			{read: "the status of a deployment", request: deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 1802), deployments: 1},
		}
		for _, refused := range refusedReads {
			t.Run("any other refusal of "+refused.read+" stops the backfill, the log counts the deployments that the store kept, and the backfill starts again within an hour", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					staging := deployment(1802, "staging", "success")
					gitHub := gitHubWithDeployments([]string{"production", "staging"}, deployment(1803, "production", "success"), staging).
						answer(refused.request, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)
					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
					requireLogged(t, log, fmt.Sprintf(`level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=%d error="github.com answered 500: Server Error"`, refused.deployments))
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
					gitHub.answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, []string{"production", "staging"}, deployment(1803, "production", "success"), staging)

					time.Sleep(time.Hour)
					synctest.Wait()

					require.Contains(t, log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				})
			})
		}

		t.Run("a refusal of a status for the rate limit stops the backfill, and is not a 403 that ends only the part of the deployments", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, live).
					answerWithHeader(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, live.ID), http.StatusForbidden, `{"message":"API rate limit exceeded for installation ID 52817394.","status":"403"}`, http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(time.Now().Add(30*time.Minute).Unix(), 10)},
					})
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0 error=`)
				require.NotContains(t, log.String(), "the backfill cannot read the deployments of a repository")
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a deployment that two environments of the reads give is kept and counted once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"Production"}, live).
					answer(deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "Production"), http.StatusOK, deploymentsJSON(live))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a store that refuses the deployments stops the backfill, the log counts no deployment that the store refused, and the repository needs a backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHubWithDeployments([]string{"production", "staging"}, deployment(1803, "production", "success"), deployment(1802, "staging", "success")).httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE INSERT ON deployments WHEN NEW.environment = 'staging' BEGIN SELECT RAISE(ABORT, 'the store refuses the deployment'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1 error="the server cannot keep the deployments of the repository 718302541`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		releaseCommit := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Release 1.2 with the payment retry"}
		ofRelease := func(id int64, environment string) pipeline.Deployment {
			deployed := deployment(id, environment, "success")
			deployed.SHA = releaseCommit.SHA
			deployed.Ref = "release/1.2"
			return deployed
		}
		beforeTheDaysToKeepRuns := yesterday.Add(-200 * 24 * time.Hour)
		ciFile := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		deployFile := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
		commitOfRelease := "GET https://api.github.com/repos/octo-org/payments/commits/" + releaseCommit.SHA + "?per_page=1"
		runsOfRelease := "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=" + releaseCommit.SHA + "&per_page=100"
		compareOfRelease := "GET https://api.github.com/repos/octo-org/payments/compare/" + releaseCommit.SHA + "...release%2F1.2"
		answerReleaseCommit := func(gitHub *fakeGitHub, runs ...pipeline.Run) *fakeGitHub {
			gitHub.
				answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, runs...).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, ".github/workflows/ci.yml", ciFile).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, ".github/workflows/deploy.yml", deployFile)
			return gitHub.answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "release/1.2", "ahead", 2)
		}

		t.Run("after the deployments, the backfill reads the commit of a live deployment that the store does not hold, every run of its SHA with its jobs, also a run that GitHub created before the days to keep runs, and the workflow file of each path of those runs once, then the commits behind of its branch, and the store keeps them all", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := ofRelease(1806, "production")
				build := ciRunAt(30434001, beforeTheDaysToKeepRuns)
				rebuild := ciRunAt(30434002, beforeTheDaysToKeepRuns.Add(time.Hour))
				deploy := deployRunAt(30434003, yesterday)
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, live), build, rebuild, deploy)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=4 open_pull_requests=0 deployments=1`)
				opened := storeIn(t, dataFolder)
				held, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, store.HeldCommit{Commit: releaseCommit, OnDefaultBranch: false}, held)
				require.Equal(t, []pipeline.Run{build, rebuild, deploy}, runsIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciFile, ".github/workflows/deploy.yml": deployFile}, workflowFilesIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				require.Equal(t, 1, strings.Count(strings.Join(gitHub.requests(), "\n"), "/contents/.github/workflows/ci.yml?ref="+releaseCommit.SHA))
				live.Subject = releaseCommit.Subject
				live.Behind = &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, opened, paymentsOfOctoOrg))
				requests := gitHub.requests()
				require.Less(t, slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments/deployments/1806/statuses?per_page=1"), slices.Index(requests, commitOfRelease))
				require.Less(t, slices.Index(requests, runsOfRelease), slices.Index(requests, compareOfRelease))
			})
		})

		t.Run("a live commit that the store holds with runs costs no read of the commit or of its runs, only the read of its commits behind, and its runs count once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, live)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				requests := gitHub.requests()
				require.NotContains(t, requests, "GET https://api.github.com/repos/octo-org/payments/commits/"+addRetry.SHA+"?per_page=1")
				require.Equal(t, 1, requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+addRetry.SHA+"&per_page=100"))
				require.Equal(t, 1, requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/compare/"+addRetry.SHA+"...trunk"))
				require.Equal(t, withSubjectOfAddRetry(upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a live commit that the store holds with no run gets every run of its SHA read, with no bound by the days to keep runs, and stays a commit of the default branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := deployment(1803, "production", "success")
				old := ciRunAt(30433642, beforeTheDaysToKeepRuns)
				gitHub := gitHubWithDeployments([]string{"production"}, live).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, old)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{old}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/commits/"+addRetry.SHA+"?per_page=1")
			})
		})

		unknownCommits := map[int]string{
			http.StatusNotFound:            `{"message":"Not Found","status":"404"}`,
			http.StatusUnprocessableEntity: `{"message":"No commit found for SHA: 9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d","status":"422"}`,
		}
		for status, body := range unknownCommits {
			t.Run(fmt.Sprintf("a live commit that GitHub does not know, which it answers with %d, is not kept, and the backfill reads the commits behind of the deployment and finishes", status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					live := ofRelease(1806, "production")
					gitHub := gitHubWithDeployments([]string{"production"}, live).
						answer(commitOfRelease+" Bearer "+tokenOfOctoOrg, status, body).
						answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "release/1.2", "diverged", 1)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
					opened := storeIn(t, dataFolder)
					_, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
					require.NoError(t, err)
					require.False(t, found)
					live.Behind = &pipeline.CommitsBehind{Count: 1, OnBranch: false}
					require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, opened, paymentsOfOctoOrg))
					require.NotContains(t, gitHub.requests(), runsOfRelease)
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		refusedLiveReads := []struct {
			read         string
			request      string
			runs         int
			runsFinished int
		}{
			{read: "the commit of a live deployment", request: commitOfRelease, runs: 1, runsFinished: 2},
			{read: "the runs of a live commit", request: runsOfRelease, runs: 1, runsFinished: 2},
			{read: "the jobs of a run of a live commit", request: strings.TrimSuffix(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30434001), " Bearer "+tokenOfOctoOrg), runs: 1, runsFinished: 2},
			{read: "a workflow file of a live commit", request: "GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=" + releaseCommit.SHA, runs: 1, runsFinished: 2},
			{read: "the commits behind of a live deployment", request: compareOfRelease, runs: 2, runsFinished: 1},
		}
		for _, refused := range refusedLiveReads {
			t.Run("a refusal of "+refused.read+" stops the backfill, the log counts the runs that the store kept, the deployment has no commits behind, and the backfill starts again within an hour", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					live := ofRelease(1806, "production")
					build := ciRunAt(30434001, beforeTheDaysToKeepRuns)
					gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, live), build).
						answer(refused.request+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)
					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
					requireLogged(t, log, fmt.Sprintf(`level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=%d open_pull_requests=0 deployments=1 error="github.com answered 500: Server Error"`, refused.runs))
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
					require.Nil(t, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg)[0].Behind)
					answerReleaseCommit(gitHub, build)

					time.Sleep(time.Hour)
					synctest.Wait()

					require.Contains(t, log.String(), fmt.Sprintf(`msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=%d open_pull_requests=0 deployments=1`, refused.runsFinished))
					live.Subject = releaseCommit.Subject
					live.Behind = &pipeline.CommitsBehind{Count: 2, OnBranch: true}
					require.Equal(t, []pipeline.Deployment{live}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				})
			})
		}

		refusedLiveKeeps := []struct {
			name    string
			live    pipeline.Deployment
			trigger string
			error   string
			runs    int
		}{
			{
				name:    "a read of the deployments that the store cannot parse",
				live:    deployment(1803, "production", "success"),
				trigger: `CREATE TRIGGER spoil AFTER INSERT ON deployments BEGIN UPDATE deployments SET status_at = 'the morning of the deploy' WHERE id = NEW.id; END`,
				error:   "the server cannot read the deployments of the repository 718302541",
				runs:    1,
			},
			{
				name: "a read of a live commit that the store holds and cannot parse",
				live: deployment(1803, "production", "success"),
				trigger: `CREATE TRIGGER spoil AFTER INSERT ON commits BEGIN UPDATE commits SET committed_at = 'the morning of the commit' WHERE sha = NEW.sha; END;
					CREATE TRIGGER spoil_again AFTER UPDATE OF committed_at ON commits WHEN NEW.committed_at != 'the morning of the commit' BEGIN UPDATE commits SET committed_at = 'the morning of the commit' WHERE sha = NEW.sha; END`,
				error: "the server cannot read the commit " + addRetry.SHA + " of the repository 718302541",
				runs:  1,
			},
			{
				name: "a read of the runs of a live commit that the store holds and cannot parse",
				live: deployment(1803, "production", "success"),
				trigger: `CREATE TRIGGER spoil AFTER INSERT ON runs BEGIN UPDATE runs SET created_at = 'the morning of the run' WHERE id = NEW.id; END;
					CREATE TRIGGER spoil_again AFTER UPDATE OF created_at ON runs WHEN NEW.created_at != 'the morning of the run' BEGIN UPDATE runs SET created_at = 'the morning of the run' WHERE id = NEW.id; END`,
				error: "the server cannot read the runs of the commit " + addRetry.SHA,
				runs:  1,
			},
			{
				name:    "a keep of a deployed commit that the store refuses",
				live:    ofRelease(1806, "production"),
				trigger: `CREATE TRIGGER refuse BEFORE INSERT ON commits WHEN NEW.sha = '9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit'); END`,
				error:   "the server cannot keep the commit " + releaseCommit.SHA + " of the deployment 1806 of the repository 718302541",
				runs:    1,
			},
			{
				name:    "a keep of the commits behind that the store refuses",
				live:    ofRelease(1806, "production"),
				trigger: `CREATE TRIGGER refuse BEFORE UPDATE OF commits_behind ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the commits behind'); END`,
				error:   "the server cannot keep the commits behind of the deployment 1806 of the repository 718302541",
				runs:    2,
			},
		}
		for _, refused := range refusedLiveKeeps {
			t.Run(refused.name+" stops the backfill with a log line that names the cause, and the repository needs a backfill again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, refused.live), ciRunAt(30434001, yesterday))
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					execute(t, asOperator(t, dataFolder), refused.trigger)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, fmt.Sprintf(`level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=%d open_pull_requests=0 deployments=1 error="%s`, refused.runs, refused.error))
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("three live deployments of one commit and one branch read the commit and its runs once, count its runs once, read one compare, and each keeps the commits behind", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				production := ofRelease(1808, "production")
				qa := ofRelease(1807, "qa")
				staging := ofRelease(1806, "staging")
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production", "qa", "staging"}, production, qa, staging), ciRunAt(30434001, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=3`)
				require.Equal(t, 1, requestCount(gitHub, commitOfRelease))
				require.Equal(t, 1, requestCount(gitHub, runsOfRelease))
				require.Equal(t, 1, requestCount(gitHub, compareOfRelease))
				behind := &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				production.Subject, production.Behind = releaseCommit.Subject, behind
				qa.Subject, qa.Behind = releaseCommit.Subject, behind
				staging.Subject, staging.Behind = releaseCommit.Subject, behind
				require.Equal(t, []pipeline.Deployment{production, qa, staging}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("two live deployments of one commit and two branches read one compare for each branch, and each keeps the commits behind of its own branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				production := ofRelease(1807, "production")
				staging := ofRelease(1806, "staging")
				staging.Ref = "trunk"
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production", "staging"}, production, staging), ciRunAt(30434001, yesterday)).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCommit.SHA, "trunk", "ahead", 7)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=2`)
				require.Equal(t, 1, requestCount(gitHub, compareOfRelease))
				require.Equal(t, 1, requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/compare/"+releaseCommit.SHA+"...trunk"))
				production.Subject, production.Behind = releaseCommit.Subject, &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				staging.Subject, staging.Behind = releaseCommit.Subject, &pipeline.CommitsBehind{Count: 7, OnBranch: true}
				require.Equal(t, []pipeline.Deployment{production, staging}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a newer deployment that is not live costs no read of its commit, its runs or its commits behind", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				inProgress := ofRelease(1807, "production")
				inProgress.Status = "in_progress"
				live := deployment(1803, "production", "success")
				gitHub := gitHubWithDeployments([]string{"production"}, inProgress, live)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				requests := strings.Join(gitHub.requests(), "\n")
				require.NotContains(t, requests, "/commits/"+releaseCommit.SHA)
				require.NotContains(t, requests, "head_sha="+releaseCommit.SHA)
				require.NotContains(t, requests, "/compare/"+releaseCommit.SHA)
			})
		})

		t.Run("a live deployment that has commits behind from an earlier backfill is not read again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := ofRelease(1806, "production")
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, live), ciRunAt(30434001, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.NoError(t, storeIn(t, dataFolder).MarkToBackfill(context.Background(), paymentsOfOctoOrg.ID))

				time.Sleep(time.Hour)
				synctest.Wait()

				require.Equal(t, 2, strings.Count(log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments`))
				require.Equal(t, 1, requestCount(gitHub, commitOfRelease))
				require.Equal(t, 1, requestCount(gitHub, compareOfRelease))
			})
		})

		t.Run("a live deployment that leaves the store while the backfill reads the runs of its commit keeps no commit, its runs do not count, and the backfill finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := ofRelease(1806, "production")
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, live), ciRunAt(30434001, yesterday))
				held := &holdingGitHub{gitHub: gitHub, held: "actions/runs?head_sha=" + releaseCommit.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				execute(t, asOperator(t, dataFolder), `DELETE FROM deployments WHERE id = 1806`)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				_, found, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
				require.NoError(t, err)
				require.False(t, found)
			})
		})

		t.Run("the backfill reads the live commits of at most 50 live deployments with no commits behind, the newest first, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployments(nil)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				var lives []pipeline.Deployment
				for n := int64(0); n <= 50; n++ {
					live := deployment(1900+n, fmt.Sprintf("preview-%02d", n), "success")
					live.SHA = fmt.Sprintf("%040x", n+1)
					lives = append(lives, live)
				}
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, lives))
				require.NoError(t, opened.MarkToBackfill(context.Background(), paymentsOfOctoOrg.ID))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `level=WARN msg="the board reads the commits of only some live deployments of a repository: the newest first" repository=octo-org/payments read=50 left_out=1`)
				requests := strings.Join(gitHub.requests(), "\n")
				require.Equal(t, 50, strings.Count(requests, "/compare/"))
				require.NotContains(t, requests, "/compare/"+lives[0].SHA)
				require.Contains(t, requests, "/compare/"+lives[1].SHA)
			})
		})

		t.Run("in the local mode, the reads of the live commits stop at one half of the rate limit of the token, as the other reads of the backfill do", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				live := ofRelease(1806, "production")
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
					answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, []string{"production"}, live).
					answerWithHeader(commitOfRelease+" Bearer "+tokenOfTheSession, http.StatusOK, mustJSON(map[string]any{"sha": releaseCommit.SHA, "commit": map[string]any{"message": releaseCommit.Subject}}), http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
					})
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=1 error="the token has no calls left above the 50% of its rate limit`)
				require.NotContains(t, gitHub.requests(), runsOfRelease)
			})
		})

		compareOfAddRetry := "GET https://api.github.com/repos/octo-org/payments/compare/" + addRetry.SHA + "...trunk"
		commitOfAddRetry := "GET https://api.github.com/repos/octo-org/payments/commits/" + addRetry.SHA + "?per_page=1"

		t.Run("after the live commits, the backfill reads the commit of the deployment that was live before the live deployment of a row when the store does not hold it, every run of its SHA with its jobs, also a run that GitHub created before the days to keep runs, and the workflow file of each path of those runs, the store keeps them all, and the deployment gets no commits behind", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := deployment(1808, "staging", "success")
				liveBefore := ofRelease(1806, "staging")
				liveBefore.Status = "inactive"
				build := ciRunAt(30434001, beforeTheDaysToKeepRuns)
				deploy := deployRunAt(30434003, yesterday)
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"staging"}, live, liveBefore), build, deploy)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=3 open_pull_requests=0 deployments=2`)
				opened := storeIn(t, dataFolder)
				held, found, err := opened.Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, store.HeldCommit{Commit: releaseCommit, OnDefaultBranch: false}, held)
				require.Equal(t, []pipeline.Run{build, deploy}, runsIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciFile, ".github/workflows/deploy.yml": deployFile}, workflowFilesIn(t, opened, paymentsOfOctoOrg, releaseCommit.SHA))
				live.Subject, live.Behind = addRetry.Subject, &pipeline.CommitsBehind{Count: 0, OnBranch: true}
				liveBefore.Subject = releaseCommit.Subject
				require.Equal(t, []pipeline.Deployment{live, liveBefore}, deploymentsIn(t, opened, paymentsOfOctoOrg))
				requests := gitHub.requests()
				require.NotContains(t, requests, compareOfRelease)
				require.Less(t, slices.Index(requests, compareOfAddRetry), slices.Index(requests, commitOfRelease))
			})
		})

		t.Run("a commit of the deployment that was live before that the store holds with no run gets every run of its SHA read, with no bound by the days to keep runs, and stays a commit of the default branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				old := ciRunAt(30433642, beforeTheDaysToKeepRuns)
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, ofRelease(1808, "production"), deployment(1806, "production", "success")), ciRunAt(30434001, yesterday)).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, old)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=2`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{old}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.NotContains(t, gitHub.requests(), commitOfAddRetry)
			})
		})

		t.Run("a commit of the deployment that was live before that the store holds with runs costs no read, and its runs count once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, ofRelease(1808, "production"), deployment(1806, "production", "success")), ciRunAt(30434001, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=2`)
				require.NotContains(t, gitHub.requests(), commitOfAddRetry)
				require.Equal(t, 1, requestCount(gitHub, "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+addRetry.SHA+"&per_page=100"))
			})
		})

		readOnce := []struct {
			commit      string
			newestFirst []pipeline.Deployment
		}{
			{commit: "a commit that is live in one row and live before in another", newestFirst: []pipeline.Deployment{deployment(1808, "production", "success"), ofRelease(1807, "staging"), ofRelease(1806, "production")}},
			{commit: "a commit that is live before in two rows", newestFirst: []pipeline.Deployment{deployment(1808, "production", "success"), deployment(1807, "staging", "success"), ofRelease(1806, "production"), ofRelease(1805, "staging")}},
		}
		for _, once := range readOnce {
			t.Run(once.commit+" is read once, and its runs count once", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production", "staging"}, once.newestFirst...), ciRunAt(30434001, yesterday))
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, fmt.Sprintf(`msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=%d`, len(once.newestFirst)))
					require.Equal(t, 1, requestCount(gitHub, commitOfRelease))
					require.Equal(t, 1, requestCount(gitHub, runsOfRelease))
				})
			})
		}

		t.Run("the backfill reads the commits of at most 50 deployments that were live before, of those whose commit the store does not hold with runs, the newest first, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployments(nil)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				var deployments, liveBefore []pipeline.Deployment
				for n := int64(0); n <= 51; n++ {
					environment := fmt.Sprintf("preview-%02d", n)
					before := deployment(2000+2*n, environment, "inactive")
					if n < 51 {
						before.SHA = fmt.Sprintf("%040x", n+1)
					}
					liveBefore = append(liveBefore, before)
					deployments = append(deployments, deployment(2001+2*n, environment, "success"), before)
				}
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, deployments))
				require.NoError(t, opened.MarkToBackfill(context.Background(), paymentsOfOctoOrg.ID))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `level=WARN msg="the backfill reads the commits of only some deployments that were live before the live deployments of a repository: the newest first" repository=octo-org/payments read=50 left_out=1`)
				requests := strings.Join(gitHub.requests(), "\n")
				require.Equal(t, 50, strings.Count(requests, "/commits/0000"))
				require.NotContains(t, requests, "/commits/"+liveBefore[0].SHA)
				require.Contains(t, requests, "/commits/"+liveBefore[1].SHA)
			})
		})

		t.Run("a deployment that was live before and leaves the store while the backfill reads the runs of its commit keeps no commit, its runs do not count, and the backfill finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, deployment(1808, "production", "success"), ofRelease(1806, "production")), ciRunAt(30434001, yesterday))
				held := &holdingGitHub{gitHub: gitHub, held: "actions/runs?head_sha=" + releaseCommit.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				execute(t, asOperator(t, dataFolder), `DELETE FROM deployments WHERE id = 1806`)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				_, found, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
				require.NoError(t, err)
				require.False(t, found)
			})
		})

		for status, body := range unknownCommits {
			t.Run(fmt.Sprintf("a commit of the deployment that was live before that GitHub does not know, which it answers with %d, is not kept, and the backfill finishes", status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithDeployments([]string{"production"}, deployment(1808, "production", "success"), ofRelease(1806, "production")).
						answer(commitOfRelease+" Bearer "+tokenOfOctoOrg, status, body)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
					_, found, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, releaseCommit.SHA)
					require.NoError(t, err)
					require.False(t, found)
					require.NotContains(t, gitHub.requests(), runsOfRelease)
					require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		refusedLiveBeforeReads := []struct{ read, request string }{
			{read: "the commit of a deployment that was live before", request: commitOfRelease},
			{read: "a workflow file of the commit of a deployment that was live before", request: "GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=" + releaseCommit.SHA},
		}
		for _, refused := range refusedLiveBeforeReads {
			t.Run("a refusal of "+refused.read+" stops the backfill, the log counts the runs that the store kept, and the backfill starts again within an hour", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					build := ciRunAt(30434001, yesterday)
					gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, deployment(1808, "production", "success"), ofRelease(1806, "production")), build).
						answer(refused.request+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)
					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
					requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2 error="github.com answered 500: Server Error"`)
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
					answerReleaseCommit(gitHub, build)

					time.Sleep(time.Hour)
					synctest.Wait()

					require.Contains(t, log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=2`)
					require.Equal(t, []pipeline.Run{build}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, releaseCommit.SHA))
				})
			})
		}

		t.Run("a refusal of the commit of a deployment that was live before stops the backfill, and the log counts the runs of the commit of a newer deployment that was live before, which the store kept", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				refusedSHA := "4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e"
				olderLiveBefore := deployment(1805, "staging", "success")
				olderLiveBefore.SHA = refusedSHA
				gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production", "staging"}, deployment(1808, "production", "success"), deployment(1807, "staging", "success"), ofRelease(1806, "production"), olderLiveBefore), ciRunAt(30434001, yesterday)).
					answer("GET https://api.github.com/repos/octo-org/payments/commits/"+refusedSHA+"?per_page=1 Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=2 open_pull_requests=0 deployments=4 error="github.com answered 500: Server Error"`)
			})
		})

		refusedLiveBeforeStoreReads := []struct {
			read        string
			newestFirst []pipeline.Deployment
			trigger     string
			error       string
			runs        int
		}{
			{
				read:        "a read of the deployments after the live commits that the store cannot parse",
				newestFirst: []pipeline.Deployment{deployment(1808, "production", "success"), ofRelease(1806, "production")},
				trigger:     `CREATE TRIGGER spoil AFTER UPDATE OF commits_behind ON deployments BEGIN UPDATE deployments SET status_at = 'the morning of the deploy' WHERE id = NEW.id; END`,
				error:       "the server cannot read the deployments of the repository 718302541",
				runs:        1,
			},
			{
				read:        "a read of the commit of a deployment that was live before that the store holds and cannot parse",
				newestFirst: []pipeline.Deployment{ofRelease(1808, "production"), deployment(1806, "production", "success")},
				trigger: `CREATE TRIGGER spoil AFTER INSERT ON commits WHEN NEW.sha = '` + addRetry.SHA + `' BEGIN UPDATE commits SET committed_at = 'the morning of the commit' WHERE sha = NEW.sha; END;
					CREATE TRIGGER spoil_again AFTER UPDATE OF committed_at ON commits WHEN NEW.sha = '` + addRetry.SHA + `' AND NEW.committed_at != 'the morning of the commit' BEGIN UPDATE commits SET committed_at = 'the morning of the commit' WHERE sha = NEW.sha; END`,
				error: "the server cannot read the commit " + addRetry.SHA + " of the repository 718302541",
				runs:  2,
			},
			{
				read:        "a keep of the commit of a deployment that was live before that the store refuses",
				newestFirst: []pipeline.Deployment{deployment(1808, "production", "success"), ofRelease(1806, "production")},
				trigger:     `CREATE TRIGGER refuse BEFORE INSERT ON commits WHEN NEW.sha = '` + releaseCommit.SHA + `' BEGIN SELECT RAISE(ABORT, 'the store refuses the commit'); END`,
				error:       "the server cannot keep the commit " + releaseCommit.SHA + " of the deployment 1806 of the repository 718302541",
				runs:        1,
			},
		}
		for _, refused := range refusedLiveBeforeStoreReads {
			t.Run(refused.read+" stops the backfill with a log line that names the cause, and the repository needs a backfill again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := answerReleaseCommit(gitHubWithDeployments([]string{"production"}, refused.newestFirst...), ciRunAt(30434001, yesterday))
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					execute(t, asOperator(t, dataFolder), refused.trigger)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, fmt.Sprintf(`level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=%d open_pull_requests=0 deployments=2 error="%s`, refused.runs, refused.error))
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				})
			})
		}

		t.Run("in the local mode, the reads of the commits of the deployments that were live before stop at one half of the rate limit of the token, as the other reads of the backfill do", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
					answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, []string{"production"}, deployment(1808, "production", "success"), ofRelease(1806, "production")).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA, "trunk", "identical", 0).
					answerWithHeader(commitOfRelease+" Bearer "+tokenOfTheSession, http.StatusOK, mustJSON(map[string]any{"sha": releaseCommit.SHA, "commit": map[string]any{"message": releaseCommit.Subject}}), http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
					})
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=2 error="the token has no calls left above the 50% of its rate limit`)
				require.Contains(t, gitHub.requests(), compareOfAddRetry)
				require.NotContains(t, gitHub.requests(), runsOfRelease)
			})
		})

		t.Run("in the local mode, the reads of the deployments stop at one half of the rate limit of the token, as the other reads of the backfill do", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				live := deployment(1803, "production", "success")
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
					answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, []string{"production"}, live).
					answerWithHeader(deploymentsRequest(paymentsOfOctoOrg, tokenOfTheSession, ""), http.StatusOK, deploymentsJSON(live), http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
					})
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=0 error="the token has no calls left above the 50% of its rate limit`)
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/deployments?environment=production&per_page=100")
			})
		})

		workersPath := ".github/workflows/workers.yml"
		workersFile := github.WorkflowFile{
			BlobSHA: "4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f",
			Content: "name: Workers\non: push\njobs:\n  workers:\n    name: Deploy ${{ matrix.service }} to workers\n    strategy:\n      matrix:\n        service: [invoices, payouts]\n    runs-on: ubuntu-latest\n    environment: workers\n    steps:\n      - run: ./deploy\n",
		}
		workersRun := github.RunOfCommit{HeadSHA: addRetry.SHA, Run: pipeline.Run{
			ID: 30435001, WorkflowName: "Workers", WorkflowPath: workersPath, Event: "push", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1,
			URL: "https://github.com/octo-org/payments/actions/runs/30435001", CreatedAt: yesterday, StartedAt: yesterday.Add(time.Minute), EndedAt: yesterday.Add(5 * time.Minute),
		}}
		deployJobOf := func(jobID int64, service string) github.JobChange {
			return github.JobChange{RunID: workersRun.Run.ID, RunAttempt: 1, Job: pipeline.Job{ID: jobID, Name: "Deploy " + service + " to workers", Status: "completed", Conclusion: "success", StartedAt: yesterday.Add(time.Minute), EndedAt: yesterday.Add(4 * time.Minute)}}
		}
		toWorkers := func(id, jobID int64, status string) pipeline.Deployment {
			deployed := deployment(id, "workers", status)
			deployed.JobID = jobID
			return deployed
		}
		withMatrixValues := func(deployed pipeline.Deployment, matrixValues string) pipeline.Deployment {
			deployed.MatrixValues = matrixValues
			return deployed
		}
		gitHubWithDeployJobs := func(newestFirst ...pipeline.Deployment) *fakeGitHub {
			return gitHubWithDeployments([]string{"workers"}, newestFirst...).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersPath, workersFile)
		}
		jobOf := func(jobID int64) string {
			return strings.TrimSuffix(jobRequest(paymentsOfOctoOrg, tokenOfOctoOrg, jobID), " Bearer "+tokenOfOctoOrg)
		}
		runOfWorkers := strings.TrimSuffix(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun.Run.ID), " Bearer "+tokenOfOctoOrg)
		fileOfWorkers := strings.TrimSuffix(workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersPath), " Bearer "+tokenOfOctoOrg)

		thirtyDaysBefore := fakeClockStart.Add(-30 * 24 * time.Hour)
		gitHubWithBranches := func() *fakeGitHub {
			return newFakeGitHub().
				answerInstallationToken(52817394, tokenOfOctoOrg).
				answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
				answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
				answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
				answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
		}

		t.Run("the backfill keeps the default branch that it reads before it reads the commits, so a backfill that stops later keeps it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithBranches().
					answer("GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=trunk Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0`)
				name, found, err := storeIn(t, dataFolder).DefaultBranch(context.Background(), paymentsOfOctoOrg.ID)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, "trunk", name)
			})
		})

		t.Run("a store that refuses the default branch stops the backfill before any read of the commits, and the repository needs a backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithBranches()
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE INSERT ON branches WHEN NEW.repository_id = 718302541 BEGIN SELECT RAISE(ABORT, 'the store refuses the branch'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="the server cannot keep the default branch trunk of the repository 718302541`)
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=trunk")
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("at its end, the backfill reads the branches of the runs of pushes and of manual runs that GitHub created in the 30 days before the read, also when the days to keep runs are fewer, and the store keeps them, and no branch of a run of another event", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				release := pipeline.Branch{Name: "release/1.2", NewestRunAt: fakeClockStart.Add(-2 * 24 * time.Hour)}
				hotfix := pipeline.Branch{Name: "hotfix", NewestRunAt: fakeClockStart.Add(-20 * 24 * time.Hour)}
				gitHub := gitHubWithBranches().
					answer(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "push", thirtyDaysBefore, 1), http.StatusOK, mustJSON(map[string]any{"total_count": 2, "workflow_runs": []map[string]any{
						{"id": 30500001, "event": "pull_request", "head_branch": "retry-refunds", "created_at": fakeClockStart.Add(-time.Hour)},
						{"id": 30500002, "event": "push", "head_branch": release.Name, "created_at": release.NewestRunAt},
					}})).
					answerRunsOfEventSince(paymentsOfOctoOrg, tokenOfOctoOrg, "workflow_dispatch", thirtyDaysBefore, hotfix)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 7)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0`)
				require.NotContains(t, log.String(), `msg="the backfill reads only`)
				opened := storeIn(t, dataFolder)
				branches, err := opened.OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, thirtyDaysBefore, 100)
				require.NoError(t, err)
				require.Equal(t, []pipeline.Branch{release, hotfix}, branches)
				requests := gitHub.requests()
				require.Equal(t, []string{
					strings.TrimSuffix(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "push", thirtyDaysBefore, 1), " Bearer "+tokenOfOctoOrg),
					strings.TrimSuffix(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "workflow_dispatch", thirtyDaysBefore, 1), " Bearer "+tokenOfOctoOrg),
				}, requests[len(requests)-2:])
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a 404 of the read of the branches gives no branch, and the backfill finishes with no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithBranches().
					answer(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "push", thirtyDaysBefore, 1), http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				require.NotContains(t, log.String(), `msg="the backfill reads only`)
				require.NotContains(t, log.String(), `msg="the backfill of a repository stopped`)
				branches, err := storeIn(t, dataFolder).OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, thirtyDaysBefore, 100)
				require.NoError(t, err)
				require.Empty(t, branches)
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("any other refusal of the read of the branches stops the backfill with a log line that names the repository and the cause, and the backfill starts again within an hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				release := pipeline.Branch{Name: "release/1.2", NewestRunAt: fakeClockStart.Add(-2 * 24 * time.Hour)}
				gitHub := gitHubWithBranches().
					answer(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "push", thirtyDaysBefore, 1), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
				hourLater := thirtyDaysBefore.Add(time.Hour)
				gitHub.
					answerRunsOfEventSince(paymentsOfOctoOrg, tokenOfOctoOrg, "push", hourLater, release).
					answerRunsOfEventSince(paymentsOfOctoOrg, tokenOfOctoOrg, "workflow_dispatch", hourLater)

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				branches, err := storeIn(t, dataFolder).OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, thirtyDaysBefore, 100)
				require.NoError(t, err)
				require.Equal(t, []pipeline.Branch{release}, branches)
			})
		})

		t.Run("in the local mode, the read of the branches stops at one half of the rate limit of the token, as the other reads of the backfill do", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
					answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, nil).
					answerWithHeader(deploymentsRequest(paymentsOfOctoOrg, tokenOfTheSession, ""), http.StatusOK, deploymentsJSON(), http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
					}).
					answerRunsOfEventSince(paymentsOfOctoOrg, tokenOfTheSession, "push", thirtyDaysBefore, pipeline.Branch{Name: "release/1.2", NewestRunAt: yesterday})
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=0 error="the token has no calls left above the 50% of its rate limit`)
				require.NotContains(t, gitHub.requests(), strings.TrimSuffix(runsOfEventRequest(paymentsOfOctoOrg, tokenOfTheSession, "push", thirtyDaysBefore, 1), " Bearer "+tokenOfTheSession))
				branches, err := storeIn(t, dataFolder).OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, thirtyDaysBefore, 100)
				require.NoError(t, err)
				require.Empty(t, branches)
			})
		})

		for _, atBound := range [][]string{{"push"}, {"push", "workflow_dispatch"}} {
			t.Run("when the list of "+strings.Join(atBound, " and the list of ")+" give the 1,000 runs that GitHub gives for a filtered list, the log warns once for the backfill, names the repository and those events, and the backfill keeps the branches of those runs and finishes", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := gitHubWithBranches().
						answerRunsOfEventSince(paymentsOfOctoOrg, tokenOfOctoOrg, "workflow_dispatch", thirtyDaysBefore)
					for _, event := range atBound {
						for page := 1; page <= 10; page++ {
							branch := "main"
							if page == 10 && event == "push" {
								branch = "release/1.2"
							}
							runs := make([]map[string]any, 100)
							for i := range runs {
								runs[i] = map[string]any{"id": 30700000 + page*100 + i, "event": event, "head_branch": branch, "created_at": yesterday.Add(-time.Duration(page) * time.Hour)}
							}
							next := http.Header{"Link": {fmt.Sprintf(`<https://api.github.com/repositories/718302541/actions/runs?event=%s&page=%d&per_page=100>; rel="next"`, event, page+1)}}
							gitHub.answerWithHeader(runsOfEventRequest(paymentsOfOctoOrg, tokenOfOctoOrg, event, thirtyDaysBefore, page), http.StatusOK, mustJSON(map[string]any{"total_count": 4210, "workflow_runs": runs}), next)
						}
					}
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
					require.Equal(t, 1, strings.Count(log.String(), `msg="the backfill reads only the 1,000 newest runs`))
					require.Contains(t, log.String(), `level=WARN msg="the backfill reads only the 1,000 newest runs of an event of a repository, so the branch selector can leave out a branch whose runs are all older than those runs" repository=octo-org/payments events=`+strings.Join(atBound, ",")+"\n")
					branches, err := storeIn(t, dataFolder).OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, thirtyDaysBefore, 100)
					require.NoError(t, err)
					require.Equal(t, []pipeline.Branch{
						{Name: "main", NewestRunAt: yesterday.Add(-time.Hour)},
						{Name: "release/1.2", NewestRunAt: yesterday.Add(-10 * time.Hour)},
					}, branches)
				})
			})
		}

		t.Run("a repository that leaves the store while the backfill reads its branches keeps no branch, and the log says that the backfill ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ledgerCommit := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(ledgerOfOctoOrg, tokenOfOctoOrg, "main").
					answerCommits(ledgerOfOctoOrg, tokenOfOctoOrg, "main", ledgerCommit).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA, ciRunAt(30433800, yesterday)).
					answerNoPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerRunsOfEventSince(ledgerOfOctoOrg, tokenOfOctoOrg, "push", thirtyDaysBefore, pipeline.Branch{Name: "release/2.0", NewestRunAt: yesterday}).
					answerRunsOfEventSince(ledgerOfOctoOrg, tokenOfOctoOrg, "workflow_dispatch", thirtyDaysBefore, pipeline.Branch{Name: "release/2.1", NewestRunAt: yesterday}).
					answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/repos/octo-org/ledger/actions/runs?created=", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a repository ended, because the repository left the store" repository=octo-org/ledger`)
				opened := storeIn(t, dataFolder)
				_, found, err := opened.DefaultBranch(context.Background(), ledgerOfOctoOrg.ID)
				require.NoError(t, err)
				require.False(t, found)
				branches, err := opened.OtherBranchesWithRunsSince(context.Background(), ledgerOfOctoOrg.ID, thirtyDaysBefore, 100)
				require.NoError(t, err)
				require.Empty(t, branches)
			})
		})

		t.Run("after the deployments, the backfill reads the deploy job of each deployment whose job the store does not hold, the run of the job and the workflow file at the head SHA of the run, the store keeps them, and the deployment gives the matrix values of its job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(live).answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(upToDate(live), "invoices")), deploymentsIn(t, opened, paymentsOfOctoOrg))
				path, file, found, err := opened.WorkflowFileOfRun(context.Background(), paymentsOfOctoOrg.ID, workersRun.Run.ID)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, workersPath, path)
				require.Equal(t, workersFile, file)
				requests := gitHub.requests()
				require.Equal(t, 1, requestCount(gitHub, jobOf(86210001)))
				require.Equal(t, 1, requestCount(gitHub, runOfWorkers))
				require.Equal(t, 1, requestCount(gitHub, fileOfWorkers))
				require.Less(t, slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments/deployments/1810/statuses?per_page=1"), slices.Index(requests, jobOf(86210001)))
			})
		})

		t.Run("a deployment whose job the store holds as a job of a run that the backfill kept, with its workflow file, costs no read of its deploy job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				withJobs := workersRun.Run
				withJobs.Jobs = []pipeline.Job{deployJobOf(86210001, "invoices").Job}
				gitHub := gitHubWithDeployJobs(live).answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, withJobs)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(upToDate(live), "invoices")), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Zero(t, requestCount(gitHub, jobOf(86210001)))
				require.Zero(t, requestCount(gitHub, runOfWorkers))
			})
		})

		t.Run("two deployments of one run read the run and its workflow file once, because the second takes the file that the deploy job of the first holds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				inProgress := toWorkers(1811, 86210002, "in_progress")
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(inProgress, live).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices")).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210002, "payouts"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(inProgress, "payouts"), withMatrixValues(upToDate(live), "invoices")), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 1, requestCount(gitHub, jobOf(86210001)))
				require.Equal(t, 1, requestCount(gitHub, jobOf(86210002)))
				require.Equal(t, 1, requestCount(gitHub, runOfWorkers))
				require.Equal(t, 1, requestCount(gitHub, fileOfWorkers))
				require.Equal(t, 1, rowsIn(t, dataFolder, "workflow_files"))
			})
		})

		t.Run("after a backfill, each matrix value whose live deployment is among the 10 newest deployments of its environment has its live deployment with its commits behind, also when a newer deployment of another matrix value has the status success", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				payoutsLive := toWorkers(1812, 86210002, "success")
				invoicesFailed := toWorkers(1811, 86210003, "failure")
				invoicesLive := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(payoutsLive, invoicesFailed, invoicesLive).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices")).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210002, "payouts")).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210003, "invoices"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=3`)
				require.Equal(t, withSubjectOfAddRetry(
					withMatrixValues(upToDate(payoutsLive), "payouts"),
					withMatrixValues(invoicesFailed, "invoices"),
					withMatrixValues(upToDate(invoicesLive), "invoices"),
				), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a deploy job of a run whose workflow file the store holds from the runs that the backfill kept costs only the read of the job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(live).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersRun.Run).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(upToDate(live), "invoices")), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 1, requestCount(gitHub, jobOf(86210001)))
				require.Zero(t, requestCount(gitHub, runOfWorkers))
				require.Equal(t, 1, requestCount(gitHub, fileOfWorkers))
			})
		})

		t.Run("a store that cannot read the workflow file of the run of a deploy job stops the backfill with a log line that names the run, and the deploy job stays to read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(live).answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/jobs/86210001", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `ALTER TABLE runs RENAME TO runs_aside`)

				close(held.release)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1 error="the server cannot read the workflow file of the run 30435001 of the repository 718302541`)
				execute(t, operator, `ALTER TABLE runs_aside RENAME TO runs`)
				toRead := live
				toRead.JobToRead = true
				require.Equal(t, withSubjectOfAddRetry(toRead), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		for _, notGiven := range []struct {
			name    string
			request string
		}{
			{name: "a run", request: runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun.Run.ID)},
			{name: "a workflow file", request: workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersPath)},
		} {
			t.Run("two deployments of "+notGiven.name+" that GitHub answers with 404 read the run and the workflow file once, keep their deploy jobs as read with no matrix values, and the backfill finishes", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					inProgress := toWorkers(1811, 86210002, "in_progress")
					live := toWorkers(1810, 86210001, "success")
					gitHub := gitHubWithDeployJobs(inProgress, live).
						answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices")).
						answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210002, "payouts")).
						answer(notGiven.request, http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=2`)
					require.Equal(t, withSubjectOfAddRetry(inProgress, upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
					require.Equal(t, 1, requestCount(gitHub, runOfWorkers))
					require.LessOrEqual(t, requestCount(gitHub, fileOfWorkers), 1)
				})
			})
		}

		t.Run("a deploy job that GitHub answers with 404 is kept as read with no name and no matrix values, costs no read of a run, and the backfill finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(live)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1`)
				require.Equal(t, withSubjectOfAddRetry(upToDate(live)), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 1, requestCount(gitHub, jobOf(86210001)))
				require.Zero(t, requestCount(gitHub, runOfWorkers))
			})
		})

		refusedDeployJobReads := []struct {
			read    string
			request string
		}{
			{read: "a deploy job", request: jobRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 86210001)},
			{read: "the run of a deploy job", request: runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun.Run.ID)},
			{read: "the workflow file of the run of a deploy job", request: workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersPath)},
		}
		for _, refused := range refusedDeployJobReads {
			t.Run("a refusal of "+refused.read+" stops the backfill, the deploy job stays to read, and the repository needs a backfill again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					live := toWorkers(1810, 86210001, "success")
					gitHub := gitHubWithDeployJobs(live).
						answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices")).
						answer(refused.request, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
					board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
					run(t, board)

					postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

					requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1 error="github.com answered 500: Server Error"`)
					require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
					toRead := live
					toRead.JobToRead = true
					require.Equal(t, withSubjectOfAddRetry(toRead), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				})
			})
		}

		t.Run("the backfill reads the deploy jobs of at most 500 deployments, 10 for each of the 50 environments that it reads, the newest first, and logs how many it left out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployments(nil)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				var queued []pipeline.Deployment
				for n := int64(0); n <= 500; n++ {
					deployed := toWorkers(1900+n, 86230000+n, "queued")
					deployed.Environment = fmt.Sprintf("workers-%d", n%6)
					queued = append(queued, deployed)
				}
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, queued))
				require.NoError(t, opened.MarkToBackfill(context.Background(), paymentsOfOctoOrg.ID))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `level=WARN msg="the board reads the deploy jobs of only some deployments of a repository: the newest first" repository=octo-org/payments read=500 left_out=1`)
				require.Equal(t, 1, strings.Count(log.String(), "the board reads the deploy jobs of only some deployments"))
				requests := strings.Join(gitHub.requests(), "\n")
				require.Equal(t, 500, strings.Count(requests, "/actions/jobs/"))
				require.NotContains(t, requests, jobOf(86230000))
				require.Contains(t, requests, jobOf(86230001))
				require.Contains(t, requests, jobOf(86230500))
			})
		})

		t.Run("after a backfill of 6 environments of 10 deployments each, whose deploy jobs the store does not hold, each environment has its row with its live deployment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				oldestEnvironmentFirst := []string{"dr", "dev", "production", "qa", "staging", "uat"}
				var newestFirst []pipeline.Deployment
				for n := int64(59); n >= 0; n-- {
					deployed := toWorkers(1800+n, 86240000+n, "success")
					deployed.Environment = oldestEnvironmentFirst[n/10]
					newestFirst = append(newestFirst, deployed)
				}
				gitHub := gitHubWithDeployments(oldestEnvironmentFirst, newestFirst...).
					answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, workersRun).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, workersPath, workersFile)
				for _, deployed := range newestFirst {
					gitHub.answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(deployed.JobID, "invoices"))
				}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=60`)
				var rows []string
				for _, environment := range pipeline.Environments(deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg)) {
					rows = append(rows, fmt.Sprintf("%s live %d", environment.NameWithMatrixValues(), environment.Live.ID))
				}
				require.Equal(t, []string{
					"dev · invoices live 1819",
					"dr · invoices live 1809",
					"production · invoices live 1829",
					"qa · invoices live 1839",
					"staging · invoices live 1849",
					"uat · invoices live 1859",
				}, rows)
			})
		})

		t.Run("a deployment that leaves the store while the backfill reads its deploy job keeps nothing, and the backfill finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployJobs(toWorkers(1810, 86210001, "success")).answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/jobs/86210001", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				execute(t, asOperator(t, dataFolder), `DELETE FROM deployments WHERE id = 1810`)

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, 0, rowsIn(t, dataFolder, "deployments"))
				require.Equal(t, 0, rowsIn(t, dataFolder, "workflow_files"))
			})
		})

		t.Run("a deployment that leaves the store while the backfill reads its deploy job leaves the workflow file of its run to a later deployment of the same run, which reads the run no more", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := toWorkers(1810, 86210001, "success")
				gitHub := gitHubWithDeployJobs(toWorkers(1811, 86210002, "in_progress"), live).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices")).
					answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210002, "payouts"))
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/jobs/86210002", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				execute(t, asOperator(t, dataFolder), `DELETE FROM deployments WHERE id = 1811`)

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments`)
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(upToDate(live), "invoices")), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, 1, requestCount(gitHub, runOfWorkers))
				require.Equal(t, 1, requestCount(gitHub, fileOfWorkers))
			})
		})

		t.Run("a store that refuses the keep of a deploy job stops the backfill with a log line that names the cause, and the repository needs a backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubWithDeployJobs(toWorkers(1810, 86210001, "success")).answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE UPDATE OF job_name ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses the deploy job'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=1 error="the server cannot keep the deploy job of the deployment 1810 of the repository 718302541`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("the backfill reads the deploy jobs before the live commits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				live := ofRelease(1806, "workers")
				live.JobID = 86210001
				gitHub := answerReleaseCommit(gitHubWithDeployJobs(live), ciRunAt(30434001, yesterday)).answerJob(paymentsOfOctoOrg, tokenOfOctoOrg, deployJobOf(86210001, "invoices"))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments`)
				requests := gitHub.requests()
				require.Contains(t, requests, commitOfRelease)
				require.Less(t, slices.Index(requests, jobOf(86210001)), slices.Index(requests, commitOfRelease))
				require.Equal(t, "invoices", deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg)[0].MatrixValues)
			})
		})

		t.Run("a repository that joins the store gets its backfill: the default branch, its last 50 commits, and the runs of each commit with their jobs, and the log names it with the number of commits and runs that it kept", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", logRetry, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciRunAt(30433700, yesterday.Add(time.Hour))).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, deployRunAt(30433650, yesterday), ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=2 runs=3`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{logRetry, addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433700, yesterday.Add(time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				require.Equal(t, []pipeline.Run{deployRunAt(30433650, yesterday), ciRunAt(30433642, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
			})
		})

		t.Run("the backfill keeps no run that GitHub created before the days to keep runs, and reads neither its jobs nor its workflow file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				now := time.Now().UTC().Truncate(time.Second)
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, now.Add(-29*24*time.Hour)), deployRunAt(30433600, now.Add(-31*24*time.Hour))).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 30)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, now.Add(-29*24*time.Hour))}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetry.SHA))
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/actions/runs/30433600/jobs?filter=latest&per_page=100")
				require.NotContains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref="+addRetry.SHA)
			})
		})

		t.Run("the backfill keeps the workflow file of each path of the runs of a commit, read at that commit, with the commit and its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ciAtLogRetry := github.WorkflowFile{BlobSHA: "0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}
				ciAtAddRetry := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
				deployAtAddRetry := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  production:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", logRetry, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciRunAt(30433700, yesterday.Add(time.Hour))).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, deployRunAt(30433650, yesterday), ciRunAt(30433642, yesterday)).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ".github/workflows/ci.yml", ciAtLogRetry).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ".github/workflows/ci.yml", ciAtAddRetry).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ".github/workflows/deploy.yml", deployAtAddRetry).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=2 runs=3`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtLogRetry}, workflowFilesIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtAddRetry, ".github/workflows/deploy.yml": deployAtAddRetry}, workflowFilesIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
			})
		})

		t.Run("two runs of a commit with the same path cost one read of the file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ciAtAddRetry := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday), ciRunAt(30433643, yesterday.Add(time.Hour))).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ".github/workflows/ci.yml", ciAtAddRetry).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2`)
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtAddRetry}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, 1, strings.Count(strings.Join(gitHub.requests(), "\n"), "contents/.github/workflows/ci.yml?ref="+addRetry.SHA))
			})
		})

		t.Run("a workflow file that GitHub does not give leaves its runs with no file, and the backfill goes on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				deployAtAddRetry := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  production:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, deployRunAt(30433650, yesterday), ciRunAt(30433642, yesterday)).
					answer("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref="+addRetry.SHA+" Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Not Found","status":"404"}`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ".github/workflows/deploy.yml", deployAtAddRetry).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, github.WorkflowFiles{".github/workflows/deploy.yml": deployAtAddRetry}, workflowFilesIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, []pipeline.Run{deployRunAt(30433650, yesterday), ciRunAt(30433642, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
			})
		})

		t.Run("a refusal of GitHub while the backfill reads a workflow file of a commit stops the backfill of that repository, and the commits and runs that it kept stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", logRetry, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciRunAt(30433700, yesterday)).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answer("GET https://api.github.com/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref="+addRetry.SHA+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{logRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433700, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("each request of a backfill ends after 30 seconds with no answer, counted from that request", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "octo-org/ledger/commits", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				time.Sleep(2 * time.Second)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				heldRequests := 0
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					if timeLeft < 29*time.Second {
						heldRequests++
						continue
					}
					require.LessOrEqual(t, timeLeft, 30*time.Second)
				}
				require.Equal(t, 1, heldRequests)
			})
		})

		t.Run("a backfill that stopped is not read again at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answer("GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=trunk Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				requests := len(gitHub.requests())

				require.Never(t, func() bool { return len(gitHub.requests()) > requests }, 2*time.Second, 50*time.Millisecond)
			})
		})

		t.Run("an empty repository, and a repository with no runs and no pull request, finish their backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger commits=0 runs=0 open_pull_requests=0`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0`)
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a repository whose backfill finished is not read again, also after a restart", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				firstLog := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(invoicesOfOctoOrg, tokenOfOctoOrg)
				first := backfillingBoard(t, dataFolder, gitHub.httpClient(), firstLog, 90)
				stopFirst := runUntilStopped(t, first)
				postRecorded(t, first, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, firstLog, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				postRecorded(t, first, "delivery-2", "installation_repositories", "installation_repositories_added.json")
				requireLogged(t, firstLog, `msg="the backfill of a repository finished" repository=octo-org/invoices commits=0 runs=0`)
				stopFirst()
				require.NoError(t, first.Close())
				requestsBefore := len(gitHub.requests())
				restartLog := &runningLog{}
				restarted := backfillingBoard(t, dataFolder, gitHub.httpClient(), restartLog, 90)
				run(t, restarted)

				postRecorded(t, restarted, "delivery-3", "installation_repositories", "installation_repositories_removed.json")

				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, paymentsOfOctoOrg})
				require.Never(t, func() bool { return len(gitHub.requests()) > requestsBefore }, 500*time.Millisecond, 20*time.Millisecond)
				require.NotContains(t, restartLog.String(), "backfill")
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a refusal of GitHub stops the backfill of that repository, the log names the repository and the cause, and a start reads the repository again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				firstLog := &runningLog{}
				refusing := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answer("GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=trunk Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				first := backfillingBoard(t, dataFolder, refusing.httpClient(), firstLog, 90)
				stopFirst := runUntilStopped(t, first)
				postRecorded(t, first, "delivery-1", "installation", "installation_created.json")
				requireLogged(t, firstLog, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				requireLogged(t, firstLog, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				stopFirst()
				require.NoError(t, first.Close())
				answering := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				restartLog := &runningLog{}

				run(t, backfillingBoard(t, dataFolder, answering.httpClient(), restartLog, 90))

				requireLogged(t, restartLog, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				require.NotContains(t, restartLog.String(), "octo-org/ledger")
			})
		})

		t.Run("a rate limit stops the backfill of that repository, the log tells when the limit resets, and the commits and runs that the backfill kept stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", logRetry, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciRunAt(30433700, yesterday)).
					answerWithHeader("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+addRetry.SHA+"&per_page=100 Bearer "+tokenOfOctoOrg, http.StatusForbidden,
						`{"message":"API rate limit exceeded for installation ID 52817394.","status":"403"}`,
						http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}}).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=1`)
				require.Contains(t, log.String(), "rate limit of GitHub, which resets at "+time.Unix(1795588200, 0).Local().Format("15:04:05 MST"))
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{logRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433700, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("the server reads one repository at a time, with one request at a time, and works deliveries during a backfill", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", logRetry, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciRunAt(30433700, yesterday)).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(invoicesOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "actions/runs?head_sha=" + logRetry.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				requests := len(gitHub.requests())

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_added.json")

				requireRepositories(t, dataFolder, []github.Repository{invoicesOfOctoOrg, ledgerOfOctoOrg, paymentsOfOctoOrg})
				require.Never(t, func() bool { return len(gitHub.requests()) > requests }, 300*time.Millisecond, 10*time.Millisecond)
				close(held.release)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=2 runs=2`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/invoices`)
			})
		})

		t.Run("a keep of the poll waits for a write of the backfill to end before it writes, so a write of the backfill that waits on the store for longer than the store waits does not make the keep fail too", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerRateLimit(tokenOfOctoOrg, 5000, 5000, time.Now().Add(time.Hour)).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, refundRetryHead.SHA).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
					answer(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusConflict, `{"message":"Git Repository is empty.","status":"409"}`).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead.SHA)
				backfillRead := &holdingGitHub{gitHub: gitHub, held: "actions/runs?head_sha=" + refundRetryHead.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				pollRead := &holdingGitHub{gitHub: backfillRead, held: "pulls?direction=desc&per_page=100&sort=updated&state=open", arrived: make(chan struct{}), release: make(chan struct{})}
				board := pollingBoard(t, dataFolder, &http.Client{Transport: pollRead}, log)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, backfillRead.arrived)
				within(t, pollRead.arrived)
				holdWriteLock(t, dataFolder, 6*time.Second)
				close(backfillRead.release)
				synctest.Wait()

				close(pollRead.release)
				time.Sleep(7 * time.Second)
				synctest.Wait()

				require.Contains(t, log.String(), `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Equal(t, []pipeline.PullRequest{receipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.NotContains(t, log.String(), "the poll cannot use the store")
			})
		})

		t.Run("a repository that leaves the store and joins it again during its backfill gets a new backfill of all its commits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ledgerOfRefunds := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds"}
				ledgerOfFees := pipeline.Commit{SHA: "8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c", Subject: "Add the ledger of fees"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(ledgerOfOctoOrg, tokenOfOctoOrg, "main").
					answerCommits(ledgerOfOctoOrg, tokenOfOctoOrg, "main", ledgerOfRefunds, ledgerOfFees).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerOfRefunds.SHA, ciRunAt(30433800, yesterday)).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerOfFees.SHA, ciRunAt(30433790, yesterday)).
					answerNoPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "actions/runs?head_sha=" + ledgerOfFees.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				ledgerJoins := `{"action":"added","installation":{"id":52817394,"account":{"login":"octo-org"}},"repository_selection":"selected","repositories_added":[{"id":718302588,"name":"ledger","full_name":"octo-org/ledger"}],"repositories_removed":[]}`
				requireAccepted(t, postDelivery(board, "delivery-3", "installation_repositories", ledgerJoins, signedWith(webhookSecretOfTheApp, ledgerJoins)))
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

				close(held.release)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/ledger commits=2 runs=2 open_pull_requests=0 deployments=0 error="the store holds 1 of the 2 commits that the backfill of the repository 718302588 kept, because the repository left the store during the backfill"`)
				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/ledger commits=2 runs=2`)
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				require.ElementsMatch(t, []pipeline.Commit{ledgerOfRefunds, ledgerOfFees}, commitsIn(t, storeIn(t, dataFolder), ledgerOfOctoOrg))
			})
		})

		t.Run("a repository that leaves the store during its backfill keeps no commits or runs in the store", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ledgerCommit := pipeline.Commit{SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Subject: "Add the ledger of refunds"}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(ledgerOfOctoOrg, tokenOfOctoOrg, "main").
					answerCommits(ledgerOfOctoOrg, tokenOfOctoOrg, "main", ledgerCommit).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA, ciRunAt(30433800, yesterday)).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				gitHub.arrived = make(chan struct{})
				gitHub.release = make(chan struct{})
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, gitHub.arrived)

				postRecorded(t, board, "delivery-2", "installation_repositories", "installation_repositories_removed.json")

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				releaseEveryRequest(t, gitHub)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1`)
				requireLogged(t, log, `level=INFO msg="the backfill of a repository ended, because the repository left the store" repository=octo-org/ledger`)
				require.NotContains(t, log.String(), `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/ledger`)
				opened := storeIn(t, dataFolder)
				require.Empty(t, commitsIn(t, opened, ledgerOfOctoOrg))
				require.Empty(t, runsIn(t, opened, ledgerOfOctoOrg, ledgerCommit.SHA))
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a private key of the App that does not parse stops each backfill, and the log says so without the key", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/ledger commits=0 runs=0 open_pull_requests=0 deployments=0 error="the private key of the App 1042117 does not parse`)
				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="the private key of the App 1042117 does not parse`)
				require.NotContains(t, log.String(), "private key of the test App")
			})
		})

		t.Run("a refusal of the read of the default branch stops the backfill before any read of the commits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answer("GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				require.False(t, slices.ContainsFunc(gitHub.requests(), func(request string) bool { return strings.Contains(request, "octo-org/payments/commits") }))
			})
		})

		t.Run("a store that refuses a commit stops the backfill, and the repository needs a backfill again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse_runs BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`)
				run(t, board)

				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="the server cannot keep the commit 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b of the repository 718302541`)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a stop of the server waits for the backfill to end", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := &contextIgnoringGitHub{arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, io.Discard, 90)
				ctx, stop := context.WithCancel(context.Background())
				returned := make(chan error, 1)
				go func() { returned <- board.Serve(ctx, newMemoryListener()) }()
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)

				stop()

				require.Never(t, func() bool { return len(returned) > 0 }, 300*time.Millisecond, 10*time.Millisecond)
				close(held.release)
				require.NoError(t, within(t, returned))
			})
		})

		t.Run("a store that cannot read the repositories after a refusal of GitHub writes the warning of a stopped backfill, and not that the repository left", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerDefaultBranch(ledgerOfOctoOrg, tokenOfOctoOrg, "main").
					answer("GET https://api.github.com/repos/octo-org/ledger/commits?per_page=50&sha=main Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/repos/octo-org/ledger/commits?", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				run(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, held.arrived)
				execute(t, asOperator(t, dataFolder), `ALTER TABLE repositories RENAME TO repositories_aside`)

				close(held.release)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/ledger commits=0 runs=0 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				require.NotContains(t, log.String(), "left the store")
			})
		})

		t.Run("a stop of the server during a backfill ends the backfill with no warning in the log", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().answerInstallationToken(52817394, tokenOfOctoOrg)
				gitHub.arrived = make(chan struct{})
				gitHub.release = make(chan struct{})
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				stop := runUntilStopped(t, board)
				postRecorded(t, board, "delivery-1", "installation", "installation_created.json")
				within(t, gitHub.arrived)

				stop()

				require.NotContains(t, log.String(), "backfill")
				require.Equal(t, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg}, repositoriesToBackfillIn(t, dataFolder))
			})
		})

		t.Run("a store that cannot read the repositories to backfill writes an error to the log", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `ALTER TABLE backfills RENAME TO backfills_aside`)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the server cannot read the repositories to backfill, and tries again within an hour"`)
			})
		})

		t.Run("before the setup ends, the server reads no repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: "delivery-1", Event: "installation", Payload: []byte(`{}`)}, time.Now()))
				require.NoError(t, opened.MarkWorkedWith(context.Background(), "delivery-1", github.InstallationChange{InstallationID: 52817394, Account: "octo-org", Added: []github.Repository{paymentsOfOctoOrg}}))
				gitHub := newFakeGitHub()
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub.httpClient()})
				require.NoError(t, err)

				run(t, board)

				require.Never(t, func() bool { return len(gitHub.requests()) > 0 }, 300*time.Millisecond, 10*time.Millisecond)
				require.NotContains(t, log.String(), "backfill")
			})
		})

		t.Run("in the local mode, the backfill reads each repository of the local mode at start with the token of the gh session, and the page of a repository shows its commits, their runs and jobs, and its open pull requests", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerOpenPullRequests(paymentsOfOctoOrg, tokenOfTheSession, refundRetry).
					answerCommit(paymentsOfOctoOrg, tokenOfTheSession, refundRetryHead).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, refundRetryHead.SHA, deployRunAt(30433910, yesterday.Add(2*time.Hour))).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfTheSession, paymentRetry).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfTheSession)
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg, ledgerOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=2 open_pull_requests=1`)
				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/ledger commits=0 runs=0 open_pull_requests=0`)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, []pipeline.Run{deployRunAt(30433910, yesterday.Add(2*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, refundRetryHead.SHA))
				require.Equal(t, []pipeline.PullRequest{refundRetry, paymentRetry}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
				require.Empty(t, repositoriesToBackfillIn(t, dataFolder))
				page := get(board, atLoopback+"/repositories/octo-org/payments").Body.String()
				require.Contains(t, page, addRetry.Subject)
				require.Contains(t, page, refundRetry.Title)
			})
		})

		t.Run("in the local mode, a backfill that GitHub refuses stops with the log line of a stopped backfill, and starts again within an hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answer("GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=trunk Bearer "+tokenOfTheSession, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="github.com answered 500: Server Error"`)
				gitHub.
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA, ciRunAt(30433642, yesterday)).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession)

				time.Sleep(time.Hour)
				synctest.Wait()

				require.Contains(t, log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=1 open_pull_requests=0`)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("in the local mode, after a new login of gh, the next pass of the poll reads with the new token, and the backfill that a refused read stopped runs again at once, with no restart", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const loggedOut = "gho_4Wd8LkPq2Zx7RtYc9VbN3mHs5JfGa1EoU6iT"
				dataFolder := t.TempDir()
				login := &ghLogin{token: loggedOut}
				gitHub := refusingGitHub(gitHubOfLocalPayments(), loggedOut)
				log := &runningLog{}
				board := localBoardOfLogin(t, dataFolder, gitHub, login, log)
				run(t, board)
				time.Sleep(time.Minute)
				synctest.Wait()
				require.Contains(t, log.String(), `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.NotContains(t, log.String(), "the backfill of a repository finished")

				login.as(tokenOfTheSession)
				time.Sleep(time.Minute)
				synctest.Wait()

				require.Contains(t, log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments commits=1`)
				require.Contains(t, gitHub.requests(), newestCommitRequest(paymentsOfOctoOrg, tokenOfTheSession))
			})
		})

		t.Run("in the local mode, each request of the backfill goes to the API of the host of the Config through the HTTP client of the Config, and ends after 30 seconds with no answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub()
				log := &runningLog{}
				board := localBackfillingBoard(t, t.TempDir(), gitHub, "ghe.example.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="the repository octo-org/payments on ghe.example.com does not exist, or the token cannot read it"`)
				requests := gitHub.requests()
				readOfTheBackfill := slices.Index(requests, "GET https://ghe.example.com/api/v3/repos/octo-org/payments")
				require.NotEqual(t, -1, readOfTheBackfill, requests)
				require.Equal(t, 30*time.Second, gitHub.timesLeftOfRequests()[readOfTheBackfill])
				for _, request := range requests {
					require.True(t, strings.HasPrefix(request, "GET https://ghe.example.com/api/v3/"), request)
				}
			})
		})

		t.Run("in the local mode, an answer that leaves half of the rate limit of the token stops every read of the board until the reset: the backfill stops with its log line, which names the time of the reset, and starts again within an hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				atHalf := http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)}}
				gitHub := newFakeGitHub().
					answerWithHeader("GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfTheSession, http.StatusOK, mustJSON(map[string]any{"id": paymentsOfOctoOrg.ID, "full_name": "octo-org/payments", "default_branch": "trunk"}), atHalf).
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession)
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at `+reset.Local().Format("15:04:05 MST")+`"`)
				requestsAtTheStop := len(gitHub.requests())

				time.Sleep(time.Until(reset) - time.Second)
				synctest.Wait()
				require.Len(t, gitHub.requests(), requestsAtTheStop)
				time.Sleep(31 * time.Minute)
				synctest.Wait()

				require.Contains(t, log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0`)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("in the local mode, a backfill that the half of the rate limit stops among the deploy jobs keeps the deploy jobs that it read, and the backfill after the reset reads only the others and finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				atHalf := http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)}}
				newest := toWorkers(1813, 86250013, "success")
				atTheHalf := toWorkers(1812, 86250012, "success")
				oldest := toWorkers(1811, 86250011, "success")
				gitHub := newFakeGitHub().
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
					answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, []string{"workers"}, newest, atTheHalf, oldest).
					answerJob(paymentsOfOctoOrg, tokenOfTheSession, deployJobOf(newest.JobID, "invoices")).
					answerWithHeader(jobRequest(paymentsOfOctoOrg, tokenOfTheSession, atTheHalf.JobID), http.StatusOK, mustJSON(jobJSON(workersRun.Run.ID, 1, deployJobOf(atTheHalf.JobID, "invoices").Job)), atHalf).
					answerJob(paymentsOfOctoOrg, tokenOfTheSession, deployJobOf(oldest.JobID, "invoices")).
					answerRun(paymentsOfOctoOrg, tokenOfTheSession, workersRun).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA, workersPath, workersFile).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfTheSession, addRetry.SHA, "trunk", "identical", 0)
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=3 error="the token has no calls left above the 50% of its rate limit`)
				toRead := oldest
				toRead.JobToRead = true
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(newest, "invoices"), withMatrixValues(atTheHalf, "invoices"), toRead), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))

				time.Sleep(time.Until(reset) + 31*time.Minute)
				synctest.Wait()

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0 deployments=3`)
				require.Equal(t, 1, requestCount(gitHub, strings.TrimSuffix(jobRequest(paymentsOfOctoOrg, tokenOfTheSession, newest.JobID), " Bearer "+tokenOfTheSession)))
				require.Equal(t, 1, requestCount(gitHub, strings.TrimSuffix(jobRequest(paymentsOfOctoOrg, tokenOfTheSession, atTheHalf.JobID), " Bearer "+tokenOfTheSession)))
				require.Equal(t, 1, requestCount(gitHub, strings.TrimSuffix(jobRequest(paymentsOfOctoOrg, tokenOfTheSession, oldest.JobID), " Bearer "+tokenOfTheSession)))
				require.Equal(t, withSubjectOfAddRetry(withMatrixValues(upToDate(newest), "invoices"), withMatrixValues(atTheHalf, "invoices"), withMatrixValues(oldest, "invoices")), deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("in the local mode, a host of the Config that is not a host name stops the backfill of each repository, the log names the host, and GitHub gets no request", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub()
				log := &runningLog{}
				board := localBackfillingBoard(t, t.TempDir(), gitHub, "ghe example.com", log, paymentsOfOctoOrg)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments commits=0 runs=0 open_pull_requests=0 deployments=0 error="make a client for the REST API of ghe example.com`)
				require.Empty(t, gitHub.requests())
			})
		})
	})

	t.Run("backfill of a branch", func(t *testing.T) {
		const paymentsUpdates = "/repositories/octo-org/payments/updates"
		yesterday := fakeClockStart.Add(-24 * time.Hour)
		addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
		releaseFix := pipeline.Commit{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix the refund of release 1.2"}
		releaseCut := pipeline.Commit{SHA: "9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d", Subject: "Cut release 1.2"}
		release := pipeline.Branch{Name: "release/1.2", NewestRunAt: yesterday}
		newestOfRelease := strings.TrimSuffix(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), " Bearer "+tokenOfOctoOrg)
		gitHubOfTheRelease := func() *fakeGitHub {
			return gitHubOfPayments().
				answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, releaseFix.SHA).
				answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, releaseFix, releaseCut).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ciRunAt(30600002, yesterday)).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCut.SHA, ciRunAt(30600001, yesterday.Add(-time.Hour)), deployRunAt(30600003, yesterday.Add(-time.Hour)))
		}
		backfilledRepositories := func(t *testing.T, dataFolder string, repositories ...github.Repository) {
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, repositories...)
			for _, repository := range repositories {
				require.NoError(t, opened.MarkBackfilled(context.Background(), repository.ID, nil))
			}
		}
		waitingBranch := func(t *testing.T, dataFolder string, repository github.Repository, branch pipeline.Branch) {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepBranches(context.Background(), repository.ID, []pipeline.Branch{branch}))
			require.NoError(t, opened.MarkBranchToBackfill(context.Background(), repository.ID, branch.Name))
		}

		t.Run("a branch that waits gets its backfill at start: the newest commit of the branch by its name as a branch, its last 50 commits from that SHA, and the runs of each commit with their jobs and workflow files, kept as the commits of the branch, and the log names the branch with the commits and runs that it kept", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ciAtFix := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
				gitHub := gitHubOfTheRelease().answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ".github/workflows/ci.yml", ciAtFix)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=3`+"\n")
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{releaseFix, releaseCut}, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Equal(t, []pipeline.Run{ciRunAt(30600002, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, releaseFix.SHA))
				require.Equal(t, []pipeline.Run{ciRunAt(30600001, yesterday.Add(-time.Hour)), deployRunAt(30600003, yesterday.Add(-time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, releaseCut.SHA))
				require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtFix}, workflowFilesIn(t, opened, paymentsOfOctoOrg, releaseFix.SHA))
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Empty(t, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []string{newestOfRelease, "GET https://api.github.com/repos/octo-org/payments/commits?per_page=50&sha=" + releaseFix.SHA}, requestsOf(gitHub, "/commits"))
			})
		})

		t.Run("a commit that the store holds, such as the commit of the default branch from which the branch started, costs no read of its runs, joins the commits of the branch with the runs that the store holds, and the log counts none of those runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, releaseFix.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, releaseFix, addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ciRunAt(30600002, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{ciRunAt(30433642, yesterday.Add(-2*time.Hour))}, nil))
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=1`+"\n")
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{releaseFix, addRetry}, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, yesterday.Add(-2*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Empty(t, requestsOf(gitHub, "head_sha="+addRetry.SHA))
			})
		})

		t.Run("the backfill of a branch keeps no run that GitHub created before the days to keep runs, and reads neither its jobs nor its workflow file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				now := time.Now().UTC().Truncate(time.Second)
				gitHub := gitHubOfPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, releaseFix.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, releaseFix).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ciRunAt(30600002, now.Add(-29*24*time.Hour)), deployRunAt(30600003, now.Add(-31*24*time.Hour)))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 30)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=1 runs=1`+"\n")
				require.Equal(t, []pipeline.Run{ciRunAt(30600002, now.Add(-29*24*time.Hour))}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, releaseFix.SHA))
				require.Empty(t, requestsOf(gitHub, "/actions/runs/30600003/jobs"))
				require.Empty(t, requestsOf(gitHub, "/contents/.github/workflows/deploy.yml"))
			})
		})

		t.Run("a name of which GitHub holds no branch, such as a tag whose push started a run, keeps no commit, the branch is backfilled, the log tells it, and the open pages of the repository get an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				tag := pipeline.Branch{Name: "v1.2.0", NewestRunAt: yesterday}
				gitHub := gitHubOfPayments().
					answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, tag.Name), http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: heads/v1.2.0","status":"422"}`)
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/heads/", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, tag)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				within(t, held.arrived)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				releasedAt := time.Now()

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a branch found no branch with its name on GitHub, and keeps no commit" repository=octo-org/payments branch=v1.2.0`+"\n")
				requireUpdateWithin(t, stream, releasedAt, time.Second)
				opened := storeIn(t, dataFolder)
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, tag.Name))
				require.Empty(t, branchCommitsIn(t, opened, paymentsOfOctoOrg, tag.Name))
				require.Empty(t, requestsOf(gitHub, "/commits?"))
			})
		})

		t.Run("the open pages of the repository get an update when the backfill of a branch finishes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfTheRelease(), held: "head_sha=" + releaseCut.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				within(t, held.arrived)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				releasedAt := time.Now()

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=3`+"\n")
				requireUpdateWithin(t, stream, releasedAt, time.Second)
			})
		})

		t.Run("a refusal of GitHub stops the backfill of the branch with no update, the commits that it kept stay, the branch waits again, the log names the repository, the branch, what it kept and the cause, and a pass an hour later reads the branch again from its newest commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().
					answer("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+releaseCut.SHA+"&per_page=100 Bearer "+tokenOfOctoOrg, http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`)
				held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + releaseCut.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				run(t, board)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				within(t, held.arrived)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				releasedAt := time.Now()
				close(held.release)
				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=1 runs=1 error="github.com answered 403: Resource not accessible by integration"`+"\n")
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, releasedAt))
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{releaseFix}, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, paymentsOfOctoOrg, release.Name))
				gitHub.answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, releaseCut.SHA, ciRunAt(30600001, yesterday.Add(-time.Hour)))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=1`+"\n")
				require.Equal(t, 2, requestCount(gitHub, newestOfRelease))
				require.Equal(t, []pipeline.Commit{releaseFix, releaseCut}, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Equal(t, store.HeldBranch{Backfilled: true}, branchIn(t, opened, paymentsOfOctoOrg, release.Name))
			})
		})

		t.Run("each branch that waits is backfilled, one at a time, the oldest mark first", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				hotfix := pipeline.Branch{Name: "hotfix", NewestRunAt: yesterday}
				hotfixFix := pipeline.Commit{SHA: "0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e", Subject: "Fix the timeout of the refund client"}
				gitHub := gitHubOfTheRelease().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, hotfix.Name, hotfixFix.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, hotfixFix.SHA, hotfixFix).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, hotfixFix.SHA)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, hotfix)
				time.Sleep(time.Second)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=hotfix commits=1 runs=0`+"\n")
				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=3`+"\n")
				requests := gitHub.requests()
				require.Less(t, slices.Index(requests, strings.TrimSuffix(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, hotfix.Name), " Bearer "+tokenOfOctoOrg)), slices.Index(requests, newestOfRelease))
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Commit{hotfixFix}, branchCommitsIn(t, opened, paymentsOfOctoOrg, hotfix.Name))
				require.Equal(t, []pipeline.Commit{releaseFix, releaseCut}, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
			})
		})

		t.Run("a refusal of a workflow file stops the backfill of the branch, and the branch waits again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().
					answer(workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ".github/workflows/ci.yml"), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="github.com answered 500: Server Error"`+"\n")
				opened := storeIn(t, dataFolder)
				require.Empty(t, branchCommitsIn(t, opened, paymentsOfOctoOrg, release.Name))
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, opened, paymentsOfOctoOrg, release.Name))
			})
		})

		t.Run("a store that refuses a commit that it holds as a commit of the branch stops the backfill of the branch with a log line that names the cause, and reads no runs of that commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, addRetry.SHA).
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA, addRetry)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				require.NoError(t, storeIn(t, dataFolder).KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, nil, nil))
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the commit of the branch'); END`)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="the server cannot keep the commit `+addRetry.SHA+` of the branch release/1.2 of the repository 718302541`)
				require.Empty(t, requestsOf(gitHub, "head_sha="))
			})
		})

		t.Run("a private key of the App that does not parse stops the backfill of the branch, and the log says so without the key", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="the private key of the App 1042117 does not parse`)
				require.NotContains(t, log.String(), "private key of the test App")
			})
		})

		t.Run("a stop of the server during the backfill of a branch ends it with no line in the log, and the branch waits again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease()
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/heads/", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				stop := runUntilStopped(t, board)
				within(t, held.arrived)

				stop()

				require.NotContains(t, log.String(), "the backfill of a branch")
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, release.Name))
			})
		})

		for _, keptAgain := range []bool{true, false} {
			t.Run(fmt.Sprintf("a repository that leaves the store and joins it again during the backfill of a branch ends that backfill, because the store lost what it kept, and the log says that the repository left the store, also when the store keeps the branch again: %t", keptAgain), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					ledgerRelease := pipeline.Branch{Name: "release/2.0", NewestRunAt: yesterday}
					gitHub := newFakeGitHub().
						answerInstallationToken(52817394, tokenOfOctoOrg).
						answerNewestCommitOfBranch(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRelease.Name, releaseFix.SHA).
						answerCommits(ledgerOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, releaseFix, releaseCut).
						answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ciRunAt(30600002, yesterday)).
						answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, releaseCut.SHA, ciRunAt(30600001, yesterday.Add(-time.Hour)))
					held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + releaseCut.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
					board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
					backfilledRepositories(t, dataFolder, ledgerOfOctoOrg, paymentsOfOctoOrg)
					waitingBranch(t, dataFolder, ledgerOfOctoOrg, ledgerRelease)
					run(t, board)
					within(t, held.arrived)
					postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_removed.json")
					requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
					ledgerJoins := `{"action":"added","installation":{"id":52817394,"account":{"login":"octo-org"}},"repository_selection":"selected","repositories_added":[{"id":718302588,"name":"ledger","full_name":"octo-org/ledger"}],"repositories_removed":[]}`
					requireAccepted(t, postDelivery(board, "delivery-2", "installation_repositories", ledgerJoins, signedWith(webhookSecretOfTheApp, ledgerJoins)))
					requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
					if keptAgain {
						require.NoError(t, storeIn(t, dataFolder).KeepBranches(context.Background(), ledgerOfOctoOrg.ID, []pipeline.Branch{ledgerRelease}))
					}

					close(held.release)

					requireLogged(t, log, `level=INFO msg="the backfill of a branch ended, because the repository left the store" repository=octo-org/ledger branch=release/2.0`+"\n")
					require.NotContains(t, log.String(), `msg="the backfill of a branch stopped`)
				})
			})
		}

		t.Run("a branch whose backfill stopped is read again only at the next pass, also when the pass backfills more repositories after the stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(invoicesOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				installRepositories(t, storeIn(t, dataFolder), invoicesOfOctoOrg, ledgerOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="github.com answered 500: Server Error"`+"\n")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				synctest.Wait()
				require.Equal(t, 1, requestCount(gitHub, newestOfRelease))
				time.Sleep(time.Hour)
				synctest.Wait()
				require.Equal(t, 2, requestCount(gitHub, newestOfRelease))
			})
		})

		t.Run("a branch that a viewer selects during the backfill of a repository is backfilled before the backfill of the next repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/repos/octo-org/ledger/commits?", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), ledgerOfOctoOrg, paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				requests := gitHub.requests()
				readOfTheBranch := slices.Index(requests, newestOfRelease)
				require.Greater(t, readOfTheBranch, slices.Index(requests, "GET https://api.github.com/repos/octo-org/ledger/commits?per_page=50&sha=main"))
				require.Less(t, readOfTheBranch, slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments"))
				require.Less(t, strings.Index(log.String(), `msg="the backfill of a branch finished"`), strings.Index(log.String(), `msg="the backfill of a repository finished" repository=octo-org/payments`))
			})
		})

		t.Run("a branch that a viewer selects during the backfill of the last repository is backfilled at the end of that pass, with no wait for the next pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/repos/octo-org/payments/commits?", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2`)
				require.Less(t, time.Since(fakeClockStart), time.Hour)
			})
		})

		t.Run("the backfill of a branch first reads the rate limit of the token, and with one half of the limit or less left the branch waits for the next pass and the backfill reads nothing of it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				gitHub := gitHubOfTheRelease().answerRateLimit(tokenOfOctoOrg, 5000, 2500, reset)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at `+reset.Local().Format("15:04:05 MST")+`"`+"\n")
				require.Empty(t, requestsOf(gitHub, "/commits"))
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, release.Name))
			})
		})

		t.Run("with more than one half of the rate limit of the token left, the backfill reads the branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answerRateLimit(tokenOfOctoOrg, 5000, 2501, time.Now().Add(30*time.Minute))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=2 runs=3`+"\n")
			})
		})

		t.Run("a refusal of the read of the rate limit stops the backfill of the branch before any read of the branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease().answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="github.com answered 500: Server Error"`+"\n")
				require.Empty(t, requestsOf(gitHub, "/commits"))
			})
		})

		t.Run("each read of the backfill of a branch ends after 30 seconds with no answer, counted from that read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfTheRelease()
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/heads/", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				run(t, board)
				within(t, held.arrived)
				time.Sleep(2 * time.Second)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2`)
				heldRequests := 0
				for _, timeLeft := range gitHub.timesLeftOfRequests() {
					if timeLeft < 29*time.Second {
						heldRequests++
						continue
					}
					require.LessOrEqual(t, timeLeft, 30*time.Second)
				}
				require.Equal(t, 1, heldRequests)
			})
		})

		t.Run("a repository that leaves the store during the backfill of a branch keeps nothing of it, and the log says that the backfill of the branch ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ledgerRelease := pipeline.Branch{Name: "release/2.0", NewestRunAt: yesterday}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answerNewestCommitOfBranch(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRelease.Name, releaseFix.SHA).
					answerCommits(ledgerOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, releaseFix).
					answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, releaseFix.SHA, ciRunAt(30600002, yesterday))
				held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + releaseFix.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, ledgerOfOctoOrg, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, ledgerOfOctoOrg, ledgerRelease)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_removed.json")
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a branch ended, because the repository left the store" repository=octo-org/ledger branch=release/2.0`+"\n")
				require.NotContains(t, log.String(), `msg="the backfill of a branch stopped`)
				require.Equal(t, 0, rowsIn(t, dataFolder, "commits"))
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
			})
		})

		t.Run("a repository that leaves the store and joins it again while the backfill reads a name of which GitHub holds no branch ends that backfill, because the store no longer holds the branch, and the log says that the repository left the store", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				ledgerTag := pipeline.Branch{Name: "v2.0.0", NewestRunAt: yesterday}
				gitHub := newFakeGitHub().
					answerInstallationToken(52817394, tokenOfOctoOrg).
					answer(newestCommitOfBranchRequest(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerTag.Name), http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: heads/v2.0.0","status":"422"}`)
				held := &holdingGitHub{gitHub: gitHub, held: "/commits/heads/", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				backfilledRepositories(t, dataFolder, ledgerOfOctoOrg, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, ledgerOfOctoOrg, ledgerTag)
				run(t, board)
				within(t, held.arrived)
				postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_removed.json")
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				ledgerJoins := `{"action":"added","installation":{"id":52817394,"account":{"login":"octo-org"}},"repository_selection":"selected","repositories_added":[{"id":718302588,"name":"ledger","full_name":"octo-org/ledger"}],"repositories_removed":[]}`
				requireAccepted(t, postDelivery(board, "delivery-2", "installation_repositories", ledgerJoins, signedWith(webhookSecretOfTheApp, ledgerJoins)))
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a branch ended, because the repository left the store" repository=octo-org/ledger branch=v2.0.0`+"\n")
				require.NotContains(t, log.String(), `msg="the backfill of a branch found no branch`)
				require.NotContains(t, log.String(), `msg="the backfill of a branch stopped`)
			})
		})

		t.Run("a store that refuses a commit of the branch stops the backfill of the branch with a log line that names the cause, and the branch waits again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHubOfTheRelease().httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the commit of the branch'); END`)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="the server cannot keep the commit `+releaseFix.SHA+` of the branch release/1.2 of the repository 718302541`)
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, release.Name))
			})
		})

		t.Run("a store that cannot read the branches to backfill writes an error to the log", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `ALTER TABLE branch_commits RENAME TO branch_commits_aside; ALTER TABLE branches RENAME TO branches_aside`)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the server cannot read the branches to backfill, and tries again within an hour"`)
			})
		})

		t.Run("in the local mode, the reads of the backfill of a branch stop at one half of the rate limit of the token, as the other reads of the backfill do", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				gitHub := newFakeGitHub().
					answerWithHeader(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfTheSession, release.Name), http.StatusOK, releaseFix.SHA, http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
					}).
					answerCommits(paymentsOfOctoOrg, tokenOfTheSession, releaseFix.SHA, releaseFix)
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg)
				require.NoError(t, storeIn(t, dataFolder).MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, nil))
				waitingBranch(t, dataFolder, paymentsOfOctoOrg, release)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2 commits=0 runs=0 error="the token has no calls left above the 50% of its rate limit`)
				require.Empty(t, requestsOf(gitHub, "/commits?"))
				require.Equal(t, store.HeldBranch{ToBackfill: true}, branchIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, release.Name))
			})
		})
	})

	t.Run("backfill of an opened commit", func(t *testing.T) {
		const repositoryPath = "/repositories/octo-org/payments"
		const readsRunsNote = "The board reads the runs of this commit from GitHub, and shows them when the read ends."
		roundRefunds := pipeline.Commit{SHA: "0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b", Subject: "Round each refund to the cent"}
		logRefunds := pipeline.Commit{SHA: "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c", Subject: "Log each refund"}
		yesterday := fakeClockStart.Add(-24 * time.Hour)
		keepOpenedCommit := func(t *testing.T, dataFolder string, repository github.Repository, commit pipeline.Commit) {
			kept, err := storeIn(t, dataFolder).KeepOpenedCommit(context.Background(), repository.ID, commit)
			require.NoError(t, err)
			require.True(t, kept)
		}
		backfilledRepositories := func(t *testing.T, dataFolder string, repositories ...github.Repository) {
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, repositories...)
			for _, repository := range repositories {
				require.NoError(t, opened.MarkBackfilled(context.Background(), repository.ID, nil))
			}
		}
		modes := []struct {
			name   string
			token  string
			gitHub func() *fakeGitHub
			board  func(t *testing.T, dataFolder string, gitHub http.RoundTripper, log io.Writer) boardOfMode
		}{
			{
				name:   "with a GitHub App",
				token:  tokenOfOctoOrg,
				gitHub: gitHubOfPayments,
				board: func(t *testing.T, dataFolder string, gitHub http.RoundTripper, log io.Writer) boardOfMode {
					board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, log, 90)
					holdCommit(t, dataFolder)
					return boardOfMode{board: board, viewer: signIn(t, board, "a1b2c3")}
				},
			},
			{
				name:   "in the local mode",
				token:  tokenOfTheSession,
				gitHub: gitHubOfLocalPayments,
				board: func(t *testing.T, dataFolder string, gitHub http.RoundTripper, log io.Writer) boardOfMode {
					return boardOfMode{board: localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: tokenOfTheSession}, log)}
				},
			},
		}

		for _, mode := range modes {
			t.Run(mode.name+", a find of a commit that the store does not hold keeps it as an opened commit that waits for its backfill, and the page of the commit answers 200 with the note that the board reads its runs from GitHub", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := mode.gitHub().answerCommitOfRef(paymentsOfOctoOrg, mode.token, "v1.1.0", roundRefunds)
					board := mode.board(t, dataFolder, gitHub, io.Discard)

					found := board.get(repositoryPath + "?commit=v1.1.0")
					page := board.get(repositoryPath + "/commits/" + roundRefunds.SHA)

					require.Equal(t, http.StatusSeeOther, found.Code)
					require.Equal(t, http.StatusOK, page.Code)
					require.Equal(t, roundRefunds.SHA+" "+roundRefunds.Subject+" "+readsRunsNote, textOf(partOf(t, page.Body.String(), "commit-header")))
					require.Equal(t, store.HeldCommit{Commit: roundRefunds, ToBackfill: true}, heldCommitIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA))
				})
			})

			t.Run(mode.name+", an opened commit that waits gets its backfill at start: the runs of the commit that GitHub created in the days to keep runs, the jobs of each run and the workflow file of each path at the commit, which the store keeps, and the log names the repository, the SHA and the count of runs", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					ciAtRoundRefunds := github.WorkflowFile{BlobSHA: "6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
					gitHub := mode.gitHub().
						answerRuns(paymentsOfOctoOrg, mode.token, roundRefunds.SHA, ciRunAt(30600002, yesterday), deployRunAt(30600003, yesterday)).
						answerWorkflowFile(paymentsOfOctoOrg, mode.token, roundRefunds.SHA, ".github/workflows/ci.yml", ciAtRoundRefunds)
					board := mode.board(t, dataFolder, gitHub, log)
					keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

					run(t, board.board)

					requireLogged(t, log, `level=INFO msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=2`+"\n")
					opened := storeIn(t, dataFolder)
					require.Equal(t, []pipeline.Run{ciRunAt(30600002, yesterday), deployRunAt(30600003, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA))
					require.Equal(t, github.WorkflowFiles{".github/workflows/ci.yml": ciAtRoundRefunds}, workflowFilesIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA))
					require.Equal(t, store.HeldCommit{Commit: roundRefunds}, heldCommitIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA))
				})
			})
		}

		t.Run("a keep of the found commit that the store refuses shows a message in place of the data of the page, which answers 500, and the log names the repository, the SHA and the cause", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answerCommitOfRef(paymentsOfOctoOrg, tokenOfOctoOrg, "v1.1.0", roundRefunds)
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, log, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE INSERT ON opened_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the keep'); END`)

				page := getAs(board, repositoryPath+"?commit=v1.1.0", viewer)

				require.Equal(t, http.StatusInternalServerError, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot keep this commit in its store.")
				requireLogged(t, log, `level=ERROR msg="the board cannot keep an opened commit" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="the server cannot keep the opened commit `+roundRefunds.SHA+` of the repository 718302541: constraint failed: the store refuses the keep`)
			})
		})

		t.Run("the open pages of the repository get an update when the backfill of an opened commit finishes, and the next page of the commit shows its header with its stats, its graph and its timeline, and no note", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfPayments().answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday)), held: "head_sha=" + roundRefunds.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, repositoryPath+"/updates", viewer)
				defer stream.close(t)
				within(t, held.arrived)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				releasedAt := time.Now()

				close(held.release)

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
				requireUpdateWithin(t, stream, releasedAt, time.Second)
				page := getAs(board, repositoryPath+"/commits/"+roundRefunds.SHA, viewer).Body.String()
				header := textOf(partOf(t, page, "commit-header"))
				require.Contains(t, header, "1 Run 1 Job")
				require.NotContains(t, header, readsRunsNote)
				require.Contains(t, textOf(partOf(t, page, "graph")), "CI")
				require.Contains(t, textOf(partOf(t, page, "timeline")), "CI")
			})
		})

		t.Run("a find of a commit that the store does not hold starts the backfill of the opened commit at once, with no wait for the next pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answerCommitOfRef(paymentsOfOctoOrg, tokenOfOctoOrg, "v1.1.0", roundRefunds).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				synctest.Wait()

				found := getAs(board, repositoryPath+"?commit=v1.1.0", viewer)

				require.Equal(t, http.StatusSeeOther, found.Code)
				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
				require.Less(t, time.Since(fakeClockStart), time.Hour)
			})
		})

		t.Run("a find of a commit that the store holds starts no backfill, so the backfill of an opened commit that stopped starts again only within its hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				runsOfRoundRefunds := "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=" + roundRefunds.SHA + "&per_page=100"
				gitHub := gitHubOfPayments().answer(runsOfRoundRefunds+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				requireLogged(t, log, `msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA)
				synctest.Wait()

				found := getAs(board, repositoryPath+"?commit="+addRetryToPayments.SHA, viewer)

				require.Equal(t, http.StatusSeeOther, found.Code)
				synctest.Wait()
				require.Equal(t, 1, requestCount(gitHub, runsOfRoundRefunds))
			})
		})

		t.Run("the backfill of an opened commit keeps no run that GitHub created before the days to keep runs, and reads neither its jobs nor its workflow file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				now := time.Now().UTC().Truncate(time.Second)
				gitHub := gitHubOfPayments().
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, now.Add(-29*24*time.Hour)), deployRunAt(30600003, now.Add(-31*24*time.Hour)))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 30)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
				require.Equal(t, []pipeline.Run{ciRunAt(30600002, now.Add(-29*24*time.Hour))}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA))
				require.Empty(t, requestsOf(gitHub, "/actions/runs/30600003/jobs"))
				require.Empty(t, requestsOf(gitHub, "/contents/.github/workflows/deploy.yml"))
			})
		})

		t.Run("the backfill of an opened commit first reads the rate limit of the token, and with one half of the limit or less left it reads nothing of the commit, the log says so, the commit keeps waiting, and the backfill starts again within an hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				reset := time.Now().Add(30 * time.Minute)
				gitHub := gitHubOfPayments().
					answerRateLimit(tokenOfOctoOrg, 5000, 2500, reset).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at `+reset.Local().Format("15:04:05 MST")+`"`+"\n")
				require.Empty(t, requestsOf(gitHub, "head_sha="))
				require.True(t, heldCommitIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA).ToBackfill)
				gitHub.answerRateLimit(tokenOfOctoOrg, 5000, 5000, reset.Add(time.Hour))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
			})
		})

		t.Run("a GitHub Enterprise Server that answers the read of the rate limit with 404 lets the backfill of an opened commit read on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Rate limiting is not enabled.","status":"404"}`).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				run(t, board)

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
			})
		})

		t.Run("a read that GitHub refuses stops the backfill of that opened commit with a log line that names the repository, the SHA and the cause, the commit keeps waiting, the other opened commits go on, and a pass an hour later reads the commit again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answer("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+roundRefunds.SHA+"&per_page=100 Bearer "+tokenOfOctoOrg, http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRefunds.SHA, ciRunAt(30600004, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				time.Sleep(time.Second)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, logRefunds)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="github.com answered 403: Resource not accessible by integration"`+"\n")
				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+logRefunds.SHA+` runs=1`+"\n")
				require.True(t, heldCommitIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA).ToBackfill)
				gitHub.answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))

				time.Sleep(time.Hour)
				synctest.Wait()

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
				require.Equal(t, []pipeline.Run{ciRunAt(30600002, yesterday)}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA))
			})
		})

		t.Run("a run that the store holds at a newer state than the read of the backfill keeps its newer state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				completed := deployRunAt(30600003, yesterday)
				completed.Status, completed.Conclusion, completed.EndedAt = "completed", "success", yesterday.Add(20*time.Minute)
				completed.Jobs[1].Status, completed.Jobs[1].Conclusion, completed.Jobs[1].EndedAt = "completed", "success", yesterday.Add(19*time.Minute)
				gitHub := gitHubOfPayments().answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, deployRunAt(30600003, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, roundRefunds.SHA, completed, nil))

				run(t, board)

				requireLogged(t, log, `msg="the backfill of an opened commit finished" repository=octo-org/payments sha=`+roundRefunds.SHA+` runs=1`+"\n")
				require.Equal(t, []pipeline.Run{completed}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA))
			})
		})

		for _, read := range []struct {
			name   string
			answer func(gitHub *fakeGitHub) *fakeGitHub
		}{
			{name: "GitHub gives the runs that the read asked for", answer: func(gitHub *fakeGitHub) *fakeGitHub {
				return gitHub.answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
			}},
			{name: "GitHub refuses the read, because the App lost the repository", answer: func(gitHub *fakeGitHub) *fakeGitHub {
				return gitHub.answer("GET https://api.github.com/repos/octo-org/ledger/actions/runs?head_sha="+roundRefunds.SHA+"&per_page=100 Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
			}},
		} {
			t.Run("an opened commit whose repository leaves the store during its backfill keeps nothing, and the log says that its backfill ended, also when "+read.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					gitHub := read.answer(newFakeGitHub().answerInstallationToken(52817394, tokenOfOctoOrg))
					held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + roundRefunds.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
					board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
					backfilledRepositories(t, dataFolder, ledgerOfOctoOrg, paymentsOfOctoOrg)
					keepOpenedCommit(t, dataFolder, ledgerOfOctoOrg, roundRefunds)
					run(t, board)
					within(t, held.arrived)
					postRecorded(t, board, "delivery-1", "installation_repositories", "installation_repositories_removed.json")
					requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})

					close(held.release)

					requireLogged(t, log, `level=INFO msg="the backfill of an opened commit ended, because the opened commit left the store" repository=octo-org/ledger sha=`+roundRefunds.SHA+"\n")
					require.NotContains(t, log.String(), `msg="the backfill of an opened commit stopped`)
					require.Equal(t, 0, rowsIn(t, dataFolder, "commits"))
					require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
				})
			})
		}

		t.Run("a refusal of a workflow file stops the backfill of the opened commit, keeps no run, and the commit keeps waiting", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday)).
					answer(workflowFileRequest(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ".github/workflows/ci.yml"), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="github.com answered 500: Server Error"`+"\n")
				opened := storeIn(t, dataFolder)
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA))
				require.True(t, heldCommitIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA).ToBackfill)
			})
		})

		t.Run("a stop of the server during the backfill of an opened commit ends it with no line in the log, and the commit keeps waiting", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + roundRefunds.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				stop := runUntilStopped(t, board)
				within(t, held.arrived)

				stop()

				require.NotContains(t, log.String(), "the backfill of an opened commit")
				require.True(t, heldCommitIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, roundRefunds.SHA).ToBackfill)
			})
		})

		t.Run("a private key of the App that does not parse stops the backfill of the opened commit, and the log says so without the key", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), log)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="the private key of the App 1042117 does not parse`)
				require.NotContains(t, log.String(), "private key of the test App")
			})
		})

		t.Run("an opened commit that a keep of 100 newer opened commits removes during its backfill keeps nothing, and the log says that its backfill ended", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				held := &holdingGitHub{gitHub: gitHub, held: "head_sha=" + roundRefunds.SHA, arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				run(t, board)
				within(t, held.arrived)
				for n := 1; n <= 100; n++ {
					keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, pipeline.Commit{SHA: fmt.Sprintf("%040d", n), Subject: fmt.Sprintf("Change %d of the refunds", n)})
				}

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of an opened commit ended, because the opened commit left the store" repository=octo-org/payments sha=`+roundRefunds.SHA+"\n")
				require.NotContains(t, log.String(), `msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA)
				_, found, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, roundRefunds.SHA)
				require.NoError(t, err)
				require.False(t, found)
				require.Equal(t, 0, rowsIn(t, dataFolder, "runs"))
			})
		})

		t.Run("an opened commit whose backfill stopped is read again only at the next pass, also when the pass backfills more repositories after the stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				runsOfRoundRefunds := "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=" + roundRefunds.SHA + "&per_page=100"
				gitHub := gitHubOfPayments().
					answer(runsOfRoundRefunds+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(invoicesOfOctoOrg, tokenOfOctoOrg)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				backfilledRepositories(t, dataFolder, paymentsOfOctoOrg)
				installRepositories(t, storeIn(t, dataFolder), invoicesOfOctoOrg, ledgerOfOctoOrg)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="github.com answered 500: Server Error"`+"\n")
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)
				synctest.Wait()
				require.Equal(t, 1, requestCount(gitHub, runsOfRoundRefunds))
				time.Sleep(time.Hour)
				synctest.Wait()
				require.Equal(t, 2, requestCount(gitHub, runsOfRoundRefunds))
			})
		})

		t.Run("an opened commit that a viewer opens during the backfill of a repository is backfilled before the backfill of the next repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday)).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerEmptyRepository(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/repos/octo-org/ledger/commits?", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				installRepositories(t, storeIn(t, dataFolder), ledgerOfOctoOrg, paymentsOfOctoOrg)
				run(t, board)
				within(t, held.arrived)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)

				close(held.release)

				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/payments`)
				requests := gitHub.requests()
				readOfTheCommit := slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha="+roundRefunds.SHA+"&per_page=100")
				require.Greater(t, readOfTheCommit, slices.Index(requests, "GET https://api.github.com/repos/octo-org/ledger/commits?per_page=50&sha=main"))
				require.Less(t, readOfTheCommit, slices.Index(requests, "GET https://api.github.com/repos/octo-org/payments"))
			})
		})

		t.Run("a store that refuses the end of the backfill of an opened commit stops that backfill with a log line that names the cause, keeps no run, and the commit keeps waiting", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments().answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds.SHA, ciRunAt(30600002, yesterday))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				keepOpenedCommit(t, dataFolder, paymentsOfOctoOrg, roundRefunds)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE UPDATE ON opened_commits BEGIN SELECT RAISE(ABORT, 'the store refuses the end of the backfill'); END`)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the backfill of an opened commit stopped, and starts again within an hour" repository=octo-org/payments sha=`+roundRefunds.SHA+` error="the server cannot keep the runs of the opened commit `+roundRefunds.SHA+` of the repository 718302541`)
				opened := storeIn(t, dataFolder)
				require.Empty(t, runsIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA))
				require.True(t, heldCommitIn(t, opened, paymentsOfOctoOrg, roundRefunds.SHA).ToBackfill)
			})
		})

		t.Run("a store that cannot read the opened commits to backfill writes an error to the log", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `ALTER TABLE opened_commits RENAME TO opened_commits_aside`)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the server cannot read the opened commits to backfill, and tries again within an hour"`)
			})
		})
	})
}

const tokenOfOctoOrg = "ghs_16C7e42F292c6912E7710c838347Ae178B4a"

var privateKeyOfTheApp = sync.OnceValue(func() string {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
})

func backfillingBoard(t *testing.T, dataFolder string, gitHub *http.Client, log io.Writer, keepRunsDays int) *server.Server {
	writeCredentials(t, dataFolder, credentialsWithAKeyThatParses(t), 0o600)
	board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: keepRunsDays, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub})
	require.NoError(t, err)
	return board
}

func pollingBoard(t *testing.T, dataFolder string, gitHub *http.Client, log io.Writer) *server.Server {
	writeCredentials(t, dataFolder, credentialsWithAKeyThatParses(t), 0o600)
	board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub, Poll: true})
	require.NoError(t, err)
	return board
}

const tokenOfTheSession = "gho_7Kq2mZr9TxWb4LcN8vYdE3pHs6JaUf1GtR5o"

func localBackfillingBoard(t *testing.T, dataFolder string, gitHub http.RoundTripper, host string, log io.Writer, repositories ...github.Repository) *server.Server {
	withSession := localConfig(dataFolder, "127.0.0.1:8080")
	withSession.HTTPClient = &http.Client{Transport: gitHub}
	withSession.Host = host
	withSession.Log = slog.New(slog.NewTextHandler(log, nil))
	withSession.Repositories = repositories
	board, err := newBoard(t, withSession)
	require.NoError(t, err)
	return board
}

func credentialsWithAKeyThatParses(t *testing.T) string {
	var credentials map[string]any
	require.NoError(t, json.Unmarshal([]byte(wholeCredentials), &credentials))
	credentials["private_key"] = privateKeyOfTheApp()
	return mustJSON(credentials)
}

func ciRunAt(id int64, createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           id,
		RunName:      "Build the payment client",
		WorkflowName: "CI",
		WorkflowPath: ".github/workflows/ci.yml",
		Event:        "push",
		HeadBranch:   "main",
		Actor:        "mona",
		Status:       "completed",
		Conclusion:   "success",
		Attempt:      1,
		URL:          fmt.Sprintf("https://github.com/octo-org/payments/actions/runs/%d", id),
		CreatedAt:    createdAt,
		StartedAt:    createdAt.Add(2 * time.Second),
		EndedAt:      createdAt.Add(6 * time.Minute),
		Jobs: []pipeline.Job{
			{ID: id*10 + 1, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: createdAt.Add(3 * time.Second), StartedAt: createdAt.Add(5 * time.Second), EndedAt: createdAt.Add(5 * time.Minute)},
		},
	}
}

func deployRunAt(id int64, createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           id,
		RunName:      "Deploy the payment client",
		WorkflowName: "Deploy",
		WorkflowPath: ".github/workflows/deploy.yml",
		Event:        "push",
		HeadBranch:   "main",
		Actor:        "octocat",
		Status:       "in_progress",
		Attempt:      2,
		URL:          fmt.Sprintf("https://github.com/octo-org/payments/actions/runs/%d", id),
		CreatedAt:    createdAt,
		StartedAt:    createdAt.Add(10 * time.Minute),
		Jobs: []pipeline.Job{
			{ID: id*10 + 1, Name: "gate", Status: "completed", Conclusion: "success", CreatedAt: createdAt.Add(10*time.Minute + 30*time.Second), StartedAt: createdAt.Add(11 * time.Minute), EndedAt: createdAt.Add(12 * time.Minute)},
			{ID: id*10 + 2, Name: "production", Status: "in_progress", CreatedAt: createdAt.Add(12*time.Minute + 10*time.Second), StartedAt: createdAt.Add(13 * time.Minute)},
		},
	}
}

type holdingGitHub struct {
	gitHub  http.RoundTripper
	held    string
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *holdingGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	hold := false
	if strings.Contains(r.URL.String(), h.held) {
		h.once.Do(func() { hold = true })
	}
	if hold {
		close(h.arrived)
		select {
		case <-h.release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return h.gitHub.RoundTrip(r)
}

type contextIgnoringGitHub struct {
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *contextIgnoringGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/app/hook/") {
		return nil, errors.New("the test holds no request for the tries")
	}
	h.once.Do(func() {
		close(h.arrived)
		<-h.release
	})
	return nil, errors.New("the test held this request")
}

func releaseEveryRequest(t *testing.T, gitHub *fakeGitHub) {
	close(gitHub.release)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-gitHub.arrived:
			case <-done:
				return
			}
		}
	}()
	t.Cleanup(func() { close(done) })
}

func requireLogged(t *testing.T, log *runningLog, line string) {
	assert.Eventually(t, func() bool { return strings.Contains(log.String(), line) }, 5*time.Second, 10*time.Millisecond)
	require.Contains(t, log.String(), line)
}

func commitsIn(t *testing.T, opened *store.Store, repository github.Repository) []pipeline.Commit {
	commits, err := opened.Commits(context.Background(), repository.ID, math.MaxInt)
	require.NoError(t, err)
	return commits
}

func runsIn(t *testing.T, opened *store.Store, repository github.Repository, sha string) []pipeline.Run {
	runs, err := opened.Runs(context.Background(), repository.ID, sha)
	require.NoError(t, err)
	return runs
}

func workflowFilesIn(t *testing.T, opened *store.Store, repository github.Repository, sha string) github.WorkflowFiles {
	files, err := opened.WorkflowFiles(context.Background(), repository.ID, sha)
	require.NoError(t, err)
	return files
}

func pullRequestsIn(t *testing.T, opened *store.Store, repository github.Repository) []pipeline.PullRequest {
	pullRequests, err := opened.PullRequests(context.Background(), repository.ID)
	require.NoError(t, err)
	return pullRequests
}

func deploymentsIn(t *testing.T, opened *store.Store, repository github.Repository) []pipeline.Deployment {
	deployments, err := opened.Deployments(context.Background(), repository.ID)
	require.NoError(t, err)
	return deployments
}

func branchCommitsIn(t *testing.T, opened *store.Store, repository github.Repository, branch string) []pipeline.Commit {
	commits, err := opened.BranchCommits(context.Background(), repository.ID, branch, math.MaxInt)
	require.NoError(t, err)
	return commits
}

func heldCommitIn(t *testing.T, opened *store.Store, repository github.Repository, sha string) store.HeldCommit {
	held, found, err := opened.Commit(context.Background(), repository.ID, sha)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func branchIn(t *testing.T, opened *store.Store, repository github.Repository, name string) store.HeldBranch {
	held, found, err := opened.Branch(context.Background(), repository.ID, name)
	require.NoError(t, err)
	require.True(t, found)
	return held
}

func repositoriesToBackfillIn(t *testing.T, dataFolder string) []github.Repository {
	repositories, err := storeIn(t, dataFolder).RepositoriesToBackfill(context.Background())
	require.NoError(t, err)
	return repositories
}
