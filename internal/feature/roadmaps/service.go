// Package roadmaps holds a track's optional plan: up to 30 ordered steps its owner checks off.
// Roadmaps make no notifications and no feed items.
package roadmaps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

const (
	MaxSteps = 30
	MaxTitle = 80   // runes
	MaxBody  = 2000 // visible characters, see markdown.VisibleLen
)

var (
	// ErrNotOwner reads as not found to callers that map errors to status codes: don't reveal which.
	ErrNotOwner = fmt.Errorf("not the track owner: %w", apperr.ErrNotFound)
)

type Service struct {
	pool *pgxpool.Pool
	q    *Queries
	md   *markdown.Renderer
}

// NewService takes the step renderer, markdown.NewStep().
func NewService(pool *pgxpool.Pool, md *markdown.Renderer) *Service {
	return &Service{pool: pool, q: New(pool), md: md}
}

type Roadmap struct {
	TrackID string
	Version int
	Steps   []Step
}

type Step struct {
	ID        string
	Position  int // 1-based
	Title     string
	BodyMD    string
	BodyHTML  string // set by Get only
	CheckedAt *time.Time
	Kukis     int
}

type StepInput struct {
	ID     string // "" for a new step
	Title  string
	BodyMD string
}

// Current is the first unchecked step, or nil when all are checked.
func Current(steps []Step) *Step {
	for i := range steps {
		if steps[i].CheckedAt == nil {
			return &steps[i]
		}
	}
	return nil
}

// DefaultStep is the step a kuki starts on: want when it is one of steps, otherwise the current step.
// A nil want asks for the current step; an empty one means no step.
func DefaultStep(steps []Step, want *string) string {
	if want != nil && (*want == "" || slices.ContainsFunc(steps, func(s Step) bool { return s.ID == *want })) {
		return *want
	}
	if cur := Current(steps); cur != nil {
		return cur.ID
	}
	return ""
}

// Faint says a step is checked but has no kuki, so it shows dim.
func Faint(s Step) bool { return s.CheckedAt != nil && s.Kukis == 0 }

// Get is a track's roadmap with rendered steps and their kuki counts, or apperr.ErrNotFound.
func (s *Service) Get(ctx context.Context, trackID string) (*Roadmap, error) {
	v, err := s.q.GetRoadmap(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	steps, err := s.Steps(ctx, trackID)
	if err != nil {
		return nil, err
	}
	for i := range steps {
		if steps[i].BodyHTML, err = s.md.Render(steps[i].BodyMD); err != nil {
			return nil, err
		}
	}
	return &Roadmap{TrackID: trackID, Version: int(v), Steps: steps}, nil
}

// Exists says whether a track has a roadmap.
func (s *Service) Exists(ctx context.Context, trackID string) (bool, error) {
	_, err := s.q.GetRoadmap(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Steps lists a track's steps in order, without rendering; empty when it has no roadmap.
func (s *Service) Steps(ctx context.Context, trackID string) ([]Step, error) {
	rows, err := s.q.ListSteps(ctx, trackID)
	if err != nil {
		return nil, err
	}
	steps := make([]Step, len(rows))
	for i, r := range rows {
		steps[i] = Step{ID: r.ID, Position: int(r.Position), Title: r.Title, BodyMD: r.BodyMd, CheckedAt: r.CheckedAt, Kukis: int(r.Kukis)}
	}
	return steps, nil
}

// Save replaces a roadmap's steps with in, in order; version 0 creates the roadmap. Steps keep their
// ID, check and kukis when they move. A version other than the stored one gives apperr.ErrConflict.
func (s *Service) Save(ctx context.Context, actor *auth.Actor, trackID string, version int, in []StepInput) (int, error) {
	steps, err := clean(in)
	if err != nil {
		return 0, err
	}
	var next int32
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := mayEdit(ctx, q, actor, trackID); err != nil {
			return err
		}
		if version == 0 {
			if n, err := q.CreateRoadmap(ctx, trackID); err != nil || n == 0 {
				return cmp.Or(err, apperr.ErrConflict) // made elsewhere meanwhile
			}
		} else if v, err := q.LockRoadmap(ctx, trackID); errors.Is(err, pgx.ErrNoRows) || (err == nil && int(v) != version) {
			return apperr.ErrConflict
		} else if err != nil {
			return err
		}

		have, err := q.ListSteps(ctx, trackID)
		if err != nil {
			return err
		}
		var keep, unknown []string
		for _, st := range steps {
			if slices.ContainsFunc(have, func(r ListStepsRow) bool { return r.ID == st.ID }) {
				keep = append(keep, st.ID)
			} else if st.ID != "" {
				unknown = append(unknown, st.ID)
			}
		}
		if n, err := q.ForeignSteps(ctx, ForeignStepsParams{Ids: unknown, TrackID: trackID}); err != nil || n > 0 {
			return cmp.Or(err, apperr.Invalid("steps", "A step belongs to another track"))
		}
		if err := q.DeleteStepsNotIn(ctx, DeleteStepsNotInParams{TrackID: trackID, Ids: keep}); err != nil {
			return err
		}
		for i, st := range steps {
			if !slices.Contains(keep, st.ID) {
				st.ID = ulid.Make().String() // new, or an ID we don't know: never trust the client's
			}
			if err := q.UpsertStep(ctx, UpsertStepParams{ID: st.ID, TrackID: trackID, Position: int32(i + 1), Title: st.Title, BodyMd: st.BodyMD}); err != nil {
				return err
			}
		}
		next, err = q.BumpVersion(ctx, trackID)
		return err
	})
	return int(next), err
}

// clean trims the steps, drops empty ones and checks the limits. Field keys name the input row,
// as in "steps[3].title", and every problem is reported, not only the first.
func clean(in []StepInput) ([]StepInput, error) {
	var out []StepInput
	var errs []error
	for i, st := range in {
		st.ID = strings.TrimSpace(st.ID)
		st.Title = strings.Join(strings.Fields(st.Title), " ")
		st.BodyMD = strings.TrimSpace(st.BodyMD)
		key := fmt.Sprintf("steps[%d].", i)
		switch {
		case st.Title == "" && st.BodyMD == "":
			continue
		case st.Title == "":
			errs = append(errs, apperr.Invalid(key+"title", "Give this step a title"))
		case utf8.RuneCountInString(st.Title) > MaxTitle:
			errs = append(errs, apperr.Invalid(key+"title", fmt.Sprintf("Keep the title to %d characters", MaxTitle)))
		}
		if markdown.VisibleLen(st.BodyMD) > MaxBody {
			errs = append(errs, apperr.Invalid(key+"body", fmt.Sprintf("Keep the text to %d characters", MaxBody)))
		}
		out = append(out, st)
	}
	switch {
	case len(out) == 0:
		errs = append(errs, apperr.Invalid("steps", "Add at least one step"))
	case len(out) > MaxSteps:
		errs = append(errs, apperr.Invalid("steps", fmt.Sprintf("A roadmap has up to %d steps", MaxSteps)))
	}
	ids := map[string]bool{}
	for _, st := range out {
		if st.ID != "" && ids[st.ID] {
			errs = append(errs, apperr.Invalid("steps", "A step is in the list twice"))
		}
		ids[st.ID] = true
	}
	return out, errors.Join(errs...)
}

// SetChecked checks or unchecks one step. It doesn't bump the version: the editor never sends checks.
func (s *Service) SetChecked(ctx context.Context, actor *auth.Actor, trackID, stepID string, on bool) error {
	if err := mayEdit(ctx, s.q, actor, trackID); err != nil {
		return err
	}
	var at *time.Time
	if on {
		now := time.Now()
		at = &now
	}
	n, err := s.q.SetChecked(ctx, SetCheckedParams{TrackID: trackID, ID: stepID, CheckedAt: at})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// Delete removes the roadmap and its steps. Kukis stay, without a step.
func (s *Service) Delete(ctx context.Context, actor *auth.Actor, trackID string) error {
	if err := mayEdit(ctx, s.q, actor, trackID); err != nil {
		return err
	}
	n, err := s.q.DeleteRoadmap(ctx, trackID)
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// mayEdit gives ErrNotOwner unless actor owns the track, and apperr.ErrForbidden when a book club owns
// its roadmap. Probation doesn't matter.
func mayEdit(ctx context.Context, q *Queries, actor *auth.Actor, trackID string) error {
	if actor == nil {
		return ErrNotOwner
	}
	t, err := q.TrackOwner(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.OwnerID != actor.UserID) {
		return ErrNotOwner
	}
	if err != nil {
		return err
	}
	if club, err := q.HasChapterSteps(ctx, trackID); err != nil || club {
		return cmp.Or(err, apperr.ErrForbidden)
	}
	return nil
}
