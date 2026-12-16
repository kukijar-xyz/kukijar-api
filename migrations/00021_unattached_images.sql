-- +goose Up
-- Pictures not in a kuki yet: private to their author, pruned after a week when no draft uses them.
CREATE INDEX post_images_unattached ON post_images (created_at) WHERE post_id IS NULL;

-- +goose Down
DROP INDEX post_images_unattached;
