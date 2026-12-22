package api

import (
	"strings"
	"testing"
)

// TestComments writes, lists, edits and deletes a comment and a reply through the API.
func TestComments(t *testing.T) {
	c, v, pool := newAPI(t)
	amira, tomas := c.person(v, 1, "amira"), c.person(v, 2, "tomas")
	trackID := c.want(201, "POST", "/api/v1/tracks", amira, map[string]any{"title": "Coins"})["id"].(string)
	pool.Exec(t.Context(), "UPDATE users SET probation = false WHERE handle = 'amira'")
	chunk := func(md string) map[string]any {
		return map[string]any{"id": "c1", "blocks": []any{map[string]any{"type": "text", "md": md}}}
	}
	post := c.want(201, "POST", "/api/v1/posts", amira, map[string]any{"track_id": trackID,
		"content": map[string]any{"chunks": []any{chunk("kuki")}}})["id"].(string)
	path := "/api/v1/posts/" + post + "/comments"

	c.want(401, "POST", path, "", map[string]any{"content": chunk("hi")})
	top := c.want(201, "POST", path, tomas, map[string]any{"content": chunk("**hi** @amira")})
	id := top["id"].(string)
	if !strings.Contains(top["html"].(string), "<strong>hi</strong>") || top["content"] == nil {
		t.Fatalf("created: %v", top)
	}
	c.want(201, "POST", path, amira, map[string]any{"content": chunk("thanks"), "parent_id": id})

	l := c.want(200, "GET", path+"?comment="+id, "", nil)
	got := items(l, "items")
	if len(got) != 1 || l["linked"] == nil {
		t.Fatalf("list: %v", l)
	}
	first := got[0].(map[string]any)
	if len(first["replies"].([]any)) != 1 || first["content"] != nil || len(first["mentions"].([]any)) != 1 || len(first["actions"].([]any)) != 0 {
		t.Fatalf("comment signed out: %v", first)
	}
	if l := c.want(200, "GET", path+"?comment=NOPE", "", nil); l["linked_gone"] != true {
		t.Fatalf("gone link: %v", l)
	}
	c.want(200, "GET", "/api/v1/comments/"+id+"/replies", "", nil)

	c.want(422, "PUT", "/api/v1/comments/"+id+"/reaction", amira, map[string]any{"kind": "slop"})
	if rx := c.want(200, "PUT", "/api/v1/comments/"+id+"/reaction", amira, map[string]any{"kind": "sweet"}); rx["mine"] != "sweet" {
		t.Fatalf("react: %v", rx)
	}
	if rx := c.want(200, "DELETE", "/api/v1/comments/"+id+"/reaction", amira, nil); rx["mine"] != nil {
		t.Fatalf("unreact: %v", rx)
	}
	c.want(403, "PUT", "/api/v1/comments/"+id, amira, map[string]any{"content": chunk("not mine")})
	if e := c.want(200, "PUT", "/api/v1/comments/"+id, tomas, map[string]any{"content": chunk("hello @amira")}); e["edited"] != true {
		t.Fatalf("edit: %v", e)
	}
	n := items(c.want(200, "GET", "/api/v1/notifications", amira, nil), "items")
	if len(n) == 0 || n[0].(map[string]any)["kind"] != "mention" || n[0].(map[string]any)["comment_id"] != id || n[0].(map[string]any)["excerpt"] != "hello @amira" {
		t.Fatalf("mention wins over comment: %v", n)
	}
	if p := c.want(200, "PATCH", "/api/v1/notifications/settings", amira, map[string]any{"comments": false}); p["comments"] != false {
		t.Fatalf("comments switch: %v", p)
	}
	c.want(204, "DELETE", "/api/v1/comments/"+id, amira, nil) // the kuki's author removes it; a placeholder stays
	if p := items(c.want(200, "GET", path, "", nil), "items")[0].(map[string]any); p["state"] != "removed" || p["author"] != nil {
		t.Fatalf("placeholder: %v", p)
	}
}
