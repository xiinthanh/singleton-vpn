# VPN node setup

How to turn a fresh Ubuntu 24.04 VPS into a VPN node. This is the manual version of Phase 0, Step 1 in [IMPLEMENTATION.md](../../IMPLEMENTATION.md), plus installing the node agent from Step 5; Phase 1 turns it into a one-command setup. Decisions are in [DECISION.md](../../DECISION.md).

Tested on node 1 (Vultr, 2026-12-01): leak tests passed (D-010). Node agent tested on node 1 on 2026-12-20 (section 11).

## Files

| File | Installed at | Purpose |
|---|---|---|
| [00-hardening.conf](00-hardening.conf) | `/etc/ssh/sshd_config.d/00-hardening.conf` | Key-only SSH, no root login |
| [99-vpn.conf](99-vpn.conf) | `/etc/sysctl.d/99-vpn.conf` | Packet forwarding |
| [vpn.nft](vpn.nft) | `/etc/nftables.d/vpn.nft` | Port 443 → 51820 redirect, NAT, port 25 block |
| [vpn-nft.service](vpn-nft.service) | `/etc/systemd/system/vpn-nft.service` | Loads `vpn.nft` at boot |
| [wg0.conf](wg0.conf) | `/etc/wireguard/wg0.conf` | WireGuard interface, no peers |
| [unbound-vpn.conf](unbound-vpn.conf) | `/etc/unbound/unbound.conf.d/vpn.conf` | DNS resolver for VPN clients |
| [vpn-agent.service](vpn-agent.service) | `/etc/systemd/system/vpn-agent.service` | Node agent: syncs peers from the API every 30s |
| [agent.env.example](agent.env.example) | `/etc/vpn-agent/agent.env` | Agent settings; you add the token on the node |

No file here contains a secret. The server's private key is generated on the node and never leaves it (keep a copy in the password manager, D-016).

## Values that change per node

| Value | Node 1 | Node *N* | Files |
|---|---|---|---|
| Internet interface | `enp1s0` | from `ip -br a` | `vpn.nft`, ufw commands, (`99-vpn.conf`) |
| Tunnel IPv4 | `10.8.0.1/22` | first address of the *N*-th `/22` in `10.8.0.0/16` | `wg0.conf`, `unbound-vpn.conf` |
| Tunnel IPv6 | `fdcd:4e3c:591b:1::1/64` | `fdcd:4e3c:591b:N::1/64` | `wg0.conf`, `unbound-vpn.conf` |

## Setup

### 0. Create the server

Vultr Cloud Compute, Shared CPU, Regular Performance; the cheapest plan with **1 GB RAM and an IPv4 address**; Ubuntu 24.04; **IPv6 enabled**; public IP (not behind a NAT gateway); your SSH key added. Record IPv4, IPv6 and the IPv6 /64 in the password manager.

### 1. Copy this folder to the server

From your computer, in the repo root:
```powershell
scp -r deploy/node root@<server IPv4>:~/node
```
(After step 3, use the admin user instead of root.)

### 2. Update the system

```bash
apt update && apt full-upgrade -y
[ -f /var/run/reboot-required ] && reboot
```
If asked whether to replace locally modified files (for example PAM), keep the local version.

### 3. Admin user and SSH hardening

```bash
adduser vpnadmin                 # sudo password: store it in the password manager
usermod -aG sudo vpnadmin
rsync --archive --chown=vpnadmin:vpnadmin ~/.ssh /home/vpnadmin
```
**Keep this session open.** From a second terminal, confirm `ssh vpnadmin@<server IPv4>` logs in without a password prompt and `sudo whoami` prints `root`. Then:
```bash
install -m 644 ~/node/00-hardening.conf /etc/ssh/sshd_config.d/00-hardening.conf
sshd -t && systemctl restart ssh
sshd -T | grep -E 'permitrootlogin|passwordauthentication|kbdinteractive'   # all "no"
```
From a new terminal: `ssh vpnadmin@...` works, `ssh root@...` is refused. Move the folder: `mv ~/node /home/vpnadmin/ && chown -R vpnadmin:vpnadmin /home/vpnadmin/node`.

All remaining commands run as `vpnadmin` from `~/node`.

### 4. Automatic security updates

```bash
sudo apt install -y unattended-upgrades
sudo dpkg-reconfigure -plow unattended-upgrades          # Yes
sudo nano /etc/apt/apt.conf.d/50unattended-upgrades
```
Uncomment and set:
```
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "04:00";
```
Check: `sudo unattended-upgrade --dry-run --debug 2>&1 | tail -n 20`. Everything below is enabled at boot, so the node recovers by itself after these reboots.

### 5. Forwarding

```bash
sudo install -m 644 99-vpn.conf /etc/sysctl.d/99-vpn.conf
sudo sysctl --system
sysctl net.ipv4.ip_forward net.ipv6.conf.all.forwarding  # both 1
ip -6 route show default                                 # still present; check again after an hour
```

### 6. Firewall (ufw)

```bash
sudo ufw allow OpenSSH                       # before enabling, if ufw was inactive
sudo ufw enable
sudo ufw allow 51820/udp                     # WireGuard (443 is redirected to it)
sudo ufw route allow in on wg0 out on enp1s0 # tunnel → internet
sudo ufw allow in on wg0 to any port 53      # DNS from clients to Unbound
sudo ufw status verbose                      # each rule also listed as (v6)
```

### 7. NAT and filter rules

Edit the interface name in `vpn.nft` if it isn't `enp1s0`, then:
```bash
sudo mkdir -p /etc/nftables.d
sudo install -m 644 vpn.nft /etc/nftables.d/vpn.nft
sudo nft -c -f /etc/nftables.d/vpn.nft       # no output = OK
sudo install -m 644 vpn-nft.service /etc/systemd/system/vpn-nft.service
sudo systemctl daemon-reload
sudo systemctl enable --now vpn-nft
sudo nft list tables                         # includes inet vpn_nat and inet vpn_filter
```

### 8. WireGuard

Edit `Address` in `wg0.conf` for this node, then:
```bash
sudo apt install -y wireguard-tools
sudo sh -c 'umask 077; wg genkey > /etc/wireguard/server.key'
sudo sh -c 'wg pubkey < /etc/wireguard/server.key > /etc/wireguard/server.pub'
sudo install -m 600 wg0.conf /etc/wireguard/wg0.conf
sudo systemctl enable --now wg-quick@wg0
sudo wg show wg0                             # public key matches server.pub; no peers
ip route show dev wg0                        # 10.8.0.0/22 ... src 10.8.0.1
```
Save `server.pub` and `server.key` in the password manager (key as a hidden field). Reusing the key on a rebuilt node keeps existing client configs working.

### 9. Unbound

Edit the addresses in `unbound-vpn.conf` for this node, then:
```bash
sudo apt install -y unbound
sudo install -m 644 unbound-vpn.conf /etc/unbound/unbound.conf.d/vpn.conf
sudo unbound-checkconf
sudo systemctl restart unbound
sudo ss -lunp | grep ':53 '                  # only tunnel addresses and 127.0.0.53/54
dig @10.8.0.1 example.com +short             # an address
dig @10.8.0.1 dnssec-failed.org | grep status    # SERVFAIL
dig @10.8.0.1 example.com +dnssec | grep flags   # includes "ad"
```

### 10. Reboot test

```bash
sudo reboot
```
After logging back in, all of these still hold: `sudo ufw status`, `sudo nft list tables`, `sysctl net.ipv4.ip_forward`, `ip -br a show wg0`, `systemctl status unbound`.

### 11. Node agent

The agent (IMPLEMENTATION.md, Step 5) needs the API reachable at `API_URL` and this node registered in it. Until the API is deployed on the node (Step 7), run it on your computer and forward it to the node:
```powershell
. ./scripts/env.ps1; go run ./cmd/api                  # terminal 1
ssh -N -o ExitOnForwardFailure=yes -o ServerAliveInterval=15 -R 8080:127.0.0.1:8080 vpnadmin@<server IPv4>   # terminal 2
```
The node then sees the API at `127.0.0.1:8080`, the same address it will have after Step 7. Run node commands in a separate, plain `ssh` session. About the forwarding session:
- `-N` opens no shell; stop it with **Ctrl+C**. A shell session with forwarding hangs on `exit`, because the agent keeps its connection to the API open (`Enter ~ .` force-closes it).
- **Turning on the VPN on the same computer breaks it:** the SSH connection moves into the tunnel with a new source address, and the old one dies. Stop the forwarding *before* activating the VPN, then start it again; it then runs through the VPN, which works.
- If a connection died anyway, the node may keep the old `sshd` holding port 8080 for a while, and `ExitOnForwardFailure` makes the new forwarding exit with `remote port forwarding failed`. Find it with `sudo ss -ltnp 'sport = :8080'`, check its start time with `ps -o pid,lstart,cmd -p <pid>`, and `sudo kill` it.
- While the forwarding is down the agent keeps the last peer list, so changes made in the API (new or revoked devices) reach the node only once it's back.

**Register the node** (once; `vpnctl node add` replaces this in Step 6). From your computer, with `ADMIN_TOKEN` loaded:
```powershell
$body = @{
  name = "us-1"; region = "us-central"
  public_ip4 = "<server IPv4>"; public_ip6 = "<server IPv6>"
  wg_public_key = "<server.pub>"
  ipv4_cidr = "10.8.0.0/22"; ipv6_cidr = "fdcd:4e3c:591b:1::/64"
} | ConvertTo-Json
Invoke-RestMethod -Method Post http://127.0.0.1:8080/v1/admin/nodes `
  -Headers @{ Authorization = "Bearer $env:ADMIN_TOKEN" } -ContentType application/json -Body $body
```
The response contains `agent_token`, shown only this once; the API stores only its hash. Save it in the password manager. Afterwards the only other copy is `/etc/vpn-agent/agent.env` on the node, and there is no route to issue a new one yet.

**Build and copy** (from the repo root):
```powershell
$env:GOOS = "linux"; $env:GOARCH = "amd64"; go build -o bin/vpn-agent ./cmd/agent; Remove-Item Env:GOOS, Env:GOARCH
scp bin/vpn-agent deploy/node/vpn-agent.service deploy/node/agent.env.example vpnadmin@<server IPv4>:~/node/
```

**Install** (on the node, in `~/node`):
```bash
sudo install -m 755 vpn-agent /usr/local/bin/vpn-agent
sudo install -d -m 700 /etc/vpn-agent
sudo install -m 600 agent.env.example /etc/vpn-agent/agent.env
sudo nano /etc/vpn-agent/agent.env                     # set AGENT_TOKEN
sudo install -m 644 vpn-agent.service /etc/systemd/system/vpn-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now vpn-agent
journalctl -u vpn-agent -f                             # "agent started", no errors
```

**Check:**
```bash
ps -o user,cmd -C vpn-agent                            # user vpn-agent, not root
sudo cat /var/lib/vpn-agent/state.json                 # this node's peers from the API
sudo wg show wg0                                       # the same peers
systemd-analyze security vpn-agent                     # node 1: 1.7 OK
```
Each of these shows in `journalctl -u vpn-agent -f` within 30 seconds (all passed on node 1, 2026-12-20):
- Add a device through the API: it appears in `wg show wg0`, log `peers changed added=1`. Usage rows appear in `usage_samples` every 30 seconds, with growing counters once traffic flows.
- Stop the forwarding: `api unreachable, using last known peers`, once, and the peers stay. `sudo systemctl restart vpn-agent` logs `loaded saved state`; the peers still stay.
- Start the forwarding again: `api reachable again`.
- `sudo systemctl restart wg-quick@wg0`: the peers are gone for a moment, then `added=…` puts them back.
- `sudo wg set wg0 peer "$(wg genkey | wg pubkey)" allowed-ips 10.8.0.99/32`: `removed=1`.
- Revoke the device through the API: `removed=1`, and that device's tunnel stops passing traffic (the app still shows it as active).

**Kernel test** (optional; runs the peer sync against a scratch interface, never `wg0`). Build it on your computer with `$env:GOOS = "linux"; $env:GOARCH = "amd64"; go test -c -o bin/wg.test ./internal/wg`, copy it to `~/node`, then on the node:
```bash
chmod +x wg.test                                       # scp from Windows drops the executable bit
sudo ip link add wgtest type wireguard
sudo WG_TEST_INTERFACE=wgtest ./wg.test -test.run Kernel -test.v   # --- PASS: TestKernel
sudo ip link del wgtest
```

Updating the agent later: copy the new binary, `sudo install -m 755 vpn-agent /usr/local/bin/vpn-agent`, `sudo systemctl restart vpn-agent`. Tunnels stay up during the restart.

## Testing with a client (before the agent exists)

Create a tunnel in the official WireGuard app (it generates the device's keys), then add it on the node:
```bash
sudo wg set wg0 peer <device public key> allowed-ips 10.8.0.2/32,fdcd:4e3c:591b:1::2/128
```
Client config (node 1):
```ini
[Interface]
PrivateKey = (generated by the app)
Address = 10.8.0.2/32, fdcd:4e3c:591b:1::2/128
DNS = 10.8.0.1, fdcd:4e3c:591b:1::1

[Peer]
PublicKey = <server.pub>
Endpoint = <server IPv4>:443
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25
```
Peers added with `wg set` are lost when `wg-quick@wg0` restarts or the node reboots. **Once the agent runs, it also removes them within 30 seconds**, because the agent owns the peer list: stop it first (`sudo systemctl stop vpn-agent`) to test this way, or add the device through the API instead.

Then run the leak tests: ipleak.net, dnsleaktest.com (extended) and test-ipv6.com must show only the node's addresses.

## Troubleshooting

| Symptom | Check |
|---|---|
| No handshake | Keys match on both sides; `ufw status` has `51820/udp`; `nft list table inet vpn_nat` has the redirect; try port 51820 directly |
| Handshake, no internet | `ip_forward` = 1; ufw route rule `wg0 → enp1s0`; masquerade uses the right interface |
| IPs work, names don't | ufw `53 on wg0`; `systemctl status unbound` |
| IPv4 works, IPv6 doesn't | `ping -6` from the node; IPv6 forwarding = 1; `ip6 ... masquerade` loaded |
| Agent: `api: 401` | `AGENT_TOKEN` in `/etc/vpn-agent/agent.env` matches the token from registering the node |
| Agent: `api unreachable` at start | API running; for now the `ssh -R` tunnel is open (`curl http://127.0.0.1:8080/healthz` on the node) |
| Agent: `read wg0: ... file does not exist` | `systemctl status wg-quick@wg0` |
| Agent: `operation not permitted` | The unit is the one from this folder (`AmbientCapabilities=CAP_NET_ADMIN`); `systemctl cat vpn-agent` |
| Peer added by hand disappears | Expected: the agent removes peers the API doesn't list |
