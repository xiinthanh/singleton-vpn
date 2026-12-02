-- name: ListDesiredPeersForNode :many
SELECT d.public_key, pa.ipv4, pa.ipv6
FROM peer_assignments pa
JOIN devices d       ON d.id = pa.device_id
JOIN subscriptions s ON s.user_id = d.user_id AND s.status = 'active'
WHERE pa.node_id = $1
  AND d.revoked_at IS NULL
  AND s.starts_at <= now()
  AND (s.expires_at IS NULL OR s.expires_at > now());

-- name: ListUsedIPv4ForNode :many
SELECT ipv4 FROM peer_assignments WHERE node_id = $1;

-- name: CountActiveDevicesForUser :one
SELECT count(*) FROM devices WHERE user_id = $1 AND revoked_at IS NULL;

-- name: GetNodeByTokenHash :one
SELECT * FROM nodes WHERE agent_token_hash = $1;
