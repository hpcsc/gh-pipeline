package server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type comparisons struct {
	mu      sync.Mutex
	clients repositoryClients
}

func newComparisons(clients repositoryClients) *comparisons {
	return &comparisons{clients: clients}
}

func (c *comparisons) commitsBehind(ctx context.Context, repository github.Repository, sha, ref string) (pipeline.CommitsBehind, error) {
	client, err := c.clientFor(repository)
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	behind, err := client.CommitsBehind(ctx, sha, ref)
	if errors.Is(err, context.DeadlineExceeded) {
		return pipeline.CommitsBehind{}, fmt.Errorf("GitHub gave no answer within %s", gitHubCallTimeout)
	}
	return behind, err
}

func (c *comparisons) clientFor(repository github.Repository) (*github.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clients.ForRepository(repository)
}
