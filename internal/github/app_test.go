//go:build unit

package github_test

import (
	"context"
	"net/http"
	"net/url"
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

		t.Run("an answer without all the credentials of the App gives an error", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers["https://api.github.com/app-manifests/a1b2c3/conversions"] = answer{status: http.StatusCreated, body: []byte(`{"id":1042117,"slug":"gh-pipeline-board-example-com","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":null,"pem":"private key of the test App"}`)}

			app, err := github.CompleteManifest(context.Background(), gitHub.httpClient(), "a1b2c3")

			require.EqualError(t, err, "github.com answered without all the credentials of the App")
			require.Equal(t, github.App{}, app)
		})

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
		t.Run("an App with an ID, a client ID, a client secret, a webhook secret and a private key has all its credentials", func(t *testing.T) {
			require.True(t, wholeApp().HasAllCredentials())
		})

		missing := map[string]func(app *github.App){
			"an ID":            func(app *github.App) { app.ID = 0 },
			"a client ID":      func(app *github.App) { app.ClientID = "" },
			"a client secret":  func(app *github.App) { app.ClientSecret = "" },
			"a webhook secret": func(app *github.App) { app.WebhookSecret = "" },
			"a private key":    func(app *github.App) { app.PrivateKey = "" },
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

	t.Run("sign-in address", func(t *testing.T) {
		t.Run("is the authorize page of GitHub with the client ID of the App, the return address and the state", func(t *testing.T) {
			app := github.App{ClientID: "Iv23liQx7pT2wZr9KmNa"}

			address := app.SignInAddress("https://board.example.com:8443/signin/done", "QFA2NQIOXTOMHCLSBCVKNXKYVO")

			require.Equal(t, "https://github.com/login/oauth/authorize?client_id=Iv23liQx7pT2wZr9KmNa&redirect_uri=https%3A%2F%2Fboard.example.com%3A8443%2Fsignin%2Fdone&state=QFA2NQIOXTOMHCLSBCVKNXKYVO", address)
		})
	})
}

func wholeApp() github.App {
	return github.App{ID: 1042117, ClientID: "Iv23liQx7pT2wZr9KmNa", ClientSecret: "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", WebhookSecret: "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0", PrivateKey: "private key of the test App"}
}
