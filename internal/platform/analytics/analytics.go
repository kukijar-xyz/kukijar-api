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
		h := sha256.Sum256([]byte(salt + "|" + time.Now().UTC().Format(time.DateOnly) + "|" + ip + "|" + r.UserAgent()))
		id := visitorPrefix + hex.EncodeToString(h[:12])
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, id)))
	})
}

// Viewer is who to count for an action anyone can take: the signed-in person, or else today's visitor ID.
func Viewer(ctx context.Context, a *auth.Actor) string {
	if a != nil {
		return a.UserID
	}
	id, _ := ctx.Value(visitorKey{}).(string)
	return id
}

// Props are an event's properties.
type Props map[string]any

// Capture sends one event in the background. userID is the person who acted, or a Viewer visitor ID (or "")
// for a signed-out reader, whose event makes no person profile. A "$set" prop updates the person's properties.
func Capture(userID, event string, props Props) {
	if key == "" {
		return
	}
	if props == nil {
		props = Props{}
	}
	if userID == "" {
		userID = "anonymous"
	}
	if userID == "anonymous" || strings.HasPrefix(userID, visitorPrefix) {
		props["$process_person_profile"] = false
	}
	body, _ := json.Marshal(map[string]any{"api_key": key, "event": event, "distinct_id": userID,
		"timestamp": time.Now(), "properties": props})
	go func() {
		resp, err := client.Post(url, "application/json", bytes.NewReader(body))
		if err != nil {
			slog.Warn("analytics: send failed", "event", event, "err", err)
			return
		}
		resp.Body.Close()
	}()
}
