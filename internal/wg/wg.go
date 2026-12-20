package wg

import (
	"fmt"

	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// device is the part of *wgctrl.Client this package uses, so Sync can be
// tested without a kernel interface.
type device interface {
	Device(name string) (*wgtypes.Device, error)
	ConfigureDevice(name string, cfg wgtypes.Config) error
	Close() error
}

// Interface reads and changes the peers of one WireGuard interface. wg-quick
// owns the interface itself (address, port, private key); this only touches
// peers (IMPLEMENTATION.md, Step 1.5).
type Interface struct {
	name string
	dev  device
}

// Open connects to the kernel's WireGuard interface called name. On Linux it
// needs CAP_NET_ADMIN. It doesn't check that the interface exists: that can
// change at any time (wg-quick restarts), so every call checks instead.
func Open(name string) (*Interface, error) {
	c, err := wgctrl.New()
	if err != nil {
		return nil, fmt.Errorf("wireguard: %w", err)
	}
	return &Interface{name: name, dev: c}, nil
}

func (i *Interface) Close() error { return i.dev.Close() }

// Peers returns the peers on the interface, with their counters. If the
// interface doesn't exist, the error matches os.ErrNotExist.
func (i *Interface) Peers() ([]wgtypes.Peer, error) {
	d, err := i.dev.Device(i.name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", i.name, err)
	}
	return d.Peers, nil
}

// Apply makes the given peer changes in one call. It never sets
// ReplacePeers, so peers not named in changes are left alone. An empty list
// does nothing.
func (i *Interface) Apply(changes []wgtypes.PeerConfig) error {
	if len(changes) == 0 {
		return nil
	}
	if err := i.dev.ConfigureDevice(i.name, wgtypes.Config{Peers: changes}); err != nil {
		return fmt.Errorf("configure %s: %w", i.name, err)
	}
	return nil
}

// SyncResult is what one Sync did.
type SyncResult struct {
	// Before is the interface's peers as read before any change. Report
	// usage from these counters: a peer removed by this Sync takes its
	// counters with it (IMPLEMENTATION.md, Step 5.4).
	Before []wgtypes.Peer
	// Changes is what was applied (or attempted, if Sync returned an error).
	Changes []wgtypes.PeerConfig
	// Invalid holds desired public keys that didn't parse and were skipped.
	Invalid []string
}

// Sync reads the interface, plans the changes towards desired and applies
// them. If the read fails nothing is changed. If only the apply fails, the
// result still carries Before, so usage can be reported anyway.
func (i *Interface) Sync(desired []agentapi.Peer) (SyncResult, error) {
	before, err := i.Peers()
	if err != nil {
		return SyncResult{}, err
	}
	changes, invalid := Plan(desired, before)
	res := SyncResult{Before: before, Changes: changes, Invalid: invalid}
	return res, i.Apply(changes)
}
