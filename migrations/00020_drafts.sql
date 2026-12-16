-- +goose Up
-- A draft is a kuki being written. It's private to its author; posting it creates a post once.
CREATE TABLE drafts (
    id         text PRIMARY KEY, -- ULID made by the browser
    author_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id   text REFERENCES tracks (id) ON DELETE SET NULL,
    content    jsonb NOT NULL,
    revision   int NOT NULL DEFAULT 1,
    -- discarded rows keep their id (with the content cleared) so a late save can't bring them back.
    status     text NOT NULL DEFAULT 'editing' CHECK (status IN ('editing', 'posting', 'posted', 'discarded')),
    publish_at timestamptz, -- set only while 'posting'
    post_id    text REFERENCES posts (id) ON DELETE SET NULL, -- set when 'posted'
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz -- trash icon (undoable) or discard
);
CREATE INDEX drafts_author_updated ON drafts (author_id, updated_at DESC) WHERE deleted_at IS NULL AND status = 'editing';
CREATE INDEX drafts_publish_at ON drafts (publish_at) WHERE status = 'posting';
ALTER TABLE drafts ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE drafts;
