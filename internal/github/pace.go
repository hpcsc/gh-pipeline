package github

import "time"

type Pace struct {
	unusedShare        float64
	countedAtLastEnd   int
	lastWait           time.Duration
	lastWaitValidUntil time.Time
}

func NewPace(unusedShare float64) *Pace {
	return &Pace{unusedShare: unusedShare}
}

func (p *Pace) EndPass(now time.Time, countedSoFar int, limit RateLimit) time.Duration {
	p.lastWait = limit.waitAfterPass(now, p.endCount(countedSoFar), p.unusedShare)
	p.lastWaitValidUntil = limit.Reset
	return p.lastWait
}

func (p *Pace) EndPassWithUnknownLimit(now time.Time, countedSoFar int) time.Duration {
	p.endCount(countedSoFar)
	return min(p.lastWait, max(0, p.lastWaitValidUntil.Sub(now)))
}

func (p *Pace) EndPassWithLimitUsedUp(now time.Time, countedSoFar int, refusal *RateLimitRefusal) time.Duration {
	p.endCount(countedSoFar)
	p.lastWait = max(0, refusal.Until.Sub(now))
	p.lastWaitValidUntil = refusal.Until
	return p.lastWait
}

func (p *Pace) endCount(countedSoFar int) (countedInThePass int) {
	countedInThePass = countedSoFar - p.countedAtLastEnd
	p.countedAtLastEnd = countedSoFar
	return countedInThePass
}
