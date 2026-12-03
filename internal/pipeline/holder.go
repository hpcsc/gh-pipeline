package pipeline

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

var statusesThatHoldConcurrencyGroups = []string{"in_progress", "queued", "waiting"}

type Holder struct {
	Run Run
	Job *Job
}

func (h Holder) holds(group ConcurrencyGroup) bool {
	status, own := h.Run.Status, h.Run.ConcurrencyGroup
	if h.Job != nil {
		status, own = h.Job.Status, h.Job.ConcurrencyGroup
	}
	return own != nil && strings.EqualFold(own.Name, group.Name) && slices.Contains(statusesThatHoldConcurrencyGroups, status)
}

func (h Holder) compareCreation(other Holder) int {
	return cmp.Or(h.createdAt().Compare(other.createdAt()), cmp.Compare(h.id(), other.id()))
}

func (h Holder) createdAt() time.Time {
	if h.Job != nil {
		return h.Job.CreatedAt
	}
	return h.Run.CreatedAt
}

func (h Holder) id() int64 {
	if h.Job != nil {
		return h.Job.ID
	}
	return h.Run.ID
}

func StatusesThatHoldConcurrencyGroups() []string {
	return slices.Clone(statusesThatHoldConcurrencyGroups)
}
