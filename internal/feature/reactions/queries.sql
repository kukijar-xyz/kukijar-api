-- name: PostAuthor :one
SELECT author_id FROM posts WHERE id = $1 AND deleted_at IS NULL;

-- name: Trust :one
SELECT trust FROM users WHERE id = $1;

-- name: Upsert :exec
INSERT INTO reactions (user_id, post_id, kind, slop_reason, weight) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, post_id) DO UPDATE
SET kind = EXCLUDED.kind, slop_reason = EXCLUDED.slop_reason, weight = EXCLUDED.weight, created_at = now();

-- name: Delete :exec
DELETE FROM reactions WHERE user_id = $1 AND post_id = $2;

-- name: Weights :many
-- Summed weight per kind for each post; never leaves the service as a number.
SELECT post_id, kind, sum(weight)::real AS weight, count(*)::int AS people
FROM reactions WHERE post_id = ANY(sqlc.arg(post_ids)::text[])
GROUP BY post_id, kind;

-- name: Mine :many
SELECT post_id, kind FROM reactions WHERE user_id = $1 AND post_id = ANY(sqlc.arg(post_ids)::text[]);

-- name: SetFolded :execrows
UPDATE posts SET folded = $2 WHERE id = $1 AND folded <> $2;

-- name: SlopReasons :many
SELECT slop_reason, created_at FROM reactions WHERE post_id = $1 AND kind = 'slop' ORDER BY created_at;

-- name: Reactors :many
-- Who reacted (never Slop), newest first, with the track they posted to last.
SELECT u.id, u.handle, u.display_name, u.color, u.avatar_path, r.kind, r.created_at,
       coalesce((SELECT t.title FROM posts p JOIN tracks t ON t.id = p.track_id
                 WHERE p.author_id = u.id ORDER BY p.created_at DESC LIMIT 1), '')::text AS track
FROM reactions r JOIN users u ON u.id = r.user_id
WHERE r.post_id = $1 AND r.kind <> 'slop'
ORDER BY r.created_at DESC
LIMIT sqlc.arg(lim);

-- name: CountKinds :many
SELECT kind, count(*)::int AS n FROM reactions WHERE post_id = $1 GROUP BY kind;

-- name: AuthorSlopReasons :many
-- Every Slop reason on one author's kukis, newest kuki first; never who sent it.
SELECT p.id AS post_id, p.slug AS post_slug, p.folded, p.created_at AS posted_at, t.title AS track_title,
       COALESCE(c.body_html, '')::text AS post_html, r.slop_reason, r.created_at
FROM reactions r
JOIN posts p ON p.id = r.post_id
JOIN tracks t ON t.id = p.track_id
LEFT JOIN chunks c ON c.post_id = p.id AND c.position = 1
WHERE p.author_id = $1 AND r.kind = 'slop' AND p.deleted_at IS NULL
ORDER BY p.created_at DESC, p.id, r.created_at;
