package server

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
)

var (
	//go:embed scripts/htmx.min.js
	htmxScript []byte
	//go:embed scripts/htmx-ext-sse.min.js
	htmxSSEScript []byte
	//go:embed scripts/board.js
	boardScript []byte
)

type scripts struct {
	addresses map[string]string
	contents  map[string][]byte
}

func newScripts() *scripts {
	s := &scripts{addresses: map[string]string{}, contents: map[string][]byte{}}
	s.add("htmx.min.js", htmxScript)
	s.add("htmx-ext-sse.min.js", htmxSSEScript)
	s.add("board.js", boardScript)
	return s
}

func (s *scripts) add(name string, content []byte) {
	hash := sha256.Sum256(content)
	address := "/scripts/" + hex.EncodeToString(hash[:]) + "/" + name
	s.addresses[name] = address
	s.contents[address] = content
}

func (s *scripts) addressOf(name string) string {
	return s.addresses[name]
}

func (s *scripts) serve(w http.ResponseWriter, r *http.Request) {
	content, found := s.contents[r.URL.Path]
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(content)
}
