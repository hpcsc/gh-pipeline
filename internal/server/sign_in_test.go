//go:build unit

package server_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestSignIn(t *testing.T) {
	t.Run("send to GitHub", func(t *testing.T) {
		t.Run("sends the browser to the authorize page of GitHub with the client ID of the App, the return address under the public address, and a random state that the server also puts in a cookie of that browser, for one hour, on the sign-in paths", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com:8443")

			response := get(board, "/signin?page=%2Fsetup")

			require.Equal(t, http.StatusSeeOther, response.Code)
			location, err := url.Parse(response.Header().Get("Location"))
			require.NoError(t, err)
			state := location.Query().Get("state")
			require.Regexp(t, `^[A-Z2-7]{26}$`, state)
			require.Equal(t, "https://github.com/login/oauth/authorize?client_id=Iv23liQx7pT2wZr9KmNa&redirect_uri=https%3A%2F%2Fboard.example.com%3A8443%2Fsignin%2Fdone&state="+state, location.String())
			cookie := stateCookie(t, response)
			require.Equal(t, http.Cookie{Name: "gh_pipeline_signin_state_" + state, Value: cookie.Value, Path: "/signin", MaxAge: 3600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: cookie.Raw}, *cookie)
		})

		t.Run("each sign-in gets another state", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com")

			first, _ := sendToGitHub(t, board, "")
			second, _ := sendToGitHub(t, board, "")

			require.NotEqual(t, first, second)
		})

		t.Run("before the setup ends, sends the browser to the setup page and gives no state", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := get(board, "/signin")

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/setup", response.Header().Get("Location"))
			require.Empty(t, response.Result().Cookies())
		})
	})

	t.Run("return from GitHub", func(t *testing.T) {
		t.Run("a return with the state of the cookie of this browser gets a user token for the code and the login of the viewer, and starts a sign-in that opens the pages of the board", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			state, cookie := sendToGitHub(t, board, "/setup")

			response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, []string{"POST https://github.com/login/oauth/access_token", "GET https://api.github.com/user"}, gitHub.requests())
			page := getAs(board, "/setup", cookieNamed(t, response, "gh_pipeline_signin"))
			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "gh-pipeline board.example.com")
		})

		t.Run("each sign-in gets a new random value of at least 32 bytes, in a cookie that is HttpOnly, Secure and SameSite=Lax, for the path /", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			first := signIn(t, board, "a1b2c3")
			second := signIn(t, board, "a1b2c3")

			require.NotEqual(t, first.Value, second.Value)
			value, err := base64.RawURLEncoding.DecodeString(first.Value)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(value), 32)
			require.Equal(t, http.Cookie{Name: "gh_pipeline_signin", Value: first.Value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: first.Raw}, *first)
		})

		t.Run("the return ends the state cookie", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			state, cookie := sendToGitHub(t, board, "")

			response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

			ended := cookieNamed(t, response, "gh_pipeline_signin_state_"+state)
			require.Equal(t, http.Cookie{Name: "gh_pipeline_signin_state_" + state, Path: "/signin", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: ended.Raw}, *ended)
		})

		t.Run("two sign-ins that overlap in one browser both start a sign-in", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerSignIn("d4e5f6", "ghu_octocat", "octocat"), io.Discard)
			browser := newBrowser(t)
			firstState := authorizeState(t, browser.get(board, "/signin?page=%2Fsetup"))
			secondState := authorizeState(t, browser.get(board, "/signin?page=%2F"))

			first := browser.get(board, "/signin/done?"+url.Values{"code": {"a1b2c3"}, "state": {firstState}}.Encode())
			second := browser.get(board, "/signin/done?"+url.Values{"code": {"d4e5f6"}, "state": {secondState}}.Encode())

			require.Equal(t, "https://board.example.com/setup", first.Header().Get("Location"))
			require.Equal(t, "https://board.example.com/", second.Header().Get("Location"))
		})

		t.Run("a new sign-in in a browser ends the sign-in that the browser held before", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerSignIn("d4e5f6", "ghu_octocat", "octocat"), io.Discard)
			before := signIn(t, board, "a1b2c3")
			state, cookie := sendToGitHub(t, board, "")

			response := returnToSignIn(board, url.Values{"code": {"d4e5f6"}, "state": {state}}, cookie, before)

			require.Equal(t, http.StatusSeeOther, getAs(board, "/setup", before).Code)
			require.Equal(t, http.StatusOK, getAs(board, "/setup", cookieNamed(t, response, "gh_pipeline_signin")).Code)
		})

		pages := []struct {
			name     string
			page     string
			location string
		}{
			{name: "a path of the board", page: "/setup", location: "https://board.example.com/setup"},
			{name: "a path with an escaped slash", page: "/repositories/octo-org/pay%2Fments", location: "https://board.example.com/repositories/octo-org/pay%2Fments"},
			{name: "no path", page: "", location: "https://board.example.com/"},
			{name: "an address of another host with no scheme", page: "//evil.example.com/setup", location: "https://board.example.com/"},
			{name: "an address of another host", page: "https://evil.example.com/setup", location: "https://board.example.com/"},
			{name: "a scheme with a path", page: "https:/setup", location: "https://board.example.com/"},
			{name: "a path that does not start with a slash", page: "evil.example.com/setup", location: "https://board.example.com/"},
			{name: "a path that does not parse", page: "/%zz", location: "https://board.example.com/"},
		}
		for _, page := range pages {
			t.Run("after a sign-in that asked for "+page.name+", the browser goes to "+page.location, func(t *testing.T) {
				board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
				state, cookie := sendToGitHub(t, board, page.page)

				response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

				require.Equal(t, http.StatusSeeOther, response.Code)
				require.Equal(t, page.location, response.Header().Get("Location"))
			})
		}

		t.Run("a GET of a page with no sign-in comes back to that page after the sign-in", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			asked := get(board, "/setup")
			require.Equal(t, http.StatusSeeOther, asked.Code)
			signInPage, err := url.Parse(asked.Header().Get("Location"))
			require.NoError(t, err)
			state, cookie := sendToGitHub(t, board, signInPage.Query().Get("page"))

			response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

			require.Equal(t, "https://board.example.com/setup", response.Header().Get("Location"))
		})

		refused := []struct {
			name     string
			query    func(state string) url.Values
			cookie   func(issued *http.Cookie) *http.Cookie
			status   int
			message  string
			requests []string
		}{
			{
				name:    "a return with no state",
				query:   func(string) url.Values { return url.Values{"code": {"a1b2c3"}} },
				cookie:  func(issued *http.Cookie) *http.Cookie { return issued },
				status:  http.StatusBadRequest,
				message: "does not come from a sign-in that this browser started in the last hour",
			},
			{
				name: "a return with a state that is not the one of the cookie",
				query: func(string) url.Values {
					return url.Values{"code": {"a1b2c3"}, "state": {"QQQQQQQQQQQQQQQQQQQQQQQQQQ"}}
				},
				cookie:  func(issued *http.Cookie) *http.Cookie { return issued },
				status:  http.StatusBadRequest,
				message: "does not come from a sign-in that this browser started in the last hour",
			},
			{
				name:    "a return with the state but no state cookie",
				query:   func(state string) url.Values { return url.Values{"code": {"a1b2c3"}, "state": {state}} },
				cookie:  func(*http.Cookie) *http.Cookie { return nil },
				status:  http.StatusBadRequest,
				message: "does not come from a sign-in that this browser started in the last hour",
			},
			{
				name:    "a return with no state and a state cookie with no state",
				query:   func(string) url.Values { return url.Values{"code": {"a1b2c3"}} },
				cookie:  func(*http.Cookie) *http.Cookie { return &http.Cookie{Name: "gh_pipeline_signin_state_", Value: ""} },
				status:  http.StatusBadRequest,
				message: "does not come from a sign-in that this browser started in the last hour",
			},
			{
				name: "a return with an error from GitHub, because the viewer cancelled,",
				query: func(state string) url.Values {
					return url.Values{"error": {"access_denied"}, "error_description": {"The user has denied your application access."}, "state": {state}}
				},
				cookie:  func(issued *http.Cookie) *http.Cookie { return issued },
				status:  http.StatusBadRequest,
				message: "GitHub did not sign you in: The user has denied your application access.",
			},
			{
				name:    "a return with no code",
				query:   func(state string) url.Values { return url.Values{"state": {state}} },
				cookie:  func(issued *http.Cookie) *http.Cookie { return issued },
				status:  http.StatusBadRequest,
				message: "This return from GitHub has no code",
			},
			{
				name:     "a return whose code GitHub answers with another status than 200",
				query:    func(state string) url.Values { return url.Values{"code": {"j1k2l3"}, "state": {state}} },
				cookie:   func(issued *http.Cookie) *http.Cookie { return issued },
				status:   http.StatusBadGateway,
				message:  "GitHub did not sign you in: github.com answered 503: Service Unavailable",
				requests: []string{"POST https://github.com/login/oauth/access_token"},
			},
			{
				name:     "a return whose code GitHub answers without a user token",
				query:    func(state string) url.Values { return url.Values{"code": {"m4n5o6"}, "state": {state}} },
				cookie:   func(issued *http.Cookie) *http.Cookie { return issued },
				status:   http.StatusBadGateway,
				message:  "GitHub did not sign you in: github.com answered without a user token",
				requests: []string{"POST https://github.com/login/oauth/access_token"},
			},
			{
				name:     "a return whose user token GitHub refuses when the server reads the login",
				query:    func(state string) url.Values { return url.Values{"code": {"p7q8r9"}, "state": {state}} },
				cookie:   func(issued *http.Cookie) *http.Cookie { return issued },
				status:   http.StatusBadGateway,
				message:  "GitHub did not sign you in: github.com refused the user token: Bad credentials",
				requests: []string{"POST https://github.com/login/oauth/access_token", "GET https://api.github.com/user"},
			},
			{
				name:     "a return with a code that GitHub refuses",
				query:    func(state string) url.Values { return url.Values{"code": {"d4e5f6"}, "state": {state}} },
				cookie:   func(issued *http.Cookie) *http.Cookie { return issued },
				status:   http.StatusBadGateway,
				message:  "GitHub did not sign you in: github.com refused the code of the sign-in: The code passed is incorrect or expired.",
				requests: []string{"POST https://github.com/login/oauth/access_token"},
			},
		}
		for _, refusal := range refused {
			t.Run(refusal.name+" starts no sign-in, and shows a message with a link to sign in again", func(t *testing.T) {
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answer("POST https://github.com/login/oauth/access_token code=d4e5f6", http.StatusOK, `{"error":"bad_verification_code","error_description":"The code passed is incorrect or expired."}`).
					answer("POST https://github.com/login/oauth/access_token code=j1k2l3", http.StatusServiceUnavailable, "<html><body><h1>503 Service Unavailable</h1></body></html>").
					answer("POST https://github.com/login/oauth/access_token code=m4n5o6", http.StatusOK, `{"scope":"","token_type":"bearer"}`).
					answer("POST https://github.com/login/oauth/access_token code=p7q8r9", http.StatusOK, `{"access_token":"ghu_refused","expires_in":28800,"scope":"","token_type":"bearer"}`).
					answer("GET https://api.github.com/user Bearer ghu_refused", http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				state, cookie := sendToGitHub(t, board, "/setup")

				response := returnToSignIn(board, refusal.query(state), refusal.cookie(cookie))

				require.Equal(t, refusal.status, response.Code)
				require.Contains(t, response.Body.String(), refusal.message)
				require.Contains(t, response.Body.String(), `href="https://board.example.com/signin"`)
				require.Equal(t, refusal.requests, gitHub.requests())
				require.NotContains(t, cookieNames(response), "gh_pipeline_signin")
			})
		}

		t.Run("a GitHub that does not answer gets a message after 10 seconds, half of the grace of a stop, and starts no sign-in", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat")
				gitHub.hang = true
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				state, cookie := sendToGitHub(t, board, "")
				started := time.Now()

				response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

				require.Equal(t, 10*time.Second, time.Since(started))
				require.Equal(t, http.StatusBadGateway, response.Code)
				require.Contains(t, response.Body.String(), "GitHub did not sign you in")
				require.NotContains(t, cookieNames(response), "gh_pipeline_signin")
			})
		})

		t.Run("before the setup ends, a return sends the browser to the setup page and starts no sign-in", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {"QFA2NQIOXTOMHCLSBCVKNXKYVO"}})

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/setup", response.Header().Get("Location"))
			require.NotContains(t, cookieNames(response), "gh_pipeline_signin")
		})

		t.Run("no page, no log line and no file holds the user token", func(t *testing.T) {
			var log bytes.Buffer
			dataFolder := t.TempDir()
			board := boardAfterSetupWith(t, dataFolder, newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), &log)
			state, cookie := sendToGitHub(t, board, "/setup")
			signedIn := returnToSignIn(board, url.Values{"code": {"a1b2c3"}, "state": {state}}, cookie)

			pages := signedIn.Body.String() + signedIn.Header().Get("Location") + getAs(board, "/setup", cookieNamed(t, signedIn, "gh_pipeline_signin")).Body.String()

			require.Contains(t, pages, "gh-pipeline board.example.com")
			require.NotContains(t, pages, "ghu_octocat")
			require.NotContains(t, log.String(), "ghu_octocat")
			for _, name := range fileNames(t, dataFolder) {
				content, err := os.ReadFile(filepath.Join(dataFolder, name))
				require.NoError(t, err)
				require.NotContains(t, string(content), "ghu_octocat")
			}
		})
	})

	t.Run("list", func(t *testing.T) {
		t.Run("a refusal of GitHub other than a refusal of the user token shows a message, and no repository", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
		})

		t.Run("when GitHub refuses the user token of a sign-in, the sign-in ends, and the browser goes to /signin, with no page in the answer", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")

			page := getAs(board, "/", viewer)

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2F", page.Header().Get("Location"))
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
			require.Equal(t, -1, cookieNamed(t, page, "gh_pipeline_signin").MaxAge)
			require.Equal(t, http.StatusSeeOther, getAs(board, "/setup", viewer).Code)
		})

		t.Run("when GitHub refuses the user token of the viewer of a stream of updates, the sign-in ends, and the stream gets 401 and does not go to /signin", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answerSignIn("a1b2c3", "ghu_octocat", "octocat").
					answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusUnauthorized, `{"message":"Bad credentials","status":"401"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")

				answer := getAs(board, "/repositories/octo-org/payments/updates", viewer)

				require.Equal(t, http.StatusUnauthorized, answer.Code)
				require.Contains(t, answer.Body.String(), "Sign in to the board with GitHub first.")
				require.NotContains(t, answer.Body.String(), "The board has no repository")
				require.Empty(t, answer.Header().Get("Location"))
				require.Equal(t, []string{"gh_pipeline_signin"}, cookieNames(answer))
				require.Equal(t, -1, cookieNamed(t, answer, "gh_pipeline_signin").MaxAge)
				gitHub.answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
				page := getAs(board, "/repositories/octo-org/payments", viewer)
				require.Equal(t, http.StatusSeeOther, page.Code)
				require.Equal(t, "https://board.example.com/signin?page=%2Frepositories%2Focto-org%2Fpayments", page.Header().Get("Location"))
			})
		})

		t.Run("two viewers who can read different repositories of one installation each see only their own", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerSignIn("d4e5f6", "ghu_hubot", "hubot").
				answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}}).
				answerInstallations("ghu_hubot", installation{id: 51234567, repositories: []string{"octo-org/api"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			octocat := signIn(t, board, "a1b2c3")
			hubot := signIn(t, board, "d4e5f6")

			octocatPage := getAs(board, "/", octocat).Body.String()
			hubotPage := getAs(board, "/", hubot).Body.String()

			require.Contains(t, octocatPage, "octo-org/payments")
			require.NotContains(t, octocatPage, "octo-org/api")
			require.Contains(t, hubotPage, "octo-org/api")
			require.NotContains(t, hubotPage, "octo-org/payments")
		})

		t.Run("a GitHub that does not answer the list shows a message after 10 seconds, half of the grace of a stop", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				gitHub.hang = true
				started := time.Now()

				page := getAs(board, "/", viewer)

				require.Equal(t, 10*time.Second, time.Since(started))
				require.Equal(t, http.StatusBadGateway, page.Code)
				require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub")
			})
		})

		t.Run("a page in the 10 minutes after the list was read shows the same list with no call to GitHub, and a page after that reads the list again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234590, repositories: []string{"octocat/dotfiles"}})
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				getAs(board, "/", viewer)
				gitHub.answerInstallations("ghu_octocat", installation{id: 51234590, repositories: []string{"octocat/dotfiles", "octocat/hello-world"}})
				time.Sleep(10*time.Minute - time.Second)

				kept := getAs(board, "/", viewer)
				time.Sleep(time.Second)
				readAgain := getAs(board, "/", viewer)

				require.Contains(t, kept.Body.String(), "octocat/dotfiles")
				require.NotContains(t, kept.Body.String(), "octocat/hello-world")
				require.Contains(t, readAgain.Body.String(), "octocat/hello-world")
				require.Equal(t, 2, requestCount(gitHub, "GET https://api.github.com/user/installations?per_page=100"))
			})
		})

		t.Run("a list that GitHub refused is read again on the next page", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
			viewer := signIn(t, board, "a1b2c3")
			getAs(board, "/", viewer)
			gitHub.answerInstallations("ghu_octocat", installation{id: 51234590, repositories: []string{"octocat/dotfiles"}})

			page := getAs(board, "/", viewer)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octocat/dotfiles")
		})
		t.Run("a stream ends at its next line after the list of its viewer, which the board reads again after 10 minutes, no longer holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
				defer stream.close(t)
				synctest.Wait()
				gitHub.answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/ledger"}})
				listReadAgainAt := time.Now().Add(10 * time.Minute)

				time.Sleep(10*time.Minute + 15*time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(listReadAgainAt), line.text)
				}
			})
		})

		lateAnswers := map[string]struct {
			status int
			body   string
		}{
			"refuses the user token of the viewer":        {status: http.StatusUnauthorized, body: `{"message":"Bad credentials","status":"401"}`},
			"cannot list the installations of the viewer": {status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration","status":"403"}`},
		}
		for name, answer := range lateAnswers {
			t.Run("a stream ends at its next line after GitHub, when the board reads the list of the viewer again after 10 minutes, "+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installation{id: 51234567, repositories: []string{"octo-org/payments"}})
					board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
					stream := openStream(board, "/repositories/octo-org/payments/updates", signIn(t, board, "a1b2c3"))
					defer stream.close(t)
					synctest.Wait()
					gitHub.answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", answer.status, answer.body)
					listReadAgainAt := time.Now().Add(10 * time.Minute)

					time.Sleep(10*time.Minute + 15*time.Second)
					synctest.Wait()

					require.True(t, stream.ended())
					for _, line := range stream.lines() {
						require.True(t, line.at.Before(listReadAgainAt), line.text)
					}
				})
			})
		}

	})

	t.Run("ask to sign in", func(t *testing.T) {
		t.Run("a request for a stream of updates with no sign-in gets 401, sets no cookie and does not go to /signin, also with a sign-in cookie whose value is not the value of a sign-in", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, _ := boardWithPayments(t, t.TempDir())
				answers := map[string]*httptest.ResponseRecorder{
					"no cookie":            get(board, "/repositories/octo-org/payments/updates"),
					"a cookie of no value": getAs(board, "/repositories/octo-org/payments/updates", &http.Cookie{Name: "gh_pipeline_signin", Value: "bm90LXRoZS12YWx1ZS1vZi1hLXNpZ24taW4tb2YtdGhpcy1ib2FyZA"}),
				}

				for name, answer := range answers {
					require.Equal(t, http.StatusUnauthorized, answer.Code, name)
					require.Empty(t, answer.Header().Get("Location"), name)
					require.Empty(t, answer.Result().Cookies(), name)
					require.NotContains(t, answer.Body.String(), "event:", name)
				}
			})
		})
	})

	t.Run("sign out", func(t *testing.T) {
		t.Run("ends the sign-in: the value of its cookie opens no page after that", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			viewer := signIn(t, board, "a1b2c3")

			response := signOut(board, viewer)

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), "You signed out of the board")
			require.Contains(t, response.Body.String(), `href="https://board.example.com/signin"`)
			page := getAs(board, "/setup", viewer)
			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Fsetup", page.Header().Get("Location"))
		})

		t.Run("ends the cookie of the sign-in in the browser", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)

			response := signOut(board, signIn(t, board, "a1b2c3"))

			ended := cookieNamed(t, response, "gh_pipeline_signin")
			require.Equal(t, http.Cookie{Name: "gh_pipeline_signin", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: ended.Raw}, *ended)
		})

		t.Run("ends only the sign-in of its cookie", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerSignIn("d4e5f6", "ghu_hubot", "hubot"), io.Discard)
			octocat := signIn(t, board, "a1b2c3")
			hubot := signIn(t, board, "d4e5f6")

			signOut(board, octocat)

			require.Equal(t, http.StatusOK, getAs(board, "/setup", hubot).Code)
		})
		t.Run("a stream ends at its next line after its viewer signs out, and sends nothing after the sign-out", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)
				synctest.Wait()
				signedOutAt := time.Now()

				require.Equal(t, http.StatusOK, signOut(board, viewer).Code)
				time.Sleep(30 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(signedOutAt) || line.at.Equal(signedOutAt), line.text)
				}
			})
		})

	})

	t.Run("expiry", func(t *testing.T) {
		t.Run("a sign-in opens pages until its user token expires", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answer("POST https://github.com/login/oauth/access_token code=a1b2c3", http.StatusOK, `{"access_token":"ghu_octocat","expires_in":28800,"scope":"","token_type":"bearer"}`).
					answer("GET https://api.github.com/user Bearer ghu_octocat", http.StatusOK, `{"login":"octocat","type":"User"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				time.Sleep(8*time.Hour - time.Second)

				page := getAs(board, "/setup", viewer)

				require.Equal(t, http.StatusOK, page.Code)
			})
		})

		t.Run("a sign-in whose user token has expired opens no page, and the next GET goes to /signin", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answer("POST https://github.com/login/oauth/access_token code=a1b2c3", http.StatusOK, `{"access_token":"ghu_octocat","expires_in":28800,"scope":"","token_type":"bearer"}`).
					answer("GET https://api.github.com/user Bearer ghu_octocat", http.StatusOK, `{"login":"octocat","type":"User"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				time.Sleep(8 * time.Hour)

				page := getAs(board, "/setup", viewer)

				require.Equal(t, http.StatusSeeOther, page.Code)
				require.Equal(t, "https://board.example.com/signin?page=%2Fsetup", page.Header().Get("Location"))
			})
		})

		t.Run("a sign-in whose user token does not expire opens pages after 8 hours", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := newFakeGitHub().
					answer("POST https://github.com/login/oauth/access_token code=a1b2c3", http.StatusOK, `{"access_token":"ghu_octocat","scope":"","token_type":"bearer"}`).
					answer("GET https://api.github.com/user Bearer ghu_octocat", http.StatusOK, `{"login":"octocat","type":"User"}`)
				board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)
				viewer := signIn(t, board, "a1b2c3")
				time.Sleep(9 * time.Hour)

				page := getAs(board, "/setup", viewer)

				require.Equal(t, http.StatusOK, page.Code)
			})
		})

		t.Run("a stream of updates ends at its next line after the user token of its viewer expires, and sends nothing after the expiry", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board, viewer := boardWithPayments(t, t.TempDir())
				expiresAt := time.Now().Add(28800 * time.Second)
				stream := openStream(board, "/repositories/octo-org/payments/updates", viewer)
				defer stream.close(t)

				time.Sleep(time.Until(expiresAt) - time.Second)
				synctest.Wait()
				require.False(t, stream.ended())
				time.Sleep(31 * time.Second)
				synctest.Wait()

				require.True(t, stream.ended())
				for _, line := range stream.lines() {
					require.True(t, line.at.Before(expiresAt), line.text)
				}
			})
		})
	})

	t.Run("restart", func(t *testing.T) {
		t.Run("after a restart of the server, no sign-in opens a page", func(t *testing.T) {
			dataFolder := t.TempDir()
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat")
			first := boardAfterSetupWith(t, dataFolder, gitHub, io.Discard)
			viewer := signIn(t, first, "a1b2c3")
			restarted, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.DiscardHandler), HTTPClient: gitHub.httpClient()})
			require.NoError(t, err)

			page := getAs(restarted, "/setup", viewer)

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Fsetup", page.Header().Get("Location"))
		})
	})
}

func boardAfterSetupAt(t *testing.T, publicAddress string) *server.Server {
	dataFolder := t.TempDir()
	writeCredentials(t, dataFolder, wholeCredentials, 0o600)
	board, err := newBoard(t, config(dataFolder, publicAddress))
	require.NoError(t, err)
	return board
}

func boardAfterSetupWith(t *testing.T, dataFolder string, gitHub *fakeGitHub, log io.Writer) *server.Server {
	writeCredentials(t, dataFolder, wholeCredentials, 0o600)
	board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(log, nil)), HTTPClient: gitHub.httpClient()})
	require.NoError(t, err)
	return board
}

func sendToGitHub(t *testing.T, board *server.Server, page string) (string, *http.Cookie) {
	target := "/signin"
	if page != "" {
		target += "?" + url.Values{"page": {page}}.Encode()
	}
	response := get(board, target)
	require.Equal(t, http.StatusSeeOther, response.Code)
	return authorizeState(t, response), stateCookie(t, response)
}

func authorizeState(t *testing.T, response *httptest.ResponseRecorder) string {
	authorize, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	return authorize.Query().Get("state")
}

func returnToSignIn(board *server.Server, query url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/signin/done?"+query.Encode(), nil)
	for _, cookie := range cookies {
		if cookie != nil {
			request.AddCookie(cookie)
		}
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func signIn(t *testing.T, board *server.Server, code string) *http.Cookie {
	state, cookie := sendToGitHub(t, board, "")
	response := returnToSignIn(board, url.Values{"code": {code}, "state": {state}}, cookie)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	return cookieNamed(t, response, "gh_pipeline_signin")
}

func signOut(board *server.Server, signIn *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/signout", nil)
	request.AddCookie(signIn)
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func getAs(board *server.Server, target string, signIn *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request.AddCookie(signIn)
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func cookieNamed(t *testing.T, response *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	require.Fail(t, "the response sets no cookie "+name)
	return nil
}

func cookieNames(response *httptest.ResponseRecorder) []string {
	var names []string
	for _, cookie := range response.Result().Cookies() {
		names = append(names, cookie.Name)
	}
	return names
}

type browser struct {
	t   *testing.T
	jar *cookiejar.Jar
}

func newBrowser(t *testing.T) *browser {
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &browser{t: t, jar: jar}
}

func (b *browser) get(board *server.Server, target string) *httptest.ResponseRecorder {
	address, err := url.Parse("https://board.example.com" + target)
	require.NoError(b.t, err)
	request := httptest.NewRequest(http.MethodGet, target, nil)
	for _, cookie := range b.jar.Cookies(address) {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	b.jar.SetCookies(address, response.Result().Cookies())
	return response
}
