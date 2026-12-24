package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/comments"
	"github.com/orkhan-huseyn/kukijar/internal/feature/discover"
	"github.com/orkhan-huseyn/kukijar/internal/feature/drafts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/feed"
	"github.com/orkhan-huseyn/kukijar/internal/feature/follows"
	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/feature/roadmaps"
	"github.com/orkhan-huseyn/kukijar/internal/feature/saves"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

type client struct {
	t *testing.T
	h http.Handler
}

// call sends a JSON request and decodes the JSON answer; token "" sends none.
func (c client) call(method, path, token string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			c.t.Fatalf("%s %s: not JSON: %s", method, path, rec.Body)
		}
	}
	return rec.Code, out
}

func (c client) want(status int, method, path, token string, body any) map[string]any {
	c.t.Helper()
	got, out := c.call(method, path, token, body)
	if got != status {
		c.t.Fatalf("%s %s: got %d, want %d: %v", method, path, got, status, out)
	}
	return out
}

func items(m map[string]any, key string) []any { l, _ := m[key].([]any); return l }

// newAPI is the API on a fresh test database.
func newAPI(t *testing.T) (client, *auth.Verifier, *pgxpool.Pool) {
	pool := dbtest.Pool(t)
	cfg := config.Config{AppURL: "https://api.kuki.test", FrontendURL: "https://kuki.test", SessionSecret: "k"} // separate hosts, as in production
	v := auth.NewVerifier(cfg.SessionSecret)
	us := users.NewService(pool)
	ps := posts.NewService(pool, us, markdown.New("/media/"))
	h := New(Deps{Cfg: cfg, Verifier: v, Users: us, Tracks: tracks.NewService(pool, us),
		Posts: ps, Follows: follows.NewService(pool), Feed: feed.NewService(pool),
		Reactions: reactions.NewService(pool, us), Saves: saves.NewService(pool, us), Discover: discover.NewService(pool),
		Notifications: notifications.NewService(pool), Drafts: drafts.NewService(pool, us, ps),
		Roadmaps: roadmaps.NewService(pool, markdown.NewStep()), Clubs: clubs.NewService(pool), Media: media.NewService(pool, nopStore{}, us),
		Comments: comments.NewService(pool, ps)})
	return client{t, h}, v, pool
}

type nopStore struct{}

func (nopStore) Delete(context.Context, string) error { return nil }

// person signs a new person in and onboards them; n makes the user id unique.
func (c client) person(v *auth.Verifier, n int, handle string) string {
	c.t.Helper()
	tok := v.Issue(auth.Actor{UserID: fmt.Sprintf("00000000-0000-0000-0000-%012d", n), Provider: "github"})
	c.want(201, "POST", "/api/v1/me", tok, map[string]string{"handle": handle, "display_name": handle})
	return tok
}

func TestAPI(t *testing.T) {
	c, v, pool := newAPI(t)
	h, ctx := c.h, context.Background()

	// Sign-in: the app trades the handoff code and its PKCE verifier for a token.
	verifier, challenge := auth.NewPKCE()
	code := v.IssueHandoff(auth.Actor{UserID: "00000000-0000-0000-0000-00000000000a", Provider: "github", Name: "Amira"}, challenge)
	if st, _ := c.call("POST", "/api/v1/auth/token", "", map[string]string{"code": code, "code_verifier": "wrong"}); st != 401 {
		t.Fatalf("token with a wrong verifier: %d", st)
	}
	tok := c.want(200, "POST", "/api/v1/auth/token", "", map[string]string{"code": code, "code_verifier": verifier})
	if tok["onboarded"] != false || tok["suggested_name"] != "Amira" {
		t.Fatalf("token: %v", tok)
	}
	amira := tok["token"].(string)

	c.want(401, "GET", "/api/v1/me", "", nil)
	c.want(401, "GET", "/api/v1/me", "nonsense", nil)
	if o := c.want(403, "GET", "/api/v1/me", amira, nil); o["error"].(map[string]any)["code"] != "onboarding_required" ||
		o["provider"] != "github" || o["suggested_name"] != "Amira" {
		t.Fatalf("before onboarding: %v", o)
	}
	if e := c.want(422, "POST", "/api/v1/me", amira, map[string]string{"handle": "x", "display_name": "Amira"})["error"].(map[string]any); e["field"] != "handle" {
		t.Fatalf("bad handle: %v", e)
	}
	c.want(422, "POST", "/api/v1/me", amira, map[string]string{"handel": "amira"}) // typo'd field
	c.want(201, "POST", "/api/v1/me", amira, map[string]string{"handle": "amira", "display_name": "Amira Haddad"})
	if a := c.want(200, "GET", "/api/v1/handles/amira", "", nil); a["available"] != false {
		t.Fatalf("taken handle: %v", a)
	}

	// A cookie is not a sign-in here.
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "kk_at", Value: amira})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("cookie sign-in: %d", rec.Code)
	}

	tomas := v.Issue(auth.Actor{UserID: "00000000-0000-0000-0000-00000000000b", Provider: "google"})
	c.want(201, "POST", "/api/v1/me", tomas, map[string]string{"handle": "tomas", "display_name": "Tomás Ruiz"})
	pool.Exec(ctx, "UPDATE users SET probation = false, invites_left = 2")

	me := c.want(200, "PATCH", "/api/v1/me", amira, map[string]string{"bio": "Historian."})
	if me["bio"] != "Historian." || me["name"] != "Amira Haddad" || me["standing"].(map[string]any)["probation"] != nil {
		t.Fatalf("me: %v", me)
	}
	c.want(422, "PATCH", "/api/v1/me", amira, map[string]string{"theme": "pink"})
	if me := c.want(200, "PATCH", "/api/v1/me", amira, map[string]string{"theme": "dark"}); me["theme"] != "dark" || me["id"] != "00000000-0000-0000-0000-00000000000a" {
		t.Fatalf("theme: %v", me)
	}

	track := c.want(201, "POST", "/api/v1/tracks", amira, map[string]any{"title": "Reading Ottoman court records", "topics": []string{"History"}})
	trackID := track["id"].(string)
	if ts := items(c.want(200, "GET", "/api/v1/me", amira, nil), "tracks"); len(ts) != 1 || ts[0].(map[string]any)["id"] != trackID || ts[0].(map[string]any)["title"] != "Reading Ottoman court records" {
		t.Fatalf("me tracks: %v", ts)
	}
	if len(items(track, "topics")) != 1 || track["slug"] != "reading-ottoman-court-records" {
		t.Fatalf("track: %v", track)
	}
	c.want(401, "PUT", "/api/v1/tracks/"+trackID+"/status", "", map[string]string{"status": "paused"})
	c.want(404, "PUT", "/api/v1/tracks/"+trackID+"/status", tomas, map[string]string{"status": "paused"}) // not Tomás's
	c.want(200, "PUT", "/api/v1/tracks/"+trackID+"/status", amira, map[string]string{"status": "active"})

	post := c.want(201, "POST", "/api/v1/posts", amira, map[string]any{"track_id": trackID, "content": map[string]any{"v": 1, "title": "Kadı registers", "chunks": []map[string]any{
		{"id": "c1", "blocks": []any{map[string]any{"type": "text", "md": "Kadı registers record **the scribe's** summary."}}},
		{"id": "c2", "blocks": []any{map[string]any{"type": "text", "md": "more"}, map[string]any{"id": "a1", "type": "quote", "text": "The house is mine.", "source": "Fatma"}, map[string]any{"type": "text", "md": "after the quote"}}}}}})
	postID := post["id"].(string)
	th := c.want(200, "GET", "/api/v1/posts/"+postID, amira, nil)
	if ch := items(th, "chunks"); len(ch) != 2 || ch[0].(map[string]any)["content"] == nil || th["own"] != true || th["reactors"] == nil {
		t.Fatalf("own thread: %v", th)
	}
	if th["title"] != "Kadı registers" || th["read_minutes"] != 1.0 || th["step_id"] != nil {
		t.Fatalf("thread title, read time or step: %v", th)
	}
	th = c.want(200, "GET", "/api/v1/posts/"+postID, "", nil)
	if ch := items(th, "chunks"); ch[0].(map[string]any)["content"] != nil || th["reactors"] != nil ||
		!strings.Contains(ch[0].(map[string]any)["html"].(string), "<strong>") {
		t.Fatalf("public thread: %v", th)
	}

	// Tomás follows the track, reacts and saves.
	c.want(200, "PUT", "/api/v1/tracks/"+trackID+"/follow", tomas, nil)
	fd := c.want(200, "GET", "/api/v1/feed", tomas, nil)
	if len(items(fd, "items")) != 1 || len(items(fd, "following")) != 1 || items(fd, "items")[0].(map[string]any)["title"] != "Kadı registers" {
		t.Fatalf("feed: %v", fd)
	}
	if items(fd, "items")[0].(map[string]any)["author"].(map[string]any)["id"] != me["id"] ||
		items(fd, "following")[0].(map[string]any)["owner"].(map[string]any)["id"] != me["id"] {
		t.Fatal("feed author and followed track owner must match Amira's profile ID")
	}
	if rx := c.want(200, "PUT", "/api/v1/posts/"+postID+"/reaction", tomas, map[string]string{"kind": "sweet"}); rx["mine"] != "sweet" {
		t.Fatalf("react: %v", rx)
	}
	c.want(422, "PUT", "/api/v1/posts/"+postID+"/reaction", tomas, map[string]string{"kind": "slop"}) // needs a reason
	c.want(200, "PUT", "/api/v1/posts/"+postID+"/save", tomas, nil)
	if sv := c.want(200, "GET", "/api/v1/me/saved", tomas, nil); len(items(sv, "items")) != 1 || items(sv, "items")[0].(map[string]any)["saved"] != true {
		t.Fatalf("saved: %v", sv)
	}

	// Amira sees it in notifications and on her track page; only she sees followers.
	nt := c.want(200, "GET", "/api/v1/notifications", amira, nil)
	kinds := map[string]bool{}
	for _, n := range items(nt, "items") {
		n := n.(map[string]any)
		kinds[n["kind"].(string)] = n["new"].(bool)
		if n["kind"] == "reaction" && n["post_title"] != "Kadı registers" {
			t.Fatalf("reaction notice without the kuki's title: %v", n)
		}
	}
	if !kinds["reaction"] || !kinds["follow"] {
		t.Fatalf("notifications: %v", nt)
	}
	if n := items(c.want(200, "GET", "/api/v1/notifications", amira, nil), "items")[0].(map[string]any); n["new"] != false {
		t.Fatalf("still new after a visit: %v", n)
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.TrustLevel, Recipient: "00000000-0000-0000-0000-00000000000a", Level: 3, Up: true})
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := items(c.want(200, "GET", "/api/v1/notifications", amira, nil), "items")[0].(map[string]any); n["kind"] != "trust_level" ||
		fmt.Sprint(n["trust"]) != "map[level:3 up:true]" {
		t.Fatalf("trust level notice: %v", n)
	}
	if f := c.want(200, "GET", "/api/v1/tracks/"+trackID+"/followers", amira, nil); f["total"] != 1.0 {
		t.Fatalf("followers: %v", f)
	}
	c.want(404, "GET", "/api/v1/tracks/"+trackID+"/followers", tomas, nil)
	tp := c.want(200, "GET", "/api/v1/users/amira/tracks/reading-ottoman-court-records", amira, nil)
	if tp["followers"] != 1.0 || len(items(tp, "items")) != 1 || tp["is_owner"] != true {
		t.Fatalf("owner track page: %v", tp)
	}
	if tp := c.want(200, "GET", "/api/v1/users/amira/tracks/reading-ottoman-court-records", tomas, nil); tp["followers"] != nil || tp["following"] != true {
		t.Fatalf("reader track page: %v", tp)
	}
	if pr := c.want(200, "GET", "/api/v1/users/amira", tomas, nil); len(items(pr, "tracks")) != 1 || pr["id"] != me["id"] || pr["is_me"] != false ||
		pr["first_post_at"] == nil || items(pr, "tracks")[0].(map[string]any)["club"] != false {
		t.Fatalf("profile: %v", pr)
	}

	inv := c.want(201, "POST", "/api/v1/invites", amira, map[string]string{"for_name": "Selin", "note": "Post your coin notes."})
	if inv["state"] != "valid" || !strings.HasPrefix(inv["url"].(string), "https://kuki.test/invite/") {
		t.Fatalf("invite: %v", inv)
	}
	if pi := c.want(200, "GET", "/api/v1/invites/"+inv["code"].(string), "", nil); pi["inviter"].(map[string]any)["handle"] != "amira" {
		t.Fatalf("public invite: %v", pi)
	}
	c.want(204, "DELETE", "/api/v1/invites/"+inv["code"].(string), amira, nil)
	if mi := c.want(200, "GET", "/api/v1/invites", amira, nil); mi["left"] != 2.0 {
		t.Fatalf("cancelled invite not returned: %v", mi)
	}

	// Only the author deletes a kuki, and Undo brings it back.
	c.want(404, "DELETE", "/api/v1/posts/"+postID, tomas, nil)
	if d := c.want(200, "DELETE", "/api/v1/posts/"+postID, amira, nil); d["label"] != "Kadı registers" || d["total"] != 0.0 ||
		d["track"].(map[string]any)["handle"] != "amira" {
		t.Fatalf("deleted: %v", d)
	}
	c.want(404, "GET", "/api/v1/posts/"+postID, "", nil)
	c.want(404, "POST", "/api/v1/posts/"+postID+"/restore", tomas, nil)
	c.want(204, "POST", "/api/v1/posts/"+postID+"/restore", amira, nil)
	c.want(200, "GET", "/api/v1/posts/"+postID, "", nil)

	c.want(200, "GET", "/api/v1/explore", "", nil)
	c.want(404, "GET", "/api/v1/explore?sort=nope", "", nil)
	c.want(200, "GET", "/api/v1/explore?topic=history", tomas, nil)
	if sr := c.want(200, "GET", "/api/v1/search?q=ottoman", tomas, nil); len(items(sr, "tracks")) != 1 {
		t.Fatalf("search: %v", sr)
	}
	c.want(200, "GET", "/api/v1/topics", "", nil)
	c.want(200, "POST", "/api/v1/auth/refresh", amira, nil)
	c.want(404, "GET", "/api/v1/nope", "", nil)
}

func TestPublicIndexability(t *testing.T) {
	c, v, pool := newAPI(t)
	token := c.person(v, 1, "amira")
	check := func(path string, want bool) {
		t.Helper()
		got := c.want(200, "GET", path, "", nil)
		if got["indexable"] != want {
			t.Errorf("%s: indexable = %v, want %v", path, got["indexable"], want)
		}
		body, err := json.Marshal(got)
		if err != nil || bytes.Contains(body, []byte(`"probation"`)) {
			t.Fatalf("%s: unexpected public response: %s", path, body)
		}
	}
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	profile := "/api/v1/users/amira"
	exec("UPDATE users SET probation = false")
	check(profile, false)
	tr := c.want(201, "POST", "/api/v1/tracks", token, map[string]string{"title": "Coins"})
	track := profile + "/tracks/" + tr["slug"].(string)
	post := c.want(201, "POST", "/api/v1/posts", token, map[string]any{
		"track_id": tr["id"],
		"content":  posts.Content{V: 1, Chunks: []posts.ChunkContent{posts.NewChunk("c1", "Coins", nil)}},
	})
	thread := "/api/v1/posts/" + post["id"].(string)
	for _, path := range []string{profile, track, thread} {
		check(path, true)
	}
	exec("UPDATE users SET probation = true")
	for _, path := range []string{profile, track, thread} {
		check(path, false)
	}
	exec("UPDATE users SET probation = false")
	exec("UPDATE posts SET folded = true")
	check(thread, false)
}
