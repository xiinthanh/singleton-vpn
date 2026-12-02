-- +goose Up
CREATE TABLE users (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email      text NOT NULL UNIQUE CHECK (email = lower(email)),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plans (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name            text NOT NULL UNIQUE,
    max_devices     int  NOT NULL CHECK (max_devices > 0),
    data_cap_bytes  bigint CHECK (data_cap_bytes > 0),   -- NULL = unlimited
    speed_mbps      int    CHECK (speed_mbps > 0),       -- NULL = unlimited
    allowed_regions text[] CHECK (cardinality(allowed_regions) > 0)  -- NULL = all regions; never empty
);

CREATE TABLE subscriptions (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id),
    plan_id    bigint NOT NULL REFERENCES plans(id),
    status     text NOT NULL CHECK (status IN ('active', 'past_due', 'canceled', 'expired')),
    starts_at  timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,                              -- NULL = no end date
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (expires_at IS NULL OR expires_at > starts_at)
);
-- At most one active subscription per user.
CREATE UNIQUE INDEX subscriptions_one_active ON subscriptions (user_id) WHERE status = 'active';

CREATE TABLE nodes (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name             text NOT NULL UNIQUE,
    region           text NOT NULL,
    public_ip4       inet NOT NULL CHECK (family(public_ip4) = 4 AND masklen(public_ip4) = 32),
    public_ip6       inet          CHECK (family(public_ip6) = 6 AND masklen(public_ip6) = 128),
    wg_port          int  NOT NULL DEFAULT 443 CHECK (wg_port BETWEEN 1 AND 65535),
    -- WireGuard public key: 32 bytes as base64 (44 chars; the last char before '=' carries 2 data bits + 4 zero bits).
    wg_public_key    text NOT NULL UNIQUE CHECK (wg_public_key ~ '^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$'),
    ipv4_cidr        cidr NOT NULL CHECK (family(ipv4_cidr) = 4),
    ipv6_cidr        cidr NOT NULL CHECK (family(ipv6_cidr) = 6),
    agent_token_hash bytea NOT NULL UNIQUE,
    last_seen_at     timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    -- Node address ranges must not overlap (UNIQUE would only block identical ranges).
    EXCLUDE USING gist (ipv4_cidr inet_ops WITH &&),
    EXCLUDE USING gist (ipv6_cidr inet_ops WITH &&)
);

CREATE TABLE devices (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id),
    name       text NOT NULL,
    public_key text NOT NULL UNIQUE CHECK (public_key ~ '^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$'),
    transport  text NOT NULL DEFAULT 'wireguard' CHECK (transport IN ('wireguard')),
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);
CREATE INDEX devices_user_id ON devices (user_id);
-- Active device names are unique per user; a name is free again once its device is revoked.
CREATE UNIQUE INDEX devices_user_name_active ON devices (user_id, name) WHERE revoked_at IS NULL;

CREATE TABLE peer_assignments (
    device_id bigint NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    node_id   bigint NOT NULL REFERENCES nodes(id),
    ipv4      inet NOT NULL CHECK (family(ipv4) = 4 AND masklen(ipv4) = 32),
    ipv6      inet NOT NULL CHECK (family(ipv6) = 6 AND masklen(ipv6) = 128),
    PRIMARY KEY (device_id, node_id),
    UNIQUE (node_id, ipv4),
    UNIQUE (node_id, ipv6)
);

-- Raw cumulative WireGuard counters as read on the node. They reset to 0 when the
-- interface or peer is recreated, so compute usage as deltas between samples.
CREATE TABLE usage_samples (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    device_id  bigint NOT NULL REFERENCES devices(id),
    node_id    bigint NOT NULL REFERENCES nodes(id),
    rx_bytes   bigint NOT NULL CHECK (rx_bytes >= 0),  -- server received = device upload
    tx_bytes   bigint NOT NULL CHECK (tx_bytes >= 0),  -- server sent = device download
    sampled_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX usage_samples_device_time ON usage_samples (device_id, sampled_at);

-- Seed: the one plan (reference data, safe to commit).
INSERT INTO plans (name, max_devices) VALUES ('personal', 10);

-- +goose Down
DROP TABLE usage_samples, peer_assignments, devices, nodes, subscriptions, plans, users;
