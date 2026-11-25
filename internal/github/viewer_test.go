//go:build unit

package github_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestViewer(t *testing.T) {
	const (
		installationsURL      = "https://api.github.com/user/installations?per_page=100"
		installationsPage2URL = "https://api.github.com/user/installations?page=2&per_page=100"
		orgInstallation       = 51234567
		userInstallation      = 51234590
	)
	repositoriesURL := func(installation int64) string {
		return fmt.Sprintf("https://api.github.com/user/installations/%d/repositories?per_page=100", installation)
	}
	repositoriesPage2URL := func(installation int64) string {
		return fmt.Sprintf("https://api.github.com/user/installations/%d/repositories?page=2&per_page=100", installation)
	}
	nextPage := func(next string) http.Header {
		return http.Header{"Link": {"<" + next + `>; rel="next", <` + next + `>; rel="last"`}}
	}
	twoInstallations := func(gitHub *fakeGitHub) *fakeGitHub {
		return gitHub.
			answer(installationsURL, http.StatusOK, "user_installations_page_1.json", nextPage(installationsPage2URL)).
			answer(installationsPage2URL, http.StatusOK, "user_installations_page_2.json", nil)
	}
	dotfiles := github.Repository{ID: 70002001, InstallationID: userInstallation, Owner: "octocat", Name: "dotfiles"}

	t.Run("repositories", func(t *testing.T) {
		t.Run("gives the repositories of every installation of the App that GitHub lists for the user token, over every page of both lists, sorted by owner and name without regard to case", func(t *testing.T) {
			gitHub := twoInstallations(newFakeGitHub(t)).
				answer(repositoriesURL(orgInstallation), http.StatusOK, "user_installation_51234567_repositories_page_1.json", nextPage(repositoriesPage2URL(orgInstallation))).
				answer(repositoriesPage2URL(orgInstallation), http.StatusOK, "user_installation_51234567_repositories_page_2.json", nil).
				answer(repositoriesURL(userInstallation), http.StatusOK, "user_installation_51234590_repositories.json", nil)
			viewer := signedInViewer(t, gitHub)

			repositories, err := viewer.Repositories(context.Background())

			require.NoError(t, err)
			require.Equal(t, []github.Repository{
				{ID: 70001251, InstallationID: orgInstallation, Owner: "octo-org", Name: "api"},
				{ID: 70001234, InstallationID: orgInstallation, Owner: "octo-org", Name: "payments"},
				{ID: 70001240, InstallationID: orgInstallation, Owner: "octo-org", Name: "Web"},
				dotfiles,
			}, repositories)
			for n, request := range gitHub.requests {
				if strings.HasPrefix(request, "https://api.github.com/user/installations") {
					require.Equal(t, "Bearer ghu_16C7e42F292c6912E7710c838347Ae178B4a", gitHub.headers[n].Get("Authorization"), request)
				}
			}
		})

		for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
			t.Run(fmt.Sprintf("an installation whose repositories GitHub refuses to list for the viewer with %d gives no repository, and the other installations still give theirs", status), func(t *testing.T) {
				gitHub := twoInstallations(newFakeGitHub(t)).
					answer(repositoriesURL(userInstallation), http.StatusOK, "user_installation_51234590_repositories.json", nil)
				gitHub.answers[repositoriesURL(orgInstallation)] = answer{status: status, body: []byte(`{"message":"Not Found","status":"404"}`)}
				viewer := signedInViewer(t, gitHub)

				repositories, err := viewer.Repositories(context.Background())

				require.NoError(t, err)
				require.Equal(t, []github.Repository{dotfiles}, repositories)
			})
		}

		t.Run("a viewer with no installation of the App gives no repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(installationsURL, http.StatusOK, "no_user_installations.json", nil)
			viewer := signedInViewer(t, gitHub)

			repositories, err := viewer.Repositories(context.Background())

			require.NoError(t, err)
			require.Empty(t, repositories)
		})

		t.Run("a GitHub that the server cannot reach gives the error of the connection, and no repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[installationsURL] = answer{err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")}
			viewer := signedInViewer(t, gitHub)

			repositories, err := viewer.Repositories(context.Background())

			require.ErrorContains(t, err, "dial tcp 140.82.112.6:443: connect: connection refused")
			require.Nil(t, repositories)
		})

		userTokenRefusals := map[string]map[string]answer{
			"the list of installations": {installationsURL: {status: http.StatusUnauthorized, file: "bad_credentials.json"}},
			"the list of repositories of an installation": {
				installationsURL:                  {status: http.StatusOK, file: "user_installations_page_2.json"},
				repositoriesURL(userInstallation): {status: http.StatusUnauthorized, file: "bad_credentials.json"},
			},
		}
		for list, answers := range userTokenRefusals {
			t.Run("a user token that GitHub refuses for "+list+" gives the error of a refused user token, and no repository", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				for url, answered := range answers {
					gitHub.answers[url] = answered
				}
				viewer := signedInViewer(t, gitHub)

				repositories, err := viewer.Repositories(context.Background())

				require.ErrorIs(t, err, github.ErrUserTokenRefused)
				require.EqualError(t, err, "github.com refused the user token: Bad credentials")
				require.Nil(t, repositories)
			})
		}

		rateLimit := http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}}
		refusals := []struct {
			name    string
			answers map[string]answer
			message string
		}{
			{
				name:    "a rate limit on the list of installations",
				answers: map[string]answer{installationsURL: {status: http.StatusForbidden, file: "rate_limit.json", header: rateLimit}},
				message: "the user token used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name: "a rate limit on the list of repositories of an installation",
				answers: map[string]answer{
					installationsURL:                  {status: http.StatusOK, file: "user_installations_page_2.json"},
					repositoriesURL(userInstallation): {status: http.StatusForbidden, file: "rate_limit.json", header: rateLimit},
				},
				message: "the user token used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name: "a secondary rate limit, which resets after the wait that GitHub gives,",
				answers: map[string]answer{
					installationsURL:                  {status: http.StatusOK, file: "user_installations_page_2.json"},
					repositoriesURL(userInstallation): {status: http.StatusForbidden, file: "secondary_rate_limit.json", header: http.Header{"Retry-After": {"90"}}},
				},
				message: "the user token used up a rate limit of GitHub, which resets at 00:01:30 UTC",
			},
			{
				name:    "a secondary rate limit with no wait, which resets after one minute,",
				answers: map[string]answer{installationsURL: {status: http.StatusForbidden, file: "secondary_rate_limit.json"}},
				message: "the user token used up a rate limit of GitHub, which resets at 00:01:00 UTC",
			},
			{
				name: "a refusal of the second installation after the first installation gave its repositories",
				answers: map[string]answer{
					installationsURL:                  {status: http.StatusOK, file: "user_installations_page_1.json", header: nextPage(installationsPage2URL)},
					installationsPage2URL:             {status: http.StatusOK, file: "user_installations_page_2.json"},
					repositoriesURL(orgInstallation):  {status: http.StatusOK, file: "user_installation_51234567_repositories_page_2.json"},
					repositoriesURL(userInstallation): {status: http.StatusInternalServerError, file: "server_error.json"},
				},
				message: "github.com answered 500: Server Error",
			},
			{
				name:    "a refusal of the list of installations that is not of the user token",
				answers: map[string]answer{installationsURL: {status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by integration","status":"403"}`)}},
				message: "github.com answered 403: Resource not accessible by integration",
			},
			{
				name:    "another refusal of the list of installations",
				answers: map[string]answer{installationsURL: {status: http.StatusInternalServerError, file: "server_error.json"}},
				message: "github.com answered 500: Server Error",
			},
			{
				name: "another refusal of the list of repositories of an installation, with no message,",
				answers: map[string]answer{
					installationsURL:                  {status: http.StatusOK, file: "user_installations_page_2.json"},
					repositoriesURL(userInstallation): {status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				},
				message: "github.com answered 502: Bad Gateway",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" gives an error that says why, and no repository", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newFakeGitHub(t)
					for url, answered := range refusal.answers {
						gitHub.answers[url] = answered
					}
					viewer := signedInViewer(t, gitHub)

					repositories, err := viewer.Repositories(context.Background())

					require.EqualError(t, err, refusal.message)
					require.Nil(t, repositories)
				})
			})
		}
	})
}

func signedInViewer(t *testing.T, gitHub *fakeGitHub) *github.Viewer {
	gitHub.
		answer("https://github.com/login/oauth/access_token", http.StatusOK, "user_token.json", nil).
		answer("https://api.github.com/user", http.StatusOK, "user.json", nil)
	viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")
	require.NoError(t, err)
	return viewer
}
