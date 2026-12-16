-- +goose Up
-- The colour mode a member picked in Appearance; system follows each device.
ALTER TABLE users ADD COLUMN theme text NOT NULL DEFAULT 'system' CHECK (theme IN ('system', 'light', 'dark'));

-- +goose Down
ALTER TABLE users DROP COLUMN theme;
