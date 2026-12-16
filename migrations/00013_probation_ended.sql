-- +goose Up
-- Set once, when probation ends; it never reverts.
ALTER TABLE users ADD COLUMN probation_ended_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN probation_ended_at;
