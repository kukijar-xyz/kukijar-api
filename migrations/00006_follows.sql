-- +goose Up
CREATE TABLE follows (
    id          text PRIMARY KEY, -- ULID
    follower_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    author_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id    text REFERENCES tracks (id) ON DELETE CASCADE, -- NULL = all of the author's tracks
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (follower_id <> author_id),
    UNIQUE NULLS NOT DISTINCT (follower_id, author_id, track_id)
);
CREATE INDEX follows_author ON follows (author_id);

-- Asks selected-track followers whether to add an author's new track. Nothing is added automatically.
CREATE TABLE follow_prompts (
    follower_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id     text NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    dismissed_at timestamptz,
    PRIMARY KEY (follower_id, track_id)
);

ALTER TABLE follows ENABLE ROW LEVEL SECURITY;
ALTER TABLE follow_prompts ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE follow_prompts, follows;
