-- name: CreateUser :one
INSERT INTO users (email) VALUES ($1)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;
