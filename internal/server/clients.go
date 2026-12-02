package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/poll"
)

var _ poll.Clients = (*clients)(nil)

type clients struct {
	setup        *setup
	httpClient   http.Client
	rateLimits   *github.RateLimits
	byRepository map[github.Repository]*github.Client
}

func newClients(config Config, setup *setup, rateLimits *github.RateLimits, timeout time.Duration) *clients {
	httpClient := *config.HTTPClient
	httpClient.Timeout = timeout
	return &clients{setup: setup, httpClient: httpClient, rateLimits: rateLimits, byRepository: map[github.Repository]*github.Client{}}
}

func (c *clients) ForRepository(repository github.Repository) (*github.Client, error) {
	if client, found := c.byRepository[repository]; found {
		return client, nil
	}
	app, ended := c.setup.gitHubApp()
	if !ended {
		return nil, errors.New("the setup of the GitHub App has not ended")
	}
	withRateLimits := c.httpClient
	withRateLimits.Transport = c.rateLimits.Transport(repository.InstallationID, c.httpClient.Transport)
	client, err := app.Client(&withRateLimits, repository)
	if err != nil {
		return nil, err
	}
	c.byRepository[repository] = client
	return client, nil
}

func (c *clients) SessionHost() (string, bool) {
	return "", false
}

func (c *clients) CallsCountedSoFar(installationID int64) int {
	counted := 0
	for repository, client := range c.byRepository {
		if repository.InstallationID == installationID {
			counted += client.CallsCountedSoFar()
		}
	}
	return counted
}
