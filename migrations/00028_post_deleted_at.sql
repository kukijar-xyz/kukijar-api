-- +goose Up
-- A deleted kuki stays in the table so Undo can bring it back and the daily limit still counts it.
ALTER TABLE posts ADD COLUMN deleted_at timestamptz;

-- +goose Down
DELETE FROM posts WHERE deleted_at IS NOT NULL;
ALTER TABLE posts DROP COLUMN deleted_at;
