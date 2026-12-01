# VPN node setup

How to turn a fresh Ubuntu 24.04 VPS into a VPN node. This is the manual version of Phase 0, Step 1 in [IMPLEMENTATION.md](../../IMPLEMENTATION.md); Phase 1 turns it into a one-command setup. Decisions are in [DECISION.md](../../DECISION.md).

Tested on node 1 (Vultr, 2026-12-01): leak tests passed (D-010).

## Files

| File | Installed at | Purpose |
|---|---|---|
| [00-hardening.conf](00-hardening.conf) | `/etc/ssh/sshd_config.d/00-hardening.conf` | Key-only SSH, no root login |
| [99-vpn.conf](99-vpn.conf) | `/etc/sysctl.d/99-vpn.conf` | Packet forwarding |
| [vpn.nft](vpn.nft) | `/etc/nftables.d/vpn.nft` | Port 443 → 51820 redirect, NAT, port 25 block |
| [vpn-nft.service](vpn-nft.service) | `/etc/systemd/system/vpn-nft.service` | Loads `vpn.nft` at boot |
| [wg0.conf](wg0.conf) | `/etc/wireguard/wg0.conf` | WireGuard interface, no peers |
| [unbound-vpn.conf](unbound-vpn.conf) | `/etc/unbound/unbound.conf.d/vpn.conf` | DNS resolver for VPN clients |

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
Peers added with `wg set` are lost when `wg-quick@wg0` restarts or the node reboots; the agent re-adds peers automatically once it exists.

Then run the leak tests: ipleak.net, dnsleaktest.com (extended) and test-ipv6.com must show only the node's addresses.

## Troubleshooting

| Symptom | Check |
|---|---|
| No handshake | Keys match on both sides; `ufw status` has `51820/udp`; `nft list table inet vpn_nat` has the redirect; try port 51820 directly |
| Handshake, no internet | `ip_forward` = 1; ufw route rule `wg0 → enp1s0`; masquerade uses the right interface |
| IPs work, names don't | ufw `53 on wg0`; `systemctl status unbound` |
| IPv4 works, IPv6 doesn't | `ping -6` from the node; IPv6 forwarding = 1; `ip6 ... masquerade` loaded |
