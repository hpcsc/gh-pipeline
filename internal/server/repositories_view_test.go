//go:build unit

package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRepositoriesView(t *testing.T) {
	t.Run("repositories", func(t *testing.T) {
		t.Run("lists the repositories of every installation of the App that GitHub lists for the user token of the viewer, each as owner/name, sorted by that name", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", installed{id: 51234567, repositories: []string{"octo-org/payments", "octo-org/api"}}, installed{id: 51234590, repositories: []string{"octocat/dotfiles"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(), "octo-org/api", "octo-org/payments", "octocat/dotfiles")
		})

		t.Run("two viewers who can read different repositories of one installation each see only their own", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerSignIn("d4e5f6", "ghu_hubot", "hubot").
				answerInstallations("ghu_octocat", installed{id: 51234567, repositories: []string{"octo-org/payments"}}).
				answerInstallations("ghu_hubot", installed{id: 51234567, repositories: []string{"octo-org/api"}})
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

		t.Run("an installation that GitHub refuses to list for the viewer adds no repository, and the page still shows the others", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", installed{id: 51234567, repositories: []string{"octo-org/payments"}}, installed{id: 51234590, repositories: []string{"octocat/dotfiles"}}).
				answer("GET https://api.github.com/user/installations/51234567/repositories?per_page=100 Bearer ghu_octocat", http.StatusNotFound, `{"message":"Not Found","status":"404"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octocat/dotfiles")
			require.NotContains(t, page.Body.String(), "octo-org/payments")
		})

		t.Run("a viewer with no repository in the list sees that the board has no repository that they can read, and the install link of the App", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository that you can read")
			require.Contains(t, page.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
		})

		t.Run("a list with repositories has no install link", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat", installed{id: 51234590, repositories: []string{"octocat/dotfiles"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Contains(t, page.Body.String(), "octocat/dotfiles")
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
			require.NotContains(t, page.Body.String(), "installations/new")
		})

		t.Run("a rate limit of GitHub shows a message that tells when the limit resets, and no repository", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answerInstallations("ghu_octocat", installed{id: 51234590, repositories: []string{"octocat/dotfiles"}}).
				answerWithHeader("GET https://api.github.com/user/installations/51234590/repositories?per_page=100 Bearer ghu_octocat", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 583231.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: the user token used up a rate limit of GitHub, which resets at 06:30:00 UTC")
			require.NotContains(t, page.Body.String(), "octocat/dotfiles")
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
		})

		t.Run("another refusal of GitHub shows a message, and no repository", func(t *testing.T) {
			gitHub := newFakeGitHub().
				answerSignIn("a1b2c3", "ghu_octocat", "octocat").
				answer("GET https://api.github.com/user/installations?per_page=100 Bearer ghu_octocat", http.StatusInternalServerError, `{"message":"Server Error","status":"500"}`)
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
		})

		t.Run("a GitHub that does not answer shows a message after 10 seconds, half of the grace of a stop", func(t *testing.T) {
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

		t.Run("the page shows the login of the viewer and a button that signs out", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Contains(t, page.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
			require.Contains(t, page.Body.String(), "Sign out")
		})

		t.Run("asks the browser not to send the address of the page to other sites, and not to show the page in a frame", func(t *testing.T) {
			gitHub := newFakeGitHub().answerSignIn("a1b2c3", "ghu_octocat", "octocat").answerInstallations("ghu_octocat")
			board := boardAfterSetupWith(t, t.TempDir(), gitHub, io.Discard)

			page := getAs(board, "/", signIn(t, board, "a1b2c3"))

			require.Equal(t, "no-referrer", page.Header().Get("Referrer-Policy"))
			require.Contains(t, page.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
		})
	})
}

func requireInOrder(t *testing.T, page string, texts ...string) {
	at := -1
	for _, text := range texts {
		found := strings.Index(page, text)
		require.Greater(t, found, at, "%q is not after the text before it in the page", text)
		at = found
	}
}
