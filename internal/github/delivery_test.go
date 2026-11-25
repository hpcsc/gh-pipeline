//go:build unit

package github_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

const webhookSecret = "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0"

const pingPayload = `{"zen":"Keep it logically awesome.","hook_id":509712245,"hook":{"type":"App","id":509712245,"active":true,"events":["deployment_status","pull_request","push","workflow_job","workflow_run"],"app_id":1042117},"app_id":1042117}`

func TestDelivery(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		t.Run("a request whose X-Hub-Signature-256 is the signature of its body with the webhook secret is a delivery with the delivery ID, the event and the payload of the request", func(t *testing.T) {
			request := deliveryRequest("72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload)
			request.Header.Set("X-Hub-Signature-256", "sha256="+signature(sha256.New, webhookSecret, pingPayload))

			delivery, err := github.ReadDelivery(request, webhookSecret)

			require.NoError(t, err)
			require.Equal(t, github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}, delivery)
		})

		refused := []struct {
			name    string
			headers map[string]string
		}{
			{name: "no signature", headers: map[string]string{}},
			{name: "only the SHA-1 signature of its body with the webhook secret", headers: map[string]string{"X-Hub-Signature": "sha1=" + signature(sha1.New, webhookSecret, pingPayload)}},
			{name: "a SHA-1 signature of its body with the webhook secret in X-Hub-Signature-256", headers: map[string]string{"X-Hub-Signature-256": "sha1=" + signature(sha1.New, webhookSecret, pingPayload)}},
			{name: "a SHA-512 signature of its body with the webhook secret in X-Hub-Signature-256", headers: map[string]string{"X-Hub-Signature-256": "sha512=" + signature(sha512.New, webhookSecret, pingPayload)}},
			{name: "the signature of its body with another secret", headers: map[string]string{"X-Hub-Signature-256": "sha256=" + signature(sha256.New, "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", pingPayload)}},
			{name: "the signature of another body with the webhook secret", headers: map[string]string{"X-Hub-Signature-256": "sha256=" + signature(sha256.New, webhookSecret, strings.Replace(pingPayload, "1042117", "1042118", 1))}},
			{name: "the signature of its body without the prefix sha256=", headers: map[string]string{"X-Hub-Signature-256": signature(sha256.New, webhookSecret, pingPayload)}},
			{name: "a signature that is not hexadecimal", headers: map[string]string{"X-Hub-Signature-256": "sha256=" + strings.Repeat("z", 64)}},
		}
		for _, request := range refused {
			t.Run("a request with "+request.name+" is no delivery, with an error that names its delivery ID and says that it has no valid signature", func(t *testing.T) {
				withNoValidSignature := deliveryRequest("72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload)
				for name, value := range request.headers {
					withNoValidSignature.Header.Set(name, value)
				}

				_, err := github.ReadDelivery(withNoValidSignature, webhookSecret)

				require.ErrorIs(t, err, github.ErrNoValidSignature)
				require.ErrorContains(t, err, `the request of the delivery "72d3162e-cc78-11e3-81ab-4c9367dc0958"`)
			})
		}

		t.Run("with no webhook secret, a request with the signature of its body with an empty secret is no delivery, because it has no valid signature", func(t *testing.T) {
			request := deliveryRequest("72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload)
			request.Header.Set("X-Hub-Signature-256", "sha256="+signature(sha256.New, "", pingPayload))

			_, err := github.ReadDelivery(request, "")

			require.ErrorIs(t, err, github.ErrNoValidSignature)
		})

		missing := []struct {
			header  string
			message string
		}{
			{header: "X-GitHub-Delivery", message: "a signed request with no X-GitHub-Delivery is no delivery"},
			{header: "X-GitHub-Event", message: `the signed request of the delivery "72d3162e-cc78-11e3-81ab-4c9367dc0958" has no X-GitHub-Event, so it is no delivery`},
		}
		for _, missing := range missing {
			t.Run("a signed request with no "+missing.header+" is no delivery, with an error that names the header", func(t *testing.T) {
				request := deliveryRequest("72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload)
				request.Header.Set("X-Hub-Signature-256", "sha256="+signature(sha256.New, webhookSecret, pingPayload))
				request.Header.Del(missing.header)

				_, err := github.ReadDelivery(request, webhookSecret)

				require.EqualError(t, err, missing.message)
				require.NotErrorIs(t, err, github.ErrNoValidSignature)
			})
		}

		t.Run("a body that the server cannot read is no delivery, with the error of the read and the delivery ID", func(t *testing.T) {
			request := deliveryRequest("72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload)
			request.Header.Set("X-Hub-Signature-256", "sha256="+signature(sha256.New, webhookSecret, pingPayload))
			request.Body = http.MaxBytesReader(httptest.NewRecorder(), request.Body, 16)

			_, err := github.ReadDelivery(request, webhookSecret)

			var maxBytes *http.MaxBytesError
			require.ErrorAs(t, err, &maxBytes)
			require.ErrorContains(t, err, `the server cannot read the request of the delivery "72d3162e-cc78-11e3-81ab-4c9367dc0958"`)
			require.NotErrorIs(t, err, github.ErrNoValidSignature)
		})
	})
}

func deliveryRequest(id, event, payload string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/webhooks", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-GitHub-Delivery", id)
	request.Header.Set("X-GitHub-Event", event)
	return request
}

func signature(algorithm func() hash.Hash, secret, body string) string {
	mac := hmac.New(algorithm, []byte(secret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}
