package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	gogithub "github.com/google/go-github/v93/github"
)

type App struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Owner         string `json:"owner"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	WebhookSecret string `json:"webhook_secret"`
	PrivateKey    string `json:"private_key"`
}

func CompleteManifest(ctx context.Context, httpClient *http.Client, code string) (App, error) {
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(httpClient))
	if err != nil {
		return App{}, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}

	created, _, err := rest.Apps.CompleteAppManifest(ctx, url.PathEscape(code))
	if err != nil {
		return App{}, explainCompleteManifest(err)
	}

	app := App{
		ID:            created.GetID(),
		Slug:          created.GetSlug(),
		Name:          created.GetName(),
		Owner:         created.GetOwner().GetLogin(),
		ClientID:      created.GetClientID(),
		ClientSecret:  created.GetClientSecret(),
		WebhookSecret: created.GetWebhookSecret(),
		PrivateKey:    created.GetPEM(),
	}
	if !app.HasAllCredentials() {
		return App{}, errors.New("github.com answered without all the credentials of the App")
	}
	return app, nil
}

func (a App) HasAllCredentials() bool {
	return a.ID != 0 && a.ClientID != "" && a.ClientSecret != "" && a.WebhookSecret != "" && a.PrivateKey != ""
}

func (a App) InstallAddress() string {
	return (&url.URL{Scheme: "https", Host: "github.com", Path: "/apps/" + a.Slug + "/installations/new"}).String()
}

func (a App) SignInAddress(returnAddress, state string) string {
	query := url.Values{"client_id": {a.ClientID}, "redirect_uri": {returnAddress}, "state": {state}}
	return (&url.URL{Scheme: "https", Host: "github.com", Path: "/login/oauth/authorize", RawQuery: query.Encode()}).String()
}

func explainCompleteManifest(err error) error {
	var status int
	var message string
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok {
		status, message = refusal.Response.StatusCode, refusal.Message
	} else if primary, ok := errors.AsType[*gogithub.RateLimitError](err); ok {
		status, message = primary.Response.StatusCode, primary.Message
	} else if secondary, ok := errors.AsType[*gogithub.AbuseRateLimitError](err); ok {
		status, message = secondary.Response.StatusCode, secondary.Message
	} else if unreached, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("the server cannot reach github.com: %w", unreached.Err)
	} else {
		return err
	}

	if message == "" {
		message = http.StatusText(status)
	}
	return fmt.Errorf("github.com answered %d: %s", status, message)
}
