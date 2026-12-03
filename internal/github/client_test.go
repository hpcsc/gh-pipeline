//go:build unit

package github_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestClient(t *testing.T) {
	retryCommit := pipeline.Commit{
		SHA:         "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
		Subject:     "Add a retry to the payment client",
		Author:      "Ada Lovelace",
		CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC),
		Parents:     []string{"1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"},
	}
	sydney := time.FixedZone("AEDT", 11*60*60)

	t.Run("commit", func(t *testing.T) {
		t.Run("a branch, a full sha, a short sha and a tag each give the commit that api.github.com resolves them to, with the first line of its message as the subject, the name of its author, the time of its committer and its parents", func(t *testing.T) {
			for _, ref := range []string{"main", "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "3f2a1c9", "v1.4.0"} {
				t.Run(ref, func(t *testing.T) {
					gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/"+ref+"?per_page=1", http.StatusOK, "commit.json", nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
					require.NoError(t, err)

					commit, err := client.Commit(context.Background(), ref)

					require.NoError(t, err)
					require.Equal(t, retryCommit, commit)
					require.Equal(t, []string{"https://api.github.com/repos/hpcsc/gh-pipeline/commits/" + ref + "?per_page=1"}, gitHub.requests)
				})
			}
		})

		t.Run("the first commit of a repository, which has no parent, has no parents", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", map[string]any{
				"sha": "0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6",
				"commit": map[string]any{
					"message":   "Start the repository",
					"author":    map[string]any{"name": "Ada Lovelace", "date": "2026-11-19T08:00:00Z"},
					"committer": map[string]any{"name": "Ada Lovelace", "date": "2026-11-19T08:00:00Z"},
				},
				"parents": []any{},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.NoError(t, err)
			require.Equal(t, pipeline.Commit{
				SHA:         "0f1e2d3c4b5a69788796a5b4c3d2e1f0a9b8c7d6",
				Subject:     "Start the repository",
				Author:      "Ada Lovelace",
				CommittedAt: time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC),
			}, commit)
		})

		t.Run("a ref with a slash or a character that a URL reserves stays one part of the path", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/feature%2Fretry%232?per_page=1", http.StatusOK, "commit.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "feature/retry#2")

			require.NoError(t, err)
			require.Equal(t, retryCommit, commit)
		})

		t.Run("for any other host the client calls the REST API of a GitHub Enterprise Server on that host", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusOK, "commit.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.Commit(context.Background(), "main")

			require.NoError(t, err)
			require.Equal(t, []string{"https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/commits/main?per_page=1"}, gitHub.requests)
		})

		t.Run("a repository that does not exist or that the token cannot read gives an error that names the repository and both causes", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Equal(t, pipeline.Commit{}, commit)
			require.NotErrorIs(t, err, github.ErrUnknownRef)
			require.ErrorContains(t, err, "hpcsc/gh-pipeline on ghe.example.com does not exist")
			require.ErrorContains(t, err, "the token cannot read it")
		})

		t.Run("a ref that GitHub cannot resolve gives an error that names the ref and the repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/nosuch?per_page=1", http.StatusUnprocessableEntity, "unknown_ref.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "nosuch")

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorIs(t, err, github.ErrUnknownRef)
			require.ErrorContains(t, err, `"nosuch" names no commit`)
			require.ErrorContains(t, err, "hpcsc/gh-pipeline")
		})

		t.Run("a refusal for the primary rate limit tells when the limit resets, in the local time zone", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("a refusal for the secondary rate limit tells the time after the wait that GitHub asks for", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusForbidden, "secondary_rate_limit.json", http.Header{
				"Retry-After": {"3600"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			before := time.Now()
			commit, err := client.Commit(context.Background(), "main")
			after := time.Now()

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "rate limit")
			requireOneOf(t, err.Error(), before.Add(time.Hour).In(sydney).Format("15:04:05 MST"), after.Add(time.Hour).In(sydney).Format("15:04:05 MST"))
		})

		t.Run("a refusal for the secondary rate limit with no wait from GitHub tells the time one minute later", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusForbidden, "secondary_rate_limit.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			before := time.Now()
			commit, err := client.Commit(context.Background(), "main")
			after := time.Now()

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "rate limit")
			requireOneOf(t, err.Error(), before.Add(time.Minute).In(sydney).Format("15:04:05 MST"), after.Add(time.Minute).In(sydney).Format("15:04:05 MST"))
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "500: Server Error")
		})

		t.Run("a refusal with an empty answer gives the status code and its text", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/main?per_page=1", http.StatusBadGateway, "", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "github.com answered 502: Bad Gateway")
		})

		t.Run("a request that does not reach GitHub gives the error of the connection", func(t *testing.T) {
			unreachable := &http.Client{Transport: failedConnection{}}
			client, err := github.NewClient(unreachable, "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			commit, err := client.Commit(context.Background(), "main")

			require.Equal(t, pipeline.Commit{}, commit)
			require.ErrorContains(t, err, "connection refused")
		})
	})

	t.Run("default branch", func(t *testing.T) {
		t.Run("is the branch that GitHub names as the default branch of the repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusOK, "repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branch, err := client.DefaultBranch(context.Background())

			require.NoError(t, err)
			require.Equal(t, "trunk", branch)
		})

		t.Run("a repository that does not exist or that the token cannot read gives an error that names the repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branch, err := client.DefaultBranch(context.Background())

			require.Empty(t, branch)
			require.ErrorContains(t, err, "octo-org/payments on github.com does not exist")
		})
	})

	t.Run("repository", func(t *testing.T) {
		t.Run("gives the ID, the owner and the name that GitHub gives the repository, and no installation", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusOK, "repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, github.Repository{ID: 123456789, Owner: "octo-org", Name: "payments"}, repository)
		})

		t.Run("a name in another case gives the owner and the name in the case that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/Octo-Org/PAYMENTS", http.StatusOK, "repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "Octo-Org", "PAYMENTS")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, github.Repository{ID: 123456789, Owner: "octo-org", Name: "payments"}, repository)
		})

		t.Run("a repository that GitHub renamed or moved gives its new owner and name, from the address that GitHub sends the old name to", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer("https://api.github.com/repos/octo-org/payments", http.StatusMovedPermanently, "", http.Header{"Location": {"https://api.github.com/repositories/123456789"}}).
				answerJSON("https://api.github.com/repositories/123456789", map[string]any{
					"id":        123456789,
					"name":      "billing",
					"full_name": "octo-finance/billing",
					"owner":     map[string]any{"login": "octo-finance"},
				}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, github.Repository{ID: 123456789, Owner: "octo-finance", Name: "billing"}, repository)
		})

		t.Run("a repository on a GitHub Enterprise Server is read from the API of that host", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/octo-org/payments", http.StatusOK, "repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.NoError(t, err)
			require.Equal(t, github.Repository{ID: 123456789, Owner: "octo-org", Name: "payments"}, repository)
			require.Equal(t, []string{"https://ghe.example.com/api/v3/repos/octo-org/payments"}, gitHub.requests)
		})

		t.Run("a repository that does not exist or that the token cannot read gives ErrNotFound, with an error that names the repository, the host and both causes", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/octo-org/payments", http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.Equal(t, github.Repository{}, repository)
			require.ErrorIs(t, err, github.ErrNotFound)
			require.ErrorContains(t, err, "octo-org/payments on ghe.example.com does not exist")
			require.ErrorContains(t, err, "the token cannot read it")
		})

		t.Run("a refusal for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.Equal(t, github.Repository{}, repository)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
			require.NotErrorIs(t, err, github.ErrForbidden)
		})

		t.Run("a 403 that is not a rate limit, such as a token that SAML single sign-on of the organization refuses, gives ErrForbidden, with an error that names the host and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers["https://api.github.com/repos/octo-org/payments"] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization.","documentation_url":"https://docs.github.com/articles/authenticating-to-a-github-organization-with-saml-single-sign-on/"}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.Equal(t, github.Repository{}, repository)
			require.ErrorIs(t, err, github.ErrForbidden)
			require.NotErrorIs(t, err, github.ErrTokenRefused)
			require.EqualError(t, err, "github.com answered 403: Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization.")
		})

		t.Run("a token that GitHub refuses gives ErrTokenRefused, with an error that names the host and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/octo-org/payments", http.StatusUnauthorized, "bad_credentials.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.Equal(t, github.Repository{}, repository)
			require.ErrorIs(t, err, github.ErrTokenRefused)
			require.NotErrorIs(t, err, github.ErrNotFound)
			require.EqualError(t, err, "ghe.example.com refused the token: Bad credentials")
		})

		t.Run("any other refusal gives the status code and the message of GitHub, and no ErrTokenRefused or ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			repository, err := client.Repository(context.Background())

			require.Equal(t, github.Repository{}, repository)
			require.NotErrorIs(t, err, github.ErrTokenRefused)
			require.NotErrorIs(t, err, github.ErrForbidden)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("commits", func(t *testing.T) {
		commitsURL := "https://api.github.com/repos/octo-org/payments/commits"
		mergeCommit := pipeline.Commit{
			SHA:         "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
			Subject:     "Merge pull request #54 from octo-org/retry",
			Author:      "Grace Hopper",
			CommittedAt: time.Date(2026, 11, 20, 9, 20, 0, 0, time.UTC),
			Parents:     []string{"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d", "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"},
		}
		logRetry := pipeline.Commit{
			SHA:         "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d",
			Subject:     "Log the retry of the payment client",
			Author:      "Ada Lovelace",
			CommittedAt: time.Date(2026, 11, 20, 9, 16, 40, 0, time.UTC),
			Parents:     []string{"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"},
		}

		t.Run("gives the commits of the branch newest first, each with the first line of its message as its subject, the name of its author, the time of its committer and its parents in the order of the commit, and reads no page after the number asked for", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(commitsURL+"?per_page=3&sha=trunk", http.StatusOK, "commits_of_trunk.json", http.Header{
				"Link": {`<https://api.github.com/repositories/2020202/commits?sha=trunk&page=2&per_page=3>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 3)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeCommit, logRetry, retryCommit}, commits)
			require.Equal(t, []string{commitsURL + "?per_page=3&sha=trunk"}, gitHub.requests)
		})

		t.Run("a branch with fewer commits than the number asked for gives all of them", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(commitsURL+"?per_page=50&sha=trunk", http.StatusOK, "commits_of_trunk.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 50)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{mergeCommit, logRetry, retryCommit}, commits)
		})

		t.Run("a number above the 100 commits of one page reads the next pages until it has that number", func(t *testing.T) {
			listed := func(first, last int) []map[string]any {
				var commits []map[string]any
				for n := first; n <= last; n++ {
					commits = append(commits, map[string]any{"sha": fmt.Sprintf("%040d", n), "commit": map[string]any{"message": fmt.Sprintf("Commit %d\n\nBody %d", n, n)}})
				}
				return commits
			}
			gitHub := newFakeGitHub(t).
				answerJSON(commitsURL+"?per_page=100&sha=trunk", listed(1, 100), http.Header{
					"Link": {`<https://api.github.com/repositories/2020202/commits?sha=trunk&page=2&per_page=100>; rel="next"`},
				}).
				answerJSON(commitsURL+"?page=2&per_page=100&sha=trunk", listed(101, 200), http.Header{
					"Link": {`<https://api.github.com/repositories/2020202/commits?sha=trunk&page=3&per_page=100>; rel="next"`},
				})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 150)

			require.NoError(t, err)
			var expected []pipeline.Commit
			for n := 1; n <= 150; n++ {
				expected = append(expected, pipeline.Commit{SHA: fmt.Sprintf("%040d", n), Subject: fmt.Sprintf("Commit %d", n)})
			}
			require.Equal(t, expected, commits)
			require.Equal(t, []string{commitsURL + "?per_page=100&sha=trunk", commitsURL + "?page=2&per_page=100&sha=trunk"}, gitHub.requests)
		})

		t.Run("an empty repository, which GitHub answers with 409, gives no commits and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(commitsURL+"?per_page=50&sha=trunk", http.StatusConflict, "empty_repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 50)

			require.NoError(t, err)
			require.Empty(t, commits)
			require.Equal(t, []string{commitsURL + "?per_page=50&sha=trunk"}, gitHub.requests)
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(commitsURL+"?per_page=50&sha=trunk", http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 50)

			require.Empty(t, commits)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(commitsURL+"?per_page=50&sha=trunk", http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 50)

			require.Empty(t, commits)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})

		t.Run("a refusal on a later page gives its error and no commits", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(commitsURL+"?per_page=50&sha=trunk", http.StatusOK, "commits_of_trunk.json", http.Header{
					"Link": {`<https://api.github.com/repositories/2020202/commits?sha=trunk&page=2&per_page=50>; rel="next"`},
				}).
				answer(commitsURL+"?page=2&per_page=50&sha=trunk", http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.Commits(context.Background(), "trunk", 50)

			require.Empty(t, commits)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("runs", func(t *testing.T) {
		runsURL := "https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs?head_sha=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"

		t.Run("gives every run whose head sha is the commit, over every page of the answer, with the path of its workflow file, its run name, the head branch that GitHub gives it for every event, which is the tag for a run of a tag push, and the login of the person who started the run, not of the person who started its last attempt, and reads no workflow file", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(runsURL+"&per_page=100", http.StatusOK, "runs_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs?head_sha=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b&page=2&per_page=100>; rel="next", <https://api.github.com/repositories/1010101/actions/runs?head_sha=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b&page=2&per_page=100>; rel="last"`},
				}).
				answer(runsURL+"&page=2&per_page=100", http.StatusOK, "runs_page_2.json", nil).
				answer(jobsURL(30433650), http.StatusOK, "no_jobs.json", nil).
				answer(jobsURL(30433642), http.StatusOK, "no_jobs.json", nil).
				answer(jobsURL(30433677), http.StatusOK, "no_jobs.json", nil).
				answer(jobsURL(30433661), http.StatusOK, "no_jobs.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, err := client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Time{})

			require.NoError(t, err)
			require.Equal(t, []pipeline.Run{
				{
					ID:           30433650,
					WorkflowName: "Deploy",
					RunName:      "Deploy after run 30433642",
					WorkflowPath: ".github/workflows/deploy.yml",
					Event:        "workflow_run",
					HeadBranch:   "main",
					Actor:        "octocat",
					Status:       "in_progress",
					Attempt:      2,
					URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
					CreatedAt:    time.Date(2026, 11, 20, 9, 20, 15, 0, time.UTC),
					StartedAt:    time.Date(2026, 11, 20, 9, 31, 2, 0, time.UTC),
				},
				{
					ID:           30433642,
					WorkflowName: "CI",
					RunName:      "Add a retry to the payment client",
					WorkflowPath: ".github/workflows/ci.yml",
					Event:        "push",
					HeadBranch:   "main",
					Actor:        "mona",
					Status:       "completed",
					Conclusion:   "success",
					Attempt:      1,
					URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
					CreatedAt:    time.Date(2026, 11, 20, 9, 14, 10, 0, time.UTC),
					StartedAt:    time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC),
					EndedAt:      time.Date(2026, 11, 20, 9, 20, 12, 0, time.UTC),
				},
				{
					ID:           30433677,
					WorkflowName: "Notify",
					RunName:      "Notify",
					WorkflowPath: ".github/workflows/notify.yml",
					Event:        "workflow_run",
					HeadBranch:   "main",
					Actor:        "octocat",
					Status:       "queued",
					Attempt:      1,
					URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677",
					CreatedAt:    time.Date(2026, 11, 20, 9, 31, 45, 0, time.UTC),
					StartedAt:    time.Date(2026, 11, 20, 9, 31, 45, 0, time.UTC),
				},
				{
					ID:           30433661,
					WorkflowName: "Release",
					RunName:      "Release",
					WorkflowPath: ".github/workflows/release.yml",
					Event:        "push",
					HeadBranch:   "v1.4.0",
					Actor:        "mona",
					Status:       "completed",
					Conclusion:   "success",
					Attempt:      1,
					URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433661",
					CreatedAt:    time.Date(2026, 11, 20, 9, 22, 30, 0, time.UTC),
					StartedAt:    time.Date(2026, 11, 20, 9, 22, 33, 0, time.UTC),
					EndedAt:      time.Date(2026, 11, 20, 9, 25, 41, 0, time.UTC),
				},
			}, runs)
			require.ElementsMatch(t, []string{runsURL + "&per_page=100", runsURL + "&page=2&per_page=100", jobsURL(30433650), jobsURL(30433642), jobsURL(30433677), jobsURL(30433661)}, gitHub.requests)
		})

		t.Run("gives no run that GitHub created before the time given, and does not read its jobs, and a run created at that time stays", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(runsURL+"&per_page=100", http.StatusOK, "runs_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs?head_sha=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b&page=2&per_page=100>; rel="next"`},
				}).
				answer(runsURL+"&page=2&per_page=100", http.StatusOK, "runs_page_2.json", nil).
				answer(jobsURL(30433677), http.StatusOK, "no_jobs.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, err := client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Date(2026, 11, 20, 9, 31, 45, 0, time.UTC))

			require.NoError(t, err)
			require.Equal(t, []string{"Notify"}, workflowNamesOfRuns(runs))
			require.ElementsMatch(t, []string{runsURL + "&per_page=100", runsURL + "&page=2&per_page=100", jobsURL(30433677)}, gitHub.requests)
		})

		t.Run("gives each run the jobs of its last attempt, each with the ID and the creation time that GitHub gives it, over every page of the answer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(runsURL+"&per_page=100", http.StatusOK, "runs_page_1.json", nil).
				answer(jobsURL(30433650), http.StatusOK, "jobs_30433650_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next", <https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="last"`},
				}).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100", http.StatusOK, "jobs_30433650_page_2.json", nil).
				answer(jobsURL(30433642), http.StatusOK, "jobs_30433642.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, err := client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Time{})

			require.NoError(t, err)
			require.Equal(t, map[string][]pipeline.Job{
				"Deploy": {
					{
						ID:         86201101,
						Name:       "gate",
						Status:     "completed",
						Conclusion: "success",
						CreatedAt:  time.Date(2026, 11, 20, 9, 31, 3, 0, time.UTC),
						StartedAt:  time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC),
						EndedAt:    time.Date(2026, 11, 20, 9, 31, 10, 0, time.UTC),
					},
					{
						ID:        86201102,
						Name:      "staging",
						Status:    "in_progress",
						CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC),
						StartedAt: time.Date(2026, 11, 20, 9, 31, 14, 0, time.UTC),
					},
					{
						ID:        86201103,
						Name:      "production",
						Status:    "queued",
						CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC),
						StartedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC),
					},
				},
				"CI": {
					{
						ID:         86200950,
						Name:       "build",
						Status:     "completed",
						Conclusion: "success",
						CreatedAt:  time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC),
						StartedAt:  time.Date(2026, 11, 20, 9, 14, 15, 0, time.UTC),
						EndedAt:    time.Date(2026, 11, 20, 9, 17, 4, 0, time.UTC),
					},
				},
			}, jobsOfRuns(runs))
		})

		t.Run("reads the jobs of 8 runs at the same time, and of no more", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			var listed []map[string]any
			for id := 1; id <= 10; id++ {
				listed = append(listed, map[string]any{"id": id, "name": fmt.Sprintf("Workflow %d", id), "created_at": "2026-11-20T09:14:10Z"})
				gitHub.answer(jobsURL(id), http.StatusOK, "no_jobs.json", nil)
			}
			gitHub.answerJSON(runsURL+"&per_page=100", map[string]any{"total_count": 10, "workflow_runs": listed}, nil)
			jobsCalls := newCallsAtOnce(gitHub, "/jobs", 10, 200*time.Millisecond)
			client, err := github.NewClient(&http.Client{Transport: jobsCalls}, "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Time{})

			require.NoError(t, err)
			require.Equal(t, 8, jobsCalls.mostAtOnce())
		})

		t.Run("a refusal for the rate limit while the client reads the jobs tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).
				answer(runsURL+"&per_page=100", http.StatusOK, "runs_page_1.json", nil).
				answer(jobsURL(30433650), http.StatusForbidden, "rate_limit.json", http.Header{
					"X-Ratelimit-Limit":     {"5000"},
					"X-Ratelimit-Remaining": {"0"},
					"X-Ratelimit-Reset":     {"1795588200"},
				}).
				answer(jobsURL(30433642), http.StatusOK, "no_jobs.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, err := client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Time{})

			require.Empty(t, runs)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(runsURL+"&per_page=100", http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, err := client.Runs(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", time.Time{})

			require.Empty(t, runs)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})
	})

	t.Run("branches of runs since", func(t *testing.T) {
		since := time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC)
		runsURL := "https://api.github.com/repos/octo-org/payments/actions/runs?created=%3E%3D2026-10-29T09%3A00%3A00Z"
		pushesURL := runsURL + "&event=push&per_page=100"
		manualRunsURL := runsURL + "&event=workflow_dispatch&per_page=100"
		noRuns := map[string]any{"total_count": 0, "workflow_runs": []any{}}
		pageOfPushes := func(page int, branch string, createdAt time.Time) map[string]any {
			runs := make([]map[string]any, 100)
			for i := range runs {
				runs[i] = map[string]any{"id": 30700000 + page*100 + i, "event": "push", "head_branch": branch, "created_at": createdAt.Format(time.RFC3339)}
			}
			return map[string]any{"total_count": 4210, "workflow_runs": runs}
		}
		nextPage := func(page int) http.Header {
			return http.Header{"Link": {fmt.Sprintf(`<https://api.github.com/repositories/2020202/actions/runs?created=%%3E%%3D2026-10-29T09%%3A00%%3A00Z&event=push&page=%d&per_page=100>; rel="next"`, page)}}
		}

		t.Run("gives each branch that a run of a push or a manual run names once, with the newest time that GitHub created a run of it, newest first, and two of the same time in the order of their names", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(pushesURL, http.StatusOK, "runs_of_pushes_on_more_than_one_branch.json", nil).
				answer(manualRunsURL, http.StatusOK, "runs_of_manual_runs_on_more_than_one_branch.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)},
				{Name: "main", NewestRunAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)},
				{Name: "v1.4.0", NewestRunAt: time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)},
				{Name: "hotfix-a", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
				{Name: "hotfix-b", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
				{Name: "hotfix-c", NewestRunAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
			}, branches)
			require.Empty(t, eventsAtBound)
			require.Equal(t, []string{pushesURL, manualRunsURL}, gitHub.requests)
		})

		t.Run("a run of a pull request, of a schedule or of any other event, and a run with no head branch, name no branch", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(pushesURL, map[string]any{"total_count": 3, "workflow_runs": []map[string]any{
					{"id": 30600021, "event": "push", "head_branch": nil, "created_at": "2026-11-28T08:00:00Z"},
					{"id": 30600022, "event": "pull_request", "head_branch": "retry-refunds", "created_at": "2026-11-27T11:00:00Z"},
					{"id": 30600023, "event": "push", "head_branch": "main", "created_at": "2026-11-27T10:00:00Z"},
				}}, nil).
				answerJSON(manualRunsURL, map[string]any{"total_count": 2, "workflow_runs": []map[string]any{
					{"id": 30600024, "event": "schedule", "head_branch": "main", "created_at": "2026-11-28T06:00:00Z"},
					{"id": 30600025, "event": "merge_group", "head_branch": "gh-readonly-queue/main/pr-12", "created_at": "2026-11-28T05:00:00Z"},
				}}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, _, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{{Name: "main", NewestRunAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)}}, branches)
		})

		t.Run("reads at most the 10 pages of 1,000 runs that GitHub gives for a filtered list of each event, and names each event whose list gave that many", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(pushesURL, pageOfPushes(1, "main", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)), nextPage(2))
			for page := 2; page <= 9; page++ {
				gitHub.answerJSON(fmt.Sprintf("%s&event=push&page=%d&per_page=100", runsURL, page), pageOfPushes(page, "main", time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)), nextPage(page+1))
			}
			gitHub.
				answerJSON(runsURL+"&event=push&page=10&per_page=100", pageOfPushes(10, "release/1.2", time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)), nextPage(11)).
				answerJSON(manualRunsURL, noRuns, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{
				{Name: "main", NewestRunAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)},
				{Name: "release/1.2", NewestRunAt: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)},
			}, branches)
			require.Equal(t, []string{"push"}, eventsAtBound)
			pagesOfPushes := []string{pushesURL}
			for page := 2; page <= 10; page++ {
				pagesOfPushes = append(pagesOfPushes, fmt.Sprintf("%s&event=push&page=%d&per_page=100", runsURL, page))
			}
			require.Equal(t, append(pagesOfPushes, manualRunsURL), gitHub.requests)
		})

		t.Run("a list that gives 1,000 runs with no next page after its tenth page is at the bound too", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(pushesURL, pageOfPushes(1, "main", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)), nextPage(2))
			for page := 2; page <= 9; page++ {
				gitHub.answerJSON(fmt.Sprintf("%s&event=push&page=%d&per_page=100", runsURL, page), pageOfPushes(page, "main", time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)), nextPage(page+1))
			}
			gitHub.
				answerJSON(runsURL+"&event=push&page=10&per_page=100", pageOfPushes(10, "main", time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)), nil).
				answerJSON(manualRunsURL, noRuns, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Branch{{Name: "main", NewestRunAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)}}, branches)
			require.Equal(t, []string{"push"}, eventsAtBound)
		})

		t.Run("a list that ends on its tenth page with fewer than 1,000 runs gave every run of its event, and is not at the bound", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(pushesURL, pageOfPushes(1, "main", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)), nextPage(2))
			for page := 2; page <= 9; page++ {
				gitHub.answerJSON(fmt.Sprintf("%s&event=push&page=%d&per_page=100", runsURL, page), pageOfPushes(page, "main", time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)), nextPage(page+1))
			}
			gitHub.
				answerJSON(runsURL+"&event=push&page=10&per_page=100", map[string]any{"total_count": 999, "workflow_runs": []map[string]any{
					{"id": 30700999, "event": "push", "head_branch": "main", "created_at": "2026-11-01T10:00:00Z"},
				}}, nil).
				answerJSON(manualRunsURL, noRuns, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			_, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Empty(t, eventsAtBound)
		})

		t.Run("when the pushes and the manual runs both give 1,000 runs, each event is named, the pushes first", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(pushesURL, pageOfPushes(1, "main", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)), nextPage(2))
			for page := 2; page <= 10; page++ {
				gitHub.answerJSON(fmt.Sprintf("%s&event=push&page=%d&per_page=100", runsURL, page), pageOfPushes(page, "main", time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)), nextPage(page+1))
			}
			for page := 1; page <= 10; page++ {
				address := fmt.Sprintf("%s&event=workflow_dispatch&page=%d&per_page=100", runsURL, page)
				if page == 1 {
					address = manualRunsURL
				}
				runs := make([]map[string]any, 100)
				for i := range runs {
					runs[i] = map[string]any{"id": 30800000 + page*100 + i, "event": "workflow_dispatch", "head_branch": "release/1.2", "created_at": "2026-11-26T08:00:00Z"}
				}
				gitHub.answerJSON(address, map[string]any{"total_count": 1700, "workflow_runs": runs}, http.Header{"Link": {fmt.Sprintf(`<https://api.github.com/repositories/2020202/actions/runs?event=workflow_dispatch&page=%d&per_page=100>; rel="next"`, page+1)}})
			}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			_, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

			require.NoError(t, err)
			require.Equal(t, []string{"push", "workflow_dispatch"}, eventsAtBound)
		})

		t.Run("an answer of 404 to either list gives no branch and no error", func(t *testing.T) {
			for name, answers := range map[string]map[string]string{
				"the pushes":      {pushesURL: "not_found.json"},
				"the manual runs": {pushesURL: "runs_of_pushes_on_more_than_one_branch.json", manualRunsURL: "not_found.json"},
			} {
				t.Run(name, func(t *testing.T) {
					gitHub := newFakeGitHub(t)
					for address, file := range answers {
						status := http.StatusOK
						if file == "not_found.json" {
							status = http.StatusNotFound
						}
						gitHub.answer(address, status, file, nil)
					}
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					branches, eventsAtBound, err := client.BranchesOfRunsSince(context.Background(), since)

					require.NoError(t, err)
					require.Empty(t, branches)
					require.Empty(t, eventsAtBound)
				})
			}
		})

		t.Run("a token that GitHub refuses gives ErrTokenRefused", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pushesURL, http.StatusUnauthorized, "bad_credentials.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, _, err := client.BranchesOfRunsSince(context.Background(), since)

			require.Empty(t, branches)
			require.ErrorIs(t, err, github.ErrTokenRefused)
		})

		t.Run("a 403 that is not a rate limit, such as a token with no permission to read the runs, gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[pushesURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by personal access token"}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, _, err := client.BranchesOfRunsSince(context.Background(), since)

			require.Empty(t, branches)
			require.ErrorIs(t, err, github.ErrForbidden)
			require.ErrorContains(t, err, "Resource not accessible by personal access token")
		})

		t.Run("a refusal for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pushesURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branches, _, err := client.BranchesOfRunsSince(context.Background(), since)

			require.Empty(t, branches)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
		})

		t.Run("any other refusal of either list, also of a later page, gives the status code and the message of GitHub, and no branch", func(t *testing.T) {
			for name, refusedURL := range map[string]string{
				"the first page of the pushes": pushesURL,
				"a later page of the pushes":   runsURL + "&event=push&page=2&per_page=100",
				"the manual runs":              manualRunsURL,
			} {
				t.Run(name, func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answerJSON(pushesURL, pageOfPushes(1, "main", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)), nextPage(2)).
						answerJSON(runsURL+"&event=push&page=2&per_page=100", noRuns, nil).
						answerJSON(manualRunsURL, noRuns, nil).
						answer(refusedURL, http.StatusInternalServerError, "server_error.json", nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					branches, _, err := client.BranchesOfRunsSince(context.Background(), since)

					require.Empty(t, branches)
					require.ErrorContains(t, err, "github.com answered 500: Server Error")
				})
			}
		})
	})

	t.Run("jobs", func(t *testing.T) {
		t.Run("gives the jobs of the last attempt of one run, each with the ID and the creation time that GitHub gives it, over every page of the answer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(jobsURL(30433650), http.StatusOK, "jobs_30433650_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next", <https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="last"`},
				}).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100", http.StatusOK, "jobs_30433650_page_2.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201101, Name: "gate", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 31, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 31, 10, 0, time.UTC)},
				{ID: 86201102, Name: "staging", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 14, 0, time.UTC)},
				{ID: 86201103, Name: "production", Status: "queued", CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC)},
			}, jobs)
		})

		t.Run("a job that GitHub gives no created_at has no creation time", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 1,
				"jobs":        []any{map[string]any{"id": 86201104, "run_id": 30433650, "run_attempt": 2, "name": "smoke", "status": "in_progress", "started_at": "2026-11-20T09:31:12Z"}},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201104, Name: "smoke", Status: "in_progress", StartedAt: time.Date(2026, 11, 20, 9, 31, 12, 0, time.UTC)},
			}, jobs)
		})

		t.Run("a completed job takes as its failed step the number and the name of its first step, in the order of GitHub, whose conclusion is failure, and the count of its steps", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 1,
				"jobs": []any{jobWithStepsJSON(86201101, "test", "completed", "failure",
					stepJSON(1, "Set up job", "completed", "success"),
					stepJSON(2, "Run unit tests", "completed", "failure"),
					stepJSON(3, "Run integration tests", "completed", "failure"),
					stepJSON(4, "Complete job", "completed", "success"),
				)},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 2, Name: "Run unit tests"}, StepCount: 4},
			}, jobs)
		})

		t.Run("the number of the failed step is the number that GitHub gives it, not its place in the list of the steps", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 1,
				"jobs": []any{jobWithStepsJSON(86201101, "test", "completed", "failure",
					stepJSON(1, "Set up job", "completed", "success"),
					stepJSON(2, "Run actions/checkout@v6", "completed", "success"),
					stepJSON(3, "Run actions/setup-go@v6", "completed", "success"),
					stepJSON(6, "Run tests", "completed", "failure"),
					stepJSON(7, "Complete job", "completed", "success"),
				)},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 6, Name: "Run tests"}, StepCount: 5},
			}, jobs)
		})

		t.Run("a completed job that GitHub gives no step has no failed step and the count 0", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 1,
				"jobs":        []any{jobWithStepsJSON(86201101, "test", "completed", "failure")},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure"},
			}, jobs)
		})

		noFailedStep := []struct {
			name       string
			conclusion string
			steps      []any
		}{
			{
				name:       "a job that succeeded",
				conclusion: "success",
				steps:      []any{stepJSON(1, "Set up job", "completed", "success"), stepJSON(2, "Run tests", "completed", "success")},
			},
			{
				name:       "a job that GitHub cancelled, whose running step has the conclusion cancelled",
				conclusion: "cancelled",
				steps:      []any{stepJSON(1, "Set up job", "completed", "success"), stepJSON(4, "Run tests", "completed", "cancelled")},
			},
		}
		for _, job := range noFailedStep {
			t.Run(job.name+" has no failed step and the count of its steps", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
					"total_count": 1,
					"jobs":        []any{jobWithStepsJSON(86201101, "test", "completed", job.conclusion, job.steps...)},
				}, nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
				require.NoError(t, err)

				jobs, err := client.Jobs(context.Background(), 30433650)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Job{
					{ID: 86201101, Name: "test", Status: "completed", Conclusion: job.conclusion, StepCount: 2},
				}, jobs)
			})
		}

		for _, status := range []string{"queued", "waiting", "in_progress"} {
			t.Run("a job of the status "+status+" has no failed step and the count 0, also when GitHub lists its steps and one of them failed", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
					"total_count": 1,
					"jobs": []any{jobWithStepsJSON(86201101, "test", status, "",
						stepJSON(1, "Set up job", "completed", "success"),
						stepJSON(2, "Run tests", "completed", "failure"),
						stepJSON(3, "Upload the test report", "in_progress", ""),
						stepJSON(4, "Complete job", "pending", ""),
					)},
				}, nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
				require.NoError(t, err)

				jobs, err := client.Jobs(context.Background(), 30433650)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Job{
					{ID: 86201101, Name: "test", Status: status},
				}, jobs)
			})
		}

		t.Run("a failed step that GitHub gives with no name has an empty name, and one with no number has the number 0", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 2,
				"jobs": []any{
					jobWithStepsJSON(86201101, "test", "completed", "failure", map[string]any{"number": 3, "status": "completed", "conclusion": "failure"}),
					jobWithStepsJSON(86201102, "test", "completed", "failure", map[string]any{"name": "Run tests", "status": "completed", "conclusion": "failure"}),
				},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Job{
				{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 3}, StepCount: 1},
				{ID: 86201102, Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Name: "Run tests"}, StepCount: 1},
			}, jobs)
		})

		t.Run("a run with no jobs gives no jobs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(jobsURL(30433677), http.StatusOK, "no_jobs.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433677)

			require.NoError(t, err)
			require.Empty(t, jobs)
		})

		t.Run("a refusal of GitHub gives an error that explains it as the other reads do, and no jobs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(jobsURL(30433650), http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.Empty(t, jobs)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(jobsURL(30433650), http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, err := client.Jobs(context.Background(), 30433650)

			require.Empty(t, jobs)
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})
	})

	t.Run("workflow files", func(t *testing.T) {
		deployWorkflowURL := "https://api.github.com/repos/hpcsc/gh-pipeline/contents/.github/workflows/deploy.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
		notifyWorkflowURL := "https://api.github.com/repos/hpcsc/gh-pipeline/contents/.github/workflows/notify.yml?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
		deployWorkflow := "name: Deploy\non:\n  workflow_run:\n    workflows: [CI]\n    types: [completed]\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
		notifyWorkflow := "name: Notify\non:\n  workflow_run:\n    workflows: [CI, Deploy]\n    types: [completed]\njobs:\n  notify:\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./notify\n"

		t.Run("gives the file of each path at the commit by its path, with the blob SHA that GitHub gives the file and its content", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(deployWorkflowURL, map[string]string{
					"type":     "file",
					"path":     ".github/workflows/deploy.yml",
					"sha":      "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b",
					"encoding": "base64",
					"content":  base64.StdEncoding.EncodeToString([]byte(deployWorkflow)),
				}, nil).
				answerJSON(notifyWorkflowURL, map[string]string{
					"type":     "file",
					"path":     ".github/workflows/notify.yml",
					"sha":      "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
					"encoding": "base64",
					"content":  base64.StdEncoding.EncodeToString([]byte(notifyWorkflow)),
				}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", []string{".github/workflows/deploy.yml", ".github/workflows/notify.yml"})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{
				".github/workflows/deploy.yml": {BlobSHA: "8f3c2b1a0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b", Content: deployWorkflow},
				".github/workflows/notify.yml": {BlobSHA: "5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b", Content: notifyWorkflow},
			}, files)
		})

		t.Run("reads each path once, also when the paths name it more than once", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerWorkflowFile(deployWorkflowURL, deployWorkflow)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", []string{".github/workflows/deploy.yml", ".github/workflows/deploy.yml"})

			require.NoError(t, err)
			require.Equal(t, github.WorkflowFiles{".github/workflows/deploy.yml": {Content: deployWorkflow}}, files)
			require.Equal(t, []string{deployWorkflowURL}, gitHub.requests)
		})

		t.Run("reads 8 files at the same time, and no more", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			var paths []string
			for n := 1; n <= 10; n++ {
				path := fmt.Sprintf(".github/workflows/deploy-%02d.yml", n)
				paths = append(paths, path)
				gitHub.answerWorkflowFile("https://api.github.com/repos/hpcsc/gh-pipeline/contents/"+path+"?ref=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", deployWorkflow)
			}
			fileCalls := newCallsAtOnce(gitHub, "/contents/", 10, 200*time.Millisecond)
			client, err := github.NewClient(&http.Client{Transport: fileCalls}, "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", paths)

			require.NoError(t, err)
			require.Equal(t, 8, fileCalls.mostAtOnce())
		})

		noFiles := []struct {
			name   string
			status int
			file   string
		}{
			{name: "a path that is not at the commit", status: http.StatusNotFound, file: "not_found.json"},
			{name: "a path that names a directory", status: http.StatusOK, file: "contents_of_a_directory.json"},
			{name: "a file over 1 MB, whose content the contents endpoint does not give,", status: http.StatusOK, file: "workflow_file_over_1_mb.json"},
		}
		for _, noFile := range noFiles {
			t.Run(noFile.name+" gives no file for its path and no error, and the client reads the other paths", func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answer(deployWorkflowURL, noFile.status, noFile.file, nil).
					answerWorkflowFile(notifyWorkflowURL, notifyWorkflow)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
				require.NoError(t, err)

				files, err := client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", []string{".github/workflows/deploy.yml", ".github/workflows/notify.yml"})

				require.NoError(t, err)
				require.Equal(t, github.WorkflowFiles{".github/workflows/notify.yml": {Content: notifyWorkflow}}, files)
			})
		}

		t.Run("a refusal for the rate limit tells when the limit resets, and gives no files", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(deployWorkflowURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", []string{".github/workflows/deploy.yml"})

			require.Nil(t, files)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("any other refusal gives the status code and the message of GitHub, and gives no files", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(deployWorkflowURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.WorkflowFiles(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", []string{".github/workflows/deploy.yml"})

			require.Nil(t, files)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("reusable workflow files", func(t *testing.T) {
		const sha = "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
		deployURL := "https://api.github.com/repos/hpcsc/gh-pipeline/contents/.github/workflows/deploy.yml?ref=" + sha
		releaseURL := "https://api.github.com/repos/octo-org/shared.workflows/contents/.github/workflows/release.yaml?ref=v2"
		deployWorkflow := "on: workflow_call\njobs:\n  deploy:\n    environment: ${{ inputs.environment }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./deploy\n"
		releaseWorkflow := "on: workflow_call\njobs:\n  publish:\n    environment: releases\n    runs-on: ubuntu-latest\n    steps:\n      - run: ./publish\n"

		t.Run("a uses value of the repository gives the file at the commit, and a uses value of another repository gives the file of that repository at its ref, on the host of the client", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerWorkflowFile("https://ghe.example.com/api/v3/repos/hpcsc/gh-pipeline/contents/.github/workflows/deploy.yml?ref="+sha, deployWorkflow).
				answerWorkflowFile("https://ghe.example.com/api/v3/repos/octo-org/shared.workflows/contents/.github/workflows/release.yaml?ref=v2", releaseWorkflow)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"octo-org/shared.workflows/.github/workflows/release.yaml@v2", "./.github/workflows/deploy.yml"})

			require.NoError(t, err)
			require.Equal(t, github.ReusableWorkflowFiles{
				"./.github/workflows/deploy.yml":                              {Content: deployWorkflow},
				"octo-org/shared.workflows/.github/workflows/release.yaml@v2": {Content: releaseWorkflow},
			}, files)
		})

		t.Run("reads each uses value once, also when the list names it more than once", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerWorkflowFile(deployURL, deployWorkflow)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"./.github/workflows/deploy.yml", "./.github/workflows/deploy.yml"})

			require.NoError(t, err)
			require.Equal(t, github.ReusableWorkflowFiles{"./.github/workflows/deploy.yml": {Content: deployWorkflow}}, files)
			require.Equal(t, []string{deployURL}, gitHub.requests)
		})

		t.Run("reads at most 20 uses values, the first 20 in sorted order, and gives no file for the others", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			var uses []string
			want := github.ReusableWorkflowFiles{}
			for n := 21; n >= 1; n-- {
				value := fmt.Sprintf("./.github/workflows/deploy-%02d.yml", n)
				uses = append(uses, value)
				if n <= 20 {
					gitHub.answerWorkflowFile(fmt.Sprintf("https://api.github.com/repos/hpcsc/gh-pipeline/contents/.github/workflows/deploy-%02d.yml?ref=%s", n, sha), deployWorkflow)
					want[value] = github.WorkflowFile{Content: deployWorkflow}
				}
			}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, uses)

			require.NoError(t, err)
			require.Equal(t, want, files)
			require.Len(t, gitHub.requests, 20)
		})

		t.Run("reads 8 files at the same time, and no more", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			var uses []string
			for n := 1; n <= 10; n++ {
				uses = append(uses, fmt.Sprintf("./.github/workflows/deploy-%02d.yml", n))
				gitHub.answerWorkflowFile(fmt.Sprintf("https://api.github.com/repos/hpcsc/gh-pipeline/contents/.github/workflows/deploy-%02d.yml?ref=%s", n, sha), deployWorkflow)
			}
			fileCalls := newCallsAtOnce(gitHub, "/contents/", 10, 200*time.Millisecond)
			client, err := github.NewClient(&http.Client{Transport: fileCalls}, "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.ReusableWorkflowFiles(context.Background(), sha, uses)

			require.NoError(t, err)
			require.Equal(t, 8, fileCalls.mostAtOnce())
		})

		t.Run("a uses value of another form is not read", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerWorkflowFile(releaseURL, releaseWorkflow)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{
				"octo-org/shared.workflows/.github/workflows/release.yaml",
				"./.github/deploy.yml",
				"./deploy/.github/workflows/deploy.yml",
				"octo-org/shared.workflows/.github/workflows/nested/release.yaml@v2",
				"./.github/workflows/../../deploy.yml",
				"octo-org/../.github/workflows/release.yaml@v2",
				"./shared.workflows/.github/workflows/release.yaml@v2",
				"octo-org/./.github/workflows/release.yaml@v2",
				"./.github/workflows/deploy.json",
				"./.github/workflows/deploy.yml@v2",
				"octo org/shared.workflows/.github/workflows/release.yaml@v2",
				"octo-org/shared?workflows/.github/workflows/release.yaml@v2",
				"octo-org/shared.workflows/.github/workflows/release.yaml@v2",
			})

			require.NoError(t, err)
			require.Equal(t, github.ReusableWorkflowFiles{"octo-org/shared.workflows/.github/workflows/release.yaml@v2": {Content: releaseWorkflow}}, files)
			require.Equal(t, []string{releaseURL}, gitHub.requests)
		})

		noFiles := []struct {
			name   string
			answer answer
		}{
			{name: "a file that GitHub answers with 404", answer: answer{status: http.StatusNotFound, file: "not_found.json"}},
			{name: "a file that GitHub answers with a 403 that is not a rate limit", answer: answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization."}`)}},
		}
		for _, noFile := range noFiles {
			t.Run(noFile.name+" gives no file for its uses value and no error, and the client reads the other uses values", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerWorkflowFile(releaseURL, releaseWorkflow)
				gitHub.answers[deployURL] = noFile.answer
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
				require.NoError(t, err)

				files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"./.github/workflows/deploy.yml", "octo-org/shared.workflows/.github/workflows/release.yaml@v2"})

				require.NoError(t, err)
				require.Equal(t, github.ReusableWorkflowFiles{"octo-org/shared.workflows/.github/workflows/release.yaml@v2": {Content: releaseWorkflow}}, files)
			})
		}

		t.Run("a refusal for the rate limit tells when the limit resets, and gives no files", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(deployURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"./.github/workflows/deploy.yml"})

			require.Nil(t, files)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("a refused token gives the error of a refused token, and gives no files", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseURL, http.StatusUnauthorized, "bad_credentials.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"octo-org/shared.workflows/.github/workflows/release.yaml@v2"})

			require.Nil(t, files)
			require.ErrorIs(t, err, github.ErrTokenRefused)
		})

		t.Run("any other refusal gives the status code and the message of GitHub, and gives no files", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			files, err := client.ReusableWorkflowFiles(context.Background(), sha, []string{"octo-org/shared.workflows/.github/workflows/release.yaml@v2"})

			require.Nil(t, files)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("pushed with", func(t *testing.T) {
		const noRuns = "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"
		repositoryURL := "https://api.github.com/repos/octo-org/payments"
		compareURL := repositoryURL + "/compare/" + noRuns + "...trunk?per_page=100"
		runsOfTrunkURL := repositoryURL + "/actions/runs?branch=trunk&created=%3E%3D2026-11-20T09%3A12%3A30Z"
		checkSuiteURL := repositoryURL + "/check-suites/41000001"
		addRetry := &pipeline.Commit{
			SHA:         "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
			Subject:     "Add a retry to the payment client",
			CommittedAt: time.Date(2026, 11, 20, 9, 14, 3, 0, time.UTC),
			Parents:     []string{"2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"},
		}
		logRetry := &pipeline.Commit{
			SHA:         "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d",
			Subject:     "Log the retry of the payment client",
			CommittedAt: time.Date(2026, 11, 20, 9, 12, 30, 0, time.UTC),
			Parents:     []string{"1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"},
		}

		t.Run("a commit followed on the default branch by commits of which some have push runs gives the oldest of those, read from the commit date of the oldest commit that descends from it", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk.json", nil).
				answer(checkSuiteURL, http.StatusOK, "check_suite_of_the_push.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Equal(t, addRetry, pushedWith)
			require.Equal(t, []string{repositoryURL, compareURL, runsOfTrunkURL + "&per_page=100", checkSuiteURL}, gitHub.requests)
		})

		t.Run("a run of another event than push does not make a commit the commit of a push", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_with_a_schedule_run.json", nil).
				answer(checkSuiteURL, http.StatusOK, "check_suite_of_the_push.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Equal(t, addRetry, pushedWith)
		})

		t.Run("a newer commit whose push started at the commit, or at a commit after it, did not come in one push with the commit, so the search gives none", func(t *testing.T) {
			for _, checkSuite := range []string{"check_suite_after_the_commit.json", "check_suite_after_a_descendant.json"} {
				t.Run(checkSuite, func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answer(repositoryURL, http.StatusOK, "repository.json", nil).
						answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
						answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk.json", nil).
						answer(checkSuiteURL, http.StatusOK, checkSuite, nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					pushedWith, err := client.PushedWith(context.Background(), noRuns)

					require.NoError(t, err)
					require.Nil(t, pushedWith)
				})
			}
		})

		t.Run("the newest commit of the default branch gives none, and the search reads no runs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_identical.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Nil(t, pushedWith)
			require.Equal(t, []string{repositoryURL, compareURL}, gitHub.requests)
		})

		t.Run("a commit that is not on the default branch gives none", func(t *testing.T) {
			comparisons := map[string]int{
				"compare_diverged.json":           http.StatusOK,
				"compare_behind.json":             http.StatusOK,
				"compare_no_common_ancestor.json": http.StatusNotFound,
			}
			for comparison, status := range comparisons {
				t.Run(comparison, func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answer(repositoryURL, http.StatusOK, "repository.json", nil).
						answer(compareURL, status, comparison, nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					pushedWith, err := client.PushedWith(context.Background(), noRuns)

					require.NoError(t, err)
					require.Nil(t, pushedWith)
				})
			}
		})

		t.Run("a newer commit of the default branch that does not descend from the commit is not the commit that it was pushed with", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_merged_side_branch.json", nil).
				answer(repositoryURL+"/actions/runs?branch=trunk&created=%3E%3D2026-11-20T09%3A20%3A00Z&per_page=100", http.StatusOK, "runs_of_trunk_after_the_merge.json", nil).
				answer(repositoryURL+"/check-suites/41000004", http.StatusOK, "check_suite_of_the_merge.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Equal(t, &pipeline.Commit{
				SHA:         "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
				Subject:     "Merge pull request #54 from octo-org/retry",
				CommittedAt: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC),
				Parents:     []string{"6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a", "5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f"},
			}, pushedWith)
		})

		t.Run("a comparison whose first page holds no commit that descends from the commit gives none, and the search reads no runs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_without_descendants.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Nil(t, pushedWith)
			require.Equal(t, []string{repositoryURL, compareURL}, gitHub.requests)
		})

		t.Run("a commit whose newer commits have no runs gives none", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_before_the_push.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Nil(t, pushedWith)
		})

		t.Run("with two pages of runs since the newer commit, the runs of both pages count", func(t *testing.T) {
			totals := []struct {
				runs         string
				checkSuite   string
				checkSuiteID string
				pushedWith   *pipeline.Commit
			}{
				{runs: "101", checkSuite: "check_suite_of_the_push.json", checkSuiteID: "41000001", pushedWith: addRetry},
				{runs: "200", checkSuite: "check_suite_of_the_oldest_descendant.json", checkSuiteID: "41000002", pushedWith: logRetry},
			}
			for _, total := range totals {
				t.Run(total.runs+" runs", func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answer(repositoryURL, http.StatusOK, "repository.json", nil).
						answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
						answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_"+total.runs+"_page_1.json", nil).
						answer(runsOfTrunkURL+"&page=2&per_page=100", http.StatusOK, "runs_of_trunk_"+total.runs+"_page_2.json", nil).
						answer(repositoryURL+"/check-suites/"+total.checkSuiteID, http.StatusOK, total.checkSuite, nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					pushedWith, err := client.PushedWith(context.Background(), noRuns)

					require.NoError(t, err)
					require.Equal(t, total.pushedWith, pushedWith)
					require.ElementsMatch(t, []string{repositoryURL, compareURL, runsOfTrunkURL + "&per_page=100", runsOfTrunkURL + "&page=2&per_page=100", repositoryURL + "/check-suites/" + total.checkSuiteID}, gitHub.requests)
				})
			}
		})

		t.Run("with up to 1,000 runs since the newer commit, the search reads the first page and the two pages of the oldest runs, the check suite of one push, and no read for each newer commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_1.json", nil).
				answer(runsOfTrunkURL+"&page=9&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_9.json", nil).
				answer(runsOfTrunkURL+"&page=10&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_10.json", nil).
				answer(repositoryURL+"/check-suites/41000002", http.StatusOK, "check_suite_of_the_oldest_descendant.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Equal(t, logRetry, pushedWith)
			require.ElementsMatch(t, []string{repositoryURL, compareURL, runsOfTrunkURL + "&per_page=100", runsOfTrunkURL + "&page=9&per_page=100", runsOfTrunkURL + "&page=10&per_page=100", repositoryURL + "/check-suites/41000002"}, gitHub.requests)
		})

		t.Run("with more pages of runs since the newer commit, a newer commit whose runs are only on the newest page is not the commit that it was pushed with", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_1.json", nil).
				answer(runsOfTrunkURL+"&page=9&per_page=100", http.StatusOK, "runs_of_trunk_before_the_push.json", nil).
				answer(runsOfTrunkURL+"&page=10&per_page=100", http.StatusOK, "runs_of_trunk_before_the_push.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Nil(t, pushedWith)
		})

		t.Run("with more than 1,000 runs since the newer commit, which GitHub does not list, the search gives none and reads no other page", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(repositoryURL, http.StatusOK, "repository.json", nil).
				answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
				answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_1001_page_1.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pushedWith, err := client.PushedWith(context.Background(), noRuns)

			require.NoError(t, err)
			require.Nil(t, pushedWith)
			require.Equal(t, []string{repositoryURL, compareURL, runsOfTrunkURL + "&per_page=100"}, gitHub.requests)
		})

		t.Run("a refusal of any read of the search gives its error", func(t *testing.T) {
			reads := map[string]string{
				"the default branch":        repositoryURL,
				"the comparison":            compareURL,
				"the first page of runs":    runsOfTrunkURL + "&per_page=100",
				"a page of the oldest runs": runsOfTrunkURL + "&page=9&per_page=100",
				"the check suite of a push": repositoryURL + "/check-suites/41000002",
			}
			for read, refusedURL := range reads {
				t.Run(read, func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answer(repositoryURL, http.StatusOK, "repository.json", nil).
						answer(compareURL, http.StatusOK, "compare_ahead.json", nil).
						answer(runsOfTrunkURL+"&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_1.json", nil).
						answer(runsOfTrunkURL+"&page=9&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_9.json", nil).
						answer(runsOfTrunkURL+"&page=10&per_page=100", http.StatusOK, "runs_of_trunk_1000_page_10.json", nil).
						answer(repositoryURL+"/check-suites/41000002", http.StatusOK, "check_suite_of_the_oldest_descendant.json", nil).
						answer(refusedURL, http.StatusInternalServerError, "server_error.json", nil)
					client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
					require.NoError(t, err)

					pushedWith, err := client.PushedWith(context.Background(), noRuns)

					require.Nil(t, pushedWith)
					require.ErrorContains(t, err, "github.com answered 500: Server Error")
				})
			}
		})
	})

	t.Run("commits of a push", func(t *testing.T) {
		const before = "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"
		const after = "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"
		repositoryURL := "https://api.github.com/repos/octo-org/payments"
		compareURL := repositoryURL + "/compare/" + before + "..." + after
		commitAfterURL := repositoryURL + "/commits/" + after + "?per_page=1"
		retryDeclined := pipeline.Commit{
			SHA:         after,
			Subject:     "Retry a declined card once",
			Author:      "Grace Hopper",
			CommittedAt: time.Date(2026, 11, 26, 9, 2, 9, 0, time.UTC),
			Parents:     []string{"6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8c7d"},
		}
		commitAfter := map[string]any{
			"sha": after,
			"commit": map[string]any{
				"message":   "Retry a declined card once",
				"author":    map[string]any{"name": "Grace Hopper", "date": "2026-11-26T08:58:40Z"},
				"committer": map[string]any{"name": "Mona Lisa", "date": "2026-11-26T09:02:09Z"},
			},
			"parents": []any{map[string]any{"sha": "6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8c7d"}},
		}

		t.Run("gives each commit that the compare of the commits before and after the push lists, newest first, with the first line of its message as the subject, the name of its author, the time of its committer and its parents", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusOK, "compare_of_a_push.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.CommitsOfPush(context.Background(), before, after)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{
				retryDeclined,
				{
					SHA:         "6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8c7d",
					Subject:     "Read the card scheme from the token",
					Author:      "Mona Lisa",
					CommittedAt: time.Date(2026, 11, 26, 9, 1, 12, 0, time.UTC),
					Parents:     []string{before},
				},
			}, commits)
			require.Equal(t, []string{compareURL}, gitHub.requests)
		})

		t.Run("a merge commit gives its parents in their order, the first parent first", func(t *testing.T) {
			const merge = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0"
			gitHub := newFakeGitHub(t).answer(repositoryURL+"/compare/"+after+"..."+merge, http.StatusOK, "compare_of_a_merge.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.CommitsOfPush(context.Background(), after, merge)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{
				{
					SHA:         merge,
					Subject:     "Merge pull request #61 from octo-org/log-declined-cards",
					Author:      "Mona Lisa",
					CommittedAt: time.Date(2026, 11, 26, 10, 15, 0, 0, time.UTC),
					Parents:     []string{after, "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d"},
				},
				{
					SHA:         "2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c7b6a5f4e3d",
					Subject:     "Log each declined card",
					Author:      "Grace Hopper",
					CommittedAt: time.Date(2026, 11, 26, 9, 40, 0, 0, time.UTC),
					Parents:     []string{"6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8c7d"},
				},
			}, commits)
		})

		t.Run("a push of more than 250 commits gives the 250 newest, which GitHub lists for one read with no page size", func(t *testing.T) {
			sha := func(n int) string { return fmt.Sprintf("%040x", n) }
			var newest250 []map[string]any
			for n := 51; n <= 300; n++ {
				newest250 = append(newest250, map[string]any{
					"sha":     sha(n),
					"commit":  map[string]any{"message": fmt.Sprintf("Change %d", n), "committer": map[string]any{"date": time.Date(2026, 11, 26, 0, n, 0, 0, time.UTC)}},
					"parents": []any{map[string]any{"sha": sha(n - 1)}},
				})
			}
			gitHub := newFakeGitHub(t).answerJSON(repositoryURL+"/compare/"+sha(0)+"..."+sha(300), map[string]any{"status": "ahead", "ahead_by": 300, "total_commits": 300, "commits": newest250}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.CommitsOfPush(context.Background(), sha(0), sha(300))

			require.NoError(t, err)
			require.Len(t, commits, 250)
			require.Equal(t, []string{sha(300), sha(51)}, []string{commits[0].SHA, commits[249].SHA})
			require.Equal(t, []string{repositoryURL + "/compare/" + sha(0) + "..." + sha(300)}, gitHub.requests)
		})

		t.Run("a push with no commit before it gives the commit after it alone", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(commitAfterURL, commitAfter, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.CommitsOfPush(context.Background(), "", after)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryDeclined}, commits)
			require.Equal(t, []string{commitAfterURL}, gitHub.requests)
		})

		t.Run("a push whose two commits have no common ancestor, which GitHub cannot compare, gives the commit after it alone", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(compareURL, http.StatusNotFound, "compare_no_common_ancestor.json", nil).
				answerJSON(commitAfterURL, commitAfter, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			commits, err := client.CommitsOfPush(context.Background(), before, after)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Commit{retryDeclined}, commits)
			require.Equal(t, []string{compareURL, commitAfterURL}, gitHub.requests)
		})

		reads := []struct {
			name   string
			before string
			url    string
		}{
			{name: "the compare", before: before, url: compareURL},
			{name: "the commit after a push with no commit before it", url: commitAfterURL},
		}
		for _, read := range reads {
			t.Run("a refusal of "+read.name+" for the rate limit tells when the limit resets, and gives no commits", func(t *testing.T) {
				useTimeZone(t, sydney)
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusForbidden, "rate_limit.json", http.Header{
					"X-Ratelimit-Limit":     {"5000"},
					"X-Ratelimit-Remaining": {"0"},
					"X-Ratelimit-Reset":     {"1795588200"},
				})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
				require.NoError(t, err)

				commits, err := client.CommitsOfPush(context.Background(), read.before, after)

				require.Nil(t, commits)
				require.ErrorContains(t, err, "rate limit")
				require.ErrorContains(t, err, "17:30:00 AEDT")
			})

			t.Run("any other refusal of "+read.name+" gives the status code and the message of GitHub, and gives no commits", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusInternalServerError, "server_error.json", nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
				require.NoError(t, err)

				commits, err := client.CommitsOfPush(context.Background(), read.before, after)

				require.Nil(t, commits)
				require.ErrorContains(t, err, "github.com answered 500: Server Error")
			})
		}
	})

	t.Run("commits behind", func(t *testing.T) {
		const deployed = "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c"
		compareURL := "https://api.github.com/repos/octo-org/payments/compare/" + deployed + "...trunk"

		t.Run("a branch whose newest commit is the commit gives a count of 0 on the branch and no commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusOK, "compare_identical.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 0, OnBranch: true}, behind)
		})

		t.Run("a branch ahead of the commit gives the count that GitHub gives, on the branch, and the commits of the answer newest first, each with the first line of its message as its subject and the name of its author, from one compare with no page size", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(compareURL, map[string]any{
				"status":   "ahead",
				"ahead_by": 3,
				"commits": []any{
					map[string]any{"sha": "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", "commit": map[string]any{"message": "Bump the Go version", "author": map[string]any{"name": "Ada Lovelace"}}},
					map[string]any{"sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", "commit": map[string]any{"message": "Add a retry to the payment client\n\nThe payment client gave up after the first timeout.", "author": map[string]any{"name": "Grace Hopper"}}},
					map[string]any{"sha": "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", "commit": map[string]any{"message": "Fix a typo in the README", "author": map[string]any{"name": "Mona Lisa"}}},
				},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 3, OnBranch: true, NewestCommits: []pipeline.Commit{
				{SHA: "8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c", Subject: "Fix a typo in the README", Author: "Mona Lisa"},
				{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client", Author: "Grace Hopper"},
				{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Bump the Go version", Author: "Ada Lovelace"},
			}}, behind)
			require.Equal(t, []string{compareURL}, gitHub.requests)
		})

		t.Run("an answer that lists more than 100 commits gives its 100 newest, newest first, with the count that GitHub gives above the 250 commits that it lists", func(t *testing.T) {
			sha := func(n int) string { return fmt.Sprintf("%040x", n) }
			var newest250OldestFirst []map[string]any
			for n := 51; n <= 300; n++ {
				newest250OldestFirst = append(newest250OldestFirst, map[string]any{"sha": sha(n), "commit": map[string]any{"message": fmt.Sprintf("Change %d", n)}})
			}
			gitHub := newFakeGitHub(t).answerJSON(compareURL, map[string]any{"status": "ahead", "ahead_by": 300, "commits": newest250OldestFirst}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.NoError(t, err)
			var newest100 []pipeline.Commit
			for n := 300; n > 200; n-- {
				newest100 = append(newest100, pipeline.Commit{SHA: sha(n), Subject: fmt.Sprintf("Change %d", n)})
			}
			require.Equal(t, pipeline.CommitsBehind{Count: 300, OnBranch: true, NewestCommits: newest100}, behind)
		})

		t.Run("a branch that diverged from the commit gives the count that GitHub gives and the commits of the answer, not on the branch", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusOK, "compare_diverged.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 1, OnBranch: false, NewestCommits: []pipeline.Commit{
				{SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Subject: "Bump the Go version"},
			}}, behind)
		})

		t.Run("a branch behind the commit gives a count of 0, not on the branch, and no commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusOK, "compare_behind.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 0, OnBranch: false}, behind)
		})

		for _, file := range []string{"not_found.json", "compare_no_common_ancestor.json"} {
			t.Run("a 404 of the compare, as "+file+" gives for a branch that GitHub does not hold or a commit with no common ancestor, gives a commit that is not on the branch and no error", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(compareURL, http.StatusNotFound, file, nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
				require.NoError(t, err)

				behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

				require.NoError(t, err)
				require.Equal(t, pipeline.CommitsBehind{OnBranch: false}, behind)
			})
		}

		t.Run("a branch whose name holds a slash is compared as one branch", func(t *testing.T) {
			releaseURL := "https://api.github.com/repos/octo-org/payments/compare/" + deployed + "...release%2F1.2"
			gitHub := newFakeGitHub(t).answer(releaseURL, http.StatusOK, "compare_identical.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "release/1.2")

			require.NoError(t, err)
			require.Equal(t, pipeline.CommitsBehind{Count: 0, OnBranch: true}, behind)
			require.Equal(t, []string{releaseURL}, gitHub.requests)
		})

		t.Run("a refusal for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.Equal(t, pipeline.CommitsBehind{}, behind)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
		})

		t.Run("a token that GitHub refuses gives ErrTokenRefused", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusUnauthorized, "bad_credentials.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			behind, err := client.CommitsBehind(context.Background(), deployed, "trunk")

			require.Equal(t, pipeline.CommitsBehind{}, behind)
			require.ErrorIs(t, err, github.ErrTokenRefused)
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(compareURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			_, err = client.CommitsBehind(context.Background(), deployed, "trunk")

			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("open pull requests", func(t *testing.T) {
		openURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=2&sort=updated&state=open"

		t.Run("gives the open pull requests that GitHub updated last, each with its number, its title, its address on GitHub and the SHA of its head commit, with no merge commit, and reads no page after the number asked for", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(openURL, http.StatusOK, "open_pull_requests.json", http.Header{
				"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=2&per_page=2&sort=updated&state=open>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.OpenPullRequests(context.Background(), 2)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{
				{
					Number:  58,
					Title:   "Retry the refund client on a timeout",
					URL:     "https://github.com/octo-org/payments/pull/58",
					HeadSHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d",
				},
				{
					Number:  56,
					Title:   "Show <b>refunds</b> in the ledger & the report",
					URL:     "https://github.com/octo-org/payments/pull/56",
					HeadSHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
				},
			}, pullRequests)
			require.Equal(t, []string{openURL}, gitHub.requests)
		})

		t.Run("a number above the 100 pull requests of one page reads the next pages until it has that number", func(t *testing.T) {
			listed := func(first, last int) []map[string]any {
				var pullRequests []map[string]any
				for n := first; n <= last; n++ {
					pullRequests = append(pullRequests, map[string]any{"number": n, "head": map[string]any{"sha": fmt.Sprintf("%040d", n)}})
				}
				return pullRequests
			}
			pullsURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=100&sort=updated&state=open"
			nextURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&page=2&per_page=100&sort=updated&state=open"
			gitHub := newFakeGitHub(t).
				answerJSON(pullsURL, listed(1, 100), http.Header{
					"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=2&per_page=100&sort=updated&state=open>; rel="next"`},
				}).
				answerJSON(nextURL, listed(101, 200), http.Header{
					"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=3&per_page=100&sort=updated&state=open>; rel="next"`},
				})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.OpenPullRequests(context.Background(), 150)

			require.NoError(t, err)
			var expected []pipeline.PullRequest
			for n := 1; n <= 150; n++ {
				expected = append(expected, pipeline.PullRequest{Number: n, HeadSHA: fmt.Sprintf("%040d", n)})
			}
			require.Equal(t, expected, pullRequests)
			require.Equal(t, []string{pullsURL, nextURL}, gitHub.requests)
		})

		t.Run("a repository with no open pull request gives none, and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(openURL, []any{}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.OpenPullRequests(context.Background(), 2)

			require.NoError(t, err)
			require.Empty(t, pullRequests)
			require.Equal(t, []string{openURL}, gitHub.requests)
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(openURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.OpenPullRequests(context.Background(), 2)

			require.Empty(t, pullRequests)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(openURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.OpenPullRequests(context.Background(), 2)

			require.Empty(t, pullRequests)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("merged pull requests", func(t *testing.T) {
		closedURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=3&sort=updated&state=closed"

		t.Run("gives the pull requests that GitHub merged among the closed pull requests that it updated last, each with its number, its title, its address on GitHub and the SHA of its merge commit, and not a pull request closed with no merge", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(closedURL, http.StatusOK, "closed_pull_requests.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{
				{
					Number:         54,
					Title:          "Add a retry to the payment client",
					URL:            "https://github.com/octo-org/payments/pull/54",
					MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
				},
				{
					Number:         49,
					Title:          "Log the retry of the payment client",
					URL:            "https://github.com/octo-org/payments/pull/49",
					MergeCommitSHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d",
				},
			}, pullRequests)
		})

		t.Run("the number asked for counts the closed pull requests, merged or not, and the client reads no page after it", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(closedURL, http.StatusOK, "closed_pull_requests.json", http.Header{
				"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=2&per_page=3&sort=updated&state=closed>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.NoError(t, err)
			require.Len(t, pullRequests, 2)
			require.Equal(t, []string{closedURL}, gitHub.requests)
		})

		t.Run("a merged pull request with no merge commit is not among them, because it names no commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(closedURL, []map[string]any{
				{"number": 54, "title": "Add a retry to the payment client", "html_url": "https://github.com/octo-org/payments/pull/54", "state": "closed", "merged_at": "2026-11-20T09:20:01Z", "merge_commit_sha": "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"},
				{"number": 12, "title": "Add the first ledger", "html_url": "https://github.com/octo-org/payments/pull/12", "state": "closed", "merged_at": "2012-03-01T10:00:00Z", "merge_commit_sha": nil},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{
				{
					Number:         54,
					Title:          "Add a retry to the payment client",
					URL:            "https://github.com/octo-org/payments/pull/54",
					MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b",
				},
			}, pullRequests)
		})

		t.Run("a repository with no closed pull request gives none, and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(closedURL, []any{}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.NoError(t, err)
			require.Empty(t, pullRequests)
			require.Equal(t, []string{closedURL}, gitHub.requests)
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(closedURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.Empty(t, pullRequests)
			require.ErrorContains(t, err, "rate limit")
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(closedURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, err := client.MergedPullRequests(context.Background(), 3)

			require.Empty(t, pullRequests)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	newestRunsURL := "https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs?per_page=100"
	deployRun := github.RunOfCommit{
		HeadSHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
		Run: pipeline.Run{
			ID:           30433650,
			WorkflowName: "Deploy",
			RunName:      "Deploy after run 30433642",
			WorkflowPath: ".github/workflows/deploy.yml",
			Event:        "workflow_run",
			HeadBranch:   "main",
			Actor:        "octocat",
			Status:       "in_progress",
			Attempt:      2,
			URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433650",
			CreatedAt:    time.Date(2026, 11, 20, 9, 20, 15, 0, time.UTC),
			StartedAt:    time.Date(2026, 11, 20, 9, 31, 2, 0, time.UTC),
		},
	}

	t.Run("newest runs if changed", func(t *testing.T) {
		t.Run("gives the 100 newest runs of the repository in one read, each with the SHA of its commit, the head branch of a run of a push or a manual run as its branch and no branch for a run of any other event, the head branch that GitHub gives the run for every event, the path of its workflow file, its run name and the login of the person who started the run, the end of a completed run, and no jobs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(newestRunsURL, http.StatusOK, "runs_of_the_repository.json", http.Header{
				"Etag": {`W/"7c41d0e2"`},
				"Link": {`<https://api.github.com/repositories/1010101/actions/runs?page=2&per_page=100>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, _, err := client.NewestRunsIfChanged(context.Background(), "")

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{
				{
					HeadSHA: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c",
					Run: pipeline.Run{
						ID:           30433677,
						WorkflowName: "CI",
						RunName:      "Retry the refund client on a timeout",
						WorkflowPath: ".github/workflows/ci.yml",
						Event:        "pull_request",
						HeadBranch:   "retry-refunds",
						Actor:        "octocat",
						Status:       "queued",
						Attempt:      1,
						URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433677",
						CreatedAt:    time.Date(2026, 11, 20, 9, 31, 45, 0, time.UTC),
						StartedAt:    time.Date(2026, 11, 20, 9, 31, 45, 0, time.UTC),
					},
				},
				deployRun,
				{
					HeadSHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
					Branch:  "main",
					Run: pipeline.Run{
						ID:           30433642,
						WorkflowName: "CI",
						RunName:      "Add a retry to the payment client",
						WorkflowPath: ".github/workflows/ci.yml",
						Event:        "push",
						HeadBranch:   "main",
						Actor:        "mona",
						Status:       "completed",
						Conclusion:   "success",
						Attempt:      1,
						URL:          "https://github.com/hpcsc/gh-pipeline/actions/runs/30433642",
						CreatedAt:    time.Date(2026, 11, 20, 9, 14, 10, 0, time.UTC),
						StartedAt:    time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC),
						EndedAt:      time.Date(2026, 11, 20, 9, 20, 12, 0, time.UTC),
					},
				},
			}, runs)
			require.Equal(t, []string{newestRunsURL}, gitHub.requests)
		})
	})

	t.Run("runs in progress if changed", func(t *testing.T) {
		t.Run("gives the runs that GitHub lists as in progress, up to 100 in one read, each with the SHA of its commit, and no branch for a run of the event workflow_run, as the newest runs give them", func(t *testing.T) {
			runsInProgressURL := "https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs?per_page=100&status=in_progress"
			gitHub := newFakeGitHub(t).answerJSON(runsInProgressURL, map[string]any{"total_count": 1, "workflow_runs": []any{json.RawMessage(readTestdata(t, "run_30433650.json"))}}, http.Header{
				"Etag": {`W/"2d7f0c41"`},
				"Link": {`<https://api.github.com/repositories/1010101/actions/runs?page=2&per_page=100&status=in_progress>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			runs, _, err := client.RunsInProgressIfChanged(context.Background(), "")

			require.NoError(t, err)
			require.Equal(t, []github.RunOfCommit{deployRun}, runs)
			require.Equal(t, []string{runsInProgressURL}, gitHub.requests)
		})
	})

	t.Run("run if changed", func(t *testing.T) {
		t.Run("gives one run by its ID, with the SHA of its commit, and no branch for a run of the event workflow_run, as the newest runs give it", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650", http.StatusOK, "run_30433650.json", http.Header{"Etag": {`W/"5b2e9a14"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			run, _, err := client.RunIfChanged(context.Background(), 30433650, "")

			require.NoError(t, err)
			require.Equal(t, deployRun, run)
		})
	})

	t.Run("jobs if changed", func(t *testing.T) {
		t.Run("gives the jobs of the last attempt of the run, each with the ID and the creation time that GitHub gives it, and with the ID and the attempt of its run", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(jobsURL(30433642), http.StatusOK, "jobs_30433642.json", http.Header{"Etag": {`W/"a90c3e57"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, _, err := client.JobsIfChanged(context.Background(), 30433642, "")

			require.NoError(t, err)
			require.Equal(t, []github.JobChange{
				{RunID: 30433642, RunAttempt: 1, Job: pipeline.Job{ID: 86200950, Name: "build", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 14, 12, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 14, 15, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 17, 4, 0, time.UTC)}},
			}, jobs)
		})

		t.Run("gives each completed job its failed step and the count of its steps", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobsURL(30433650), map[string]any{
				"total_count": 1,
				"jobs": []any{jobWithStepsJSON(86201101, "test", "completed", "failure",
					stepJSON(1, "Set up job", "completed", "success"),
					stepJSON(2, "Run tests", "completed", "failure"),
					stepJSON(3, "Complete job", "completed", "success"),
				)},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, _, err := client.JobsIfChanged(context.Background(), 30433650, "")

			require.NoError(t, err)
			require.Equal(t, []github.JobChange{
				{RunID: 30433650, RunAttempt: 1, Job: pipeline.Job{ID: 86201101, Name: "test", Status: "completed", Conclusion: "failure", FailedStep: pipeline.Step{Number: 2, Name: "Run tests"}, StepCount: 3}},
			}, jobs)
		})

		t.Run("a run with more than 100 jobs gives the jobs of every page and no ETag, because a job that changes on a later page leaves the ETag of the first page as it was", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(jobsURL(30433650), http.StatusOK, "jobs_30433650_page_1.json", http.Header{
					"Etag": {`W/"e41b77d0"`},
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next", <https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=3&per_page=100>; rel="last"`},
				}).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100", http.StatusOK, "jobs_30433650_page_2.json", http.Header{
					"Etag": {`W/"0d5f2c88"`},
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=3&per_page=100>; rel="next", <https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=3&per_page=100>; rel="last"`},
				}).
				answerJSON("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=3&per_page=100", map[string]any{
					"total_count": 4,
					"jobs":        []any{map[string]any{"id": 86201104, "run_id": 30433650, "run_attempt": 2, "name": "smoke", "status": "queued", "created_at": "2026-11-20T09:31:12Z", "started_at": "2026-11-20T09:31:12Z"}},
				}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, etag, err := client.JobsIfChanged(context.Background(), 30433650, "")

			require.NoError(t, err)
			require.Equal(t, []github.JobChange{
				{RunID: 30433650, RunAttempt: 2, Job: pipeline.Job{ID: 86201101, Name: "gate", Status: "completed", Conclusion: "success", CreatedAt: time.Date(2026, 11, 20, 9, 31, 3, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 5, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 31, 10, 0, time.UTC)}},
				{RunID: 30433650, RunAttempt: 2, Job: pipeline.Job{ID: 86201102, Name: "staging", Status: "in_progress", CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 14, 0, time.UTC)}},
				{RunID: 30433650, RunAttempt: 2, Job: pipeline.Job{ID: 86201103, Name: "production", Status: "queued", CreatedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC)}},
				{RunID: 30433650, RunAttempt: 2, Job: pipeline.Job{ID: 86201104, Name: "smoke", Status: "queued", CreatedAt: time.Date(2026, 11, 20, 9, 31, 12, 0, time.UTC), StartedAt: time.Date(2026, 11, 20, 9, 31, 12, 0, time.UTC)}},
			}, jobs)
			require.Empty(t, etag)
		})

		t.Run("a refusal on a later page gives its error and no jobs", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(jobsURL(30433650), http.StatusOK, "jobs_30433650_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next"`},
				}).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100", http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			jobs, _, err := client.JobsIfChanged(context.Background(), 30433650, "")

			require.Empty(t, jobs)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})
	})

	t.Run("newest commit if changed", func(t *testing.T) {
		newestCommitURL := "https://api.github.com/repos/hpcsc/gh-pipeline/commits/HEAD"

		t.Run("gives the SHA of the newest commit of the default branch in one read", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(newestCommitURL, http.StatusOK, "newest_commit_sha.txt", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitIfChanged(context.Background(), "")

			require.NoError(t, err)
			require.Equal(t, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", sha)
			require.Equal(t, []string{newestCommitURL}, gitHub.requests)
		})

		t.Run("an empty repository, which GitHub answers with 409, gives no SHA and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(newestCommitURL, http.StatusConflict, "empty_repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitIfChanged(context.Background(), "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")

			require.NoError(t, err)
			require.Empty(t, sha)
		})
	})

	t.Run("newest commit of a branch if changed", func(t *testing.T) {
		releaseBranchURL := "https://api.github.com/repos/hpcsc/gh-pipeline/commits/heads/release/1.2"

		t.Run("with no SHA before, a read of a branch whose name holds a slash asks for that one branch under heads/, sends no If-None-Match, and gives the SHA of its newest commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusOK, "newest_commit_sha.txt", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "")

			require.NoError(t, err)
			require.Equal(t, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", sha)
			require.Equal(t, []string{releaseBranchURL}, gitHub.requests)
			require.Empty(t, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("a branch whose name holds a character that a URL reserves stays one part of the path", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/hpcsc/gh-pipeline/commits/heads/release/1.2%23hotfix", http.StatusOK, "newest_commit_sha.txt", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2#hotfix", "")

			require.NoError(t, err)
			require.Equal(t, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", sha)
		})

		t.Run("with a SHA before that the branch moved from, a read sends that SHA quoted in If-None-Match and gives the SHA of the newest commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusOK, "newest_commit_sha.txt", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b")

			require.NoError(t, err)
			require.Equal(t, "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c", sha)
			require.Equal(t, []string{`"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"`}, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("with a SHA before that is still the newest commit of the branch, which GitHub answers with 304, a read gives ErrNotChanged and no SHA", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(releaseBranchURL, http.StatusOK, "newest_commit_sha.txt", nil).
				answerNotChanged(releaseBranchURL, `"9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"`)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")

			require.ErrorIs(t, err, github.ErrNotChanged)
			require.Empty(t, sha)
		})

		t.Run("a branch that GitHub does not hold, which GitHub answers with 422, gives no SHA and no error, so that a deleted branch reads as a change from the SHA before", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusUnprocessableEntity, "unknown_ref.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")

			require.NoError(t, err)
			require.Empty(t, sha)
		})

		t.Run("an answer of 404 gives ErrNotFound with an error that names the repository, because GitHub answers 404 for a repository that does not exist or that the token cannot read", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")

			require.Empty(t, sha)
			require.ErrorIs(t, err, github.ErrNotFound)
			require.ErrorContains(t, err, "hpcsc/gh-pipeline on github.com does not exist")
		})

		t.Run("a refusal for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")

			require.Empty(t, sha)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
		})

		t.Run("any other refusal gives an error with the answer of GitHub, and no RateLimitRefusal", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(releaseBranchURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			sha, err := client.NewestCommitOfBranchIfChanged(context.Background(), "release/1.2", "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c")

			require.Empty(t, sha)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
			_, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.False(t, limited)
		})
	})

	openPullRequestsURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=100&sort=updated&state=open"

	t.Run("open pull requests if changed", func(t *testing.T) {
		t.Run("gives the open pull requests that GitHub updated last, up to 100 in one read, each with its number, its title, its address on GitHub and the SHA of its head commit, with no merge commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(openPullRequestsURL, http.StatusOK, "open_pull_requests.json", http.Header{
				"Etag": {`W/"3e8a51c6"`},
				"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=2&per_page=100&sort=updated&state=open>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, _, err := client.OpenPullRequestsIfChanged(context.Background(), "")

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{
				{
					Number:  58,
					Title:   "Retry the refund client on a timeout",
					URL:     "https://github.com/octo-org/payments/pull/58",
					HeadSHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d",
				},
				{
					Number:  56,
					Title:   "Show <b>refunds</b> in the ledger & the report",
					URL:     "https://github.com/octo-org/payments/pull/56",
					HeadSHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b",
				},
			}, pullRequests)
			require.Equal(t, []string{openPullRequestsURL}, gitHub.requests)
		})
	})

	closedPullRequestsURL := "https://api.github.com/repos/octo-org/payments/pulls?direction=desc&per_page=100&sort=updated&state=closed"

	t.Run("closed pull requests if changed", func(t *testing.T) {
		t.Run("gives the 100 closed pull requests that GitHub updated last, in one read, each with its number, its title and its address on GitHub, a merged one with the SHA of its merge commit, and one closed with no merge with no merge commit, although GitHub names the commit of its test merge", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(closedPullRequestsURL, http.StatusOK, "closed_pull_requests.json", http.Header{
				"Etag": {`W/"61c0e2a9"`},
				"Link": {`<https://api.github.com/repositories/2020202/pulls?direction=desc&page=2&per_page=100&sort=updated&state=closed>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequests, _, err := client.ClosedPullRequestsIfChanged(context.Background(), "")

			require.NoError(t, err)
			require.Equal(t, []pipeline.PullRequest{
				{Number: 54, Title: "Add a retry to the payment client", URL: "https://github.com/octo-org/payments/pull/54", MergeCommitSHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b"},
				{Number: 53, Title: "Try a second payment provider", URL: "https://github.com/octo-org/payments/pull/53"},
				{Number: 49, Title: "Log the retry of the payment client", URL: "https://github.com/octo-org/payments/pull/49", MergeCommitSHA: "2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d"},
			}, pullRequests)
			require.Equal(t, []string{closedPullRequestsURL}, gitHub.requests)
		})
	})

	t.Run("pull request", func(t *testing.T) {
		pullRequestURL := "https://api.github.com/repos/octo-org/payments/pulls/61"

		t.Run("an open pull request comes as open, with its number, its title, its address on GitHub and the SHA of its head commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_open.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, closed, err := client.PullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.False(t, closed)
			require.Equal(t, pipeline.PullRequest{
				Number:  61,
				Title:   "Send the refund receipt by email",
				URL:     "https://github.com/octo-org/payments/pull/61",
				HeadSHA: "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a",
			}, pullRequest)
		})

		t.Run("a merged pull request comes as closed, with the SHA of its merge commit and no head commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_merged.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, closed, err := client.PullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.True(t, closed)
			require.Equal(t, pipeline.PullRequest{
				Number:         61,
				Title:          "Send the refund receipt to the card holder",
				URL:            "https://github.com/octo-org/payments/pull/61",
				MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8",
			}, pullRequest)
		})

		t.Run("a pull request closed with no merge comes as closed, with no merge commit, although GitHub names the commit of its test merge", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_closed.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, closed, err := client.PullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.True(t, closed)
			require.Equal(t, pipeline.PullRequest{
				Number: 61,
				Title:  "Send the refund receipt to the card holder",
				URL:    "https://github.com/octo-org/payments/pull/61",
			}, pullRequest)
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, closed, err := client.PullRequest(context.Background(), 61)

			require.Zero(t, pullRequest)
			require.False(t, closed)
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("a repository that does not exist or that the token cannot read gives an error that names the repository", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, closed, err := client.PullRequest(context.Background(), 61)

			require.Zero(t, pullRequest)
			require.False(t, closed)
			require.ErrorContains(t, err, "octo-org/payments on github.com does not exist")
		})
	})

	t.Run("selected pull request", func(t *testing.T) {
		pullRequestURL := "https://api.github.com/repos/octo-org/payments/pulls/61"

		t.Run("an open pull request comes with its number, its title, its address, its base branch and the SHA of its head commit, with no merge commit and not closed", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_open.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.Equal(t, pipeline.SelectedPullRequest{
				Number:     61,
				Title:      "Send the refund receipt by email",
				URL:        "https://github.com/octo-org/payments/pull/61",
				BaseBranch: "main",
				HeadSHA:    "4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d7c6b5a",
			}, pullRequest)
			require.Equal(t, []string{pullRequestURL}, gitHub.requests)
		})

		t.Run("a merged pull request comes closed, with the SHA of its last head commit and the SHA of its merge commit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_merged.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.Equal(t, pipeline.SelectedPullRequest{
				Number:         61,
				Title:          "Send the refund receipt to the card holder",
				URL:            "https://github.com/octo-org/payments/pull/61",
				BaseBranch:     "main",
				HeadSHA:        "8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e",
				MergeCommitSHA: "a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d2e1f0a9b8",
				Closed:         true,
			}, pullRequest)
		})

		t.Run("a pull request closed with no merge comes closed, with the SHA of its last head commit and no merge commit, although GitHub names the commit of its test merge", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusOK, "pull_request_closed.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.NoError(t, err)
			require.Equal(t, pipeline.SelectedPullRequest{
				Number:     61,
				Title:      "Send the refund receipt to the card holder",
				URL:        "https://github.com/octo-org/payments/pull/61",
				BaseBranch: "main",
				HeadSHA:    "8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e",
				Closed:     true,
			}, pullRequest)
		})

		t.Run("a number that GitHub answers with 404 gives ErrNotFound, with an error that names the pull request, the repository, the host and both causes", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/repos/octo-org/payments/pulls/54", http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 54)

			require.Zero(t, pullRequest)
			require.ErrorIs(t, err, github.ErrNotFound)
			require.EqualError(t, err, "the pull request #54 does not exist in the repository octo-org/payments on ghe.example.com, or the token cannot read the repository")
		})

		t.Run("a refusal for the rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.Zero(t, pullRequest)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("a token that GitHub refuses gives ErrTokenRefused", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(pullRequestURL, http.StatusUnauthorized, "bad_credentials.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.Zero(t, pullRequest)
			require.ErrorIs(t, err, github.ErrTokenRefused)
			require.NotErrorIs(t, err, github.ErrNotFound)
		})

		t.Run("a 403 that is not a rate limit, such as a token that SAML single sign-on of the organization refuses, gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[pullRequestURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource protected by organization SAML enforcement. You must grant your OAuth token access to this organization."}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			pullRequest, err := client.SelectedPullRequest(context.Background(), 61)

			require.Zero(t, pullRequest)
			require.ErrorIs(t, err, github.ErrForbidden)
			require.NotErrorIs(t, err, github.ErrNotFound)
		})
	})

	t.Run("rate limit", func(t *testing.T) {
		rateLimitURL := "https://api.github.com/rate_limit"

		t.Run("is the limit, the calls left and the time of the reset of the REST API for the token, and not of its other limits", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusOK, "rate_limit_of_the_token.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, err := client.RateLimit(context.Background())

			require.NoError(t, err)
			require.Equal(t, github.RateLimit{Limit: 5000, Remaining: 4211, Reset: time.Unix(1795588200, 0)}, limit)
			require.Equal(t, []string{rateLimitURL}, gitHub.requests)
		})

		t.Run("an answer with no limit of the REST API gives an error and no limit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(rateLimitURL, map[string]any{"resources": map[string]any{}}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, err := client.RateLimit(context.Background())

			require.Zero(t, limit)
			require.ErrorContains(t, err, "github.com gave no rate limit of the REST API")
		})

		t.Run("a refusal for a rate limit tells when the limit resets", func(t *testing.T) {
			useTimeZone(t, sydney)
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, err := client.RateLimit(context.Background())

			require.Zero(t, limit)
			require.ErrorContains(t, err, "17:30:00 AEDT")
		})

		t.Run("any other refusal gives the status code and the message of GitHub", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, err := client.RateLimit(context.Background())

			require.Zero(t, limit)
			require.ErrorContains(t, err, "github.com answered 500: Server Error")
		})

		t.Run("a read that does not reach GitHub gives the error of the connection", func(t *testing.T) {
			client, err := github.NewClient(&http.Client{Transport: failedConnection{}}, "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, err := client.RateLimit(context.Background())

			require.Zero(t, limit)
			require.ErrorContains(t, err, "connection refused")
		})
	})

	t.Run("rate limit if any", func(t *testing.T) {
		rateLimitURL := "https://api.github.com/rate_limit"

		t.Run("a GitHub Enterprise Server with no rate limit, which answers 404, gives no limit and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, limited, err := client.RateLimitIfAny(context.Background())

			require.NoError(t, err)
			require.False(t, limited)
			require.Zero(t, limit)
		})

		t.Run("a server with a rate limit gives its limit, its calls left and its reset", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusOK, "rate_limit_of_the_token.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, limited, err := client.RateLimitIfAny(context.Background())

			require.NoError(t, err)
			require.True(t, limited)
			require.Equal(t, github.RateLimit{Limit: 5000, Remaining: 4211, Reset: time.Unix(1795588200, 0)}, limit)
		})

		t.Run("any other failed read of the rate limit gives its error and no limit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			limit, limited, err := client.RateLimitIfAny(context.Background())

			require.ErrorContains(t, err, "github.com answered 500: Server Error")
			require.False(t, limited)
			require.Zero(t, limit)
		})
	})

	t.Run("rate limit refusal", func(t *testing.T) {
		rateLimitURL := "https://api.github.com/rate_limit"
		reset := time.Now().Add(30 * time.Minute).Truncate(time.Second)
		rateLimitWith := func(remaining int) map[string]any {
			return map[string]any{"resources": map[string]any{"core": map[string]any{"limit": 5000, "remaining": remaining, "reset": reset.Unix()}}}
		}

		t.Run("with more calls left than the unused share of the limit, there is no refusal", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(rateLimitURL, rateLimitWith(2501), nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			err = client.RefusalForUnusedShare(context.Background(), 0.5)

			require.NoError(t, err)
			require.Equal(t, []string{rateLimitURL}, gitHub.requests)
		})

		t.Run("with the calls left at the unused share of the limit, it is a refusal until the reset", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(rateLimitURL, rateLimitWith(2500), nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			err = client.RefusalForUnusedShare(context.Background(), 0.5)

			refusal, refused := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, refused)
			require.True(t, reset.Equal(refusal.Until))
			require.ErrorContains(t, err, "the 50% of its rate limit that the board leaves to the other users of the token")
		})

		t.Run("a GitHub Enterprise Server with no rate limit, which answers 404, gives no refusal", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			err = client.RefusalForUnusedShare(context.Background(), 0.5)

			require.NoError(t, err)
			require.Equal(t, []string{rateLimitURL}, gitHub.requests)
		})

		t.Run("any other failed read of the rate limit gives its error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(rateLimitURL, http.StatusInternalServerError, "server_error.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			err = client.RefusalForUnusedShare(context.Background(), 0.5)

			require.ErrorContains(t, err, "github.com answered 500: Server Error")
			_, refused := errors.AsType[*github.RateLimitRefusal](err)
			require.False(t, refused)
		})
	})

	t.Run("counted calls", func(t *testing.T) {
		t.Run("are the answers of GitHub that count against the rate limit: each page of a list and each refusal, but no answer of 304 and no read of the rate limit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answer(jobsURL(30433650), http.StatusOK, "jobs_30433650_page_1.json", http.Header{
					"Link": {`<https://api.github.com/repositories/1010101/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100>; rel="next"`},
				}).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650/jobs?filter=latest&page=2&per_page=100", http.StatusOK, "jobs_30433650_page_2.json", nil).
				answerNotChanged("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs?per_page=100", `W/"7c41d0e2"`).
				answer("https://api.github.com/repos/hpcsc/gh-pipeline", http.StatusNotFound, "not_found.json", nil).
				answer("https://api.github.com/rate_limit", http.StatusOK, "rate_limit_of_the_token.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.Jobs(context.Background(), 30433650)
			require.NoError(t, err)
			_, _, err = client.NewestRunsIfChanged(context.Background(), `W/"7c41d0e2"`)
			require.ErrorIs(t, err, github.ErrNotChanged)
			_, err = client.DefaultBranch(context.Background())
			require.ErrorIs(t, err, github.ErrNotFound)
			_, err = client.RateLimit(context.Background())
			require.NoError(t, err)

			require.Equal(t, 3, client.CallsCountedSoFar())
		})

		t.Run("a read of a repository named rate_limit counts, because only GET /rate_limit itself counts against no limit", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/rate_limit", http.StatusOK, "repository.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "rate_limit")
			require.NoError(t, err)

			_, err = client.DefaultBranch(context.Background())

			require.NoError(t, err)
			require.Equal(t, 1, client.CallsCountedSoFar())
		})

		t.Run("a read of the rate limit of a GitHub Enterprise Server counts no call", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://ghe.example.com/api/v3/rate_limit", http.StatusOK, "rate_limit_of_the_token.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "ghe.example.com", "octo-org", "payments")
			require.NoError(t, err)

			_, err = client.RateLimit(context.Background())

			require.NoError(t, err)
			require.Zero(t, client.CallsCountedSoFar())
		})

		t.Run("a request that does not reach GitHub counts no call", func(t *testing.T) {
			client, err := github.NewClient(&http.Client{Transport: failedConnection{}}, "github.com", "hpcsc", "gh-pipeline")
			require.NoError(t, err)

			_, err = client.DefaultBranch(context.Background())

			require.ErrorContains(t, err, "connection refused")
			require.Zero(t, client.CallsCountedSoFar())
		})

		t.Run("a client made from an HTTP client with no transport sends its requests through the default transport of Go, and counts them", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer("https://api.github.com/repos/octo-org/payments", http.StatusOK, "repository.json", nil)
			useDefaultTransport(t, gitHub)
			client, err := github.NewClient(&http.Client{}, "github.com", "octo-org", "payments")
			require.NoError(t, err)

			branch, err := client.DefaultBranch(context.Background())

			require.NoError(t, err)
			require.Equal(t, "trunk", branch)
			require.Equal(t, 1, client.CallsCountedSoFar())
		})
	})

	environmentsURL := "https://api.github.com/repos/octo-org/payments/environments?per_page=100"
	deploymentsURL := "https://api.github.com/repos/octo-org/payments/deployments?per_page=100"
	statusesURL := "https://api.github.com/repos/octo-org/payments/deployments/1803/statuses?per_page=1"
	jobURL := "https://api.github.com/repos/octo-org/payments/actions/jobs/86201103"
	productionDeployment := pipeline.Deployment{
		ID:          1803,
		Environment: "production",
		SHA:         "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d",
		Ref:         "main",
		CreatedAt:   time.Date(2026, 11, 20, 9, 31, 0, 0, time.UTC),
	}

	t.Run("environments", func(t *testing.T) {
		t.Run("gives the name of each environment that GitHub lists for the repository, over every page of 100", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(environmentsURL, map[string]any{
					"total_count":  3,
					"environments": []map[string]any{{"id": 161088068, "name": "production"}, {"id": 161088069, "name": "staging"}},
				}, http.Header{"Link": {`<https://api.github.com/repositories/2020202/environments?page=2&per_page=100>; rel="next"`}}).
				answerJSON("https://api.github.com/repos/octo-org/payments/environments?page=2&per_page=100", map[string]any{
					"total_count":  3,
					"environments": []map[string]any{{"id": 161088070, "name": "Production EU"}},
				}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			environments, err := client.Environments(context.Background())

			require.NoError(t, err)
			require.Equal(t, []string{"production", "staging", "Production EU"}, environments)
		})

		t.Run("a repository whose plan has no environments, which GitHub answers with 404, gives no environment and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(environmentsURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			environments, err := client.Environments(context.Background())

			require.NoError(t, err)
			require.Empty(t, environments)
		})

		t.Run("a 403 that is not a rate limit, such as a token with no permission to read the environments, gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[environmentsURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by personal access token"}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			environments, err := client.Environments(context.Background())

			require.Empty(t, environments)
			require.ErrorIs(t, err, github.ErrForbidden)
			require.ErrorContains(t, err, "Resource not accessible by personal access token")
		})
	})

	t.Run("deployments if changed", func(t *testing.T) {
		t.Run("gives the 100 newest deployments of the repository in one read, newest first, each with its ID, its environment, its SHA, its creation time and its ref, with the ETag of the answer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(deploymentsURL, []map[string]any{
				{"id": 1803, "environment": "production", "sha": "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", "ref": "main", "created_at": "2026-11-20T09:31:00Z"},
				{"id": 1802, "environment": "staging", "sha": "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", "ref": "refs/heads/release/1.2", "created_at": "2026-11-20T09:12:00Z"},
				{"id": 1801, "environment": "production", "sha": "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", "ref": "v1.4.0", "created_at": "2026-11-19T16:45:00Z"},
			}, http.Header{
				"Etag": {`W/"5d1f0a7c"`},
				"Link": {`<https://api.github.com/repositories/2020202/deployments?page=2&per_page=100>; rel="next"`},
			})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, etag, err := client.DeploymentsIfChanged(context.Background(), "", "")

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				productionDeployment,
				{ID: 1802, Environment: "staging", SHA: "4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b", Ref: "release/1.2", CreatedAt: time.Date(2026, 11, 20, 9, 12, 0, 0, time.UTC)},
				{ID: 1801, Environment: "production", SHA: "7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b", Ref: "v1.4.0", CreatedAt: time.Date(2026, 11, 19, 16, 45, 0, 0, time.UTC)},
			}, deployments)
			require.Equal(t, `W/"5d1f0a7c"`, etag)
			require.Equal(t, []string{deploymentsURL}, gitHub.requests)
			require.Empty(t, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("gives the 100 newest deployments of the environment that the call names", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON("https://api.github.com/repos/octo-org/payments/deployments?environment=Production+EU&per_page=100", []map[string]any{
				{"id": 1804, "environment": "Production EU", "sha": "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", "ref": "main", "created_at": "2026-11-20T09:40:00Z"},
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, _, err := client.DeploymentsIfChanged(context.Background(), "Production EU", "")

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{
				{ID: 1804, Environment: "Production EU", SHA: "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", Ref: "main", CreatedAt: time.Date(2026, 11, 20, 9, 40, 0, 0, time.UTC)},
			}, deployments)
		})

		t.Run("with the ETag of the answer before, a read sends it in If-None-Match and gives the new answer with its ETag", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(deploymentsURL, []map[string]any{
				{"id": 1803, "environment": "production", "sha": "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", "ref": "main", "created_at": "2026-11-20T09:31:00Z"},
			}, http.Header{"Etag": {`W/"5d1f0a7c"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, etag, err := client.DeploymentsIfChanged(context.Background(), "", `W/"0b7e44d2"`)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Deployment{productionDeployment}, deployments)
			require.Equal(t, `W/"5d1f0a7c"`, etag)
			require.Equal(t, []string{`W/"0b7e44d2"`}, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("with the ETag of an answer before that did not change, which GitHub answers with 304, a read gives ErrNotChanged and no deployment", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerNotChanged(deploymentsURL, `W/"5d1f0a7c"`)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, etag, err := client.DeploymentsIfChanged(context.Background(), "", `W/"5d1f0a7c"`)

			require.ErrorIs(t, err, github.ErrNotChanged)
			require.Empty(t, deployments)
			require.Empty(t, etag)
		})

		t.Run("a read that GitHub answers with 404 gives no deployment and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(deploymentsURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, _, err := client.DeploymentsIfChanged(context.Background(), "", "")

			require.NoError(t, err)
			require.Empty(t, deployments)
		})

		t.Run("a 403 that is not a rate limit gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[deploymentsURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by personal access token"}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployments, _, err := client.DeploymentsIfChanged(context.Background(), "", "")

			require.Empty(t, deployments)
			require.ErrorIs(t, err, github.ErrForbidden)
		})
	})

	t.Run("deployment status if changed", func(t *testing.T) {
		t.Run("gives the deployment with the newest status that GitHub lists for it, its state, its ID, its creation time and the job that its log_url names, from a read of one status, with the ETag of the answer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(statusesURL, []map[string]any{
				{
					"id": 52004417, "state": "success", "created_at": "2026-11-20T09:36:12Z",
					"log_url":    "https://github.com/octo-org/payments/actions/runs/30433650/job/86201103",
					"target_url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201103",
				},
			}, http.Header{"Etag": {`W/"a3c90e15"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployment, found, etag, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, "")

			require.NoError(t, err)
			require.True(t, found)
			withStatus := productionDeployment
			withStatus.Status = "success"
			withStatus.StatusID = 52004417
			withStatus.StatusAt = time.Date(2026, 11, 20, 9, 36, 12, 0, time.UTC)
			withStatus.JobID = 86201103
			require.Equal(t, withStatus, deployment)
			require.Equal(t, `W/"a3c90e15"`, etag)
			require.Equal(t, []string{statusesURL}, gitHub.requests)
			require.Empty(t, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("a deployment with no status gives found = false and the deployment with no status", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(statusesURL, []map[string]any{}, http.Header{"Etag": {`W/"a3c90e15"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployment, found, etag, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, "")

			require.NoError(t, err)
			require.False(t, found)
			require.Equal(t, productionDeployment, deployment)
			require.Equal(t, `W/"a3c90e15"`, etag)
		})

		t.Run("with the ETag of the answer before, a read sends it in If-None-Match", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(statusesURL, []map[string]any{
				{"id": 52004417, "state": "failure", "created_at": "2026-11-20T09:36:12Z"},
			}, http.Header{"Etag": {`W/"a3c90e15"`}})
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			deployment, found, _, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, `W/"77b1d0c3"`)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, "failure", deployment.Status)
			require.Equal(t, []string{`W/"77b1d0c3"`}, gitHub.headers[0].Values("If-None-Match"))
		})

		t.Run("with the ETag of an answer before that did not change, which GitHub answers with 304, a read gives ErrNotChanged", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerNotChanged(statusesURL, `W/"a3c90e15"`)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			_, found, etag, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, `W/"a3c90e15"`)

			require.ErrorIs(t, err, github.ErrNotChanged)
			require.False(t, found)
			require.Empty(t, etag)
		})

		t.Run("a deployment that GitHub answers with 404 gives ErrNotFound", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(statusesURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			_, found, _, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, "")

			require.ErrorIs(t, err, github.ErrNotFound)
			require.False(t, found)
		})
	})

	t.Run("job", func(t *testing.T) {
		t.Run("gives one job of the repository by its ID, with its name, its state, its creation time, the ID of its run and the attempt of its run", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobURL, map[string]any{
				"id": 86201103, "run_id": 30433650, "run_attempt": 2, "name": "Deploy invoices to workers",
				"head_sha": "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d", "status": "completed", "conclusion": "success",
				"created_at": "2026-11-20T09:31:04Z", "started_at": "2026-11-20T09:31:11Z", "completed_at": "2026-11-20T09:36:12Z",
			}, nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			job, found, err := client.Job(context.Background(), 86201103)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.JobChange{
				RunID:      30433650,
				RunAttempt: 2,
				Job: pipeline.Job{
					ID: 86201103, Name: "Deploy invoices to workers", Status: "completed", Conclusion: "success",
					CreatedAt: time.Date(2026, 11, 20, 9, 31, 4, 0, time.UTC),
					StartedAt: time.Date(2026, 11, 20, 9, 31, 11, 0, time.UTC), EndedAt: time.Date(2026, 11, 20, 9, 36, 12, 0, time.UTC),
				},
			}, job)
			require.Equal(t, []string{jobURL}, gitHub.requests)
		})

		t.Run("gives a completed job its failed step and the count of its steps", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(jobURL, jobWithStepsJSON(86201103, "Deploy invoices to workers", "completed", "failure",
				stepJSON(1, "Set up job", "completed", "success"),
				stepJSON(2, "Run ./deploy invoices", "completed", "failure"),
				stepJSON(3, "Complete job", "completed", "success"),
			), nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			job, found, err := client.Job(context.Background(), 86201103)

			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, github.JobChange{
				RunID:      30433650,
				RunAttempt: 1,
				Job: pipeline.Job{
					ID: 86201103, Name: "Deploy invoices to workers", Status: "completed", Conclusion: "failure",
					FailedStep: pipeline.Step{Number: 2, Name: "Run ./deploy invoices"}, StepCount: 3,
				},
			}, job)
		})

		t.Run("a job that GitHub answers with 404 gives found = false and no error", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(jobURL, http.StatusNotFound, "not_found.json", nil)
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			job, found, err := client.Job(context.Background(), 86201103)

			require.NoError(t, err)
			require.False(t, found)
			require.Empty(t, job)
		})

		t.Run("a 403 that is not a rate limit gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[jobURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by integration"}`)}
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)

			job, found, err := client.Job(context.Background(), 86201103)

			require.ErrorIs(t, err, github.ErrForbidden)
			require.False(t, found)
			require.Empty(t, job)
		})
	})

	t.Run("error annotations", func(t *testing.T) {
		annotationsURL := "https://api.github.com/repos/octo-org/payments/check-runs/86201103/annotations?per_page=100"
		withNoFile := func(level, message string) map[string]any {
			return map[string]any{
				"path": ".github", "blob_href": "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/.github",
				"start_line": 371, "end_line": 371, "start_column": nil, "end_column": nil,
				"annotation_level": level, "title": "", "message": message, "raw_details": "",
			}
		}
		errorAnnotationsWith := func(t *testing.T, gitHub *fakeGitHub) (pipeline.JobAnnotations, *github.Client, error) {
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)
			annotations, err := client.ErrorAnnotations(context.Background(), 86201103)
			return annotations, client, err
		}

		t.Run("gives only the annotations of the level failure of the check run of the job, in the order of GitHub, at a cost of one call", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(annotationsURL, []map[string]any{
				withNoFile("failure", "undefined: depguard (typecheck)"),
				withNoFile("notice", "1 issue was found"),
				withNoFile("failure", "Process completed with exit code 1."),
				withNoFile("warning", "Node.js 16 actions are deprecated."),
				withNoFile("failure", "missing return (typecheck)"),
			}, nil)

			annotations, client, err := errorAnnotationsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, pipeline.JobAnnotations{
				JobID: 86201103,
				Annotations: []pipeline.Annotation{
					{Message: "undefined: depguard (typecheck)"},
					{Message: "Process completed with exit code 1."},
					{Message: "missing return (typecheck)"},
				},
			}, annotations)
			require.Equal(t, []string{annotationsURL}, gitHub.requests)
			require.Equal(t, 1, client.CallsCountedSoFar())
		})

		t.Run("gives the first 10 error annotations in the order of GitHub and the count of the other error annotations of the answer", func(t *testing.T) {
			for _, given := range []struct {
				name     string
				failures int
				kept     int
				more     int
			}{
				{name: "13 error annotations give 10 and the count 3", failures: 13, kept: 10, more: 3},
				{name: "4 error annotations give 4 and the count 0", failures: 4, kept: 4, more: 0},
			} {
				t.Run(given.name, func(t *testing.T) {
					listed := []map[string]any{withNoFile("notice", "1 issue was found")}
					var kept []pipeline.Annotation
					for n := 1; n <= given.failures; n++ {
						listed = append(listed, withNoFile("failure", fmt.Sprintf("test %d failed", n)), withNoFile("warning", "Node.js 16 actions are deprecated."))
						if n <= given.kept {
							kept = append(kept, pipeline.Annotation{Message: fmt.Sprintf("test %d failed", n)})
						}
					}
					gitHub := newFakeGitHub(t).answerJSON(annotationsURL, listed, nil)

					annotations, _, err := errorAnnotationsWith(t, gitHub)

					require.NoError(t, err)
					require.Equal(t, pipeline.JobAnnotations{JobID: 86201103, Annotations: kept, More: given.more}, annotations)
				})
			}
		})

		t.Run("an annotation whose path is not .github names a file, also a file under .github/: it gives the path, the start line, and its address on GitHub at the start line", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(annotationsURL, []map[string]any{
				{
					"path": "internal/invoices/retry.go", "blob_href": "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/internal/invoices/retry.go",
					"start_line": 43, "end_line": 47, "start_column": 2, "end_column": 10,
					"annotation_level": "failure", "title": "typecheck", "message": "undefined: backoff (typecheck)", "raw_details": "exit status 1",
				},
				{
					"path": ".github/workflows/ci.yml", "blob_href": "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/.github/workflows/ci.yml",
					"start_line": 12, "end_line": 12, "annotation_level": "failure", "message": "Unexpected value 'runs-on'",
				},
			}, nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, pipeline.JobAnnotations{
				JobID: 86201103,
				Annotations: []pipeline.Annotation{{
					Message: "undefined: backoff (typecheck)",
					Path:    "internal/invoices/retry.go",
					Line:    43,
					URL:     "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/internal/invoices/retry.go#L43",
				}, {
					Message: "Unexpected value 'runs-on'",
					Path:    ".github/workflows/ci.yml",
					Line:    12,
					URL:     "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/.github/workflows/ci.yml#L12",
				}},
			}, annotations)
		})

		t.Run("an annotation with the path .github names no file: it gives its message, and no path, no line and no address", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(annotationsURL, []map[string]any{withNoFile("failure", "Process completed with exit code 1.")}, nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, pipeline.JobAnnotations{
				JobID:       86201103,
				Annotations: []pipeline.Annotation{{Message: "Process completed with exit code 1."}},
			}, annotations)
		})

		t.Run("each message and each path is cut to its first 1,000 characters, by character and not by byte", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(annotationsURL, []map[string]any{{
				"path": strings.Repeat("ü", 1000) + "/retry.go", "blob_href": "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/retry.go",
				"start_line": 12, "end_line": 12, "annotation_level": "failure", "message": strings.Repeat("→", 1000) + " and the rest",
			}}, nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, pipeline.JobAnnotations{
				JobID: 86201103,
				Annotations: []pipeline.Annotation{{
					Message: strings.Repeat("→", 1000),
					Path:    strings.Repeat("ü", 1000),
					Line:    12,
					URL:     "https://github.com/octo-org/payments/blob/9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d/retry.go#L12",
				}},
			}, annotations)
		})

		t.Run("an answer with no annotation gives no error annotation and the count 0", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(annotationsURL, []map[string]any{}, nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, pipeline.JobAnnotations{JobID: 86201103}, annotations)
		})

		t.Run("a refusal for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(annotationsURL, http.StatusForbidden, "rate_limit.json", http.Header{
				"X-Ratelimit-Limit":     {"5000"},
				"X-Ratelimit-Remaining": {"0"},
				"X-Ratelimit-Reset":     {"1795588200"},
			})

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.Empty(t, annotations)
			refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
			require.True(t, limited)
			require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
		})

		t.Run("a token that GitHub refuses gives ErrTokenRefused", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(annotationsURL, http.StatusUnauthorized, "bad_credentials.json", nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.Empty(t, annotations)
			require.ErrorIs(t, err, github.ErrTokenRefused)
		})

		t.Run("a 403 that is not a rate limit, as GitHub gives an App with no Checks permission on a private repository, gives ErrForbidden", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[annotationsURL] = answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by integration"}`)}

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.Empty(t, annotations)
			require.ErrorIs(t, err, github.ErrForbidden)
		})

		t.Run("a check run that GitHub answers with 404 gives ErrNotFound", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(annotationsURL, http.StatusNotFound, "not_found.json", nil)

			annotations, _, err := errorAnnotationsWith(t, gitHub)

			require.Empty(t, annotations)
			require.ErrorIs(t, err, github.ErrNotFound)
		})
	})

	t.Run("refusals of the reads of the deployments", func(t *testing.T) {
		reads := []struct {
			name string
			url  string
			read func(client *github.Client) (any, error)
		}{
			{
				name: "the environments", url: environmentsURL,
				read: func(client *github.Client) (any, error) {
					return client.Environments(context.Background())
				},
			},
			{
				name: "the deployments", url: deploymentsURL,
				read: func(client *github.Client) (any, error) {
					deployments, _, err := client.DeploymentsIfChanged(context.Background(), "", "")
					return deployments, err
				},
			},
			{
				name: "the status of a deployment", url: statusesURL,
				read: func(client *github.Client) (any, error) {
					deployment, _, _, err := client.DeploymentStatusIfChanged(context.Background(), productionDeployment, "")
					return deployment, err
				},
			},
			{
				name: "the job of a deployment", url: jobURL,
				read: func(client *github.Client) (any, error) {
					job, _, err := client.Job(context.Background(), 86201103)
					return job, err
				},
			},
		}
		for _, read := range reads {
			t.Run("a refusal of "+read.name+" for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusForbidden, "rate_limit.json", http.Header{
					"X-Ratelimit-Limit":     {"5000"},
					"X-Ratelimit-Remaining": {"0"},
					"X-Ratelimit-Reset":     {"1795588200"},
				})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
				require.NoError(t, err)

				value, err := read.read(client)

				require.Empty(t, value)
				refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
				require.True(t, limited)
				require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
			})

			t.Run("a token that GitHub refuses for "+read.name+" gives ErrTokenRefused", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusUnauthorized, "bad_credentials.json", nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
				require.NoError(t, err)

				value, err := read.read(client)

				require.Empty(t, value)
				require.ErrorIs(t, err, github.ErrTokenRefused)
			})
		}
	})

	t.Run("approvals", func(t *testing.T) {
		const sha = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d"
		pendingURL := "https://api.github.com/repos/octo-org/payments/actions/runs/30433650/pending_deployments"
		reviewsURL := "https://api.github.com/repos/octo-org/payments/actions/runs/30433650/approvals"
		deploymentsOf := func(environment string) string {
			return "https://api.github.com/repos/octo-org/payments/deployments?environment=" + url.QueryEscape(environment) + "&per_page=1&sha=" + sha
		}
		statusesOf := func(deploymentID int) string {
			return fmt.Sprintf("https://api.github.com/repos/octo-org/payments/deployments/%d/statuses?per_page=100", deploymentID)
		}
		status := func(state, createdAt string, runID, jobID int) map[string]any {
			return map[string]any{
				"state": state, "created_at": createdAt,
				"log_url": fmt.Sprintf("https://github.com/octo-org/payments/actions/runs/%d/job/%d", runID, jobID),
			}
		}
		review := func(state, login string, comment any, environments ...string) map[string]any {
			var named []map[string]any
			for _, environment := range environments {
				named = append(named, map[string]any{"id": 161088068, "name": environment})
			}
			return map[string]any{"state": state, "comment": comment, "user": map[string]any{"login": login, "id": 583231}, "environments": named}
		}
		approvalsWith := func(t *testing.T, gitHub *fakeGitHub) ([]pipeline.Approval, *github.Client, error) {
			client, err := github.NewClient(gitHub.httpClient(), "github.com", "octo-org", "payments")
			require.NoError(t, err)
			approvals, err := client.Approvals(context.Background(), 30433650, sha)
			return approvals, client, err
		}

		t.Run("each environment of the pending list gives an approval with its reviewers in the order of GitHub, a person by login and a team by name, and an environment with no reviewer gives an approval with no reviewer", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(pendingURL, []map[string]any{
					{
						"environment": map[string]any{"id": 161088068, "name": "production"}, "wait_timer": 0, "current_user_can_approve": false,
						"reviewers": []map[string]any{
							{"type": "User", "reviewer": map[string]any{"login": "hubot", "id": 583232}},
							{"type": "Team", "reviewer": map[string]any{"id": 2214, "name": "Release Managers", "slug": "release-managers"}},
							{"type": "User", "reviewer": map[string]any{"login": "octocat", "id": 583231}},
						},
					},
					{"environment": map[string]any{"id": 161088069, "name": "staging"}, "wait_timer": 0, "reviewers": []map[string]any{}},
				}, nil).
				answerJSON(reviewsURL, []map[string]any{}, nil)

			approvals, _, err := approvalsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Approval{
				{Environment: "production", Reviewers: []pipeline.Reviewer{{Name: "hubot"}, {Name: "Release Managers", Team: true}, {Name: "octocat"}}},
				{Environment: "staging"},
			}, approvals)
		})

		t.Run("a run with no pending environment and no review gives no approval, at a cost of 2 calls", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(pendingURL, []map[string]any{}, nil).answerJSON(reviewsURL, []map[string]any{}, nil)

			approvals, client, err := approvalsWith(t, gitHub)

			require.NoError(t, err)
			require.Empty(t, approvals)
			require.Equal(t, 2, client.CallsCountedSoFar())
		})

		t.Run("each review gives each environment that it names its review, approved or rejected, with the login of its user, its comment, empty when GitHub gives none, and the time of the first status after waiting of the deployment of the environment", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(pendingURL, []map[string]any{}, nil).
				answerJSON(reviewsURL, []map[string]any{
					review("approved", "octocat", "Ship it", "production", "production-eu"),
					review("rejected", "hubot", nil, "staging"),
				}, nil).
				answerJSON(deploymentsOf("production"), []map[string]any{{"id": 1803, "environment": "production", "sha": sha}}, nil).
				answerJSON(statusesOf(1803), []map[string]any{
					status("in_progress", "2026-11-20T09:38:27Z", 30433650, 86201103),
					status("queued", "2026-11-20T09:38:25Z", 30433650, 86201103),
					status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201103),
				}, nil).
				answerJSON(deploymentsOf("production-eu"), []map[string]any{{"id": 1804, "environment": "production-eu", "sha": sha}}, nil).
				answerJSON(statusesOf(1804), []map[string]any{
					status("queued", "2026-11-20T09:38:26Z", 30433650, 86201104),
					status("waiting", "2026-11-20T09:31:05Z", 30433650, 86201104),
				}, nil).
				answerJSON(deploymentsOf("staging"), []map[string]any{{"id": 1805, "environment": "staging", "sha": sha}}, nil).
				answerJSON(statusesOf(1805), []map[string]any{
					status("failure", "2026-11-20T09:35:40Z", 30433650, 86201105),
					status("waiting", "2026-11-20T09:31:06Z", 30433650, 86201105),
				}, nil)

			approvals, client, err := approvalsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Approval{
				{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)}},
				{Environment: "production-eu", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 26, 0, time.UTC)}},
				{Environment: "staging", Review: &pipeline.Review{Approved: false, ReviewedBy: "hubot", ReviewedAt: time.Date(2026, 11, 20, 9, 35, 40, 0, time.UTC)}},
			}, approvals)
			require.Equal(t, 8, client.CallsCountedSoFar())
		})

		t.Run("an environment that two reviews name takes the review that GitHub lists first", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(pendingURL, []map[string]any{}, nil).
				answerJSON(reviewsURL, []map[string]any{
					review("approved", "octocat", "The fix is in", "production"),
					review("rejected", "hubot", "Not during the freeze", "production"),
				}, nil).
				answerJSON(deploymentsOf("production"), []map[string]any{{"id": 1803, "environment": "production", "sha": sha}}, nil).
				answerJSON(statusesOf(1803), []map[string]any{
					status("queued", "2026-11-20T09:38:25Z", 30433650, 86201103),
					status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201103),
				}, nil)

			approvals, _, err := approvalsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Approval{
				{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "The fix is in", ReviewedAt: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC)}},
			}, approvals)
		})

		t.Run("an environment of the pending list takes no review, also when an earlier review of the run names it with another case, and the pending environments come before the reviewed ones", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(pendingURL, []map[string]any{
					{"environment": map[string]any{"id": 161088068, "name": "Production"}, "reviewers": []map[string]any{
						{"type": "User", "reviewer": map[string]any{"login": "octocat", "id": 583231}},
					}},
				}, nil).
				answerJSON(reviewsURL, []map[string]any{
					review("approved", "hubot", "Staging looks fine", "staging"),
					review("rejected", "hubot", "Not during the freeze", "production"),
				}, nil).
				answerJSON(deploymentsOf("staging"), []map[string]any{}, nil)

			approvals, _, err := approvalsWith(t, gitHub)

			require.NoError(t, err)
			require.Equal(t, []pipeline.Approval{
				{Environment: "Production", Reviewers: []pipeline.Reviewer{{Name: "octocat"}}},
				{Environment: "staging", Review: &pipeline.Review{Approved: true, ReviewedBy: "hubot", Comment: "Staging looks fine"}},
			}, approvals)
		})

		t.Run("time of a review", func(t *testing.T) {
			for _, deployment := range []struct {
				name     string
				statuses []map[string]any
				at       time.Time
			}{
				{
					name: "the time of a review is the creation time of the first status after the last waiting status of the deployment",
					statuses: []map[string]any{
						{"state": "inactive", "created_at": "2026-11-20T11:02:00Z"},
						status("success", "2026-11-20T09:45:10Z", 30433650, 86201190),
						status("queued", "2026-11-20T09:38:25Z", 30433650, 86201190),
						status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201190),
						status("error", "2026-11-20T09:20:00Z", 30433650, 86201103),
						status("waiting", "2026-11-20T09:12:00Z", 30433650, 86201103),
					},
					at: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC),
				},
				{
					name: "a deployment whose statuses name a job of the run in target_url alone gives the time",
					statuses: []map[string]any{
						{"state": "queued", "created_at": "2026-11-20T09:38:25Z", "target_url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201103"},
						{"state": "waiting", "created_at": "2026-11-20T09:31:04Z", "target_url": "https://github.com/octo-org/payments/actions/runs/30433650/job/86201103"},
					},
					at: time.Date(2026, 11, 20, 9, 38, 25, 0, time.UTC),
				},
				{
					name: "a deployment whose newest status is waiting gives no time",
					statuses: []map[string]any{
						status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201103),
					},
				},
				{
					name: "a deployment with no waiting status gives no time",
					statuses: []map[string]any{
						status("success", "2026-11-20T09:36:12Z", 30433650, 86201103),
						status("in_progress", "2026-11-20T09:31:11Z", 30433650, 86201103),
					},
				},
				{
					name: "the newest deployment of the environment on the commit, whose statuses name a job of another run, gives no time",
					statuses: []map[string]any{
						status("queued", "2026-11-20T09:38:25Z", 30433702, 86201301),
						status("waiting", "2026-11-20T09:31:04Z", 30433702, 86201301),
					},
				},
			} {
				t.Run(deployment.name, func(t *testing.T) {
					gitHub := newFakeGitHub(t).
						answerJSON(pendingURL, []map[string]any{}, nil).
						answerJSON(reviewsURL, []map[string]any{review("approved", "octocat", "Ship it", "production")}, nil).
						answerJSON(deploymentsOf("production"), []map[string]any{{"id": 1803, "environment": "production", "sha": sha}}, nil).
						answerJSON(statusesOf(1803), deployment.statuses, nil)

					approvals, _, err := approvalsWith(t, gitHub)

					require.NoError(t, err)
					require.Equal(t, []pipeline.Approval{
						{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it", ReviewedAt: deployment.at}},
					}, approvals)
				})
			}

			t.Run("an environment with no deployment on the commit of the run gives its review no time", func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answerJSON(pendingURL, []map[string]any{}, nil).
					answerJSON(reviewsURL, []map[string]any{review("approved", "octocat", "Ship it", "production")}, nil).
					answerJSON(deploymentsOf("production"), []map[string]any{}, nil)

				approvals, client, err := approvalsWith(t, gitHub)

				require.NoError(t, err)
				require.Equal(t, []pipeline.Approval{
					{Environment: "production", Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it"}},
				}, approvals)
				require.Equal(t, 3, client.CallsCountedSoFar())
			})

			t.Run("at most 10 environments get the time of their review in one read, in the order of the reviews, and the review of any other environment has no time", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerJSON(pendingURL, []map[string]any{}, nil)
				var reviews []map[string]any
				var want []pipeline.Approval
				for i := 1; i <= 11; i++ {
					environment := fmt.Sprintf("region-%02d", i)
					reviews = append(reviews, review("approved", "octocat", "Ship it", environment))
					approval := pipeline.Approval{Environment: environment, Review: &pipeline.Review{Approved: true, ReviewedBy: "octocat", Comment: "Ship it"}}
					if i <= 10 {
						gitHub.answerJSON(deploymentsOf(environment), []map[string]any{{"id": 1800 + i, "environment": environment, "sha": sha}}, nil).
							answerJSON(statusesOf(1800+i), []map[string]any{
								status("queued", fmt.Sprintf("2026-11-20T09:38:%02dZ", i), 30433650, 86201100+i),
								status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201100+i),
							}, nil)
						approval.Review.ReviewedAt = time.Date(2026, 11, 20, 9, 38, i, 0, time.UTC)
					}
					want = append(want, approval)
				}
				gitHub.answerJSON(reviewsURL, reviews, nil)

				approvals, client, err := approvalsWith(t, gitHub)

				require.NoError(t, err)
				require.Equal(t, want, approvals)
				require.Equal(t, 22, client.CallsCountedSoFar())
			})

			t.Run("the client reads the deployments of at most 8 reviewed environments at the same time", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerJSON(pendingURL, []map[string]any{}, nil)
				var reviews []map[string]any
				for i := 1; i <= 10; i++ {
					environment := fmt.Sprintf("region-%02d", i)
					reviews = append(reviews, review("approved", "octocat", "Ship it", environment))
					gitHub.answerJSON(deploymentsOf(environment), []map[string]any{}, nil)
				}
				gitHub.answerJSON(reviewsURL, reviews, nil)
				deploymentCalls := newCallsAtOnce(gitHub, "/deployments", 10, 200*time.Millisecond)
				client, err := github.NewClient(&http.Client{Transport: deploymentCalls}, "github.com", "octo-org", "payments")
				require.NoError(t, err)

				_, err = client.Approvals(context.Background(), 30433650, sha)

				require.NoError(t, err)
				require.Equal(t, 8, deploymentCalls.mostAtOnce())
			})
		})

		t.Run("refusals", func(t *testing.T) {
			reads := []struct {
				name string
				url  string
			}{
				{name: "the pending list", url: pendingURL},
				{name: "the reviews", url: reviewsURL},
				{name: "the deployment of a reviewed environment", url: deploymentsOf("production")},
				{name: "the statuses of that deployment", url: statusesOf(1803)},
			}
			refusals := []struct {
				name   string
				answer answer
				check  func(t *testing.T, err error)
			}{
				{
					name: "for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives",
					answer: answer{status: http.StatusForbidden, file: "rate_limit.json", header: http.Header{
						"X-Ratelimit-Limit": {"5000"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"1795588200"},
					}},
					check: func(t *testing.T, err error) {
						refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
						require.True(t, limited)
						require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
					},
				},
				{
					name: "of the token gives ErrTokenRefused", answer: answer{status: http.StatusUnauthorized, file: "bad_credentials.json"},
					check: func(t *testing.T, err error) { require.ErrorIs(t, err, github.ErrTokenRefused) },
				},
				{
					name:   "with a 403 that is not a rate limit gives ErrForbidden",
					answer: answer{status: http.StatusForbidden, body: []byte(`{"message":"Resource not accessible by integration"}`)},
					check:  func(t *testing.T, err error) { require.ErrorIs(t, err, github.ErrForbidden) },
				},
				{
					name: "with a 404 gives ErrNotFound", answer: answer{status: http.StatusNotFound, file: "not_found.json"},
					check: func(t *testing.T, err error) { require.ErrorIs(t, err, github.ErrNotFound) },
				},
			}
			for _, read := range reads {
				for _, refusal := range refusals {
					t.Run("a refusal of "+read.name+" "+refusal.name, func(t *testing.T) {
						gitHub := newFakeGitHub(t).
							answerJSON(pendingURL, []map[string]any{}, nil).
							answerJSON(reviewsURL, []map[string]any{review("approved", "octocat", "Ship it", "production")}, nil).
							answerJSON(deploymentsOf("production"), []map[string]any{{"id": 1803, "environment": "production", "sha": sha}}, nil).
							answerJSON(statusesOf(1803), []map[string]any{
								status("queued", "2026-11-20T09:38:25Z", 30433650, 86201103),
								status("waiting", "2026-11-20T09:31:04Z", 30433650, 86201103),
							}, nil)
						gitHub.answers[read.url] = refusal.answer

						approvals, _, err := approvalsWith(t, gitHub)

						require.Empty(t, approvals)
						refusal.check(t, err)
					})
				}
			}
		})
	})

	t.Run("reads with the answer before", func(t *testing.T) {
		reads := []struct {
			name             string
			owner            string
			repository       string
			url              string
			file             string
			etagHeader       string
			fromAnswerBefore string
			ifNoneMatch      string
			ofAnswer         string
			read             func(client *github.Client, fromAnswerBefore string) (any, string, error)
		}{
			{
				name: "the newest runs", owner: "hpcsc", repository: "gh-pipeline", url: newestRunsURL, file: "runs_of_the_repository.json",
				etagHeader: `W/"7c41d0e2"`, fromAnswerBefore: `W/"19be04aa"`, ifNoneMatch: `W/"19be04aa"`, ofAnswer: `W/"7c41d0e2"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.NewestRunsIfChanged(context.Background(), fromAnswerBefore)
				},
			},
			{
				name: "one run", owner: "hpcsc", repository: "gh-pipeline", url: "https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/30433650", file: "run_30433650.json",
				etagHeader: `W/"5b2e9a14"`, fromAnswerBefore: `W/"c07d1e93"`, ifNoneMatch: `W/"c07d1e93"`, ofAnswer: `W/"5b2e9a14"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.RunIfChanged(context.Background(), 30433650, fromAnswerBefore)
				},
			},
			{
				name: "the jobs of a run", owner: "hpcsc", repository: "gh-pipeline", url: jobsURL(30433642), file: "jobs_30433642.json",
				etagHeader: `W/"a90c3e57"`, fromAnswerBefore: `W/"66f0b2d1"`, ifNoneMatch: `W/"66f0b2d1"`, ofAnswer: `W/"a90c3e57"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.JobsIfChanged(context.Background(), 30433642, fromAnswerBefore)
				},
			},
			{
				name: "the newest commit", owner: "hpcsc", repository: "gh-pipeline", url: "https://api.github.com/repos/hpcsc/gh-pipeline/commits/HEAD", file: "newest_commit_sha.txt",
				etagHeader: `"9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c"`, fromAnswerBefore: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", ifNoneMatch: `"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b"`, ofAnswer: "9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c",
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					sha, err := client.NewestCommitIfChanged(context.Background(), fromAnswerBefore)
					return sha, sha, err
				},
			},
			{
				name: "the runs in progress", owner: "hpcsc", repository: "gh-pipeline", url: "https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs?per_page=100&status=in_progress", file: "runs_of_the_repository.json",
				etagHeader: `W/"2d7f0c41"`, fromAnswerBefore: `W/"90ab17ce"`, ifNoneMatch: `W/"90ab17ce"`, ofAnswer: `W/"2d7f0c41"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.RunsInProgressIfChanged(context.Background(), fromAnswerBefore)
				},
			},
			{
				name: "the closed pull requests", owner: "octo-org", repository: "payments", url: closedPullRequestsURL, file: "closed_pull_requests.json",
				etagHeader: `W/"61c0e2a9"`, fromAnswerBefore: `W/"0e4d9b72"`, ifNoneMatch: `W/"0e4d9b72"`, ofAnswer: `W/"61c0e2a9"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.ClosedPullRequestsIfChanged(context.Background(), fromAnswerBefore)
				},
			},
			{
				name: "the open pull requests", owner: "octo-org", repository: "payments", url: openPullRequestsURL, file: "open_pull_requests.json",
				etagHeader: `W/"3e8a51c6"`, fromAnswerBefore: `W/"8d42f7b0"`, ifNoneMatch: `W/"8d42f7b0"`, ofAnswer: `W/"3e8a51c6"`,
				read: func(client *github.Client, fromAnswerBefore string) (any, string, error) {
					return client.OpenPullRequestsIfChanged(context.Background(), fromAnswerBefore)
				},
			},
		}
		for _, read := range reads {
			t.Run("with no answer before, a read of "+read.name+" sends no If-None-Match and gives the ETag of its answer, or for the newest commit its SHA", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusOK, read.file, http.Header{"Etag": {read.etagHeader}})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				_, ofAnswer, err := read.read(client, "")

				require.NoError(t, err)
				require.Equal(t, read.ofAnswer, ofAnswer)
				require.Empty(t, gitHub.headers[0].Values("If-None-Match"))
			})

			t.Run("with an answer before that GitHub no longer matches, a read of "+read.name+" sends its ETag, or for the newest commit its SHA, in If-None-Match and gives the new answer with its ETag or SHA", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusOK, read.file, http.Header{"Etag": {read.etagHeader}})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				value, ofAnswer, err := read.read(client, read.fromAnswerBefore)

				require.NoError(t, err)
				require.NotEmpty(t, value)
				require.Equal(t, read.ofAnswer, ofAnswer)
				require.Equal(t, []string{read.ifNoneMatch}, gitHub.headers[0].Values("If-None-Match"))
			})

			t.Run("with an answer before that did not change, which GitHub answers with 304, a read of "+read.name+" gives ErrNotChanged, no value, and no ETag or SHA", func(t *testing.T) {
				gitHub := newFakeGitHub(t).
					answer(read.url, http.StatusOK, read.file, http.Header{"Etag": {read.etagHeader}}).
					answerNotChanged(read.url, read.ifNoneMatch)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				value, ofAnswer, err := read.read(client, read.fromAnswerBefore)

				require.ErrorIs(t, err, github.ErrNotChanged)
				require.Empty(t, value)
				require.Empty(t, ofAnswer)
				require.Equal(t, []string{read.url}, gitHub.requests)
			})

			t.Run("a refusal of "+read.name+" for the rate limit tells when the limit resets", func(t *testing.T) {
				useTimeZone(t, sydney)
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusForbidden, "rate_limit.json", http.Header{
					"X-Ratelimit-Limit":     {"5000"},
					"X-Ratelimit-Remaining": {"0"},
					"X-Ratelimit-Reset":     {"1795588200"},
				})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				value, _, err := read.read(client, read.fromAnswerBefore)

				require.Empty(t, value)
				require.NotErrorIs(t, err, github.ErrNotChanged)
				require.ErrorContains(t, err, "rate limit")
				require.ErrorContains(t, err, "17:30:00 AEDT")
			})

			t.Run("a refusal of "+read.name+" for the rate limit gives a RateLimitRefusal until the time of the reset that GitHub gives", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusForbidden, "rate_limit.json", http.Header{
					"X-Ratelimit-Limit":     {"5000"},
					"X-Ratelimit-Remaining": {"0"},
					"X-Ratelimit-Reset":     {"1795588200"},
				})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				_, _, err = read.read(client, read.fromAnswerBefore)

				refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
				require.True(t, limited)
				require.Equal(t, time.Unix(1795588200, 0), refusal.Until)
			})

			t.Run("a refusal of "+read.name+" for the secondary rate limit gives a RateLimitRefusal until the end of the wait that GitHub gives", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusForbidden, "secondary_rate_limit.json", http.Header{"Retry-After": {"90"}})
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				before := time.Now()
				_, _, err = read.read(client, read.fromAnswerBefore)
				after := time.Now()

				refusal, limited := errors.AsType[*github.RateLimitRefusal](err)
				require.True(t, limited)
				require.WithinRange(t, refusal.Until, before.Add(90*time.Second), after.Add(90*time.Second))
			})

			t.Run("any other refusal of "+read.name+" gives no RateLimitRefusal", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusInternalServerError, "server_error.json", nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				_, _, err = read.read(client, read.fromAnswerBefore)

				require.ErrorContains(t, err, "500: Server Error")
				_, limited := errors.AsType[*github.RateLimitRefusal](err)
				require.False(t, limited)
			})

			t.Run("a read of "+read.name+" that GitHub answers with 404 gives ErrNotFound, with an error that names the repository, because GitHub also answers 404 for a repository that does not exist or that the token cannot read", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answer(read.url, http.StatusNotFound, "not_found.json", nil)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, read.repository)
				require.NoError(t, err)

				value, _, err := read.read(client, read.fromAnswerBefore)

				require.Empty(t, value)
				require.ErrorIs(t, err, github.ErrNotFound)
				require.ErrorContains(t, err, read.owner+"/"+read.repository+" on github.com does not exist")
			})

			t.Run("a read of "+read.name+" of a repository whose name is a parent folder sends no request and gives an error", func(t *testing.T) {
				gitHub := newFakeGitHub(t)
				client, err := github.NewClient(gitHub.httpClient(), "github.com", read.owner, "..")
				require.NoError(t, err)

				value, _, err := read.read(client, read.fromAnswerBefore)

				require.Empty(t, value)
				require.Error(t, err)
				require.Empty(t, gitHub.requests)
			})

			t.Run("a read of "+read.name+" that does not reach GitHub gives the error of the connection", func(t *testing.T) {
				client, err := github.NewClient(&http.Client{Transport: failedConnection{}}, "github.com", read.owner, read.repository)
				require.NoError(t, err)

				value, _, err := read.read(client, read.fromAnswerBefore)

				require.Empty(t, value)
				require.ErrorContains(t, err, "connection refused")
			})
		}
	})

	t.Run("new client", func(t *testing.T) {
		t.Run("a host that is not a host name gives an error that names the host", func(t *testing.T) {
			_, err := github.NewClient(newFakeGitHub(t).httpClient(), "ghe example.com", "hpcsc", "gh-pipeline")

			require.ErrorContains(t, err, "ghe example.com")
		})
	})
}

func readTestdata(t *testing.T, file string) []byte {
	content, err := os.ReadFile(filepath.Join("testdata", file))
	require.NoError(t, err)
	return content
}

func jobsURL(runID int) string {
	return fmt.Sprintf("https://api.github.com/repos/hpcsc/gh-pipeline/actions/runs/%d/jobs?filter=latest&per_page=100", runID)
}

func jobWithStepsJSON(id int, name, status, conclusion string, steps ...any) map[string]any {
	return map[string]any{
		"id": id, "run_id": 30433650, "run_attempt": 1, "name": name, "status": status, "conclusion": conclusion,
		"steps": append([]any{}, steps...),
	}
}

func stepJSON(number int, name, status, conclusion string) map[string]any {
	return map[string]any{"number": number, "name": name, "status": status, "conclusion": conclusion}
}

func jobsOfRuns(runs []pipeline.Run) map[string][]pipeline.Job {
	jobs := map[string][]pipeline.Job{}
	for _, run := range runs {
		jobs[run.WorkflowName] = run.Jobs
	}
	return jobs
}

func workflowNamesOfRuns(runs []pipeline.Run) []string {
	var names []string
	for _, run := range runs {
		names = append(names, run.WorkflowName)
	}
	return names
}

func useTimeZone(t *testing.T, zone *time.Location) {
	local := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = local })
}

func useDefaultTransport(t *testing.T, transport http.RoundTripper) {
	defaultTransport := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = defaultTransport })
}

func requireOneOf(t *testing.T, message string, texts ...string) {
	for _, text := range texts {
		if strings.Contains(message, text) {
			return
		}
	}
	require.Failf(t, "the message has none of the texts", "message: %q\ntexts: %q", message, texts)
}

type failedConnection struct{}

func (failedConnection) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp 140.82.112.6:443: connect: connection refused")
}

type answer struct {
	status int
	file   string
	body   []byte
	header http.Header
	err    error
}

type fakeGitHub struct {
	t       *testing.T
	answers map[string]answer

	mu       sync.Mutex
	requests []string
	methods  []string
	headers  []http.Header
	forms    []url.Values
	bodies   []*answerBody
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	return &fakeGitHub{t: t, answers: map[string]answer{}}
}

func (f *fakeGitHub) answer(url string, status int, file string, header http.Header) *fakeGitHub {
	f.answers[url] = answer{status: status, file: file, header: header}
	return f
}

func (f *fakeGitHub) answerNotChanged(url string, ifNoneMatch string) *fakeGitHub {
	f.answers[url+" If-None-Match "+ifNoneMatch] = answer{status: http.StatusNotModified}
	return f
}

func (f *fakeGitHub) answerFor(token string, url string, status int, file string, header http.Header) *fakeGitHub {
	f.answers[url+" Bearer "+token] = answer{status: status, file: file, header: header}
	return f
}

func (f *fakeGitHub) answerWorkflowFile(url string, content string) *fakeGitHub {
	body, err := json.Marshal(map[string]string{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
	require.NoError(f.t, err)
	f.answers[url] = answer{status: http.StatusOK, body: body}
	return f
}

func (f *fakeGitHub) answerJSON(url string, value any, header http.Header) *fakeGitHub {
	body, err := json.Marshal(value)
	require.NoError(f.t, err)
	f.answers[url] = answer{status: http.StatusOK, body: body, header: header}
	return f
}

func (f *fakeGitHub) httpClient() *http.Client {
	return &http.Client{Transport: f}
}

func (f *fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	url := req.URL.Scheme + "://" + req.URL.Host + req.URL.EscapedPath()
	if req.URL.RawQuery != "" {
		url += "?" + req.URL.RawQuery
	}
	form := f.form(req)
	f.mu.Lock()
	f.requests = append(f.requests, url)
	f.methods = append(f.methods, req.Method)
	f.headers = append(f.headers, req.Header.Clone())
	f.forms = append(f.forms, form)
	f.mu.Unlock()

	found, ok := f.answers[url+" If-None-Match "+req.Header.Get("If-None-Match")]
	if !ok {
		found, ok = f.answers[url+" "+req.Header.Get("Authorization")]
	}
	if !ok {
		found, ok = f.answers[url]
	}
	// the client can call from a goroutine of its own, where require cannot stop the test
	if !ok {
		f.t.Errorf("the fake GitHub has no answer for %s", url)
		return nil, fmt.Errorf("the fake GitHub has no answer for %s", url)
	}
	if found.err != nil {
		return nil, found.err
	}

	body := found.body
	if found.file != "" {
		var err error
		body, err = os.ReadFile(filepath.Join("testdata", found.file))
		if err != nil {
			f.t.Errorf("the fake GitHub cannot read its answer: %v", err)
			return nil, err
		}
	}

	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json; charset=utf-8")
	for name, values := range found.header {
		recorder.Header()[name] = values
	}
	recorder.WriteHeader(found.status)
	_, _ = recorder.Body.Write(body)

	response := recorder.Result()
	response.Request = req
	answered := &answerBody{Reader: strings.NewReader(recorder.Body.String())}
	f.mu.Lock()
	f.bodies = append(f.bodies, answered)
	f.mu.Unlock()
	response.Body = answered
	return response, nil
}

type callsAtOnce struct {
	base     http.RoundTripper
	pathPart string
	total    int
	hold     time.Duration

	mu      sync.Mutex
	arrived int
	held    int
	most    int
	allIn   chan struct{}
}

func newCallsAtOnce(base http.RoundTripper, pathPart string, total int, hold time.Duration) *callsAtOnce {
	return &callsAtOnce{base: base, pathPart: pathPart, total: total, hold: hold, allIn: make(chan struct{})}
}

func (c *callsAtOnce) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.Contains(req.URL.Path, c.pathPart) {
		return c.base.RoundTrip(req)
	}

	c.mu.Lock()
	c.arrived++
	c.held++
	c.most = max(c.most, c.held)
	if c.arrived == c.total {
		close(c.allIn)
	}
	c.mu.Unlock()

	select {
	case <-c.allIn:
	case <-time.After(c.hold):
	}

	c.mu.Lock()
	c.held--
	c.mu.Unlock()
	return c.base.RoundTrip(req)
}

func (c *callsAtOnce) mostAtOnce() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.most
}

func (f *fakeGitHub) openAnswers() int {
	open := 0
	for _, body := range f.bodies {
		if !body.closed {
			open++
		}
	}
	return open
}

func (f *fakeGitHub) form(req *http.Request) url.Values {
	if req.Body == nil {
		return nil
	}
	body, err := io.ReadAll(req.Body)
	require.NoError(f.t, err)
	form, err := url.ParseQuery(string(body))
	require.NoError(f.t, err)
	return form
}

type answerBody struct {
	io.Reader
	closed bool
}

func (b *answerBody) Close() error {
	b.closed = true
	return nil
}
