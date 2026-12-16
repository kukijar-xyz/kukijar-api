package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// FakeApple serves a key set like Apple's and signs identity tokens with it.
type FakeApple struct {
	URL   string
	key   *rsa.PrivateKey
	Fetch int
}

func NewFakeApple(t *testing.T) *FakeApple {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &FakeApple{key: k}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Fetch++
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "k1", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(k.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes())}}})
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// Token signs claims; mod changes the defaults (aud com.kuki.app, raw nonce "n1").
func (f *FakeApple) Token(mod func(jwt.MapClaims, *jwt.Token)) string {
	sum := sha256.Sum256([]byte("n1"))
	c := jwt.MapClaims{"iss": appleIssuer, "aud": "com.kuki.app", "sub": "apple-1", "email": "a@privaterelay.appleid.com",
		"email_verified": "true", "nonce": hex.EncodeToString(sum[:]), "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	tok.Header["kid"] = "k1"
	if mod != nil {
		mod(c, tok)
	}
	s, _ := tok.SignedString(f.key)
	return s
}

func TestApple(t *testing.T) {
	f := NewFakeApple(t)
	a := NewTestApple("com.kuki.app", f.URL)
	ctx := context.Background()

	id, err := a.Verify(ctx, f.Token(nil), "n1")
	if err != nil || id.Provider != "apple" || id.Subject != "apple-1" || id.Email != "a@privaterelay.appleid.com" {
		t.Fatalf("valid token: %+v %v", id, err)
	}
	if id, _ := a.Verify(ctx, f.Token(func(c jwt.MapClaims, _ *jwt.Token) { c["email_verified"] = false }), "n1"); id.Email != "" {
		t.Errorf("unverified email kept: %q", id.Email)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": appleIssuer, "aud": "com.kuki.app", "sub": "x",
		"exp": time.Now().Add(time.Hour).Unix()})
	forged.Header["kid"] = "k1"
	forgedTok, _ := forged.SignedString(other)
	bad := map[string]string{
		"wrong nonce":  f.Token(nil),
		"other app":    f.Token(func(c jwt.MapClaims, _ *jwt.Token) { c["aud"] = "com.other" }),
		"other issuer": f.Token(func(c jwt.MapClaims, _ *jwt.Token) { c["iss"] = "https://evil" }),
		"expired":      f.Token(func(c jwt.MapClaims, _ *jwt.Token) { c["exp"] = time.Now().Add(-time.Minute).Unix() }),
		"no subject":   f.Token(func(c jwt.MapClaims, _ *jwt.Token) { delete(c, "sub") }),
		"unknown key":  f.Token(func(_ jwt.MapClaims, t *jwt.Token) { t.Header["kid"] = "k9" }),
		"forged":       forgedTok,
	}
	for name, tok := range bad {
		nonce := "n1"
		if name == "wrong nonce" {
			nonce = "n2"
		}
		if _, err := a.Verify(ctx, tok, nonce); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if f.Fetch != 1 {
		t.Errorf("fetched Apple's keys %d times, want once (cached, refetch at most once a minute)", f.Fetch)
	}
}
