// Package users holds profiles and onboarding (invites, probation and trust come later).
package users

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

var Colors = []string{"violet", "teal", "orange", "blue", "pink", "green"}

var handleRe = regexp.MustCompile(`^[a-zA-Z0-9_]{3,20}$`)

// Handles that would read as the site speaking.
var reserved = map[string]bool{"admin": true, "kukilog": true, "kukijar": true, "moderator": true, "support": true, "help": true, "media": true, "static": true} // media and static are app paths

type Service struct {
	pool *pgxpool.Pool
	q    *Queries
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, q: New(pool)} }

func (s *Service) Get(ctx context.Context, id string) (*User, error) {
	u, err := s.q.GetUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	return &u, err
}

type OnboardInput struct {
	Handle      string
	DisplayName string
	Color       string // empty picks one at random
}

func normalizeHandle(h string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
}

// CheckHandle returns nil when the handle is valid and free, else a ValidationError saying why.
func (s *Service) CheckHandle(ctx context.Context, handle string) error {
	h := normalizeHandle(handle)
	if !handleRe.MatchString(h) {
		return apperr.Invalid("handle", "Use 3–20 characters: lowercase letters, numbers or underscores")
	}
	_, err := s.q.GetUserByHandle(ctx, h)
	if reserved[h] || err == nil {
		return taken(h)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return nil
}

func taken(h string) error {
	return apperr.Invalid("handle", "@"+h+" is taken. Try @"+h+"_reads or @"+h+"_learns")
}

// SignIn returns the user id a GitHub, Google or Apple account signs in as, creating the link on first sign-in.
// email must be verified by the provider, or empty.
func (s *Service) SignIn(ctx context.Context, provider, subject, email string) (string, error) {
	p := SignInIdentityParams{Provider: provider, Subject: subject}
	if email != "" {
		p.Email = &email
	}
	id, err := s.q.SignInIdentity(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) { // a parallel first sign-in inserted the row; it's there now
		id, err = s.q.SignInIdentity(ctx, p)
	}
	return id, err
}

// Onboard creates the profile for a newly signed-in actor. Calling it again returns the existing profile.
func (s *Service) Onboard(ctx context.Context, actor *auth.Actor, in OnboardInput) (*User, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	if u, err := s.Get(ctx, actor.UserID); err == nil {
		return u, nil
	} else if !errors.Is(err, apperr.ErrNotFound) {
		return nil, err
	}

	handle := normalizeHandle(in.Handle)
	name := strings.TrimSpace(in.DisplayName)
	color := in.Color
	if color == "" {
		color = Colors[rand.IntN(len(Colors))]
	}
	switch {
	case name == "" || utf8.RuneCountInString(name) > 50:
		return nil, apperr.Invalid("display_name", "Enter a name up to 50 characters")
	case !slices.Contains(Colors, color):
		return nil, apperr.Invalid("color", "Pick one of the colors")
	}
	if err := s.CheckHandle(ctx, handle); err != nil {
		return nil, err
	}

	u, err := s.q.CreateUser(ctx, CreateUserParams{ID: actor.UserID, Handle: handle, DisplayName: name, Color: color})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_handle_key" {
		return nil, taken(handle) // lost a race with another signup
	}
	if err == nil {
		analytics.Capture(u.ID, "signed_up", analytics.Props{"provider": actor.Provider, "$set": map[string]any{"handle": u.Handle}})
	}
	return &u, err
}

func (s *Service) ByHandle(ctx context.Context, handle string) (*User, error) {
	u, err := s.q.GetUserByHandle(ctx, strings.TrimPrefix(handle, "@"))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	return &u, err
}

type ProfileInput struct {
	DisplayName string
	Bio         string
	Color       string
}

// UpdateProfile changes the actor's name, bio and color. Handles can't change yet.
func (s *Service) UpdateProfile(ctx context.Context, actor *auth.Actor, in ProfileInput) (*User, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	name := strings.Join(strings.Fields(in.DisplayName), " ")
	bio := strings.TrimSpace(in.Bio)
	switch {
	case name == "":
		return nil, apperr.Invalid("display_name", "Enter a name. It can be your real name or what people call you.")
	case utf8.RuneCountInString(name) > 50 || strings.IndexFunc(name, unicode.IsControl) >= 0:
		return nil, apperr.Invalid("display_name", "Use up to 50 characters, without special control characters.")
	case utf8.RuneCountInString(bio) > 160:
		return nil, apperr.Invalid("bio", "Keep your bio under 160 characters")
	case !slices.Contains(Colors, in.Color):
		return nil, apperr.Invalid("color", "Pick one of the colors")
	}
	u, err := s.q.UpdateProfile(ctx, UpdateProfileParams{ID: actor.UserID, DisplayName: name, Bio: bio, Color: in.Color})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	return &u, err
}

// Themes are the colour modes Appearance offers; system follows the device.
var Themes = []string{"light", "dark", "system"}

// SetTheme saves the actor's colour mode.
func (s *Service) SetTheme(ctx context.Context, actor *auth.Actor, theme string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if !slices.Contains(Themes, theme) {
		return apperr.Invalid("theme", "Pick Light, Dark or System")
	}
	return s.q.SetTheme(ctx, SetThemeParams{ID: actor.UserID, Theme: theme})
}

// SetAvatar points the actor's profile at a photo in the media bucket, or back to initials when path
// is nil. It returns the previous path so the caller can delete that file.
func (s *Service) SetAvatar(ctx context.Context, actor *auth.Actor, path *string) (previous *string, err error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	u, err := s.Get(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	err = s.q.SetAvatar(ctx, SetAvatarParams{ID: actor.UserID, AvatarPath: path})
	return u.AvatarPath, err
}

// TrustLevel buckets trust (1.0 by default, up to 2) into the three levels the house rules name.
func TrustLevel(t float32) (int, string) {
	switch {
	case t < 0.8:
		return 1, "Rebuilding"
	case t < 1.5:
		return 2, "Steady"
	}
	return 3, "Trusted"
}

// Probation is progress toward leaving probation, as the house rules describe it.
type Probation struct {
	People, Posts int  // members who valued your kukis (3 needed), and across how many kukis (2 needed)
	Folded        bool // a kuki of yours is folded
	DaysLeft      int  // until a week since your first kuki
	SlowPosts     int  // slow route: kukis posted so far (5 needed)
	SlowDaysLeft  int  // slow route: until 30 days since your first kuki
}

func (p Probation) PeopleOK() bool { return p.People >= 3 }
func (p Probation) PostsOK() bool  { return p.Posts >= 2 }
func (p Probation) WeekOK() bool   { return p.DaysLeft <= 0 }

// Passed: all four checks, or the slow route (5 kukis over 30 days, nothing folded).
func (p Probation) Passed() bool {
	if p.Folded {
		return false
	}
	return (p.PeopleOK() && p.PostsOK() && p.WeekOK()) || (p.SlowPosts >= 5 && p.SlowDaysLeft <= 0)
}

func (s *Service) Probation(ctx context.Context, userID string) (Probation, error) {
	return probation(ctx, s.q, userID)
}

func probation(ctx context.Context, q *Queries, userID string) (Probation, error) {
	r, err := q.ProbationProgress(ctx, userID)
	if err != nil {
		return Probation{}, err
	}
	daysUntil := func(d int) int {
		return max(int(math.Ceil(time.Until(r.FirstPost.Add(time.Duration(d)*24*time.Hour)).Hours()/24)), 0)
	}
	return Probation{People: int(r.People), Posts: int(r.Posts), Folded: r.Folded, DaysLeft: daysUntil(7),
		SlowPosts: int(r.AllPosts), SlowDaysLeft: daysUntil(30)}, nil
}

// MaybeEndProbation ends userID's probation if they pass, inside the caller's transaction (the one that added
// the reaction, save, kuki or unfold). Idempotent; it never puts anyone back on probation.
func (s *Service) MaybeEndProbation(ctx context.Context, tx pgx.Tx, userID string) (ended bool, err error) {
	q := s.q.WithTx(tx)
	on, err := q.LockProbation(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !on) { // readers and full members: nothing to do
		return false, nil
	} else if err != nil {
		return false, err
	}
	p, err := probation(ctx, q, userID)
	if err != nil || !p.Passed() {
		return false, err
	}
	n, err := q.EndProbation(ctx, userID)
	if err != nil || n != 1 {
		return false, err
	}
	route := "checks"
	if !(p.PeopleOK() && p.PostsOK() && p.WeekOK()) {
		route = "slow"
	}
	// shortcut: sent before the caller commits; a rollback after this point would leave a stray event.
	analytics.Capture(userID, "probation_ended", analytics.Props{"route": route, "people": p.People, "posts": p.Posts,
		"slow_posts": p.SlowPosts, "$set": map[string]any{"probation": false}})
	return true, notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.ProbationEnded, Recipient: userID})
}

// EndProbations is the daily sweep for the time-based checks: everyone still on probation, one transaction each.
func (s *Service) EndProbations(ctx context.Context) (ended int, err error) {
	ids, err := s.q.OnProbation(ctx)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			ok, err := s.MaybeEndProbation(ctx, tx, id)
			if ok {
				ended++
			}
			return err
		})
		if err != nil {
			return ended, err
		}
	}
	return ended, nil
}
