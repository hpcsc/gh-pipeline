//go:build unit

package cli_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/cli"
	"github.com/hpcsc/gh-pipeline/internal/cli/version"
	"github.com/stretchr/testify/require"
)

// go-gh reads its config one time for each process, so every test shares this socket path
var gitHubSocket string

func TestMain(m *testing.M) {
	os.Exit(runWithGitHubSocket(m))
}

func runWithGitHubSocket(m *testing.M) int {
	dir, err := os.MkdirTemp("", "ghp")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	gitHubSocket = filepath.Join(dir, "github.sock")
	config := fmt.Sprintf("http_unix_socket: %s\n", gitHubSocket)
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(config), 0o600); err != nil {
		panic(err)
	}
	if err := os.Setenv("GH_CONFIG_DIR", dir); err != nil {
		panic(err)
	}

	return m.Run()
}

func TestRun(t *testing.T) {
	commitAnswer := readAnswer(t, "commit.json")

	t.Run("commit line", func(t *testing.T) {
		t.Run("prints the short sha, two spaces and the subject of the commit that the ref names", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitAnswer, nil)
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n", stdout)
			require.Len(t, gitHub.requests(), 1)
		})

		t.Run("reads the repository of the local clone", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitAnswer, nil)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n", stdout)
			require.Len(t, gitHub.requests(), 1)
		})

		t.Run("outside a local clone and without GH_REPO the command says that it cannot find the repository and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "find the repository")
			require.Empty(t, gitHub.requests())
		})

		t.Run("a repository whose host is not a host name gives an error that names the host and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_REPO": "ghe example.com/hpcsc/gh-pipeline", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "ghe example.com")
			require.Empty(t, gitHub.requests())
		})

		t.Run("without a ref the command asks for one and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, _, stderr := run(t)

			require.Equal(t, 1, code)
			require.Contains(t, stderr, "ref")
			require.Empty(t, gitHub.requests())
		})
	})

	t.Run("session", func(t *testing.T) {
		t.Run("each request to github.com carries the token that gh holds for github.com", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitAnswer, nil)
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []request{{host: "api.github.com", path: "/repos/hpcsc/gh-pipeline/commits/main", authorization: "token gho_github_token"}}, gitHub.requests())
		})

		t.Run("a repository on a GitHub Enterprise Server gets the token for that host, and the requests go only to that host", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("ghe.example.com", "/api/v3/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitAnswer, nil)
			useSession(t, map[string]string{"GH_REPO": "ghe.example.com/hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n", stdout)
			require.Equal(t, []request{{host: "ghe.example.com", path: "/api/v3/repos/hpcsc/gh-pipeline/commits/main", authorization: "token ghe_enterprise_token"}}, gitHub.requests())
		})

		t.Run("a host written in capitals or as a subdomain of github.com is github.com", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitAnswer, nil)
			useSession(t, map[string]string{"GH_REPO": "WWW.GitHub.com/hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []request{{host: "api.github.com", path: "/repos/hpcsc/gh-pipeline/commits/main", authorization: "token gho_github_token"}}, gitHub.requests())
		})

		t.Run("when gh holds no token for the host, the command says to run gh auth login for that host and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_REPO": "ghe.example.com/hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "gh auth login --hostname ghe.example.com")
			require.Empty(t, gitHub.requests())
		})
	})

	t.Run("refusal", func(t *testing.T) {
		refusals := []struct {
			name    string
			status  int
			answer  string
			header  http.Header
			message string
		}{
			{
				name:    "an unknown ref",
				status:  http.StatusUnprocessableEntity,
				answer:  `{"message":"No commit found for SHA: nosuch","status":"422"}`,
				message: `the ref "nosuch" names no commit in the repository hpcsc/gh-pipeline`,
			},
			{
				name:    "a repository that the token cannot read",
				status:  http.StatusNotFound,
				answer:  `{"message":"Not Found","status":"404"}`,
				message: "the repository hpcsc/gh-pipeline on github.com does not exist, or the token cannot read it",
			},
			{
				name:    "a rate limit",
				status:  http.StatusForbidden,
				answer:  `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`,
				header:  http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}},
				message: "the token used up a rate limit of GitHub, which resets at",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" prints its message to the standard error, nothing to the standard output, and exits with 1", func(t *testing.T) {
				newFakeGitHub(t).answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/nosuch", refusal.status, refusal.answer, refusal.header)
				useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "nosuch")

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
			})
		}
	})

	t.Run("version", func(t *testing.T) {
		t.Run("prints the version of the build", func(t *testing.T) {
			code, stdout, stderr := run(t, "version")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, version.Current()+"\n", stdout)
		})
	})
}

func run(t *testing.T, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(context.Background(), append([]string{"gh-pipeline"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func useSession(t *testing.T, env map[string]string) {
	for _, name := range []string{"GH_HOST", "GH_REPO", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_DEBUG"} {
		t.Setenv(name, "")
	}
	t.Setenv("GH_PATH", filepath.Join(t.TempDir(), "no-gh"))
	for name, value := range env {
		t.Setenv(name, value)
	}
}

func useLocalClone(t *testing.T, remote string) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", remote}} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	t.Chdir(dir)
}

func readAnswer(t *testing.T, file string) string {
	body, err := os.ReadFile(filepath.Join("testdata", file))
	require.NoError(t, err)
	return string(body)
}

type request struct {
	host          string
	path          string
	authorization string
}

type answer struct {
	status int
	body   string
	header http.Header
}

type fakeGitHub struct {
	mu       sync.Mutex
	answers  map[string]answer
	received []request
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	listener, err := net.Listen("unix", gitHubSocket)
	require.NoError(t, err)

	gitHub := &fakeGitHub{answers: map[string]answer{}}
	server := httptest.NewUnstartedServer(gitHub)
	require.NoError(t, server.Listener.Close())
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return gitHub
}

func (f *fakeGitHub) answer(host, path string, status int, body string, header http.Header) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[host+path] = answer{status: status, body: body, header: header}
	return f
}

func (f *fakeGitHub) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.received = append(f.received, request{host: r.Host, path: r.URL.EscapedPath(), authorization: r.Header.Get("Authorization")})
	found, ok := f.answers[r.Host+r.URL.EscapedPath()]
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found","status":"404"}`))
		return
	}
	for name, values := range found.header {
		w.Header()[name] = values
	}
	w.WriteHeader(found.status)
	_, _ = w.Write([]byte(found.body))
}
