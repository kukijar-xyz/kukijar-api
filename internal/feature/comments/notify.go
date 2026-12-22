package comments

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
)

// recipients are the people a new comment tells, each with one kind: a mention wins, then a reply,
// then a comment. The writer is never told. threadAuthor is "" for a comment, or a reply under a placeholder.
func recipients(kukiAuthor, threadAuthor string, reply bool, mentioned []string, writer string) map[string]string {
	out := map[string]string{}
	if reply {
		if threadAuthor != "" {
			out[threadAuthor] = notifications.Reply
		}
	} else {
		out[kukiAuthor] = notifications.Comment
	}
	for _, id := range mentioned {
		out[id] = notifications.Mention
	}
	delete(out, writer)
	return out
}

// notify tells the people a new comment is for, in its transaction. Edits never notify.
func notify(ctx context.Context, tx pgx.Tx, q *Queries, id, postID, kukiAuthor string, parentID, threadAuthor *string, html, writer string) error {
	var mentioned []string
	if hs := mentions(html); len(hs) > 0 {
		var err error
		if mentioned, err = q.UsersByHandles(ctx, hs); err != nil {
			return err
		}
	}
	e := notifications.Event{Actor: writer, PostID: postID, CommentID: id}
	ta := ""
	if parentID != nil {
		e.ThreadID = *parentID
		if threadAuthor != nil {
			ta = *threadAuthor
		}
	}
	for who, kind := range recipients(kukiAuthor, ta, parentID != nil, mentioned, writer) {
		e.Recipient, e.Kind = who, kind
		if err := notifications.Notify(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}

// retract takes a comment that is about to be erased out of its notifications.
func retract(ctx context.Context, tx pgx.Tx, id, postID string, parentID *string, writer string) error {
	kind, group := notifications.Comment, postID
	if parentID != nil {
		kind, group = notifications.Reply, *parentID
	}
	return notifications.RetractComment(ctx, tx, id, writer, kind, group)
}
