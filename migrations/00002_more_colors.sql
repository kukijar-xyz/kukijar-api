-- +goose Up
ALTER TABLE users DROP CONSTRAINT users_color_check;
ALTER TABLE users ADD CONSTRAINT users_color_check
    CHECK (color IN ('violet', 'teal', 'orange', 'blue', 'pink', 'green'));

-- +goose Down
ALTER TABLE users DROP CONSTRAINT users_color_check;
ALTER TABLE users ADD CONSTRAINT users_color_check CHECK (color IN ('violet', 'teal', 'orange', 'blue'));
