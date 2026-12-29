package config

import "testing"

func TestOAuthAllOrNothing(t *testing.T) {
	t.Setenv("SESSION_COOKIE_SECRET", "x")
	t.Setenv("APP_URL", "https://api.kukijar.xyz")
	t.Setenv("GITHUB_CLIENT_ID", "id")
	if _, err := Load(); err == nil {
		t.Fatal("half-configured OAuth should fail to start")
	}
	t.Setenv("GITHUB_CLIENT_SECRET", "s")
	t.Setenv("GOOGLE_CLIENT_ID", "id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "s")
	if c, err := Load(); err != nil || !c.SignInEnabled() {
		t.Fatalf("all four set: %v", err)
	}
}

func TestFrontendOrigin(t *testing.T) {
	t.Setenv("SESSION_COOKIE_SECRET", "test")
	t.Setenv("APP_URL", "https://api.test/")
	for _, key := range []string{"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"} {
		t.Setenv(key, "")
	}
	for _, origin := range []string{"https://web.test", "http://localhost:3000", ""} {
		t.Setenv("FRONTEND_URL", origin)
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		want := origin
		if want == "" {
			want = "https://api.test"
		}
		if c.PublicURL() != want {
			t.Fatalf("public origin: %s", c.PublicURL())
		}
	}
	for _, origin := range []string{"//evil.test", "javascript:alert(1)", "https://web.test/path", "https://user@web.test", "https://web.test?x=1", "https://web.test#x"} {
		t.Setenv("FRONTEND_URL", origin)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted origin %s", origin)
		}
	}
	t.Setenv("FRONTEND_URL", "")
	t.Setenv("MCP_URL", "https://mcp.test/")
	if c, err := Load(); err != nil || c.MCPURL != "https://mcp.test" {
		t.Fatalf("MCP_URL: %q %v", c.MCPURL, err)
	}
	t.Setenv("MCP_URL", "https://mcp.test/oauth")
	if _, err := Load(); err == nil {
		t.Fatal("accepted MCP_URL with a path")
	}
}
