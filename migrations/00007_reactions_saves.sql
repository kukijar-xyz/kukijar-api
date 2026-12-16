-- +goose Up
CREATE TABLE reactions (
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id     text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('insight', 'dope', 'real', 'curious', 'learned', 'slop')),
    slop_reason text CHECK (length(slop_reason) <= 280),
    weight      real NOT NULL, -- the reactor's trust when they reacted
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id),
    CHECK (kind <> 'slop' OR length(slop_reason) >= 5)
);
CREATE INDEX reactions_post ON reactions (post_id);

CREATE TABLE saves (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id    text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);
CREATE INDEX saves_post_created ON saves (post_id, created_at);

ALTER TABLE reactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE saves ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE saves, reactions;
