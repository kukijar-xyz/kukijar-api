-- name: Explore :many
-- Tracks for Explore and topic pages, best first by the chosen sort. Authors on probation stay off,
-- and so do the viewer's own tracks.
-- weeks lists which of the last 12 weeks (0 = this week) had a post.
WITH learners AS (
    SELECT tt.topic_id, count(DISTINCT t2.owner_id)::int AS n
    FROM track_topics tt
    JOIN tracks t2 ON t2.id = tt.track_id
    JOIN users u2 ON u2.id = t2.owner_id
    WHERE NOT u2.probation
    GROUP BY tt.topic_id
), ranked AS (
    SELECT t.id, t.slug, t.title, t.status, t.created_at, t.owner_id,
           u.handle, u.display_name, u.color, u.avatar_path,
           array(SELECT DISTINCT floor(extract(epoch FROM now() - p.created_at) / 604800)::int
                 FROM posts p WHERE p.track_id = t.id AND p.created_at > now() - interval '12 weeks' AND p.deleted_at IS NULL)::int[] AS weeks,
           (SELECT count(*) FROM saves s JOIN posts p ON p.id = s.post_id
            WHERE p.track_id = t.id AND s.created_at > now() - interval '30 days' AND p.deleted_at IS NULL)::int AS saves,
           (SELECT count(*) FROM saves s JOIN posts p ON p.id = s.post_id WHERE p.track_id = t.id AND p.deleted_at IS NULL)::int AS saved,
           (SELECT count(*) FROM posts p WHERE p.track_id = t.id AND p.deleted_at IS NULL)::int AS posts,
           coalesce((SELECT c.body_html FROM posts p JOIN chunks c ON c.post_id = p.id AND c.position = 1
                     WHERE p.track_id = t.id AND p.deleted_at IS NULL ORDER BY p.created_at DESC LIMIT 1), '')::text AS latest_html,
           (SELECT count(DISTINCT f.follower_id) FROM follows f
            WHERE f.author_id = t.owner_id AND (f.track_id IS NULL OR f.track_id = t.id)
              AND f.follower_id IN (SELECT m.author_id FROM follows m WHERE m.follower_id = sqlc.arg(viewer)::uuid))::int AS network,
           -- the first of those, to name on the row
           coalesce((SELECT nu.display_name FROM follows f JOIN users nu ON nu.id = f.follower_id
                     WHERE f.author_id = t.owner_id AND (f.track_id IS NULL OR f.track_id = t.id)
                       AND f.follower_id IN (SELECT m.author_id FROM follows m WHERE m.follower_id = sqlc.arg(viewer)::uuid)
                     ORDER BY f.created_at, f.follower_id LIMIT 1), '')::text AS network_name,
           EXISTS (SELECT 1 FROM follows f WHERE f.follower_id = sqlc.arg(viewer)::uuid AND f.author_id = t.owner_id
                   AND (f.track_id IS NULL OR f.track_id = t.id)) AS following,
           -- the topic shown on the row: the page's topic if it has it, else its first by name
           (SELECT tt.topic_id FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id WHERE tt.track_id = t.id
            ORDER BY tp.slug = sqlc.arg(topic)::text DESC, tp.name LIMIT 1) AS topic_id
    FROM tracks t
    JOIN users u ON u.id = t.owner_id
    WHERE NOT u.probation
      AND t.owner_id <> sqlc.arg(viewer)::uuid
      AND (sqlc.arg(topic)::text = '' OR EXISTS (
          SELECT 1 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
          WHERE tt.track_id = t.id AND tp.slug = sqlc.arg(topic)::text))
)
SELECT r.id, r.slug, r.title, r.status, r.created_at, r.owner_id, r.handle, r.display_name, r.color, r.avatar_path,
       r.weeks, r.saves, r.saved, r.posts, r.latest_html, r.network, r.network_name, r.following,
       coalesce(tp.slug, '')::text AS topic_slug, coalesce(tp.name, '')::text AS topic_name,
       coalesce(l.n - 1, 0)::int AS others
FROM ranked r
LEFT JOIN topics tp ON tp.id = r.topic_id
LEFT JOIN learners l ON l.topic_id = r.topic_id
WHERE CASE sqlc.arg(sort)::text
        WHEN 'consistent' THEN cardinality(r.weeks) > 0
        WHEN 'saved' THEN r.saves > 0
        WHEN 'network' THEN r.network > 0
        ELSE true END
ORDER BY CASE sqlc.arg(sort)::text
           WHEN 'consistent' THEN cardinality(r.weeks)
           WHEN 'saved' THEN r.saves
           WHEN 'network' THEN r.network
           ELSE 0 END DESC,
         r.created_at DESC
LIMIT sqlc.arg(lim);

-- name: GetTopic :one
SELECT * FROM topics WHERE slug = $1;

-- name: SearchTracks :many
-- Tracks whose title or a topic contains q: title matches first, then by effort (weeks with a post), then newest.
SELECT t.id, t.slug, t.title, t.status, t.owner_id, u.handle, u.display_name, u.color, u.avatar_path,
       coalesce((SELECT string_agg(tp.name, ', ' ORDER BY tp.name)
                 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
                 WHERE tt.track_id = t.id), '')::text AS topics,
       array(SELECT DISTINCT floor(extract(epoch FROM now() - p.created_at) / 604800)::int
             FROM posts p WHERE p.track_id = t.id AND p.created_at > now() - interval '12 weeks' AND p.deleted_at IS NULL)::int[] AS weeks,
       (SELECT count(*) FROM posts p WHERE p.track_id = t.id AND p.deleted_at IS NULL)::int AS posts,
       t.owner_id = sqlc.arg(viewer)::uuid AS mine,
       EXISTS (SELECT 1 FROM follows f WHERE f.follower_id = sqlc.arg(viewer)::uuid AND f.author_id = t.owner_id
               AND (f.track_id IS NULL OR f.track_id = t.id)) AS following
FROM tracks t JOIN users u ON u.id = t.owner_id
WHERE NOT u.probation
  AND (strpos(lower(t.title), lower(sqlc.arg(q)::text)) > 0 OR EXISTS (
      SELECT 1 FROM track_topics tt JOIN topics tp ON tp.id = tt.topic_id
      WHERE tt.track_id = t.id AND strpos(lower(tp.name), lower(sqlc.arg(q)::text)) > 0))
ORDER BY strpos(lower(t.title), lower(sqlc.arg(q)::text)) = 0,
         (SELECT count(DISTINCT floor(extract(epoch FROM now() - p.created_at) / 604800)) FROM posts p
          WHERE p.track_id = t.id AND p.created_at > now() - interval '12 weeks' AND p.deleted_at IS NULL) DESC,
         t.created_at DESC
LIMIT sqlc.arg(lim);

-- name: SearchTopics :many
-- learners counts people off probation, as Explore does.
SELECT tp.slug, tp.name,
       (SELECT count(DISTINCT t.owner_id) FROM track_topics tt
        JOIN tracks t ON t.id = tt.track_id JOIN users u ON u.id = t.owner_id
        WHERE tt.topic_id = tp.id AND NOT u.probation)::int AS learners
FROM topics tp
WHERE strpos(lower(tp.name), lower(sqlc.arg(q)::text)) > 0
ORDER BY strpos(lower(tp.name), lower(sqlc.arg(q)::text)), tp.name
LIMIT sqlc.arg(lim);

-- name: SearchPeople :many
-- People are findable by name, handle or bio even on probation; only their tracks stay off Explore.
-- Name and handle matches come before bio-only ones.
SELECT u.id, u.handle, u.display_name, u.bio, u.color, u.avatar_path,
       (SELECT count(*) FROM tracks t WHERE t.owner_id = u.id)::int AS tracks
FROM users u
WHERE strpos(lower(u.display_name), lower(sqlc.arg(q)::text)) > 0 OR strpos(lower(u.handle::text), lower(sqlc.arg(q)::text)) > 0
   OR strpos(lower(u.bio), lower(sqlc.arg(q)::text)) > 0
ORDER BY strpos(lower(u.display_name), lower(sqlc.arg(q)::text)) = 0 AND strpos(lower(u.handle::text), lower(sqlc.arg(q)::text)) = 0,
         u.display_name
LIMIT sqlc.arg(lim);

-- name: SearchKukis :many
-- Kukis whose title or a chunk contains q, newest first; the row carries the first matching chunk
-- (chunk 1 when the title matches). Like the public feed: authors on probation stay off, and so do folded kukis.
-- shortcut: substring scan over every chunk, no index; move to full-text search (tsvector + GIN) when it gets slow.
SELECT p.id, p.slug, p.title, p.created_at, p.author_id, u.handle, u.display_name, u.color, u.avatar_path,
       t.title AS track_title, t.slug AS track_slug, c.position, c.body_html
FROM posts p
JOIN users u ON u.id = p.author_id
JOIN tracks t ON t.id = p.track_id
JOIN LATERAL (SELECT ch.position, ch.body_html FROM chunks ch
              WHERE ch.post_id = p.id AND (strpos(lower(ch.body_md), lower(sqlc.arg(q)::text)) > 0
                    OR (ch.position = 1 AND strpos(lower(p.title), lower(sqlc.arg(q)::text)) > 0))
              ORDER BY ch.position LIMIT 1) c ON true
WHERE NOT u.probation AND NOT p.folded AND p.deleted_at IS NULL
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(lim);

-- name: TopTopics :many
-- Topics with the most people learning them (people off probation, as Explore counts them).
SELECT tp.slug, tp.name, count(DISTINCT t.owner_id)::int AS learners
FROM topics tp
JOIN track_topics tt ON tt.topic_id = tp.id
JOIN tracks t ON t.id = tt.track_id
JOIN users u ON u.id = t.owner_id
WHERE NOT u.probation
GROUP BY tp.id
ORDER BY learners DESC, tp.name
LIMIT sqlc.arg(lim);

-- name: Sitemap :many
-- The pages search engines should index: kukis, tracks, profiles with a track, and topics. Like the public
-- feed, authors on probation and folded kukis stay off. lastmod is the newest change we know of.
-- shortcut: one sitemap holds 50,000 URLs; switch to a sitemap index before the site gets near that.
SELECT ('/p/' || p.slug)::text AS path, p.updated_at::timestamptz AS lastmod
FROM posts p JOIN users u ON u.id = p.author_id
WHERE NOT u.probation AND NOT p.folded AND p.deleted_at IS NULL
UNION ALL
SELECT ('/@' || u.handle::text || '/' || t.slug)::text, coalesce(max(p.updated_at), t.created_at)::timestamptz
FROM tracks t JOIN users u ON u.id = t.owner_id
LEFT JOIN posts p ON p.track_id = t.id AND NOT p.folded AND p.deleted_at IS NULL
WHERE NOT u.probation
GROUP BY t.id, u.handle
UNION ALL
SELECT ('/@' || u.handle::text)::text, u.profile_updated_at::timestamptz
FROM users u
WHERE NOT u.probation AND EXISTS (SELECT 1 FROM tracks t WHERE t.owner_id = u.id)
UNION ALL
SELECT ('/t/' || tp.slug)::text, max(t.created_at)::timestamptz
FROM topics tp
JOIN track_topics tt ON tt.topic_id = tp.id
JOIN tracks t ON t.id = tt.track_id
JOIN users u ON u.id = t.owner_id
WHERE NOT u.probation
GROUP BY tp.slug
LIMIT 50000;
