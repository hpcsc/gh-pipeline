//go:build unit

package github_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestPace(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	threeThousandLeft := github.RateLimit{Limit: 5000, Remaining: 3000, Reset: now.Add(40 * time.Minute)}
	afterFirstPass := func(unusedShare float64, countedSoFar int) *github.Pace {
		pace := github.NewPace(unusedShare)
		pace.EndPass(now, countedSoFar, threeThousandLeft)
		return pace
	}

	t.Run("end pass", func(t *testing.T) {
		t.Run("spreads the calls left above the unused share over the time to the reset, so that passes like the one that ends last until the reset", func(t *testing.T) {
			pace := afterFirstPass(0.2, 400)

			wait := pace.EndPass(now, 450, threeThousandLeft)

			require.Equal(t, time.Minute, wait)
		})

		t.Run("a pass counts only the calls counted since the end of the pass before", func(t *testing.T) {
			pace := afterFirstPass(0.2, 400)
			pace.EndPass(now, 600, threeThousandLeft)

			wait := pace.EndPass(now, 650, threeThousandLeft)

			require.Equal(t, time.Minute, wait)
		})

		t.Run("a pass that counted more calls than are left above the unused share waits until the reset", func(t *testing.T) {
			pace := afterFirstPass(0.2, 0)

			wait := pace.EndPass(now, 200, github.RateLimit{Limit: 5000, Remaining: 1100, Reset: now.Add(10 * time.Minute)})

			require.Equal(t, 10*time.Minute, wait)
		})

		t.Run("with no call left above the unused share, a pass waits until the reset", func(t *testing.T) {
			for _, remaining := range []int{1000, 600, 0} {
				t.Run(fmt.Sprintf("%d calls left", remaining), func(t *testing.T) {
					pace := afterFirstPass(0.2, 0)

					wait := pace.EndPass(now, 1, github.RateLimit{Limit: 5000, Remaining: remaining, Reset: now.Add(25 * time.Minute)})

					require.Equal(t, 25*time.Minute, wait)
				})
			}
		})

		t.Run("a pass that counted no call waits no time, also with no call left above the unused share", func(t *testing.T) {
			for _, remaining := range []int{3000, 1000} {
				t.Run(fmt.Sprintf("%d calls left", remaining), func(t *testing.T) {
					pace := afterFirstPass(0.2, 70)

					wait := pace.EndPass(now, 70, github.RateLimit{Limit: 5000, Remaining: remaining, Reset: now.Add(25 * time.Minute)})

					require.Zero(t, wait)
				})
			}
		})

		t.Run("a pass at or after the time of the reset waits no time, because GitHub then gives the calls of the next hour", func(t *testing.T) {
			for _, reset := range []time.Time{now, now.Add(-time.Second)} {
				t.Run(reset.Format(time.TimeOnly), func(t *testing.T) {
					pace := afterFirstPass(0.2, 0)

					wait := pace.EndPass(now, 50, github.RateLimit{Limit: 5000, Remaining: 600, Reset: reset})

					require.Zero(t, wait)
				})
			}
		})

		t.Run("leaves unused the share of the limit that the caller gives, so that a caller that leaves one half unused waits longer", func(t *testing.T) {
			pace := afterFirstPass(0.5, 0)

			wait := pace.EndPass(now, 50, threeThousandLeft)

			require.Equal(t, 4*time.Minute, wait)
		})

		t.Run("with a limit of 5,000 and one fifth unused, passes of 20 repositories that each count 60 calls count at most 4,000 calls before the reset, from any number of calls left at the start of the hour, and only the first pass takes calls from the unused fifth", func(t *testing.T) {
			const callsOfAPass = 60
			for _, leftAtStart := range []int{5000, 4321, 2500, 1060, 1000, 999} {
				t.Run(fmt.Sprintf("%d calls left at the start", leftAtStart), func(t *testing.T) {
					pace := github.NewPace(0.2)
					limit := github.RateLimit{Limit: 5000, Remaining: leftAtStart, Reset: now.Add(time.Hour)}

					counted := 0
					for passAt := now; passAt.Before(limit.Reset); {
						countedByThePass := min(callsOfAPass, limit.Remaining)
						limit.Remaining -= countedByThePass
						counted += countedByThePass
						passAt = passAt.Add(max(15*time.Second, pace.EndPass(passAt, counted, limit)))
					}

					require.LessOrEqual(t, counted, 4000)
					require.GreaterOrEqual(t, limit.Remaining, min(leftAtStart, 1000)-callsOfAPass)
				})
			}
		})
	})

	t.Run("end pass with an unknown limit", func(t *testing.T) {
		t.Run("keeps the wait of the pass before", func(t *testing.T) {
			pace := afterFirstPass(0.2, 0)
			pace.EndPass(now, 50, threeThousandLeft)

			wait := pace.EndPassWithUnknownLimit(now.Add(time.Minute), 900)

			require.Equal(t, time.Minute, wait)
		})

		t.Run("keeps the wait of the pass before only until the reset that the pass before read", func(t *testing.T) {
			for _, endAt := range []struct {
				name string
				at   time.Time
				wait time.Duration
			}{
				{name: "30 seconds before the reset", at: threeThousandLeft.Reset.Add(-30 * time.Second), wait: 30 * time.Second},
				{name: "at the reset", at: threeThousandLeft.Reset, wait: 0},
				{name: "after the reset", at: threeThousandLeft.Reset.Add(time.Hour), wait: 0},
			} {
				t.Run(endAt.name, func(t *testing.T) {
					pace := afterFirstPass(0.2, 0)
					pace.EndPass(now, 50, threeThousandLeft)

					wait := pace.EndPassWithUnknownLimit(endAt.at, 900)

					require.Equal(t, endAt.wait, wait)
				})
			}
		})

		t.Run("with no pass before, waits no time", func(t *testing.T) {
			pace := github.NewPace(0.2)

			wait := pace.EndPassWithUnknownLimit(now, 900)

			require.Zero(t, wait)
		})

		t.Run("ends the count of the pass, so that the next pass counts only its own calls", func(t *testing.T) {
			pace := afterFirstPass(0.2, 0)
			pace.EndPassWithUnknownLimit(now, 900)

			wait := pace.EndPass(now, 950, threeThousandLeft)

			require.Equal(t, time.Minute, wait)
		})
	})

	t.Run("end pass with the limit used up", func(t *testing.T) {
		t.Run("waits until the time that GitHub gives in its refusal", func(t *testing.T) {
			pace := github.NewPace(0.2)

			wait := pace.EndPassWithLimitUsedUp(now, 10, &github.RateLimitRefusal{Until: now.Add(20 * time.Minute)})

			require.Equal(t, 20*time.Minute, wait)
		})

		t.Run("waits no time when the time that GitHub gave passed during the pass", func(t *testing.T) {
			pace := github.NewPace(0.2)

			wait := pace.EndPassWithLimitUsedUp(now, 10, &github.RateLimitRefusal{Until: now.Add(-time.Second)})

			require.Zero(t, wait)
		})

		t.Run("ends the count of the pass, so that the next pass counts only its own calls", func(t *testing.T) {
			pace := afterFirstPass(0.2, 0)
			pace.EndPassWithLimitUsedUp(now, 900, &github.RateLimitRefusal{Until: now.Add(20 * time.Minute)})

			wait := pace.EndPass(now, 950, threeThousandLeft)

			require.Equal(t, time.Minute, wait)
		})

		t.Run("gives a later pass with an unknown limit a wait that ends at the time that GitHub gave", func(t *testing.T) {
			pace := github.NewPace(0.2)
			pace.EndPassWithLimitUsedUp(now, 10, &github.RateLimitRefusal{Until: now.Add(20 * time.Minute)})

			wait := pace.EndPassWithUnknownLimit(now.Add(5*time.Minute), 20)

			require.Equal(t, 15*time.Minute, wait)
		})
	})
}
