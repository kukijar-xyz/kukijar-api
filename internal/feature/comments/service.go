// Package comments holds comments and one level of replies on a kuki. Rules for who writes, edits,
// deletes and removes live here; a comment's content is one kuki chunk with fewer kinds of blocks.
package comments

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	pageSize  = 20
	lastShown = 2 // replies sent with each comment
)

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	posts *posts.Service
}

func NewService(pool *pgxpool.Pool, p *posts.Service) *Service {
	return &Service{pool: pool, q: New(pool), posts: p}
}

type Person struct {
	ID, Handle, Name, Color string
	AvatarPath              *string
}

// Comment is a comment or reply as the viewer sees it. A placeholder (State deleted or removed) has
// no author, HTML or actions; it stays while it has replies.
type Comment struct {
	ID         string
	ParentID   *string
	State      string
	Author     *Person
	KukiAuthor bool // the author also wrote the kuki
	HTML       string
	Content    *posts.ChunkContent // only when the viewer can edit
	ImageURLs  map[string]string   // with Content
	Mentions   []string            // handles of real members named in the text
	Edited     bool
	CreatedAt  time.Time
	Reactions  reactions.Summary
	Actions    []string // edit, delete, remove
	Replies    []Comment
	Earlier    bool // older replies exist than those in Replies
}

type Page struct {
	Items []Comment
	Next  string // the cursor for the next page; "" on the last
}

// Create writes a comment, or a reply when parentID is set. A reply's parent is always a comment.
func (s *Service) Create(ctx context.Context, actor *auth.Actor, postID string, parentID *string, c posts.ChunkContent) (Comment, error) {
	if actor == nil {
		return Comment{}, apperr.ErrForbidden
	}
	md, html, images, err := s.render(ctx, actor.UserID, c)
	if err != nil {
		return Comment{}, err
	}
	id := ulid.Make().String()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		kukiAuthor, err := q.PostAuthor(ctx, postID)
		if err != nil {
			return notFound(err)
		}
		var threadAuthor *string
		if parentID != nil {
			p, err := q.CommentForWrite(ctx, *parentID) // locks it, so a delete can't erase it under the reply
			if err != nil {
				return notFound(err)
			}
			if p.PostID != postID {
				return apperr.Invalid("parent_id", "That comment is on another kuki")
			}
			if p.ParentID != nil {
				return apperr.Invalid("parent_id", "You can reply to a comment, not to a reply")
			}
			threadAuthor = p.AuthorID
		}
		js, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if err := q.InsertComment(ctx, InsertCommentParams{ID: id, PostID: postID, ParentID: parentID, AuthorID: &actor.UserID,
			Content: js, BodyMd: md, BodyHtml: html}); err != nil {
			return err
		}
		if err := link(ctx, q, id, actor.UserID, images); err != nil {
			return err
		}
		return notify(ctx, tx, q, id, postID, kukiAuthor, parentID, threadAuthor, html, actor.UserID)
	})
	if err != nil {
		return Comment{}, err
	}
	return s.one(ctx, actor, id)
}

// Edit replaces the author's own comment. It shows as edited, with no time.
func (s *Service) Edit(ctx context.Context, actor *auth.Actor, id string, c posts.ChunkContent) (Comment, error) {
	if actor == nil {
		return Comment{}, apperr.ErrForbidden
	}
	md, html, images, err := s.render(ctx, actor.UserID, c)
	if err != nil {
		return Comment{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		w, err := q.CommentForWrite(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if w.State != "live" {
			return apperr.Invalid("content", "This comment was deleted")
		}
		if *w.AuthorID != actor.UserID {
			return apperr.ErrForbidden
		}
		js, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if err := q.UpdateComment(ctx, UpdateCommentParams{ID: id, Content: js, BodyMd: md, BodyHtml: html}); err != nil {
			return err
		}
		if err := q.UnlinkImages(ctx, UnlinkImagesParams{CommentID: &id, Keep: images}); err != nil {
			return err
		}
		return link(ctx, q, id, actor.UserID, images)
	})
	if err != nil {
		return Comment{}, err
	}
	return s.one(ctx, actor, id)
}

// Delete erases a comment: the author deletes, the kuki's author removes. Nobody else may.
func (s *Service) Delete(ctx context.Context, actor *auth.Actor, id string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		w, err := q.CommentForWrite(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if w.State != "live" {
			return apperr.ErrNotFound
		}
		state := "deleted"
		switch {
		case *w.AuthorID == actor.UserID:
		case w.PostAuthorID == actor.UserID:
			state = "removed"
		default:
			return apperr.ErrForbidden
		}
		return erase(ctx, tx, q, id, w.PostID, w.ParentID, *w.AuthorID, state)
	})
}

// DeleteAllBy deletes every comment of a person, with the same rules as Delete, in the caller's transaction.
// Account delete must call this before deleting the user; the comments CHECK fails otherwise.
func (s *Service) DeleteAllBy(ctx context.Context, tx pgx.Tx, userID string) error {
	q := s.q.WithTx(tx)
	rows, err := q.CommentsBy(ctx, &userID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := erase(ctx, tx, q, r.ID, r.PostID, r.ParentID, userID, "deleted"); err != nil {
			return err
		}
	}
	return nil
}

// erase keeps a comment with replies as an empty placeholder and deletes anything else for real,
// taking an empty placeholder above it along. No copy of the content is kept, nor a notice of it.
func erase(ctx context.Context, tx pgx.Tx, q *Queries, id, postID string, parentID *string, writer, state string) error {
	if err := retract(ctx, tx, id, postID, parentID, writer); err != nil { // before the row goes: see RetractComment
		return err
	}
	if parentID == nil {
		has, err := q.HasReplies(ctx, &id)
		if err != nil {
			return err
		}
		if has {
			if err := q.MakePlaceholder(ctx, MakePlaceholderParams{ID: id, State: state}); err != nil {
				return err
			}
			if err := q.DeleteReactionsOf(ctx, id); err != nil {
				return err
			}
			return q.UnlinkImages(ctx, UnlinkImagesParams{CommentID: &id, Keep: []string{}})
		}
	}
	if err := q.DeleteComment(ctx, id); err != nil { // its picture is unlinked by the foreign key
		return err
	}
	if parentID == nil {
		return nil
	}
	return q.DeletePlaceholderIfEmpty(ctx, *parentID)
}

// List is one page of comments on a kuki, oldest first, each with its last replies.
func (s *Service) List(ctx context.Context, viewer *auth.Actor, postID, cursor string) (Page, error) {
	if _, err := s.q.PostAuthor(ctx, postID); err != nil {
		return Page{}, notFound(err)
	}
	ids, err := s.q.TopComments(ctx, TopCommentsParams{PostID: postID, Cursor: cursor})
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: []Comment{}}
	if len(ids) > pageSize {
		ids = ids[:pageSize]
		page.Next = ids[pageSize-1]
	}
	replies, err := s.q.LastReplies(ctx, ids)
	if err != nil {
		return Page{}, err
	}
	shown := map[string][]string{}
	all := slices.Clone(ids)
	for _, r := range replies { // oldest first, up to lastShown+1 for each thread
		shown[r.ParentID] = append(shown[r.ParentID], r.ID)
		all = append(all, r.ID)
	}
	cs, err := s.load(ctx, viewer, all)
	if err != nil {
		return Page{}, err
	}
	for _, id := range ids {
		rs := shown[id]
		earlier := len(rs) > lastShown
		if earlier {
			rs = rs[1:]
		}
		if c, ok := thread(cs, id, rs, earlier); ok {
			page.Items = append(page.Items, c)
		}
	}
	return page, nil
}

// Replies are a thread's replies older than before (the oldest the viewer has), oldest first.
func (s *Service) Replies(ctx context.Context, viewer *auth.Actor, threadID, before string) (Page, error) {
	if err := s.isThread(ctx, threadID); err != nil {
		return Page{}, err
	}
	ids, err := s.q.RepliesBefore(ctx, RepliesBeforeParams{ParentID: &threadID, Before: before})
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: []Comment{}}
	if len(ids) > pageSize {
		ids = ids[:pageSize]
		page.Next = ids[pageSize-1]
	}
	slices.Reverse(ids)
	cs, err := s.load(ctx, viewer, ids)
	if err != nil {
		return Page{}, err
	}
	for _, id := range ids {
		if c, ok := cs[id]; ok {
			page.Items = append(page.Items, c)
		}
	}
	return page, nil
}

// Linked is the thread of a comment someone linked to. A linked reply is always shown: the thread's
// replies start at it. nil when the comment is gone or on another kuki.
func (s *Service) Linked(ctx context.Context, viewer *auth.Actor, postID, commentID string) (*Comment, error) {
	rows, err := s.q.CommentsByIDs(ctx, []string{commentID})
	if err != nil || len(rows) == 0 || rows[0].PostID != postID {
		return nil, err
	}
	threadID := commentID
	var replies []string
	var earlier bool
	if p := rows[0].ParentID; p != nil {
		threadID = *p
		if replies, err = s.q.RepliesFrom(ctx, RepliesFromParams{ParentID: p, FromID: commentID}); err != nil {
			return nil, err
		}
		older, err := s.q.RepliesBefore(ctx, RepliesBeforeParams{ParentID: p, Before: commentID})
		if err != nil {
			return nil, err
		}
		earlier = len(older) > 0
	} else {
		older, err := s.q.RepliesBefore(ctx, RepliesBeforeParams{ParentID: &threadID})
		if err != nil {
			return nil, err
		}
		earlier = len(older) > lastShown
		replies = older[:min(len(older), lastShown)]
		slices.Reverse(replies)
	}
	cs, err := s.load(ctx, viewer, append([]string{threadID}, replies...))
	if err != nil {
		return nil, err
	}
	c, ok := thread(cs, threadID, replies, earlier)
	if !ok {
		return nil, nil
	}
	return &c, nil
}

func (s *Service) isThread(ctx context.Context, id string) error {
	rows, err := s.q.CommentsByIDs(ctx, []string{id})
	if err != nil {
		return err
	}
	if len(rows) == 0 || rows[0].ParentID != nil {
		return apperr.ErrNotFound
	}
	return nil
}

func thread(cs map[string]Comment, id string, replies []string, earlier bool) (Comment, bool) {
	c, ok := cs[id]
	if !ok {
		return c, false
	}
	c.Replies, c.Earlier = []Comment{}, earlier
	for _, r := range replies {
		if rc, ok := cs[r]; ok {
			c.Replies = append(c.Replies, rc)
		}
	}
	return c, true
}

func (s *Service) one(ctx context.Context, viewer *auth.Actor, id string) (Comment, error) {
	cs, err := s.load(ctx, viewer, []string{id})
	if err != nil {
		return Comment{}, err
	}
	c, ok := cs[id]
	if !ok {
		return Comment{}, apperr.ErrNotFound
	}
	return c, nil
}

// load builds the comments the API sends, by id. What the viewer may do is decided here, once.
func (s *Service) load(ctx context.Context, viewer *auth.Actor, ids []string) (map[string]Comment, error) {
	out := map[string]Comment{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.CommentsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var named []string
	for _, r := range rows {
		named = append(named, mentions(r.BodyHtml)...)
	}
	known := map[string]bool{}
	if len(named) > 0 {
		hs, err := s.q.KnownHandles(ctx, named)
		if err != nil {
			return nil, err
		}
		for _, h := range hs {
			known[h] = true
		}
	}
	sums, err := s.summaries(ctx, viewer, ids)
	if err != nil {
		return nil, err
	}
	me := ""
	if viewer != nil {
		me = viewer.UserID
	}
	for _, r := range rows {
		c := Comment{ID: r.ID, ParentID: r.ParentID, State: r.State, CreatedAt: r.CreatedAt, Mentions: []string{}, Actions: []string{}}
		if r.State == "live" {
			c.Author = &Person{ID: *r.AuthorID, Handle: r.Handle, Name: r.DisplayName, Color: r.Color, AvatarPath: r.AvatarPath}
			c.KukiAuthor = *r.AuthorID == r.PostAuthorID
			c.HTML, c.Edited, c.Reactions = r.BodyHtml, r.EditedAt != nil, sums[r.ID]
			for _, h := range mentions(r.BodyHtml) {
				if known[h] {
					c.Mentions = append(c.Mentions, h)
				}
			}
			switch me {
			case "":
			case *r.AuthorID:
				c.Actions = []string{"edit", "delete"}
				if err := s.fillContent(ctx, &c, r.Content); err != nil {
					return nil, err
				}
			case r.PostAuthorID:
				c.Actions = []string{"remove"}
			}
		}
		out[r.ID] = c
	}
	return out, nil
}

// fillContent gives the author what the edit box needs.
func (s *Service) fillContent(ctx context.Context, c *Comment, raw []byte) error {
	var ch posts.ChunkContent
	if err := json.Unmarshal(raw, &ch); err != nil {
		return err
	}
	urls, err := s.posts.ImageURLs(ctx, c.Author.ID, posts.Content{Chunks: []posts.ChunkContent{ch}})
	c.Content, c.ImageURLs = &ch, urls
	return err
}

func (s *Service) render(ctx context.Context, authorID string, c posts.ChunkContent) (md, html string, images []string, err error) {
	if err := s.check(c); err != nil {
		return "", "", nil, err
	}
	md, html, images, err = s.posts.RenderChunk(ctx, authorID, c)
	if ve := (*apperr.ValidationError)(nil); errors.As(err, &ve) {
		err = apperr.Invalid("content", ve.Msg)
	}
	if images == nil {
		images = []string{}
	}
	return md, html, images, err
}

// link ties the comment's picture to it; a picture that is another person's or already used is refused.
func link(ctx context.Context, q *Queries, id, ownerID string, images []string) error {
	if len(images) == 0 {
		return nil
	}
	n, err := q.LinkImages(ctx, LinkImagesParams{CommentID: &id, OwnerID: ownerID, Ids: images})
	if err != nil {
		return err
	}
	if int(n) != len(images) {
		return apperr.Invalid("content", "A picture didn’t finish uploading. Remove it or choose it again.")
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrNotFound
	}
	return err
}
