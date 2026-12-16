-- +goose Up
-- The 1,000-character limit is on what people write; image links don't count, so the source can be longer.
ALTER TABLE chunks DROP CONSTRAINT chunks_body_md_check;
ALTER TABLE chunks ADD CONSTRAINT chunks_body_md_check CHECK (length(body_md) BETWEEN 1 AND 3000);

-- +goose Down
ALTER TABLE chunks DROP CONSTRAINT chunks_body_md_check;
ALTER TABLE chunks ADD CONSTRAINT chunks_body_md_check CHECK (length(body_md) BETWEEN 1 AND 1000);
