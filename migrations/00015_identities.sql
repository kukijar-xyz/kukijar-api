-- +goose Up
-- Which GitHub or Google account signs in as which person. users.id keeps the id Supabase Auth gave each person.
CREATE TABLE identities (
    provider   text NOT NULL CHECK (provider IN ('github', 'google')),
    subject    text NOT NULL, -- GitHub's numeric user id, or Google's "sub"
    user_id    uuid NOT NULL, -- no foreign key: the users row is created at onboarding, after the first sign-in
    email      text,          -- verified emails only; a second provider with the same email signs in as the same person
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject)
);
CREATE INDEX identities_email ON identities (lower(email));
ALTER TABLE identities ENABLE ROW LEVEL SECURITY;

-- Carry over everyone who signed in through Supabase Auth. Only the Supabase database has auth.identities.
-- +goose StatementBegin
DO $$
BEGIN
    IF to_regclass('auth.identities') IS NOT NULL THEN
        INSERT INTO identities (provider, subject, user_id, email, created_at)
        SELECT provider, provider_id, user_id,
               CASE WHEN identity_data->>'email_verified' = 'true' THEN identity_data->>'email' END,
               COALESCE(created_at, now())
        FROM auth.identities
        WHERE provider IN ('github', 'google')
        ON CONFLICT DO NOTHING;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE identities;
