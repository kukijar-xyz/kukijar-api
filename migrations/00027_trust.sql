-- +goose Up
-- Trust moves once a week. users.trust stays the one value; trust_events records each change.
CREATE TABLE trust_events (
    id          text PRIMARY KEY, -- ULID
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('week', 'kuki', 'saves', 'fold', 'break')),
    week        date NOT NULL,    -- the Monday that starts the week
    post_id     text,             -- no FK: the event stays when the kuki is deleted
    amount      real NOT NULL,    -- the change that was applied, after limits and the floor
    counted_by  uuid[] NOT NULL DEFAULT '{}', -- kuki gains: the counting members
    ends_at     timestamptz,      -- fold: when the penalty expires
    refunded_at timestamptz,      -- fold: when it came back
    closed_at   timestamptz,      -- fold: when a run saw the kuki unfolded; until then it can't be charged again
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX trust_events_weekly ON trust_events (user_id, kind, week) WHERE kind IN ('week', 'break');
CREATE UNIQUE INDEX trust_events_kuki ON trust_events (kind, post_id) WHERE kind IN ('kuki', 'saves');
CREATE UNIQUE INDEX trust_events_open_fold ON trust_events (post_id) WHERE kind = 'fold' AND closed_at IS NULL;
CREATE INDEX trust_events_user_created ON trust_events (user_id, created_at);
ALTER TABLE trust_events ENABLE ROW LEVEL SECURITY;

ALTER TABLE users ADD COLUMN trust_week date; -- the last week the job finished for this member

-- Start fresh: kukis folded now cost nothing. An open fold of 0 stops a penalty, and unfold refunds 0.
INSERT INTO trust_events (id, user_id, kind, week, post_id, amount, ends_at)
SELECT gen_random_uuid()::text, author_id, 'fold', date_trunc('week', now())::date, id, 0, now() + interval '90 days'
FROM posts WHERE folded;

UPDATE users SET trust_week = date_trunc('week', now())::date - 7;

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level'));

-- +goose Down
DELETE FROM notifications WHERE kind = 'trust_level';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended'));
ALTER TABLE users DROP COLUMN trust_week;
DROP TABLE trust_events;
