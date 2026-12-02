//go:build unit

package github_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestReads(t *testing.T) {
	t.Run("problem", func(t *testing.T) {
		t.Run("a record with only successful reads gives no problem", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				readAnswered(t, reads, http.StatusOK)

				_, found := reads.Problem()

				require.False(t, found)
			})
		})

		t.Run("a failed read after a successful read gives a problem with the time of that successful read and the time of the start", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusOK)
				successAt := time.Now()
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusInternalServerError)

				problem, found := reads.Problem()

				require.True(t, found)
				require.Equal(t, github.ReadProblem{LastSuccessAt: successAt, BoardStartedAt: startedAt}, problem)
			})
		})

		t.Run("a failed read with no successful read since the start gives a problem with no time of a successful read and the time of the start", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readWithNoAnswer(t, reads)

				problem, found := reads.Problem()

				require.True(t, found)
				require.True(t, problem.LastSuccessAt.IsZero(), problem.LastSuccessAt)
				require.Equal(t, startedAt, problem.BoardStartedAt)
			})
		})

		t.Run("a successful read ends the problem, and the next failed read gives the time of that successful read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				readAnswered(t, reads, http.StatusOK)
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusBadGateway)
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusOK)
				successAt := time.Now()
				_, foundAfterSuccess := reads.Problem()
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusBadGateway)

				problem, found := reads.Problem()

				require.False(t, foundAfterSuccess)
				require.True(t, found)
				require.Equal(t, successAt, problem.LastSuccessAt)
			})
		})
	})

	t.Run("answers", func(t *testing.T) {
		for _, status := range []int{http.StatusOK, http.StatusNoContent, http.StatusNotModified, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity} {
			t.Run(fmt.Sprintf("an answer of %d ends a problem, and its time becomes the time of the last successful read", status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readWithNoAnswer(t, reads)
					time.Sleep(time.Minute)
					readAnswered(t, reads, status)
					successAt := time.Now()
					_, foundAfterAnswer := reads.Problem()
					time.Sleep(time.Minute)
					readWithNoAnswer(t, reads)

					problem, found := reads.Problem()

					require.False(t, foundAfterAnswer)
					require.True(t, found)
					require.Equal(t, successAt, problem.LastSuccessAt)
				})
			})
		}

		for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
			t.Run(fmt.Sprintf("an answer of %d after a successful read starts a problem", status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readAnswered(t, reads, http.StatusOK)

					readAnswered(t, reads, status)

					_, found := reads.Problem()
					require.True(t, found)
				})
			})
		}

		t.Run("a read with no answer, from a failed connection, starts a problem", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				readAnswered(t, reads, http.StatusOK)

				readWithNoAnswer(t, reads)

				_, found := reads.Problem()
				require.True(t, found)
			})
		})

		t.Run("a read that ends at the timeout of its client starts a problem", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				readAnswered(t, reads, http.StatusOK)
				client := &http.Client{Timeout: 10 * time.Second, Transport: reads.Transport(gitHubWithNoAnswer{})}

				_, err := client.Get(atAPI + readPath)

				require.Error(t, err)
				_, found := reads.Problem()
				require.True(t, found)
			})
		})

		ignored := []struct {
			name string
			read func(t *testing.T, reads *github.Reads)
		}{
			{name: "an answer of 401", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusUnauthorized) }},
			{name: "an answer of 403", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusForbidden) }},
			{name: "an answer of 429", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusTooManyRequests) }},
			{name: "an answer of 400", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusBadRequest) }},
			{name: "an answer of 410", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusGone) }},
			{name: "a read that its caller cancels", read: readCancelled},
		}
		for _, read := range ignored {
			t.Run(read.name+" during a problem keeps the problem and the time of the last successful read", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readAnswered(t, reads, http.StatusOK)
					successAt := time.Now()
					time.Sleep(time.Minute)
					readWithNoAnswer(t, reads)
					time.Sleep(time.Minute)

					read.read(t, reads)

					problem, found := reads.Problem()
					require.True(t, found)
					require.Equal(t, successAt, problem.LastSuccessAt)
				})
			})

			t.Run(read.name+" with no problem starts none and keeps the time of the last successful read", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readAnswered(t, reads, http.StatusOK)
					successAt := time.Now()
					time.Sleep(time.Minute)
					read.read(t, reads)
					_, foundAfterRead := reads.Problem()
					time.Sleep(time.Minute)
					readWithNoAnswer(t, reads)

					problem, found := reads.Problem()

					require.False(t, foundAfterRead)
					require.True(t, found)
					require.Equal(t, successAt, problem.LastSuccessAt)
				})
			})
		}
	})

	t.Run("last read", func(t *testing.T) {
		t.Run("before the first read, the time of the last read is the time of the start", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)

				require.Equal(t, startedAt, reads.LastReadAt())
			})
		})

		t.Run("a successful read and then a failed read each give their time as the time of the last read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusOK)
				successAt := time.Now()
				lastReadAfterSuccess := reads.LastReadAt()
				time.Sleep(time.Minute)
				readWithNoAnswer(t, reads)
				failureAt := time.Now()

				require.Equal(t, []time.Time{successAt, failureAt}, []time.Time{lastReadAfterSuccess, reads.LastReadAt()})
			})
		})

		t.Run("a failed read during a problem gives its time as the time of the last read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				readWithNoAnswer(t, reads)
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusBadGateway)

				require.Equal(t, time.Now(), reads.LastReadAt())
			})
		})

		for _, read := range []struct {
			name string
			read func(t *testing.T, reads *github.Reads)
		}{
			{name: "an answer of 401", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusUnauthorized) }},
			{name: "an answer of 403", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusForbidden) }},
			{name: "an answer of 429", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusTooManyRequests) }},
			{name: "a read that its caller cancels", read: readCancelled},
		} {
			t.Run(read.name+" keeps the time of the last read", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readAnswered(t, reads, http.StatusOK)
					successAt := time.Now()
					time.Sleep(time.Minute)

					read.read(t, reads)

					require.Equal(t, successAt, reads.LastReadAt())
				})
			})
		}
	})

	t.Run("failure count", func(t *testing.T) {
		t.Run("the count is 0 at the start, and each failed read adds one, also during a problem", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				countAtStart := reads.FailureCount()

				readAnswered(t, reads, http.StatusInternalServerError)
				readWithNoAnswer(t, reads)
				readAnswered(t, reads, http.StatusBadGateway)

				require.Equal(t, []int{0, 3}, []int{countAtStart, reads.FailureCount()})
			})
		})

		for _, read := range []struct {
			name string
			read func(t *testing.T, reads *github.Reads)
		}{
			{name: "an answer of 500", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusInternalServerError) }},
			{name: "an answer of 502", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusBadGateway) }},
			{name: "an answer of 503", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusServiceUnavailable) }},
			{name: "an answer of 504", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusGatewayTimeout) }},
			{name: "a read with no answer, from a failed connection,", read: readWithNoAnswer},
			{name: "a read that ends at the timeout of its client", read: readTimedOut},
		} {
			t.Run(read.name+" adds one to the count", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readAnswered(t, reads, http.StatusOK)

					read.read(t, reads)

					require.Equal(t, 1, reads.FailureCount())
				})
			})
		}

		for _, read := range []struct {
			name string
			read func(t *testing.T, reads *github.Reads)
		}{
			{name: "an answer of 200", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusOK) }},
			{name: "an answer of 304", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusNotModified) }},
			{name: "an answer of 404", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusNotFound) }},
			{name: "an answer of 422", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusUnprocessableEntity) }},
			{name: "an answer of 400", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusBadRequest) }},
			{name: "an answer of 401", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusUnauthorized) }},
			{name: "an answer of 403", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusForbidden) }},
			{name: "an answer of 429", read: func(t *testing.T, reads *github.Reads) { readAnswered(t, reads, http.StatusTooManyRequests) }},
			{name: "a read that its caller cancels", read: readCancelled},
			{name: "a refusal of the rate limit", read: func(t *testing.T, reads *github.Reads) {
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
			}},
		} {
			t.Run(read.name+" adds nothing to the count", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					reads := github.NewReads(func() {})
					readWithNoAnswer(t, reads)

					read.read(t, reads)

					require.Equal(t, 1, reads.FailureCount())
				})
			})
		}

		t.Run("a failed read while a refusal of the rate limit holds adds one to the count", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
				time.Sleep(30 * time.Minute)

				readWithNoAnswer(t, reads)

				require.Equal(t, 1, reads.FailureCount())
			})
		})

	})

	t.Run("time since last success", func(t *testing.T) {
		t.Run("while no read succeeded, the time counts from the start of the board", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readWithNoAnswer(t, reads)
				time.Sleep(time.Minute)

				require.Equal(t, 2*time.Minute, reads.TimeSinceLastSuccess())
			})
		})

		t.Run("after successful reads, the time counts from the newest one", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusOK)
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusNotFound)
				time.Sleep(3 * time.Minute)

				require.Equal(t, 3*time.Minute, reads.TimeSinceLastSuccess())
			})
		})

		t.Run("a failed read and a refusal of the rate limit do not change the time", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				time.Sleep(time.Minute)
				readAnswered(t, reads, http.StatusOK)
				time.Sleep(time.Minute)
				readWithNoAnswer(t, reads)
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
				time.Sleep(time.Minute)

				require.Equal(t, 2*time.Minute, reads.TimeSinceLastSuccess())
			})
		})
	})

	t.Run("refusal", func(t *testing.T) {
		t.Run("after a refusal of the rate limit, Problem gives the refusal, the time of the last successful read and the time of the start, and the record calls changed once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				var changes int
				reads := github.NewReads(func() { changes++ })
				readAnswered(t, reads, http.StatusOK)
				time.Sleep(time.Minute)
				until := time.Now().Add(time.Hour)

				reads.RecordRefusal(&github.RateLimitRefusal{Until: until})

				problem, found := reads.Problem()
				require.True(t, found)
				require.Equal(t, github.ReadProblem{LastSuccessAt: startedAt, BoardStartedAt: startedAt, Refusal: &github.RateLimitRefusal{Until: until}}, problem)
				require.Equal(t, 1, changes)
			})
		})

		t.Run("a successful read before the time of the refusal moves the time of the last successful read, keeps the refusal and does not call changed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				until := time.Now().Add(time.Hour)
				reads.RecordRefusal(&github.RateLimitRefusal{Until: until})
				time.Sleep(59 * time.Minute)

				readAnswered(t, reads, http.StatusOK)

				problem, found := reads.Problem()
				require.True(t, found)
				require.Equal(t, &github.RateLimitRefusal{Until: until}, problem.Refusal)
				require.Equal(t, time.Now(), problem.LastSuccessAt)
				require.Equal(t, 1, changes)
			})
		})

		t.Run("after the time of the refusal, the refusal holds until the next read", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				until := time.Now().Add(time.Hour)
				reads.RecordRefusal(&github.RateLimitRefusal{Until: until})

				time.Sleep(2 * time.Hour)

				problem, found := reads.Problem()
				require.True(t, found)
				require.Equal(t, &github.RateLimitRefusal{Until: until}, problem.Refusal)
			})
		})

		for _, after := range []time.Duration{0, time.Minute} {
			t.Run(fmt.Sprintf("the first successful read %s after the time of the refusal ends the refusal, and the record calls changed once", after), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var changes int
					reads := github.NewReads(func() { changes++ })
					reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
					time.Sleep(time.Hour + after)

					readAnswered(t, reads, http.StatusOK)

					_, found := reads.Problem()
					require.False(t, found)
					require.Equal(t, 2, changes)
				})
			})
		}

		t.Run("a failed read while the refusal holds keeps the refusal and does not call changed, and the next successful read after the time of the refusal ends the problem", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				until := time.Now().Add(time.Hour)
				reads.RecordRefusal(&github.RateLimitRefusal{Until: until})
				time.Sleep(30 * time.Minute)
				readWithNoAnswer(t, reads)
				problemAfterFailure, _ := reads.Problem()
				changesAfterFailure := changes
				time.Sleep(time.Hour)

				readAnswered(t, reads, http.StatusOK)

				_, found := reads.Problem()
				require.Equal(t, &github.RateLimitRefusal{Until: until}, problemAfterFailure.Refusal)
				require.Equal(t, 1, changesAfterFailure)
				require.False(t, found)
				require.Equal(t, 2, changes)
			})
		})

		t.Run("a failed read after the time of the refusal gives the problem with no refusal, and the record calls changed once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				var changes int
				reads := github.NewReads(func() { changes++ })
				readAnswered(t, reads, http.StatusOK)
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
				time.Sleep(time.Hour)

				readWithNoAnswer(t, reads)

				problem, found := reads.Problem()
				require.True(t, found)
				require.Equal(t, github.ReadProblem{LastSuccessAt: startedAt, BoardStartedAt: startedAt}, problem)
				require.Equal(t, 2, changes)
			})
		})

		t.Run("after a failed read while the refusal holds, a failed read after the time of the refusal gives the problem with no refusal, and the record calls changed once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
				time.Sleep(30 * time.Minute)
				readWithNoAnswer(t, reads)
				time.Sleep(30 * time.Minute)

				readWithNoAnswer(t, reads)

				problem, found := reads.Problem()
				require.True(t, found)
				require.Nil(t, problem.Refusal)
				require.Equal(t, 2, changes)
			})
		})

		t.Run("a refusal with a later time replaces the refusal that holds, and the record calls changed once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(time.Hour)})
				later := time.Now().Add(2 * time.Hour)

				reads.RecordRefusal(&github.RateLimitRefusal{Until: later})

				problem, _ := reads.Problem()
				require.Equal(t, &github.RateLimitRefusal{Until: later}, problem.Refusal)
				require.Equal(t, 2, changes)
			})
		})

		t.Run("a refusal during a problem with no refusal gives the refusal, and the record calls changed once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				readWithNoAnswer(t, reads)
				until := time.Now().Add(time.Hour)

				reads.RecordRefusal(&github.RateLimitRefusal{Until: until})

				problem, _ := reads.Problem()
				require.Equal(t, &github.RateLimitRefusal{Until: until}, problem.Refusal)
				require.Equal(t, 2, changes)
			})
		})

		for _, refusal := range []struct {
			name  string
			until time.Duration
		}{
			{name: "the same refusal again", until: time.Hour},
			{name: "a refusal with an earlier time", until: 30 * time.Minute},
			{name: "a refusal whose time has passed", until: -time.Minute},
			{name: "a refusal whose time is now", until: 0},
		} {
			t.Run(refusal.name+" while a refusal holds changes nothing", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var changes int
					reads := github.NewReads(func() { changes++ })
					until := time.Now().Add(time.Hour)
					reads.RecordRefusal(&github.RateLimitRefusal{Until: until})

					reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(refusal.until)})

					problem, _ := reads.Problem()
					require.Equal(t, &github.RateLimitRefusal{Until: until}, problem.Refusal)
					require.Equal(t, 1, changes)
				})
			})
		}

		for _, refusal := range []struct {
			name  string
			until time.Duration
		}{
			{name: "a refusal whose time has passed", until: -time.Minute},
			{name: "a refusal whose time is now", until: 0},
		} {
			t.Run(refusal.name+" with no problem gives no problem and does not call changed", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var changes int
					reads := github.NewReads(func() { changes++ })

					reads.RecordRefusal(&github.RateLimitRefusal{Until: time.Now().Add(refusal.until)})

					_, found := reads.Problem()
					require.False(t, found)
					require.Equal(t, 0, changes)
				})
			})
		}
	})

	t.Run("changed", func(t *testing.T) {
		t.Run("the record calls changed once when a problem starts and once when it ends, and changed reads the new state", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var reads *github.Reads
				var problemShown []bool
				reads = github.NewReads(func() {
					_, found := reads.Problem()
					problemShown = append(problemShown, found)
				})

				readAnswered(t, reads, http.StatusInternalServerError)
				readAnswered(t, reads, http.StatusOK)

				require.Equal(t, []bool{true, false}, problemShown)
			})
		})

		t.Run("a read of the failure count and of the time since the last success does not call changed, during a problem or after it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				readWithNoAnswer(t, reads)
				_, _ = reads.FailureCount(), reads.TimeSinceLastSuccess()
				changesDuringProblem := changes
				readAnswered(t, reads, http.StatusOK)

				_, _ = reads.FailureCount(), reads.TimeSinceLastSuccess()

				require.Equal(t, []int{1, 2}, []int{changesDuringProblem, changes})
			})
		})

		t.Run("a further failed read during a problem and a further successful read with no problem do not call changed", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes int
				reads := github.NewReads(func() { changes++ })
				readAnswered(t, reads, http.StatusOK)
				readAnswered(t, reads, http.StatusOK)
				changesBeforeProblem := changes

				readAnswered(t, reads, http.StatusInternalServerError)
				readWithNoAnswer(t, reads)
				readAnswered(t, reads, http.StatusServiceUnavailable)
				changesDuringProblem := changes
				readAnswered(t, reads, http.StatusOK)
				readAnswered(t, reads, http.StatusNotModified)

				require.Equal(t, 0, changesBeforeProblem)
				require.Equal(t, 1, changesDuringProblem)
				require.Equal(t, 2, changes)
			})
		})
	})

	t.Run("transport", func(t *testing.T) {
		t.Run("the client gets the answer of GitHub with its status, its header and its whole body", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answerJSON(atAPI+readPath, map[string]string{"name": "payments"}, http.Header{"Etag": {`"a1b2"`}})
			client := &http.Client{Transport: github.NewReads(func() {}).Transport(gitHub)}

			response, err := client.Get(atAPI + readPath)

			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, response.StatusCode)
			require.Equal(t, `"a1b2"`, response.Header.Get("Etag"))
			require.JSONEq(t, `{"name":"payments"}`, string(body))
		})

		t.Run("GitHub gets the request with its method, its header and its body", func(t *testing.T) {
			gitHub := newFakeGitHub(t).answer(atAPI+"/repos/octo-org/payments/dispatches", http.StatusNoContent, "", nil)
			request, err := http.NewRequest(http.MethodPost, atAPI+"/repos/octo-org/payments/dispatches", strings.NewReader("event_type=deploy"))
			require.NoError(t, err)
			request.Header.Set("Authorization", "Bearer gho_payments")

			response, err := github.NewReads(func() {}).Transport(gitHub).RoundTrip(request)

			require.NoError(t, err)
			_ = response.Body.Close()
			require.Equal(t, []string{http.MethodPost}, gitHub.methods)
			require.Equal(t, "Bearer gho_payments", gitHub.headers[0].Get("Authorization"))
			require.Equal(t, []url.Values{{"event_type": {"deploy"}}}, gitHub.forms)
		})

		t.Run("an error of the transport under the record reaches the client", func(t *testing.T) {
			client := &http.Client{Transport: github.NewReads(func() {}).Transport(failedConnection{})}

			_, err := client.Get(atAPI + readPath)

			require.ErrorContains(t, err, "connection refused")
		})

		t.Run("a transport with no base sends its requests through the default transport of Go", func(t *testing.T) {
			gitHub := newGitHubOfOneToken().answer(readPath, http.StatusOK, nil)
			useDefaultTransport(t, gitHub)

			requireAnswered(t, &http.Client{Transport: github.NewReads(func() {}).Transport(nil)}, readPath)

			require.Equal(t, []string{readPath}, gitHub.requests())
		})
	})

	t.Run("clients", func(t *testing.T) {
		t.Run("reads from many goroutines at the same time start one problem and end it once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var changes atomic.Int32
				reads := github.NewReads(func() { changes.Add(1) })
				var failures sync.WaitGroup
				for range 10 {
					failures.Go(func() { readAnswered(t, reads, http.StatusInternalServerError) })
				}
				failures.Wait()
				_, foundAfterFailures := reads.Problem()
				changesAfterFailures := changes.Load()
				var successes sync.WaitGroup
				for range 10 {
					successes.Go(func() { readAnswered(t, reads, http.StatusOK) })
				}
				successes.Wait()

				_, found := reads.Problem()

				require.True(t, foundAfterFailures)
				require.Equal(t, int32(1), changesAfterFailures)
				require.False(t, found)
				require.Equal(t, int32(2), changes.Load())
			})
		})

		t.Run("failed reads from many goroutines at the same time each add one to the count, while other goroutines read both numbers", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := github.NewReads(func() {})
				var goroutines sync.WaitGroup
				for range 10 {
					goroutines.Go(func() { readAnswered(t, reads, http.StatusInternalServerError) })
					goroutines.Go(func() {
						_ = reads.FailureCount()
						_ = reads.TimeSinceLastSuccess()
					})
				}
				goroutines.Wait()

				require.Equal(t, 10, reads.FailureCount())
			})
		})
	})
}

const readPath = "/repos/octo-org/payments"

func readAnswered(t *testing.T, reads *github.Reads, status int) {
	gitHub := newGitHubOfOneToken().answer(readPath, status, nil)
	requireAnsweredWith(t, &http.Client{Transport: reads.Transport(gitHub)}, readPath, status)
}

func readWithNoAnswer(t *testing.T, reads *github.Reads) {
	_, err := (&http.Client{Transport: reads.Transport(failedConnection{})}).Get(atAPI + readPath)
	require.Error(t, err)
}

func readTimedOut(t *testing.T, reads *github.Reads) {
	client := &http.Client{Timeout: 10 * time.Second, Transport: reads.Transport(gitHubWithNoAnswer{})}
	_, err := client.Get(atAPI + readPath)
	require.Error(t, err)
}

func readCancelled(t *testing.T, reads *github.Reads) {
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, atAPI+readPath, nil)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := (&http.Client{Transport: reads.Transport(gitHubWithNoAnswer{})}).Do(request)
		done <- err
	}()
	synctest.Wait()
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}

type gitHubWithNoAnswer struct{}

func (gitHubWithNoAnswer) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}
