# Implementation Plan

Goal (from [GOAL.md](GOAL.md)): a VPN for personal use, with a clear path to a production service where many users can sign up on different subscription plans.

Decisions and answers to the questions below are tracked in [DECISION.md](DECISION.md).

---

## 1. Questions to answer first

**Who uses it and why**

1. ~~**What is the VPN for?**~~ **Answered:** public Wi-Fi privacy and geo-unblocking only. Censorship circumvention and remote access are out of scope (DECISION.md D-008).
2. ~~**Where will users be, and which countries or streaming services should they appear in?**~~ **Answered:** United States, with US East + US West nodes (D-011).
3. **Which client platforms, in what order?** Windows, macOS, Linux, Android, iOS, routers?

**How far it should scale**

4. ~~**What does "production" mean in numbers?**~~ **Answered:** design for hundreds of paying users, build for tens of friends and family first (D-012).
5. **What should the plans differ on?** Device count, data cap, speed, server regions, dedicated IP, or something else?
6. **Who handles payments?** Stripe, Paddle (which acts as merchant of record and handles VAT for you), app-store in-app purchases, or crypto? iOS and Android apps that sell subscriptions in the app have to use IAP.

**Constraints**

7. ~~**Which stack do you know or prefer?**~~ **Answered:** Go (D-013).
8. ~~**Budget and hosting?**~~ **Answered:** one small Vultr VPS at first (D-014).
9. **What logging and privacy policy will you have, and in which jurisdiction?** A "no-logs" promise shapes the design. So does abuse handling (DMCA notices, spam), which arrives as soon as strangers use your IPs.
10. ~~**Do you want your own client apps, or are the official WireGuard apps fine at first?**~~ **Answered:** official WireGuard apps first (D-015).
11. **Buy or build?** Is reselling or white-labelling an existing VPN provider acceptable, or must you run the infrastructure yourself?

---

## 2. Approaches

### A. Use off-the-shelf tools for personal use, rebuild later
Examples: wg-easy, Algo, Outline, PiVPN on one VPS.
- **Pros:** works in about an hour, very little code, secure defaults.
- **Cons:** no multi-tenancy, no billing, no path to more servers. You throw it all away when you scale, so the "clear plan to scale" is really "start over".

### B. WireGuard for traffic, plus your own control plane from day 1 ⭐
You build two pieces:
- an **API and database** that owns users, devices, plans and servers;
- a small **node agent** on each server that applies the WireGuard peers the API says should exist.

WireGuard itself does the actual tunnelling.
- **Pros:**
  - You write the part that matters for the business (accounts, plans, server fleet).
  - The fast, audited part (the WireGuard kernel module) is reused rather than written.
  - Personal use is just "one user, one server", so the same system scales by adding rows and servers.
  - The official WireGuard apps work as clients right away.
- **Cons:**
  - More upfront work than A, roughly a few weekends for a minimal version.
  - WireGuard ties each key to a fixed internal IP, so a strict no-logs design takes some care.
  - Plain WireGuard is easy to detect and block. That's acceptable, since censorship is out of scope (D-008).

### C. OpenVPN or IPsec/IKEv2 instead of WireGuard
- **Pros:** OpenVPN on TCP/443 gets through some restrictive networks; IKEv2 is built into iOS, macOS and Windows.
- **Cons:** slower, more complex to configure, and the PKI and certificate management is heavier. There is no reason to choose it unless a platform requirement forces it.

### D. Mesh overlay (Headscale, NetBird, Tailscale)
- **Pros:** excellent for reaching your own devices, with NAT traversal and SSO built in.
- **Cons:** built for private networks, not for "send my internet traffic through server X". Exit-node, billing and per-plan features don't fit well, and it isn't a consumer VPN product.

### E. White-label or reseller (an existing provider's API)
- **Pros:** no servers to run, many regions immediately, and someone else deals with abuse.
- **Cons:** thin margins, you depend on the vendor, you can't control privacy, and there's little left to build or learn.

### F. Write your own tunnel protocol
- **Cons:** security risk, a huge amount of work, and no benefit. Don't do this.

---

## 3. Recommended approach: B, built in phases

The core idea: **build it multi-tenant from the start but run it as a single user.** The database tables and the API-to-agent contract are the same for 1 user and for 10,000, so scaling means adding servers and features, not rewriting.

### Architecture
```
 Clients (official WireGuard apps → later your own apps)
        │  WireGuard UDP (IPv4 + IPv6, DNS via node)
        ▼
 VPN nodes (Linux + kernel WireGuard + DNS resolver + node-agent)
        ▲  pull desired state / push usage stats (mTLS, HTTPS)
        │
 Control plane API  ──  PostgreSQL
   (auth, users, devices, plans, subscriptions, nodes, IP allocation)
        │
 Web dashboard  ·  Billing webhooks (Stripe/Paddle)
```

### Main design decisions
- **Agents pull their state.** Each node agent regularly asks the API for its list of peers and makes WireGuard match it (`wgctrl` in Go). Pulling works through NAT, is safe to repeat, and keeps nodes stateless: a rebuilt node simply catches up.
- **Client devices generate their own private keys.** The server only ever stores public keys.
- **WireGuard only (D-009).** No stealth transports. Devices keep a `transport` column (always `wireguard`) as a cheap hedge, but nothing else is built for other transports.
- **No leaks (D-010).** Each node runs a DNS resolver that doesn't log queries and is pushed to clients, and IPv6 is routed through the tunnel. Either leak would reveal the user's real location. Custom clients add a kill switch.
- **IPs matter for geo-unblocking (D-006).** Start with datacenter VPSs, test which streaming services they unblock, and add ISP-registered IPs per region only where needed. Monitor for flagged IPs.
- **Plans are enforced on the nodes:**

  | Plan feature | How it's enforced |
  |---|---|
  | Device limit | Maximum number of peers per user |
  | Regions | Which nodes a plan is allowed to use |
  | Expiry | The API stops including that user's peers, and the agent removes them |
  | Data cap | WireGuard's per-peer transfer counters, reported by the agent |
  | Speed tier | `tc` traffic shaping per peer IP |

- **Stack:**
  - Go for the API, the node agent and the admin CLI (`vpnctl`), in one module (D-013).
  - PostgreSQL (`pgx` + `sqlc` + `goose`), WireGuard via `wgctrl`.
  - Vultr for hosting (D-014). Docker Compose for API + Postgres, the agent as a systemd service; Terraform or Ansible later to set up new nodes.

### Phases
| Phase | Scope | Done when |
|---|---|---|
| **0. Personal MVP** | 1 small Vultr US VPS with IPv4 + IPv6, running API + Postgres + agent together but as separate processes (D-014); kernel WireGuard, DNS resolver on the node, minimal API with the full multi-tenant schema, `vpnctl` to add a device, export the config and show a QR code for the official WireGuard apps (D-015) | Your phone and laptop tunnel through your VPS and pass DNS and IPv6 leak tests |
| **1. Multiple regions + geo-unblocking** | US East + US West nodes (D-011), a node registry, health checks, IP allocation per node, mTLS between agents and the API, metrics (Prometheus/Grafana); test US streaming services (Netflix US, Hulu, Max, Peacock, Disney+), add ISP-registered US IPs where datacenter IPs are blocked (D-006), automated checks that detect when an IP gets flagged | You add a node with one command, pick a region per device, and the target streaming services work from each region |
| **2a. Multi-user (tens)** | Sign-up with invite codes, login, web dashboard, admin-granted plans, quota enforcement, usage pages | Friends and family can join, add devices and get cut off when their access expires |
| **2b. Billing (hundreds, deferred, D-012)** | Stripe/Paddle webhooks driving subscription state through the billing boundary, refunds, tax; ToS, privacy policy, DMCA process, LLC decision **before** accepting strangers | A stranger can pay, add devices and get cut off when the subscription expires |
| **3. Own clients (deferred, D-015)** | Apps on the official WireGuard libraries (D-005): Android (wireguard-android), iOS/macOS (WireGuardKit + NetworkExtension), Windows (wireguard-nt), desktop UI (Tauri); log in, pick a country, connect with one tap, kill switch, auto-connect on untrusted Wi-Fi | Users never handle config files |
| **4. Hardening for production** | Privacy policy and terms, abuse handling, rate limiting, backups, incident runbooks, minimal logging (no traffic or DNS logs; rotate or recycle peer IP assignments), keeping streaming IPs working long term | Ready for public launch |

### Why this is the best fit
- You get a working personal VPN in Phase 0 with little more effort than approach A.
- None of it is thrown away later. That is exactly what "a clear plan to scale" asks for.
- The risky, security-critical part (the tunnel) is WireGuard, which is audited and fast. Your own code handles business logic, where mistakes don't expose traffic.
- Each phase is something you can actually use, so you can stop at any phase and still have something that works.

### What would change the recommendation
- If censorship or remote access come back into scope, revisit D-004 and D-007 (kept in DECISION.md for reference).
- If streaming services block datacenter IPs everywhere you need, the cost of ISP or residential IPs may make approach E (white-label) cheaper for geo-unblocking.
- If you want a business without running infrastructure, approach E is the shortcut.

---

## Next step
Phase 0 is broken into concrete steps in [IMPLEMENTATION.md](IMPLEMENTATION.md). The remaining questions (3, 5, 6, 9) don't block Phase 0; answer them before Phase 2.
