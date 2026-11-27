//go:build unit

package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"hash"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

const (
	webhookSecretOfTheApp = "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0"
	pingPayload           = `{"zen":"Keep it logically awesome.","hook_id":509712245,"hook":{"type":"App","id":509712245,"active":true,"events":["deployment_status","pull_request","push","workflow_job","workflow_run"],"app_id":1042117},"app_id":1042117}`
)

func TestReceiver(t *testing.T) {
	t.Run("keep", func(t *testing.T) {
		t.Run("a request with no sign-in whose X-Hub-Signature-256 is the signature of its body with the webhook secret gets 202, and the store keeps it with its delivery ID, its event and its payload", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			payload := `{"action":"created","installation":{"id":52817394,"account":{"login":"octo-org"}}}`

			response := postDelivery(board, "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10", "installation", payload, signedWith(webhookSecretOfTheApp, payload))

			require.Equal(t, http.StatusAccepted, response.Code)
			require.Equal(t, []keptDelivery{{ID: "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10", Event: "installation", Payload: payload}}, keptDeliveries(t, dataFolder))
		})

		t.Run("in the poll mode, a signed delivery gets 202, and the worker works it as with webhooks", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := pollingBoard(t, dataFolder, newFakeGitHub().httpClient(), io.Discard)
			run(t, board)
			payload := recordedPayload(t, "installation_created.json")

			response := postDelivery(board, "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10", "installation", payload, signedWith(webhookSecretOfTheApp, payload))

			require.Equal(t, http.StatusAccepted, response.Code)
			requireRepositories(t, dataFolder, []github.Repository{ledgerOfOctoOrg, paymentsOfOctoOrg})
		})

		t.Run("the time of receipt of a kept delivery is the time when its request came in", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			before := time.Now()

			postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			after := time.Now()
			receivedAt, err := time.Parse(time.RFC3339Nano, receiptTimes(t, dataFolder)[0])
			require.NoError(t, err)
			require.WithinRange(t, receivedAt, before, after)
		})

		t.Run("in the run of the server in which the setup ends, a ping signed with the webhook secret that GitHub gave gets 202, and the store keeps it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			before := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))
			require.Equal(t, http.StatusUnauthorized, before.Code)
			state := stateCookie(t, send(board, setupLink, ""))
			require.Equal(t, http.StatusOK, returnFromGitHub(board, "a1b2c3", state.Value, state).Code)

			response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, http.StatusAccepted, response.Code)
			require.Equal(t, []keptDelivery{{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: pingPayload}}, keptDeliveries(t, dataFolder))
		})

		t.Run("a delivery whose ID the store already holds gets 202, and the store holds it once", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			again := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, http.StatusAccepted, again.Code)
			require.Equal(t, []keptDelivery{{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: pingPayload}}, keptDeliveries(t, dataFolder))
		})

		t.Run("a payload of 25 MB, the most that GitHub sends, gets 202, and the store keeps it", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			payload := `{"zen":"` + strings.Repeat("a", 25<<20-len(`{"zen":""}`)) + `"}`

			response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", payload, signedWith(webhookSecretOfTheApp, payload))

			require.Equal(t, http.StatusAccepted, response.Code)
			require.Equal(t, []keptDelivery{{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: payload}}, keptDeliveries(t, dataFolder))
		})
	})

	t.Run("refuse", func(t *testing.T) {
		withNoValidSignature := []struct {
			name    string
			headers map[string]string
		}{
			{name: "no signature", headers: map[string]string{}},
			{name: "only the SHA-1 signature of its body with the webhook secret", headers: map[string]string{"X-Hub-Signature": "sha1=" + signatureOf(sha1.New, webhookSecretOfTheApp, pingPayload)}},
			{name: "the signature of its body with another secret", headers: signedWith("5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", pingPayload)},
			{name: "the signature of another body with the webhook secret", headers: signedWith(webhookSecretOfTheApp, strings.Replace(pingPayload, "1042117", "1042118", 1))},
		}
		for _, request := range withNoValidSignature {
			t.Run("a request with "+request.name+" gets 401, and the store keeps nothing", func(t *testing.T) {
				dataFolder := t.TempDir()
				board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)

				response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, request.headers)

				require.Equal(t, http.StatusUnauthorized, response.Code)
				require.Empty(t, keptDeliveries(t, dataFolder))
			})
		}

		for name, secret := range map[string]string{"the webhook secret of a credentials file": webhookSecretOfTheApp, "an empty secret": ""} {
			t.Run("before the setup ends, a request signed with "+name+" gets 401 with a message that says that the setup has not ended, and the store keeps nothing", func(t *testing.T) {
				dataFolder := t.TempDir()
				board, err := newBoard(t, config(dataFolder, "https://board.example.com"))
				require.NoError(t, err)

				response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(secret, pingPayload))

				require.Equal(t, http.StatusUnauthorized, response.Code)
				require.Contains(t, response.Body.String(), "The setup of the board has not ended")
				require.Empty(t, keptDeliveries(t, dataFolder))
			})
		}

		t.Run("a payload above 25 MB gets 413, and the store keeps nothing", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)
			payload := `{"zen":"` + strings.Repeat("a", 25<<20+1-len(`{"zen":""}`)) + `"}`

			response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", payload, signedWith(webhookSecretOfTheApp, payload))

			require.Equal(t, http.StatusRequestEntityTooLarge, response.Code)
			require.Empty(t, keptDeliveries(t, dataFolder))
		})

		t.Run("a signed request with no X-GitHub-Delivery gets 400 with a message that names the header, and the store keeps nothing", func(t *testing.T) {
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub(), io.Discard)

			response := postDelivery(board, "", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, http.StatusBadRequest, response.Code)
			require.Contains(t, response.Body.String(), "X-GitHub-Delivery")
			require.Empty(t, keptDeliveries(t, dataFolder))
		})

		t.Run("a store that cannot keep a signed delivery answers 500, so that GitHub records a failed delivery", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), io.Discard)
			require.NoError(t, board.Close())

			response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(webhookSecretOfTheApp, pingPayload))

			require.Equal(t, http.StatusInternalServerError, response.Code)
		})
	})

	t.Run("log", func(t *testing.T) {
		t.Run("names the delivery ID of each refused request, and no log line holds the webhook secret or the payload of a delivery", func(t *testing.T) {
			var log bytes.Buffer
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub(), &log)
			payload := `{"zen":"a payload that no log line holds"}`
			postDelivery(board, "delivery-kept", "ping", payload, signedWith(webhookSecretOfTheApp, payload))
			postDelivery(board, "delivery-with-another-secret", "ping", payload, signedWith("5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", payload))
			postDelivery(board, "delivery-with-no-event", "", payload, signedWith(webhookSecretOfTheApp, payload))
			tooLarge := strings.Repeat(payload, 25<<20/len(payload)+1)
			postDelivery(board, "delivery-above-25-mb", "ping", tooLarge, signedWith(webhookSecretOfTheApp, tooLarge))
			require.NoError(t, board.Close())

			postDelivery(board, "delivery-not-kept", "ping", payload, signedWith(webhookSecretOfTheApp, payload))

			for _, id := range []string{"delivery-with-another-secret", "delivery-with-no-event", "delivery-above-25-mb", "delivery-not-kept"} {
				require.Contains(t, log.String(), id)
			}
			require.NotContains(t, log.String(), webhookSecretOfTheApp)
			require.NotContains(t, log.String(), "a payload that no log line holds")
		})
	})
}

type keptDelivery struct {
	ID      string
	Event   string
	Payload string
}

func keptDeliveries(t *testing.T, dataFolder string) []keptDelivery {
	rows, err := asOperator(t, dataFolder).Query(`SELECT id, event, payload FROM deliveries ORDER BY sequence`)
	require.NoError(t, err)
	var kept []keptDelivery
	for rows.Next() {
		var delivery keptDelivery
		require.NoError(t, rows.Scan(&delivery.ID, &delivery.Event, &delivery.Payload))
		kept = append(kept, delivery)
	}
	require.NoError(t, rows.Err())
	return kept
}

func receiptTimes(t *testing.T, dataFolder string) []string {
	rows, err := asOperator(t, dataFolder).Query(`SELECT received_at FROM deliveries ORDER BY sequence`)
	require.NoError(t, err)
	var times []string
	for rows.Next() {
		var receivedAt string
		require.NoError(t, rows.Scan(&receivedAt))
		times = append(times, receivedAt)
	}
	require.NoError(t, rows.Err())
	return times
}

func asOperator(t *testing.T, dataFolder string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dataFolder, "board.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func postDelivery(board http.Handler, id, event, payload string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/webhooks", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	if id != "" {
		request.Header.Set("X-GitHub-Delivery", id)
	}
	if event != "" {
		request.Header.Set("X-GitHub-Event", event)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func signedWith(secret, payload string) map[string]string {
	return map[string]string{"X-Hub-Signature-256": "sha256=" + signatureOf(sha256.New, secret, payload)}
}

func signatureOf(algorithm func() hash.Hash, secret, payload string) string {
	mac := hmac.New(algorithm, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}
