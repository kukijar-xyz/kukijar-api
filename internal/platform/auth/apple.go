package auth

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	appleIssuer  = "https://appleid.apple.com"
	appleKeysURL = "https://appleid.apple.com/auth/keys"
)

// Apple checks the identity token that Sign in with Apple gives the iOS app. There is no code exchange
// and no client secret: the token is signed by one of Apple's published keys, for our bundle ID.
type Apple struct {
	audience string // the app's bundle ID
	keysURL  string
	http     *http.Client

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func NewApple(bundleID string) *Apple { return NewTestApple(bundleID, appleKeysURL) }

// NewTestApple reads Apple's keys from keysURL; used by tests.
func NewTestApple(bundleID, keysURL string) *Apple {
	return &Apple{audience: bundleID, keysURL: keysURL, http: &http.Client{Timeout: 10 * time.Second}}
}

type appleClaims struct {
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"` // Apple has sent both "true" and true
	Nonce         string `json:"nonce"`
	jwt.RegisteredClaims
}

// Verify checks an identity token and the raw nonce whose SHA-256 the app put in the sign-in request,
// so a token lifted from somewhere else can't be replayed. Name is never in the token: Apple gives it
// to the app on the first sign-in only.
func (a *Apple) Verify(ctx context.Context, token, nonce string) (*Identity, error) {
	var c appleClaims
	_, err := jwt.ParseWithClaims(token, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return a.key(ctx, kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(appleIssuer), jwt.WithAudience(a.audience), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(nonce))
	if c.Subject == "" || nonce == "" || subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(hex.EncodeToString(sum[:]))) != 1 {
		return nil, errors.New("apple token has no subject or a different nonce")
	}
	id := &Identity{Provider: "apple", Subject: c.Subject}
	if v := fmt.Sprint(c.EmailVerified); v == "true" {
		id.Email = c.Email // may be a private relay address; still verified, still links accounts only by exact match
	}
	return id, nil
}

// key returns Apple's public key by id, refetching the set when an unknown id shows up (Apple rotates keys),
// at most once a minute so bad tokens can't make us hammer Apple.
func (a *Apple) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if k, ok := a.keys[kid]; ok {
		return k, nil
	}
	if time.Since(a.fetched) < time.Minute {
		return nil, fmt.Errorf("unknown apple key %q", kid)
	}
	a.fetched = time.Now()
	keys, err := a.fetch(ctx)
	if err != nil {
		return nil, err
	}
	a.keys = keys
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("unknown apple key %q", kid)
}

func (a *Apple) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.keysURL, nil)
	res, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apple keys: %s", res.Status)
	}
	var set struct {
		Keys []struct{ Kty, Kid, N, E string }
	}
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
		return nil, err
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || errN != nil || errE != nil {
			continue
		}
		out[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	return out, nil
}
