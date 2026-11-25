package schedule

import (
	"context"
	"time"
)

type Loop struct {
	every   time.Duration
	work    func(context.Context)
	signals chan struct{}
}

func New(every time.Duration, work func(context.Context)) *Loop {
	return &Loop{every: every, work: work, signals: make(chan struct{}, 1)}
}

func (l *Loop) Signal() {
	select {
	case l.signals <- struct{}{}:
	default:
	}
}

func (l *Loop) Run(ctx context.Context) {
	for ctx.Err() == nil {
		l.work(ctx)
		select {
		case <-ctx.Done():
		case <-l.signals:
		case <-time.After(l.every):
		}
	}
}
