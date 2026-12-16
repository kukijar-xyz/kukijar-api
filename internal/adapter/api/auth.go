package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

func (s *Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/token", s.token)
	mux.HandleFunc("POST /api/v1/auth/refresh", s.refresh)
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

// token exchanges the frontend callback code and its PKCE verifier for a session token.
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

// refresh swaps a valid token for a fresh 30-day one.
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
		return
	}
	s.issue(w, r, *a)
}
