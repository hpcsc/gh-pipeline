//go:build unit

package schedule_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/stretchr/testify/require"
)

func TestLoop(t *testing.T) {
	t.Run("run", func(t *testing.T) {
		t.Run("does the work at start, and again each time an hour passes with no other work", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var works atomic.Int32
				loop := schedule.New(time.Hour, func(context.Context) { works.Add(1) })

				runUntilTheEnd(t, loop)

				synctest.Wait()
				require.Equal(t, int32(1), works.Load())
				time.Sleep(time.Hour - time.Nanosecond)
				synctest.Wait()
				require.Equal(t, int32(1), works.Load())
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				require.Equal(t, int32(2), works.Load())
				time.Sleep(time.Hour)
				synctest.Wait()
				require.Equal(t, int32(3), works.Load())
			})
		})

		t.Run("gives the work the context of the run", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				type key struct{}
				given := make(chan any, 1)
				loop := schedule.New(time.Hour, func(ctx context.Context) { given <- ctx.Value(key{}) })
				ctx, stop := context.WithCancel(context.WithValue(context.Background(), key{}, "the context of the run"))
				defer stop()

				go loop.Run(ctx)

				require.Equal(t, "the context of the run", <-given)
			})
		})

		t.Run("a signal that waits when the context ends gives no more work", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var works []int32
				for range 30 {
					var worked atomic.Int32
					release := make(chan struct{})
					loop := schedule.New(time.Hour, func(context.Context) {
						worked.Add(1)
						<-release
					})
					ctx, stop := context.WithCancel(context.Background())
					ended := make(chan struct{})
					go func() {
						defer close(ended)
						loop.Run(ctx)
					}()
					synctest.Wait()
					loop.Signal()

					stop()
					close(release)

					<-ended
					works = append(works, worked.Load())
				}

				require.Equal(t, slices.Repeat([]int32{1}, 30), works)
			})
		})

		t.Run("ends when the context ends, and does no more work", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var works atomic.Int32
				loop := schedule.New(time.Hour, func(context.Context) { works.Add(1) })
				ctx, stop := context.WithCancel(context.Background())
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					loop.Run(ctx)
				}()
				synctest.Wait()

				stop()

				<-ended
				time.Sleep(2 * time.Hour)
				require.Equal(t, int32(1), works.Load())
			})
		})
	})

	t.Run("signal", func(t *testing.T) {
		t.Run("does the work again at once, and the next hour counts from that work", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var works atomic.Int32
				loop := schedule.New(time.Hour, func(context.Context) { works.Add(1) })
				runUntilTheEnd(t, loop)
				synctest.Wait()
				time.Sleep(30 * time.Minute)

				loop.Signal()

				synctest.Wait()
				require.Equal(t, int32(2), works.Load())
				time.Sleep(time.Hour - time.Nanosecond)
				synctest.Wait()
				require.Equal(t, int32(2), works.Load())
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				require.Equal(t, int32(3), works.Load())
			})
		})

		t.Run("signals that come during a work give one more work after it", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var works atomic.Int32
				release := make(chan struct{})
				loop := schedule.New(time.Hour, func(context.Context) {
					if works.Add(1) == 1 {
						<-release
					}
				})
				runUntilTheEnd(t, loop)
				synctest.Wait()

				loop.Signal()
				loop.Signal()
				loop.Signal()
				close(release)

				synctest.Wait()
				require.Equal(t, int32(2), works.Load())
			})
		})
	})
}

func runUntilTheEnd(t *testing.T, loop *schedule.Loop) {
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		loop.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-ended
	})
}
