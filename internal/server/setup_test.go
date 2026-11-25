//go:build unit

package server_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestSetup(t *testing.T) {
	t.Run("setup link", func(t *testing.T) {
		t.Run("the server writes to its log the setup link: the setup page at the public address with a random value", func(t *testing.T) {
			var log bytes.Buffer

			_, err := server.New(server.Config{DataFolder: t.TempDir(), PublicAddress: "https://board.example.com", Listen: "127.0.0.1:0", Log: slog.New(slog.NewTextHandler(&log, nil))})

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
			require.Contains(t, response.Body.String(), `name="organization" value="octo-org/../settings"`)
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
	})
}

var (
	setupLinkInLog = regexp.MustCompile(`setup_link=(\S+)`)
	formAction     = regexp.MustCompile(`<form [^>]*action="([^"]*)"`)
	manifestField  = regexp.MustCompile(`name="manifest" value="([^"]*)"`)
)

func startBoard(t *testing.T, dataFolder string) (*server.Server, string) {
	return startBoardAt(t, dataFolder, "https://board.example.com")
}

func startBoardAt(t *testing.T, dataFolder, publicAddress string) (*server.Server, string) {
	var log bytes.Buffer
	board, err := server.New(server.Config{DataFolder: dataFolder, PublicAddress: publicAddress, Listen: "127.0.0.1:0", Log: slog.New(slog.NewTextHandler(&log, nil))})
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
	request := httptest.NewRequest(http.MethodPost, setupLink, strings.NewReader(url.Values{"organization": {organization}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
	found := manifestField.FindStringSubmatch(page)
	require.Len(t, found, 2, page)
	var manifest map[string]any
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(found[1])), &manifest))
	return manifest
}
