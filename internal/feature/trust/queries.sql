-- name: DueMembers :many
-- Members the job hasn't finished for the given week, in id order after the last one seen.
SELECT id FROM users
WHERE (trust_week IS NULL OR trust_week < @week::date) AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: LockMember :one
SELECT trust, probation, trust_week FROM users WHERE id = $1 FOR UPDATE;

-- name: SetTrust :exec
UPDATE users SET trust = $2, trust_week = @week::date WHERE id = $1;

-- name: InsertEvent :exec
INSERT INTO trust_events (id, user_id, kind, week, post_id, amount, counted_by, ends_at)
VALUES ($1, $2, $3, @week::date, sqlc.narg(post_id), $4, @counted_by::uuid[], sqlc.narg(ends_at));

-- name: NewFolds :many
-- Folded kukis not already charged: a kuki is charged again only after a run saw it unfolded.
SELECT p.id FROM posts p
WHERE p.author_id = $1 AND p.folded
  AND NOT EXISTS (SELECT 1 FROM trust_events e WHERE e.kind = 'fold' AND e.post_id = p.id AND e.closed_at IS NULL)
ORDER BY p.id;

-- name: Refund :many
-- Fold penalties that come back: the kuki is unfolded, or the penalty expired. A deleted kuki waits for expiry.
UPDATE trust_events e SET refunded_at = @now::timestamptz
WHERE e.user_id = $1 AND e.kind = 'fold' AND e.refunded_at IS NULL
  AND (e.ends_at <= @now::timestamptz OR EXISTS (SELECT 1 FROM posts p WHERE p.id = e.post_id AND NOT p.folded))
RETURNING e.amount, e.post_id, e.ends_at > @now::timestamptz AS unfolded;

-- name: CloseUnfolded :exec
UPDATE trust_events e SET closed_at = @now::timestamptz FROM posts p
WHERE e.user_id = $1 AND e.kind = 'fold' AND e.closed_at IS NULL AND p.id = e.post_id AND NOT p.folded;

-- name: WeekPosts :one
SELECT count(*)::int AS posts, count(*) FILTER (WHERE folded)::int AS folded
FROM posts WHERE author_id = $1 AND created_at >= @since::timestamptz AND created_at < @until::timestamptz;

-- name: OpenKukis :many
-- The author's unfolded kukis that can still earn the kuki gain or the saves gain.
SELECT p.id,
    EXISTS (SELECT 1 FROM trust_events e WHERE e.kind = 'kuki' AND e.post_id = p.id) AS has_kuki,
    EXISTS (SELECT 1 FROM trust_events e WHERE e.kind = 'saves' AND e.post_id = p.id) AS has_saves
FROM posts p
WHERE p.author_id = $1 AND NOT p.folded AND p.deleted_at IS NULL
  AND NOT (EXISTS (SELECT 1 FROM trust_events e WHERE e.kind = 'kuki' AND e.post_id = p.id)
       AND EXISTS (SELECT 1 FROM trust_events e WHERE e.kind = 'saves' AND e.post_id = p.id))
ORDER BY p.created_at, p.id;

-- name: Valued :many
-- Counting members of each kuki (RFC 2.3, items 1-3): one row per member, saved when they also saved it.
SELECT v.post_id, v.user_id, bool_or(v.saved)::bool AS saved
FROM (
    SELECT r.post_id, r.user_id, false AS saved FROM reactions r
    WHERE r.kind <> 'slop' AND r.post_id = ANY(@post_ids::text[])
    UNION ALL
    SELECT s.post_id, s.user_id, true FROM saves s WHERE s.post_id = ANY(@post_ids::text[])
) v
JOIN users m ON m.id = v.user_id
WHERE NOT m.probation AND m.trust >= 0.8 AND v.user_id <> @author::uuid
GROUP BY v.post_id, v.user_id
ORDER BY v.post_id, v.user_id;

-- name: RecentHelps :many
-- How many of the author's kuki gains each member counted for in weeks after the given day.
SELECT m::uuid AS user_id, count(*)::int AS helps
FROM trust_events e, unnest(e.counted_by) AS m
WHERE e.user_id = $1 AND e.kind = 'kuki' AND e.week > @since::date
GROUP BY m;

-- name: LastPostAt :one
SELECT created_at FROM posts WHERE author_id = $1 ORDER BY created_at DESC LIMIT 1;
