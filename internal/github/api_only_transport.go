package github

import "net/http"

type apiOnlyTransport struct {
	base  http.RoundTripper
	toAPI http.RoundTripper
}

var _ http.RoundTripper = apiOnlyTransport{}

func (t apiOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" {
		return t.base.RoundTrip(r)
	}

	// the transport of ghinstallation for the App sets the token on the request that it gets
	return t.toAPI.RoundTrip(r.Clone(r.Context()))
}
