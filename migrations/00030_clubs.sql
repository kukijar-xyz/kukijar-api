-- +goose Up
-- Book clubs: a shared read of one book. Each member's track has the chapters as its roadmap.
-- Only adds tables and columns; existing rows don't change.
CREATE TABLE clubs (
    id         text PRIMARY KEY, -- ULID
    slug       text NOT NULL UNIQUE,
    host_id    uuid REFERENCES users (id) ON DELETE SET NULL,
    title      text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    authors    text NOT NULL DEFAULT '' CHECK (length(authors) <= 200),
    isbn       text,
    cover_path text,
    question   text NOT NULL CHECK (length(question) BETWEEN 1 AND 200),
    starts_on  date NOT NULL,
    pace_days  int NOT NULL CHECK (pace_days IN (7, 14)),
    cap        int NOT NULL CHECK (cap IN (30, 50)),
    ended_at   timestamptz, -- set when the host ends the read early
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX clubs_host ON clubs (host_id);

-- Deferred uniqueness lets one edit move chapters inside a transaction.
CREATE TABLE club_chapters (
    id       text PRIMARY KEY, -- ULID
    club_id  text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    position int NOT NULL CHECK (position BETWEEN 1 AND 40),
    title    text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    UNIQUE (club_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE club_members (
    club_id   text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    user_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id  text NOT NULL UNIQUE REFERENCES tracks (id) ON DELETE CASCADE,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (club_id, user_id)
);
CREATE INDEX club_members_user ON club_members (user_id);

CREATE TABLE club_requests (
    club_id    text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    answer     text, -- NULL once the host decides: only the host reads it, and only until then
    track_name text NOT NULL,
    declines   int NOT NULL DEFAULT 0,
    status     text NOT NULL CHECK (status IN ('pending', 'declined')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (club_id, user_id)
);

-- A club track's steps point at the club's chapters; a step with kukis keeps its chapter.
ALTER TABLE roadmap_steps ADD COLUMN chapter_id text REFERENCES club_chapters (id) ON DELETE RESTRICT;
CREATE INDEX roadmap_steps_chapter ON roadmap_steps (chapter_id) WHERE chapter_id IS NOT NULL;

-- Books have up to 40 chapters. Other roadmaps keep 30 steps in Go (roadmaps.MaxSteps).
ALTER TABLE roadmap_steps DROP CONSTRAINT roadmap_steps_position_check;
ALTER TABLE roadmap_steps ADD CONSTRAINT roadmap_steps_position_check CHECK (position BETWEEN 1 AND 40);

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level', 'posting_open',
     'club_request', 'club_approved', 'club_removed', 'chapter_open'));

ALTER TABLE clubs ENABLE ROW LEVEL SECURITY;
ALTER TABLE club_chapters ENABLE ROW LEVEL SECURITY;
ALTER TABLE club_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE club_requests ENABLE ROW LEVEL SECURITY;

-- +goose Down
DELETE FROM notifications WHERE kind IN ('club_request', 'club_approved', 'club_removed', 'chapter_open');
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level', 'posting_open'));
-- Fails while a roadmap has more than 30 steps: that stops a Down that loses data.
ALTER TABLE roadmap_steps DROP CONSTRAINT roadmap_steps_position_check;
ALTER TABLE roadmap_steps ADD CONSTRAINT roadmap_steps_position_check CHECK (position BETWEEN 1 AND 30);
DROP INDEX roadmap_steps_chapter;
ALTER TABLE roadmap_steps DROP COLUMN chapter_id;
DROP TABLE club_requests;
DROP TABLE club_members;
DROP TABLE club_chapters;
DROP TABLE clubs;
