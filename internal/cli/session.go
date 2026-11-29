package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/config"
	"github.com/hpcsc/gh-pipeline/internal/github"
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
	httpClient.Transport = github.NewIfChangedTransport(httpClient.Transport)
	return httpClient, nil
}

func tokenOfGH(ctx context.Context, host string) string {
	variables := []string{"GH_TOKEN", "GITHUB_TOKEN"}
	if auth.IsEnterprise(host) {
		variables = []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
	}
	for _, variable := range variables {
		if token := os.Getenv(variable); token != "" {
			return token
		}
	}

	gh := os.Getenv("GH_PATH")
	if gh == "" {
		gh, _ = exec.LookPath("gh")
	}
	// go-gh reads the config file of gh once in a process, so only a new run of gh sees a new login
	out, err := exec.CommandContext(ctx, gh, "auth", "token", "--hostname", host).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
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
