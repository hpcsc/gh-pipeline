package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const readTokenAgainAfter = 15 * time.Second

type Session struct {
	host                string
	readToken           func(ctx context.Context, host string) string
	tokenProblemChanged func()
	reading             chan struct{}

	mu           sync.Mutex
	token        string
	readAt       time.Time
	readAgain    bool
	tokenProblem string
}

func NewSession(host string, readToken func(ctx context.Context, host string) string, tokenProblemChanged func()) *Session {
	return &Session{host: host, readToken: readToken, tokenProblemChanged: tokenProblemChanged, reading: make(chan struct{}, 1)}
}

func (s *Session) Client(httpClient *http.Client, owner, name string) (*Client, error) {
	base := httpClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	withToken := *httpClient
	withToken.Transport = apiOnlyTransport{base: base, toAPI: sessionTransport{base: base, session: s}, apiHost: apiURLOf(s.host).Host}
	return NewClient(&withToken, s.host, owner, name)
}

func (s *Session) TokenProblem() (reason string, found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokenProblem, s.tokenProblem != ""
}

func (s *Session) tokenFor(ctx context.Context) (string, error) {
	select {
	case s.reading <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-s.reading }()

	s.mu.Lock()
	token := s.token
	due := s.readAgain || time.Since(s.readAt) >= readTokenAgainAfter
	s.mu.Unlock()
	if due {
		token = s.readToken(ctx, s.host)
		if err := ctx.Err(); err != nil {
			return "", err
		}
		s.keepToken(token)
	}

	if token == "" {
		return "", errors.New(s.noTokenMessage())
	}
	return token, nil
}

func (s *Session) keepToken(token string) {
	s.mu.Lock()
	s.token = token
	s.readAt = time.Now()
	s.readAgain = false
	changed := token == "" && s.setTokenProblem(s.noTokenMessage())
	s.mu.Unlock()
	if changed {
		s.tokenProblemChanged()
	}
}

func (s *Session) noteAnswer(token string, status int) {
	s.mu.Lock()
	if token != s.token {
		s.mu.Unlock()
		return
	}
	var changed bool
	if status == http.StatusUnauthorized {
		s.readAgain = true
		changed = s.setTokenProblem(fmt.Sprintf("GitHub refuses the token that gh holds for %s: run gh auth login --hostname %s", s.host, s.host))
	} else {
		changed = s.setTokenProblem("")
	}
	s.mu.Unlock()
	if changed {
		s.tokenProblemChanged()
	}
}

// caller must hold mu
func (s *Session) setTokenProblem(reason string) (changed bool) {
	changed = s.tokenProblem != reason
	s.tokenProblem = reason
	return changed
}

func (s *Session) noTokenMessage() string {
	return fmt.Sprintf("gh holds no token for %s: run gh auth login --hostname %s", s.host, s.host)
}

type sessionTransport struct {
	base    http.RoundTripper
	session *Session
}

var _ http.RoundTripper = sessionTransport{}

func (t sessionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	token, err := t.session.tokenFor(r.Context())
	if err != nil {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, err
	}

	withToken := r.Clone(r.Context())
	withToken.Header.Set("Authorization", "Bearer "+token)
	response, err := t.base.RoundTrip(withToken)
	if err == nil {
		t.session.noteAnswer(token, response.StatusCode)
	}
	return response, err
}
