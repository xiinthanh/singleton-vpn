-- name: ListDesiredPeersForNode :many
SELECT d.public_key,
  pa.ipv4,
  pa.ipv6
FROM peer_assignments pa
  JOIN devices d ON d.id = pa.device_id
  JOIN subscriptions s ON s.user_id = d.user_id
  AND s.status = 'active'
WHERE pa.node_id = $1
  AND d.revoked_at IS NULL
  AND s.starts_at <= now()
  AND (
    s.expires_at IS NULL
    OR s.expires_at > now()
  );
-- name: ListUsedIPv4ForNode :many
SELECT ipv4
FROM peer_assignments
WHERE node_id = $1;
-- name: InsertPeerAssignment :exec
INSERT INTO peer_assignments (device_id, node_id, ipv4, ipv6)
VALUES ($1, $2, $3, $4);
-- name: DeletePeerAssignmentsForDevice :exec
DELETE FROM peer_assignments
WHERE device_id = $1;