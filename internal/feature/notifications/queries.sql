-- name: Prefs :one
-- now is the database clock, which stamps every notification; seen times must come from it too.
SELECT notifications_seen_at, notify_reactions, notify_follows, notify_new_tracks, notify_book_clubs, notify_comments, now()::timestamptz AS now FROM users WHERE id = $1;

-- name: UnseenGroup :one
-- The recipient's still-unseen row this event joins, locked so concurrent events regroup one at a time.
SELECT id, actor_ids, has_more FROM notifications
WHERE recipient_id = $1 AND kind = $2 AND group_key = $3 AND updated_at > sqlc.arg(seen_at)
ORDER BY updated_at DESC LIMIT 1 FOR UPDATE;

-- name: Regroup :exec
-- comment_id moves to the newest comment, so the excerpt shows it.
UPDATE notifications SET actor_ids = $2, has_more = $3, comment_id = $4, updated_at = now() WHERE id = $1;

-- name: Insert :exec
INSERT INTO notifications (id, recipient_id, kind, group_key, actor_ids, post_id, track_id, comment_id, data)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Exists :one
SELECT EXISTS (SELECT 1 FROM notifications WHERE recipient_id = $1 AND kind = $2 AND post_id = $3);

-- name: ChapterSent :one
SELECT EXISTS (SELECT 1 FROM notifications WHERE recipient_id = $1 AND kind = 'chapter_open' AND track_id = $2
               AND (data->>'chapter')::int = sqlc.arg(chapter)::int);

-- name: HasUnseen :one
SELECT EXISTS (SELECT 1 FROM notifications n JOIN users u ON u.id = n.recipient_id
               WHERE n.recipient_id = $1 AND n.updated_at > u.notifications_seen_at
                 AND NOT EXISTS (SELECT 1 FROM posts p WHERE p.id = n.post_id AND p.deleted_at IS NOT NULL));

-- name: MarkSeen :exec
UPDATE users SET notifications_seen_at = $2 WHERE id = $1;

-- name: SetPrefs :one
-- A switch left NULL keeps its value.
UPDATE users SET notify_reactions = COALESCE(sqlc.narg(reactions), notify_reactions),
                 notify_follows = COALESCE(sqlc.narg(follows), notify_follows),
                 notify_new_tracks = COALESCE(sqlc.narg(new_tracks), notify_new_tracks),
                 notify_book_clubs = COALESCE(sqlc.narg(book_clubs), notify_book_clubs),
                 notify_comments = COALESCE(sqlc.narg(comments), notify_comments)
WHERE id = $1
RETURNING notify_reactions, notify_follows, notify_new_tracks, notify_book_clubs, notify_comments;

-- name: Prune :execrows
DELETE FROM notifications WHERE updated_at < $1;

-- name: List :many
SELECT n.id, n.kind, n.actor_ids, n.has_more, n.post_id, n.data, n.updated_at, n.comment_id, COALESCE(co.body_html, '')::text AS comment_html,
       COALESCE(c.body_html, '')::text AS post_html, COALESCE(p.slug, '')::text AS post_slug, COALESCE(p.title, '')::text AS post_title,
       COALESCE(t.id, '')::text AS track_id, COALESCE(t.title, '')::text AS track_title,
       COALESCE(t.slug, '')::text AS track_slug, COALESCE(o.handle, '')::text AS track_handle,
       fp.dismissed_at AS prompt_dismissed_at,
       COALESCE(cl.slug, '')::text AS club_slug, COALESCE(cl.title, '')::text AS club_title, cl.cover_path AS club_cover_path,
       COALESCE(to_char(cl.starts_on, 'YYYY-MM-DD'), '')::text AS club_starts_on,
       COALESCE((SELECT count(*) FROM club_members m WHERE m.club_id = cl.id) >= cl.cap, false)::bool AS club_full,
       COALESCE((SELECT ch.title FROM club_chapters ch WHERE ch.club_id = cl.id AND ch.position = (n.data->>'chapter')::int), '')::text AS chapter_title,
       EXISTS (SELECT 1 FROM follows f WHERE f.follower_id = n.recipient_id AND f.author_id = t.owner_id
               AND (f.track_id IS NULL OR f.track_id = t.id)) AS track_followed
FROM notifications n
LEFT JOIN posts p ON p.id = n.post_id
LEFT JOIN chunks c ON c.post_id = n.post_id AND c.position = 1
LEFT JOIN tracks t ON t.id = n.track_id
LEFT JOIN users o ON o.id = t.owner_id
LEFT JOIN follow_prompts fp ON fp.follower_id = n.recipient_id AND fp.track_id = n.track_id
LEFT JOIN club_members cm ON cm.track_id = n.track_id -- club notices carry the host's club track
LEFT JOIN clubs cl ON cl.id = cm.club_id
LEFT JOIN comments co ON co.id = n.comment_id
WHERE n.recipient_id = $1 AND p.deleted_at IS NULL AND (n.updated_at, n.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::text)
ORDER BY n.updated_at DESC, n.id DESC
LIMIT $2;

-- name: Actors :many
SELECT id, handle, display_name, color, avatar_path FROM users WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: TracksOf :many
SELECT owner_id, title FROM tracks WHERE owner_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at;

-- name: RemoveActor :exec
-- Takes a follower back out of the follow rows they're named in; updated_at stays, so nothing resurfaces.
UPDATE notifications SET actor_ids = array_remove(actor_ids, sqlc.arg(actor)::uuid)
WHERE recipient_id = $1 AND kind = $2 AND group_key = ANY(sqlc.arg(groups)::text[]) AND sqlc.arg(actor)::uuid = ANY(actor_ids);

-- name: DeleteEmpty :exec
DELETE FROM notifications WHERE recipient_id = $1 AND kind = $2 AND actor_ids = '{}' AND NOT has_more;

-- name: DeleteMentions :exec
DELETE FROM notifications WHERE kind = 'mention' AND comment_id = $1;

-- name: RemoveCommenter :exec
-- Takes the writer of an erased comment out of the group's rows, unless another live comment of theirs is in it.
-- A comment group is a kuki's level 1 comments; a reply group is one thread's replies.
UPDATE notifications n SET actor_ids = array_remove(n.actor_ids, sqlc.arg(writer)::uuid)
WHERE n.kind = sqlc.arg(kind) AND n.group_key = sqlc.arg(group_key)::text AND sqlc.arg(writer)::uuid = ANY(n.actor_ids)
  AND NOT EXISTS (SELECT 1 FROM comments c
                  WHERE c.author_id = sqlc.arg(writer)::uuid AND c.id <> sqlc.arg(comment_id)::text AND c.state = 'live'
                    AND CASE WHEN n.kind = 'comment' THEN c.post_id = n.group_key AND c.parent_id IS NULL
                             ELSE c.parent_id = n.group_key END);

-- name: Repoint :exec
-- Rows that showed the erased comment show the group's newest other live comment instead (NULL when none is left).
UPDATE notifications n SET comment_id = (
    SELECT c.id FROM comments c
    WHERE c.id <> sqlc.arg(comment_id)::text AND c.state = 'live' AND c.author_id <> n.recipient_id
      AND CASE WHEN n.kind = 'comment' THEN c.post_id = n.group_key AND c.parent_id IS NULL
               ELSE c.parent_id = n.group_key END
    ORDER BY c.id DESC LIMIT 1)
WHERE n.kind = sqlc.arg(kind) AND n.group_key = sqlc.arg(group_key)::text AND n.comment_id = sqlc.arg(comment_id)::text;

-- name: DeleteEmptyGroup :exec
-- A comment or reply row with nobody left in it, or no comment left to show, goes away.
DELETE FROM notifications
WHERE kind = sqlc.arg(kind) AND group_key = sqlc.arg(group_key)::text AND (actor_ids = '{}' OR comment_id IS NULL);
