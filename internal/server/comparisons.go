package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const (
	answeredPairsOfLiveCommits = 100
	comparesOfOnePair          = 2
	unusedShareOfCompares      = 0.5
)

type compare struct {
	repositoryID int64
	base         string
	head         string
}

type comparisons struct {
	mu                 channelMutex
	clients            repositoryClients
	answers            map[compare]pipeline.CommitsBehind
	answerOrder        []compare
	unansweredCompares map[int64]int
}

func newComparisons(clients repositoryClients) *comparisons {
	return &comparisons{mu: make(channelMutex, 1), clients: clients, answers: map[compare]pipeline.CommitsBehind{}, unansweredCompares: map[int64]int{}}
}

func (c *comparisons) commitsBehind(ctx context.Context, repository github.Repository, base, head string) (pipeline.CommitsBehind, error) {
	compared := compare{repositoryID: repository.ID, base: base, head: head}
	if behind, found := c.answerBefore(compared); found {
		return behind, nil
	}
	client, err := c.clientFor(repository)
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), gitHubCallTimeout)
	defer cancel()
	behind, err := c.read(call, client, repository.InstallationID, compared)
	if errors.Is(err, context.DeadlineExceeded) {
		return pipeline.CommitsBehind{}, fmt.Errorf("GitHub gave no answer within %s", gitHubCallTimeout)
	}
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	c.addAnswer(compared, behind)
	return behind, nil
}

func (c *comparisons) read(ctx context.Context, client *github.Client, installationID int64, compared compare) (pipeline.CommitsBehind, error) {
	limit, limited, err := client.RateLimitIfAny(ctx)
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	if limited {
		if err := c.startCompare(installationID, limit); err != nil {
			return pipeline.CommitsBehind{}, err
		}
		defer c.endCompare(installationID)
	}
	return client.CommitsBehind(ctx, compared.base, compared.head)
}

func (c *comparisons) startCompare(installationID int64, limit github.RateLimit) error {
	c.mu.lock()
	defer c.mu.unlock()
	limit.Remaining -= c.unansweredCompares[installationID]
	if refusal := limit.Refusal(unusedShareOfCompares, time.Now()); refusal != nil {
		return refusal
	}
	c.unansweredCompares[installationID]++
	return nil
}

func (c *comparisons) endCompare(installationID int64) {
	c.mu.lock()
	defer c.mu.unlock()
	c.unansweredCompares[installationID]--
}

func (c *comparisons) answerBefore(compared compare) (pipeline.CommitsBehind, bool) {
	c.mu.lock()
	defer c.mu.unlock()
	behind, found := c.answers[compared]
	return behind, found
}

func (c *comparisons) addAnswer(compared compare, behind pipeline.CommitsBehind) {
	c.mu.lock()
	defer c.mu.unlock()
	if _, found := c.answers[compared]; found {
		return
	}
	c.answers[compared] = behind
	c.answerOrder = append(c.answerOrder, compared)
	if len(c.answerOrder) > answeredPairsOfLiveCommits*comparesOfOnePair {
		delete(c.answers, c.answerOrder[0])
		c.answerOrder = c.answerOrder[1:]
	}
}

func (c *comparisons) clientFor(repository github.Repository) (*github.Client, error) {
	c.mu.lock()
	defer c.mu.unlock()
	return c.clients.ForRepository(repository)
}
