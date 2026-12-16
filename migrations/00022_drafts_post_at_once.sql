-- +goose Up
-- Posting a draft publishes it at once: no wait, so no 'posting' status, publish time or failure message.
UPDATE drafts SET status = 'editing' WHERE status = 'posting';
DROP INDEX drafts_publish_at;
ALTER TABLE drafts DROP COLUMN publish_at, DROP COLUMN last_error,
    DROP CONSTRAINT drafts_status_check,
    ADD CONSTRAINT drafts_status_check CHECK (status IN ('editing', 'posted', 'discarded'));

-- +goose Down
ALTER TABLE drafts ADD COLUMN publish_at timestamptz, ADD COLUMN last_error text,
    DROP CONSTRAINT drafts_status_check,
    ADD CONSTRAINT drafts_status_check CHECK (status IN ('editing', 'posting', 'posted', 'discarded'));
CREATE INDEX drafts_publish_at ON drafts (publish_at) WHERE status = 'posting';
