package api

import (
	"encoding/json"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestOAuthFlow runs login → callback → authenticated request against a fake GitHub and Google.
func TestOAuthFlow(t *testing.T) {
	exchanges := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/github/token", "/google/token":
			exchanges++
			r.ParseForm()
			if r.PostForm.Get("code") != "good" || r.PostForm.Get("code_verifier") == "" || r.PostForm.Get("client_secret") == "" {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"}) // GitHub's 200 error
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"access_token": "tok"})
		case "/github/api/user":
			json.NewEncoder(w).Encode(map[string]any{"id": 42, "login": "orkan", "name": "Orkan H"})
		case "/github/api/user/emails":
			json.NewEncoder(w).Encode([]map[string]any{{"email": "o@x.com", "primary": true, "verified": true}})
		case "/google/api/v1/userinfo":
			json.NewEncoder(w).Encode(map[string]any{"sub": "g-1", "email": "O@x.com", "email_verified": true, "name": "Orkan"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	cfg := config.Config{AppURL: "http://app", FrontendURL: "https://frontend.test", MCPURL: "https://mcp.test", SessionSecret: "k"}
	verifier := auth.NewVerifier(cfg.SessionSecret)
	d := Deps{Cfg: cfg, Auth: auth.NewTestClient(fake.URL), Verifier: verifier,
		Users: users.NewService(dbtest.Pool(t))}
	h := NewRouter(d)
	do := func(req *http.Request, cookies []*http.Cookie) *http.Response {
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}
	clientVerifier, clientChallenge := auth.NewPKCE()
	start := func(provider string) (state string, flow []*http.Cookie) {
		res := do(httptest.NewRequest("GET", "/auth/"+provider+"?code_challenge="+clientChallenge+"", nil), nil)
		loc, _ := url.Parse(res.Header.Get("Location"))
		q := loc.Query()
		if res.StatusCode != 303 || q.Get("state") == "" || q.Get("code_challenge") != q.Get("state") ||
			q.Get("redirect_uri") != "http://app/auth/"+provider+"/callback" || q.Get("client_id") == "" {
			t.Fatalf("authorize redirect: %d %s", res.StatusCode, loc)
		}
		return q.Get("state"), res.Cookies()
	}
	signIn := func(provider string) *auth.Actor {
		state, flow := start(provider)
		res := do(httptest.NewRequest("GET", "/auth/"+provider+"/callback?code=good&state="+state, nil), flow)
		back, err := url.Parse(res.Header.Get("Location"))
		if err != nil || res.StatusCode != 303 || back.Host != "frontend.test" || back.Path != "/auth/callback" {
			t.Fatalf("callback: %d %v", res.StatusCode, back)
		}
		for _, c := range res.Cookies() {
			if c.MaxAge >= 0 {
				t.Fatalf("flow cookie not cleared: %+v", c)
			}
		}
		code := back.Query().Get("code")
		if _, err := verifier.RedeemHandoff(code, "wrong"); err == nil {
			t.Fatal("wrong PKCE verifier accepted")
		}
		if _, err := verifier.Verify(code); err == nil {
			t.Fatal("handoff accepted as bearer")
		}
		actor, err := verifier.RedeemHandoff(code, clientVerifier)
		if err != nil {
			t.Fatal(err)
		}
		c := client{t, New(d)}
		out := c.want(200, "POST", "/api/v1/auth/token", "", map[string]string{"code": code, "code_verifier": clientVerifier})
		if out["onboarded"] != false || out["token"] == "" {
			t.Fatalf("token response: %v", out)
		}
		return actor
	}

	// ?return=mcp sends the code to the MCP server. The next sign-in without it replaces the cookie.
	callback := func(query string) *url.URL {
		res := do(httptest.NewRequest("GET", "/auth/github?code_challenge="+clientChallenge+query, nil), nil)
		state := res.Header.Get("Location")
		u, _ := url.Parse(state)
		res = do(httptest.NewRequest("GET", "/auth/github/callback?code=good&state="+u.Query().Get("state"), nil), res.Cookies())
		back, _ := url.Parse(res.Header.Get("Location"))
		return back
	}
	if back := callback("&return=mcp"); back.Host != "mcp.test" || back.Path != "/oauth/callback" || back.Query().Get("code") == "" {
		t.Fatalf("mcp return: %v", back)
	}
	if back := callback(""); back.Host != "frontend.test" {
		t.Fatalf("web sign-in after mcp: %v", back)
	}
	if res := do(httptest.NewRequest("GET", "/auth/github?code_challenge="+clientChallenge+"&return=https://evil.test", nil), nil); res.StatusCode != 422 {
		t.Fatalf("unknown return: %d", res.StatusCode)
	}

	gh := signIn("github")
	if gh.Provider != "github" || gh.Username != "orkan" || gh.Name != "Orkan H" || gh.Email != "o@x.com" {
		t.Fatalf("github actor: %+v", gh)
	}
	if g := signIn("google"); g.UserID != gh.UserID {
		t.Fatalf("same verified email should be the same person: %s vs %s", g.UserID, gh.UserID)
	}

	state, flow := start("github")
	res := do(httptest.NewRequest("GET", "/auth/github/callback?error=access_denied&state="+state, nil), flow)
	if res.StatusCode != 303 || res.Header.Get("Location") != "https://frontend.test/auth/callback?error=cancelled" {
		t.Fatalf("cancelled sign-in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	for name, path := range map[string]string{
		"unknown provider": "/auth/twitter",
		"unknown callback": "/auth/twitter/callback?code=good&state=" + state,
	} {
		if res := do(httptest.NewRequest("GET", path, nil), flow); res.StatusCode != 404 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	before := exchanges
	for name, c := range map[string]struct {
		query   string
		cookies []*http.Cookie
	}{
		"no verifier cookie":    {"code=good&state=" + state, nil},
		"empty verifier cookie": {"code=good&state=" + state, []*http.Cookie{{Name: cookiePKCE, Value: ""}}},
		"wrong state":           {"code=good&state=other", flow},
		"no state":              {"code=good", flow},
	} {
		if res := do(httptest.NewRequest("GET", "/auth/github/callback?"+c.query, nil), c.cookies); res.StatusCode != 400 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if exchanges != before {
		t.Fatalf("rejected callbacks still exchanged the code %d times", exchanges-before)
	}
	if res := do(httptest.NewRequest("GET", "/auth/github/callback?code=bad&state="+state, nil), flow); res.StatusCode != 303 || !strings.Contains(res.Header.Get("Location"), "error=failed") {
		t.Fatalf("callback with bad code: %d", res.StatusCode)
	}

	for _, path := range []string{"/auth/github", "/auth/github?code_challenge=invalid"} {
		if res := do(httptest.NewRequest("GET", path, nil), nil); res.StatusCode != 422 {
			t.Errorf("%s: got %d, want 422", path, res.StatusCode)
		}
	}
}
