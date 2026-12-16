package auth

import (
	"crypto/subtle"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// HandoffTTL is how long the mobile app has to trade a sign-in handoff code for a session token.
const HandoffTTL = 2 * time.Minute

type handoffClaims struct {
	claims
	Challenge string `json:"chl"`
}

// IssueHandoff ends a browser sign-in started by the mobile app: a short-lived code that only the holder
// of the PKCE verifier behind challenge can redeem, so an app that intercepts the redirect gets nothing.
func (v *Verifier) IssueHandoff(a Actor, challenge string) string {
	now := time.Now()
	c := handoffClaims{claims{a.Email, a.Name, a.Username, a.Provider, jwt.RegisteredClaims{
		Subject: a.UserID, Issuer: issuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(HandoffTTL)),
	}}, challenge}
	s, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(v.handoffKey())
	return s
}

// RedeemHandoff checks a handoff code against the app's PKCE verifier and returns who signed in.
func (v *Verifier) RedeemHandoff(code, verifier string) (*Actor, error) {
	var c handoffClaims
	_, err := jwt.ParseWithClaims(code, &c, func(*jwt.Token) (any, error) { return v.handoffKey(), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if c.Subject == "" || c.Challenge == "" || verifier == "" ||
		subtle.ConstantTimeCompare([]byte(Challenge(verifier)), []byte(c.Challenge)) != 1 {
		return nil, errors.New("handoff code does not match the verifier")
	}
	return &Actor{UserID: c.Subject, Email: c.Email, Name: c.Name, Username: c.Username, Provider: c.Provider}, nil
}

// handoffKey differs from the session key, so a handoff code never works as a Bearer token or the reverse.
func (v *Verifier) handoffKey() []byte { return append([]byte("handoff:"), v.key...) }
