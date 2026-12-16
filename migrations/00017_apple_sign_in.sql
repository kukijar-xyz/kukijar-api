-- +goose Up
-- Sign in with Apple from the mobile app. Apple's "sub" is the subject; its email may be a private relay address.
ALTER TABLE identities DROP CONSTRAINT identities_provider_check;
ALTER TABLE identities ADD CONSTRAINT identities_provider_check CHECK (provider IN ('github', 'google', 'apple'));

-- +goose Down
DELETE FROM identities WHERE provider = 'apple';
ALTER TABLE identities DROP CONSTRAINT identities_provider_check;
ALTER TABLE identities ADD CONSTRAINT identities_provider_check CHECK (provider IN ('github', 'google'));
