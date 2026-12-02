package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const checkAfterNoReadFor = time.Minute

type connectionChecker struct {
	log         *slog.Logger
	reads       *github.Reads
	clients     repositoryClients
	store       *store.Store
	unusedShare float64
}

func newConnectionChecker(log *slog.Logger, reads *github.Reads, clients repositoryClients, store *store.Store, unusedShare float64) *connectionChecker {
	return &connectionChecker{log: log, reads: reads, clients: clients, store: store, unusedShare: unusedShare}
}

func (c *connectionChecker) check(ctx context.Context) time.Duration {
	if wait := c.waitBeforeRead(); wait > 0 {
		return wait
	}
	c.readRateLimit(ctx)
	return checkAfterNoReadFor
}

func (c *connectionChecker) waitBeforeRead() time.Duration {
	wait := time.Until(c.reads.LastReadAt().Add(checkAfterNoReadFor))
	if problem, _ := c.reads.Problem(); problem.Refusal != nil {
		wait = max(wait, time.Until(problem.Refusal.Until))
	}
	return wait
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
	limit, err := client.RateLimit(ctx)
	if refusal, refused := errors.AsType[*github.RateLimitRefusal](err); refused {
		c.reads.RecordRefusal(refusal)
		return
	}
	if err != nil {
		return
	}
	if refusal := limit.Refusal(c.unusedShare, time.Now()); refusal != nil {
		c.reads.RecordRefusal(refusal)
	}
}
