//go:build unit

package github_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestIfChangedTransport(t *testing.T) {
	const runsURL = "https://api.github.com/repos/octo-org/payments/actions/runs?head_sha=3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b&per_page=100"
	ciRuns := map[string]any{"total_count": 1, "workflow_runs": []map[string]any{{"id": 30433642, "name": "CI", "status": "in_progress"}}}
	ciRunsBody := `{"total_count":1,"workflow_runs":[{"id":30433642,"name":"CI","status":"in_progress"}]}`
	completedRuns := map[string]any{"total_count": 1, "workflow_runs": []map[string]any{{"id": 30433642, "name": "CI", "status": "completed"}}}
	completedRunsBody := `{"total_count":1,"workflow_runs":[{"id":30433642,"name":"CI","status":"completed"}]}`

	t.Run("ask again", func(t *testing.T) {
		t.Run("the first GET of a URL carries no If-None-Match, and the next GET of it carries the ETag of the answer 200 to the first", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}

			get(t, client, runsURL)
			get(t, client, runsURL)

			require.Equal(t, []string{"", `W/"5f3a"`}, ifNoneMatchOf(t, gitHub))
		})

		t.Run("the query is part of the URL of an answer before, so a GET of the same path with another query carries no If-None-Match", func(t *testing.T) {
			otherPage := strings.Replace(runsURL, "per_page=100", "per_page=100&page=2", 1)
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}}).
				answerJSON(otherPage, completedRuns, http.Header{"Etag": {`W/"9c1e"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}

			get(t, client, runsURL)
			get(t, client, otherPage)

			require.Equal(t, []string{"", ""}, ifNoneMatchOf(t, gitHub))
		})

		t.Run("an answer 200 with no ETag is not kept, so the next GET of its URL carries no If-None-Match", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, nil)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}

			get(t, client, runsURL)
			get(t, client, runsURL)

			require.Equal(t, []string{"", ""}, ifNoneMatchOf(t, gitHub))
		})

		t.Run("an answer 200 with no ETag to a GET that carried the ETag of an answer before drops the answer before, so the next GET carries no If-None-Match", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			gitHub.answerJSON(runsURL, completedRuns, nil)
			get(t, client, runsURL)

			get(t, client, runsURL)

			require.Equal(t, []string{"", `W/"5f3a"`, ""}, ifNoneMatchOf(t, gitHub))
		})

		t.Run("a GET of the URL of an answer before leaves the request of the caller as it was", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}}).
				answerNotChanged(runsURL, `W/"5f3a"`)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			again, err := http.NewRequest(http.MethodGet, runsURL, nil)
			require.NoError(t, err)

			response, err := client.Do(again)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())

			require.Equal(t, http.Header{}, again.Header)
		})

		t.Run("an answer 200 with an ETag whose body GitHub cuts off gives the error of the read and keeps nothing, so the next GET carries no If-None-Match", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(&cutFirstBody{base: gitHub})}

			_, err := client.Get(runsURL)
			require.ErrorContains(t, err, "connection reset by peer")
			got := get(t, client, runsURL)

			require.Equal(t, []string{"", ""}, ifNoneMatchOf(t, gitHub))
			require.Equal(t, ciRunsBody, got.body)
			require.Equal(t, 0, gitHub.openAnswers())
		})
	})

	t.Run("not changed", func(t *testing.T) {
		t.Run("an answer 304 gives the answer before with its status 200, its headers and its whole body, and the caller reads the whole body again at each answer 304", func(t *testing.T) {
			before := http.Header{"Etag": {`W/"5f3a"`}, "Link": {`<https://api.github.com/repositories/1/actions/runs?page=2>; rel="next"`}}
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, before).
				answerNotChanged(runsURL, `W/"5f3a"`)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)

			first := get(t, client, runsURL)
			second := get(t, client, runsURL)

			want := gotAnswer{status: http.StatusOK, etag: `W/"5f3a"`, link: before.Get("Link"), contentLength: int64(len(ciRunsBody)), body: ciRunsBody}
			require.Equal(t, []gotAnswer{want, want}, []gotAnswer{first, second})
		})

		t.Run("an answer 304 to a GET of a URL with no answer before passes through to the caller", func(t *testing.T) {
			gitHub := newFakeGitHub(t)
			gitHub.answers[runsURL] = answer{status: http.StatusNotModified}
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}

			got := get(t, client, runsURL)

			require.Equal(t, http.StatusNotModified, got.status)
		})

		t.Run("the body of an answer 304 is closed", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}}).
				answerNotChanged(runsURL, `W/"5f3a"`)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)

			get(t, client, runsURL)

			require.Equal(t, 0, gitHub.openAnswers())
		})

		t.Run("an answer 304 to a GET of one URL gives the answer before of that URL, not the answer of another URL", func(t *testing.T) {
			jobsURL := "https://api.github.com/repos/octo-org/payments/actions/runs/30433642/jobs?filter=latest&per_page=100"
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}}).
				answerNotChanged(runsURL, `W/"5f3a"`).
				answerJSON(jobsURL, map[string]any{"total_count": 0, "jobs": []any{}}, http.Header{"Etag": {`W/"77d0"`}}).
				answerNotChanged(jobsURL, `W/"77d0"`)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			get(t, client, jobsURL)

			runs := get(t, client, runsURL)
			jobs := get(t, client, jobsURL)

			require.Equal(t, []string{ciRunsBody, `{"jobs":[],"total_count":0}`}, []string{runs.body, jobs.body})
		})
	})

	t.Run("changed", func(t *testing.T) {
		t.Run("an answer 200 to a GET that carried the ETag of an answer before replaces the answer before and its ETag", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			gitHub.answerJSON(runsURL, completedRuns, http.Header{"Etag": {`W/"9c1e"`}})
			changed := get(t, client, runsURL)
			gitHub.answerNotChanged(runsURL, `W/"9c1e"`)

			notChanged := get(t, client, runsURL)

			require.Equal(t, []string{"", `W/"5f3a"`, `W/"9c1e"`}, ifNoneMatchOf(t, gitHub))
			require.Equal(t, []string{completedRunsBody, completedRunsBody}, []string{changed.body, notChanged.body})
		})
	})

	t.Run("refusal", func(t *testing.T) {
		refusals := []struct {
			name   string
			answer answer
			status int
			err    string
		}{
			{name: "a 404", answer: answer{status: http.StatusNotFound, body: []byte(`{"message":"Not Found"}`)}, status: http.StatusNotFound},
			{name: "a 500", answer: answer{status: http.StatusInternalServerError, body: []byte(`{"message":"Server Error"}`)}, status: http.StatusInternalServerError},
			{name: "a rate limit", answer: answer{status: http.StatusForbidden, body: []byte(`{"message":"API rate limit exceeded for user ID 1234567."}`), header: http.Header{"X-Ratelimit-Remaining": {"0"}}}, status: http.StatusForbidden},
			{name: "an error of the connection", answer: answer{err: errors.New("dial tcp 140.82.112.6:443: connect: connection refused")}, err: "connection refused"},
		}
		for _, refusal := range refusals {
			t.Run(refusal.name+" to a GET that carried the ETag of an answer before passes through to the caller, and the answer before stays for the next GET", func(t *testing.T) {
				gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
				client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
				get(t, client, runsURL)
				gitHub.answers[runsURL] = refusal.answer

				response, err := client.Get(runsURL)

				if refusal.err != "" {
					require.ErrorContains(t, err, refusal.err)
				} else {
					require.NoError(t, err)
					body, err := io.ReadAll(response.Body)
					require.NoError(t, err)
					require.NoError(t, response.Body.Close())
					require.Equal(t, []any{refusal.status, string(refusal.answer.body)}, []any{response.StatusCode, string(body)})
				}
				gitHub.answerNotChanged(runsURL, `W/"5f3a"`)
				require.Equal(t, ciRunsBody, get(t, client, runsURL).body)
				require.Equal(t, []string{"", `W/"5f3a"`, `W/"5f3a"`}, ifNoneMatchOf(t, gitHub))
			})
		}
	})

	t.Run("pass through", func(t *testing.T) {
		t.Run("a POST to the URL of an answer before carries no If-None-Match, and its answer 200 with an ETag changes no answer before", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			gitHub.answerJSON(runsURL, completedRuns, http.Header{"Etag": {`W/"9c1e"`}})
			posted, err := client.Post(runsURL, "application/json", strings.NewReader(`{}`))
			require.NoError(t, err)
			require.NoError(t, posted.Body.Close())
			gitHub.answerNotChanged(runsURL, `W/"5f3a"`)

			notChanged := get(t, client, runsURL)

			require.Equal(t, []string{"", "", `W/"5f3a"`}, ifNoneMatchOf(t, gitHub))
			require.Equal(t, ciRunsBody, notChanged.body)
		})

		t.Run("a GET that carries its own If-None-Match goes to GitHub with it, gets the answer 304 of GitHub, and changes no answer before", func(t *testing.T) {
			gitHub := newFakeGitHub(t).
				answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}}).
				answerNotChanged(runsURL, `W/"5f3a"`).
				answerNotChanged(runsURL, `W/"0b7d"`)
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			own, err := http.NewRequest(http.MethodGet, runsURL, nil)
			require.NoError(t, err)
			own.Header.Set("If-None-Match", `W/"0b7d"`)

			response, err := client.Do(own)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			notChanged := get(t, client, runsURL)

			require.Equal(t, http.StatusNotModified, response.StatusCode)
			require.Equal(t, []string{"", `W/"0b7d"`, `W/"5f3a"`}, ifNoneMatchOf(t, gitHub))
			require.Equal(t, ciRunsBody, notChanged.body)
		})

		t.Run("a GET that carries its own If-None-Match and gets an answer 200 with an ETag changes no answer before", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(runsURL, ciRuns, http.Header{"Etag": {`W/"5f3a"`}})
			client := &http.Client{Transport: github.NewIfChangedTransport(gitHub)}
			get(t, client, runsURL)
			gitHub.answerJSON(runsURL, completedRuns, http.Header{"Etag": {`W/"9c1e"`}})
			own, err := http.NewRequest(http.MethodGet, runsURL, nil)
			require.NoError(t, err)
			own.Header.Set("If-None-Match", `W/"0b7d"`)
			response, err := client.Do(own)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())

			get(t, client, runsURL)

			require.Equal(t, []string{"", `W/"0b7d"`, `W/"5f3a"`}, ifNoneMatchOf(t, gitHub))
		})
	})

	t.Run("goroutines", func(t *testing.T) {
		t.Run("GETs of many URLs from many goroutines at a time each give the answer of their URL, also when GitHub answers 304", func(t *testing.T) {
			const count = 8
			gitHub := newFakeGitHub(t)
			var urls []string
			for n := range count {
				url := fmt.Sprintf("https://api.github.com/repos/octo-org/payments/actions/runs/%d/jobs", 30433640+n)
				etag := fmt.Sprintf(`W/"%d"`, n)
				gitHub.answerJSON(url, map[string]int{"total_count": n}, http.Header{"Etag": {etag}}).answerNotChanged(url, etag)
				urls = append(urls, url)
			}
			client := &http.Client{Transport: github.NewIfChangedTransport(&oneRequestAtATime{base: gitHub})}

			bodies := make([][]string, count)
			var wg sync.WaitGroup
			for n, url := range urls {
				wg.Go(func() {
					bodies[n] = []string{get(t, client, url).body, get(t, client, url).body}
				})
			}
			wg.Wait()

			var want [][]string
			for n := range count {
				body := fmt.Sprintf(`{"total_count":%d}`, n)
				want = append(want, []string{body, body})
			}
			require.Equal(t, want, bodies)
		})
	})
}

type gotAnswer struct {
	status        int
	etag          string
	link          string
	contentLength int64
	body          string
}

func get(t *testing.T, client *http.Client, url string) gotAnswer {
	t.Helper()
	response, err := client.Get(url)
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	return gotAnswer{status: response.StatusCode, etag: response.Header.Get("ETag"), link: response.Header.Get("Link"), contentLength: response.ContentLength, body: string(body)}
}

func ifNoneMatchOf(t *testing.T, gitHub *fakeGitHub) []string {
	t.Helper()
	var sent []string
	for _, header := range gitHub.headers {
		require.NotEqual(t, []string{""}, header.Values("If-None-Match"), "a request carries an empty If-None-Match")
		sent = append(sent, header.Get("If-None-Match"))
	}
	return sent
}

type cutFirstBody struct {
	base http.RoundTripper
	cut  bool
}

func (c *cutFirstBody) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := c.base.RoundTrip(r)
	if err != nil || c.cut {
		return response, err
	}
	c.cut = true
	cutOff := io.MultiReader(io.LimitReader(response.Body, 10), iotest.ErrReader(errors.New("read tcp 140.82.112.6:443: connection reset by peer")))
	response.Body = struct {
		io.Reader
		io.Closer
	}{cutOff, response.Body}
	return response, nil
}

type oneRequestAtATime struct {
	mu   sync.Mutex
	base http.RoundTripper
}

func (o *oneRequestAtATime) RoundTrip(r *http.Request) (*http.Response, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.base.RoundTrip(r)
}
