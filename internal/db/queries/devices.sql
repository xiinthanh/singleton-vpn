-- name: CreateUser :one
INSERT INTO users (email) VALUES ($1)
RETURNING *;

-- name: CreateDevice :one
INSERT INTO devices (user_id, name, public_key) VALUES ($1, $2, $3)
RETURNING *;

-- name: InsertPeerAssignment :exec
INSERT INTO peer_assignments (device_id, node_id, ipv4, ipv6) VALUES ($1, $2, $3, $4);

-- name: InsertUsageSample :exec
INSERT INTO usage_samples (device_id, node_id, rx_bytes, tx_bytes) VALUES ($1, $2, $3, $4);

-- name: TouchNodeLastSeen :exec
UPDATE nodes SET last_seen_at = now() WHERE id = $1;
