package github

import (
	"bytes"
	"io"
	"net/http"
	"sync"
)

type answerBefore struct {
	etag   string
	header http.Header
	body   []byte
}

func (a answerBefore) response() *http.Response {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        a.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(a.body)),
		ContentLength: int64(len(a.body)),
	}
}

type ifChangedTransport struct {
	base http.RoundTripper

	mu            sync.Mutex
	answersBefore map[string]answerBefore
}

func NewIfChangedTransport(base http.RoundTripper) http.RoundTripper {
	return &ifChangedTransport{base: base, answersBefore: map[string]answerBefore{}}
}

var _ http.RoundTripper = (*ifChangedTransport)(nil)

func (t *ifChangedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.Header.Get("If-None-Match") != "" {
		return t.base.RoundTrip(r)
	}

	url := r.URL.String()
	before, found := t.answerBefore(url)
	ifChanged := r
	if found {
		ifChanged = r.Clone(r.Context())
		ifChanged.Header.Set("If-None-Match", before.etag)
	}

	response, err := t.base.RoundTrip(ifChanged)
	if err != nil {
		return nil, err
	}
	switch {
	case found && response.StatusCode == http.StatusNotModified:
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		return before.response(), nil
	case response.StatusCode == http.StatusOK:
		return t.replaceAnswerBefore(url, response)
	default:
		return response, nil
	}
}

func (t *ifChangedTransport) answerBefore(url string) (answerBefore, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	before, found := t.answersBefore[url]
	return before, found
}

func (t *ifChangedTransport) replaceAnswerBefore(url string, response *http.Response) (*http.Response, error) {
	etag := response.Header.Get("ETag")
	if etag == "" {
		t.mu.Lock()
		delete(t.answersBefore, url)
		t.mu.Unlock()
		return response, nil
	}

	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return nil, err
	}

	t.mu.Lock()
	t.answersBefore[url] = answerBefore{etag: etag, header: response.Header.Clone(), body: body}
	t.mu.Unlock()
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}
