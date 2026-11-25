//go:build unit

package github_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestClient(t *testing.T) {
	retryCommit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}

	t.Run("commit", func(t *testing.T) {
		t.Run("a branch gives the commit that GitHub resolves it to, with the first line of its message as the subject", func(t *testing.T) {
			server := newFakeGitHub(t).answer(http.StatusOK, "https://api.github.com/repos/hpcsc/gh-pipeline/commits/main", "commit.json")
			client, err := github.NewClient(server.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.NoError(t, err)
			require.Equal(t, retryCommit, commit)
		})

		t.Run("a full sha, a short sha and a tag each give the commit that they name", func(t *testing.T) {
			for _, ref := range []string{"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "3f2a1c9", "v1.4.0"} {
				t.Run(ref, func(t *testing.T) {
					server := newFakeGitHub(t).answer(http.StatusOK, "https://api.github.com/repos/hpcsc/gh-pipeline/commits/"+ref, "commit.json")
					client, err := github.NewClient(server.httpClient(), "github.com", "hpcsc", "gh-pipeline")
					require.NoError(t, err)

					commit, err := client.Commit(context.Background(), ref)

					require.NoError(t, err)
					require.Equal(t, retryCommit, commit)
				})
			}
		})

		t.Run("a ref with a slash or a character that a URL reserves stays one part of the path", func(t *testing.T) {
			server := newFakeGitHub(t).answer(http.StatusOK, "https://api.github.com/repos/hpcsc/gh-pipeline/commits/feature%2Fretry%232", "commit.json")
			client, err := github.NewClient(server.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "feature/retry#2")

			require.NoError(t, err)
			require.Equal(t, retryCommit, commit)
		})

		t.Run("for github.com the client calls api.github.com", func(t *testing.T) {
			server := newFakeGitHub(t).answer(http.StatusOK, "https://api.github.com/repos/hpcsc/gh-pipeline/commits/main", "commit.json")
			client, err := github.NewClient(server.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.Commit(context.Background(), "main")

			require.NoError(t, err)
			require.Equal(t, []string{"https://api.github.com/repos/hpcsc/gh-pipeline/commits/main"}, server.requests)
		})

		t.Run("for any other host the client calls the REST API of a GitHub Enterprise Server on that host", func(t *testing.T) {
			server := newFakeGitHub(t).answer(http.StatusOK, "https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/commits/main", "commit.json")
			client, err := github.NewClient(server.httpClient(), "ghe.example.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.Commit(context.Background(), "main")

			require.NoError(t, err)
			require.Equal(t, []string{"https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/commits/main"}, server.requests)
		})

		t.Run("a refusal of GitHub gives an error and no commit", func(t *testing.T) {
			server := newFakeGitHub(t)
			client, err := github.NewClient(server.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Error(t, err)
			require.Equal(t, pipeline.Commit{}, commit)
		})
	})

	t.Run("new client", func(t *testing.T) {
		t.Run("a host that is not a host name gives an error that names the host", func(t *testing.T) {
			_, err := github.NewClient(newFakeGitHub(t).httpClient(), "ghe example.com", "hpcsc", "gh-pipeline")

			require.ErrorContains(t, err, "ghe example.com")
		})
	})
}

type answer struct {
	status int
	file   string
}

type fakeGitHub struct {
	t        *testing.T
	answers  map[string]answer
	requests []string
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	return &fakeGitHub{t: t, answers: map[string]answer{}}
}

func (f *fakeGitHub) answer(status int, url, file string) *fakeGitHub {
	f.answers[url] = answer{status: status, file: file}
	return f
}

func (f *fakeGitHub) httpClient() *http.Client {
	return &http.Client{Transport: f}
}

func (f *fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	url := req.URL.Scheme + "://" + req.URL.Host + req.URL.EscapedPath()
	f.requests = append(f.requests, url)

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	found, ok := f.answers[url]
	if !ok {
		recorder.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(recorder, `{"message":"Not Found","documentation_url":"https://docs.github.com/rest","status":"404"}`)
		return f.response(recorder, req), nil
	}

	body, err := os.ReadFile(filepath.Join("testdata", found.file))
	require.NoError(f.t, err)
	recorder.WriteHeader(found.status)
	_, _ = recorder.Body.Write(body)
	return f.response(recorder, req), nil
}

func (f *fakeGitHub) response(recorder *httptest.ResponseRecorder, req *http.Request) *http.Response {
	response := recorder.Result()
	response.Request = req
	response.Body = io.NopCloser(strings.NewReader(recorder.Body.String()))
	return response
}
