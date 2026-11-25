//go:build unit

package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestServer(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		t.Run("a data folder that does not exist is created with mode 0700", func(t *testing.T) {
			dataFolder := filepath.Join(t.TempDir(), "board", "data")

			_, err := server.New(config(dataFolder, "https://board.example.com"))

			require.NoError(t, err)
			info, err := os.Stat(dataFolder)
			require.NoError(t, err)
			require.Equal(t, os.ModeDir|0o700, info.Mode())
		})

		t.Run("the check that the server can write to the data folder leaves no file in it", func(t *testing.T) {
			dataFolder := t.TempDir()

			_, err := server.New(config(dataFolder, "https://board.example.com"))

			require.NoError(t, err)
			entries, err := os.ReadDir(dataFolder)
			require.NoError(t, err)
			require.Empty(t, entries)
		})

		t.Run("a data folder that the server cannot create stops the start with a message that names the folder", func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "file")
			require.NoError(t, os.WriteFile(file, nil, 0o600))
			dataFolder := filepath.Join(file, "data")

			_, err := server.New(config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot create the data folder "+dataFolder)
		})

		t.Run("a data folder that the server cannot write to stops the start with a message that names the folder", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root can write to a folder of any mode")
			}
			dataFolder := t.TempDir()
			require.NoError(t, os.Chmod(dataFolder, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dataFolder, 0o700) })

			_, err := server.New(config(dataFolder, "https://board.example.com"))

			require.ErrorContains(t, err, "the server cannot write to the data folder "+dataFolder)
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

				_, err := server.New(config(dataFolder, address.address))

				require.ErrorContains(t, err, `the public address "`+address.address+`" must be an https address`)
				require.NoDirExists(t, dataFolder)
			})
		}
	})

	t.Run("run", func(t *testing.T) {
		t.Run("answers HTTP on the listen address until its context ends, and then returns no error", func(t *testing.T) {
			listen := freeAddress(t)
			board, err := server.New(server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: listen, Log: discardLog()})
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
			board, err := server.New(server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: inUse.Addr().String(), Log: discardLog()})
			require.NoError(t, err)

			err = board.Run(context.Background())

			require.ErrorContains(t, err, "the server cannot listen on "+inUse.Addr().String())
		})

		t.Run("writes the address it listens on and the public address to its log", func(t *testing.T) {
			listen := freeAddress(t)
			var log bytes.Buffer
			board, err := server.New(server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: listen, Log: slog.New(slog.NewTextHandler(&log, nil))})
			require.NoError(t, err)
			ctx, stop := context.WithCancel(context.Background())
			stop()

			require.NoError(t, board.Run(ctx))

			require.Contains(t, log.String(), "address="+listen)
			require.Contains(t, log.String(), "public_address=https://board.example.com")
		})
	})

	t.Run("addresses", func(t *testing.T) {
		t.Run("a visit to the board goes to the setup page at the public address, not at the host of the request", func(t *testing.T) {
			board, err := server.New(config(t.TempDir(), "https://board.example.com"))
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodGet, "http://10.0.0.7:8080/", nil)
			request.Host = "attacker.example.com"
			response := httptest.NewRecorder()

			board.ServeHTTP(response, request)

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/setup", response.Header().Get("Location"))
		})

		t.Run("a public address with a port and a trailing slash gives addresses with the port and one slash", func(t *testing.T) {
			board, err := server.New(config(t.TempDir(), "https://board.example.com:8443/"))
			require.NoError(t, err)
			response := httptest.NewRecorder()

			board.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

			require.Equal(t, "https://board.example.com:8443/setup", response.Header().Get("Location"))
		})
	})
}

var noRedirects = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func config(dataFolder, publicAddress string) server.Config {
	return server.Config{DataFolder: dataFolder, PublicAddress: publicAddress, Listen: "127.0.0.1:0", Log: discardLog()}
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
