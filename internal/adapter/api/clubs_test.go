package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
)

// startRead posts the multipart Start a read form.
func (c client) startRead(token string, fields map[string][]string) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, vs := range fields {
		for _, v := range vs {
			mw.WriteField(k, v)
		}
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/reads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// TestReadWithoutCover: with no cover_path the read has no cover, also with an ISBN; the app draws one.
func TestReadWithoutCover(t *testing.T) {
	c, v, pool := newAPI(t)
	cora := c.person(v, 1, "cora")
	pool.Exec(t.Context(), "UPDATE users SET probation = false, trust = 1.0 WHERE handle = 'cora'")
	st, rd := c.startRead(cora, map[string][]string{"title": {"Book"}, "isbn": {"9781098119065"}, "question": {"Why?"}, "chapters": {"One"},
		"starts_on": {clubs.Today().Format("2006-01-02")}, "pace_days": {"7"}, "track_name": {"Reading"}})
	if v, ok := rd["cover_url"]; st != 201 || !ok || v != nil {
		t.Fatalf("start: %d %v", st, rd)
	}
}

// TestReads runs a book club from the app: start, ask, approve, post on a chapter, edit chapters, leave and end.
func TestReads(t *testing.T) {
	c, v, pool := newAPI(t)
	amira, tomas := c.person(v, 1, "amira"), c.person(v, 2, "tomas")
	pool.Exec(t.Context(), "UPDATE users SET probation = false, trust = 1.0 WHERE handle = 'amira'")

	if h := c.want(200, "GET", "/api/v1/me/hosting", tomas, nil); h["may_host"] != false || h["reason"] != "probation" {
		t.Fatalf("newcomer hosting: %v", h)
	}
	if h := c.want(200, "GET", "/api/v1/me/hosting", amira, nil); h["may_host"] != true {
		t.Fatalf("hosting: %v", h)
	}
	form := map[string][]string{"title": {"Book"}, "chapters": {"One", "Two", "Three"}, "starts_on": {clubs.Today().Format("2006-01-02")},
		"pace_days": {"7"}, "track_name": {"Reading"}}
	if st, out := c.startRead(amira, form); st != 422 || out["error"].(map[string]any)["field"] != "question" {
		t.Fatalf("no question: %d %v", st, out)
	}
	form["question"] = []string{"Why read it?"}
	form["cover_path"] = []string{"covers/00000000-0000-0000-0000-000000000002/c.jpg"}
	if st, out := c.startRead(amira, form); st != 422 || out["error"].(map[string]any)["field"] != "cover_path" {
		t.Fatalf("someone else's cover: %d %v", st, out)
	}
	form["cover_path"] = []string{"covers/00000000-0000-0000-0000-000000000001/c.jpg"}
	st, rd := c.startRead(amira, form)
	if st != 201 || rd["cover_url"] != "https://kuki.test/media/covers/00000000-0000-0000-0000-000000000001/c.jpg" || rd["state"] != "host" || rd["chapters"] != 3.0 || rd["current"] != 1.0 || rd["track"] == nil {
		t.Fatalf("start: %d %v", st, rd)
	}
	slug := rd["slug"].(string)
	base := "/api/v1/reads/" + slug
	var readID, hostID string
	if err := pool.QueryRow(t.Context(), "SELECT id, host_id FROM clubs WHERE slug = $1", slug).Scan(&readID, &hostID); err != nil {
		t.Fatal(err)
	}
	if rd["id"] != readID || rd["host"].(map[string]any)["id"] != hostID {
		t.Fatalf("created read IDs: %v", rd)
	}
	if l := c.want(200, "GET", "/api/v1/reads", "", nil); len(items(l, "underway")) != 1 {
		t.Fatalf("reads: %v", l)
	} else if item := items(l, "underway")[0].(map[string]any); item["id"] != readID || item["host"].(map[string]any)["id"] != hostID {
		t.Fatalf("listed read IDs: %v", item)
	}

	if p := c.want(200, "GET", base, tomas, nil); p["id"] != readID || p["state"] != "none" || p["requests"] != nil || p["question"] != "Why read it?" {
		t.Fatalf("reader's page: %v", p)
	}
	join := map[string]string{"answer": "To learn.", "track_name": "My read"}
	if p := c.want(200, "POST", base+"/requests", tomas, join); p["state"] != "pending" {
		t.Fatalf("asked: %v", p)
	}
	if e := c.want(403, "POST", base+"/requests", tomas, join)["error"].(map[string]any); e["message"] != "You already asked to join." {
		t.Fatalf("asked twice: %v", e)
	}
	if n := items(c.want(200, "GET", "/api/v1/notifications", amira, nil), "items")[0].(map[string]any); n["kind"] != "club_request" ||
		n["count"] != 0.0 || fmt.Sprint(n["read"]) != "map[cover_url:https://kuki.test/media/covers/00000000-0000-0000-0000-000000000001/c.jpg full:false slug:"+slug+" title:Book]" {
		t.Fatalf("request notice: %v", n)
	}
	reqs := items(c.want(200, "GET", base, amira, nil), "requests")
	if len(reqs) != 1 || reqs[0].(map[string]any)["answer"] != "To learn." {
		t.Fatalf("requests: %v", reqs)
	}
	tomasID := reqs[0].(map[string]any)["user_id"].(string)
	if reqs[0].(map[string]any)["id"] != tomasID {
		t.Fatal("request person ID differs from user_id")
	}
	c.want(403, "POST", base+"/requests/"+tomasID+"/approve", tomas, nil)
	if p := c.want(200, "POST", base+"/requests/"+tomasID+"/approve", amira, nil); len(items(p, "people")) != 2 {
		t.Fatalf("approved: %v", p)
	}
	n := items(c.want(200, "GET", "/api/v1/notifications", tomas, nil), "items")[0].(map[string]any)
	if rd := n["read"].(map[string]any); n["kind"] != "club_approved" || rd["slug"] != slug || rd["cover_url"] != "https://kuki.test/media/covers/00000000-0000-0000-0000-000000000001/c.jpg" ||
		rd["starts_on"] != clubs.Today().Format("2006-01-02") || rd["full"] != nil || n["count"] != nil ||
		len(items(n, "actors")) != 1 || items(n, "actors")[0].(map[string]any)["id"] != hostID {
		t.Fatalf("approved notice: %v", n)
	}

	// Tomás posts on the open chapter of his club track.
	ref := c.want(200, "GET", base, tomas, nil)["track"].(map[string]any)
	track := ref["id"].(string)
	steps := c.want(200, "GET", "/api/v1/tracks/"+track+"/steps", tomas, nil)
	if s, ok := items(steps, "steps")[0].(map[string]any)["checked_at"]; steps["club"] != true || len(items(steps, "steps")) != 1 || !ok || s != nil {
		t.Fatalf("club steps: %v", steps)
	}
	c.want(403, "PUT", "/api/v1/tracks/"+track+"/roadmap", tomas, map[string]any{"version": 1, "steps": []map[string]string{{"title": "Mine"}}})
	c.want(201, "POST", "/api/v1/posts", tomas, map[string]any{"track_id": track, "content": map[string]any{"v": 1, "step_id": steps["selected"],
		"chunks": []map[string]any{{"id": "c1", "blocks": []any{map[string]any{"type": "text", "md": "Chapter one notes."}}}}}})
	ch := c.want(200, "GET", base+"/chapters/1", tomas, nil)
	if len(items(ch, "items")) != 1 || ch["step_id"] != steps["selected"] || ch["next_chapter"] == nil || ch["prev_chapter"] != nil {
		t.Fatalf("chapter: %v", ch)
	}
	c.want(404, "GET", base+"/chapters/9", "", nil)
	tp := c.want(200, "GET", "/api/v1/users/tomas/tracks/"+ref["slug"].(string), "", nil)
	if tp["club"].(map[string]any)["slug"] != slug || fmt.Sprint(items(tp, "items")[0].(map[string]any)["chapter"]) != "map[n:1 title:One]" {
		t.Fatalf("club track page: %v", tp)
	}

	var edits []map[string]string
	for _, x := range items(c.want(200, "GET", base, amira, nil), "chapter_list") {
		edits = append(edits, map[string]string{"id": x.(map[string]any)["id"].(string), "title": x.(map[string]any)["title"].(string)})
	}
	edits = append(edits, map[string]string{"title": "Four"})
	c.want(403, "PUT", base+"/chapters", tomas, map[string]any{"chapters": edits})
	if p := c.want(200, "PUT", base+"/chapters", amira, map[string]any{"chapters": edits}); len(items(p, "chapter_list")) != 4 {
		t.Fatalf("chapters: %v", p)
	}

	// Selin is declined, and can't ask again at once; a member Amira removes gets a notice.
	selin := c.person(v, 3, "selin")
	selinID := "00000000-0000-0000-0000-000000000003"
	c.want(200, "POST", base+"/requests", selin, join)
	if p := c.want(200, "POST", base+"/requests/"+selinID+"/decline", amira, nil); len(items(p, "requests")) != 0 {
		t.Fatalf("declined: %v", p)
	}
	c.want(403, "POST", base+"/requests", selin, join)
	c.want(404, "DELETE", base+"/members/"+selinID, amira, nil)

	c.want(403, "DELETE", base+"/members/"+tomasID, tomas, nil)
	c.want(403, "POST", base+"/leave", amira, nil) // the host stays
	if p := c.want(200, "POST", base+"/leave", tomas, nil); p["state"] == "member" || p["track"] != nil {
		t.Fatalf("left: %v", p)
	}
	c.want(200, "POST", base+"/requests", tomas, join)
	c.want(200, "POST", base+"/requests/"+tomasID+"/approve", amira, nil)
	if p := c.want(200, "DELETE", base+"/members/"+tomasID, amira, nil); len(items(p, "people")) != 1 {
		t.Fatalf("removed: %v", p)
	}
	if n := items(c.want(200, "GET", "/api/v1/notifications", tomas, nil), "items")[0].(map[string]any); n["kind"] != "club_removed" ||
		n["read"].(map[string]any)["cover_url"] != "https://kuki.test/media/covers/00000000-0000-0000-0000-000000000001/c.jpg" || n["read"].(map[string]any)["starts_on"] != nil {
		t.Fatalf("removed notice: %v", n)
	}

	// The book clubs switch: on by default, PATCH changes only what it's sent, /me and the list show it.
	if s := c.want(200, "GET", "/api/v1/me", tomas, nil)["notification_settings"].(map[string]any); s["book_clubs"] != true {
		t.Fatalf("default: %v", s)
	}
	if s := c.want(200, "PATCH", "/api/v1/notifications/settings", tomas, map[string]bool{"book_clubs": false}); fmt.Sprint(s) != "map[book_clubs:false comments:true follows:true new_tracks:true reactions:true]" {
		t.Fatalf("patched: %v", s)
	}
	if s := c.want(200, "GET", "/api/v1/notifications", tomas, nil)["settings"].(map[string]any); s["book_clubs"] != false {
		t.Fatalf("list settings: %v", s)
	}
	if s := c.want(200, "GET", "/api/v1/me", tomas, nil)["notification_settings"].(map[string]any); s["book_clubs"] != false || s["reactions"] != true {
		t.Fatalf("me settings: %v", s)
	}
	c.want(403, "POST", base+"/end", tomas, nil)
	if p := c.want(200, "POST", base+"/end", amira, nil); p["ended"] != true {
		t.Fatalf("ended: %v", p)
	}
}
