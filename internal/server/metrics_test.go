//go:build unit

package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestMetrics(t *testing.T) {
	t.Run("answer", func(t *testing.T) {
		t.Run("the answer is 200 with the content type of the text format of Prometheus 0.0.4, each line of a number follows its HELP and TYPE lines, and the local mode gives no line of failed deliveries", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardOfLogin(t, t.TempDir(), gitHubOfLocalPayments(), &ghLogin{token: tokenOfTheSession}, io.Discard)
				time.Sleep(42 * time.Second)

				response := get(board, atLoopback+"/metrics")

				require.Equal(t, http.StatusOK, response.Code)
				require.Equal(t, "text/plain; version=0.0.4; charset=utf-8", response.Header().Get("Content-Type"))
				require.Equal(t, `# HELP gh_pipeline_time_since_last_successful_read_seconds The whole seconds since the newest successful read from GitHub, or since the start of the board while no read succeeded.
# TYPE gh_pipeline_time_since_last_successful_read_seconds gauge
gh_pipeline_time_since_last_successful_read_seconds 42
# HELP gh_pipeline_failed_reads_total The reads from GitHub that failed since the start of the board.
# TYPE gh_pipeline_failed_reads_total counter
gh_pipeline_failed_reads_total 0
`, response.Body.String())
			})
		})
	})

	t.Run("time since the last successful read", func(t *testing.T) {
		t.Run("the line gives the whole seconds since the newest successful read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)

				time.Sleep(2*time.Minute + 30*time.Second + 900*time.Millisecond)
				synctest.Wait()

				require.Equal(t, "30", metricOf(t, get(board, "/metrics").Body.String(), "gh_pipeline_time_since_last_successful_read_seconds"))
			})
		})

		t.Run("while no read succeeded since the start of the board, the line counts from the start", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				gitHub.stopAnswering()
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)

				time.Sleep(3*time.Minute + 20*time.Second)
				synctest.Wait()

				require.Equal(t, "200", metricOf(t, get(board, "/metrics").Body.String(), "gh_pipeline_time_since_last_successful_read_seconds"))
			})
		})
	})

	t.Run("failed reads", func(t *testing.T) {
		t.Run("the counter is 0 after a start, and adds one for each failed read of the board", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithServerErrors{gitHub: gitHubOfPayments(), pathPrefixes: []string{"/rate_limit"}}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				synctest.Wait()
				atStart := metricOf(t, get(board, "/metrics").Body.String(), "gh_pipeline_failed_reads_total")

				time.Sleep(3*time.Minute + 30*time.Second)
				synctest.Wait()

				require.Equal(t, []string{"0", "3"}, []string{atStart, metricOf(t, get(board, "/metrics").Body.String(), "gh_pipeline_failed_reads_total")})
			})
		})
	})

	t.Run("failed deliveries", func(t *testing.T) {
		const failedDeliveries = "gh_pipeline_failed_webhook_deliveries_total"
		const anotherSecret = "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f"

		for _, request := range []struct {
			name string
			code int
			post func(t *testing.T, board *server.Server) *httptest.ResponseRecorder
		}{
			{name: "a request with no valid signature", code: http.StatusUnauthorized, post: func(t *testing.T, board *server.Server) *httptest.ResponseRecorder {
				return postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(anotherSecret, pingPayload))
			}},
			{name: "a payload above 25 MB", code: http.StatusRequestEntityTooLarge, post: func(t *testing.T, board *server.Server) *httptest.ResponseRecorder {
				payload := `{"zen":"` + strings.Repeat("a", 25<<20+1-len(`{"zen":""}`)) + `"}`
				return postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", payload, signedWith(webhookSecretOfTheApp, payload))
			}},
			{name: "a signed request with no delivery ID", code: http.StatusBadRequest, post: func(t *testing.T, board *server.Server) *httptest.ResponseRecorder {
				return postDelivery(board, "", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))
			}},
			{name: "a signed request with no event", code: http.StatusBadRequest, post: func(t *testing.T, board *server.Server) *httptest.ResponseRecorder {
				return postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))
			}},
			{name: "a delivery that the store cannot keep", code: http.StatusInternalServerError, post: func(t *testing.T, board *server.Server) *httptest.ResponseRecorder {
				require.NoError(t, board.Close())
				return postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))
			}},
		} {
			t.Run("after the setup, "+request.name+" adds one to the counter", func(t *testing.T) {
				board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

				response := request.post(t, board)

				require.Equal(t, request.code, response.Code)
				require.Equal(t, "1", metricOf(t, get(board, "/metrics").Body.String(), failedDeliveries))
			})
		}

		t.Run("each failed delivery adds one", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(anotherSecret, pingPayload))
			postDelivery(board, "", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, "2", metricOf(t, get(board, "/metrics").Body.String(), failedDeliveries))
		})

		t.Run("a delivery that gets 202, also one whose ID the store already holds, adds nothing", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)

			first := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))
			again := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, []int{http.StatusAccepted, http.StatusAccepted}, []int{first.Code, again.Code})
			require.Equal(t, "0", metricOf(t, get(board, "/metrics").Body.String(), failedDeliveries))
		})

		t.Run("a request before the end of the setup adds nothing", func(t *testing.T) {
			board, err := newBoard(t, config(t.TempDir(), "https://board.example.com"))
			require.NoError(t, err)

			response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, http.StatusUnauthorized, response.Code)
			require.Equal(t, "0", metricOf(t, get(board, "/metrics").Body.String(), failedDeliveries))
		})

		for name, board := range map[string]func(t *testing.T) *server.Server{
			"with webhooks": func(t *testing.T) *server.Server {
				return boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)
			},
			"in the poll mode": func(t *testing.T) *server.Server {
				return pollingBoard(t, t.TempDir(), newFakeGitHub().httpClient(), io.Discard)
			},
		} {
			t.Run(name+", the answer gives the counter after its HELP and TYPE lines, 0 after a start", func(t *testing.T) {
				body := get(board(t), "/metrics").Body.String()

				require.Contains(t, body, `# HELP gh_pipeline_failed_webhook_deliveries_total The requests to /webhooks after the end of the setup that the board did not answer with 202, since the start of the board.
# TYPE gh_pipeline_failed_webhook_deliveries_total counter
gh_pipeline_failed_webhook_deliveries_total 0
`)
			})
		}

		t.Run("the line holds no delivery ID", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)
			postDelivery(board, "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10", "ping", pingPayload, signedWith(anotherSecret, pingPayload))

			body := get(board, "/metrics").Body.String()

			require.NotContains(t, body, "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10")
			require.Equal(t, "1", metricOf(t, body, failedDeliveries))
		})
	})

	t.Run("local mode", func(t *testing.T) {
		t.Run("in the local mode, /metrics answers 200 at a loopback host", func(t *testing.T) {
			board := localBoardOfLogin(t, t.TempDir(), gitHubOfLocalPayments(), &ghLogin{token: tokenOfTheSession}, io.Discard)

			response := get(board, atLoopback+"/metrics")

			require.Equal(t, http.StatusOK, response.Code)
		})
	})

	t.Run("side effects", func(t *testing.T) {
		t.Run("with a GitHub App, the answer holds no repository name, no token and no data of a commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				for _, private := range []string{"octo-org", "payments", tokenOfOctoOrg, addRetryToPayments.SHA, addRetryToPayments.Subject} {
					require.NotContains(t, body, private)
				}
				require.Contains(t, body, "gh_pipeline_failed_reads_total 0")
			})
		})

		t.Run("a GET of /metrics makes no call to GitHub: the requests, the reads of the rate limit and the webhook requests of the fake GitHub do not grow", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()
				requests, rateLimitReads, webhookRequests := len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())

				for range 3 {
					require.Equal(t, http.StatusOK, get(board, "/metrics").Code)
				}

				require.Equal(t, []int{requests, rateLimitReads, webhookRequests}, []int{len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())})
				require.NotZero(t, rateLimitReads)
			})
		})
	})
}

func metricOf(t *testing.T, body, name string) string {
	t.Helper()
	found := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + ` (\S+)$`).FindStringSubmatch(body)
	require.Len(t, found, 2, body)
	return found[1]
}
