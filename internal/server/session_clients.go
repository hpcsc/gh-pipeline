package server

import (
	"net/http"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/poll"
)

var _ poll.Clients = (*sessionClients)(nil)

type sessionClients struct {
	httpClient   http.Client
	host         string
	session      *github.Session
	byRepository map[github.Repository]*github.Client
}

func newSessionClients(config Config, session *github.Session, rateLimitStop *github.RateLimitStop, timeout time.Duration) *sessionClients {
	httpClient := *config.HTTPClient
	httpClient.Transport = rateLimitStop.Transport(httpClient.Transport)
	httpClient.Timeout = timeout
	return &sessionClients{httpClient: httpClient, host: config.Host, session: session, byRepository: map[github.Repository]*github.Client{}}
}

func (s *sessionClients) ForRepository(repository github.Repository) (*github.Client, error) {
	if client, found := s.byRepository[repository]; found {
		return client, nil
	}
	client, err := s.session.Client(&s.httpClient, repository.Owner, repository.Name)
	if err != nil {
		return nil, err
	}
	s.byRepository[repository] = client
	return client, nil
}

func (s *sessionClients) SessionHost() (string, bool) {
	return s.host, true
}

func (s *sessionClients) CallsCountedSoFar(int64) int {
	counted := 0
	for _, client := range s.byRepository {
		counted += client.CallsCountedSoFar()
	}
	return counted
}
