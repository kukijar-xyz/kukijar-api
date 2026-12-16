package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerify(t *testing.T) {
	v := NewVerifier("secret")
	tok := v.Issue(Actor{UserID: "u1", Email: "a@b.c", Name: "Orkan H", Username: "orkan", Provider: "github"})
	if a, err := v.Verify(tok); err != nil || a.UserID != "u1" || a.Email != "a@b.c" || a.Name != "Orkan H" ||
		a.Username != "orkan" || a.Provider != "github" || time.Since(a.IssuedAt) > time.Minute {
		t.Fatalf("valid token: %+v %v", a, err)
	}

	sign := func(key []byte, m jwt.SigningMethod, mod func(jwt.MapClaims)) string {
		c := jwt.MapClaims{"sub": "u1", "iss": issuer, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
		mod(c)
		s, _ := jwt.NewWithClaims(m, c).SignedString(key)
		return s
	}
	key := []byte("session:secret")
	keep := func(jwt.MapClaims) {}
	if _, err := v.Verify(sign(key, jwt.SigningMethodHS256, keep)); err != nil {
		t.Fatalf("hand-signed valid token: %v", err)
	}
	bad := map[string]string{
		"other secret":     NewVerifier("other").Issue(Actor{UserID: "u1"}),
		"dev-login key":    sign([]byte("dev-login:secret"), jwt.SigningMethodHS256, keep),
		"HS512":            sign(key, jwt.SigningMethodHS512, keep),
		"expired":          sign(key, jwt.SigningMethodHS256, func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() }),
		"no exp":           sign(key, jwt.SigningMethodHS256, func(c jwt.MapClaims) { delete(c, "exp") }),
		"no iat":           sign(key, jwt.SigningMethodHS256, func(c jwt.MapClaims) { delete(c, "iat") }),
		"no sub":           sign(key, jwt.SigningMethodHS256, func(c jwt.MapClaims) { delete(c, "sub") }),
		"old Supabase iss": sign(key, jwt.SigningMethodHS256, func(c jwt.MapClaims) { c["iss"] = "https://x.supabase.co/auth/v1" }),
		"none alg":         "eyJhbGciOiJub25lIn0.eyJzdWIiOiJ1MSJ9.",
	}
	for name, tok := range bad {
		if _, err := v.Verify(tok); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
