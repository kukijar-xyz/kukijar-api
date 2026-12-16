-- +goose Up
-- Posts get readable URLs: /p/<first words of the first chunk>-<last 6 of the ULID>, fixed at creation.

-- +goose StatementBegin
-- post_slug is the one slug recipe, for the backfill below and for CreatePost. The ULID tail is random, so it
-- keeps slugs unique without a lookup; the UNIQUE constraint catches the rare clash.
CREATE FUNCTION post_slug(id text, body_md text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    WITH w AS (
        SELECT array_to_string((regexp_split_to_array(trim(regexp_replace(
                   translate(lower(regexp_replace(regexp_replace(body_md,
                       '!\[[^\]]*\]\([^)]*\)', '', 'g'),      -- drop images
                       '\[([^\]]*)\]\([^)]*\)', '\1', 'g')),  -- keep a link's text, drop its URL
                       'əışçöüğáàâäãåéèêëíìîïóòôõúùûñ', 'eiscougaaaaaaeeeeiiiioooouuun'),
                   '[^a-z0-9]+', ' ', 'g')), ' '))[1:5], '-') AS words
    )
    -- up to 40 characters, cut at a word boundary (or mid-word if the first word alone is longer)
    SELECT concat_ws('-',
        NULLIF(rtrim(COALESCE(NULLIF(substring(words FROM '^(.{0,40})(?:-|$)'), ''), left(words, 40)), '-'), ''),
        lower(right(id, 6)))
    FROM w
$$;
-- +goose StatementEnd

ALTER TABLE posts ADD COLUMN slug text;

UPDATE posts p SET slug = post_slug(p.id, c.body_md)
FROM chunks c WHERE c.post_id = p.id AND c.position = 1;

-- +goose StatementBegin
-- Inserts that don't name a slug (seed data, tests) get the ULID tail alone.
CREATE FUNCTION posts_slug_default() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.slug := COALESCE(NEW.slug, post_slug(NEW.id, ''));
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER posts_slug_default BEFORE INSERT ON posts FOR EACH ROW EXECUTE FUNCTION posts_slug_default();

UPDATE posts SET slug = post_slug(id, '') WHERE slug IS NULL;

ALTER TABLE posts
    ALTER COLUMN slug SET NOT NULL,
    ADD CONSTRAINT posts_slug_key UNIQUE (slug),
    ADD CONSTRAINT posts_slug_check CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$');

-- +goose Down
DROP TRIGGER posts_slug_default ON posts;
DROP FUNCTION posts_slug_default();
ALTER TABLE posts DROP COLUMN slug;
DROP FUNCTION post_slug(text, text);
