-- +goose Up
-- Comments and one level of replies on a kuki, with their reactions and notifications.
CREATE TABLE comments (
    id         text PRIMARY KEY,                                   -- ULID, so id order = time order
    post_id    text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    parent_id  text REFERENCES comments (id) ON DELETE CASCADE,    -- NULL = level 1
    author_id  uuid REFERENCES users (id) ON DELETE SET NULL,      -- NULL on a placeholder
    content    jsonb,                                              -- one ChunkContent; NULL on a placeholder
    body_md    text NOT NULL DEFAULT '',                           -- for mentions and the notification excerpt
    body_html  text NOT NULL DEFAULT '',                           -- sanitized, as for kuki chunks
    state      text NOT NULL DEFAULT 'live' CHECK (state IN ('live', 'deleted', 'removed')),
    edited_at  timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- A placeholder has no author and no content, so an account delete fails until the comments service ran.
    CHECK ((state = 'live') = (author_id IS NOT NULL AND content IS NOT NULL))
);
CREATE INDEX comments_thread ON comments (post_id, parent_id, id);
CREATE INDEX comments_author ON comments (author_id) WHERE author_id IS NOT NULL;

CREATE TABLE comment_reactions (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    comment_id text NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('sweet', 'insight', 'dope', 'curious', 'learned')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);
CREATE INDEX comment_reactions_comment ON comment_reactions (comment_id);

ALTER TABLE comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE comment_reactions ENABLE ROW LEVEL SECURITY;

-- A picture belongs to a kuki or to a comment; the daily prune deletes it once it belongs to neither.
ALTER TABLE post_images ADD COLUMN comment_id text REFERENCES comments (id) ON DELETE SET NULL;
CREATE INDEX post_images_comment ON post_images (comment_id) WHERE comment_id IS NOT NULL;

ALTER TABLE notifications ADD COLUMN comment_id text REFERENCES comments (id) ON DELETE CASCADE;
-- The comments switch; existing people get it on, like the other switches.
ALTER TABLE users ADD COLUMN notify_comments bool NOT NULL DEFAULT true;

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level', 'posting_open',
     'club_request', 'club_approved', 'club_removed', 'chapter_open', 'comment', 'reply', 'mention'));

-- +goose Down
DELETE FROM notifications WHERE kind IN ('comment', 'reply', 'mention');
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level', 'posting_open',
     'club_request', 'club_approved', 'club_removed', 'chapter_open'));
ALTER TABLE users DROP COLUMN notify_comments;
ALTER TABLE notifications DROP COLUMN comment_id;
DROP INDEX post_images_comment;
ALTER TABLE post_images DROP COLUMN comment_id;
DROP TABLE comment_reactions;
DROP TABLE comments;
