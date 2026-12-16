-- name: ListDrafts :many
SELECT d.id, d.content, d.updated_at, coalesce(t.title, '')::text AS track_title
FROM drafts d LEFT JOIN tracks t ON t.id = d.track_id
WHERE d.author_id = $1 AND d.deleted_at IS NULL AND d.status = 'editing'
ORDER BY d.updated_at DESC
LIMIT 100;

-- name: GetDraft :one
SELECT * FROM drafts WHERE id = $1;

-- name: LockDraft :one
SELECT * FROM drafts WHERE id = $1 FOR UPDATE;

-- name: CountLive :one
SELECT count(*) FROM drafts WHERE author_id = $1 AND deleted_at IS NULL AND status = 'editing';

-- name: InsertDraft :one
INSERT INTO drafts (id, author_id, track_id, content) VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO NOTHING
RETURNING revision, updated_at;

-- name: UpdateDraft :one
UPDATE drafts SET content = $3, track_id = $4, revision = revision + 1, updated_at = now()
WHERE id = $1 AND revision = $2 AND status = 'editing' AND deleted_at IS NULL
RETURNING revision, updated_at;

-- name: TrashDraft :execrows
UPDATE drafts SET deleted_at = now() WHERE id = $1 AND author_id = $2 AND status = 'editing' AND deleted_at IS NULL;

-- name: RestoreDraft :execrows
UPDATE drafts SET deleted_at = NULL, updated_at = now()
WHERE id = $1 AND author_id = $2 AND status = 'editing' AND deleted_at IS NOT NULL;

-- name: DiscardDraft :execrows
-- Also makes a tombstone for a draft whose first save hasn't landed yet, so that save can't create it.
INSERT INTO drafts (id, author_id, content, status, deleted_at) VALUES ($1, $2, '{"v":1,"chunks":[]}', 'discarded', now())
ON CONFLICT (id) DO UPDATE SET status = 'discarded', content = excluded.content, deleted_at = now()
WHERE drafts.author_id = excluded.author_id AND drafts.status IN ('editing', 'discarded');

-- name: MarkPosted :exec
UPDATE drafts SET status = 'posted', post_id = $2, updated_at = now() WHERE id = $1;

-- name: DeleteOld :execrows
-- Trash after a day, discarded and posted rows after a week, and empty drafts nobody touched for a day.
DELETE FROM drafts
WHERE (status = 'editing' AND deleted_at < now() - interval '24 hours')
   OR (status IN ('discarded', 'posted') AND coalesce(deleted_at, updated_at) < now() - interval '7 days')
   OR (status = 'editing' AND deleted_at IS NULL AND updated_at < now() - interval '24 hours'
       AND NOT jsonb_path_exists(content, '$.chunks[*].blocks[*] ? (@.type != "text" || @.md like_regex "\\S")'));
