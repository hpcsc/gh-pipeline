package github

import (
	"net/http"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

type deliveryTry struct {
	id         int64
	deliveryID string
	at         time.Time
	statusCode int
}

func newDeliveryTry(listed *gogithub.HookDelivery) deliveryTry {
	return deliveryTry{
		id:         listed.GetID(),
		deliveryID: listed.GetGUID(),
		at:         listed.GetDeliveredAt().Time,
		statusCode: listed.GetStatusCode(),
	}
}

func (a deliveryTry) failed() bool {
	noAnswer := a.statusCode == 0
	return noAnswer || a.statusCode >= http.StatusInternalServerError
}
