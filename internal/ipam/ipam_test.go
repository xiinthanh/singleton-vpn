package ipam

import (
	"errors"
	"net/netip"
	"testing"
)

// Node 1's ranges from D-016.
var (
	node1v4 = netip.MustParsePrefix("10.8.0.0/22")
	node1v6 = netip.MustParsePrefix("fdcd:4e3c:591b:1::/64")
)

// offsets returns the node 1 IPv4 addresses at the given host offsets (from..to inclusive).
func offsets(from, to uint64) []netip.Addr {
	var out []netip.Addr
	for off := from; off <= to; off++ {
		out = append(out, add4(node1v4.Addr(), off))
	}
	return out
}

func addrs(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

func TestNext(t *testing.T) {
	tests := []struct {
		name  string
		v4    netip.Prefix
		v6    netip.Prefix
		used  []netip.Addr
		want4 string
		want6 string
	}{
		{
			name:  "empty node gets the first peer address",
			v4:    node1v4,
			v6:    node1v6,
			want4: "10.8.0.2",
			want6: "fdcd:4e3c:591b:1::2",
		},
		{
			name:  "next after one used",
			v4:    node1v4,
			v6:    node1v6,
			used:  addrs("10.8.0.2"),
			want4: "10.8.0.3",
			want6: "fdcd:4e3c:591b:1::3",
		},
		{
			name:  "gap left by a revoked device is reused",
			v4:    node1v4,
			v6:    node1v6,
			used:  addrs("10.8.0.2", "10.8.0.4"),
			want4: "10.8.0.3",
			want6: "fdcd:4e3c:591b:1::3",
		},
		{
			name:  "order of used does not matter",
			v4:    node1v4,
			v6:    node1v6,
			used:  addrs("10.8.0.4", "10.8.0.2", "10.8.0.3"),
			want4: "10.8.0.5",
			want6: "fdcd:4e3c:591b:1::5",
		},
		{
			name:  "carries into the third byte (x.x.1.0 is a valid host in a /22)",
			v4:    node1v4,
			v6:    node1v6,
			used:  offsets(2, 255),
			want4: "10.8.1.0",
			want6: "fdcd:4e3c:591b:1::100",
		},
		{
			name:  "last usable address, just below broadcast",
			v4:    node1v4,
			v6:    node1v6,
			used:  offsets(2, 1021),
			want4: "10.8.3.254",
			want6: "fdcd:4e3c:591b:1::3fe",
		},
		{
			name:  "second node uses its own ranges",
			v4:    netip.MustParsePrefix("10.8.4.0/22"),
			v6:    netip.MustParsePrefix("fdcd:4e3c:591b:2::/64"),
			want4: "10.8.4.2",
			want6: "fdcd:4e3c:591b:2::2",
		},
		{
			name:  "unmasked prefix is treated as its network",
			v4:    netip.MustParsePrefix("10.8.0.77/22"),
			v6:    netip.MustParsePrefix("fdcd:4e3c:591b:1::abcd/64"),
			want4: "10.8.0.2",
			want6: "fdcd:4e3c:591b:1::2",
		},
		{
			name:  "IPv4-mapped IPv6 form in used still counts as taken",
			v4:    node1v4,
			v6:    node1v6,
			used:  addrs("::ffff:10.8.0.2"),
			want4: "10.8.0.3",
			want6: "fdcd:4e3c:591b:1::3",
		},
		{
			name:  "addresses outside the range are ignored",
			v4:    node1v4,
			v6:    node1v6,
			used:  addrs("10.8.4.2", "192.168.0.2"),
			want4: "10.8.0.2",
			want6: "fdcd:4e3c:591b:1::2",
		},
		{
			name:  "smallest allowed range (/30) has exactly one peer",
			v4:    netip.MustParsePrefix("10.9.0.0/30"),
			v6:    node1v6,
			want4: "10.9.0.2",
			want6: "fdcd:4e3c:591b:1::2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got4, got6, err := Next(tt.v4, tt.v6, tt.used)
			if err != nil {
				t.Fatalf("Next() error = %v", err)
			}
			if got4.String() != tt.want4 || got6.String() != tt.want6 {
				t.Errorf("Next() = %s, %s; want %s, %s", got4, got6, tt.want4, tt.want6)
			}
		})
	}
}

func TestNextNeverReturnsReservedAddresses(t *testing.T) {
	// Fill the whole node one allocation at a time, as Step 4 will.
	var used []netip.Addr
	seen6 := map[netip.Addr]bool{}
	for {
		a4, a6, err := Next(node1v4, node1v6, used)
		if errors.Is(err, ErrPoolExhausted) {
			break
		}
		if err != nil {
			t.Fatalf("unexpected error after %d allocations: %v", len(used), err)
		}
		switch a4.String() {
		case "10.8.0.0", "10.8.0.1", "10.8.3.255":
			t.Fatalf("allocated reserved address %s", a4)
		}
		if !node1v4.Contains(a4) || !node1v6.Contains(a6) {
			t.Fatalf("allocated %s, %s outside the node ranges", a4, a6)
		}
		if seen6[a6] {
			t.Fatalf("IPv6 address %s allocated twice", a6)
		}
		seen6[a6] = true
		used = append(used, a4)
	}
	// /22 = 1024 offsets minus network, server and broadcast.
	if len(used) != 1021 {
		t.Errorf("allocated %d addresses, want 1021", len(used))
	}
}

func TestNextErrors(t *testing.T) {
	tests := []struct {
		name    string
		v4      netip.Prefix
		v6      netip.Prefix
		used    []netip.Addr
		wantErr error // nil means "any error"
	}{
		{name: "pool exhausted", v4: node1v4, v6: node1v6, used: offsets(2, 1022), wantErr: ErrPoolExhausted},
		{name: "/31 has no room for a peer", v4: netip.MustParsePrefix("10.8.0.0/31"), v6: node1v6},
		{name: "/32 has no room for a peer", v4: netip.MustParsePrefix("10.8.0.0/32"), v6: node1v6},
		{name: "/7 is too large", v4: netip.MustParsePrefix("10.0.0.0/7"), v6: node1v6},
		{name: "IPv6 prefix passed as v4", v4: node1v6, v6: node1v6},
		{name: "IPv4 prefix passed as v6", v4: node1v4, v6: node1v4},
		{name: "IPv6 range smaller than IPv4 range", v4: node1v4, v6: netip.MustParsePrefix("fdcd:4e3c:591b:1::/120")},
		{name: "zero prefixes", v4: netip.Prefix{}, v6: netip.Prefix{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a4, a6, err := Next(tt.v4, tt.v6, tt.used)
			if err == nil {
				t.Fatalf("Next() = %s, %s; want an error", a4, a6)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("Next() error = %v; want %v", err, tt.wantErr)
			}
			if a4.IsValid() || a6.IsValid() {
				t.Errorf("Next() returned addresses %s, %s along with an error", a4, a6)
			}
		})
	}
}
