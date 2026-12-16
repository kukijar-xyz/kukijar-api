-- +goose Up
-- "Invite someone" page: a private label per link, cancelling, and invites that come back when unused.
ALTER TABLE invites ADD COLUMN for_name text NOT NULL DEFAULT '' CHECK (length(for_name) <= 80);
ALTER TABLE invites ADD COLUMN cancelled_at timestamptz;
-- Set when an unused invite (cancelled or expired) has been credited back to its creator.
ALTER TABLE invites ADD COLUMN returned_at timestamptz;
ALTER TABLE invites ALTER COLUMN expires_at SET DEFAULT now() + interval '14 days';
CREATE INDEX invites_created_by ON invites (created_by, created_at DESC);

-- +goose Down
DROP INDEX invites_created_by;
ALTER TABLE invites ALTER COLUMN expires_at SET DEFAULT now() + interval '7 days';
ALTER TABLE invites DROP COLUMN returned_at;
ALTER TABLE invites DROP COLUMN cancelled_at;
ALTER TABLE invites DROP COLUMN for_name;
