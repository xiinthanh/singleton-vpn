package ipam

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

// Fleet ranges (D-016). Every node's ranges must lie inside these.
// deploy/node/vpn.nft NATs exactly these ranges: change both together.
var (
	Fleet4 = netip.MustParsePrefix("10.8.0.0/16")
	Fleet6 = netip.MustParsePrefix("fdcd:4e3c:591b::/48")
)

// ErrPoolExhausted means every peer address in the node's range is taken.
var ErrPoolExhausted = errors.New("ipam: no free addresses in node range")

// Next returns the lowest free peer address pair for a node.
// It skips offset 0 (network), 1 (the server) and the last offset (IPv4 broadcast).
// The IPv6 address uses the same host offset as the IPv4 one.
// used holds the IPv4 addresses already assigned on this node.
func Next(v4, v6 netip.Prefix, used []netip.Addr) (netip.Addr, netip.Addr, error) {
	if !v4.Addr().Is4() || !v6.Addr().Is6() {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ipam: want an IPv4 and an IPv6 prefix, got %s and %s", v4, v6)
	}
	v4, v6 = v4.Masked(), v6.Masked()

	hostBits := 32 - v4.Bits()
	if hostBits < 2 || hostBits > 24 {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ipam: IPv4 range %s must be between /8 and /30", v4)
	}
	if 128-v6.Bits() < hostBits {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ipam: IPv6 range %s is smaller than IPv4 range %s", v6, v4)
	}

	taken := make(map[netip.Addr]bool, len(used))
	for _, a := range used {
		taken[a.Unmap()] = true
	}

	size := uint64(1) << hostBits
	for off := uint64(2); off < size-1; off++ {
		a4 := add4(v4.Addr(), off)
		if !taken[a4] {
			return a4, add6(v6.Addr(), off), nil
		}
	}
	return netip.Addr{}, netip.Addr{}, ErrPoolExhausted
}

func add4(a netip.Addr, off uint64) netip.Addr {
	b := a.As4()
	binary.BigEndian.PutUint32(b[:], binary.BigEndian.Uint32(b[:])+uint32(off))
	return netip.AddrFrom4(b)
}

func add6(a netip.Addr, off uint64) netip.Addr {
	b := a.As16()
	binary.BigEndian.PutUint64(b[8:], binary.BigEndian.Uint64(b[8:])+off)
	return netip.AddrFrom16(b)
}
