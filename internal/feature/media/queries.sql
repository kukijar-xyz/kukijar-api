-- name: InsertImage :exec
INSERT INTO post_images (id, owner_id, storage_path, width, height) VALUES ($1, $2, $3, $4, $5);

-- name: CountAvatarUploads :one
SELECT count(*) FROM avatar_uploads WHERE user_id = $1 AND created_at > now() - interval '24 hours';

-- name: InsertAvatarUpload :exec
INSERT INTO avatar_uploads (user_id) VALUES ($1);

-- name: ImageByPath :one
SELECT owner_id, post_id FROM post_images WHERE storage_path = $1;

-- name: StaleImages :many
-- Pictures older than a week that no kuki and no live draft uses.
SELECT pi.id, pi.storage_path FROM post_images pi
WHERE pi.post_id IS NULL AND pi.created_at < now() - interval '7 days'
  AND NOT EXISTS (SELECT 1 FROM drafts d WHERE d.author_id = pi.owner_id AND d.status = 'editing'
                  AND strpos(d.content::text, '"' || pi.id || '"') > 0)
LIMIT 500;

-- name: DeleteImage :exec
DELETE FROM post_images WHERE id = $1;
