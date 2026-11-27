//go:build unit

package github_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestInstallations(t *testing.T) {
	const (
		installationsURL      = "https://api.github.com/app/installations?per_page=100"
		installationsPage2URL = "https://api.github.com/app/installations?page=2&per_page=100"
		repositoriesURL       = "https://api.github.com/installation/repositories?per_page=100"
		repositoriesPage2URL  = "https://api.github.com/installation/repositories?page=2&per_page=100"
		orgInstallation       = 51234567
		userInstallation      = 51234590
		suspendedInstallation = 51234612
	)
	tokenURL := func(installation int64) string {
		return fmt.Sprintf("https://api.github.com/app/installations/%d/access_tokens", installation)
	}
	nextPage := func(next string) http.Header {
		return http.Header{"Link": {"<" + next + `>; rel="next", <` + next + `>; rel="last"`}}
	}
	answerInstallations := func(t *testing.T, gitHub *fakeGitHub, orgToken, userToken string) *fakeGitHub {
		gitHub.answers[tokenURL(orgInstallation)] = installationToken(t, orgToken, time.Now().Add(time.Hour))
		gitHub.answers[tokenURL(userInstallation)] = installationToken(t, userToken, time.Now().Add(time.Hour))
		return gitHub.
			answer(installationsURL, http.StatusOK, "app_installations_page_1.json", nextPage(installationsPage2URL)).
			answer(installationsPage2URL, http.StatusOK, "app_installations_page_2.json", nil).
			answerFor(orgToken, repositoriesURL, http.StatusOK, "installation_repositories_page_1.json", nextPage(repositoriesPage2URL)).
			answerFor(orgToken, repositoriesPage2URL, http.StatusOK, "installation_repositories_page_2.json", nil).
			answerFor(userToken, repositoriesURL, http.StatusOK, "installation_repositories_of_a_user.json", nil)
	}
	tokensAskedFor := func(gitHub *fakeGitHub) []string {
		var asked []string
		for _, request := range gitHub.requests {
			if strings.HasSuffix(request, "/access_tokens") {
				asked = append(asked, request)
			}
		}
		return asked
	}

	t.Run("list", func(t *testing.T) {
		t.Run("gives each installation of the App with its account, and each repository of it, from every page of both lists", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user")

			listed, err := installationsOf(t, app, gitHub).List(context.Background())

			require.NoError(t, err)
			require.Equal(t, []github.Installation{
				{ID: orgInstallation, Account: "octo-org", Repositories: []github.Repository{
					{ID: 70001234, InstallationID: orgInstallation, Owner: "octo-org", Name: "payments"},
					{ID: 70001240, InstallationID: orgInstallation, Owner: "octo-org", Name: "Web"},
					{ID: 70001251, InstallationID: orgInstallation, Owner: "octo-org", Name: "api"},
				}},
				{ID: userInstallation, Account: "octocat", Repositories: []github.Repository{
					{ID: 70002001, InstallationID: userInstallation, Owner: "octocat", Name: "dotfiles"},
				}},
				{ID: suspendedInstallation, Account: "octo-labs", Suspended: true},
			}, listed)
		})

		t.Run("a suspended installation gets no installation token, and GitHub gets no read of its repositories", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user")

			_, err := installationsOf(t, app, gitHub).List(context.Background())

			require.NoError(t, err)
			require.Equal(t, []string{tokenURL(orgInstallation), tokenURL(userInstallation)}, tokensAskedFor(gitHub))
			readsOfRepositories := slices.DeleteFunc(slices.Clone(gitHub.requests), func(request string) bool {
				return !strings.HasPrefix(request, "https://api.github.com/installation/repositories")
			})
			require.Equal(t, []string{repositoriesURL, repositoriesPage2URL, repositoriesURL}, readsOfRepositories)
		})

		t.Run("each list of installations carries a token that the private key of the App signed, and each list of repositories the installation token of its installation", func(t *testing.T) {
			app, publicKey := appWithPrivateKey(t)
			gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user")

			_, err := installationsOf(t, app, gitHub).List(context.Background())

			require.NoError(t, err)
			signedBy := map[string]string{}
			var installationTokens []string
			for n, request := range gitHub.requests {
				authorization := gitHub.headers[n].Get("Authorization")
				if strings.HasPrefix(request, "https://api.github.com/installation/repositories") {
					installationTokens = append(installationTokens, authorization)
					continue
				}
				signed, found := strings.CutPrefix(authorization, "Bearer ")
				require.True(t, found, request)
				signedBy[request] = issuerOfSignedToken(t, signed, publicKey)
			}
			require.Equal(t, map[string]string{
				installationsURL:           "1042117",
				installationsPage2URL:      "1042117",
				tokenURL(orgInstallation):  "1042117",
				tokenURL(userInstallation): "1042117",
			}, signedBy)
			require.Equal(t, []string{"Bearer ghs_org", "Bearer ghs_org", "Bearer ghs_user"}, installationTokens)
		})

		t.Run("reads one after the other ask GitHub for one installation token for each installation until a minute before it expires, and then for a new one", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org_first", "ghs_user_first")
				installations := installationsOf(t, app, gitHub)

				_, err := installations.List(context.Background())
				require.NoError(t, err)
				_, err = installations.List(context.Background())
				require.NoError(t, err)
				time.Sleep(59 * time.Minute)
				_, err = installations.List(context.Background())
				require.NoError(t, err)
				require.Equal(t, []string{tokenURL(orgInstallation), tokenURL(userInstallation)}, tokensAskedFor(gitHub))

				time.Sleep(time.Second)
				answerInstallations(t, gitHub, "ghs_org_second", "ghs_user_second")
				listed, err := installations.List(context.Background())

				require.NoError(t, err)
				require.Len(t, listed, 3)
				require.Equal(t, []string{tokenURL(orgInstallation), tokenURL(userInstallation), tokenURL(orgInstallation), tokenURL(userInstallation)}, tokensAskedFor(gitHub))
			})
		})

		t.Run("an installation that GitHub lists again after a suspension gets a new installation token", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			active := answer{status: http.StatusOK, body: []byte(`[{"id":51234567,"account":{"login":"octo-org"},"suspended_at":null}]`)}
			suspended := answer{status: http.StatusOK, body: []byte(`[{"id":51234567,"account":{"login":"octo-org"},"suspended_at":"2026-11-27T05:12:09Z"}]`)}
			gitHub := newFakeGitHub(t).
				answerFor("ghs_before", repositoriesURL, http.StatusOK, "installation_repositories_page_2.json", nil).
				answerFor("ghs_after", repositoriesURL, http.StatusOK, "installation_repositories_page_2.json", nil)
			gitHub.answers[tokenURL(orgInstallation)] = installationToken(t, "ghs_before", time.Now().Add(time.Hour))
			installations := installationsOf(t, app, gitHub)

			gitHub.answers[installationsURL] = active
			_, err := installations.List(context.Background())
			require.NoError(t, err)
			gitHub.answers[installationsURL] = suspended
			_, err = installations.List(context.Background())
			require.NoError(t, err)
			gitHub.answers[installationsURL] = active
			gitHub.answers[tokenURL(orgInstallation)] = installationToken(t, "ghs_after", time.Now().Add(time.Hour))
			listed, err := installations.List(context.Background())

			require.NoError(t, err)
			require.Equal(t, []github.Installation{{ID: orgInstallation, Account: "octo-org", Repositories: []github.Repository{
				{ID: 70001251, InstallationID: orgInstallation, Owner: "octo-org", Name: "api"},
			}}}, listed)
			require.Equal(t, []string{tokenURL(orgInstallation), tokenURL(orgInstallation)}, tokensAskedFor(gitHub))
			require.Equal(t, "Bearer ghs_after", gitHub.headers[len(gitHub.headers)-1].Get("Authorization"))
		})

		t.Run("a list of installations that GitHub sends on to another host, or to an address that is not https, carries no token", func(t *testing.T) {
			for _, elsewhere := range []string{"https://codeload.github.com/app/installations", "http://api.github.com/app/installations"} {
				t.Run(elsewhere, func(t *testing.T) {
					app, _ := appWithPrivateKey(t)
					gitHub := newFakeGitHub(t).answer(installationsURL, http.StatusFound, "", http.Header{"Location": {elsewhere}})
					gitHub.answers[elsewhere] = answer{status: http.StatusOK, body: []byte(`[]`)}

					listed, err := installationsOf(t, app, gitHub).List(context.Background())

					require.NoError(t, err)
					require.Empty(t, listed)
					require.Equal(t, []string{installationsURL, elsewhere}, gitHub.requests)
					require.NotEmpty(t, gitHub.headers[0].Get("Authorization"))
					require.Empty(t, gitHub.headers[1].Get("Authorization"))
				})
			}
		})

		t.Run("a list of repositories that GitHub sends on to another host, or to an address that is not https, carries no installation token", func(t *testing.T) {
			for _, elsewhere := range []string{"https://codeload.github.com/installation/repositories", "http://api.github.com/installation/repositories"} {
				t.Run(elsewhere, func(t *testing.T) {
					app, _ := appWithPrivateKey(t)
					gitHub := newFakeGitHub(t).
						answer(installationsURL, http.StatusOK, "app_installations_page_1.json", nil).
						answerFor("ghs_org", repositoriesURL, http.StatusFound, "", http.Header{"Location": {elsewhere}}).
						answer(elsewhere, http.StatusOK, "installation_repositories_page_2.json", nil)
					gitHub.answers[tokenURL(orgInstallation)] = installationToken(t, "ghs_org", time.Now().Add(time.Hour))

					listed, err := installationsOf(t, app, gitHub).List(context.Background())

					require.NoError(t, err)
					require.Equal(t, []github.Installation{{ID: orgInstallation, Account: "octo-org", Repositories: []github.Repository{
						{ID: 70001251, InstallationID: orgInstallation, Owner: "octo-org", Name: "api"},
					}}}, listed)
					require.Equal(t, []string{installationsURL, tokenURL(orgInstallation), repositoriesURL, elsewhere}, gitHub.requests)
					require.Equal(t, "Bearer ghs_org", gitHub.headers[2].Get("Authorization"))
					require.Empty(t, gitHub.headers[3].Get("Authorization"))
				})
			}
		})

		rateLimit := http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}}
		connectionRefused := answer{err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")}
		listRefusals := []struct {
			name    string
			answer  answer
			message string
		}{
			{
				name:    "a refusal of GitHub",
				answer:  answer{status: http.StatusInternalServerError, file: "server_error.json"},
				message: "github.com answered 500: Server Error",
			},
			{
				name:    "a refusal with no message",
				answer:  answer{status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				message: "github.com answered 502: Bad Gateway",
			},
			{
				name:    "a refusal of the token of the App",
				answer:  answer{status: http.StatusUnauthorized, file: "bad_credentials.json"},
				message: "github.com answered 401: Bad credentials",
			},
			{
				name:    "a rate limit",
				answer:  answer{status: http.StatusForbidden, file: "rate_limit.json", header: rateLimit},
				message: "the App 1042117 used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name:    "a GitHub that the server cannot reach",
				answer:  connectionRefused,
				message: "the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused",
			},
		}
		for _, refusal := range listRefusals {
			t.Run(refusal.name+" for the list of installations gives an error that explains it, and no installation", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := newFakeGitHub(t)
				gitHub.answers[installationsURL] = refusal.answer

				listed, err := installationsOf(t, app, gitHub).List(context.Background())

				require.EqualError(t, err, refusal.message)
				require.Nil(t, listed)
			})
		}

		t.Run("a refusal of GitHub for a later page of installations gives the error, and not the installations of the pages before it", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user").
				answer(installationsPage2URL, http.StatusInternalServerError, "server_error.json", nil)

			listed, err := installationsOf(t, app, gitHub).List(context.Background())

			require.EqualError(t, err, "github.com answered 500: Server Error")
			require.Nil(t, listed)
		})

		repositoriesRefusals := []struct {
			name    string
			answer  answer
			message string
		}{
			{
				name:    "an installation that GitHub no longer knows",
				answer:  answer{status: http.StatusNotFound, file: "not_found.json"},
				message: "the App cannot read the repositories of the installation 51234590: github.com answered 404: Not Found",
			},
			{
				name:    "a refusal with no message",
				answer:  answer{status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				message: "the App cannot read the repositories of the installation 51234590: github.com answered 502: Bad Gateway",
			},
			{
				name:    "a rate limit",
				answer:  answer{status: http.StatusForbidden, file: "rate_limit.json", header: rateLimit},
				message: "the App cannot read the repositories of the installation 51234590: the installation token used up a rate limit of GitHub, which resets at 06:30:00 UTC",
			},
			{
				name:    "a GitHub that the server cannot reach",
				answer:  connectionRefused,
				message: "the App cannot read the repositories of the installation 51234590: the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused",
			},
		}
		for _, refusal := range repositoriesRefusals {
			t.Run(refusal.name+" for the repositories of one installation gives an error that names the installation and the cause, and no installation, also of those whose repositories came", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user")
				gitHub.answers[repositoriesURL+" Bearer ghs_user"] = refusal.answer

				listed, err := installationsOf(t, app, gitHub).List(context.Background())

				require.EqualError(t, err, refusal.message)
				require.Nil(t, listed)
			})
		}

		t.Run("a refusal of GitHub for a later page of the repositories of an installation gives the error, and no installation", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user").
				answerFor("ghs_org", repositoriesPage2URL, http.StatusInternalServerError, "server_error.json", nil)

			listed, err := installationsOf(t, app, gitHub).List(context.Background())

			require.EqualError(t, err, "the App cannot read the repositories of the installation 51234567: github.com answered 500: Server Error")
			require.Nil(t, listed)
		})

		tokenRefusals := map[string]answer{
			"a refusal of GitHub":                  {status: http.StatusNotFound, file: "not_found.json"},
			"a request that does not reach GitHub": connectionRefused,
		}
		for name, refusal := range tokenRefusals {
			t.Run(name+" for an installation token gives an error that names the installation, and no installation", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := answerInstallations(t, newFakeGitHub(t), "ghs_org", "ghs_user")
				gitHub.answers[tokenURL(userInstallation)] = refusal

				listed, err := installationsOf(t, app, gitHub).List(context.Background())

				require.ErrorContains(t, err, "the App cannot get an installation token for the installation 51234590")
				require.True(t, strings.HasPrefix(err.Error(), "the App cannot get an installation token"), err.Error())
				require.Nil(t, listed)
				require.Zero(t, gitHub.openAnswers())
			})
		}

		t.Run("an answer that is not JSON gives the error of its decode, and no installation", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t)
			gitHub.answers[installationsURL] = answer{status: http.StatusOK, body: []byte("<html>")}

			listed, err := installationsOf(t, app, gitHub).List(context.Background())

			require.ErrorContains(t, err, "invalid character '<'")
			require.Nil(t, listed)
		})
	})
}

func installationsOf(t *testing.T, app github.App, gitHub *fakeGitHub) *github.Installations {
	installations, err := app.Installations(gitHub.httpClient())
	require.NoError(t, err)
	return installations
}
