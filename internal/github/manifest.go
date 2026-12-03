package github

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
)

const maxAppNameLength = 34

var accountName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

type Manifest struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	HookAttributes struct {
		URL    string `json:"url"`
		Active bool   `json:"active"`
	} `json:"hook_attributes"`
	RedirectURL        string            `json:"redirect_url"`
	CallbackURLs       []string          `json:"callback_urls"`
	SetupURL           string            `json:"setup_url"`
	Public             bool              `json:"public"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events,omitempty"`
}

func NewManifest(publicAddress *url.URL) Manifest {
	name := []rune("gh-pipeline " + publicAddress.Hostname())
	manifest := Manifest{
		Name:         string(name[:min(len(name), maxAppNameLength)]),
		URL:          publicAddress.String(),
		RedirectURL:  publicAddress.JoinPath("/setup/done").String(),
		CallbackURLs: []string{publicAddress.JoinPath("/signin/done").String()},
		SetupURL:     publicAddress.JoinPath("/").String(),
		Public:       false,
		DefaultPermissions: map[string]string{
			"actions":       "read",
			"checks":        "read",
			"contents":      "read",
			"deployments":   "read",
			"pull_requests": "read",
			"metadata":      "read",
		},
		DefaultEvents: []string{"workflow_run", "workflow_job", "push", "deployment_status", "pull_request"},
	}
	manifest.HookAttributes.URL = publicAddress.JoinPath("/webhooks").String()
	manifest.HookAttributes.Active = true
	return manifest
}

func (m Manifest) WithWebhookTurnedOff() Manifest {
	m.HookAttributes.Active = false
	m.DefaultEvents = nil
	return m
}

func (m Manifest) Form(organization, state string) (formAddress, encoded string, err error) {
	address := url.URL{Scheme: "https", Host: "github.com", Path: "/settings/apps/new", RawQuery: url.Values{"state": {state}}.Encode()}
	if organization != "" {
		if !accountName.MatchString(organization) {
			return "", "", fmt.Errorf("the organization %q is not the name of a GitHub account: a name has only letters, digits and hyphens", organization)
		}
		address.Path = "/organizations/" + organization + "/settings/apps/new"
	}

	manifest, err := json.Marshal(m)
	if err != nil {
		return "", "", fmt.Errorf("encode the manifest of the App: %w", err)
	}
	return address.String(), string(manifest), nil
}
