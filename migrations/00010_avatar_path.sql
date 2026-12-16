-- +goose Up
-- Store the path inside the media bucket, not a full URL, so the bucket's host can change.
ALTER TABLE users RENAME COLUMN avatar_url TO avatar_path;
UPDATE users SET avatar_path = regexp_replace(avatar_path, '^.*/storage/v1/object/public/[^/]+/', '')
WHERE avatar_path LIKE 'http%';
-- Bumped on name, color or photo changes; share cards use it in their cache key.
ALTER TABLE users ADD COLUMN profile_updated_at timestamptz NOT NULL DEFAULT now();

-- One row per photo upload, for the daily limit.
CREATE TABLE avatar_uploads (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX avatar_uploads_user_created ON avatar_uploads (user_id, created_at);
ALTER TABLE avatar_uploads ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE avatar_uploads;
ALTER TABLE users DROP COLUMN profile_updated_at;
ALTER TABLE users RENAME COLUMN avatar_path TO avatar_url;
