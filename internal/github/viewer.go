package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type Viewer struct {
	Login     string
	ExpiresAt time.Time
}

func newViewer(ctx context.Context, httpClient *http.Client, userToken string, expiresAt time.Time) (*Viewer, error) {
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(httpClient), gogithub.WithAuthToken(userToken))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}

	viewer := &Viewer{ExpiresAt: expiresAt}
	user, _, err := rest.Users.Get(ctx, "")
	if err != nil {
		return nil, viewer.explain(err)
	}
	viewer.Login = user.GetLogin()
	return viewer, nil
}

func (v *Viewer) explain(err error) error {
	refusal, ok := errors.AsType[*gogithub.ErrorResponse](err)
	if !ok {
		return err
	}

	message := refusal.Message
	if message == "" {
		message = http.StatusText(refusal.Response.StatusCode)
	}
	return fmt.Errorf("github.com answered %d: %s", refusal.Response.StatusCode, message)
}
