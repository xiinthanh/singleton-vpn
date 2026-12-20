package wg

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// key returns a fixed, valid key whose bytes are all b.
func key(b byte) wgtypes.Key {
	var k wgtypes.Key
	for i := range k {
		k[i] = b
	}
	return k
}

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func want(k wgtypes.Key, ips ...string) agentapi.Peer {
	return agentapi.Peer{PublicKey: k.String(), AllowedIPs: prefixes(ips...)}
}

func have(k wgtypes.Key, ips ...string) wgtypes.Peer {
	return wgtypes.Peer{PublicKey: k, AllowedIPs: toIPNets(prefixes(ips...))}
}

// change is a PeerConfig reduced to what Plan sets, in a comparable form.
type change struct {
	key    wgtypes.Key
	remove bool
	ips    string // AllowedIPs joined with ",", empty for removals
}

func set(k wgtypes.Key, ips string) change { return change{key: k, ips: ips} }
func del(k wgtypes.Key) change             { return change{key: k, remove: true} }

func summarize(t *testing.T, cs []wgtypes.PeerConfig) []change {
	t.Helper()
	out := make([]change, 0, len(cs))
	for _, c := range cs {
		if c.UpdateOnly || c.PresharedKey != nil || c.Endpoint != nil || c.PersistentKeepaliveInterval != nil {
			t.Errorf("peer %s: Plan must only set the key, Remove and AllowedIPs: %+v", c.PublicKey, c)
		}
		if c.Remove {
			if c.ReplaceAllowedIPs || len(c.AllowedIPs) > 0 {
				t.Errorf("peer %s: removal also sets AllowedIPs", c.PublicKey)
			}
			out = append(out, del(c.PublicKey))
			continue
		}
		if !c.ReplaceAllowedIPs {
			t.Errorf("peer %s: ReplaceAllowedIPs is false, so old addresses would be kept", c.PublicKey)
		}
		ips := ""
		for i, n := range c.AllowedIPs {
			if i > 0 {
				ips += ","
			}
			ips += n.String()
		}
		out = append(out, set(c.PublicKey, ips))
	}
	return out
}

func TestPlan(t *testing.T) {
	a, b, c := key(1), key(2), key(3)

	tests := []struct {
		name    string
		desired []agentapi.Peer
		current []wgtypes.Peer
		want    []change
	}{
		{
			name: "both empty",
		},
		{
			name:    "nothing changed",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
		},
		{
			name:    "same addresses in a different order",
			desired: []agentapi.Peer{want(a, "fdcd:4e3c:591b:1::2/128", "10.8.0.2/32")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
		},
		{
			name:    "add to an empty interface",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
			want:    []change{set(a, "10.8.0.2/32,fdcd:4e3c:591b:1::2/128")},
		},
		{
			name:    "add next to an existing peer",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32"), want(b, "10.8.0.3/32")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32")},
			want:    []change{set(b, "10.8.0.3/32")},
		},
		{
			name:    "remove a peer the API no longer lists",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32"), have(b, "10.8.0.3/32")},
			want:    []change{del(b)},
		},
		{
			name:    "empty desired list removes every peer",
			desired: []agentapi.Peer{},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32"), have(b, "10.8.0.3/32")},
			want:    []change{del(a), del(b)},
		},
		{
			name:    "changed address replaces AllowedIPs",
			desired: []agentapi.Peer{want(a, "10.8.0.5/32", "fdcd:4e3c:591b:1::5/128")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
			want:    []change{set(a, "10.8.0.5/32,fdcd:4e3c:591b:1::5/128")},
		},
		{
			name:    "missing IPv6 address is added back",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32")},
			want:    []change{set(a, "10.8.0.2/32,fdcd:4e3c:591b:1::2/128")},
		},
		{
			name:    "peer with no AllowedIPs gets them",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32")},
			current: []wgtypes.Peer{have(a)},
			want:    []change{set(a, "10.8.0.2/32")},
		},
		{
			name:    "removals and updates first, then additions in desired order",
			desired: []agentapi.Peer{want(c, "10.8.0.4/32"), want(a, "10.8.0.9/32")},
			current: []wgtypes.Peer{have(a, "10.8.0.2/32"), have(b, "10.8.0.3/32")},
			want:    []change{set(a, "10.8.0.9/32"), del(b), set(c, "10.8.0.4/32")},
		},
		{
			name:    "duplicate desired key is added once",
			desired: []agentapi.Peer{want(a, "10.8.0.2/32"), want(a, "10.8.0.2/32")},
			want:    []change{set(a, "10.8.0.2/32")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, invalid := Plan(tt.desired, tt.current)
			if len(invalid) > 0 {
				t.Errorf("invalid = %v, want none", invalid)
			}
			if g := summarize(t, got); !slices.Equal(g, tt.want) {
				t.Errorf("changes:\n got  %v\n want %v", g, tt.want)
			}
		})
	}
}

func TestPlanInvalidKey(t *testing.T) {
	a, b := key(1), key(2)
	desired := []agentapi.Peer{
		{PublicKey: "not-a-key", AllowedIPs: prefixes("10.8.0.9/32")},
		want(a, "10.8.0.2/32"),
	}
	current := []wgtypes.Peer{have(b, "10.8.0.3/32")}

	got, invalid := Plan(desired, current)

	if !slices.Equal(invalid, []string{"not-a-key"}) {
		t.Errorf("invalid = %v, want [not-a-key]", invalid)
	}
	// The bad row doesn't stop the other changes.
	if g, w := summarize(t, got), []change{del(b), set(a, "10.8.0.2/32")}; !slices.Equal(g, w) {
		t.Errorf("changes:\n got  %v\n want %v", g, w)
	}
}

// The kernel can hand back IPv4 addresses as 16-byte slices; they must still
// match the IPv4 prefixes from the API.
func TestPlanSixteenByteIPv4FromKernel(t *testing.T) {
	a := key(1)
	current := []wgtypes.Peer{{
		PublicKey: a,
		AllowedIPs: []net.IPNet{
			{IP: net.ParseIP("10.8.0.2"), Mask: net.CIDRMask(32, 32)}, // ParseIP returns 16 bytes
			{IP: net.ParseIP("fdcd:4e3c:591b:1::2"), Mask: net.CIDRMask(128, 128)},
		},
	}}

	got, _ := Plan([]agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")}, current)
	if len(got) != 0 {
		t.Errorf("changes = %v, want none", summarize(t, got))
	}
}

func TestIPNetRoundTrip(t *testing.T) {
	in := prefixes("10.8.0.2/32", "fdcd:4e3c:591b:1::2/128", "10.8.0.0/22")
	if got := fromIPNets(toIPNets(in)); !slices.Equal(got, in) {
		t.Errorf("round trip = %v, want %v", got, in)
	}
}
