package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

const (
	stateCookie   = "gh_pipeline_setup_state"
	stateLifetime = time.Hour
	submitScript  = `document.getElementById("manifest").submit();`
)

//go:embed templates/setup.html
var setupHTML string

type setup struct {
	publicAddress *url.URL
	linkValue     string
	pages         *template.Template
	policy        string
}

func newSetup(publicAddress *url.URL, log *slog.Logger) *setup {
	submitHash := sha256.Sum256([]byte(submitScript))
	s := &setup{
		publicAddress: publicAddress,
		linkValue:     rand.Text(),
		pages:         template.Must(template.New("setup").Parse(setupHTML)),
		policy:        "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(submitHash[:]) + "'; frame-ancestors 'none'; base-uri 'none'",
	}
	log.Info("open the setup link to create the GitHub App of the board", "setup_link", s.setupLink())
	return s
}

func (s *setup) show(w http.ResponseWriter, r *http.Request) {
	if !s.isLinkValue(r.PathValue("value")) {
		s.showClosed(w, http.StatusOK)
		return
	}

	s.showButton(w, http.StatusOK, "", "")
}

func (s *setup) sendManifest(w http.ResponseWriter, r *http.Request) {
	if !s.isLinkValue(r.PathValue("value")) {
		s.showClosed(w, http.StatusForbidden)
		return
	}

	organization := strings.TrimSpace(r.PostFormValue("organization"))
	state := rand.Text()
	formAddress, manifest, err := github.NewManifest(s.publicAddress).Form(organization, state)
	if err != nil {
		s.showButton(w, http.StatusBadRequest, organization, err.Error())
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     stateCookie,
		Value:    state,
		Path:     "/setup",
		MaxAge:   int(stateLifetime.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	s.render(w, http.StatusOK, "send", struct {
		FormAddress string
		Manifest    string
		Script      template.JS
	}{formAddress, manifest, submitScript})
}

func (s *setup) showClosed(w http.ResponseWriter, status int) {
	s.render(w, status, "closed", nil)
}

func (s *setup) showButton(w http.ResponseWriter, status int, organization, message string) {
	s.render(w, status, "button", struct {
		SetupLink    string
		Organization string
		Message      string
	}{s.setupLink(), organization, message})
}

func (s *setup) isLinkValue(value string) bool {
	return subtle.ConstantTimeCompare([]byte(value), []byte(s.linkValue)) == 1
}

func (s *setup) setupLink() string {
	return s.publicAddress.JoinPath("/setup", s.linkValue).String()
}

func (s *setup) render(w http.ResponseWriter, status int, page string, data any) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", s.policy)
	w.WriteHeader(status)
	_ = s.pages.ExecuteTemplate(w, page, data)
}
