-- +goose Up
-- One chunk in the editor's format; chunks without it are read from body_md (posts.ContentOf).
ALTER TABLE chunks ADD COLUMN content jsonb;

-- +goose Down
ALTER TABLE chunks DROP COLUMN content;
