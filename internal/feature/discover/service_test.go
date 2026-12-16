package discover

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestStrip(t *testing.T) {
	sq, n := Strip([]int32{0, 2, 11, 2, 12, -1})
	if n != 3 || !sq[11] || !sq[9] || !sq[0] || sq[10] {
		t.Fatalf("strip: %v %d", sq, n)
	}
}

func TestExploreAndSearch(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }
	// 1 Ann: steady, 2 Bo: saved once, 3 Cy: probation, 4 Di: reader who follows Ann and Bo, 5 Ed: reader who follows Di
	for n, h := range []string{"ann", "boo", "cyd", "dia", "eda"} {
		exec(`INSERT INTO users (id, handle, display_name, color, probation) VALUES ($1, $2, $3, 'teal', $4)`,
			id(n+1), h, "Person "+h, h == "cyd")
	}
	exec(`INSERT INTO topics (id, slug, name) VALUES (1, 'numismatics', 'Numismatics'), (2, 'gpus', 'GPUs')`)
	for _, tr := range [][3]any{{"ta", id(1), 1}, {"tb", id(2), 1}, {"tc", id(3), 1}, {"tb2", id(2), 2}} {
		exec(`INSERT INTO tracks (id, owner_id, slug, title) VALUES ($1, $2, $1, 'Coins ' || $1)`, tr[0], tr[1])
		exec(`INSERT INTO track_topics VALUES ($1, $2)`, tr[0], tr[2])
	}
	for w := range 5 { // Ann posted in 5 different weeks
		exec(`INSERT INTO posts (id, author_id, track_id, created_at) VALUES ($1, $2, 'ta', now() - $3 * interval '1 week')`, fmt.Sprint("pa", w), id(1), w)
	}
	exec(`INSERT INTO posts (id, author_id, track_id) VALUES ('pb', $1, 'tb'), ('pc', $2, 'tc')`, id(2), id(3))
	exec(`INSERT INTO saves (user_id, post_id) VALUES ($1, 'pb')`, id(4))
	exec(`INSERT INTO follows (id, follower_id, author_id, track_id) VALUES ('f1', $1, $2, NULL), ('f2', $1, $3, 'tb'), ('f3', $4, $1, NULL)`,
		id(4), id(1), id(2), id(5))

	s := NewService(pool)
	ids := func(sort, topic string, a *auth.Actor) []string {
		t.Helper()
		rows, err := s.Explore(ctx, a, sort, topic)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	if got := fmt.Sprint(ids("consistent", "", nil)); got != "[ta tb]" {
		t.Errorf("consistent = %s", got) // tc's author is on probation; tb2 never posted
	}
	if got := fmt.Sprint(ids("saved", "", nil)); got != "[tb]" {
		t.Errorf("saved = %s", got)
	}
	if got := fmt.Sprint(ids("network", "", &auth.Actor{UserID: id(5)})); got != "[tb ta]" {
		t.Errorf("network = %s", got)
	}
	if rows, _ := s.Explore(ctx, &auth.Actor{UserID: id(5)}, "network", ""); rows[0].NetworkName != "Person dia" {
		t.Errorf("network name = %q", rows[0].NetworkName)
	}
	if got := ids("network", "", nil); got != nil {
		t.Errorf("signed-out network = %v", got)
	}
	if got := fmt.Sprint(ids("new", "gpus", nil)); got != "[tb2]" {
		t.Errorf("topic = %s", got)
	}

	rows, _ := s.Explore(ctx, &auth.Actor{UserID: id(4)}, "consistent", "")
	if r := rows[0]; r.ID != "ta" || len(r.Weeks) != 5 || !r.Following || r.TopicSlug != "numismatics" || r.Others != 1 {
		t.Errorf("ann's row: %+v", r) // Bo is the other Numismatics learner; Cy is on probation
	}
	if rows[1].Following != true {
		t.Errorf("di follows tb: %+v", rows[1])
	}
	if got := fmt.Sprint(ids("consistent", "", &auth.Actor{UserID: id(1)})); got != "[tb]" {
		t.Errorf("ann sees her own track: %s", got)
	}

	res, err := s.Search(ctx, &auth.Actor{UserID: id(4)}, " COINS T", "")
	if err != nil || len(res.Tracks) != 3 || len(res.People) != 0 {
		t.Fatalf("search tracks: %+v %v", res, err)
	}
	if r := res.Tracks[0]; r.ID != "ta" || len(r.Weeks) != 5 || r.Posts != 5 || !r.Following || r.Mine || r.Topics != "Numismatics" {
		t.Errorf("most consistent first, with its details: %+v", r)
	}
	res, _ = s.Search(ctx, nil, "cyd", "")
	if len(res.People) != 1 || len(res.Tracks) != 0 || res.People[0].Tracks != 1 {
		t.Fatalf("search people: %+v", res)
	}
	res, _ = s.Search(ctx, &auth.Actor{UserID: id(2)}, "gpu", "")
	if len(res.Topics) != 1 || res.Topics[0].Slug != "gpus" || res.Topics[0].Learners != 1 {
		t.Fatalf("search topics: %+v", res)
	}
	if len(res.Tracks) != 1 || res.Tracks[0].ID != "tb2" || !res.Tracks[0].Mine {
		t.Fatalf("tracks match by topic: %+v", res.Tracks)
	}
	res, _ = s.Search(ctx, nil, "gpu", "people")
	if !res.Empty() || len(res.Suggest) == 0 {
		t.Fatalf("one kind only, with suggestions when empty: %+v", res)
	}
	exec(`UPDATE users SET bio = 'Collects old GPUs' WHERE id = $1`, id(5))
	if res, _ = s.Search(ctx, nil, "gpus", "people"); len(res.People) != 1 || res.People[0].Handle != "eda" {
		t.Fatalf("people by bio: %+v", res.People)
	}
	exec(`INSERT INTO chunks (post_id, position, body_md, body_html) VALUES
		('pa0', 1, 'intro', '<p>intro</p>'), ('pa0', 2, 'A Roman Denarius', '<p>A Roman Denarius</p>'),
		('pb', 1, 'denarius too', '<p>denarius too</p>'), ('pc', 1, 'denarius again', '<p>denarius again</p>')`)
	exec(`INSERT INTO posts (id, author_id, track_id, folded) VALUES ('pf', $1, 'ta', true)`, id(1))
	exec(`INSERT INTO chunks (post_id, position, body_md, body_html) VALUES ('pf', 1, 'folded denarius', '<p>x</p>')`)
	res, _ = s.Search(ctx, nil, "DENARIUS", "kukis")
	if len(res.Kukis) != 2 || res.Kukis[0].ID != "pb" || res.Kukis[1].ID != "pa0" || res.Kukis[1].Position != 2 {
		t.Fatalf("kukis: newest first, first matching chunk, no probation or folded: %+v", res.Kukis)
	}
	if _, err = s.Search(ctx, nil, "x", "posts"); err == nil {
		t.Error("unknown kind should be not found")
	}

	sm, err := s.Sitemap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, r := range sm {
		if strings.Contains(r.Path, "cyd") || r.Lastmod.IsZero() {
			t.Errorf("sitemap row: %+v", r)
		}
		kinds[strings.SplitN(r.Path, "/", 3)[1]]++
	}
	// 6 kukis (not folded pf or probation pc); @ann: profile + ta, @boo: profile + tb, tb2 (readers have no track); 2 topics
	if got := fmt.Sprint(kinds); got != "map[@ann:2 @boo:3 p:6 t:2]" {
		t.Errorf("sitemap kinds = %s", got)
	}
}
