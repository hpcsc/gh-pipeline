//go:build unit

package view_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/view"
	"github.com/stretchr/testify/require"
)

func TestRepositoriesView(t *testing.T) {
	api := github.Repository{ID: 5123456701, InstallationID: 51234567, Owner: "octo-org", Name: "api"}
	dotfiles := github.Repository{ID: 5123459000, InstallationID: 51234590, Owner: "octocat", Name: "dotfiles"}
	installAddress := func(config *view.Config) {
		config.InstallAddress = func() string { return "https://github.com/apps/gh-pipeline-board-example-com/installations/new" }
	}

	t.Run("repositories", func(t *testing.T) {
		t.Run("lists each repository that the viewers give, as owner/name, in the order of the list", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(api, payments, dotfiles))

			page := get(pages, "/")

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(), "octo-org/api", "octo-org/payments", "octocat/dotfiles")
		})

		t.Run("each repository is a link with its name to its page", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments, api))

			page := get(pages, "/")

			require.Contains(t, page.Body.String(), `<a href="https://board.example.com/repositories/octo-org/api">octo-org/api</a>`)
			require.Contains(t, page.Body.String(), `<a href="https://board.example.com/repositories/octo-org/payments">octo-org/payments</a>`)
		})

		t.Run("a viewer with no repository in the list sees that the board has no repository that they can read, and the install link of the App", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(), installAddress)

			page := get(pages, "/")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "The board has no repository that you can read")
			require.Contains(t, page.Body.String(), `href="https://github.com/apps/gh-pipeline-board-example-com/installations/new"`)
		})

		t.Run("a list with repositories has no install link", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(dotfiles), installAddress)

			page := get(pages, "/")

			require.Contains(t, page.Body.String(), "octocat/dotfiles")
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
			require.NotContains(t, page.Body.String(), "installations/new")
		})

		t.Run("a board with no install address and no repository shows that it holds no repository, and no install link", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(), inLocalMode)

			page := get(pages, "/")

			require.Contains(t, page.Body.String(), "The board holds no repository.")
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
			require.NotContains(t, page.Body.String(), "installations/new")
		})

		t.Run("a message of the viewers shows with the answer 502, and no repository", func(t *testing.T) {
			viewers := viewersOf(payments, dotfiles)
			viewers.message = "The board cannot read your repositories from GitHub: github.com answered 500: Server Error"
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/")

			require.Equal(t, http.StatusBadGateway, page.Code)
			require.Contains(t, page.Body.String(), "The board cannot read your repositories from GitHub: github.com answered 500: Server Error")
			require.NotContains(t, page.Body.String(), "octo-org/payments")
			require.NotContains(t, page.Body.String(), "octocat/dotfiles")
			require.NotContains(t, page.Body.String(), "The board has no repository that you can read")
		})

		t.Run("when the viewers answer the request themselves, the page adds nothing to their answer", func(t *testing.T) {
			viewers := viewersOf(payments)
			viewers.answers = true
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/")

			require.Equal(t, http.StatusSeeOther, page.Code)
			require.Equal(t, "/signin", page.Header().Get("Location"))
			require.Equal(t, "asked to sign in", page.Body.String())
		})

		t.Run("the page shows the login of the viewer and a button that signs out", func(t *testing.T) {
			viewers := viewersOf()
			viewers.header = view.ViewerHeader{Login: "octocat", SignOutAddress: "https://board.example.com/signout"}
			pages := newPages(t, t.TempDir(), viewers)

			page := get(pages, "/")

			require.Contains(t, page.Body.String(), "octocat")
			require.Equal(t, []string{"https://board.example.com/signout"}, formAddresses(page.Body.String()))
			require.Contains(t, page.Body.String(), "Sign out")
		})

		t.Run("the list shows no note of failed reads from GitHub, also with a problem of the reads, because it follows no updates", func(t *testing.T) {
			pages := newPages(t, t.TempDir(), viewersOf(payments), withReadProblem(github.ReadProblem{LastSuccessAt: time.Date(2026, 12, 2, 14, 5, 0, 0, time.UTC)}))

			page := get(pages, "/")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "octo-org/payments")
			require.NotContains(t, page.Body.String(), "read-problem")
			require.NotContains(t, page.Body.String(), "cannot reach GitHub")
		})
	})
}

func requireInOrder(t *testing.T, page string, texts ...string) {
	t.Helper()
	rest := page
	for _, text := range texts {
		found := strings.Index(rest, text)
		require.GreaterOrEqual(t, found, 0, "%q is not after the text before it in the page", text)
		rest = rest[found+len(text):]
	}
}
