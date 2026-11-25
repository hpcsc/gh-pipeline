package github

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/bradleyfalzon/ghinstallation/v2"
)

type installationTokenTransport struct {
	base   http.RoundTripper
	tokens *ghinstallation.Transport
}

var _ http.RoundTripper = installationTokenTransport{}

func (t installationTokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" {
		return t.base.RoundTrip(r)
	}

	token, err := t.tokens.Token(r.Context())
	if err != nil {
		// ghinstallation leaves open the body of an answer that refuses the token
		if refusal, ok := errors.AsType[*ghinstallation.HTTPError](err); ok && refusal.Response != nil {
			_ = refusal.Response.Body.Close()
		}
		return nil, fmt.Errorf("the App cannot get an installation token for the installation %d: %w", t.tokens.InstallationID(), err)
	}

	withToken := r.Clone(r.Context())
	withToken.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(withToken)
}
