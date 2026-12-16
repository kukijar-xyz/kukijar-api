package api

import "testing"

// TestRoadmaps builds a roadmap, posts a kuki to a step, checks a step and deletes the roadmap.
func TestRoadmaps(t *testing.T) {
	c, v, _ := newAPI(t)
	amira, tomas := c.person(v, 1, "amira"), c.person(v, 2, "tomas")
	trackID := c.want(201, "POST", "/api/v1/tracks", amira, map[string]any{"title": "Coins"})["id"].(string)
	base, page := "/api/v1/tracks/"+trackID, "/api/v1/users/amira/tracks/coins/roadmap"

	c.want(404, "GET", page, "", nil)
	if st := c.want(200, "GET", base+"/steps", amira, nil); st["selected"] != "" || len(items(st, "steps")) != 0 {
		t.Fatalf("steps without a roadmap: %v", st)
	}
	two := map[string]any{"version": 0, "steps": []map[string]string{{"title": "Weights"}, {"title": "Mints", "body_md": "**Where**"}}}
	c.want(404, "PUT", base+"/roadmap", tomas, two)
	if e := c.want(422, "PUT", base+"/roadmap", amira, map[string]any{"version": 0, "steps": []map[string]string{{"body_md": "no title"}}})["error"].(map[string]any); e["field"] != "steps[0].title" {
		t.Fatalf("step without a title: %v", e)
	}
	if got := c.want(200, "PUT", base+"/roadmap", amira, two); got["version"] != 2.0 {
		t.Fatalf("save: %v", got)
	}
	c.want(409, "PUT", base+"/roadmap", amira, two) // version 0 again: made meanwhile

	st := c.want(200, "GET", base+"/steps", amira, nil)
	steps := items(st, "steps")
	first, second := steps[0].(map[string]any)["id"].(string), steps[1].(map[string]any)["id"].(string)
	if st["club"] != false || st["selected"] != first {
		t.Fatalf("steps: %v", st)
	}
	c.want(404, "GET", base+"/steps", tomas, nil)
	c.want(201, "POST", "/api/v1/posts", amira, map[string]any{"track_id": trackID, "content": map[string]any{"v": 1, "step_id": second,
		"chunks": []map[string]any{{"id": "c1", "blocks": []any{map[string]any{"type": "text", "md": "Mint marks."}}}}}})

	c.want(404, "PUT", base+"/roadmap/steps/"+first+"/check", tomas, nil)
	c.want(200, "PUT", base+"/roadmap/steps/"+first+"/check", amira, nil)
	if st := c.want(200, "GET", base+"/steps", amira, nil); st["selected"] != second {
		t.Fatalf("after a check, the next step: %v", st)
	}
	rm := c.want(200, "GET", page, "", nil)
	got := items(rm, "steps")
	s1, s2 := got[0].(map[string]any), got[1].(map[string]any)
	if rm["version"] != 2.0 || s1["checked_at"] == nil || len(items(s1, "kukis")) != 0 || len(items(s2, "kukis")) != 1 ||
		s2["body_html"] != "<p><strong>Where</strong></p>\n" {
		t.Fatalf("roadmap: %v", rm)
	}
	c.want(200, "DELETE", base+"/roadmap/steps/"+first+"/check", amira, nil)

	c.want(404, "DELETE", base+"/roadmap", tomas, nil)
	c.want(204, "DELETE", base+"/roadmap", amira, nil)
	c.want(404, "GET", page, "", nil)
}
