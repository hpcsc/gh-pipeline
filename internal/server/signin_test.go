//go:build unit

package server_test

import (
	"net/http"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestSignIn(t *testing.T) {
	t.Run("start", func(t *testing.T) {
		t.Run("sends the browser to the authorize page of GitHub with the client ID of the App, the return address under the public address, and a random state that the server also puts in a cookie of that browser, for one hour, on the sign-in paths", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com:8443")

			response := get(board, "/signin?page=%2Fsetup")

			require.Equal(t, http.StatusSeeOther, response.Code)
			state := stateCookie(t, response)
			require.Regexp(t, `^[A-Z2-7]{26}$`, state.Value)
			require.Equal(t, "https://github.com/login/oauth/authorize?client_id=Iv23liQx7pT2wZr9KmNa&redirect_uri=https%3A%2F%2Fboard.example.com%3A8443%2Fsignin%2Fdone&state="+state.Value, response.Header().Get("Location"))
			require.Equal(t, http.Cookie{Name: "gh_pipeline_signin_state", Value: state.Value, Path: "/signin", MaxAge: 3600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, Raw: state.Raw}, *state)
		})

		t.Run("each sign-in gets another state", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com")

			first := stateCookie(t, get(board, "/signin"))
			second := stateCookie(t, get(board, "/signin"))

			require.NotEqual(t, first.Value, second.Value)
		})

		t.Run("before the setup ends, sends the browser to the setup page and gives no state", func(t *testing.T) {
			board, _ := startBoard(t, t.TempDir())

			response := get(board, "/signin")

			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, "https://board.example.com/setup", response.Header().Get("Location"))
			require.Empty(t, response.Result().Cookies())
		})
	})
}

func boardAfterSetupAt(t *testing.T, publicAddress string) *server.Server {
	dataFolder := t.TempDir()
	writeCredentials(t, dataFolder, wholeCredentials, 0o600)
	board, err := server.New(config(dataFolder, publicAddress))
	require.NoError(t, err)
	return board
}
