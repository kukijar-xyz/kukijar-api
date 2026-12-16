// Package trust moves each member's trust once a week: gains for steady, valued posting, penalties for folds.
// users.trust is the one value; every change is also kept as a trust_events row. See docs/rfc/0002-trust.md.
package trust

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
)

const (
	start            = 1.0
	floor            = 0.3
	ceiling          = 2.0
	probationCeiling = 1.2
	weeklyLimit      = 0.05
	halfFrom         = 1.5
	weekGain         = 0.02
	kukiGain         = 0.03
	savesGain        = 0.02
	foldPenalty      = -0.15
	breakDrift       = -0.02
	penaltyDays      = 90
	breakAfterDays   = 60
	helpsPer30Days   = 3 // kuki gains of one author a member can count for in 30 days
	kukiMembers      = 3 // counting members a kuki needs for the kuki gain
	savesMembers     = 2 // counting members who saved it, for the saves gain
	batch            = 200
)

type Service struct {
	pool *pgxpool.Pool
	q    *Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: New(pool)}
}

// weekStart is the Monday 00:00 UTC of t's week.
func weekStart(t time.Time) time.Time {
	t = t.UTC()
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
}

// lastFullWeek is the Monday of the week before t's.
func lastFullWeek(t time.Time) time.Time { return weekStart(t).AddDate(0, 0, -7) }

// round keeps trust and amounts at 3 decimals, so float32 storage doesn't drift across level lines.
func round(x float64) float64 { return math.Round(x*1000) / 1000 }

// RunWeek does the weekly update for every member not done for the last full week, and returns how many it did.
// The daily cron calls it; after the first run of a week it finds nobody.
func (s *Service) RunWeek(ctx context.Context) (int, error) {
	return s.runWeek(ctx, time.Now())
}

func (s *Service) runWeek(ctx context.Context, now time.Time) (int, error) {
	week := lastFullWeek(now)
	after, done := "00000000-0000-0000-0000-000000000000", 0
	var errs []error
	for {
		ids, err := s.q.DueMembers(ctx, DueMembersParams{Week: date(week), After: after, Lim: batch})
		if err != nil {
			return done, err
		}
		for _, id := range ids {
			err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return runMember(ctx, tx, id, week, now) })
			if err != nil {
				// one member's error rolls back only that member; the next daily run tries them again
				slog.Error("trust: member", "user", id, "err", err)
				errs = append(errs, err)
				continue
			}
			done++
		}
		if len(ids) < batch {
			return done, errors.Join(errs...)
		}
		after = ids[len(ids)-1]
	}
}

// runMember applies one week to one member, in the RFC's order: folds, refunds, gains, break.
// A member more than a week behind gets only this week: old weeks are not caught up.
func runMember(ctx context.Context, tx pgx.Tx, id string, week, now time.Time) error {
	q := New(tx)
	m, err := q.LockMember(ctx, id)
	if err != nil {
		return err
	}
	if m.TrustWeek.Valid && !m.TrustWeek.Time.Before(week) {
		return nil // another run finished this member first
	}
	weekEnd := week.AddDate(0, 0, 7)
	trust := float64(m.Trust)
	event := func(kind string, postID *string, amount float64, countedBy []string, endsAt *time.Time) error {
		if countedBy == nil {
			countedBy = []string{}
		}
		return q.InsertEvent(ctx, InsertEventParams{
			ID: ulid.Make().String(), UserID: id, Kind: kind, Week: date(week),
			PostID: postID, Amount: float32(amount), CountedBy: countedBy, EndsAt: endsAt,
		})
	}

	// 1. Folds. The floor stops part of a penalty; the event keeps the real loss, so only that comes back.
	folds, err := q.NewFolds(ctx, id)
	if err != nil {
		return err
	}
	endsAt := weekEnd.AddDate(0, 0, penaltyDays)
	notice := notifications.Event{Kind: notifications.TrustLevel, Recipient: id} // why the level moved, if it does
	for _, postID := range folds {
		notice.Why, notice.PostID, notice.Until = notifications.TrustFold, postID, endsAt
		loss := round(max(foldPenalty, floor-trust))
		trust = round(trust + loss)
		if err := event("fold", &postID, loss, nil, &endsAt); err != nil {
			return err
		}
	}

	// 2. Refunds, outside the gain limits. Then unfolded kukis can be charged again if they fold again.
	refunds, err := q.Refund(ctx, RefundParams{UserID: id, Now: now})
	if err != nil {
		return err
	}
	var back notifications.Event
	for _, r := range refunds {
		trust = round(min(ceiling, trust-float64(r.Amount)))
		switch {
		case r.Unfolded && back.PostID == "":
			back.Why, back.PostID = notifications.TrustUnfold, *r.PostID
		case back.Why == "":
			back.Why = notifications.TrustExpired // its kuki may be deleted, so no post
		}
	}
	if err := q.CloseUnfolded(ctx, CloseUnfoldedParams{UserID: id, Now: now}); err != nil {
		return err
	}

	// 3 and 4. Gains, then their limits.
	gains, err := candidates(ctx, q, id, m, week, weekEnd)
	if err != nil {
		return err
	}
	applied, after := applyGains(trust, m.Probation, gains)
	for _, g := range applied {
		if err := event(g.kind, g.postID, g.amount, g.countedBy, nil); err != nil {
			return err
		}
	}
	trust = after

	// 5. Break: after 60 days without a kuki, drift toward Steady. Never refunded.
	last, err := q.LastPostAt(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && weekEnd.Sub(last) > breakAfterDays*24*time.Hour && trust > start {
		drift := round(max(breakDrift, start-trust))
		trust = round(trust + drift)
		if err := event("break", nil, drift, nil, nil); err != nil {
			return err
		}
		if notice.Why == "" {
			notice.Why = notifications.TrustBreak
		}
	}

	if err := q.SetTrust(ctx, SetTrustParams{ID: id, Trust: float32(trust), Week: date(week)}); err != nil {
		return err
	}
	from, _ := users.TrustLevel(m.Trust)
	to, _ := users.TrustLevel(float32(trust))
	if from == to {
		return nil
	}
	notice.Level, notice.Up = to, to > from
	if notice.Up {
		notice.Why, notice.PostID, notice.Until = back.Why, back.PostID, time.Time{} // no refund: steady gains
	}
	return notifications.Notify(ctx, tx, notice)
}

type candidate struct {
	kind      string
	postID    *string
	amount    float64
	countedBy []string
}

// candidates are the gains the member earned this week, before limits, in the order they share the limit.
func candidates(ctx context.Context, q *Queries, id string, m LockMemberRow, week, weekEnd time.Time) ([]candidate, error) {
	var out []candidate
	wp, err := q.WeekPosts(ctx, WeekPostsParams{AuthorID: id, Since: week, Until: weekEnd})
	if err != nil {
		return nil, err
	}
	if wp.Posts > 0 && wp.Folded == 0 {
		out = append(out, candidate{kind: "week", amount: weekGain})
	}

	open, err := q.OpenKukis(ctx, id)
	if err != nil || len(open) == 0 {
		return out, err
	}
	ids := make([]string, len(open))
	for i, k := range open {
		ids[i] = k.ID
	}
	valued, err := q.Valued(ctx, ValuedParams{PostIds: ids, Author: id})
	if err != nil {
		return nil, err
	}
	recent, err := q.RecentHelps(ctx, RecentHelpsParams{UserID: id, Since: date(weekEnd.AddDate(0, 0, -30))})
	if err != nil {
		return nil, err
	}
	helps := map[string]int{}
	for _, r := range recent {
		helps[r.UserID] = int(r.Helps)
	}
	byPost := map[string][]ValuedRow{}
	for _, v := range valued {
		byPost[v.PostID] = append(byPost[v.PostID], v)
	}

	var kukis, saves []candidate
	for _, k := range open {
		var members []string
		saved := 0
		for _, v := range byPost[k.ID] {
			if helps[v.UserID] >= helpsPer30Days {
				continue // one member helps with at most 3 kukis of one author in 30 days
			}
			members = append(members, v.UserID)
			if v.Saved {
				saved++
			}
		}
		if !k.HasKuki && len(members) >= kukiMembers {
			kukis = append(kukis, candidate{kind: "kuki", postID: &k.ID, amount: kukiGain, countedBy: members})
			for _, u := range members {
				helps[u]++
			}
		}
		if !k.HasSaves && saved >= savesMembers {
			saves = append(saves, candidate{kind: "saves", postID: &k.ID, amount: savesGain})
		}
	}
	return append(append(out, kukis...), saves...), nil
}

// applyGains applies the RFC 2.4 limits in order: 0.05 a week, half from 1.5 (trust before the gain),
// then 1.2 on probation or 2.0. Every candidate comes back, some with 0, so none is earned twice.
func applyGains(trust float64, probation bool, gains []candidate) ([]candidate, float64) {
	left := weeklyLimit
	half := trust >= halfFrom
	top := ceiling
	if probation {
		top = probationCeiling
	}
	for i := range gains {
		a := min(gains[i].amount, left)
		left -= a
		if half {
			a /= 2
		}
		a = round(max(0, min(a, top-trust)))
		gains[i].amount = a
		trust = round(trust + a)
	}
	return gains, trust
}

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }
