-- +goose Up
-- Anyone can post now, starting on probation; an invite skips probation and gives 2 invites at once.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level', 'posting_open'));

-- Readers (no invite yet) can post now, on probation.
INSERT INTO notifications (id, recipient_id, kind)
SELECT gen_random_uuid()::text, id, 'posting_open' FROM users WHERE NOT can_post;

-- Invited members still on probation get what an invite gives now.
WITH released AS (
    UPDATE users SET probation = false, probation_ended_at = now(), invites_left = invites_left + 2
    WHERE can_post AND probation AND invited_by IS NOT NULL
    RETURNING id
)
INSERT INTO notifications (id, recipient_id, kind)
SELECT gen_random_uuid()::text, id, 'probation_ended' FROM released;

ALTER TABLE users DROP COLUMN can_post;

-- +goose Down
-- Who was a reader is lost: give posting back to anyone invited, off probation or with a track.
ALTER TABLE users ADD COLUMN can_post boolean NOT NULL DEFAULT false;
UPDATE users SET can_post = true
WHERE NOT probation OR invited_by IS NOT NULL OR EXISTS (SELECT 1 FROM tracks t WHERE t.owner_id = users.id);
DELETE FROM notifications WHERE kind = 'posting_open';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level'));
