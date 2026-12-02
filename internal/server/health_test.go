//go:build unit

package server_test

import (
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestHealth(t *testing.T) {
	const (
		allWork            = "store: ok\ngithub: ok\n"
		storeFails         = "store: the board cannot read its store\ngithub: ok\n"
		gitHubFails        = "store: ok\ngithub: no read from GitHub succeeded in the last 10 minutes\n"
		bothFail           = "store: the board cannot read its store\ngithub: no read from GitHub succeeded in the last 10 minutes\n"
		renameStore        = `ALTER TABLE repositories RENAME TO repositories_aside`
		plainTextUTF8      = "text/plain; charset=utf-8"
		justOverTenMinutes = 10*time.Minute + time.Second
	)

	t.Run("answer", func(t *testing.T) {
		t.Run("a board whose store works and whose newest successful read is less than 10 minutes old answers 200, with a plain text body that gives the store and GitHub as ok", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := runningBoardWithCommit(t, t.TempDir(), gitHubOfPayments(), io.Discard)

				time.Sleep(30 * time.Minute)
				synctest.Wait()
				response := get(board, "/health")

				require.Equal(t, http.StatusOK, response.Code)
				require.Equal(t, plainTextUTF8, response.Header().Get("Content-Type"))
				require.Equal(t, allWork, response.Body.String())
			})
		})
	})

	t.Run("store", func(t *testing.T) {
		t.Run("a store whose read of the repositories fails makes the answer 503, and the body names the store as the part that failed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), io.Discard)
				execute(t, asOperator(t, dataFolder), renameStore)

				response := get(board, "/health")

				require.Equal(t, http.StatusServiceUnavailable, response.Code)
				require.Equal(t, storeFails, response.Body.String())
			})
		})

		t.Run("when the read of the store fails, the part of GitHub judges by the time alone, so a board with no repository fails it more than 10 minutes after the start with no successful read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := backfillingBoard(t, dataFolder, gitHubOfPayments().httpClient(), io.Discard, 90)
				execute(t, asOperator(t, dataFolder), renameStore)
				run(t, board)

				time.Sleep(justOverTenMinutes)
				synctest.Wait()
				response := get(board, "/health")

				require.Equal(t, http.StatusServiceUnavailable, response.Code)
				require.Equal(t, bothFail, response.Body.String())
			})
		})
	})

	t.Run("github", func(t *testing.T) {
		t.Run("after GitHub stops answering, the answer stays 200 until 10 minutes after the newest successful read, and then is 503 with a body that names GitHub and the 10 minutes", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				gitHub.stopAnswering()

				time.Sleep(10 * time.Minute)
				synctest.Wait()
				atTenMinutes := get(board, "/health")
				time.Sleep(time.Second)
				synctest.Wait()
				afterTenMinutes := get(board, "/health")

				require.Equal(t, []int{http.StatusOK, http.StatusServiceUnavailable}, []int{atTenMinutes.Code, afterTenMinutes.Code})
				require.Equal(t, gitHubFails, afterTenMinutes.Body.String())
			})
		})

		t.Run("while no read succeeded since the start of the board, the 10 minutes count from the start", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				gitHub.stopAnswering()
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)

				time.Sleep(10 * time.Minute)
				synctest.Wait()
				atTenMinutes := get(board, "/health")
				time.Sleep(time.Second)
				synctest.Wait()
				afterTenMinutes := get(board, "/health")

				require.Equal(t, []int{http.StatusOK, http.StatusServiceUnavailable}, []int{atTenMinutes.Code, afterTenMinutes.Code})
				require.Equal(t, gitHubFails, afterTenMinutes.Body.String())
			})
		})

		t.Run("after GitHub answers again, the next read of the rate limit makes the answer 200 again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				run(t, board)
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				gitHub.stopAnswering()
				time.Sleep(justOverTenMinutes)
				synctest.Wait()
				duringProblem := get(board, "/health").Code

				gitHub.answerAgain()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				response := get(board, "/health")

				require.Equal(t, http.StatusServiceUnavailable, duringProblem)
				require.Equal(t, http.StatusOK, response.Code)
				require.Equal(t, allWork, response.Body.String())
			})
		})

		for _, board := range []struct {
			name  string
			board func(t *testing.T, dataFolder string, gitHub *fakeGitHub) *server.Server
		}{
			{name: "before the end of the setup", board: func(t *testing.T, dataFolder string, gitHub *fakeGitHub) *server.Server {
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: discardLog(), HTTPClient: gitHub.httpClient()})
				require.NoError(t, err)
				return board
			}},
			{name: "after the setup, with no installation", board: func(t *testing.T, dataFolder string, gitHub *fakeGitHub) *server.Server {
				return backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
			}},
		} {
			t.Run("a board whose store holds no repository, "+board.name+", passes the part of GitHub more than 10 minutes after the start with no read", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := gitHubOfPayments()
					running := board.board(t, t.TempDir(), gitHub)
					run(t, running)

					time.Sleep(30 * time.Minute)
					synctest.Wait()
					response := get(running, "/health")

					require.Empty(t, gitHub.rateLimitReads())
					require.Equal(t, http.StatusOK, response.Code)
					require.Equal(t, allWork, response.Body.String())
				})
			})
		}
	})

	t.Run("local mode", func(t *testing.T) {
		t.Run("in the local mode, /health answers 200 at a loopback host", func(t *testing.T) {
			board := localBoardOfLogin(t, t.TempDir(), gitHubOfLocalPayments(), &ghLogin{token: tokenOfTheSession}, io.Discard)

			response := get(board, atLoopback+"/health")

			require.Equal(t, http.StatusOK, response.Code)
			require.Equal(t, allWork, response.Body.String())
		})
	})

	t.Run("side effects", func(t *testing.T) {
		t.Run("a GET of /health makes no call to GitHub: the requests, the reads of the rate limit and the webhook requests of the fake GitHub do not grow", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				time.Sleep(90 * time.Second)
				synctest.Wait()
				requests, rateLimitReads, webhookRequests := len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())

				for range 3 {
					require.Equal(t, http.StatusOK, get(board, "/health").Code)
				}

				require.Equal(t, []int{requests, rateLimitReads, webhookRequests}, []int{len(gitHub.requests()), len(gitHub.rateLimitReads()), len(gitHub.webhookRequests())})
				require.NotZero(t, rateLimitReads)
			})
		})

		t.Run("a GET of /health with a store that fails writes no log line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := runningBoardWithCommit(t, dataFolder, gitHubOfPayments(), log)
				execute(t, asOperator(t, dataFolder), renameStore)
				synctest.Wait()
				linesBefore := log.String()

				response := get(board, "/health")

				require.Equal(t, http.StatusServiceUnavailable, response.Code)
				require.Equal(t, linesBefore, log.String())
			})
		})
	})
}
