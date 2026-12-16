-- +goose Up
-- Kukis get an optional title, up to 100 characters ('' is none). A titled kuki's slug is made from its title
-- and follows it when the title changes; old slugs still open the kuki through the ULID tail every slug ends in.
ALTER TABLE posts ADD COLUMN title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 100);

-- Finds a kuki by the last 6 characters of an old slug.
CREATE INDEX posts_id_tail ON posts (lower(right(id, 6)));

-- +goose Down
DROP INDEX posts_id_tail;
ALTER TABLE posts DROP COLUMN title;
