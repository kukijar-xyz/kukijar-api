// Package analytics sends product events to PostHog from the server, so web and app actions count the same.
// Until Init gets a key, Capture does nothing (locally and in tests).
package analytics

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

var (
	key, url, salt string
	client         = &http.Client{Timeout: 5 * time.Second}
)

// Init turns sending on. An empty key leaves it off. secret salts the signed-out visitor IDs.
func Init(projectKey, host, secret string) { key, url, salt = projectKey, host+"/i/v0/e/", secret }

const visitorPrefix = "visitor_"

type visitorKey struct{}

// Visitors gives each request a signed-out visitor ID, as PostHog's cookieless mode does: a hash of the IP and
// browser with a secret and today's date, so one reader counts once a day, with no cookie and no IP sent.
func Visitors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key == "" {
			next.ServeHTTP(w, r)
			return
		}
		ip := r.Header.Get("CF-Connecting-IP") // Cloudflare, when it's in front
		if ip == "" {
			ip, _, _ = strings.Cut(r.Header.Get("X-Forwarded-For"), ",") // Railway's proxy
		}
		if ip = strings.TrimSpace(ip); ip == "" {
			ip, _, _ = net.SplitHostPort(r.RemoteAddr)
		}
