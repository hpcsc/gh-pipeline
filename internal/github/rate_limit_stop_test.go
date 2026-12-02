//go:build unit

package github_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestRateLimitStop(t *testing.T) {
	t.Run("stop", func(t *testing.T) {
		for _, remaining := range []int{2500, 1200, 0} {
			t.Run(fmt.Sprintf("after an answer with %d calls left of a limit of 5000, each request until the reset gets a refusal of the rate limit with the time of the reset, and GitHub gets no request", remaining), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reset := time.Now().Add(20 * time.Minute)
					gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, remaining, reset))
					client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
					requireAnswered(t, client, "/repos/octo-org/payments")
					time.Sleep(19 * time.Minute)

					_, err := client.Get(atAPI + "/repos/octo-org/payments/commits")

					refusal, refused := errors.AsType[*github.RateLimitRefusal](err)
					require.True(t, refused, err)
					require.Equal(t, time.Unix(reset.Unix(), 0), refusal.Until)
					require.Equal(t, []string{"/repos/octo-org/payments"}, gitHub.requests())
				})
			})
		}

		t.Run("after an answer with calls left above the unused share of the limit, the next request goes to GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 2501, time.Now().Add(20*time.Minute))).
					answer("/repos/octo-org/payments/commits", http.StatusOK, nil)
				client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
				requireAnswered(t, client, "/repos/octo-org/payments")

				requireAnswered(t, client, "/repos/octo-org/payments/commits")

				require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits"}, gitHub.requests())
			})
		})

		t.Run("the unused share is a share of the limit that GitHub gives, so with one fifth of a limit of 15000 the requests stop at 3000 calls left and not at 3001", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reset := time.Now().Add(20 * time.Minute)
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(15000, 3001, reset)).
					answer("/repos/octo-org/payments/commits", http.StatusOK, rateLimitHeader(15000, 3000, reset))
				client := clientThrough(github.NewRateLimitStop(0.2), gitHub)
				requireAnswered(t, client, "/repos/octo-org/payments")
				requireAnswered(t, client, "/repos/octo-org/payments/commits")

				_, err := client.Get(atAPI + "/repos/octo-org/payments/pulls")

				require.True(t, isRefusal(err), err)
				require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits"}, gitHub.requests())
			})
		})
	})

	t.Run("reset", func(t *testing.T) {
		t.Run("at the reset, requests go to GitHub again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reset := time.Now().Add(20 * time.Minute)
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 2500, reset)).
					answer("/repos/octo-org/payments/commits", http.StatusOK, nil)
				client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
				requireAnswered(t, client, "/repos/octo-org/payments")
				time.Sleep(20 * time.Minute)

				requireAnswered(t, client, "/repos/octo-org/payments/commits")

				require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits"}, gitHub.requests())
			})
		})

		t.Run("an answer with calls left above the unused share, of a request that went before the stop, ends the stop before the reset", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4000, time.Now().Add(time.Hour))).
					answer("/repos/octo-org/ledger", http.StatusOK, rateLimitHeader(5000, 2500, time.Now().Add(20*time.Minute))).
					answer("/repos/octo-org/invoices", http.StatusOK, nil).
					hold("/repos/octo-org/payments")
				client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
				held := getLater(client, "/repos/octo-org/payments")
				synctest.Wait()
				requireAnswered(t, client, "/repos/octo-org/ledger")
				gitHub.release("/repos/octo-org/payments")
				require.NoError(t, <-held)

				requireAnswered(t, client, "/repos/octo-org/invoices")

				require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/ledger", "/repos/octo-org/invoices"}, gitHub.requests())
			})
		})
	})

	t.Run("answers", func(t *testing.T) {
		without := func(name string) func() http.Header {
			return func() http.Header {
				header := rateLimitHeader(5000, 0, time.Now().Add(20*time.Minute))
				header.Del(name)
				return header
			}
		}
		incomplete := []struct {
			name   string
			header func() http.Header
		}{
			{name: "no header of the rate limit, as from a GitHub Enterprise Server with no rate limit,", header: func() http.Header { return nil }},
			{name: "no limit", header: without("X-Ratelimit-Limit")},
			{name: "no calls left", header: without("X-Ratelimit-Remaining")},
			{name: "no reset", header: without("X-Ratelimit-Reset")},
		}
		for _, answer := range incomplete {
			t.Run("an answer with "+answer.name+" starts no stop", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newGitHubOfOneToken().
						answer("/repos/octo-org/payments", http.StatusOK, answer.header()).
						answer("/repos/octo-org/payments/commits", http.StatusOK, nil)
					client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
					requireAnswered(t, client, "/repos/octo-org/payments")

					requireAnswered(t, client, "/repos/octo-org/payments/commits")

					require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits"}, gitHub.requests())
				})
			})

			t.Run("an answer with "+answer.name+" of a request that went before the stop does not end the stop", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newGitHubOfOneToken().
						answer("/repos/octo-org/payments", http.StatusOK, answer.header()).
						answer("/repos/octo-org/ledger", http.StatusOK, rateLimitHeader(5000, 2500, time.Now().Add(20*time.Minute))).
						hold("/repos/octo-org/payments")
					client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
					held := getLater(client, "/repos/octo-org/payments")
					synctest.Wait()
					requireAnswered(t, client, "/repos/octo-org/ledger")
					gitHub.release("/repos/octo-org/payments")
					require.NoError(t, <-held)

					_, err := client.Get(atAPI + "/repos/octo-org/invoices")

					require.True(t, isRefusal(err), err)
					require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/ledger"}, gitHub.requests())
				})
			})
		}

		for _, answer := range []struct {
			name   string
			path   string
			status int
		}{
			{name: "an answer of 304", path: "/repos/octo-org/payments/actions/runs", status: http.StatusNotModified},
			{name: "an answer of GET /rate_limit", path: "/rate_limit", status: http.StatusOK},
			{name: "an answer of 403 for a used-up limit", path: "/repos/octo-org/payments/actions/runs", status: http.StatusForbidden},
		} {
			t.Run(answer.name+" with calls left at the unused share stops the next request", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newGitHubOfOneToken().answer(answer.path, answer.status, rateLimitHeader(5000, 2500, time.Now().Add(20*time.Minute)))
					client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
					requireAnsweredWith(t, client, answer.path, answer.status)

					_, err := client.Get(atAPI + "/repos/octo-org/payments")

					require.True(t, isRefusal(err), err)
					require.Equal(t, []string{answer.path}, gitHub.requests())
				})
			})
		}

		t.Run("an answer of 401, which GitHub gives the rate limit of a request with no token, starts no stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusUnauthorized, rateLimitHeader(60, 0, time.Now().Add(time.Hour))).
					answer("/repos/octo-org/payments/commits", http.StatusOK, nil)
				client := clientThrough(github.NewRateLimitStop(0.5), gitHub)
				requireAnsweredWith(t, client, "/repos/octo-org/payments", http.StatusUnauthorized)

				requireAnswered(t, client, "/repos/octo-org/payments/commits")

				require.Equal(t, []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits"}, gitHub.requests())
			})
		})
	})

	t.Run("newest", func(t *testing.T) {
		reset := time.Unix(1764757200, 0)

		t.Run("the stop gives no rate limit before its first answer with the headers of the rate limit", func(t *testing.T) {
			rateLimitStop := github.NewRateLimitStop(0.5)
			requireAnswered(t, clientThrough(rateLimitStop, newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, nil)), "/repos/octo-org/payments")

			_, found := rateLimitStop.Newest()

			require.False(t, found)
		})

		t.Run("the stop gives the limit, the calls left and the reset of its newest answer with the headers of the rate limit", func(t *testing.T) {
			rateLimitStop := github.NewRateLimitStop(0.5)
			gitHub := newGitHubOfOneToken().
				answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset)).
				answer("/repos/octo-org/payments/commits", http.StatusOK, rateLimitHeader(5000, 4980, reset)).
				answer("/repos/octo-org/payments/pulls", http.StatusOK, nil)
			client := clientThrough(rateLimitStop, gitHub)
			for _, path := range []string{"/repos/octo-org/payments", "/repos/octo-org/payments/commits", "/repos/octo-org/payments/pulls"} {
				requireAnswered(t, client, path)
			}

			newest, found := rateLimitStop.Newest()

			require.True(t, found)
			require.Equal(t, github.RateLimit{Limit: 5000, Remaining: 4980, Reset: reset}, newest)
		})

		t.Run("an answer of 401 does not change the rate limit that the stop gives", func(t *testing.T) {
			rateLimitStop := github.NewRateLimitStop(0.5)
			gitHub := newGitHubOfOneToken().
				answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset)).
				answer("/repos/octo-org/payments/commits", http.StatusUnauthorized, rateLimitHeader(60, 0, reset.Add(time.Hour)))
			client := clientThrough(rateLimitStop, gitHub)
			requireAnswered(t, client, "/repos/octo-org/payments")
			requireAnsweredWith(t, client, "/repos/octo-org/payments/commits", http.StatusUnauthorized)

			newest, found := rateLimitStop.Newest()

			require.True(t, found)
			require.Equal(t, github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}, newest)
		})
	})

	t.Run("clients", func(t *testing.T) {
		t.Run("two clients that share one stop of the rate limit stop together, also after they read at the same time", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reset := time.Now().Add(20 * time.Minute)
				rateLimitStop := github.NewRateLimitStop(0.5)
				first := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 3000, reset)).
					answer("/repos/octo-org/ledger", http.StatusOK, rateLimitHeader(5000, 2500, reset))
				second := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 3000, reset))
				clients := []*http.Client{clientThrough(rateLimitStop, first), clientThrough(rateLimitStop, second)}
				var reads sync.WaitGroup
				for n := range 10 {
					reads.Go(func() { requireAnswered(t, clients[n%2], "/repos/octo-org/payments") })
				}
				reads.Wait()
				requireAnswered(t, clients[0], "/repos/octo-org/ledger")

				_, err := clients[1].Get(atAPI + "/repos/octo-org/payments")

				require.True(t, isRefusal(err), err)
				require.Len(t, second.requests(), 5)
			})
		})

		t.Run("a client of the board refused by the stop of the rate limit gives the text of the refusal with no address of the request, which names the unused share and the time of the reset", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				useTimeZone(t, time.FixedZone("AEDT", 11*60*60))
				gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 2500, time.Now().Add(20*time.Minute)))
				rateLimitStop := github.NewRateLimitStop(0.5)
				requireAnswered(t, clientThrough(rateLimitStop, gitHub), "/repos/octo-org/payments")
				client, err := github.NewClient(&http.Client{Transport: rateLimitStop.Transport(gitHub)}, "github.com", "octo-org", "payments")
				require.NoError(t, err)

				_, err = client.DefaultBranch(context.Background())

				require.True(t, isRefusal(err), err)
				require.EqualError(t, err, "the token has no calls left above the 50% of its rate limit that the board leaves to the other users of the token until the reset at 11:20:00 AEDT")
			})
		})
	})

	t.Run("refusal", func(t *testing.T) {
		t.Run("a refusal of GitHub for a used-up limit says that the token used up the limit, and not that the board leaves a share", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusForbidden, rateLimitHeader(5000, 0, time.Now().Add(20*time.Minute)))
				client, err := github.NewClient(&http.Client{Transport: github.NewRateLimitStop(0.5).Transport(gitHub)}, "github.com", "octo-org", "payments")
				require.NoError(t, err)

				_, err = client.DefaultBranch(context.Background())

				require.True(t, isRefusal(err), err)
				require.ErrorContains(t, err, "the token used up a rate limit of GitHub")
			})
		})
	})

	t.Run("transport", func(t *testing.T) {
		t.Run("an error of the transport under the stop reaches the client", func(t *testing.T) {
			client := &http.Client{Transport: github.NewRateLimitStop(0.5).Transport(failedConnection{})}

			_, err := client.Get(atAPI + "/repos/octo-org/payments")

			require.ErrorContains(t, err, "connection refused")
		})

		t.Run("a refused request has its body closed, as a transport must", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rateLimitStop := github.NewRateLimitStop(0.5)
				gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 2500, time.Now().Add(20*time.Minute)))
				requireAnswered(t, clientThrough(rateLimitStop, gitHub), "/repos/octo-org/payments")
				body := &closingBody{Reader: strings.NewReader(`{"event_type":"deploy"}`)}
				request := httptest.NewRequest(http.MethodPost, atAPI+"/repos/octo-org/payments/dispatches", body)

				_, err := rateLimitStop.Transport(gitHub).RoundTrip(request)

				require.True(t, isRefusal(err), err)
				require.True(t, body.closed)
			})
		})

		t.Run("a transport with no base sends its requests through the default transport of Go", func(t *testing.T) {
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, nil)
			useDefaultTransport(t, gitHub)

			requireAnswered(t, &http.Client{Transport: github.NewRateLimitStop(0.5).Transport(nil)}, "/repos/octo-org/payments")

			require.Equal(t, []string{"/repos/octo-org/payments"}, gitHub.requests())
		})
	})
}

const atAPI = "https://api.github.com"

func clientThrough(rateLimitStop *github.RateLimitStop, gitHub http.RoundTripper) *http.Client {
	return &http.Client{Transport: rateLimitStop.Transport(gitHub)}
}

func rateLimitHeader(limit, remaining int, reset time.Time) http.Header {
	return http.Header{
		"X-Ratelimit-Limit":     {strconv.Itoa(limit)},
		"X-Ratelimit-Remaining": {strconv.Itoa(remaining)},
		"X-Ratelimit-Reset":     {strconv.FormatInt(reset.Unix(), 10)},
	}
}

func requireAnswered(t *testing.T, client *http.Client, path string) {
	requireAnsweredWith(t, client, path, http.StatusOK)
}

func requireAnsweredWith(t *testing.T, client *http.Client, path string, status int) {
	response, err := client.Get(atAPI + path)
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, status, response.StatusCode)
}

func getLater(client *http.Client, path string) <-chan error {
	done := make(chan error, 1)
	go func() {
		response, err := client.Get(atAPI + path)
		if err == nil {
			_ = response.Body.Close()
		}
		done <- err
	}()
	return done
}

func isRefusal(err error) bool {
	_, refused := errors.AsType[*github.RateLimitRefusal](err)
	return refused
}

type gitHubOfOneToken struct {
	mu       sync.Mutex
	answers  map[string]tokenAnswer
	held     map[string]chan struct{}
	received []string
}

type tokenAnswer struct {
	status int
	header http.Header
}

func newGitHubOfOneToken() *gitHubOfOneToken {
	return &gitHubOfOneToken{answers: map[string]tokenAnswer{}, held: map[string]chan struct{}{}}
}

func (g *gitHubOfOneToken) answer(path string, status int, header http.Header) *gitHubOfOneToken {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answers[path] = tokenAnswer{status: status, header: header}
	return g
}

func (g *gitHubOfOneToken) hold(path string) *gitHubOfOneToken {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held[path] = make(chan struct{})
	return g
}

func (g *gitHubOfOneToken) release(path string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.held[path])
}

func (g *gitHubOfOneToken) requests() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.received...)
}

func (g *gitHubOfOneToken) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	g.received = append(g.received, r.URL.Path)
	found, answered := g.answers[r.URL.Path]
	held := g.held[r.URL.Path]
	g.mu.Unlock()
	if held != nil {
		<-held
	}
	if !answered {
		found.status = http.StatusNotFound
	}

	recorder := httptest.NewRecorder()
	for name, values := range found.header {
		recorder.Header()[name] = values
	}
	recorder.WriteHeader(found.status)
	response := recorder.Result()
	response.Request = r
	return response, nil
}

type closingBody struct {
	io.Reader
	closed bool
}

func (b *closingBody) Close() error {
	b.closed = true
	return nil
}
