-- +goose Up
ALTER TABLE users ADD COLUMN avatar_url text; -- NULL = initials on the user's color

-- +goose Down
ALTER TABLE users DROP COLUMN avatar_url;
