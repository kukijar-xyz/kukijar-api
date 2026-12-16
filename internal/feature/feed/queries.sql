-- name: Feed :many
-- Posts from followed tracks (or all tracks of all-followed authors), newest first, keyset on (created_at, id).
SELECT sqlc.embed(posts), sqlc.embed(users), t.title AS track_title, t.slug AS track_slug, c.body_html
FROM posts
JOIN users ON users.id = posts.author_id
JOIN tracks t ON t.id = posts.track_id
JOIN chunks c ON c.post_id = posts.id AND c.position = 1
WHERE EXISTS (SELECT 1 FROM follows f WHERE f.follower_id = sqlc.arg(follower_id)
              AND f.author_id = posts.author_id AND (f.track_id IS NULL OR f.track_id = posts.track_id))
  AND (sqlc.arg(track_id)::text = '' OR posts.track_id = sqlc.arg(track_id)::text)
  AND (posts.created_at, posts.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::text)
  AND posts.deleted_at IS NULL
ORDER BY posts.created_at DESC, posts.id DESC
LIMIT sqlc.arg(lim);

-- name: Saved :many
-- The actor's bookmarks, most recently saved first, keyset on (saved_at, id).
SELECT sqlc.embed(posts), sqlc.embed(users), t.title AS track_title, t.slug AS track_slug, c.body_html, s.created_at AS saved_at
FROM saves s
JOIN posts ON posts.id = s.post_id
JOIN users ON users.id = posts.author_id
JOIN tracks t ON t.id = posts.track_id
JOIN chunks c ON c.post_id = posts.id AND c.position = 1
WHERE s.user_id = sqlc.arg(user_id)
  AND (s.created_at, posts.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::text)
  AND posts.deleted_at IS NULL
ORDER BY s.created_at DESC, posts.id DESC
LIMIT sqlc.arg(lim);

-- name: Public :many
-- The signed-out home: everyone's posts, newest first, optionally one topic (by slug). Authors on probation
-- only reach their followers, so they stay off. Keyset on (created_at, id).
SELECT sqlc.embed(posts), sqlc.embed(users), t.title AS track_title, t.slug AS track_slug, c.body_html
FROM posts
JOIN users ON users.id = posts.author_id
JOIN tracks t ON t.id = posts.track_id
JOIN chunks c ON c.post_id = posts.id AND c.position = 1
WHERE NOT users.probation
  AND (sqlc.arg(topic)::text = '' OR EXISTS (
      SELECT 1 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
      WHERE tt.track_id = posts.track_id AND tp.slug = sqlc.arg(topic)::text))
  AND (posts.created_at, posts.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::text)
  AND posts.deleted_at IS NULL
ORDER BY posts.created_at DESC, posts.id DESC
LIMIT sqlc.arg(lim);
