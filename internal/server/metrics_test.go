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

	"github.com/hpcsc/gh-pipeline/internal/github"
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

	t.Run("rate limits of the installations", func(t *testing.T) {
		const remainingOfOctoOrg = `gh_pipeline_rate_limit_remaining{installation="52817394"}`

		t.Run("after an answer with the headers of the rate limit to a read with the installation token, the answer gives its calls left and its reset in Unix seconds, each a gauge after its HELP and TYPE lines, with the ID of the installation as its label", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments().answerRateLimitWithHeader(tokenOfOctoOrg, 5000, 4990, fakeClockStart.Add(time.Hour)), io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				require.Contains(t, body, `# HELP gh_pipeline_rate_limit_remaining The calls that the rate limit of each installation has left until its reset, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_remaining gauge
gh_pipeline_rate_limit_remaining{installation="52817394"} 4990
# HELP gh_pipeline_rate_limit_reset_timestamp_seconds The time when the rate limit of each installation resets, in Unix seconds, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_reset_timestamp_seconds gauge
gh_pipeline_rate_limit_reset_timestamp_seconds{installation="52817394"} 946688400
`)
			})
		})

		t.Run("after its reset, an installation keeps the calls left and the reset of its newest answer while no newer answer gives the headers", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerWithHeader(
					"GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfOctoOrg, http.StatusOK,
					`{"id":718302541,"full_name":"octo-org/payments","default_branch":"main"}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946684860"}},
				)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				time.Sleep(3 * time.Minute)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				require.NotZero(t, gitHub.rateLimitReads())
				require.Equal(t, []string{"4980", "946684860"}, []string{metricOf(t, body, remainingOfOctoOrg), metricOf(t, body, `gh_pipeline_rate_limit_reset_timestamp_seconds{installation="52817394"}`)})
			})
		})

		for _, job := range []struct {
			name  string
			board func(t *testing.T) *server.Server
		}{
			{name: "the backfill", board: func(t *testing.T) *server.Server {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answerWithHeader(
					"GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfOctoOrg, http.StatusOK,
					`{"id":718302541,"full_name":"octo-org/payments","default_branch":"main"}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}},
				)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)
				return board
			}},
			{name: "the worker", board: func(t *testing.T) *server.Server {
				gitHub := gitHubOfPayments().answerWithHeader(
					jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusOK, `{"total_count":0,"jobs":[]}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}},
				)
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))
				return board
			}},
			{name: "the poll", board: func(t *testing.T) *server.Server {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerWithHeader(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusOK, addRetryToPayments.SHA,
						http.Header{"Etag": {`"` + addRetryToPayments.SHA + `"`}, "X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}}).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)
				holdCommit(t, dataFolder)
				run(t, board)
				return board
			}},
		} {
			t.Run("the read of "+job.name+" gives the rate limit of the installation of its repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					board := job.board(t)
					synctest.Wait()

					require.Equal(t, "4980", metricOf(t, get(board, "/metrics").Body.String(), remainingOfOctoOrg))
				})
			})
		}

		t.Run("two installations give the lines of each, in the order of their IDs", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				dotfilesOfOctocat := github.Repository{ID: 802144967, InstallationID: 49120386, Owner: "octocat", Name: "dotfiles"}
				const tokenOfOctocat = "ghs_29D4f61B3a8c7E5d9F0b2A4c6E8d0F1a3B5c"
				gitHub := gitHubOfPayments().
					answerInstallationToken(49120386, tokenOfOctocat).
					answerWithHeader("GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfOctoOrg, http.StatusOK,
						`{"id":718302541,"full_name":"octo-org/payments","default_branch":"main"}`,
						http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}}).
					answerWithHeader("GET https://api.github.com/repos/octocat/dotfiles Bearer "+tokenOfOctocat, http.StatusOK,
						`{"id":802144967,"full_name":"octocat/dotfiles","default_branch":"main"}`,
						http.Header{"X-Ratelimit-Limit": {"15000"}, "X-Ratelimit-Remaining": {"14200"}, "X-Ratelimit-Reset": {"946686600"}})
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				installRepositories(t, opened, dotfilesOfOctocat)
				run(t, board)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				require.Contains(t, body, `# TYPE gh_pipeline_rate_limit_remaining gauge
gh_pipeline_rate_limit_remaining{installation="49120386"} 14200
gh_pipeline_rate_limit_remaining{installation="52817394"} 4980
`)
				require.Contains(t, body, `# TYPE gh_pipeline_rate_limit_reset_timestamp_seconds gauge
gh_pipeline_rate_limit_reset_timestamp_seconds{installation="49120386"} 946686600
gh_pipeline_rate_limit_reset_timestamp_seconds{installation="52817394"} 946688400
`)
			})
		})

		t.Run("an installation that no answer gave has no line, also after the answer to the request for its installation token, which the App signs itself", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments().answerWithHeader(
					"POST https://api.github.com/app/installations/52817394/access_tokens signed by the App", http.StatusCreated,
					mustJSON(map[string]any{"token": tokenOfOctoOrg, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}),
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4999"}, "X-Ratelimit-Reset": {"946688400"}},
				)
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				require.Contains(t, gitHub.requests(), "POST https://api.github.com/app/installations/52817394/access_tokens")
				require.NotZero(t, gitHub.rateLimitReads())
				require.NotContains(t, body, "gh_pipeline_rate_limit")
				require.Contains(t, body, "gh_pipeline_failed_reads_total 0")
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

	t.Run("rate limit of the local mode", func(t *testing.T) {
		const remainingOfTheToken = "gh_pipeline_rate_limit_remaining"

		t.Run("after an answer with the headers of the rate limit to the read of the rate limit with the token of gh, the answer gives its calls left and its reset in Unix seconds, each a gauge after its HELP and TYPE lines, with no label", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfLocalPayments().answerRateLimitWithHeader(tokenOfTheSession, 5000, 4990, fakeClockStart.Add(time.Hour))
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				run(t, board)
				time.Sleep(20 * time.Second)
				synctest.Wait()

				body := get(board, atLoopback+"/metrics").Body.String()

				require.NotZero(t, gitHub.rateLimitReads())
				require.Contains(t, body, `# HELP gh_pipeline_rate_limit_remaining The calls that the rate limit of the token of gh has left until its reset, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_remaining gauge
gh_pipeline_rate_limit_remaining 4990
# HELP gh_pipeline_rate_limit_reset_timestamp_seconds The time when the rate limit of the token of gh resets, in Unix seconds, from the newest answer of GitHub.
# TYPE gh_pipeline_rate_limit_reset_timestamp_seconds gauge
gh_pipeline_rate_limit_reset_timestamp_seconds 946688400
`)
			})
		})

		for _, job := range []struct {
			name   string
			gitHub func() *fakeGitHub
		}{
			{name: "the backfill", gitHub: func() *fakeGitHub {
				return gitHubOfLocalPayments().answerWithHeader(
					"GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfTheSession, http.StatusOK,
					`{"id":718302541,"full_name":"octo-org/payments","default_branch":"trunk"}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}},
				)
			}},
			{name: "the poll", gitHub: func() *fakeGitHub {
				return gitHubOfLocalPayments().answerWithHeader(
					newestCommitRequest(paymentsOfOctoOrg, tokenOfTheSession), http.StatusOK, addRetryToPayments.SHA,
					http.Header{"Etag": {`"` + addRetryToPayments.SHA + `"`}, "X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946688400"}},
				)
			}},
		} {
			t.Run("the read of "+job.name+" gives the rate limit of the token of gh", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					board := localBoardOfLogin(t, t.TempDir(), job.gitHub(), &ghLogin{token: tokenOfTheSession}, io.Discard)
					run(t, board)
					time.Sleep(20 * time.Second)
					synctest.Wait()

					require.Equal(t, "4980", metricOf(t, get(board, atLoopback+"/metrics").Body.String(), remainingOfTheToken))
				})
			})
		}

		t.Run("after an answer at one half of the rate limit, the reads that the stop refuses send no request and leave the lines as they are", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfLocalPayments().answerWithHeader(
					"GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfTheSession, http.StatusOK,
					`{"id":718302541,"full_name":"octo-org/payments","default_branch":"trunk"}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {"946688400"}},
				)
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				run(t, board)
				synctest.Wait()
				atTheStop := len(gitHub.requests()) + len(gitHub.rateLimitReads())
				remainingAtTheStop := metricOf(t, get(board, atLoopback+"/metrics").Body.String(), remainingOfTheToken)

				time.Sleep(3 * time.Minute)
				synctest.Wait()

				body := get(board, atLoopback+"/metrics").Body.String()
				require.Equal(t, atTheStop, len(gitHub.requests())+len(gitHub.rateLimitReads()))
				require.Equal(t, []string{"2500", "2500", "946688400"}, []string{remainingAtTheStop, metricOf(t, body, remainingOfTheToken), metricOf(t, body, "gh_pipeline_rate_limit_reset_timestamp_seconds")})
			})
		})

		t.Run("after its reset, the token of gh keeps the calls left and the reset of its newest answer while no newer answer gives the headers", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfLocalPayments().answerWithHeader(
					"GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfTheSession, http.StatusOK,
					`{"id":718302541,"full_name":"octo-org/payments","default_branch":"trunk"}`,
					http.Header{"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"4980"}, "X-Ratelimit-Reset": {"946684860"}},
				)
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				run(t, board)
				time.Sleep(3 * time.Minute)
				synctest.Wait()

				body := get(board, atLoopback+"/metrics").Body.String()

				require.NotZero(t, gitHub.rateLimitReads())
				require.Equal(t, []string{"4980", "946684860"}, []string{metricOf(t, body, remainingOfTheToken), metricOf(t, body, "gh_pipeline_rate_limit_reset_timestamp_seconds")})
			})
		})
	})

	t.Run("side effects", func(t *testing.T) {
		t.Run("with a GitHub App, the answer holds no repository name, no account, no token and no data of a commit, also with the lines of a rate limit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments().answerRateLimitWithHeader(tokenOfOctoOrg, 5000, 4990, fakeClockStart.Add(time.Hour)), io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()

				body := get(board, "/metrics").Body.String()

				for _, private := range []string{"octo-org", "payments", "octocat", tokenOfOctoOrg, addRetryToPayments.SHA, addRetryToPayments.Subject} {
					require.NotContains(t, body, private)
				}
				require.Contains(t, body, "gh_pipeline_failed_reads_total 0")
				require.Contains(t, body, `gh_pipeline_rate_limit_remaining{installation="52817394"} 4990`)
			})
		})

		t.Run("a GET of /metrics makes no call to GitHub, also with the lines of a rate limit: the requests, the reads of the rate limit and the webhook requests of the fake GitHub do not grow", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments().answerRateLimitWithHeader(tokenOfOctoOrg, 5000, 4990, fakeClockStart.Add(time.Hour))
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()
				requests, rateLimitReads, webhookRequests := len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())

				for range 3 {
					require.Contains(t, get(board, "/metrics").Body.String(), `gh_pipeline_rate_limit_remaining{installation="52817394"} 4990`)
				}

				require.Equal(t, []int{requests, rateLimitReads, webhookRequests}, []int{len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())})
				require.NotZero(t, rateLimitReads)
			})
		})

		t.Run("in the local mode, the answer holds no host, no repository and no token, also with the lines of the rate limit, and a GET of /metrics makes no call to GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfLocalPayments().answerRateLimitWithHeader(tokenOfTheSession, 5000, 4990, fakeClockStart.Add(time.Hour))
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, io.Discard)
				run(t, board)
				time.Sleep(20 * time.Second)
				synctest.Wait()
				requests, rateLimitReads := len(gitHub.requests()), len(gitHub.rateLimitReads())

				var bodies []string
				for range 3 {
					bodies = append(bodies, get(board, atLoopback+"/metrics").Body.String())
				}

				require.Equal(t, []int{requests, rateLimitReads}, []int{len(gitHub.requests()), len(gitHub.rateLimitReads())})
				for _, body := range bodies {
					for _, private := range []string{"github.com", "octo-org", "payments", tokenOfTheSession, addRetryToPayments.SHA} {
						require.NotContains(t, body, private)
					}
					require.Contains(t, body, "gh_pipeline_rate_limit_remaining 4990\n")
				}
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
