-- name: CreateDevice :one
INSERT INTO devices (user_id, name, public_key)
VALUES ($1, $2, $3)
RETURNING *;
-- name: CountActiveDevicesForUser :one
SELECT count(*)
FROM devices
WHERE user_id = $1
    AND revoked_at IS NULL;
-- Revoked devices are included (with no assignment), so the list shows history.
-- name: ListDevices :many
SELECT d.id,
    u.email,
    d.name,
    d.public_key,
    d.created_at,
    d.revoked_at,
    pa.node_id,
    pa.ipv4,
    pa.ipv6
FROM devices d
    JOIN users u ON u.id = d.user_id
    LEFT JOIN peer_assignments pa ON pa.device_id = d.id
ORDER BY d.id;
-- Soft revoke (D-017). Call DeletePeerAssignmentsForDevice in the same transaction.
-- name: RevokeDevice :execrows
UPDATE devices
SET revoked_at = now()
WHERE id = $1
    AND revoked_at IS NULL;