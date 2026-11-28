//go:build unit

package server_test

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestRepositoryPoller(t *testing.T) {
	createdAt := fakeClockStart.Add(-time.Hour)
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
	newestCommitOfPayments := "GET https://api.github.com/repos/octo-org/payments/commits/HEAD"
	polledPullRequestsOfPayments := "GET https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=100&sort=updated&state=open"
	closedPullRequestsOfPayments := "GET https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=100&sort=updated&state=closed"
	runsInProgressOfPayments := "GET https://api.github.com/repos/octo-org/payments/actions/runs?per_page=100&status=in_progress"
	runOfPayments := func(runID int64) string {
		return "GET https://api.github.com/repos/octo-org/payments/actions/runs/" + strconv.FormatInt(runID, 10)
	}
	jobsOfPayments := func(runID int64) string {
		return runOfPayments(runID) + "/jobs?filter=latest&per_page=100"
	}
	paymentsUpdates := "/repositories/octo-org/payments/updates"
	keepRunLine := `msg="the poll cannot read the jobs or the workflow file of a run from GitHub, keeps the run as GitHub gives it, and marks the repository to backfill"`
	keepPushLine := `msg="the poll cannot read the commits of a push from GitHub, keeps none of them, and marks the repository to backfill"`
	keepPullRequestLine := `msg="the poll cannot read the head commit of a pull request from GitHub, does not keep the pull request, and marks the repository to backfill"`
	gitHubOfPolledPayments := func() *fakeGitHub {
		return gitHubOfPayments().
			answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
			answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
			answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
			answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
			answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
	}

	t.Run("newest runs", func(t *testing.T) {
		t.Run("in the poll mode, after the setup, the first pass at start keeps each of the newest runs of a commit that the store holds at its newer state, with the jobs of a run that the store holds as not completed, and the jobs and the workflow file of each run that the store did not hold", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				secondDeploy := deployRunAt(30433660, createdAt)
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci), ofRetry(deploy), ofRetry(secondDeploy)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, secondDeploy, `W/"jobs-of-the-second-deploy"`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, deploy.WorkflowPath, deployWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, notCompleted(ci))

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{ci, deploy, secondDeploy})
				require.Equal(t, github.WorkflowFiles{deploy.WorkflowPath: deployWorkflow}, workflowFilesIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
			})
		})

		t.Run("a run of a commit that the store does not hold, and a run that GitHub created before the days to keep runs, change nothing, and the pass reads nothing of them", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ofAnotherCommit := github.RunOfCommit{HeadSHA: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", Run: notCompleted(ciRunAt(30433700, createdAt))}
				old := ofRetry(notCompleted(ciRunAt(30433710, time.Now().Add(-91*24*time.Hour))))
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofAnotherCommit, old)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Sleep(500 * time.Millisecond)
				require.Zero(t, rowsIn(t, dataFolder, "runs"))
				require.Empty(t, requestsOf(gitHub, "/jobs"))
				require.Empty(t, requestsOf(gitHub, "/contents/"))
			})
		})

		t.Run("a refused read of the jobs of a new run keeps the run as listed, marks the repository to backfill, the log names the repository and the cause, and the pass goes on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{withoutJobs(deploy)})
				requireLogged(t, log, `level=WARN `+keepRunLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, closedPullRequestsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.NotContains(t, log.String(), "the poll cannot read a repository")
			})
		})

		t.Run("a pass that keeps a change of a repository sends an update to its open pages", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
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
		})

	})

	t.Run("runs not completed", func(t *testing.T) {
		t.Run("a run that the store holds as not completed and that the newest runs leave out is read alone, with its jobs, and the store keeps its end and the end of each job", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
					answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ci"`, ofRetry(ci)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, notCompleted(ci))

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{ci})
			})
		})

		t.Run("each run not completed among the newest runs gets the jobs of its last attempt, with no read of the run alone, and the store keeps each job at the newer state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				endedCI := notCompleted(ci)
				endedCI.Jobs = []pipeline.Job{completed(endedCI.Jobs[0])}
				endedDeploy := deploy
				endedDeploy.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
				gitHub := gitHubOfPolledPayments().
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
		})

		t.Run("a run that GitHub runs again, which the newest runs leave out, shows its new attempt with its jobs when GitHub lists it as in progress", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				again := notCompleted(ci)
				again.Attempt = 2
				again.Jobs = []pipeline.Job{{ID: 304336429, Name: "build", Status: "in_progress", StartedAt: createdAt.Add(time.Hour)}}
				gitHub := gitHubOfPolledPayments().
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`, ofRetry(again)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, again, `W/"jobs-of-ci"`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, ci.WorkflowPath, deployWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, ci)

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{again})
			})
		})

		t.Run("a run not completed that the newest runs give as completed stays not completed while the read of its jobs fails, so that a later pass reads its jobs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci)).
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepRun(t, dataFolder, notCompleted(ci))

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireRuns(t, dataFolder, []pipeline.Run{notCompleted(ci)})
			})
		})

		t.Run("a run with more than 100 jobs gets the jobs of every page, and the store keeps each of them", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				withTwoPages := deploy
				withTwoPages.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
				pageOf := func(job pipeline.Job) string {
					return mustJSON(map[string]any{"total_count": 101, "jobs": []any{jobJSON(deploy.ID, deploy.Attempt, job)}})
				}
				gitHub := gitHubOfPolledPayments().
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
		})

		t.Run("a run not completed that GitHub no longer gives is read no more in the pass, the log tells it, and the pass reads the other runs not completed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				endedDeploy := deploy
				endedDeploy.Jobs = []pipeline.Job{deploy.Jobs[0], completed(deploy.Jobs[1])}
				gitHub := gitHubOfPolledPayments().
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
	})

	t.Run("pushes", func(t *testing.T) {
		logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(time.Minute), Parents: []string{addRetryToPayments.SHA}}
		ciOfLogRetry := ciRunAt(30433700, createdAt)
		ciWorkflow := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		gitHubOfAPush := func() *fakeGitHub {
			return gitHubOfPolledPayments().
				answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA).
				answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, logRetry.SHA, logRetry).
				answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciOfLogRetry).
				answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA, ciOfLogRetry.WorkflowPath, ciWorkflow)
		}

		t.Run("when the newest commit of the default branch moves, the store keeps the commits of the push from the newest commit of the default branch that it holds, with the runs of the newest commit, their jobs and their workflow files, and the open pages get an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := pollingBoardWithCommit(t, dataFolder, gitHubOfAPush().httpClient(), io.Discard)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				requireCommits(t, dataFolder, []pipeline.Commit{logRetry, addRetryToPayments})
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Run{ciOfLogRetry}, runsIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				require.Equal(t, github.WorkflowFiles{ciOfLogRetry.WorkflowPath: ciWorkflow}, workflowFilesIn(t, opened, paymentsOfOctoOrg, logRetry.SHA))
				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
			})
		})

		t.Run("a newest commit that the store holds as a commit of the default branch changes nothing, and the pass reads no compare", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments()
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Empty(t, requestsOf(gitHub, "/compare/"))
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("the head commit of an open pull request that becomes the newest commit of the default branch is kept as a commit of the default branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				rebased := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(2 * time.Minute), Parents: []string{addRetryToPayments.SHA}}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: rebased.SHA}
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, rebased.SHA).
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, rebased.SHA, rebased).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receipt, pipeline.Commit{SHA: rebased.SHA, Subject: rebased.Subject}, nil, nil))

				run(t, board)

				requireCommits(t, dataFolder, []pipeline.Commit{rebased, addRetryToPayments})
				require.Empty(t, requestsOf(gitHub, "head_sha="+rebased.SHA))
			})
		})

		t.Run("a move back to an older commit keeps no commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				const older = "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, older).
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, older)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Len(t, requestsOf(gitHub, "/compare/"), 1)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a newest commit with no common ancestor with the commit before, which GitHub cannot compare, is kept alone, with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				forced := pipeline.Commit{SHA: "9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b", Subject: "Start the payments again"}
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, forced.SHA).
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, forced.SHA, tokenOfOctoOrg), http.StatusNotFound, `{"message":"Not Found"}`).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, forced).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, forced.SHA, ciOfLogRetry).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, forced.SHA, ciOfLogRetry.WorkflowPath, ciWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireCommits(t, dataFolder, []pipeline.Commit{addRetryToPayments, forced})
				require.Equal(t, []pipeline.Run{ciOfLogRetry}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, forced.SHA))
			})
		})

		t.Run("a store that holds no commit of the default branch keeps the newest commit alone", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfAPush().answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry)
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, nil))

				run(t, board)

				requireCommits(t, dataFolder, []pipeline.Commit{{SHA: logRetry.SHA, Subject: logRetry.Subject}})
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("an empty repository, which GitHub answers with 409, keeps nothing, and the pass goes on with no refusal", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answer(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusConflict, `{"message":"Git Repository is empty.","status":"409"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.NotContains(t, log.String(), "the poll cannot")
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a refused read of the commits of a push keeps none of them, marks the repository to backfill, the log names the repository and the cause, and the pass goes on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfAPush().answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, logRetry.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `level=WARN `+keepPushLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
			})
		})
	})

	t.Run("pull requests", func(t *testing.T) {
		receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
		receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
		ledgerHead := pipeline.Commit{SHA: "6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e", Subject: "Keep the refunds in the ledger"}
		toLedger := pipeline.PullRequest{Number: 58, Title: "Keep the refunds in the ledger", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: ledgerHead.SHA}
		ciOfReceipt := ciRunAt(30433800, createdAt)
		keepOpen := func(t *testing.T, dataFolder string, pullRequest pipeline.PullRequest, head pipeline.Commit) {
			require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, pullRequest, head, nil, nil))
		}
		holds := func(t *testing.T, dataFolder string, sha string) bool {
			_, found, err := storeIn(t, dataFolder).Commit(context.Background(), paymentsOfOctoOrg.ID, sha)
			require.NoError(t, err)
			return found
		}

		t.Run("an open pull request that the store does not hold is kept with its head commit, which the pass reads with its runs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead.SHA, ciOfReceipt).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead.SHA, ciOfReceipt.WorkflowPath, deployWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receipt})
				require.Equal(t, []pipeline.Run{ciOfReceipt}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, receiptHead.SHA))
			})
		})

		t.Run("a pull request that gets a new title is kept with no read of its head commit, which the store holds, and the pass reads no listed or merged pull request alone", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				renamed := receipt
				renamed.Title = "Send the refund receipt to the card holder"
				paymentRetry := pipeline.PullRequest{Number: 54, Title: "Add a retry to the payment client", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetryToPayments.SHA}
				gitHub := gitHubOfPolledPayments().answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, renamed, toLedger)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)
				keepOpen(t, dataFolder, toLedger, ledgerHead)
				require.NoError(t, storeIn(t, dataFolder).KeepMergedPullRequests(context.Background(), paymentsOfOctoOrg.ID, []pipeline.PullRequest{paymentRetry}))

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{renamed, toLedger, paymentRetry})
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Empty(t, requestsOf(gitHub, "/commits/"+receiptHead.SHA))
				require.Empty(t, requestsOf(gitHub, "/pulls/"))
			})
		})

		t.Run("a pass whose answers hold only what the store holds sends no update to the open pages", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				paymentRetry := pipeline.PullRequest{Number: 54, Title: "Add a retry to the payment client", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetryToPayments.SHA}
				roundRefunds := pipeline.PullRequest{Number: 63, Title: "Round the refunds to cents", URL: "https://github.com/octo-org/payments/pull/63", MergeCommitSHA: "b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7"}
				abandoned := pipeline.PullRequest{Number: 57, Title: "Try a second refund client", URL: "https://github.com/octo-org/payments/pull/57"}
				heldBackHead := pipeline.Commit{SHA: "0f9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e", Subject: "Hold back the refunds of a closed card"}
				heldBack := pipeline.PullRequest{Number: 55, Title: "Hold back the refunds of a closed card", URL: "https://github.com/octo-org/payments/pull/55", HeadSHA: heldBackHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt, toLedger).
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, heldBack, "open").
					answerClosedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"closed-1"`, roundRefunds, abandoned, paymentRetry)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)
				keepOpen(t, dataFolder, toLedger, ledgerHead)
				keepOpen(t, dataFolder, heldBack, heldBackHead)
				require.NoError(t, storeIn(t, dataFolder).KeepMergedPullRequests(context.Background(), paymentsOfOctoOrg.ID, []pipeline.PullRequest{roundRefunds, paymentRetry}))
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(closedPullRequestsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(stream, startedAt))
				require.Len(t, requestsOf(gitHub, "/pulls/55"), 1)
			})
		})

		t.Run("a pull request that the store holds as open and that the open pull requests leave out is read alone: merged, it is kept as merged with its merge commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				merged := pipeline.PullRequest{Number: receipt.Number, Title: receipt.Title, URL: receipt.URL, MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8"}
				mergedAsRead := merged
				mergedAsRead.HeadSHA = receiptHead.SHA
				gitHub := gitHubOfPolledPayments().answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, mergedAsRead, "closed")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{merged})
			})
		})

		t.Run("a pull request that the store holds as open and that the open pull requests leave out is read alone: closed with no merge, it leaves the store with its head commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt, "closed")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)
				keepOpen(t, dataFolder, toLedger, ledgerHead)
				gitHub.answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, toLedger)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{toLedger})
				require.False(t, holds(t, dataFolder, receiptHead.SHA))
				require.Empty(t, requestsOf(gitHub, "/pulls/58"))
			})
		})

		t.Run("a refused read of the head commit of a pull request keeps none of it, marks the repository to backfill, the log names the repository and the cause, and the pass goes on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt).
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/commits/%s?per_page=1 Bearer %s", receiptHead.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `level=WARN `+keepPullRequestLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Empty(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
			})
		})

		t.Run("a pull request that the store holds as open, that the open pull requests leave out, and that GitHub gives as still open when it is read alone, for example one beyond the 100 that GitHub updated last, stays open with its head commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt, "open")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/pulls/61")) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(closedPullRequestsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []pipeline.PullRequest{receipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.True(t, holds(t, dataFolder, receiptHead.SHA))
			})
		})

		t.Run("a pull request that the store holds as open, that the open pull requests leave out, and that GitHub gives as open with a new title when it is read alone, is kept with the new title", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				renamed := receipt
				renamed.Title = "Send the refund receipt to the card holder"
				gitHub := gitHubOfPolledPayments().answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, renamed, "open")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepOpen(t, dataFolder, receipt, receiptHead)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{renamed})
			})
		})

		t.Run("a refused read of the new head commit of a pull request that is read alone keeps none of it, marks the repository to backfill, and the log names the repository and the cause", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				pushed := receipt
				pushed.HeadSHA = "8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f"
				gitHub := gitHubOfPolledPayments().
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, pushed, "open").
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/commits/%s?per_page=1 Bearer %s", pushed.HeadSHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepOpen(t, dataFolder, receipt, receiptHead)

				run(t, board)

				requireLogged(t, log, `level=WARN `+keepPullRequestLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Equal(t, []pipeline.PullRequest{receipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pull request that the store holds as open and that GitHub answers with 404 when it is read alone leaves the store, with no refusal", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answer(pullRequestRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt.Number), http.StatusNotFound, `{"message":"Not Found"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepOpen(t, dataFolder, receipt, receiptHead)

				run(t, board)

				requirePullRequests(t, dataFolder, nil)
				require.NotContains(t, log.String(), "the poll cannot")
			})
		})

		t.Run("a refused read of a pull request alone changes nothing of it, the log names the repository and the cause, and the runs, which the pass reads before it, are kept", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answer(pullRequestRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt.Number), http.StatusBadGateway, `{"message":"Bad Gateway"}`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepOpen(t, dataFolder, receipt, receiptHead)
				keepRun(t, dataFolder, notCompleted(ci))

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 502: Bad Gateway"`)
				requireRuns(t, dataFolder, []pipeline.Run{ci})
				require.Equal(t, []pipeline.PullRequest{receipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("each merged pull request that the store does not hold is kept as merged with its merge commit, also one that opened and merged while the board was stopped", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				paymentRetry := pipeline.PullRequest{Number: 54, Title: "Add a retry to the payment client", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: addRetryToPayments.SHA}
				roundRefunds := pipeline.PullRequest{Number: 63, Title: "Round the refunds to cents", URL: "https://github.com/octo-org/payments/pull/63", MergeCommitSHA: "b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7"}
				gitHub := gitHubOfPolledPayments().answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, roundRefunds, paymentRetry)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{roundRefunds, paymentRetry})
			})
		})

		t.Run("on a store that a board with webhooks filled, the first pass keeps the push and each change of a pull request that GitHub made while the board was stopped, and every row stays", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(time.Minute), Parents: []string{addRetryToPayments.SHA}}
				merged := pipeline.PullRequest{Number: receipt.Number, Title: receipt.Title, URL: receipt.URL, MergeCommitSHA: logRetry.SHA}
				mergedAsRead := merged
				mergedAsRead.HeadSHA = receiptHead.SHA
				renamed := toLedger
				renamed.Title = "Keep the refunds in the ledger, in cents"
				abandonedHead := pipeline.Commit{SHA: "0f9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e", Subject: "Try a second refund client"}
				abandoned := pipeline.PullRequest{Number: 55, Title: "Try a second refund client", URL: "https://github.com/octo-org/payments/pull/55", HeadSHA: abandonedHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA).
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, logRetry.SHA, logRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, renamed).
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, mergedAsRead, "closed").
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, abandoned, "closed")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, ci)
				keepOpen(t, dataFolder, receipt, receiptHead)
				keepOpen(t, dataFolder, toLedger, ledgerHead)
				keepOpen(t, dataFolder, abandoned, abandonedHead)

				run(t, board)

				requirePullRequests(t, dataFolder, []pipeline.PullRequest{merged, renamed})
				requireCommits(t, dataFolder, []pipeline.Commit{logRetry, addRetryToPayments})
				requireRuns(t, dataFolder, []pipeline.Run{ci})
				require.True(t, holds(t, dataFolder, receiptHead.SHA))
				require.True(t, holds(t, dataFolder, ledgerHead.SHA))
				require.False(t, holds(t, dataFolder, abandonedHead.SHA))
			})
		})
	})

	t.Run("answers before", func(t *testing.T) {
		t.Run("the first pass after a start asks with no ETag, so on a store that a board with webhooks kept before a stop it keeps each change that GitHub made in the meantime to the newest runs and to each run not completed, and every row stays", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(time.Minute), Parents: []string{addRetryToPayments.SHA}}
				ciOfLogRetry := ciRunAt(30433700, createdAt)
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA).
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
		})

		t.Run("the next pass starts 15 seconds after the first ends and asks each read with the ETag of the answer before, and when GitHub answers 304 to each read it changes nothing and sends no update; a run that GitHub no longer gives is not read again, and a run of the runs in progress is not read alone", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gone := notCompleted(ciRunAt(30433677, createdAt))
				lint := notCompleted(ciRunAt(30433660, createdAt))
				gitHub := gitHubOfPolledPayments().
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`, ofRetry(lint)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, lint, `W/"jobs-of-lint"`).
					answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, lint.ID), `W/"jobs-of-lint"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
					answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-1"`).
					answerRun(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ci"`, ofRetry(notCompleted(ci))).
					answerNotChanged(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), `W/"run-of-ci"`).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, notCompleted(ci), `W/"jobs-of-ci"`).
					answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, ci.ID), `W/"jobs-of-ci"`).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
					answerNotChanged(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), `W/"jobs-of-deploy"`).
					answer(runRequest(paymentsOfOctoOrg, tokenOfOctoOrg, gone.ID), http.StatusNotFound, `{"message":"Not Found"}`).
					answerNotChanged(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `"`+addRetryToPayments.SHA+`"`).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answerNotChanged(runsInProgressRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"in-progress-1"`).
					answerWithHeader(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfOctoOrg), http.StatusOK, `[]`, http.Header{"Etag": {`W/"merged-1"`}}).
					answerNotChanged(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfOctoOrg), `W/"merged-1"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepRun(t, dataFolder, notCompleted(ci))
				keepRun(t, dataFolder, notCompleted(deploy))
				keepRun(t, dataFolder, gone)
				keepRun(t, dataFolder, lint)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()
				run(t, board)
				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
				time.Sleep(1500 * time.Millisecond)
				afterTheFirstPass := time.Now()

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)

				readsOfTheJobs := gitHub.timesOf(jobsOfPayments(deploy.ID))
				require.GreaterOrEqual(t, readsOfTheJobs[1].Sub(readsOfTheJobs[0]), 14900*time.Millisecond)
				require.Less(t, readsOfTheJobs[1].Sub(readsOfTheJobs[0]), 20*time.Second)

				require.Equal(t, []string{"", `"` + addRetryToPayments.SHA + `"`}, gitHub.ifNoneMatchOf(newestCommitOfPayments))
				require.Equal(t, []string{"", `W/"open-1"`}, gitHub.ifNoneMatchOf(polledPullRequestsOfPayments))
				require.Equal(t, []string{"", `W/"in-progress-1"`}, gitHub.ifNoneMatchOf(runsInProgressOfPayments))
				require.Equal(t, []string{"", `W/"merged-1"`}, gitHub.ifNoneMatchOf(closedPullRequestsOfPayments))
				require.Equal(t, []string{"", `W/"newest-1"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
				require.Equal(t, []string{"", `W/"run-of-ci"`}, gitHub.ifNoneMatchOf(runOfPayments(ci.ID)))
				require.Equal(t, []string{"", `W/"jobs-of-ci"`}, gitHub.ifNoneMatchOf(jobsOfPayments(ci.ID)))
				require.Equal(t, []string{"", `W/"jobs-of-deploy"`}, gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID)))
				require.Equal(t, []string{"", `W/"jobs-of-lint"`}, gitHub.ifNoneMatchOf(jobsOfPayments(lint.ID)))
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(runOfPayments(gone.ID)))
				require.Empty(t, gitHub.ifNoneMatchOf(runOfPayments(lint.ID)))
				require.Empty(t, updatesAfter(stream, afterTheFirstPass))
				require.NotContains(t, log.String(), "the poll cannot")
				requireRuns(t, dataFolder, []pipeline.Run{notCompleted(ci), deploy, gone, lint})
			})
		})

		t.Run("a run that leaves the newest runs between two passes is read alone in the next pass", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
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
		})

		t.Run("a refused read is logged once while the reads of the repository fail, and the next pass reads again, with no ETag, the list whose change the pass could not keep", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
					answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-1"`).
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepRun(t, dataFolder, deploy)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, jobsOfPayments(deploy.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, 1, strings.Count(log.String(), `msg="the poll cannot read a repository from GitHub`))
				require.Equal(t, []string{"", ""}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
			})
		})
	})

	t.Run("passes after a refused keep or a backfill", func(t *testing.T) {
		t.Run("a refused read that a keep needs marks the repository to backfill, and the next pass asks with the answer that the poll kept, so it marks the repository no more for that change", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client"}
				gitHub := gitHubOfPolledPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, logRetry.SHA).
					answerNotChanged(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `"`+logRetry.SHA+`"`).
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s Bearer %s", addRetryToPayments.SHA, logRetry.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestCommitOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", `"` + logRetry.SHA + `"`}, gitHub.ifNoneMatchOf(newestCommitOfPayments))
				require.Contains(t, log.String(), `msg="the backfill of a repository stopped`)
				require.Equal(t, 1, strings.Count(log.String(), keepPushLine), log.String())
				require.NotContains(t, log.String(), "the poll cannot read a repository")
			})
		})

		t.Run("an open pull request of the last answer that leaves the store between two passes, for example after a backfill, is kept again in the next pass, also when the open pull requests answer 304", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, receiptHead.SHA)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				run(t, board)
				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receipt})

				require.NoError(t, storeIn(t, dataFolder).DeletePullRequest(context.Background(), paymentsOfOctoOrg.ID, receipt.Number))

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(polledPullRequestsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				requirePullRequests(t, dataFolder, []pipeline.PullRequest{receipt})
				require.Equal(t, []string{"", `W/"open-1"`}, gitHub.ifNoneMatchOf(polledPullRequestsOfPayments))
			})
		})

		t.Run("a pull request that the store gets as open between two passes, for example from a backfill, and that the open pull requests leave out, is read alone in the next pass, also when the open pull requests answer 304", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt, "closed")
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				run(t, board)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, closedPullRequestsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)

				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receipt, receiptHead, nil, nil))

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(polledPullRequestsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				requirePullRequests(t, dataFolder, nil)
				require.Equal(t, []string{"", `W/"open-1"`}, gitHub.ifNoneMatchOf(polledPullRequestsOfPayments))
			})
		})
	})

	t.Run("passes with answers that hold what the store holds", func(t *testing.T) {
		t.Run("a changed answer of the newest runs or of the jobs of a run that holds only what the store holds keeps nothing and sends no update", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci), ofRetry(deploy)).
					answerWithHeader(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg)+` If-None-Match W/"newest-1"`, http.StatusOK, mustJSON(map[string]any{"total_count": 2, "workflow_runs": []any{runJSON(ofRetry(ci)), runJSON(ofRetry(deploy))}}), http.Header{"Etag": {`W/"newest-2"`}}).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-1"`)
				gitHub.answerWithHeader(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID)+` If-None-Match W/"jobs-1"`, http.StatusOK, gitHub.answers[jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID)].body, http.Header{"Etag": {`W/"jobs-2"`}})
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, ci)
				keepRun(t, dataFolder, deploy)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				run(t, board)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 1 }, 5*time.Second, 10*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				afterTheFirstPass := time.Now()

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)

				require.Equal(t, []string{"", `W/"newest-1"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
				require.Equal(t, []string{"", `W/"jobs-1"`}, gitHub.ifNoneMatchOf(jobsOfPayments(deploy.ID)))
				require.Empty(t, updatesAfter(stream, afterTheFirstPass))
				requireRuns(t, dataFolder, []pipeline.Run{ci, deploy})
			})
		})

		t.Run("a pull request that the store holds as open and that GitHub gave as still open when the poll read it alone is not read alone again, and leaves the store when the closed pull requests list it as closed with no merge", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerPullRequest(paymentsOfOctoOrg, tokenOfOctoOrg, receipt, "open").
					answerClosedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"closed-1"`)
				gitHub.answerWithHeader(fmt.Sprintf("GET %s Bearer %s If-None-Match %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfOctoOrg, `W/"closed-1"`), http.StatusOK, mustJSON([]any{map[string]any{"number": receipt.Number, "title": receipt.Title, "html_url": receipt.URL, "state": "closed", "merged_at": nil}}), http.Header{"Etag": {`W/"closed-2"`}})
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, receipt, receiptHead, nil, nil))

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(closedPullRequestsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				requirePullRequests(t, dataFolder, nil)
				require.Len(t, requestsOf(gitHub, "/pulls/61"), 1)
			})
		})

		t.Run("a listed pull request whose head commit GitHub does not give is kept no more in the next pass, so the poll marks the repository to backfill once for it", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				gitHub := gitHubOfPolledPayments().
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`, receipt).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/commits/%s?per_page=1 Bearer %s", receiptHead.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(polledPullRequestsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", `W/"open-1"`}, gitHub.ifNoneMatchOf(polledPullRequestsOfPayments))
				require.Equal(t, 1, strings.Count(log.String(), keepPullRequestLine), log.String())
				require.Empty(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})
	})

	t.Run("refusals and errors", func(t *testing.T) {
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
			logged string
			cause  string
		}{
			{
				name: "a refusal of the newest commit",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer(newestCommitRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				cause: `error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of the open pull requests",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer(polledPullRequestsRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
				},
				cause: `error="github.com answered 403: Resource not accessible by integration"`,
			},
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
				name:   "a refusal of the workflow file of a new attempt of a run that the newest runs leave out",
				logged: keepRunLine,
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answerRun(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ledger"`, ofLedger(secondAttempt)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, secondAttempt, `W/"jobs-of-ledger"`).
						answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/ledger/contents/%s?ref=%s Bearer %s", secondAttempt.WorkflowPath, ledgerCommit.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				cause: `error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of the runs in progress",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answer(runsInProgressRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				cause: `error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of the closed pull requests",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun, `W/"jobs-of-ledger"`).
						answer(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(ledgerOfOctoOrg), tokenOfOctoOrg), http.StatusBadGateway, `{"message":"Bad Gateway"}`)
				},
				cause: `error="github.com answered 502: Bad Gateway"`,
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
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPolledPayments().
						answerNewestCommit(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA).
						answerPolledPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"open-of-ledger"`).
						answerRunsInProgress(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-of-ledger"`).
						answerMergedPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg)
					refusal.answer(gitHub)
					log := &runningLog{}
					board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
					holdLedger(t, dataFolder)

					run(t, board)

					logged := cmp.Or(refusal.logged, `msg="the poll cannot read a repository from GitHub, and reads it again in the next pass"`)
					requireLogged(t, log, `level=WARN `+logged+` repository=octo-org/ledger `+refusal.cause)
					require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				})
			})
		}

		t.Run("each read of GitHub has at most 10 seconds to get an answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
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
		})

		toLedger := pipeline.PullRequest{Number: 12, Title: "Keep the ledger in cents", URL: "https://github.com/octo-org/ledger/pull/12", HeadSHA: ledgerCommit.SHA}
		pushedToLedger := pipeline.Commit{SHA: "7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a", Subject: "Round the ledger to cents", Parents: []string{ledgerCommit.SHA}}
		storeErrors := []struct {
			name   string
			answer func(gitHub *fakeGitHub)
			hold   func(t *testing.T, dataFolder string)
			change string
		}{
			{
				name:   "a read of the newest commit",
				answer: func(gitHub *fakeGitHub) {},
				change: `ALTER TABLE commits RENAME TO commits_aside`,
			},
			{
				name:   "a read of the pull requests",
				answer: func(gitHub *fakeGitHub) {},
				change: `ALTER TABLE pull_requests RENAME TO pull_requests_aside`,
			},
			{
				name: "a keep of the commits of a push",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestCommit(ledgerOfOctoOrg, tokenOfOctoOrg, pushedToLedger.SHA).
						answerCompare(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA, pushedToLedger.SHA, pushedToLedger).
						answerRuns(ledgerOfOctoOrg, tokenOfOctoOrg, pushedToLedger.SHA)
				},
				change: `CREATE TRIGGER refuse_commits BEFORE INSERT ON commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits'); END`,
			},
			{
				name: "a keep of an open pull request",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerPolledPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"open-of-ledger"`, toLedger)
				},
				change: `CREATE TRIGGER refuse_pull_requests BEFORE INSERT ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses pull requests'); END`,
			},
			{
				name: "a keep of a pull request read alone",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerPullRequest(ledgerOfOctoOrg, tokenOfOctoOrg, toLedger, "closed")
				},
				hold: func(t *testing.T, dataFolder string) {
					require.NoError(t, storeIn(t, dataFolder).KeepOpenPullRequest(context.Background(), ledgerOfOctoOrg.ID, toLedger, ledgerCommit, nil, nil))
				},
				change: `CREATE TRIGGER refuse_pull_requests BEFORE DELETE ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses pull requests'); END`,
			},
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
				name: "a keep of a new run of the newest runs",
				answer: func(gitHub *fakeGitHub) {
					newRun := ciRunAt(30433950, createdAt)
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(newRun)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, newRun, `W/"jobs-of-the-new-run"`).
						answerWorkflowFile(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA, newRun.WorkflowPath, deployWorkflow)
				},
				change: `CREATE TRIGGER refuse_runs BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`,
			},
			{
				name: "a keep of a merged pull request",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerMergedPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg, pipeline.PullRequest{Number: 11, Title: "Keep the ledger in a table", URL: "https://github.com/octo-org/ledger/pull/11", MergeCommitSHA: ledgerCommit.SHA})
				},
				change: `CREATE TRIGGER refuse_pull_requests BEFORE INSERT ON pull_requests BEGIN SELECT RAISE(ABORT, 'the store refuses pull requests'); END`,
			},
			{
				name: "a keep of a run not completed that the newest runs list",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ciRunAt(ledgerRun.ID, createdAt))).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ciRunAt(ledgerRun.ID, createdAt), `W/"jobs-of-ledger"`)
				},
				change: `CREATE TRIGGER refuse_runs BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'the store refuses runs'); END`,
			},
			{
				name: "a keep of a run that the newest runs leave out",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`).
						answerRun(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"run-of-ledger"`, ofLedger(ciRunAt(ledgerRun.ID, createdAt))).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ciRunAt(ledgerRun.ID, createdAt), `W/"jobs-of-ledger"`)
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
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					gitHub := gitHubOfPolledPayments().
						answerNewestCommit(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA).
						answerPolledPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"open-of-ledger"`).
						answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answerRunsInProgress(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-of-ledger"`).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun, `W/"jobs-of-ledger"`).
						answerMergedPullRequests(ledgerOfOctoOrg, tokenOfOctoOrg)
					storeError.answer(gitHub)
					log := &runningLog{}
					board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
					holdLedger(t, dataFolder)
					if storeError.hold != nil {
						storeError.hold(t, dataFolder)
					}
					execute(t, asOperator(t, dataFolder), storeError.change)

					run(t, board)

					requireLogged(t, log, `level=ERROR msg="the poll cannot use the store, ends the pass, and tries again in the next pass"`)
					require.Empty(t, gitHub.ifNoneMatchOf(newestRunsOfPayments))
					require.NotContains(t, log.String(), "the poll cannot read")
				})
			})
		}

		t.Run("a stop of the server ends a pass in progress, and the log tells no failure", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/runs?per_page=100", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, &http.Client{Transport: held}, log)
				stop := runUntilStopped(t, board)
				within(t, held.arrived)

				stop()

				require.NotContains(t, log.String(), "the poll cannot")
			})
		})
	})

	t.Run("rate limit", func(t *testing.T) {
		waitLine := `msg="the poll waits more than 45 seconds before its next pass to stay within the rate limit of an installation, so a change can take more than 60 seconds to show"`
		usedUpLine := `msg="GitHub refused a read of the poll because an installation used up a rate limit, and the poll reads no repository of the installation until the time that GitHub gives"`
		unreadLine := `msg="the poll cannot read the rate limit of an installation from GitHub, and waits as long as after the pass before"`
		loggedTime := func(reset time.Time) string {
			return time.Unix(reset.Unix(), 0).Format("2006-01-02T15:04:05.000Z07:00")
		}
		widgetsOfUmbrella := github.Repository{ID: 718400017, InstallationID: 61234567, Owner: "umbrella", Name: "widgets"}
		tokenOfUmbrella := "ghs_9aF3c71E0b2D4e6F8a1B3c5D7e9F0a2B4c6D"
		install := func(t *testing.T, dataFolder string, repositories ...github.Repository) {
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, repositories...)
			for _, repository := range repositories {
				require.NoError(t, opened.MarkBackfilled(context.Background(), repository.ID, nil))
			}
		}
		answerEachReadNotChanged := func(gitHub *fakeGitHub, repository github.Repository, token string) {
			for _, request := range []string{
				newestCommitRequest(repository, token),
				polledPullRequestsRequest(repository, token),
				newestRunsRequest(repository, token),
				runsInProgressRequest(repository, token),
				fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(repository), token),
			} {
				gitHub.answerNotChanged(request, "")
			}
		}

		t.Run("after each pass, the poll reads the rate limit once for each installation whose repositories it read, with a token of that installation; an installation that its second pass leaves with few calls waits until the reset, while the other installation goes on with a pass every 15 seconds, and the log tells the installation, the calls left and the time of the reset of a wait above 45 seconds", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				resetOfUmbrella := time.Now().Add(30 * time.Minute)
				gitHub := gitHubOfPolledPayments().
					answerInstallationToken(widgetsOfUmbrella.InstallationID, tokenOfUmbrella).
					answerRateLimit(tokenOfUmbrella, 5000, 1001, resetOfUmbrella)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				install(t, dataFolder, ledgerOfOctoOrg)
				install(t, dataFolder, widgetsOfUmbrella)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 2 }, 5*time.Second, 10*time.Millisecond)
				require.Eventually(t, func() bool {
					return strings.Contains(log.String(), `level=WARN `+waitLine+` installation=61234567 calls_left=1001 reset=`+loggedTime(resetOfUmbrella))
				}, 20*time.Second, 50*time.Millisecond)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, newestCommitOfPayments)) == 3 }, 20*time.Second, 50*time.Millisecond)
				require.Len(t, requestsOf(gitHub, "/repos/umbrella/widgets/commits/HEAD"), 2)
				require.NotContains(t, log.String(), "installation=52817394 calls_left=")
			})
		})

		t.Run("the first pass after a start counts as no call, because it reads with no ETag, so it waits 15 seconds and logs no wait, although no call is left above the unused share; the second pass, whose reads GitHub counts, waits until the reset and logs it", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(30*time.Minute))
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.timesOf(rateLimitRequest)) == 2 }, 20*time.Second, 50*time.Millisecond)
				readsOfTheRateLimit := gitHub.timesOf(rateLimitRequest)
				require.GreaterOrEqual(t, readsOfTheRateLimit[1].Sub(readsOfTheRateLimit[0]), 14900*time.Millisecond)
				require.Less(t, readsOfTheRateLimit[1].Sub(readsOfTheRateLimit[0]), 20*time.Second)
				require.Eventually(t, func() bool { return strings.Contains(log.String(), waitLine) }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, 1, strings.Count(log.String(), waitLine))
			})
		})

		t.Run("a pass that leaves 100 calls above one fifth of the limit waits less than 45 seconds and logs nothing, and a wait of about 55 seconds until the reset is logged", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				resetOfOctoOrg := time.Now().Add(70 * time.Second)
				gitHub := gitHubOfPolledPayments().
					answerRateLimit(tokenOfOctoOrg, 5000, 1000, resetOfOctoOrg).
					answerInstallationToken(widgetsOfUmbrella.InstallationID, tokenOfUmbrella).
					answerRateLimit(tokenOfUmbrella, 5000, 1100, time.Now().Add(30*time.Minute))
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				install(t, dataFolder, widgetsOfUmbrella)

				run(t, board)

				require.Eventually(t, func() bool {
					return strings.Contains(log.String(), `level=WARN `+waitLine+` installation=52817394 calls_left=1000 reset=`+loggedTime(resetOfOctoOrg))
				}, 20*time.Second, 50*time.Millisecond)
				require.Never(t, func() bool { return strings.Contains(log.String(), "installation=61234567 calls_left=") }, 300*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("the next pass of an installation starts when its wait ends, also when the wait is longer than 15 seconds", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(36*time.Second))
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.timesOf(rateLimitRequest)) == 3 }, 45*time.Second, 50*time.Millisecond)
				readsOfTheRateLimit := gitHub.timesOf(rateLimitRequest)
				require.GreaterOrEqual(t, readsOfTheRateLimit[2].Sub(readsOfTheRateLimit[1]), 18*time.Second)
				require.Less(t, readsOfTheRateLimit[2].Sub(readsOfTheRateLimit[1]), 26*time.Second)
			})
		})

		t.Run("a pass in which GitHub answers 304 to each read of an installation counts no call for it, also when GitHub counts the reads of another installation, so the next pass starts 15 seconds after it ends, and the log tells no wait, although no call is left above the unused share", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(30*time.Minute)).
					answerInstallationToken(widgetsOfUmbrella.InstallationID, tokenOfUmbrella).
					answerRateLimit(tokenOfUmbrella, 5000, 5000, time.Now().Add(time.Hour))
				answerEachReadNotChanged(gitHub, paymentsOfOctoOrg, tokenOfOctoOrg)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				install(t, dataFolder, widgetsOfUmbrella)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.timesOf(rateLimitRequest)) == 6 }, 35*time.Second, 50*time.Millisecond)
				readsOfTheRateLimit := gitHub.timesOf(rateLimitRequest)
				require.GreaterOrEqual(t, readsOfTheRateLimit[4].Sub(readsOfTheRateLimit[3]), 14900*time.Millisecond)
				require.Less(t, readsOfTheRateLimit[4].Sub(readsOfTheRateLimit[3]), 20*time.Second)
				require.NotContains(t, log.String(), waitLine)
			})
		})

		t.Run("the calls of a pass are only those that GitHub counted during it, so after a pass that counted calls, a pass in which GitHub answers 304 to each read logs no wait, although no call is left above the unused share", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(30*time.Minute)).
					answerClosedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"closed-1"`).
					answerNotChanged(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `"`+addRetryToPayments.SHA+`"`).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-1"`).
					answerNotChanged(runsInProgressRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"in-progress-1"`).
					answerNotChanged(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfOctoOrg), `W/"closed-1"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 2 }, 20*time.Second, 50*time.Millisecond)
				require.Never(t, func() bool { return strings.Contains(log.String(), waitLine) }, 300*time.Millisecond, 10*time.Millisecond)
				require.Equal(t, []string{"", `"` + addRetryToPayments.SHA + `"`}, gitHub.ifNoneMatchOf(newestCommitOfPayments))
			})
		})

		t.Run("a pass whose read of the rate limit GitHub refuses ends its count, so the pass after it counts only its own calls, and a pass in which GitHub answers 304 to each read logs no wait, although no call is left above the unused share", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerClosedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"closed-1"`).
					answerWithHeader(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg)+` If-None-Match W/"newest-1"`, http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, http.Header{"Etag": {`W/"newest-2"`}}).
					answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"newest-2"`).
					answerNotChanged(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `"`+addRetryToPayments.SHA+`"`).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"open-1"`).
					answerNotChanged(runsInProgressRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"in-progress-1"`).
					answerNotChanged(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfOctoOrg), `W/"closed-1"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				gitHub.answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`)
				require.Eventually(t, func() bool { return strings.Contains(log.String(), unreadLine) }, 20*time.Second, 50*time.Millisecond)
				gitHub.answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(30*time.Minute))

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 3 }, 20*time.Second, 50*time.Millisecond)
				require.Never(t, func() bool { return strings.Contains(log.String(), waitLine) }, 300*time.Millisecond, 10*time.Millisecond)
				require.Equal(t, []string{"", `W/"newest-1"`, `W/"newest-2"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
			})
		})

		t.Run("the first read of a repository counts no call also when it comes after the first pass, for example after a used-up limit stopped the first pass before it", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerWithHeader(newestCommitRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"API rate limit exceeded for installation ID 52817394."}`, http.Header{
						"X-Ratelimit-Limit":     {"5000"},
						"X-Ratelimit-Remaining": {"0"},
						"X-Ratelimit-Reset":     {strconv.FormatInt(time.Now().Add(3*time.Second).Unix(), 10)},
					}).
					answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(30*time.Minute))
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				install(t, dataFolder, ledgerOfOctoOrg)

				run(t, board)
				requireLogged(t, log, usedUpLine)
				answerEachReadNotChanged(gitHub, ledgerOfOctoOrg, tokenOfOctoOrg)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 1 }, 20*time.Second, 50*time.Millisecond)
				require.Never(t, func() bool { return strings.Contains(log.String(), waitLine) }, 300*time.Millisecond, 10*time.Millisecond)
				require.Equal(t, []string{"GET https://api.github.com/repos/octo-org/payments/commits/HEAD"}, requestsOf(gitHub, "/repos/octo-org/payments/commits/HEAD"))
			})
		})

		t.Run("a wait of 45 seconds or less logs nothing", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerRateLimit(tokenOfOctoOrg, 5000, 1000, time.Now().Add(60*time.Second))
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, rateLimitRequest)) == 2 }, 20*time.Second, 50*time.Millisecond)
				require.Never(t, func() bool { return strings.Contains(log.String(), waitLine) }, 300*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("when GitHub refuses a read because an installation used up its limit, the pass reads no other repository of that installation, its next pass waits for the reset that GitHub gives while another installation goes on with its passes, and the log tells the installation and the time of the reset", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(20 * time.Minute)
				gitHub := gitHubOfPolledPayments().
					answerWithHeader(newestCommitRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"API rate limit exceeded for installation ID 52817394."}`, http.Header{
						"X-Ratelimit-Limit":     {"5000"},
						"X-Ratelimit-Remaining": {"0"},
						"X-Ratelimit-Reset":     {strconv.FormatInt(reset.Unix(), 10)},
					}).
					answerInstallationToken(widgetsOfUmbrella.InstallationID, tokenOfUmbrella).
					answerRateLimit(tokenOfUmbrella, 5000, 5000, time.Now().Add(time.Hour))
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				install(t, dataFolder, ledgerOfOctoOrg)
				install(t, dataFolder, widgetsOfUmbrella)

				run(t, board)

				requireLogged(t, log, `level=WARN `+usedUpLine+` installation=52817394 repository=octo-org/ledger until=`+loggedTime(reset))
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/repos/umbrella/widgets/")) > 0 }, 5*time.Second, 10*time.Millisecond)
				require.Never(t, func() bool {
					return len(requestsOf(gitHub, "/repos/octo-org/payments/")) > 0 || strings.Count(log.String(), usedUpLine) > 1
				}, 16*time.Second, 100*time.Millisecond)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/repos/umbrella/widgets/commits/HEAD")) >= 2 }, 5*time.Second, 10*time.Millisecond)
				require.NotContains(t, log.String(), `msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/ledger`)
			})
		})

		t.Run("a refused read of the rate limit is logged once while the reads fail, with the cause, and a pass with no wait before it waits 15 seconds", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answer(rateLimitRequest+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `level=WARN `+unreadLine+` installation=52817394 error="github.com answered 500: Server Error"`)
				require.Eventually(t, func() bool { return len(gitHub.timesOf(rateLimitRequest)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				readsOfTheRateLimit := gitHub.timesOf(rateLimitRequest)
				require.GreaterOrEqual(t, readsOfTheRateLimit[1].Sub(readsOfTheRateLimit[0]), 14900*time.Millisecond)
				require.Equal(t, 1, strings.Count(log.String(), unreadLine))
			})
		})
	})

	t.Run("mode", func(t *testing.T) {
		t.Run("a board with webhooks polls no repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
				log := &runningLog{}
				board := boardWithCommit(t, t.TempDir(), gitHub, log)

				run(t, board)

				requireLogged(t, log, `msg="the board listens"`)
				require.Never(t, func() bool { return len(requestsOf(gitHub, "/repos/")) > 0 }, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("a board in the poll mode polls nothing before the setup ends, and the log tells nothing of the poll", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`)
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
		})
	})

	t.Run("clients", func(t *testing.T) {
		t.Run("the poll asks GitHub for one installation token for the repository, for all the reads of a pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(deploy)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, deploy, `W/"jobs-of-deploy"`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, deploy.WorkflowPath, deployWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, "/contents/")) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, []string{"POST https://api.github.com/app/installations/52817394/access_tokens"}, requestsOf(gitHub, "/access_tokens"))
			})
		})

		t.Run("the worker and the poll keep changes of one repository at the same time, each through its own clients, and the newer state of each job stays", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				queued := recordedCI(createdAt)
				inProgress := queued
				inProgress.Status = "in_progress"
				startedBuild := completedBuild()
				startedBuild.Status, startedBuild.Conclusion, startedBuild.EndedAt = "in_progress", "", time.Time{}
				withStartedBuild := inProgress
				withStartedBuild.Jobs = []pipeline.Job{startedBuild}
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(inProgress)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, withStartedBuild, `W/"jobs-of-ci"`)
				delivered := recordedCI(createdAt)
				delivered.ID = 30433660
				delivered.URL = "https://github.com/octo-org/payments/actions/runs/30433660"
				delivered.Jobs = []pipeline.Job{{ID: 304336601, Name: "lint", Status: "queued", StartedAt: createdAt.Add(time.Minute)}}
				gitHub.answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, delivered, `W/"jobs-of-the-delivered-run"`)
				held := &holdingGitHub{gitHub: gitHub, held: "/actions/runs/30433642/jobs", arrived: make(chan struct{}), release: make(chan struct{})}
				board := pollingBoardWithCommit(t, dataFolder, &http.Client{Transport: held}, io.Discard)
				keepRun(t, dataFolder, queued)
				run(t, board)
				within(t, held.arrived)

				postRecorded(t, board, "delivery-1", "workflow_job", "workflow_job_completed.json")
				postRunWith(t, board, "delivery-2", "workflow_run_requested.json", map[string]any{"id": delivered.ID, "html_url": delivered.URL, "created_at": createdAt.Format(time.RFC3339)})
				requireNoDeliveryToWork(t, dataFolder)
				close(held.release)

				inProgress.Jobs = []pipeline.Job{completedBuild()}
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, jobsOfPayments(queued.ID))) == 1 }, 5*time.Second, 10*time.Millisecond)
				requireRuns(t, dataFolder, []pipeline.Run{inProgress, delivered})
				require.Len(t, requestsOf(gitHub, jobsOfPayments(delivered.ID)), 1)
				require.Len(t, requestsOf(gitHub, "/access_tokens"), 2)
			})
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
