package server

import (
	"crypto/rand"
	"net/http"
	"net/url"
)

const signInStateCookie = "gh_pipeline_signin_state"

type signIns struct {
	publicAddress *url.URL
	setup         *setup
}

func newSignIns(publicAddress *url.URL, setup *setup) *signIns {
	return &signIns{publicAddress: publicAddress, setup: setup}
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
		http.Redirect(w, r, s.publicAddress.JoinPath("/setup").String(), http.StatusSeeOther)
		return
	}

	state := rand.Text()
	http.SetCookie(w, &http.Cookie{
		Name:     signInStateCookie,
		Value:    state,
		Path:     "/signin",
		MaxAge:   int(stateLifetime.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, app.SignInAddress(s.publicAddress.JoinPath("/signin/done").String(), state), http.StatusSeeOther)
}
