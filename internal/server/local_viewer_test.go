//go:build unit

package server_test

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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

func TestLocalViewer(t *testing.T) {
	api := github.Repository{ID: 718302540, Owner: "octo-org", Name: "api"}
	dotfiles := github.Repository{ID: 402918377, Owner: "Octocat", Name: "dotfiles"}
	paymentsUpdates := "/repositories/octo-org/payments/updates"

	t.Run("repositories", func(t *testing.T) {
		t.Run("with no sign-in, / lists each repository that the start gives as owner/name, sorted by that name with no regard to case", func(t *testing.T) {
			board := localBoard(t, t.TempDir(), api, dotfiles, paymentsOfOctoOrg)

			page := get(board, atLoopback+"/")

			require.Equal(t, http.StatusOK, page.Code)
			requireInOrder(t, page.Body.String(), "octo-org/api", "octo-org/payments", "Octocat/dotfiles")
		})

		t.Run("each repository on / is a link with its name to its page, at a path from the root of the board with no host", func(t *testing.T) {
			board := localBoard(t, t.TempDir(), api, paymentsOfOctoOrg)

			page := get(board, atLoopback+"/")

			require.Contains(t, page.Body.String(), `<a href="/repositories/octo-org/api">octo-org/api</a>`)
			require.Contains(t, page.Body.String(), `<a href="/repositories/octo-org/payments">octo-org/payments</a>`)
		})

		t.Run("with no repository, / says that the board holds no repository, and shows no install link of a GitHub App", func(t *testing.T) {
			board := localBoard(t, t.TempDir())

			page := get(board, atLoopback+"/")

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

				repositoryPage := get(board, atLoopback+"/repositories/octo-org/payments")
				commitPage := get(board, atLoopback+"/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA)

				require.Equal(t, http.StatusOK, repositoryPage.Code)
				require.Contains(t, repositoryPage.Body.String(), "Add a retry to the payment client")
				require.Equal(t, http.StatusOK, commitPage.Code)
				require.Contains(t, commitPage.Body.String(), "Mona Lisa")
			})
		})

		t.Run("each link of the page of a repository into the board is a path from the root of the board, with no host", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())

				links := linkAddresses(get(board, atLoopback+"/repositories/octo-org/payments").Body.String())

				require.Contains(t, links, "/repositories/octo-org/payments/commits/"+addRetryToPayments.SHA)
				for _, link := range links {
					if strings.HasPrefix(link, "https://github.com/") {
						continue
					}
					require.True(t, strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//"), link)
				}
			})
		})

		t.Run("the page and the stream of a repository that the start does not give answer 404 with the message that the board has no repository with this name, also when an earlier start gave the repository", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				require.NoError(t, storeIn(t, dataFolder).ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
				board := localBoard(t, dataFolder, api)

				page := get(board, atLoopback+"/repositories/octo-org/payments")
				stream := openStream(board, atLoopback+paymentsUpdates, nil)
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
				stream := openStream(board, atLoopback+paymentsUpdates, nil)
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

	t.Run("page header", func(t *testing.T) {
		t.Run("the header of / and of the page of a repository shows no login and no sign-out button", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				board := localBoardWithCommit(t, t.TempDir())

				for _, path := range []string{"/", "/repositories/octo-org/payments"} {
					page := get(board, atLoopback+path)

					require.Equal(t, http.StatusOK, page.Code, path)
					require.Empty(t, formAddresses(page.Body.String()), path)
					require.NotContains(t, page.Body.String(), "Sign out", path)
					require.NotContains(t, page.Body.String(), "signs you in", path)
				}
			})
		})
	})

	t.Run("token problem", func(t *testing.T) {
		const loggedOut = "gho_4Wd8LkPq2Zx7RtYc9VbN3mHs5JfGa1EoU6iT"
		commitPath := "/repositories/octo-org/payments/commits/" + addRetryToPayments.SHA
		refusedOnEachPage := "GitHub refuses the token that gh holds for github.com: run gh auth login --hostname github.com, and the board continues with no restart. For a token of GH_TOKEN or GITHUB_TOKEN, start the board again with a new value."

		t.Run("while GitHub refuses the token that gh holds, /, the page of a repository and the page of a commit say so, name gh auth login for the host and say that the board continues with no restart, and still show what the store holds", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := refusingGitHub(gitHubOfLocalPayments(), loggedOut)
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{token: loggedOut}, &runningLog{})
				run(t, board)
				synctest.Wait()

				for _, path := range []string{"/", "/repositories/octo-org/payments", commitPath} {
					page := get(board, atLoopback+path)

					require.Equal(t, http.StatusOK, page.Code, path)
					require.Contains(t, page.Body.String(), refusedOnEachPage, path)
				}
				require.Contains(t, get(board, atLoopback+"/").Body.String(), "octo-org/payments")
				require.Contains(t, get(board, atLoopback+commitPath).Body.String(), "Mona Lisa")
			})
		})

		t.Run("while gh holds no token for the host, each page says so, names gh auth login for the host, and says that the board continues with no restart", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				gitHub := refusingGitHub(gitHubOfLocalPayments())
				board := localBoardOfLogin(t, dataFolder, gitHub, &ghLogin{}, &runningLog{})
				run(t, board)
				synctest.Wait()

				for _, path := range []string{"/", "/repositories/octo-org/payments", commitPath} {
					page := get(board, atLoopback+path)

					require.Contains(t, page.Body.String(), "gh holds no token for github.com: run gh auth login --hostname github.com, and the board continues with no restart.", path)
				}
				require.Empty(t, gitHub.requests())
			})
		})

		t.Run("an open page of a repository gets an update within 60 seconds after GitHub refuses the token, and another within 60 seconds after a new login of gh, and its stream stays open between them", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				login := &ghLogin{token: loggedOut}
				board := localBoardOfLogin(t, dataFolder, refusingGitHub(gitHubOfLocalPayments(), loggedOut), login, &runningLog{})
				stream := openStream(board, atLoopback+paymentsUpdates, nil)
				defer stream.close(t)
				synctest.Wait()
				run(t, board)
				time.Sleep(time.Minute)
				synctest.Wait()
				require.Len(t, stream.events(), 2)
				require.Contains(t, get(board, atLoopback+"/repositories/octo-org/payments").Body.String(), refusedOnEachPage)

				login.as(tokenOfTheSession)
				time.Sleep(time.Minute)
				synctest.Wait()

				require.Len(t, stream.events(), 3)
				require.False(t, stream.ended())
				page := get(board, atLoopback+"/repositories/octo-org/payments").Body.String()
				require.NotContains(t, page, "GitHub refuses the token")
				tokenProblem := partOf(t, page, "token-problem")
				require.Empty(t, textOf(tokenProblem))
				require.Regexp(t, `^<p [^>]*\bhidden\b`, tokenProblem)
			})
		})

		t.Run("an open page of each repository of the board gets an update when GitHub refuses the token", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				board := localBoardOfLogin(t, dataFolder, refusingGitHub(gitHubOfLocalPayments(), loggedOut), &ghLogin{token: loggedOut}, &runningLog{}, api, dotfiles)
				var streams []*streamRecorder
				for _, path := range []string{paymentsUpdates, "/repositories/octo-org/api/updates", "/repositories/Octocat/dotfiles/updates"} {
					stream := openStream(board, atLoopback+path, nil)
					defer stream.close(t)
					streams = append(streams, stream)
				}
				synctest.Wait()

				run(t, board)
				time.Sleep(time.Minute)
				synctest.Wait()

				for _, stream := range streams {
					require.Len(t, stream.events(), 2)
				}
			})
		})

		t.Run("the token appears in no log line, no page and no file of the data folder after a backfill, a pass of the poll, a refusal and a new login", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				login := &ghLogin{token: loggedOut}
				log := &runningLog{}
				board := localBoardOfLogin(t, dataFolder, refusingGitHub(gitHubOfLocalPayments(), loggedOut), login, log)
				run(t, board)
				time.Sleep(time.Minute)
				login.as(tokenOfTheSession)
				time.Sleep(time.Minute)
				synctest.Wait()

				var shown strings.Builder
				shown.WriteString(log.String())
				for _, path := range []string{"/", "/repositories/octo-org/payments", commitPath} {
					shown.WriteString(get(board, atLoopback+path).Body.String())
				}
				shown.WriteString(filesIn(t, dataFolder))
				require.Contains(t, log.String(), "the backfill of a repository finished")
				for _, token := range []string{loggedOut, tokenOfTheSession} {
					require.NotContains(t, shown.String(), token)
				}
			})
		})
	})
}

const atLoopback = "http://127.0.0.1:8080"

func localBoard(t *testing.T, dataFolder string, repositories ...github.Repository) *server.Server {
	withRepositories := localConfig(dataFolder, "127.0.0.1:8080")
	withRepositories.Repositories = repositories
	board, err := newBoard(t, withRepositories)
	require.NoError(t, err)
	return board
}

func localBoardWithCommit(t *testing.T, dataFolder string) *server.Server {
	opened := storeIn(t, dataFolder)
	require.NoError(t, opened.ReplaceRepositories(context.Background(), []github.Repository{paymentsOfOctoOrg}))
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{ciRunAt(30433642, time.Now().Add(-time.Hour))}, nil))
	return localBoard(t, dataFolder, paymentsOfOctoOrg)
}

func localBoardOfLogin(t *testing.T, dataFolder string, gitHub http.RoundTripper, login *ghLogin, log io.Writer, others ...github.Repository) *server.Server {
	repositories := append([]github.Repository{paymentsOfOctoOrg}, others...)
	opened := storeIn(t, dataFolder)
	require.NoError(t, opened.ReplaceRepositories(context.Background(), repositories))
	require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetryToPayments, []pipeline.Run{ciRunAt(30433642, time.Now().Add(-time.Hour))}, nil))
	withLogin := localConfig(dataFolder, "127.0.0.1:8080")
	withLogin.HTTPClient = &http.Client{Transport: gitHub}
	withLogin.ReadToken = login.read
	withLogin.Log = slog.New(slog.NewTextHandler(log, nil))
	withLogin.Repositories = repositories
	board, err := newBoard(t, withLogin)
	require.NoError(t, err)
	return board
}

func gitHubOfLocalPayments() *fakeGitHub {
	return newFakeGitHub().
		answerDefaultBranch(paymentsOfOctoOrg, tokenOfTheSession, "trunk").
		answerCommits(paymentsOfOctoOrg, tokenOfTheSession, "trunk", addRetryToPayments).
		answerRuns(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA).
		answerNoPullRequests(paymentsOfOctoOrg, tokenOfTheSession).
		answerRateLimit(tokenOfTheSession, 5000, 5000, time.Now().Add(time.Hour)).
		answerNewestCommit(paymentsOfOctoOrg, tokenOfTheSession, addRetryToPayments.SHA).
		answerPolledPullRequests(paymentsOfOctoOrg, tokenOfTheSession, `W/"open-1"`).
		answerNewestRuns(paymentsOfOctoOrg, tokenOfTheSession, `W/"newest-1"`).
		answerRunsInProgress(paymentsOfOctoOrg, tokenOfTheSession, `W/"in-progress-1"`)
}

func filesIn(t *testing.T, folder string) string {
	var contents strings.Builder
	require.NoError(t, filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		contents.Write(content)
		return err
	}))
	return contents.String()
}

type ghLogin struct {
	mu    sync.Mutex
	token string
}

func (l *ghLogin) as(token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.token = token
}

func (l *ghLogin) read(context.Context, string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.token
}

type tokenRefusingGitHub struct {
	gitHub  http.RoundTripper
	refused []string

	mu   sync.Mutex
	sent []string
}

func refusingGitHub(gitHub http.RoundTripper, refused ...string) *tokenRefusingGitHub {
	return &tokenRefusingGitHub{gitHub: gitHub, refused: refused}
}

func (g *tokenRefusingGitHub) requests() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.sent...)
}

func (g *tokenRefusingGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	authorization := r.Header.Get("Authorization")
	g.mu.Lock()
	g.sent = append(g.sent, r.Method+" "+r.URL.String()+" "+authorization)
	g.mu.Unlock()
	refused := slices.ContainsFunc(g.refused, func(token string) bool { return authorization == "Bearer "+token })
	if !refused {
		return g.gitHub.RoundTrip(r)
	}

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	recorder.WriteHeader(http.StatusUnauthorized)
	_, _ = recorder.WriteString(`{"message":"Bad credentials","status":"401"}`)
	response := recorder.Result()
	response.Request = r
	return response, nil
}
