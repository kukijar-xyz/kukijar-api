package api

import (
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

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestAppleSignIn(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
	}))
	defer keys.Close()
	sum := sha256.Sum256([]byte("n1"))
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": "https://appleid.apple.com", "aud": "com.kuki.app",
		"sub": "apple-1", "email": "x@privaterelay.appleid.com", "email_verified": true, "nonce": hex.EncodeToString(sum[:]),
		"exp": time.Now().Add(time.Hour).Unix()})
	tok.Header["kid"] = "k1"
	idToken, _ := tok.SignedString(key)

	cfg := config.Config{AppURL: "https://kuki.test"}
	v := auth.NewVerifier("k")
	us := users.NewService(dbtest.Pool(t))
	body := map[string]string{"identity_token": idToken, "nonce": "n1", "name": "Amira Haddad"}

	off := client{t, New(Deps{Cfg: cfg, Verifier: v, Users: us})}
	off.want(404, "POST", "/api/v1/auth/apple", "", body)

	c := client{t, New(Deps{Cfg: cfg, Verifier: v, Users: us, Apple: auth.NewTestApple("com.kuki.app", keys.URL)})}
	c.want(401, "POST", "/api/v1/auth/apple", "", map[string]string{"identity_token": idToken, "nonce": "other"})
	first := c.want(200, "POST", "/api/v1/auth/apple", "", body)
	if first["onboarded"] != false || first["provider"] != "apple" || first["suggested_name"] != "Amira Haddad" {
		t.Fatalf("first apple sign-in: %v", first)
	}
	a, _ := v.Verify(first["token"].(string))
	again, _ := v.Verify(c.want(200, "POST", "/api/v1/auth/apple", "", body)["token"].(string))
	if a.UserID != again.UserID {
		t.Fatalf("the same Apple account signed in as two people: %s, %s", a.UserID, again.UserID)
	}
}
