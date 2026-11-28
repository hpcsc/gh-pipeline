//go:build unit

package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

const tokenOfOctocat = "ghs_29D4f61B3a8c7E5d9F0b2A4c6E8d0F1a3B5c"

var dotfilesOfOctocat = github.Repository{ID: 402918377, InstallationID: 61029384, Owner: "octocat", Name: "dotfiles"}

func TestInstallationPoller(t *testing.T) {
	octoOrg := func(repositories ...github.Repository) installationOfTheApp {
		return installationOfTheApp{id: 52817394, account: "octo-org", token: tokenOfOctoOrg, repositories: repositories}
	}
	octocat := func(repositories ...github.Repository) installationOfTheApp {
		return installationOfTheApp{id: 61029384, account: "octocat", token: tokenOfOctocat, repositories: repositories}
	}
	readsOfInstallations := func(gitHub *fakeGitHub) []string {
		return slices.DeleteFunc(slices.Clone(gitHub.requests()), func(request string) bool {
			return !strings.HasPrefix(request, installationsOfTheAppRequest) && !strings.HasPrefix(request, installationRepositoriesRequest)
		})
	}

	t.Run("poll", func(t *testing.T) {
		t.Run("in the poll mode, after the setup, the board reads the installations of the App at start, and the store keeps each listed installation and repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg, ledgerOfOctoOrg), octocat(dotfilesOfOctocat))
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg, dotfilesOfOctocat})
			})
		})

		t.Run("the log names each installation that changed, its account, and the numbers of repositories added and removed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg, ledgerOfOctoOrg)
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg, invoicesOfOctoOrg), octocat(dotfilesOfOctocat))
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="an installation of the App changed" installation=52817394 account=octo-org added=1 removed=1`)
				requireLogged(t, log, `level=INFO msg="an installation of the App changed" installation=61029384 account=octocat added=1 removed=0`)
			})
		})

		t.Run("a read that adds a repository starts its backfill at once, which keeps the commits of the repository, also when the change of another installation comes after it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, ledgerOfOctoOrg)
				installRepositories(t, opened, dotfilesOfOctocat)
				require.NoError(t, opened.MarkBackfilled(context.Background(), dotfilesOfOctocat.ID, nil))
				gitHub := newFakeGitHub().
					answerInstallationsOfTheApp(octoOrg(ledgerOfOctoOrg, paymentsOfOctoOrg), octocat()).
					answerEmptyRepository(ledgerOfOctoOrg, tokenOfOctoOrg).
					answerDefaultBranch(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk").
					answerCommits(paymentsOfOctoOrg, tokenOfOctoOrg, "trunk", addRetry).
					answerRuns(paymentsOfOctoOrg, tokenOfOctoOrg, addRetry.SHA).
					answerNoPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				held := &holdingGitHub{gitHub: gitHub, held: "/app/installations?", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, &http.Client{Transport: held}, log)
				run(t, board)
				within(t, held.arrived)
				requireLogged(t, log, `msg="the backfill of a repository finished" repository=octo-org/ledger`)

				close(held.release)

				requireLogged(t, log, `level=INFO msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=0 open_pull_requests=0`)
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a read that only removes repositories starts no backfill, so a backfill that stopped waits for its hour", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, ledgerOfOctoOrg)
				installRepositories(t, opened, dotfilesOfOctocat)
				require.NoError(t, opened.MarkBackfilled(context.Background(), dotfilesOfOctocat.ID, nil))
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(ledgerOfOctoOrg), octocat())
				held := &holdingGitHub{gitHub: gitHub, held: "/app/installations?", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, &http.Client{Transport: held}, log)
				run(t, board)
				within(t, held.arrived)
				requireLogged(t, log, `msg="the backfill of a repository stopped, and starts again within an hour" repository=octo-org/ledger`)

				close(held.release)

				requireLogged(t, log, `level=INFO msg="an installation of the App changed" installation=61029384 account=octocat added=0 removed=1`)
				require.Never(t, func() bool {
					return strings.Count(log.String(), "the backfill of a repository stopped") > 1
				}, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("on a store that a board with webhooks filled, the first read keeps the repositories that GitHub still lists with their commits, runs and pull requests, and removes only those that GitHub no longer lists", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
				refundRetryHead := pipeline.Commit{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Retry the refund client on a timeout"}
				refundRetry := pipeline.PullRequest{Number: 58, Title: "Retry the refund client on a timeout", URL: "https://github.com/octo-org/payments/pull/58", HeadSHA: refundRetryHead.SHA}
				yesterday := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg, ledgerOfOctoOrg)
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{ciRunAt(30433642, yesterday)}, nil))
				require.NoError(t, opened.KeepOpenPullRequest(context.Background(), paymentsOfOctoOrg.ID, refundRetry, refundRetryHead, nil, nil))
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, []string{addRetry.SHA}))
				require.NoError(t, opened.MarkBackfilled(context.Background(), ledgerOfOctoOrg.ID, nil))
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, yesterday)}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, []pipeline.PullRequest{refundRetry}, pullRequestsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("a suspended installation keeps the repositories that the store holds for it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg, ledgerOfOctoOrg)
				suspended := octoOrg()
				suspended.suspended = true
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(suspended, octocat(dotfilesOfOctocat))
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)

				run(t, board)

				requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg, dotfilesOfOctocat})
			})
		})

		t.Run("an installation that GitHub no longer lists leaves the store with its repositories, and the log names it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				installRepositories(t, opened, dotfilesOfOctocat)
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
				requireLogged(t, log, `level=INFO msg="an installation of the App changed" installation=61029384 account=octocat added=0 removed=1`)
			})
		})

		t.Run("a board with webhooks reads no installation of the App", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				log := &runningLog{}
				board := backfillingBoard(t, t.TempDir(), gitHub.httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `msg="the board listens"`)
				require.Never(t, func() bool { return len(readsOfInstallations(gitHub)) > 0 }, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("a board in the poll mode reads no installation before the setup ends, and the log tells nothing of the installations", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				log := &runningLog{}
				board, err := newBoard(t, pollingConfig(t.TempDir(), gitHub.httpClient(), log))
				require.NoError(t, err)

				run(t, board)

				requireLogged(t, log, `msg="the board listens"`)
				require.Never(t, func() bool {
					return len(readsOfInstallations(gitHub)) > 0 || strings.Contains(log.String(), "installations of the App")
				}, 500*time.Millisecond, 10*time.Millisecond)
			})
		})

		t.Run("an App whose private key does not parse reads no installation, the log tells the cause, and the store keeps its repositories", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				writeCredentials(t, dataFolder, wholeCredentials, 0o600)
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(ledgerOfOctoOrg))
				log := &runningLog{}
				board, err := newBoard(t, pollingConfig(dataFolder, gitHub.httpClient(), log))
				require.NoError(t, err)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="the server cannot read the installations of the App, and tries again within a minute" error="the private key of the App 1042117 does not parse`)
				require.Empty(t, readsOfInstallations(gitHub))
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
			})
		})

		t.Run("each read of GitHub has at most 10 seconds to get an answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				board := pollingBoard(t, t.TempDir(), gitHub.httpClient(), io.Discard)

				run(t, board)

				require.Eventually(t, func() bool { return len(readsOfInstallations(gitHub)) == 2 }, 5*time.Second, 10*time.Millisecond)
				for n, request := range gitHub.requests() {
					if strings.HasPrefix(request, installationsOfTheAppRequest) || strings.HasPrefix(request, installationRepositoriesRequest) {
						timeLeft := gitHub.timesLeftOfRequests()[n]
						require.Greater(t, timeLeft, 9*time.Second, request)
						require.LessOrEqual(t, timeLeft, 10*time.Second, request)
					}
				}
			})
		})

		refusals := []struct {
			name   string
			answer func(gitHub *fakeGitHub)
			logged string
		}{
			{
				name: "a refusal of the list of installations",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer(installationsOfTheAppRequest+" signed by the App", http.StatusInternalServerError, `{"message":"Server Error"}`)
				},
				logged: `level=WARN msg="the server cannot read the installations of the App, and tries again within a minute" error="github.com answered 500: Server Error"`,
			},
			{
				name: "a refusal of the repositories of one installation, after another installation gave its repositories,",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer(installationRepositoriesRequest+" Bearer "+tokenOfOctocat, http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
				},
				logged: `level=WARN msg="the server cannot read the installations of the App, and tries again within a minute" error="the App cannot read the repositories of the installation 61029384: github.com answered 403: Resource not accessible by integration"`,
			},
			{
				name: "a refusal of an installation token",
				answer: func(gitHub *fakeGitHub) {
					gitHub.answer("POST https://api.github.com/app/installations/61029384/access_tokens signed by the App", http.StatusNotFound, `{"message":"Not Found"}`)
				},
				logged: `level=WARN msg="the server cannot read the installations of the App, and tries again within a minute" error="the App cannot get an installation token for the installation 61029384:`,
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" changes nothing in the store, and the log tells the cause", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg, ledgerOfOctoOrg)
					gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(invoicesOfOctoOrg), octocat(dotfilesOfOctocat))
					refusal.answer(gitHub)
					log := &runningLog{}
					board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)

					run(t, board)

					requireLogged(t, log, refusal.logged)
					requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
				})
			})
		}

		t.Run("an error of the store changes nothing in the store, and the log tells the cause", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				execute(t, asOperator(t, dataFolder), `CREATE TRIGGER refuse BEFORE DELETE ON repositories BEGIN SELECT RAISE(ABORT, 'the store refuses the delete'); END`)
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(ledgerOfOctoOrg))
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)

				run(t, board)

				requireLogged(t, log, `level=ERROR msg="the server cannot keep the installations of the App, and tries again within a minute"`)
				requireLogged(t, log, `the store refuses the delete`)
				requireRepositories(t, dataFolder, []github.Repository{paymentsOfOctoOrg})
			})
		})

		t.Run("a stop of the server ends a read in progress, and the log tells no failure", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().answerInstallationsOfTheApp(octoOrg(paymentsOfOctoOrg))
				held := &holdingGitHub{gitHub: gitHub, held: "/app/installations?", arrived: make(chan struct{}), release: make(chan struct{})}
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, &http.Client{Transport: held}, log)
				stop := runUntilStopped(t, board)
				within(t, held.arrived)

				stop()

				require.NotContains(t, log.String(), "cannot read the installations")
				requireRepositories(t, dataFolder, nil)
			})
		})
	})
}

func pollingConfig(dataFolder string, gitHub *http.Client, log io.Writer) server.Config {
	return server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub, Poll: true}
}
