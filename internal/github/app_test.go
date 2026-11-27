//go:build unit

package github_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestApp(t *testing.T) {
	t.Run("complete manifest", func(t *testing.T) {
		t.Run("sends the code to GitHub and gives the App with its owner and its credentials", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/app-manifests/a1b2c3/conversions", http.StatusCreated, "app_from_manifest.json", nil)

			app, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.NoError(t, err)
			require.Equal(t, github.App{
				ID:            1042117,
				Slug:          "gh-pipeline-board-example-com",
				Name:          "gh-pipeline board.example.com",
				Owner:         "octo-org",
				ClientID:      "Iv23liQx7pT2wZr9KmNa",
				ClientSecret:  "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
				WebhookSecret: "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0",
				PrivateKey:    "private key of the test App",
			}, app)
		})

		t.Run("a code with a slash or a question mark stays one part of the path of the request", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/app-manifests/a1%2Fb2%3Fc3/conversions", http.StatusCreated, "app_from_manifest.json", nil)

			_, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1/b2?c3")

			require.NoError(t, err)
			require.Equal(t, []string{"https://api.github.com/app-manifests/a1%2Fb2%3Fc3/conversions"}, gitHub.requests)
		})

		refusals := []struct {
			name    string
			status  int
			body    string
			header  http.Header
			message string
		}{
			{
				name:    "a code that GitHub does not know, because it is used or older than an hour,",
				status:  http.StatusNotFound,
				body:    `{"message":"Not Found","documentation_url":"https://docs.github.com/rest/apps/apps#create-a-github-app-from-a-manifest","status":"404"}`,
				message: "github.com answered 404: Not Found",
			},
			{
				name:    "a refusal with no message",
				status:  http.StatusBadGateway,
				body:    "<html><body><h1>502 Bad Gateway</h1></body></html>",
				message: "github.com answered 502: Bad Gateway",
			},
			{
				name:    "a rate limit",
				status:  http.StatusForbidden,
				body:    `{"message":"API rate limit exceeded for 203.0.113.7.","status":"403"}`,
				header:  http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}},
				message: "github.com answered 403: API rate limit exceeded for 203.0.113.7.",
			},
			{
				name:    "a secondary rate limit",
				status:  http.StatusForbidden,
				body:    `{"message":"You have exceeded a secondary rate limit.","documentation_url":"https://docs.github.com/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`,
				header:  http.Header{"Retry-After": {"60"}},
				message: "github.com answered 403: You have exceeded a secondary rate limit.",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" gives the status code and the message of GitHub, and not the error of a repository", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				gitHub.answers["https://api.github.com/app-manifests/a1b2c3/conversions"] = answer{status: refusal.status, body: []byte(refusal.body), header: refusal.header}

				app, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

				require.EqualError(t, err, refusal.message)
				require.Equal(t, github.App{}, app)
			})
		}

		t.Run("a GitHub that the server cannot reach gives the error of the connection, without the code", func(t *testing.T) {
			unreachable := &http.Client{Transport: failedConnection{}}

			_, err := github.CompleteManifest(context.Background(), unreachable, "a1b2c3")

			require.EqualError(t, err, "the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused")
		})

		t.Run("an answer with no webhook secret gives the App with all its credentials and an empty webhook secret", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers["https://api.github.com/app-manifests/a1b2c3/conversions"] = answer{status: http.StatusCreated, body: []byte(`{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":{"login":"octo-org"},"client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":null,"pem":"private key of the test App"}`)}

			app, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.NoError(t, err)
			require.Equal(t, github.App{
				ID:           1042117,
				Slug:         "gh-pipeline-board-example-com",
				Name:         "gh-pipeline board.example.com",
				Owner:        "octo-org",
				ClientID:     "Iv23liQx7pT2wZr9KmNa",
				ClientSecret: "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
				PrivateKey:   "private key of the test App",
			}, app)
		})

		withoutACredential := map[string]string{
			"an ID":           `{"slug":"gh-pipeline-board-example-com","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","pem":"private key of the test App"}`,
			"a slug":          `{"id":1042117,"client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","pem":"private key of the test App"}`,
			"a client ID":     `{"id":1042117,"slug":"gh-pipeline-board-example-com","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","pem":"private key of the test App"}`,
			"a client secret": `{"id":1042117,"slug":"gh-pipeline-board-example-com","client_id":"Iv23liQx7pT2wZr9KmNa","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","pem":"private key of the test App"}`,
			"a private key":   `{"id":1042117,"slug":"gh-pipeline-board-example-com","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0","pem":null}`,
		}
		for name, body := range withoutACredential {
			t.Run("an answer without "+name+" of the App gives an error", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				gitHub.answers["https://api.github.com/app-manifests/a1b2c3/conversions"] = answer{status: http.StatusCreated, body: []byte(body)}

				app, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

				require.EqualError(t, err, "github.com answered without all the credentials of the App")
				require.Equal(t, github.App{}, app)
			})
		}

		t.Run("no http client gives an error", func(t *testing.T) {
			_, err := github.CompleteManifest(context.Background(), nil, "a1b2c3")

			require.ErrorContains(t, err, "make a client for the REST API of github.com")
		})

		t.Run("an answer that is not JSON gives the error of its decode", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers["https://api.github.com/app-manifests/a1b2c3/conversions"] = answer{status: http.StatusCreated, body: []byte("<html>")}

			_, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.ErrorContains(t, err, "invalid character '<'")
		})
	})

	t.Run("credentials", func(t *testing.T) {
		t.Run("an App with an ID, a slug, a client ID, a client secret, a webhook secret and a private key has all its credentials", func(t *testing.T) {
			require.True(t, wholeApp().HasAllCredentials())
		})

		t.Run("the webhook secret is not one of the credentials of an App, so an App with no webhook secret has all its credentials", func(t *testing.T) {
			app := wholeApp()
			app.WebhookSecret = ""

			require.True(t, app.HasAllCredentials())
		})

		missing := map[string]func(app *github.App){
			"an ID":           func(app *github.App) { app.ID = 0 },
			"a slug":          func(app *github.App) { app.Slug = "" },
			"a client ID":     func(app *github.App) { app.ClientID = "" },
			"a client secret": func(app *github.App) { app.ClientSecret = "" },
			"a private key":   func(app *github.App) { app.PrivateKey = "" },
		}
		for name, remove := range missing {
			t.Run("an App without "+name+" does not have all its credentials", func(t *testing.T) {
				app := wholeApp()
				remove(&app)

				require.False(t, app.HasAllCredentials())
			})
		}
	})

	t.Run("install address", func(t *testing.T) {
		t.Run("is the page of GitHub that installs the App on repositories, by its slug", func(t *testing.T) {
			app := github.App{Slug: "gh-pipeline-board-example-com"}

			require.Equal(t, "https://github.com/apps/gh-pipeline-board-example-com/installations/new", app.InstallAddress())
		})
	})

	t.Run("sign in", func(t *testing.T) {
		const tokenURL = "https://github.com/login/oauth/access_token"
		const userURL = "https://api.github.com/user"

		t.Run("sends the code with the client ID and the client secret of the App to GitHub, and gives the viewer whose login GitHub gives for the user token, which expires with the user token", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answer(tokenURL, http.StatusOK, "user_token.json", nil).
					answer(userURL, http.StatusOK, "user.json", nil)

				viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")

				require.NoError(t, err)
				require.Equal(t, "octocat", viewer.Login)
				time.Sleep(8*time.Hour - time.Second)
				require.False(t, viewer.Expired())
				time.Sleep(time.Second)
				require.True(t, viewer.Expired())
				require.Equal(t, []string{tokenURL, userURL}, gitHub.requests)
				require.Equal(t, url.Values{"client_id": {"Iv23liQx7pT2wZr9KmNa"}, "client_secret": {"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f"}, "code": {"a1b2c3"}}, gitHub.forms[0])
				require.Equal(t, "application/x-www-form-urlencoded", gitHub.headers[0].Get("Content-Type"))
				require.Equal(t, "application/json", gitHub.headers[0].Get("Accept"))
				require.Empty(t, gitHub.headers[0].Get("Authorization"))
				require.Equal(t, "Bearer ghu_16C7e42F292c6912E7710c838347Ae178B4a", gitHub.headers[1].Get("Authorization"))
			})
		})

		t.Run("a user token that does not expire gives a viewer that does not expire", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answer(tokenURL, http.StatusOK, "user_token_without_expiry.json", nil).
					answer(userURL, http.StatusOK, "user.json", nil)

				viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")

				require.NoError(t, err)
				require.Equal(t, "octocat", viewer.Login)
				time.Sleep(9 * time.Hour)
				require.False(t, viewer.Expired())
			})
		})

		refusals := []struct {
			name     string
			token    answer
			user     *answer
			message  string
			requests []string
		}{
			{
				name:     "a code that GitHub refuses, because it is used, or older than 10 minutes, or of another App,",
				token:    answer{status: http.StatusOK, file: "bad_verification_code.json"},
				message:  "github.com refused the code of the sign-in: The code passed is incorrect or expired.",
				requests: []string{tokenURL},
			},
			{
				name:     "an answer to the code with another status than 200",
				token:    answer{status: http.StatusServiceUnavailable, body: []byte("<html><body><h1>503 Service Unavailable</h1></body></html>")},
				message:  "github.com answered 503: Service Unavailable",
				requests: []string{tokenURL},
			},
			{
				name:     "an answer to the code without a user token",
				token:    answer{status: http.StatusOK, body: []byte(`{"scope":"","token_type":"bearer"}`)},
				message:  "github.com answered without a user token",
				requests: []string{tokenURL},
			},
			{
				name:     "a user token that GitHub refuses when the server reads the login",
				token:    answer{status: http.StatusOK, file: "user_token.json"},
				user:     &answer{status: http.StatusUnauthorized, file: "bad_credentials.json"},
				message:  "github.com refused the user token: Bad credentials",
				requests: []string{tokenURL, userURL},
			},
			{
				name:     "a refusal with no message when the server reads the login",
				token:    answer{status: http.StatusOK, file: "user_token.json"},
				user:     &answer{status: http.StatusBadGateway, body: []byte("<html><body><h1>502 Bad Gateway</h1></body></html>")},
				message:  "github.com answered 502: Bad Gateway",
				requests: []string{tokenURL, userURL},
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" gives the error of GitHub and no viewer", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				gitHub.answers[tokenURL] = refusal.token
				if refusal.user != nil {
					gitHub.answers[userURL] = *refusal.user
				}

				viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")

				require.EqualError(t, err, refusal.message)
				require.Nil(t, viewer)
				require.Equal(t, refusal.requests, gitHub.requests)
			})
		}

		t.Run("a rate limit when the server reads the login gives the error of GitHub and no viewer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(tokenURL, http.StatusOK, "user_token.json", nil).
				answer(userURL, http.StatusForbidden, "rate_limit.json", http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})

			viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.EqualError(t, err, "the user token used up a rate limit of GitHub, which resets at 06:30:00 UTC")
			require.Nil(t, viewer)
		})

		t.Run("an answer to the code that is not JSON gives the error of its decode", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[tokenURL] = answer{status: http.StatusOK, body: []byte("access_token=ghu_16C7e42F292c6912E7710c838347Ae178B4a&token_type=bearer")}

			viewer, err := wholeApp().SignIn(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.ErrorContains(t, err, "read the answer of github.com to the code of the sign-in")
			require.Nil(t, viewer)
		})

		t.Run("a GitHub that the server cannot reach gives the error of the connection, without the client secret", func(t *testing.T) {
			unreachable := &http.Client{Transport: failedConnection{}}

			viewer, err := wholeApp().SignIn(context.Background(), unreachable, "a1b2c3")

			require.EqualError(t, err, "the server cannot reach github.com: dial tcp 140.82.112.6:443: connect: connection refused")
			require.Nil(t, viewer)
		})
	})

	t.Run("client", func(t *testing.T) {
		const tokenURL = "https://api.github.com/app/installations/51234567/access_tokens"
		const repositoryURL = "https://api.github.com/repos/octo-org/payments"
		payments := github.Repository{ID: 2020202, InstallationID: 51234567, Owner: "octo-org", Name: "payments"}

		t.Run("each read of a repository carries an installation token that GitHub gave the App for the installation of that repository", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(repositoryURL, http.StatusOK, "repository.json", nil)
			gitHub.answers[tokenURL] = installationToken(t, "ghs_16C7e42F292c6912E7710c838347Ae178B4a", time.Now().Add(time.Hour))
			client, err := app.Client(gitHub.httpClient(), payments)
			require.NoError(t, err)

			branch, err := client.DefaultBranch(context.Background())

			require.NoError(t, err)
			require.Equal(t, "trunk", branch)
			require.Equal(t, []string{tokenURL, repositoryURL}, gitHub.requests)
			require.Equal(t, "Bearer ghs_16C7e42F292c6912E7710c838347Ae178B4a", gitHub.headers[1].Get("Authorization"))
		})

		t.Run("the App asks GitHub for the installation token with a token that its private key signed and that names the App", func(t *testing.T) {
			app, publicKey := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(repositoryURL, http.StatusOK, "repository.json", nil)
			gitHub.answers[tokenURL] = installationToken(t, "ghs_16C7e42F292c6912E7710c838347Ae178B4a", time.Now().Add(time.Hour))
			client, err := app.Client(gitHub.httpClient(), payments)
			require.NoError(t, err)

			_, err = client.DefaultBranch(context.Background())

			require.NoError(t, err)
			signed, found := strings.CutPrefix(gitHub.headers[0].Get("Authorization"), "Bearer ")
			require.True(t, found)
			require.Equal(t, "1042117", issuerOfSignedToken(t, signed, publicKey))
		})

		t.Run("one installation token serves every read until a minute before it expires, and then the App gets a new one", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := newFakeGitHub(t).answer(repositoryURL, http.StatusOK, "repository.json", nil)
				gitHub.answers[tokenURL] = installationToken(t, "ghs_first", time.Now().Add(time.Hour))
				client, err := app.Client(gitHub.httpClient(), payments)
				require.NoError(t, err)

				_, err = client.DefaultBranch(context.Background())
				require.NoError(t, err)
				_, err = client.DefaultBranch(context.Background())
				require.NoError(t, err)
				time.Sleep(59 * time.Minute)
				_, err = client.DefaultBranch(context.Background())
				require.NoError(t, err)
				time.Sleep(time.Second)
				gitHub.answers[tokenURL] = installationToken(t, "ghs_second", time.Now().Add(time.Hour))
				_, err = client.DefaultBranch(context.Background())
				require.NoError(t, err)

				require.Equal(t, []string{tokenURL, repositoryURL, repositoryURL, repositoryURL, tokenURL, repositoryURL}, gitHub.requests)
				var tokens []string
				for _, header := range gitHub.headers {
					tokens = append(tokens, header.Get("Authorization"))
				}
				require.Equal(t, []string{"Bearer ghs_first", "Bearer ghs_first", "Bearer ghs_first", "Bearer ghs_second"}, []string{tokens[1], tokens[2], tokens[3], tokens[5]})
			})
		})

		t.Run("a read that GitHub sends on to another host, or to an address that is not https, carries no installation token", func(t *testing.T) {
			for _, elsewhere := range []string{"https://codeload.github.com/octo-org/payments", "http://api.github.com/repos/octo-org/payments"} {
				t.Run(elsewhere, func(t *testing.T) {
					app, _ := appWithPrivateKey(t)
					gitHub := newFakeGitHub(t).
						answer(repositoryURL, http.StatusFound, "", http.Header{"Location": {elsewhere}}).
						answer(elsewhere, http.StatusOK, "repository.json", nil)
					gitHub.answers[tokenURL] = installationToken(t, "ghs_16C7e42F292c6912E7710c838347Ae178B4a", time.Now().Add(time.Hour))
					client, err := app.Client(gitHub.httpClient(), payments)
					require.NoError(t, err)

					branch, err := client.DefaultBranch(context.Background())

					require.NoError(t, err)
					require.Equal(t, "trunk", branch)
					require.Equal(t, []string{tokenURL, repositoryURL, elsewhere}, gitHub.requests)
					require.Equal(t, "Bearer ghs_16C7e42F292c6912E7710c838347Ae178B4a", gitHub.headers[1].Get("Authorization"))
					require.Empty(t, gitHub.headers[2].Get("Authorization"))
				})
			}
		})

		t.Run("an HTTP client with no transport of its own sends the reads and the request for the token through the default transport of Go", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(repositoryURL, http.StatusOK, "repository.json", nil)
			gitHub.answers[tokenURL] = installationToken(t, "ghs_16C7e42F292c6912E7710c838347Ae178B4a", time.Now().Add(time.Hour))
			defaultTransport := http.DefaultTransport
			http.DefaultTransport = gitHub
			t.Cleanup(func() { http.DefaultTransport = defaultTransport })
			client, err := app.Client(&http.Client{}, payments)
			require.NoError(t, err)

			branch, err := client.DefaultBranch(context.Background())

			require.NoError(t, err)
			require.Equal(t, "trunk", branch)
			require.Equal(t, []string{tokenURL, repositoryURL}, gitHub.requests)
		})

		t.Run("a private key that does not parse gives an error that says so, without the key", func(t *testing.T) {
			app := wholeApp()
			app.PrivateKey = "-----BEGIN RSA PRIVATE KEY-----\nbm90IGEga2V5IG9mIHRoZSBBcHA=\n-----END RSA PRIVATE KEY-----\n"
			gitHub := newFakeGitHub(t)

			client, err := app.Client(gitHub.httpClient(), payments)

			require.Nil(t, client)
			require.ErrorContains(t, err, "the private key of the App 1042117 does not parse")
			require.NotContains(t, err.Error(), "bm90IGEga2V5IG9mIHRoZSBBcHA")
			require.Empty(t, gitHub.requests)
		})

		failures := map[string]answer{
			"a refusal of GitHub, for example for an installation that was removed,": {status: http.StatusNotFound, file: "not_found.json"},
			"a request that does not reach GitHub":                                   {err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")},
			"an answer that is not JSON":                                             {status: http.StatusCreated, body: []byte("<html>")},
		}
		for name, failure := range failures {
			t.Run(name+" for an installation token gives an error that names the installation, and the client reads nothing", func(t *testing.T) {
				app, _ := appWithPrivateKey(t)
				gitHub := newFakeGitHub(t)
				gitHub.answers[tokenURL] = failure
				client, err := app.Client(gitHub.httpClient(), payments)
				require.NoError(t, err)

				branch, err := client.DefaultBranch(context.Background())

				require.Empty(t, branch)
				require.ErrorContains(t, err, "the App cannot get an installation token for the installation 51234567")
				require.Equal(t, []string{tokenURL}, gitHub.requests)
			})
		}

		t.Run("a refusal of GitHub to give an installation token leaves no answer of GitHub open", func(t *testing.T) {
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(tokenURL, http.StatusForbidden, "rate_limit.json", http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			client, err := app.Client(gitHub.httpClient(), payments)
			require.NoError(t, err)

			_, err = client.DefaultBranch(context.Background())

			require.Error(t, err)
			require.Zero(t, gitHub.openAnswers())
		})
	})

	t.Run("webhook", func(t *testing.T) {
		t.Run("a private key that does not parse gives an error that names the App, without the key, and GitHub gets no request", func(t *testing.T) {
			app := wholeApp()
			app.PrivateKey = "-----BEGIN RSA PRIVATE KEY-----\nbm90IGEga2V5IG9mIHRoZSBBcHA=\n-----END RSA PRIVATE KEY-----\n"
			gitHub := newFakeGitHub(t)

			webhook, err := app.Webhook(gitHub.httpClient())

			require.Nil(t, webhook)
			require.ErrorContains(t, err, "the private key of the App 1042117 does not parse")
			require.NotContains(t, err.Error(), "bm90IGEga2V5IG9mIHRoZSBBcHA")
			require.Empty(t, gitHub.requests)
		})

		t.Run("an HTTP client with no transport of its own sends the reads through the default transport of Go", func(t *testing.T) {
			const triesURL = "https://api.github.com/app/hook/deliveries?per_page=100"
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).answer(triesURL, http.StatusOK, "delivery_tries_page_2.json", nil)
			defaultTransport := http.DefaultTransport
			http.DefaultTransport = gitHub
			t.Cleanup(func() { http.DefaultTransport = defaultTransport })
			webhook, err := app.Webhook(&http.Client{})
			require.NoError(t, err)

			failed, err := webhook.FailedDeliveries(context.Background(), time.Date(2026, 11, 24, 3, 10, 0, 0, time.UTC))

			require.NoError(t, err)
			require.Len(t, failed, 1)
			require.Equal(t, []string{triesURL}, gitHub.requests)
		})
	})

	t.Run("installations", func(t *testing.T) {
		t.Run("a private key that does not parse gives an error that names the App, without the key, and GitHub gets no request", func(t *testing.T) {
			app := wholeApp()
			app.PrivateKey = "-----BEGIN RSA PRIVATE KEY-----\nbm90IGEga2V5IG9mIHRoZSBBcHA=\n-----END RSA PRIVATE KEY-----\n"
			gitHub := newFakeGitHub(t)

			installations, err := app.Installations(gitHub.httpClient())

			require.Nil(t, installations)
			require.ErrorContains(t, err, "the private key of the App 1042117 does not parse")
			require.NotContains(t, err.Error(), "bm90IGEga2V5IG9mIHRoZSBBcHA")
			require.Empty(t, gitHub.requests)
		})

		t.Run("an HTTP client with no transport of its own sends the reads and the request for each installation token through the default transport of Go", func(t *testing.T) {
			const installationsURL = "https://api.github.com/app/installations?per_page=100"
			const tokenURL = "https://api.github.com/app/installations/51234567/access_tokens"
			const repositoriesURL = "https://api.github.com/installation/repositories?per_page=100"
			app, _ := appWithPrivateKey(t)
			gitHub := newFakeGitHub(t).
				answer(installationsURL, http.StatusOK, "app_installations_page_1.json", nil).
				answerFor("ghs_org", repositoriesURL, http.StatusOK, "installation_repositories_page_2.json", nil)
			gitHub.answers[tokenURL] = installationToken(t, "ghs_org", time.Now().Add(time.Hour))
			defaultTransport := http.DefaultTransport
			http.DefaultTransport = gitHub
			t.Cleanup(func() { http.DefaultTransport = defaultTransport })
			installations, err := app.Installations(&http.Client{})
			require.NoError(t, err)

			listed, err := installations.List(context.Background())

			require.NoError(t, err)
			require.Equal(t, []github.Installation{{ID: 51234567, Account: "octo-org", Repositories: []github.Repository{
				{ID: 70001251, InstallationID: 51234567, Owner: "octo-org", Name: "api"},
			}}}, listed)
			require.Equal(t, []string{installationsURL, tokenURL, repositoriesURL}, gitHub.requests)
		})
	})

	t.Run("sign-in address", func(t *testing.T) {
		t.Run("is the authorize page of GitHub with the client ID of the App, the return address and the state", func(t *testing.T) {
			app := github.App{ClientID: "Iv23liQx7pT2wZr9KmNa"}

			address := app.SignInAddress("https://board.example.com:8443/signin/done", "QFA2NQIOXTOMHCLSBCVKNXKYVO")

			require.Equal(t, "https://github.com/login/oauth/authorize?client_id=Iv23liQx7pT2wZr9KmNa&redirect_uri=https%3A%2F%2Fboard.example.com%3A8443%2Fsignin%2Fdone&state=QFA2NQIOXTOMHCLSBCVKNXKYVO", address)
		})
	})
}

func wholeApp() github.App {
	return github.App{ID: 1042117, Slug: "gh-pipeline-board-example-com", ClientID: "Iv23liQx7pT2wZr9KmNa", ClientSecret: "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", WebhookSecret: "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0", PrivateKey: "private key of the test App"}
}

func appWithPrivateKey(t *testing.T) (github.App, *rsa.PublicKey) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	app := wholeApp()
	app.PrivateKey = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	return app, &key.PublicKey
}

func installationToken(t *testing.T, token string, expiresAt time.Time) answer {
	body, err := json.Marshal(map[string]string{"token": token, "expires_at": expiresAt.UTC().Format(time.RFC3339)})
	require.NoError(t, err)
	return answer{status: http.StatusCreated, body: body}
}

func issuerOfSignedToken(t *testing.T, signed string, publicKey *rsa.PublicKey) string {
	parts := strings.Split(signed, ".")
	require.Len(t, parts, 3)
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	require.NoError(t, rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature), "the private key of the App did not sign the token")

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims struct {
		Issuer string `json:"iss"`
	}
	require.NoError(t, json.Unmarshal(payload, &claims))
	return claims.Issuer
}
