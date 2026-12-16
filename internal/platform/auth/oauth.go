// Package auth signs people in with GitHub or Google (OAuth code flow with PKCE) or, in the iOS app, Apple,
// and issues the app's own session tokens.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type provider struct {
	authURL, tokenURL, scope string
	clientID, clientSecret   string
}

type Client struct {
	providers map[string]provider
	githubAPI string // https://api.github.com
	googleAPI string // https://openidconnect.googleapis.com
	http      *http.Client
}

func NewClient(githubID, githubSecret, googleID, googleSecret string) *Client {
	return &Client{
		providers: map[string]provider{
			"github": {"https://github.com/login/oauth/authorize", "https://github.com/login/oauth/access_token",
				"read:user user:email", githubID, githubSecret},
			// basic scopes need no Google app verification
			"google": {"https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token",
				"openid email profile", googleID, googleSecret},
		},
		githubAPI: "https://api.github.com",
		googleAPI: "https://openidconnect.googleapis.com",
		http:      &http.Client{Timeout: 10 * time.Second},
	}
}

// NewTestClient points every provider endpoint at baseURL; used by tests.
func NewTestClient(baseURL string) *Client {
	c := NewClient("gh-id", "gh-secret", "g-id", "g-secret")
	for name, p := range c.providers {
		p.authURL, p.tokenURL = baseURL+"/"+name+"/authorize", baseURL+"/"+name+"/token"
		c.providers[name] = p
	}
	c.githubAPI, c.googleAPI = baseURL+"/github/api", baseURL+"/google/api"
	return c
}

// NewPKCE returns a random verifier and its S256 challenge.
func NewPKCE() (verifier, challenge string) {
	b := make([]byte, 32)
	rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	return verifier, Challenge(verifier)
}

func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthorizeURL is the provider's consent screen. The challenge doubles as the OAuth state: only the browser
// holding the matching verifier cookie can finish the flow.
func (c *Client) AuthorizeURL(name, redirectURI, challenge string) string {
	p := c.providers[name]
	return p.authURL + "?" + url.Values{
		"client_id":             {p.clientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"scope":                 {p.scope},
		"state":                 {challenge},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()
}

// Identity is who the provider says signed in.
type Identity struct {
	Provider string
	Subject  string // stable account id at the provider
	Email    string // verified email, or empty
	Name     string
	Username string // GitHub login; empty for Google
}

// SignIn swaps the callback code for an access token and reads the account it belongs to.
func (c *Client) SignIn(ctx context.Context, name, code, verifier, redirectURI string) (*Identity, error) {
	p, ok := c.providers[name]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", name)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {p.clientID}, "client_secret": {p.clientSecret}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := c.do(req, &tok); err != nil {
		return nil, fmt.Errorf("%s token: %w", name, err)
	}
	if tok.AccessToken == "" { // GitHub answers 200 with an error body
		return nil, fmt.Errorf("%s token: %s %s", name, tok.Error, tok.Description)
	}
	if name == "github" {
		return c.github(ctx, tok.AccessToken)
	}
	return c.google(ctx, tok.AccessToken)
}

func (c *Client) github(ctx context.Context, token string) (*Identity, error) {
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := c.get(ctx, c.githubAPI+"/user", token, &u); err != nil {
		return nil, fmt.Errorf("github user: %w", err)
	}
	if u.ID == 0 {
		return nil, fmt.Errorf("github user has no id")
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := c.get(ctx, c.githubAPI+"/user/emails", token, &emails); err != nil {
		return nil, fmt.Errorf("github emails: %w", err)
	}
	id := &Identity{Provider: "github", Subject: strconv.FormatInt(u.ID, 10), Name: u.Name, Username: u.Login}
	for _, e := range emails {
		if e.Primary && e.Verified {
			id.Email = e.Email
		}
	}
	return id, nil
}

func (c *Client) google(ctx context.Context, token string) (*Identity, error) {
	var u struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := c.get(ctx, c.googleAPI+"/v1/userinfo", token, &u); err != nil {
		return nil, fmt.Errorf("google userinfo: %w", err)
	}
	if u.Sub == "" {
		return nil, fmt.Errorf("google user has no sub")
	}
	id := &Identity{Provider: "google", Subject: u.Sub, Name: u.Name}
	if u.EmailVerified {
		id.Email = u.Email
	}
	return id, nil
}

func (c *Client) get(ctx context.Context, url, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%d %s", res.StatusCode, msg)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
