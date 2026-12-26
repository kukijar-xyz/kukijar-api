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
const cookieReturn = "kk_return"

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
// ?return=mcp picks the second fixed one, the MCP server's, when MCP_URL is set.
func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request) {
	if !s.oauthReady(w, r) {
		return
	}
	challenge := r.URL.Query().Get("code_challenge")
	raw, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != challenge {
		writeErr(w, 422, "invalid", "Send an S256 PKCE challenge.", "code_challenge")
		return
	}
	ret := r.URL.Query().Get("return")
	if ret != "" && (ret != "mcp" || s.Cfg.MCPURL == "") {
		writeErr(w, 422, "invalid", "Unknown return.", "return")
		return
	}
	verifier, state := auth.NewPKCE()
	s.flowCookie(w, cookiePKCE, verifier, 900)
	s.flowCookie(w, cookieChallenge, challenge, 900)
	s.flowCookie(w, cookieReturn, ret, 900) // also when empty: replaces a "mcp" left by an abandoned MCP sign-in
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
	ret, _ := r.Cookie(cookieReturn)
	for _, name := range []string{cookiePKCE, cookieChallenge, cookieReturn} {
		s.flowCookie(w, name, "", -1)
	}
	if ve != nil || ce != nil || verifier.Value == "" || challenge.Value == "" ||
		subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(auth.Challenge(verifier.Value))) != 1 {
		writeErr(w, 400, "invalid", "That sign-in didn't match this browser. Try again.", "state")
		return
	}
	back := s.Cfg.PublicURL() + "/auth/callback"
	if ret != nil && ret.Value == "mcp" && s.Cfg.MCPURL != "" {
		back = s.Cfg.MCPURL + "/oauth/callback"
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
