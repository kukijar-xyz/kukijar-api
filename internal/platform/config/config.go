package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	AppURL         string
	FrontendURL    string // Next.js origin; share links, browser OAuth return and CORS
	Port           string
	DatabaseURL    string
	BucketEndpoint string // S3-compatible bucket for images; Railway bucket → Credentials
	BucketRegion   string
	BucketKey      string
	BucketSecret   string
	BucketName     string
	GitHubClientID string // GitHub and Google OAuth apps; sign-in is off until all four are set
	GitHubSecret   string
	GoogleClientID string
	GoogleSecret   string
	SessionSecret  string
	MobileRedirect string // where browser sign-in started by the mobile app returns, e.g. kukijar://auth; empty turns it off
	AppleBundleID  string // the iOS app's bundle ID, which Apple's identity tokens are issued for; empty turns Sign in with Apple off
	CronSecret     string
	OriginSecret   string
	Version        string // commit being served; the deploy workflow sets APP_VERSION
	PostHogKey     string // project key (public); empty turns analytics and error reporting off
	PostHogHost    string
}

func Load() (Config, error) {
	c := Config{
		AppURL:         strings.TrimRight(os.Getenv("APP_URL"), "/"),
		FrontendURL:    strings.TrimRight(os.Getenv("FRONTEND_URL"), "/"),
		Port:           env("PORT", "8080"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		BucketEndpoint: os.Getenv("BUCKET_ENDPOINT"),
		BucketRegion:   env("BUCKET_REGION", "auto"),
		BucketKey:      os.Getenv("BUCKET_ACCESS_KEY_ID"),
		BucketSecret:   os.Getenv("BUCKET_SECRET_ACCESS_KEY"),
		BucketName:     os.Getenv("BUCKET_NAME"),
		SessionSecret:  os.Getenv("SESSION_COOKIE_SECRET"),
		MobileRedirect: os.Getenv("MOBILE_REDIRECT_URL"),
		AppleBundleID:  os.Getenv("APPLE_BUNDLE_ID"),
		GitHubClientID: os.Getenv("GITHUB_CLIENT_ID"),
		GitHubSecret:   os.Getenv("GITHUB_CLIENT_SECRET"),
		GoogleClientID: os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleSecret:   os.Getenv("GOOGLE_CLIENT_SECRET"),
		CronSecret:     os.Getenv("CRON_SECRET"),
		OriginSecret:   os.Getenv("ORIGIN_SECRET"),
		Version:        os.Getenv("APP_VERSION"),
		PostHogKey:     os.Getenv("POSTHOG_KEY"),
		PostHogHost:    strings.TrimRight(env("POSTHOG_HOST", "https://eu.i.posthog.com"), "/"),
	}
	if c.AppURL == "" {
		return c, fmt.Errorf("APP_URL is required")
	}
	if c.FrontendURL == "" {
		c.FrontendURL = c.AppURL
	}
	for name, raw := range map[string]string{"APP_URL": c.AppURL, "FRONTEND_URL": c.FrontendURL} {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return c, fmt.Errorf("%s must be an http(s) origin without a path, query or fragment", name)
		}
	}
	if n := c.oauthKeys(); n != 0 && n != 4 {
		return c, fmt.Errorf("set all of GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET, GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET, or none")
	}
	if c.SessionSecret == "" {
		return c, fmt.Errorf("SESSION_COOKIE_SECRET is required")
	}
	return c, nil
}

// SignInEnabled is true when both GitHub and Google are configured.
func (c Config) SignInEnabled() bool { return c.oauthKeys() == 4 }

func (c Config) oauthKeys() (n int) {
	for _, v := range []string{c.GitHubClientID, c.GitHubSecret, c.GoogleClientID, c.GoogleSecret} {
		if v != "" {
			n++
		}
	}
	return n
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// PublicURL is where people open shared pages.
func (c Config) PublicURL() string {
	if c.FrontendURL != "" {
		return c.FrontendURL
	}
	return c.AppURL
}
