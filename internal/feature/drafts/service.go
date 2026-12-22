// Package drafts keeps kukis being written, private to their author, and posts them.
package drafts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	MaxDrafts = 100
	MaxBytes  = 256 << 10
)

// ErrFull is returned when someone with 100 drafts starts another.
var ErrFull = apperr.Invalid("draft", "You have 100 drafts. Delete one to start another.")

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	users *users.Service
	posts *posts.Service
}

func NewService(pool *pgxpool.Pool, u *users.Service, p *posts.Service) *Service {
	return &Service{pool: pool, q: New(pool), users: u, posts: p}
}

// Item is one row of the drafts list.
type Item struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`             // the first line of text, or the first attachment's kind
	Preview   string    `json:"preview,omitempty"` // the text after the title, plain, for list cards
	Track     string    `json:"track"`
	Chunks    int       `json:"chunks"`
	UpdatedAt time.Time `json:"updated_at"`
}

// List is the author's drafts, newest first, without empty ones. The editor hides the one that's open.
func (s *Service) List(ctx context.Context, actor *auth.Actor) ([]Item, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	rows, err := s.q.ListDrafts(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	out := []Item{}
	for _, r := range rows {
		c := posts.ParseContent(r.Content)
		title, n := summary(c)
		if c.Title != "" {
			title = c.Title
		}
		if title == "" {
			continue
		}
		out = append(out, Item{ID: r.ID, Title: title, Preview: preview(c, title), Track: r.TrackTitle, Chunks: n, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

var mdMarks = strings.NewReplacer("**", "", "__", "", "`", "", "\\", "", "*", "", "_", "")

// summary is a draft's first line of text (or "Picture", "Code"…) and how many chunks have something in them.
func summary(c posts.Content) (title string, chunks int) {
	kinds := map[string]string{"code": "Code", "quote": "Quote", "picture": "Picture", "formula": "Formula", "diagram": "Diagram"}
	for _, ch := range c.Chunks {
		if ch.Empty() {
			continue
		}
		chunks++
		if title != "" {
			continue
		}
		for _, line := range strings.Split(ch.Text(), "\n") {
			if line = plainLine(line); line != "" {
				if r := []rune(line); len(r) > 80 {
					line = string(r[:79]) + "…"
				}
				title = line
				break
			}
		}
		if items := ch.Items(); title == "" && len(items) > 0 {
			title = kinds[items[0].Type]
		}
	}
	return title, chunks
}

// plainLine is a line of Markdown text without list marks and emphasis.
func plainLine(line string) string {
	return mdMarks.Replace(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*+ ")))
}

// preview is the draft's text as one plain line, cut to 160 characters. A first line that is the title is left out.
func preview(c posts.Content, title string) string {
	var words []string
	for _, ch := range c.Chunks {
		for _, line := range strings.Split(ch.Text(), "\n") {
			line = plainLine(line)
			if len(words) == 0 && strings.HasPrefix(line, strings.TrimSuffix(title, "…")) {
				continue
			}
			words = append(words, strings.Fields(line)...)
		}
	}
	s := strings.Join(words, " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:159]) + "…"
	}
	return s
}

// View is one draft as the editor opens it.
type View struct {
	ID       string
	TrackID  *string
	Content  posts.Content
	Revision int
	Status   string // editing or posted
	PostID   *string
}

// Get opens a draft. Anyone but its author, and drafts in the trash or discarded, get not found.
func (s *Service) Get(ctx context.Context, actor *auth.Actor, id string) (*View, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	d, err := s.q.GetDraft(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (d.AuthorID != actor.UserID || d.DeletedAt != nil)) {
		return nil, apperr.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return &View{ID: d.ID, TrackID: d.TrackID, Content: posts.ParseContent(d.Content), Revision: int(d.Revision),
		Status: d.Status, PostID: d.PostID}, nil
}

// Input is a draft's track and content, as the editor sends them.
type Input struct {
	TrackID *string         `json:"track_id"`
	Content json.RawMessage `json:"content"`
}

type SaveInput struct {
	BaseRevision int `json:"base_revision"`
	Input
}

// Create starts a draft under a new id, at revision 1. Saving never uses a daily kuki.
func (s *Service) Create(ctx context.Context, actor *auth.Actor, in Input) (id string, revision int, savedAt time.Time, err error) {
	content, err := s.check(ctx, actor, &in)
	if err != nil {
		return "", 0, time.Time{}, err
	}
	id = ulid.Make().String()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := s.dropForeignTrack(ctx, tx, actor.UserID, &in); err != nil {
			return err
		}
		n, err := q.CountLive(ctx, actor.UserID)
		if err != nil {
			return err
		}
		if n >= MaxDrafts {
			return ErrFull
		}
		row, err := q.InsertDraft(ctx, InsertDraftParams{ID: id, AuthorID: actor.UserID, TrackID: in.TrackID, Content: content})
		revision, savedAt = int(row.Revision), row.UpdatedAt
		return err
	})
	if err != nil {
		return "", 0, time.Time{}, err
	}
	return id, revision, savedAt, nil
}

// Save updates a draft. It's safe to repeat: the same content sent again with an older revision returns
// the current one. Other changes on an old revision are a conflict and overwrite nothing; a discarded
// draft is gone. Saving never uses a daily kuki.
func (s *Service) Save(ctx context.Context, actor *auth.Actor, id string, in SaveInput) (revision int, savedAt time.Time, err error) {
	content, err := s.check(ctx, actor, &in.Input)
	if err != nil {
		return 0, time.Time{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := s.dropForeignTrack(ctx, tx, actor.UserID, &in.Input); err != nil {
			return err
		}
		cur, err := q.LockDraft(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		switch {
		case cur.AuthorID != actor.UserID:
			return apperr.ErrNotFound
		case cur.Status == "discarded" || cur.DeletedAt != nil:
			return apperr.ErrGone
		case cur.Status != "editing":
			return apperr.ErrConflict
		case int(cur.Revision) != in.BaseRevision:
			if jsonEqual(cur.Content, content) && ptrEq(cur.TrackID, in.TrackID) {
				revision, savedAt = int(cur.Revision), cur.UpdatedAt
				return nil
			}
			return apperr.ErrConflict
		}
		row, err := q.UpdateDraft(ctx, UpdateDraftParams{ID: id, Revision: cur.Revision, Content: content, TrackID: in.TrackID})
		revision, savedAt = int(row.Revision), row.UpdatedAt
		return err
	})
	return revision, savedAt, err
}

// check lets only writers save, and returns the content checked and normalized for storing.
func (s *Service) check(ctx context.Context, actor *auth.Actor, in *Input) ([]byte, error) {
	if err := s.canWrite(ctx, actor); err != nil {
		return nil, err
	}
	if len(in.Content) > MaxBytes {
		return nil, apperr.Invalid("content", "This draft is too big to save")
	}
	var c posts.Content
	if err := json.Unmarshal(in.Content, &c); err != nil {
		return nil, apperr.Invalid("content", "Bad draft content")
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	c.V = 1
	content, _ := json.Marshal(c)
	if in.TrackID != nil && *in.TrackID == "" {
		in.TrackID = nil
	}
	return content, nil
}

// dropForeignTrack forgets a deleted or someone else's track: the editor asks for one again.
func (s *Service) dropForeignTrack(ctx context.Context, tx pgx.Tx, userID string, in *Input) error {
	if in.TrackID == nil {
		return nil
	}
	ok, err := s.ownsTrack(ctx, tx, userID, *in.TrackID)
	if err == nil && !ok {
		in.TrackID = nil
	}
	return err
}

// canWrite: only people who finished onboarding write drafts.
func (s *Service) canWrite(ctx context.Context, actor *auth.Actor) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	_, err := s.users.Get(ctx, actor.UserID)
	if errors.Is(err, apperr.ErrNotFound) {
		return apperr.ErrForbidden
	}
	return err
}

func (s *Service) ownsTrack(ctx context.Context, tx pgx.Tx, userID, trackID string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM tracks WHERE id = $1 AND owner_id = $2)", trackID, userID).Scan(&ok)
	return ok, err
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

func ptrEq(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// Trash hides a draft; Restore brings it back (Undo). The cron cleanup removes trash after a day.
func (s *Service) Trash(ctx context.Context, actor *auth.Actor, id string) error {
	return s.one(actor, func(uid string) (int64, error) {
		return s.q.TrashDraft(ctx, TrashDraftParams{ID: id, AuthorID: uid})
	})
}

func (s *Service) Restore(ctx context.Context, actor *auth.Actor, id string) error {
	return s.one(actor, func(uid string) (int64, error) {
		return s.q.RestoreDraft(ctx, RestoreDraftParams{ID: id, AuthorID: uid})
	})
}

// Discard deletes a draft for good. Its row stays, emptied, so a late save gets 410.
func (s *Service) Discard(ctx context.Context, actor *auth.Actor, id string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	n, err := s.q.DiscardDraft(ctx, DiscardDraftParams{ID: id, AuthorID: actor.UserID})
	if err == nil && n == 0 {
		return apperr.ErrConflict // posted, unknown or someone else's: nothing to discard
	}
	return err
}

func (s *Service) one(actor *auth.Actor, f func(userID string) (int64, error)) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	n, err := f(actor.UserID)
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// Post publishes a draft and returns the new post's id. One transaction locks the author's row, checks
// posting access and the daily allowance, creates the post and marks the draft posted.
func (s *Service) Post(ctx context.Context, actor *auth.Actor, id string, revision int) (string, error) {
	if actor == nil {
		return "", apperr.ErrForbidden
	}
	var post posts.Post
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.posts.Reserve(ctx, tx, actor); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		d, err := q.LockDraft(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (d.AuthorID != actor.UserID || d.DeletedAt != nil)) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if d.Status != "editing" || int(d.Revision) != revision {
			return apperr.ErrConflict
		}
		if d.TrackID == nil {
			return apperr.Invalid("track", "Pick a track for this kuki")
		}
		content := posts.ParseContent(d.Content)
		if post, err = s.posts.Publish(ctx, tx, actor.UserID, *d.TrackID, content); err != nil {
			return err
		}
		return q.MarkPosted(ctx, MarkPostedParams{ID: id, PostID: &post.ID})
	})
	if err != nil {
		return "", err
	}
	return post.ID, nil
}

// Cleanup is the scheduled sweep of old trash, discarded and posted rows, and empty drafts.
func (s *Service) Cleanup(ctx context.Context) (int64, error) {
	return s.q.DeleteOld(ctx)
}
