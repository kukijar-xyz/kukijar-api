-- +goose Up
-- Only the removed share cards read this column.
ALTER TABLE users DROP COLUMN profile_updated_at;

-- +goose Down
ALTER TABLE users ADD COLUMN profile_updated_at timestamptz NOT NULL DEFAULT now();
