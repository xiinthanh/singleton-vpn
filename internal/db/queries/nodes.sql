-- name: CreateNode :one
INSERT INTO nodes (
      name,
      region,
      public_ip4,
      public_ip6,
      wg_port,
      wg_public_key,
      ipv4_cidr,
      ipv6_cidr,
      agent_token_hash
   )
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;
-- Phase 0: the lowest-id node in one of the allowed regions (NULL = any region).
-- name: PickNode :one
SELECT *
FROM nodes
WHERE sqlc.narg(regions)::text [] IS NULL
   OR region = ANY(sqlc.narg(regions)::text [])
ORDER BY id
LIMIT 1 FOR
UPDATE;
-- name: GetNodeByTokenHash :one
SELECT *
FROM nodes
WHERE agent_token_hash = $1;
-- name: TouchNodeLastSeen :exec
UPDATE nodes
SET last_seen_at = now()
WHERE id = $1;