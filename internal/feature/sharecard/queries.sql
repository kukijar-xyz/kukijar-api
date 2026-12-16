-- name: CardData :one
-- Everything a post's share card shows. number is the post's place in its track, oldest first.
SELECT p.id, p.updated_at, p.title, t.title AS track_title,
       (SELECT count(*) FROM posts p2 WHERE p2.track_id = p.track_id
          AND (p2.created_at, p2.id) <= (p.created_at, p.id) AND p2.deleted_at IS NULL)::int AS number,
       u.handle::text AS handle, u.color, u.profile_updated_at, c.body_html
FROM posts p
JOIN tracks t ON t.id = p.track_id
JOIN users u ON u.id = p.author_id
JOIN chunks c ON c.post_id = p.id AND c.position = 1
WHERE p.id = $1 AND p.deleted_at IS NULL;
