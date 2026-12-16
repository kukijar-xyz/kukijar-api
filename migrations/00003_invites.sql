-- +goose Up
CREATE TABLE invites (
    code       text PRIMARY KEY,
    created_by uuid NOT NULL REFERENCES users (id),
    note       text NOT NULL DEFAULT '' CHECK (length(note) <= 280),
    used_by    uuid UNIQUE REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT now() + interval '7 days',
    used_at    timestamptz
);
ALTER TABLE invites ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE invites;
