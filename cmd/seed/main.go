// Command seed fills a local database with demo people, tracks and posts across fields.
// It is idempotent and refuses to run against a non-local database unless -force is given.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/platform/db"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func main() {
	force := flag.Bool("force", false, "allow a non-local DATABASE_URL")
	flag.Parse()
	url := os.Getenv("DATABASE_URL")
	if !*force && !strings.Contains(url, "@localhost") && !strings.Contains(url, "@127.0.0.1") && !strings.Contains(url, "@db:") {
		log.Fatal("DATABASE_URL is not local; pass -force if you really mean it")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatal(err)
	}
	if err := seed(ctx, pool); err != nil {
		log.Fatal(err)
	}
	fmt.Println("seeded")
}

type person struct{ id, handle, name, color, bio string }

type track struct {
	id, owner, slug, title, desc, status string
	topics                               []string
	ageDays                              int
}

type post struct {
	id, track string
	ageHours  int
	chunks    []string
}

var people = []person{
	{"5eed0000-0000-0000-0000-000000000001", "orkan", "Orkan", "violet", "Learning how LLMs get served in production. Benchmarks, configs and the mistakes that cost me a weekend."},
	{"5eed0000-0000-0000-0000-000000000002", "truiz", "Tomás Ruiz", "teal", "Second-year maths student working through real analysis by hand."},
	{"5eed0000-0000-0000-0000-000000000003", "lena", "Lena Park", "blue", "Museum volunteer. Coins, catalogues and the people who struck them."},
	{"5eed0000-0000-0000-0000-000000000004", "meichen", "Mei Chen", "pink", "Learning Korean one grammar point a day."},
	{"5eed0000-0000-0000-0000-000000000005", "priya", "Priya Nair", "green", "Backend engineer reading Designing Data-Intensive Applications slowly."},
	{"5eed0000-0000-0000-0000-000000000007", "jweber", "Jonas Weber", "orange", "Backend developer picking up Rust."},
}

var tracksSeed = []track{
	{"seed-trk-inference", "orkan", "learning-inference-engineering", "Learning Inference Engineering", "Serving LLMs fast and cheap: batching, KV cache, quantization.", "active", []string{"Inference Engineering", "GPUs"}, 70},
	{"seed-trk-cuda", "orkan", "profiling-cuda-kernels", "Profiling CUDA kernels", "Nsight, occupancy and why my kernel is memory-bound.", "active", []string{"GPU programming"}, 2},
	{"seed-trk-measure", "truiz", "learning-measure-theory", "Learning measure theory", "From Riemann's limits to Lebesgue, with every proof by hand.", "active", []string{"Real analysis"}, 60},
	{"seed-trk-coins", "lena", "byzantine-coins", "Reading Byzantine coins", "Dating and attributing coins from a museum's uncatalogued drawer.", "active", []string{"Numismatics", "Byzantine history"}, 45},
	{"seed-trk-korean", "meichen", "learning-korean", "Learning Korean", "Grammar points, mistakes and the sentences that finally clicked.", "active", []string{"Korean"}, 30},
	{"seed-trk-ddia", "priya", "reading-ddia", "Reading DDIA", "One chapter at a time, with notes on what surprised me.", "paused", []string{"Distributed systems"}, 90},
	{"seed-trk-rust", "jweber", "learning-rust", "Learning Rust", "The borrow checker and me.", "active", []string{"Rust"}, 20},
}

var postsSeed = []post{
	{"seed-post-01", "seed-trk-inference", 2, []string{
		"KV cache was eating most of my GPU memory at batch 32. Switching to **paged attention** in vLLM and lowering `max_num_seqs` fixed the OOMs.\n\n```python\nllm = LLM(\n    model=\"meta-llama/Llama-3.1-8B\",\n    gpu_memory_utilization=0.90,\n    max_num_seqs=64,\n)\n```",
		"Why it helped, in short:\n\n- The old setup reserved a full contiguous block per sequence, most of it unused.\n- Paged attention hands out **small fixed-size blocks** on demand, like virtual memory pages.\n- Fewer concurrent sequences means less peak memory, at a small latency cost.",
		"**Mistake I made:** I first raised `gpu_memory_utilization` to 0.98. It stopped the OOMs in the benchmark but crashed the moment a second process touched the GPU.",
	}},
	{"seed-post-02", "seed-trk-inference", 30, []string{
		"Batch size and latency fight each other. Doubling the batch from 8 to 16 gave me 1.7× throughput but p95 latency went from 180 ms to 410 ms.",
		"Rule of thumb I'm using now: pick the largest batch where p95 stays under the product's budget, then stop.",
	}},
	{"seed-post-03", "seed-trk-inference", 24 * 9, []string{
		"Quantized the 8B model to int8 with `bitsandbytes`. Memory dropped from 16 GB to 8.5 GB; quality on my eval set dropped by less than one point. Worth it for this use.",
	}},
	{"seed-post-04", "seed-trk-cuda", 20, []string{
		"Installing Nsight Compute on a headless box: you don't need the GUI. `ncu --set full -o report ./app` writes a report you can open on your laptop.",
	}},
	{"seed-post-05", "seed-trk-measure", 5, []string{
		"Finally see why we need **measure theory**: the Riemann integral can't handle the indicator of the rationals on $[0,1]$, but the Lebesgue integral can, and it's simply 0.\n\n$$\n\\int_{[0,1]} \\mathbf{1}_{\\mathbb{Q}} \\, d\\mu = \\mu(\\mathbb{Q} \\cap [0,1]) = 0\n$$",
		"The key step: $\\mathbb{Q} \\cap [0,1]$ is countable, and every single point has measure zero, so countable additivity gives zero for the whole set.",
	}},
	{"seed-post-06", "seed-trk-measure", 24 * 6, []string{
		"Outer measure isn't additive on all sets. The Vitali set is the counterexample, and it needs the axiom of choice to even exist. That's why we restrict to *measurable* sets.",
	}},
	{"seed-post-07", "seed-trk-measure", 24 * 20, []string{
		"Monotone convergence theorem, the version I can actually remember:\n\n$$\n0 \\le f_n \\uparrow f \\implies \\int f_n \\, d\\mu \\to \\int f \\, d\\mu\n$$\n\nNo domination needed, just non-negative and increasing.",
	}},
	{"seed-post-08", "seed-trk-coins", 8, []string{
		"Identified the gold coin from the drawer: a **solidus of Justinian II**, first reign, with Christ on the obverse. It's the first coin ever to put Christ's portrait there.",
		"The museum's 1932 catalogue card says:\n\n> Gold, Byzantine, emperor unknown. Bought in Istanbul from a dealer near the Grand Bazaar.\n>\n> — Accession register, 1932",
		"So the card was wrong about \"emperor unknown\", but the provenance line is the only record of where it came from. Keeping both.",
	}},
	{"seed-post-09", "seed-trk-coins", 24 * 12, []string{
		"How to read a Byzantine mint mark: the letters in the exergue (below the line) name the mint. CON is Constantinople; the officina letter after it tells you which workshop struck it.",
	}},
	{"seed-post-10", "seed-trk-korean", 3, []string{
		"-는데 finally clicked: it sets up background for what comes next, like \"so here's the situation…\".\n\n> 비가 오는데 우산이 없어요.\n>\n> — It's raining, and (the thing is) I don't have an umbrella.",
	}},
	{"seed-post-11", "seed-trk-korean", 50, []string{
		"Mistake I keep making: using 은/는 where 이/가 belongs. 는 marks what we're talking about; 가 marks new information. \"누가 왔어요?\" needs 가 in the answer: \"민수가 왔어요.\"",
	}},
	{"seed-post-12", "seed-trk-ddia", 24 * 40, []string{
		"Chapter 5: leaderless replication needs quorums. With $n$ replicas, writes to $w$ and reads from $r$ overlap when $w + r > n$, so a read always sees at least one fresh copy.",
		"What surprised me: even with $w + r > n$ you can read stale data during sloppy quorums and hinted handoff. Quorums are a probability tool, not a guarantee.",
	}},
	// Folded by readers: see slopSeed.
	{"seed-post-13", "seed-trk-rust", 3, []string{
		"10 Rust tips every senior engineer needs to know this year. Number 7 will change how you write code forever. A thread.",
		"Tip 1: use iterators. Tip 2: prefer Option over null. Tip 3: clone less. Tip 4: borrow instead of moving. Tip 5 to 10 in the next chunk.",
		"Follow me for more tips like these. Save this for later.",
	}},
}

// Slop votes with their reasons; three of them fold the post when it's first seeded.
var slopSeed = map[string]map[string]string{
	"seed-post-13": {
		"orkan": "No real work here: a list of tips with no code of yours behind them.",
		"truiz": "The first chunk is a teaser. Tell us what you learned instead.",
		"lena":  "Tip 4 is the Rust book’s example, word for word.",
	},
}

// Reactions from the other seed people, so the sample user (orkan) has
// something in "See who reacted". Minutes after the post; Slop needs a reason.
var reactionSeed = []struct {
	post, handle, kind, reason string
	afterMin                   int
}{
	{"seed-post-01", "truiz", "sweet", "", 20},
	{"seed-post-01", "lena", "insight", "", 35},
	{"seed-post-01", "meichen", "sweet", "", 50},
	{"seed-post-01", "priya", "dope", "", 70},
	{"seed-post-01", "jweber", "slop", "Mostly the vLLM docs retold; show your own numbers.", 90},
	{"seed-post-02", "priya", "learned", "", 60},
	{"seed-post-02", "jweber", "curious", "", 120},
	{"seed-post-02", "truiz", "insight", "", 300},
	{"seed-post-04", "priya", "sweet", "", 30},
	{"seed-post-05", "orkan", "insight", "", 40},
	{"seed-post-08", "orkan", "sweet", "", 60},
}

// Seed people who follow orkan: an all-tracks follow and track follows, for the followers list.
var orkanFollowers = []struct{ handle, track string }{
	{"truiz", ""}, {"priya", "seed-trk-inference"}, {"lena", "seed-trk-inference"}, {"jweber", ""},
}

// follows the seed gives every real (non-seed) local user, so the feed has something in it.
var demoFollows = []struct{ author, track string }{
	{"orkan", "seed-trk-inference"},
	{"truiz", ""}, // all tracks
	{"lena", "seed-trk-coins"},
	{"meichen", "seed-trk-korean"},
	{"jweber", ""},
}

func seed(ctx context.Context, pool *pgxpool.Pool) error {
	ids := map[string]string{}
	for _, p := range people {
		_, err := pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color, bio, probation)
			VALUES ($1, $2, $3, $4, $5, false) ON CONFLICT DO NOTHING`, p.id, p.handle, p.name, p.color, p.bio)
		if err != nil {
			return err
		}
		var id string
		if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE handle = $1`, p.handle).Scan(&id); err != nil {
			return err
		}
		ids[p.handle] = id
	}

	now := time.Now()
	for _, t := range tracksSeed {
		_, err := pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title, description, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
			t.id, ids[t.owner], t.slug, t.title, t.desc, t.status, now.AddDate(0, 0, -t.ageDays))
		if err != nil {
			return err
		}
		for _, name := range t.topics {
			slug := strings.Trim(strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
					return r
				}
				return '-'
			}, strings.ToLower(name)), "-")
			_, err := pool.Exec(ctx, `WITH t AS (INSERT INTO topics (slug, name) VALUES ($1, $2)
				ON CONFLICT (slug) DO UPDATE SET slug = EXCLUDED.slug RETURNING id)
				INSERT INTO track_topics SELECT $3, id FROM t ON CONFLICT DO NOTHING`, slug, name, t.id)
			if err != nil {
				return err
			}
		}
	}

	md := markdown.New("")
	owners := map[string]string{}
	for _, t := range tracksSeed {
		owners[t.id] = ids[t.owner]
	}
	for _, p := range postsSeed {
		at := now.Add(-time.Duration(p.ageHours) * time.Hour)
		tag, err := pool.Exec(ctx, `INSERT INTO posts (id, author_id, track_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $4) ON CONFLICT DO NOTHING`, p.id, owners[p.track], p.track, at)
		if err != nil {
			return err
		}
		voted := 0
		for handle, reason := range slopSeed[p.id] {
			v, err := pool.Exec(ctx, `INSERT INTO reactions (user_id, post_id, kind, slop_reason, weight, created_at)
				VALUES ($1, $2, 'slop', $3, 1, $4) ON CONFLICT DO NOTHING`, ids[handle], p.id, reason, at.Add(time.Hour))
			if err != nil {
				return err
			}
			voted += int(v.RowsAffected())
		}
		if voted >= 3 { // folds as the reactions service would; an edit later reopens it
			if _, err := pool.Exec(ctx, `UPDATE posts SET folded = true WHERE id = $1`, p.id); err != nil {
				return err
			}
		}
		if tag.RowsAffected() == 0 {
			continue // already seeded
		}
		for i, c := range p.chunks {
			html, err := md.Render(c)
			if err != nil {
				return err
			}
			if _, err := pool.Exec(ctx, `INSERT INTO chunks (post_id, position, body_md, body_html) VALUES ($1, $2, $3, $4)`,
				p.id, i+1, c, html); err != nil {
				return err
			}
		}
		if _, err := pool.Exec(ctx, `UPDATE posts SET slug = post_slug(id, $2) WHERE id = $1`, p.id, p.chunks[0]); err != nil {
			return err
		}
	}

	for _, rs := range reactionSeed {
		var reason *string
		if rs.reason != "" {
			reason = &rs.reason
		}
		_, err := pool.Exec(ctx, `INSERT INTO reactions (user_id, post_id, kind, slop_reason, weight, created_at)
			SELECT $1, id, $3, $4, 1, created_at + make_interval(mins => $5) FROM posts WHERE id = $2
			ON CONFLICT DO NOTHING`, ids[rs.handle], rs.post, rs.kind, reason, rs.afterMin)
		if err != nil {
			return err
		}
	}
	for _, f := range orkanFollowers {
		_, err := pool.Exec(ctx, `INSERT INTO follows (id, follower_id, author_id, track_id)
			VALUES ('seed-follow-' || $1 || '-orkan', $2, $3, nullif($4, '')) ON CONFLICT DO NOTHING`,
			f.handle, ids[f.handle], ids["orkan"], f.track)
		if err != nil {
			return err
		}
	}

	// Real local users follow a mix of selected and all-tracks, and get one new-track prompt.
	_, err := pool.Exec(ctx, `
		WITH readers AS (SELECT id FROM users WHERE id::text NOT LIKE '5eed%' AND handle <> ALL($1))
		INSERT INTO follows (id, follower_id, author_id, track_id)
		SELECT 'seed-follow-' || r.id || '-' || f.author, r.id, u.id, nullif(f.track, '')
		FROM readers r CROSS JOIN unnest($2::text[], $3::text[]) AS f(author, track)
		JOIN users u ON u.handle = f.author
		WHERE r.id <> u.id
		ON CONFLICT DO NOTHING`, handles(), authorsOf(), tracksOf())
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `INSERT INTO follow_prompts (follower_id, track_id)
		SELECT DISTINCT follower_id, 'seed-trk-cuda' FROM follows WHERE author_id = $1 AND track_id IS NOT NULL
		ON CONFLICT DO NOTHING`, ids["orkan"])
	return err
}

func handles() []string {
	var h []string
	for _, p := range people {
		h = append(h, p.handle)
	}
	return h
}

func authorsOf() (a []string) {
	for _, f := range demoFollows {
		a = append(a, f.author)
	}
	return a
}

func tracksOf() (t []string) {
	for _, f := range demoFollows {
		t = append(t, f.track)
	}
	return t
}
