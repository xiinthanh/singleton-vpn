-- Only the subscriptions service (the billing boundary, D-012) should call these.
-- name: GetPlanByName :one
SELECT *
FROM plans
WHERE name = $1;
-- name: CreateSubscription :one
INSERT INTO subscriptions (user_id, plan_id, status, expires_at)
VALUES ($1, $2, 'active', $3)
RETURNING *;
-- name: SetSubscriptionStatus :execrows
UPDATE subscriptions
SET status = $2
WHERE id = $1;
-- Locks the user's usable subscription for the rest of the transaction, so two
-- concurrent "device add" calls can't both pass the device limit.
-- name: LockUsableSubscription :one
SELECT s.id,
  p.max_devices,
  p.allowed_regions
FROM subscriptions s
  JOIN plans p ON p.id = s.plan_id
WHERE s.user_id = $1
  AND s.status = 'active'
  AND s.starts_at <= now()
  AND (
    s.expires_at IS NULL
    OR s.expires_at > now()
  ) FOR
UPDATE OF s;