-- scripts/seed-dev.sql
INSERT INTO users (email)
VALUES ('you@example.com');
INSERT INTO subscriptions (user_id, plan_id, status)
SELECT u.id,
    p.id,
    'active'
FROM users u,
    plans p
WHERE u.email = 'you@example.com'
    AND p.name = 'personal';