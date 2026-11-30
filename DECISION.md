# Decision Log

Records the options considered and the decisions made for this project. See [PLAN.md](PLAN.md) for the implementation plan.

**How to use this file**
- Each decision has an ID (`D-NNN`), a status, a date, the options considered, and the reasoning.
- Status values: `Accepted` (decided), `Proposed` (recommended, not yet confirmed), `Open` (needs an answer).
- Don't delete superseded decisions. Mark them `Superseded by D-NNN` and add a new entry.
- Open questions that haven't become decisions yet are listed at the bottom.

## Summary

| ID | Decision | Status |
|---|---|---|
| D-001 | Architecture: WireGuard-based data plane + own control plane (approach B) | Accepted |
| D-002 | ~~Supported use cases: all four~~ | Superseded by D-008 |
| D-003 | ~~Multiple transports: WireGuard + stealth mode~~ | Superseded by D-009 |
| D-004 | ~~Which stealth transport(s)~~ | Withdrawn (D-008) |
| D-005 | Client tunnel core: official WireGuard libraries | Proposed |
| D-006 | Server IP sourcing for geo-unblocking | Open (core) |
| D-007 | ~~Remote access to home/office networks~~ | Withdrawn (D-008) |
| D-008 | Supported use cases: public Wi-Fi privacy + geo-unblocking only | Accepted |
| D-009 | WireGuard as the only transport | Accepted |
| D-010 | Leak protection: DNS and IPv6 | Accepted |
| D-011 | Target region: United States (US East + US West nodes) | Accepted |
| D-012 | Scale target: design for hundreds, build for tens | Accepted |
| D-013 | Language: Go for both the API and the node agent | Accepted |
| D-014 | Hosting: one small Vultr VPS in the US to start | Accepted |
| D-015 | Clients: official WireGuard apps first | Accepted |
| D-016 | Phase 0 foundations: OS, port, address pools, auth, device keys | Accepted |

---

## D-001: Architecture

- **Status:** Accepted (2026-11-19)
- **Context:** Start as a personal VPN, with a clear path to a multi-user service with subscription plans.
- **Options:**

  | Option | Pros | Cons |
  |---|---|---|
  | A. Off-the-shelf (wg-easy, Algo, Outline) | Running in an hour, almost no code | No multi-tenancy or billing; thrown away when scaling |
  | **B. WireGuard + own control plane (API, DB, node agent)** | Same system from 1 to many users; secure, fast tunnel reused, not written | A few weekends of upfront work |
  | C. OpenVPN / IPsec | Built into some operating systems; OpenVPN on TCP/443 | Slower, heavier PKI, easily detected anyway |
  | D. Mesh (Headscale, NetBird) | Great for reaching your own devices | Not built for exit-VPN or billing |
  | E. White-label reseller | No infrastructure to run | Thin margins, vendor lock-in, no privacy control |
  | F. Custom protocol | — | Security risk, huge effort |

- **Decision:** B. Build multi-tenant from day 1, run it as a single user at first.
- **Consequences:** We own a control plane (API + PostgreSQL) and a node agent that pulls its desired state from the API.

## D-002: Supported use cases

- **Status:** Superseded by D-008 (2026-11-19)
- **Decision:** Support all four use cases. Each is met differently:

  | Use case | What it requires | Covered by |
  |---|---|---|
  | Public Wi-Fi privacy | Strong encryption, fast roaming | WireGuard (D-003) |
  | Getting around censorship | Traffic that DPI can't recognise as a VPN | Stealth transport (D-003, D-004) |
  | Geo-unblocking | Server IPs that streaming services don't flag | IP sourcing, not protocol (D-006) |
  | Remote access to home/office | Routing *into* a private network behind NAT | Separate feature (D-007) |

- **Consequences:** The protocol choice alone doesn't satisfy geo-unblocking or remote access. Both need their own decisions.

## D-003: Multiple transports

- **Status:** Superseded by D-009 (2026-11-19)
- **Options:**
  - WireGuard only: simplest, fastest, but detected and blocked by DPI in seconds.
  - Stealth only: works everywhere, but slower and more complex for users who don't need it.
  - **WireGuard by default + stealth mode toggle**: fast by default, works under censorship when switched on.
- **Decision:** WireGuard by default, plus a "stealth mode" transport.
- **Consequences:**
  - The data model stores a **transport per device** (`wireguard`, `amneziawg`, `vless-reality`, …), and each node lists the transports it runs.
  - The node agent has a **driver per transport** with one interface (add, remove and list users, and read usage counters):
    - WireGuard and AmneziaWG: manage interface peers (`wgctrl` / `awg`).
    - Xray VLESS-Reality: add and remove users through Xray's gRPC API.
  - Plan enforcement (device limit, expiry, data cap, regions) is written once, independent of the transport. Speed shaping by `tc` needs the transport to expose a per-user IP or mark.
  - Must be in the schema from Phase 0. Adding it later means reworking devices and configs.

## D-004: Which stealth transport(s)

- **Status:** Withdrawn (2026-11-19). Censorship is out of scope (D-008). Kept for reference if that changes.
- **Options:**

  | Transport | Strength vs DPI | Speed | Ops effort | Notes |
  |---|---|---|---|---|
  | AmneziaWG | Moderate (good vs Russia/Iran, weaker vs China's GFW) | Close to WireGuard | Low (same model as WireGuard) | Needs amneziawg-go / AmneziaVPN client |
  | Xray VLESS + Reality | Strongest today (mimics real TLS to a real website) | Good (TCP) | Medium | Supported by sing-box / Xray-core clients |
  | Shadowsocks 2022 | Moderate | Good | Low | Older, more fingerprinting research against it |
  | Hysteria2 | Good (looks like QUIC/HTTP/3) | Excellent on lossy links | Medium | UDP can be throttled in some regions |

- **Proposal:** Ship **VLESS + Reality** as the first stealth transport (strongest, works with existing third-party clients such as Hiddify, v2rayN and Streisand before we have our own apps). Add **AmneziaWG** after that as a lighter "stealth-lite" option if needed.
- **Depends on:** where users are (open question Q2). If nobody is behind the GFW, AmneziaWG first is simpler.

## D-005: Client tunnel core

- **Status:** Proposed (2026-11-19, revised after D-009)
- **Options:**
  - **Official WireGuard libraries per platform:** wireguard-android (Android), WireGuardKit (iOS/macOS), wireguard-nt / embeddable-dll-service (Windows), kernel WireGuard (Linux). Well maintained, audited, the same code as the official apps.
  - sing-box embedded: one core on every platform, but only worth it for multiple transports, which D-009 rules out.
- **Proposal:** official WireGuard libraries. Revisit only if stealth transports come back into scope.

## D-006: Server IP sourcing (geo-unblocking)

- **Status:** Open. Now a core decision, since geo-unblocking is one of only two use cases (D-008).
- **Context:** Streaming services block known datacenter IP ranges. The protocol doesn't matter here; the IP does.
- **Options:**
  - Datacenter VPS only: cheap, but streaming unblocking will be unreliable.
  - Rented residential or ISP-registered IPs: works much better, costs much more, and carries ToS and legal risk.
  - Rotating IP pools per region: more ops work, needs monitoring for blocks.
- **Leaning:** start with datacenter VPSs for privacy (Phase 0) and test which services they unblock. Then add ISP-registered static US IPs only for the services that block datacenter IPs. Add automated checks that detect when an IP gets flagged.
- **Known now:** the target is the US (D-011), where Hulu, Max and Peacock are likely to block datacenter IPs. Budget for ISP-registered IPs.
- **Needs input on:** budget (Q8), legal and jurisdiction (Q9), whether geo-unblocking is a paid-plan feature (Q5).

## D-007: Remote access to home/office networks

- **Status:** Withdrawn (2026-11-19). Out of scope (D-008). Kept for reference if that changes.
- **Context:** Traffic goes *into* a private network behind NAT, the opposite direction to a normal VPN.
- **Options:**
  - **"Site connector" peer:** the user runs a small agent (or a plain WireGuard peer) at home. It connects to a VPN node, which routes that home subnet only to the same user's devices. Fits our control plane, but needs per-user routing isolation on nodes.
  - **Integrate Headscale/NetBird:** reuse a mature mesh for this feature only. Less code, but a second system to run and bill for.
  - **Defer:** plain WireGuard split tunnelling for personal use only; add a product feature later.
- **Leaning:** defer for the product; use plain WireGuard split tunnelling for personal use in Phase 0. Revisit after Phase 2.

## D-008: Supported use cases (revised)

- **Status:** Accepted (2026-11-19). Supersedes D-002.
- **Decision:** Support only:
  1. **Public Wi-Fi privacy:** encrypt traffic and hide browsing from the local network and the ISP.
  2. **Geo-unblocking:** appear to be in another country for streaming and region-locked content.
- **Out of scope:** getting around censorship (DPI-resistant transports), and remote access to home/office networks.
- **Consequences:**
  - D-003 (multiple transports), D-004 (stealth transports) and D-007 (remote access) are no longer needed.
  - D-006 (IP sourcing) becomes a core decision.
  - Leak protection becomes a requirement (D-010), because a leak reveals the user's real location and breaks geo-unblocking.

## D-009: WireGuard as the only transport

- **Status:** Accepted (2026-11-19). Supersedes D-003.
- **Context:** Without censorship in scope, nothing needs traffic that DPI can't recognise. WireGuard is the fastest, simplest and most battery-friendly option, and its roaming suits phones moving between Wi-Fi and mobile data.
- **Decision:** WireGuard only, on both servers and clients.
- **Consequences:**
  - The node agent manages WireGuard peers directly (`wgctrl`); there's no per-transport driver layer.
  - Users can connect with the official WireGuard apps until custom clients exist.
  - Cheap hedge: keep a `transport` column on devices (always `wireguard` for now), so that adding a transport later doesn't mean a schema migration. Nothing else is built for other transports.
  - Known limit: networks that block WireGuard (some hotel, school or corporate Wi-Fi) won't work. Accepted for now.

## D-010: Leak protection (DNS and IPv6)

- **Status:** Accepted (2026-11-19)
- **Context:** If DNS queries or IPv6 traffic go outside the tunnel, they reveal the user's real location and ISP. That defeats geo-unblocking and weakens privacy.
- **Decision:**
  - Run a DNS resolver on each node and give it to clients as their DNS server inside the tunnel. Don't log queries.
  - Either route IPv6 through the tunnel (nodes have IPv6, `AllowedIPs = 0.0.0.0/0, ::/0`) or block it on the client. Routing it is preferred, so that IPv6-only sites still work.
  - Custom clients (Phase 3) add a kill switch: block traffic if the tunnel drops.
- **Consequences:** each node needs IPv6 connectivity and a resolver (for example Unbound). Leak tests go into the Phase 0 "done when" checks.

## D-011: Target region: United States

- **Status:** Accepted (2026-11-19). Answers Q2.
- **Assumption:** users should appear to be in the US (US streaming catalogues), and most users are in or near the US. Revisit if users are elsewhere, since that affects latency and the legal picture.
- **Decision:**
  - Start with **one US node** (Phase 0), then **US East + US West** (Phase 1) to keep latency low across the country.
  - Other countries are out of scope for now; the node registry and region model still support adding them later.
- **Consequences:**
  - **Streaming:** Netflix US, Hulu, Max, Peacock, Disney+ and ESPN+ are the likely targets. Several of these (Hulu, Max and Peacock especially) aggressively block datacenter IPs, so ISP-registered US IPs are likely needed for reliable unblocking (D-006).
  - **Hosting:** plenty of US options (Hetzner Ashburn/Hillsboro, Vultr, DigitalOcean, Linode). Check each provider's VPN and abuse policy before choosing.
  - **Legal:** the US has no mandatory data-retention law for VPNs, but subpoenas and DMCA notices (mostly from torrenting) are common. Abuse handling and a written logging policy are needed before other users join (Q9).

## D-012: Scale target: design for hundreds, build for tens

- **Status:** Accepted (2026-11-19). Answers Q4.
- **Context:** The architecture (D-001) is the same at every scale. What changes with scale is cost, operations, legal exposure and how hard geo-unblocking is.

  | Area | Tens (friends and family) | Hundreds (paying users) | Thousands+ (public product) |
  |---|---|---|---|
  | Servers | 1–2 | 2–5 | 5–20+, automated |
  | Bandwidth/month (≈100 GB per streaming user) | ~1–5 TB | ~10–50 TB | 100s of TB (main cost) |
  | Infra cost (excl. streaming IPs) | ~$10–40/mo | ~$50–300/mo | $1k+/mo |
  | Billing | Invite codes / manual | Stripe/Paddle, plans, refunds | + chargebacks, fraud, multi-region tax |
  | Clients | Official WireGuard app + QR | Official app + web dashboard | Custom apps; Apple requires an organisation developer account for VPN apps |
  | Geo-unblocking | Rarely flagged | IP rotation + monitoring | Large ISP IP pools dominate cost |
  | Legal | Low, but others' traffic uses your IP | ToS, privacy policy, DMCA process, consider an LLC | Lawyer-reviewed policies, subpoena handling, audits |
  | Ops | Fix when broken | Monitoring, alerts, backups | HA, on-call, support staff |

  Sizing rule: ~20–30% of users online at peak × ~5 Mbps per HD stream. 100 users ≈ 125 Mbps (one server); 2,000 users ≈ 2.5 Gbps (3–5 servers). Port speed and included transfer are the limits, not WireGuard. Choose hosts that include bandwidth; per-GB data charges (~$0.09/GB on AWS) are not viable.

- **Options:**
  - Build for tens only: fastest, but risks rework when strangers and payments arrive.
  - **Design for hundreds, build for tens:** the schema, agent contract and plan model are ready for hundreds of paying users; only what tens of users need gets built now.
  - Build for thousands now: HA, automation and custom apps before knowing real bandwidth per user or US streaming-IP costs. Expensive guesswork.
- **Decision:** design for hundreds, build for tens.
- **What's designed now (ready for hundreds):**
  - Full multi-tenant schema: users, devices, plans, subscriptions, nodes, peers.
  - Plan enforcement (device limit, regions, expiry, data cap, speed) in the API and agent, even if every user is on one plan.
  - Pull-based agent that caches its last known state, so nodes keep working if the API is down.
  - Node registry and region model (D-011).
  - A billing provider boundary: subscription state is changed only through one internal interface, so Stripe/Paddle webhooks can be plugged in later.
- **What's built now (enough for tens):**
  - Single API instance + single Postgres with daily backups; Docker Compose.
  - Invite codes and manual or admin-granted plans instead of payments.
  - Official WireGuard apps + config/QR export, and a minimal dashboard or CLI.
  - Basic monitoring: node up/down and bandwidth alerts.
  - Agent polls the full peer list every ~30s (no deltas).
- **Deferred until moving to hundreds:**
  - Stripe/Paddle billing, refunds, tax handling.
  - ToS, privacy policy, DMCA/abuse process, possibly forming an LLC (Q9). These must be done **before** strangers or payments are accepted.
  - IP rotation and flagged-IP monitoring at scale (D-006).
- **Deferred until thousands is a real goal (decide using real data):** HA control plane, delta sync for agents, Terraform node provisioning, custom client apps, support staff.
- **Revisit when:** more than ~50 users, the first paying user, or bandwidth > ~5 TB/month.

## D-013: Language: Go

- **Status:** Accepted (2026-11-19). Answers Q7.
- **Decision:** Go for both the control-plane API and the node agent.
- **Why:**
  - WireGuard's own tooling is Go-native (`wgctrl`, `wireguard-go`).
  - One language for the whole backend means shared types for the API↔agent contract.
  - Static binaries make deployment simple.
- **Proposed libraries** (not yet confirmed; change freely before Phase 0 code starts):
  - Monorepo, one Go module: `cmd/api`, `cmd/agent`, `cmd/vpnctl` (admin CLI), `internal/...`.
  - HTTP: standard library `net/http` (Go 1.22+ routing). Add `chi` only if middleware needs grow.
  - Database: PostgreSQL with `pgx`, `sqlc` for typed queries, `goose` for migrations.
  - WireGuard: `golang.zx2c4.com/wireguard/wgctrl`.
  - Config/logging: environment variables, `log/slog`.
  - QR codes: `skip2/go-qrcode` (or similar) for device config export.

## D-014: Hosting: one small Vultr VPS

- **Status:** Accepted (2026-11-19). Answers Q8.
- **Decision:** start with one small Vultr VPS in a US region (you have leftover credit there).
- **Details:**
  - **Region:** pick the Vultr US location closest to most users. Choose a central one (e.g. Chicago or Dallas) if users are spread out.
  - **Size:** the smallest plan with 1–2 vCPU is enough for tens of users on WireGuard. **Check the plan's included monthly bandwidth** against ~100 GB per streaming user (D-012), and upgrade if needed.
  - **Phase 0 layout:** the API, Postgres and node agent all run on this one VPS (Docker Compose for the API + Postgres, the agent as a systemd service). Keep them as separate processes talking over the API, so the node can move to its own server later without code changes.
  - **IPv6:** enable it on the instance (needed for D-010).
- **Things to check:**
  - Vultr's acceptable-use and abuse policy for VPN traffic, and how they forward DMCA notices.
  - Vultr IPs are datacenter IPs, so expect some US streaming services to block them (D-006). Test early.
- **Revisit when:** adding the second node (Phase 1), or bandwidth outgrows the plan.

## D-015: Clients: official WireGuard apps first

- **Status:** Accepted (2026-11-19). Answers Q10.
- **Decision:** users connect with the official WireGuard apps (Windows, macOS, Linux, Android, iOS), importing a config file or scanning a QR code from `vpnctl` or the dashboard.
- **Consequences:**
  - Phase 3 (custom apps) is deferred until "thousands" is a real goal (D-012). D-005 (official WireGuard libraries) applies when that happens.
  - Without custom apps there's no built-in kill switch. Document the official apps' options for users (Windows: "Block untunneled traffic"; Android: the system "Always-on VPN" + "Block connections without VPN"; iOS/macOS: "On-Demand").
  - Changing servers means importing a new config. Acceptable at the scale of tens.

## D-016: Phase 0 foundations

- **Status:** Accepted (2026-12-01)
- **Context:** these values end up in the schema, the API↔agent contract, the firewall rules and, above all, the config file on every device. Changing the port, an address range or the key handling after devices exist means issuing new configs to every device, so they are fixed before Phase 0 code starts. See [IMPLEMENTATION.md](IMPLEMENTATION.md), Phase 0, Step 0.
- **Decision:**

  | Item | Value |
  |---|---|
  | OS | Ubuntu 24.04 LTS |
  | WireGuard port | Listen on UDP 51820; redirect UDP 443 to it. Configs handed out use **443** |
  | IPv4 | Fleet `10.8.0.0/16`; one `/22` per node (node 1: `10.8.0.0/22`, server `10.8.0.1`) |
  | IPv6 | Fleet ULA `fdcd:4e3c:591b::/48` (randomly generated per RFC 4193) with NAT66; one `/64` per node (node 1: `fdcd:4e3c:591b:1::/64`, server `fdcd:4e3c:591b:1::1`) |
  | Admin auth (Phase 0) | One static admin token (≥ 32 random bytes, constant-time compare); API reachable only on `127.0.0.1`, used through an SSH tunnel |
  | Agent auth (Phase 0) | One token per node, stored as a hash; the API derives the node's identity from the token, never from the request. mTLS in Phase 1 |
  | Device keys | `vpnctl` generates the keypair locally and sends only the public key; the API and database never hold a private key |

- **Options and reasoning:**
  - **OS:** Ubuntu 24.04 (supported to 2029, Vultr image, most guides) over Debian 12 (equally capable, shorter support window) and Rocky/Alma (`firewalld` + SELinux add friction). Any kernel ≥ 5.6 has WireGuard, so this is about convenience.
  - **Port:** 51820 alone is blocked by some hotel, school and café networks, where public Wi-Fi privacy (D-008) matters most. UDP 443 is usually open because of HTTP/3. Redirecting 443 → 51820 costs one nftables rule. It does not hide WireGuard from DPI (still out of scope, D-009); it only gets past port-based blocks.
  - **IPv4 pool:** must not overlap with the client's local network. `192.168.0.0/16` collides with home routers and `172.17.0.0/16` with Docker, so a block inside `10.0.0.0/8` is used. Per-node size trades devices per node against number of nodes within the `/16`:

    | Per node | Devices per node | Nodes in the `/16` |
    |---|---|---|
    | `/24` | 253 | 256 |
    | `/23` | 509 | 128 |
    | **`/22`** | **1,021** | **64** |
    | `/21` | 2,045 | 32 |

    Every device assigned to a node holds an address even when offline, so the pool covers all assigned devices. `/22` fits "hundreds" (D-012) on one node (e.g. 300 users × 3 devices); bandwidth runs out before addresses do, and 64 nodes is far beyond the plan. A node that needs more gets a second `/22`, or the fleet extends into `10.9.0.0/16`.
  - **IPv6 pool:** a private ULA prefix with NAT66 means every user shares the server's IPv6 address, as with IPv4 (better for privacy, no per-device public address). Public addresses from Vultr's /64 would make each device identifiable and need NDP proxying. Not routing IPv6 breaks IPv6-only sites (D-010 prefers routing). The prefix is random rather than a tutorial value like `fd42:42:42::` so it won't collide with other private networks.
  - **Admin auth:** a static token behind SSH gives two layers for almost no code. Passwords and sessions arrive with user login in Phase 2a; the token stays as the admin and machine credential.
  - **Agent auth:** a shared token can't tell nodes apart or revoke one; mTLS needs a CA. Per-node tokens are enough while the agent talks over `127.0.0.1`. Phase 1 switches the transport to mTLS; the credential → node ID check stays the same.
  - **Device keys:** storing private keys in the API would let anyone with database access impersonate any device, and breaks "the server only stores public keys". Generating on the device (pasting the public key from the app) is the most secure but clumsy; Phase 3 apps will do that. In Phase 2a the dashboard generates keys in the browser (WebCrypto X25519).
- **Consequences:**
  - `nodes` stores `ipv4_cidr`, `ipv6_cidr` and `wg_port` (the advertised port, 443). `devices` has no `private_key` column. `peer_assignments` holds one IPv4 and one IPv6 address per device per node.
  - A lost config means revoking the device and adding it again with a new keypair.
  - With only a ULA IPv6 address, many clients prefer IPv4 for dual-stack sites, so test-ipv6.com may report "IPv4 preferred". That is expected; the D-010 requirement is that no IPv6 leaves outside the tunnel, which `AllowedIPs = ::/0` ensures.

---

## Open questions

From [PLAN.md](PLAN.md), section 1. When answered, record the answer here and add or update a decision.

| # | Question | Status / answer |
|---|---|---|
| Q1 | What is the VPN for? | **Answered:** public Wi-Fi privacy + geo-unblocking only (D-008; revised from all four) |
| Q2 | Where will users be, and which countries/streaming services should they appear in? | **Answered:** United States (D-011). Assumes users are in or near the US |
| Q3 | Client platforms, and in what order? | Open. Affects D-005 |
| Q4 | Scale target (tens, hundreds, thousands)? | **Answered:** design for hundreds, build for tens (D-012) |
| Q5 | What do plans differ on? | Open. Affects D-006 |
| Q6 | Payment provider (Stripe, Paddle, IAP, crypto)? | Open |
| Q7 | Preferred stack for the API? | **Answered:** Go (D-013) |
| Q8 | Budget and hosting providers? | **Answered:** one small Vultr VPS at first (D-014). Budget for ISP IPs (D-006) still open |
| Q9 | Logging/privacy policy and jurisdiction? | Open. Affects D-006 |
| Q10 | Own client apps, or official WireGuard apps first? | **Answered:** official WireGuard apps first (D-015) |
| Q11 | Buy or build? | Answered by D-001 (build) |
