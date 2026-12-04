//go:build unit

package server_test

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"bufio"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		t.Run("a data folder that does not exist is created with mode 0700", func(t *testing.T) {
			dataFolder := filepath.Join(t.TempDir(), "board", "data")

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.NoError(t, err)
			info, err := os.Stat(dataFolder)
			require.NoError(t, err)
			require.Equal(t, os.ModeDir|0o700, info.Mode())
		})

		t.Run("opens the store board.db in the data folder, and the check that the server can write to the data folder leaves no other file in it", func(t *testing.T) {
			dataFolder := t.TempDir()

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.NoError(t, err)
			require.Equal(t, []string{"board.db", "board.db-shm", "board.db-wal"}, fileNames(t, dataFolder))
		})

		t.Run("a store that the server cannot open stops the start with a message that names the file, and writes no setup link to the log", func(t *testing.T) {
			dataFolder := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "board.db"), []byte("the notes of an operator, which are not a database"), 0o600))
			var log bytes.Buffer

			_, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}})

			require.ErrorContains(t, err, "the server cannot open the store "+filepath.Join(dataFolder, "board.db"))
			require.NotContains(t, log.String(), "setup_link")
		})

		t.Run("a number of days to keep runs below 1 or above 36500 stops the start with an error of the days to keep runs that names the number, and 1 and 36500 days are numbers of days to keep runs", func(t *testing.T) {
			refusals := map[int]string{}
			for _, days := range []int{1, 36500, 0, -1, 36501, 1000000} {
				withDays := config(t.TempDir(), "https://board.example.com")
				withDays.KeepRunsDays = days
				_, err := newBoard(t, withDays)
				if err != nil {
					require.ErrorIs(t, err, server.ErrKeepRunsDays)
					refusals[days] = err.Error()
				}
			}

			require.Equal(t, map[int]string{
				0:       "the days to keep runs must be a whole number from 1 to 36500, not 0",
				-1:      "the days to keep runs must be a whole number from 1 to 36500, not -1",
				36501:   "the days to keep runs must be a whole number from 1 to 36500, not 36501",
				1000000: "the days to keep runs must be a whole number from 1 to 36500, not 1000000",
			}, refusals)
		})

		t.Run("a credentials file that stops the start leaves the store closed, with no file of SQLite beside it", func(t *testing.T) {
			dataFolder := t.TempDir()
			writeCredentials(t, dataFolder, wholeCredentials, 0o644)

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.Error(t, err)
			require.Equal(t, []string{"app.json", "board.db"}, fileNames(t, dataFolder))
		})

		t.Run("a store that the group or other users can open stops the start with a message that names the file and says to give it mode 0600", func(t *testing.T) {
			dataFolder := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "board.db"), nil, 0o600))
			require.NoError(t, os.Chmod(filepath.Join(dataFolder, "board.db"), 0o644))

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the group or other users can open the store "+filepath.Join(dataFolder, "board.db")+": give it mode 0600")
		})

		t.Run("a config with no HTTP client for GitHub stops the start", func(t *testing.T) {
			withoutClient := config(t.TempDir(), "https://board.example.com")
			withoutClient.HTTPClient = nil

			_, err := newBoard(t, withoutClient)

			require.EqualError(t, err, "the server needs an HTTP client for GitHub")
		})

		t.Run("a data folder that the server cannot create stops the start with a message that names the folder", func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "file")
			require.NoError(t, os.WriteFile(file, nil, 0o600))
			dataFolder := filepath.Join(file, "data")

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot create the data folder "+dataFolder)
		})

		t.Run("a data folder that the server cannot write to stops the start with a message that names the folder", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root can write to a folder of any mode")
			}
			dataFolder := t.TempDir()
			require.NoError(t, os.Chmod(dataFolder, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dataFolder, 0o700) })

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot write to the data folder "+dataFolder)
		})

		for _, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o620, 0o601} {
			t.Run(fmt.Sprintf("a credentials file with mode %#o, which the group or other users can open, stops the start with a message that names the file and says to give it mode 0600", mode), func(t *testing.T) {
				dataFolder := t.TempDir()
				writeCredentials(t, dataFolder, wholeCredentials, mode)

				_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

				require.ErrorContains(t, err, "the group or other users can open the credentials file "+filepath.Join(dataFolder, "app.json")+": give it mode 0600")
			})
		}

		notWhole := map[string]string{
			"a credentials file without a private key":      `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":"octo-org","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0"}`,
			"a credentials file without a slug":             `{"id":1042117,"name":"gh-pipeline board.example.com","owner":"octo-org","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","private_key":"private key of the test App"}`,
			"a credentials file that is not JSON":           `{"id":1042117,"slug":"gh-pipeline-bo`,
			"a credentials file with a number as the owner": `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":9919,"client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","private_key":"private key of the test App"}`,
		}
		for name, content := range notWhole {
			t.Run(name+" stops the start with a message that names the file", func(t *testing.T) {
				dataFolder := t.TempDir()
				writeCredentials(t, dataFolder, content, 0o600)

				_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

				require.ErrorContains(t, err, "the credentials file "+filepath.Join(dataFolder, "app.json")+" does not hold a whole set of credentials of a GitHub App")
			})
		}

		t.Run("a start with webhooks whose credentials file holds no webhook secret stops with an error of the webhook secret that names the file, and leaves the store closed", func(t *testing.T) {
			dataFolder := t.TempDir()
			writeCredentials(t, dataFolder, credentialsFileWithNoWebhookSecret, 0o600)

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorIs(t, err, server.ErrNoWebhookSecret)
			require.ErrorContains(t, err, "the credentials file "+filepath.Join(dataFolder, "app.json")+" holds no webhook secret")
			require.Equal(t, []string{"app.json", "board.db"}, fileNames(t, dataFolder))
		})

		t.Run("a credentials file that is a link to itself stops the start with a message that names the file", func(t *testing.T) {
			dataFolder := t.TempDir()
			require.NoError(t, os.Symlink("app.json", filepath.Join(dataFolder, "app.json")))

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot read the credentials file "+filepath.Join(dataFolder, "app.json"))
		})

		t.Run("a credentials file that the server cannot read stops the start with a message that names the file", func(t *testing.T) {
			dataFolder := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dataFolder, "app.json"), 0o700))

			_, err := newBoard(t, config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot read the credentials file "+filepath.Join(dataFolder, "app.json"))
		})

		refused := []struct {
			name    string
			address string
		}{
			{name: "an http address", address: "http://board.example.com"},
			{name: "an address with no scheme", address: "board.example.com"},
			{name: "an address with no host", address: "https://"},
			{name: "an address with a port and no host", address: "https://:8443"},
			{name: "an address with a user", address: "https://octocat@board.example.com"},
			{name: "an address with a path", address: "https://example.com/board"},
			{name: "an address with a query", address: "https://board.example.com?team=payments"},
			{name: "an address with an empty query", address: "https://board.example.com?"},
			{name: "an address with a fragment", address: "https://board.example.com#setup"},
			{name: "an address that does not parse", address: "https://board.example.com:port"},
		}
		for _, address := range refused {
			t.Run(address.name+" is refused with a message that names the address", func(t *testing.T) {
				dataFolder := filepath.Join(t.TempDir(), "data")

				_, err := newBoard(t, config(dataFolder, address.address))

				require.ErrorContains(t, err, `the public address "`+address.address+`" must be an https address`)
				require.NoDirExists(t, dataFolder)
			})
		}

		t.Run("with no public address, a listen address whose host is on the loopback network or is the name localhost starts the board in the local mode, with any port", func(t *testing.T) {
			for _, listen := range []string{"127.0.0.1:8080", "127.255.255.254:0", "[::1]:8080", "[::ffff:127.0.0.1]:9090", "localhost:8080", "LocalHost:0"} {
				dataFolder := t.TempDir()

				_, err := newBoard(t, localConfig(dataFolder, listen))

				require.NoError(t, err, listen)
				require.FileExists(t, filepath.Join(dataFolder, "board.db"), listen)
			}
		})

		for _, listen := range []string{":8080", "0.0.0.0:8080", "[::]:8080", "192.168.1.20:8080", "[2001:db8::7]:8080", "board.example.com:8080", "localhost.example.com:8080", "127.0.0.1", ""} {
			t.Run(fmt.Sprintf("with no public address, the listen address %q stops the start with an error of the loopback address that names it and says why, and creates no data folder", listen), func(t *testing.T) {
				dataFolder := filepath.Join(t.TempDir(), "data")
				var log bytes.Buffer
				withListen := localConfig(dataFolder, listen)
				withListen.Log = slog.New(slog.NewTextHandler(&log, nil))

				_, err := newBoard(t, withListen)

				require.ErrorIs(t, err, server.ErrListenNotLoopback)
				require.ErrorContains(t, err, fmt.Sprintf("cannot listen on %q", listen))
				require.ErrorContains(t, err, "the pages of the local mode need no sign-in")
				require.NoDirExists(t, dataFolder)
				require.Empty(t, log.String())
			})
		}

		credentialsFiles := map[string]func(t *testing.T, path string){
			"a whole credentials file": func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte(wholeCredentials), 0o600))
			},
			"a credentials file that is not JSON": func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte(`{"id":1042117,"slug":"gh-pipeline-bo`), 0o600))
			},
			"an empty credentials file that others can read": func(t *testing.T, path string) { require.NoError(t, os.WriteFile(path, nil, 0o644)) },
			"a folder named app.json":                        func(t *testing.T, path string) { require.NoError(t, os.Mkdir(path, 0o700)) },
			"a link named app.json to a file that is gone":   func(t *testing.T, path string) { require.NoError(t, os.Symlink("gone.json", path)) },
		}
		for name, write := range credentialsFiles {
			t.Run("with no public address, a data folder with "+name+" stops the start with an error of the address of the board that names the file, opens no store and writes nothing to the log", func(t *testing.T) {
				dataFolder := t.TempDir()
				write(t, filepath.Join(dataFolder, "app.json"))
				var log bytes.Buffer
				withLog := localConfig(dataFolder, "127.0.0.1:8080")
				withLog.Log = slog.New(slog.NewTextHandler(&log, nil))

				_, err := newBoard(t, withLog)

				require.ErrorIs(t, err, server.ErrNeedsPublicAddress)
				require.ErrorContains(t, err, "the data folder holds the credentials file "+filepath.Join(dataFolder, "app.json")+" of a GitHub App, and a board with a GitHub App needs its address")
				require.Equal(t, []string{"app.json"}, fileNames(t, dataFolder))
				require.Empty(t, log.String())
			})
		}

		t.Run("with no public address, a data folder with a credentials file stops the start with the error of the address of the board also when the listen address is not a loopback address", func(t *testing.T) {
			dataFolder := t.TempDir()
			writeCredentials(t, dataFolder, wholeCredentials, 0o600)

			_, err := newBoard(t, localConfig(dataFolder, ":8080"))

			require.ErrorIs(t, err, server.ErrNeedsPublicAddress)
			require.NotErrorIs(t, err, server.ErrListenNotLoopback)
			require.Equal(t, []string{"app.json"}, fileNames(t, dataFolder))
		})

		t.Run("with no public address, a data folder that the server cannot search stops the start with a message that names the credentials file, and opens no store", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root can search a folder of any mode")
			}
			dataFolder := t.TempDir()
			require.NoError(t, os.Chmod(dataFolder, 0o000))
			t.Cleanup(func() { _ = os.Chmod(dataFolder, 0o700) })

			_, err := newBoard(t, localConfig(dataFolder, "127.0.0.1:8080"))

			require.ErrorContains(t, err, "the server cannot check the credentials file "+filepath.Join(dataFolder, "app.json"))
			require.NotErrorIs(t, err, server.ErrNeedsPublicAddress)
			require.NoError(t, os.Chmod(dataFolder, 0o700))
			require.Empty(t, fileNames(t, dataFolder))
		})

		t.Run("with no public address, a store that the server cannot open stops the start with a message that names the file", func(t *testing.T) {
			dataFolder := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "board.db"), []byte("the notes of an operator, which are not a database"), 0o600))

			_, err := newBoard(t, localConfig(dataFolder, "127.0.0.1:8080"))

			require.ErrorContains(t, err, "the server cannot open the store "+filepath.Join(dataFolder, "board.db"))
		})

		t.Run("with no public address, a Config with no host of its repositories stops the start, and opens no store", func(t *testing.T) {
			dataFolder := t.TempDir()
			withNoHost := localConfig(dataFolder, "127.0.0.1:8080")
			withNoHost.Host = ""

			_, err := newBoard(t, withNoHost)

			require.ErrorContains(t, err, "the board of the local mode needs the host of its repositories")
			require.Empty(t, fileNames(t, dataFolder))
		})

		t.Run("with no public address, a Config with no reader of the token of gh stops the start, and opens no store", func(t *testing.T) {
			dataFolder := t.TempDir()
			withNoReader := localConfig(dataFolder, "127.0.0.1:8080")
			withNoReader.ReadToken = nil

			_, err := newBoard(t, withNoReader)

			require.ErrorContains(t, err, "the board of the local mode needs the reader of the token that gh holds for its host")
			require.Empty(t, fileNames(t, dataFolder))
		})

		t.Run("with no public address, a data folder that does not exist is created with mode 0700", func(t *testing.T) {
			dataFolder := filepath.Join(t.TempDir(), "board", "data")

			_, err := newBoard(t, localConfig(dataFolder, "127.0.0.1:8080"))

			require.NoError(t, err)
			info, err := os.Stat(dataFolder)
			require.NoError(t, err)
			require.Equal(t, os.ModeDir|0o700, info.Mode())
		})

		localPayments := github.Repository{ID: paymentsOfOctoOrg.ID, Owner: "octo-org", Name: "payments"}
		localLedger := github.Repository{ID: 718302588, Owner: "octo-org", Name: "ledger"}
		localDotfiles := github.Repository{ID: 402918377, Owner: "octocat", Name: "dotfiles"}

		t.Run("with no public address, the store holds exactly the repositories of the config after the start, and a repository that an earlier start gave and this start does not give leaves the store with its commits", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{localPayments, localLedger}))
			require.NoError(t, opened.KeepCommit(context.Background(), localPayments.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepCommit(context.Background(), localLedger.ID, addRetry, nil, nil))
			withRepositories := localConfig(dataFolder, "127.0.0.1:8080")
			withRepositories.Repositories = []github.Repository{localDotfiles, localPayments}

			_, err := newBoard(t, withRepositories)

			require.NoError(t, err)
			repositories, err := opened.Repositories(context.Background())
			require.NoError(t, err)
			require.Equal(t, []github.Repository{localPayments, localDotfiles}, repositories)
			require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, localPayments))
			require.Empty(t, commitsIn(t, opened, localLedger))
		})

		t.Run("with no public address, a store that holds an installation of a GitHub App stops the start with an error of the address of the board that names the store, changes nothing in it and leaves it closed", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, paymentsOfOctoOrg)
			require.NoError(t, opened.Close())
			withRepositories := localConfig(dataFolder, "127.0.0.1:8080")
			withRepositories.Repositories = []github.Repository{localDotfiles}

			_, err := newBoard(t, withRepositories)

			require.ErrorIs(t, err, server.ErrNeedsPublicAddress)
			require.ErrorContains(t, err, "the store "+filepath.Join(dataFolder, "board.db")+" holds an installation of a GitHub App, and a board with a GitHub App needs its address")
			require.Equal(t, []string{"board.db"}, fileNames(t, dataFolder))
			repositories, err := storeIn(t, dataFolder).Repositories(context.Background())
			require.NoError(t, err)
			require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositories)
		})

		storeRefusals := map[string]struct {
			statement string
			message   string
		}{
			"the read of its installations": {statement: `ALTER TABLE installations RENAME TO installations_aside`, message: "the server cannot keep the repositories of the local mode"},
			"the keep of its repositories":  {statement: `CREATE TRIGGER refuse BEFORE INSERT ON repositories BEGIN SELECT RAISE(ABORT, 'refused'); END`, message: "the server cannot keep the repositories of the local mode"},
		}
		for name, refusal := range storeRefusals {
			t.Run("with no public address, a store that refuses "+name+" stops the start with a message that names the store, and leaves it closed", func(t *testing.T) {
				dataFolder := t.TempDir()
				require.NoError(t, storeIn(t, dataFolder).Close())
				operator := asOperator(t, dataFolder)
				execute(t, operator, refusal.statement)
				require.NoError(t, operator.Close())
				withRepositories := localConfig(dataFolder, "127.0.0.1:8080")
				withRepositories.Repositories = []github.Repository{localPayments}

				_, err := newBoard(t, withRepositories)

				require.ErrorContains(t, err, "the store "+filepath.Join(dataFolder, "board.db"))
				require.ErrorContains(t, err, refusal.message)
				require.NotErrorIs(t, err, server.ErrNeedsPublicAddress)
				require.Equal(t, []string{"board.db"}, fileNames(t, dataFolder))
			})
		}

		t.Run("with a public address, the start neither reads nor changes the repositories of the store, also when the config names other repositories", func(t *testing.T) {
			dataFolder := t.TempDir()
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, paymentsOfOctoOrg)
			withRepositories := config(dataFolder, "https://board.example.com")
			withRepositories.Repositories = []github.Repository{localDotfiles}

			_, err := newBoard(t, withRepositories)

			require.NoError(t, err)
			repositories, err := opened.Repositories(context.Background())
			require.NoError(t, err)
			require.Equal(t, []github.Repository{paymentsOfOctoOrg}, repositories)
		})
	})

	t.Run("run", func(t *testing.T) {
		t.Run("answers HTTP on the listen address until its context ends, and then returns no error", func(t *testing.T) {
			listen := freeAddress(t)
			board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: listen, KeepRunsDays: 90, Log: discardLog(), HTTPClient: &http.Client{}})
			require.NoError(t, err)
			ctx, stop := context.WithCancel(context.Background())
			stopped := make(chan error, 1)

			go func() { stopped <- board.Run(ctx) }()

			require.Eventually(t, func() bool {
				response, err := noRedirects.Get("http://" + listen + "/")
				if err != nil {
					return false
				}
				_ = response.Body.Close()
				return response.StatusCode == http.StatusSeeOther
			}, 5*time.Second, 20*time.Millisecond)
			stop()
			require.NoError(t, <-stopped)
			_, err = noRedirects.Get("http://" + listen + "/")
			require.Error(t, err)
		})

		t.Run("a listen address in use stops the start with a message that names it", func(t *testing.T) {
			inUse, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = inUse.Close() })
			board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: inUse.Addr().String(), KeepRunsDays: 90, Log: discardLog(), HTTPClient: &http.Client{}})
			require.NoError(t, err)

			err = board.Run(context.Background())

			require.ErrorContains(t, err, "the server cannot listen on "+inUse.Addr().String())
		})

		t.Run("a request in progress when the context ends gets its answer before Run returns", func(t *testing.T) {
			listen := freeAddress(t)
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
			var log bytes.Buffer
			board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: listen, KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: gitHub.httpClient()})
			require.NoError(t, err)
			state := stateCookie(t, send(board, setupLinkInLog.FindStringSubmatch(log.String())[1], ""))
			ctx, stop := context.WithCancel(context.Background())
			stopped := make(chan error, 1)
			go func() { stopped <- board.Run(ctx) }()
			require.Eventually(t, func() bool {
				response, err := noRedirects.Get("http://" + listen + "/")
				if err == nil {
					_ = response.Body.Close()
				}
				return err == nil
			}, 5*time.Second, 20*time.Millisecond)
			// a shared client can dial a spare connection, and Shutdown waits 5 seconds for a connection with no request
			oneConnection := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: noRedirects.Timeout, CheckRedirect: noRedirects.CheckRedirect}
			answered := make(chan int, 1)
			go func() {
				request, _ := http.NewRequest(http.MethodGet, "http://"+listen+"/setup/done?code=a1b2c3&state="+state.Value, nil)
				request.AddCookie(state)
				response, err := oneConnection.Do(request)
				if err != nil {
					answered <- 0
					return
				}
				_ = response.Body.Close()
				answered <- response.StatusCode
			}()
			select {
			case <-gitHub.arrived:
			case <-time.After(5 * time.Second):
				t.Fatal("the request did not reach GitHub")
			}

			stop()

			select {
			case <-stopped:
				t.Fatal("Run returned while a request was in progress")
			case <-time.After(100 * time.Millisecond):
			}
			close(gitHub.release)
			require.Equal(t, http.StatusOK, within(t, answered))
			require.NoError(t, within(t, stopped))
		})

		t.Run("writes the address it listens on and the public address to its log", func(t *testing.T) {
			listen := freeAddress(t)
			var log bytes.Buffer
			board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: listen, KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}})
			require.NoError(t, err)
			ctx, stop := context.WithCancel(context.Background())
			stop()

			require.NoError(t, board.Run(ctx))

			require.Contains(t, log.String(), "address="+listen)
			require.Contains(t, log.String(), "public_address=https://board.example.com")
		})

		modes := []struct {
			name    string
			poll    bool
			learnBy string
		}{
			{name: "a board with webhooks writes to its log that it learns of changes from webhooks", poll: false, learnBy: `learns_of_changes="from webhooks"`},
			{name: "a board in the poll mode writes to its log that it learns of changes by polls of GitHub", poll: true, learnBy: `learns_of_changes="by polls of GitHub"`},
		}
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				var log bytes.Buffer
				board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: freeAddress(t), KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}, Poll: mode.poll})
				require.NoError(t, err)
				ctx, stop := context.WithCancel(context.Background())
				stop()

				require.NoError(t, board.Run(ctx))

				require.Contains(t, log.String(), `msg="the board listens"`)
				require.Contains(t, log.String(), mode.learnBy)
			})
		}

		t.Run("a board in the local mode writes to its log that it runs in the local mode and the address to open, and no public address", func(t *testing.T) {
			listen := freeAddress(t)
			var log bytes.Buffer
			withLog := localConfig(t.TempDir(), listen)
			withLog.Log = slog.New(slog.NewTextHandler(&log, nil))
			board, err := newBoard(t, withLog)
			require.NoError(t, err)
			ctx, stop := context.WithCancel(context.Background())
			stop()

			require.NoError(t, board.Run(ctx))

			require.Contains(t, log.String(), `msg="the board listens" mode=local address=`+listen+` address_to_open=http://`+listen)
			require.Contains(t, log.String(), `learns_of_changes="by polls of GitHub"`)
			require.NotContains(t, log.String(), "public_address")
		})

		t.Run("a board in the local mode writes to its log each repository that it shows, as owner/name", func(t *testing.T) {
			var log bytes.Buffer
			withLog := localConfig(t.TempDir(), freeAddress(t))
			withLog.Log = slog.New(slog.NewTextHandler(&log, nil))
			withLog.Repositories = []github.Repository{
				{ID: 402918377, Owner: "octocat", Name: "dotfiles"},
				{ID: paymentsOfOctoOrg.ID, Owner: "octo-org", Name: "payments"},
			}
			board, err := newBoard(t, withLog)
			require.NoError(t, err)
			ctx, stop := context.WithCancel(context.Background())
			stop()

			require.NoError(t, board.Run(ctx))

			require.Contains(t, log.String(), `repositories="octocat/dotfiles, octo-org/payments"`)
		})

		t.Run("a board in the local mode, also with Poll, deletes each run older than the days to keep runs at start and every hour, and sends GitHub no request of a GitHub App: no redelivery and no read of an installation", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{ciRunAt(30433600, time.Now().Add(-91*24*time.Hour)), ciRunAt(30433642, time.Now().Add(-89*24*time.Hour))}, nil))
				gitHub := newFakeGitHub()
				log := &runningLog{}
				withGitHub := localConfig(dataFolder, "127.0.0.1:8080")
				withGitHub.Repositories = []github.Repository{paymentsOfOctoOrg}
				withGitHub.HTTPClient = gitHub.httpClient()
				withGitHub.Log = slog.New(slog.NewTextHandler(log, nil))
				withGitHub.Poll = true
				board, err := newBoard(t, withGitHub)
				require.NoError(t, err)

				run(t, board)
				synctest.Wait()
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, fakeClockStart.Add(-89*24*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				time.Sleep(2*time.Hour + time.Minute)
				synctest.Wait()

				require.Equal(t, 3, strings.Count(log.String(), `msg="the server deleted old runs and deliveries"`))
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, fakeClockStart.Add(-89*24*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Contains(t, gitHub.requests(), "GET https://api.github.com/repos/octo-org/payments")
				for _, request := range gitHub.requests() {
					require.NotContains(t, request, "https://api.github.com/app/")
					require.NotContains(t, request, "https://api.github.com/installation")
				}
				require.Empty(t, gitHub.webhookRequests())
			})
		})

		t.Run("a board in the poll mode deletes at start each run older than the days to keep runs, as a board with webhooks does", func(t *testing.T) {
			addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
			dataFolder := t.TempDir()
			now := time.Now().UTC().Truncate(time.Second)
			opened := storeIn(t, dataFolder)
			installRepositories(t, opened, paymentsOfOctoOrg)
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{ciRunAt(30433600, now.Add(-91*24*time.Hour)), ciRunAt(30433642, now.Add(-89*24*time.Hour))}, nil))
			log := &runningLog{}
			board := pollingBoard(t, dataFolder, newFakeGitHub().httpClient(), log)

			run(t, board)

			requireLogged(t, log, `level=INFO msg="the server deleted old runs and deliveries" runs=1 deliveries=0`)
			require.Equal(t, []pipeline.Run{ciRunAt(30433642, now.Add(-89*24*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
		})

		t.Run("a board in the poll mode keeps at start each installation that GitHub lists for the App, and each new run of a commit that the store holds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				ci := ciRunAt(30433642, fakeClockStart.Add(-time.Hour))
				dotfiles := github.Repository{ID: 402918377, InstallationID: 61029384, Owner: "octocat", Name: "dotfiles"}
				gitHub := gitHubOfPayments().
					answerInstallationsOfTheApp(
						installationOfTheApp{id: 52817394, account: "octo-org", token: tokenOfOctoOrg, repositories: []github.Repository{paymentsOfOctoOrg}},
						installationOfTheApp{id: 61029384, account: "octocat", token: "ghs_29D4f61B3a8c7E5d9F0b2A4c6E8d0F1a3B5c", repositories: []github.Repository{dotfiles}},
					).
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`, github.RunOfCommit{HeadSHA: addRetryToPayments.SHA, Run: ci}).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
					answerJobsOf(paymentsOfOctoOrg, tokenOfOctoOrg, ci, `W/"jobs-of-ci"`).
					answerWorkflowFile(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA, ci.WorkflowPath, github.WorkflowFile{BlobSHA: "5b1d3c7e9f2a4b6c8d0e1f3a5b7c9d2e4f6a8b0c", Content: "name: CI\non: push\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"})
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), io.Discard)
				holdCommit(t, dataFolder)

				run(t, board)
				synctest.Wait()

				requireRuns(t, dataFolder, []pipeline.Run{ci})
				installations := map[int64]string{52817394: "octo-org", 61029384: "octocat"}
				assert.Eventually(t, func() bool { return assert.ObjectsAreEqual(installations, installationsIn(t, dataFolder)) }, 5*time.Second, 10*time.Millisecond)
				require.Equal(t, installations, installationsIn(t, dataFolder))
			})
		})

		loggedTime := func(at time.Time) string {
			return time.Unix(at.Unix(), 0).Format("2006-01-02T15:04:05.000Z07:00")
		}
		gitHubOfTheLocalPoll := func(repositories ...github.Repository) *fakeGitHub {
			gitHub := newFakeGitHub()
			for _, repository := range repositories {
				gitHub.
					answer(newestCommitRequest(repository, tokenOfTheSession), http.StatusConflict, `{"message":"Git Repository is empty.","status":"409"}`).
					answerPolledPullRequests(repository, tokenOfTheSession, `W/"open-1"`).
					answerNewestRuns(repository, tokenOfTheSession, `W/"newest-1"`).
					answerRunsInProgress(repository, tokenOfTheSession, `W/"in-progress-1"`).
					answerMergedPullRequests(repository, tokenOfTheSession).
					answerWithHeader(deploymentsRequest(repository, tokenOfTheSession, ""), http.StatusOK, deploymentsJSON(), http.Header{"Etag": {`W/"deployments-1"`}}).
					answer(deploymentsRequest(repository, tokenOfTheSession, "")+` If-None-Match W/"deployments-1"`, http.StatusNotModified, "")
			}
			return gitHub
		}
		backfilledInLocalMode := func(t *testing.T, dataFolder string, repositories ...github.Repository) {
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), repositories))
			for _, repository := range repositories {
				require.NoError(t, opened.MarkBackfilled(context.Background(), repository.ID, nil))
			}
		}

		t.Run("a board in the local mode paces its poll to one half of the rate limit of the token over the calls of all its repositories: a second pass that counts 5 calls for each of 2 repositories and leaves 20 calls above one half waits half of the time to the reset, and the line of the wait names the host of the token and no installation", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				backfilledInLocalMode(t, dataFolder, paymentsOfOctoOrg, ledgerOfOctoOrg)
				reset := time.Now().Add(10 * time.Minute)
				gitHub := gitHubOfTheLocalPoll(paymentsOfOctoOrg, ledgerOfOctoOrg).answerRateLimit(tokenOfTheSession, 5000, 2520, reset)
				log := &runningLog{}

				run(t, localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg, ledgerOfOctoOrg))
				time.Sleep(16 * time.Second)
				synctest.Wait()

				require.Contains(t, log.String(), `level=WARN msg="the poll waits more than 45 seconds before its next pass to stay within the part of the rate limit of the token that the board uses, so a change can take more than 60 seconds to show" host=github.com calls_left=2520 reset=`+loggedTime(reset)+` wait=4m53s`)
				require.NotContains(t, log.String(), "installation=")
			})
		})

		t.Run("a board in the local mode whose last read of a pass leaves half of the rate limit of the token logs that a rate limit refused the poll, with the host of the token and no installation", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				backfilledInLocalMode(t, dataFolder, paymentsOfOctoOrg)
				reset := time.Now().Add(20 * time.Minute)
				gitHub := gitHubOfTheLocalPoll(paymentsOfOctoOrg).answerWithHeader(deploymentsRequest(paymentsOfOctoOrg, tokenOfTheSession, ""), http.StatusOK, `[]`, http.Header{
					"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"2500"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
				})
				log := &runningLog{}

				run(t, localBackfillingBoard(t, dataFolder, gitHub, "github.com", log, paymentsOfOctoOrg))

				requireLogged(t, log, `level=WARN msg="a rate limit of the token refused a read of the poll, and the poll reads no repository until the time of the refusal" host=github.com until=`+loggedTime(reset))
				require.NotContains(t, log.String(), "installation=")
			})
		})

		t.Run("a board in the poll mode names the installation in the line of a wait above 45 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(30 * time.Minute)
				gitHub := gitHubOfPayments().
					answerRateLimit(tokenOfOctoOrg, 5000, 1000, reset).
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg)
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)
				holdCommit(t, dataFolder)

				run(t, board)
				time.Sleep(16 * time.Second)
				synctest.Wait()

				require.Contains(t, log.String(), `level=WARN msg="the poll waits more than 45 seconds before its next pass to stay within the rate limit of an installation, so a change can take more than 60 seconds to show" installation=52817394 calls_left=1000 reset=`+loggedTime(reset))
				require.NotContains(t, log.String(), "host=")
			})
		})

		t.Run("a board in the poll mode names the installation and the repository in the line of a read that GitHub refuses for a used-up limit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				reset := time.Now().Add(30 * time.Minute)
				gitHub := gitHubOfPayments().answerWithHeader(newestCommitRequest(paymentsOfOctoOrg, tokenOfOctoOrg), http.StatusForbidden, `{"message":"API rate limit exceeded for installation ID 52817394."}`, http.Header{
					"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
				})
				log := &runningLog{}
				board := pollingBoard(t, dataFolder, gitHub.httpClient(), log)
				holdCommit(t, dataFolder)

				run(t, board)

				requireLogged(t, log, `level=WARN msg="GitHub refused a read of the poll because an installation used up a rate limit, and the poll reads no repository of the installation until the time that GitHub gives" installation=52817394 repository=octo-org/payments until=`+loggedTime(reset)+"\n")
			})
		})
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

	t.Run("close", func(t *testing.T) {
		t.Run("closes the store, which leaves no file of SQLite beside it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, err := newBoard(t, config(dataFolder, "https://board.example.com"))
			require.NoError(t, err)

			require.NoError(t, board.Close())

			require.Equal(t, []string{"board.db"}, fileNames(t, dataFolder))
		})
	})

	t.Run("sign-in rule", func(t *testing.T) {
		pages := []struct {
			path     string
			location string
		}{
			{path: "/", location: "https://board.example.com/signin?page=%2F"},
			{path: "/setup", location: "https://board.example.com/signin?page=%2Fsetup"},
			{path: "/setup/QFA2NQIOXTOMHCLSBCVKNXKYVO", location: "https://board.example.com/signin?page=%2Fsetup%2FQFA2NQIOXTOMHCLSBCVKNXKYVO"},
			{path: "/setup/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO", location: "https://board.example.com/signin?page=%2Fsetup%2Fdone"},
			{path: "/repositories/octo-org/payments", location: "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments"},
			{path: "/scripts", location: "https://board.example.com/signin?page=%2Fscripts"},
			{path: "/healthz", location: "https://board.example.com/signin?page=%2Fhealthz"},
			{path: "/health/store", location: "https://board.example.com/signin?page=%2Fhealth%2Fstore"},
			{path: "/metricsz", location: "https://board.example.com/signin?page=%2Fmetricsz"},
			{path: "/metrics/reads", location: "https://board.example.com/signin?page=%2Fmetrics%2Freads"},
		}
		for _, page := range pages {
			t.Run("after the setup, a GET of "+page.path+" with no sign-in goes to /signin, which keeps the path of the page", func(t *testing.T) {
				board := boardAfterSetupAt(t, "https://board.example.com")

				response := get(board, page.path)

				require.Equal(t, http.StatusSeeOther, response.Code)
				require.Equal(t, page.location, response.Header().Get("Location"))
			})
		}

		t.Run("after the setup, a click on the button of the setup link with no sign-in gets 401, changes no file and sends nothing to GitHub", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, gitHub)
			state := stateCookie(t, send(board, setupLink, ""))
			require.Equal(t, http.StatusOK, returnFromGitHub(board, "a1b2c3", state.Value, state).Code)
			written, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)

			response := send(board, setupLink, "")

			require.Equal(t, http.StatusUnauthorized, response.Code)
			require.Empty(t, response.Result().Cookies())
			require.Len(t, gitHub.requests(), 1)
			unchanged, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)
			require.Equal(t, written, unchanged)
		})

		t.Run("after the setup, a GET with a sign-in cookie whose value is not the value of a sign-in goes to /signin", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			signIn(t, board, "a1b2c3")

			response := getAs(board, "/setup", &http.Cookie{Name: "gh_pipeline_signin", Value: "bm90LXRoZS12YWx1ZS1vZi1hLXNpZ24taW4tb2YtdGhpcy1ib2FyZA"})

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Fsetup", response.Header().Get("Location"))
		})

		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead} {
			t.Run("after the setup, a "+method+" of / with no sign-in gets 401", func(t *testing.T) {
				board := boardAfterSetupAt(t, "https://board.example.com")
				response := httptest.NewRecorder()

				board.ServeHTTP(response, httptest.NewRequest(method, "/", nil))

				require.Equal(t, http.StatusUnauthorized, response.Code)
				require.Empty(t, response.Header().Get("Location"))
			})
		}

		for _, page := range []string{"/", "/setup"} {
			t.Run("after the setup, the page "+page+" of a signed-in viewer asks the browser to keep no copy of it", func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

				response := getAs(board, page, signIn(t, board, "a1b2c3"))

				require.Equal(t, http.StatusOK, response.Code)
				require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			})
		}

		for name, board := range map[string]func(t *testing.T) *server.Server{
			"before the setup ends": func(t *testing.T) *server.Server {
				board, err := newBoard(t, config(t.TempDir(), "https://board.example.com"))
				require.NoError(t, err)
				return board
			},
			"after the setup": func(t *testing.T) *server.Server { return boardAfterSetupAt(t, "https://board.example.com") },
		} {
			for path, contentType := range map[string]string{"/health": "text/plain; charset=utf-8", "/metrics": "text/plain; version=0.0.4; charset=utf-8"} {
				t.Run(name+", a GET of "+path+" with no sign-in gets the answer of the board and does not go to /signin", func(t *testing.T) {
					response := get(board(t), path)

					require.Equal(t, http.StatusOK, response.Code)
					require.Equal(t, contentType, response.Header().Get("Content-Type"))
				})
			}
		}

		t.Run("before the setup ends, a script of the pages needs no sign-in", func(t *testing.T) {
			board, err := newBoard(t, config(t.TempDir(), "https://board.example.com"))
			require.NoError(t, err)

			script := get(board, scriptPathOfTheBoard(t, "board.js"))

			require.Equal(t, http.StatusOK, script.Code)
			require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"))
		})
	})

	t.Run("headers", func(t *testing.T) {
		t.Run("every answer asks the browser not to send the address of the page to other sites, not to show the page in a frame, and not to guess the type of its content", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			script := scriptPathOfTheBoard(t, "board.js")
			answers := map[string]*httptest.ResponseRecorder{
				"a page of a signed-in viewer": getAs(board, "/setup", signIn(t, board, "a1b2c3")),
				"a message of the sign-in":     returnToSignIn(board, url.Values{"code": {"a1b2c3"}}),
				"a redirect to the sign-in":    get(board, "/"),
				"a script":                     get(board, script),
				"a path of no asset":           get(board, "/assets/missing.js"),
			}

			for name, answer := range answers {
				require.Equal(t, "no-referrer", answer.Header().Get("Referrer-Policy"), name)
				require.Contains(t, answer.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'", name)
				require.Equal(t, "nosniff", answer.Header().Get("X-Content-Type-Options"), name)
			}
		})

		t.Run("every page other than the page of a repository and the setup page gets the policy of every page, which allows no script", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")
			answers := map[string]*httptest.ResponseRecorder{
				"the page /":                getAs(board, "/", viewer),
				"a message of the sign-in":  returnToSignIn(board, url.Values{"code": {"a1b2c3"}}),
				"a redirect to the sign-in": get(board, "/"),
				"the page of a sign-out":    signOut(board, viewer),
			}

			for name, answer := range answers {
				require.Equal(t, "default-src 'none'; style-src 'self' 'unsafe-inline'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'", answer.Header().Get("Content-Security-Policy"), name)
			}
		})

		t.Run("in the local mode, each page and the stream of updates ask the browser to keep no copy of it, not to send its address to other sites, not to show it in a frame, and not to guess the type of its content", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())
				stream := openStream(board, atLoopback+"/repositories/octo-org/payments/updates", nil)
				defer stream.close(t)
				synctest.Wait()
				answers := map[string]http.Header{
					"/":                      get(board, atLoopback+"/").Header(),
					"the page of repository": get(board, atLoopback+"/repositories/octo-org/payments").Header(),
					"the page of a commit":   get(board, atLoopback+"/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA).Header(),
					"a path of no page":      get(board, atLoopback+"/setup").Header(),
					"the stream of updates":  stream.header,
				}

				for name, header := range answers {
					require.Equal(t, "no-store", header.Get("Cache-Control"), name)
					require.Equal(t, "no-referrer", header.Get("Referrer-Policy"), name)
					require.Contains(t, header.Get("Content-Security-Policy"), "frame-ancestors 'none'", name)
					require.Equal(t, "nosniff", header.Get("X-Content-Type-Options"), name)
				}
			})
		})
	})

	t.Run("routes", func(t *testing.T) {
		t.Run("the setup, the sign-in, the sign-out and the receiver of webhooks are not routes of the local mode, and the board writes no setup link and sends nothing to GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub()
			var log bytes.Buffer
			withGitHub := localConfig(t.TempDir(), "127.0.0.1:8080")
			withGitHub.HTTPClient = gitHub.httpClient()
			withGitHub.Log = slog.New(slog.NewTextHandler(&log, nil))
			board, err := newBoard(t, withGitHub)
			require.NoError(t, err)
			requests := []string{
				"GET /setup",
				"GET /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"POST /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"GET /setup/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"GET /signin",
				"GET /signin/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"POST /signout",
				"POST /webhooks",
			}
			codes := map[string]int{}

			for _, request := range requests {
				method, target, _ := strings.Cut(request, " ")
				answer := httptest.NewRecorder()
				board.ServeHTTP(answer, httptest.NewRequest(method, atLoopback+target, strings.NewReader("{}")))
				codes[request] = answer.Code
			}

			require.Equal(t, map[string]int{
				"GET /setup":                                                    http.StatusNotFound,
				"GET /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO":                         http.StatusNotFound,
				"POST /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO":                        http.StatusNotFound,
				"GET /setup/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO":  http.StatusNotFound,
				"GET /signin":                                                   http.StatusNotFound,
				"GET /signin/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO": http.StatusNotFound,
				"POST /signout":                                                 http.StatusNotFound,
				"POST /webhooks":                                                http.StatusNotFound,
			}, codes)
			require.NotContains(t, log.String(), "setup_link")
			require.Empty(t, gitHub.requests())
			require.Empty(t, gitHub.webhookRequests())
		})
	})

	t.Run("pages", func(t *testing.T) {
		t.Run("the page / of a viewer with no repository links to the install address of the App of the setup", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
		})

		t.Run("a page shows the login of the signed-in viewer and a button that signs out", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Contains(t, page.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
		})

		t.Run("in the local mode, a page links into the board by paths from the root, and links a commit that the store does not hold to the host of the local mode", func(t *testing.T) {
			dataFolder := t.TempDir()
			releaseFix := "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"
			addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC)}
			morning := time.Date(2026, 11, 20, 9, 36, 12, 0, time.UTC)
			opened := storeIn(t, dataFolder)
			require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
			require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, nil, nil))
			require.NoError(t, opened.KeepDeployments(context.Background(), paymentsOfOctoOrg.ID, []pipeline.Deployment{
				{ID: 1804, Environment: "production", SHA: addRetry.SHA, Ref: "main", CreatedAt: morning.Add(55 * time.Minute), Status: "in_progress", StatusID: 52005804, StatusAt: morning.Add(time.Hour)},
				{ID: 1803, Environment: "production", SHA: releaseFix, Ref: "main", CreatedAt: morning.Add(-5 * time.Minute), Status: "success", StatusID: 52005803, StatusAt: morning},
			}))
			config := localConfig(dataFolder, "127.0.0.1:8080")
			config.Repositories = []github.Repository{paymentsOfOctoOrg}
			config.Host = "ghe.example.com"
			board, err := newBoard(t, config)
			require.NoError(t, err)

			page := get(board, atLoopback+"/repositories/octo-org/payments/environments")

			require.Equal(t, http.StatusOK, page.Code)
			require.Equal(t, []string{"/repositories/octo-org/payments/environments?history=production", "https://ghe.example.com/octo-org/payments/commit/" + releaseFix, "/repositories/octo-org/payments/commits/" + addRetry.SHA}, linkAddresses(partOf(t, page.Body.String(), "environments")))
		})
		t.Run("the first page of a branch starts its backfill at once, and when the backfill ends the open page gets an update whose fetch shows the pushes with no reload", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				payments := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}
				release := pipeline.Branch{Name: "release/1.2", NewestRunAt: time.Now().Add(-time.Hour)}
				fix := pipeline.Commit{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix the refund of release 1.2", Author: "Mona Lisa", CommittedAt: time.Now().UTC().Add(-time.Hour)}
				dataFolder := t.TempDir()
				log := &runningLog{}
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}}).
					answerInstallationToken(51234567, tokenOfOctoOrg).
					answerNewestCommitOfBranch(payments, tokenOfOctoOrg, release.Name, fix.SHA).
					answerCommits(payments, tokenOfOctoOrg, fix.SHA, fix).
					answerRuns(payments, tokenOfOctoOrg, fix.SHA, ciRunAt(30600003, time.Now().Add(-time.Hour)))
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), log, 90)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, payments)
				require.NoError(t, opened.MarkBackfilled(context.Background(), payments.ID, nil))
				require.NoError(t, opened.KeepDefaultBranch(context.Background(), payments.ID, "main"))
				require.NoError(t, opened.KeepBranches(context.Background(), payments.ID, []pipeline.Branch{release}))
				run(t, board)
				viewer := signIn(t, board, "a1b2c3")
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				openedAt := time.Now()

				page := getAs(board, "/repositories/octo-org/payments?branch=release%2F1.2", viewer).Body.String()

				require.Equal(t, "Pushes to release/1.2 The board reads the last 50 commits of this branch from GitHub, and shows them when the read ends.", textOf(partOf(t, page, "commits")))
				requireLogged(t, log, `msg="the backfill of a branch finished" repository=octo-org/payments branch=release/1.2 commits=1 runs=1`)
				requireUpdateWithin(t, stream, openedAt, time.Second)
				fetched := getAs(board, followOf(t, page).fetch, viewer).Body.String()
				requireInOrder(t, textOf(partOf(t, fetched, "commits")), "Pushes to release/1.2", "8b9c0d1", "Fix the refund of release 1.2")
				require.Equal(t, []string{"8b9c0d1"}, markedRows(fetched))
			})
		})

		t.Run("a page writes its errors to the log of the board", func(t *testing.T) {
			dataFolder := t.TempDir()
			log := &runningLog{}
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
			board := boardAfterSetupWith(t, dataFolder, gitHub, log)
			execute(t, asOperator(t, dataFolder), `ALTER TABLE commits RENAME TO commits_aside`)

			page := getAs(board, "/repositories/octo-org/payments", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusInternalServerError, page.Code)
			requireLogged(t, log, `level=ERROR msg="the board cannot read the commits of a repository" repository=octo-org/payments`)
		})

		t.Run("the setup page and each page of the sign-in link the stylesheet of the board, which needs no sign-in", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			viewer := signIn(t, board, "a1b2c3")
			pages := map[string]string{
				"the setup page":           getAs(board, "/setup", viewer).Body.String(),
				"a message of the sign-in": returnToSignIn(board, url.Values{"code": {"a1b2c3"}}).Body.String(),
				"the page of a sign-out":   signOut(board, viewer).Body.String(),
			}

			for name, page := range pages {
				link := regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)">`).FindStringSubmatch(page)
				require.NotNil(t, link, name)
				stylesheet := get(board, link[1])
				require.Equal(t, http.StatusOK, stylesheet.Code, name)
				require.Equal(t, "text/css; charset=utf-8", stylesheet.Header().Get("Content-Type"), name)
			}
		})

	})

	t.Run("addresses", func(t *testing.T) {
		t.Run("before the setup ends, a visit to the board goes to the sign-in page at the public address, not at the host of the request", func(t *testing.T) {
			board, err := newBoard(t, config(t.TempDir(), "https://board.example.com"))
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodGet, "http://10.0.0.7:8080/", nil)
			request.Host = "attacker.example.com"
			response := httptest.NewRecorder()

			board.ServeHTTP(response, request)

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2F", response.Header().Get("Location"))
		})

		t.Run("a public address with a port and a trailing slash gives addresses with the port and one slash", func(t *testing.T) {
			board, err := newBoard(t, config(t.TempDir(), "https://board.example.com:8443/"))
			require.NoError(t, err)
			response := httptest.NewRecorder()

			board.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

			require.Equal(t, "https://board.example.com:8443/signin?page=%2F", response.Header().Get("Location"))
		})
	})

	t.Run("host", func(t *testing.T) {
		for _, host := range []string{"127.0.0.1:8080", "127.0.0.1", "127.8.9.10:8080", "localhost:8080", "localhost", "LOCALHOST:8080", "[::1]:8080", "[::1]"} {
			t.Run(fmt.Sprintf("in the local mode, a request whose Host header is %q gets its page", host), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					board := localBoardWithCommit(t, t.TempDir())
					request := httptest.NewRequest(http.MethodGet, "/repositories/octo-org/payments", nil)
					request.Host = host
					response := httptest.NewRecorder()

					board.ServeHTTP(response, request)

					require.Equal(t, http.StatusOK, response.Code)
					require.Contains(t, response.Body.String(), "Add a retry to the payment client")
				})
			})
		}

		for _, host := range []string{"board.example.com", "127.0.0.1.nip.io:8080", "localhost.example.com:8080", "localhost.", "10.0.0.7:8080", "0.0.0.0:8080", "[::]:8080", "[::1]:8080:9090", ""} {
			t.Run(fmt.Sprintf("in the local mode, a request whose Host header is %q gets 403 with a message that names the host and no data of a repository, on every path", host), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					board := localBoardWithCommit(t, t.TempDir())
					paths := []string{
						"/",
						"/repositories/octo-org/payments",
						"/repositories/octo-org/payments/commits/" + addRetryToPayments.SHA,
						"/repositories/octo-org/payments/updates",
						scriptPathOfTheBoard(t, "board.js"),
						"/setup",
						"/health",
						"/metrics",
					}

					for _, path := range paths {
						request := httptest.NewRequest(http.MethodGet, path, nil)
						request.Host = host
						response := httptest.NewRecorder()

						board.ServeHTTP(response, request)

						require.Equal(t, http.StatusForbidden, response.Code, path)
						require.Contains(t, response.Body.String(), fmt.Sprintf("the host %q", host), path)
						require.NotContains(t, response.Body.String(), "octo-org/payments", path)
						require.NotContains(t, response.Body.String(), "Add a retry", path)
						require.NotContains(t, response.Body.String(), "htmx", path)
						require.NotEqual(t, "text/event-stream", response.Header().Get("Content-Type"), path)
					}
				})
			})
		}

		t.Run("a board with a GitHub App answers a signed-in viewer at any host, as before", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")
			codes := map[string]int{}

			for _, host := range []string{"board.example.com", "10.0.0.7:8080", "127.0.0.1:8080"} {
				request := httptest.NewRequest(http.MethodGet, "/", nil)
				request.Host = host
				request.AddCookie(viewer)
				response := httptest.NewRecorder()
				board.ServeHTTP(response, request)
				codes[host] = response.Code
			}

			require.Equal(t, map[string]int{"board.example.com": http.StatusOK, "10.0.0.7:8080": http.StatusOK, "127.0.0.1:8080": http.StatusOK}, codes)
		})
	})

	t.Run("failed reads", func(t *testing.T) {
		const paymentsPath = "/repositories/octo-org/payments"
		noteAtTheStart := readProblemNote{text: "The board cannot reach GitHub. The data is from 2000-01-01 00:00 UTC.", datetime: "2000-01-01T00:00:00Z"}

		t.Run("in the local mode, an open page of a repository gets an update within 2 minutes after GitHub stops answering, its stream stays open, and the page of the repository and its environments page show the note with the time of the last successful read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubThatStops(gitHubOfLocalPayments())
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				synctest.Wait()
				stream := openStream(board, atLoopback+paymentsPath+"/updates", nil)
				defer stream.close(t)
				synctest.Wait()
				eventsBefore := len(stream.events())

				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				require.Equal(t, eventsBefore+1, len(stream.events()))
				require.False(t, stream.ended())
				for _, path := range []string{paymentsPath, paymentsPath + "/environments"} {
					require.Equal(t, noteAtTheStart, readProblemNoteOf(t, get(board, atLoopback+path).Body.String()), path)
				}
			})
		})

		t.Run("in the local mode, after GitHub answers again, the next pass of the poll ends the note: an open page gets an update, and the page that it fetches has the note hidden", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubThatStops(gitHubOfLocalPayments())
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				synctest.Wait()
				stream := openStream(board, atLoopback+paymentsPath+"/updates", nil)
				defer stream.close(t)
				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				eventsDuringProblem := len(stream.events())
				noteDuringProblem := readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String())

				gitHub.answerAgain()
				time.Sleep(time.Minute)
				synctest.Wait()

				require.False(t, noteDuringProblem.hidden)
				require.Equal(t, eventsDuringProblem+1, len(stream.events()))
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String()))
			})
		})

		t.Run("in the poll mode, an open page of a repository gets an update when the reads of the poll start to fail, and another when they succeed again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubThatStops(gitHubOfPayments().
					answerNewestCommit(paymentsOfOctoOrg, tokenOfOctoOrg, addRetryToPayments.SHA).
					answerPolledPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"open-1"`).
					answerNewestRuns(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"newest-1"`).
					answerRunsInProgress(paymentsOfOctoOrg, tokenOfOctoOrg, `W/"in-progress-1"`).
					answerMergedPullRequests(paymentsOfOctoOrg, tokenOfOctoOrg))
				board := pollingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard)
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
				eventsDuringProblem := len(stream.events())
				noteDuringProblem := readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String())
				gitHub.answerAgain()
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				require.Equal(t, eventsBefore+1, eventsDuringProblem)
				require.False(t, noteDuringProblem.hidden)
				require.Equal(t, eventsBefore+2, len(stream.events()))
				require.False(t, stream.ended())
			})
		})

		t.Run("a further failed read of the poll while the note shows sends no further update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := gitHubThatStops(gitHubOfLocalPayments())
				board := localBoardOfLogin(t, t.TempDir(), gitHub, &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				synctest.Wait()
				stream := openStream(board, atLoopback+paymentsPath+"/updates", nil)
				defer stream.close(t)
				gitHub.stopAnswering()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				eventsAtTheNote := len(stream.events())

				time.Sleep(10 * time.Minute)
				synctest.Wait()

				require.Equal(t, eventsAtTheNote, len(stream.events()))
				require.Equal(t, noteAtTheStart, readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String()))
			})
		})

		t.Run("passes of the poll whose reads succeed, with no note, send no update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardOfLogin(t, t.TempDir(), gitHubOfLocalPayments(), &ghLogin{token: tokenOfTheSession}, &runningLog{})
				run(t, board)
				synctest.Wait()
				stream := openStream(board, atLoopback+paymentsPath+"/updates", nil)
				defer stream.close(t)
				synctest.Wait()
				eventsBefore := len(stream.events())

				time.Sleep(10 * time.Minute)
				synctest.Wait()

				require.Equal(t, eventsBefore, len(stream.events()))
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String()))
			})
		})

		t.Run("while the reads of the poll fail, the page of a commit shows its run and its job in progress, as the store held them, no run as failed, and the store holds each run and job that it held", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
				ci := ciRunAt(30433642, time.Now().Add(-time.Minute))
				ci.Status, ci.Conclusion, ci.EndedAt = "in_progress", "", time.Time{}
				ci.Jobs = []pipeline.Job{{ID: 86201101, Name: "build", Status: "in_progress", StartedAt: ci.StartedAt}}
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{ci}, nil))
				require.NoError(t, opened.MarkBackfilled(context.Background(), paymentsOfOctoOrg.ID, nil))
				held := runsIn(t, opened, paymentsOfOctoOrg, addRetryToPayments.SHA)
				gitHub := gitHubThatStops(gitHubOfLocalPayments())
				gitHub.stopAnswering()
				board := localBackfillingBoard(t, dataFolder, gitHub, "github.com", &runningLog{}, paymentsOfOctoOrg)

				run(t, board)
				time.Sleep(3 * time.Minute)
				synctest.Wait()

				page := get(board, atLoopback+paymentsPath+"/commits/"+addRetryToPayments.SHA).Body.String()
				require.False(t, readProblemNoteOf(t, page).hidden)
				require.Contains(t, textOf(partOf(t, page, "commit-header")), "in progress")
				require.NotContains(t, textOf(partOf(t, page, "commits")), "failure")
				require.NotContains(t, textOf(partOf(t, page, "commit-header")), "failure")
				require.Equal(t, held, runsIn(t, opened, paymentsOfOctoOrg, addRetryToPayments.SHA))
			})
		})

		t.Run("in the poll mode, a pass of the poll whose reads GitHub answers with 500 shows the note", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := pollingBoard(t, dataFolder, &http.Client{Transport: gitHubWithServerErrors{gitHub: gitHubOfPayments(), pathPrefixes: []string{"/repos/", "/rate_limit"}}}, io.Discard)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")

				run(t, board)
				synctest.Wait()

				require.Equal(t, readProblemNote{text: "The board cannot reach GitHub. The data is from 2000-01-01 00:00 UTC.", datetime: "2000-01-01T00:00:00Z"}, readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String()))
			})
		})

		t.Run("with webhooks, a read of the jobs of a new attempt of a run that GitHub answers with 500 shows the note, and a later successful read of the worker ends it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments()
				board := runningBoardWithCommit(t, dataFolder, gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				createdAt := time.Now().Add(-time.Hour)
				postRun(t, board, "delivery-1", "workflow_run_requested.json", createdAt)
				requireNoDeliveryToWork(t, dataFolder)
				lastSuccessAt := time.Now()
				time.Sleep(30 * time.Second)
				gitHub.
					answer(jobsRequest(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642), http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`).
					answer("POST https://api.github.com/app/installations/52817394/access_tokens signed by the App", http.StatusForbidden, `{"message":"This installation has been suspended","status":"403"}`)
				postRunWith(t, board, "delivery-2", "workflow_run_requested.json", map[string]any{"created_at": createdAt.UTC().Format(time.RFC3339), "run_attempt": 2})
				requireNoDeliveryToWork(t, dataFolder)
				synctest.Wait()
				noteAfterFailedRead := readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String())

				gitHub.answerJobs(paymentsOfOctoOrg, tokenOfOctoOrg, 30433642)
				postRunWith(t, board, "delivery-3", "workflow_run_requested.json", map[string]any{"created_at": createdAt.UTC().Format(time.RFC3339), "run_attempt": 3})
				requireNoDeliveryToWork(t, dataFolder)
				synctest.Wait()

				require.Equal(t, readProblemNote{text: "The board cannot reach GitHub. The data is from 2000-01-01 00:00 UTC.", datetime: lastSuccessAt.UTC().Format(time.RFC3339)}, noteAfterFailedRead)
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String()))
			})
		})

		t.Run("with a GitHub App, a backfill whose read GitHub answers with 500 shows the note", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubOfPayments().answer("GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfOctoOrg, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				board := backfillingBoard(t, dataFolder, gitHub.httpClient(), io.Discard, 90)
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				viewer := signIn(t, board, "a1b2c3")

				run(t, board)
				synctest.Wait()

				require.Equal(t, noteAtTheStart, readProblemNoteOf(t, getAs(board, paymentsPath, viewer).Body.String()))
			})
		})

		t.Run("in the local mode, a backfill whose read GitHub answers with 500 shows the note, while the poll waits for its first answer", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				require.NoError(t, storeIn(t, dataFolder).ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
				gitHub := gitHubOfLocalPayments().answer("GET https://api.github.com/repos/octo-org/payments Bearer "+tokenOfTheSession, http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
				pollWaits := &holdingGitHub{gitHub: gitHub, held: "/commits/HEAD", arrived: make(chan struct{}), release: make(chan struct{})}
				board := localBackfillingBoard(t, dataFolder, pollWaits, "github.com", &runningLog{}, paymentsOfOctoOrg)

				run(t, board)
				within(t, pollWaits.arrived)
				synctest.Wait()

				require.Equal(t, readProblemNote{
					text:     "The board cannot reach GitHub. The data is from before the start of the board at 2000-01-01 00:00 UTC.",
					datetime: "2000-01-01T00:00:00Z",
				}, readProblemNoteOf(t, get(board, atLoopback+paymentsPath).Body.String()))
			})
		})

		t.Run("reads of the list of the repositories of a viewer and of the tries of the webhook that GitHub answers with 500 show no note, also on the page after the failed read of the list, because the record holds only the reads of the data of the repositories", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := gitHubWithServerErrors{gitHub: gitHubOfPayments(), pathPrefixes: []string{"/user/installations", "/app/hook/"}}
				board := backfillingBoard(t, dataFolder, &http.Client{Transport: gitHub}, io.Discard, 90)
				holdCommit(t, dataFolder)
				viewer := signIn(t, board, "a1b2c3")
				run(t, board)
				synctest.Wait()
				getAs(board, paymentsPath, viewer)

				page := getAs(board, paymentsPath, viewer)
				require.Equal(t, http.StatusBadGateway, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub")
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page.Body.String()))
			})
		})

		t.Run("while GitHub answers 401 to the token of gh, the page shows the message of the token problem and no note of failed reads", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const loggedOut = "gho_4Wd8LkPq2Zx7RtYc9VbN3mHs5JfGa1EoU6iT"
				board := localBoardOfLogin(t, t.TempDir(), refusingGitHub(gitHubOfLocalPayments(), loggedOut), &ghLogin{token: loggedOut}, &runningLog{})

				run(t, board)
				time.Sleep(2 * time.Minute)
				synctest.Wait()

				page := get(board, atLoopback+paymentsPath).Body.String()
				require.Contains(t, textOf(partOf(t, page, "token-problem")), "GitHub refuses the token that gh holds for github.com")
				require.Equal(t, readProblemNote{hidden: true}, readProblemNoteOf(t, page))
			})
		})
	})
}

type readProblemNote struct {
	hidden   bool
	text     string
	datetime string
}

func readProblemNoteOf(t *testing.T, page string) readProblemNote {
	part := partOf(t, page, "read-problem")
	note := readProblemNote{
		hidden: regexp.MustCompile(` hidden[ >]`).MatchString(regexp.MustCompile(`^<[^>]*>`).FindString(part)),
		text:   strings.Join(strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(part, ""))), " "),
	}
	if datetime := regexp.MustCompile(`<time datetime="([^"]*)"`).FindStringSubmatch(part); datetime != nil {
		note.datetime = datetime[1]
	}
	return note
}

type gitHubThatStopsAnswering struct {
	gitHub http.RoundTripper

	mu      sync.Mutex
	silence chan struct{}
}

func gitHubThatStops(gitHub http.RoundTripper) *gitHubThatStopsAnswering {
	return &gitHubThatStopsAnswering{gitHub: gitHub}
}

func (g *gitHubThatStopsAnswering) stopAnswering() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.silence = make(chan struct{})
}

func (g *gitHubThatStopsAnswering) answerAgain() {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.silence)
	g.silence = nil
}

func (g *gitHubThatStopsAnswering) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	silence := g.silence
	g.mu.Unlock()
	if silence != nil {
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-silence:
		}
	}
	return g.gitHub.RoundTrip(r)
}

type gitHubWithServerErrors struct {
	gitHub       http.RoundTripper
	pathPrefixes []string
}

func (g gitHubWithServerErrors) RoundTrip(r *http.Request) (*http.Response, error) {
	if !slices.ContainsFunc(g.pathPrefixes, func(prefix string) bool { return strings.HasPrefix(r.URL.Path, prefix) }) {
		return g.gitHub.RoundTrip(r)
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	recorder.WriteHeader(http.StatusInternalServerError)
	_, _ = recorder.WriteString(`{"message":"Server Error","status":"500"}`)
	response := recorder.Result()
	response.Request = r
	return response, nil
}

var noRedirects = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func newBoard(t *testing.T, config server.Config) (*server.Server, error) {
	board, err := server.New(config)
	if err == nil {
		t.Cleanup(func() { _ = board.Close() })
	}
	return board, err
}

func config(dataFolder, publicAddress string) server.Config {
	return server.Config{DataFolder: dataFolder, PublicAddress: publicAddress, Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: discardLog(), HTTPClient: &http.Client{}}
}

func localConfig(dataFolder, listen string) server.Config {
	return server.Config{DataFolder: dataFolder, Listen: listen, KeepRunsDays: 90, Log: discardLog(), HTTPClient: newFakeGitHub().httpClient(), Host: "github.com", ReadToken: readsToken(tokenOfTheSession)}
}

func readsToken(token string) func(context.Context, string) string {
	return func(context.Context, string) string { return token }
}

func discardLog() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func freeAddress(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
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

const credentialsFileWithNoWebhookSecret = `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":"octo-org","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"","private_key":"private key of the test App"}`

func writeCredentials(t *testing.T, dataFolder, content string, mode os.FileMode) {
	path := filepath.Join(dataFolder, "app.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	require.NoError(t, os.Chmod(path, mode))
}
