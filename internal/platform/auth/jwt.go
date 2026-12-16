package auth

import (
	"context"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Actor is whoever makes the request; services take it instead of http.Request.
type Actor struct {
	UserID   string
	Email    string
	Name     string // from the identity provider, used to prefill onboarding
	Username string
	Provider string    // "github", "google" or "apple"
	IssuedAt time.Time // when the session token was issued; zero for dev sign-in
}

type actorKey struct{}

func WithActor(ctx context.Context, a *Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the signed-in actor or nil.
func ActorFrom(ctx context.Context) *Actor {
	a, _ := ctx.Value(actorKey{}).(*Actor)
	return a
}

const (
	issuer     = "kukijar"
	SessionTTL = 30 * 24 * time.Hour // as with Supabase here: 30-day cookies, reset when the hourly token refreshes
	RenewAfter = time.Hour           // Supabase's default access-token lifetime
)

// Verifier issues and checks the app's own session tokens (HS256, keyed by SESSION_COOKIE_SECRET).
type Verifier struct {
	key []byte
}

func NewVerifier(secret string) *Verifier {
	return &Verifier{key: []byte("session:" + secret)} // distinct from the dev-login signing key
}

type claims struct {
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Username string `json:"user_name,omitempty"`
	Provider string `json:"provider"`
	jwt.RegisteredClaims
}

// Issue returns a session token for a, valid for SessionTTL.
func (v *Verifier) Issue(a Actor) string {
	now := time.Now()
	s, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{a.Email, a.Name, a.Username, a.Provider, jwt.RegisteredClaims{
		Subject: a.UserID, Issuer: issuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(SessionTTL)),
	}}).SignedString(v.key)
	return s
}

// Verify returns the actor for a valid, unexpired token.
func (v *Verifier) Verify(token string) (*Actor, error) {
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return v.key, nil },
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithIssuedAt(),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}
	if c.Subject == "" || c.IssuedAt == nil {
		return nil, errors.New("token has no subject or issue time")
	}
	return &Actor{UserID: c.Subject, Email: c.Email, Name: c.Name, Username: c.Username,
		Provider: c.Provider, IssuedAt: c.IssuedAt.Time}, nil
}
