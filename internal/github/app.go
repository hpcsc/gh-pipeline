package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bradleyfalzon/ghinstallation/v2"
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
	return a.ID != 0 && a.Slug != "" && a.ClientID != "" && a.ClientSecret != "" && a.PrivateKey != ""
}

func (a App) InstallAddress() string {
	return (&url.URL{Scheme: "https", Host: "github.com", Path: "/apps/" + a.Slug + "/installations/new"}).String()
}

func (a App) SignInAddress(returnAddress, state string) string {
	query := url.Values{"client_id": {a.ClientID}, "redirect_uri": {returnAddress}, "state": {state}}
	return (&url.URL{Scheme: "https", Host: "github.com", Path: "/login/oauth/authorize", RawQuery: query.Encode()}).String()
}

func (a App) SignIn(ctx context.Context, httpClient *http.Client, code string) (*Viewer, error) {
	form := url.Values{"client_id": {a.ClientID}, "client_secret": {a.ClientSecret}, "code": {code}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("make the request for a user token: %w", err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")

	response, err := httpClient.Do(request)
	if err != nil {
		if unreached, ok := errors.AsType[*url.Error](err); ok {
			err = unreached.Err
		}
		return nil, fmt.Errorf("the server cannot reach github.com: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github.com answered %d: %s", response.StatusCode, http.StatusText(response.StatusCode))
	}

	var answer struct {
		UserToken        string `json:"access_token"`
		ExpiresIn        int64  `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read the answer of github.com to the code of the sign-in: %w", err)
	}
	if answer.Error != "" {
		return nil, fmt.Errorf("github.com refused the code of the sign-in: %s", answer.ErrorDescription)
	}
	if answer.UserToken == "" {
		return nil, errors.New("github.com answered without a user token")
	}

	var expiresAt time.Time
	if answer.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(answer.ExpiresIn) * time.Second)
	}
	return newViewer(ctx, httpClient, answer.UserToken, expiresAt)
}

func (a App) Client(httpClient *http.Client, repository Repository) (*Client, error) {
	base := a.baseTransport(httpClient)
	tokens, err := ghinstallation.New(base, a.ID, repository.InstallationID, []byte(a.PrivateKey))
	if err != nil {
		return nil, a.privateKeyUnparsed(err)
	}

	withTokens := *httpClient
	withTokens.Transport = newAPIOnlyTransport("github.com", base, installationTokenTransport{base: base, tokens: tokens})
	return NewClient(&withTokens, "github.com", repository.Owner, repository.Name)
}

func (a App) Webhook(httpClient *http.Client) (*Webhook, error) {
	base := a.baseTransport(httpClient)
	signed, err := ghinstallation.NewAppsTransport(base, a.ID, []byte(a.PrivateKey))
	if err != nil {
		return nil, a.privateKeyUnparsed(err)
	}

	withSignedToken := *httpClient
	withSignedToken.Transport = newAPIOnlyTransport("github.com", base, signed)
	return newWebhook(&withSignedToken, a.ID)
}

func (a App) Installations(httpClient *http.Client) (*Installations, error) {
	base := a.baseTransport(httpClient)
	signed, err := ghinstallation.NewAppsTransport(base, a.ID, []byte(a.PrivateKey))
	if err != nil {
		return nil, a.privateKeyUnparsed(err)
	}
	return newInstallations(httpClient, a.ID, base, signed)
}

func (a App) baseTransport(httpClient *http.Client) http.RoundTripper {
	if httpClient.Transport == nil {
		return http.DefaultTransport
	}
	return httpClient.Transport
}

func (a App) privateKeyUnparsed(err error) error {
	return fmt.Errorf("the private key of the App %d does not parse: %w", a.ID, err)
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
