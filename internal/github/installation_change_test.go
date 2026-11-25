//go:build unit

package github_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestInstallationChange(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		t.Run("an installation delivery with the action created adds the installation, with its account, and each of its repositories", func(t *testing.T) {
			change, found, err := github.ReadInstallationChange(recordedDelivery(t, "installation", "installation_created.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.InstallationChange{
				InstallationID: 52817394,
				Account:        "octo-org",
				Added: []github.Repository{
					{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"},
					{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"},
				},
			}, change)
		})

		t.Run("an installation delivery with the action deleted deletes the installation, and names the repositories that it removes", func(t *testing.T) {
			change, found, err := github.ReadInstallationChange(recordedDelivery(t, "installation", "installation_deleted.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.InstallationChange{
				InstallationID: 52817394,
				Account:        "octo-org",
				Removed: []github.Repository{
					{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"},
					{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"},
				},
				Deleted: true,
			}, change)
		})

		t.Run("an installation_repositories delivery with the action added adds only the repositories that it names", func(t *testing.T) {
			change, found, err := github.ReadInstallationChange(recordedDelivery(t, "installation_repositories", "installation_repositories_added.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.InstallationChange{
				InstallationID: 52817394,
				Account:        "octo-org",
				Added:          []github.Repository{{ID: 718302612, InstallationID: 52817394, Owner: "octo-org", Name: "invoices"}},
			}, change)
		})

		t.Run("an installation_repositories delivery with the action removed removes only the repositories that it names", func(t *testing.T) {
			change, found, err := github.ReadInstallationChange(recordedDelivery(t, "installation_repositories", "installation_repositories_removed.json"))

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.InstallationChange{
				InstallationID: 52817394,
				Account:        "octo-org",
				Removed:        []github.Repository{{ID: 718302588, InstallationID: 52817394, Owner: "octo-org", Name: "ledger"}},
			}, change)
		})

		unchanged := []struct {
			name     string
			delivery github.Delivery
		}{
			{name: "an installation delivery with the action suspend", delivery: recordedDelivery(t, "installation", "installation_suspend.json")},
			{name: "an installation_repositories delivery with an action other than added or removed", delivery: github.Delivery{ID: "d6b2e0a4-cb5e-11f0-9a51-2f9c3e8d1b77", Event: "installation_repositories", Payload: []byte(`{"action":"renamed","installation":{"id":52817394,"account":{"login":"octo-org"}}}`)}},
			{name: "a ping delivery", delivery: github.Delivery{ID: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Event: "ping", Payload: []byte(pingPayload)}},
			{name: "a workflow_run delivery whose payload is not JSON", delivery: github.Delivery{ID: "e1a7c3f2-cb5e-11f0-8b2d-5a4f1c9e7d03", Event: "workflow_run", Payload: []byte("not JSON")}},
		}
		for _, delivery := range unchanged {
			t.Run(delivery.name+" changes no installation", func(t *testing.T) {
				_, found, err := github.ReadInstallationChange(delivery.delivery)

				require.NoError(t, err)
				require.False(t, found)
			})
		}

		for _, event := range []string{"installation", "installation_repositories"} {
			t.Run("an "+event+" delivery whose payload is not JSON gives an error that names the delivery ID", func(t *testing.T) {
				_, _, err := github.ReadInstallationChange(github.Delivery{ID: "f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55", Event: event, Payload: []byte(`{"action":"created","installation":`)})

				require.ErrorContains(t, err, "the payload of the delivery f3c9a8e1-cb5e-11f0-9d6e-7b2a4c1f8e55 is not an "+event+" payload")
			})
		}
	})
}

func recordedDelivery(t *testing.T, event, file string) github.Delivery {
	payload, err := os.ReadFile(filepath.Join("testdata", file))
	require.NoError(t, err)
	return github.Delivery{ID: "9a1c2f40-cb5e-11f0-8d3a-6f1e2b7c4d10", Event: event, Payload: payload}
}
