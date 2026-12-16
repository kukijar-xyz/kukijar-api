-- name: CreatePost :one
-- slug_from is the title, or the first chunk's Markdown for an untitled kuki.
INSERT INTO posts (id, author_id, track_id, title, step_id, slug) VALUES ($1, $2, $3, $4, $5, post_slug($1, sqlc.arg(slug_from)::text)) RETURNING *;

-- name: SetTitle :exec
-- A new title makes a new slug; the same title keeps the old one, so editing the text never moves the URL.
UPDATE posts SET title = sqlc.arg(title),
    slug = CASE WHEN title = sqlc.arg(title) THEN slug ELSE post_slug(id, sqlc.arg(slug_from)::text) END
WHERE id = sqlc.arg(id);

-- name: PostIDsByTail :many
-- Kukis whose ULID ends like this slug: an old slug of a renamed kuki. Two rows means the tail is ambiguous.
SELECT id FROM posts WHERE lower(right(id, 6)) = right(sqlc.arg(slug)::text, 6) AND deleted_at IS NULL LIMIT 2;

-- name: InsertChunk :exec
INSERT INTO chunks (post_id, position, body_md, body_html, content) VALUES ($1, $2, $3, $4, $5);

-- name: CountPostsSince :one
-- Published posts, deleted ones too.
SELECT count(*) FROM posts WHERE posts.author_id = sqlc.arg(author_id) AND posts.created_at > sqlc.arg(created_at);

-- name: LockUser :exec
-- Serializes one person's posting so two tabs can't both take the last place.
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: ImagePaths :many
SELECT id, storage_path FROM post_images WHERE owner_id = $1 AND id = ANY(sqlc.arg(ids)::text[]);

-- name: AttachImages :exec
UPDATE post_images SET post_id = sqlc.arg(post_id)
WHERE owner_id = sqlc.arg(owner_id) AND id = ANY(sqlc.arg(ids)::text[]) AND (post_id IS NULL OR post_id = sqlc.arg(post_id));

-- name: GetPost :one
SELECT sqlc.embed(posts), sqlc.embed(users), sqlc.embed(tracks),
       (SELECT count(*) FROM posts p2 WHERE p2.track_id = posts.track_id AND p2.created_at <= posts.created_at AND p2.deleted_at IS NULL)::int AS number,
       (SELECT count(*) FROM posts p2 WHERE p2.track_id = posts.track_id AND p2.deleted_at IS NULL)::int AS total,
       coalesce(tp.slug, '')::text AS topic_slug, coalesce(tp.name, '')::text AS topic_name,
       coalesce(rs.title, '')::text AS step_title, coalesce(rs.position, 0)::int AS step_position,
       -- other non-probation people with a track on the same topic, as Explore counts them
       (SELECT count(DISTINCT t2.owner_id) FROM track_topics tt JOIN tracks t2 ON t2.id = tt.track_id
        JOIN users u2 ON u2.id = t2.owner_id
        WHERE tt.topic_id = tp.id AND NOT u2.probation AND t2.owner_id <> tracks.owner_id)::int AS others
FROM posts
JOIN users ON users.id = posts.author_id
JOIN tracks ON tracks.id = posts.track_id
LEFT JOIN roadmap_steps rs ON rs.id = posts.step_id
LEFT JOIN LATERAL (SELECT tp.id, tp.slug, tp.name FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
                   WHERE tt.track_id = tracks.id ORDER BY tp.name LIMIT 1) tp ON true
WHERE (posts.id = $1 OR posts.slug = $1) AND posts.deleted_at IS NULL; -- ULIDs are upper case, slugs lower case: never both

-- name: ListChunks :many
SELECT * FROM chunks WHERE post_id = $1 ORDER BY position;

-- name: Neighbor :one
-- The post right before (dir = -1) or after (dir = 1) this one in its track.
SELECT p.id, p.slug, p.title, c.body_html
FROM posts p JOIN chunks c ON c.post_id = p.id AND c.position = 1
WHERE p.track_id = sqlc.arg(track_id) AND p.deleted_at IS NULL
  AND CASE WHEN sqlc.arg(dir)::int < 0 THEN (p.created_at, p.id) < (sqlc.arg(created_at)::timestamptz, sqlc.arg(id)::text)
           ELSE (p.created_at, p.id) > (sqlc.arg(created_at)::timestamptz, sqlc.arg(id)::text) END
ORDER BY CASE WHEN sqlc.arg(dir)::int < 0 THEN p.created_at END DESC,
         CASE WHEN sqlc.arg(dir)::int >= 0 THEN p.created_at END ASC
LIMIT 1;

-- name: ListTrackPosts :many
-- Newest first, keyset on (created_at, id).
SELECT sqlc.embed(posts), sqlc.embed(users), c.body_html
FROM posts
JOIN users ON users.id = posts.author_id
JOIN chunks c ON c.post_id = posts.id AND c.position = 1
WHERE posts.track_id = sqlc.arg(track_id) AND posts.deleted_at IS NULL
  AND (posts.created_at, posts.id) < (sqlc.arg(before_at)::timestamptz, sqlc.arg(before_id)::text)
ORDER BY posts.created_at DESC, posts.id DESC
LIMIT sqlc.arg(lim);

-- name: ListStepPosts :many
-- A track's kukis that sit on a roadmap step, oldest first, same rows as the track's Kukis tab.
-- shortcut: first 500 only; page per step if a roadmap ever holds more kukis than that.
SELECT sqlc.embed(posts), sqlc.embed(users), c.body_html
FROM posts
JOIN users ON users.id = posts.author_id
JOIN chunks c ON c.post_id = posts.id AND c.position = 1
WHERE posts.track_id = sqlc.arg(track_id) AND posts.step_id IS NOT NULL AND posts.deleted_at IS NULL
ORDER BY posts.created_at, posts.id
LIMIT 500;

-- name: GetTrackOwner :one
SELECT owner_id FROM tracks WHERE id = $1;

-- name: GetPostAuthor :one
SELECT author_id, track_id FROM posts WHERE id = $1 AND deleted_at IS NULL;

-- name: SetStep :exec
UPDATE posts SET step_id = $2 WHERE id = $1;

-- name: StepTrack :one
SELECT track_id FROM roadmap_steps WHERE id = $1;

-- name: DeleteChunks :exec
DELETE FROM chunks WHERE post_id = $1;

-- name: TouchPost :exec
UPDATE posts SET updated_at = now() WHERE id = $1;

-- name: ListTrackFeed :many
-- A track's newest posts with every chunk's HTML joined, for RSS.
SELECT p.id, p.slug, p.title, p.created_at, p.updated_at, string_agg(c.body_html, E'\n' ORDER BY c.position)::text AS body_html
FROM posts p
JOIN chunks c ON c.post_id = p.id
WHERE p.track_id = $1 AND p.deleted_at IS NULL
GROUP BY p.id
ORDER BY p.created_at DESC, p.id DESC
LIMIT 20;

-- name: Reopen :execrows
-- An edit reopens a folded post; its Slop votes were about the old version, so new reactions decide.
UPDATE posts SET folded = false WHERE id = $1 AND folded;

-- name: DeleteSlop :exec
DELETE FROM reactions WHERE post_id = $1 AND kind = 'slop';


-- name: LastTrack :one
SELECT track_id FROM posts WHERE author_id = $1 ORDER BY created_at DESC LIMIT 1;

-- name: DeletePost :execrows
UPDATE posts SET deleted_at = now() WHERE id = $1 AND author_id = $2 AND deleted_at IS NULL;

-- name: RestorePost :execrows
UPDATE posts SET deleted_at = NULL WHERE id = $1 AND author_id = $2 AND deleted_at IS NOT NULL;
