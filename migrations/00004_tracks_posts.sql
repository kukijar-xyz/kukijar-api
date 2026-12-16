-- +goose Up
CREATE TABLE topics (
    id   bigserial PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    name text NOT NULL
);

CREATE TABLE tracks (
    id          text PRIMARY KEY, -- ULID
    owner_id    uuid NOT NULL REFERENCES users (id),
    slug        text NOT NULL CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 280),
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'completed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, slug)
);

CREATE TABLE track_topics (
    track_id text NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    topic_id bigint NOT NULL REFERENCES topics (id),
    PRIMARY KEY (track_id, topic_id)
);

CREATE TABLE posts (
    id         text PRIMARY KEY, -- ULID
    author_id  uuid NOT NULL REFERENCES users (id),
    track_id   text NOT NULL REFERENCES tracks (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    folded     boolean NOT NULL DEFAULT false
);
CREATE INDEX posts_track_created ON posts (track_id, created_at DESC);
CREATE INDEX posts_author_created ON posts (author_id, created_at DESC);

CREATE TABLE chunks (
    post_id   text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    position  int NOT NULL CHECK (position BETWEEN 1 AND 10),
    body_md   text NOT NULL CHECK (length(body_md) BETWEEN 1 AND 1000),
    body_html text NOT NULL,
    PRIMARY KEY (post_id, position)
);

ALTER TABLE topics ENABLE ROW LEVEL SECURITY;
ALTER TABLE tracks ENABLE ROW LEVEL SECURITY;
ALTER TABLE track_topics ENABLE ROW LEVEL SECURITY;
ALTER TABLE posts ENABLE ROW LEVEL SECURITY;
ALTER TABLE chunks ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE chunks, posts, track_topics, tracks, topics;
