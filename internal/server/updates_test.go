//go:build unit

package server_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestUpdates(t *testing.T) {
	payments := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}

	t.Run("follow", func(t *testing.T) {
		t.Run("a signed-in viewer whose list holds the repository gets a stream of server-sent events, with no copy in a cache and no buffer in a proxy, whose first event is an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())

				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()

				require.Equal(t, http.StatusOK, stream.status())
				require.Equal(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Equal(t, "no-store", stream.header.Get("Cache-Control"))
				require.Equal(t, "no", stream.header.Get("X-Accel-Buffering"))
				require.Equal(t, []string{"event: update\ndata:\n\n"}, stream.events())
			})
		})

		t.Run("a signed-in viewer whose list does not hold the repository gets 404 and no stream, also when the store holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/ledger"}})
				board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
				installRepositories(t, storeIn(t, dataFolder), payments)

				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusNotFound, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Empty(t, stream.events())
			})
		})

		t.Run("a viewer whose list GitHub cannot read gets 502 and no stream", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusBadGateway, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Contains(t, stream.text(), "The board cannot read your repositories from GitHub")
			})
		})

		t.Run("when GitHub refuses the user token of the viewer, the sign-in ends, and the stream gets 401 and does not go to /signin", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")

				answer := getAs(board, "/repositories/octo-org/payments/updates", viewer)

				require.Equal(t, http.StatusUnauthorized, answer.Code)
				require.Contains(t, answer.Body.String(), "Sign in to the board with GitHub first.")
				require.NotContains(t, answer.Body.String(), "The board has no repository")
				require.Empty(t, answer.Header().Get("Location"))
				require.Equal(t, []string{"gh_pipeline_signin"}, cookieNames(answer))
				require.Equal(t, -1, cookieNamed(t, answer, "gh_pipeline_signin").MaxAge)
				gitHub.answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
				page := getAs(board, "/repositories/octo-org/payments", viewer)
				require.Equal(t, http.StatusSeeOther, page.Code)
				require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments", page.Header().Get("Location"))
			})
		})

		t.Run("a request with no sign-in gets 401, sets no cookie and does not go to /signin, also with a sign-in cookie whose value is not the value of a sign-in", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, _ := boardWithPayments(t, t.TempDir())
				answers := map[string]*httptest.ResponseRecorder{
					"no cookie":            get(board, "/repositories/octo-org/payments/updates"),
					"a cookie of no value": getAs(board, "/repositories/octo-org/payments/updates", &http.Cookie{Name: "gh_pipeline_signin", Value: "bm90LXRoZS12YWx1ZS1vZi1hLXNpZ24taW4tb2YtdGhpcy1ib2FyZA"}),
				}

				for name, answer := range answers {
					require.Equal(t, http.StatusUnauthorized, answer.Code, name)
					require.Empty(t, answer.Header().Get("Location"), name)
					require.Empty(t, answer.Result().Cookies(), name)
					require.NotContains(t, answer.Body.String(), "event:", name)
				}
			})
		})
	})

	t.Run("send", func(t *testing.T) {
		const paymentsUpdates = "/repositories/octo-org/payments/updates"
		createdAt := fakeClockStart.Add(-time.Hour)

		t.Run("after the worker keeps a workflow_run delivery of a commit that the store holds, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps a workflow_job delivery of a run that the store holds, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps the commit of a push of one commit to the default branch, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				retryDeclined := pipeline.Commit{SHA: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", Subject: "Retry a declined card once", Author: "Grace Hopper", CommittedAt: time.Now().UTC().Truncate(time.Second).Add(-time.Minute), Parents: []string{addRetryToPayments.SHA}}
				gitHub := gitHubOfPayments().
					answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, retryDeclined.SHA, retryDeclined).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, retryDeclined.SHA)
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				streams := []*streamRecorder{openStream(board, paymentsUpdates, viewer), openStream(board, paymentsUpdates, viewer)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				postedAt := time.Now()

				postRecorded(t, board, "delivery-1", "push", "push_to_the_default_branch.json")

				for _, stream := range streams {
					requireUpdateWithin(t, stream, postedAt, time.Second)
				}
			})
		})

		t.Run("after the worker keeps an open pull request, and after it closes one, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				openedHead := pipeline.Commit{SHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a", Subject: "Send the refund receipt by email"}
				gitHub := gitHubOfPayments().
					answerCommit(paymentsOfOctoOrg, tokenOfOctoOrg, openedHead).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, openedHead.SHA)
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				openedAt := time.Now()

				postRecorded(t, board, "delivery-1", "pull_request", "pull_request_opened.json")

				requireUpdateWithin(t, stream, openedAt, time.Second)
				require.Len(t, pullRequestsIn(t, storeIn(t, dataFolder), paymentsOfOctoOrg), 1)
				time.Sleep(1100 * time.Millisecond)
				closedAt := time.Now()

				postRecorded(t, board, "delivery-2", "pull_request", "pull_request_closed_with_no_merge.json")

				requireUpdateWithin(t, stream, closedAt, time.Second)
			})
		})

		t.Run("a delivery that changes nothing sends no update: a run of a commit that the store does not hold, a job of a run that the store does not hold, and a push whose compare lists no commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments().answerCompare(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				postRunWith(t, board, "delivery-1", "workflow_run_requested.json", map[string]any{"created_at": createdAt.Format(time.RFC3339), "head_sha": "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"})
				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")
				postRecorded(t, board, "delivery-3", "push", "push_to_the_default_branch.json")
				postRun(t, board, "delivery-4", "workflow_run_requested.json", createdAt)

				requireUpdateWithin(t, stream, postedAt, time.Second)
				time.Sleep(1500 * time.Millisecond)
				require.Len(t, updatesAfter(stream, postedAt), 1)
			})
		})

		t.Run("an update that comes within a second of the update before it reaches the stream one second after that update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireUpdateWithin(t, stream, postedAt, time.Second)

				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")

				require.Eventually(t, func() bool { return len(updatesAfter(stream, postedAt)) == 2 }, 5*time.Second, 10*time.Millisecond)
				updates := updatesAfter(stream, postedAt)
				require.GreaterOrEqual(t, updates[1].Sub(updates[0]), time.Second)
				require.Less(t, updates[1].Sub(updates[0]), 1500*time.Millisecond)
			})
		})

		t.Run("a stream gets the update of a change only after the store keeps the change", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := boardWithCommit(t, dataFolder, gitHub, io.Discard)
				opened := storeIn(t, dataFolder)
				stream := openStream(board, paymentsUpdates, signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				require.Eventually(t, func() bool { return len(stream.events()) == 1 }, 5*time.Second, 10*time.Millisecond)
				gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
				run(t, board)
				time.Sleep(1100 * time.Millisecond)
				postedAt := time.Now()
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				select {
				case <-gitHub.arrived:
				case <-time.After(5 * time.Second):
					t.Fatal("the worker did not read the jobs of the new run from GitHub")
				}
				holdWriteLock(t, dataFolder, 500*time.Millisecond)

				close(gitHub.release)
				takeLaterRequests(t, gitHub)

				require.Eventually(t, func() bool { return len(updatesAfter(stream, postedAt)) > 0 }, 5*time.Second, time.Millisecond)
				runs, err := opened.Runs(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments.SHA)
				require.NoError(t, err)
				require.Len(t, runs, 1)
			})
		})

		t.Run("an update that comes while a stream writes reaches the page after the write", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStreamThatStopsReading(board, paymentsUpdates, viewer)
				defer stream.close(t)
				<-stream.waiting
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireNoDeliveryToWork(t, dataFolder)

				stream.readAgain()

				require.Eventually(t, func() bool { return len(stream.events()) == 2 }, 5*time.Second, 10*time.Millisecond)
			})
		})

		t.Run("a stream whose page stops reading holds back no other delivery of the worker", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStreamThatStopsReading(board, paymentsUpdates, viewer)
				defer stream.close(t)
				<-stream.waiting

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				postRecorded(t, board, "delivery-2", "workflow_job", "workflow_job_queued.json")
				postRecorded(t, board, "delivery-3", "workflow_job", "workflow_job_in_progress.json")

				requireNoDeliveryToWork(t, dataFolder)
			})
		})

		t.Run("an update of one repository reaches no stream of another repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments().answer("GET https://api.github.com/user/installations/52817394/repositories?per_page=100 Bearer ghu_octocat", http.StatusOK, `{"total_count":2,"repositories":[{"id":718302541,"name":"payments","full_name":"octo-org/payments","owner":{"login":"octo-org"}},{"id":718302542,"name":"ledger","full_name":"octo-org/ledger","owner":{"login":"octo-org"}}]}`)
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				payments := openStream(board, paymentsUpdates, viewer)
				defer payments.close(t)
				ledger := openStream(board, "/repositories/octo-org/ledger/updates", viewer)
				defer ledger.close(t)
				waitOneSecondAfterTheFirstUpdate(t, payments, ledger)
				postedAt := time.Now()

				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)

				requireUpdateWithin(t, payments, postedAt, time.Second)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(ledger, postedAt))
			})
		})

		t.Run("fifty workflow_job deliveries of one run in a few seconds give at most one update each second on a stream", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				postRun(t, board, "delivery-run", "workflow_run_requested.json", createdAt)
				requireRuns(t, dataFolder, []pipeline.Run{recordedCI(createdAt)})
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, paymentsUpdates, viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				postedAt := time.Now()

				for n := range 50 {
					postJobWith(t, board, fmt.Sprintf("delivery-%d", n), "workflow_job_queued.json", map[string]any{"id": 86200950 + n})
				}
				requireNoDeliveryToWork(t, dataFolder)
				time.Sleep(1100 * time.Millisecond)

				updates := updatesAfter(stream, postedAt)
				require.NotEmpty(t, updates)
				for i := 1; i < len(updates); i++ {
					require.GreaterOrEqual(t, updates[i].Sub(updates[i-1]), time.Second)
				}
				require.LessOrEqual(t, len(updates), int(time.Since(postedAt)/time.Second)+1)
			})
		})
	})

	t.Run("comment lines", func(t *testing.T) {
		t.Run("a stream that gets no update sends a comment line every 15 seconds, and stays open past the write timeout of the server", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)

				time.Sleep(2 * serverWriteTimeout)
				synctest.Wait()

				require.False(t, stream.ended())
				lines := stream.lines()
				require.Equal(t, "event: update\ndata:\n\n", lines[0].text)
				for i, line := range lines[1:] {
					require.True(t, strings.HasPrefix(line.text, ":") && strings.HasSuffix(line.text, "\n\n"), line.text)
					require.LessOrEqual(t, line.at.Sub(lines[i].at), 15*time.Second)
				}
				require.LessOrEqual(t, time.Since(lines[len(lines)-1].at), 15*time.Second)
			})
		})
	})

	t.Run("end", func(t *testing.T) {
		t.Run("a stream ends at once when its page closes it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()

				stream.stop()
				synctest.Wait()

				require.True(t, stream.ended())
			})
		})

		t.Run("a stream ends at its next line after its viewer signs out, and sends nothing after the sign-out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()
				signedOutAt := time.Now()

				require.Equal(t, http.StatusOK, signOut(board, viewer).Code)
				time.Sleep(30 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(signedOutAt) || line.at.Equal(signedOutAt), line.text)
				}
			})
		})

		t.Run("a stream ends at its next line after the token of its viewer expires, and sends nothing after the expiry", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				expiresAt := time.Now().Add(28800 * time.Second)
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)

				time.Sleep(time.Until(expiresAt) - time.Second)
				synctest.Wait()
				require.False(t, stream.ended())
				time.Sleep(31 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(expiresAt), line.text)
				}
			})
		})

		t.Run("a stream ends at its next line after the list of its viewer, which the board reads again after 10 minutes, no longer holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()
				gitHub.answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/ledger"}})
				listReadAgainAt := time.Now().Add(10 * time.Minute)

				time.Sleep(10*time.Minute + 15*time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(listReadAgainAt), line.text)
				}
			})
		})

		lateAnswers := map[string]struct {
			status int
			body   string
		}{
			"refuses the user token of the viewer":        {status: http.StatusUnauthorized, body: `{"message":"Bad credentials","status":"401"}`},
			"cannot list the installations of the viewer": {status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration","status":"403"}`},
		}
		for name, answer := range lateAnswers {
			t.Run("a stream ends at its next line after GitHub, when the board reads the list of the viewer again after 10 minutes, "+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
					board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
					stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
					defer stream.close(t)
					synctest.Wait()
					gitHub.answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", answer.status, answer.body)
					listReadAgainAt := time.Now().Add(10 * time.Minute)

					time.Sleep(10*time.Minute + 15*time.Second)
					synctest.Wait()

					require.True(t, stream.ended())
					for _, line := range stream.lines() {
						require.True(t, line.at.Before(listReadAgainAt), line.text)
					}
				})
			})
		}

		t.Run("a stop of the server ends each open stream of each repository at once, and Serve returns no error well within the grace of a stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments", "octo-org/ledger"}})
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				listener := newMemoryListener()
				ctx, stop := context.WithCancel(context.Background())
				stopped := make(chan error, 1)
				go func() { stopped <- board.Serve(ctx, listener) }()
				page := listener.client(t)
				streams := []*bufio.Reader{
					openStreamAt(t, page, "/repositories/octo-org/payments/updates", viewer),
					openStreamAt(t, page, "/repositories/octo-org/payments/updates", viewer),
					openStreamAt(t, page, "/repositories/octo-org/ledger/updates", viewer),
				}
				ended := make(chan error, len(streams))
				for _, stream := range streams {
					go func() {
						_, err := io.ReadAll(stream)
						ended <- err
					}()
				}
				stopAt := time.Now()

				stop()

				require.NoError(t, within(t, stopped))
				require.Less(t, time.Since(stopAt), 5*time.Second)
				for range streams {
					require.NoError(t, within(t, ended))
				}
			})
		})

		t.Run("a stream that opens while the server stops ends at once, and Serve returns no error well within the grace of a stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
				listener := newMemoryListener()
				ctx, stop := context.WithCancel(context.Background())
				stopped := make(chan error, 1)
				go func() { stopped <- board.Serve(ctx, listener) }()
				request, err := http.NewRequest(http.MethodGet, "http://board.example.com/repositories/octo-org/payments/updates", nil)
				require.NoError(t, err)
				request.AddCookie(viewer)
				answered := make(chan error, 1)
				page := listener.client(t)
				go func() {
					response, err := page.Do(request)
					if err == nil {
						_, err = io.ReadAll(response.Body)
						_ = response.Body.Close()
					}
					answered <- err
				}()
				select {
				case <-gitHub.arrived:
				case <-time.After(5 * time.Second):
					t.Fatal("the stream did not ask GitHub for the list of the viewer")
				}
				stopAt := time.Now()

				stop()
				synctest.Wait()
				close(gitHub.release)
				takeLaterRequests(t, gitHub)

				require.NoError(t, within(t, stopped))
				require.Less(t, time.Since(stopAt), 5*time.Second)
				require.NoError(t, within(t, answered))
			})
		})
	})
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

func closeStreams(t *testing.T, streams []*streamRecorder) {
	for _, stream := range streams {
		stream.close(t)
	}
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

func openStreamThatStopsReading(board *server.Server, path string, signIn *http.Cookie) *streamRecorder {
	return openStreamWith(board, path, signIn, make(chan struct{}))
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

func (s *streamRecorder) text() string {
	var text strings.Builder
	for _, line := range s.lines() {
		text.WriteString(line.text)
	}
	return text.String()
}

func (s *streamRecorder) status() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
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

func (s *streamRecorder) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *streamRecorder) close(t *testing.T) {
	s.stop()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after its request ended")
	}
}

func holdWriteLock(t *testing.T, dataFolder string, hold time.Duration) {
	operator, err := asOperator(t, dataFolder).Conn(context.Background())
	require.NoError(t, err)
	_, err = operator.ExecContext(context.Background(), "BEGIN IMMEDIATE")
	require.NoError(t, err)
	released := make(chan struct{})
	t.Cleanup(func() { <-released })
	go func() {
		defer close(released)
		time.Sleep(hold)
		_, _ = operator.ExecContext(context.Background(), "COMMIT")
		_ = operator.Close()
	}()
}

func takeLaterRequests(t *testing.T, gitHub *fakeGitHub) {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-gitHub.arrived:
			case <-done:
				return
			}
		}
	}()
}

func openStreamAt(t *testing.T, page *http.Client, path string, signIn *http.Cookie) *bufio.Reader {
	request, err := http.NewRequest(http.MethodGet, "http://board.example.com"+path, nil)
	require.NoError(t, err)
	request.Header.Set("Accept", "text/event-stream")
	request.AddCookie(signIn)
	response, err := page.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	stream := bufio.NewReader(response.Body)
	first, err := stream.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "event: update\n", first)
	return stream
}
