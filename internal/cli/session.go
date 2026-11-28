package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/config"
)

// go-gh adds the token only to a request for host or a subdomain of host
func sessionHTTPClient(host string) (*http.Client, error) {
	token, _ := auth.TokenForHost(host)
	if token == "" {
		return nil, fmt.Errorf("gh has no token for %s: run gh auth login --hostname %s", host, host)
	}

	httpClient, err := api.NewHTTPClient(api.ClientOptions{Host: host, AuthToken: token, Timeout: 30 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("make an HTTP client from the gh session for %s: %w", host, err)
	}
	return httpClient, nil
}

func tokenOfGH(_ context.Context, host string) string {
	token, _ := auth.TokenForHost(host)
	return token
}

func httpClientWithNoToken() *http.Client {
	return &http.Client{Transport: transportOfGH(), Timeout: 30 * time.Second}
}

func transportOfGH() http.RoundTripper {
	cfg, err := config.Read(nil)
	if err != nil {
		return http.DefaultTransport
	}
	socket, _ := cfg.Get([]string{"http_unix_socket"})
	if socket == "" {
		return http.DefaultTransport
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", socket)
	}
	return &http.Transport{DialContext: dial, DialTLSContext: dial, DisableKeepAlives: true}
}
