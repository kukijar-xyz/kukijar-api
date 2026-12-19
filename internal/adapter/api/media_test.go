package api

import "testing"

// TestImagePaths: kukijar-web stores the files; the API takes their paths, only inside the person's own folder.
func TestImagePaths(t *testing.T) {
	c, v, _ := newAPI(t)
	tok := c.person(v, 1, "amira")
	me, other := "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"

	img := c.want(201, "POST", "/api/v1/images", tok, map[string]any{"path": me + "/a.webp", "width": 30, "height": 20})
	if img["id"] == "" || img["url"] != "/media/"+me+"/a.webp" || img["width"] != 30.0 {
		t.Fatalf("image: %v", img)
	}
	for _, path := range []string{other + "/a.webp", "uploads/" + me + "/a.webp"} {
		if e := c.want(422, "POST", "/api/v1/images", tok, map[string]any{"path": path, "width": 30, "height": 20}); e["error"].(map[string]any)["field"] != "path" {
			t.Fatalf("image %q: %v", path, e)
		}
	}

	if a := c.want(200, "PUT", "/api/v1/me/avatar", tok, map[string]string{"path": "avatars/" + me + "/p.jpg"}); a["photo_url"] != "https://kuki.test/media/avatars/"+me+"/p.jpg" {
		t.Fatalf("avatar: %v", a)
	}
	for _, path := range []string{"avatars/" + other + "/p.jpg", "uploads/" + me + "/p.jpg"} {
		if e := c.want(422, "PUT", "/api/v1/me/avatar", tok, map[string]string{"path": path}); e["error"].(map[string]any)["field"] != "path" {
			t.Fatalf("avatar %q: %v", path, e)
		}
	}
}
