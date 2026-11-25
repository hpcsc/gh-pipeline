package server

import (
	"context"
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
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

const (
	stateCookie   = "gh_pipeline_setup_state"
	stateLifetime = time.Hour
	submitScript  = `document.getElementById("manifest").submit();`
	startAgain    = "Open the setup link from the server log to start the setup again."
)

//go:embed templates/setup.html
var setupHTML string

type setup struct {
	publicAddress   *url.URL
	credentialsFile credentialsFile
	httpClient      *http.Client
	log             *slog.Logger
	linkValue       string
	pages           *template.Template
	policy          string

	mu     sync.Mutex
	states map[string]time.Time
	app    *github.App
}

func newSetup(config Config, publicAddress *url.URL) (*setup, error) {
	submitHash := sha256.Sum256([]byte(submitScript))
	s := &setup{
		publicAddress:   publicAddress,
		credentialsFile: newCredentialsFile(config.DataFolder),
		httpClient:      config.HTTPClient,
		log:             config.Log,
		linkValue:       rand.Text(),
		pages:           template.Must(template.New("setup").Parse(setupHTML)),
		policy:          "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(submitHash[:]) + "'; frame-ancestors 'none'; base-uri 'none'",
		states:          map[string]time.Time{},
	}

	app, err := s.credentialsFile.read()
	if err != nil {
		return nil, err
	}
	if app != nil {
		s.app = app
		s.log.Info("the board uses the GitHub App of its credentials file", "app", app.Name, "owner", app.Owner)
		return s, nil
	}

	s.log.Info("open the setup link to create the GitHub App of the board", "setup_link", s.setupLink())
	return s, nil
}

func (s *setup) gitHubApp() (github.App, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.app == nil {
		return github.App{}, false
	}
	return *s.app, true
}

func (s *setup) show(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case s.app != nil:
		s.showApp(w, http.StatusOK, "")
	case s.isLinkValue(r.PathValue("value")):
		s.showButton(w, http.StatusOK, "", "")
	default:
		s.showWithoutLink(w, http.StatusOK)
	}
}

func (s *setup) sendManifest(w http.ResponseWriter, r *http.Request) {
	const maxButtonForm = 4 << 10
	withLinkValue := s.isLinkValue(r.PathValue("value"))
	var organization string
	if withLinkValue {
		r.Body = http.MaxBytesReader(w, r.Body, maxButtonForm)
		if err := r.ParseForm(); err != nil {
			s.showMessage(w, http.StatusBadRequest, "The server cannot read the form of the button: "+err.Error()+".")
			return
		}
		organization = strings.TrimSpace(r.PostForm.Get("organization"))
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.app != nil {
		s.showApp(w, http.StatusConflict, "The setup of the board has ended, so the button sends nothing to GitHub.")
		return
	}
	if !withLinkValue {
		s.showWithoutLink(w, http.StatusForbidden)
		return
	}

	state := rand.Text()
	formAddress, manifest, err := github.NewManifest(s.publicAddress).Form(organization, state)
	if err != nil {
		s.showButton(w, http.StatusBadRequest, organization, err.Error())
		return
	}

	s.states[state] = time.Now()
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

func (s *setup) complete(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.app != nil {
		s.showApp(w, http.StatusConflict, "The setup of the board has ended, and the board uses the App on this page. GitHub keeps the App that this return created until you delete it in the settings of its owner on GitHub.")
		return
	}

	code := r.URL.Query().Get("code")
	if !s.takeState(r) || code == "" {
		s.showMessage(w, http.StatusBadRequest, "This return from GitHub has no code, or it does not come from the button that this browser clicked in the last hour. "+startAgain)
		return
	}

	call, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), gitHubCallTimeout)
	defer cancel()
	app, err := github.CompleteManifest(call, s.httpClient, code)
	if err != nil {
		s.showMessage(w, http.StatusBadGateway, "GitHub did not give the credentials of the App: "+err.Error()+". GitHub keeps the App that it created until you delete it in the settings of its owner on GitHub. "+startAgain)
		return
	}
	if err := s.credentialsFile.write(app); err != nil {
		s.showMessage(w, http.StatusInternalServerError, err.Error()+". GitHub keeps the App that it created until you delete it in the settings of its owner on GitHub. "+startAgain)
		return
	}

	s.app = &app
	s.log.Info("the setup of the board has ended", "app", app.Name, "owner", app.Owner)
	s.showApp(w, http.StatusOK, "")
}

func (s *setup) takeState(r *http.Request) bool {
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(stateCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		return false
	}

	issued, ok := s.states[state]
	delete(s.states, state)
	return ok && time.Since(issued) <= stateLifetime
}

func (s *setup) showWithoutLink(w http.ResponseWriter, status int) {
	s.render(w, status, "without-link", nil)
}

func (s *setup) showButton(w http.ResponseWriter, status int, organization, message string) {
	s.render(w, status, "button", struct {
		SetupLink    string
		Organization string
		Message      string
	}{s.setupLink(), organization, message})
}

func (s *setup) showMessage(w http.ResponseWriter, status int, message string) {
	s.render(w, status, "message", message)
}

func (s *setup) showApp(w http.ResponseWriter, status int, message string) {
	s.render(w, status, "app", struct {
		Name           string
		Owner          string
		InstallAddress string
		Message        string
	}{s.app.Name, s.app.Owner, s.app.InstallAddress(), message})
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
