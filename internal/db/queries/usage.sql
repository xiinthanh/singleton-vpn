-- Maps the public keys an agent reports to device ids. Revoked devices are
-- included, so the last counters before a revoke are still recorded.
-- name: GetDevicesByPublicKeys :many
SELECT id,
    public_key
FROM devices
WHERE public_key = ANY(sqlc.arg(public_keys)::text []);
-- Raw cumulative counters (D-017), bulk-inserted with COPY.
-- name: InsertUsageSamples :copyfrom
INSERT INTO usage_samples (device_id, node_id, rx_bytes, tx_bytes)
VALUES ($1, $2, $3, $4);