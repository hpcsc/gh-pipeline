package server

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

const (
	answeredPairsOfLiveCommits = 100
	comparesOfOnePair          = 2
)

type compare struct {
	repositoryID int64
	base         string
	head         string
}

type comparisons struct {
	calls       *onDemandCalls
	mu          sync.Mutex
	answers     map[compare]pipeline.CommitsBehind
	answerOrder []compare
}

func newComparisons(calls *onDemandCalls) *comparisons {
	return &comparisons{calls: calls, answers: map[compare]pipeline.CommitsBehind{}}
}

func (c *comparisons) commitsBehind(ctx context.Context, repository github.Repository, base, head string) (pipeline.CommitsBehind, error) {
	compared := compare{repositoryID: repository.ID, base: base, head: head}
	if behind, found := c.answerBefore(compared); found {
		return behind, nil
	}
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), gitHubCallTimeout)
	defer cancel()
	var behind pipeline.CommitsBehind
	err := c.calls.call(call, repository, func(client *github.Client) (err error) {
		behind, err = client.CommitsBehind(call, base, head)
		return err
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return pipeline.CommitsBehind{}, fmt.Errorf("GitHub gave no answer within %s", gitHubCallTimeout)
	}
	if err != nil {
		return pipeline.CommitsBehind{}, err
	}
	c.addAnswer(compared, behind)
	return behind, nil
}

func (c *comparisons) answerBefore(compared compare) (pipeline.CommitsBehind, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	behind, found := c.answers[compared]
	return behind, found
}

func (c *comparisons) addAnswer(compared compare, behind pipeline.CommitsBehind) {
	c.mu.Lock()
	defer c.mu.Unlock()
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
