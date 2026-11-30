//go:build unit

package view_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestUpdates(t *testing.T) {
	const paymentsUpdates = "/repositories/octo-org/payments/updates"
	ledger := github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "ledger"}

	t.Run("follow", func(t *testing.T) {
		t.Run("a viewer whose list holds the repository gets a stream of server-sent events, with no buffer in a proxy, whose first event is an update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())

				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				require.Equal(t, http.StatusOK, stream.status())
				require.Equal(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Equal(t, "no", stream.header.Get("X-Accel-Buffering"))
				require.Equal(t, []string{"event: update\ndata:\n\n"}, stream.events())
			})
		})

		t.Run("a viewer whose list does not hold the repository gets 404 and no stream, also when the store holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), payments)
				pages := newPages(t, dataFolder, viewersOf(ledger))

				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusNotFound, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Empty(t, stream.events())
			})
		})

		t.Run("a message of the viewers gives the answer 502 and no stream", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				viewers := viewersOf(payments)
				viewers.message = "The board cannot read your repositories from GitHub: github.com answered 403: Resource not accessible by integration"
				pages := newPages(t, t.TempDir(), viewers)

				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
				require.Equal(t, http.StatusBadGateway, stream.status())
				require.NotEqual(t, "text/event-stream", stream.header.Get("Content-Type"))
				require.Contains(t, stream.text(), "The board cannot read your repositories from GitHub")
			})
		})

		t.Run("when the viewers answer the request themselves, the stream adds nothing to their answer", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.answers = true
			pages := newPages(t, t.TempDir(), viewers)

			answer := get(pages, paymentsUpdates)

			require.Equal(t, http.StatusUnauthorized, answer.Code)
			require.Equal(t, "Sign in to the board with GitHub first.\n", answer.Body.String())
		})
	})

	t.Run("send", func(t *testing.T) {
		t.Run("after a send for the repository, each stream of the repository gets an update within a second", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				streams := []*streamRecorder{openStream(pages, paymentsUpdates), openStream(pages, paymentsUpdates)}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				sentAt := time.Now()

				pages.updates.Send(payments.ID)

				for _, stream := range streams {
					requireUpdateWithin(t, stream, sentAt, time.Second)
				}
			})
		})

		t.Run("an update that comes within a second of the update before it reaches the stream one second after that update", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				sentAt := time.Now()
				pages.updates.Send(payments.ID)
				requireUpdateWithin(t, stream, sentAt, time.Second)

				pages.updates.Send(payments.ID)

				require.Eventually(t, func() bool { return len(updatesAfter(stream, sentAt)) == 2 }, 5*time.Second, 10*time.Millisecond)
				updates := updatesAfter(stream, sentAt)
				require.GreaterOrEqual(t, updates[1].Sub(updates[0]), time.Second)
				require.Less(t, updates[1].Sub(updates[0]), 1500*time.Millisecond)
			})
		})

		t.Run("an update that comes while a stream writes reaches the page after the write", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStreamThatStopsReading(pages, paymentsUpdates)
				defer stream.close(t)
				<-stream.waiting
				pages.updates.Send(payments.ID)

				stream.readAgain()

				require.Eventually(t, func() bool { return len(stream.events()) == 2 }, 5*time.Second, 10*time.Millisecond)
			})
		})

		t.Run("a send returns while a stream of the repository does not read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStreamThatStopsReading(pages, paymentsUpdates)
				defer stream.close(t)
				<-stream.waiting
				sent := make(chan struct{})

				go func() {
					for range 3 {
						pages.updates.Send(payments.ID)
					}
					close(sent)
				}()
				synctest.Wait()

				select {
				case <-sent:
				default:
					t.Fatal("a send waits for a stream that does not read")
				}
			})
		})

		t.Run("an update of one repository reaches no stream of another repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := newPages(t, t.TempDir(), viewersOf(payments, ledger))
				ofPayments := openStream(pages, paymentsUpdates)
				defer ofPayments.close(t)
				ofLedger := openStream(pages, "/repositories/octo-org/ledger/updates")
				defer ofLedger.close(t)
				waitOneSecondAfterTheFirstUpdate(t, ofPayments, ofLedger)
				sentAt := time.Now()

				pages.updates.Send(payments.ID)

				requireUpdateWithin(t, ofPayments, sentAt, time.Second)
				time.Sleep(1500 * time.Millisecond)
				require.Empty(t, updatesAfter(ofLedger, sentAt))
			})
		})

		t.Run("fifty sends in a few seconds give at most one update each second on a stream", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				waitOneSecondAfterTheFirstUpdate(t, stream)
				sentAt := time.Now()

				for range 50 {
					pages.updates.Send(payments.ID)
					time.Sleep(50 * time.Millisecond)
				}
				time.Sleep(1100 * time.Millisecond)

				updates := updatesAfter(stream, sentAt)
				require.NotEmpty(t, updates)
				for i := 1; i < len(updates); i++ {
					require.GreaterOrEqual(t, updates[i].Sub(updates[i-1]), time.Second)
				}
				require.LessOrEqual(t, len(updates), int(time.Since(sentAt)/time.Second)+1)
			})
		})

		t.Run("a send to all reaches each open stream of each repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := newPages(t, t.TempDir(), viewersOf(payments, ledger))
				streams := []*streamRecorder{openStream(pages, paymentsUpdates), openStream(pages, "/repositories/octo-org/ledger/updates")}
				defer closeStreams(t, streams)
				waitOneSecondAfterTheFirstUpdate(t, streams...)
				sentAt := time.Now()

				pages.updates.SendToAll()

				for _, stream := range streams {
					requireUpdateWithin(t, stream, sentAt, time.Second)
				}
			})
		})
	})

	t.Run("comment lines", func(t *testing.T) {
		t.Run("a stream that gets no update sends a comment line every 15 seconds, and stays open past the write timeout of the server", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)

				time.Sleep(2 * serverWriteTimeout)
				synctest.Wait()

				require.False(t, stream.ended())
				lines := stream.lines()
				require.Equal(t, "event: update\ndata:\n\n", lines[0].text)
				require.Len(t, lines, 9)
				for i, line := range lines[1:] {
					require.Equal(t, ": open\n\n", line.text)
					require.Equal(t, 15*time.Second, line.at.Sub(lines[i].at))
				}
			})
		})
	})

	t.Run("end", func(t *testing.T) {
		t.Run("a stream ends at once when its page closes it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				stream.stop()
				synctest.Wait()

				require.True(t, stream.ended())
			})
		})

		t.Run("a stream ends at its next line when a write to its page fails, also while its request stays open", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				stream.failWrites()
				time.Sleep(16 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
			})
		})

		t.Run("a stream ends at its next line after its viewer can no longer read, and sends nothing after that", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()
				endedAt := time.Now()

				pages.viewers.end()
				time.Sleep(30 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.False(t, line.at.After(endedAt), line.text)
				}
			})
		})

		t.Run("a stream ends at its next line after the list of its viewer no longer holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()
				listedAt := time.Now()

				pages.viewers.list(ledger)
				time.Sleep(30 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.False(t, line.at.After(listedAt), line.text)
				}
			})
		})

		t.Run("an end of the streams ends each open stream of each repository at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := newPages(t, t.TempDir(), viewersOf(payments, ledger))
				streams := []*streamRecorder{openStream(pages, paymentsUpdates), openStream(pages, paymentsUpdates), openStream(pages, "/repositories/octo-org/ledger/updates")}
				defer closeStreams(t, streams)
				synctest.Wait()

				pages.updates.EndStreams()
				synctest.Wait()

				for _, stream := range streams {
					require.True(t, stream.ended())
				}
			})
		})

		t.Run("a stream that opens after the end of the streams ends at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pages := pagesOfPayments(t, t.TempDir())
				pages.updates.EndStreams()

				stream := openStream(pages, paymentsUpdates)
				defer stream.close(t)
				synctest.Wait()

				require.True(t, stream.ended())
			})
		})
	})
}

func updatesAfter(stream *streamRecorder, after time.Time) []time.Time {
	var times []time.Time
	for _, line := range stream.lines() {
		if strings.HasPrefix(line.text, "event: update") && !line.at.Before(after) {
			times = append(times, line.at)
		}
	}
	return times
}

func waitOneSecondAfterTheFirstUpdate(t *testing.T, streams ...*streamRecorder) {
	for _, stream := range streams {
		require.Eventually(t, func() bool { return len(stream.events()) > 0 }, 5*time.Second, 10*time.Millisecond)
	}
	time.Sleep(1100 * time.Millisecond)
}

func requireUpdateWithin(t *testing.T, stream *streamRecorder, after time.Time, longest time.Duration) {
	require.Eventually(t, func() bool { return len(updatesAfter(stream, after)) > 0 }, 5*time.Second, 10*time.Millisecond)
	require.LessOrEqual(t, updatesAfter(stream, after)[0].Sub(after), longest)
}

func closeStreams(t *testing.T, streams []*streamRecorder) {
	for _, stream := range streams {
		stream.close(t)
	}
}

const serverWriteTimeout = 60 * time.Second

type streamLine struct {
	at   time.Time
	text string
}

type streamRecorder struct {
	header http.Header
	cancel context.CancelFunc
	done   chan struct{}

	reading chan struct{}
	waiting chan struct{}

	mu            sync.Mutex
	code          int
	written       []streamLine
	closed        bool
	readsAgain    bool
	writeDeadline time.Time
}

func openStream(pages http.Handler, path string) *streamRecorder {
	return openStreamWith(pages, path, nil)
}

func openStreamThatStopsReading(pages http.Handler, path string) *streamRecorder {
	return openStreamWith(pages, path, make(chan struct{}))
}

func openStreamWith(pages http.Handler, path string, reading chan struct{}) *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("Accept", "text/event-stream")
	stream := &streamRecorder{header: http.Header{}, cancel: cancel, done: make(chan struct{}), reading: reading, waiting: make(chan struct{}, 1), writeDeadline: time.Now().Add(serverWriteTimeout)}
	go func() {
		defer close(stream.done)
		pages.ServeHTTP(stream, request)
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
	if s.reading != nil {
		select {
		case s.waiting <- struct{}{}:
		default:
		}
		<-s.reading
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("the page closed the stream")
	}
	if !time.Now().Before(s.writeDeadline) {
		return 0, os.ErrDeadlineExceeded
	}
	if s.code == 0 {
		s.code = http.StatusOK
	}
	s.written = append(s.written, streamLine{at: time.Now(), text: string(text)})
	return len(text), nil
}

func (s *streamRecorder) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeDeadline = deadline
	return nil
}

func (s *streamRecorder) FlushError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("the page closed the stream")
	}
	return nil
}

func (s *streamRecorder) failWrites() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *streamRecorder) stop() {
	s.readAgain()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
}

func (s *streamRecorder) readAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reading != nil && !s.readsAgain {
		close(s.reading)
		s.readsAgain = true
	}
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
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after its request ended")
	}
}
