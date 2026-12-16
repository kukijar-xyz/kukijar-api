-- +goose Up
CREATE TABLE post_images (
    id           text PRIMARY KEY, -- ULID
    post_id      text REFERENCES posts (id) ON DELETE SET NULL,
    owner_id     uuid NOT NULL REFERENCES users (id),
    storage_path text NOT NULL,
    width        int NOT NULL,
    height       int NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE post_images ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE post_images;
