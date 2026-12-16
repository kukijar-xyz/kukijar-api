-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByHandle :one
SELECT * FROM users WHERE handle = $1;

-- name: CreateUser :one
INSERT INTO users (id, handle, display_name, color)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: SetInvitedBy :exec
UPDATE users SET invited_by = $2 WHERE id = $1;

-- name: SpendInvite :execrows
UPDATE users SET invites_left = invites_left - 1
WHERE id = $1 AND invites_left > 0 AND NOT probation;

-- name: CreateInvite :one
INSERT INTO invites (code, created_by, note, for_name) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListInvites :many
SELECT sqlc.embed(invites), COALESCE(u.handle, '')::text AS used_handle, u.display_name AS used_name, u.color AS used_color, u.avatar_path AS used_photo
FROM invites LEFT JOIN users u ON u.id = invites.used_by
WHERE invites.created_by = $1
ORDER BY invites.created_at DESC
LIMIT 50;

-- name: CancelInvite :execrows
UPDATE invites SET cancelled_at = now(), returned_at = now()
WHERE code = $1 AND created_by = $2 AND used_by IS NULL AND cancelled_at IS NULL AND expires_at > now();

-- name: ReturnExpiredInvites :execrows
UPDATE invites SET returned_at = now()
WHERE created_by = $1 AND used_by IS NULL AND returned_at IS NULL AND expires_at <= now();

-- name: GiveInvitesBack :exec
UPDATE users SET invites_left = invites_left + $2 WHERE id = $1;

-- name: GetInvite :one
SELECT sqlc.embed(invites), sqlc.embed(users)
FROM invites JOIN users ON users.id = invites.created_by
WHERE invites.code = $1;

-- name: LockInvite :one
SELECT * FROM invites WHERE code = $1 FOR UPDATE;

-- name: UseInvite :exec
UPDATE invites SET used_by = $2, used_at = now() WHERE code = $1;

-- name: UpdateProfile :one
UPDATE users SET display_name = $2, bio = $3, color = $4, profile_updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetTheme :exec
UPDATE users SET theme = $2 WHERE id = $1;

-- name: SetAvatar :exec
UPDATE users SET avatar_path = $2, profile_updated_at = now() WHERE id = $1;

-- name: ProbationProgress :one
-- The four checks for leaving probation, plus the slow route. Members who value a post: a good reaction or a save
-- from someone established (off probation, trust Steady or higher); the author doesn't count.
WITH valued AS (
    SELECT r.user_id, r.post_id FROM reactions r JOIN posts p ON p.id = r.post_id
    WHERE p.author_id = sqlc.arg(user_id) AND r.kind <> 'slop'
    UNION
    SELECT s.user_id, s.post_id FROM saves s JOIN posts p ON p.id = s.post_id
    WHERE p.author_id = sqlc.arg(user_id)
), counted AS (
    SELECT v.* FROM valued v
    JOIN users voucher ON voucher.id = v.user_id
    JOIN users u ON u.id = sqlc.arg(user_id)
    WHERE NOT voucher.probation AND voucher.trust >= 0.8 AND v.user_id <> u.id
)
SELECT
    (SELECT count(DISTINCT user_id) FROM counted)::int AS people,
    (SELECT count(DISTINCT post_id) FROM counted)::int AS posts,
    EXISTS (SELECT 1 FROM posts f WHERE f.author_id = sqlc.arg(user_id) AND f.folded) AS folded,
    (SELECT count(*) FROM posts a WHERE a.author_id = sqlc.arg(user_id))::int AS all_posts,
    COALESCE((SELECT min(m.created_at) FROM posts m WHERE m.author_id = sqlc.arg(user_id)), now())::timestamptz AS first_post; -- no posts yet: the clocks start with the first

-- name: LockProbation :one
SELECT probation FROM users WHERE id = $1 FOR UPDATE;

-- name: EndProbation :execrows
UPDATE users SET probation = false, probation_ended_at = now(), invites_left = invites_left + 2
WHERE id = $1 AND probation;

-- name: OnProbation :many
-- Only people with a kuki: without one, no check can pass.
SELECT id FROM users u WHERE probation AND EXISTS (SELECT 1 FROM posts p WHERE p.author_id = u.id);

-- name: SignInIdentity :one
-- Finds who an account signs in as. A new account joins the person with the same verified email, else gets a new id.
WITH found AS (
    SELECT i.user_id FROM identities i WHERE i.provider = @provider::text AND i.subject = @subject::text
), linked AS (
    SELECT i.user_id FROM identities i WHERE lower(i.email) = lower(sqlc.narg(email)::text) LIMIT 1
), added AS (
    INSERT INTO identities (provider, subject, user_id, email)
    SELECT @provider::text, @subject::text, COALESCE((SELECT user_id FROM linked), gen_random_uuid()), sqlc.narg(email)::text
    WHERE NOT EXISTS (SELECT 1 FROM found)
    ON CONFLICT (provider, subject) DO NOTHING
    RETURNING identities.user_id
)
SELECT user_id FROM found UNION ALL SELECT user_id FROM added;
