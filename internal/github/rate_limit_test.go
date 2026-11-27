//go:build unit

package github_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestRateLimit(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	t.Run("wait before", func(t *testing.T) {
		t.Run("spreads the calls left above the kept share over the time to the reset, so that passes like the one before last until the reset", func(t *testing.T) {
			limit := github.RateLimit{Limit: 5000, Remaining: 3000, Reset: now.Add(40 * time.Minute)}

			wait := limit.WaitBefore(now, 50, 0.2)

			require.Equal(t, time.Minute, wait)
		})

		t.Run("a pass that counted more calls than are left above the kept share waits until the reset", func(t *testing.T) {
			limit := github.RateLimit{Limit: 5000, Remaining: 1100, Reset: now.Add(10 * time.Minute)}

			wait := limit.WaitBefore(now, 200, 0.2)

			require.Equal(t, 10*time.Minute, wait)
		})

		t.Run("with no call left above the kept share, a pass waits until the reset", func(t *testing.T) {
			for _, remaining := range []int{1000, 600, 0} {
				t.Run(fmt.Sprintf("%d calls left", remaining), func(t *testing.T) {
					limit := github.RateLimit{Limit: 5000, Remaining: remaining, Reset: now.Add(25 * time.Minute)}

					wait := limit.WaitBefore(now, 1, 0.2)

					require.Equal(t, 25*time.Minute, wait)
				})
			}
		})

		t.Run("a pass that counted no call waits no time, also with no call left above the kept share", func(t *testing.T) {
			for _, remaining := range []int{3000, 1000} {
				t.Run(fmt.Sprintf("%d calls left", remaining), func(t *testing.T) {
					limit := github.RateLimit{Limit: 5000, Remaining: remaining, Reset: now.Add(25 * time.Minute)}

					wait := limit.WaitBefore(now, 0, 0.2)

					require.Zero(t, wait)
				})
			}
		})

		t.Run("a pass at or after the time of the reset waits no time, because GitHub then gives the calls of the next hour", func(t *testing.T) {
			for _, reset := range []time.Time{now, now.Add(-time.Second)} {
				t.Run(reset.Format(time.TimeOnly), func(t *testing.T) {
					limit := github.RateLimit{Limit: 5000, Remaining: 600, Reset: reset}

					wait := limit.WaitBefore(now, 50, 0.2)

					require.Zero(t, wait)
				})
			}
		})

		t.Run("keeps the share of the limit that the caller gives, so that a caller that keeps one half waits longer", func(t *testing.T) {
			limit := github.RateLimit{Limit: 5000, Remaining: 3000, Reset: now.Add(40 * time.Minute)}

			wait := limit.WaitBefore(now, 50, 0.5)

			require.Equal(t, 4*time.Minute, wait)
		})

		t.Run("with a limit of 5,000 and one fifth kept, passes of 20 repositories that each count 60 calls count at most 4,000 calls before the reset, from any number of calls left at the start of the hour", func(t *testing.T) {
			const callsOfAPass = 60
			for _, leftAtStart := range []int{5000, 4321, 2500, 1060, 1000, 999, 59, 0} {
				t.Run(fmt.Sprintf("%d calls left at the start", leftAtStart), func(t *testing.T) {
					limit := github.RateLimit{Limit: 5000, Remaining: leftAtStart, Reset: now.Add(time.Hour)}

					counted := 0
					for passAt := now; passAt.Before(limit.Reset); {
						countedByThePass := min(callsOfAPass, limit.Remaining)
						limit.Remaining -= countedByThePass
						counted += countedByThePass
						passAt = passAt.Add(max(15*time.Second, limit.WaitBefore(passAt, countedByThePass, 0.2)))
					}

					require.LessOrEqual(t, counted, 4000)
				})
			}
		})
	})
}
