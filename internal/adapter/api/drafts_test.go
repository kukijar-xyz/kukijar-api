package api

import "testing"

// TestDrafts starts a draft, saves it over two revisions, refuses a stale save, trashes and restores it, and posts it.
func TestDrafts(t *testing.T) {
	c, v, pool := newAPI(t)
	amira, tomas := c.person(v, 1, "amira"), c.person(v, 2, "tomas")
	trackID := c.want(201, "POST", "/api/v1/tracks", amira, map[string]any{"title": "Coins"})["id"].(string)
	pool.Exec(t.Context(), "UPDATE users SET probation = false")

	content := func(md string) map[string]any {
		return map[string]any{"v": 1, "title": "Dirhams", "chunks": []map[string]any{{"id": "c1", "blocks": []any{map[string]any{"type": "text", "md": md}}}}}
	}
	c.want(404, "PUT", "/api/v1/drafts/01JABCDEFGHJKMNPQRSTVWXYZ0", amira, map[string]any{"base_revision": 0, "content": content("x")})
	c.want(422, "POST", "/api/v1/drafts", amira, map[string]any{"content": "not content"})
	created := c.want(201, "POST", "/api/v1/drafts", amira, map[string]any{"content": content("first")})
	id, rev := created["id"].(string), created["revision"].(float64)
	if rev != 1 || created["saved_at"] == nil {
		t.Fatalf("created: %v", created)
	}
	rev2 := c.want(200, "PUT", "/api/v1/drafts/"+id, amira, map[string]any{"base_revision": rev, "track_id": trackID, "content": content("second")})["revision"].(float64)
	c.want(409, "PUT", "/api/v1/drafts/"+id, amira, map[string]any{"base_revision": rev, "content": content("stale")})
	c.want(404, "GET", "/api/v1/drafts/"+id, tomas, nil)
	if d := c.want(200, "GET", "/api/v1/drafts/"+id, amira, nil); d["track_id"] != trackID || d["status"] != "editing" || d["revision"] != rev2 ||
		d["image_urls"] == nil {
		t.Fatalf("draft: %v", d)
	}
	if l := items(c.want(200, "GET", "/api/v1/drafts", amira, nil), "drafts"); len(l) != 1 || l[0].(map[string]any)["title"] != "Dirhams" ||
		l[0].(map[string]any)["preview"] != "second" {
		t.Fatalf("list: %v", l)
	}

	c.want(204, "DELETE", "/api/v1/drafts/"+id, amira, nil)
	c.want(404, "GET", "/api/v1/drafts/"+id, amira, nil)
	c.want(204, "POST", "/api/v1/drafts/"+id+"/restore", amira, nil)

	c.want(409, "POST", "/api/v1/drafts/"+id+"/post", amira, map[string]any{"revision": rev})
	post := c.want(201, "POST", "/api/v1/drafts/"+id+"/post", amira, map[string]any{"revision": rev2})["id"].(string)
	if d := c.want(200, "GET", "/api/v1/drafts/"+id, amira, nil); d["status"] != "posted" || d["post_id"] != post {
		t.Fatalf("posted draft: %v", d)
	}
	c.want(200, "GET", "/api/v1/posts/"+post, "", nil)

	other := c.want(201, "POST", "/api/v1/drafts", amira, map[string]any{"content": content("gone soon")})["id"].(string)
	c.want(204, "POST", "/api/v1/drafts/"+other+"/discard", amira, nil)
	c.want(410, "PUT", "/api/v1/drafts/"+other, amira, map[string]any{"base_revision": 1, "content": content("again")})
}
