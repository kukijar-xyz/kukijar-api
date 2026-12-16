package api

import (
	"crypto/subtle"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const cookiePKCE = "kk_pkce"
const cookieChallenge = "kk_challenge"
const cookieTarget = "kk_target"

func (s *Server) flowCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/auth/", MaxAge: age,
		HttpOnly: true, Secure: strings.HasPrefix(s.Cfg.AppURL, "https://"), SameSite: http.SameSiteLaxMode})
}

func (s *Server) oauthReady(w http.ResponseWriter, r *http.Request) bool {
	p := r.PathValue("provider")
	if s.Auth == nil || s.Users == nil || (p != "github" && p != "google") {
		writeErr(w, 404, "not_found", "Sign-in is not configured for this provider.", "")
		return false
	}
	return true
}

// oauthStart uses a fixed return URL; a client-supplied redirect can never receive a sign-in code.
func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request) {
	if !s.oauthReady(w, r) {
		return
	}
	challenge, target := r.URL.Query().Get("code_challenge"), "web"
	if mobile := r.URL.Query().Get("app_challenge"); mobile != "" {
		if s.Cfg.MobileRedirect == "" {
			writeErr(w, 404, "not_found", "Mobile sign-in is not configured.", "")
			return
		}
		if challenge != "" {
			writeErr(w, 422, "invalid", "Send only one challenge.", "code_challenge")
			return
		}
		challenge, target = mobile, "mobile"
	}
	raw, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != challenge {
		writeErr(w, 422, "invalid", "Send an S256 PKCE challenge.", "code_challenge")
		return
	}
	verifier, state := auth.NewPKCE()
	s.flowCookie(w, cookiePKCE, verifier, 900)
	s.flowCookie(w, cookieChallenge, challenge, 900)
	s.flowCookie(w, cookieTarget, target, 900)
	http.Redirect(w, r, s.Auth.AuthorizeURL(r.PathValue("provider"), s.callbackURL(r), state), http.StatusSeeOther)
}

func (s *Server) callbackURL(r *http.Request) string {
	return s.Cfg.AppURL + "/auth/" + r.PathValue("provider") + "/callback"
}

func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	if !s.oauthReady(w, r) {
		return
	}
	verifier, ve := r.Cookie(cookiePKCE)
	challenge, ce := r.Cookie(cookieChallenge)
	target, te := r.Cookie(cookieTarget)
	for _, name := range []string{cookiePKCE, cookieChallenge, cookieTarget} {
		s.flowCookie(w, name, "", -1)
	}
	if ve != nil || ce != nil || te != nil || verifier.Value == "" || challenge.Value == "" ||
		subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(auth.Challenge(verifier.Value))) != 1 {
		writeErr(w, 400, "invalid", "That sign-in didn't match this browser. Try again.", "state")
		return
	}
	back := s.Cfg.PublicURL() + "/auth/callback"
	if target.Value == "mobile" && s.Cfg.MobileRedirect != "" {
		back = s.Cfg.MobileRedirect
	} else if target.Value != "web" {
		writeErr(w, 400, "invalid", "Invalid sign-in target.", "")
		return
	}
	finish := func(key, value string) {
		u, err := url.Parse(back)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		q := u.Query()
		q.Set(key, value)
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.String(), http.StatusSeeOther)
	}
	if r.URL.Query().Get("error") != "" {
		finish("error", "cancelled")
		return
	}
	if r.URL.Query().Get("code") == "" {
		finish("error", "failed")
		return
	}
	id, err := s.Auth.SignIn(r.Context(), r.PathValue("provider"), r.URL.Query().Get("code"), verifier.Value, s.callbackURL(r))
	var userID string
	if err == nil {
		userID, err = s.Users.SignIn(r.Context(), id.Provider, id.Subject, id.Email)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "sign-in failed", "err", err)
		finish("error", "failed")
		return
	}
	a := auth.Actor{UserID: userID, Email: id.Email, Name: id.Name, Username: id.Username, Provider: id.Provider}
	finish("code", s.Verifier.IssueHandoff(a, challenge.Value))
}
