package schedule

import (
	"context"
	"time"
)

type Loop struct {
	work    func(context.Context) time.Duration
	signals chan struct{}
}

func New(every time.Duration, work func(context.Context)) *Loop {
	return NewWithWaitFromWork(func(ctx context.Context) time.Duration {
		work(ctx)
		return every
	})
}

func NewWithWaitFromWork(work func(context.Context) time.Duration) *Loop {
	return &Loop{work: work, signals: make(chan struct{}, 1)}
}

func (l *Loop) Signal() {
	select {
	case l.signals <- struct{}{}:
	default:
	}
}

func (l *Loop) Run(ctx context.Context) {
	for ctx.Err() == nil {
		wait := l.work(ctx)
		select {
		case <-ctx.Done():
		case <-l.signals:
		case <-time.After(wait):
		}
	}
}
