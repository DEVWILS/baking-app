-- name: CreateUser :one
INSERT INTO users (email, password_hash, name, role)
VALUES (@email, @password_hash, @name, @role)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower(@email);

-- name: GetUserByID :one
SELECT * FROM users WHERE id = @id;

-- name: UpsertUserByEmail :one
-- Used by the demo seed: it keeps the seeded accounts' passwords and roles
-- in line with configuration on every start.
INSERT INTO users (email, password_hash, name, role)
VALUES (@email, @password_hash, @name, @role)
ON CONFLICT ((lower(email))) DO UPDATE
SET password_hash = EXCLUDED.password_hash,
    name          = EXCLUDED.name,
    role          = EXCLUDED.role
RETURNING *;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at)
VALUES (@token_hash, @user_id, @expires_at);

-- name: GetSessionUser :one
SELECT sqlc.embed(u)
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= now();
