package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const checkAfterNoReadFor = time.Minute

type connectionChecker struct {
	log     *slog.Logger
	reads   *github.Reads
	clients repositoryClients
	store   *store.Store
}

func newConnectionChecker(log *slog.Logger, reads *github.Reads, clients repositoryClients, store *store.Store) *connectionChecker {
	return &connectionChecker{log: log, reads: reads, clients: clients, store: store}
}

func (c *connectionChecker) check(ctx context.Context) time.Duration {
	if wait := time.Until(c.reads.LastReadAt().Add(checkAfterNoReadFor)); wait > 0 {
		return wait
	}
	c.readRateLimit(ctx)
	return checkAfterNoReadFor
}

func (c *connectionChecker) readRateLimit(ctx context.Context) {
	repositories, err := c.store.Repositories(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.log.Error("the board cannot read the repositories of the store to check its connection to GitHub, and tries again in a minute", "error", err)
		}
		return
	}
	if len(repositories) == 0 {
		return
	}
	client, err := c.clients.ForRepository(repositories[0])
	if err != nil {
		return
	}
	_, _ = client.RateLimit(ctx)
}
