package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type Viewer struct {
	Login     string
	ExpiresAt time.Time
	rest      *gogithub.Client
}

func newViewer(ctx context.Context, httpClient *http.Client, userToken string, expiresAt time.Time) (*Viewer, error) {
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(httpClient), gogithub.WithAuthToken(userToken))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}

	viewer := &Viewer{ExpiresAt: expiresAt, rest: rest}
	user, _, err := rest.Users.Get(ctx, "")
	if err != nil {
		return nil, viewer.explain(err)
	}
	viewer.Login = user.GetLogin()
	return viewer, nil
}

func (v *Viewer) Repositories(ctx context.Context) ([]Repository, error) {
	var repositories []Repository
	for installation, err := range v.rest.Apps.ListUserInstallationsIter(ctx, &gogithub.ListOptions{PerPage: 100}) {
		if err != nil {
			return nil, v.explain(err)
		}

		inInstallation, err := v.repositoriesIn(ctx, installation.GetID())
		if err != nil {
			return nil, err
		}
		repositories = append(repositories, inInstallation...)
	}

	slices.SortFunc(repositories, func(a, b Repository) int {
		return strings.Compare(strings.ToLower(a.FullName()), strings.ToLower(b.FullName()))
	})
	return repositories, nil
}

func (v *Viewer) repositoriesIn(ctx context.Context, installationID int64) ([]Repository, error) {
	var repositories []Repository
	for repository, err := range v.rest.Apps.ListUserReposIter(ctx, installationID, &gogithub.ListOptions{PerPage: 100}) {
		if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && (refusal.Response.StatusCode == http.StatusForbidden || refusal.Response.StatusCode == http.StatusNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, v.explain(err)
		}

		repositories = append(repositories, Repository{
			ID:             repository.GetID(),
			InstallationID: installationID,
			Owner:          repository.GetOwner().GetLogin(),
			Name:           repository.GetName(),
		})
	}
	return repositories, nil
}

func (v *Viewer) explain(err error) error {
	if primary, ok := errors.AsType[*gogithub.RateLimitError](err); ok {
		return v.rateLimited(primary.Rate.Reset.Time)
	}

	if secondary, ok := errors.AsType[*gogithub.AbuseRateLimitError](err); ok {
		// GitHub asks for a wait of at least one minute when it gives no wait
		wait := time.Minute
		if secondary.RetryAfter != nil {
			wait = *secondary.RetryAfter
		}
		return v.rateLimited(time.Now().Add(wait))
	}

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

func (v *Viewer) rateLimited(reset time.Time) error {
	return fmt.Errorf("the user token used up a rate limit of GitHub, which resets at %s", reset.UTC().Format("15:04:05 UTC"))
}
