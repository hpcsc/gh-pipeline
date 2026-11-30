package server

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/view"
)

const (
	signInCookie            = "gh_pipeline_signin"
	signInStateCookiePrefix = "gh_pipeline_signin_state_"
	signInValueBytes        = 32
	listLifetime            = 10 * time.Minute
)

//go:embed templates/signin.html
var signInHTML string

type signIn struct {
	value          string
	viewer         *github.Viewer
	signOutAddress string

	mu         sync.Mutex
	list       []github.Repository
	listReadAt time.Time
}

func (in *signIn) repositories(ctx context.Context) ([]github.Repository, error) {
	in.mu.Lock()
	if time.Since(in.listReadAt) < listLifetime {
		defer in.mu.Unlock()
		return in.list, nil
	}
	in.mu.Unlock()

	list, err := in.viewer.Repositories(ctx)
	if err != nil {
		return nil, err
	}

	in.mu.Lock()
	defer in.mu.Unlock()
	in.list, in.listReadAt = list, time.Now()
	return list, nil
}

func (in *signIn) header() view.ViewerHeader {
	if in == nil {
		return view.ViewerHeader{}
	}
	return view.ViewerHeader{Login: in.viewer.Login, SignOutAddress: in.signOutAddress}
}

type signInKey struct{}

var _ view.Viewers = (*signIns)(nil)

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
		pages:         template.Must(template.New("signin").Funcs(template.FuncMap{"asset": view.AssetPath}).Parse(signInHTML)),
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
	if !found || in.viewer.Expired() {
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), signInKey{}, in)), true
}

func (s *signIns) ended(in *signIn) bool {
	s.mu.Lock()
	_, found := s.byValue[in.value]
	s.mu.Unlock()
	return !found || in.viewer.Expired()
}

func (s *signIns) ask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.refuse(w)
		return
	}

	signInPage := s.publicAddress.JoinPath("/signin")
	signInPage.RawQuery = url.Values{"page": {r.URL.EscapedPath()}}.Encode()
	http.Redirect(w, r, signInPage.String(), http.StatusSeeOther)
}

func (s *signIns) refuse(w http.ResponseWriter) {
	http.Error(w, "Sign in to the board with GitHub first.", http.StatusUnauthorized)
}

func (s *signIns) sendToGitHub(w http.ResponseWriter, r *http.Request) {
	app, ended := s.setup.gitHubApp()
	if !ended {
		s.sendToSetup(w, r)
		return
	}

	state := rand.Text()
	page := base64.RawURLEncoding.EncodeToString([]byte(r.URL.Query().Get("page")))
	http.SetCookie(w, s.stateCookie(state, page, int(stateLifetime.Seconds())))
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

	random := make([]byte, signInValueBytes)
	_, _ = rand.Read(random)
	encoded := base64.RawURLEncoding.EncodeToString(random)
	s.mu.Lock()
	if previous, err := r.Cookie(signInCookie); err == nil {
		delete(s.byValue, previous.Value)
	}
	for otherValue, other := range s.byValue {
		if other.viewer.Expired() {
			delete(s.byValue, otherValue)
		}
	}
	s.byValue[encoded] = &signIn{value: encoded, viewer: viewer, signOutAddress: s.publicAddress.JoinPath("/signout").String()}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{Name: signInCookie, Value: encoded, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, s.pageAddress(page), http.StatusSeeOther)
}

func (s *signIns) signOut(w http.ResponseWriter, r *http.Request) {
	s.end(w, signInOf(r))
	s.render(w, http.StatusOK, "signed-out", struct{ SignInAddress string }{s.publicAddress.JoinPath("/signin").String()})
}

func (s *signIns) end(w http.ResponseWriter, in *signIn) {
	s.mu.Lock()
	delete(s.byValue, in.value)
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: signInCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (s *signIns) HeaderOf(r *http.Request) view.ViewerHeader {
	return signInOf(r).header()
}

func (s *signIns) ListOrAskToSignIn(w http.ResponseWriter, r *http.Request) (repositories view.RepositoryList, message string, answered bool) {
	repositories, message, refused := s.listOf(r)
	if refused {
		s.end(w, signInOf(r))
		s.ask(w, r)
		return nil, "", true
	}
	return repositories, message, false
}

func (s *signIns) ListOrRefuse(w http.ResponseWriter, r *http.Request) (repositories view.RepositoryList, message string, answered bool) {
	repositories, message, refused := s.listOf(r)
	if refused {
		s.end(w, signInOf(r))
		s.refuse(w)
		return nil, "", true
	}
	return repositories, message, false
}

func (s *signIns) listOf(r *http.Request) (repositories view.RepositoryList, message string, refused bool) {
	call, cancel := context.WithTimeout(r.Context(), gitHubCallTimeout)
	defer cancel()
	list, err := signInOf(r).repositories(call)
	if errors.Is(err, github.ErrUserTokenRefused) {
		return nil, "", true
	}
	if err != nil {
		return nil, "The board cannot read your repositories from GitHub: " + err.Error(), false
	}
	return list, "", false
}

func (s *signIns) CanRead(r *http.Request) bool {
	if s.ended(signInOf(r)) {
		return false
	}
	repositories, _, _ := s.listOf(r)
	_, found := repositories.NamedBy(r)
	return found
}

func (s *signIns) takeState(w http.ResponseWriter, r *http.Request) (page string, fromThisBrowser bool) {
	state := r.URL.Query().Get("state")
	if state == "" {
		return "", false
	}

	cookie, err := r.Cookie(signInStateCookiePrefix + state)
	if err != nil {
		return "", false
	}
	http.SetCookie(w, s.stateCookie(state, "", -1))
	decoded, _ := base64.RawURLEncoding.DecodeString(cookie.Value)
	return string(decoded), true
}

func (s *signIns) stateCookie(state, page string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: signInStateCookiePrefix + state, Value: page, Path: "/signin", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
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
	s.render(w, status, "message", struct {
		Message       string
		SignInAddress string
	}{message, s.publicAddress.JoinPath("/signin").String()})
}

func (s *signIns) render(w http.ResponseWriter, status int, name string, data any) {
	w.WriteHeader(status)
	_ = s.pages.ExecuteTemplate(w, name, data)
}

func signInOf(r *http.Request) *signIn {
	in, _ := r.Context().Value(signInKey{}).(*signIn)
	return in
}
