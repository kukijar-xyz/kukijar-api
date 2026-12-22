-- Every read reaches the kuki with deleted_at IS NULL: a deleted kuki hides its comments, restore brings them back.

-- name: PostAuthor :one
SELECT author_id FROM posts WHERE id = $1 AND deleted_at IS NULL;

-- name: CommentsByIDs :many
SELECT c.id, c.post_id, c.parent_id, c.author_id, c.content, c.body_html, c.state, c.edited_at, c.created_at,
       p.author_id AS post_author_id,
       coalesce(u.handle, '')::text AS handle, coalesce(u.display_name, '')::text AS display_name,
       coalesce(u.color, '')::text AS color, u.avatar_path
FROM comments c
JOIN posts p ON p.id = c.post_id AND p.deleted_at IS NULL
LEFT JOIN users u ON u.id = c.author_id
WHERE c.id = ANY(sqlc.arg(ids)::text[]);

-- name: KnownHandles :many
SELECT lower(handle)::text FROM users WHERE lower(handle) = ANY(sqlc.arg(handles)::text[]);

-- name: TopComments :many
-- 21 rows: the 21st only says there is a next page.
SELECT id FROM comments
WHERE post_id = sqlc.arg(post_id) AND parent_id IS NULL AND id > sqlc.arg(cursor)::text
ORDER BY id LIMIT 21;

-- name: LastReplies :many
-- Up to 3 newest replies of each thread: the 3rd only says there are earlier ones.
SELECT id, parent_id::text AS parent_id FROM (
    SELECT id, parent_id, row_number() OVER (PARTITION BY parent_id ORDER BY id DESC) AS n
    FROM comments WHERE parent_id = ANY(sqlc.arg(parents)::text[])
) r WHERE n <= 3
ORDER BY id;

-- name: RepliesBefore :many
-- Newest first; "" means from the newest reply.
SELECT id FROM comments
WHERE parent_id = sqlc.arg(parent_id) AND (sqlc.arg(before)::text = '' OR id < sqlc.arg(before)::text)
ORDER BY id DESC LIMIT 21;

-- name: RepliesFrom :many
SELECT id FROM comments WHERE parent_id = sqlc.arg(parent_id) AND id >= sqlc.arg(from_id)::text ORDER BY id LIMIT 20;

-- name: CommentForWrite :one
SELECT c.post_id, c.parent_id, c.author_id, c.state, p.author_id AS post_author_id
FROM comments c JOIN posts p ON p.id = c.post_id AND p.deleted_at IS NULL
WHERE c.id = $1
FOR UPDATE OF c;

-- name: InsertComment :exec
INSERT INTO comments (id, post_id, parent_id, author_id, content, body_md, body_html)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: UpdateComment :exec
UPDATE comments SET content = $2, body_md = $3, body_html = $4, edited_at = now() WHERE id = $1;

-- name: LinkImages :execrows
UPDATE post_images SET comment_id = sqlc.arg(comment_id)
WHERE owner_id = sqlc.arg(owner_id) AND id = ANY(sqlc.arg(ids)::text[]) AND post_id IS NULL
  AND (comment_id IS NULL OR comment_id = sqlc.arg(comment_id));

-- name: UnlinkImages :exec
-- The daily prune deletes an unlinked picture from the bucket.
UPDATE post_images SET comment_id = NULL
WHERE comment_id = sqlc.arg(comment_id) AND NOT (id = ANY(sqlc.arg(keep)::text[]));

-- name: HasReplies :one
SELECT EXISTS (SELECT 1 FROM comments WHERE parent_id = $1);

-- name: MakePlaceholder :exec
UPDATE comments SET content = NULL, body_md = '', body_html = '', author_id = NULL, state = $2, edited_at = NULL
WHERE id = $1;

-- name: DeleteReactionsOf :exec
DELETE FROM comment_reactions WHERE comment_id = $1;

-- name: DeleteComment :exec
DELETE FROM comments WHERE id = $1;

-- name: DeletePlaceholderIfEmpty :exec
DELETE FROM comments c WHERE c.id = $1 AND c.state <> 'live' AND NOT EXISTS (SELECT 1 FROM comments r WHERE r.parent_id = c.id);

-- name: CommentsBy :many
-- Replies first, so a placeholder is judged after its replies are gone. Deleted kukis included.
SELECT id, post_id, parent_id FROM comments WHERE author_id = $1 ORDER BY parent_id IS NULL, id;

-- name: UpsertReaction :exec
INSERT INTO comment_reactions (user_id, comment_id, kind) VALUES ($1, $2, $3)
ON CONFLICT (user_id, comment_id) DO UPDATE SET kind = EXCLUDED.kind, created_at = now();

-- name: DeleteReaction :exec
DELETE FROM comment_reactions WHERE user_id = $1 AND comment_id = $2;

-- name: ReactionCounts :many
SELECT comment_id, kind, count(*)::int AS n FROM comment_reactions
WHERE comment_id = ANY(sqlc.arg(ids)::text[]) GROUP BY comment_id, kind;

-- name: MyReactions :many
SELECT comment_id, kind FROM comment_reactions WHERE user_id = $1 AND comment_id = ANY(sqlc.arg(ids)::text[]);

-- name: UsersByHandles :many
SELECT id FROM users WHERE lower(handle) = ANY(sqlc.arg(handles)::text[]);
