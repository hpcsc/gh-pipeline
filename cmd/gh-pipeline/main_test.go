//go:build unit

package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if os.Getenv("GH_PIPELINE_TEST_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestCommand(t *testing.T) {
	t.Run("stop", func(t *testing.T) {
		signals := map[string]os.Signal{"a terminate signal": syscall.SIGTERM, "an interrupt": os.Interrupt}
		for name, signal := range signals {
			t.Run(name+" stops gh-pipeline serve, and the command exits with 0", func(t *testing.T) {
				listen := freeAddress(t)
				command := exec.Command(os.Args[0], "serve", "--data", filepath.Join(t.TempDir(), "data"), "--public-address", "https://board.example.com", "--listen", listen)
				command.Env = append(os.Environ(), "GH_PIPELINE_TEST_RUN_MAIN=1")
				require.NoError(t, command.Start())
				t.Cleanup(func() { _ = command.Process.Kill() })
				require.Eventually(t, func() bool {
					connection, err := net.Dial("tcp", listen)
					if err == nil {
						_ = connection.Close()
					}
					return err == nil
				}, 10*time.Second, 20*time.Millisecond)

				require.NoError(t, command.Process.Signal(signal))

				require.NoError(t, command.Wait())
			})
		}

		t.Run("a second terminate signal while a request holds the stop ends the process at once", func(t *testing.T) {
			listen := freeAddress(t)
			var stderr lockedBuffer
			command := exec.Command(os.Args[0], "serve", "--data", filepath.Join(t.TempDir(), "data"), "--public-address", "https://board.example.com", "--listen", listen)
			command.Env = append(os.Environ(), "GH_PIPELINE_TEST_RUN_MAIN=1")
			command.Stderr = &stderr
			require.NoError(t, command.Start())
			t.Cleanup(func() { _ = command.Process.Kill() })
			var setupLink []string
			require.Eventually(t, func() bool {
				setupLink = setupLinkInLog.FindStringSubmatch(stderr.String())
				return setupLink != nil && strings.Contains(stderr.String(), "the board listens")
			}, 10*time.Second, 20*time.Millisecond)
			connection, err := net.Dial("tcp", listen)
			require.NoError(t, err)
			t.Cleanup(func() { _ = connection.Close() })
			_, err = fmt.Fprintf(connection, "POST %s HTTP/1.1\r\nHost: board.example.com\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: 100\r\n\r\norganization=", setupLink[1])
			require.NoError(t, err)
			time.Sleep(100 * time.Millisecond)
			require.NoError(t, command.Process.Signal(syscall.SIGTERM))
			time.Sleep(100 * time.Millisecond)

			require.NoError(t, command.Process.Signal(syscall.SIGTERM))

			ended := make(chan error, 1)
			go func() { ended <- command.Wait() }()
			select {
			case err := <-ended:
				require.EqualError(t, err, "signal: terminated")
			case <-time.After(5 * time.Second):
				t.Fatal("the process still runs 5 seconds after the second signal")
			}
		})
	})
}

var setupLinkInLog = regexp.MustCompile(`setup_link=https://board.example.com(\S+)`)

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func freeAddress(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}
