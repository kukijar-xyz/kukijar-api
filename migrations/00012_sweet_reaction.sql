-- +goose Up
-- Sweet 🍪 replaces Real work; existing Real work reactions become Sweet.
ALTER TABLE reactions DROP CONSTRAINT reactions_kind_check;
UPDATE reactions SET kind = 'sweet' WHERE kind = 'real';
ALTER TABLE reactions ADD CONSTRAINT reactions_kind_check
    CHECK (kind IN ('sweet', 'insight', 'dope', 'curious', 'learned', 'slop'));

-- +goose Down
ALTER TABLE reactions DROP CONSTRAINT reactions_kind_check;
UPDATE reactions SET kind = 'real' WHERE kind = 'sweet';
ALTER TABLE reactions ADD CONSTRAINT reactions_kind_check
    CHECK (kind IN ('insight', 'dope', 'real', 'curious', 'learned', 'slop'));
