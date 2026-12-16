package posts

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

type Thread struct {
	Post   Post
	Author User
	Track  Track
	Number int // this post's position in its track
	Total  int // posts in the track
	Topic  struct{ Slug, Name string }
	Others int // other people learning Topic
	Step   struct {
		Title    string
		Position int // 0 when the kuki has no step
	}
	Chunks []Chunk
	Prev   *Link
	Next   *Link
}

type Link struct {
	ID      string
	Slug    string
	Excerpt string // the title, or the start of the first chunk
}

// Get finds a post by its ID or its slug, current or old: a renamed kuki keeps its ULID tail.
// Callers that show the post at a slug URL redirect when idOrSlug isn't t.Post.Slug.
func (s *Service) Get(ctx context.Context, idOrSlug string) (*Thread, error) {
	row, err := s.q.GetPost(ctx, idOrSlug)
	if errors.Is(err, pgx.ErrNoRows) && len(idOrSlug) >= 6 && idOrSlug == strings.ToLower(idOrSlug) {
		if ids, e := s.q.PostIDsByTail(ctx, idOrSlug); e != nil {
			return nil, e
		} else if len(ids) == 1 {
			row, err = s.q.GetPost(ctx, ids[0])
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	t := &Thread{Post: row.Post, Author: row.User, Track: row.Track, Number: int(row.Number), Total: int(row.Total), Others: int(row.Others)}
	t.Topic.Slug, t.Topic.Name = row.TopicSlug, row.TopicName
	t.Step.Title, t.Step.Position = row.StepTitle, int(row.StepPosition)
	if t.Chunks, err = s.q.ListChunks(ctx, row.Post.ID); err != nil {
		return nil, err
	}
	if t.Prev, err = s.neighbor(ctx, row.Post, -1); err != nil {
		return nil, err
	}
	t.Next, err = s.neighbor(ctx, row.Post, 1)
	return t, err
}

func (s *Service) neighbor(ctx context.Context, p Post, dir int32) (*Link, error) {
	n, err := s.q.Neighbor(ctx, NeighborParams{TrackID: p.TrackID, Dir: dir, CreatedAt: p.CreatedAt, ID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Link{ID: n.ID, Slug: n.Slug, Excerpt: Label(n.Title, n.BodyHtml, 80)}, nil
}

// Label names a kuki in one line: its title, or its first chunk's text cut to n characters.
func Label(title, firstHTML string, n int) string {
	if title != "" {
		return title
	}
	return markdown.Excerpt(firstHTML, n)
}

type Card struct {
	Post      Post
	Author    User
	FirstHTML string // the feed shows only the first chunk
}

const pageSize = 20

// ByTrack lists a track's posts newest first. cursor is "" for the first page; next is "" on the last.
func (s *Service) ByTrack(ctx context.Context, trackID, cursor string) (cards []Card, next string, err error) {
	at, id := time.Now().Add(time.Hour), "~"
	if cursor != "" {
		if at, id, err = DecodeCursor(cursor); err != nil {
			return nil, "", apperr.Invalid("cursor", "Bad page link")
		}
	}
	rows, err := s.q.ListTrackPosts(ctx, ListTrackPostsParams{TrackID: trackID, BeforeAt: at, BeforeID: id, Lim: pageSize})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		cards = append(cards, Card{Post: r.Post, Author: r.User, FirstHTML: r.BodyHtml})
	}
	if len(rows) == pageSize {
		last := rows[len(rows)-1].Post
		next = EncodeCursor(last.CreatedAt, last.ID)
	}
	return cards, next, nil
}

// ByStep is a track's kukis on roadmap steps, keyed by step ID, oldest first, with the same rows as ByTrack.
func (s *Service) ByStep(ctx context.Context, trackID string) (map[string][]Card, error) {
	rows, err := s.q.ListStepPosts(ctx, trackID)
	out := map[string][]Card{}
	for _, r := range rows {
		out[*r.Post.StepID] = append(out[*r.Post.StepID], Card{Post: r.Post, Author: r.User, FirstHTML: r.BodyHtml})
	}
	return out, err
}

func EncodeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "." + id))
}

func DecodeCursor(c string) (time.Time, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", err
	}
	us, id, ok := strings.Cut(string(b), ".")
	n, err := strconv.ParseInt(us, 10, 64)
	if !ok || err != nil {
		return time.Time{}, "", errors.New("bad cursor")
	}
	return time.UnixMicro(n), id, nil
}

// Feed is a track's newest posts with full HTML, for its RSS feed.
func (s *Service) Feed(ctx context.Context, trackID string) ([]ListTrackFeedRow, error) {
	return s.q.ListTrackFeed(ctx, trackID)
}

// Opened sends kuki_opened for whoever reads the kuki, signed in (a) or not.
func (s *Service) Opened(ctx context.Context, a *auth.Actor, t *Thread) {
	analytics.Capture(analytics.Viewer(ctx, a), "kuki_opened", analytics.Props{"kuki_id": t.Post.ID, "author_id": t.Post.AuthorID, "track_id": t.Track.ID})
}
