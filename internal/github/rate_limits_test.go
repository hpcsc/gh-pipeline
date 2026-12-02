//go:build unit

package github_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestRateLimits(t *testing.T) {
	reset := time.Unix(1764757200, 0)

	t.Run("record", func(t *testing.T) {
		t.Run("an answer with the headers of the rate limit gives the installation of its transport its limit, its calls left and its reset", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset))

			requireAnswered(t, &http.Client{Transport: rateLimits.Transport(52817394, gitHub)}, "/repos/octo-org/payments")

			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
			}, newestOf(rateLimits))
		})

		t.Run("a newer answer replaces the rate limit of the installation, also with more calls left after a reset", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			nextReset := reset.Add(time.Hour)
			gitHub := newGitHubOfOneToken().
				answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 12, reset)).
				answer("/repos/octo-org/payments/commits", http.StatusOK, rateLimitHeader(5000, 4999, nextReset))
			client := &http.Client{Transport: rateLimits.Transport(52817394, gitHub)}
			requireAnswered(t, client, "/repos/octo-org/payments")

			requireAnswered(t, client, "/repos/octo-org/payments/commits")

			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4999, Reset: nextReset}},
			}, newestOf(rateLimits))
		})

		t.Run("an installation whose transport got no answer has no rate limit, beside one whose transport got an answer", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset))
			_ = rateLimits.Transport(61029384, gitHub)

			requireAnswered(t, &http.Client{Transport: rateLimits.Transport(52817394, gitHub)}, "/repos/octo-org/payments")

			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
			}, newestOf(rateLimits))
		})
	})

	t.Run("answers", func(t *testing.T) {
		without := func(name string) http.Header {
			header := rateLimitHeader(5000, 0, reset.Add(time.Hour))
			header.Del(name)
			return header
		}
		notANumber := rateLimitHeader(5000, 0, reset.Add(time.Hour))
		notANumber.Set("X-Ratelimit-Remaining", "many")
		for _, answer := range []struct {
			name   string
			method string
			path   string
			status int
			header http.Header
		}{
			{name: "an answer of 401, which GitHub gives the rate limit of a request with no token,", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusUnauthorized, header: rateLimitHeader(60, 0, reset.Add(time.Hour))},
			{name: "the answer to the request for an installation token, which the App signs itself,", method: http.MethodPost, path: "/app/installations/52817394/access_tokens", status: http.StatusCreated, header: rateLimitHeader(5000, 4999, reset.Add(time.Hour))},
			{name: "an answer with no header of the rate limit, as from a GitHub Enterprise Server with no rate limit,", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusOK, header: nil},
			{name: "an answer with no limit", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusOK, header: without("X-Ratelimit-Limit")},
			{name: "an answer with no calls left", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusOK, header: without("X-Ratelimit-Remaining")},
			{name: "an answer with no reset", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusOK, header: without("X-Ratelimit-Reset")},
			{name: "an answer with calls left that are not a number", method: http.MethodGet, path: "/repos/octo-org/payments/commits", status: http.StatusOK, header: notANumber},
		} {
			t.Run(answer.name+" keeps the rate limit of the answer before it", func(t *testing.T) {
				rateLimits := github.NewRateLimits()
				gitHub := newGitHubOfOneToken().
					answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset)).
					answer(answer.path, answer.status, answer.header)
				transport := rateLimits.Transport(52817394, gitHub)
				requireAnswered(t, &http.Client{Transport: transport}, "/repos/octo-org/payments")
				request, err := http.NewRequest(answer.method, atAPI+answer.path, nil)
				require.NoError(t, err)

				response, err := transport.RoundTrip(request)

				require.NoError(t, err)
				_ = response.Body.Close()
				require.Equal(t, []installationRateLimit{
					{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
				}, newestOf(rateLimits))
			})
		}

		t.Run("a request with no answer keeps the rate limit of the answer before it", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset))
			requireAnswered(t, &http.Client{Transport: rateLimits.Transport(52817394, gitHub)}, "/repos/octo-org/payments")

			_, err := (&http.Client{Transport: rateLimits.Transport(52817394, failedConnection{})}).Get(atAPI + "/repos/octo-org/payments/commits")

			require.ErrorContains(t, err, "connection refused")
			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
			}, newestOf(rateLimits))
		})
	})

	t.Run("order", func(t *testing.T) {
		t.Run("the record gives each installation with its own rate limit in the order of the installation IDs", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			for _, answered := range []struct {
				installationID int64
				remaining      int
			}{{52817394, 4990}, {70000301, 3000}, {61029384, 120}} {
				gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, answered.remaining, reset))
				requireAnswered(t, &http.Client{Transport: rateLimits.Transport(answered.installationID, gitHub)}, "/repos/octo-org/payments")
			}

			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
				{installationID: 61029384, rateLimit: github.RateLimit{Limit: 5000, Remaining: 120, Reset: reset}},
				{installationID: 70000301, rateLimit: github.RateLimit{Limit: 5000, Remaining: 3000, Reset: reset}},
			}, newestOf(rateLimits))
		})

		t.Run("a range over the record that stops at the first installation gets no other", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			for _, installationID := range []int64{52817394, 61029384} {
				gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset))
				requireAnswered(t, &http.Client{Transport: rateLimits.Transport(installationID, gitHub)}, "/repos/octo-org/payments")
			}

			var ranged []int64
			for installationID := range rateLimits.Newest() {
				ranged = append(ranged, installationID)
				break
			}

			require.Equal(t, []int64{52817394}, ranged)
		})
	})

	t.Run("transport", func(t *testing.T) {
		t.Run("GitHub gets the request with its method, its header and its body", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(atAPI+"/repos/octo-org/payments/dispatches", http.StatusNoContent, "", nil)
			request, err := http.NewRequest(http.MethodPost, atAPI+"/repos/octo-org/payments/dispatches", strings.NewReader("event_type=deploy"))
			require.NoError(t, err)
			request.Header.Set("Authorization", "Bearer ghs_payments")

			response, err := github.NewRateLimits().Transport(52817394, gitHub).RoundTrip(request)

			require.NoError(t, err)
			_ = response.Body.Close()
			require.Equal(t, []string{http.MethodPost}, gitHub.methods)
			require.Equal(t, "Bearer ghs_payments", gitHub.headers[0].Get("Authorization"))
			require.Equal(t, []url.Values{{"event_type": {"deploy"}}}, gitHub.forms)
		})

		t.Run("the client gets the answer of GitHub with its status, its header and its whole body", func(t *testing.T) {
			header := rateLimitHeader(5000, 4990, reset)
			header.Set("Etag", `"a1b2"`)
			gitHub := newFakeGitHub(t).answerJSON(atAPI+"/repos/octo-org/payments", map[string]string{"name": "payments"}, header)
			client := &http.Client{Transport: github.NewRateLimits().Transport(52817394, gitHub)}

			response, err := client.Get(atAPI + "/repos/octo-org/payments")

			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, response.StatusCode)
			require.Equal(t, `"a1b2"`, response.Header.Get("Etag"))
			require.Equal(t, "4990", response.Header.Get("X-Ratelimit-Remaining"))
			require.JSONEq(t, `{"name":"payments"}`, string(body))
		})

		t.Run("a transport with no base sends its requests through the default transport of Go", func(t *testing.T) {
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, nil)
			useDefaultTransport(t, gitHub)

			requireAnswered(t, &http.Client{Transport: github.NewRateLimits().Transport(52817394, nil)}, "/repos/octo-org/payments")

			require.Equal(t, []string{"/repos/octo-org/payments"}, gitHub.requests())
		})
	})

	t.Run("clients", func(t *testing.T) {
		t.Run("answers through the transports of two installations at the same time each reach the record of their installation", func(t *testing.T) {
			rateLimits := github.NewRateLimits()
			gitHub := newGitHubOfOneToken().answer("/repos/octo-org/payments", http.StatusOK, rateLimitHeader(5000, 4990, reset))
			clients := []*http.Client{
				{Transport: rateLimits.Transport(52817394, gitHub)},
				{Transport: rateLimits.Transport(61029384, gitHub)},
			}
			var reads sync.WaitGroup
			for n := range 10 {
				reads.Go(func() {
					requireAnswered(t, clients[n%2], "/repos/octo-org/payments")
					_ = newestOf(rateLimits)
				})
			}

			reads.Wait()

			require.Equal(t, []installationRateLimit{
				{installationID: 52817394, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
				{installationID: 61029384, rateLimit: github.RateLimit{Limit: 5000, Remaining: 4990, Reset: reset}},
			}, newestOf(rateLimits))
		})
	})
}

type installationRateLimit struct {
	installationID int64
	rateLimit      github.RateLimit
}

func newestOf(rateLimits *github.RateLimits) []installationRateLimit {
	var newest []installationRateLimit
	for installationID, rateLimit := range rateLimits.Newest() {
		newest = append(newest, installationRateLimit{installationID: installationID, rateLimit: rateLimit})
	}
	return newest
}
