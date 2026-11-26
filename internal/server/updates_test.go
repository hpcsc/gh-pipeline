//go:build unit

package server_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestUpdates(t *testing.T) {
	payments := github.Repository{ID: 5123456700, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}

	t.Run("follow", func(t *testing.T) {
		t.Run("a signed-in viewer whose list holds the repository gets a stream of server-sent events, with no copy in a cache and no buffer in a proxy, whose first event is an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())

				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()

				require.Equal(t, http.StatusOK, stream.status())
				require.Equal(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Equal(t, "no-store", stream.header.Get("Cache-Control"))
				require.Equal(t, "no", stream.header.Get("X-Accel-Buffering"))
				require.Equal(t, []string{"event: update\ndata:\n\n"}, stream.events())
			})
		})

		t.Run("a signed-in viewer whose list does not hold the repository gets 404 and no stream, also when the store holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/ledger"}})
				board := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
				installRepositories(t, storeIn(t, dataFolder), payments)

				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusNotFound, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Empty(t, stream.events())
			})
		})

		t.Run("a viewer whose list GitHub cannot read gets 502 and no stream", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusForbidden, `{"message":"Resource not accessible by integration","status":"403"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusBadGateway, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Contains(t, stream.text(), "The board cannot read your repositories from GitHub")
			})
		})

		t.Run("a request with no sign-in gets 401, sets no cookie and does not go to /signin, also with a sign-in cookie whose value is not the value of a sign-in", func(t *testing.T) {
			board, _ := boardWithPayments(t, t.TempDir())
			answers := map[string]*httptest.ResponseRecorder{
				"no cookie":            get(board, "/repositories/octo-org/payments/updates"),
				"a cookie of no value": getAs(board, "/repositories/octo-org/payments/updates", &http.Cookie{Name: "gh_pipeline_signin", Value: "bm90LXRoZS12YWx1ZS1vZi1hLXNpZ24taW4tb2YtdGhpcy1ib2FyZA"}),
			}

			for name, answer := range answers {
				require.Equal(t, http.StatusUnauthorized, answer.Code, name)
				require.Empty(t, answer.Header().Get("Location"), name)
				require.Empty(t, answer.Result().Cookies(), name)
				require.NotContains(t, answer.Body.String(), "event:", name)
			}
		})
	})

	t.Run("comment lines", func(t *testing.T) {
		t.Run("a stream that gets no update sends a comment line at least every 30 seconds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)

				time.Sleep(2 * time.Minute)
				synctest.Wait()

				lines := stream.lines()
				require.Equal(t, "event: update\ndata:\n\n", lines[0].text)
				for i, line := range lines[1:] {
					require.True(t, strings.HasPrefix(line.text, ":") && strings.HasSuffix(line.text, "\n\n"), line.text)
					require.LessOrEqual(t, line.at.Sub(lines[i].at), 30*time.Second)
				}
				require.LessOrEqual(t, time.Since(lines[len(lines)-1].at), 30*time.Second)
			})
		})
	})

	t.Run("end", func(t *testing.T) {
		t.Run("a stream ends at once when its page closes it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()

				stream.stop()
				synctest.Wait()

				require.True(t, stream.ended())
			})
		})

		t.Run("a stream ends at its next line after its viewer signs out, and sends nothing after the sign-out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()
				signedOutAt := time.Now()

				require.Equal(t, http.StatusOK, signOut(board, viewer).Code)
				time.Sleep(30 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(signedOutAt) || line.at.Equal(signedOutAt), line.text)
				}
			})
		})

		t.Run("a stream ends at its next line after the token of its viewer expires, and sends nothing after the expiry", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				expiresAt := time.Now().Add(28800 * time.Second)
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)

				time.Sleep(time.Until(expiresAt) - time.Second)
				synctest.Wait()
				require.False(t, stream.ended())
				time.Sleep(31 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(expiresAt), line.text)
				}
			})
		})

		t.Run("a stop of the server ends each open stream of each repository at once, and Run returns no error well within the grace of a stop", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments", "octo-org/ledger"}})
			board, listen := boardListening(t, gitHub)
			viewer := signIn(t, board, "a1b2c3")
			ctx, stop := context.WithCancel(context.Background())
			stopped := make(chan error, 1)
			go func() { stopped <- board.Run(ctx) }()
			streams := []*bufio.Reader{
				openStreamAt(t, "http://"+listen+"/repositories/octo-org/payments/updates", viewer),
				openStreamAt(t, "http://"+listen+"/repositories/octo-org/payments/updates", viewer),
				openStreamAt(t, "http://"+listen+"/repositories/octo-org/ledger/updates", viewer),
			}
			stopAt := time.Now()

			stop()

			require.NoError(t, within(t, stopped))
			require.Less(t, time.Since(stopAt), 5*time.Second)
			for _, stream := range streams {
				_, err := io.ReadAll(stream)
				require.NoError(t, err)
			}
		})

		t.Run("a stream that opens while the server stops ends at once, and Run returns no error well within the grace of a stop", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
			board, listen := boardListening(t, gitHub)
			viewer := signIn(t, board, "a1b2c3")
			gitHub.arrived, gitHub.release = make(chan struct{}), make(chan struct{})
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
			request, err := http.NewRequest(http.MethodGet, "http://"+listen+"/repositories/octo-org/payments/updates", nil)
			require.NoError(t, err)
			request.AddCookie(viewer)
			answered := make(chan error, 1)
			go func() {
				response, err := http.DefaultClient.Do(request)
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
			time.Sleep(100 * time.Millisecond)
			close(gitHub.release)
			takeLaterRequests(t, gitHub)

			require.NoError(t, within(t, stopped))
			require.Less(t, time.Since(stopAt), 5*time.Second)
			require.NoError(t, within(t, answered))
		})
	})
}

type streamLine struct {
	at   time.Time
	text string
}

type streamRecorder struct {
	header http.Header
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	code    int
	written []streamLine
	closed  bool
}

func openStream(board *server.Server, path string, signIn *http.Cookie) *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("Accept", "text/event-stream")
	request.AddCookie(signIn)
	stream := &streamRecorder{header: http.Header{}, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(stream.done)
		board.ServeHTTP(stream, request)
	}()
	return stream
}

func (s *streamRecorder) Header() http.Header {
	return s.header
}

func (s *streamRecorder) WriteHeader(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == 0 {
		s.code = code
	}
}

func (s *streamRecorder) Write(text []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("the page closed the stream")
	}
	if s.code == 0 {
		s.code = http.StatusOK
	}
	s.written = append(s.written, streamLine{at: time.Now(), text: string(text)})
	return len(text), nil
}

func (s *streamRecorder) FlushError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("the page closed the stream")
	}
	return nil
}

func (s *streamRecorder) stop() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
}

func (s *streamRecorder) text() string {
	var text strings.Builder
	for _, line := range s.lines() {
		text.WriteString(line.text)
	}
	return text.String()
}

func (s *streamRecorder) status() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

func (s *streamRecorder) lines() []streamLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]streamLine(nil), s.written...)
}

func (s *streamRecorder) events() []string {
	var events []string
	for _, line := range s.lines() {
		if strings.HasPrefix(line.text, "event:") {
			events = append(events, line.text)
		}
	}
	return events
}

func (s *streamRecorder) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *streamRecorder) close(t *testing.T) {
	s.stop()
	select {
	case <-s.done:
	case <-time.After(time.Minute):
		t.Fatal("the stream did not end after its request ended")
	}
}

func takeLaterRequests(t *testing.T, gitHub *fakeGitHub) {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-gitHub.arrived:
			case <-done:
				return
			}
		}
	}()
}

func boardListening(t *testing.T, gitHub *fakeGitHub) (*server.Server, string) {
	dataFolder := t.TempDir()
	listen := freeAddress(t)
	writeCredentials(t, dataFolder, wholeCredentials, 0o600)
	board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: listen, KeepRunsDays: 90, Log: slog.New(slog.DiscardHandler), HTTPClient: gitHub.httpClient()})
	require.NoError(t, err)
	return board, listen
}

func openStreamAt(t *testing.T, address string, signIn *http.Cookie) *bufio.Reader {
	request, err := http.NewRequest(http.MethodGet, address, nil)
	require.NoError(t, err)
	request.Header.Set("Accept", "text/event-stream")
	request.AddCookie(signIn)
	var response *http.Response
	require.Eventually(t, func() bool {
		response, err = http.DefaultClient.Do(request)
		return err == nil
	}, 5*time.Second, 20*time.Millisecond)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	stream := bufio.NewReader(response.Body)
	first, err := stream.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "event: update\n", first)
	return stream
}
