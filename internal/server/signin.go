package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

const (
	signInCookie      = "gh_pipeline_signin"
	signInStateCookie = "gh_pipeline_signin_state"
	signInValueBytes  = 32
)

//go:embed templates/signin.html
var signInHTML string

type signIn struct {
	viewer *github.Viewer
}

func (in *signIn) repositories(ctx context.Context) ([]github.Repository, error) {
	return in.viewer.Repositories(ctx)
}

type signInKey struct{}

type signIns struct {
	publicAddress *url.URL
	setup         *setup
	httpClient    *http.Client
	pages         *template.Template

	mu      sync.Mutex
	byValue map[string]*signIn
}

func newSignIns(config Config, publicAddress *url.URL, setup *setup) *signIns {
	return &signIns{
		publicAddress: publicAddress,
		setup:         setup,
		httpClient:    config.HTTPClient,
		pages:         template.Must(template.New("signin").Parse(signInHTML)),
		byValue:       map[string]*signIn{},
	}
}

func (s *signIns) attach(r *http.Request) (*http.Request, bool) {
	cookie, err := r.Cookie(signInCookie)
	if err != nil {
		return r, false
	}

	s.mu.Lock()
	in, found := s.byValue[cookie.Value]
	s.mu.Unlock()
	if !found {
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), signInKey{}, in)), true
}

func (s *signIns) attached(r *http.Request) *signIn {
	in, _ := r.Context().Value(signInKey{}).(*signIn)
	return in
}

func (s *signIns) ask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Sign in to the board with GitHub first.", http.StatusUnauthorized)
		return
	}

	signInPage := s.publicAddress.JoinPath("/signin")
	signInPage.RawQuery = url.Values{"page": {r.URL.EscapedPath()}}.Encode()
	http.Redirect(w, r, signInPage.String(), http.StatusSeeOther)
}

func (s *signIns) sendToGitHub(w http.ResponseWriter, r *http.Request) {
	app, ended := s.setup.gitHubApp()
	if !ended {
		s.sendToSetup(w, r)
		return
	}

	state := rand.Text()
	page := base64.RawURLEncoding.EncodeToString([]byte(r.URL.Query().Get("page")))
	http.SetCookie(w, s.stateCookie(state+"."+page, int(stateLifetime.Seconds())))
	http.Redirect(w, r, app.SignInAddress(s.publicAddress.JoinPath("/signin/done").String(), state), http.StatusSeeOther)
}

func (s *signIns) complete(w http.ResponseWriter, r *http.Request) {
	app, ended := s.setup.gitHubApp()
	if !ended {
		s.sendToSetup(w, r)
		return
	}

	page, fromThisBrowser := s.takeState(w, r)
	query := r.URL.Query()
	switch {
	case !fromThisBrowser:
		s.showMessage(w, http.StatusBadRequest, "This return from GitHub does not come from a sign-in that this browser started in the last hour.")
		return
	case query.Get("error") != "":
		s.showMessage(w, http.StatusBadRequest, "GitHub did not sign you in: "+query.Get("error_description"))
		return
	case query.Get("code") == "":
		s.showMessage(w, http.StatusBadRequest, "This return from GitHub has no code.")
		return
	}

	call, cancel := context.WithTimeout(r.Context(), gitHubCallTimeout)
	defer cancel()
	viewer, err := app.SignIn(call, s.httpClient, query.Get("code"))
	if err != nil {
		s.showMessage(w, http.StatusBadGateway, "GitHub did not sign you in: "+err.Error())
		return
	}

	value := make([]byte, signInValueBytes)
	_, _ = rand.Read(value)
	encoded := base64.RawURLEncoding.EncodeToString(value)
	s.mu.Lock()
	s.byValue[encoded] = &signIn{viewer: viewer}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{Name: signInCookie, Value: encoded, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, s.pageAddress(page), http.StatusSeeOther)
}

func (s *signIns) takeState(w http.ResponseWriter, r *http.Request) (page string, fromThisBrowser bool) {
	http.SetCookie(w, s.stateCookie("", -1))
	cookie, err := r.Cookie(signInStateCookie)
	if err != nil {
		return "", false
	}

	state, encodedPage, _ := strings.Cut(cookie.Value, ".")
	returned := r.URL.Query().Get("state")
	if returned == "" || subtle.ConstantTimeCompare([]byte(state), []byte(returned)) != 1 {
		return "", false
	}
	decoded, _ := base64.RawURLEncoding.DecodeString(encodedPage)
	return string(decoded), true
}

func (s *signIns) stateCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: signInStateCookie, Value: value, Path: "/signin", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
}

func (s *signIns) pageAddress(page string) string {
	address := s.publicAddress.JoinPath("/")
	parsed, err := url.Parse(page)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/") {
		return address.String()
	}

	address.Path, address.RawPath = parsed.Path, parsed.RawPath
	return address.String()
}

func (s *signIns) sendToSetup(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.publicAddress.JoinPath("/setup").String(), http.StatusSeeOther)
}

func (s *signIns) showMessage(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = s.pages.ExecuteTemplate(w, "message", struct {
		Message       string
		SignInAddress string
	}{message, s.publicAddress.JoinPath("/signin").String()})
}
