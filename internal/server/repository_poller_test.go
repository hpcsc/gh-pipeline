//go:build unit

package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestRepositoryPoller(t *testing.T) {
	createdAt := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	ci := ciRunAt(30433642, createdAt)
	deploy := deployRunAt(30433650, createdAt)
	deployWorkflow := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  gate:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./gate\n  production:\n    needs: gate\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
	ofRetry := func(run pipeline.Run) github.RunOfCommit {
		return github.RunOfCommit{HeadSHA: addRetryToPayments.SHA, Run: run}
	}
	keepRun := func(t *testing.T, dataFolder string, run pipeline.Run) {
		require.NoError(t, storeIn(t, dataFolder).KeepRun(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA, run, nil))
	}
	newestRunsOfPayments := "GET https://api.github.com/repos/octo-org/payments/actions/runs?per_page=100"
	runOfPayments := func(runID int64) string {
		return "GET https://api.github.com/repos/octo-org/payments/actions/runs/" + strconv.FormatInt(runID, 10)
	}
	jobsOfPayments := func(runID int64) string {
		return runOfPayments(runID) + "/jobs?filter=latest&per_page=100"
	}
	paymentsUpdates := "/repositories/octo-org/payments/updates"

	t.Run("newest runs", func(t *testing.T) {
		t.Run("in the poll mode, after the setup, the first pass at start keeps each of the newest runs of a commit that the store holds at its newer state, with the jobs of a run that the store holds as not completed, and the jobs and the workflow file of a run that the store did not hold", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci), ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, deploy.WorkflowPath, deployWorkflow)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, notCompleted(ci))

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{ci, deploy})
			require.Equal(t, github.WorkflowFiles{deploy.WorkflowPath: deployWorkflow}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
		})

		t.Run("a run of a commit that the store does not hold, and a run that GitHub created before the days to keep runs, change nothing, and the pass reads nothing of them", func(t *testing.T) {
			dataFolder := t.TempDir()
			ofAnotherCommit := github.RunOfCommit{HeadSHA: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", Run: notCompleted(ciRunAt(30433700, createdAt))}
			old := ofRetry(notCompleted(ciRunAt(30433710, time.Now().Add(-91*24*time.Hour))))
			gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofAnotherCommit, old)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

			run(t, board)

			require.Eventually(t, func() bool { return len(requestsOf(gitHub, newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
			require.Never(t, func() bool { return rowsIn(t, dataFolder, "runs") > 0 }, 500*time.Millisecond, 10*time.Millisecond)
			require.Empty(t, requestsOf(gitHub, "/jobs"))
			require.Empty(t, requestsOf(gitHub, "/contents/"))
		})

		t.Run("a refused read of the jobs of a new run keeps the run as listed, marks the repository to backfill, and the log names the repository and the cause", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
			log := &runningLog{}
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{withoutJobs(deploy)})
			requireLogged(t, log, `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again with no ETag in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"`)
			requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
		})
	})

	t.Run("runs not completed", func(t *testing.T) {
		t.Run("a run that the store holds as not completed and that the newest runs leave out is read alone, with its jobs, and the store keeps its end and the end of each job", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ci"`, ofRetry(ci)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, notCompleted(ci))

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{ci})
		})

		t.Run("each run not completed among the newest runs gets the jobs of its last attempt, with no read of the run alone, and the store keeps each job at the newer state", func(t *testing.T) {
			dataFolder := t.TempDir()
			endedCI := notCompleted(ci)
			endedCI.Jobs = []pipeline.Job{completed(endedCI.Jobs[0])}
			endedDeploy := deploy
			endedDeploy.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(notCompleted(ci)), ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, endedCI, `W/"jobs-of-ci"`).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, endedDeploy, `W/"jobs-of-deploy"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, notCompleted(ci))
			keepRun(t, dataFolder, deploy)

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{endedCI, endedDeploy})
			require.NotContains(t, gitHub.requests(), runOfPayments(ci.ID))
			require.NotContains(t, gitHub.requests(), runOfPayments(deploy.ID))
		})

		t.Run("a run with more than 100 jobs gets the jobs of every page, and the store keeps each of them", func(t *testing.T) {
			dataFolder := t.TempDir()
			withTwoPages := deploy
			withTwoPages.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
			pageOf := func(job pipeline.Job) string {
				return mustJSON(map[string]any{"total_count": 101, "jobs": []any{jobJSON(deploy.ID, deploy.Attempt, job)}})
			}
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerWithHeader(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), http.StatusOK, pageOf(withTwoPages.Jobs[0]), http.Header{
					"Etag": {`W/"first-page"`},
					"Link": {`<https://api.github.com/repositories/718302541/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next"`},
				}).
				answer(strings.Replace(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), "filter=latest&", "filter=latest&page=2&", 1), http.StatusOK, pageOf(withTwoPages.Jobs[1]))
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, notCompleted(deploy))

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{withTwoPages})
		})

		t.Run("a run not completed that GitHub no longer gives is read no more in the pass, the log tells it, and the pass reads the other runs not completed", func(t *testing.T) {
			dataFolder := t.TempDir()
			endedDeploy := deploy
			endedDeploy.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
				answer(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), http.StatusNotFound, `{"message":"Not Found"}`).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-deploy"`, ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, endedDeploy, `W/"jobs-of-deploy"`)
			log := &runningLog{}
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
			keepRun(t, dataFolder, notCompleted(ci))
			keepRun(t, dataFolder, deploy)

			run(t, board)

			requireLogged(t, log, `level=INFO msg="GitHub no longer gives a run that the store holds as not completed, and the poll reads it no more" repository=octo-org/payments run=30433642`)
			requireRuns(t, dataFolder, []pipeline.Run{notCompleted(ci), endedDeploy})
			require.Empty(t, gitHub.ifNoneMatchOf(jobsOfPayments(ci.ID)))
			require.NotContains(t, log.String(), "the poll cannot read a repository")
		})
	})

	t.Run("answers before", func(t *testing.T) {
		t.Run("a pass that keeps a change of a repository sends an update to its open pages", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, notCompleted(ci))
			stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
			defer stream.close(t)
			waitOneSecondAfterTheFirstUpdate(t, stream)
			startedAt := time.Now()

			run(t, board)

			requireUpdateWithin(t, stream, startedAt, 2*time.Second)
			requireRuns(t, dataFolder, []pipeline.Run{ci})
		})

		t.Run("the first pass after a start asks with no ETag, so on a store that a board with webhooks kept before a stop it keeps each change that GitHub made in the meantime to the newest runs and to each run not completed, and every row stays", func(t *testing.T) {
			dataFolder := t.TempDir()
			logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(time.Minute), Parents: []string{addRetryToPayments.SHA}}
			ciOfLogRetry := ciRunAt(30433700, createdAt)
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ci"`, ofRetry(ci)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, logRetry, []pipeline.Run{ciOfLogRetry}, nil))
			keepRun(t, dataFolder, notCompleted(ci))
			startedDeploy := deploy
			startedDeploy.Jobs = deploy.Jobs[:1]
			keepRun(t, dataFolder, startedDeploy)

			run(t, board)

			requireRuns(t, dataFolder, []pipeline.Run{ci, deploy})
			require.Equal(t, []pipeline.Run{ciOfLogRetry}, runsIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
			require.Equal(t, []pipeline.Commit{logRetry, addRetryToPayments}, commitsIn(t, opened, paymentsOfOctoOrg))
			require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
			require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(runOfPayments(ci.ID)))
			require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(jobsOfPayments(ci.ID)))
		})

		t.Run("the next pass starts 15 seconds after the first ends and asks each read with the ETag of the answer before, and when GitHub answers 304 to each read it changes nothing and sends no update; a run that GitHub no longer gives is not read again", func(t *testing.T) {
			t.Parallel()
			dataFolder := t.TempDir()
			gone := notCompleted(ciRunAt(30433677, createdAt))
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-1"`).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ci"`, ofRetry(notCompleted(ci))).
				answerNotChanged(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), `W/"run-of-ci"`).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, notCompleted(ci), `W/"jobs-of-ci"`).
				answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), `W/"jobs-of-ci"`).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
				answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), `W/"jobs-of-deploy"`).
				answer(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, gone.ID), http.StatusNotFound, `{"message":"Not Found"}`)
			log := &runningLog{}
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
			keepRun(t, dataFolder, notCompleted(ci))
			keepRun(t, dataFolder, notCompleted(deploy))
			keepRun(t, dataFolder, gone)
			stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
			defer stream.close(t)
			waitOneSecondAfterTheFirstUpdate(t, stream)
			startedAt := time.Now()
			run(t, board)
			requireUpdateWithin(t, stream, startedAt, 2*time.Second)
			time.Sleep(1500 * time.Millisecond)
			afterTheFirstPass := time.Now()

			require.Never(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 2 }, 13500*time.Millisecond, 50*time.Millisecond)
			require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 2 }, 7*time.Second, 50*time.Millisecond)
			time.Sleep(1500 * time.Millisecond)

			require.Equal(t, []string{"", `W/"newest-1"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
			require.Equal(t, []string{"", `W/"run-of-ci"`}, gitHub.ifNoneMatchOf(runOfPayments(ci.ID)))
			require.Equal(t, []string{"", `W/"jobs-of-ci"`}, gitHub.ifNoneMatchOf(jobsOfPayments(ci.ID)))
			require.Equal(t, []string{"", `W/"jobs-of-deploy"`}, gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID)))
			require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(runOfPayments(gone.ID)))
			require.Empty(t, updatesAfter(stream, afterTheFirstPass))
			require.NotContains(t, log.String(), "the poll cannot")
			requireRuns(t, dataFolder, []pipeline.Run{notCompleted(ci), deploy, gone})
		})

		t.Run("a run that leaves the newest runs between two passes is read alone in the next pass", func(t *testing.T) {
			t.Parallel()
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerWithHeader(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg)+` If-None-Match W/"newest-1"`, http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, http.Header{"Etag": {`W/"newest-2"`}}).
				answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-deploy"`, ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
				answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), `W/"jobs-of-deploy"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, deploy)

			run(t, board)

			require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
			require.Equal(t, []string{"", `W/"newest-1"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
			require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(runOfPayments(deploy.ID)))
		})

		t.Run("a refused read is logged once while the reads of the repository fail, and the next pass reads the repository with no ETag", func(t *testing.T) {
			t.Parallel()
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-1"`).
				answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
			log := &runningLog{}
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
			keepRun(t, dataFolder, deploy)

			run(t, board)

			require.Eventually(t, func() bool { return len(requestsOf(gitHub, jobsOfPayments(deploy.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
			time.Sleep(500 * time.Millisecond)
			require.Equal(t, 1, strings.Count(log.String(), `msg="the poll cannot read a repository from GitHub`))
			require.Equal(t, []string{"", ""}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
		})
	})

	t.Run("refusals", func(t *testing.T) {
		ledgerCommit := pipeline.Commit{SHA: "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", Subject: "Keep the ledger in cents"}
		ledgerRun := notCompleted(ciRunAt(30433900, createdAt))
		ledgerRun.URL = "https://github.com/octo-org/ledger/actions/runs/30433900"
		ofLedger := func(run pipeline.Run) github.RunOfCommit {
			return github.RunOfCommit{HeadSHA: ledgerCommit.SHA, Run: run}
		}
		holdLedger := func(t *testing.T, dataFolder string) {
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, ledgerOfOctoOrg)
			require.NoError(t, opened.KeepCommit(context.Background(), ledgerOfOctoOrg.ID, ledgerCommit, []pipeline.Run{ledgerRun}, nil))
			require.NoError(t, opened.MarkBackfilled(context.Background(), ledgerOfOctoOrg.ID, []string{ledgerCommit.SHA}))
		}
		secondAttempt := ledgerRun
		secondAttempt.Attempt = 2

		refusals := []struct {
			name   string
			answer func(gitHub *fakeGitHub)
			cause  string
		}{
			{
				name: "a refusal of the newest runs",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer(newestRunsRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				cause: `error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of a run that the newest runs leave out",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answer(runRequest(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun.ID), http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
				},
				cause: `error="github.com answered 403: Resource not accessible by integration"`,
			},
			{
				name: "a refusal of the workflow file of a new attempt of a run that the newest runs leave out",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answerRun(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ledger"`, ofLedger(secondAttempt)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, secondAttempt, `W/"jobs-of-ledger"`).
						answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/ledger/contents/%s?ref=%s Bearer %s", secondAttempt.WorkflowPath, ledgerCommit.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				cause: `error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of the jobs of a run not completed",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answer(jobsRequest(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun.ID), http.StatusBadGateway, `{"message":"Bad Gateway"}`)
				},
				cause: `error="github.com answered 502: Bad Gateway"`,
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" of one repository does not stop the pass, and the log names the repository and the cause", func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
				refusal.answer(gitHub)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				holdLedger(t, dataFolder)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again with no ETag in the next pass" repository=octo-org/ledger `+refusal.cause)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
			})
		}

		t.Run("each read of GitHub has at most 10 seconds to get an answer", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
			keepRun(t, dataFolder, deploy)

			run(t, board)

			require.Eventually(t, func() bool { return len(requestsOf(gitHub, jobsOfPayments(deploy.ID))) == 1 }, 5*time.Second, 10*time.Millisecond)
			for n, request := range gitHub.requests() {
				if strings.Contains(request, "/repos/") {
					timeLeft := gitHub.timesLeftOfRequests()[n]
					require.Greater(t, timeLeft, 9*time.Second, request)
					require.LessOrEqual(t, timeLeft, 10*time.Second, request)
				}
			}
		})

		storeErrors := []struct {
			name   string
			answer func(gitHub *fakeGitHub)
			change string
		}{
			{
				name:   "a read of the repositories",
				answer: func(gitHub *fakeGitHub) {},
				change: `ALTER TABLE repositories RENAME TO repositories_aside`,
			},
			{
				name: "a read of the runs not completed",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`)
				},
				change: `ALTER TABLE jobs RENAME TO jobs_aside; ALTER TABLE runs RENAME TO runs_aside`,
			},
			{
				name: "a keep of one of the newest runs",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ciRunAt(ledgerRun.ID, createdAt)))
				},
				change: `CREATE TRIGGER refuse_runs BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`,
			},
			{
				name: "a keep of a run that the newest runs leave out",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answerRun(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ledger"`, ofLedger(ciRunAt(ledgerRun.ID, createdAt)))
				},
				change: `CREATE TRIGGER refuse_runs BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`,
			},
			{
				name: "a keep of a job",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ciRunAt(ledgerRun.ID, createdAt), `W/"jobs-of-ledger"`)
				},
				change: `CREATE TRIGGER refuse_jobs BEFORE UPDATE ON jobs BEGIN SELECT RAISE(ABORT, 'the store refuses jobs'); END`,
			},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" ends the pass, and the log tells it", func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
				storeError.answer(gitHub)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				holdLedger(t, dataFolder)
				execute(t, asOperator(t, dataFolder), storeError.change)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the poll cannot use the store, ends the pass, and tries again in the next pass"`)
				require.Empty(t, requestsOf(gitHub, newestRunsOfPayments))
			})
		}

		t.Run("a stop of the server ends a pass in progress, and the log tells no failure", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
			held := &holdingGitHub{gitHub: gitHub, held: "/actions/runs?per_page=100", arrived: make(chan struct{}), release: make(chan struct{})}
			log := &runningLog{}
			board := pollingBoardWithCommit(t, dataFolder, &http.Client{Transport: held}, log)
			stop := runUntilStopped(t, board)
			within(t, held.arrived)

			stop()

			require.NotContains(t, log.String(), "the poll cannot")
		})
	})

	t.Run("mode", func(t *testing.T) {
		t.Run("a board with webhooks polls no repository", func(t *testing.T) {
			gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
			log := &runningLog{}
			board := boardWithCommit(t, t.TempDir(), gitHub, log)

			run(t, board)

			requireLogged(t, log, `msg="the board listens"`)
			require.Never(t, func() bool { return len(requestsOf(gitHub, "/repos/")) > 0 }, 500*time.Millisecond, 10*time.Millisecond)
		})

		t.Run("a board in the poll mode polls nothing before the setup ends, and the log tells nothing of the poll", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
			log := &runningLog{}
			board, err := newBoard(t, pollingConfig(dataFolder, gitHub.httpClient(), log))
			require.NoError(t, err)
			holdCommit(t, dataFolder)

			run(t, board)

			requireLogged(t, log, `msg="the board listens"`)
			require.Never(t, func() bool {
				return len(requestsOf(gitHub, "/repos/")) > 0 || strings.Contains(log.String(), "the poll cannot")
			}, 500*time.Millisecond, 10*time.Millisecond)
		})

		t.Run("the poll asks GitHub for one installation token for the repository, for all the reads of a pass", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, deploy.WorkflowPath, deployWorkflow)
			board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

			run(t, board)

			require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/contents/")) == 1 }, 5*time.Second, 10*time.Millisecond)
			require.Equal(t, []string{"POST https://api.github.com/app/installations/52817394/access_tokens"}, requestsOf(gitHub, "/access_tokens"))
		})

		t.Run("the worker and the poll keep changes of one run at the same time, and the newer state of each job stays", func(t *testing.T) {
			dataFolder := t.TempDir()
			queued := recordedCI(createdAt)
			inProgress := queued
			inProgress.Status = "in_progress"
			startedBuild := completedBuild()
			startedBuild.Status, startedBuild.Conclusion, startedBuild.EndedAt = "in_progress", "", time.Time{}
			withStartedBuild := inProgress
			withStartedBuild.Jobs = []pipeline.Job{startedBuild}
			gitHub := gitHubOfPayments().
				answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(inProgress)).
				answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, withStartedBuild, `W/"jobs-of-ci"`)
			held := &holdingGitHub{gitHub: gitHub, held: "/actions/runs/30433642/jobs", arrived: make(chan struct{}), release: make(chan struct{})}
			board := pollingBoardWithCommit(t, dataFolder, &http.Client{Transport: held}, io.Discard)
			keepRun(t, dataFolder, queued)
			run(t, board)
			within(t, held.arrived)

			postRecorded(t, board, "delivery-1", "workflow_job", "workflow_job_completed.json")
			requireNoDeliveryToWork(t, dataFolder)
			close(held.release)

			inProgress.Jobs = []pipeline.Job{completedBuild()}
			require.Eventually(t, func() bool { return len(requestsOf(gitHub, jobsOfPayments(queued.ID))) == 1 }, 5*time.Second, 10*time.Millisecond)
			requireRuns(t, dataFolder, []pipeline.Run{inProgress})
		})
	})
}

func pollingBoardWithCommit(t *testing.T, dataFolder string, gitHub *http.Client, log io.Writer) *server.Server {
	board := pollingBoard(t, dataFolder, gitHub, log)
	holdCommit(t, dataFolder)
	return board
}

func notCompleted(run pipeline.Run) pipeline.Run {
	run.Status = "in_progress"
	run.Conclusion = ""
	run.EndedAt = time.Time{}
	run.Jobs = slices.Clone(run.Jobs)
	for i, job := range run.Jobs {
		job.Status = "in_progress"
		job.Conclusion = ""
		job.EndedAt = time.Time{}
		run.Jobs[i] = job
	}
	return run
}

func completed(job pipeline.Job) pipeline.Job {
	job.Status = "completed"
	job.Conclusion = "success"
	job.EndedAt = job.StartedAt.Add(4 * time.Minute)
	return job
}

func withoutJobs(run pipeline.Run) pipeline.Run {
	run.Jobs = nil
	return run
}
