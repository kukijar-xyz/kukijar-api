// Package tracks holds learning journeys: each post belongs to exactly one of its author's tracks.
package tracks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	users *users.Service
}

func NewService(pool *pgxpool.Pool, u *users.Service) *Service {
	return &Service{pool: pool, q: New(pool), users: u}
}

type CreateInput struct {
	Title       string
	Slug        string // the link; empty makes one from the title
	Description string
	Topics      []string // up to 3 names
}

// Create starts a track for an actor who can post.
func (s *Service) Create(ctx context.Context, actor *auth.Actor, in CreateInput) (*Track, error) {
	if err := s.mustPost(ctx, actor); err != nil {
		return nil, err
	}
	title, desc, topics, err := clean(in.Title, in.Description, in.Topics)
	if err != nil {
		return nil, err
	}

	in.Title, in.Description, in.Topics = title, desc, topics
	var tr Track
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		tr, err = create(ctx, tx, actor.UserID, in)
		return err
	})
	if err == nil {
		analytics.Capture(actor.UserID, "track_created", analytics.Props{"track_id": tr.ID, "topics": topics})
	}
	return &tr, err
}

// CreateTx starts a track for ownerID inside the caller's transaction, such as a book club's.
func CreateTx(ctx context.Context, tx pgx.Tx, ownerID string, in CreateInput) (Track, error) {
	var err error
	if in.Title, in.Description, in.Topics, err = clean(in.Title, in.Description, in.Topics); err != nil {
		return Track{}, err
	}
	return create(ctx, tx, ownerID, in)
}

// create inserts a track whose fields clean has checked.
func create(ctx context.Context, tx pgx.Tx, owner string, in CreateInput) (Track, error) {
	q := New(tx)
	slug := in.Slug
	var err error
	if slug == "" {
		slug, err = uniqueSlug(ctx, q, owner, Slugify(in.Title))
	} else {
		err = checkSlug(ctx, q, owner, slug)
	}
	if err != nil {
		return Track{}, err
	}
	tr, err := q.CreateTrack(ctx, CreateTrackParams{ID: ulid.Make().String(), OwnerID: owner,
		Slug: slug, Title: in.Title, Description: in.Description})
	if err != nil {
		return Track{}, err
	}
	prompted, err := q.PromptFollowers(ctx, PromptFollowersParams{TrackID: tr.ID, OwnerID: owner})
	if err != nil {
		return Track{}, err
	}
	for _, f := range prompted {
		if err := notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.NewTrack, Recipient: f, Actor: owner, TrackID: tr.ID}); err != nil {
			return Track{}, err
		}
	}
	return tr, addTopics(ctx, q, tr.ID, in.Topics)
}

// clean trims a track's fields and checks them the same way for creating and editing.
func clean(title, desc string, in []string) (string, string, []string, error) {
	title = strings.Join(strings.Fields(title), " ")
	desc = strings.TrimSpace(desc)
	var topics []string
	for _, t := range in {
		if t = strings.Join(strings.Fields(t), " "); t != "" && !slices.Contains(topics, t) {
			topics = append(topics, t)
		}
	}
	switch {
	case title == "" || utf8.RuneCountInString(title) > 80:
		return "", "", nil, apperr.Invalid("title", "Give the track a name up to 80 characters")
	case utf8.RuneCountInString(desc) > 200:
		return "", "", nil, apperr.Invalid("description", "Keep the description to 200 characters")
	case len(topics) > 3:
		return "", "", nil, apperr.Invalid("topics", "Pick up to 3 topics")
	}
	for _, t := range topics {
		if utf8.RuneCountInString(t) > 40 || Slugify(t) == "" {
			return "", "", nil, apperr.Invalid("topics", "Topics are short names like “Inference Engineering”")
		}
	}
	return title, desc, topics, nil
}

func addTopics(ctx context.Context, q *Queries, trackID string, topics []string) error {
	for _, t := range topics {
		id, err := q.UpsertTopic(ctx, UpsertTopicParams{Slug: Slugify(t), Name: t})
		if err != nil {
			return err
		}
		if err := q.AddTrackTopic(ctx, AddTrackTopicParams{TrackID: trackID, TopicID: id}); err != nil {
			return err
		}
	}
	return nil
}

// Owned is one of the actor's own tracks, for the edit form. Someone else's reads as missing.
func (s *Service) Owned(ctx context.Context, actor *auth.Actor, id string) (*GetTrackRow, error) {
	t, err := s.q.GetTrack(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (actor == nil || t.OwnerID != actor.UserID)) {
		return nil, apperr.ErrNotFound
	}
	return &t, err
}

// Editable is Owned, but a track in a book club gives apperr.ErrForbidden: the club sets its name and roadmap.
func (s *Service) Editable(ctx context.Context, actor *auth.Actor, id string) (*GetTrackRow, error) {
	t, err := s.Owned(ctx, actor, id)
	if err == nil && t.Club {
		return nil, apperr.ErrForbidden
	}
	return t, err
}

// Update renames a track and replaces its description and topics. The link never changes, and
// followers aren't notified. Only its owner may edit it.
func (s *Service) Update(ctx context.Context, actor *auth.Actor, id string, in CreateInput) error {
	if _, err := s.Editable(ctx, actor, id); err != nil {
		return err
	}
	title, desc, topics, err := clean(in.Title, in.Description, in.Topics)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.UpdateTrack(ctx, UpdateTrackParams{ID: id, OwnerID: actor.UserID, Title: title, Description: desc})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.ErrNotFound // missing, or someone else's: don't reveal which
		}
		if err := q.ClearTrackTopics(ctx, id); err != nil {
			return err
		}
		return addTopics(ctx, q, id, topics)
	})
}

func (s *Service) mustPost(ctx context.Context, actor *auth.Actor) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	_, err := s.users.Get(ctx, actor.UserID)
	if errors.Is(err, apperr.ErrNotFound) {
		return apperr.ErrForbidden
	}
	return err
}

// ByOwner lists a person's tracks, active first.
func (s *Service) ByOwner(ctx context.Context, ownerID string) ([]ListTracksByOwnerRow, error) {
	return s.q.ListTracksByOwner(ctx, ownerID)
}

func (s *Service) BySlug(ctx context.Context, handle, slug string) (*GetTrackBySlugRow, error) {
	t, err := s.q.GetTrackBySlug(ctx, GetTrackBySlugParams{Handle: handle, Slug: slug})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	return &t, err
}

var (
	nonSlug   = regexp.MustCompile(`[^a-z0-9]+`)
	validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// CheckSlug says why ownerID can't start a track at this link, or returns nil.
func (s *Service) CheckSlug(ctx context.Context, ownerID, slug string) error {
	return checkSlug(ctx, s.q, ownerID, slug)
}

func checkSlug(ctx context.Context, q *Queries, owner, slug string) error {
	if len(slug) > 60 || !validSlug.MatchString(slug) {
		return apperr.Invalid("slug", "Use lowercase letters, numbers and single dashes.")
	}
	taken, err := q.SlugsLike(ctx, SlugsLikeParams{OwnerID: owner, Slug: slug})
	if err != nil {
		return err
	}
	if slices.Contains(taken, slug) {
		return apperr.Invalid("slug", "You already have a track at this link. Try another.")
	}
	return nil
}

// Slugify keeps ASCII letters and digits joined by hyphens, at most 60 characters.
func Slugify(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	return s
}

func uniqueSlug(ctx context.Context, q *Queries, owner, base string) (string, error) {
	if base == "" {
		base = "track" // shortcut: non-Latin titles get "track", "track-2"…; transliterate if that annoys people
	}
	taken, err := q.SlugsLike(ctx, SlugsLikeParams{OwnerID: owner, Slug: base})
	if err != nil {
		return "", err
	}
	slug := base
	for n := 2; slices.Contains(taken, slug); n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug, nil
}

var Statuses = []string{"active", "paused", "completed"}

// SetStatus marks a track active, paused or completed. Only its owner may change it.
func (s *Service) SetStatus(ctx context.Context, actor *auth.Actor, id, status string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if !slices.Contains(Statuses, status) {
		return apperr.Invalid("status", "Pick active, paused or completed")
	}
	n, err := s.q.SetStatus(ctx, SetStatusParams{ID: id, OwnerID: actor.UserID, Status: status})
	if err == nil && n == 0 {
		return apperr.ErrNotFound // missing, or someone else's: don't reveal which
	}
	return err
}

