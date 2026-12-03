//go:build unit

package github_test

import (
	"net/url"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestManifest(t *testing.T) {
	t.Run("new", func(t *testing.T) {
		t.Run("asks for a private App that reads actions, checks, contents, deployments, pull requests and metadata, and writes nothing, with the webhooks of the board and its returns under the public address", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com"})

			_, encoded, err := manifest.Form("", "7QK2MZ")

			require.NoError(t, err)
			require.JSONEq(t, `{
				"name": "gh-pipeline board.example.com",
				"url": "https://board.example.com",
				"hook_attributes": {"url": "https://board.example.com/webhooks", "active": true},
				"redirect_url": "https://board.example.com/setup/done",
				"callback_urls": ["https://board.example.com/signin/done"],
				"setup_url": "https://board.example.com/",
				"public": false,
				"default_permissions": {
					"actions": "read",
					"checks": "read",
					"contents": "read",
					"deployments": "read",
					"pull_requests": "read",
					"metadata": "read"
				},
				"default_events": ["workflow_run", "workflow_job", "push", "deployment_status", "pull_request"]
			}`, encoded)
		})

		t.Run("with the webhook turned off keeps the hook URL, asks for no event, and keeps the name, the permissions and the returns", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com"}).WithWebhookTurnedOff()

			_, encoded, err := manifest.Form("", "7QK2MZ")

			require.NoError(t, err)
			require.JSONEq(t, `{
				"name": "gh-pipeline board.example.com",
				"url": "https://board.example.com",
				"hook_attributes": {"url": "https://board.example.com/webhooks", "active": false},
				"redirect_url": "https://board.example.com/setup/done",
				"callback_urls": ["https://board.example.com/signin/done"],
				"setup_url": "https://board.example.com/",
				"public": false,
				"default_permissions": {
					"actions": "read",
					"checks": "read",
					"contents": "read",
					"deployments": "read",
					"pull_requests": "read",
					"metadata": "read"
				}
			}`, encoded)
		})

		t.Run("a public address with a port keeps the port in every address, and the name has the host without the port", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com:8443"})

			require.Equal(t, "gh-pipeline board.example.com", manifest.Name)
			require.Equal(t, []string{
				"https://board.example.com:8443",
				"https://board.example.com:8443/webhooks",
				"https://board.example.com:8443/setup/done",
				"https://board.example.com:8443/signin/done",
				"https://board.example.com:8443/",
			}, []string{manifest.URL, manifest.HookAttributes.URL, manifest.RedirectURL, manifest.CallbackURLs[0], manifest.SetupURL})
		})

		t.Run("the name of a long host is cut to the 34 characters that GitHub allows", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "pipelines.payments-team.example.com"})

			require.Equal(t, "gh-pipeline pipelines.payments-tea", manifest.Name)
		})

		t.Run("a letter outside ASCII counts as one of the 34 characters of the name", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "zahlungsübersichtsseite.example"})

			require.Equal(t, "gh-pipeline zahlungsübersichtsseit", manifest.Name)
		})
	})

	t.Run("form", func(t *testing.T) {
		t.Run("with no organization is the form that creates an App for the account of the person who sends it, with the state", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com"})

			address, _, err := manifest.Form("", "7QK2MZ")

			require.NoError(t, err)
			require.Equal(t, "https://github.com/settings/apps/new?state=7QK2MZ", address)
		})

		t.Run("with an organization is the form that creates an App for that organization, with the state", func(t *testing.T) {
			manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com"})

			address, _, err := manifest.Form("octo-org", "7QK2MZ")

			require.NoError(t, err)
			require.Equal(t, "https://github.com/organizations/octo-org/settings/apps/new?state=7QK2MZ", address)
		})

		refused := []string{"octo org", "octo-org/../settings", "octo_org", "octo-org?state=1", "octö-org"}
		for _, organization := range refused {
			t.Run("an organization "+organization+" with a character that GitHub does not allow in an account name is refused with a message that names it", func(t *testing.T) {
				manifest := github.NewManifest(&url.URL{Scheme: "https", Host: "board.example.com"})

				address, encoded, err := manifest.Form(organization, "7QK2MZ")

				require.ErrorContains(t, err, `the organization "`+organization+`" is not the name of a GitHub account`)
				require.Empty(t, address)
				require.Empty(t, encoded)
			})
		}
	})
}
