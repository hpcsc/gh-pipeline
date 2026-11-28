//go:build unit

package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/server"
	"github.com/stretchr/testify/require"
)

func TestLocalViewer(t *testing.T) {
	api := github.Repository{ID: 718302540, Owner: "octo-org", Name: "api"}
	dotfiles := github.Repository{ID: 402918377, Owner: "Octocat", Name: "dotfiles"}
	paymentsUpdates := "/repositories/octo-org/payments/updates"

	t.Run("repositories", func(t *testing.T) {
		t.Run("with no sign-in, / lists each repository that the start gives as owner/name, sorted by that name with no regard to case", func(t *testing.T) {
			board := localBoard(t, t.TempDir(), api, dotfiles, paymentsOfOctoOrg)

			page := get(board, "/")

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(), "octo-org/api", "octo-org/payments", "Octocat/dotfiles")
		})

		t.Run("each repository on / is a link with its name to its page, at a path from the root of the board with no host", func(t *testing.T) {
			board := localBoard(t, t.TempDir(), api, paymentsOfOctoOrg)

			page := get(board, "/")

			require.Contains(t, page.Body.String(), `<a href="/repositories/octo-org/api">octo-org/api</a>`)
			require.Contains(t, page.Body.String(), `<a href="/repositories/octo-org/payments">octo-org/payments</a>`)
		})

		t.Run("with no repository, / says that the board holds no repository, and shows no install link of a GitHub App", func(t *testing.T) {
			board := localBoard(t, t.TempDir())

			page := get(board, "/")

			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), "The board holds no repository.")
			require.NotContains(t, page.Body.String(), "that you can read")
			require.NotContains(t, page.Body.String(), "Install the App")
		})
	})

	t.Run("commits", func(t *testing.T) {
		t.Run("with no sign-in, the page of a repository that the start gives shows its pushes, and the page of one of its commits shows that commit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())

				repositoryPage := get(board, "/repositories/octo-org/payments")
				commitPage := get(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA)

				require.Equal(t, http.StatusOK, repositoryPage.Code)
				require.Contains(t, repositoryPage.Body.String(), "Add a retry to the payment client")
				require.Equal(t, http.StatusOK, commitPage.Code)
				require.Contains(t, commitPage.Body.String(), "Mona Lisa")
			})
		})

		t.Run("each link of the page of a repository into the board is a path from the root of the board, with no host", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())

				links := linkAddresses(get(board, "/repositories/octo-org/payments").Body.String())

				require.Contains(t, links, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA)
				for _, link := range links {
					if strings.HasPrefix(link, "https://github.com/") {
						continue
					}
					require.True(t, strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//"), link)
				}
			})
		})

		t.Run("the page and the stream of a repository that the start does not give answer 404 with the message that the board has no repository with this name, also when the store holds the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				installRepositories(t, storeIn(t, dataFolder), paymentsOfOctoOrg)
				board := localBoard(t, dataFolder, api)

				page := get(board, "/repositories/octo-org/payments")
				stream := openStream(board, paymentsUpdates, nil)
				defer stream.close(t)
				synctest.Wait()

				require.Equal(t, http.StatusNotFound, page.Code)
				require.Contains(t, page.Body.String(), "The board has no repository with this name")
				require.True(t, stream.ended())
				require.Equal(t, http.StatusNotFound, stream.status())
				require.Contains(t, stream.text(), "The board has no repository with this name")
				require.Empty(t, stream.events())
			})
		})
	})

	t.Run("updates", func(t *testing.T) {
		t.Run("with no sign-in, the stream of a repository that the start gives sends an update first, then a comment line every 15 seconds, and stays open past the write timeout of the server", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoard(t, t.TempDir(), paymentsOfOctoOrg)
				stream := openStream(board, paymentsUpdates, nil)
				defer stream.close(t)

				time.Sleep(2 * serverWriteTimeout)
				synctest.Wait()

				require.False(t, stream.ended())
				require.Equal(t, http.StatusOK, stream.status())
				require.Equal(t, "text/event-stream", stream.header.Get("Content-Type"))
				lines := stream.lines()
				require.Equal(t, "event: update\ndata:\n\n", lines[0].text)
				require.Len(t, lines, 9)
				for i, line := range lines[1:] {
					require.Equal(t, ": open\n\n", line.text)
					require.Equal(t, 15*time.Second, line.at.Sub(lines[i].at))
				}
			})
		})
	})

	t.Run("header", func(t *testing.T) {
		t.Run("the header of / and of the page of a repository shows no login and no sign-out button", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())

				for _, path := range []string{"/", "/repositories/octo-org/payments"} {
					page := get(board, path)

					require.Equal(t, http.StatusOK, page.Code, path)
					require.Empty(t, formAddresses(page.Body.String()), path)
					require.NotContains(t, page.Body.String(), "Sign out", path)
					require.NotContains(t, page.Body.String(), "signs you in", path)
				}
			})
		})
	})

	t.Run("headers", func(t *testing.T) {
		t.Run("each page asks the browser to keep no copy of it, not to send its address to other sites, not to show it in a frame, and not to guess the type of its content", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())
				stream := openStream(board, paymentsUpdates, nil)
				defer stream.close(t)
				synctest.Wait()
				answers := map[string]http.Header{
					"/":                      get(board, "/").Header(),
					"the page of repository": get(board, "/repositories/octo-org/payments").Header(),
					"the page of a commit":   get(board, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA).Header(),
					"a path of no page":      get(board, "/setup").Header(),
					"the stream of updates":  stream.header,
				}

				for name, header := range answers {
					require.Equal(t, "no-store", header.Get("Cache-Control"), name)
					require.Equal(t, "no-referrer", header.Get("Referrer-Policy"), name)
					require.Contains(t, header.Get("Content-Security-Policy"), "frame-ancestors 'none'", name)
					require.Equal(t, "nosniff", header.Get("X-Content-Type-Options"), name)
				}
			})
		})
	})

	t.Run("routes", func(t *testing.T) {
		t.Run("the setup, the sign-in, the sign-out and the receiver of webhooks are not routes of the local mode, and the board writes no setup link and sends nothing to GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub()
			var log bytes.Buffer
			withGitHub := localConfig(t.TempDir(), "127.0.0.1:8080")
			withGitHub.HTTPClient = gitHub.httpClient()
			withGitHub.Log = slog.New(slog.NewTextHandler(&log, nil))
			board, err := newBoard(t, withGitHub)
			require.NoError(t, err)
			requests := []string{
				"GET /setup",
				"GET /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"POST /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"GET /setup/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"GET /signin",
				"GET /signin/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO",
				"POST /signout",
				"POST /webhooks",
			}
			codes := map[string]int{}

			for _, request := range requests {
				method, target, _ := strings.Cut(request, " ")
				answer := httptest.NewRecorder()
				board.ServeHTTP(answer, httptest.NewRequest(method, target, strings.NewReader("{}")))
				codes[request] = answer.Code
			}

			require.Equal(t, map[string]int{
				"GET /setup":                                                    http.StatusNotFound,
				"GET /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO":                         http.StatusNotFound,
				"POST /setup/QFA2NQIOXTOMHCLSBCVKNXKYVO":                        http.StatusNotFound,
				"GET /setup/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO":  http.StatusNotFound,
				"GET /signin":                                                   http.StatusNotFound,
				"GET /signin/done?code=a1b2c3&state=QFA2NQIOXTOMHCLSBCVKNXKYVO": http.StatusNotFound,
				"POST /signout":                                                 http.StatusNotFound,
				"POST /webhooks":                                                http.StatusNotFound,
			}, codes)
			require.Empty(t, log.String())
			require.Empty(t, gitHub.requests())
			require.Empty(t, gitHub.webhookRequests())
		})
	})
}

func localBoard(t *testing.T, dataFolder string, repositories ...github.Repository) *server.Server {
	withRepositories := localConfig(dataFolder, "127.0.0.1:8080")
	withRepositories.Repositories = repositories
	board, err := newBoard(t, withRepositories)
	require.NoError(t, err)
	return board
}

func localBoardWithCommit(t *testing.T, dataFolder string) *server.Server {
	opened := storeIn(t, dataFolder)
	installRepositories(t, opened, paymentsOfOctoOrg)
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{ciRunAt(30433642, time.Now().Add(-time.Hour))}, nil))
	return localBoard(t, dataFolder, paymentsOfOctoOrg)
}
