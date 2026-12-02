//go:build unit

package server_test

import (
	"io"
	"net/http"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMetrics(t *testing.T) {
	t.Run("answer", func(t *testing.T) {
		t.Run("the answer is 200 with the content type of the text format of Prometheus 0.0.4, and each line of a number follows its HELP and TYPE lines", func(t *testing.T) {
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
