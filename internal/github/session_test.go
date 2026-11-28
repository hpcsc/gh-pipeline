//go:build unit

package github_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestSession(t *testing.T) {
	const (
		paymentsAPI = "https://api.github.com/repos/octo-org/payments"
		ledgerAPI   = "https://api.github.com/repos/octo-org/ledger"
		invoicesAPI = "https://api.github.com/repos/octo-org/invoices"
	)

	t.Run("token", func(t *testing.T) {
		t.Run("a read of a repository on github.com goes to api.github.com with the token that gh gives for github.com", func(t *testing.T) {
			gh := newGHOfTokens("gho_first")
			gitHub := newGitHubOfSession()
			session := github.NewSession("github.com", gh.read, func() {})

			requireReadOf(t, session, gitHub, "payments")

			require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_first"}}, gitHub.requests())
			require.Equal(t, []string{"github.com"}, gh.hosts())
		})

		t.Run("a read of a repository on a GitHub Enterprise Server goes to the API at the host of the server with the token that gh gives for that host", func(t *testing.T) {
			gh := newGHOfTokens("ghp_enterprise")
			gitHub := newGitHubOfSession()
			session := github.NewSession("ghes.example.com", gh.read, func() {})

			requireReadOf(t, session, gitHub, "payments")

			require.Equal(t, []sentRequest{{url: "https://ghes.example.com/api/v3/repos/octo-org/payments", authorization: "Bearer ghp_enterprise"}}, gitHub.requests())
			require.Equal(t, []string{"ghes.example.com"}, gh.hosts())
		})

		for _, redirect := range []struct {
			host     string
			api      string
			location string
		}{
			{host: "github.com", api: paymentsAPI, location: "https://codeload.github.com/octo-org/payments"},
			{host: "github.com", api: paymentsAPI, location: "https://github.com/octo-org/payments"},
			{host: "github.com", api: paymentsAPI, location: "http://api.github.com/repos/octo-org/payments"},
			{host: "ghes.example.com", api: "https://ghes.example.com/api/v3/repos/octo-org/payments", location: "https://api.github.com/repos/octo-org/payments"},
			{host: "ghes.example.com", api: "https://ghes.example.com/api/v3/repos/octo-org/payments", location: "http://ghes.example.com/api/v3/repos/octo-org/payments"},
		} {
			t.Run("a read on "+redirect.host+" that GitHub sends on to "+redirect.location+" carries no token there", func(t *testing.T) {
				gitHub := newGitHubOfSession().redirect(redirect.api, redirect.location)
				session := github.NewSession(redirect.host, newGHOfTokens("gho_first").read, func() {})

				requireReadOf(t, session, gitHub, "payments")

				require.Equal(t, []sentRequest{
					{url: redirect.api, authorization: "Bearer gho_first"},
					{url: redirect.location, authorization: ""},
				}, gitHub.requests())
			})
		}

		t.Run("an HTTP client with no transport of its own sends the reads through the default transport of Go, with the token", func(t *testing.T) {
			gitHub := newGitHubOfSession()
			useDefaultTransport(t, gitHub)
			session := github.NewSession("github.com", newGHOfTokens("gho_first").read, func() {})
			client, err := session.Client(&http.Client{}, "octo-org", "payments")
			require.NoError(t, err)

			_, err = client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_first"}}, gitHub.requests())
		})
	})

	t.Run("read", func(t *testing.T) {
		t.Run("the session reads no token when it is made or when it makes a client, and reads it before its first request", func(t *testing.T) {
			gh := newGHOfTokens("gho_first")
			gitHub := newGitHubOfSession()
			session := github.NewSession("github.com", gh.read, func() {})
			client, err := session.Client(&http.Client{Transport: gitHub}, "octo-org", "payments")
			require.NoError(t, err)
			require.Empty(t, gh.hosts())

			_, err = client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, []string{"github.com"}, gh.hosts())
		})

		t.Run("requests within 15 seconds of the last read carry the token of that read, and the first request 15 seconds after it reads the token again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gh := newGHOfTokens("gho_first", "gho_second")
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", gh.read, func() {})
				requireReadOf(t, session, gitHub, "payments")
				time.Sleep(14 * time.Second)
				requireReadOf(t, session, gitHub, "ledger")
				time.Sleep(time.Second)

				requireReadOf(t, session, gitHub, "invoices")

				require.Equal(t, []sentRequest{
					{url: paymentsAPI, authorization: "Bearer gho_first"},
					{url: ledgerAPI, authorization: "Bearer gho_first"},
					{url: invoicesAPI, authorization: "Bearer gho_second"},
				}, gitHub.requests())
				require.Len(t, gh.hosts(), 2)
			})
		})

		t.Run("after an answer of 401, the next request reads the token again within 15 seconds, and the requests after it carry the token of that read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gh := newGHOfTokens("gho_first", "gho_second", "gho_third")
				gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized)
				session := github.NewSession("github.com", gh.read, func() {})
				require.ErrorIs(t, readOf(session, gitHub, "payments"), github.ErrTokenRefused)
				time.Sleep(time.Second)

				requireReadOf(t, session, gitHub, "ledger")
				requireReadOf(t, session, gitHub, "invoices")

				require.Equal(t, []sentRequest{
					{url: paymentsAPI, authorization: "Bearer gho_first"},
					{url: ledgerAPI, authorization: "Bearer gho_second"},
					{url: invoicesAPI, authorization: "Bearer gho_second"},
				}, gitHub.requests())
			})
		})

		for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
			t.Run("an answer of "+http.StatusText(status)+" does not make the next request read the token again", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gh := newGHOfTokens("gho_first", "gho_second")
					gitHub := newGitHubOfSession().answer(paymentsAPI, status)
					session := github.NewSession("github.com", gh.read, func() {})
					require.Error(t, readOf(session, gitHub, "payments"))
					time.Sleep(time.Second)

					requireReadOf(t, session, gitHub, "ledger")

					require.Equal(t, []sentRequest{
						{url: paymentsAPI, authorization: "Bearer gho_first"},
						{url: ledgerAPI, authorization: "Bearer gho_first"},
					}, gitHub.requests())
				})
			})
		}

		t.Run("requests from more than one goroutine before the first read wait for one read of the token, and each carries it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var reads atomic.Int32
				readDone := make(chan struct{})
				readToken := func(context.Context, string) string {
					reads.Add(1)
					<-readDone
					return "gho_first"
				}
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", readToken, func() {})
				answered := make(chan error, 2)
				for _, name := range []string{"payments", "ledger"} {
					go func() { answered <- readOf(session, gitHub, name) }()
				}
				synctest.Wait()
				require.Equal(t, int32(1), reads.Load())

				close(readDone)

				require.NoError(t, <-answered)
				require.NoError(t, <-answered)
				require.Equal(t, int32(1), reads.Load())
				require.ElementsMatch(t, []sentRequest{
					{url: paymentsAPI, authorization: "Bearer gho_first"},
					{url: ledgerAPI, authorization: "Bearer gho_first"},
				}, gitHub.requests())
			})
		})

		t.Run("a request that waits for the read of another request stops at the end of its own context, and reads no token", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var reads atomic.Int32
				readDone := make(chan struct{})
				readToken := func(context.Context, string) string {
					reads.Add(1)
					<-readDone
					return "gho_first"
				}
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", readToken, func() {})
				first := make(chan error, 1)
				go func() { first <- readOf(session, gitHub, "payments") }()
				synctest.Wait()
				client, err := session.Client(&http.Client{Transport: gitHub}, "octo-org", "ledger")
				require.NoError(t, err)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()

				_, err = client.Repository(ctx)

				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.Equal(t, int32(1), reads.Load())
				close(readDone)
				require.NoError(t, <-first)
				require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_first"}}, gitHub.requests())
			})
		})

		t.Run("a read of the token that the end of its request stops counts as no read: the session has no token problem, and the next request reads the token again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var reads atomic.Int32
				readToken := func(ctx context.Context, _ string) string {
					if reads.Add(1) == 1 {
						<-ctx.Done()
						return ""
					}
					return "gho_first"
				}
				var changes atomic.Int32
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", readToken, func() { changes.Add(1) })
				client, err := session.Client(&http.Client{Transport: gitHub}, "octo-org", "payments")
				require.NoError(t, err)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, err = client.Repository(ctx)
				require.ErrorIs(t, err, context.DeadlineExceeded)
				_, found := session.TokenProblem()
				require.False(t, found)

				_, err = client.Repository(context.Background())

				require.NoError(t, err)
				require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_first"}}, gitHub.requests())
				require.Equal(t, int32(0), changes.Load())
			})
		})
	})

	t.Run("no token", func(t *testing.T) {
		t.Run("with no token from gh, the session sends no request, and each request gets an error with no address of the request that says that gh holds no token for the host and names gh auth login", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfSession()
				session := github.NewSession("ghes.example.com", newGHOfTokens("").read, func() {})
				require.Error(t, readOf(session, gitHub, "payments"))

				err := readOf(session, gitHub, "ledger")

				require.EqualError(t, err, "gh holds no token for ghes.example.com: run gh auth login --hostname ghes.example.com")
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("after gh gives no token, as after gh auth logout, no request carries the token of the read before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", newGHOfTokens("gho_first", "").read, func() {})
				requireReadOf(t, session, gitHub, "payments")
				time.Sleep(15 * time.Second)
				require.ErrorContains(t, readOf(session, gitHub, "ledger"), "gh holds no token for github.com")
				time.Sleep(time.Second)

				err := readOf(session, gitHub, "invoices")

				require.ErrorContains(t, err, "gh holds no token for github.com")
				require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_first"}}, gitHub.requests())
			})
		})

		t.Run("with no token from gh, the session reads the token again only 15 seconds after the last read, and a token then reaches GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gh := newGHOfTokens("", "gho_new")
				gitHub := newGitHubOfSession()
				session := github.NewSession("github.com", gh.read, func() {})
				require.Error(t, readOf(session, gitHub, "payments"))
				time.Sleep(14 * time.Second)
				require.Error(t, readOf(session, gitHub, "payments"))
				time.Sleep(time.Second)

				requireReadOf(t, session, gitHub, "payments")

				require.Equal(t, []sentRequest{{url: paymentsAPI, authorization: "Bearer gho_new"}}, gitHub.requests())
				require.Len(t, gh.hosts(), 2)
			})
		})
	})

	t.Run("token problem", func(t *testing.T) {
		t.Run("after an answer of 401 the session has a token problem, with a reason that GitHub refuses the token that gh holds for the host and that names gh auth login, and it calls the function of a change once", func(t *testing.T) {
			var changes atomic.Int32
			gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized)
			session := github.NewSession("github.com", newGHOfTokens("gho_first").read, func() { changes.Add(1) })
			require.ErrorIs(t, readOf(session, gitHub, "payments"), github.ErrTokenRefused)

			reason, found := session.TokenProblem()

			require.True(t, found)
			require.Contains(t, reason, "GitHub refuses the token that gh holds for github.com")
			require.Contains(t, reason, "gh auth login --hostname github.com, and the board continues with no restart.")
			require.Equal(t, int32(1), changes.Load())
		})

		for _, host := range []struct{ name, api, variables string }{
			{name: "github.com", api: paymentsAPI, variables: "GH_TOKEN or GITHUB_TOKEN"},
			{name: "ghes.example.com", api: "https://ghes.example.com/api/v3/repos/octo-org/payments", variables: "GH_ENTERPRISE_TOKEN or GITHUB_ENTERPRISE_TOKEN"},
		} {
			t.Run("the reason of a 401 on "+host.name+" says that a token of "+host.variables+" needs a new value and a new start, because gh auth login does not change a variable", func(t *testing.T) {
				gitHub := newGitHubOfSession().answer(host.api, http.StatusUnauthorized)
				session := github.NewSession(host.name, newGHOfTokens("gho_first").read, func() {})
				require.ErrorIs(t, readOf(session, gitHub, "payments"), github.ErrTokenRefused)

				reason, _ := session.TokenProblem()

				require.Contains(t, reason, "For a token of "+host.variables+", start the board again with a new value.")
			})
		}

		for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusNotFound} {
			t.Run("the first answer of "+http.StatusText(status)+" after a 401 ends the token problem, and calls the function of a change once more", func(t *testing.T) {
				var changes atomic.Int32
				gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized, status)
				session := github.NewSession("github.com", newGHOfTokens("gho_first", "gho_second").read, func() { changes.Add(1) })
				require.Error(t, readOf(session, gitHub, "payments"))

				_ = readOf(session, gitHub, "payments")

				reason, found := session.TokenProblem()
				require.False(t, found)
				require.Empty(t, reason)
				require.Equal(t, int32(2), changes.Load())
			})
		}

		t.Run("a second 401 during a token problem, and an answer that is not 401 with no token problem, call the function of a change no more", func(t *testing.T) {
			var changes atomic.Int32
			gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusOK, http.StatusOK, http.StatusUnauthorized, http.StatusUnauthorized)
			session := github.NewSession("github.com", newGHOfTokens("gho_first").read, func() { changes.Add(1) })
			for range 4 {
				_ = readOf(session, gitHub, "payments")
			}

			_, found := session.TokenProblem()

			require.True(t, found)
			require.Equal(t, int32(1), changes.Load())
		})

		t.Run("with no token from gh the session has a token problem, with a reason that gh holds no token for the host and that names gh auth login, and it calls the function of a change once", func(t *testing.T) {
			var changes atomic.Int32
			gitHub := newGitHubOfSession()
			session := github.NewSession("ghes.example.com", newGHOfTokens("").read, func() { changes.Add(1) })
			require.Error(t, readOf(session, gitHub, "payments"))
			require.Error(t, readOf(session, gitHub, "payments"))

			reason, found := session.TokenProblem()

			require.True(t, found)
			require.Contains(t, reason, "gh holds no token for ghes.example.com")
			require.Contains(t, reason, "gh auth login --hostname ghes.example.com, and the board continues with no restart.")
			require.Equal(t, int32(1), changes.Load())
		})

		t.Run("a 401 for a token that gh gives after it held none changes the reason of the token problem, and calls the function of a change again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes atomic.Int32
				gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized)
				session := github.NewSession("github.com", newGHOfTokens("", "gho_old").read, func() { changes.Add(1) })
				require.Error(t, readOf(session, gitHub, "payments"))
				time.Sleep(15 * time.Second)

				require.ErrorIs(t, readOf(session, gitHub, "payments"), github.ErrTokenRefused)

				reason, found := session.TokenProblem()
				require.True(t, found)
				require.Contains(t, reason, "GitHub refuses the token that gh holds for github.com")
				require.Equal(t, int32(2), changes.Load())
			})
		})

		t.Run("an answer of 401 to a request whose token the session read again before the answer leaves the session with no token problem, and reads no token again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes atomic.Int32
				gh := newGHOfTokens("gho_first", "gho_second")
				gitHub := newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized).hold(paymentsAPI)
				session := github.NewSession("github.com", gh.read, func() { changes.Add(1) })
				held := make(chan error, 1)
				go func() { held <- readOf(session, gitHub, "payments") }()
				synctest.Wait()
				time.Sleep(15 * time.Second)
				requireReadOf(t, session, gitHub, "ledger")
				gitHub.release(paymentsAPI)
				require.ErrorIs(t, <-held, github.ErrTokenRefused)

				requireReadOf(t, session, gitHub, "invoices")

				_, found := session.TokenProblem()
				require.False(t, found)
				require.Equal(t, int32(0), changes.Load())
				require.Equal(t, []sentRequest{
					{url: paymentsAPI, authorization: "Bearer gho_first"},
					{url: ledgerAPI, authorization: "Bearer gho_second"},
					{url: invoicesAPI, authorization: "Bearer gho_second"},
				}, gitHub.requests())
			})
		})
	})

	t.Run("errors", func(t *testing.T) {
		const token = "gho_16C7e42F292c6912E7710c838347Ae178B4a"
		for _, failure := range []struct {
			name      string
			transport http.RoundTripper
		}{
			{name: "an answer of 401", transport: newGitHubOfSession().answer(paymentsAPI, http.StatusUnauthorized)},
			{name: "an answer of 403", transport: newGitHubOfSession().answer(paymentsAPI, http.StatusForbidden)},
			{name: "a failed connection", transport: failedConnection{}},
		} {
			t.Run("the error of "+failure.name+" does not hold the token", func(t *testing.T) {
				session := github.NewSession("github.com", newGHOfTokens(token).read, func() {})
				client, err := session.Client(&http.Client{Transport: failure.transport}, "octo-org", "payments")
				require.NoError(t, err)

				_, err = client.Repository(context.Background())

				require.Error(t, err)
				require.NotContains(t, err.Error(), token)
			})
		}
	})
}

func readOf(session *github.Session, gitHub http.RoundTripper, name string) error {
	client, err := session.Client(&http.Client{Transport: gitHub}, "octo-org", name)
	if err != nil {
		return err
	}
	_, err = client.Repository(context.Background())
	return err
}

func requireReadOf(t *testing.T, session *github.Session, gitHub http.RoundTripper, name string) {
	require.NoError(t, readOf(session, gitHub, name))
}

type ghOfTokens struct {
	mu        sync.Mutex
	tokens    []string
	readHosts []string
}

func newGHOfTokens(tokens ...string) *ghOfTokens {
	return &ghOfTokens{tokens: tokens}
}

func (g *ghOfTokens) read(_ context.Context, host string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.readHosts = append(g.readHosts, host)
	token := g.tokens[0]
	if len(g.tokens) > 1 {
		g.tokens = g.tokens[1:]
	}
	return token
}

func (g *ghOfTokens) hosts() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.readHosts...)
}

type sentRequest struct {
	url           string
	authorization string
}

type gitHubOfSession struct {
	mu        sync.Mutex
	statuses  map[string][]int
	locations map[string]string
	held      map[string]chan struct{}
	sent      []sentRequest
}

func newGitHubOfSession() *gitHubOfSession {
	return &gitHubOfSession{statuses: map[string][]int{}, locations: map[string]string{}, held: map[string]chan struct{}{}}
}

func (g *gitHubOfSession) answer(url string, statuses ...int) *gitHubOfSession {
	g.statuses[url] = statuses
	return g
}

func (g *gitHubOfSession) redirect(url, location string) *gitHubOfSession {
	g.locations[url] = location
	return g
}

func (g *gitHubOfSession) hold(url string) *gitHubOfSession {
	g.held[url] = make(chan struct{})
	return g
}

func (g *gitHubOfSession) release(url string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.held[url])
}

func (g *gitHubOfSession) requests() []sentRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]sentRequest(nil), g.sent...)
}

func (g *gitHubOfSession) RoundTrip(r *http.Request) (*http.Response, error) {
	url := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
	g.mu.Lock()
	g.sent = append(g.sent, sentRequest{url: url, authorization: r.Header.Get("Authorization")})
	if err := r.Context().Err(); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	status := http.StatusOK
	if statuses := g.statuses[url]; len(statuses) > 0 {
		status = statuses[0]
		if len(statuses) > 1 {
			g.statuses[url] = statuses[1:]
		}
	}
	location, redirected := g.locations[url]
	held := g.held[url]
	g.mu.Unlock()
	if held != nil {
		<-held
	}

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	body := `{"id": 2020202, "name": "payments", "owner": {"login": "octo-org"}}`
	if redirected {
		recorder.Header().Set("Location", location)
		status = http.StatusFound
	}
	if status != http.StatusOK {
		body = `{"message": "` + strings.ToLower(http.StatusText(status)) + `"}`
	}
	recorder.WriteHeader(status)
	_, _ = recorder.Body.WriteString(body)
	response := recorder.Result()
	response.Request = r
	return response, nil
}
