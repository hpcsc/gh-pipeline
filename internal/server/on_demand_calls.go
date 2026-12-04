package server

import (
	"context"
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

const unusedShareOfOnDemandCalls = 0.5

type onDemandCalls struct {
	mu              sync.Mutex
	clients         repositoryClients
	unansweredCalls map[int64]int
}

func newOnDemandCalls(clients repositoryClients) *onDemandCalls {
	return &onDemandCalls{clients: clients, unansweredCalls: map[int64]int{}}
}

func (c *onDemandCalls) call(ctx context.Context, repository github.Repository, oneCall func(client *github.Client) error) error {
	client, err := c.clientFor(repository)
	if err != nil {
		return err
	}
	limit, limited, err := client.RateLimitIfAny(ctx)
	if err != nil {
		return err
	}
	if limited {
		if err := c.startCall(repository.InstallationID, limit); err != nil {
			return err
		}
		defer c.endCall(repository.InstallationID)
	}
	return oneCall(client)
}

func (c *onDemandCalls) clientFor(repository github.Repository) (*github.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clients.ForRepository(repository)
}

func (c *onDemandCalls) startCall(installationID int64, limit github.RateLimit) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	limit.Remaining -= c.unansweredCalls[installationID]
	if refusal := limit.Refusal(unusedShareOfOnDemandCalls, time.Now()); refusal != nil {
		return refusal
	}
	c.unansweredCalls[installationID]++
	return nil
}

func (c *onDemandCalls) endCall(installationID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unansweredCalls[installationID]--
}
