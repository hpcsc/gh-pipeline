//go:build unit

package server_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestSetup(t *testing.T) {
	t.Run("setup link", func(t *testing.T) {
		t.Run("the server writes to its log the setup link: the setup page at the public address with a random value", func(t *testing.T) {
			var log bytes.Buffer

			_, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}})

			require.NoError(t, err)
			require.Regexp(t, `setup_link=https://board.example.com/setup/[A-Z2-7]{26}\n`, log.String())
		})

		t.Run("the value of the setup link changes at each start", func(t *testing.T) {
			dataFolder := t.TempDir()

			_, first := startBoard(t, dataFolder)
			_, second := startBoard(t, dataFolder)

			require.NotEqual(t, first, second)
		})
	})

	t.Run("page", func(t *testing.T) {
		t.Run("without the value of the setup link the page says to open the setup link from the server log, and has no button", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := get(board, "/setup")

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), "open the setup link that the server wrote to its log")
			require.NotContains(t, response.Body.String(), "Create the GitHub App")
		})

		t.Run("with a value that is not the value of the setup link the page says to open the setup link from the server log, and has no button", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := get(board, "/setup/AAAAAAAAAAAAAAAAAAAAAAAAAA")

			require.Contains(t, response.Body.String(), "open the setup link that the server wrote to its log")
			require.NotContains(t, response.Body.String(), "Create the GitHub App")
		})

		t.Run("with the value of the setup link the page has one button that sends to the setup link, and a field for the organization that owns the App", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := get(board, path(t, setupLink))

			require.Equal(t, http.StatusOK, response.Code)
			require.Equal(t, 1, strings.Count(response.Body.String(), "<button"))
			require.Contains(t, response.Body.String(), "Create the GitHub App")
			require.Contains(t, response.Body.String(), "Organization that owns the App")
			require.Equal(t, []string{setupLink}, formAddresses(response.Body.String()))
		})

		t.Run("asks the browser not to send the address of the page to other sites, and not to show the page in a frame", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := get(board, path(t, setupLink))

			require.Equal(t, "no-referrer", response.Header().Get("Referrer-Policy"))
			require.Contains(t, response.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
		})
	})

	t.Run("button", func(t *testing.T) {
		t.Run("with no organization sends the manifest to the form of GitHub for the account of the person who clicks, with the state that the server gives this browser", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, "")

			require.Equal(t, http.StatusOK, response.Code)
			state := stateCookie(t, response)
			require.Equal(t, []string{"https://github.com/settings/apps/new?state=" + state.Value}, formAddresses(response.Body.String()))
		})

		t.Run("with an organization sends the manifest to the form of GitHub for that organization", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, " octo-org ")

			state := stateCookie(t, response)
			require.Equal(t, []string{"https://github.com/organizations/octo-org/settings/apps/new?state=" + state.Value}, formAddresses(response.Body.String()))
		})

		t.Run("the state is a random value that only this browser gets, for one hour, and only on the return paths of the setup", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			first := stateCookie(t, send(board, setupLink, ""))
			second := stateCookie(t, send(board, setupLink, ""))

			require.Regexp(t, `^[A-Z2-7]{26}$`, first.Value)
			require.NotEqual(t, first.Value, second.Value)
			require.Equal(t, http.Cookie{Name: first.Name, Value: first.Value, Path: "/setup", MaxAge: 3600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: first.Raw}, *first)
		})

		t.Run("the manifest that the button sends returns to the public address", func(t *testing.T) {
			board, setupLink := startBoardAt(t, t.TempDir(), "https://board.example.com:8443")

			response := send(board, setupLink, "")

			manifest := sentManifest(t, response.Body.String())
			require.Equal(t, "https://board.example.com:8443/setup/done", manifest["redirect_url"])
			require.Equal(t, map[string]any{"url": "https://board.example.com:8443/webhooks", "active": true}, manifest["hook_attributes"])
			require.Equal(t, []any{"https://board.example.com:8443/signin/done"}, manifest["callback_urls"])
			require.Equal(t, "https://board.example.com:8443/", manifest["setup_url"])
		})

		t.Run("in the poll mode the manifest that the button sends has the webhook turned off and no events, and the name, the permissions and the returns of the webhooks mode", func(t *testing.T) {
			withWebhooks, webhooksLink := startBoard(t, t.TempDir())
			polling, pollingLink := startPollingBoardWith(t, t.TempDir(), newFakeGitHub())

			webhooksManifest := sentManifest(t, send(withWebhooks, webhooksLink, "").Body.String())
			pollManifest := sentManifest(t, send(polling, pollingLink, "").Body.String())

			require.Equal(t, map[string]any{"url": "https://board.example.com/webhooks", "active": false}, pollManifest["hook_attributes"])
			require.NotContains(t, pollManifest, "default_events")
			require.Equal(t, []any{"workflow_run", "workflow_job", "push", "deployment_status", "pull_request"}, webhooksManifest["default_events"])
			delete(webhooksManifest, "hook_attributes")
			delete(webhooksManifest, "default_events")
			delete(pollManifest, "hook_attributes")
			require.Equal(t, webhooksManifest, pollManifest)
		})

		t.Run("the page that sends the manifest submits it with a script that its content security policy allows", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, "")

			script := regexp.MustCompile(`<script>([^<]*)</script>`).FindStringSubmatch(response.Body.String())
			require.Len(t, script, 2)
			hash := sha256.Sum256([]byte(script[1]))
			require.Contains(t, response.Header().Get("Content-Security-Policy"), "script-src 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'")
			require.Contains(t, script[1], `getElementById("manifest").submit()`)
		})

		t.Run("an organization with a character that GitHub does not allow in an account name is refused, and nothing goes to GitHub", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, "octo-org/../settings")

			require.Equal(t, http.StatusBadRequest, response.Code)
			require.Contains(t, html.UnescapeString(response.Body.String()), `the organization "octo-org/../settings" is not the name of a GitHub account`)
			require.Equal(t, []string{setupLink}, formAddresses(response.Body.String()))
			require.Equal(t, "octo-org/../settings", fieldValue(t, response.Body.String(), "organization"))
			require.Empty(t, response.Result().Cookies())
		})

		t.Run("without the value of the setup link nothing goes to GitHub", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := send(board, "https://board.example.com/setup/AAAAAAAAAAAAAAAAAAAAAAAAAA", "")

			require.Equal(t, http.StatusForbidden, response.Code)
			require.Contains(t, response.Body.String(), "open the setup link that the server wrote to its log")
			require.Empty(t, formAddresses(response.Body.String()))
			require.Empty(t, response.Result().Cookies())
		})

		t.Run("the button after the setup ended, for a signed-in viewer, sends nothing to GitHub and says that the setup has ended", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest).answerSignIn("d4e5f6", "ghu_octocat", "octocat")
			board, setupLink := startBoardWith(t, t.TempDir(), gitHub)
			state := stateCookie(t, send(board, setupLink, ""))
			require.Equal(t, http.StatusOK, returnFromGitHub(board, "a1b2c3", state.Value, state).Code)
			viewer := signIn(t, board, "d4e5f6")
			sentBefore := len(gitHub.requests())

			response := sendAs(board, viewer, setupLink, "")

			require.Equal(t, http.StatusConflict, response.Code)
			require.Contains(t, response.Body.String(), "The setup of the board has ended")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(response.Body.String()))
			require.Empty(t, response.Result().Cookies())
			require.Len(t, gitHub.requests(), sentBefore)
		})

		t.Run("a click while a return from GitHub is in progress waits for the return, and then sends nothing to GitHub", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			gitHub.arrived, gitHub.release = make(chan struct{}, 1), make(chan struct{})
			board, setupLink := startBoardWith(t, t.TempDir(), gitHub)
			state := stateCookie(t, send(board, setupLink, ""))
			returned := make(chan int, 1)
			go func() { returned <- returnFromGitHub(board, "a1b2c3", state.Value, state).Code }()
			within(t, gitHub.arrived)
			clicked := make(chan *httptest.ResponseRecorder, 1)

			go func() { clicked <- send(board, setupLink, "") }()
			time.Sleep(100 * time.Millisecond)
			close(gitHub.release)

			require.Equal(t, http.StatusOK, <-returned)
			click := <-clicked
			require.Equal(t, http.StatusUnauthorized, click.Code)
			require.Empty(t, formAddresses(click.Body.String()))
		})
		t.Run("a form of up to 4 KiB is read", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, strings.Repeat("a", 4000))

			require.Equal(t, http.StatusOK, response.Code)
			require.Len(t, formAddresses(response.Body.String()), 1)
		})

		t.Run("a form larger than 4 KiB is refused, and nothing goes to GitHub", func(t *testing.T) {
			board, setupLink := startBoard(t, t.TempDir())

			response := send(board, setupLink, strings.Repeat("a", 4100))

			require.Equal(t, http.StatusBadRequest, response.Code)
			require.Contains(t, response.Body.String(), "The server cannot read the form of the button")
			require.Empty(t, formAddresses(response.Body.String()))
			require.Empty(t, response.Result().Cookies())
		})

		t.Run("a click without the value of the setup link reads no form", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())
			body := &countingReader{reader: strings.NewReader(url.Values{"organization": {"octo-org"}}.Encode())}
			request := httptest.NewRequest(http.MethodPost, "/setup/AAAAAAAAAAAAAAAAAAAAAAAAAA", body)
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response := httptest.NewRecorder()

			board.ServeHTTP(response, request)

			require.Equal(t, http.StatusForbidden, response.Code)
			require.Zero(t, body.read)
		})
	})

	t.Run("return from GitHub", func(t *testing.T) {
		t.Run("a return with the state that the server gave this browser sends the code to GitHub and writes the credentials of the App to app.json in the data folder, with mode 0600", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, gitHub)
			state := stateCookie(t, send(board, setupLink, ""))

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusOK, response.Code)
			require.Equal(t, []string{"POST https://api.github.com/app-manifests/a1b2c3/conversions"}, gitHub.requests())
			info, err := os.Stat(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode())
			require.Equal(t, map[string]any{
				"id":             float64(1042117),
				"slug":           "gh-pipeline-board-example-com",
				"name":           "gh-pipeline board.example.com",
				"owner":          "octo-org",
				"client_id":      "Iv23liQx7pT2wZr9KmNa",
				"client_secret":  "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
				"webhook_secret": "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0",
				"private_key":    "private key of the test App",
			}, credentials(t, dataFolder))
			require.Equal(t, []string{"app.json"}, filesOtherThanTheStore(t, dataFolder))
		})

		t.Run("after the write the page of the return shows the name of the App, the account that owns it and the link that installs it, and has no button", func(t *testing.T) {
			board, setupLink := startBoardWith(t, t.TempDir(), answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			state := stateCookie(t, send(board, setupLink, ""))

			page := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "gh-pipeline board.example.com")
			require.Contains(t, page.Body.String(), "octo-org")
			require.Contains(t, page.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
			require.NotContains(t, page.Body.String(), "<button")
		})

		for _, mode := range []struct {
			name string
			poll bool
		}{{name: "with webhooks", poll: false}, {name: "in the poll mode", poll: true}} {
			t.Run(mode.name+", no page and no log line holds the client secret, the webhook secret or the private key", func(t *testing.T) {
				var log bytes.Buffer
				gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest).answerSignIn("d4e5f6", "ghu_octocat", "octocat")
				board, err := newBoard(t, server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: gitHub.httpClient(), Poll: mode.poll})
				require.NoError(t, err)
				setupLink := setupLinkInLog.FindStringSubmatch(log.String())[1]
				state := stateCookie(t, send(board, setupLink, ""))
				returned := returnFromGitHub(board, "a1b2c3", state.Value, state).Body.String()

				setupPage := getAs(board, "/setup", signIn(t, board, "d4e5f6")).Body.String()

				pages := returned + setupPage
				require.Contains(t, setupPage, "gh-pipeline board.example.com")
				require.Contains(t, log.String(), "gh-pipeline board.example.com")
				for _, secret := range []string{"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0", "private key of the test App"} {
					require.NotContains(t, pages, secret)
					require.NotContains(t, log.String(), secret)
				}
			})
		}

		t.Run("in the poll mode, a return with an App that has no webhook secret ends the setup: the server writes app.json with mode 0600, and the page shows the App and the link that installs it", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appWithNoWebhookSecret).answerSignIn("d4e5f6", "ghu_octocat", "octocat")
			dataFolder := t.TempDir()
			board, setupLink := startPollingBoardWith(t, dataFolder, gitHub)
			state := stateCookie(t, send(board, setupLink, ""))

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), "gh-pipeline board.example.com")
			require.Contains(t, response.Body.String(), "octo-org")
			require.Contains(t, response.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
			info, err := os.Stat(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode())
			require.Equal(t, map[string]any{
				"id":             float64(1042117),
				"slug":           "gh-pipeline-board-example-com",
				"name":           "gh-pipeline board.example.com",
				"owner":          "octo-org",
				"client_id":      "Iv23liQx7pT2wZr9KmNa",
				"client_secret":  "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
				"webhook_secret": "",
				"private_key":    "private key of the test App",
			}, credentials(t, dataFolder))
			setupPage := getAs(board, "/setup", signIn(t, board, "d4e5f6"))
			require.Contains(t, setupPage.Body.String(), "gh-pipeline board.example.com")
			require.NotContains(t, setupPage.Body.String(), "Create the GitHub App")
		})

		t.Run("with webhooks, a return with an App that has no webhook secret writes no file, does not end the setup, and the page says that the App has no webhook secret and that GitHub keeps the App", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appWithNoWebhookSecret))
			state := stateCookie(t, send(board, setupLink, ""))

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusBadGateway, response.Code)
			require.Contains(t, response.Body.String(), "GitHub gave the App no webhook secret")
			require.Contains(t, response.Body.String(), "GitHub keeps the App that it created until you delete it")
			require.Contains(t, response.Body.String(), "start the setup again")
			require.Empty(t, filesOtherThanTheStore(t, dataFolder))
			require.Contains(t, get(board, path(t, setupLink)).Body.String(), "Create the GitHub App")
		})

		t.Run("a browser that leaves during the call to GitHub still gets its App kept, because GitHub gives the credentials of a code only one time", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			state := stateCookie(t, send(board, setupLink, ""))
			left, leave := context.WithCancel(context.Background())
			leave()
			request := httptest.NewRequestWithContext(left, http.MethodGet, "/setup/done?code=a1b2c3&state="+state.Value, nil)
			request.AddCookie(state)

			board.ServeHTTP(httptest.NewRecorder(), request)

			require.FileExists(t, filepath.Join(dataFolder, "app.json"))
		})

		refused := []struct {
			name  string
			state func(issued *http.Cookie) (query string, cookie *http.Cookie)
			code  string
		}{
			{
				name:  "a return with no state",
				state: func(issued *http.Cookie) (string, *http.Cookie) { return "", issued },
				code:  "a1b2c3",
			},
			{
				name: "a return with a state that the server did not give",
				state: func(issued *http.Cookie) (string, *http.Cookie) {
					return "QQQQQQQQQQQQQQQQQQQQQQQQQQ", &http.Cookie{Name: issued.Name, Value: "QQQQQQQQQQQQQQQQQQQQQQQQQQ"}
				},
				code: "a1b2c3",
			},
			{
				name:  "a return with the state that the server gave another browser",
				state: func(issued *http.Cookie) (string, *http.Cookie) { return issued.Value, nil },
				code:  "a1b2c3",
			},
			{
				name: "a return whose browser holds another state",
				state: func(issued *http.Cookie) (string, *http.Cookie) {
					return issued.Value, &http.Cookie{Name: issued.Name, Value: "QQQQQQQQQQQQQQQQQQQQQQQQQQ"}
				},
				code: "a1b2c3",
			},
			{
				name:  "a return with no code",
				state: func(issued *http.Cookie) (string, *http.Cookie) { return issued.Value, issued },
				code:  "",
			},
		}
		for _, refusal := range refused {
			t.Run(refusal.name+" changes no file, sends nothing to GitHub and shows a message", func(t *testing.T) {
				gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
				dataFolder := t.TempDir()
				board, setupLink := startBoardWith(t, dataFolder, gitHub)
				state, cookie := refusal.state(stateCookie(t, send(board, setupLink, "")))

				response := returnFromGitHub(board, refusal.code, state, cookie)

				require.Equal(t, http.StatusBadRequest, response.Code)
				require.Contains(t, response.Body.String(), "does not come from the button that this browser clicked in the last hour")
				require.Contains(t, response.Body.String(), "start the setup again")
				require.Empty(t, gitHub.requests())
				require.Empty(t, filesOtherThanTheStore(t, dataFolder))
			})
		}

		t.Run("a return with a state that the server gave more than an hour ago changes no file and shows a message", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
				dataFolder := t.TempDir()
				board, setupLink := startBoardWith(t, dataFolder, gitHub)
				state := stateCookie(t, send(board, setupLink, ""))
				time.Sleep(time.Hour + time.Second)

				response := returnFromGitHub(board, "a1b2c3", state.Value, state)

				require.Equal(t, http.StatusBadRequest, response.Code)
				require.Empty(t, gitHub.requests())
				require.Empty(t, filesOtherThanTheStore(t, dataFolder))
			})
		})

		t.Run("a return with a state that the server gave exactly an hour ago sends the code to GitHub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
				state := stateCookie(t, send(board, setupLink, ""))
				time.Sleep(time.Hour)

				response := returnFromGitHub(board, "a1b2c3", state.Value, state)

				require.Equal(t, http.StatusOK, response.Code)
				require.FileExists(t, filepath.Join(dataFolder, "app.json"))
			})
		})

		t.Run("a state counts for one return only", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
			board, setupLink := startBoardWith(t, t.TempDir(), gitHub)
			state := stateCookie(t, send(board, setupLink, ""))
			returnFromGitHub(board, "a1b2c3", state.Value, state)

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusBadRequest, response.Code)
			require.Len(t, gitHub.requests(), 1)
		})

		t.Run("a return with the state but without its cookie leaves the state to the browser that holds the cookie", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			state := stateCookie(t, send(board, setupLink, ""))
			refused := returnFromGitHub(board, "a1b2c3", state.Value, nil)

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusBadRequest, refused.Code)
			require.Equal(t, http.StatusOK, response.Code)
			require.FileExists(t, filepath.Join(dataFolder, "app.json"))
		})

		t.Run("two returns at the same time send one code to GitHub and write one App, and the second says that the setup has ended or goes to /signin", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			gitHub.arrived, gitHub.release = make(chan struct{}, 2), make(chan struct{})
			board, setupLink := startBoardWith(t, t.TempDir(), gitHub)
			first := stateCookie(t, send(board, setupLink, ""))
			second := stateCookie(t, send(board, setupLink, ""))
			codes := make(chan int, 2)

			for _, state := range []*http.Cookie{first, second} {
				go func() { codes <- returnFromGitHub(board, "a1b2c3", state.Value, state).Code }()
			}
			within(t, gitHub.arrived)
			time.Sleep(100 * time.Millisecond)
			close(gitHub.release)

			answers := []int{<-codes, <-codes}
			slices.Sort(answers)
			require.Equal(t, http.StatusOK, answers[0])
			require.Contains(t, []int{http.StatusSeeOther, http.StatusConflict}, answers[1])
			require.Len(t, gitHub.requests(), 1)
		})

		t.Run("a GitHub that does not answer gets a message after 10 seconds, half of the grace of a stop, and writes no file", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
				gitHub.hang = true
				dataFolder := t.TempDir()
				board, setupLink := startBoardWith(t, dataFolder, gitHub)
				state := stateCookie(t, send(board, setupLink, ""))
				started := time.Now()

				response := returnFromGitHub(board, "a1b2c3", state.Value, state)

				require.Equal(t, 10*time.Second, time.Since(started))
				require.Equal(t, http.StatusBadGateway, response.Code)
				require.Contains(t, response.Body.String(), "GitHub keeps the App that it created until you delete it")
				require.Contains(t, response.Body.String(), "start the setup again")
				require.Empty(t, filesOtherThanTheStore(t, dataFolder))
			})
		})

		withoutAPrivateKey := `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":{"login":"octo-org"},"client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0"}`
		boardsOfEachMode := map[string]func(t *testing.T, dataFolder string, gitHub *fakeGitHub) (*server.Server, string){
			"with webhooks":    startBoardWith,
			"in the poll mode": startPollingBoardWith,
		}
		for mode, startBoardOfTheMode := range boardsOfEachMode {
			t.Run(mode+", an answer of GitHub without all the credentials of the App writes no file, the setup does not end, and the page says that GitHub keeps the App", func(t *testing.T) {
				dataFolder := t.TempDir()
				board, setupLink := startBoardOfTheMode(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, withoutAPrivateKey))
				state := stateCookie(t, send(board, setupLink, ""))

				response := returnFromGitHub(board, "a1b2c3", state.Value, state)

				require.Equal(t, http.StatusBadGateway, response.Code)
				require.Contains(t, response.Body.String(), "github.com answered without all the credentials of the App")
				require.Contains(t, response.Body.String(), "GitHub keeps the App that it created until you delete it")
				require.Empty(t, filesOtherThanTheStore(t, dataFolder))
				require.Contains(t, get(board, path(t, setupLink)).Body.String(), "Create the GitHub App")
			})
		}

		t.Run("a code that GitHub refuses writes no file, and the message gives the status code and the message of GitHub and says to start the setup again", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, gitHub)
			state := stateCookie(t, send(board, setupLink, ""))

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusBadGateway, response.Code)
			require.Contains(t, response.Body.String(), "github.com answered 404: Not Found")
			require.Contains(t, response.Body.String(), "GitHub keeps the App that it created until you delete it")
			require.Contains(t, response.Body.String(), "start the setup again")
			require.NotContains(t, response.Body.String(), "repository")
			require.Empty(t, filesOtherThanTheStore(t, dataFolder))
		})

		t.Run("a return after the setup ended, with no sign-in, goes to /signin, changes no file and sends nothing to GitHub", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest)
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, gitHub)
			first := stateCookie(t, send(board, setupLink, ""))
			second := stateCookie(t, send(board, setupLink, ""))
			returnFromGitHub(board, "a1b2c3", first.Value, first)
			written, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)

			response := returnFromGitHub(board, "d4e5f6", second.Value, second)

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/signin?page=%2Fsetup%2Fdone", response.Header().Get("Location"))
			require.Len(t, gitHub.requests(), 1)
			unchanged, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)
			require.Equal(t, written, unchanged)
		})

		t.Run("a return after the setup ended, for a signed-in viewer, changes no file, and says that the setup has ended and that GitHub keeps the App of this return", func(t *testing.T) {
			gitHub := answerCode("a1b2c3", http.StatusCreated, appFromManifest).answerSignIn("g7h8i9", "ghu_octocat", "octocat")
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, gitHub)
			first := stateCookie(t, send(board, setupLink, ""))
			second := stateCookie(t, send(board, setupLink, ""))
			returnFromGitHub(board, "a1b2c3", first.Value, first)
			viewer := signIn(t, board, "g7h8i9")
			written, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)

			response := returnFromGitHub(board, "d4e5f6", second.Value, second, viewer)

			require.Equal(t, http.StatusConflict, response.Code)
			require.Contains(t, response.Body.String(), "The setup of the board has ended")
			require.Contains(t, response.Body.String(), "GitHub keeps the App that this return created until you delete it")
			require.NotContains(t, gitHub.requests(), "POST https://api.github.com/app-manifests/d4e5f6/conversions")
			unchanged, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
			require.NoError(t, err)
			require.Equal(t, written, unchanged)
		})

		t.Run("a data folder that the server cannot write to shows a message that names the credentials file, and writes no file", func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root can write to a folder of any mode")
			}
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			state := stateCookie(t, send(board, setupLink, ""))
			require.NoError(t, os.Chmod(dataFolder, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dataFolder, 0o700) })

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusInternalServerError, response.Code)
			require.Contains(t, response.Body.String(), "the server cannot write the credentials file "+filepath.Join(dataFolder, "app.json"))
			require.Empty(t, filesOtherThanTheStore(t, dataFolder))
		})

		t.Run("a credentials file that the server cannot put in place leaves no other file in the data folder, and the setup does not end", func(t *testing.T) {
			dataFolder := t.TempDir()
			board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			state := stateCookie(t, send(board, setupLink, ""))
			require.NoError(t, os.Mkdir(filepath.Join(dataFolder, "app.json"), 0o700))

			response := returnFromGitHub(board, "a1b2c3", state.Value, state)

			require.Equal(t, http.StatusInternalServerError, response.Code)
			require.Equal(t, []string{"app.json"}, filesOtherThanTheStore(t, dataFolder))
			require.Contains(t, get(board, path(t, setupLink)).Body.String(), "Create the GitHub App")
		})
		t.Run("a second server on the same data folder keeps the App of the first setup, and its own return replaces no file", func(t *testing.T) {
			dataFolder := t.TempDir()
			otherApp := strings.ReplaceAll(strings.ReplaceAll(appFromManifest, "1042117", "1042118"), "gh-pipeline-board-example-com", "gh-pipeline-board-example-com-2")
			first, firstLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
			second, secondLink := startBoardWith(t, dataFolder, answerCode("d4e5f6", http.StatusCreated, otherApp))
			firstState := stateCookie(t, send(first, firstLink, ""))
			secondState := stateCookie(t, send(second, secondLink, ""))
			require.Equal(t, http.StatusOK, returnFromGitHub(first, "a1b2c3", firstState.Value, firstState).Code)

			response := returnFromGitHub(second, "d4e5f6", secondState.Value, secondState)

			require.Equal(t, http.StatusInternalServerError, response.Code)
			require.Contains(t, response.Body.String(), "GitHub keeps the App that it created until you delete it")
			require.Equal(t, "gh-pipeline-board-example-com", credentials(t, dataFolder)["slug"])
			require.Equal(t, []string{"app.json"}, filesOtherThanTheStore(t, dataFolder))
		})
	})

	t.Run("restart", func(t *testing.T) {
		t.Run("a server that starts on a data folder with app.json shows a signed-in viewer the name and the owner of the App from the file, and the link that installs it by its slug, with no button", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)
			viewer := signIn(t, board, "a1b2c3")

			for _, page := range []string{"/setup", "/setup/QFA2NQIOXTOMHCLSBCVKNXKYVO"} {
				response := getAs(board, page, viewer)

				require.Equal(t, http.StatusOK, response.Code)
				require.Contains(t, response.Body.String(), "gh-pipeline board.example.com")
				require.Contains(t, response.Body.String(), "octo-org")
				require.Contains(t, response.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
				require.NotContains(t, response.Body.String(), "Create the GitHub App")
			}
		})

		t.Run("the setup page after the setup shows the login of the viewer and a button that signs out", func(t *testing.T) {
			board := boardAfterSetupWith(t, t.TempDir(), newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat"), io.Discard)

			response := getAs(board, "/setup", signIn(t, board, "a1b2c3"))

			require.Contains(t, response.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(response.Body.String()))
			require.Contains(t, response.Body.String(), "Sign out")
		})

		t.Run("a server that starts after the setup writes no setup link to its log, and the value of an old setup link opens no button and sends nothing to GitHub", func(t *testing.T) {
			dataFolder := t.TempDir()
			_, oldSetupLink := completedBoard(t, dataFolder)
			var log bytes.Buffer

			board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: newFakeGitHub().answerSignIn("d4e5f6", "ghu_octocat", "octocat").httpClient()})

			require.NoError(t, err)
			require.NotContains(t, log.String(), "setup_link")
			require.Contains(t, log.String(), "gh-pipeline board.example.com")
			viewer := signIn(t, board, "d4e5f6")
			page := getAs(board, path(t, oldSetupLink), viewer)
			require.Contains(t, page.Body.String(), "gh-pipeline board.example.com")
			require.NotContains(t, page.Body.String(), "Create the GitHub App")
			sent := sendAs(board, viewer, oldSetupLink, "")
			require.Equal(t, http.StatusConflict, sent.Code)
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(sent.Body.String()))
			require.Empty(t, sent.Result().Cookies())
		})

		t.Run("a server that starts after the setup writes no secret of the credentials file to its log", func(t *testing.T) {
			dataFolder := t.TempDir()
			writeCredentials(t, dataFolder, wholeCredentials, 0o600)
			var log bytes.Buffer

			_, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}})

			require.NoError(t, err)
			require.Contains(t, log.String(), "octo-org")
			for _, secret := range []string{"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f", "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0", "private key of the test App"} {
				require.NotContains(t, log.String(), secret)
			}
		})

		t.Run("a start in the poll mode whose app.json holds no webhook secret starts the board, and POST /webhooks refuses each request with 401", func(t *testing.T) {
			dataFolder := t.TempDir()
			writeCredentials(t, dataFolder, credentialsFileWithNoWebhookSecret, 0o600)
			polling := config(dataFolder, "https://board.example.com")
			polling.Poll = true

			board, err := newBoard(t, polling)

			require.NoError(t, err)
			for name, secret := range map[string]string{"a secret that the credentials file does not hold": webhookSecretOfTheApp, "an empty secret": ""} {
				response := postDelivery(board, "72d3162e-cc78-11e3-81ab-4c9367dc0958", "ping", pingPayload, signedWith(secret, pingPayload))
				require.Equal(t, http.StatusUnauthorized, response.Code, name)
			}
			require.Empty(t, keptDeliveries(t, dataFolder))
		})
	})
}

var (
	setupLinkInLog = regexp.MustCompile(`setup_link=(\S+)`)
	formAction     = regexp.MustCompile(`<form [^>]*action="([^"]*)"`)
	inputTag       = regexp.MustCompile(`<input [^>]*>`)
	tagAttribute   = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
)

func startBoard(t *testing.T, dataFolder string) (*server.Server, string) {
	return startBoardAt(t, dataFolder, "https://board.example.com")
}

func startBoardAt(t *testing.T, dataFolder, publicAddress string) (*server.Server, string) {
	var log bytes.Buffer
	board, err := newBoard(t, server.Config{DataFolder: dataFolder, PublicAddress: publicAddress, Listen: "127.0.0.1:0", KeepRunsDays: 90, Log: slog.New(slog.NewTextHandler(&log, nil)), HTTPClient: &http.Client{}})
	require.NoError(t, err)

	found := setupLinkInLog.FindStringSubmatch(log.String())
	require.Len(t, found, 2, log.String())
	return board, found[1]
}

func get(board *server.Server, target string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	board.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
	return response
}

func send(board *server.Server, setupLink, organization string) *httptest.ResponseRecorder {
	return sendAs(board, nil, setupLink, organization)
}

func sendAs(board *server.Server, signIn *http.Cookie, setupLink, organization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, setupLink, strings.NewReader(url.Values{"organization": {organization}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if signIn != nil {
		request.AddCookie(signIn)
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func path(t *testing.T, address string) string {
	parsed, err := url.Parse(address)
	require.NoError(t, err)
	return parsed.Path
}

func formAddresses(page string) []string {
	var addresses []string
	for _, found := range formAction.FindAllStringSubmatch(page, -1) {
		addresses = append(addresses, html.UnescapeString(found[1]))
	}
	return addresses
}

func stateCookie(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	cookies := response.Result().Cookies()
	require.Len(t, cookies, 1)
	return cookies[0]
}

func sentManifest(t *testing.T, page string) map[string]any {
	var manifest map[string]any
	require.NoError(t, json.Unmarshal([]byte(fieldValue(t, page, "manifest")), &manifest))
	return manifest
}

func fieldValue(t *testing.T, page, name string) string {
	for _, tag := range inputTag.FindAllString(page, -1) {
		attributes := map[string]string{}
		for _, found := range tagAttribute.FindAllStringSubmatch(tag, -1) {
			attributes[found[1]] = html.UnescapeString(found[2])
		}
		if attributes["name"] == name {
			return attributes["value"]
		}
	}
	require.Fail(t, "the page has no field "+name, page)
	return ""
}

const appFromManifest = `{
	"id": 1042117,
	"slug": "gh-pipeline-board-example-com",
	"owner": {"login": "octo-org", "type": "Organization"},
	"name": "gh-pipeline board.example.com",
	"client_id": "Iv23liQx7pT2wZr9KmNa",
	"client_secret": "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
	"webhook_secret": "c3a1e5f7b9d2c4e6a8f0b1c3d5e7f9a2b4c6d8e0",
	"pem": "private key of the test App"
}`

const appWithNoWebhookSecret = `{
	"id": 1042117,
	"slug": "gh-pipeline-board-example-com",
	"owner": {"login": "octo-org", "type": "Organization"},
	"name": "gh-pipeline board.example.com",
	"client_id": "Iv23liQx7pT2wZr9KmNa",
	"client_secret": "5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f",
	"webhook_secret": null,
	"pem": "private key of the test App"
}`

func startBoardWith(t *testing.T, dataFolder string, gitHub *fakeGitHub) (*server.Server, string) {
	return startBoardOf(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, HTTPClient: gitHub.httpClient()})
}

func startPollingBoardWith(t *testing.T, dataFolder string, gitHub *fakeGitHub) (*server.Server, string) {
	return startBoardOf(t, server.Config{DataFolder: dataFolder, PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", KeepRunsDays: 90, HTTPClient: gitHub.httpClient(), Poll: true})
}

func startBoardOf(t *testing.T, config server.Config) (*server.Server, string) {
	var log bytes.Buffer
	config.Log = slog.New(slog.NewTextHandler(&log, nil))
	board, err := newBoard(t, config)
	require.NoError(t, err)

	found := setupLinkInLog.FindStringSubmatch(log.String())
	require.Len(t, found, 2, log.String())
	return board, found[1]
}

func completedBoard(t *testing.T, dataFolder string) (*server.Server, string) {
	board, setupLink := startBoardWith(t, dataFolder, answerCode("a1b2c3", http.StatusCreated, appFromManifest))
	state := stateCookie(t, send(board, setupLink, ""))
	response := returnFromGitHub(board, "a1b2c3", state.Value, state)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return board, setupLink
}

func returnFromGitHub(board *server.Server, code, state string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/setup/done?"+url.Values{"code": {code}, "state": {state}}.Encode(), nil)
	for _, cookie := range cookies {
		if cookie != nil {
			request.AddCookie(cookie)
		}
	}
	response := httptest.NewRecorder()
	board.ServeHTTP(response, request)
	return response
}

func credentials(t *testing.T, dataFolder string) map[string]any {
	written, err := os.ReadFile(filepath.Join(dataFolder, "app.json"))
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(written, &decoded))
	return decoded
}

func filesOtherThanTheStore(t *testing.T, dataFolder string) []string {
	var names []string
	for _, name := range fileNames(t, dataFolder) {
		if !slices.Contains([]string{"board.db", "board.db-shm", "board.db-wal"}, name) {
			names = append(names, name)
		}
	}
	return names
}

func fileNames(t *testing.T, folder string) []string {
	entries, err := os.ReadDir(folder)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

type fakeAnswer struct {
	status int
	body   string
	header http.Header
}

type installation struct {
	id           int64
	repositories []string
}

type installationOfTheApp struct {
	id           int64
	account      string
	token        string
	suspended    bool
	repositories []github.Repository
}

type rateLimitRead struct {
	at            time.Time
	authorization string
}

type fakeGitHub struct {
	arrived chan struct{}
	release chan struct{}
	hang    bool

	mu                 sync.Mutex
	answers            map[string]fakeAnswer
	received           []string
	timesLeft          []time.Duration
	toWebhook          []string
	timesLeftOfWebhook []time.Duration
	toRateLimit        []rateLimitRead
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{answers: map[string]fakeAnswer{}}
}

func answerCode(code string, status int, body string) *fakeGitHub {
	return newFakeGitHub().answer("POST https://api.github.com/app-manifests/"+code+"/conversions", status, body)
}

func (f *fakeGitHub) answer(request string, status int, body string) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[request] = fakeAnswer{status: status, body: body}
	return f
}

func (f *fakeGitHub) answerWithHeader(request string, status int, body string, header http.Header) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[request] = fakeAnswer{status: status, body: body, header: header}
	return f
}

func (f *fakeGitHub) answerInstallations(userToken string, installations ...installation) *fakeGitHub {
	var listed []map[string]any
	for _, each := range installations {
		listed = append(listed, map[string]any{"id": each.id})
		var repositories []map[string]any
		for n, fullName := range each.repositories {
			owner, name, _ := strings.Cut(fullName, "/")
			repositories = append(repositories, map[string]any{"id": each.id*100 + int64(n), "name": name, "full_name": fullName, "owner": map[string]any{"login": owner}})
		}
		f.answer(fmt.Sprintf("GET https://api.github.com/user/installations/%d/repositories?per_page=100 Bearer %s", each.id, userToken), http.StatusOK, mustJSON(map[string]any{"total_count": len(repositories), "repositories": repositories}))
	}
	return f.answer("GET https://api.github.com/user/installations?per_page=100 Bearer "+userToken, http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "installations": listed}))
}

func (f *fakeGitHub) answerInstallationsOfTheApp(installations ...installationOfTheApp) *fakeGitHub {
	listed := []map[string]any{}
	for _, each := range installations {
		if each.suspended {
			listed = append(listed, map[string]any{"id": each.id, "account": map[string]any{"login": each.account}, "suspended_at": "2026-11-27T05:12:09Z"})
			continue
		}
		listed = append(listed, map[string]any{"id": each.id, "account": map[string]any{"login": each.account}, "suspended_at": nil})
		repositories := []map[string]any{}
		for _, repository := range each.repositories {
			repositories = append(repositories, map[string]any{"id": repository.ID, "name": repository.Name, "full_name": repository.FullName(), "owner": map[string]any{"login": repository.Owner}})
		}
		f.answerInstallationToken(each.id, each.token)
		f.answer(installationRepositoriesRequest+" Bearer "+each.token, http.StatusOK, mustJSON(map[string]any{"total_count": len(repositories), "repositories": repositories}))
	}
	return f.answer(installationsOfTheAppRequest+" signed by the App", http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerSignIn(code, userToken, login string) *fakeGitHub {
	return f.
		answer("POST https://github.com/login/oauth/access_token code="+code, http.StatusOK, `{"access_token":"`+userToken+`","expires_in":28800,"scope":"","token_type":"bearer"}`).
		answer("GET https://api.github.com/user Bearer "+userToken, http.StatusOK, `{"login":"`+login+`","type":"User"}`)
}

func (f *fakeGitHub) answerInstallationToken(installationID int64, token string) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("POST https://api.github.com/app/installations/%d/access_tokens signed by the App", installationID),
		http.StatusCreated,
		mustJSON(map[string]any{"token": token, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}),
	)
}

func (f *fakeGitHub) answerRateLimit(token string, limit, remaining int, reset time.Time) *fakeGitHub {
	return f.answer(rateLimitRequest+" Bearer "+token, http.StatusOK, rateLimitJSON(limit, remaining, reset))
}

func (f *fakeGitHub) answerRateLimitWithHeader(token string, limit, remaining int, reset time.Time) *fakeGitHub {
	return f.answerWithHeader(rateLimitRequest+" Bearer "+token, http.StatusOK, rateLimitJSON(limit, remaining, reset), http.Header{
		"X-Ratelimit-Limit": {strconv.Itoa(limit)}, "X-Ratelimit-Remaining": {strconv.Itoa(remaining)}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
	})
}

func (f *fakeGitHub) answerDefaultBranch(repository github.Repository, token, branch string) *fakeGitHub {
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s Bearer %s", repository.FullName(), token),
		http.StatusOK,
		mustJSON(map[string]any{"id": repository.ID, "full_name": repository.FullName(), "default_branch": branch}),
	)
}

func (f *fakeGitHub) answerCommits(repository github.Repository, token, branch string, commits ...pipeline.Commit) *fakeGitHub {
	listed := []map[string]any{}
	for _, commit := range commits {
		listed = append(listed, map[string]any{"sha": commit.SHA, "commit": map[string]any{"message": commit.Subject + "\n\nThe body of the message."}})
	}
	return f.answer(fmt.Sprintf("GET https://api.github.com/repos/%s/commits?per_page=50&sha=%s Bearer %s", repository.FullName(), branch, token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerCommit(repository github.Repository, token string, commit pipeline.Commit) *fakeGitHub {
	return f.answerCommitOfRef(repository, token, commit.SHA, commit)
}

func (f *fakeGitHub) answerCommitOfRef(repository github.Repository, token, ref string, commit pipeline.Commit) *fakeGitHub {
	return f.answer(
		commitOfRefRequest(repository, ref)+" Bearer "+token,
		http.StatusOK,
		mustJSON(map[string]any{"sha": commit.SHA, "commit": map[string]any{"message": commit.Subject + "\n\nThe body of the message."}}),
	)
}

func (f *fakeGitHub) answerSelectedPullRequest(repository github.Repository, token string, pullRequest pipeline.SelectedPullRequest) *fakeGitHub {
	shaOfTestMerge := "c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0"
	mergeCommitSHA := shaOfTestMerge
	if pullRequest.Merged() {
		mergeCommitSHA = pullRequest.MergeCommitSHA
	}
	state := "open"
	if pullRequest.Closed {
		state = "closed"
	}
	return f.answer(selectedPullRequestRequest(repository, pullRequest.Number)+" Bearer "+token, http.StatusOK, mustJSON(map[string]any{
		"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": state,
		"head": map[string]any{"sha": pullRequest.HeadSHA}, "base": map[string]any{"ref": pullRequest.BaseBranch},
		"merged": pullRequest.Merged(), "merge_commit_sha": mergeCommitSHA,
	}))
}

func (f *fakeGitHub) answerNoCommitOfRef(repository github.Repository, token, ref string) *fakeGitHub {
	return f.answer(commitOfRefRequest(repository, ref)+" Bearer "+token, http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: `+ref+`","status":"422"}`)
}

func (f *fakeGitHub) answerCompare(repository github.Repository, token, before, after string, oldestFirst ...pipeline.Commit) *fakeGitHub {
	listed := []map[string]any{}
	for _, commit := range oldestFirst {
		parents := []map[string]any{}
		for _, parent := range commit.Parents {
			parents = append(parents, map[string]any{"sha": parent})
		}
		listed = append(listed, map[string]any{
			"sha": commit.SHA,
			"commit": map[string]any{
				"message":   commit.Subject + "\n\nThe body of the message.",
				"author":    map[string]any{"name": commit.Author, "date": commit.CommittedAt.Add(-time.Minute)},
				"committer": map[string]any{"name": "GitHub", "date": commit.CommittedAt},
			},
			"parents": parents,
		})
	}
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/compare/%s...%s Bearer %s", repository.FullName(), before, after, token),
		http.StatusOK,
		mustJSON(map[string]any{"status": "ahead", "ahead_by": len(listed), "total_commits": len(listed), "commits": listed}),
	)
}

func (f *fakeGitHub) answerEmptyRepository(repository github.Repository, token string) *fakeGitHub {
	return f.
		answerDefaultBranch(repository, token, "main").
		answer(fmt.Sprintf("GET https://api.github.com/repos/%s/commits?per_page=50&sha=main Bearer %s", repository.FullName(), token), http.StatusConflict, `{"message":"Git Repository is empty.","status":"409"}`).
		answerNoPullRequests(repository, token)
}

func (f *fakeGitHub) answerNoPullRequests(repository github.Repository, token string) *fakeGitHub {
	return f.answerOpenPullRequests(repository, token).answerMergedPullRequests(repository, token)
}

func (f *fakeGitHub) answerOpenPullRequests(repository github.Repository, token string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, map[string]any{
			"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": "open",
			"head": map[string]any{"sha": pullRequest.HeadSHA}, "merged_at": nil, "merge_commit_sha": "c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0",
		})
	}
	return f.answer(fmt.Sprintf("GET %s Bearer %s", openPullRequestsURL(repository), token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerMergedPullRequests(repository github.Repository, token string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, map[string]any{
			"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": "closed",
			"merged_at": "2026-11-20T09:20:01Z", "merge_commit_sha": pullRequest.MergeCommitSHA,
		})
	}
	return f.answer(fmt.Sprintf("GET %s Bearer %s", closedPullRequestsURL(repository), token), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerRuns(repository github.Repository, token, sha string, runs ...pipeline.Run) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(github.RunOfCommit{HeadSHA: sha, Run: run}))
		f.answerJobs(repository, token, run.ID, run.Jobs...)
	}
	return f.answer(
		fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?head_sha=%s&per_page=100 Bearer %s", repository.FullName(), sha, token),
		http.StatusOK,
		mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}),
	)
}

func (f *fakeGitHub) answerRunsOfEventSince(repository github.Repository, token, event string, since time.Time, branches ...pipeline.Branch) *fakeGitHub {
	listed := []map[string]any{}
	for n, branch := range branches {
		listed = append(listed, map[string]any{"id": 30500000 + n, "event": event, "head_branch": branch.Name, "created_at": branch.NewestRunAt})
	}
	return f.answer(runsOfEventRequest(repository, token, event, since, 1), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}))
}

func (f *fakeGitHub) answerNewestRuns(repository github.Repository, token, etag string, runs ...github.RunOfCommit) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(run))
	}
	return f.answerWithHeader(newestRunsRequest(repository, token), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerRunsInProgress(repository github.Repository, token, etag string, runs ...github.RunOfCommit) *fakeGitHub {
	listed := []map[string]any{}
	for _, run := range runs {
		listed = append(listed, runJSON(run))
	}
	return f.answerWithHeader(runsInProgressRequest(repository, token), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "workflow_runs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerJobsOf(repository github.Repository, token string, run pipeline.Run, etag string) *fakeGitHub {
	listed := []map[string]any{}
	for _, job := range run.Jobs {
		listed = append(listed, jobJSON(run.ID, run.Attempt, job))
	}
	return f.answerWithHeader(jobsRequest(repository, token, run.ID), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "jobs": listed}), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerNewestCommitOfBranch(repository github.Repository, token, branch, sha string) *fakeGitHub {
	return f.answerWithHeader(newestCommitOfBranchRequest(repository, token, branch), http.StatusOK, sha, http.Header{"Etag": {`"` + sha + `"`}})
}

func (f *fakeGitHub) answerNewestCommit(repository github.Repository, token, sha string) *fakeGitHub {
	return f.answerWithHeader(newestCommitRequest(repository, token), http.StatusOK, sha, http.Header{"Etag": {`"` + sha + `"`}})
}

func (f *fakeGitHub) answerPolledPullRequests(repository github.Repository, token, etag string, pullRequests ...pipeline.PullRequest) *fakeGitHub {
	listed := []map[string]any{}
	for _, pullRequest := range pullRequests {
		listed = append(listed, pullRequestJSON(pullRequest, "open"))
	}
	return f.answerWithHeader(polledPullRequestsRequest(repository, token), http.StatusOK, mustJSON(listed), http.Header{"Etag": {etag}})
}

func (f *fakeGitHub) answerJobs(repository github.Repository, token string, runID int64, jobs ...pipeline.Job) *fakeGitHub {
	listed := []map[string]any{}
	for _, job := range jobs {
		listed = append(listed, jobJSON(runID, 0, job))
	}
	return f.answer(
		jobsRequest(repository, token, runID),
		http.StatusOK,
		mustJSON(map[string]any{"total_count": len(listed), "jobs": listed}),
	)
}

func (f *fakeGitHub) answerWorkflowFile(repository github.Repository, token, sha, path string, file github.WorkflowFile) *fakeGitHub {
	return f.answer(
		workflowFileRequest(repository, token, sha, path),
		http.StatusOK,
		mustJSON(map[string]any{"type": "file", "path": path, "sha": file.BlobSHA, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(file.Content))}),
	)
}

func (f *fakeGitHub) answerDeployments(repository github.Repository, token string, environments []string, newestFirst ...pipeline.Deployment) *fakeGitHub {
	listed := []map[string]any{}
	for _, name := range environments {
		listed = append(listed, map[string]any{"name": name})
	}
	f.answer(environmentsRequest(repository, token), http.StatusOK, mustJSON(map[string]any{"total_count": len(listed), "environments": listed}))
	f.answer(deploymentsRequest(repository, token, ""), http.StatusOK, deploymentsJSON(newestFirst...))

	ofEnvironment := map[string][]pipeline.Deployment{}
	for _, name := range environments {
		ofEnvironment[name] = nil
	}
	for _, deployment := range newestFirst {
		ofEnvironment[deployment.Environment] = append(ofEnvironment[deployment.Environment], deployment)
		statuses := []map[string]any{}
		if deployment.Status != "" {
			status := map[string]any{"id": deployment.StatusID, "state": deployment.Status, "created_at": deployment.StatusAt.Format(time.RFC3339)}
			if deployment.JobID != 0 {
				status["log_url"] = fmt.Sprintf("https://github.com/%s/actions/runs/30435000/job/%d", repository.FullName(), deployment.JobID)
			}
			statuses = append(statuses, status)
		}
		f.answer(deploymentStatusRequest(repository, token, deployment.ID), http.StatusOK, mustJSON(statuses))
	}
	for name, deployments := range ofEnvironment {
		f.answer(deploymentsRequest(repository, token, name), http.StatusOK, deploymentsJSON(deployments...))
	}
	return f
}

func (f *fakeGitHub) answerApprovals(repository github.Repository, token, sha string, runID int64, approvals ...pipeline.Approval) *fakeGitHub {
	pending := []map[string]any{}
	reviews := []map[string]any{}
	for n, approval := range approvals {
		environment := map[string]any{"id": 161088068 + n, "name": approval.Environment}
		if approval.Review == nil {
			reviewers := []map[string]any{}
			for _, reviewer := range approval.Reviewers {
				if reviewer.Team {
					reviewers = append(reviewers, map[string]any{"type": "Team", "reviewer": map[string]any{"id": 2214, "name": reviewer.Name}})
					continue
				}
				reviewers = append(reviewers, map[string]any{"type": "User", "reviewer": map[string]any{"id": 583231, "login": reviewer.Name}})
			}
			pending = append(pending, map[string]any{"environment": environment, "reviewers": reviewers})
			continue
		}

		state := "rejected"
		if approval.Review.Approved {
			state = "approved"
		}
		reviews = append(reviews, map[string]any{"state": state, "comment": approval.Review.Comment, "user": map[string]any{"login": approval.Review.ReviewedBy}, "environments": []map[string]any{environment}})
		deployments := []map[string]any{}
		if !approval.Review.ReviewedAt.IsZero() {
			deploymentID := int64(1900 + n)
			deployments = append(deployments, map[string]any{"id": deploymentID, "environment": approval.Environment, "sha": sha})
			logURL := fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/86200950", repository.FullName(), runID)
			f.answer(reviewStatusesRequest(repository, token, deploymentID), http.StatusOK, mustJSON([]map[string]any{
				{"state": "queued", "created_at": approval.Review.ReviewedAt.Format(time.RFC3339), "log_url": logURL},
				{"state": "waiting", "created_at": approval.Review.ReviewedAt.Add(-5 * time.Minute).Format(time.RFC3339), "log_url": logURL},
			}))
		}
		f.answer(reviewDeploymentRequest(repository, token, sha, approval.Environment), http.StatusOK, mustJSON(deployments))
	}
	f.answer(pendingDeploymentsRequest(repository, token, runID), http.StatusOK, mustJSON(pending))
	return f.answer(reviewsRequest(repository, token, runID), http.StatusOK, mustJSON(reviews))
}

func (f *fakeGitHub) answerErrorAnnotations(repository github.Repository, token string, jobID int64, annotations ...pipeline.Annotation) *fakeGitHub {
	listed := []map[string]any{}
	for _, annotation := range annotations {
		listed = append(listed, map[string]any{
			"path": cmp.Or(annotation.Path, ".github"), "start_line": cmp.Or(annotation.Line, 371), "end_line": cmp.Or(annotation.Line, 371),
			"blob_href":        cmp.Or(strings.TrimSuffix(annotation.URL, fmt.Sprintf("#L%d", annotation.Line)), "https://github.com/"+repository.FullName()+"/blob/"+addRetryToPayments.SHA+"/.github"),
			"annotation_level": "failure", "title": "", "message": annotation.Message, "raw_details": "",
		})
	}
	return f.answer(errorAnnotationsRequest(repository, token, jobID), http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerJob(repository github.Repository, token string, job github.JobChange) *fakeGitHub {
	return f.answer(jobRequest(repository, token, job.Job.ID), http.StatusOK, mustJSON(jobJSON(job.RunID, job.RunAttempt, job.Job)))
}

func (f *fakeGitHub) answerRun(repository github.Repository, token string, run github.RunOfCommit) *fakeGitHub {
	return f.answer(runRequest(repository, token, run.Run.ID), http.StatusOK, mustJSON(runJSON(run)))
}

func (f *fakeGitHub) answerCommitsBehind(repository github.Repository, token, sha, branch, status string, aheadBy int, newestFirst ...pipeline.Commit) *fakeGitHub {
	listed := []map[string]any{}
	for _, commit := range slices.Backward(newestFirst) {
		listed = append(listed, map[string]any{
			"sha":    commit.SHA,
			"commit": map[string]any{"message": commit.Subject + "\n\nThe body of the message.", "author": map[string]any{"name": commit.Author}},
		})
	}
	return f.answer(commitsBehindRequest(repository, token, sha, branch), http.StatusOK, mustJSON(map[string]any{"status": status, "ahead_by": aheadBy, "commits": listed}))
}

func (f *fakeGitHub) answerTries(tries ...listedTry) *fakeGitHub {
	listed := []map[string]any{}
	for _, try := range tries {
		listed = append(listed, map[string]any{
			"id": try.id, "guid": try.deliveryID, "event": "workflow_job",
			"delivered_at": try.at.UTC().Format(time.RFC3339), "status_code": try.statusCode,
		})
	}
	return f.answer(triesRequest+" signed by the App", http.StatusOK, mustJSON(listed))
}

func (f *fakeGitHub) answerRedelivery(tries ...listedTry) *fakeGitHub {
	for _, try := range tries {
		f.answer(redeliveryRequest(try)+" signed by the App", http.StatusAccepted, `{}`)
	}
	return f
}

func (f *fakeGitHub) httpClient() *http.Client {
	return &http.Client{Transport: f}
}

func (f *fakeGitHub) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

func (f *fakeGitHub) webhookRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toWebhook
}

func (f *fakeGitHub) rateLimitReads() []rateLimitRead {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toRateLimit
}

func (f *fakeGitHub) timesLeftOfWebhookRequests() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timesLeftOfWebhook
}

func (f *fakeGitHub) timesLeftOfRequests() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timesLeft
}

func (f *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	var timeLeft time.Duration
	if deadline, set := r.Context().Deadline(); set {
		timeLeft = time.Until(deadline)
	}
	// every board with an App asks for the tries at start, and the tests of the worker, the backfill and the deletion must not see or hold that request
	forTheWebhook := strings.HasPrefix(r.URL.Path, "/app/hook/")
	// every board reads the rate limit after each minute with no other read, and a test that lists the requests of a board must not see those reads
	forTheRateLimit := r.URL.Path == "/rate_limit"
	f.mu.Lock()
	switch {
	case forTheWebhook:
		f.toWebhook = append(f.toWebhook, r.Method+" "+r.URL.String())
		f.timesLeftOfWebhook = append(f.timesLeftOfWebhook, timeLeft)
	case forTheRateLimit:
		f.toRateLimit = append(f.toRateLimit, rateLimitRead{at: time.Now(), authorization: r.Header.Get("Authorization")})
	default:
		f.received = append(f.received, r.Method+" "+r.URL.String())
		f.timesLeft = append(f.timesLeft, timeLeft)
	}
	f.mu.Unlock()
	if f.release != nil && !forTheWebhook {
		select {
		case f.arrived <- struct{}{}:
		case <-r.Context().Done():
		}
		select {
		case <-f.release:
		case <-r.Context().Done():
		}
	}
	if f.hang {
		<-r.Context().Done()
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	key := f.key(r)
	f.mu.Lock()
	found, ok := f.answers[key+" If-None-Match "+r.Header.Get("If-None-Match")]
	if !ok {
		found, ok = f.answers[key]
	}
	f.mu.Unlock()
	if ok {
		for name, values := range found.header {
			recorder.Header()[name] = values
		}
		recorder.WriteHeader(found.status)
		_, _ = recorder.WriteString(found.body)
	} else {
		recorder.WriteHeader(http.StatusNotFound)
		_, _ = recorder.WriteString(`{"message":"Not Found","status":"404"}`)
	}

	response := recorder.Result()
	response.Request = r
	return response, nil
}

func (f *fakeGitHub) key(r *http.Request) string {
	key := r.Method + " " + r.URL.String()
	if authorization := r.Header.Get("Authorization"); authorization != "" {
		if strings.HasPrefix(r.URL.Path, "/app/") {
			return key + " signed by the App"
		}
		return key + " " + authorization
	}
	if r.Body == nil {
		return key
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return key
	}
	if form, err := url.ParseQuery(string(body)); err == nil && form.Has("code") {
		return key + " code=" + form.Get("code")
	}
	return key
}

func rateLimitJSON(limit, remaining int, reset time.Time) string {
	core := map[string]any{"limit": limit, "used": limit - remaining, "remaining": remaining, "reset": reset.Unix(), "resource": "core"}
	return mustJSON(map[string]any{"resources": map[string]any{"core": core}, "rate": core})
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

type countingReader struct {
	reader io.Reader
	read   int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.read += n
	return n, err
}

const triesRequest = "GET https://api.github.com/app/hook/deliveries?per_page=100"

const (
	installationsOfTheAppRequest    = "GET https://api.github.com/app/installations?per_page=100"
	rateLimitRequest                = "GET https://api.github.com/rate_limit"
	installationRepositoriesRequest = "GET https://api.github.com/installation/repositories?per_page=100"
)

type listedTry struct {
	id         int64
	deliveryID string
	at         time.Time
	statusCode int
}

func redeliveryRequest(try listedTry) string {
	return fmt.Sprintf("POST https://api.github.com/app/hook/deliveries/%d/attempts", try.id)
}

func runJSON(run github.RunOfCommit) map[string]any {
	return map[string]any{
		"id": run.Run.ID, "display_title": run.Run.RunName, "name": run.Run.WorkflowName, "path": run.Run.WorkflowPath, "event": run.Run.Event, "status": run.Run.Status, "conclusion": run.Run.Conclusion,
		"run_attempt": run.Run.Attempt, "html_url": run.Run.URL, "head_sha": run.HeadSHA, "head_branch": run.Run.HeadBranch, "actor": map[string]any{"login": run.Run.Actor},
		"created_at": run.Run.CreatedAt, "run_started_at": run.Run.StartedAt, "updated_at": run.Run.EndedAt,
	}
}

func jobJSON(runID int64, runAttempt int, job pipeline.Job) map[string]any {
	return map[string]any{
		"id": job.ID, "run_id": runID, "run_attempt": runAttempt, "name": job.Name, "status": job.Status, "conclusion": job.Conclusion, "created_at": job.CreatedAt, "started_at": job.StartedAt, "completed_at": job.EndedAt,
		"steps": stepsJSON(job),
	}
}

func stepsJSON(job pipeline.Job) []any {
	steps := []any{}
	for number := 1; number <= job.StepCount; number++ {
		step := map[string]any{"number": number, "name": fmt.Sprintf("Run step %d", number), "status": "completed", "conclusion": "success"}
		if number == job.FailedStep.Number {
			step["name"], step["conclusion"] = job.FailedStep.Name, "failure"
		}
		steps = append(steps, step)
	}
	return steps
}

func pullRequestJSON(pullRequest pipeline.PullRequest, state string) map[string]any {
	return map[string]any{
		"number": pullRequest.Number, "title": pullRequest.Title, "html_url": pullRequest.URL, "state": state,
		"head": map[string]any{"sha": pullRequest.HeadSHA}, "merged": pullRequest.Merged(), "merge_commit_sha": cmp.Or(pullRequest.MergeCommitSHA, "c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0"),
	}
}

func newestCommitRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/commits/HEAD Bearer %s", repository.FullName(), token)
}

func newestCommitOfBranchRequest(repository github.Repository, token, branch string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/commits/heads/%s Bearer %s", repository.FullName(), branch, token)
}

func polledPullRequestsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/pulls?direction=desc&per_page=100&sort=updated&state=open Bearer %s", repository.FullName(), token)
}

func runsOfEventRequest(repository github.Repository, token, event string, since time.Time, page int) string {
	query := url.Values{"created": {">=" + since.UTC().Format(time.RFC3339)}, "event": {event}, "per_page": {"100"}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?%s Bearer %s", repository.FullName(), query.Encode(), token)
}

func newestRunsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?per_page=100 Bearer %s", repository.FullName(), token)
}

func runsInProgressRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs?per_page=100&status=in_progress Bearer %s", repository.FullName(), token)
}

func jobsRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d/jobs?filter=latest&per_page=100 Bearer %s", repository.FullName(), runID, token)
}

func jobRequest(repository github.Repository, token string, jobID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/jobs/%d Bearer %s", repository.FullName(), jobID, token)
}

func errorAnnotationsRequest(repository github.Repository, token string, jobID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/check-runs/%d/annotations?per_page=100 Bearer %s", repository.FullName(), jobID, token)
}

func runRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d Bearer %s", repository.FullName(), runID, token)
}

func workflowFileRequest(repository github.Repository, token, sha, path string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/contents/%s?ref=%s Bearer %s", repository.FullName(), path, sha, token)
}

func environmentsRequest(repository github.Repository, token string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/environments?per_page=100 Bearer %s", repository.FullName(), token)
}

func deploymentsRequest(repository github.Repository, token, environment string) string {
	query := url.Values{"per_page": {"100"}}
	if environment != "" {
		query.Set("environment", environment)
	}
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments?%s Bearer %s", repository.FullName(), query.Encode(), token)
}

func deploymentStatusRequest(repository github.Repository, token string, deploymentID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments/%d/statuses?per_page=1 Bearer %s", repository.FullName(), deploymentID, token)
}

func pendingDeploymentsRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d/pending_deployments Bearer %s", repository.FullName(), runID, token)
}

func reviewsRequest(repository github.Repository, token string, runID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/actions/runs/%d/approvals Bearer %s", repository.FullName(), runID, token)
}

func reviewDeploymentRequest(repository github.Repository, token, sha, environment string) string {
	query := url.Values{"environment": {environment}, "per_page": {"1"}, "sha": {sha}}
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments?%s Bearer %s", repository.FullName(), query.Encode(), token)
}

func reviewStatusesRequest(repository github.Repository, token string, deploymentID int64) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/deployments/%d/statuses?per_page=100 Bearer %s", repository.FullName(), deploymentID, token)
}

func commitsBehindRequest(repository github.Repository, token, sha, branch string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/compare/%s...%s Bearer %s", repository.FullName(), sha, url.QueryEscape(branch), token)
}

func deploymentsJSON(newestFirst ...pipeline.Deployment) string {
	listed := []map[string]any{}
	for _, deployment := range newestFirst {
		listed = append(listed, map[string]any{"id": deployment.ID, "environment": deployment.Environment, "sha": deployment.SHA, "ref": deployment.Ref, "created_at": deployment.CreatedAt.Format(time.RFC3339)})
	}
	return mustJSON(listed)
}

func openPullRequestsURL(repository github.Repository) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/pulls?direction=desc&per_page=50&sort=updated&state=open", repository.FullName())
}

func closedPullRequestsURL(repository github.Repository) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/pulls?direction=desc&per_page=100&sort=updated&state=closed", repository.FullName())
}

func commitOfRefRequest(repository github.Repository, ref string) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/commits/%s?per_page=1", repository.FullName(), url.PathEscape(ref))
}

func selectedPullRequestRequest(repository github.Repository, number int) string {
	return fmt.Sprintf("GET https://api.github.com/repos/%s/pulls/%d", repository.FullName(), number)
}
