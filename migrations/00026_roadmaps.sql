-- +goose Up
-- A track's optional plan: an ordered list of steps. Only adds; existing rows don't change.
CREATE TABLE roadmaps (
    track_id   text PRIMARY KEY REFERENCES tracks (id) ON DELETE CASCADE,
    version    int NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Step IDs are stable, so checks and kuki links follow a step when it moves.
-- Deferred uniqueness lets one save swap two positions inside a transaction.
CREATE TABLE roadmap_steps (
    id         text PRIMARY KEY, -- ULID
    track_id   text NOT NULL REFERENCES roadmaps (track_id) ON DELETE CASCADE,
    position   int NOT NULL CHECK (position BETWEEN 1 AND 30),
    title      text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    body_md    text NOT NULL DEFAULT '',
    checked_at timestamptz, -- NULL = not checked
    UNIQUE (track_id, position) DEFERRABLE INITIALLY DEFERRED
);

ALTER TABLE posts ADD COLUMN step_id text REFERENCES roadmap_steps (id) ON DELETE SET NULL;
CREATE INDEX posts_step ON posts (step_id) WHERE step_id IS NOT NULL;

ALTER TABLE roadmaps ENABLE ROW LEVEL SECURITY;
ALTER TABLE roadmap_steps ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP INDEX posts_step;
ALTER TABLE posts DROP COLUMN step_id;
DROP TABLE roadmap_steps;
DROP TABLE roadmaps;
