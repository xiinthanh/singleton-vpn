package wg

import (
	"net"
	"net/netip"
	"slices"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// Plan returns the peer changes that turn current (read from the interface)
// into desired (from the API), for a ConfigureDevice call with ReplacePeers
// left false, so peers that don't change keep their sessions (IMPLEMENTATION.md,
// Step 5). Removals and updates come first, in the order of current, then
// additions in the order of desired.
//
// Only AllowedIPs are compared: endpoints, keepalives and handshakes belong
// to the client side. Peers the API doesn't list, including ones added by hand
// with `wg set`, are removed.
//
// Desired peers whose public key doesn't parse are left out of the plan and
// returned in invalid, so one bad row can't stop every other change. If such a
// peer is on the interface it is removed, like any peer the API doesn't list.
func Plan(desired []agentapi.Peer, current []wgtypes.Peer) (changes []wgtypes.PeerConfig, invalid []string) {
	want := make(map[wgtypes.Key][]netip.Prefix, len(desired))
	order := make([]wgtypes.Key, 0, len(desired))
	for _, p := range desired {
		k, err := wgtypes.ParseKey(p.PublicKey)
		if err != nil {
			invalid = append(invalid, p.PublicKey)
			continue
		}
		if _, dup := want[k]; !dup {
			order = append(order, k)
		}
		want[k] = normalize(p.AllowedIPs)
	}

	have := make(map[wgtypes.Key]bool, len(current))
	for _, c := range current {
		have[c.PublicKey] = true
		ips, ok := want[c.PublicKey]
		switch {
		case !ok:
			changes = append(changes, wgtypes.PeerConfig{PublicKey: c.PublicKey, Remove: true})
		case !slices.Equal(ips, normalize(fromIPNets(c.AllowedIPs))):
			changes = append(changes, setPeer(c.PublicKey, ips))
		}
	}
	for _, k := range order {
		if !have[k] {
			changes = append(changes, setPeer(k, want[k]))
		}
	}
	return changes, invalid
}

// setPeer adds the peer, or replaces its AllowedIPs if it already exists.
func setPeer(k wgtypes.Key, ips []netip.Prefix) wgtypes.PeerConfig {
	return wgtypes.PeerConfig{PublicKey: k, ReplaceAllowedIPs: true, AllowedIPs: toIPNets(ips)}
}

// normalize returns a sorted, de-duplicated copy with IPv4-mapped IPv6
// addresses turned back into IPv4, so two lists compare equal regardless of
// the order the kernel or the API returned them in.
func normalize(ps []netip.Prefix) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(ps))
	for _, p := range ps {
		a := p.Addr()
		bits := p.Bits()
		if a.Is4In6() && bits >= 96 {
			a = a.Unmap()
			bits -= 96
		}
		out = append(out, netip.PrefixFrom(a, bits).Masked())
	}
	slices.SortFunc(out, netip.Prefix.Compare)
	return slices.Compact(out)
}

func fromIPNets(ns []net.IPNet) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(ns))
	for _, n := range ns {
		a, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ones, _ := n.Mask.Size()
		if a.Is4In6() && len(n.Mask) == net.IPv4len {
			a = a.Unmap() // 16-byte IP with a 4-byte mask: the bits are IPv4 bits
		}
		out = append(out, netip.PrefixFrom(a, ones))
	}
	return out
}

func toIPNets(ps []netip.Prefix) []net.IPNet {
	out := make([]net.IPNet, 0, len(ps))
	for _, p := range ps {
		a := p.Addr()
		out = append(out, net.IPNet{IP: a.AsSlice(), Mask: net.CIDRMask(p.Bits(), a.BitLen())})
	}
	return out
}
