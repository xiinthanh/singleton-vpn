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
| D-017 | Schema conventions: soft revoke, NULL = unlimited, mirrored IPv6 offsets, raw usage counters | Accepted |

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
- **Early test (2026-12-01), Phase 0 node on Vultr, one user:** Netflix, Hulu, HBO Max, Peacock, Disney+ and YouTube TV all showed the US catalogue on their websites. **Browse level only: playback was not tested.** Proxy detection usually triggers when a video starts, so this does not yet show the IP is unblocked.
  - **How services detect VPNs:** (1) IP reputation: commercial databases classify addresses by network owner, and Vultr's ranges are labelled as hosting/datacenter regardless of how many people use them; (2) behaviour: many different accounts streaming from one IP. (1) applies even with one user; (2) grows with the number of users, so a pass now may not hold at tens or hundreds of users.
  - **Next:** test playback (start a title on each service, note any proxy error code); repeat periodically and after users join (Phase 2a). Phase 1's automated flagged-IP checks should test playback, not just page loads.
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
- **Verified (2026-12-01):** hand-built node (IMPLEMENTATION.md Phase 0, Step 1) with a Windows laptop on the official WireGuard app: ipleak.net, dnsleaktest.com (extended) and test-ipv6.com showed only the VPS's IPv4, IPv6 and DNS. Still to repeat on a phone over Wi-Fi and mobile data (Phase 0, Step 8).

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
- **Policy check (2026-12-01):** Acceptable Use Policy (https://www.vultr.com/legal/use-policy/, last modified 2026-03-11) DMCA policy (https://www.vultr.com/legal/dmca/, last modified 2026-02-02) and Terms of Service (https://www.vultr.com/legal/tos/, last modified 2024-03-28) read.
  - **VPNs:** not mentioned, so not banned. Banned and relevant: "open proxies, open mail relays, or open recursive domain name servers" (§4) and "Host TOR exit nodes" (§7). Our VPN requires a key per device, so it isn't an open proxy; Unbound must never answer queries from the internet.
  - **End users:** we are responsible for them. "You also agree to require your end Users to comply with this AUP. If you violate the AUP or authorize or help others to do so (including your end Users), we may suspend or terminate." Our ToS (Phase 2b) must pass the AUP on to users.
  - **Reselling:** "You agree NOT to attempt to resell Vultr's products and/or access to the Services without our written permission." Unclear whether a paid VPN counts. Free access for friends (Phase 2a) is unlikely to; **get written permission from Vultr before Phase 2b**, or move paid users to another provider.
  - **Enforcement:** suspension or termination "with or without notice". Vultr cooperates with law enforcement and may disclose customer information, so a no-logs promise (Q9) covers only our systems, not Vultr's network. No abuse response deadline in the AUP; check the Terms of Service.
  - **Users' traffic:** infringing content (§1, §7), spam (§2) and port scanning (§7) by users count against us. Nodes block outgoing port 25; P2P/torrenting policy is decided with Q9.
  - **DMCA:** the takedown process is written for *hosted* material (notices name URLs; material is removed; counter-notices restore it). Torrent complaints against a VPN name an IP address and a time instead, so they will most likely arrive through the abuse process (Terms of Service), not this one.
    - **Repeat infringers:** "It is the firm policy of Vultr to terminate the account of repeat copyright infringers, when appropriate." No number is given. Users' infringement counts against our account (AUP), so repeated notices from one user could end the **whole account**, including the control plane while it shares the account (D-014).
    - **Service providers:** if the customer is itself a "Service Provider" under 17 U.S.C. § 512(k)(1) (a VPN routing others' traffic qualifies), Vultr asks complainants to send notices about its users to the customer's own designated DMCA agent. This is a request to complainants, not a guarantee: the IP's public abuse contact is still Vultr.
    - **Attribution:** all users share the node's IPv4 address (NAT, D-016), so a notice (IP + time) can't be traced to a user without connection logs. Whether to keep such logs, block P2P, or accept the risk is part of Q9.
  - **Terms of Service:**
    - **Termination:** "effective immediately" if "You or any of Your end users" breach the AUP or infringe IP rights (§9(b), §12.1(d)). Without cause: 30 days' notice (§9(a)). Termination ends access to everything, including data (§9(c), §9(e)).
    - **Response deadlines:** none stated. Forwarded DMCA notices about content under our control must be acted on "immediately"; "it is therefore in Your best interest to promptly respond" (§12.2(b)). Notices go to the account email and count as delivered even if that address no longer works (§4(c), §28).
    - **Service Provider duties (§12.2(a)):** a customer whose end users use "Internet space assigned to You" is a Service Provider; the examples include customers who "resell bandwidth as hosts to third parties". A VPN for other people most likely qualifies. Duties: tell Vultr every IP address we act as a Service Provider for; designate a DMCA agent under 17 U.S.C. § 512; publish a DMCA policy linked from our home page and give Vultr the link. Vultr then forwards notices to our agent. "Failure to maintain compliance with this section shall constitute a material breach."
    - **Reselling, again:** the license is "solely for your own internal business or individual purposes" (§5(a)) and forbids reselling "except as expressly permitted by Vultr" (§5(b)), yet §12.2 expects some customers to resell bandwidth. The terms contradict each other on paid use, so written permission is still needed before Phase 2b.
    - **One account only:** "You agree that you shall not have more than one Account at any given time" (§4(c)). A second Vultr account for the control plane is not allowed; isolation means a different provider.
    - **Liability:** we indemnify Vultr for claims arising from our use of the Services and from policy violations (§23); Vultr's liability is capped at 6 months of fees (§21). Claims caused by users fall on us personally, which supports the D-012 LLC question.
    - **Other:** backups are our responsibility (§16.1); bandwidth over the plan allowance is charged as overage (§16.4); SLA credits must be claimed within 3 days (§18).
  - **To do:**
    - Now: keep the Vultr account email one that is read daily.
    - Before Phase 2a: decide the P2P/torrenting rule for friends and family (Q9). Do the §12.2 Service Provider steps (register a DMCA agent with the US Copyright Office, publish a DMCA policy page, tell Vultr the node IPs and the policy link), since other people's traffic makes us a Service Provider.
    - Before Phase 2b: ask Vultr support in writing whether a paid VPN service is permitted; publish a repeat-infringer policy in our ToS; move the API and database to a different provider (not a second Vultr account, §4(c)) so a node suspension can't take down the control plane.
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

## D-017: Schema conventions

- **Status:** Accepted (2026-12-02)
- **Context:** the Phase 0 schema (IMPLEMENTATION.md, Phase 0, Step 3) is built for hundreds of users (D-012). Some choices in it aren't visible from the table list and get expensive to change once real devices and usage data exist.
- **Decision:**

  | Item | Choice |
  |---|---|
  | Revoking a device | Soft revoke: set `devices.revoked_at` and delete its `peer_assignments` row. The device row and its usage history stay |
  | "No limit" on a plan | `NULL` in `data_cap_bytes`, `speed_mbps` and `allowed_regions`; an empty region list is rejected |
  | Peer IPv6 address | Same host offset as the IPv4 address (`10.8.0.5` ↔ `fdcd:4e3c:591b:1::5`) |
  | Usage data | Raw cumulative WireGuard counters; usage is computed from deltas when read |
  | Integrity rules | Enforced in the database as well as in Go: non-overlapping node ranges, WireGuard key format, IP family and prefix length, one active subscription per user, unique active device names per user |
  | IDs | `bigint` identity columns |

- **Options and reasoning:**
  - **Revoking:** a hard delete is simpler but removes the device's usage. Once data caps are enforced, a user could reset their usage by revoking and re-adding a device. Deleting the assignment still frees the IP immediately. Cost: "active device" queries must filter `revoked_at IS NULL`.
  - **NULL = unlimited:** one rule for every limit instead of sentinel values (`0`, `-1`, a list of every region). An empty region list could mean "none" or "all", so it isn't allowed.
  - **Mirrored IPv6 offset:** IPv4 is the scarce range, and a `/64` fits any offset, so only IPv4 needs a free-address search and the IPv6 unique constraint can't fail on its own. Address pairs are easy to match in `wg show`, and it matches the Step 1 hand setup.
  - **Raw counters:** counters reset to 0 when a peer or the interface is recreated. If the agent stored deltas, a restart, lost sample or agent bug would silently corrupt the data. Raw values keep the reset handling in one place in the API, where it can be fixed and re-run over old samples. Cost: about 29k rows/day at 10 devices every 30 s, so add retention or roll-ups before hundreds of users.
  - **Database constraints:** the API validates first for clear errors; the constraints catch bugs and manual edits. Overlapping node ranges would hand out duplicate IPs, and a malformed key would make `wgctrl` reject it on the node.
  - **IDs:** UUIDs hide row counts and can't be guessed, which matters once user-facing routes expose IDs. In Phase 0 only the admin sees IDs, and short integers are easier to type in `vpnctl device revoke <id>`.
- **Revisit when:** user-facing routes expose IDs (Phase 2a); data caps are enforced (usage roll-ups and retention); a transport other than WireGuard is added (the key check is WireGuard-specific, D-009); a second node is added (`POST /v1/agent/usage` looks keys up across all devices, so a node could report usage for another node's devices. Restricting it to the node's own devices means keeping released assignments, e.g. a `released_at` column instead of deleting the row on revoke).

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
| Q9 | Logging/privacy policy and jurisdiction? | Open. Affects D-006. Must also settle P2P/torrenting and whether copyright notices can be traced to a user (D-014 policy check) |
| Q10 | Own client apps, or official WireGuard apps first? | **Answered:** official WireGuard apps first (D-015) |
| Q11 | Buy or build? | Answered by D-001 (build) |
