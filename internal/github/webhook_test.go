//go:build unit

package github_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestWebhook(t *testing.T) {
	const firstPage = "https://api.github.com/app/hook/deliveries?per_page=100"
	const secondPage = "https://api.github.com/app/hook/deliveries?cursor=v1_12077190011&per_page=100"
	nextPage := http.Header{"Link": {`<https://api.github.com/app/hook/deliveries?per_page=100&cursor=v1_12077190011>; rel="next"`}}
	threeDaysBefore := time.Date(2026, 11, 24, 3, 10, 0, 0, time.UTC)

	t.Run("failed deliveries", func(t *testing.T) {
		t.Run("gives each delivery that failed once, from every page, the oldest first, at the time of its oldest failed try", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage).
				answer(secondPage, http.StatusOK, "delivery_tries_page_2.json", nil)

			failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

			require.NoError(t, err)
			require.Equal(t, []failedDelivery{
				{id: "0b989ba4-242f-11e5-81e1-c7b6966d2516", failedAt: time.Date(2026, 11, 27, 2, 50, 2, 0, time.UTC)},
				{id: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", failedAt: time.Date(2026, 11, 27, 3, 1, 7, 0, time.UTC)},
				{id: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", failedAt: time.Date(2026, 11, 27, 3, 5, 12, 0, time.UTC)},
			}, failedDeliveriesOf(failed))
			require.Equal(t, []string{firstPage, secondPage}, gitHub.requests)
		})

		t.Run("reads a try at the time given, and no try older than that time", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage).
				answer(secondPage, http.StatusOK, "delivery_tries_page_2.json", nil)

			failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), time.Date(2026, 11, 27, 3, 1, 7, 0, time.UTC))

			require.NoError(t, err)
			require.Equal(t, []failedDelivery{
				{id: "7a3c9e10-cb39-11f0-9b2f-6e1d0c4a7b55", failedAt: time.Date(2026, 11, 27, 3, 1, 7, 0, time.UTC)},
				{id: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", failedAt: time.Date(2026, 11, 27, 3, 5, 12, 0, time.UTC)},
				{id: "0b989ba4-242f-11e5-81e1-c7b6966d2516", failedAt: time.Date(2026, 11, 27, 3, 10, 41, 0, time.UTC)},
			}, failedDeliveriesOf(failed))
		})

		t.Run("a try older than the time given on a page ends the read, and GitHub gets no request for the next page", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage)

			failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), time.Date(2026, 11, 27, 3, 3, 0, 0, time.UTC))

			require.NoError(t, err)
			require.Equal(t, []failedDelivery{
				{id: "5f1e1a70-cb3a-11f0-8d1b-2b7e4f8e9a10", failedAt: time.Date(2026, 11, 27, 3, 5, 12, 0, time.UTC)},
				{id: "0b989ba4-242f-11e5-81e1-c7b6966d2516", failedAt: time.Date(2026, 11, 27, 3, 10, 41, 0, time.UTC)},
			}, failedDeliveriesOf(failed))
			require.Equal(t, []string{firstPage}, gitHub.requests)
		})

		t.Run("each read carries a token that the private key of the App signed and that names the App, and the App asks for no installation token", func(t *testing.T) {
			app, publicKey := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage).
				answer(secondPage, http.StatusOK, "delivery_tries_page_2.json", nil)

			_, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

			require.NoError(t, err)
			require.Equal(t, []string{firstPage, secondPage}, gitHub.requests)
			var issuers []string
			for _, header := range gitHub.headers {
				signed, found := strings.CutPrefix(header.Get("Authorization"), "Bearer ")
				require.True(t, found)
				issuers = append(issuers, issuerOfSignedToken(t, signed, publicKey))
			}
			require.Equal(t, []string{"1042117", "1042117"}, issuers)
		})

		t.Run("a read that GitHub sends on to another host, or to an address that is not https, carries no token", func(t *testing.T) {
			for _, elsewhere := range []string{"https://codeload.github.com/app/hook/deliveries", "http://api.github.com/app/hook/deliveries"} {
				t.Run(elsewhere, func(t *testing.T) {
					app, _ := appWithPrivateKey(t)
					gitHub := newFakeGitHub(t).
						answer(firstPage, http.StatusFound, "", http.Header{"Location": {elsewhere}}).
						answer(elsewhere, http.StatusOK, "delivery_tries_page_2.json", nil)

					failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

					require.NoError(t, err)
					require.Equal(t, []failedDelivery{{id: "0b989ba4-242f-11e5-81e1-c7b6966d2516", failedAt: time.Date(2026, 11, 27, 2, 50, 2, 0, time.UTC)}}, failedDeliveriesOf(failed))
					require.Equal(t, []string{firstPage, elsewhere}, gitHub.requests)
					require.NotEmpty(t, gitHub.headers[0].Get("Authorization"))
					require.Empty(t, gitHub.headers[1].Get("Authorization"))
				})
			}
		})

		refusals := []struct {
			name    string
			answer  answer
			message string
		}{
			{
				name:    "a refusal of GitHub",
				answer:  answer{status: http.StatusInternalServerError, file: "server_error.json"},
				message: "github.com answered 500: Server Error",
			},
			{
				name:    "a refusal with no message",
				answer:  answer{status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				message: "github.com answered 502: Bad Gateway",
			},
			{
				name:    "a rate limit",
				answer:  answer{status: http.StatusForbidden, file: "rate_limit.json", header: http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}}},
				message: "the App 1042117 used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name:    "a GitHub that the server cannot reach",
				answer:  answer{err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")},
				message: "the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" gives an error that explains it, and no failed delivery", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := newFakeGitHub(t)
				gitHub.answers[firstPage] = refusal.answer

				failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

				require.EqualError(t, err, refusal.message)
				require.Nil(t, failed)
			})
		}

		t.Run("a refusal of GitHub for a later page gives the error, and not the failed deliveries of the pages before it", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage).
				answer(secondPage, http.StatusInternalServerError, "server_error.json", nil)

			failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

			require.EqualError(t, err, "github.com answered 500: Server Error")
			require.Nil(t, failed)
		})

		t.Run("an answer that is not JSON gives the error of its decode, and no failed delivery", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t)
			gitHub.answers[firstPage] = answer{status: http.StatusOK, body: []byte("<html>")}

			failed, err := webhookOf(t, app, gitHub).FailedDeliveries(context.Background(), threeDaysBefore)

			require.ErrorContains(t, err, "invalid character '<'")
			require.Nil(t, failed)
		})
	})

	t.Run("redeliver", func(t *testing.T) {
		t.Run("asks GitHub to send each failed delivery again by the ID of its oldest failed try, with a token that the private key of the App signed", func(t *testing.T) {
			app, publicKey := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(firstPage, http.StatusOK, "delivery_tries_page_1.json", nextPage).
				answer(secondPage, http.StatusOK, "delivery_tries_page_2.json", nil)
			asks := []string{
				"https://api.github.com/app/hook/deliveries/12077101234/attempts",
				"https://api.github.com/app/hook/deliveries/12077190011/attempts",
				"https://api.github.com/app/hook/deliveries/12077208800/attempts",
			}
			for _, ask := range asks {
				gitHub.answers[ask] = answer{status: http.StatusAccepted, body: []byte(`{}`)}
			}
			webhook := webhookOf(t, app, gitHub)
			failed, err := webhook.FailedDeliveries(context.Background(), threeDaysBefore)
			require.NoError(t, err)

			for _, delivery := range failed {
				require.NoError(t, webhook.Redeliver(context.Background(), delivery))
			}

			require.Equal(t, asks, gitHub.requests[2:])
			require.Equal(t, []string{http.MethodPost, http.MethodPost, http.MethodPost}, gitHub.methods[2:])
			signed, found := strings.CutPrefix(gitHub.headers[2].Get("Authorization"), "Bearer ")
			require.True(t, found)
			require.Equal(t, "1042117", issuerOfSignedToken(t, signed, publicKey))
		})

		refusals := []struct {
			name    string
			answer  answer
			message string
			cannot  bool
		}{
			{
				name:    "a try that GitHub no longer keeps",
				answer:  answer{status: http.StatusNotFound, file: "not_found.json"},
				message: "GitHub cannot send the delivery again: github.com answered 404: Not Found",
				cannot:  true,
			},
			{
				name:    "a bad request",
				answer:  answer{status: http.StatusBadRequest, body: []byte(`{"message":"Bad Request","status":"400"}`)},
				message: "GitHub cannot send the delivery again: github.com answered 400: Bad Request",
				cannot:  true,
			},
			{
				name:    "a validation failure, which GitHub also answers when it limits the asks,",
				answer:  answer{status: http.StatusUnprocessableEntity, body: []byte(`{"message":"Validation Failed","status":"422"}`)},
				message: "github.com answered 422: Validation Failed",
			},
			{
				name:    "a refusal of the token of the App",
				answer:  answer{status: http.StatusUnauthorized, file: "bad_credentials.json"},
				message: "github.com answered 401: Bad credentials",
			},
			{
				name:    "a server error of GitHub",
				answer:  answer{status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				message: "github.com answered 502: Bad Gateway",
			},
			{
				name:    "a rate limit",
				answer:  answer{status: http.StatusForbidden, file: "rate_limit.json", header: http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}}},
				message: "the App 1042117 used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name:    "a GitHub that the server cannot reach",
				answer:  answer{err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")},
				message: "the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" gives an error that explains it, and says whether GitHub cannot send that delivery again", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := newFakeGitHub(t).answer(firstPage, http.StatusOK, "delivery_tries_page_2.json", nil)
				gitHub.answers["https://api.github.com/app/hook/deliveries/12077101234/attempts"] = refusal.answer
				webhook := webhookOf(t, app, gitHub)
				failed, err := webhook.FailedDeliveries(context.Background(), threeDaysBefore)
				require.NoError(t, err)
				require.Len(t, failed, 1)

				err = webhook.Redeliver(context.Background(), failed[0])

				require.EqualError(t, err, refusal.message)
				require.Equal(t, refusal.cannot, errors.Is(err, github.ErrCannotRedeliver))
			})
		}
	})
}

func webhookOf(t *testing.T, app github.App, gitHub *fakeGitHub) *github.Webhook {
	webhook, err := app.Webhook(gitHub.httpClient())
	require.NoError(t, err)
	return webhook
}

type failedDelivery struct {
	id       string
	failedAt time.Time
}

func failedDeliveriesOf(failed []github.FailedDelivery) []failedDelivery {
	var shown []failedDelivery
	for _, delivery := range failed {
		shown = append(shown, failedDelivery{id: delivery.ID, failedAt: delivery.FailedAt})
	}
	return shown
}
