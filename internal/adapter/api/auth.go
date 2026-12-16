package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

func (s *Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/token", s.token)
	mux.HandleFunc("POST /api/v1/auth/refresh", s.refresh)
	mux.HandleFunc("POST /api/v1/auth/apple", s.apple)
}

type Token struct {
	Token         string    `json:"token"`
	ExpiresAt     time.Time `json:"expires_at"`
	Onboarded     bool      `json:"onboarded"` // false: create the profile with POST /api/v1/me first
	Provider      string    `json:"provider"`
	SuggestedName string    `json:"suggested_name,omitempty"` // from the provider, to prefill onboarding
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request, a auth.Actor) {
	_, err := s.Users.Get(r.Context(), a.UserID)
	if err != nil && !errors.Is(err, apperr.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	onboarded := err == nil
	writeJSON(w, http.StatusOK, Token{Token: s.Verifier.Issue(a), ExpiresAt: time.Now().Add(auth.SessionTTL),
		Onboarded: onboarded, Provider: a.Provider, SuggestedName: a.Name})
}

// token trades the code from a GitHub or Google sign-in started with /auth/{provider}?app_challenge=
// (handed to the app at MOBILE_REDIRECT_URL) and the app's PKCE verifier for a session token.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.Verifier.RedeemHandoff(in.Code, in.CodeVerifier)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "That sign-in expired or didn't match. Try again.", "")
		return
	}
	s.issue(w, r, *a)
}

// refresh swaps a valid token for a fresh 30-day one; the app calls it on launch, as the web renews its cookie.
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
		return
	}
	s.issue(w, r, *a)
}

// apple signs in with the identity token from Sign in with Apple on iOS. Apple shares the person's name
// with the app on their first sign-in only, so the app passes it along to prefill onboarding.
func (s *Server) apple(w http.ResponseWriter, r *http.Request) {
	if s.Apple == nil {
		writeErr(w, http.StatusNotFound, "not_found", "Sign in with Apple isn't set up.", "")
		return
	}
	var in struct {
		IdentityToken string `json:"identity_token"`
		Nonce         string `json:"nonce"` // the raw nonce; the request to Apple carried its SHA-256
		Name          string `json:"name"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	id, err := s.Apple.Verify(r.Context(), in.IdentityToken, in.Nonce)
	if err != nil {
		slog.InfoContext(r.Context(), "apple sign-in refused", "err", err)
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in with Apple didn't work. Try again.", "")
		return
	}
	userID, err := s.Users.SignIn(r.Context(), id.Provider, id.Subject, id.Email)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.issue(w, r, auth.Actor{UserID: userID, Email: id.Email, Name: in.Name, Provider: id.Provider})
}
