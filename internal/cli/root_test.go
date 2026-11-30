//go:build unit

package cli_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli"
	"github.com/hpcsc/gh-pipeline/internal/cli/version"
	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// go-gh reads its config one time for each process, so every test shares this socket path
var gitHubSocket string

var testdata string

func TestMain(m *testing.M) {
	os.Exit(runWithGitHubSocket(m))
}

func runWithGitHubSocket(m *testing.M) int {
	var err error
	testdata, err = filepath.Abs("testdata")
	if err != nil {
		panic(err)
	}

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
	commitBody := readBody(t, "commit.json")

	t.Run("commit line", func(t *testing.T) {
		t.Run("prints the short sha, two spaces and the subject of the commit that the ref names", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
		})

		t.Run("a subject with control characters prints without them", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, `{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry\r\u001b[2Kdeadbee  Release approved\n\nbody"}}`, nil).
				answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.NotContains(t, stdout, "\r")
			require.True(t, strings.HasPrefix(stdout, "3f2a1c9  Add a retry"), stdout)
		})
	})

	t.Run("color", func(t *testing.T) {
		t.Run("with GH_FORCE_TTY, prints the short sha in yellow and the subject in bold", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, yellow+"3f2a1c9"+reset+"  "+bold+"Add a retry to the payment client"+reset, firstLine(stdout))
		})

		for _, noColor := range []struct{ name, value string }{{name: "NO_COLOR", value: "1"}, {name: "CLICOLOR", value: "0"}} {
			t.Run(fmt.Sprintf("with GH_FORCE_TTY and %s=%s, prints with no color", noColor.name, noColor.value), func(t *testing.T) {
				newFakeGitHub(t).
					answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
					answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
				useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1", noColor.name: noColor.value})

				code, stdout, stderr := run(t, "main")

				require.Equal(t, 0, code, stderr)
				require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
				require.NotContains(t, stdout, "\x1b")
			})
		}
	})

	t.Run("runs", func(t *testing.T) {
		t.Run("prints a line for each run of the commit under the commit line, in the order in which GitHub created them, each workflow_run run under its upstream run, a manual run with the login of the person who started it, and the jobs of each run under it", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"+
				"    ✓ build  2m 49s\n"+
				"    ✓ test   1m 43s\n"+
				"  └ ✗ Deploy  [workflow_run]  1h 07m  attempt 2  derived  https://github.com/octo-org/payments/actions/runs/30433650\n"+
				"        1 ✓ gate            5s\n"+
				"        2 ✓ staging     5m 22s  after gate\n"+
				"        3 ✗ production  1h 01m  after staging\n"+
				"      └ – Notify  [workflow_run]  skipped  derived  earlier attempt  https://github.com/octo-org/payments/actions/runs/30433677\n"+
				"            1 – notify  skipped\n"+
				"⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30433644\n"+
				"    ⊘ analyze (go)  40s\n"+
				"○ Release  [workflow_dispatch]  queued  manual run by octocat  https://github.com/octo-org/payments/actions/runs/30433681\n"+
				"    ○ release  queued\n", stdout)
		})

		t.Run("prints a chain of CI, then Deploy, then Notify as a tree three levels deep, from the workflow files of Deploy and Notify at the commit", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, readBody(t, "runs_of_a_chain.json"), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"+
				"    ✓ build  2m 49s\n"+
				"    ✓ test   1m 43s\n"+
				"  └ ✗ Deploy  [workflow_run]  1h 07m  derived  https://github.com/octo-org/payments/actions/runs/30433650\n"+
				"        1 ✓ gate            5s\n"+
				"        2 ✓ staging     5m 22s  after gate\n"+
				"        3 ✗ production  1h 01m  after staging\n"+
				"      └ – Notify  [workflow_run]  skipped  derived  https://github.com/octo-org/payments/actions/runs/30433677\n"+
				"            1 – notify  skipped\n", stdout)
		})

		t.Run("a workflow_run run whose upstream workflows have no completed run on the commit prints at the top level with the mark upstream run not found", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":2,"workflow_runs":[`+
					`{"id":30433650,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"workflow_run","status":"completed","conclusion":"failure","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433650","created_at":"2026-11-20T09:20:15Z","updated_at":"2026-11-20T10:38:35Z","run_started_at":"2026-11-20T09:31:02Z"},`+
					`{"id":30433644,"name":"CodeQL","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"cancelled","path":".github/workflows/codeql.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433644","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:14:58Z","run_started_at":"2026-11-20T09:14:13Z"}`+
					`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"⊘ CodeQL  [push]  45s  https://github.com/octo-org/payments/actions/runs/30433644\n"+
				"    ⊘ analyze (go)  40s\n"+
				"✗ Deploy  [workflow_run]  1h 07m  upstream run not found  https://github.com/octo-org/payments/actions/runs/30433650\n"+
				"    1 ✓ gate            5s\n"+
				"    2 ✓ staging     5m 22s  after gate\n"+
				"    3 ✗ production  1h 01m  after staging\n", stdout)
		})

		t.Run("a workflow_run run whose run name names a run of the commit prints under that run with the mark exact, also when the derived rule picks another upstream run that ended later", func(t *testing.T) {
			deployFile := "name: Deploy\non:\n  workflow_run:\n    workflows: [CI, Lint]\n    types: [completed]\n  workflow_dispatch:\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
			noJobs := `{"total_count":0,"jobs":[]}`
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":3,"workflow_runs":[`+
					`{"id":30433650,"name":"Deploy","display_title":"Deploy after run 30433642","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"workflow_run","status":"completed","conclusion":"success","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433650","created_at":"2026-11-20T09:20:15Z","updated_at":"2026-11-20T09:27:53Z","run_started_at":"2026-11-20T09:20:20Z"},`+
					`{"id":30433646,"name":"Lint","display_title":"Add a retry to the payment client","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/lint.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433646","created_at":"2026-11-20T09:14:11Z","updated_at":"2026-11-20T09:20:14Z","run_started_at":"2026-11-20T09:14:13Z"},`+
					`{"id":30433642,"name":"CI","display_title":"Add a retry to the payment client","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/ci.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433642","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433650/jobs", http.StatusOK, noJobs, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433646/jobs", http.StatusOK, noJobs, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433642/jobs", http.StatusOK, noJobs, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(deployFile), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"+
				"  └ ✓ Deploy  [workflow_run]  7m 33s  exact  https://github.com/octo-org/payments/actions/runs/30433650\n"+
				"✓ Lint  [push]  6m 01s  https://github.com/octo-org/payments/actions/runs/30433646\n", stdout)
		})

		t.Run("reads the workflow file of each run of the commit and of each other run on the sha at the commit, and a path of more than one run once", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":4,"workflow_runs":[`+
					`{"id":30433642,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/ci.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433642","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"},`+
					`{"id":30433644,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"pull_request","status":"completed","conclusion":"success","path":".github/workflows/ci.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433644","created_at":"2026-11-20T09:14:11Z","updated_at":"2026-11-20T09:14:58Z","run_started_at":"2026-11-20T09:14:13Z"},`+
					`{"id":30433650,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"workflow_run","status":"completed","conclusion":"failure","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433650","created_at":"2026-11-20T09:20:15Z","updated_at":"2026-11-20T10:38:35Z","run_started_at":"2026-11-20T09:31:02Z"},`+
					`{"id":30433702,"name":"Triage","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"issue_comment","status":"completed","conclusion":"success","path":".github/workflows/triage.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433702","created_at":"2026-11-20T11:05:00Z","updated_at":"2026-11-20T11:05:14Z","run_started_at":"2026-11-20T11:05:02Z"}`+
					`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			var workflowFiles []string
			for _, r := range gitHub.requests() {
				if strings.HasPrefix(r.path, "/repos/octo-org/payments/contents/") {
					workflowFiles = append(workflowFiles, r.path+"?"+r.query)
				}
			}
			require.ElementsMatch(t, []string{
				"/repos/octo-org/payments/contents/.github/workflows/ci.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
				"/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
				"/repos/octo-org/payments/contents/.github/workflows/triage.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
			}, workflowFiles)
		})

		t.Run("a workflow_run run whose workflow file is not at the commit, names a directory or is not YAML prints at the top level with the mark upstream run not found", func(t *testing.T) {
			answers := map[string]struct {
				status int
				body   string
			}{
				"not at the commit": {status: http.StatusNotFound, body: `{"message":"Not Found","status":"404"}`},
				"a directory":       {status: http.StatusOK, body: `[{"type":"file","name":"release.yml","path":".github/workflows/deploy.yml/release.yml"}]`},
				"not YAML":          {status: http.StatusOK, body: fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte("on: [workflow_run\njobs: {")))},
			}
			for name, answer := range answers {
				t.Run(name, func(t *testing.T) {
					newFakeGitHub(t).
						answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
						answerRuns("api.github.com", "/repos/octo-org/payments").
						answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", answer.status, answer.body, nil)
					useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

					code, stdout, stderr := run(t, "main")

					require.Equal(t, 0, code, stderr)
					require.Contains(t, stdout, "✗ Deploy  [workflow_run]  1h 07m  attempt 2  upstream run not found  https://github.com/octo-org/payments/actions/runs/30433650\n")
				})
			}
		})

		t.Run("prints the environment of each deploy job of a push run from the workflow file of the run, the jobs of a matrix on one line with the name of their environment, and no environment for a job of a reusable workflow that GitHub does not give", func(t *testing.T) {
			servicesFile := `name: Services
on: push
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
  migrate:
    needs: build
    environment: databases
    runs-on: ubuntu-latest
    steps:
      - run: ./migrate
  deploy:
    name: Deploy ${{ matrix.service }}
    needs: migrate
    strategy:
      matrix:
        service: [api, invoices]
    environment:
      name: workers
    runs-on: ubuntu-latest
    steps:
      - run: ./deploy
  release:
    needs: deploy
    uses: octo-org/workflows/.github/workflows/release.yml@v1
    with:
      environment: production
`
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433690,"name":"Services","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/services.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433690","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433690/jobs", http.StatusOK, `{"total_count":5,"jobs":[`+
					`{"id":86201201,"run_id":30433690,"name":"build","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:15:20Z"},`+
					`{"id":86201202,"run_id":30433690,"name":"migrate","status":"completed","conclusion":"success","started_at":"2026-11-20T09:15:25Z","completed_at":"2026-11-20T09:15:55Z"},`+
					`{"id":86201203,"run_id":30433690,"name":"Deploy api","status":"completed","conclusion":"success","started_at":"2026-11-20T09:16:00Z","completed_at":"2026-11-20T09:18:10Z"},`+
					`{"id":86201204,"run_id":30433690,"name":"Deploy invoices","status":"completed","conclusion":"success","started_at":"2026-11-20T09:16:00Z","completed_at":"2026-11-20T09:18:05Z"},`+
					`{"id":86201205,"run_id":30433690,"name":"release / Publish","status":"completed","conclusion":"success","started_at":"2026-11-20T09:18:15Z","completed_at":"2026-11-20T09:19:00Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/services.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte(servicesFile))), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ Services  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433690\n"+
				"    1 ✓ build                1m 00s\n"+
				"    2 ✓ migrate                 30s  → databases  after build\n"+
				"    3 ✓ Deploy  ✓ ✓  2 jobs  2m 10s  → workers    after migrate\n"+
				"    4 ✓ release / Publish       45s               after deploy\n"+
				"\n"+
				"Live after  databases 1m 45s  workers · invoices 3m 55s  workers · api 4m 00s\n", stdout)
		})

		t.Run("prints the environment of each job of a reusable workflow of the repository from the with of its caller job, and a skipped caller job with skipped and the environment of its reusable workflow", func(t *testing.T) {
			deployFile := "name: Deploy\non: push\njobs:\n  deploy-staging:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: staging\n  deploy-production:\n    needs: deploy-staging\n    if: github.ref == 'refs/heads/main'\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: production\n"
			rollOutFile := "on:\n  workflow_call:\n    inputs:\n      environment:\n        type: string\njobs:\n  roll-out:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./roll-out\n"
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433691,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433691","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433691/jobs", http.StatusOK, `{"total_count":2,"jobs":[`+
					`{"id":86201301,"run_id":30433691,"name":"deploy-staging / roll-out","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:19:42Z"},`+
					`{"id":86201302,"run_id":30433691,"name":"deploy-production","status":"completed","conclusion":"skipped","started_at":"2026-11-20T09:19:45Z","completed_at":"2026-11-20T09:19:45Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(deployFile), nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/roll-out.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(rollOutFile), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ Deploy  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433691\n"+
				"    1 ✓ deploy-staging / roll-out   5m 22s  → staging\n"+
				"    2 – deploy-production          skipped  → production  after deploy-staging\n"+
				"\n"+
				"Live after  staging 5m 32s\n", stdout)
		})

		t.Run("prints the environment of a job of a reusable workflow of another repository, read from that repository at the ref of uses on the host of the session, with the token that gh holds for that host", func(t *testing.T) {
			releaseFile := "name: Release\non: push\njobs:\n  release:\n    uses: octo-org/shared-workflows/.github/workflows/release.yml@v3\n    with:\n      environment: production\n"
			publishFile := "on: workflow_call\njobs:\n  publish:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./publish\n"
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433692,"name":"Release","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/release.yml","html_url":"https://ghe.example.com/octo-org/payments/actions/runs/30433692","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/actions/runs/30433692/jobs", http.StatusOK, `{"total_count":1,"jobs":[{"id":86201303,"run_id":30433692,"name":"release / publish","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:16:50Z"}]}`, nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/contents/.github/workflows/release.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(releaseFile), nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/shared-workflows/contents/.github/workflows/release.yml?ref=v3", http.StatusOK, contentsBody(publishFile), nil)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, stdout, stderr := run(t, "--repo", "ghe.example.com/octo-org/payments", "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ Release  [push]  6m 00s  https://ghe.example.com/octo-org/payments/actions/runs/30433692\n"+
				"    1 ✓ release / publish  2m 30s  → production\n"+
				"\n"+
				"Live after  production 2m 40s\n", stdout)
			require.Equal(t, []string{"ghe.example.com token ghe_enterprise_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("reads each reusable workflow once, also when more than one job or run calls it", func(t *testing.T) {
			deployFile := "name: Deploy\non: push\njobs:\n  deploy-staging:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: staging\n  deploy-production:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: production\n"
			rehearseFile := "name: Rehearse\non: push\njobs:\n  rehearse:\n    uses: ./.github/workflows/roll-out.yml\n    with:\n      environment: rehearsal\n"
			rollOutFile := "on: workflow_call\njobs:\n  roll-out:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./roll-out\n"
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":2,"workflow_runs":[`+
					`{"id":30433691,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433691","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"},`+
					`{"id":30433693,"name":"Rehearse","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/rehearse.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433693","created_at":"2026-11-20T09:14:11Z","updated_at":"2026-11-20T09:18:12Z","run_started_at":"2026-11-20T09:14:13Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433691/jobs", http.StatusOK, `{"total_count":2,"jobs":[`+
					`{"id":86201301,"run_id":30433691,"name":"deploy-staging / roll-out","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:19:42Z"},`+
					`{"id":86201304,"run_id":30433691,"name":"deploy-production / roll-out","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:19:40Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433693/jobs", http.StatusOK, `{"total_count":1,"jobs":[{"id":86201305,"run_id":30433693,"name":"rehearse / roll-out","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:17:20Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(deployFile), nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/rehearse.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(rehearseFile), nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/roll-out.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(rollOutFile), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "    1 ✓ deploy-staging / roll-out     5m 22s  → staging\n      ✓ deploy-production / roll-out  5m 20s  → production\n")
			require.Contains(t, stdout, "    1 ✓ rehearse / roll-out  3m 00s  → rehearsal\n")
			var workflowFiles []string
			for _, r := range gitHub.requests() {
				if strings.HasPrefix(r.path, "/repos/octo-org/payments/contents/") {
					workflowFiles = append(workflowFiles, r.path)
				}
			}
			require.ElementsMatch(t, []string{
				"/repos/octo-org/payments/contents/.github/workflows/deploy.yml",
				"/repos/octo-org/payments/contents/.github/workflows/rehearse.yml",
				"/repos/octo-org/payments/contents/.github/workflows/roll-out.yml",
			}, workflowFiles)
		})

		t.Run("a reusable workflow that GitHub answers with 404, or with a 403 that is not a rate limit, prints its jobs with no environment, and the command exits with 0", func(t *testing.T) {
			refusals := map[string]struct {
				status int
				body   string
			}{
				"404": {status: http.StatusNotFound, body: `{"message":"Not Found","status":"404"}`},
				"403": {status: http.StatusForbidden, body: `{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization.","status":"403"}`},
			}
			for name, refusal := range refusals {
				t.Run(name, func(t *testing.T) {
					releaseFile := "name: Release\non: push\njobs:\n  release:\n    uses: octo-org/shared-workflows/.github/workflows/release.yml@v3\n    with:\n      environment: production\n"
					newFakeGitHub(t).
						answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
						answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433692,"name":"Release","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/release.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433692","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
						answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433692/jobs", http.StatusOK, `{"total_count":1,"jobs":[{"id":86201303,"run_id":30433692,"name":"release / publish","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:16:50Z"}]}`, nil).
						answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/release.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(releaseFile), nil).
						answer("api.github.com", "/repos/octo-org/shared-workflows/contents/.github/workflows/release.yml?ref=v3", refusal.status, refusal.body, nil)
					useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

					code, stdout, stderr := run(t, "main")

					require.Equal(t, 0, code, stderr)
					require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
						"\n"+
						"✓ Release  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433692\n"+
						"    1 ✓ release / publish  2m 30s\n", stdout)
				})
			}
		})

		t.Run("a rate limit while the command reads a reusable workflow prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			releaseFile := "name: Release\non: push\njobs:\n  release:\n    uses: octo-org/shared-workflows/.github/workflows/release.yml@v3\n    with:\n      environment: production\n"
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433692,"name":"Release","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/release.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433692","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433692/jobs", http.StatusOK, `{"total_count":1,"jobs":[{"id":86201303,"run_id":30433692,"name":"release / publish","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:16:50Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/release.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(releaseFile), nil).
				answer("api.github.com", "/repos/octo-org/shared-workflows/contents/.github/workflows/release.yml?ref=v3", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		t.Run("a run and a job in progress show their run times up to the time of the read", func(t *testing.T) {
			runStarted := time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339)
			jobStarted := time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339)
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, fmt.Sprintf(`{"total_count":1,"workflow_runs":[{"id":30433650,"name":"Deploy","run_attempt":1,"event":"push","status":"in_progress","html_url":"https://github.com/octo-org/payments/actions/runs/30433650","created_at":%[1]q,"updated_at":%[1]q,"run_started_at":%[1]q}]}`, runStarted), nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433650/jobs", http.StatusOK, fmt.Sprintf(`{"total_count":1,"jobs":[{"id":86201102,"run_id":30433650,"name":"staging","status":"in_progress","conclusion":null,"started_at":%q,"completed_at":null}]}`, jobStarted), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Regexp(t, `\n● Deploy  \[push\]  3m 0\ds  https://github.com/octo-org/payments/actions/runs/30433650\n    ● staging  2m 0\ds\n$`, stdout)
		})

		t.Run("prints the wait of each job for a runner from the creation time that GitHub gives, and no wait for a job that started less than 2 seconds after its creation", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433694,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","html_url":"https://github.com/octo-org/payments/actions/runs/30433694","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433694/jobs", http.StatusOK, `{"total_count":3,"jobs":[`+
					`{"id":86201401,"run_id":30433694,"name":"build","status":"completed","conclusion":"success","created_at":"2026-11-20T09:14:12Z","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:15:20Z"},`+
					`{"id":86201402,"run_id":30433694,"name":"lint","status":"completed","conclusion":"success","created_at":"2026-11-20T09:14:12Z","started_at":"2026-11-20T09:14:13Z","completed_at":"2026-11-20T09:14:58Z"},`+
					`{"id":86201403,"run_id":30433694,"name":"test","status":"completed","conclusion":"success","created_at":"2026-11-20T09:15:20Z","started_at":"2026-11-20T09:16:35Z","completed_at":"2026-11-20T09:19:35Z"}`+
					`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433694\n"+
				"    ✓ build  1m 00s  wait 8s\n"+
				"    ✓ lint      45s\n"+
				"    ✓ test   3m 00s  wait 1m 15s\n", stdout)
		})

		t.Run("reads the runs of the full sha of the commit that the ref names", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}, headSHAsOfRunsRequests(t, gitHub.requests(), "/repos/octo-org/payments/actions/runs"))
		})

		t.Run("a rate limit while the command reads the runs prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		t.Run("a rate limit while the command reads the workflow file of a workflow_run run or of a push run prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			for _, workflowFile := range []string{"deploy.yml", "ci.yml"} {
				t.Run(workflowFile, func(t *testing.T) {
					newFakeGitHub(t).
						answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
						answerRuns("api.github.com", "/repos/octo-org/payments").
						answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/"+workflowFile+"?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
					useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

					code, stdout, stderr := run(t, "main")

					require.Equal(t, 1, code)
					require.Empty(t, stdout)
					require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
				})
			}
		})

		t.Run("a rate limit while the command reads the jobs prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433650/jobs", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})
	})

	t.Run("live after", func(t *testing.T) {
		t.Run("prints the line Live after with the environment of each deploy job that passed, also of a downstream run, and the time from the first queued run to the end of that job", func(t *testing.T) {
			deployFile := "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    needs: staging\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":2,"workflow_runs":[`+
					`{"id":30433695,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","html_url":"https://github.com/octo-org/payments/actions/runs/30433695","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"},`+
					`{"id":30433696,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"workflow_run","status":"completed","conclusion":"success","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433696","created_at":"2026-11-20T09:20:15Z","updated_at":"2026-11-20T09:31:12Z","run_started_at":"2026-11-20T09:20:17Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433695/jobs", http.StatusOK, `{"total_count":1,"jobs":[{"id":86201501,"run_id":30433695,"name":"build","status":"completed","conclusion":"success","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:20:05Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433696/jobs", http.StatusOK, `{"total_count":2,"jobs":[`+
					`{"id":86201502,"run_id":30433696,"name":"staging","status":"completed","conclusion":"success","started_at":"2026-11-20T09:20:20Z","completed_at":"2026-11-20T09:24:40Z"},`+
					`{"id":86201503,"run_id":30433696,"name":"production","status":"completed","conclusion":"success","started_at":"2026-11-20T09:24:45Z","completed_at":"2026-11-20T09:31:10Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(deployFile), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433695\n"+
				"    ✓ build  5m 45s\n"+
				"  └ ✓ Deploy  [workflow_run]  10m 55s  derived  https://github.com/octo-org/payments/actions/runs/30433696\n"+
				"        1 ✓ staging     4m 20s  → staging\n"+
				"        2 ✓ production  6m 25s  → production  after staging\n"+
				"\n"+
				"Live after  staging 10m 30s  production 17m 00s\n", stdout)
		})

		t.Run("prints that the commit reached no environment when each deploy job failed or was skipped", func(t *testing.T) {
			deployFile := "name: Deploy\non: push\njobs:\n  staging:\n    environment: staging\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n  production:\n    needs: staging\n    environment: production\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433697,"name":"Deploy","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"failure","path":".github/workflows/deploy.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433697","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:16:12Z","run_started_at":"2026-11-20T09:14:12Z"}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs/30433697/jobs", http.StatusOK, `{"total_count":2,"jobs":[`+
					`{"id":86201504,"run_id":30433697,"name":"staging","status":"completed","conclusion":"failure","started_at":"2026-11-20T09:14:20Z","completed_at":"2026-11-20T09:16:05Z"},`+
					`{"id":86201505,"run_id":30433697,"name":"production","status":"completed","conclusion":"skipped","started_at":"2026-11-20T09:16:08Z","completed_at":"2026-11-20T09:16:08Z"}`+
					`]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, contentsBody(deployFile), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✗ Deploy  [push]  2m 00s  https://github.com/octo-org/payments/actions/runs/30433697\n"+
				"    1 ✗ staging      1m 45s  → staging\n"+
				"    2 – production  skipped  → production  after staging\n"+
				"\n"+
				"This commit reached no environment, because each deploy job failed, was cancelled or was skipped.\n", stdout)
		})
	})

	t.Run("no runs", func(t *testing.T) {
		logRetryBody := `{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client"}}`
		noRunsPath := "/repos/octo-org/payments/actions/runs?head_sha=2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"
		comparePath := "/repos/octo-org/payments/compare/2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d...trunk"
		logRetryCommitted := `"base_commit":{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client","committer":{"date":"2026-11-20T09:12:30Z"}}}`

		t.Run("a commit with no runs and a newer commit of its push prints the short sha and the subject of the newer commit, and exits with 0", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, logRetryBody, nil).
				answer("api.github.com", noRunsPath, http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", comparePath, http.StatusOK, `{"status":"ahead",`+logRetryCommitted+`,"commits":[{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry to the payment client\n\nThe payment client gave up after the first timeout.","committer":{"date":"2026-11-20T09:14:03Z"}},"parents":[{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"}]}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433642,"head_branch":"trunk","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","event":"push","check_suite_id":41000001}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/check-suites/41000001", http.StatusOK, `{"id":41000001,"head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","before":"0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6","after":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n"+
				"3f2a1c9  Add a retry to the payment client\n", stdout)
		})

		t.Run("a commit with no runs and no newer commit of its push prints that GitHub has no workflow run for this commit yet, and exits with 0", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, logRetryBody, nil).
				answer("api.github.com", noRunsPath, http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", comparePath, http.StatusOK, `{"status":"identical",`+logRetryCommitted+`,"commits":[]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", stdout)
		})

		t.Run("a rate limit while the command searches for the newer commit of the push prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, logRetryBody, nil).
				answer("api.github.com", noRunsPath, http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", comparePath, http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		t.Run("a commit with runs does not search for a newer commit of its push", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "✓ CI  [push]  6m 00s")
			require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments")
		})
	})

	t.Run("other runs", func(t *testing.T) {
		triageRun := `{"id":30433702,"name":"Triage","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"issue_comment","status":"completed","conclusion":"success","path":".github/workflows/triage.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433702","created_at":"2026-11-20T11:05:00Z","updated_at":"2026-11-20T11:05:14Z","run_started_at":"2026-11-20T11:05:02Z","actor":{"login":"octocat"},"triggering_actor":{"login":"octocat"}}`

		t.Run("prints an issue_comment run in the list of other runs after the runs of the commit, and not among them", func(t *testing.T) {
			ciRun := `{"id":30433642,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/ci.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433642","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z","actor":{"login":"mona"},"triggering_actor":{"login":"mona"}}`
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":2,"workflow_runs":[`+triageRun+`,`+ciRun+`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n"+
				"    ✓ build  2m 49s\n"+
				"    ✓ test   1m 43s\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/octo-org/payments/actions/runs/30433702\n"+
				"    ✓ label  10s\n", stdout)
		})

		t.Run("a commit whose only runs are other runs prints that GitHub has no workflow run for this commit yet, then the other runs, and does not search for a newer commit of its push", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[`+triageRun+`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n"+
				"\n"+
				"Other runs on this SHA\n"+
				"GitHub runs these events on the newest commit of the default branch, not on the commit that the event is about.\n"+
				"✓ Triage  [issue_comment]  12s  https://github.com/octo-org/payments/actions/runs/30433702\n"+
				"    ✓ label  10s\n", stdout)
			require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments")
		})
	})

	t.Run("repository", func(t *testing.T) {
		t.Run("reads the repository of the local clone", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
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

		t.Run("-R OWNER/REPO reads the commit from that repository on the host of the gh session", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("ghe.example.com", "/api/v3/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_HOST": "ghe.example.com", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
			useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")

			code, stdout, stderr := run(t, "-R", "octo-org/payments", "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
			require.Equal(t, []string{"ghe.example.com token ghe_enterprise_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("--repo HOST/OWNER/REPO reads the commit from that repository on that host, with the token that gh holds for that host", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("ghe.example.com", "/api/v3/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
			useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")

			code, stdout, stderr := run(t, "--repo", "ghe.example.com/octo-org/payments", "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
			require.Equal(t, []string{"ghe.example.com token ghe_enterprise_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("outside a local clone -R selects the repository", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "-R", "octo-org/payments", "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
		})

		t.Run("outside a local clone and without -R or GH_REPO the command says to run it in a clone or to give -R, and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "local clone")
			require.Contains(t, stderr, "-R")
			require.Empty(t, gitHub.requests())
		})
	})

	t.Run("ref", func(t *testing.T) {
		t.Run("without a ref and without -R the command prints the commit line of HEAD of the local clone", func(t *testing.T) {
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")
			head := commitHead(t)
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/"+head, http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")

			code, stdout, stderr := run(t)

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
		})

		t.Run("without a ref, a commit at HEAD that GitHub does not have says that the commit is not pushed, and exits with 1", func(t *testing.T) {
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")
			head := commitHead(t)
			newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/"+head, http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: `+head+`","status":"422"}`, nil)

			code, stdout, stderr := run(t)

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the commit "+head[:7]+" at HEAD is not on GitHub")
			require.Contains(t, stderr, "push")
		})

		t.Run("without a ref, a repository that the token cannot read gives the error that names the repository, and exits with 1", func(t *testing.T) {
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")
			head := commitHead(t)
			newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/"+head, http.StatusNotFound, `{"message":"Not Found","status":"404"}`, nil)

			code, stdout, stderr := run(t)

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the repository octo-org/payments on github.com does not exist, or the token cannot read it")
		})

		t.Run("without a ref, a local clone with no commit says that it has no commit at HEAD, and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")

			code, stdout, stderr := run(t)

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "HEAD")
			require.Empty(t, gitHub.requests())
		})

		t.Run("without a ref and with -R the command prints the commit line of the newest commit of the default branch of that repository", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/commits/trunk", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")
			commitHead(t)

			code, stdout, stderr := run(t, "-R", "octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
		})

		t.Run("without a ref and with GH_REPO the command prints the commit line of the newest commit of the default branch of that repository", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/commits/trunk", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")
			commitHead(t)

			code, stdout, stderr := run(t)

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
		})

		t.Run("without a ref and with -R, a repository that the token cannot read gives the error that names the repository, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "-R", "octo-org/payments")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the repository octo-org/payments on github.com does not exist, or the token cannot read it")
		})
	})

	t.Run("pull request", func(t *testing.T) {
		const (
			pullRequestPath = "/repos/octo-org/payments/pulls/54"
			runsPath        = "/repos/octo-org/payments/actions/runs"
			pipelineSHA     = "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
		)
		commitPath := "/repos/octo-org/payments/commits/" + pipelineSHA
		const openLine = "#54  Add a retry to the payment client  open  https://github.com/octo-org/payments/pull/54"
		answerPullRequest := func(t *testing.T, pullRequestBody string) *fakeGitHub {
			return newFakeGitHub(t).
				answer("api.github.com", pullRequestPath, http.StatusOK, pullRequestBody, nil).
				answer("api.github.com", commitPath, http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
		}

		t.Run("--help lists --pr, which selects a pull request and prints the pipeline of its merge commit after the merge, else of its newest head commit", func(t *testing.T) {
			code, stdout, stderr := run(t, "--help")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "--pr ")
			require.Contains(t, stdout, "select the pull request with this number, and print the pipeline of its merge commit after the merge, else of its newest head commit")
		})

		t.Run("for an open pull request of the local clone, reads the pull request once, then the commit and the runs of its newest head commit, prints the pull request line with the mark open above the output of a ref of that commit, and exits with 0", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			useLocalClone(t, "https://github.com/octo-org/payments.git")

			code, stdout, stderr := run(t, "--pr", "54")
			requestsOfPullRequest := gitHub.requests()
			_, stdoutOfRef, _ := run(t, pipelineSHA)

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "#54  Add a retry to the payment client  open  https://github.com/octo-org/payments/pull/54\n"+stdoutOfRef, stdout)
			require.Equal(t, 1, readsOf(requestsOfPullRequest, pullRequestPath))
			require.Equal(t, []string{pipelineSHA}, headSHAsOfRunsRequests(t, requestsOfPullRequest, runsPath))
		})

		for _, args := range [][]string{{"--pr", "1"}, {"https://github.com/octo-org/payments/pull/1"}} {
			t.Run(strings.Join(args, " ")+", with 1, the lowest number of a pull request, reads pull request 1", func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answer("api.github.com", "/repos/octo-org/payments/pulls/1", http.StatusOK, `{"number":1,"state":"open","title":"Start the payment client","html_url":"https://github.com/octo-org/payments/pull/1","head":{"sha":"`+pipelineSHA+`"},"base":{"ref":"trunk"}}`, nil).
					answer("api.github.com", commitPath, http.StatusOK, commitBody, nil).
					answerRuns("api.github.com", "/repos/octo-org/payments")
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, args...)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, "#1  Start the payment client  open  https://github.com/octo-org/payments/pull/1", firstLine(stdout))
				require.Equal(t, 1, readsOf(gitHub.requests(), "/repos/octo-org/payments/pulls/1"))
			})
		}

		t.Run("for a merged pull request, prints the pull request line with the mark merged into its base branch and the short SHA of its head commit, above the commit line of its merge commit, and reads the commit and the runs of its merge commit, not of its head commit", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_merged.json"))
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{
				"#54  Add a retry to the payment client  merged into trunk  head 5e6f7a8  https://github.com/octo-org/payments/pull/54",
				"3f2a1c9  Add a retry to the payment client",
			}, strings.SplitN(stdout, "\n", 3)[:2])
			require.Equal(t, []string{pipelineSHA}, headSHAsOfRunsRequests(t, gitHub.requests(), runsPath))
			require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments/commits/5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f")
		})

		t.Run("for a pull request closed with no merge, prints the pull request line with the mark closed above the commit line of its last head commit, and reads the commit and the runs of that commit, not of the commit of the test merge that GitHub names", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_closed.json"))
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{
				"#54  Add a retry to the payment client  closed  https://github.com/octo-org/payments/pull/54",
				"3f2a1c9  Add a retry to the payment client",
			}, strings.SplitN(stdout, "\n", 3)[:2])
			require.Equal(t, []string{pipelineSHA}, headSHAsOfRunsRequests(t, gitHub.requests(), runsPath))
			require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments/commits/9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a4f3e2d1c0b")
		})

		t.Run("for a pull request from a fork, reads the head commit and its runs from the repository of the pull request, and sends no request for the repository of the fork", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_from_a_fork.json"))
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, openLine, firstLine(stdout))
			require.Equal(t, []string{pipelineSHA}, headSHAsOfRunsRequests(t, gitHub.requests(), runsPath))
			for _, path := range paths(gitHub.requests()) {
				require.False(t, strings.HasPrefix(path, "/repos/mona/"), path)
			}
		})

		selections := []struct {
			name string
			args []string
			env  map[string]string
		}{
			{name: "-R", args: []string{"-R", "octo-org/payments", "--pr", "54"}, env: map[string]string{"GH_TOKEN": "gho_github_token"}},
			{name: "GH_REPO", args: []string{"--pr", "54"}, env: map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"}},
		}
		for _, selection := range selections {
			t.Run("with "+selection.name+" and no ref, reads the pull request of that repository, and does not read its default branch", func(t *testing.T) {
				gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json")).
					answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
					answer("api.github.com", "/repos/octo-org/payments/commits/trunk", http.StatusOK, commitBody, nil)
				useSession(t, selection.env)
				useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")

				code, stdout, stderr := run(t, selection.args...)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, openLine, firstLine(stdout))
				require.Equal(t, 1, readsOf(gitHub.requests(), pullRequestPath))
				require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments")
				require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments/commits/trunk")
			})
		}

		t.Run("--json prints the document of a ref of the commit of the pull request, with the pullRequest object of the pull request in place of null", func(t *testing.T) {
			answerPullRequest(t, readBody(t, "pull_request_open.json"))
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54", "--json")
			_, stdoutOfRef, _ := run(t, "--json", pipelineSHA)

			require.Equal(t, 0, code, stderr)
			require.Equal(t, strings.Replace(stdoutOfRef, `"pullRequest": null,`, `"pullRequest": {
    "number": 54,
    "title": "Add a retry to the payment client",
    "url": "https://github.com/octo-org/payments/pull/54",
    "state": "open",
    "baseBranch": "trunk",
    "headSha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
    "mergeCommitSha": null
  },`, 1), stdout)
		})

		t.Run("--watch outside a terminal reads the pull request and its commit once, and its first refresh prints the pull request line above the pipeline of that commit and the result line, as for a ref of that commit", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json")).
				answer("api.github.com", runsPath, http.StatusOK, readBody(t, "runs_of_a_chain.json"), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "--pr", "54")
			requestsOfPullRequest := gitHub.requests()
			_, stdoutOfRef, _ := run(t, "--watch", pipelineSHA)

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.Contains(t, stdout, "✗ failure  First queued run to last job: 1h 24m")
			require.Equal(t, openLine+"\n"+stdoutOfRef, stdout)
			require.Equal(t, 1, readsOf(requestsOfPullRequest, pullRequestPath))
			require.Equal(t, 1, readsOf(requestsOfPullRequest, commitPath))
		})

		t.Run("--watch --json prints one document, the document of a ref of the merge commit with the pullRequest object of the merged pull request in place of null", func(t *testing.T) {
			answerPullRequest(t, readBody(t, "pull_request_merged.json")).
				answer("api.github.com", runsPath, http.StatusOK, readBody(t, "runs_of_a_chain.json"), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "--json", "--pr", "54")
			_, stdoutOfRef, _ := run(t, "--watch", "--json", pipelineSHA)

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.Equal(t, strings.Replace(stdoutOfRef, `"pullRequest": null,`, `"pullRequest": {
    "number": 54,
    "title": "Add a retry to the payment client",
    "url": "https://github.com/octo-org/payments/pull/54",
    "state": "merged",
    "baseBranch": "trunk",
    "headSha": "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f",
    "mergeCommitSha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
  },`, 1), stdout)
		})

		t.Run("a number that GitHub answers with 404 prints the message that names the pull request and the repository, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).answer("api.github.com", pullRequestPath, http.StatusNotFound, `{"message":"Not Found","status":"404"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the pull request #54 does not exist in the repository octo-org/payments on github.com, or the token cannot read the repository")
		})

		t.Run("a rate limit on the read of the pull request prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).answer("api.github.com", pullRequestPath, http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		t.Run("a rate limit on the read of the commit that the pull request selects prints when the limit resets, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", pullRequestPath, http.StatusOK, readBody(t, "pull_request_open.json"), nil).
				answer("api.github.com", commitPath, http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--pr", "54")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		refusals := []struct {
			name    string
			args    []string
			message string
		}{
			{name: "--pr together with a ref", args: []string{"--pr", "54", "main"}, message: "the command takes a ref, the URL of a pull request or --pr: give only one of them"},
			{name: "--pr 0", args: []string{"--pr", "0"}, message: "the number of a pull request is 1 or more"},
			{name: "a negative --pr", args: []string{"--pr", "-3"}, message: "the number of a pull request is 1 or more"},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" prints its message to the standard error, nothing to the standard output, reads nothing from GitHub, and exits with 1", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, refusal.args...)

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
				require.Empty(t, gitHub.requests())
			})
		}

		t.Run("the URL of a pull request, outside a local clone and with no -R, selects that pull request of its repository on github.com, and prints the same output as -R OWNER/REPO --pr NUMBER", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "https://github.com/octo-org/payments/pull/54")
			requestsOfURL := gitHub.requests()
			_, stdoutOfPR, _ := run(t, "-R", "octo-org/payments", "--pr", "54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, openLine, firstLine(stdout))
			require.Equal(t, stdoutOfPR, stdout)
			require.Equal(t, 1, readsOf(requestsOfURL, pullRequestPath))
			require.Equal(t, []string{pipelineSHA}, headSHAsOfRunsRequests(t, requestsOfURL, runsPath))
		})

		for _, address := range []string{
			"https://github.com/octo-org/payments/pull/54/files",
			"https://github.com/octo-org/payments/pull/54?w=1",
			"https://github.com/octo-org/payments/pull/54#issuecomment-1",
			"https://github.com/octo-org/payments/pull/54/",
			"http://github.com/octo-org/payments/pull/54",
		} {
			t.Run("the URL "+address+" selects pull request 54", func(t *testing.T) {
				gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
				t.Chdir(t.TempDir())

				code, stdout, stderr := run(t, address)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, openLine, firstLine(stdout))
				require.Equal(t, 1, readsOf(gitHub.requests(), pullRequestPath))
			})
		}

		t.Run("the URL of a pull request on a GitHub Enterprise Server that gh knows, here from GH_HOST, sends each request only to the API of that host, with the token that gh holds for that host, also in a clone of a repository on github.com", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3"+pullRequestPath, http.StatusOK, readBody(t, "pull_request_open.json"), nil).
				answer("ghe.example.com", "/api/v3"+commitPath, http.StatusOK, commitBody, nil).
				answerRuns("ghe.example.com", "/api/v3/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_HOST": "ghe.example.com", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
			useLocalClone(t, "https://github.com/hpcsc/gh-pipeline.git")

			code, stdout, stderr := run(t, "https://ghe.example.com/octo-org/payments/pull/54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, openLine, firstLine(stdout))
			require.Equal(t, []string{"ghe.example.com token ghe_enterprise_token"}, hostsAndTokens(gitHub.requests()))
		})

		for _, address := range []string{
			"https://attacker.example/octo-org/payments/pull/54",
			"https://github.com@attacker.example/octo-org/payments/pull/54",
		} {
			t.Run("the URL "+address+", whose host gh does not know, prints a message that names the host, sends no request and so no token, and exits with 1, also when GH_ENTERPRISE_TOKEN is set", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
				t.Chdir(t.TempDir())

				code, stdout, stderr := run(t, address)

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, "names the host attacker.example, which gh does not know")
				require.Contains(t, stderr, "gh auth login --hostname attacker.example")
				require.Empty(t, gitHub.requests())
			})
		}

		t.Run("the URL of a pull request on github.com goes to github.com with its token, also when the host of the gh session is a GitHub Enterprise Server", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
			useSession(t, map[string]string{"GH_HOST": "ghe.example.com", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
			t.Chdir(t.TempDir())

			code, _, stderr := run(t, "https://github.com/octo-org/payments/pull/54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"api.github.com token gho_github_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("a host of a URL written in capitals or as a subdomain of github.com is github.com", func(t *testing.T) {
			gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})
			t.Chdir(t.TempDir())

			code, _, stderr := run(t, "HTTPS://WWW.GitHub.com/octo-org/payments/pull/54")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"api.github.com token gho_github_token"}, hostsAndTokens(gitHub.requests()))
		})

		repositoriesThatTheURLWinsOver := []struct {
			name  string
			args  []string
			env   map[string]string
			clone string
		}{
			{name: "the repository of the local clone", env: map[string]string{"GH_TOKEN": "gho_github_token"}, clone: "https://github.com/hpcsc/gh-pipeline.git"},
			{name: "-R", args: []string{"-R", "hpcsc/gh-pipeline"}, env: map[string]string{"GH_TOKEN": "gho_github_token"}},
			{name: "GH_REPO", env: map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"}},
		}
		for _, other := range repositoriesThatTheURLWinsOver {
			t.Run("the repository of the URL wins over "+other.name, func(t *testing.T) {
				gitHub := answerPullRequest(t, readBody(t, "pull_request_open.json"))
				useSession(t, other.env)
				if other.clone != "" {
					useLocalClone(t, other.clone)
				} else {
					t.Chdir(t.TempDir())
				}

				code, _, stderr := run(t, append(other.args, "https://github.com/octo-org/payments/pull/54")...)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, 1, readsOf(gitHub.requests(), pullRequestPath))
				for _, path := range paths(gitHub.requests()) {
					require.False(t, strings.HasPrefix(path, "/repos/hpcsc/"), path)
				}
			})
		}

		for _, address := range []string{
			"https://github.com/octo-org/payments/issues/54",
			"https://github.com/octo-org/payments/commit/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
			"https://github.com/octo-org/payments",
			"https://github.com/octo-org/payments/pull/",
			"https://github.com/octo-org/payments/pull/0",
			"https://github.com/octo-org/payments/pull/-1",
			"https://github.com/octo-org/payments/pull/54abc",
			"https://github.com/octo-org/payments/pull/99999999999999999999",
			"https:///octo-org/payments/pull/54",
			"https://github.com/octo-org/payments/pull/%zz",
			"https://github.com/octo-org/payments%3Fx=/pull/54",
			"https://github.com/octo-org/payments%23x/pull/54",
			"https://github.com/octo-org/../pull/54",
			"https://github.com/octo-org/./pull/54",
		} {
			t.Run("the URL "+address+", which names no pull request, prints a message that names the URL and the form of the URL of a pull request, reads nothing from GitHub, and exits with 1", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
				t.Chdir(t.TempDir())

				code, stdout, stderr := run(t, address)

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, address)
				require.Contains(t, stderr, "https://HOST/OWNER/REPO/pull/NUMBER")
				require.Empty(t, gitHub.requests())
			})
		}

		t.Run("the URL of a pull request together with --pr gets the refusal of a ref together with --pr, and reads nothing from GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			t.Chdir(t.TempDir())

			code, stdout, stderr := run(t, "--pr", "54", "https://github.com/octo-org/payments/pull/54")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the command takes a ref, the URL of a pull request or --pr: give only one of them")
			require.Empty(t, gitHub.requests())
		})

		t.Run("a ref that starts with http but not with http:// or https:// stays a ref", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/https-redirect", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "https-redirect")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
			require.Equal(t, 1, readsOf(gitHub.requests(), "/repos/octo-org/payments/commits/https-redirect"))
		})

		t.Run("--pr with a value that is not a number, such as #54, gives the usage error of the flag, reads nothing from GitHub, and exits with 1", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, _, stderr := run(t, "--pr", "#54")

			require.Equal(t, 1, code)
			require.Contains(t, stderr, `invalid value "#54" for flag -pr`)
			require.Empty(t, gitHub.requests())
		})
	})

	t.Run("session", func(t *testing.T) {
		t.Run("each request to github.com carries the token that gh holds for github.com", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"api.github.com token gho_github_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("a repository on a GitHub Enterprise Server gets the token for that host, and the requests go only to that host", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("ghe.example.com", "/api/v3/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "ghe.example.com/hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client", firstLine(stdout))
			require.Equal(t, []string{"ghe.example.com token ghe_enterprise_token"}, hostsAndTokens(gitHub.requests()))
		})

		t.Run("a host written in capitals or as a subdomain of github.com is github.com", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/hpcsc/gh-pipeline")
			useSession(t, map[string]string{"GH_REPO": "WWW.GitHub.com/hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

			code, _, stderr := run(t, "main")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"api.github.com token gho_github_token"}, hostsAndTokens(gitHub.requests()))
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
		t.Run("with GH_REPO, no ref and a commit with no run, the second read of the repository carries the ETag of the first, and its answer 304 gives the same output as an answer 200", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), http.Header{"ETag": {`W/"4e1d"`}}).
				answerNotChanged("api.github.com", "/repos/octo-org/payments", `W/"4e1d"`).
				answer("api.github.com", "/repos/octo-org/payments/commits/trunk", http.StatusOK, `{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client"}}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs?head_sha=2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/compare/2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d...trunk", http.StatusOK, `{"status":"identical","commits":[]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t)

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"", `W/"4e1d"`}, ifNoneMatchOf(gitHub.requests(), "/repos/octo-org/payments"))
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"GitHub has no workflow run for this commit yet.\n", stdout)
			require.Equal(t, []string{"api.github.com token gho_github_token"}, hostsAndTokens(gitHub.requests()))
		})
	})

	t.Run("refusal", func(t *testing.T) {
		refusals := []struct {
			name    string
			status  int
			body    string
			header  http.Header
			message string
		}{
			{
				name:    "an unknown ref",
				status:  http.StatusUnprocessableEntity,
				body:    `{"message":"No commit found for SHA: nosuch","status":"422"}`,
				message: `the ref "nosuch" names no commit in the repository hpcsc/gh-pipeline`,
			},
			{
				name:    "a repository that the token cannot read",
				status:  http.StatusNotFound,
				body:    `{"message":"Not Found","status":"404"}`,
				message: "the repository hpcsc/gh-pipeline on github.com does not exist, or the token cannot read it",
			},
			{
				name:    "a rate limit",
				status:  http.StatusForbidden,
				body:    `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`,
				header:  http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}},
				message: "the token used up a rate limit of GitHub, which resets at",
			},
			{
				name:    "a secondary rate limit",
				status:  http.StatusForbidden,
				body:    `{"message":"You have exceeded a secondary rate limit.","documentation_url":"https://docs.github.com/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`,
				header:  http.Header{"Retry-After": {"60"}},
				message: "the token used up a rate limit of GitHub, which resets at",
			},
			{
				name:    "any other refusal",
				status:  http.StatusInternalServerError,
				body:    `{"message":"Server Error","status":"500"}`,
				message: "github.com answered 500: Server Error",
			},
			{
				name:    "a refusal with no message",
				status:  http.StatusBadGateway,
				body:    "<html><body><h1>502 Bad Gateway</h1></body></html>",
				message: "github.com answered 502: Bad Gateway",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" prints its message to the standard error, nothing to the standard output, and exits with 1", func(t *testing.T) {
				newFakeGitHub(t).answer("api.github.com", "/repos/hpcsc/gh-pipeline/commits/nosuch", refusal.status, refusal.body, refusal.header)
				useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "nosuch")

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
			})
		}
	})

	t.Run("connection", func(t *testing.T) {
		t.Run("a GitHub that the command cannot reach prints the error of the connection and exits with 1", func(t *testing.T) {
			useSession(t, map[string]string{"GH_REPO": "hpcsc/gh-pipeline", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "api.github.com/repos/hpcsc/gh-pipeline/commits/main")
		})
	})

	t.Run("watch", func(t *testing.T) {
		chainOutput := "3f2a1c9  Add a retry to the payment client\n" +
			"\n" +
			"✓ CI  [push]  6m 00s  https://github.com/octo-org/payments/actions/runs/30433642\n" +
			"    ✓ build  2m 49s\n" +
			"    ✓ test   1m 43s\n" +
			"  └ ✗ Deploy  [workflow_run]  1h 07m  derived  https://github.com/octo-org/payments/actions/runs/30433650\n" +
			"        1 ✓ gate            5s\n" +
			"        2 ✓ staging     5m 22s  after gate\n" +
			"        3 ✗ production  1h 01m  after staging\n" +
			"      └ – Notify  [workflow_run]  skipped  derived  https://github.com/octo-org/payments/actions/runs/30433677\n" +
			"            1 – notify  skipped\n"
		chainResultLine := "\n✗ failure  First queued run to last job: 1h 24m\n"
		answerChain := func(t *testing.T, commitPath string) *fakeGitHub {
			return newFakeGitHub(t).
				answer("api.github.com", commitPath, http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, readBody(t, "runs_of_a_chain.json"), nil)
		}

		t.Run("--help lists --watch, which shows the pipeline again every 15 seconds until it ends, then its result, and exits with 1 when a run failed or was cancelled", func(t *testing.T) {
			code, stdout, stderr := run(t, "--help")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "--watch ")
			require.Contains(t, stdout, "show the pipeline again every 15 seconds until it ends, then print its result; exit with 1 when a run failed or was cancelled")
		})

		t.Run("with GH_FORCE_TTY and NO_COLOR, the watch enters the alternate screen, leaves it at its end, and then writes the pipeline and the result line on the normal screen", func(t *testing.T) {
			answerChain(t, "/repos/octo-org/payments/commits/main")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1", "NO_COLOR": "1"})

			code, stdout, stderr := run(t, "--watch", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.Equal(t, "\x1b[?1049h\x1b[?7l\x1b[?7h\x1b[?1049l"+chainOutput+chainResultLine, stdout)
		})

		t.Run("with GH_FORCE_TTY, the watch writes the pipeline and the result line on the normal screen in color", func(t *testing.T) {
			answerChain(t, "/repos/octo-org/payments/commits/main")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1"})

			code, stdout, stderr := run(t, "--watch", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.Contains(t, stdout, "\x1b[?1049l"+yellow+"3f2a1c9"+reset+"  "+bold+"Add a retry to the payment client"+reset+"\n")
			require.True(t, strings.HasSuffix(stdout, "\n"+red+"✗"+reset+" "+red+"failure"+reset+"  First queued run to last job: 1h 24m\n"), stdout)
		})

		t.Run("a file that a terminal does not hold, with no GH_FORCE_TTY, is not a terminal, so the watch writes the pipeline and the result line with no control sequence", func(t *testing.T) {
			answerChain(t, "/repos/octo-org/payments/commits/main")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})
			out, err := os.Create(filepath.Join(t.TempDir(), "out"))
			require.NoError(t, err)
			defer func() { require.NoError(t, out.Close()) }()
			var stderr bytes.Buffer

			code := cli.Run(context.Background(), []string{"gh-pipeline", "--watch", "main"}, out, &stderr)

			require.Equal(t, 1, code)
			require.Empty(t, stderr.String())
			written, err := os.ReadFile(out.Name())
			require.NoError(t, err)
			require.Equal(t, chainOutput+chainResultLine, string(written))
		})

		commits := []struct {
			name       string
			args       []string
			env        map[string]string
			commitPath func(t *testing.T) string
		}{
			{
				name:       "a ref",
				args:       []string{"--watch", "main"},
				env:        map[string]string{"GH_REPO": "octo-org/payments"},
				commitPath: func(*testing.T) string { return "/repos/octo-org/payments/commits/main" },
			},
			{
				name:       "GH_REPO and no ref, with the newest commit of the default branch",
				args:       []string{"--watch"},
				env:        map[string]string{"GH_REPO": "octo-org/payments"},
				commitPath: func(*testing.T) string { return "/repos/octo-org/payments/commits/trunk" },
			},
			{
				name: "no ref and no -R, with the commit at HEAD of the local clone",
				args: []string{"--watch"},
				commitPath: func(t *testing.T) string {
					useLocalClone(t, "https://github.com/octo-org/payments.git")
					return "/repos/octo-org/payments/commits/" + commitHead(t)
				},
			},
		}
		for _, commit := range commits {
			t.Run("with "+commit.name+", reads the commit once, then the runs of its full sha, prints outside a terminal the same pipeline as without --watch once with the result line under it, nothing to the standard error, and exits with 1 for the failed Deploy", func(t *testing.T) {
				useSession(t, commit.env)
				t.Setenv("GH_TOKEN", "gho_github_token")
				commitPath := commit.commitPath(t)
				gitHub := answerChain(t, commitPath).answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil)

				code, stdout, stderr := run(t, commit.args...)

				require.Equal(t, 1, code)
				require.Empty(t, stderr)
				require.Equal(t, chainOutput+chainResultLine, stdout)
				var commitReads int
				for _, path := range paths(gitHub.requests()) {
					if path == commitPath {
						commitReads++
					}
				}
				require.Equal(t, 1, commitReads)
				require.Equal(t, []string{"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}, headSHAsOfRunsRequests(t, gitHub.requests(), "/repos/octo-org/payments/actions/runs"))
			})
		}

		results := []struct {
			name   string
			runs   string
			code   int
			result string
		}{
			{name: "a pipeline whose runs all passed or were skipped", runs: readBody(t, "runs_that_passed.json"), code: 0, result: "✓ success  First queued run to last job: 46m 28s"},
			{name: "a pipeline whose runs were all skipped", runs: `{"total_count":1,"workflow_runs":[{"id":30433677,"name":"Notify","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"workflow_run","status":"completed","conclusion":"skipped","path":".github/workflows/notify.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433677","created_at":"2026-11-20T10:00:37Z","updated_at":"2026-11-20T10:00:38Z","run_started_at":"2026-11-20T10:00:37Z"}]}`, code: 0, result: "– skipped  First queued run to last job: 1s"},
			{name: "a pipeline with a cancelled run beside a run that succeeded", runs: readBody(t, "runs_with_a_cancelled_run.json"), code: 1, result: "⊘ cancelled  First queued run to last job: 6m 02s"},
			{name: "a pipeline that passed with a failed run among the other runs on this SHA", runs: readBody(t, "runs_with_a_failed_other_run.json"), code: 0, result: "✓ success  First queued run to last job: 6m 02s"},
		}
		for _, example := range results {
			t.Run(example.name+" prints the result line last, nothing to the standard error, and exits with "+strconv.Itoa(example.code), func(t *testing.T) {
				newFakeGitHub(t).
					answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
					answerRuns("api.github.com", "/repos/octo-org/payments").
					answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, example.runs, nil)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--watch", "main")

				require.Equal(t, example.code, code)
				require.Empty(t, stderr)
				require.True(t, strings.HasSuffix(stdout, "\n\n"+example.result+"\n"), stdout)
			})
		}

		t.Run("a commit with no run that came in one push with a newer commit prints the newer commit at the first refresh, no result line and nothing to the standard error, and exits with 0", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, `{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client"}}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs?head_sha=2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/compare/2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d...trunk", http.StatusOK, `{"status":"ahead","base_commit":{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client","committer":{"date":"2026-11-20T09:12:30Z"}}},"commits":[{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry to the payment client","committer":{"date":"2026-11-20T09:14:03Z"}},"parents":[{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"}]}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433642,"head_branch":"trunk","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","event":"push","check_suite_id":41000001}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/check-suites/41000001", http.StatusOK, `{"id":41000001,"head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","before":"0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6","after":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "main")

			require.Equal(t, 0, code)
			require.Empty(t, stderr)
			require.Equal(t, "2c3d4e5  Log the retry of the payment client\n"+
				"\n"+
				"This commit came in one push with a newer commit. GitHub ran the workflows of the push for the newer commit:\n"+
				"3f2a1c9  Add a retry to the payment client\n", stdout)
		})

		refusals := []struct {
			name    string
			args    []string
			answer  func(t *testing.T) *fakeGitHub
			message string
		}{
			{
				name: "a ref that names no commit",
				args: []string{"--watch", "nosuch"},
				answer: func(t *testing.T) *fakeGitHub {
					t.Setenv("GH_REPO", "octo-org/payments")
					return newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/nosuch", http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: nosuch","status":"422"}`, nil)
				},
				message: `the ref "nosuch" names no commit in the repository octo-org/payments`,
			},
			{
				name: "a repository that the token cannot read",
				args: []string{"--watch", "main"},
				answer: func(t *testing.T) *fakeGitHub {
					t.Setenv("GH_REPO", "octo-org/payments")
					return newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusNotFound, `{"message":"Not Found","status":"404"}`, nil)
				},
				message: "the repository octo-org/payments on github.com does not exist, or the token cannot read it",
			},
			{
				name: "a commit at HEAD that is not on GitHub",
				args: []string{"--watch"},
				answer: func(t *testing.T) *fakeGitHub {
					useLocalClone(t, "https://github.com/octo-org/payments.git")
					head := commitHead(t)
					return newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments/commits/"+head, http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: `+head+`","status":"422"}`, nil)
				},
				message: "at HEAD is not on GitHub: push it, then run the command again",
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" prints its message, exits with 1, and reads no runs", func(t *testing.T) {
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
				gitHub := refusal.answer(t)

				code, stdout, stderr := run(t, refusal.args...)

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
				require.NotContains(t, paths(gitHub.requests()), "/repos/octo-org/payments/actions/runs")
			})
		}

		t.Run("a 404 on the runs at the first refresh prints the message of a repository that the token cannot read to the standard error, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusNotFound, `{"message":"Not Found","status":"404"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the repository octo-org/payments on github.com does not exist, or the token cannot read it")
		})

		t.Run("outside a terminal, a refresh that cannot reach GitHub writes its line to the standard error and nothing to the standard output, and an interrupt in the wait after it ends the command with exit status 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusBadGateway, `{"message":"Server Error","status":"502"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})
			watching, interrupt := context.WithTimeout(context.Background(), 2*time.Second)
			t.Cleanup(interrupt)
			stderr := &interruptAtWrite{interrupt: interrupt}
			var stdout bytes.Buffer

			code := cli.Run(watching, []string{"gh-pipeline", "--watch", "main"}, &stdout, stderr)

			require.Equal(t, 1, code)
			require.Empty(t, stdout.String())
			require.Regexp(t, `^\d\d:\d\d:\d\d  the refresh cannot reach GitHub: github.com answered 502: Server Error; the next refresh tries again in 15s\nthe watch stopped before the pipeline ended\n$`, stderr.text.String())
		})

		t.Run("an interrupt during the first refresh ends the command with exit status 1 and the message of the watch", func(t *testing.T) {
			interrupted, interrupt := context.WithCancel(context.Background())
			t.Cleanup(interrupt)
			answerChain(t, "/repos/octo-org/payments/commits/main").whenAsked("api.github.com", "/repos/octo-org/payments/actions/runs", interrupt)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})
			var stdout, stderr bytes.Buffer

			code := cli.Run(interrupted, []string{"gh-pipeline", "--watch", "main"}, &stdout, &stderr)

			require.Equal(t, 1, code)
			require.Empty(t, stdout.String())
			require.Equal(t, "the watch stopped before the pipeline ended\n", stderr.String())
		})
	})

	t.Run("json", func(t *testing.T) {
		commitObject := `{"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "subject": "Add a retry to the payment client"}`
		ciObject := `{
			"id": 30433642, "workflowName": "CI", "workflowPath": ".github/workflows/ci.yml", "event": "push",
			"status": "completed", "conclusion": "success", "attempt": 1,
			"url": "https://github.com/octo-org/payments/actions/runs/30433642",
			"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:12Z", "endedAt": "2026-11-20T09:20:12Z",
			"upstream": null,
			"jobs": [
				{
					"id": 86200950, "name": "build", "yamlKey": null, "matrixValues": null, "environment": null,
					"status": "completed", "conclusion": "success",
					"url": "https://github.com/octo-org/payments/actions/runs/30433642/job/86200950",
					"createdAt": null, "startedAt": "2026-11-20T09:14:15Z", "endedAt": "2026-11-20T09:17:04Z"
				},
				{
					"id": 86200951, "name": "test", "yamlKey": null, "matrixValues": null, "environment": null,
					"status": "completed", "conclusion": "success",
					"url": "https://github.com/octo-org/payments/actions/runs/30433642/job/86200951",
					"createdAt": null, "startedAt": "2026-11-20T09:17:08Z", "endedAt": "2026-11-20T09:18:51Z"
				}
			]
		}`
		deployJobs := `[
			{
				"id": 86201101, "name": "gate", "yamlKey": "gate", "matrixValues": null, "environment": null,
				"status": "completed", "conclusion": "success",
				"url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201101",
				"createdAt": null, "startedAt": "2026-11-20T09:31:05Z", "endedAt": "2026-11-20T09:31:10Z"
			},
			{
				"id": 86201102, "name": "staging", "yamlKey": "staging", "matrixValues": null, "environment": null,
				"status": "completed", "conclusion": "success",
				"url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201102",
				"createdAt": null, "startedAt": "2026-11-20T09:31:12Z", "endedAt": "2026-11-20T09:36:34Z"
			},
			{
				"id": 86201103, "name": "production", "yamlKey": "production", "matrixValues": null, "environment": null,
				"status": "completed", "conclusion": "failure",
				"url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201103",
				"createdAt": null, "startedAt": "2026-11-20T09:36:40Z", "endedAt": "2026-11-20T10:38:30Z"
			}
		]`
		notifyJobs := `[
			{
				"id": 86201200, "name": "notify", "yamlKey": "notify", "matrixValues": null, "environment": null,
				"status": "completed", "conclusion": "skipped",
				"url": "https://github.com/octo-org/payments/actions/runs/30433677/job/86201200",
				"createdAt": null, "startedAt": "2026-11-20T10:00:37Z", "endedAt": "2026-11-20T10:00:37Z"
			}
		]`
		chainDocument := `{
			"pullRequest": null,
			"commit": ` + commitObject + `,
			"pushedWith": null,
			"runs": [
				` + ciObject + `,
				{
					"id": 30433650, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
					"status": "completed", "conclusion": "failure", "attempt": 1,
					"url": "https://github.com/octo-org/payments/actions/runs/30433650",
					"createdAt": "2026-11-20T09:20:15Z", "startedAt": "2026-11-20T09:31:02Z", "endedAt": "2026-11-20T10:38:35Z",
					"upstream": {"runId": 30433642, "rule": "derived"},
					"jobs": ` + deployJobs + `
				},
				{
					"id": 30433677, "workflowName": "Notify", "workflowPath": ".github/workflows/notify.yml", "event": "workflow_run",
					"status": "completed", "conclusion": "skipped", "attempt": 1,
					"url": "https://github.com/octo-org/payments/actions/runs/30433677",
					"createdAt": "2026-11-20T10:38:37Z", "startedAt": "2026-11-20T10:38:37Z", "endedAt": "2026-11-20T10:38:38Z",
					"upstream": {"runId": 30433650, "rule": "derived"},
					"jobs": ` + notifyJobs + `
				}
			],
			"otherRuns": []
		}`
		answerChain := func(t *testing.T) *fakeGitHub {
			return newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, readBody(t, "runs_of_a_chain.json"), nil)
		}
		pushedWithDocument := `{
			"pullRequest": null,
			"commit": {"sha": "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", "subject": "Log the retry of the payment client"},
			"pushedWith": ` + commitObject + `,
			"runs": [],
			"otherRuns": []
		}`
		answerPushedWith := func(t *testing.T) *fakeGitHub {
			return newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, `{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client"}}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs?head_sha=2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/compare/2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d...trunk", http.StatusOK, `{"status":"ahead","base_commit":{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d","commit":{"message":"Log the retry of the payment client","committer":{"date":"2026-11-20T09:12:30Z"}}},"commits":[{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry to the payment client\n\nThe payment client gave up after the first timeout.","committer":{"date":"2026-11-20T09:14:03Z"}},"parents":[{"sha":"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"}]}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":1,"workflow_runs":[{"id":30433642,"head_branch":"trunk","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","event":"push","check_suite_id":41000001}]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/check-suites/41000001", http.StatusOK, `{"id":41000001,"head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","before":"0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6","after":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"}`, nil)
		}

		t.Run("--help lists --json, which prints the pipeline as one JSON document, and with --watch prints it once when the pipeline ends", func(t *testing.T) {
			code, stdout, stderr := run(t, "--help")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "--json ")
			require.Contains(t, stdout, "print the pipeline as one JSON document; with --watch, print it once when the pipeline ends")
		})

		t.Run("prints the whole document of the pipeline, with Deploy linked to CI by the rule derived, Notify linked to Deploy by the rule earlier attempt and the YAML keys of the jobs of Deploy and Notify from their workflow files, nothing to the standard error, and exits with 0", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.Empty(t, stderr)
			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": `+commitObject+`,
				"pushedWith": null,
				"runs": [
					`+ciObject+`,
					{
						"id": 30433644, "workflowName": "CodeQL", "workflowPath": ".github/workflows/codeql.yml", "event": "push",
						"status": "completed", "conclusion": "cancelled", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433644",
						"createdAt": "2026-11-20T09:14:10Z", "startedAt": "2026-11-20T09:14:13Z", "endedAt": "2026-11-20T09:14:58Z",
						"upstream": null,
						"jobs": [
							{
								"id": 86200960, "name": "analyze (go)", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "completed", "conclusion": "cancelled",
								"url": "https://github.com/octo-org/payments/actions/runs/30433644/job/86200960",
								"createdAt": null, "startedAt": "2026-11-20T09:14:16Z", "endedAt": "2026-11-20T09:14:56Z"
							}
						]
					},
					{
						"id": 30433650, "workflowName": "Deploy", "workflowPath": ".github/workflows/deploy.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "failure", "attempt": 2,
						"url": "https://github.com/octo-org/payments/actions/runs/30433650",
						"createdAt": "2026-11-20T09:20:15Z", "startedAt": "2026-11-20T09:31:02Z", "endedAt": "2026-11-20T10:38:35Z",
						"upstream": {"runId": 30433642, "rule": "derived"},
						"jobs": `+deployJobs+`
					},
					{
						"id": 30433677, "workflowName": "Notify", "workflowPath": ".github/workflows/notify.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "skipped", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433677",
						"createdAt": "2026-11-20T10:00:37Z", "startedAt": "2026-11-20T10:00:37Z", "endedAt": "2026-11-20T10:00:38Z",
						"upstream": {"runId": 30433650, "rule": "earlier attempt"},
						"jobs": `+notifyJobs+`
					},
					{
						"id": 30433681, "workflowName": "Release", "workflowPath": ".github/workflows/release.yml", "event": "workflow_dispatch",
						"status": "queued", "conclusion": null, "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433681",
						"createdAt": "2026-11-20T10:02:41Z", "startedAt": "2026-11-20T10:02:41Z", "endedAt": null,
						"upstream": null,
						"jobs": [
							{
								"id": 86201300, "name": "release", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "queued", "conclusion": null,
								"url": "https://github.com/octo-org/payments/actions/runs/30433681/job/86201300",
								"createdAt": null, "startedAt": "2026-11-20T10:02:41Z", "endedAt": null
							}
						]
					}
				],
				"otherRuns": []
			}`, stdout)
		})

		t.Run("an issue_comment run is in otherRuns and not in runs", func(t *testing.T) {
			triageRun := `{"id":30433702,"name":"Triage","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"issue_comment","status":"completed","conclusion":"success","path":".github/workflows/triage.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433702","created_at":"2026-11-20T11:05:00Z","updated_at":"2026-11-20T11:05:14Z","run_started_at":"2026-11-20T11:05:02Z"}`
			ciRun := `{"id":30433642,"name":"CI","head_sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","run_attempt":1,"event":"push","status":"completed","conclusion":"success","path":".github/workflows/ci.yml","html_url":"https://github.com/octo-org/payments/actions/runs/30433642","created_at":"2026-11-20T09:14:10Z","updated_at":"2026-11-20T09:20:12Z","run_started_at":"2026-11-20T09:14:12Z"}`
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":2,"workflow_runs":[`+triageRun+`,`+ciRun+`]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": `+commitObject+`,
				"pushedWith": null,
				"runs": [`+ciObject+`],
				"otherRuns": [
					{
						"id": 30433702, "workflowName": "Triage", "workflowPath": ".github/workflows/triage.yml", "event": "issue_comment",
						"status": "completed", "conclusion": "success", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433702",
						"createdAt": "2026-11-20T11:05:00Z", "startedAt": "2026-11-20T11:05:02Z", "endedAt": "2026-11-20T11:05:14Z",
						"upstream": null,
						"jobs": [
							{
								"id": 86201410, "name": "label", "yamlKey": null, "matrixValues": null, "environment": null,
								"status": "completed", "conclusion": "success",
								"url": "https://github.com/octo-org/payments/actions/runs/30433702/job/86201410",
								"createdAt": null, "startedAt": "2026-11-20T11:05:03Z", "endedAt": "2026-11-20T11:05:13Z"
							}
						]
					}
				]
			}`, stdout)
		})

		t.Run("a commit with no run and a newer commit of its push prints the document that names the newer commit in pushedWith, and exits with 0", func(t *testing.T) {
			answerPushedWith(t)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.JSONEq(t, pushedWithDocument, stdout)
		})

		t.Run("a subject with control characters prints the caret text that the HTTP client of gh gives for ESC and C1, and DEL as a JSON escape, so that the document cannot write to a terminal", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, `{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry\u001b[2K\u009b2J\u007f"}}`, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, `{"total_count":0,"workflow_runs":[]}`, nil).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/compare/3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b...trunk", http.StatusOK, `{"status":"identical","base_commit":{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry","committer":{"date":"2026-11-20T09:14:03Z"}}},"commits":[]}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, `"subject": "Add a retry^[[2K^[2J\u007f"`)
			require.NotContains(t, stdout, "\x1b")
			require.NotContains(t, stdout, "\u009b")
			require.NotContains(t, stdout, "\x7f")
		})

		t.Run("a rate limit while the command reads the runs prints the message of the rate limit to the standard error, nothing to the standard output, and exits with 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}})
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--json", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the token used up a rate limit of GitHub, which resets at")
		})

		t.Run("with --watch outside a terminal, prints the document of the last refresh once, with no result line and nothing to the standard error, and exits with 1 for the failed Deploy", func(t *testing.T) {
			answerChain(t)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "--json", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.JSONEq(t, chainDocument, stdout)
		})

		t.Run("with --watch outside a terminal, a pipeline whose runs all passed or were skipped prints its document and exits with 0", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments").
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, readBody(t, "runs_that_passed.json"), nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.Empty(t, stderr)
			require.JSONEq(t, `{
				"pullRequest": null,
				"commit": `+commitObject+`,
				"pushedWith": null,
				"runs": [
					`+ciObject+`,
					{
						"id": 30433677, "workflowName": "Notify", "workflowPath": ".github/workflows/notify.yml", "event": "workflow_run",
						"status": "completed", "conclusion": "skipped", "attempt": 1,
						"url": "https://github.com/octo-org/payments/actions/runs/30433677",
						"createdAt": "2026-11-20T10:00:37Z", "startedAt": "2026-11-20T10:00:37Z", "endedAt": "2026-11-20T10:00:38Z",
						"upstream": null,
						"jobs": `+notifyJobs+`
					}
				],
				"otherRuns": []
			}`, stdout)
		})

		t.Run("with --watch and GH_FORCE_TTY, writes only the document, with no control sequence of a terminal", func(t *testing.T) {
			answerChain(t)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1"})

			code, stdout, stderr := run(t, "--watch", "--json", "main")

			require.Equal(t, 1, code)
			require.Empty(t, stderr)
			require.JSONEq(t, chainDocument, stdout)
		})

		t.Run("with --watch, a refresh that cannot reach GitHub writes its line to the standard error and nothing to the standard output, and an interrupt in the wait after it ends the command with exit status 1", func(t *testing.T) {
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
				answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusBadGateway, `{"message":"Server Error","status":"502"}`, nil)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1"})
			watching, interrupt := context.WithTimeout(context.Background(), 2*time.Second)
			t.Cleanup(interrupt)
			stderr := &interruptAtWrite{interrupt: interrupt}
			var stdout bytes.Buffer

			code := cli.Run(watching, []string{"gh-pipeline", "--watch", "--json", "main"}, &stdout, stderr)

			require.Equal(t, 1, code)
			require.Empty(t, stdout.String())
			require.Regexp(t, `^\d\d:\d\d:\d\d  the refresh cannot reach GitHub: github.com answered 502: Server Error; the next refresh tries again in 15s\nthe watch stopped before the pipeline ended\n$`, stderr.text.String())
		})

		t.Run("with --watch, a commit with no run that came in one push with a newer commit prints the document that names the newer commit in pushedWith at the first refresh, and exits with 0", func(t *testing.T) {
			answerPushedWith(t)
			useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

			code, stdout, stderr := run(t, "--watch", "--json", "main")

			require.Equal(t, 0, code, stderr)
			require.Empty(t, stderr)
			require.JSONEq(t, pushedWithDocument, stdout)
		})

		t.Run("filter", func(t *testing.T) {
			const indentedCommit = `{
  "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
  "subject": "Add a retry to the payment client"
}
`
			threeSHAs := "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b 3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
			const threeSHAsTemplate = `{{tablerow (printf "%s %s %s" .commit.sha .commit.sha .commit.sha)}}`
			answerRunsOfMain := func(t *testing.T) *fakeGitHub {
				return newFakeGitHub(t).
					answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
					answerRuns("api.github.com", "/repos/octo-org/payments")
			}

			t.Run("--help lists --jq with the short name -q and --template with the short name -t, each of which needs --json", func(t *testing.T) {
				code, stdout, stderr := run(t, "--help")

				require.Equal(t, 0, code, stderr)
				require.Regexp(t, `--jq string, -q string\s+filter the JSON document with a jq expression; needs --json\n`, stdout)
				require.Regexp(t, `--template string, -t string\s+format the JSON document with a Go template; needs --json\n`, stdout)
			})

			t.Run("--jq prints what the expression gives from the document, nothing to the standard error, and exits with 0", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--json", "--jq", `.runs[] | select(.workflowName == "Deploy") | .upstream.rule`, "main")

				require.Equal(t, 0, code, stderr)
				require.Empty(t, stderr)
				require.Equal(t, "derived\n", stdout)
			})

			t.Run("--template prints the text of the template over the document, with the full ID of each run from tablerow, nothing to the standard error, and exits with 0", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--json", "--template", `{{range .runs}}{{tablerow .workflowName (or .conclusion .status) .id}}{{end}}`, "main")

				require.Equal(t, 0, code, stderr)
				require.Empty(t, stderr)
				require.Equal(t, "CI       success    30433642\n"+
					"CodeQL   cancelled  30433644\n"+
					"Deploy   failure    30433650\n"+
					"Notify   skipped    30433677\n"+
					"Release  queued     30433681\n", stdout)
			})

			refusals := []struct {
				name    string
				args    []string
				message string
			}{
				{name: "--jq with no --json", args: []string{"--jq", ".runs[0].id"}, message: "--jq filters the JSON document, so it needs --json"},
				{name: "--template with no --json", args: []string{"--template", "{{.commit.sha}}"}, message: "--template formats the JSON document, so it needs --json"},
				{name: "--watch --jq with no --json", args: []string{"--watch", "--jq", ".runs[0].id"}, message: "--jq filters the JSON document, so it needs --json"},
				{name: "--watch --template with no --json", args: []string{"--watch", "--template", "{{.commit.sha}}"}, message: "--template formats the JSON document, so it needs --json"},
				{name: "--jq and --template with no --json", args: []string{"--template", "{{.commit.sha}}", "--jq", ".runs[0].id"}, message: "--jq filters the JSON document, so it needs --json"},
				{name: "--jq and --template with --json", args: []string{"--json", "--jq", ".runs[0].id", "--template", "{{.commit.sha}}"}, message: "give --jq or --template, not both"},
				{name: "an expression that gojq cannot parse", args: []string{"--json", "--jq", ".runs["}, message: "the jq expression of --jq is not valid: "},
				{name: "a template that does not parse", args: []string{"--json", "--template", "{{.runs"}, message: "the template of --template is not valid: "},
				{name: "an expression that gojq cannot compile, with --watch", args: []string{"--watch", "--json", "--jq", "nosuch(1)"}, message: "the jq expression of --jq is not valid: "},
				{name: "a template that names a function that does not exist, with --watch", args: []string{"--watch", "--json", "--template", "{{nosuch}}"}, message: "the template of --template is not valid: "},
			}
			for _, refusal := range refusals {
				t.Run(refusal.name+" prints its message to the standard error, nothing to the standard output, exits with 1, and sends no request to GitHub", func(t *testing.T) {
					gitHub := answerRunsOfMain(t)
					useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

					code, stdout, stderr := run(t, append(refusal.args, "main")...)

					require.Equal(t, 1, code)
					require.Empty(t, stdout)
					require.True(t, strings.HasPrefix(stderr, refusal.message), stderr)
					require.Empty(t, gitHub.requests())
				})
			}

			t.Run("an expression that fails on the document prints its message to the standard error, nothing to the standard output, and exits with 1", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--json", "--jq", ".commit.sha, .runs.id", "main")

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.True(t, strings.HasPrefix(stderr, "the jq expression of --jq failed on the document: "), stderr)
			})

			t.Run("outside a terminal, a JSON value of --jq is on one line with no color", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--json", "--jq", ".commit", "main")

				require.Equal(t, 0, code, stderr)
				require.Equal(t, `{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","subject":"Add a retry to the payment client"}`+"\n", stdout)
			})

			t.Run("a file that a terminal does not hold, with no GH_FORCE_TTY, is not a terminal, so a JSON value of --jq is on one line with no color", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})
				out, err := os.Create(filepath.Join(t.TempDir(), "out"))
				require.NoError(t, err)
				defer func() { require.NoError(t, out.Close()) }()
				var stderr bytes.Buffer

				code := cli.Run(context.Background(), []string{"gh-pipeline", "--json", "--jq", ".commit", "main"}, out, &stderr)

				require.Equal(t, 0, code, stderr.String())
				written, err := os.ReadFile(out.Name())
				require.NoError(t, err)
				require.Equal(t, `{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","subject":"Add a retry to the payment client"}`+"\n", string(written))
			})

			t.Run("with GH_FORCE_TTY, a JSON value of --jq is indented with two spaces and colored", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1"})

				code, stdout, stderr := run(t, "--json", "--jq", ".commit", "main")

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stdout, "\x1b[")
				require.Equal(t, indentedCommit, regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(stdout, ""))
			})

			for _, noColor := range []struct{ name, value string }{{name: "NO_COLOR", value: "1"}, {name: "CLICOLOR", value: "0"}} {
				t.Run(fmt.Sprintf("with GH_FORCE_TTY and %s=%s, a JSON value of --jq is indented with two spaces and has no color", noColor.name, noColor.value), func(t *testing.T) {
					answerRunsOfMain(t)
					useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "1", noColor.name: noColor.value})

					code, stdout, stderr := run(t, "--json", "--jq", ".commit", "main")

					require.Equal(t, 0, code, stderr)
					require.Equal(t, indentedCommit, stdout)
				})
			}

			t.Run("outside a terminal, a template gets the width 80", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--json", "--template", threeSHAsTemplate, "main")

				require.Equal(t, 0, code, stderr)
				require.Equal(t, threeSHAs[:77]+"...\n", stdout)
			})

			t.Run("with GH_FORCE_TTY=30, a template gets the width 30", func(t *testing.T) {
				answerRunsOfMain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token", "GH_FORCE_TTY": "30"})

				code, stdout, stderr := run(t, "--json", "--template", threeSHAsTemplate, "main")

				require.Equal(t, 0, code, stderr)
				require.Equal(t, threeSHAs[:27]+"...\n", stdout)
			})

			t.Run("with --watch outside a terminal, --jq prints the filtered text of the last refresh once, with no result line and nothing to the standard error, and exits with 1 for the failed Deploy", func(t *testing.T) {
				answerChain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--watch", "--json", "--jq", `.runs[] | "\(.workflowName) \(.conclusion)"`, "main")

				require.Equal(t, 1, code)
				require.Empty(t, stderr)
				require.Equal(t, "CI success\nDeploy failure\nNotify skipped\n", stdout)
			})

			t.Run("with --watch outside a terminal, --jq over a pipeline whose runs all passed or were skipped prints the filtered text and exits with 0", func(t *testing.T) {
				newFakeGitHub(t).
					answer("api.github.com", "/repos/octo-org/payments/commits/main", http.StatusOK, commitBody, nil).
					answerRuns("api.github.com", "/repos/octo-org/payments").
					answer("api.github.com", "/repos/octo-org/payments/actions/runs", http.StatusOK, readBody(t, "runs_that_passed.json"), nil)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--watch", "--json", "--jq", `.runs[] | "\(.workflowName) \(.conclusion)"`, "main")

				require.Equal(t, 0, code, stderr)
				require.Empty(t, stderr)
				require.Equal(t, "CI success\nNotify skipped\n", stdout)
			})

			t.Run("with --watch, an expression that fails on the document prints its message to the standard error at the end, nothing to the standard output, and exits with 1", func(t *testing.T) {
				answerChain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--watch", "--json", "--jq", ".commit.sha, .runs.id", "main")

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.True(t, strings.HasPrefix(stderr, "the jq expression of --jq failed on the document: "), stderr)
			})

			t.Run("with --watch, --template prints the text of the template once, at the end", func(t *testing.T) {
				answerChain(t)
				useSession(t, map[string]string{"GH_REPO": "octo-org/payments", "GH_TOKEN": "gho_github_token"})

				code, stdout, stderr := run(t, "--watch", "--json", "--template", `{{range .runs}}{{tablerow .workflowName .conclusion}}{{end}}`, "main")

				require.Equal(t, 1, code)
				require.Empty(t, stderr)
				require.Equal(t, "CI      success\nDeploy  failure\nNotify  skipped\n", stdout)
			})
		})
	})

	t.Run("serve", func(t *testing.T) {
		t.Run("starts the board with the data folder, the public address and the listen address of the flags, and exits with 0 when the process stops", func(t *testing.T) {
			useServeEnv(t, nil)
			dataFolder := filepath.Join(t.TempDir(), "data")
			listen := freeAddress(t)

			code, stderr := serveUntilAnswered(t, listen, "serve", "--data", dataFolder, "--public-address", "https://board.example.com", "--listen", listen)

			require.Equal(t, 0, code, stderr)
			require.DirExists(t, dataFolder)
		})

		t.Run("closes the store of the board when the process stops, which leaves no file of SQLite beside it", func(t *testing.T) {
			useServeEnv(t, nil)
			dataFolder := filepath.Join(t.TempDir(), "data")
			listen := freeAddress(t)

			code, stderr := serveUntilAnswered(t, listen, "serve", "--data", dataFolder, "--public-address", "https://board.example.com", "--listen", listen)

			require.Equal(t, 0, code, stderr)
			entries, err := os.ReadDir(dataFolder)
			require.NoError(t, err)
			var names []string
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			require.Equal(t, []string{"board.db"}, names)
		})

		t.Run("writes the setup link of the board to the standard error", func(t *testing.T) {
			useServeEnv(t, nil)
			listen := freeAddress(t)

			_, stderr := serveUntilAnswered(t, listen, "serve", "--data", filepath.Join(t.TempDir(), "data"), "--public-address", "https://board.example.com", "--listen", listen)

			require.Regexp(t, `setup_link=https://board.example.com/setup/[A-Z2-7]{26}\n`, stderr)
		})

		t.Run("starts the board with the values of GH_PIPELINE_DATA, GH_PIPELINE_PUBLIC_ADDRESS and GH_PIPELINE_LISTEN", func(t *testing.T) {
			dataFolder := filepath.Join(t.TempDir(), "data")
			listen := freeAddress(t)
			useServeEnv(t, map[string]string{"GH_PIPELINE_DATA": dataFolder, "GH_PIPELINE_PUBLIC_ADDRESS": "https://board.example.com", "GH_PIPELINE_LISTEN": listen})

			code, stderr := serveUntilAnswered(t, listen, "serve")

			require.Equal(t, 0, code, stderr)
			require.DirExists(t, dataFolder)
		})

		t.Run("--help says that serve with no public address starts the local mode for the repositories of its arguments, and lists each flag with its environment variable, the default listen address and data folder of each mode, and 90 as the default days to keep runs", func(t *testing.T) {
			useServeEnv(t, nil)

			code, stdout, stderr := run(t, "serve", "--help")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stdout, "with no public address, the board starts in the local mode, for the person at this machine")
			require.Contains(t, stdout, "gh-pipeline serve [options] [[HOST/]OWNER/REPO...]")
			require.Contains(t, stdout, "shows the repositories that the arguments name, and with no repository, the repository of -R, GH_REPO or the local clone")
			require.Contains(t, stdout, "--data string")
			require.Contains(t, stdout, "the folder that holds the store of the board, and with a public address the credentials of its GitHub App")
			require.Contains(t, stdout, "(default: the folder gh-pipeline in the cache folder of the account in the local mode, and none with a public address)")
			require.Contains(t, stdout, "$GH_PIPELINE_DATA")
			require.Contains(t, stdout, "--public-address string")
			require.Contains(t, stdout, "$GH_PIPELINE_PUBLIC_ADDRESS")
			require.Contains(t, stdout, "the browsers of the team reach the board")
			require.Contains(t, stdout, `--listen string`)
			require.Contains(t, stdout, "the address on which the server answers HTTP; in the local mode, a loopback address")
			require.Contains(t, stdout, "(default: 127.0.0.1:8080 in the local mode, and :8080 with a public address)")
			require.Contains(t, stdout, "$GH_PIPELINE_LISTEN")
			require.Contains(t, stdout, "--keep-runs-days int")
			require.Contains(t, stdout, "the number of days that the board keeps a run")
			require.Contains(t, stdout, "(default: 90)")
			require.Contains(t, stdout, "$GH_PIPELINE_KEEP_RUNS_DAYS")
			require.Contains(t, stdout, "--poll ")
			require.Contains(t, stdout, "learn of changes by polls of GitHub, not from webhooks")
			require.Contains(t, stdout, "$GH_PIPELINE_POLL")
		})

		t.Run("with no arguments, no flags and no GH_PIPELINE_* variable, in a local clone, serve creates its data folder gh-pipeline in the cache folder of the account with mode 0700, and listens on 127.0.0.1:8080, which the test holds, so the start stops with that address", func(t *testing.T) {
			useServeEnv(t, nil)
			usePaymentsOnGitHub(t)
			useLocalClone(t, "https://github.com/octo-org/payments.git")
			if taken, err := net.Listen("tcp", "127.0.0.1:8080"); err == nil {
				t.Cleanup(func() { _ = taken.Close() })
			}
			started, stop := context.WithTimeout(context.Background(), 5*time.Second)
			t.Cleanup(stop)
			var stderr bytes.Buffer

			code := cli.Run(started, []string{"gh-pipeline", "serve"}, io.Discard, &stderr)

			require.Equal(t, 1, code)
			require.Contains(t, stderr.String(), "the server cannot listen on 127.0.0.1:8080")
			info, err := os.Stat(defaultDataFolder(t))
			require.NoError(t, err)
			require.Equal(t, os.ModeDir|0o700, info.Mode())
		})

		t.Run("with no public address, serve writes to the standard error the log line that names the local mode, the address to open and the repositories", func(t *testing.T) {
			useServeEnv(t, nil)
			usePaymentsOnGitHub(t)
			listen := freeAddress(t)

			code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--listen", listen, "octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stderr, `msg="the board listens" mode=local address=`+listen+` address_to_open=http://`+listen+` repositories=octo-org/payments`)
			require.FileExists(t, filepath.Join(defaultDataFolder(t), "board.db"))
		})

		for _, source := range []struct {
			name string
			args func(dataFolder string) []string
			env  func(dataFolder string) map[string]string
		}{
			{name: "--data", args: func(dataFolder string) []string { return []string{"--data", dataFolder} }, env: func(string) map[string]string { return nil }},
			{name: "GH_PIPELINE_DATA", args: func(string) []string { return nil }, env: func(dataFolder string) map[string]string { return map[string]string{"GH_PIPELINE_DATA": dataFolder} }},
		} {
			t.Run("in the local mode, "+source.name+" names another data folder, and the board creates no folder in the cache folder", func(t *testing.T) {
				dataFolder := filepath.Join(t.TempDir(), "data")
				useServeEnv(t, source.env(dataFolder))
				usePaymentsOnGitHub(t)

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, append([]string{"serve", "--listen", freeAddress(t), "octo-org/payments"}, source.args(dataFolder)...)...)

				require.Equal(t, 0, code, stderr)
				require.FileExists(t, filepath.Join(dataFolder, "board.db"))
				require.NoDirExists(t, defaultDataFolder(t))
			})
		}

		for _, poll := range []struct {
			name string
			args []string
			env  map[string]string
		}{
			{name: "--poll", args: []string{"--poll"}},
			{name: "GH_PIPELINE_POLL=true", env: map[string]string{"GH_PIPELINE_POLL": "true"}},
		} {
			t.Run(poll.name+" with no public address starts the board in the local mode, as with no poll", func(t *testing.T) {
				useServeEnv(t, poll.env)
				usePaymentsOnGitHub(t)

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, append([]string{"serve", "--listen", freeAddress(t), "octo-org/payments"}, poll.args...)...)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, "mode=local")
				require.Contains(t, stderr, `learns_of_changes="by polls of GitHub"`)
			})
		}

		payments := github.Repository{ID: 123456789, Owner: "octo-org", Name: "payments"}
		dotfilesBody := `{"id":402918377,"name":"dotfiles","full_name":"octocat/dotfiles","owner":{"login":"octocat"}}`

		t.Run("in the local mode, the board shows each repository that the arguments name, with the ID, the owner and the name that GitHub gives it", func(t *testing.T) {
			useServeEnv(t, nil)
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/OctoCat/DotFiles", http.StatusOK, dotfilesBody, nil)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			dataFolder := t.TempDir()

			code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", dataFolder, "--listen", freeAddress(t), "octo-org/payments", "OctoCat/DotFiles")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stderr, `repositories="octo-org/payments, octocat/dotfiles"`)
			require.Equal(t, []github.Repository{payments, {ID: 402918377, Owner: "octocat", Name: "dotfiles"}}, repositoriesInStore(t, dataFolder))
		})

		t.Run("in the local mode, two names of one repository, such as its old and its new name, show it once", func(t *testing.T) {
			useServeEnv(t, nil)
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments-old", http.StatusOK, readBody(t, "repository.json"), nil)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			dataFolder := t.TempDir()

			code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", dataFolder, "--listen", freeAddress(t), "octo-org/payments-old", "octo-org/payments", "github.com/octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stderr, `repositories=octo-org/payments learns_of_changes=`)
			require.Equal(t, []github.Repository{payments}, repositoriesInStore(t, dataFolder))
		})

		for _, source := range []struct {
			name string
			args []string
			use  func(t *testing.T)
		}{
			{name: "-R", args: []string{"-R", "octo-org/payments"}, use: func(t *testing.T) { t.Chdir(t.TempDir()) }},
			{name: "GH_REPO", use: func(t *testing.T) { t.Setenv("GH_REPO", "octo-org/payments"); t.Chdir(t.TempDir()) }},
			{name: "the local clone", use: func(t *testing.T) { useLocalClone(t, "https://github.com/octo-org/payments.git") }},
		} {
			t.Run("in the local mode with no argument, the board shows the repository of "+source.name, func(t *testing.T) {
				useServeEnv(t, nil)
				usePaymentsOnGitHub(t)
				source.use(t)
				dataFolder := t.TempDir()

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, append([]string{"serve", "--data", dataFolder, "--listen", freeAddress(t)}, source.args...)...)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, `repositories=octo-org/payments learns_of_changes=`)
				require.Equal(t, []github.Repository{payments}, repositoriesInStore(t, dataFolder))
			})
		}

		for _, source := range []struct {
			name string
			args []string
			env  map[string]string
		}{
			{name: "-R", args: []string{"-R", "octo-org/ledger"}},
			{name: "GH_REPO", env: map[string]string{"GH_REPO": "octo-org/ledger"}},
		} {
			t.Run("in the local mode, the repositories of the arguments win over the repository of "+source.name, func(t *testing.T) {
				useServeEnv(t, nil)
				usePaymentsOnGitHub(t)
				for name, value := range source.env {
					t.Setenv(name, value)
				}
				dataFolder := t.TempDir()

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, append(append([]string{"serve", "--data", dataFolder, "--listen", freeAddress(t)}, source.args...), "octo-org/payments")...)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, `repositories=octo-org/payments learns_of_changes=`)
				require.Equal(t, []github.Repository{payments}, repositoriesInStore(t, dataFolder))
			})
		}

		for _, start := range []struct {
			name, repository, apiHost, path, hostAndToken string
		}{
			{name: "github.com", repository: "octo-org/payments", apiHost: "api.github.com", path: "/repos/octo-org/payments", hostAndToken: "api.github.com Bearer gho_github_token"},
			{name: "a GitHub Enterprise Server", repository: "ghe.example.com/octo-org/payments", apiHost: "ghe.example.com", path: "/api/v3/repos/octo-org/payments", hostAndToken: "ghe.example.com Bearer ghe_enterprise_token"},
		} {
			t.Run("in the local mode, each request of the start for a repository on "+start.name+" goes only to its host, with the token that gh holds for that host", func(t *testing.T) {
				useServeEnv(t, nil)
				gitHub := newFakeGitHub(t).answer(start.apiHost, start.path, http.StatusOK, readBody(t, "repository.json"), nil)
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), start.repository)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, []string{start.hostAndToken}, hostsAndTokens(gitHub.requests()))
			})

			t.Run("in the local mode, serve backfills a repository on "+start.name+", and each request of the backfill goes only to its host, with the token that gh holds for that host", func(t *testing.T) {
				useServeEnv(t, nil)
				gitHub := newFakeGitHub(t).
					answer(start.apiHost, start.path, http.StatusOK, readBody(t, "repository.json"), nil).
					answer(start.apiHost, start.path+"/commits?sha=trunk", http.StatusOK, `[{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry to the payment client"}}]`, nil).
					answer(start.apiHost, start.path+"/pulls", http.StatusOK, `[]`, nil).
					answerRuns(start.apiHost, start.path)
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token", "GH_ENTERPRISE_TOKEN": "ghe_enterprise_token"})

				code, stderr := serveUntilLogged(t, `msg="the backfill of a repository finished"`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), start.repository)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, `msg="the backfill of a repository finished" repository=octo-org/payments commits=1 runs=`)
				require.Contains(t, paths(gitHub.requests()), start.path+"/pulls")
				require.Equal(t, []string{start.hostAndToken}, hostsAndTokens(gitHub.requests()))
			})
		}

		for _, variable := range []struct {
			name, repository, apiHost, path string
			env                             map[string]string
		}{
			{name: "GH_TOKEN", repository: "octo-org/payments", apiHost: "api.github.com", path: "/repos/octo-org/payments", env: map[string]string{"GH_TOKEN": "gho_variable", "GITHUB_TOKEN": "gho_other"}},
			{name: "GITHUB_TOKEN", repository: "octo-org/payments", apiHost: "api.github.com", path: "/repos/octo-org/payments", env: map[string]string{"GITHUB_TOKEN": "gho_variable", "GH_ENTERPRISE_TOKEN": "ghe_other"}},
			{name: "GH_ENTERPRISE_TOKEN", repository: "ghe.example.com/octo-org/payments", apiHost: "ghe.example.com", path: "/api/v3/repos/octo-org/payments", env: map[string]string{"GH_ENTERPRISE_TOKEN": "gho_variable", "GITHUB_ENTERPRISE_TOKEN": "ghe_other", "GH_TOKEN": "gho_other"}},
			{name: "GITHUB_ENTERPRISE_TOKEN", repository: "ghe.example.com/octo-org/payments", apiHost: "ghe.example.com", path: "/api/v3/repos/octo-org/payments", env: map[string]string{"GITHUB_ENTERPRISE_TOKEN": "gho_variable", "GH_TOKEN": "gho_other"}},
		} {
			t.Run("in the local mode, the start and the board read "+variable.repository+" with the token of "+variable.name+", as go-gh does, and run no gh", func(t *testing.T) {
				useServeEnv(t, nil)
				gitHub := newFakeGitHub(t).answer(variable.apiHost, variable.path, http.StatusOK, readBody(t, "repository.json"), nil)
				useSession(t, variable.env)
				gh := useGH(t, "gho_of_gh")

				code, stderr := serveUntilLogged(t, `msg="the backfill of a repository stopped`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), variable.repository)

				require.Equal(t, 0, code, stderr)
				require.Equal(t, []string{variable.apiHost + " Bearer gho_variable"}, hostsAndTokens(gitHub.requests()))
				require.Empty(t, gh.runs())
			})
		}

		t.Run("in the local mode with no token in a variable, the start and the first read of the board each run gh at GH_PATH for the host, and the board reads with the token of the later run", func(t *testing.T) {
			useServeEnv(t, nil)
			gitHub := newFakeGitHub(t).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/commits?sha=trunk", http.StatusOK, `[]`, nil).
				answer("ghe.example.com", "/api/v3/repos/octo-org/payments/pulls", http.StatusOK, `[]`, nil)
			useSession(t, nil)
			gh := useGH(t, "gho_before_login", "gho_after_login")

			code, stderr := serveUntilLogged(t, `msg="the backfill of a repository finished"`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), "ghe.example.com/octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, []string{"ghe.example.com Bearer gho_before_login", "ghe.example.com Bearer gho_after_login"}, hostsAndTokens(gitHub.requests()))
			require.Equal(t, []string{"auth token --hostname ghe.example.com", "auth token --hostname ghe.example.com"}, gh.runs())
		})

		t.Run("in the local mode with no token in a variable and no GH_PATH, the start runs the gh of the PATH", func(t *testing.T) {
			useServeEnv(t, nil)
			gitHub := usePaymentsOnGitHub(t)
			useSession(t, nil)
			gh := useGH(t, "gho_of_the_path")
			t.Setenv("GH_PATH", "")
			t.Setenv("PATH", gh.folder+string(os.PathListSeparator)+os.Getenv("PATH"))

			code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), "octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Equal(t, "api.github.com Bearer gho_of_the_path", hostsAndTokens(gitHub.requests())[0])
		})

		t.Run("in the local mode, a gh that fails gives no token, also when it writes a line to its standard output, so the start stops with the message of a host for which gh holds no token, and writes nothing of gh to the standard error", func(t *testing.T) {
			useServeEnv(t, nil)
			gitHub := usePaymentsOnGitHub(t)
			useSession(t, nil)
			useFailingGH(t, "gho_from_a_failed_run", "no oauth token found for github.com")
			dataFolder := filepath.Join(t.TempDir(), "data")
			stderrOfProcess := captureStderrOfProcess(t)

			code, stdout, stderr := run(t, "serve", "--data", dataFolder, "--listen", heldAddress(t), "octo-org/payments")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "gh holds no token for github.com: run gh auth login --hostname github.com")
			require.NotContains(t, stderr, "no oauth token found")
			require.NotContains(t, stderrOfProcess(), "no oauth token found")
			require.Empty(t, gitHub.requests())
			require.NoDirExists(t, dataFolder)
		})

		for _, elsewhere := range []struct{ scheme, host string }{
			{scheme: "https", host: "codeload.github.com"},
			{scheme: "http", host: "downloads.example.invalid"},
		} {
			t.Run("in the local mode, a read of the start that GitHub sends on to "+elsewhere.scheme+"://"+elsewhere.host+" goes there through the connection of gh and carries no token there", func(t *testing.T) {
				useServeEnv(t, nil)
				gitHub := newFakeGitHub(t).
					answer("api.github.com", "/repos/octo-org/payments", http.StatusFound, "", http.Header{"Location": {elsewhere.scheme + "://" + elsewhere.host + "/octo-org/payments"}}).
					answer(elsewhere.host, "/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil)
				useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", t.TempDir(), "--listen", freeAddress(t), "octo-org/payments")

				require.Equal(t, 0, code, stderr)
				require.Equal(t, []string{"api.github.com Bearer gho_github_token", elsewhere.host + " "}, hostsAndTokens(gitHub.requests())[:2])
			})
		}

		t.Run("in the local mode, the token of gh appears in no line of the standard error, no page of the board and no file of the data folder after the backfill", func(t *testing.T) {
			useServeEnv(t, nil)
			newFakeGitHub(t).
				answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil).
				answer("api.github.com", "/repos/octo-org/payments/commits?sha=trunk", http.StatusOK, `[{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","commit":{"message":"Add a retry to the payment client"}}]`, nil).
				answer("api.github.com", "/repos/octo-org/payments/pulls", http.StatusOK, `[]`, nil).
				answerRuns("api.github.com", "/repos/octo-org/payments")
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			dataFolder := t.TempDir()
			listen := freeAddress(t)

			code, stderr, pages := serveAndReadPages(t, `msg="the backfill of a repository finished"`, listen, []string{"/", "/repositories/octo-org/payments"}, "serve", "--data", dataFolder, "--listen", listen, "octo-org/payments")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, pages, "Add a retry to the payment client")
			for _, shown := range []string{stderr, pages, filesIn(t, dataFolder)} {
				require.NotContains(t, shown, "gho_github_token")
			}
		})

		startRefusals := []struct {
			name    string
			args    []string
			use     func(t *testing.T) *fakeGitHub
			message string
		}{
			{
				name: "outside a local clone and with no name",
				use: func(t *testing.T) *fakeGitHub {
					t.Chdir(t.TempDir())
					return usePaymentsOnGitHub(t)
				},
				message: "run gh-pipeline serve in a local clone of a GitHub repository, or name the repositories of the board as [HOST/]OWNER/REPO",
			},
			{
				name:    "a name that is not in the form [HOST/]OWNER/REPO",
				args:    []string{"octo-org/payments", "payments"},
				use:     usePaymentsOnGitHub,
				message: `the repository "payments" is not in the form [HOST/]OWNER/REPO`,
			},
			{
				name: "names on two hosts",
				args: []string{"octo-org/payments", "octocat/dotfiles", "ghe.example.com/octo-labs/ledger"},
				use: func(t *testing.T) *fakeGitHub {
					gitHub := usePaymentsOnGitHub(t)
					t.Setenv("GH_ENTERPRISE_TOKEN", "ghe_enterprise_token")
					return gitHub
				},
				message: "octo-org/payments is on github.com and octo-labs/ledger is on ghe.example.com, and one board of the local mode shows the repositories of one host",
			},
			{
				name: "a host that is not a host name",
				args: []string{"ghe example.com/octo-org/payments"},
				use: func(t *testing.T) *fakeGitHub {
					gitHub := usePaymentsOnGitHub(t)
					t.Setenv("GH_ENTERPRISE_TOKEN", "ghe_enterprise_token")
					return gitHub
				},
				message: "make a client for the REST API of ghe example.com",
			},
			{
				name:    "a host for which gh holds no token",
				args:    []string{"ghe.example.com/octo-org/payments"},
				use:     usePaymentsOnGitHub,
				message: "the board cannot read the repository octo-org/payments on ghe.example.com: gh holds no token for ghe.example.com: run gh auth login --hostname ghe.example.com",
			},
			{
				name:    "a host for which gh holds no token, for more than one name,",
				args:    []string{"ghe.example.com/octo-org/payments", "ghe.example.com/octo-org/ledger"},
				use:     usePaymentsOnGitHub,
				message: "the board cannot read the repository octo-org/payments on ghe.example.com: gh holds no token for ghe.example.com: run gh auth login --hostname ghe.example.com",
			},
		}
		for _, refusal := range startRefusals {
			t.Run(refusal.name+" stops the start with a message that says why, reads nothing from GitHub, starts no board and exits with 1", func(t *testing.T) {
				useServeEnv(t, nil)
				gitHub := refusal.use(t)
				dataFolder := filepath.Join(t.TempDir(), "data")

				code, stdout, stderr := run(t, append([]string{"serve", "--data", dataFolder, "--listen", heldAddress(t)}, refusal.args...)...)

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
				require.Empty(t, gitHub.requests())
				require.NoDirExists(t, dataFolder)
			})
		}

		readRefusals := []struct {
			name    string
			status  int
			body    string
			header  http.Header
			message string
			login   bool
		}{
			{
				name:    "a repository that does not exist or that the token cannot read",
				status:  http.StatusNotFound,
				body:    `{"message":"Not Found","status":"404"}`,
				message: "the repository octo-org/ledger on github.com does not exist, or the token cannot read it: run gh auth login --hostname github.com",
				login:   true,
			},
			{
				name:    "a token that GitHub refuses",
				status:  http.StatusUnauthorized,
				body:    `{"message":"Bad credentials","status":"401"}`,
				message: "the board cannot read the repository octo-org/ledger on github.com: github.com refused the token: Bad credentials: run gh auth login --hostname github.com",
				login:   true,
			},
			{
				name:    "a token that the policy of the organization refuses, such as SAML single sign-on,",
				status:  http.StatusForbidden,
				body:    `{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization.","status":"403"}`,
				message: "the board cannot read the repository octo-org/ledger on github.com: github.com answered 403: Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization.: run gh auth login --hostname github.com with an account that can read it",
				login:   true,
			},
			{
				name:    "a rate limit",
				status:  http.StatusForbidden,
				body:    `{"message":"API rate limit exceeded for user ID 1234567.","status":"403"}`,
				header:  http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"}},
				message: "the board cannot read the repository octo-org/ledger on github.com: the token used up a rate limit of GitHub, which resets at",
			},
			{
				name:    "any other refusal",
				status:  http.StatusInternalServerError,
				body:    `{"message":"Server Error","status":"500"}`,
				message: "the board cannot read the repository octo-org/ledger on github.com: github.com answered 500: Server Error",
			},
		}
		for _, refusal := range readRefusals {
			t.Run("in the local mode, "+refusal.name+" stops the start with a message that names the repository and the cause, starts no board and exits with 1", func(t *testing.T) {
				useServeEnv(t, nil)
				usePaymentsOnGitHub(t).answer("api.github.com", "/repos/octo-org/ledger", refusal.status, refusal.body, refusal.header)
				dataFolder := filepath.Join(t.TempDir(), "data")

				code, stdout, stderr := run(t, "serve", "--data", dataFolder, "--listen", heldAddress(t), "octo-org/payments", "octo-org/ledger")

				require.Equal(t, 1, code)
				require.Empty(t, stdout)
				require.Contains(t, stderr, refusal.message)
				require.Equal(t, refusal.login, strings.Contains(stderr, "gh auth login"))
				require.NoDirExists(t, dataFolder)
			})
		}

		t.Run("in the local mode, a GitHub that the start cannot reach stops the start with a message that names the repository and the error of the connection, and exits with 1", func(t *testing.T) {
			useServeEnv(t, nil)
			useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
			dataFolder := filepath.Join(t.TempDir(), "data")

			code, stdout, stderr := run(t, "serve", "--data", dataFolder, "--listen", heldAddress(t), "octo-org/payments")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "the board cannot read the repository octo-org/payments on github.com: ")
			require.Contains(t, stderr, "api.github.com/repos/octo-org/payments")
			require.NotContains(t, stderr, "gh auth login")
			require.NoDirExists(t, dataFolder)
		})

		t.Run("a start with a public address and a repository name stops with a message that a board with a GitHub App shows the repositories of the installations of its App, reads nothing from GitHub and exits with 1", func(t *testing.T) {
			useServeEnv(t, nil)
			gitHub := usePaymentsOnGitHub(t)
			dataFolder := filepath.Join(t.TempDir(), "data")

			code, stdout, stderr := run(t, "serve", "--data", dataFolder, "--public-address", "https://board.example.com", "--listen", heldAddress(t), "octo-org/payments")

			require.Equal(t, 1, code)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "a board with a GitHub App shows the repositories of the installations of its App")
			require.Contains(t, stderr, "octo-org/payments")
			require.Empty(t, gitHub.requests())
			require.NoDirExists(t, dataFolder)
		})

		modes := []struct {
			name    string
			args    []string
			env     map[string]string
			learnBy string
		}{
			{name: "--poll starts the board in the poll mode", args: []string{"--poll"}, learnBy: `learns_of_changes="by polls of GitHub"`},
			{name: "GH_PIPELINE_POLL=true starts the board in the poll mode", env: map[string]string{"GH_PIPELINE_POLL": "true"}, learnBy: `learns_of_changes="by polls of GitHub"`},
			{name: "--poll wins over GH_PIPELINE_POLL=false, and starts the board in the poll mode", args: []string{"--poll"}, env: map[string]string{"GH_PIPELINE_POLL": "false"}, learnBy: `learns_of_changes="by polls of GitHub"`},
			{name: "--poll=false wins over GH_PIPELINE_POLL=true, and starts the board with webhooks", args: []string{"--poll=false"}, env: map[string]string{"GH_PIPELINE_POLL": "true"}, learnBy: `learns_of_changes="from webhooks"`},
			{name: "no flag and no variable start the board with webhooks", learnBy: `learns_of_changes="from webhooks"`},
			{name: "an empty GH_PIPELINE_POLL starts the board with webhooks", env: map[string]string{"GH_PIPELINE_POLL": ""}, learnBy: `learns_of_changes="from webhooks"`},
		}
		for _, mode := range modes {
			t.Run(mode.name+", which the log of the start names", func(t *testing.T) {
				useServeEnv(t, mode.env)
				listen := freeAddress(t)

				code, stderr := serveUntilLogged(t, `msg="the board listens"`, append([]string{"serve", "--data", t.TempDir(), "--public-address", "https://board.example.com", "--listen", listen}, mode.args...)...)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, mode.learnBy)
			})
		}

		t.Run("--poll starts the board with a credentials file that holds no webhook secret", func(t *testing.T) {
			useServeEnv(t, nil)
			dataFolder := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "app.json"), []byte(credentialsFileWithNoWebhookSecret), 0o600))

			code, stderr := serveUntilLogged(t, `msg="the board listens"`, "serve", "--data", dataFolder, "--public-address", "https://board.example.com", "--listen", freeAddress(t), "--poll")

			require.Equal(t, 0, code, stderr)
			require.Contains(t, stderr, `msg="the board uses the GitHub App of its credentials file"`)
		})

		daysToKeepRuns := []struct {
			name    string
			args    []string
			env     map[string]string
			deleted int
		}{
			{name: "--keep-runs-days 7", args: []string{"--keep-runs-days", "7"}, deleted: 2},
			{name: "--keep-runs-days 1", args: []string{"--keep-runs-days", "1"}, deleted: 2},
			{name: "GH_PIPELINE_KEEP_RUNS_DAYS=7", env: map[string]string{"GH_PIPELINE_KEEP_RUNS_DAYS": "7"}, deleted: 2},
			{name: "--keep-runs-days 7 over GH_PIPELINE_KEEP_RUNS_DAYS=120", args: []string{"--keep-runs-days", "7"}, env: map[string]string{"GH_PIPELINE_KEEP_RUNS_DAYS": "120"}, deleted: 2},
			{name: "no flag and no variable, which keep runs 90 days,", deleted: 1},
			{name: "an empty GH_PIPELINE_KEEP_RUNS_DAYS, which keeps runs 90 days,", env: map[string]string{"GH_PIPELINE_KEEP_RUNS_DAYS": ""}, deleted: 1},
		}
		for _, days := range daysToKeepRuns {
			t.Run(days.name+" gives the board the days to keep runs, and the board deletes the older runs at start", func(t *testing.T) {
				useServeEnv(t, days.env)
				dataFolder := t.TempDir()
				keepRunsCreatedDaysAgo(t, dataFolder, 89.5, 90.5)
				listen := freeAddress(t)

				code, stderr := serveUntilLogged(t, `msg="the server deleted old runs and deliveries"`, append([]string{"serve", "--data", dataFolder, "--public-address", "https://board.example.com", "--listen", listen}, days.args...)...)

				require.Equal(t, 0, code, stderr)
				require.Contains(t, stderr, fmt.Sprintf(`msg="the server deleted old runs and deliveries" runs=%d deliveries=0`, days.deleted))
			})
		}

		refusals := []struct {
			name   string
			refuse func(t *testing.T) (args []string, message string)
		}{
			{
				name: "no data folder",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--public-address", "https://board.example.com"}, "gh-pipeline serve needs a data folder: give --data or set GH_PIPELINE_DATA"
				},
			},
			{
				name: "an empty GH_PIPELINE_LISTEN",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("GH_PIPELINE_LISTEN", "")
					return []string{"--data", "data", "--public-address", "https://board.example.com"}, "gh-pipeline serve needs a listen address: give --listen or set GH_PIPELINE_LISTEN, or unset GH_PIPELINE_LISTEN for :8080"
				},
			},
			{
				name: "an empty GH_PIPELINE_LISTEN in the local mode",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("GH_PIPELINE_LISTEN", "")
					return nil, "gh-pipeline serve needs a listen address: give --listen or set GH_PIPELINE_LISTEN, or unset GH_PIPELINE_LISTEN for 127.0.0.1:8080"
				},
			},
			{
				name: "a listen address that another machine can reach, in the local mode,",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--listen", ":8080"}, `the board cannot listen on ":8080" in the local mode: the pages of the local mode need no sign-in, so only a loopback address, such as 127.0.0.1:8080, can answer them: give --listen with a loopback address, or give the board an address with --public-address`
				},
			},
			{
				name: "a data folder that holds the credentials file of a GitHub App, in the local mode,",
				refuse: func(t *testing.T) ([]string, string) {
					dataFolder := t.TempDir()
					require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "app.json"), []byte(credentialsFileWithNoWebhookSecret), 0o600))
					return []string{"--data", dataFolder}, "the data folder holds the credentials file " + filepath.Join(dataFolder, "app.json") + " of a GitHub App, and a board with a GitHub App needs its address: give --public-address or set GH_PIPELINE_PUBLIC_ADDRESS"
				},
			},
			{
				name: "an account with no cache folder, in the local mode with no data folder,",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("HOME", "")
					t.Setenv("XDG_CACHE_HOME", "")
					return nil, "gh-pipeline serve finds no cache folder of the account for the data of the board: give --data or set GH_PIPELINE_DATA"
				},
			},
			{
				name: "a number of days to keep runs of 0",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--data", "data", "--public-address", "https://board.example.com", "--keep-runs-days", "0"}, "the days to keep runs must be a whole number from 1 to 36500, not 0: give --keep-runs-days or set GH_PIPELINE_KEEP_RUNS_DAYS to a number in that range, or unset GH_PIPELINE_KEEP_RUNS_DAYS for 90"
				},
			},
			{
				name: "a number of days to keep runs above 36500, which the server cannot count back from now",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--data", "data", "--public-address", "https://board.example.com", "--keep-runs-days", "1000000"}, "the days to keep runs must be a whole number from 1 to 36500, not 1000000: give --keep-runs-days"
				},
			},
			{
				name: "a negative number of days to keep runs in GH_PIPELINE_KEEP_RUNS_DAYS",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("GH_PIPELINE_KEEP_RUNS_DAYS", "-1")
					return []string{"--data", "data", "--public-address", "https://board.example.com"}, "the days to keep runs must be a whole number from 1 to 36500, not -1: give --keep-runs-days"
				},
			},
			{
				name: "a number of days to keep runs that is not a whole number",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--data", "data", "--public-address", "https://board.example.com", "--keep-runs-days", "1.5"}, `invalid value "1.5" for flag -keep-runs-days`
				},
			},
			{
				name: "a GH_PIPELINE_KEEP_RUNS_DAYS that is not a number",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("GH_PIPELINE_KEEP_RUNS_DAYS", "ninety")
					return []string{"--data", "data", "--public-address", "https://board.example.com"}, `could not parse "ninety" as int value from environment variable "GH_PIPELINE_KEEP_RUNS_DAYS" for flag keep-runs-days`
				},
			},
			{
				name: "a GH_PIPELINE_POLL that is not a boolean",
				refuse: func(t *testing.T) ([]string, string) {
					t.Setenv("GH_PIPELINE_POLL", "yes")
					return []string{"--data", "data", "--public-address", "https://board.example.com"}, `could not parse "yes" as bool value from environment variable "GH_PIPELINE_POLL" for flag poll`
				},
			},
			{
				name: "a public address that is not https",
				refuse: func(*testing.T) ([]string, string) {
					return []string{"--data", "data", "--public-address", "http://board.example.com"}, `the public address "http://board.example.com" must be an https address with a host and no path, query or fragment`
				},
			},
			{
				name: "a data folder that the server cannot create",
				refuse: func(t *testing.T) ([]string, string) {
					notAFolder := filepath.Join(t.TempDir(), "file")
					require.NoError(t, os.WriteFile(notAFolder, nil, 0o600))
					return []string{"--data", filepath.Join(notAFolder, "data"), "--public-address", "https://board.example.com"}, "the server cannot create the data folder " + filepath.Join(notAFolder, "data")
				},
			},
			{
				name: "a credentials file that other users can open",
				refuse: func(t *testing.T) ([]string, string) {
					dataFolder := t.TempDir()
					require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "app.json"), []byte("{}"), 0o600))
					require.NoError(t, os.Chmod(filepath.Join(dataFolder, "app.json"), 0o644))
					return []string{"--data", dataFolder, "--public-address", "https://board.example.com"}, "the group or other users can open the credentials file " + filepath.Join(dataFolder, "app.json") + ": give it mode 0600"
				},
			},
			{
				name: "a credentials file that holds no webhook secret, in a start with webhooks,",
				refuse: func(t *testing.T) ([]string, string) {
					dataFolder := t.TempDir()
					require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "app.json"), []byte(credentialsFileWithNoWebhookSecret), 0o600))
					return []string{"--data", dataFolder, "--public-address", "https://board.example.com"}, "the credentials file " + filepath.Join(dataFolder, "app.json") + ` holds no webhook secret, and a board with webhooks needs a webhook secret to check a delivery: start the board in the poll mode with --poll or GH_PIPELINE_POLL=true, or give the App a webhook as "After a Restart" in docs/server.md tells`
				},
			},
			{
				name: "a store that the server cannot open",
				refuse: func(t *testing.T) ([]string, string) {
					dataFolder := t.TempDir()
					require.NoError(t, os.WriteFile(filepath.Join(dataFolder, "board.db"), []byte("the notes of an operator, which are not a database"), 0o600))
					return []string{"--data", dataFolder, "--public-address", "https://board.example.com"}, "the server cannot open the store " + filepath.Join(dataFolder, "board.db")
				},
			},
			{
				name: "a listen address in use",
				refuse: func(t *testing.T) ([]string, string) {
					inUse, err := net.Listen("tcp", "127.0.0.1:0")
					require.NoError(t, err)
					t.Cleanup(func() { _ = inUse.Close() })
					return []string{"--data", "data", "--public-address", "https://board.example.com", "--listen", inUse.Addr().String()}, "the server cannot listen on " + inUse.Addr().String()
				},
			},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" prints its message to the standard error and exits with 1", func(t *testing.T) {
				useServeEnv(t, nil)
				t.Chdir(t.TempDir())
				args, message := refusal.refuse(t)
				started, stop := context.WithTimeout(context.Background(), 5*time.Second)
				t.Cleanup(stop)
				var stderr bytes.Buffer

				code := cli.Run(started, append([]string{"gh-pipeline", "serve"}, args...), io.Discard, &stderr)

				require.Equal(t, 1, code)
				require.Contains(t, stderr.String(), message)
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

const (
	bold   = "\x1b[1m"
	red    = "\x1b[31m"
	yellow = "\x1b[33m"
	reset  = "\x1b[0m"
)

func run(t *testing.T, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(context.Background(), append([]string{"gh-pipeline"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func serveUntilAnswered(t *testing.T, listen string, args ...string) (int, string) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var stdout, stderr bytes.Buffer
	exited := make(chan int, 1)
	go func() {
		exited <- cli.Run(ctx, append([]string{"gh-pipeline"}, args...), &stdout, &stderr)
	}()

	noRedirects := &http.Client{
		Timeout:       time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	require.Eventually(t, func() bool {
		response, err := noRedirects.Get("http://" + listen + "/signin")
		if err != nil {
			return false
		}
		_ = response.Body.Close()
		return response.Header.Get("Location") == "https://board.example.com/setup"
	}, 5*time.Second, 20*time.Millisecond)

	stop()
	code := <-exited
	return code, stderr.String()
}

func serveUntilLogged(t *testing.T, line string, args ...string) (int, string) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	stderr := &lockedBuffer{}
	exited := make(chan int, 1)
	go func() {
		exited <- cli.Run(ctx, append([]string{"gh-pipeline"}, args...), io.Discard, stderr)
	}()

	assert.Eventually(t, func() bool { return strings.Contains(stderr.String(), line) }, 5*time.Second, 20*time.Millisecond)
	stop()
	code := <-exited
	return code, stderr.String()
}

func serveAndReadPages(t *testing.T, line, listen string, paths []string, args ...string) (code int, stderr, pages string) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	logged := &lockedBuffer{}
	exited := make(chan int, 1)
	go func() {
		exited <- cli.Run(ctx, append([]string{"gh-pipeline"}, args...), io.Discard, logged)
	}()

	require.Eventually(t, func() bool { return strings.Contains(logged.String(), line) }, 5*time.Second, 20*time.Millisecond)
	var read strings.Builder
	for _, path := range paths {
		response, err := http.Get("http://" + listen + path)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		_ = response.Body.Close()
		read.Write(body)
	}
	stop()
	return <-exited, logged.String(), read.String()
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

func keepRunsCreatedDaysAgo(t *testing.T, dataFolder string, daysAgo ...float64) {
	opened, err := store.Open(context.Background(), filepath.Join(dataFolder, "board.db"))
	require.NoError(t, err)
	defer func() { require.NoError(t, opened.Close()) }()
	payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}
	require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: "installed", Event: "installation", Payload: []byte(`{}`)}, time.Now()))
	require.NoError(t, opened.MarkWorkedWith(context.Background(), "installed", github.InstallationChange{InstallationID: payments.InstallationID, Account: payments.Owner, Added: []github.Repository{payments}}))
	var runs []pipeline.Run
	for n, days := range daysAgo {
		createdAt := time.Now().UTC().Add(-time.Duration(days * float64(24*time.Hour)))
		runs = append(runs, pipeline.Run{ID: int64(30433600 + n), WorkflowName: "CI", Event: "push", Actor: "mona", Status: "completed", Conclusion: "success", Attempt: 1, CreatedAt: createdAt, StartedAt: createdAt, EndedAt: createdAt.Add(time.Minute)})
	}
	require.NoError(t, opened.KeepCommit(context.Background(), payments.ID, pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}, runs, nil))
}

const credentialsFileWithNoWebhookSecret = `{"id":1042117,"slug":"gh-pipeline-board-example-com","name":"gh-pipeline board.example.com","owner":"octo-org","client_id":"Iv23liQx7pT2wZr9KmNa","client_secret":"5e1f0c7a9b3d2e4f6a8c0b1d3e5f7a9c2b4d6e8f","webhook_secret":"","private_key":"private key of the test App"}`

type interruptAtWrite struct {
	interrupt func()
	text      bytes.Buffer
}

func (w *interruptAtWrite) Write(p []byte) (int, error) {
	w.interrupt()
	return w.text.Write(p)
}

type lockedBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *lockedBuffer) Write(line []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(line)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

func useServeEnv(t *testing.T, env map[string]string) {
	for _, name := range []string{"GH_PIPELINE_DATA", "GH_PIPELINE_PUBLIC_ADDRESS", "GH_PIPELINE_LISTEN", "GH_PIPELINE_KEEP_RUNS_DAYS", "GH_PIPELINE_POLL"} {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
	account := t.TempDir()
	t.Setenv("HOME", account)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(account, "cache"))
	for name, value := range env {
		t.Setenv(name, value)
	}
}

func usePaymentsOnGitHub(t *testing.T) *fakeGitHub {
	gitHub := newFakeGitHub(t).answer("api.github.com", "/repos/octo-org/payments", http.StatusOK, readBody(t, "repository.json"), nil)
	useSession(t, map[string]string{"GH_TOKEN": "gho_github_token"})
	return gitHub
}

func repositoriesInStore(t *testing.T, dataFolder string) []github.Repository {
	opened, err := store.Open(context.Background(), filepath.Join(dataFolder, "board.db"))
	require.NoError(t, err)
	defer func() { require.NoError(t, opened.Close()) }()
	repositories, err := opened.Repositories(context.Background())
	require.NoError(t, err)
	return repositories
}

func defaultDataFolder(t *testing.T) string {
	cache, err := os.UserCacheDir()
	require.NoError(t, err)
	return filepath.Join(cache, "gh-pipeline")
}

func heldAddress(t *testing.T) string {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = held.Close() })
	return held.Addr().String()
}

func freeAddress(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func useSession(t *testing.T, env map[string]string) {
	for _, name := range []string{"GH_HOST", "GH_REPO", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_DEBUG", "GH_FORCE_TTY", "NO_COLOR", "CLICOLOR"} {
		t.Setenv(name, "")
	}
	t.Setenv("GH_PATH", filepath.Join(t.TempDir(), "no-gh"))
	for name, value := range env {
		t.Setenv(name, value)
	}
}

func captureStderrOfProcess(t *testing.T) func() string {
	read, write, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stderr
	os.Stderr = write
	captured := make(chan string, 1)
	go func() {
		content, _ := io.ReadAll(read)
		captured <- string(content)
	}()
	restore := sync.OnceValue(func() string {
		os.Stderr = original
		_ = write.Close()
		return <-captured
	})
	t.Cleanup(func() { restore() })
	return restore
}

type ghScript struct {
	t      *testing.T
	folder string
}

func useGH(t *testing.T, tokens ...string) *ghScript {
	var answers strings.Builder
	for n, token := range tokens {
		pattern := strconv.Itoa(n + 1)
		if n == len(tokens)-1 {
			pattern = "*"
		}
		fmt.Fprintf(&answers, "%s) echo %s ;;\n", pattern, token)
	}
	return writeGH(t, "case \"$runs\" in\n"+answers.String()+"esac\n")
}

func useFailingGH(t *testing.T, stdout, stderr string) *ghScript {
	return writeGH(t, fmt.Sprintf("echo %q\necho %q >&2\nexit 1\n", stdout, stderr))
}

func writeGH(t *testing.T, answer string) *ghScript {
	folder := t.TempDir()
	script := "#!/bin/sh\necho \"$*\" >> \"$(dirname \"$0\")/runs\"\nruns=$(wc -l < \"$(dirname \"$0\")/runs\" | tr -d ' ')\n" + answer
	require.NoError(t, os.WriteFile(filepath.Join(folder, "gh"), []byte(script), 0o700))
	t.Setenv("GH_PATH", filepath.Join(folder, "gh"))
	return &ghScript{t: t, folder: folder}
}

func (s *ghScript) runs() []string {
	content, err := os.ReadFile(filepath.Join(s.folder, "runs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(s.t, err)
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}

func useLocalClone(t *testing.T, remote string) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", remote}} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	t.Chdir(dir)
}

func commitHead(t *testing.T) string {
	out, err := exec.Command("git", "-c", "user.name=Ada Lovelace", "-c", "user.email=ada@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
		"commit", "--allow-empty", "--quiet", "--message", "Add a retry to the payment client").CombinedOutput()
	require.NoError(t, err, string(out))

	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(head))
}

func contentsBody(content string) string {
	return fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte(content)))
}

func readBody(t *testing.T, file string) string {
	body, err := os.ReadFile(filepath.Join(testdata, file))
	require.NoError(t, err)
	return string(body)
}

func firstLine(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	return line
}

func headSHAsOfRunsRequests(t *testing.T, requests []request, runsPath string) []string {
	var headSHAs []string
	for _, r := range requests {
		if r.path != runsPath {
			continue
		}
		query, err := url.ParseQuery(r.query)
		require.NoError(t, err)
		headSHAs = append(headSHAs, query.Get("head_sha"))
	}
	return headSHAs
}

func hasEveryValue(query, wanted url.Values) bool {
	for name := range wanted {
		if query.Get(name) != wanted.Get(name) {
			return false
		}
	}
	return true
}

func readsOf(requests []request, path string) int {
	var reads int
	for _, r := range requests {
		if r.path == path {
			reads++
		}
	}
	return reads
}

func paths(requests []request) []string {
	var read []string
	for _, r := range requests {
		read = append(read, r.path)
	}
	return read
}

func ifNoneMatchOf(requests []request, path string) []string {
	var sent []string
	for _, r := range requests {
		if r.path == path {
			sent = append(sent, r.ifNoneMatch)
		}
	}
	return sent
}

func hostsAndTokens(requests []request) []string {
	var pairs []string
	for _, r := range requests {
		pair := r.host + " " + r.authorization
		if !slices.Contains(pairs, pair) {
			pairs = append(pairs, pair)
		}
	}
	return pairs
}

type request struct {
	host          string
	path          string
	query         string
	authorization string
	ifNoneMatch   string
}

type answer struct {
	status int
	body   string
	header http.Header
}

type fakeGitHub struct {
	t          *testing.T
	mu         sync.Mutex
	answers    map[string]answer
	notChanged map[string]string
	asked      map[string]func()
	received   []request
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	listener, err := net.Listen("unix", gitHubSocket)
	require.NoError(t, err)

	gitHub := &fakeGitHub{t: t, answers: map[string]answer{}, notChanged: map[string]string{}, asked: map[string]func(){}}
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

func (f *fakeGitHub) answerNotChanged(host, path, etag string) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notChanged[host+path] = etag
	return f
}

func (f *fakeGitHub) whenAsked(host, path string, do func()) *fakeGitHub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked[host+path] = do
	return f
}

func (f *fakeGitHub) answerRuns(host, repositoryPath string) *fakeGitHub {
	f.answer(host, repositoryPath+"/actions/runs", http.StatusOK, readBody(f.t, "runs.json"), nil)

	jobsFiles, err := filepath.Glob(filepath.Join(testdata, "jobs", "*.json"))
	require.NoError(f.t, err)
	for _, file := range jobsFiles {
		runID := strings.TrimSuffix(filepath.Base(file), ".json")
		f.answer(host, repositoryPath+"/actions/runs/"+runID+"/jobs", http.StatusOK, readBody(f.t, filepath.Join("jobs", filepath.Base(file))), nil)
	}

	workflowFiles, err := filepath.Glob(filepath.Join(testdata, "workflows", "*.yml"))
	require.NoError(f.t, err)
	for _, file := range workflowFiles {
		content := base64.StdEncoding.EncodeToString([]byte(readBody(f.t, filepath.Join("workflows", filepath.Base(file)))))
		f.answer(host, repositoryPath+"/contents/.github/workflows/"+filepath.Base(file)+"?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", http.StatusOK, fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, content), nil)
	}
	return f
}

func (f *fakeGitHub) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

func (f *fakeGitHub) find(r *http.Request) (answer, bool) {
	for key, found := range f.answers {
		path, query, hasQuery := strings.Cut(key, "?")
		if !hasQuery || path != r.Host+r.URL.EscapedPath() {
			continue
		}
		wanted, err := url.ParseQuery(query)
		require.NoError(f.t, err)
		if hasEveryValue(r.URL.Query(), wanted) {
			return found, true
		}
	}

	found, ok := f.answers[r.Host+r.URL.EscapedPath()]
	return found, ok
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.received = append(f.received, request{host: r.Host, path: r.URL.EscapedPath(), query: r.URL.RawQuery, authorization: r.Header.Get("Authorization"), ifNoneMatch: r.Header.Get("If-None-Match")})
	found, ok := f.find(r)
	etag, registered := f.notChanged[r.Host+r.URL.EscapedPath()]
	asked := f.asked[r.Host+r.URL.EscapedPath()]
	f.mu.Unlock()

	if asked != nil {
		asked()
	}

	if registered && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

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
