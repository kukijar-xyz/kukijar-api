-- name: CreateTrack :one
INSERT INTO tracks (id, owner_id, slug, title, description)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: SlugsLike :many
SELECT slug FROM tracks WHERE owner_id = $1 AND (slug = $2 OR slug LIKE $2 || '-%');

-- name: UpsertTopic :one
INSERT INTO topics (slug, name) VALUES ($1, $2)
ON CONFLICT (slug) DO UPDATE SET slug = EXCLUDED.slug
RETURNING id;

-- name: AddTrackTopic :exec
INSERT INTO track_topics (track_id, topic_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListTracksByOwner :many
SELECT t.*,
       coalesce((SELECT string_agg(tp.name, ', ' ORDER BY tp.name)
                 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
                 WHERE tt.track_id = t.id), '')::text AS topics,
       coalesce((SELECT c.body_html FROM posts p JOIN chunks c ON c.post_id = p.id AND c.position = 1
                 WHERE p.track_id = t.id AND p.deleted_at IS NULL ORDER BY p.created_at DESC LIMIT 1), '')::text AS latest_html,
       (SELECT count(*) FROM posts p WHERE p.track_id = t.id AND p.created_at > now() - interval '12 weeks' AND p.deleted_at IS NULL)::int AS recent_posts,
       array(SELECT DISTINCT floor(extract(epoch FROM now() - p.created_at) / 604800)::int
             FROM posts p WHERE p.track_id = t.id AND p.created_at > now() - interval '12 weeks' AND p.deleted_at IS NULL)::int[] AS weeks,
       fp.created_at AS first_post_at,
       EXISTS (SELECT 1 FROM club_members m WHERE m.track_id = t.id) AS club
FROM tracks t
LEFT JOIN posts fp ON fp.id = (SELECT p.id FROM posts p WHERE p.track_id = t.id AND p.deleted_at IS NULL
                                ORDER BY p.created_at LIMIT 1) -- the first kuki; none yet gives null
WHERE t.owner_id = $1
ORDER BY (t.status = 'active') DESC, t.created_at DESC;

-- name: GetTrackBySlug :one
SELECT t.*,
       coalesce((SELECT string_agg(tp.name, ', ' ORDER BY tp.name)
                 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
                 WHERE tt.track_id = t.id), '')::text AS topics,
       EXISTS (SELECT 1 FROM club_members m WHERE m.track_id = t.id) AS club
FROM tracks t JOIN users u ON u.id = t.owner_id
WHERE u.handle = $1 AND t.slug = $2;

-- name: GetTrack :one
SELECT t.*,
       coalesce((SELECT string_agg(tp.name, ', ' ORDER BY tp.name)
                 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
                 WHERE tt.track_id = t.id), '')::text AS topics,
       EXISTS (SELECT 1 FROM club_members m WHERE m.track_id = t.id) AS club
FROM tracks t WHERE t.id = $1;

-- name: UpdateTrack :execrows
UPDATE tracks SET title = $3, description = $4 WHERE id = $1 AND owner_id = $2;

-- name: ClearTrackTopics :exec
DELETE FROM track_topics WHERE track_id = $1;

-- name: SetStatus :execrows
UPDATE tracks SET status = $3 WHERE id = $1 AND owner_id = $2;

-- name: PromptFollowers :many
-- People who follow only selected tracks of the owner get asked about the new track.
INSERT INTO follow_prompts (follower_id, track_id)
SELECT DISTINCT f.follower_id, sqlc.arg(track_id)::text FROM follows f
WHERE f.author_id = sqlc.arg(owner_id) AND f.track_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM follows a WHERE a.follower_id = f.follower_id
                  AND a.author_id = f.author_id AND a.track_id IS NULL)
ON CONFLICT DO NOTHING
RETURNING follower_id;

