-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id           uuid PRIMARY KEY, -- = Supabase auth user id
    handle       citext NOT NULL UNIQUE CHECK (handle ~ '^[a-zA-Z0-9_]{3,20}$'),
    display_name text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 50),
    bio          text NOT NULL DEFAULT '',
    color        text NOT NULL CHECK (color IN ('violet', 'teal', 'orange', 'blue')),
    invited_by   uuid REFERENCES users (id),
    trust        real NOT NULL DEFAULT 1.0,
    can_post     boolean NOT NULL DEFAULT false,
    probation    boolean NOT NULL DEFAULT true,
    invites_left int NOT NULL DEFAULT 0,
    is_moderator boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- The app connects as a server role; RLS with no policies keeps the anon key out.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE users;
