// Package posts holds learnings: 1–10 chunks posted to one of the author's tracks.
package posts

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

const (
	MaxChunks     = 10
	MaxTitle      = 100
	MaxChunkRunes = 1000
	MaxImages     = 4
	dailyLimit    = 3
	probationCap  = 1
)

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	users *users.Service
	md    *markdown.Renderer
}

func NewService(pool *pgxpool.Pool, u *users.Service, md *markdown.Renderer) *Service {
	return &Service{pool: pool, q: New(pool), users: u, md: md}
}

type zoneKey struct{}

// WithZone sets the viewer's time zone, whose midnight resets the daily allowance.
func WithZone(ctx context.Context, loc *time.Location) context.Context {
	return context.WithValue(ctx, zoneKey{}, loc)
}

// ZoneOf parses an IANA zone name such as "Asia/Baku"; empty or unknown names give UTC.
func ZoneOf(name string) *time.Location {
	if name == "" || len(name) > 64 {
		return time.UTC
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.UTC
}

// dayStart is the last midnight in the zone from ctx (UTC when unset).
func dayStart(ctx context.Context, now time.Time) time.Time {
	loc, _ := ctx.Value(zoneKey{}).(*time.Location)
	if loc == nil {
		loc = time.UTC
	}
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// Allowance is how many posts the actor may still publish today, out of limit. Today starts at midnight in
// the viewer's zone; since the client picks the zone, the last 24 hours are also capped at twice the limit,
// the most an honest user can post across one midnight, so switching zones gains nothing more.
// Drafts waiting to post count as posted.
func (s *Service) Allowance(ctx context.Context, actor *auth.Actor) (left, limit int, err error) {
	return s.allowance(ctx, s.q, actor)
}

func (s *Service) allowance(ctx context.Context, q *Queries, actor *auth.Actor) (left, limit int, err error) {
	if actor == nil {
		return 0, 0, apperr.ErrForbidden
	}
	u, err := s.users.Get(ctx, actor.UserID)
	if err != nil {
		return 0, 0, err
	}
	limit = dailyLimit
	if u.Probation {
		limit = probationCap
	}
	now := time.Now()
	today, err := q.CountPostsSince(ctx, CountPostsSinceParams{AuthorID: u.ID, CreatedAt: dayStart(ctx, now)})
	if err != nil {
		return 0, 0, err
	}
	day, err := q.CountPostsSince(ctx, CountPostsSinceParams{AuthorID: u.ID, CreatedAt: now.Add(-24 * time.Hour)})
	return max(min(limit-int(today), 2*limit-int(day)), 0), limit, err
}

// Reserve takes one of today's places inside the caller's transaction, after locking the author's row so two
// tabs can't both take the last one. The caller then publishes in the same tx.
func (s *Service) Reserve(ctx context.Context, tx pgx.Tx, actor *auth.Actor) error {
	q := s.q.WithTx(tx)
	if err := q.LockUser(ctx, actor.UserID); err != nil {
		return err
	}
	left, limit, err := s.allowance(ctx, q, actor)
	switch {
	case err != nil:
		return err
	case left == 0:
		analytics.Capture(actor.UserID, "rate_limited", analytics.Props{"limit": limit})
		return apperr.ErrRateLimited
	}
	return nil
}

type CreateInput struct {
	TrackID string
	Content Content
}

// Create publishes a post at once (the app API); the web editor posts through drafts.
func (s *Service) Create(ctx context.Context, actor *auth.Actor, in CreateInput) (Post, error) {
	var p Post
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.Reserve(ctx, tx, actor); err != nil {
			return err
		}
		var err error
		p, err = s.Publish(ctx, tx, actor.UserID, in.TrackID, in.Content)
		return err
	})
	if err == nil {
		s.Posted(ctx, p, in.Content)
	}
	return p, err
}

// Posted sends kuki_posted, with the author's kuki count as a person property. Call it after the commit.
func (s *Service) Posted(ctx context.Context, p Post, c Content) {
	props := analytics.Props{"kuki_id": p.ID, "track_id": p.TrackID, "chunk_count": len(c.Chunks),
		"has_code": false, "has_image": false, "has_math": false, "has_diagram": false, "club": clubs.ClubTrack(ctx, s.pool, p.TrackID)}
	for _, ch := range c.Chunks {
		for _, b := range ch.Blocks {
			switch b.Type {
			case "code":
				props["has_code"] = true
			case "picture":
				props["has_image"] = true
			case "formula":
				props["has_math"] = true
			case "diagram":
				props["has_diagram"] = true
			}
		}
	}
	if n, err := s.q.CountPostsSince(ctx, CountPostsSinceParams{AuthorID: p.AuthorID}); err == nil {
		props["$set"] = map[string]any{"kukis_count": n}
	}
	analytics.Capture(p.AuthorID, "kuki_posted", props)
}

// Publish creates the post inside the caller's transaction; its created_at is this moment.
// The caller has already checked posting access and the daily limit.
func (s *Service) Publish(ctx context.Context, tx pgx.Tx, authorID, trackID string, c Content) (Post, error) {
	q := s.q.WithTx(tx)
	if err := s.checkTrack(ctx, q, authorID, trackID); err != nil {
		return Post{}, err
	}
	step, err := checkStep(ctx, q, trackID, c.StepID)
	if err != nil {
		return Post{}, err
	}
	if err := clubs.MayPost(ctx, tx, trackID, c.StepID); err != nil {
		return Post{}, err
	}
	chunks, images, err := s.prepare(ctx, q, authorID, &c)
	if err != nil {
		return Post{}, err
	}
	id := ulid.Make().String()
	p, err := q.CreatePost(ctx, CreatePostParams{ID: id, AuthorID: authorID, TrackID: trackID, Title: c.Title, StepID: step, SlugFrom: slugFrom(c.Title, chunks)})
	if err != nil {
		return Post{}, err
	}
	if err := s.insertChunks(ctx, q, id, authorID, chunks, images); err != nil {
		return Post{}, err
	}
	_, err = s.users.MaybeEndProbation(ctx, tx, authorID) // the slow route counts kukis
	return p, err
}

func (s *Service) checkTrack(ctx context.Context, q *Queries, authorID, trackID string) error {
	owner, err := q.GetTrackOwner(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != authorID) {
		return apperr.Invalid("track", "Pick one of your tracks")
	}
	return err
}

// checkStep is nil for no step, or the step when it is on the kuki's track.
func checkStep(ctx context.Context, q *Queries, trackID, stepID string) (*string, error) {
	if stepID == "" {
		return nil, nil
	}
	t, err := q.StepTrack(ctx, stepID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t != trackID) {
		return nil, apperr.Invalid("step", "Pick a step from this track")
	}
	return &stepID, err
}

// slugFrom is what a kuki's slug is made from: its title, or its first chunk when it has none.
func slugFrom(title string, chunks []prepared) string {
	if title != "" {
		return title
	}
	return chunks[0].md
}

type prepared struct {
	md, html string
	content  []byte
}

// prepare tidies the title, drops empty chunks, checks the limits, and turns each chunk into Markdown and sanitized HTML.
// HTML is always made here from the content; the browser's is never trusted.
func (s *Service) prepare(ctx context.Context, q *Queries, authorID string, c *Content) ([]prepared, []string, error) {
	if err := c.Check(); err != nil {
		return nil, nil, err
	}
	var keep []ChunkContent
	var ids []string
	for _, ch := range c.Chunks {
		if ch.Empty() {
			continue
		}
		keep = append(keep, ch)
		for _, a := range ch.Blocks {
			if a.Type == "picture" && a.ImageID != "" {
				ids = append(ids, a.ImageID)
			}
		}
	}
	if len(keep) == 0 {
		return nil, nil, apperr.Invalid("chunks", "Write something first")
	}
	paths := map[string]string{}
	if len(ids) > 0 {
		rows, err := q.ImagePaths(ctx, ImagePathsParams{OwnerID: authorID, Ids: ids})
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			paths[r.ID] = storage.PublicPrefix + r.StoragePath
		}
	}
	out := make([]prepared, 0, len(keep))
	images := 0
	for _, ch := range keep {
		if s.Length(ch) > MaxChunkRunes {
			return nil, nil, apperr.Invalid("chunks", "Each chunk can be up to 1,000 characters")
		}
		for _, a := range ch.Blocks {
			if a.Type == "picture" && a.ImageID != "" && paths[a.ImageID] == "" {
				return nil, nil, apperr.Invalid("chunks", "A picture didn’t finish uploading. Remove it or choose it again.")
			}
			if utf8.RuneCountInString(a.Alt) > MaxAlt {
				return nil, nil, apperr.Invalid("chunks", "Picture descriptions can be up to 300 characters")
			}
		}
		md := toMarkdown(ch, func(id string) string { return paths[id] })
		h, err := s.md.Render(md)
		if err != nil {
			return nil, nil, err
		}
		images += strings.Count(h, "<img ")
		js, err := json.Marshal(ch)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, prepared{md: md, html: h, content: js})
	}
	if images > MaxImages {
		return nil, nil, apperr.Invalid("chunks", "A kuki can have up to 4 pictures")
	}
	return out, ids, nil
}

func (s *Service) insertChunks(ctx context.Context, q *Queries, postID, authorID string, chunks []prepared, images []string) error {
	for i, c := range chunks {
		if err := q.InsertChunk(ctx, InsertChunkParams{PostID: postID, Position: int32(i + 1), BodyMd: c.md, BodyHtml: c.html, Content: c.content}); err != nil {
			return err
		}
	}
	if len(images) == 0 {
		return nil
	}
	return q.AttachImages(ctx, AttachImagesParams{PostID: &postID, OwnerID: authorID, Ids: images})
}

// Update replaces a post's chunks. Only its author may edit; edits don't count against the daily limit.
// Editing a folded post reopens it (reopened is true) and clears its Slop: new reactions decide.
func (s *Service) Update(ctx context.Context, actor *auth.Actor, id string, c Content) (reopened bool, err error) {
	if actor == nil {
		return false, apperr.ErrForbidden
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		post, err := q.GetPostAuthor(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		author := post.AuthorID
		if author != actor.UserID {
			return apperr.ErrForbidden
		}
		step, err := checkStep(ctx, q, post.TrackID, c.StepID)
		if err != nil {
			return err
		}
		if err := clubs.MayPost(ctx, tx, post.TrackID, c.StepID); err != nil {
			return err
		}
		if err := q.SetStep(ctx, SetStepParams{ID: id, StepID: step}); err != nil {
			return err
		}
		chunks, images, err := s.prepare(ctx, q, author, &c)
		if err != nil {
			return err
		}
		if err := q.DeleteChunks(ctx, id); err != nil {
			return err
		}
		if err := s.insertChunks(ctx, q, id, author, chunks, images); err != nil {
			return err
		}
		if err := q.SetTitle(ctx, SetTitleParams{ID: id, Title: c.Title, SlugFrom: slugFrom(c.Title, chunks)}); err != nil {
			return err
		}
		n, err := q.Reopen(ctx, id)
		if err != nil {
			return err
		}
		if reopened = n > 0; reopened {
			if err := q.DeleteSlop(ctx, id); err != nil {
				return err
			}
		}
		return q.TouchPost(ctx, id)
	})
	return reopened, err
}

// Delete hides the author's kuki everywhere; Restore is the Undo shown right after. The row stays, so
// the daily limit still counts it and its reactions and saves come back with it.
func (s *Service) Delete(ctx context.Context, actor *auth.Actor, id string) error {
	return s.own(actor, func(uid string) (int64, error) {
		return s.q.DeletePost(ctx, DeletePostParams{ID: id, AuthorID: uid})
	})
}

func (s *Service) Restore(ctx context.Context, actor *auth.Actor, id string) error {
	return s.own(actor, func(uid string) (int64, error) {
		return s.q.RestorePost(ctx, RestorePostParams{ID: id, AuthorID: uid})
	})
}

// own runs a change that touches no rows unless the actor wrote the kuki: anyone else gets a 404.
func (s *Service) own(actor *auth.Actor, f func(userID string) (int64, error)) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	n, err := f(actor.UserID)
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// ContentOf is a post's chunks in the editor's format, converting any chunk saved before chunks had content.
func ContentOf(chunks []Chunk) Content {
	c := Content{V: 1}
	for i, ch := range chunks {
		var cc ChunkContent
		if json.Unmarshal(ch.Content, &cc) != nil {
			cc = FromMarkdown(ch.BodyMd, "c"+strconv.Itoa(i+1))
		}
		if cc.Blocks == nil {
			cc.Blocks = []Block{}
		}
		c.Chunks = append(c.Chunks, cc)
	}
	return c
}

// LastTrack is the track the user last posted to, or "".
func (s *Service) LastTrack(ctx context.Context, userID string) string {
	id, _ := s.q.LastTrack(ctx, userID)
	return id
}

// ChunkHTML is a chunk rendered as readers will see it, pictures at the given URLs.
func (s *Service) ChunkHTML(c ChunkContent, images map[string]string) string {
	return s.TextHTML(toMarkdown(c, func(id string) string { return images[id] }))
}

// TextHTML is Markdown text rendered for the editor to start from; sanitized like any post.
func (s *Service) TextHTML(md string) string {
	h, _ := s.md.Render(md)
	return h
}

// ImageURLs maps the owner's picture ids in c to where they're served, so the editor can show them.
func (s *Service) ImageURLs(ctx context.Context, ownerID string, c Content) (map[string]string, error) {
	var ids []string
	for _, ch := range c.Chunks {
		for _, a := range ch.Blocks {
			if a.Type == "picture" && a.ImageID != "" {
				ids = append(ids, a.ImageID)
			}
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ImagePaths(ctx, ImagePathsParams{OwnerID: ownerID, Ids: ids})
	for _, r := range rows {
		out[r.ID] = storage.PublicPrefix + r.StoragePath
	}
	return out, err
}
