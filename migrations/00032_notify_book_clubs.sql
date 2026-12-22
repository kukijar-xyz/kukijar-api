-- +goose Up
-- The book clubs switch; existing people get it on, like the other switches.
ALTER TABLE users ADD COLUMN notify_book_clubs bool NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE users DROP COLUMN notify_book_clubs;
