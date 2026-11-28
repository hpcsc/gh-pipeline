package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	"github.com/bradleyfalzon/ghinstallation/v2"
	gogithub "github.com/google/go-github/v93/github"
)

type Installations struct {
	appID      int64
	httpClient *http.Client
	base       http.RoundTripper
	signed     *ghinstallation.AppsTransport
	rest       *gogithub.Client

	mu                 sync.Mutex
	restByInstallation map[int64]*gogithub.Client
}

func newInstallations(httpClient *http.Client, appID int64, base http.RoundTripper, signed *ghinstallation.AppsTransport) (*Installations, error) {
	withSignedToken := *httpClient
	withSignedToken.Transport = newAPIOnlyTransport("github.com", base, signed)
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(&withSignedToken))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}
	return &Installations{
		appID:              appID,
		httpClient:         httpClient,
		base:               base,
		signed:             signed,
		rest:               rest,
		restByInstallation: map[int64]*gogithub.Client{},
	}, nil
}

func (i *Installations) List(ctx context.Context) ([]Installation, error) {
	// each token refresh of ghinstallation writes to the shared signed transport, so the reads run one at a time
	i.mu.Lock()
	defer i.mu.Unlock()

	var listed []Installation
	for each, err := range i.rest.Apps.ListInstallationsIter(ctx, &gogithub.ListOptions{PerPage: 100}) {
		if err != nil {
			return nil, i.explain(err, fmt.Sprintf("the App %d", i.appID))
		}

		installation := Installation{ID: each.GetID(), Account: each.GetAccount().GetLogin(), Suspended: !each.GetSuspendedAt().IsZero()}
		if !installation.Suspended {
			repositories, err := i.repositoriesOf(ctx, installation.ID)
			if err != nil {
				return nil, err
			}
			installation.Repositories = repositories
		}
		listed = append(listed, installation)
	}

	i.keepRestFor(listed)
	return listed, nil
}

func (i *Installations) repositoriesOf(ctx context.Context, installationID int64) ([]Repository, error) {
	rest, err := i.restFor(installationID)
	if err != nil {
		return nil, err
	}

	var repositories []Repository
	for each, err := range rest.Apps.ListReposIter(ctx, &gogithub.ListOptions{PerPage: 100}) {
		if err != nil {
			return nil, i.explainRepositories(installationID, err)
		}
		repositories = append(repositories, newRepository(installationID, each))
	}
	return repositories, nil
}

func (i *Installations) restFor(installationID int64) (*gogithub.Client, error) {
	if rest, found := i.restByInstallation[installationID]; found {
		return rest, nil
	}

	tokens := ghinstallation.NewFromAppsTransport(i.signed, installationID)
	withToken := *i.httpClient
	withToken.Transport = newAPIOnlyTransport("github.com", i.base, installationTokenTransport{base: i.base, tokens: tokens})
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(&withToken))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}
	i.restByInstallation[installationID] = rest
	return rest, nil
}

func (i *Installations) keepRestFor(listed []Installation) {
	kept := map[int64]*gogithub.Client{}
	for _, installation := range listed {
		if !installation.Suspended {
			kept[installation.ID] = i.restByInstallation[installation.ID]
		}
	}
	i.restByInstallation = kept
}

func (i *Installations) explainRepositories(installationID int64, err error) error {
	if _, refused := errors.AsType[*ghinstallation.HTTPError](err); refused {
		if unreached, ok := errors.AsType[*url.Error](err); ok {
			return unreached.Err
		}
	}
	return fmt.Errorf("the App cannot read the repositories of the installation %d: %w", installationID, i.explain(err, "the installation token"))
}

func (i *Installations) explain(err error, limitHolder string) error {
	if refusal, limited := rateLimitRefusalOf(err); limited {
		return fmt.Errorf("%s used up a rate limit of GitHub, which resets at %s", limitHolder, refusal.Until.UTC().Format("15:04:05 UTC"))
	}
	if unreached, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("the server cannot reach github.com: %w", unreached.Err)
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
