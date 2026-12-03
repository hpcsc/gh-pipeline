//go:build unit

package poll_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

func TestRepositoryPoller(t *testing.T) {
	createdAt := fakeClockStart.Add(-time.Hour)
	ci := ciRunAt(30433642, createdAt)
	deploy := deployRunAt(30433650, createdAt)
	deployWorkflow := github.WorkflowFile{BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: "name: Deploy\non: push\njobs:\n  gate:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./gate\n  production:\n    needs: gate\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"}
	ofRetry := func(run pipeline.Run) github.RunOfCommit {
		return github.RunOfCommit{HeadSHA: addRetryToPayments.SHA, Run: run}
	}
	onBranch := func(sha, branch string, run pipeline.Run) github.RunOfCommit {
		run.HeadBranch = branch
		return github.RunOfCommit{HeadSHA: sha, Branch: branch, Run: run}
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
			answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg).
			answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`).
			answerNotChanged(deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), `W/"deployments-1"`)
	}
	deploymentsOfPayments := "GET https://api.github.com/repos/octo-org/payments/deployments?per_page=100"
	statusOfPayments := func(deploymentID int64) string {
		return fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/deployments/%d/statuses?per_page=1", deploymentID)
	}
	keepDeploymentLine := `msg="the poll cannot read a deploy job, or the commit, the runs or the commits behind of a live deployment, from GitHub, keeps the deployment, and marks the repository to backfill"`
	deploymentOf := func(id int64, environment, status string) pipeline.Deployment {
		deployment := pipeline.Deployment{ID: id, Environment: environment, SHA: addRetryToPayments.SHA, Ref: "main", CreatedAt: createdAt, Subject: addRetryToPayments.Subject}
		if status != "" {
			deployment.Status, deployment.StatusID, deployment.StatusAt = status, id+7, createdAt.Add(3*time.Minute)
		}
		return deployment
	}
	withStatus := func(deployment pipeline.Deployment, status string) pipeline.Deployment {
		deployment.Status, deployment.StatusID, deployment.StatusAt = status, deployment.ID+8, createdAt.Add(5*time.Minute)
		return deployment
	}
	keepDeployments := func(t *testing.T, dataFolder string, deployments ...pipeline.Deployment) {
		require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, deployments))
	}
	gitHubOfLocalPayments := func() *fakeGitHub {
		return newFakeGitHub().
			answerRateLimit(tokenOfTheSession, 5000, 5000, time.Now().Add(time.Hour)).
			answerNewestCommit(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA).
			answerPolledPullRequests(paymentsOfOctoOrg, tokenOfTheSession, `W/"open-1"`).
			answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-1"`).
			answerRunsInProgress(paymentsOfOctoOrg, tokenOfTheSession, `W/"in-progress-1"`).
			answerClosedPullRequests(paymentsOfOctoOrg, tokenOfTheSession, `W/"closed-1"`).
			answerDeployments(paymentsOfOctoOrg, tokenOfTheSession, `W/"deployments-1"`).
			answerNotChanged(deploymentsRequest(paymentsOfOctoOrg, tokenOfTheSession), `W/"deployments-1"`)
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

		t.Run("a run of a commit that the store does not hold keeps only its branch, a run that GitHub created before the days to keep runs keeps nothing, and the pass reads nothing of them", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ofAnotherCommit := onBranch("0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", "release/2.0", notCompleted(ciRunAt(30433700, createdAt)))
				old := onBranch(addRetryToPayments.SHA, "release/1.0", notCompleted(ciRunAt(30433710, time.Now().Add(-91*24*time.Hour))))
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofAnotherCommit, old)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Sleep(500 * time.Millisecond)
				requireOtherBranches(t, dataFolder, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt}})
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

		newRelease := onBranch("0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", "release/2.0", ciRunAt(30433700, createdAt.Add(time.Minute)))

		t.Run("in the poll mode, a run of the newest runs and a run of the runs in progress that a pass keeps each put their branch in the branch selector, with the time that GitHub created the run, also a run of a commit that the store does not hold", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				building := notCompleted(ci)
				building.HeadBranch = "hotfix/refunds"
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, newRelease).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`, onBranch(addRetryToPayments.SHA, "hotfix/refunds", building)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, building, `W/"jobs-of-ci"`)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, building)

				run(t, board)

				requireOtherBranches(t, dataFolder, []pipeline.Branch{
					{Name: "release/2.0", NewestRunAt: createdAt.Add(time.Minute)},
					{Name: "hotfix/refunds", NewestRunAt: createdAt},
				})
			})
		})

		t.Run("a pass whose answers give a run as the pass before gave it does not keep its branch again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, newRelease)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				run(t, board)
				requireOtherBranches(t, dataFolder, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt.Add(time.Minute)}})

				execute(t, asOperator(t, dataFolder), `DELETE FROM branches`)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)

				requireOtherBranches(t, dataFolder, nil)
			})
		})

		t.Run("in the local mode, a run that GitHub records after a pass puts its branch in the branch selector within the time of a pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments()
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				run(t, board)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(newestRunsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()

				gitHub.answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-2"`, newRelease)
				time.Sleep(15 * time.Second)

				requireOtherBranches(t, dataFolder, []pipeline.Branch{{Name: "release/2.0", NewestRunAt: createdAt.Add(time.Minute)}})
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

		t.Run("each run not completed among the newest runs gets the jobs of its last attempt, with no read of the run alone, and the store keeps each job at the newer state, a failed job with its failed step and its count of steps", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				endedCI := notCompleted(ci)
				endedCI.Jobs = []pipeline.Job{completed(endedCI.Jobs[0])}
				failedProduction := completed(deploy.Jobs[1])
				failedProduction.Conclusion = "failure"
				failedProduction.FailedStep, failedProduction.StepCount = pipeline.Step{Number: 4, Name: "Run ./deploy production"}, 6
				endedDeploy := deploy
				endedDeploy.Jobs = []pipeline.Job{deploy.Jobs[0], failedProduction}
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

	t.Run("deployments", func(t *testing.T) {
		t.Run("the first pass after a start reads the 100 newest deployments of the repository with no ETag, after each other read of the repository, and keeps each deployment that GitHub created while the board was stopped with its newest status, also one with no status", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := deploymentOf(41000, "production", "failure")
				failed := deploymentOf(41200, "production", "failure")
				withNoStatus := deploymentOf(41300, "staging", "")
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, withNoStatus, failed, held)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, held)

				run(t, board)

				requireDeployments(t, dataFolder, []pipeline.Deployment{withNoStatus, failed, held})
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(deploymentsOfPayments))
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(statusOfPayments(failed.ID)))
				requests := gitHub.requests()
				require.Greater(t, slices.Index(requests, deploymentsOfPayments), slices.Index(requests, closedPullRequestsOfPayments))
			})
		})

		t.Run("a listed deployment that the store does not hold is new only when it is newer than each deployment that the store holds for its environment, with no regard to the case of the name of the environment, and the pass reads the status of no other listed deployment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				newer := deploymentOf(41100, "production", "failure")
				newestHeld := deploymentOf(41000, "Production", "failure")
				betweenHeld := deploymentOf(40900, "production", "failure")
				olderHeld := deploymentOf(40800, "Production", "failure")
				heldStaging := deploymentOf(40500, "staging", "failure")
				olderStaging := deploymentOf(40400, "staging", "failure")
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, newer, newestHeld, betweenHeld, olderHeld, heldStaging, olderStaging)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, olderHeld, newestHeld, heldStaging)

				run(t, board)

				requireDeployments(t, dataFolder, []pipeline.Deployment{newer, newestHeld, olderHeld, heldStaging})
				require.Equal(t, []string{statusOfPayments(newer.ID)}, requestsOf(gitHub, "/statuses"))
			})
		})

		t.Run("for an environment of which the store holds no deployment, the pass keeps only the 10 newest listed deployments of that environment", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				var previews []pipeline.Deployment
				for n := range 12 {
					previews = append(previews, deploymentOf(int64(42012-n), "preview", "failure"))
				}
				stagings := []pipeline.Deployment{deploymentOf(41002, "staging", "failure"), deploymentOf(41001, "staging", "failure")}
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, slices.Concat(previews, stagings)...)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireDeployments(t, dataFolder, slices.Concat(previews[:10], stagings))
				require.Empty(t, requestsOf(gitHub, statusOfPayments(previews[10].ID)))
			})
		})

		t.Run("for an environment of which the store holds a deployment, the pass keeps each listed deployment newer than it, also more than 10", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := deploymentOf(42000, "production", "failure")
				var newer []pipeline.Deployment
				for n := range 11 {
					newer = append(newer, deploymentOf(int64(42011-n), "production", "failure"))
				}
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, append(newer, held)...)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, held)

				run(t, board)

				requireDeployments(t, dataFolder, append(newer, held))
			})
		})

		t.Run("the next pass asks for the deployments with the ETag of the answer before, and an answer of 304 keeps nothing, reads no status and logs no warning", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				failed := deploymentOf(41300, "staging", "failure")
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, failed)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(deploymentsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", `W/"deployments-1"`}, gitHub.ifNoneMatchOf(deploymentsOfPayments))
				require.Len(t, requestsOf(gitHub, statusOfPayments(failed.ID)), 1)
				require.NotContains(t, log.String(), "the poll cannot")
				requireDeployments(t, dataFolder, []pipeline.Deployment{failed})
			})
		})

		t.Run("a refused read of the status of an older new deployment keeps none of the answer, so that the next pass keeps each new deployment of it", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := deploymentOf(41000, "production", "failure")
				older := deploymentOf(41200, "production", "failure")
				newest := deploymentOf(41300, "production", "failure")
				gitHub := gitHubOfPolledPayments().
					answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, newest, older, held).
					answer(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, older.ID), http.StatusBadGateway, `{"message":"Bad Gateway"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, held)
				run(t, board)
				requireLogged(t, log, `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 502: Bad Gateway"`)
				synctest.Wait()
				require.Equal(t, []pipeline.Deployment{held}, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))

				gitHub.answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, "", older)

				requireDeploymentsWithin(t, dataFolder, []pipeline.Deployment{newest, older, held}, 20*time.Second)
			})
		})

		t.Run("an error of the store at the keep of an older new deployment leaves the newer ones of the answer to the next pass, which keeps each of them", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				held := deploymentOf(41000, "production", "failure")
				older := deploymentOf(41200, "production", "failure")
				newest := deploymentOf(41300, "production", "failure")
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, newest, older, held)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, held)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `CREATE TRIGGER refuse_older BEFORE INSERT ON deployments WHEN NEW.id = 41200 BEGIN SELECT RAISE(ABORT, 'the store refuses the deployment'); END`)
				run(t, board)
				requireLogged(t, log, `level=ERROR msg="the poll cannot use the store, ends the pass, and tries again in the next pass"`)
				synctest.Wait()

				execute(t, operator, `DROP TRIGGER refuse_older`)

				requireDeploymentsWithin(t, dataFolder, []pipeline.Deployment{newest, older, held}, 20*time.Second)
			})
		})

		upToDate := func(live pipeline.Deployment) pipeline.Deployment {
			live.Behind = &pipeline.CommitsBehind{Count: 0, OnBranch: true}
			return live
		}

		t.Run("a pass whose answer holds three new deployments of one environment with the status success keeps all three, oldest first, and the store holds each of them with its status", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				failedAfter := deploymentOf(41400, "production", "failure")
				newest := deploymentOf(41300, "production", "success")
				older := deploymentOf(41200, "Production", "success")
				oldest := deploymentOf(41100, "production", "success")
				staging := deploymentOf(41250, "staging", "failure")
				gitHub := gitHubOfPolledPayments().
					answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, failedAfter, newest, staging, older, oldest).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, newest.SHA).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, newest.SHA, newest.Ref, "identical", 0)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireDeployments(t, dataFolder, []pipeline.Deployment{failedAfter, upToDate(newest), staging, upToDate(older), upToDate(oldest)})
			})
		})

		t.Run("a repository whose deployments GitHub answers with 404 keeps no deployment, and the log tells no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answer(deploymentsRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusNotFound, `{"message":"Not Found"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, deploymentsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				require.NotContains(t, log.String(), "the poll cannot")
				require.Empty(t, deploymentsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
			})
		})

		t.Run("a pass that keeps a deployment sends an update to the open pages of its repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				failed := deploymentOf(41200, "production", "failure")
				gitHub := gitHubOfPolledPayments().answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, failed)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
				requireDeployments(t, dataFolder, []pipeline.Deployment{failed})
			})
		})

		t.Run("a refused read that the keep of a new live deployment needs keeps the deployment, marks the repository to backfill, the log names the repository and the cause, and the next pass asks with the ETag of the answer that the poll kept", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				live := deploymentOf(41200, "production", "success")
				gitHub := gitHubOfPolledPayments().
					answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, live).
					answer(fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=%s&per_page=100 Bearer %s", live.SHA, tokenOfOctoOrg), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(deploymentsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", `W/"deployments-1"`}, gitHub.ifNoneMatchOf(deploymentsOfPayments))
				require.Contains(t, log.String(), `level=WARN `+keepDeploymentLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				require.Contains(t, log.String(), `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				requireDeployments(t, dataFolder, []pipeline.Deployment{live})
			})
		})
	})

	t.Run("deployments not ended", func(t *testing.T) {
		t.Run("a pass reads the newest status of each deployment that the store holds with no status, or as queued or in progress, and of no deployment that ended with success, failure, error or inactive", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				notEnded := []pipeline.Deployment{deploymentOf(41700, "canary", ""), deploymentOf(41600, "sandbox", "queued"), deploymentOf(41500, "dev", "in_progress")}
				ended := []pipeline.Deployment{deploymentOf(41400, "qa", "inactive"), deploymentOf(41300, "preview", "error"), deploymentOf(41200, "staging", "failure"), deploymentOf(41100, "production", "success")}
				gitHub := gitHubOfPolledPayments()
				for _, deployment := range slices.Concat(notEnded, ended) {
					gitHub.answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, "", deployment)
				}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, slices.Concat(notEnded, ended)...)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, deploymentsOfPayments)) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.ElementsMatch(t, []string{statusOfPayments(41700), statusOfPayments(41600), statusOfPayments(41500)}, requestsOf(gitHub, "/statuses"))
			})
		})

		t.Run("the next pass asks for the status of each deployment not ended with the ETag of its answer before, and an unchanged status or an answer of 304 keeps nothing, sends no update and logs no warning", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				queued := deploymentOf(41600, "sandbox", "queued")
				inProgress := deploymentOf(41500, "dev", "in_progress")
				gitHub := gitHubOfPolledPayments().
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-of-sandbox"`, queued).
					answerNotChanged(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, queued.ID), `W/"status-of-sandbox"`).
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-of-dev"`, inProgress).
					answerNotChanged(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, inProgress.ID), `W/"status-of-dev"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, queued, inProgress)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(statusOfPayments(inProgress.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				require.Equal(t, []string{"", `W/"status-of-sandbox"`}, gitHub.ifNoneMatchOf(statusOfPayments(queued.ID)))
				require.Equal(t, []string{"", `W/"status-of-dev"`}, gitHub.ifNoneMatchOf(statusOfPayments(inProgress.ID)))
				require.Empty(t, updatesAfter(stream, startedAt))
				require.NotContains(t, log.String(), "the poll cannot")
				require.NotContains(t, log.String(), "only some deployments not ended")
				requireDeployments(t, dataFolder, []pipeline.Deployment{queued, inProgress})
			})
		})

		t.Run("a changed status goes to the keeper, which keeps it and sends an update to the open pages, and the next pass asks with the ETag of the changed answer", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				queued := deploymentOf(41600, "sandbox", "queued")
				started := withStatus(queued, "in_progress")
				gitHub := gitHubOfPolledPayments().
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-2"`, started).
					answerNotChanged(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, queued.ID), `W/"status-2"`)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, queued)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
				requireDeployments(t, dataFolder, []pipeline.Deployment{started})
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(statusOfPayments(queued.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				require.Equal(t, []string{"", `W/"status-2"`}, gitHub.ifNoneMatchOf(statusOfPayments(queued.ID)))
			})
		})

		t.Run("a new deployment that has not ended is followed from the next pass with the ETag of the read that kept it", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				withNoStatus := deploymentOf(41300, "staging", "")
				gitHub := gitHubOfPolledPayments().
					answerDeployments(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"deployments-1"`, withNoStatus).
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-of-a-new-deployment"`, withNoStatus).
					answerNotChanged(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, withNoStatus.ID), `W/"status-of-a-new-deployment"`)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(statusOfPayments(withNoStatus.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				require.Equal(t, []string{"", `W/"status-of-a-new-deployment"`}, gitHub.ifNoneMatchOf(statusOfPayments(withNoStatus.ID)))
				requireDeployments(t, dataFolder, []pipeline.Deployment{withNoStatus})
			})
		})

		t.Run("a deployment whose statuses GitHub answers with 404 is read no more until the next start, the log tells it once with the repository and the deployment, and the pass reads the other deployments not ended", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gone := deploymentOf(41600, "sandbox", "queued")
				inProgress := deploymentOf(41500, "dev", "in_progress")
				gitHub := gitHubOfPolledPayments().
					answer(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, gone.ID), http.StatusNotFound, `{"message":"Not Found"}`).
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-1"`, inProgress).
					answerNotChanged(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, inProgress.ID), `W/"status-1"`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, gone, inProgress)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(statusOfPayments(inProgress.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, statusOfPayments(gone.ID)), 1)
				require.Equal(t, 1, strings.Count(log.String(), `level=INFO msg="GitHub no longer gives the statuses of a deployment that the store holds as not ended, and the poll reads them no more" repository=octo-org/payments deployment=41600`), log.String())
				require.NotContains(t, log.String(), "the poll cannot read")
			})
		})

		t.Run("a refused read of the status of a deployment not ended keeps nothing, ends the reads of the repository for the pass with the warning of a repository that the poll cannot read, and the next pass asks for it again", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				refused := deploymentOf(41600, "sandbox", "queued")
				older := deploymentOf(41500, "dev", "in_progress")
				gitHub := gitHubOfPolledPayments().
					answer(deploymentStatusRequest(paymentsOfOctoOrg, tokenOfOctoOrg, refused.ID), http.StatusInternalServerError, `{"message":"Server Error"}`).
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, "", older)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, refused, older)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, statusOfPayments(refused.ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Contains(t, log.String(), `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"`)
				require.Empty(t, requestsOf(gitHub, statusOfPayments(older.ID)))
				require.Empty(t, requestsOf(gitHub, deploymentsOfPayments))
				requireDeployments(t, dataFolder, []pipeline.Deployment{refused, older})
			})
		})

		t.Run("a status that makes a deployment the live deployment of its environment sends an update to the open pages, and the keeper keeps its commit with its runs and its commits behind its branch", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				inProgress := deploymentOf(41500, "production", "in_progress")
				live := withStatus(inProgress, "success")
				live.Behind = &pipeline.CommitsBehind{Count: 0, OnBranch: true}
				gitHub := gitHubOfPolledPayments().
					answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"status-2"`, live).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, live.SHA, ci).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, live.SHA, ci.WorkflowPath, deployWorkflow).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, live.SHA, live.Ref, "identical", 0)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepDeployments(t, dataFolder, inProgress)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
				requireDeployments(t, dataFolder, []pipeline.Deployment{live})
				requireRuns(t, dataFolder, []pipeline.Run{ci})
			})
		})

		t.Run("a pass follows the 50 newest deployments not ended of a repository, and the log tells once that the poll leaves the others out", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				var withNoStatus []pipeline.Deployment
				for n := range 52 {
					withNoStatus = append(withNoStatus, deploymentOf(int64(43052-n), "preview", ""))
				}
				gitHub := gitHubOfPolledPayments()
				for _, deployment := range withNoStatus {
					gitHub.answerDeploymentStatus(paymentsOfOctoOrg, tokenOfOctoOrg, "", deployment)
				}
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepDeployments(t, dataFolder, withNoStatus...)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, statusOfPayments(withNoStatus[49].ID))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Empty(t, requestsOf(gitHub, statusOfPayments(withNoStatus[50].ID)))
				require.Empty(t, requestsOf(gitHub, statusOfPayments(withNoStatus[51].ID)))
				require.Equal(t, 1, strings.Count(log.String(), `level=WARN msg="the poll follows the statuses of only some deployments not ended of a repository: the newest first" repository=octo-org/payments followed=50 left_out=2`), log.String())
			})
		})
	})

	t.Run("branches of live deployments", func(t *testing.T) {
		newestOfRelease := "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"
		pushedToRelease := "1e2d3c4b5a6f7e8d9c0b1a2f3e4d5c6b7a8f9e0d"
		branchOfPayments := func(branch string) string {
			return "GET https://api.github.com/repos/octo-org/payments/commits/heads/" + branch
		}
		compareOfPayments := func(branch string) string {
			return fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s", addRetryToPayments.SHA, url.QueryEscape(branch))
		}
		keepBranchLine := `msg="the poll cannot read the commits behind of a live deployment of a branch whose newest commit changed from GitHub, keeps the commits behind before the change, and marks the repository to backfill"`
		liveOn := func(id int64, environment, branch string, behind int) pipeline.Deployment {
			live := deploymentOf(id, environment, "success")
			live.Ref, live.Behind = branch, &pipeline.CommitsBehind{Count: behind, OnBranch: true}
			return live
		}
		keepLive := func(t *testing.T, dataFolder string, deployments ...pipeline.Deployment) {
			keepDeployments(t, dataFolder, deployments...)
			for _, deployment := range deployments {
				if deployment.Behind != nil {
					require.NoError(t, storeIn(t, dataFolder).KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, deployment.ID, *deployment.Behind))
				}
			}
		}
		counted := func(deployment pipeline.Deployment, behind pipeline.CommitsBehind) pipeline.Deployment {
			deployment.Behind = &behind
			return deployment
		}

		t.Run("the first pass after a start reads the newest commit of each branch of a live deployment once, with no SHA before, and counts again the commits behind of each live deployment of that branch; it reads no branch of a live deployment with no count, from a tag, or of a deployment that is not live", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "release/1.2", 2)
				staging := liveOn(41400, "staging", "release/1.2", 2)
				fromATag := liveOn(41300, "qa", "refs/tags/v1.0.0", 0)
				withNoCount := deploymentOf(41200, "preview", "success")
				withNoCount.Ref = "feature/receipt"
				replaced := liveOn(41050, "production", "release/1.1", 4)
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2", newestOfRelease).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "release/1.2", "ahead", 3)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepLive(t, dataFolder, production, staging, fromATag, withNoCount, replaced)

				run(t, board)

				threeBehind := pipeline.CommitsBehind{Count: 3, OnBranch: true}
				requireDeployments(t, dataFolder, []pipeline.Deployment{counted(production, threeBehind), counted(staging, threeBehind), fromATag, withNoCount, replaced})
				require.Equal(t, []string{branchOfPayments("release/1.2")}, requestsOf(gitHub, "/commits/heads/"))
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(branchOfPayments("release/1.2")))
			})
		})

		t.Run("the next pass reads each branch with the SHA that the pass before read, and an answer of 304 counts nothing again and sends no update", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "release/1.2", 2)
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2", newestOfRelease).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2"), `"`+newestOfRelease+`"`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "release/1.2", "ahead", 2)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepLive(t, dataFolder, production)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)

				run(t, board)

				require.Eventually(t, func() bool { return len(requestsOf(gitHub, compareOfPayments("release/1.2"))) == 1 }, 5*time.Second, 10*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				afterTheFirstPass := time.Now()
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments("release/1.2"))) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				require.Equal(t, []string{"", `"` + newestOfRelease + `"`}, gitHub.ifNoneMatchOf(branchOfPayments("release/1.2")))
				require.Len(t, requestsOf(gitHub, compareOfPayments("release/1.2")), 1)
				require.Empty(t, updatesAfter(stream, afterTheFirstPass))
			})
		})

		t.Run("a push to the branch of a live deployment counts again its commits behind and shows the new count on the open pages within the time of a pass, and the next pass asks with the new SHA", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "release/1.2", 0)
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2", newestOfRelease).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "release/1.2", "identical", 0)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepLive(t, dataFolder, production)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				run(t, board)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, compareOfPayments("release/1.2"))) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				afterTheFirstPass := time.Now()

				gitHub.
					answerWithHeader(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2")+` If-None-Match "`+newestOfRelease+`"`, http.StatusOK, pushedToRelease, http.Header{"Etag": {`"` + pushedToRelease + `"`}}).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2"), `"`+pushedToRelease+`"`).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "release/1.2", "ahead", 1)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments("release/1.2"))) == 2 }, 20*time.Second, 50*time.Millisecond)
				requireUpdateWithin(t, stream, afterTheFirstPass, 20*time.Second)
				requireDeployments(t, dataFolder, []pipeline.Deployment{counted(production, pipeline.CommitsBehind{Count: 1, OnBranch: true})})
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments("release/1.2"))) == 3 }, 20*time.Second, 50*time.Millisecond)
				require.Equal(t, []string{"", `"` + newestOfRelease + `"`, `"` + pushedToRelease + `"`}, gitHub.ifNoneMatchOf(branchOfPayments("release/1.2")))
			})
		})

		t.Run("a branch that GitHub no longer holds counts again once, so that its rows show that the commit is not on the branch, and the poll reads it no more until the next start, and the log tells it once", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "feature/retry", 0)
				gitHub := gitHubOfPolledPayments().
					answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "feature/retry"), http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: heads/feature/retry","status":"422"}`).
					answer(compareOfPayments("feature/retry")+" Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepLive(t, dataFolder, production)

				run(t, board)

				requireDeployments(t, dataFolder, []pipeline.Deployment{counted(production, pipeline.CommitsBehind{Count: 0, OnBranch: false})})
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(deploymentsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, branchOfPayments("feature/retry")), 1)
				require.Len(t, requestsOf(gitHub, compareOfPayments("feature/retry")), 1)
				require.Equal(t, 1, strings.Count(log.String(), `level=INFO msg="GitHub no longer holds the branch of a live deployment, and the poll reads it no more" repository=octo-org/payments branch=feature/retry`), log.String())
				require.NotContains(t, log.String(), "the poll cannot")
				require.NotContains(t, log.String(), "only some branches")
			})
		})

		t.Run("a branch that GitHub no longer holds and whose compare GitHub refuses is read again in the next pass, so that its rows show that the commit is not on the branch once the compare succeeds", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "feature/retry", 0)
				gitHub := gitHubOfPolledPayments().
					answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "feature/retry"), http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: heads/feature/retry","status":"422"}`).
					answer(compareOfPayments("feature/retry")+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepLive(t, dataFolder, production)
				run(t, board)
				require.Eventually(t, func() bool { return len(requestsOf(gitHub, compareOfPayments("feature/retry"))) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()

				gitHub.answer(compareOfPayments("feature/retry")+" Bearer "+tokenOfOctoOrg, http.StatusNotFound, `{"message":"Not Found","status":"404"}`)

				requireDeploymentsWithin(t, dataFolder, []pipeline.Deployment{counted(production, pipeline.CommitsBehind{Count: 0, OnBranch: false})}, 20*time.Second)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(deploymentsOfPayments)) == 3 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, branchOfPayments("feature/retry")), 2)
				require.Equal(t, 1, strings.Count(log.String(), `msg="GitHub no longer holds the branch of a live deployment, and the poll reads it no more"`), log.String())
			})
		})

		t.Run("a refused read of the newest commit of a branch counts nothing again, ends the reads of the repository for the pass with the warning of a repository that the poll cannot read, and the next pass reads the branch again with no SHA before", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "release/1.2", 2)
				gitHub := gitHubOfPolledPayments().answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2"), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepLive(t, dataFolder, production)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments("release/1.2"))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", ""}, gitHub.ifNoneMatchOf(branchOfPayments("release/1.2")))
				require.Contains(t, log.String(), `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"`)
				require.Empty(t, requestsOf(gitHub, compareOfPayments("release/1.2")))
				require.Empty(t, requestsOf(gitHub, deploymentsOfPayments))
				requireDeployments(t, dataFolder, []pipeline.Deployment{production})
			})
		})

		t.Run("a refused compare that the new count needs keeps the count before, marks the repository to backfill, the log names the repository, the branch and the cause, and the next pass asks with the SHA that the poll kept", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				production := liveOn(41500, "production", "release/1.2", 2)
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2", newestOfRelease).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, "release/1.2"), `"`+newestOfRelease+`"`).
					answer(compareOfPayments("release/1.2")+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepLive(t, dataFolder, production)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments("release/1.2"))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", `"` + newestOfRelease + `"`}, gitHub.ifNoneMatchOf(branchOfPayments("release/1.2")))
				require.Equal(t, 1, strings.Count(log.String(), `level=WARN `+keepBranchLine+` repository=octo-org/payments branch=release/1.2 error="github.com answered 500: Server Error"`), log.String())
				require.Contains(t, log.String(), `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				requireDeployments(t, dataFolder, []pipeline.Deployment{production})
			})
		})

		t.Run("a pass reads at most 50 branches, those of the newest live deployments first, and the log tells once that the poll leaves the others out", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				var previewsOldestFirst []pipeline.Deployment
				for n := range 52 {
					previewsOldestFirst = append(previewsOldestFirst, liveOn(int64(44001+n), fmt.Sprintf("preview-%02d", n), fmt.Sprintf("preview/%02d", n), 0))
				}
				var newestOnMain []pipeline.Deployment
				for n := range 5 {
					newestOnMain = append(newestOnMain, liveOn(int64(44101+n), fmt.Sprintf("main-%d", n), "main", 0))
				}
				gitHub := gitHubOfPolledPayments()
				for _, live := range slices.Concat(previewsOldestFirst, newestOnMain[:1]) {
					gitHub.
						answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, live.Ref, newestOfRelease).
						answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, live.Ref), `"`+newestOfRelease+`"`).
						answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, live.Ref, "identical", 0)
				}
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepLive(t, dataFolder, slices.Concat(previewsOldestFirst, newestOnMain)...)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(previewsOldestFirst[3].Ref))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, branchOfPayments("main")), 2)
				require.Empty(t, requestsOf(gitHub, branchOfPayments(previewsOldestFirst[0].Ref)))
				require.Empty(t, requestsOf(gitHub, branchOfPayments(previewsOldestFirst[1].Ref)))
				require.Empty(t, requestsOf(gitHub, branchOfPayments(previewsOldestFirst[2].Ref)))
				require.Equal(t, 1, strings.Count(log.String(), `level=WARN msg="the poll reads only some branches of the live deployments of a repository: those of the newest live deployments first" repository=octo-org/payments read=50 left_out=3`), log.String())
			})
		})
	})

	t.Run("backfilled branches", func(t *testing.T) {
		release := pipeline.Branch{Name: "release/1.2", NewestRunAt: createdAt}
		cutRelease := pipeline.Commit{SHA: "9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d", Subject: "Cut release 1.2", Author: "Grace Hopper", CommittedAt: createdAt.Add(-time.Hour), Parents: []string{addRetryToPayments.SHA}}
		fixRelease := pipeline.Commit{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix the refund of release 1.2", Author: "Mona Lisa", CommittedAt: createdAt.Add(-30 * time.Minute), Parents: []string{cutRelease.SHA}}
		ciOfTheFix := ciRunAt(30600002, createdAt)
		ciWorkflow := github.WorkflowFile{BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"}
		branchOfPayments := func(branch string) string {
			return "GET https://api.github.com/repos/octo-org/payments/commits/heads/" + branch
		}
		compareOfTheFix := fmt.Sprintf("GET https://api.github.com/repos/octo-org/payments/compare/%s...%s", cutRelease.SHA, fixRelease.SHA)
		keepBranchPushLine := `msg="the poll cannot read the commits of a push to a backfilled branch from GitHub, keeps none of them, and marks the branch to backfill"`
		answerTheFix := func(gitHub *fakeGitHub, token string) *fakeGitHub {
			return gitHub.
				answerCompare(paymentsOfOctoOrg, token, cutRelease.SHA, fixRelease.SHA, fixRelease).
				answerRuns(paymentsOfOctoOrg, token, fixRelease.SHA, ciOfTheFix).
				answerWorkflowFile(paymentsOfOctoOrg, token, fixRelease.SHA, ciOfTheFix.WorkflowPath, ciWorkflow)
		}
		gitHubOfTheFix := func() *fakeGitHub {
			return answerTheFix(gitHubOfPolledPayments(), tokenOfOctoOrg).
				answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, fixRelease.SHA).
				answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), `"`+fixRelease.SHA+`"`)
		}
		keepBackfilledBranch := func(t *testing.T, dataFolder string, branch pipeline.Branch, commit pipeline.Commit) {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{branch}))
			require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, branch.Name))
			require.NoError(t, opened.KeepBranchCommit(context.Background(), paymentsOfOctoOrg.ID, branch.Name, commit, nil, nil))
			require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, branch.Name, time.Now(), []string{commit.SHA}))
		}
		branchCommitsIn := func(t *testing.T, dataFolder, branch string) []pipeline.Commit {
			commits, err := storeIn(t, dataFolder).BranchCommits(context.Background(), paymentsOfOctoOrg.ID, branch, math.MaxInt)
			require.NoError(t, err)
			return commits
		}
		requireBranchCommitsWithin := func(t *testing.T, dataFolder, branch string, expected []pipeline.Commit, longest time.Duration) {
			opened := storeIn(t, dataFolder)
			assert.Eventually(t, func() bool {
				commits, err := opened.BranchCommits(context.Background(), paymentsOfOctoOrg.ID, branch, math.MaxInt)
				return err == nil && assert.ObjectsAreEqual(expected, commits)
			}, longest, 10*time.Millisecond)
			require.Equal(t, expected, branchCommitsIn(t, dataFolder, branch))
		}

		t.Run("the first pass after a start reads the newest commit of each backfilled branch once, with no SHA before, and keeps the push from the newest commit of the branch that the store holds, with the runs, jobs and workflow files of its newest commit, and the open pages get an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheFix()
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 5*time.Second)
				opened := storeIn(t, dataFolder)
				require.Equal(t, []pipeline.Run{ciOfTheFix}, runsIn(t, opened, paymentsOfOctoOrg, fixRelease.SHA))
				require.Equal(t, github.WorkflowFiles{ciOfTheFix.WorkflowPath: ciWorkflow}, workflowFilesIn(t, opened, paymentsOfOctoOrg, fixRelease.SHA))
				require.Equal(t, []pipeline.Commit{addRetryToPayments}, commitsIn(t, opened, paymentsOfOctoOrg))
				requireUpdateWithin(t, stream, startedAt, 2*time.Second)
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(branchOfPayments(release.Name)))
				require.NotContains(t, log.String(), "only some backfilled branches")
			})
		})

		t.Run("a backfilled branch of which the store holds no commit, such as a name of which GitHub held no branch at its backfill, keeps the newest commit alone, with its runs", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, fixRelease.SHA).
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, fixRelease).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, fixRelease.SHA, ciOfTheFix).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, fixRelease.SHA, ciOfTheFix.WorkflowPath, ciWorkflow)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{release}))
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, release.Name))
				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, release.Name, time.Now(), nil))

				run(t, board)

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{{SHA: fixRelease.SHA, Subject: fixRelease.Subject}}, 5*time.Second)
				require.Equal(t, []pipeline.Run{ciOfTheFix}, runsIn(t, opened, paymentsOfOctoOrg, fixRelease.SHA))
				require.Empty(t, requestsOf(gitHub, "/compare/"))
			})
		})

		t.Run("a newest commit that the store holds as the newest commit of the branch keeps nothing and reads no compare, and the next pass reads the branch with that SHA, and an answer of 304 keeps nothing and sends no update", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, cutRelease.SHA).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), `"`+cutRelease.SHA+`"`)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				startedAt := time.Now()

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 2 }, 20*time.Second, 50*time.Millisecond)
				time.Sleep(1500 * time.Millisecond)
				require.Equal(t, []string{"", `"` + cutRelease.SHA + `"`}, gitHub.ifNoneMatchOf(branchOfPayments(release.Name)))
				require.Empty(t, requestsOf(gitHub, "/compare/"))
				require.Empty(t, updatesAfter(stream, startedAt))
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, release.Name))
			})
		})

		t.Run("a push to a backfilled branch after a pass shows on the open pages within the time of a pass, and the next pass asks with the new SHA", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := answerTheFix(gitHubOfPolledPayments(), tokenOfOctoOrg).
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, cutRelease.SHA)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				run(t, board)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				afterTheFirstPass := time.Now()

				gitHub.
					answerWithHeader(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name)+` If-None-Match "`+cutRelease.SHA+`"`, http.StatusOK, fixRelease.SHA, http.Header{"Etag": {`"` + fixRelease.SHA + `"`}}).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), `"`+fixRelease.SHA+`"`)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 2 }, 20*time.Second, 50*time.Millisecond)
				requireUpdateWithin(t, stream, afterTheFirstPass, 20*time.Second)
				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 5*time.Second)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 3 }, 20*time.Second, 50*time.Millisecond)
				require.Equal(t, []string{"", `"` + cutRelease.SHA + `"`, `"` + fixRelease.SHA + `"`}, gitHub.ifNoneMatchOf(branchOfPayments(release.Name)))
			})
		})

		t.Run("a backfilled branch that is also the branch of a live deployment is read once in a pass, and its new SHA keeps the push and counts again the commits behind of the live deployment", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheFix().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, release.Name, "ahead", 3)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)
				live := deploymentOf(41500, "production", "success")
				live.Ref = release.Name
				keepDeployments(t, dataFolder, live)
				require.NoError(t, storeIn(t, dataFolder).KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, live.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true}))

				run(t, board)

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 5*time.Second)
				live.Behind = &pipeline.CommitsBehind{Count: 3, OnBranch: true}
				requireDeployments(t, dataFolder, []pipeline.Deployment{live})
				require.Len(t, requestsOf(gitHub, branchOfPayments(release.Name)), 1)
			})
		})

		t.Run("a backfilled branch that became the default branch keeps no push as a backfilled branch, also when it is the branch of a live deployment, so its new SHA reads only the commits behind", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "main", fixRelease.SHA).
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, cutRelease.SHA, fixRelease.SHA, fixRelease).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "main", "ahead", 2)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepBackfilledBranch(t, dataFolder, pipeline.Branch{Name: "main", NewestRunAt: createdAt}, cutRelease)
				require.NoError(t, storeIn(t, dataFolder).KeepDefaultBranch(context.Background(), paymentsOfOctoOrg.ID, "main"))
				live := deploymentOf(41500, "production", "success")
				keepDeployments(t, dataFolder, live)
				require.NoError(t, storeIn(t, dataFolder).KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, live.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true}))

				run(t, board)

				live.Behind = &pipeline.CommitsBehind{Count: 2, OnBranch: true}
				requireDeployments(t, dataFolder, []pipeline.Deployment{live})
				synctest.Wait()
				require.Empty(t, requestsOf(gitHub, compareOfTheFix))
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, "main"))
			})
		})

		t.Run("a backfilled branch that GitHub no longer holds is read no more until the next start, and the log tells it once", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().
					answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: heads/release/1.2","status":"422"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(deploymentsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, branchOfPayments(release.Name)), 1)
				require.Equal(t, 1, strings.Count(log.String(), `level=INFO msg="GitHub no longer holds a backfilled branch, and the poll reads it no more" repository=octo-org/payments branch=release/1.2`), log.String())
				require.NotContains(t, log.String(), "the poll cannot")
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, release.Name))
			})
		})

		t.Run("a refused read of the newest commit of a backfilled branch keeps nothing, ends the reads of the repository for the pass with the warning of a repository that the poll cannot read, and the next pass reads the branch again with no SHA before", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments().answer(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []string{"", ""}, gitHub.ifNoneMatchOf(branchOfPayments(release.Name)))
				require.Contains(t, log.String(), `level=WARN msg="the poll cannot read a repository from GitHub, and reads it again in the next pass" repository=octo-org/payments error="github.com answered 500: Server Error"`)
				require.Empty(t, requestsOf(gitHub, deploymentsOfPayments))
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, release.Name))
			})
		})

		t.Run("a refused compare of a push to a backfilled branch keeps no commit of the push, marks the branch to backfill, and the log names the repository, the branch and the cause", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheFix().answer(compareOfTheFix+" Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)

				run(t, board)

				requireLogged(t, log, `level=WARN `+keepBranchPushLine+` repository=octo-org/payments branch=release/1.2 error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a branch stopped, and starts again within an hour" repository=octo-org/payments branch=release/1.2`)
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, release.Name))
				held, found, err := storeIn(t, dataFolder).Branch(context.Background(), paymentsOfOctoOrg.ID, release.Name)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, store.HeldBranch{ToBackfill: true, Backfilled: true}, held)
				repositories, err := storeIn(t, dataFolder).RepositoriesToBackfill(context.Background())
				require.NoError(t, err)
				require.Empty(t, repositories)
			})
		})

		t.Run("a backfilled branch of a live deployment that waits for its backfill again keeps, at the first pass after that backfill, the push that came while it waited", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := answerTheFix(gitHubOfPolledPayments(), tokenOfOctoOrg).
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, cutRelease.SHA).
					answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, release.Name, "ahead", 2)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)
				live := deploymentOf(41500, "production", "success")
				live.Ref = release.Name
				keepDeployments(t, dataFolder, live)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, live.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true}))
				run(t, board)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, release.Name))
				gitHub.
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name, fixRelease.SHA).
					answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, release.Name), `"`+fixRelease.SHA+`"`)
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(release.Name))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Equal(t, []pipeline.Commit{cutRelease}, branchCommitsIn(t, dataFolder, release.Name))

				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, release.Name, time.Now(), []string{cutRelease.SHA}))

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 20*time.Second)
			})
		})

		t.Run("a branch of a live deployment that the poll reads while the branch waits for its backfill keeps, at the first pass after its backfill, the push that came during the backfill", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfTheFix().answerCommitsBehind(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, release.Name, "ahead", 2)
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.KeepBranches(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Branch{release}))
				require.NoError(t, opened.MarkBranchToBackfill(context.Background(), paymentsOfOctoOrg.ID, release.Name))
				require.NoError(t, opened.KeepBranchCommit(context.Background(), paymentsOfOctoOrg.ID, release.Name, cutRelease, nil, nil))
				live := deploymentOf(41500, "production", "success")
				live.Ref = release.Name
				keepDeployments(t, dataFolder, live)
				require.NoError(t, opened.KeepCommitsBehind(context.Background(), paymentsOfOctoOrg.ID, live.ID, pipeline.CommitsBehind{Count: 1, OnBranch: true}))
				run(t, board)
				require.Eventually(t, func() bool { return slices.Contains(gitHub.ifNoneMatchOf(branchOfPayments(release.Name)), "") }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()

				require.NoError(t, opened.MarkBranchBackfilled(context.Background(), paymentsOfOctoOrg.ID, release.Name, time.Now(), []string{cutRelease.SHA}))

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 20*time.Second)
			})
		})

		t.Run("a pass reads at most 50 backfilled branches, those with the newest runs first, and the log tells once that the poll leaves the others out", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPolledPayments()
				var oldestFirst []pipeline.Branch
				for n := range 51 {
					branch := pipeline.Branch{Name: fmt.Sprintf("preview/%02d", n), NewestRunAt: createdAt.Add(time.Duration(n) * time.Minute)}
					oldestFirst = append(oldestFirst, branch)
					gitHub.
						answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfOctoOrg, branch.Name, cutRelease.SHA).
						answerNotChanged(newestCommitOfBranchRequest(paymentsOfOctoOrg, tokenOfOctoOrg, branch.Name), `"`+cutRelease.SHA+`"`)
				}
				log := &runningLog{}
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), log)
				for _, branch := range oldestFirst {
					keepBackfilledBranch(t, dataFolder, branch, cutRelease)
				}

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(branchOfPayments(oldestFirst[1].Name))) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				require.Len(t, requestsOf(gitHub, branchOfPayments(oldestFirst[50].Name)), 2)
				require.Len(t, requestsOf(gitHub, branchOfPayments(oldestFirst[1].Name)), 2)
				require.Empty(t, requestsOf(gitHub, branchOfPayments(oldestFirst[0].Name)))
				require.Equal(t, 1, strings.Count(log.String(), `level=WARN msg="the poll reads only some backfilled branches of a repository: those with the newest runs first" repository=octo-org/payments read=50 left_out=1`), log.String())
			})
		})

		storeErrors := []struct {
			name    string
			refuse  string
			restore string
		}{
			{name: "the read of the backfilled branches", refuse: `ALTER TABLE branches RENAME TO branches_aside`, restore: `ALTER TABLE branches_aside RENAME TO branches`},
			{name: "the read of the newest commit of the branch", refuse: `UPDATE commits SET committed_at = 'the morning of the cut' WHERE sha = '` + cutRelease.SHA + `'`, restore: `UPDATE commits SET committed_at = '1999-12-31T22:00:00.000000000Z' WHERE sha = '` + cutRelease.SHA + `'`},
			{name: "the keep of the push", refuse: `CREATE TRIGGER refuse BEFORE INSERT ON branch_commits BEGIN SELECT RAISE(ABORT, 'the store refuses commits of a branch'); END`, restore: `DROP TRIGGER refuse`},
		}
		for _, storeError := range storeErrors {
			t.Run("an error of the store at "+storeError.name+" ends the pass with the line of a store error, and a pass after the store works again keeps the push", func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := pollingBoardWithCommit(t, dataFolder, gitHubOfTheFix().httpClient(), log)
					keepBackfilledBranch(t, dataFolder, release, cutRelease)
					operator := asOperator(t, dataFolder)
					_, err := operator.Exec(storeError.refuse)
					require.NoError(t, err)

					run(t, board)

					requireLogged(t, log, `level=ERROR msg="the poll cannot use the store, ends the pass, and tries again in the next pass"`)
					_, err = operator.Exec(storeError.restore)
					require.NoError(t, err)
					requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 20*time.Second)
				})
			})
		}

		t.Run("in the local mode, the first pass reads each backfilled branch with the token of the gh session, and keeps the push", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := answerTheFix(gitHubOfLocalPayments(), tokenOfTheSession).
					answerNewestCommitOfBranch(paymentsOfOctoOrg, tokenOfTheSession, release.Name, fixRelease.SHA)
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepBackfilledBranch(t, dataFolder, release, cutRelease)

				run(t, board)

				requireBranchCommitsWithin(t, dataFolder, release.Name, []pipeline.Commit{fixRelease, cutRelease}, 5*time.Second)
				require.Equal(t, []pipeline.Run{ciOfTheFix}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, fixRelease.SHA))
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
				require.Equal(t, []string{"", `W/"deployments-1"`}, gitHub.ifNoneMatchOf(deploymentsOfPayments))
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
		t.Run("a changed answer of the newest runs or of the jobs of a run that holds only what the store holds, the creation time, the failed step and the count of steps of each job included, keeps nothing and sends no update", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				heldDeploy := deploy
				heldDeploy.Jobs = nil
				for _, job := range deploy.Jobs {
					job.CreatedAt = job.StartedAt.Add(-4 * time.Second)
					heldDeploy.Jobs = append(heldDeploy.Jobs, job)
				}
				heldDeploy.Jobs[0].StepCount = 3
				failedProduction := completed(heldDeploy.Jobs[1])
				failedProduction.Conclusion = "failure"
				failedProduction.FailedStep, failedProduction.StepCount = pipeline.Step{Number: 4, Name: "Run ./deploy production"}, 6
				heldDeploy.Jobs[1] = failedProduction
				gitHub := gitHubOfPolledPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, ofRetry(ci), ofRetry(deploy)).
					answerWithHeader(newestRunsRequest(paymentsOfOctoOrg, tokenOfOctoOrg)+` If-None-Match W/"newest-1"`, http.StatusOK, mustJSON(map[string]any{"total_count": 2, "workflow_runs": []any{runJSON(ofRetry(ci)), runJSON(ofRetry(deploy))}}), http.Header{"Etag": {`W/"newest-2"`}}).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, heldDeploy, `W/"jobs-1"`)
				gitHub.answerWithHeader(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID)+` If-None-Match W/"jobs-1"`, http.StatusOK, gitHub.answers[jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, deploy.ID)].body, http.Header{"Etag": {`W/"jobs-2"`}})
				board := pollingBoardWithCommit(t, dataFolder, gitHub.httpClient(), io.Discard)
				keepRun(t, dataFolder, ci)
				keepRun(t, dataFolder, heldDeploy)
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
				requireRuns(t, dataFolder, []pipeline.Run{ci, heldDeploy})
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
		ledgerDeployment := pipeline.Deployment{ID: 52100, Environment: "production", SHA: ledgerCommit.SHA, Ref: "main", CreatedAt: createdAt, Status: "failure", StatusID: 52107, StatusAt: createdAt.Add(time.Minute)}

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
			{
				name: "a refusal of the deployments",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun, `W/"jobs-of-ledger"`).
						answer(deploymentsRequest(ledgerOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
				},
				cause: `error="github.com answered 403: Resource not accessible by integration"`,
			},
			{
				name: "a refusal of the status of a new deployment",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestRuns(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"newest-of-ledger"`, ofLedger(ledgerRun)).
						answerJobsOf(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerRun, `W/"jobs-of-ledger"`).
						answerDeployments(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"deployments-of-ledger"`, ledgerDeployment).
						answer(deploymentStatusRequest(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerDeployment.ID), http.StatusBadGateway, `{"message":"Bad Gateway"}`)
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
			{
				name: "a keep of a changed status of a deployment not ended",
				answer: func(gitHub *fakeGitHub) {
					started := ledgerDeployment
					started.Status, started.StatusID = "in_progress", ledgerDeployment.StatusID+1
					gitHub.answerDeploymentStatus(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"status-of-ledger"`, started)
				},
				hold: func(t *testing.T, dataFolder string) {
					queued := ledgerDeployment
					queued.Status = "queued"
					require.NoError(t, storeIn(t, dataFolder).KeepDeployments(context.Background(), ledgerOfOctoOrg.ID, []pipeline.Deployment{queued}))
				},
				change: `CREATE TRIGGER refuse_deployments BEFORE UPDATE ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses deployments'); END`,
			},
			{
				name: "a keep of the commits behind of a branch whose newest commit changed",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerNewestCommitOfBranch(ledgerOfOctoOrg, tokenOfOctoOrg, "release/1.2", ledgerCommit.SHA).
						answerCommitsBehind(ledgerOfOctoOrg, tokenOfOctoOrg, ledgerCommit.SHA, "release/1.2", "ahead", 1)
				},
				hold: func(t *testing.T, dataFolder string) {
					live := ledgerDeployment
					live.Status, live.Ref = "success", "release/1.2"
					opened := storeIn(t, dataFolder)
					require.NoError(t, opened.KeepDeployments(context.Background(), ledgerOfOctoOrg.ID, []pipeline.Deployment{live}))
					require.NoError(t, opened.KeepCommitsBehind(context.Background(), ledgerOfOctoOrg.ID, live.ID, pipeline.CommitsBehind{Count: 0, OnBranch: true}))
				},
				change: `CREATE TRIGGER refuse_deployments BEFORE UPDATE ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses deployments'); END`,
			},
			{
				name:   "a read of the deployments",
				answer: func(gitHub *fakeGitHub) {},
				change: `ALTER TABLE deployments RENAME TO deployments_aside`,
			},
			{
				name: "a keep of a new deployment",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answerDeployments(ledgerOfOctoOrg, tokenOfOctoOrg, `W/"deployments-of-ledger"`, ledgerDeployment)
				},
				change: `CREATE TRIGGER refuse_deployments BEFORE INSERT ON deployments BEGIN SELECT RAISE(ABORT, 'the store refuses deployments'); END`,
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
				deploymentsRequest(repository, token),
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

		localWaitLine := `msg="the poll waits more than 45 seconds before its next pass to stay within the part of the rate limit of the token that the board uses, so a change can take more than 60 seconds to show"`

		t.Run("in the local mode, the poll leaves one half of the limit of the token unused: a second pass that counts 5 calls and leaves 10 calls above one half of a limit of 5000 waits half of the time to the reset, and the log names the host of the token, the calls left and the time of the reset, and no installation", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(10 * time.Minute)
				gitHub := gitHubOfLocalPayments().answerRateLimit(tokenOfTheSession, 5000, 2510, reset)
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.timesOf(newestCommitOfPayments)) == 3 }, 10*time.Minute, time.Second)
				passes := gitHub.timesOf(newestCommitOfPayments)
				require.Equal(t, []time.Duration{15 * time.Second, 292500 * time.Millisecond}, []time.Duration{passes[1].Sub(passes[0]), passes[2].Sub(passes[1])})
				require.Contains(t, log.String(), `level=WARN `+localWaitLine+` host=github.com calls_left=2510 reset=`+loggedTime(reset)+` wait=4m53s`)
				require.NotContains(t, log.String(), "installation=")
			})
		})

		for _, start := range []struct {
			callsLeft  int
			countedMin int
		}{
			{callsLeft: 5000, countedMin: 2400},
			{callsLeft: 3000, countedMin: 400},
			{callsLeft: 1000, countedMin: 25},
		} {
			t.Run(fmt.Sprintf("in the local mode, with a limit of 5000 and 5 active repositories, the poll counts at most 2500 calls in the hour to the reset from %d calls left at its start, and spends the calls left above one half", start.callsLeft), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					repositories := []github.Repository{
						paymentsOfOctoOrg,
						ledgerOfOctoOrg,
						{ID: 718302601, Owner: "octo-org", Name: "invoices"},
						{ID: 718302644, Owner: "octo-org", Name: "refunds"},
						{ID: 718302690, Owner: "octo-org", Name: "statements"},
					}
					fake := newFakeGitHub()
					for _, repository := range repositories {
						fake.
							answerNewestCommit(repository, tokenOfTheSession, addRetryToPayments.SHA).
							answerPolledPullRequests(repository, tokenOfTheSession, `W/"open-1"`).
							answerNewestRuns(repository, tokenOfTheSession, `W/"newest-1"`).
							answerRunsInProgress(repository, tokenOfTheSession, `W/"in-progress-1"`).
							answerClosedPullRequests(repository, tokenOfTheSession, `W/"closed-1"`).
							answerDeployments(repository, tokenOfTheSession, `W/"deployments-1"`).
							answerNotChanged(deploymentsRequest(repository, tokenOfTheSession), `W/"deployments-1"`)
					}
					reset := time.Now().Add(time.Hour)
					gitHub := &gitHubOfOneLimit{gitHub: fake, limit: 5000, callsLeftAtStart: start.callsLeft, reset: reset}
					board := localPollingBoardOf(t, dataFolder, gitHub, io.Discard, repositories...)

					run(t, board)
					time.Sleep(time.Hour)
					synctest.Wait()

					counted := gitHub.countedBefore(reset)
					require.LessOrEqual(t, counted, 2500)
					require.GreaterOrEqual(t, counted, start.countedMin)
				})
			})
		}

		t.Run("in the local mode, the line of a read that a rate limit refuses names the host of the token, the repository, the time of the end of the refusal and its cause, and no installation", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(20 * time.Minute)
				gitHub := gitHubOfLocalPayments().answerWithHeader(newestCommitRequest(paymentsOfOctoOrg, tokenOfTheSession), http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567."}`, http.Header{
					"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
				})
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal" host=github.com repository=octo-org/payments until=`+loggedTime(reset)+` error="the token used up a rate limit of GitHub`)
				require.NotContains(t, log.String(), "installation=")
			})
		})

		t.Run("in the local mode, the line of a rate limit that the poll cannot read names the host of the token and the cause, and no installation", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().answer(rateLimitRequest+" Bearer "+tokenOfTheSession, http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the poll cannot read the rate limit of the token from GitHub, and waits as long as after the pass before" host=github.com error="github.com answered 500: Server Error"`)
				require.NotContains(t, log.String(), "installation=")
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

		t.Run("in the local mode, the first pass at start reads the repository of the store with the token of the gh session and the reads of the poll mode, and the next pass reads it again 15 seconds after the first ends, with the ETag of each answer before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-1"`, ofRetry(ci)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfTheSession, ci, `W/"jobs-of-ci"`).
					answerNotChanged(newestCommitRequest(paymentsOfOctoOrg, tokenOfTheSession), `"`+addRetryToPayments.SHA+`"`).
					answerNotChanged(polledPullRequestsRequest(paymentsOfOctoOrg, tokenOfTheSession), `W/"open-1"`).
					answerNotChanged(newestRunsRequest(paymentsOfOctoOrg, tokenOfTheSession), `W/"newest-1"`).
					answerNotChanged(runsInProgressRequest(paymentsOfOctoOrg, tokenOfTheSession), `W/"in-progress-1"`).
					answerNotChanged(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(paymentsOfOctoOrg), tokenOfTheSession), `W/"closed-1"`)
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)
				keepRun(t, dataFolder, notCompleted(ci))

				run(t, board)

				requireRuns(t, dataFolder, []pipeline.Run{ci})
				require.Eventually(t, func() bool { return len(gitHub.ifNoneMatchOf(closedPullRequestsOfPayments)) == 2 }, 20*time.Second, 50*time.Millisecond)
				synctest.Wait()
				readsOfTheNewestRuns := gitHub.timesOf(newestRunsOfPayments)
				require.GreaterOrEqual(t, readsOfTheNewestRuns[1].Sub(readsOfTheNewestRuns[0]), 14900*time.Millisecond)
				require.Less(t, readsOfTheNewestRuns[1].Sub(readsOfTheNewestRuns[0]), 20*time.Second)
				require.Equal(t, []string{"", `"` + addRetryToPayments.SHA + `"`}, gitHub.ifNoneMatchOf(newestCommitOfPayments))
				require.Equal(t, []string{"", `W/"open-1"`}, gitHub.ifNoneMatchOf(polledPullRequestsOfPayments))
				require.Equal(t, []string{"", `W/"newest-1"`}, gitHub.ifNoneMatchOf(newestRunsOfPayments))
				require.Equal(t, []string{"", `W/"in-progress-1"`}, gitHub.ifNoneMatchOf(runsInProgressOfPayments))
				require.Equal(t, []string{"", `W/"closed-1"`}, gitHub.ifNoneMatchOf(closedPullRequestsOfPayments))
				require.Equal(t, []string{""}, gitHub.ifNoneMatchOf(jobsOfPayments(ci.ID)))
				require.NotContains(t, log.String(), "the poll cannot")
			})
		})

		t.Run("in the local mode, a new run, a new job, a push to the default branch and a new pull request that GitHub records after a pass show on the open page of the repository within 60 seconds, and the page gets an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				logRetry := pipeline.Commit{SHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", Subject: "Log the retry of the payment client", Author: "Mona Lisa", CommittedAt: addRetryToPayments.CommittedAt.Add(time.Minute), Parents: []string{addRetryToPayments.SHA}}
				receiptHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				receipt := pipeline.PullRequest{Number: 61, Title: "Send the refund receipt by email", URL: "https://github.com/octo-org/payments/pull/61", HeadSHA: receiptHead.SHA}
				building := notCompleted(ci)
				withTest := building
				withTest.Jobs = []pipeline.Job{building.Jobs[0], {ID: 304336422, Name: "test", Status: "in_progress", StartedAt: createdAt.Add(time.Minute)}}
				gitHub := gitHubOfLocalPayments().
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfTheSession, `W/"in-progress-1"`, ofRetry(building)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfTheSession, building, `W/"jobs-of-ci-1"`)
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				keepRun(t, dataFolder, building)
				stream := openStream(board, atLoopback+paymentsUpdates, nil)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				run(t, board)
				require.Eventually(t, func() bool { return len(gitHub.timesOf(rateLimitRequest)) == 1 }, 5*time.Second, 10*time.Millisecond)
				synctest.Wait()
				recordedAt := time.Now()

				gitHub.
					answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-2"`, ofRetry(deploy)).
					answerJobsOf(paymentsOfOctoOrg, tokenOfTheSession, deploy, `W/"jobs-of-deploy"`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, deploy.WorkflowPath, deployWorkflow).
					answerJobsOf(paymentsOfOctoOrg, tokenOfTheSession, withTest, `W/"jobs-of-ci-2"`).
					answerNewestCommit(paymentsOfOctoOrg, tokenOfTheSession, logRetry.SHA).
					answerCompare(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA, logRetry.SHA, logRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, logRetry.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfTheSession, `W/"open-2"`, receipt).
					answerCommit(paymentsOfOctoOrg, tokenOfTheSession, receiptHead).
					answerRuns(paymentsOfOctoOrg, tokenOfTheSession, receiptHead.SHA)
				time.Sleep(60 * time.Second)
				synctest.Wait()

				require.Equal(t, []pipeline.Run{withTest, deploy}, runsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg, addRetryToPayments.SHA))
				require.Equal(t, []pipeline.Commit{logRetry, addRetryToPayments}, commitsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				require.Equal(t, []pipeline.PullRequest{receipt}, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg))
				requireUpdateWithin(t, stream, recordedAt, 60*time.Second)
			})
		})

		t.Run("in the local mode, a pass whose last read leaves half of the rate limit of the token reads the rate limit no more and waits until the reset, and the log tells of the wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(20 * time.Minute)
				atHalf := http.Header{"Etag": {`W/"deployments-1"`}, "X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)}}
				gitHub := gitHubOfLocalPayments().answerWithHeader(deploymentsRequest(paymentsOfOctoOrg, tokenOfTheSession), http.StatusOK, `[]`, atHalf)
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.timesOf(newestRunsOfPayments)) == 2 }, 30*time.Minute, time.Second)
				synctest.Wait()
				readsOfTheNewestRuns := gitHub.timesOf(newestRunsOfPayments)
				require.Equal(t, time.Unix(reset.Unix(), 0), readsOfTheNewestRuns[1].Truncate(time.Second))
				readsOfTheRateLimit := gitHub.timesOf(rateLimitRequest)
				require.NotEmpty(t, readsOfTheRateLimit)
				require.False(t, slices.ContainsFunc(readsOfTheRateLimit, func(at time.Time) bool { return at.Before(reset) }), readsOfTheRateLimit)
				require.Contains(t, log.String(), `level=WARN msg="a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal" host=github.com until=`+time.Unix(reset.Unix(), 0).Format("2006-01-02T15:04:05.000Z07:00")+` error="the token has no calls left above the 50% of its rate limit`)
				require.NotContains(t, log.String(), "the poll cannot read the rate limit")
				require.NotContains(t, log.String(), "installation=")
			})
		})

		t.Run("in the local mode, a refused read that a keep needs marks the repository to backfill, and the backfill reads the repository at once with the token of the gh session", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfLocalPayments().
					answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-1"`, ofRetry(deploy)).
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfTheSession, deploy.ID), http.StatusInternalServerError, `{"message":"Server Error"}`)
				log := &runningLog{}
				board := localPollingBoardWithCommit(t, dataFolder, gitHub, log)

				run(t, board)

				requireLogged(t, log, `level=WARN `+keepRunLine+` repository=octo-org/payments error="github.com answered 500: Server Error"`)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/payments`)
				require.Contains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments")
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

const (
	tokenOfTheSession = "gho_7Kq2mZr9TxWb4LcN8vYdE3pHs6JaUf1GtR5o"
	atLoopback        = "http://127.0.0.1:8080"
)

func localPollingBoardWithCommit(t *testing.T, dataFolder string, gitHub http.RoundTripper, log io.Writer) *server.Server {
	return localPollingBoardOf(t, dataFolder, gitHub, log, paymentsOfOctoOrg)
}

func localPollingBoardOf(t *testing.T, dataFolder string, gitHub http.RoundTripper, log io.Writer, repositories ...github.Repository) *server.Server {
	opened := storeIn(t, dataFolder)
	require.NoError(t, opened.ReplaceRepositories(context.Background(), repositories))
	for _, repository := range repositories {
		require.NoError(t, opened.KeepCommit(context.Background(), repository.ID, addRetryToPayments, nil, nil))
		require.NoError(t, opened.MarkBackfilled(context.Background(), repository.ID, []string{addRetryToPayments.SHA}))
	}
	board, err := newBoard(t, server.Config{
		DataFolder:   dataFolder,
		Listen:       "127.0.0.1:8080",
		KeepRunsDays: 90,
		Log:          slog.New(slog.NewTextHandler(log, nil)),
		HTTPClient:   &http.Client{Transport: gitHub},
		Host:         "github.com",
		ReadToken:    func(context.Context, string) string { return tokenOfTheSession },
		Repositories: repositories,
	})
	require.NoError(t, err)
	return board
}

type gitHubOfOneLimit struct {
	gitHub           http.RoundTripper
	limit            int
	callsLeftAtStart int
	reset            time.Time

	mu        sync.Mutex
	countedAt []time.Time
}

func (g *gitHubOfOneLimit) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/rate_limit" {
		g.mu.Lock()
		remaining := max(0, g.callsLeftAtStart-len(g.countedAt))
		g.mu.Unlock()
		core := map[string]any{"limit": g.limit, "used": g.limit - remaining, "remaining": remaining, "reset": g.reset.Unix(), "resource": "core"}
		recorder := httptest.NewRecorder()
		recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = recorder.WriteString(mustJSON(map[string]any{"resources": map[string]any{"core": core}, "rate": core}))
		response := recorder.Result()
		response.Request = r
		return response, nil
	}

	response, err := g.gitHub.RoundTrip(r)
	if err == nil && response.StatusCode != http.StatusNotModified {
		g.mu.Lock()
		g.countedAt = append(g.countedAt, time.Now())
		g.mu.Unlock()
	}
	return response, err
}

func (g *gitHubOfOneLimit) countedBefore(end time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	counted := 0
	for _, at := range g.countedAt {
		if at.Before(end) {
			counted++
		}
	}
	return counted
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
			{ID: id*10 + 1, Name: "build", Status: "completed", Conclusion: "success", StartedAt: createdAt.Add(5 * time.Second), EndedAt: createdAt.Add(5 * time.Minute)},
		},
	}
}

func deployRunAt(id int64, createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           id,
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
			{ID: id*10 + 1, Name: "gate", Status: "completed", Conclusion: "success", StartedAt: createdAt.Add(11 * time.Minute), EndedAt: createdAt.Add(12 * time.Minute)},
			{ID: id*10 + 2, Name: "production", Status: "in_progress", StartedAt: createdAt.Add(13 * time.Minute)},
		},
	}
}

type holdingGitHub struct {
	gitHub  *fakeGitHub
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

func installRepositories(t *testing.T, opened *store.Store, repositories ...github.Repository) {
	id := fmt.Sprintf("installed-%d", repositories[0].ID)
	require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "installation", Payload: []byte(`{}`)}, time.Now()))
	require.NoError(t, opened.MarkWorkedWith(context.Background(), id, github.InstallationChange{InstallationID: repositories[0].InstallationID, Account: repositories[0].Owner, Added: repositories}))
}

const webhookSecretOfTheApp = "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0"

func asOperator(t *testing.T, dataFolder string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dataFolder, "board.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func postDelivery(board http.Handler, id, event, payload string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/webhooks", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	if id != "" {
		request.Header.Set("X-GitHub-Delivery", id)
	}
	if event != "" {
		request.Header.Set("X-GitHub-Event", event)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func signedWith(secret, payload string) map[string]string {
	return map[string]string{"X-Hub-Signature-256": "sha256=" + signatureOf(sha256.New, secret, payload)}
}

func signatureOf(algorithm func() hash.Hash, secret, payload string) string {
	mac := hmac.New(algorithm, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func newBoard(t *testing.T, config server.Config) (*server.Server, error) {
	board, err := server.New(config)
	if err == nil {
		t.Cleanup(func() { _ = board.Close() })
	}
	return board, err
}

func within[T any](t *testing.T, result <-chan T) T {
	select {
	case value := <-result:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("no result within 5 seconds")
		var none T
		return none
	}
}

const wholeCredentials = `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":"octo-org","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","private_key":"private key of the test App"}`

func writeCredentials(t *testing.T, dataFolder, content string, mode os.FileMode) {
	path := filepath.Join(dataFolder, "app.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	require.NoError(t, os.Chmod(path, mode))
}

func get(board *server.Server, target string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	board.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
	return response
}

func stateCookie(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	cookies := response.Result().Cookies()
	require.Len(t, cookies, 1)
	return cookies[0]
}

func sendToGitHub(t *testing.T, board *server.Server, page string) (string, *http.Cookie) {
	target := "/signin"
	if page != "" {
		target += "?" + url.Values{"page": {page}}.Encode()
	}
	response := get(board, target)
	require.Equal(t, http.StatusSeeOther, response.Code)
	return authorizeState(t, response), stateCookie(t, response)
}

func authorizeState(t *testing.T, response *httptest.ResponseRecorder) string {
	authorize, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	return authorize.Query().Get("state")
}

func returnToSignIn(board *server.Server, query url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/signin/done?"+query.Encode(), nil)
	for _, cookie := range cookies {
		if cookie != nil {
			request.AddCookie(cookie)
		}
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func signIn(t *testing.T, board *server.Server, code string) *http.Cookie {
	state, cookie := sendToGitHub(t, board, "")
	response := returnToSignIn(board, url.Values{"code": {code}, "state": {state}}, cookie)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	return cookieNamed(t, response, "gh_pipeline_signin")
}

func cookieNamed(t *testing.T, response *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	require.Fail(t, "the response sets no cookie "+name)
	return nil
}

func updatesAfter(stream *streamRecorder, after time.Time) []time.Time {
	var times []time.Time
	for _, line := range stream.lines() {
		if strings.HasPrefix(line.text, "event: update") && !line.at.Before(after) {
			times = append(times, line.at)
		}
	}
	return times
}

func waitOneSecondAfterTheFirstUpdate(t *testing.T, streams ...*streamRecorder) {
	for _, stream := range streams {
		require.Eventually(t, func() bool { return len(stream.events()) > 0 }, 5*time.Second, 10*time.Millisecond)
	}
	time.Sleep(1100 * time.Millisecond)
}

func requireUpdateWithin(t *testing.T, stream *streamRecorder, after time.Time, longest time.Duration) {
	require.Eventually(t, func() bool { return len(updatesAfter(stream, after)) > 0 }, 5*time.Second, 10*time.Millisecond)
	require.LessOrEqual(t, updatesAfter(stream, after)[0].Sub(after), longest)
}

const serverWriteTimeout = 60 * time.Second

type streamLine struct {
	at   time.Time
	text string
}

type streamRecorder struct {
	header http.Header
	cancel context.CancelFunc
	done   chan struct{}

	reading chan struct{}
	waiting chan struct{}

	mu            sync.Mutex
	code          int
	written       []streamLine
	closed        bool
	readsAgain    bool
	writeDeadline time.Time
}

func openStream(board *server.Server, path string, signIn *http.Cookie) *streamRecorder {
	return openStreamWith(board, path, signIn, nil)
}

func openStreamWith(board *server.Server, path string, signIn *http.Cookie, reading chan struct{}) *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("Accept", "text/event-stream")
	if signIn != nil {
		request.AddCookie(signIn)
	}
	stream := &streamRecorder{header: http.Header{}, cancel: cancel, done: make(chan struct{}), reading: reading, waiting: make(chan struct{}, 1), writeDeadline: time.Now().Add(serverWriteTimeout)}
	go func() {
		defer close(stream.done)
		board.ServeHTTP(stream, request)
	}()
	return stream
}

func (s *streamRecorder) Header() http.Header {
	return s.header
}

func (s *streamRecorder) WriteHeader(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == 0 {
		s.code = code
	}
}

func (s *streamRecorder) Write(text []byte) (int, error) {
	if s.reading != nil {
		select {
		case s.waiting <- struct{}{}:
		default:
		}
		<-s.reading
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("the page closed the stream")
	}
	if !time.Now().Before(s.writeDeadline) {
		return 0, os.ErrDeadlineExceeded
	}
	if s.code == 0 {
		s.code = http.StatusOK
	}
	s.written = append(s.written, streamLine{at: time.Now(), text: string(text)})
	return len(text), nil
}

func (s *streamRecorder) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeDeadline = deadline
	return nil
}

func (s *streamRecorder) FlushError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("the page closed the stream")
	}
	return nil
}

func (s *streamRecorder) stop() {
	s.readAgain()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
}

func (s *streamRecorder) readAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reading != nil && !s.readsAgain {
		close(s.reading)
		s.readsAgain = true
	}
}

func (s *streamRecorder) lines() []streamLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]streamLine(nil), s.written...)
}

func (s *streamRecorder) events() []string {
	var events []string
	for _, line := range s.lines() {
		if strings.HasPrefix(line.text, "event:") {
			events = append(events, line.text)
		}
	}
	return events
}

func (s *streamRecorder) close(t *testing.T) {
	s.stop()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after its request ended")
	}
}

var (
	paymentsOfOctoOrg = github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
	ledgerOfOctoOrg   = github.Repository{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"}
	invoicesOfOctoOrg = github.Repository{ID: 718302612, InstallationID: 52817394, Owner: "octo-org", Name: "invoices"}
)

type runningLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *runningLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *runningLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func execute(t *testing.T, operator *sql.DB, statement string) {
	_, err := operator.Exec(statement)
	require.NoError(t, err)
}

func run(t *testing.T, board *server.Server) {
	t.Cleanup(runUntilStopped(t, board))
}

func runUntilStopped(t *testing.T, board *server.Server) func() {
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- board.Serve(ctx, newMemoryListener()) }()
	return func() {
		stop()
		require.NoError(t, within(t, stopped))
	}
}

type memoryListener struct {
	connections chan net.Conn
	closed      chan struct{}
	close       sync.Once
}

func newMemoryListener() *memoryListener {
	return &memoryListener{connections: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case connection := <-l.connections:
		return connection, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) Close() error {
	l.close.Do(func() { close(l.closed) })
	return nil
}

func (l *memoryListener) Addr() net.Addr {
	return memoryAddress{}
}

type memoryAddress struct{}

func (memoryAddress) Network() string { return "memory" }

func (memoryAddress) String() string { return "memory" }

func recordedPayload(t *testing.T, file string) string {
	payload, err := os.ReadFile(filepath.Join("..", "github", "testdata", file))
	require.NoError(t, err)
	return string(payload)
}

func postRecorded(t *testing.T, board *server.Server, id, event, file string) {
	payload := recordedPayload(t, file)
	requireAccepted(t, postDelivery(board, id, event, payload, signedWith(webhookSecretOfTheApp, payload)))
}

func requireAccepted(t *testing.T, response interface{ Result() *http.Response }) {
	require.Equal(t, http.StatusAccepted, response.Result().StatusCode)
}

func requireRepositories(t *testing.T, dataFolder string, expected []github.Repository) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		repositories, err := opened.Repositories(context.Background())
		return err == nil && assert.ObjectsAreEqual(expected, repositories)
	}, 5*time.Second, 10*time.Millisecond)
	repositories, err := opened.Repositories(context.Background())
	require.NoError(t, err)
	require.Equal(t, expected, repositories)
}

func requireNoDeliveryToWork(t *testing.T, dataFolder string) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		_, found, err := opened.DeliveryToWork(context.Background())
		return err == nil && !found
	}, 5*time.Second, 10*time.Millisecond)
	delivery, found, err := opened.DeliveryToWork(context.Background())
	require.NoError(t, err)
	require.False(t, found, "the store has the delivery %s to work", delivery.ID)
}

// testing/synctest starts the fake clock of each bubble at this time
var fakeClockStart = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

var addRetryToPayments = pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", Author: "Mona Lisa", CommittedAt: fakeClockStart.Add(-38 * time.Hour)}

func boardWithCommit(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) *server.Server {
	board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
	holdCommit(t, dataFolder)
	return board
}

func holdCommit(t *testing.T, dataFolder string) {
	opened := storeIn(t, dataFolder)
	installRepositories(t, opened, paymentsOfOctoOrg)
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, nil, nil))
	require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, []string{addRetryToPayments.SHA}))
}

func gitHubOfPayments() *fakeGitHub {
	return newFakeGitHub().
		answerSignIn("a1b2c3", "ghu_octocat", "octocat").
		answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"installations":[{"id":52817394}]}`).
		answer("GET https://api.github.com/user/installations/52817394/repositories?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":1,"repositories":[{"id":718302541,"name":"payments","full_name":"octo-org/payments","owner":{"login":"octo-org"}}]}`).
		answerInstallationToken(52817394, tokenOfOctoOrg).
		answerRateLimit(tokenOfOctoOrg, 5000, 5000, time.Now().Add(time.Hour)).
		answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)
}

func postRunWith(t *testing.T, board *server.Server, id, file string, fields map[string]any) {
	body := runPayload(t, file, fields)
	requireAccepted(t, postDelivery(board, id, "workflow_run", body, signedWith(webhookSecretOfTheApp, body)))
}

func runPayload(t *testing.T, file string, fields map[string]any) string {
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(recordedPayload(t, file)), &payload))
	maps.Copy(payload["workflow_run"].(map[string]any), fields)
	return mustJSON(payload)
}

func requirePullRequests(t *testing.T, dataFolder string, expected []pipeline.PullRequest) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		pullRequests, err := opened.PullRequests(context.Background(), paymentsOfOctoOrg.ID)
		return err == nil && assert.ObjectsAreEqual(expected, pullRequests)
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, expected, pullRequestsIn(t, opened, paymentsOfOctoOrg))
}

func requireDeployments(t *testing.T, dataFolder string, expected []pipeline.Deployment) {
	requireDeploymentsWithin(t, dataFolder, expected, 5*time.Second)
}

func requireDeploymentsWithin(t *testing.T, dataFolder string, expected []pipeline.Deployment, longest time.Duration) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		deployments, err := opened.Deployments(context.Background(), paymentsOfOctoOrg.ID)
		return err == nil && assert.ObjectsAreEqual(expected, deployments)
	}, longest, 10*time.Millisecond)
	require.Equal(t, expected, deploymentsIn(t, opened, paymentsOfOctoOrg))
}

func deploymentsIn(t *testing.T, opened *store.Store, repository github.Repository) []pipeline.Deployment {
	deployments, err := opened.Deployments(context.Background(), repository.ID)
	require.NoError(t, err)
	return deployments
}

func requestsOf(gitHub *fakeGitHub, part string) []string {
	var found []string
	for _, request := range gitHub.requests() {
		if strings.Contains(request, part) {
			found = append(found, request)
		}
	}
	return found
}

func recordedCI(createdAt time.Time) pipeline.Run {
	return pipeline.Run{
		ID:           30433642,
		RunName:      "Add a retry to the payment client",
		WorkflowName: "CI",
		WorkflowPath: ".github/workflows/ci.yml",
		Event:        "push",
		HeadBranch:   "main",
		Actor:        "mona",
		Status:       "queued",
		Attempt:      1,
		URL:          "https://github.com/octo-org/payments/actions/runs/30433642",
		CreatedAt:    createdAt,
		StartedAt:    time.Date(2026, 11, 26, 10, 2, 11, 0, time.UTC),
	}
}

func completedBuild() pipeline.Job {
	return pipeline.Job{
		ID:         86200950,
		Name:       "build",
		Status:     "completed",
		Conclusion: "success",
		CreatedAt:  time.Date(2026, 11, 26, 10, 2, 13, 0, time.UTC),
		StartedAt:  time.Date(2026, 11, 26, 10, 2, 18, 0, time.UTC),
		EndedAt:    time.Date(2026, 11, 26, 10, 8, 41, 0, time.UTC),
		StepCount:  2,
	}
}

func requireRuns(t *testing.T, dataFolder string, expected []pipeline.Run) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
		return err == nil && assert.ObjectsAreEqual(expected, runs)
	}, 5*time.Second, 10*time.Millisecond)
	runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
	require.NoError(t, err)
	require.Equal(t, expected, runs)
}

func requireOtherBranches(t *testing.T, dataFolder string, expected []pipeline.Branch) {
	opened := storeIn(t, dataFolder)
	otherBranches := func() ([]pipeline.Branch, error) {
		return opened.OtherBranchesWithRunsSince(context.Background(), paymentsOfOctoOrg.ID, time.Time{}, 100)
	}
	assert.Eventually(t, func() bool {
		branches, err := otherBranches()
		return err == nil && assert.ObjectsAreEqual(expected, branches)
	}, 5*time.Second, 10*time.Millisecond)
	branches, err := otherBranches()
	require.NoError(t, err)
	require.Equal(t, expected, branches)
}

func requireCommits(t *testing.T, dataFolder string, expected []pipeline.Commit) {
	opened := storeIn(t, dataFolder)
	assert.Eventually(t, func() bool {
		commits, err := opened.Commits(context.Background(), paymentsOfOctoOrg.ID, math.MaxInt)
		return err == nil && assert.ObjectsAreEqual(expected, commits)
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, expected, commitsIn(t, opened, paymentsOfOctoOrg))
}

func rowsIn(t *testing.T, dataFolder, table string) int {
	var rows int
	require.NoError(t, asOperator(t, dataFolder).QueryRow(`SELECT count(*) FROM `+table).Scan(&rows))
	return rows
}

func storeIn(t *testing.T, dataFolder string) *store.Store {
	opened, err := store.Open(context.Background(), filepath.Join(dataFolder, "board.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}
