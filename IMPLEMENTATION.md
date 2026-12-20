# Implementation Guide

Step-by-step guide for building each phase in [PLAN.md](PLAN.md). Decisions referenced as `D-NNN` are in [DECISION.md](DECISION.md).

---

## Phase 0: Personal MVP

**Goal:** one Vultr VPS running the API, Postgres and the node agent, built on the multi-tenant schema but used by one person (D-012, D-014).

**Done when:** your phone and laptop tunnel through the VPS and pass DNS and IPv6 leak tests.

**Approach:** get the network working by hand first (Step 1), so that when you write code you're only debugging code, not networking.

**Rough effort:** 3–4 weekends. Steps 4–5 take about half of that.

### Step 0: Foundations (decided, D-016)

These values are built into the schema, the API↔agent contract, the firewall rules and every device's config, so they were fixed before coding. Reasoning and alternatives are in D-016.

| Item | Value |
|---|---|
| OS | Ubuntu 24.04 LTS (kernel WireGuard is built in) |
| WireGuard port | Listen on UDP 51820; redirect UDP 443 to it. Configs handed out use **443** |
| IPv4 | Fleet `10.8.0.0/16`, one `/22` per node. Node 1: `10.8.0.0/22`, server `10.8.0.1` |
| IPv6 | Fleet ULA `fdcd:4e3c:591b::/48` with NAT66, one `/64` per node. Node 1: `fdcd:4e3c:591b:1::/64`, server `fdcd:4e3c:591b:1::1` |
| Admin auth (Phase 0) | One static admin token in an env var; API reachable only on `127.0.0.1`, through an SSH tunnel |
| Agent auth (Phase 0) | One token per node, stored as a hash; node identity comes from the token (mTLS in Phase 1) |
| Device keys | `vpnctl` generates the keypair locally, sends only the public key, and builds the `.conf` and QR code itself |

Node *N* gets the *N*-th `/22` (`10.8.0.0`, `10.8.4.0`, `10.8.8.0`, …) and the IPv6 subnet `fdcd:4e3c:591b:N::/64`.

### Step 1: Set up the VPS and test WireGuard by hand (one evening) ✅ done 2026-12-01

Leak tests passed from a Windows laptop (D-010); streaming sites show the US catalogue, playback not yet tested (D-006). The exact configs and the setup steps in order are in [deploy/node/](deploy/node/README.md).

1. **Create the Vultr instance:** smallest plan, a US region, Ubuntu 24.04, **IPv6 enabled**, your SSH key added. Check how much monthly bandwidth the plan includes (D-014).
2. **Harden it:** create a non-root user, turn off password SSH login, run `apt upgrade`, and turn on unattended-upgrades.
3. **Enable forwarding** in `/etc/sysctl.d/99-vpn.conf`, then run `sysctl --system`:
   ```
   net.ipv4.ip_forward=1
   net.ipv6.conf.all.forwarding=1
   ```
   If the server loses IPv6 after this, also add `net.ipv6.conf.enp1s0.accept_ra=2`. Turning on forwarding can switch off the router advertisements the server uses for its own IPv6 address.
4. **Set up NAT and the firewall.** Find your network interface name with `ip -br a` (on Vultr it's usually `enp1s0`).
   - **ufw (the firewall).** If `ufw status` says inactive, run `ufw allow OpenSSH` *before* `ufw enable`. Then:
     ```
     ufw allow 51820/udp                                # WireGuard
     ufw route allow in on wg0 out on enp1s0            # tunnel → internet
     ufw allow in on wg0 to any port 53                 # DNS from clients to Unbound
     ```
     Port 443 needs no rule of its own: it is redirected to 51820 before the firewall checks incoming traffic.
   - **NAT and the port 25 block** go in `/etc/nftables.d/vpn.nft`. The first two lines make the file safe to load again (they replace only these tables, never ufw's). Don't use `/etc/nftables.conf` with `nftables.service`: its default `flush ruleset` would wipe ufw's rules.
     ```
     table inet vpn_nat
     delete table inet vpn_nat
     table inet vpn_nat {
       chain prerouting {
         type nat hook prerouting priority dstnat;
         iifname "enp1s0" udp dport 443 redirect to :51820
       }
       chain postrouting {
         type nat hook postrouting priority srcnat;
         oifname "enp1s0" ip  saddr 10.8.0.0/16           masquerade
         oifname "enp1s0" ip6 saddr fdcd:4e3c:591b::/48   masquerade
       }
     }
     ```
     The rules use the fleet ranges, so the same file works on every node.

     The same file also blocks outgoing email (port 25) from the tunnel. Spam sent by a user through your IP counts as an AUP violation against you (D-014). Mail apps use ports 465/587 with a login, so they keep working:
     ```
     table inet vpn_filter
     delete table inet vpn_filter
     table inet vpn_filter {
       chain forward {
         type filter hook forward priority filter; policy accept;
         iifname "wg0" tcp dport 25 drop
       }
     }
     ```
     Check with `nft -c -f /etc/nftables.d/vpn.nft`, load with `nft -f`, and load it at boot with a small systemd unit (`deploy/vpn-nft.service`, `Type=oneshot`, `Before=network-pre.target`).
5. **Create `wg0` without any peers.** Install `wireguard-tools`, generate the server key into `/etc/wireguard/server.key` (mode 600) and its public key into `server.pub`, then write `/etc/wireguard/wg0.conf` and run `systemctl enable --now wg-quick@wg0`:
   ```ini
   [Interface]
   Address = 10.8.0.1/22, fdcd:4e3c:591b:1::1/64
   ListenPort = 51820
   SaveConfig = false
   PostUp = wg set %i private-key /etc/wireguard/server.key
   ```
   `PostUp` loads the private key from its own file, so the key is never pasted or shown on screen. The `/22` and `/64` on `Address` also add the routes to every peer address, so peers the agent adds later are reachable without extra routes.
   From here on, **wg-quick owns the interface and the agent owns the peers.** `SaveConfig = false` matters because otherwise wg-quick would overwrite the peers the agent added.
6. **Install Unbound** (the DNS resolver, D-010) and configure it in `/etc/unbound/unbound.conf.d/vpn.conf`:
   ```
   server:
     interface: 10.8.0.1
     interface: fdcd:4e3c:591b:1::1
     ip-freebind: yes          # lets Unbound start before wg0 exists
     access-control: 10.8.0.0/22 allow
     access-control: fdcd:4e3c:591b:1::/64 allow
     verbosity: 0
     log-queries: no
     log-replies: no
     hide-identity: yes
     hide-version: yes
   ```
   It won't clash with systemd-resolved, which only listens on `127.0.0.53`.
7. **Add one peer by hand** with `wg set wg0 peer <client pubkey> allowed-ips 10.8.0.2/32,fdcd:4e3c:591b:1::2/128`. Then connect your laptop with this config:
   ```ini
   [Interface]
   PrivateKey = <client private key>
   Address = 10.8.0.2/32, fdcd:4e3c:591b:1::2/128
   DNS = 10.8.0.1, fdcd:4e3c:591b:1::1

   [Peer]
   PublicKey = <server public key>
   Endpoint = <VPS IPv4>:443
   AllowedIPs = 0.0.0.0/0, ::/0
   PersistentKeepalive = 25
   ```
   Also test `Endpoint = <VPS IPv4>:51820` once, to confirm both ports work.
8. **Run the leak tests now:** [ipleak.net](https://ipleak.net), [dnsleaktest.com](https://www.dnsleaktest.com) (extended test) and [test-ipv6.com](https://test-ipv6.com). You should see only the VPS's IPv4 and IPv6 addresses and one DNS server, which is your VPS. test-ipv6.com may report "IPv4 preferred"; that is expected with a private IPv6 address and isn't a leak (D-016). Also try a couple of US streaming services early (D-006).

When this passes, the networking is proven. Remove the hand-added peer and write down exactly what you did in `deploy/`. It becomes the setup script or Ansible playbook in Phase 1.

### Step 2: Repository skeleton (one evening) ✅ done 2026-12-01

As built:
- Module `github.com/xiinthanh/singleton-vpn`; `cmd/api`, `cmd/agent`, `cmd/vpnctl` print a placeholder; `internal/{agentapi,api,ipam,wg}` hold a `doc.go` each. `internal/db/` and `migrations/` appear in Step 3 (Git doesn't track empty folders).
- Libraries (`pgx`, `wgctrl`, QR) are added in the step whose code first imports them; `go mod tidy` would remove them otherwise.
- goose is a Go tool (`go tool goose`). It pulls in drivers for every database; Step 4 runs migrations from the API through goose's library instead (see Step 3).
- sqlc runs in Docker, pinned to 1.31.1: `./scripts/sqlc.ps1 generate` (native Windows builds need a C compiler).
- Local Postgres: `deploy/compose.dev.yml`, on host port **5433** (a locally installed PostgreSQL may hold 5432). Settings in `.env` (ignored), template in `.env.example`.

Original plan, for reference. One Go module (D-013):

```
cmd/api/            control-plane API
cmd/agent/          node agent (Linux only)
cmd/vpnctl/         admin CLI
internal/db/        sqlc-generated code
internal/api/       HTTP handlers
internal/agentapi/  shared request/response types: the API↔agent contract
internal/ipam/      IP allocation
internal/wg/        wgctrl wrapper (Linux only)
migrations/         goose migrations
deploy/             docker-compose.yml, agent.service, Unbound and nftables files
```

- Run `go mod init`, then add `pgx`, `goose`, `sqlc`, `golang.zx2c4.com/wireguard/wgctrl`, and a QR library (`skip2/go-qrcode`, plus `mdp/qrterminal` to print the QR code in the terminal).
- Run Postgres locally with Docker Desktop.
- **On Windows:** the API and `vpnctl` build and run normally. The agent needs Linux, so build it with `GOOS=linux GOARCH=amd64 go build ./cmd/agent` and test it on the VPS or in WSL2.

### Step 3: Database schema (one evening) ✅ done 2026-12-02

As built (conventions and reasoning in D-017):
- One migration, `migrations/00001_init.sql`. sqlc config in `sqlc.yaml`, queries in `internal/db/queries/`, generated code in `internal/db/` (regenerate with `./scripts/sqlc.ps1 generate`, don't edit by hand).
- Migrations run locally with `go tool goose -dir migrations up` (also `down`, `status`), with `GOOSE_DRIVER=postgres` and `GOOSE_DBSTRING` set to `DATABASE_URL` from `.env`. Step 4 embeds `migrations/` and applies them at API startup through goose's library, so the VPS doesn't need the CLI.
- Additions to the table below: `devices.revoked_at` (soft revoke), `created_at` on `nodes` and `subscriptions`.
- Constraints: one active subscription per user; node ranges can't overlap; WireGuard keys and public IPs are format-checked; active device names are unique per user.
- NULL means "no limit" for `data_cap_bytes`, `speed_mbps` and `allowed_regions`.
- `usage_samples` stores raw cumulative counters (`rx` = device upload). Usage is computed from deltas when read.
- `ipam.Next` returns the lowest free offset (2–1022 in a `/22`); the IPv6 address uses the same offset (`10.8.0.5` ↔ `fdcd:4e3c:591b:1::5`). Step 4 locks the node while allocating, and retries if the insert still hits the unique constraint (SQLSTATE `23505`).
- Only the `personal` plan is seeded in the migration. Your user and subscription come from `vpnctl user create` (Step 6), so no email address is committed.
- The VS Code SQL Server extension reports valid Postgres syntax as errors; set `mssql.intelliSense.enableErrorChecking` to `false` for this workspace.

Original plan, for reference. Use the full multi-tenant schema even though there's one user (D-012):

| Table | Columns |
|---|---|
| `users` | id, email, created_at |
| `plans` | id, name, max_devices, data_cap_bytes (nullable), speed_mbps (nullable), allowed_regions |
| `subscriptions` | id, user_id, plan_id, status, starts_at, expires_at (nullable) |
| `nodes` | id, name, region, public_ip4, public_ip6, wg_port (the advertised port, 443), wg_public_key, ipv4_cidr, ipv6_cidr, agent_token_hash, last_seen_at |
| `devices` | id, user_id, name, public_key (unique), transport (default `wireguard`, D-009), created_at. No private key column (D-016) |
| `peer_assignments` | device_id, node_id, ipv4, ipv6; unique (node_id, ipv4) and (node_id, ipv6) |
| `usage_samples` | device_id, node_id, rx_bytes, tx_bytes, sampled_at |

- Make IP assignment a per-node table now, so Phase 1's "IP allocation per node" needs no migration. Allocation skips the network address, the broadcast address and the server's `.1`.
- Seed one plan, for example `personal` with 10 devices and no caps, plus a subscription for yourself with no end date.

### Step 4: Minimal API (one weekend) ✅ done 2026-12-10

As built:
- `cmd/api` reads `DATABASE_URL`, `ADMIN_TOKEN` (at least 32 characters) and `LISTEN_ADDR` (default `127.0.0.1:8080`) from the environment. It applies the embedded migrations at startup (`migrations/migrations.go`) and shuts down cleanly on Ctrl+C or SIGTERM. Locally, load `.env` with `. ./scripts/env.ps1`. `GET /healthz` needs no token (for the Docker healthcheck in Step 7).
- Packages: `internal/api` (routes, handlers, auth), `internal/agentapi` (types and paths shared with the agent: the API↔agent contract), `internal/subscriptions` (`Service`, the billing boundary; `Postgres` is the Phase 0 implementation).
- Auth: the admin token is compared in constant time. Agent tokens are 128 random bits, returned once by `POST /v1/admin/nodes` and stored only as a SHA-256; the node is identified by its token alone. Keep the dev node's token in `.env` as `AGENT_TOKEN`.
- `POST /v1/admin/nodes` only accepts a `/22` inside `10.8.0.0/16` and a `/64` inside `fdcd:4e3c:591b::/48` (`ipam.Fleet4`/`Fleet6`): the ranges `deploy/node/vpn.nft` NATs.
- `POST /v1/admin/devices` takes `email`, `name` and `public_key`. In one transaction it locks the user's subscription (device limit), locks the node (`PickNode … FOR UPDATE`) and allocates addresses with `ipam.Next`. It returns `device_id`, `addresses`, `dns`, `endpoint` and `server_public_key`. Without the node lock, concurrent adds picked the same address: 9 of 20 failed even with 3 retries. The retry stays as a backstop.
- Errors are JSON, `{"error": "…"}`: 400 invalid input, 401 bad token, 403 no usable subscription, 404 not found, 409 conflict or device limit, 503 no node or no free address.
- Soft revoke (D-017): a revoked device's name can be used again, its public key can't.
- Usage reports skip unknown keys and still record revoked devices, so their last counters aren't lost.
- Tests: `go test ./... -count=1`, with `TEST_DATABASE_URL` set to a database whose name ends in `_test` (create it once: `CREATE DATABASE vpn_test`). They run the real API against real Postgres and empty every table before each test. Without the variable they're skipped.

Original plan, for reference.

Routes, using Go 1.22+ `net/http` routing:

| Route | Called by | Purpose |
|---|---|---|
| `POST /v1/admin/users` | vpnctl | Create a user plus a subscription |
| `POST /v1/admin/nodes` | vpnctl | Register a node; returns its agent token once |
| `POST /v1/admin/devices` | vpnctl | Takes user, name and public key. Checks the device limit and the subscription, assigns IPs, and returns the node endpoint, server public key, IPs and DNS |
| `GET /v1/admin/devices` | vpnctl | List devices |
| `DELETE /v1/admin/devices/{id}` | vpnctl | Revoke a device |
| `GET /v1/agent/peers` | agent | Desired state: the peers for this node, **only for active subscriptions** |
| `POST /v1/agent/usage` | agent | Per-peer rx/tx counters; also updates the node's `last_seen_at` |

Plan enforcement in Phase 0:

| Plan feature | Phase 0 |
|---|---|
| Device limit | Checked when a device is created |
| Expiry | The peers query filters on the subscription |
| Data cap, speed | Columns only; enforce them later in the same places |

Changes to subscription state go through one Go interface (for example `subscriptions.Service`). This is the billing boundary from D-012, where Stripe or Paddle webhooks plug in later.

### Step 5: Node agent (one weekend) ✅ done 2026-12-20

As built (install and checks in [deploy/node/README.md](deploy/node/README.md), section 11):
- `internal/wg`: `Plan` compares the API's list with the interface and returns only the adds, AllowedIPs updates and removals (AllowedIPs compared as sets, IPv4 normalized). Desired peers with an unparseable key are skipped and logged instead of blocking the other changes. `Interface.Sync` reads, plans and applies in one `ConfigureDevice` call, and returns the peers as read *before* the change, which is where usage counters come from.
- `cmd/agent` reads `AGENT_TOKEN` (required), `API_URL` (default `http://127.0.0.1:8080`), `WG_INTERFACE` (`wg0`), `STATE_FILE` (`$STATE_DIRECTORY/state.json`) and `POLL_INTERVAL` (`30s`). It polls once at startup, then on every interval; each round times out after two thirds of the interval.
- Only an explicit `{"peers":[]}` means "remove every peer". Any other failure (network, non-2xx, a body without a `peers` list) falls back to the last list: in memory, else `state.json`. With neither, the interface is left alone.
- `state.json` is written atomically (temp file, fsync, rename, fsync directory), and only when the list changes; a failed save is retried on the next round.
- Usage is reported only in rounds where the API answered; the counters are cumulative, so nothing is lost. The report also serves as the node's heartbeat (`last_seen_at`).
- Logging is change-based: API down/back and sync errors are logged once, not every 30 seconds. A 401/403 is logged as an error.
- systemd unit `deploy/node/vpn-agent.service`: `DynamicUser`, only `CAP_NET_ADMIN` (WireGuard needs it even to read peers), `StateDirectory=vpn-agent`, token in `/etc/vpn-agent/agent.env`. The seccomp filter must not deny `@resources`: the Go runtime calls `setrlimit` at startup. `systemd-analyze security` scores 1.7.
- Tested on node 1 with the API on the dev machine, forwarded with `ssh -N -R 8080:127.0.0.1:8080`. Things learned: the WireGuard app on the same machine routes that SSH session through the tunnel, so the forwarding dies when the VPN turns on; a dead session can leave the node's `sshd` holding port 8080 (`ExitOnForwardFailure=yes` makes that visible); and while the forwarding is down the agent correctly keeps the old list, so a revoke only takes effect once it's back. None of this applies after Step 7, when the API runs on the node.

Original plan, for reference. The agent runs this loop every 30 seconds (D-012):

1. Call `GET /v1/agent/peers`. If that succeeds, save the result to `/var/lib/vpn-agent/state.json`. If it fails, load the last saved state, so the VPN keeps working while the API is down.
2. Read the current state with `wgctrl` (`client.Device("wg0")`).
3. **Compare the two and apply only the changes** with `ConfigureDevice`: add missing peers, update peers whose AllowedIPs changed, and remove extra ones (`Remove: true`). Avoid `ReplacePeers: true`, which briefly drops every connection on each poll.
4. Post each peer's `ReceiveBytes` and `TransmitBytes` to `/v1/agent/usage`. **Use the counters read in step 2**, not a new read: a peer removed in step 3 takes its counters with it, and the usage since the last report would be lost.

Run it as a systemd service with `AmbientCapabilities=CAP_NET_ADMIN` instead of as root, and load its token from an `EnvironmentFile`.

### Step 6: `vpnctl` (one evening)

```
vpnctl user create --email you@example.com --plan personal
vpnctl node add --name us-1 --region us-central --ip4 <ip> --ip6 <ip> --pubkey <server pubkey> \
  --port 443 --cidr4 10.8.0.0/22 --cidr6 fdcd:4e3c:591b:1::/64
vpnctl device add --user you@example.com --name phone --qr       # generates keys locally, prints QR
vpnctl device add --user you@example.com --name laptop -o laptop.conf
vpnctl device list
vpnctl device revoke <id>
```

It reads the API URL and admin token from env vars.

### Step 7: Deploy to the VPS (one evening)

- **Docker Compose** runs the API and Postgres:
  - Bind the API to `127.0.0.1` only. Postgres gets no published port.
  - Run `vpnctl` through an SSH tunnel (`ssh -L 8080:127.0.0.1:8080 <vps>`), so the API isn't exposed to the internet in Phase 0.
- **The agent** runs as a systemd service on the host, talking to `http://127.0.0.1:8080`. It's still a separate process going through the API (D-014), so moving it to its own server later only changes a URL.
- **Backups:** a nightly `pg_dump` cron job copied off the box **and off Vultr** (D-012), for example to Backblaze B2, Cloudflare R2 or your own computer. If Vultr ends the account, access to everything on it ends too, Object Storage included (Vultr ToS §9, D-014).

### Step 8: Check the "done when" conditions

- [ ] `vpnctl device add --qr`, scanned in the WireGuard app on your phone, connects. The same works with a `.conf` file on your laptop.
- [ ] The new device appears in `wg show` within 30 seconds, with no manual `wg set`.
- [ ] Leak tests pass on both devices, on Wi-Fi and on mobile data: ipleak.net, dnsleaktest.com (extended), test-ipv6.com.
- [ ] Unbound is not an open resolver (banned by Vultr's AUP, D-014): with the VPN **off**, `nslookup example.com <VPS IPv4>` times out.
- [ ] Outgoing port 25 is blocked: with the VPN **on**, `Test-NetConnection smtp.gmail.com -Port 25` fails, and `-Port 587` succeeds.
- [ ] Revoking a device, or setting the subscription to expired, removes the peer within 30 seconds.
- [ ] Stopping the API container leaves existing tunnels working, including after an agent restart (the saved state works).
- [ ] Kill-switch settings turned on in the official apps (D-015): Windows "Block untunneled traffic", Android "Always-on VPN" + "Block connections without VPN", iOS/macOS "On-Demand".
- [ ] Streaming test results recorded in D-006.
