package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

var ErrCannotRedeliver = errors.New("GitHub cannot send the delivery again")

type Webhook struct {
	appID int64
	rest  *gogithub.Client
}

func newWebhook(httpClient *http.Client, appID int64) (*Webhook, error) {
	rest, err := gogithub.NewClient(gogithub.WithHTTPClient(httpClient))
	if err != nil {
		return nil, fmt.Errorf("make a client for the REST API of github.com: %w", err)
	}
	return &Webhook{appID: appID, rest: rest}, nil
}

func (w *Webhook) FailedDeliveries(ctx context.Context, since time.Time) ([]FailedDelivery, error) {
	oldestFailed := map[string]deliveryTry{}
	for listed, err := range w.rest.Apps.ListHookDeliveriesIter(ctx, &gogithub.ListCursorOptions{PerPage: 100}) {
		if err != nil {
			return nil, w.explain(err)
		}
		// GitHub lists the tries newest first
		try := newDeliveryTry(listed)
		if try.at.Before(since) {
			break
		}
		if try.failed() {
			oldestFailed[try.deliveryID] = try
		}
	}

	var failed []FailedDelivery
	for _, try := range oldestFailed {
		failed = append(failed, FailedDelivery{ID: try.deliveryID, FailedAt: try.at, tryID: try.id})
	}
	slices.SortFunc(failed, func(a, b FailedDelivery) int {
		return cmp.Or(a.FailedAt.Compare(b.FailedAt), cmp.Compare(a.tryID, b.tryID))
	})
	return failed, nil
}

func (w *Webhook) Redeliver(ctx context.Context, delivery FailedDelivery) error {
	_, _, err := w.rest.Apps.RedeliverHookDelivery(ctx, delivery.tryID)
	// GitHub accepts the ask with 202, which go-github gives as an error
	if _, accepted := errors.AsType[*gogithub.AcceptedError](err); accepted {
		return nil
	}
	if refusal, ok := errors.AsType[*gogithub.ErrorResponse](err); ok && w.cannotRedeliver(refusal.Response.StatusCode) {
		return fmt.Errorf("%w: %w", ErrCannotRedeliver, w.explain(err))
	}
	if err != nil {
		return w.explain(err)
	}
	return nil
}

func (w *Webhook) cannotRedeliver(statusCode int) bool {
	// GitHub also answers 422 when it limits the asks, so 422 does not name one delivery
	switch statusCode {
	case http.StatusBadRequest, http.StatusNotFound:
		return true
	default:
		return false
	}
}

func (w *Webhook) explain(err error) error {
	if refusal, limited := rateLimitRefusalOf(err); limited {
		return fmt.Errorf("the App %d used up a rate limit of GitHub, which resets at %s", w.appID, refusal.Until.UTC().Format("15:04:05 UTC"))
	}
	if unreached, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("the server cannot reach github.com: %w", unreached.Err)
	}

	refusal, ok := errors.AsType[*gogithub.ErrorResponse](err)
	if !ok {
		return err
	}
	message := refusal.Message
	if message == "" {
		message = http.StatusText(refusal.Response.StatusCode)
	}
	return fmt.Errorf("github.com answered %d: %s", refusal.Response.StatusCode, message)
}
