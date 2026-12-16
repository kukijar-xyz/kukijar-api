// Package clubs holds book clubs. A book club is a shared read of one book: a full member hosts it and
// gives the chapters and a pace. Each member gets a track whose roadmap is the chapters, and posts kukis
// to the chapters that are open. The club owns those roadmaps; their owners can't edit them.
package clubs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	MaxChapters  = 40
	MaxTitle     = 200 // book title and authors, runes
	MaxChapter   = 80  // chapter title, runes
	MaxQuestion  = 200
	CapSteady    = 30
	CapTrusted   = 50
	trustSteady  = 2 // users.TrustLevel
	trustTrusted = 3
)

// Why someone can't host; each is an apperr.ErrForbidden.
var (
	ErrHostProbation = fmt.Errorf("%w: only full members can host", apperr.ErrForbidden)
	ErrHostTrust     = fmt.Errorf("%w: trust is below Steady", apperr.ErrForbidden)
	ErrHostBusy      = fmt.Errorf("%w: already hosts a read", apperr.ErrForbidden)
)

type Service struct {
	pool   *pgxpool.Pool
	q      *Queries
	covers Covers
	lib    library
}

// Covers stores a book cover picture and returns its path; media.Service does it.
type Covers interface {
	Cover(ctx context.Context, actor *auth.Actor, r io.Reader) (string, error)
}

func NewService(pool *pgxpool.Pool, covers Covers) *Service {
	return &Service{pool: pool, q: New(pool), covers: covers, lib: openLibrary}
}

type StartInput struct {
	Title     string
	Authors   string
	ISBN      string
	Cover     io.Reader // an uploaded picture; nil takes Open Library's cover for the ISBN
	Question  string
	Chapters  []string // titles in order; blank rows are dropped
	StartsOn  time.Time
	PaceDays  int
	Topics    []string // go on the host's track, like any track's
	TrackName string   // the host's own track
}

// Start opens a read hosted by actor, who becomes its first member.
func (s *Service) Start(ctx context.Context, actor *auth.Actor, in StartInput) (*Club, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	in, err := cleanStart(in, Today())
	if err != nil {
		return nil, err
	}
	var c Club
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		capacity, _, err := hostable(ctx, q, actor.UserID)
		if err != nil {
			return err
		}
		slug, err := uniqueSlug(ctx, q, tracks.Slugify(in.Title))
		if err != nil {
			return err
		}
		cover, err := s.storeCover(ctx, actor, in)
		if err != nil {
			return err
		}
		c, err = q.InsertClub(ctx, InsertClubParams{ID: ulid.Make().String(), Slug: slug, HostID: &actor.UserID,
			Title: in.Title, Authors: in.Authors, Isbn: in.isbn(), CoverPath: cover, Question: in.Question, StartsOn: in.StartsOn,
			PaceDays: int32(in.PaceDays), Cap: int32(capacity)})
		if err != nil {
			return err
		}
		for i, t := range in.Chapters {
			if err := q.InsertChapter(ctx, InsertChapterParams{ID: ulid.Make().String(), ClubID: c.ID, Position: int32(i + 1), Title: t}); err != nil {
				return err
			}
		}
		return addMember(ctx, tx, c, actor.UserID, in.TrackName, in.Topics)
	})
	if err != nil {
		return nil, err
	}
	analytics.Capture(actor.UserID, "read_started", analytics.Props{"club_id": c.ID, "chapters": len(in.Chapters),
		"pace_days": in.PaceDays, "cap": c.Cap, "has_cover": c.CoverPath != nil})
	return &c, nil
}

// storeCover keeps the uploaded cover, else Open Library's. A missing or bad Open Library cover is
// no error: the page draws one from the title.
// shortcut: a stored cover stays in the bucket if the transaction then fails; prune covers no club uses if that matters.
func (s *Service) storeCover(ctx context.Context, actor *auth.Actor, in StartInput) (*string, error) {
	if in.Cover != nil {
		path, err := s.covers.Cover(ctx, actor, in.Cover)
		return &path, err
	}
	if in.ISBN == "" {
		return nil, nil
	}
	lctx, cancel := context.WithTimeout(ctx, libraryTimeout)
	defer cancel()
	body, err := s.lib.cover(lctx, in.ISBN)
	if err != nil {
		if !errors.Is(err, apperr.ErrNotFound) {
			slog.Warn("open library cover", "err", err, "isbn", in.ISBN)
		}
		return nil, nil
	}
	defer body.Close()
	path, err := s.covers.Cover(lctx, actor, body)
	if err != nil {
		slog.Warn("open library cover", "err", err, "isbn", in.ISBN)
		return nil, nil
	}
	return &path, nil
}

func (in StartInput) isbn() *string {
	if in.ISBN == "" {
		return nil
	}
	return &in.ISBN
}

// MayHost says whether actor can start a read now, with the member cap they would get. When they
// already host a read that is on, busy is that read and its end day, and err is ErrHostBusy.
func (s *Service) MayHost(ctx context.Context, actor *auth.Actor) (capacity int, busy *Busy, err error) {
	if actor == nil {
		return 0, nil, apperr.ErrForbidden
	}
	return hostable(ctx, s.q, actor.UserID)
}

// Busy is the read a host has on, which stops them starting another.
type Busy struct {
	Title  string
	EndsOn time.Time
}

// hostable holds the rules for who may host; Start calls it in its transaction, where LockHost locks the row.
func hostable(ctx context.Context, q *Queries, userID string) (int, *Busy, error) {
	host, err := q.LockHost(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, apperr.ErrForbidden
	} else if err != nil {
		return 0, nil, err
	}
	level, _ := users.TrustLevel(host.Trust)
	switch {
	case host.Probation:
		return 0, nil, ErrHostProbation
	case level < trustSteady:
		return 0, nil, ErrHostTrust
	}
	open, err := q.OpenClubsOfHost(ctx, &userID)
	if err != nil {
		return 0, nil, err
	}
	for _, r := range open {
		if !r.Club.Ended(int(r.Chapters), Today()) {
			return 0, &Busy{Title: r.Club.Title, EndsOn: r.Club.EndsOn(int(r.Chapters))}, ErrHostBusy
		}
	}
	if level >= trustTrusted {
		return CapTrusted, nil, nil
	}
	return CapSteady, nil, nil
}

// cleanStart trims the fields and reports every problem at once, keyed by form field.
func cleanStart(in StartInput, today time.Time) (StartInput, error) {
	one := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	in.Title, in.Authors, in.Question = one(in.Title), one(in.Authors), one(in.Question)
	var chapters []string
	for _, t := range in.Chapters {
		if t = one(t); t != "" {
			chapters = append(chapters, t)
		}
	}
	in.Chapters = chapters

	var errs []error
	bad := func(field, msg string) { errs = append(errs, apperr.Invalid(field, msg)) }
	if in.ISBN = strings.TrimSpace(in.ISBN); in.ISBN != "" {
		var err error
		if in.ISBN, err = NormISBN(in.ISBN); err != nil {
			errs = append(errs, err)
		}
	}
	if in.Title == "" || utf8.RuneCountInString(in.Title) > MaxTitle {
		bad("title", fmt.Sprintf("Give the book title, up to %d characters", MaxTitle))
	}
	if utf8.RuneCountInString(in.Authors) > MaxTitle {
		bad("authors", fmt.Sprintf("Keep the authors to %d characters", MaxTitle))
	}
	if in.Question == "" || utf8.RuneCountInString(in.Question) > MaxQuestion {
		bad("question", fmt.Sprintf("Ask one question, up to %d characters", MaxQuestion))
	}
	switch {
	case len(chapters) == 0:
		bad("chapters", "Add at least one chapter")
	case len(chapters) > MaxChapters:
		bad("chapters", fmt.Sprintf("A read has up to %d chapters", MaxChapters))
	}
	for i, t := range chapters {
		if utf8.RuneCountInString(t) > MaxChapter {
			bad(fmt.Sprintf("chapters[%d]", i), fmt.Sprintf("Keep the chapter title to %d characters", MaxChapter))
		}
	}
	if in.PaceDays != 7 && in.PaceDays != 14 {
		bad("pace", "Pick a chapter every week or every 2 weeks")
	}
	if y, m, d := in.StartsOn.Date(); in.StartsOn.IsZero() || time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Before(today) {
		bad("starts_on", "Pick today or a later day")
	} else {
		in.StartsOn = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return in, errors.Join(errs...)
}

// uniqueSlug adds -2, -3… to base until no club has it.
func uniqueSlug(ctx context.Context, q *Queries, base string) (string, error) {
	if base == "" {
		base = "read"
	}
	taken, err := q.ClubSlugsLike(ctx, base)
	if err != nil {
		return "", err
	}
	slug := base
	// "new" is a route under /reads, not a club.
	for n := 2; slices.Contains(taken, slug) || slug == "new"; n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug, nil
}

// addMember gives userID a track with c's chapters as its roadmap, inside the caller's transaction.
// The host joins this way at the start; approved members join this way later.
func addMember(ctx context.Context, tx pgx.Tx, c Club, userID, trackName string, topics []string) error {
	tr, err := tracks.CreateTx(ctx, tx, userID, tracks.CreateInput{Title: trackName, Topics: topics})
	if ve := (*apperr.ValidationError)(nil); errors.As(err, &ve) && ve.Field == "title" {
		return apperr.Invalid("track_name", ve.Msg)
	} else if err != nil {
		return err
	}
	q := New(tx)
	chapters, err := q.Chapters(ctx, c.ID)
	if err != nil {
		return err
	}
	if err := q.CreateRoadmap(ctx, tr.ID); err != nil {
		return err
	}
	for _, ch := range chapters {
		if err := q.InsertChapterStep(ctx, InsertChapterStepParams{ID: ulid.Make().String(), TrackID: tr.ID,
			Position: ch.Position, Title: ch.Title, ChapterID: &ch.ID}); err != nil {
			return err
		}
	}
	return q.InsertMember(ctx, InsertMemberParams{ClubID: c.ID, UserID: userID, TrackID: tr.ID})
}

// ClubTrack says trackID is a member's track in a read. An error counts as no: callers use it only for analytics.
func ClubTrack(ctx context.Context, db DBTX, trackID string) bool {
	_, err := New(db).ClubOfTrack(ctx, trackID)
	return err == nil
}

// MayPost checks a kuki's chapter inside the poster's transaction. A kuki on a club track needs a step,
// and that chapter must be open. Any other track passes. The caller has checked the step is on the track.
func MayPost(ctx context.Context, tx pgx.Tx, trackID, stepID string) error {
	q := New(tx)
	c, err := q.ClubOfTrack(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if stepID == "" {
		return apperr.Invalid("step", "Pick a chapter")
	}
	n, err := q.StepChapter(ctx, stepID)
	switch {
	case err != nil:
		return err
	case n == 0:
		return apperr.Invalid("step", "Pick a chapter")
	case !c.IsOpen(int(n), Today()):
		return apperr.Invalid("step", "This chapter opens on "+c.OpensOn(int(n)).Format("Jan 2"))
	}
	return nil
}
