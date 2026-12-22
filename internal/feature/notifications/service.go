// Package notifications holds in-app messages to one person about their own kukis, comments, tracks, invites and
// access. They are grouped while unseen and carry names, never numbers. Other features call Notify inside
// their own transaction, so an event and its notification commit or roll back together.
package notifications

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

const (
	Reaction       = "reaction"
	Follow         = "follow"
	NewTrack       = "new_track"
	InviteAccepted = "invite_accepted"
	Slop           = "slop"
	Folded         = "folded"
	ProbationEnded = "probation_ended"
	TrustLevel     = "trust_level"
	ClubRequest    = "club_request" // to the host; TrackID is the host's club track
	ClubApproved   = "club_approved"
	ClubRemoved    = "club_removed"
	ChapterOpen    = "chapter_open" // TrackID is the member's own club track
	Comment        = "comment"      // to the kuki's author; grouped by kuki
	Reply          = "reply"        // to the thread's author; grouped by thread
	Mention        = "mention"      // to a person named with @handle; never grouped
)

// Why a trust level moved. Empty when steady gains raised it.
const (
	TrustFold    = "fold"    // a kuki folded; PostID and Until say which and when it comes back
	TrustBreak   = "break"   // 60 days without a kuki
	TrustUnfold  = "unfold"  // a folded kuki unfolded; PostID says which
	TrustExpired = "expired" // a fold's 90 days passed
)

// Event is something that happened to Recipient. Actor is empty for system notices and always for Slop.
type Event struct {
	Kind      string
	Recipient string
	Actor     string
	PostID    string
	TrackID   string
	All       bool      // a follow of all the recipient's tracks
	Reason    string    // Slop only
	Level     int       // TrustLevel only: the new level, 1 to 3
	Up        bool      // TrustLevel only
	Why       string    // TrustLevel only: TrustFold, ...
	Until     time.Time // TrustFold only: when the fold's trust comes back at the latest
	Chapter   int       // ChapterOpen only: the chapter number
	CommentID string    // Comment, Reply and Mention: the new comment
	ThreadID  string    // Reply only: the level 1 comment
}

type Service struct {
	pool *pgxpool.Pool
	q    *Queries
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, q: New(pool)} }

// Notify applies the self check, the recipient's switches and grouping, inside the caller's transaction.
func Notify(ctx context.Context, tx pgx.Tx, e Event) error {
	if e.Actor != "" && e.Actor == e.Recipient {
		return nil
	}
	q := New(tx)
	p, err := q.Prefs(ctx, e.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	switch e.Kind {
	case Reaction:
		if !p.NotifyReactions {
			return nil
		}
	case Follow:
		if !p.NotifyFollows {
			return nil
		}
	case NewTrack:
		if !p.NotifyNewTracks {
			return nil
		}
	case ClubRequest, ClubApproved, ClubRemoved:
		if !p.NotifyBookClubs {
			return nil
		}
	case Comment, Reply, Mention:
		if !p.NotifyComments {
			return nil
		}
	case Folded: // once per kuki, even if it unfolds and folds again
		if done, err := q.Exists(ctx, ExistsParams{RecipientID: e.Recipient, Kind: Folded, PostID: &e.PostID}); err != nil || done {
			return err
		}
	case ChapterOpen: // once per chapter, so a second run of the daily job sends nothing
		if !p.NotifyBookClubs {
			return nil
		}
		if done, err := q.ChapterSent(ctx, ChapterSentParams{RecipientID: e.Recipient, TrackID: &e.TrackID, Chapter: int32(e.Chapter)}); err != nil || done {
			return err
		}
	}

	var group *string
	switch e.Kind {
	case Reaction:
		group = &e.PostID
	case ClubRequest: // "3 people asked to join"; the host's track stands for the club
		group = &e.TrackID
	case Comment:
		group = &e.PostID
	case Reply:
		group = &e.ThreadID
	case Follow:
		g := e.TrackID
		if e.All {
			g = "all"
		}
		group = &g
	}
	if group != nil {
		row, err := q.UnseenGroup(ctx, UnseenGroupParams{RecipientID: e.Recipient, Kind: e.Kind, GroupKey: group, SeenAt: p.NotificationsSeenAt})
		if err == nil {
			ids := append([]string{e.Actor}, slices.DeleteFunc(row.ActorIds, func(id string) bool { return id == e.Actor })...)
			more := row.HasMore || len(ids) > 2
			if e.Kind != ClubRequest { // a request keeps everyone who asked, for its count; a read has at most 50 members
				ids = ids[:min(len(ids), 3)]
			}
			return q.Regroup(ctx, RegroupParams{ID: row.ID, ActorIds: ids, HasMore: more, CommentID: optional(e.CommentID)})
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}

	in := InsertParams{ID: ulid.Make().String(), RecipientID: e.Recipient, Kind: e.Kind, GroupKey: group, ActorIds: []string{}, Data: []byte("{}")}
	if e.Actor != "" && e.Kind != Slop {
		in.ActorIds = []string{e.Actor}
	}
	if e.PostID != "" {
		in.PostID = &e.PostID
	}
	if e.TrackID != "" {
		in.TrackID = &e.TrackID
	}
	in.CommentID = optional(e.CommentID)
	if e.Kind == Slop {
		in.Data, _ = json.Marshal(map[string]string{"slop_reason": e.Reason})
	}
	if e.Kind == TrustLevel {
		d := trustData{Level: e.Level, Up: e.Up, Why: e.Why}
		if !e.Until.IsZero() {
			d.Until = &e.Until
		}
		in.Data, _ = json.Marshal(d)
	}
	if e.Kind == ChapterOpen {
		in.Data, _ = json.Marshal(chapterData{e.Chapter})
	}
	return q.Insert(ctx, in)
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Retract takes actor back out of recipient's notices of a kind for the given groups, deleting a notice
// nobody is left in. Used when a follow is undone (groups are track ids or "all").
func Retract(ctx context.Context, tx pgx.Tx, kind, recipient, actor string, groups []string) error {
	if len(groups) == 0 {
		return nil
	}
	q := New(tx)
	if err := q.RemoveActor(ctx, RemoveActorParams{RecipientID: recipient, Kind: kind, Actor: actor, Groups: groups}); err != nil {
		return err
	}
	return q.DeleteEmpty(ctx, DeleteEmptyParams{RecipientID: recipient, Kind: kind})
}

// RetractComment takes a comment that is being erased out of its notices, before its row goes (the
// foreign key would delete a whole grouped notice with it). Its mentions go; its writer leaves the group's
// notices unless another live comment of theirs is in it; a notice showing it shows the group's newest other
// comment, or goes when none is left. kind and group are Comment and the kuki id, or Reply and the thread id.
func RetractComment(ctx context.Context, tx pgx.Tx, commentID, writer, kind, group string) error {
	q := New(tx)
	if err := q.DeleteMentions(ctx, &commentID); err != nil {
		return err
	}
	if err := q.RemoveCommenter(ctx, RemoveCommenterParams{Writer: writer, Kind: kind, GroupKey: group, CommentID: commentID}); err != nil {
		return err
	}
	if err := q.Repoint(ctx, RepointParams{CommentID: commentID, Kind: kind, GroupKey: group}); err != nil {
		return err
	}
	return q.DeleteEmptyGroup(ctx, DeleteEmptyGroupParams{Kind: kind, GroupKey: group})
}

type Person struct {
	ID, Handle, Name, Color string
	Photo                   *string
	Tracks                  []string // their first track titles, for follow notices
}

// Item is one row on the Notifications page: structured, never a sentence.
type Item struct {
	ID           string
	Kind         string
	Actors       []Person // up to 2 to name; HasMore adds "and others"
	HasMore      bool
	PostID       string
	PostSlug     string
	PostHTML     string // first chunk, for the excerpt
	PostTitle    string
	CommentID    string // comment, reply and mention: the newest comment in it
	Excerpt      string // that comment as plain text
	Track        *Track
	Reason       string    // Slop
	Prompt       string    // new_track: "open", "added" or "dismissed"
	Level        int       // trust_level: the new level, 1 to 3
	Up           bool      // trust_level
	Why          string    // trust_level
	Until        time.Time // trust_level, TrustFold
	Club         *Club     // club notices: the read
	Count        int       // club_request: how many others asked, besides the first actor
	Chapter      int       // chapter_open
	ChapterTitle string    // chapter_open
	New          bool      // since the last visit
	When         time.Time
}

type Track struct{ ID, Title, Slug, Handle string }

type Club struct {
	Slug, Title string
	CoverPath   *string
	StartsOn    string // YYYY-MM-DD
	Full        bool   // now, not when the notice was made
}

type chapterData struct {
	Chapter int `json:"chapter"`
}

type trustData struct {
	Level int        `json:"level"`
	Up    bool       `json:"up"`
	Why   string     `json:"why,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

type Page struct {
	Items  []Item
	Next   string
	Prefs  Prefs
	SeenAt time.Time // the database's time before listing: pass it to MarkSeen
}

type Prefs struct{ Reactions, Follows, NewTracks, BookClubs, Comments bool }

// PrefsChange sets the switches that aren't nil.
type PrefsChange struct{ Reactions, Follows, NewTracks, BookClubs, Comments *bool }

const pageSize = 30

// List returns the actor's notifications, newest first. Call MarkSeen after showing them.
func (s *Service) List(ctx context.Context, actor *auth.Actor, cursor string) (*Page, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	p, err := s.q.Prefs(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	at, id := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), ""
	if cursor != "" {
		if at, id, err = decodeCursor(cursor); err != nil {
			return nil, apperr.ErrNotFound
		}
	} else {
		id = "~" // sorts after every ULID
	}
	rows, err := s.q.List(ctx, ListParams{RecipientID: actor.UserID, Limit: pageSize + 1, BeforeAt: at, BeforeID: id})
	if err != nil {
		return nil, err
	}
	out := &Page{Prefs: Prefs{p.NotifyReactions, p.NotifyFollows, p.NotifyNewTracks, p.NotifyBookClubs, p.NotifyComments}, SeenAt: p.Now}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		out.Next = encodeCursor(last.UpdatedAt, last.ID)
	}

	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ActorIds...)
	}
	people, err := s.people(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		it := Item{ID: r.ID, Kind: r.Kind, HasMore: r.HasMore || len(r.ActorIds) > 2, PostHTML: r.PostHtml, PostTitle: r.PostTitle,
			New: r.UpdatedAt.After(p.NotificationsSeenAt), When: r.UpdatedAt}
		for _, a := range r.ActorIds {
			if pp, ok := people[a]; ok && len(it.Actors) < 2 {
				it.Actors = append(it.Actors, pp)
			}
		}
		if r.PostID != nil {
			it.PostID, it.PostSlug = *r.PostID, r.PostSlug
		}
		if r.CommentID != nil {
			it.CommentID, it.Excerpt = *r.CommentID, markdown.Plain(r.CommentHtml)
		}
		if r.TrackID != "" {
			it.Track = &Track{ID: r.TrackID, Title: r.TrackTitle, Slug: r.TrackSlug, Handle: r.TrackHandle}
		}
		if r.ClubSlug != "" {
			it.Club = &Club{Slug: r.ClubSlug, Title: r.ClubTitle, CoverPath: r.ClubCoverPath, StartsOn: r.ClubStartsOn, Full: r.ClubFull}
		}
		if r.Kind == ClubRequest {
			it.Count = max(len(r.ActorIds)-1, 0)
		}
		if r.Kind == NewTrack {
			switch {
			case r.TrackFollowed:
				it.Prompt = "added"
			case r.PromptDismissedAt != nil:
				it.Prompt = "dismissed"
			default:
				it.Prompt = "open"
			}
		}
		if r.Kind == Slop {
			var d struct {
				SlopReason string `json:"slop_reason"`
			}
			json.Unmarshal(r.Data, &d)
			it.Reason = d.SlopReason
		}
		if r.Kind == ChapterOpen {
			var d chapterData
			json.Unmarshal(r.Data, &d)
			it.Chapter, it.ChapterTitle = d.Chapter, r.ChapterTitle
		}
		if r.Kind == TrustLevel {
			var d trustData
			json.Unmarshal(r.Data, &d)
			it.Level, it.Up, it.Why = d.Level, d.Up, d.Why
			if d.Until != nil {
				it.Until = *d.Until
			}
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (s *Service) people(ctx context.Context, ids []string) (map[string]Person, error) {
	out := map[string]Person{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.Actors(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = Person{ID: r.ID, Handle: r.Handle, Name: r.DisplayName, Color: r.Color, Photo: r.AvatarPath}
	}
	tracks, err := s.q.TracksOf(ctx, ids)
	for _, t := range tracks {
		if p := out[t.OwnerID]; len(p.Tracks) < 2 {
			p.Tracks = append(p.Tracks, t.Title)
			out[t.OwnerID] = p
		}
	}
	return out, err
}

// HasUnseen is the dot on the bell.
func (s *Service) HasUnseen(ctx context.Context, userID string) (bool, error) {
	return s.q.HasUnseen(ctx, userID)
}

// MarkSeen moves everything shown so far under "Earlier" and clears the dot.
func (s *Service) MarkSeen(ctx context.Context, actor *auth.Actor, at time.Time) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	return s.q.MarkSeen(ctx, MarkSeenParams{ID: actor.UserID, NotificationsSeenAt: at})
}

// UpdateSettings sets the switches given and returns all of them. Invites, access and moderation notices are always on.
func (s *Service) UpdateSettings(ctx context.Context, actor *auth.Actor, c PrefsChange) (Prefs, error) {
	if actor == nil {
		return Prefs{}, apperr.ErrForbidden
	}
	opt := func(b *bool) pgtype.Bool {
		if b == nil {
			return pgtype.Bool{}
		}
		return pgtype.Bool{Bool: *b, Valid: true}
	}
	p, err := s.q.SetPrefs(ctx, SetPrefsParams{ID: actor.UserID, Reactions: opt(c.Reactions), Follows: opt(c.Follows),
		NewTracks: opt(c.NewTracks), BookClubs: opt(c.BookClubs), Comments: opt(c.Comments)})
	return Prefs{p.NotifyReactions, p.NotifyFollows, p.NotifyNewTracks, p.NotifyBookClubs, p.NotifyComments}, err
}

// Prune deletes notifications older than the cutoff (the cron passes 90 days).
func (s *Service) Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	return s.q.Prune(ctx, time.Now().Add(-olderThan))
}

func encodeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeCursor(c string) (time.Time, string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", err
	}
	at, id, ok := strings.Cut(string(b), "|")
	if !ok {
		return time.Time{}, "", errors.New("bad cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	return t, id, err
}
