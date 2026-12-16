-- name: GetRoadmap :one
SELECT version FROM roadmaps WHERE track_id = $1;

-- name: LockRoadmap :one
SELECT version FROM roadmaps WHERE track_id = $1 FOR UPDATE;

-- name: CreateRoadmap :execrows
INSERT INTO roadmaps (track_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: BumpVersion :one
UPDATE roadmaps SET version = version + 1, updated_at = now() WHERE track_id = $1 RETURNING version;

-- name: DeleteRoadmap :execrows
DELETE FROM roadmaps WHERE track_id = $1;

-- name: ListSteps :many
SELECT s.*, count(p.id)::int AS kukis
FROM roadmap_steps s LEFT JOIN posts p ON p.step_id = s.id AND p.deleted_at IS NULL
WHERE s.track_id = $1
GROUP BY s.id
ORDER BY s.position;

-- name: UpsertStep :exec
-- checked_at is left alone: the editor never sends checks.
INSERT INTO roadmap_steps (id, track_id, position, title, body_md)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE SET position = EXCLUDED.position, title = EXCLUDED.title, body_md = EXCLUDED.body_md
WHERE roadmap_steps.track_id = EXCLUDED.track_id;

-- name: DeleteStepsNotIn :exec
DELETE FROM roadmap_steps WHERE track_id = sqlc.arg(track_id) AND id <> ALL(coalesce(sqlc.arg(ids)::text[], '{}'));

-- name: ForeignSteps :one
-- How many of ids are steps of another track.
SELECT count(*)::int FROM roadmap_steps WHERE id = ANY(sqlc.arg(ids)::text[]) AND track_id <> sqlc.arg(track_id);

-- name: SetChecked :execrows
UPDATE roadmap_steps SET checked_at = $3 WHERE track_id = $1 AND id = $2;

-- name: TrackOwner :one
SELECT t.owner_id, u.handle, t.slug FROM tracks t JOIN users u ON u.id = t.owner_id WHERE t.id = $1;

-- name: HasChapterSteps :one
-- A book club owns this roadmap: its steps are the club's chapters.
SELECT EXISTS (SELECT 1 FROM roadmap_steps WHERE track_id = $1 AND chapter_id IS NOT NULL);
