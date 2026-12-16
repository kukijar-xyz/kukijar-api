-- +goose Up
ALTER TABLE users
    ADD COLUMN notifications_seen_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN notify_reactions bool NOT NULL DEFAULT true,
    ADD COLUMN notify_follows bool NOT NULL DEFAULT true,
    ADD COLUMN notify_new_tracks bool NOT NULL DEFAULT true;

-- In-app only. Grouped by (kind, group_key) while unseen; names, never numbers.
CREATE TABLE notifications (
    id           text PRIMARY KEY, -- ULID
    recipient_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended')),
    group_key    text,                           -- post id, track id or 'all'; NULL = never grouped
    actor_ids    uuid[] NOT NULL DEFAULT '{}',   -- up to 3, newest first; always empty for slop
    has_more     bool NOT NULL DEFAULT false,    -- "and others"
    post_id      text REFERENCES posts (id) ON DELETE CASCADE,
    track_id     text REFERENCES tracks (id) ON DELETE CASCADE,
    data         jsonb NOT NULL DEFAULT '{}',    -- {"slop_reason": "..."}
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_recipient ON notifications (recipient_id, updated_at DESC, id);
CREATE INDEX notifications_group ON notifications (recipient_id, kind, group_key, updated_at DESC) WHERE group_key IS NOT NULL;

ALTER TABLE notifications ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE notifications;
ALTER TABLE users DROP COLUMN notifications_seen_at, DROP COLUMN notify_reactions,
    DROP COLUMN notify_follows, DROP COLUMN notify_new_tracks;
