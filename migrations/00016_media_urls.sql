-- +goose Up
-- Images moved from Supabase Storage to a bucket the app serves at /media/. Same paths, so only the prefix changes.
UPDATE chunks SET
    body_md   = regexp_replace(body_md,   'https?://[^\s"''()<>]+/storage/v1/object/public/[^/\s"''()<>]+/', '/media/', 'g'),
    body_html = regexp_replace(body_html, 'https?://[^\s"''()<>]+/storage/v1/object/public/[^/\s"''()<>]+/', '/media/', 'g')
WHERE body_md LIKE '%/storage/v1/object/public/%' OR body_html LIKE '%/storage/v1/object/public/%';

-- +goose Down
-- Nothing to undo: the old Supabase URLs stop working once its bucket is deleted.
