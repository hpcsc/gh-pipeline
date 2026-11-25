package github

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	gogithub "github.com/google/go-github/v93/github"
)

var ErrNoValidSignature = errors.New("has no valid signature of the webhook secret")

type Delivery struct {
	ID      string
	Event   string
	Payload []byte
}

func ReadDelivery(r *http.Request, webhookSecret string) (Delivery, error) {
	id := gogithub.DeliveryID(r)
	signature := r.Header.Get("X-Hub-Signature-256")
	if webhookSecret == "" || !strings.HasPrefix(signature, "sha256=") {
		return Delivery{}, fmt.Errorf("the request of the delivery %q %w", id, ErrNoValidSignature)
	}

	payload, err := io.ReadAll(r.Body)
	if err != nil {
		return Delivery{}, fmt.Errorf("the server cannot read the request of the delivery %q: %w", id, err)
	}
	if err := gogithub.ValidateSignature(signature, payload, []byte(webhookSecret)); err != nil {
		return Delivery{}, fmt.Errorf("the request of the delivery %q %w", id, ErrNoValidSignature)
	}

	if id == "" {
		return Delivery{}, errors.New("a signed request with no X-GitHub-Delivery is no delivery")
	}
	event := gogithub.WebHookType(r)
	if event == "" {
		return Delivery{}, fmt.Errorf("the signed request of the delivery %q has no X-GitHub-Event, so it is no delivery", id)
	}
	return Delivery{ID: id, Event: event, Payload: payload}, nil
}
