package clubs

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

// ChapterEdit is one row of the host's chapter list: ID is empty for a new chapter.
type ChapterEdit struct {
	ID    string
	Title string
}

// EditChapters saves the host's chapter list, in its new order, to the club and to every member's
// roadmap. Open chapters can be renamed, but they stay where they are: they can have kukis. A chapter
// left out of the list is deleted.
func (s *Service) EditChapters(ctx context.Context, actor *auth.Actor, slug string, edits []ChapterEdit) error {
	return s.asHost(ctx, actor, slug, func(q *Queries, tx pgx.Tx, c Club, _ string) error {
		old, err := q.Chapters(ctx, c.ID)
		if err != nil {
			return err
		}
		var list []ChapterEdit
		for _, e := range edits {
			if e.Title = strings.Join(strings.Fields(e.Title), " "); e.Title != "" {
				list = append(list, e)
			}
		}
		switch {
		case len(list) == 0:
			return apperr.Invalid("chapters", "Add at least one chapter")
		case len(list) > MaxChapters:
			return apperr.Invalid("chapters", fmt.Sprintf("A read has up to %d chapters", MaxChapters))
		}
		known := map[string]bool{}
		for _, ch := range old {
			known[ch.ID] = true
		}
		var seen []string
		for i, e := range list {
			if utf8.RuneCountInString(e.Title) > MaxChapter {
				return apperr.Invalid(fmt.Sprintf("chapters[%d]", i), fmt.Sprintf("Keep the chapter title to %d characters", MaxChapter))
			}
			if e.ID != "" && (!known[e.ID] || slices.Contains(seen, e.ID)) {
				return apperr.Invalid("chapters", "Reload the page and try again")
			}
			seen = append(seen, e.ID)
		}
		for i, ch := range old {
			if c.IsOpen(int(ch.Position), Today()) && (i >= len(list) || list[i].ID != ch.ID) {
				return apperr.Invalid("chapters", "Open chapters can't move or go")
			}
		}

		var gone []string
		for _, ch := range old {
			if !slices.Contains(seen, ch.ID) {
				gone = append(gone, ch.ID)
			}
		}
		if err := q.DeleteChapterSteps(ctx, gone); err != nil {
			return err
		}
		if err := q.DeleteChapters(ctx, gone); err != nil {
			return err
		}
		members, err := q.MemberTracks(ctx, c.ID)
		if err != nil {
			return err
		}
		for i, e := range list {
			pos := int32(i + 1)
			if e.ID != "" {
				if err := q.UpdateChapter(ctx, UpdateChapterParams{ID: e.ID, Position: pos, Title: e.Title}); err != nil {
					return err
				}
				continue
			}
			id := ulid.Make().String()
			if err := q.InsertChapter(ctx, InsertChapterParams{ID: id, ClubID: c.ID, Position: pos, Title: e.Title}); err != nil {
				return err
			}
			for _, track := range members {
				if err := q.InsertChapterStep(ctx, InsertChapterStepParams{ID: ulid.Make().String(), TrackID: track,
					Position: pos, Title: e.Title, ChapterID: &id}); err != nil {
					return err
				}
			}
		}
		if err := q.SyncSteps(ctx, c.ID); err != nil {
			return err
		}
		return q.BumpRoadmaps(ctx, c.ID)
	})
}

// OpenToday tells each member of a read that a chapter opens today, for the daily job. A second run on
// the same day sends nothing new. It returns how many members it checked.
func (s *Service) OpenToday(ctx context.Context) (int, error) { return s.openOn(ctx, Today()) }

func (s *Service) openOn(ctx context.Context, day time.Time) (n int, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := s.q.WithTx(tx).OpeningOn(ctx, day)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.ChapterOpen,
				Recipient: r.UserID, TrackID: r.TrackID, Chapter: int(r.Position)}); err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}
