//go:build unit

package server_test

import (
	"io"
	"net/http"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestConnectionChecker(t *testing.T) {
	const paymentsPath = "/repositories/octo-org/payments"

	t.Run("when", func(t *testing.T) {
		t.Run("with webhooks and no delivery, the first read of the rate limit comes one minute after the start, and each next one a minute after the one before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				gitHub := gitHubOfPayments()
				runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)

				time.Sleep(3*time.Minute + 30*time.Second)
				synctest.Wait()

				require.Equal(t, []time.Duration{time.Minute, 2 * time.Minute, 3 * time.Minute}, sinceStart(startedAt, gitHub.rateLimitReads()))
			})
		})

		t.Run("a read of the worker comes in the place of the next read of the rate limit, which comes a minute after the read of the worker", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)
				time.Sleep(90 * time.Second)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", time.Now().Add(-time.Hour))
				synctest.Wait()

				time.Sleep(90 * time.Second)
				synctest.Wait()

				require.Contains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments/actions/runs/30433642/jobs?filter=latest&per_page=100")
				require.Equal(t, []time.Duration{time.Minute, 150 * time.Second}, sinceStart(startedAt, gitHub.rateLimitReads()))
			})
		})

		t.Run("a board whose poll reads every 15 seconds makes no read of the rate limit other than the read of the poll after each pass", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)
				holdCommit(t, dataFolder)
				run(t, board)

				time.Sleep(2*time.Minute + 5*time.Second)
				synctest.Wait()

				var everyPass []time.Duration
				for pass := time.Duration(0); pass <= 2*time.Minute; pass += 15 * time.Second {
					everyPass = append(everyPass, pass)
				}
				require.Equal(t, everyPass, sinceStart(startedAt, gitHub.rateLimitReads()))
			})
		})
	})

	t.Run("note", func(t *testing.T) {
		t.Run("with webhooks and no delivery, a board whose GitHub stops answering shows the note on the page of a repository and on its environments page within 2 minutes, and an open page gets an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				run(t, board)
				synctest.Wait()
				stream := openStream(board, paymentsPath+"/updates", viewer)
				defer stream.close(t)
				synctest.Wait()
				eventsBefore := len(stream.events())

				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				require.Equal(t, eventsBefore+1, len(stream.events()))
				for _, path := range []string{paymentsPath, paymentsPath + "/environments"} {
					require.Equal(t, readProblemNote{
						text:     "The board cannot reach GitHub. The data is from before the start of the board at 2000-01-01 00:00 UTC.",
						datetime: "2000-01-01T00:00:00Z",
					}, readProblemNoteOf(t, getAs(board, path, viewer).Body.String()), path)
				}
			})
		})

		t.Run("with webhooks and no delivery, after GitHub answers again, the note goes within 2 minutes with no reload: an open page gets an update, and the page that it fetches has the note hidden", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments())
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				run(t, board)
				synctest.Wait()
				stream := openStream(board, paymentsPath+"/updates", viewer)
				defer stream.close(t)
				synctest.Wait()
				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				eventsDuringProblem := len(stream.events())
				noteDuringProblem := readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String())

				gitHub.answerAgain()
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				require.False(t, noteDuringProblem.hidden)
				require.Equal(t, eventsDuringProblem+1, len(stream.events()))
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String()))
			})
		})

		t.Run("while gh holds no token, the page shows the message of the token problem and no note of failed reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardOfLogin(t, t.TempDir(), refusingGitHub(gitHubOfLocalPayments()), &ghLogin{}, &runningLog{})

				run(t, board)
				time.Sleep(3 * time.Minute)
				synctest.Wait()

				page := get(board, atLoopback+paymentsPath).Body.String()
				require.Contains(t, textOf(partOf(t, page, "token-problem")), "gh holds no token for github.com")
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page))
			})
		})

		t.Run("in the local mode, while the poll waits for the reset, a board whose GitHub stops answering shows the note within 2 minutes from the read of the rate limit alone", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubThatStops(gitHubOfLocalPayments().answerRateLimit(tokenOfTheSession, 5000, 2501, time.Now().Add(time.Hour)))
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				time.Sleep(30 * time.Second)
				synctest.Wait()

				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				require.Equal(t, readProblemNote{text: "The board cannot reach GitHub. The data is from 2000-01-01 00:00 UTC.", datetime: "2000-01-01T00:00:15Z"}, readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String()))
			})
		})
	})

	t.Run("client", func(t *testing.T) {
		t.Run("with a GitHub App, the job reads the rate limit with an installation token of the App", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments()
				runningBoardWithCommit(t, t.TempDir(), gitHub, io.Discard)

				time.Sleep(90 * time.Second)
				synctest.Wait()

				require.Equal(t, []string{"Bearer " + tokenOfOctoOrg}, authorizationsOf(gitHub.rateLimitReads()))
			})
		})

		t.Run("in the local mode, while the poll waits for the reset of the rate limit, the job reads the rate limit with the token of gh a minute after the newest read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfLocalPayments().answerRateLimit(tokenOfTheSession, 5000, 2501, time.Now().Add(time.Hour))
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				time.Sleep(30 * time.Second)
				synctest.Wait()
				readsOfThePoll := gitHub.rateLimitReads()
				newestReadOfThePoll := readsOfThePoll[len(readsOfThePoll)-1].at

				time.Sleep(3 * time.Minute)
				synctest.Wait()

				require.Equal(t,
					[]rateLimitRead{
						{at: newestReadOfThePoll.Add(time.Minute), authorization: "Bearer " + tokenOfTheSession},
						{at: newestReadOfThePoll.Add(2 * time.Minute), authorization: "Bearer " + tokenOfTheSession},
						{at: newestReadOfThePoll.Add(3 * time.Minute), authorization: "Bearer " + tokenOfTheSession},
					},
					gitHub.rateLimitReads()[len(readsOfThePoll):])
			})
		})

		t.Run("a board with no repository in the store reads nothing", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubOfPayments()
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), io.Discard, 90)
				run(t, board)

				time.Sleep(3 * time.Minute)
				synctest.Wait()

				require.Empty(t, gitHub.rateLimitReads())
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("a board whose setup of the App has not ended reads nothing", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: discardLog(), HTTPClient: gitHub.httpClient()})
				require.NoError(t, err)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				run(t, board)

				time.Sleep(3 * time.Minute)
				synctest.Wait()

				require.Empty(t, gitHub.rateLimitReads())
				require.Empty(t, gitHub.requests())
			})
		})
	})

	t.Run("errors", func(t *testing.T) {
		t.Run("a store error at the read of the repositories writes a log line, and the job tries again a minute later", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := gitHubOfPayments()
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				holdCommit(t, dataFolder)
				operator := asOperator(t, dataFolder)
				execute(t, operator, `ALTER TABLE repositories RENAME TO repositories_aside`)
				run(t, board)
				time.Sleep(90 * time.Second)
				synctest.Wait()
				execute(t, operator, `ALTER TABLE repositories_aside RENAME TO repositories`)

				time.Sleep(time.Minute)
				synctest.Wait()

				require.Equal(t, []time.Duration{time.Minute}, timesOfLine(t, startedAt, log, `level=ERROR msg="the board cannot read the repositories of the store to check its connection to GitHub, and tries again in a minute"`))
				require.Equal(t, []time.Duration{2 * time.Minute}, sinceStart(startedAt, gitHub.rateLimitReads()))
			})
		})

		t.Run("a stop of the board during a read of the job ends it with no note and no log line", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				held := &holdingGitHub{gitHub: gitHubOfPayments(), held: "/rate_limit", arrived: make(chan struct{}), release: make(chan struct{})}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: held}, log, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				stop := runUntilStopped(t, board)
				time.Sleep(time.Minute)
				within(t, held.arrived)
				linesBeforeStop := log.String()

				stop()

				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String()))
				require.Equal(t, linesBeforeStop, log.String())
			})
		})
	})
}

func sinceStart(startedAt time.Time, reads []rateLimitRead) []time.Duration {
	var times []time.Duration
	for _, read := range reads {
		times = append(times, read.at.Sub(startedAt))
	}
	return times
}

func authorizationsOf(reads []rateLimitRead) []string {
	var authorizations []string
	for _, read := range reads {
		authorizations = append(authorizations, read.authorization)
	}
	return authorizations
}

func timesOfLine(t *testing.T, startedAt time.Time, log *runningLog, line string) []time.Duration {
	var times []time.Duration
	for _, found := range regexp.MustCompile(`time=(\S+) `+regexp.QuoteMeta(line)).FindAllStringSubmatch(log.String(), -1) {
		at, err := time.Parse(time.RFC3339Nano, found[1])
		require.NoError(t, err)
		times = append(times, at.Sub(startedAt))
	}
	return times
}
