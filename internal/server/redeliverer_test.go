//go:build unit

package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestRedeliverer(t *testing.T) {
	t.Run("redeliver failed", func(t *testing.T) {
		t.Run("at start, the server asks GitHub to send again each delivery that has a failed try and that the store does not hold, the oldest first", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				timedOut := listedTry{id: 12077190011, deliveryID: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", at: now.Add(-time.Hour), statusCode: 0}
				badGateway := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-2 * time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(timedOut, badGateway).answerRedelivery(timedOut, badGateway)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=2`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(badGateway), redeliveryRequest(timedOut)}, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery with several failed tries is asked for again once in a pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				second := listedTry{id: 12077215967, deliveryID: "0b989ba4-242f-11e5-81e1-c7b6966d2516", at: now.Add(-time.Hour), statusCode: 502}
				first := listedTry{id: 12077101234, deliveryID: "0b989ba4-242f-11e5-81e1-c7b6966d2516", at: now.Add(-2 * time.Hour), statusCode: 500}
				gitHub := newFakeGitHub().answerTries(second, first).answerRedelivery(second, first)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=1`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(first)}, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery that the store holds, for example one that a later try delivered, is not asked for again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				delivered := listedTry{id: 12077215967, deliveryID: "0b989ba4-242f-11e5-81e1-c7b6966d2516", at: now.Add(-time.Hour), statusCode: 202}
				failed := listedTry{id: 12077101234, deliveryID: "0b989ba4-242f-11e5-81e1-c7b6966d2516", at: now.Add(-2 * time.Hour), statusCode: 500}
				notHeld := listedTry{id: 12077100001, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-3 * time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(delivered, failed, notHeld).answerRedelivery(failed, notHeld)
				dataFolder := t.TempDir()
				require.NoError(t, storeIn(t, dataFolder).KeepDelivery(context.Background(), github.Delivery{ID: "0b989ba4-242f-11e5-81e1-c7b6966d2516", Event: "workflow_run", Payload: []byte(`{}`)}, now.Add(-time.Hour)))
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=1`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(notHeld)}, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery whose tries got an answer below 500 is not asked for again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				var refused []listedTry
				for n, statusCode := range []int{400, 401, 413, 499} {
					refused = append(refused, listedTry{id: int64(12077100010 + n), deliveryID: fmt.Sprintf("refused-with-%d", statusCode), at: now.Add(-time.Duration(n+1) * time.Minute), statusCode: statusCode})
				}
				serverError := listedTry{id: 12077100001, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-time.Hour), statusCode: 500}
				gitHub := newFakeGitHub().answerTries(append(refused, serverError)...).answerRedelivery(append(refused, serverError)...)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=1`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(serverError)}, gitHub.webhookRequests())
			})
		})

		t.Run("at start, the server reads the tries of the last 3 days, and asks for no older delivery", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				inside := listedTry{id: 12077100002, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-3*24*time.Hour + time.Hour), statusCode: 502}
				older := listedTry{id: 12077100001, deliveryID: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", at: now.Add(-3*24*time.Hour - time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(inside, older).answerRedelivery(inside, older)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=1`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(inside)}, gitHub.webhookRequests())
			})
		})

		t.Run("a pass asks again at most 100 deliveries, the oldest first", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				var oldestFirst []listedTry
				for n := range 101 {
					oldestFirst = append(oldestFirst, listedTry{id: int64(12077100000 + n), deliveryID: fmt.Sprintf("failed-delivery-%03d", n), at: now.Add(-time.Duration(101-n) * time.Minute), statusCode: 502})
				}
				gitHub := newFakeGitHub().answerTries(reversed(oldestFirst)...).answerRedelivery(oldestFirst...)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=100`)
				expected := []string{triesRequest}
				for _, try := range oldestFirst[:100] {
					expected = append(expected, redeliveryRequest(try))
				}
				require.Equal(t, expected, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery that the store holds takes none of the 100 places of a pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				var oldestFirst []listedTry
				for n := range 102 {
					oldestFirst = append(oldestFirst, listedTry{id: int64(12077100000 + n), deliveryID: fmt.Sprintf("failed-delivery-%03d", n), at: now.Add(-time.Duration(102-n) * time.Minute), statusCode: 502})
				}
				gitHub := newFakeGitHub().answerTries(reversed(oldestFirst)...).answerRedelivery(oldestFirst...)
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				for _, held := range oldestFirst[:2] {
					require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: held.deliveryID, Event: "workflow_job", Payload: []byte(`{}`)}, now))
				}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=100`)
				expected := []string{triesRequest}
				for _, try := range oldestFirst[2:] {
					expected = append(expected, redeliveryRequest(try))
				}
				require.Equal(t, expected, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery that GitHub sends again after the ask is worked as any delivery, and its change shows on the board", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installed := listedTry{id: 12077190011, deliveryID: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", at: time.Now().Add(-5 * time.Minute), statusCode: 0}
				sending := &sendingGitHub{
					gitHub:   newFakeGitHub().answerTries(installed).answerRedelivery(installed),
					sent:     map[string]github.Delivery{redeliveryRequest(installed): {ID: installed.deliveryID, Event: "installation", Payload: []byte(recordedPayload(t, "installation_created.json"))}},
					answered: make(chan int, 1),
				}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: sending}, io.Discard, 90)
				sending.board = board

				run(t, board)

				require.Equal(t, http.StatusAccepted, within(t, sending.answered))
				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
			})
		})

		t.Run("the server asks once at start, and not again at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failed := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: time.Now().Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(failed).answerRedelivery(failed)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)
				run(t, board)
				requireLogged(t, log, `msg="the server asked GitHub to send failed deliveries again"`)

				require.Never(t, func() bool {
					return strings.Count(strings.Join(gitHub.webhookRequests(), "\n"), triesRequest) > 1
				}, time.Second, 20*time.Millisecond)
			})
		})

		t.Run("before the setup ends, a pass asks GitHub for nothing and writes no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failed := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: time.Now().Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(failed).answerRedelivery(failed)
				log := &runningLog{}
				board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub.httpClient()})
				require.NoError(t, err)

				run(t, board)

				requireLogged(t, log, `msg="the board listens"`)
				require.Never(t, func() bool {
					return len(gitHub.webhookRequests()) > 0 || strings.Contains(log.String(), "level=WARN")
				}, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("after the setup, a board in the poll mode asks GitHub for no try of its webhook", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failed := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: time.Now().Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(failed).answerRedelivery(failed)
				log := &runningLog{}
				board := pollingBoard(t, t.TempDir(), gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `msg="the board listens"`)
				require.Never(t, func() bool {
					return len(gitHub.webhookRequests()) > 0 || strings.Contains(log.String(), "failed deliveries again")
				}, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("a pass that asks for no delivery writes no line of the deliveries asked for again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				refused := listedTry{id: 12077150420, deliveryID: "c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44", at: time.Now().Add(-time.Hour), statusCode: 401}
				gitHub := newFakeGitHub().answerTries(refused).answerRedelivery(refused)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				require.Eventually(t, func() bool { return len(gitHub.webhookRequests()) == 1 }, 5*time.Second, 10*time.Millisecond)
				require.Never(t, func() bool {
					return strings.Contains(log.String(), "the server asked GitHub to send failed deliveries again")
				}, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("each request of a pass to GitHub gives up after 10 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failed := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: time.Now().Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(failed).answerRedelivery(failed)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `msg="the server asked GitHub to send failed deliveries again" deliveries=1`)
				timesLeft := gitHub.timesLeftOfWebhookRequests()
				require.Len(t, timesLeft, 2)
				for _, timeLeft := range timesLeft {
					require.Greater(t, timeLeft, 9*time.Second)
					require.LessOrEqual(t, timeLeft, 10*time.Second)
				}
			})
		})

		t.Run("a refusal of GitHub to give the tries ends the pass with a warning that names the cause", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answer(triesRequest+" signed by the App", http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the server cannot ask GitHub to send failed deliveries again, and tries again within 10 minutes" deliveries=0 error="github.com answered 500: Server Error"`)
				require.Equal(t, []string{triesRequest}, gitHub.webhookRequests())
			})
		})

		t.Run("a delivery that GitHub cannot send again is left out with a warning that names it, and the pass asks for the next one", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				oldest := listedTry{id: 12077100001, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-3 * time.Hour), statusCode: 502}
				unknown := listedTry{id: 12077100002, deliveryID: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", at: now.Add(-2 * time.Hour), statusCode: 502}
				newest := listedTry{id: 12077100003, deliveryID: "c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44", at: now.Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().
					answerTries(newest, unknown, oldest).
					answerRedelivery(oldest, newest).
					answer(redeliveryRequest(unknown)+" signed by the App", http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server asked GitHub to send failed deliveries again" deliveries=2`)
				require.Contains(t, log.String(), `level=WARN msg="GitHub cannot send a failed delivery again" delivery=7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55 error="GitHub cannot send the delivery again: github.com answered 404: Not Found"`)
				require.Equal(t, []string{triesRequest, redeliveryRequest(oldest), redeliveryRequest(unknown), redeliveryRequest(newest)}, gitHub.webhookRequests())
			})
		})

		endingAnswers := []struct {
			name    string
			status  int
			body    string
			message string
		}{
			{name: "a validation failure, which GitHub also answers when it limits the asks,", status: http.StatusUnprocessableEntity, body: `{"message":"Validation Failed","status":"422"}`, message: "github.com answered 422: Validation Failed"},
			{name: "a server error of GitHub", status: http.StatusBadGateway, body: `{"message":"Bad Gateway","status":"502"}`, message: "github.com answered 502: Bad Gateway"},
		}
		for _, ending := range endingAnswers {
			t.Run(ending.name+" to an ask ends the pass with a warning that names the cause and the deliveries asked before it, and the server asks for no later delivery", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					now := time.Now()
					oldest := listedTry{id: 12077100001, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: now.Add(-3 * time.Hour), statusCode: 502}
					failedAsk := listedTry{id: 12077100002, deliveryID: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", at: now.Add(-2 * time.Hour), statusCode: 502}
					newest := listedTry{id: 12077100003, deliveryID: "c4d2b8e0-cb38-11f0-8a6e-3f9b1e2d7c44", at: now.Add(-time.Hour), statusCode: 502}
					gitHub := newFakeGitHub().
						answerTries(newest, failedAsk, oldest).
						answerRedelivery(oldest, newest).
						answer(redeliveryRequest(failedAsk)+" signed by the App", ending.status, ending.body)
					log := &runningLog{}
					board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

					run(t, board)

					requireLogged(t, log, `level=WARN msg="the server cannot ask GitHub to send failed deliveries again, and tries again within 10 minutes" deliveries=1 error="`+ending.message+`"`)
					require.Never(t, func() bool { return len(gitHub.webhookRequests()) > 3 }, 300*time.Millisecond, 10*time.Millisecond)
					require.Equal(t, []string{triesRequest, redeliveryRequest(oldest), redeliveryRequest(failedAsk)}, gitHub.webhookRequests())
					require.NotContains(t, log.String(), "the server asked GitHub to send failed deliveries again")
				})
			})
		}

		t.Run("a private key of the App that does not parse ends the pass with a warning that says so", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := &runningLog{}
				board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), log)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the server cannot ask GitHub to send failed deliveries again, and tries again within 10 minutes" deliveries=0 error="the private key of the App 1042117 does not parse`)
			})
		})

		t.Run("a store that cannot check its deliveries writes an error to the log, and the server asks for no delivery", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failed := listedTry{id: 12077208800, deliveryID: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", at: time.Now().Add(-time.Hour), statusCode: 502}
				gitHub := newFakeGitHub().answerTries(failed).answerRedelivery(failed)
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				execute(t, asOperator(t, dataFolder), `ALTER TABLE deliveries RENAME TO deliveries_aside`)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the server cannot check which failed deliveries the store holds, and tries again within 10 minutes"`)
				require.Equal(t, []string{triesRequest}, gitHub.webhookRequests())
			})
		})

		t.Run("a stop of the server ends a pass in progress with no warning", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub()
				gitHub.hang = true
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)
				stop := runUntilStopped(t, board)
				require.Eventually(t, func() bool { return len(gitHub.webhookRequests()) == 1 }, 5*time.Second, 10*time.Millisecond)

				stop()

				require.NotContains(t, log.String(), "the server cannot ask GitHub to send failed deliveries again")
			})
		})
	})
}

type sendingGitHub struct {
	gitHub   *fakeGitHub
	board    *server.Server
	sent     map[string]github.Delivery
	answered chan int
}

func (g *sendingGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := g.gitHub.RoundTrip(r)
	if delivery, found := g.sent[r.Method+" "+r.URL.String()]; found && err == nil {
		payload := string(delivery.Payload)
		g.answered <- postDelivery(g.board, delivery.ID, delivery.Event, payload, signedWith(webhookSecretOfTheApp, payload)).Code
	}
	return response, err
}

func reversed(tries []listedTry) []listedTry {
	newestFirst := slices.Clone(tries)
	slices.Reverse(newestFirst)
	return newestFirst
}
