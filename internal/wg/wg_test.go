package wg

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

// fakeDevice behaves like the kernel for the fields Plan sets.
type fakeDevice struct {
	name      string
	exists    bool
	peers     []wgtypes.Peer
	configs   []wgtypes.Config // every ConfigureDevice call
	failApply error
}

func (f *fakeDevice) Device(name string) (*wgtypes.Device, error) {
	if !f.exists || name != f.name {
		return nil, os.ErrNotExist // what wgctrl returns for a missing interface
	}
	return &wgtypes.Device{Name: name, Peers: slices.Clone(f.peers)}, nil
}

func (f *fakeDevice) ConfigureDevice(name string, cfg wgtypes.Config) error {
	f.configs = append(f.configs, cfg)
	if f.failApply != nil {
		return f.failApply
	}
	if cfg.ReplacePeers {
		return errors.New("test: ReplacePeers must never be set")
	}
	for _, pc := range cfg.Peers {
		i := slices.IndexFunc(f.peers, func(p wgtypes.Peer) bool { return p.PublicKey == pc.PublicKey })
		switch {
		case pc.Remove:
			if i >= 0 {
				f.peers = slices.Delete(f.peers, i, i+1)
			}
		case i < 0:
			f.peers = append(f.peers, wgtypes.Peer{PublicKey: pc.PublicKey, AllowedIPs: pc.AllowedIPs})
		case pc.ReplaceAllowedIPs:
			f.peers[i].AllowedIPs = pc.AllowedIPs
		default:
			f.peers[i].AllowedIPs = append(f.peers[i].AllowedIPs, pc.AllowedIPs...)
		}
	}
	return nil
}

func (f *fakeDevice) Close() error { return nil }

func newFake(peers ...wgtypes.Peer) (*Interface, *fakeDevice) {
	f := &fakeDevice{name: "wg0", exists: true, peers: peers}
	return &Interface{name: "wg0", dev: f}, f
}

func TestSyncConverges(t *testing.T) {
	a, b, c := key(1), key(2), key(3)
	stale := have(b, "10.8.0.3/32")
	stale.ReceiveBytes, stale.TransmitBytes = 111, 222
	iface, f := newFake(have(a, "10.8.0.2/32"), stale)

	desired := []agentapi.Peer{want(a, "10.8.0.9/32"), want(c, "10.8.0.4/32")}
	res, err := iface.Sync(desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 3 {
		t.Errorf("changes = %v, want 3", summarize(t, res.Changes))
	}
	// The removed peer's counters are still in Before, for the usage report.
	i := slices.IndexFunc(res.Before, func(p wgtypes.Peer) bool { return p.PublicKey == b })
	if i < 0 || res.Before[i].ReceiveBytes != 111 || res.Before[i].TransmitBytes != 222 {
		t.Errorf("Before lost the removed peer's counters: %+v", res.Before)
	}

	// A second Sync with the same list finds nothing to do and makes no call.
	calls := len(f.configs)
	res, err = iface.Sync(desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 || len(f.configs) != calls {
		t.Errorf("second sync: changes = %v, calls %d → %d", summarize(t, res.Changes), calls, len(f.configs))
	}
}

func TestSyncMissingInterface(t *testing.T) {
	iface, f := newFake(have(key(1), "10.8.0.2/32"))
	f.exists = false

	_, err := iface.Sync(nil)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want os.ErrNotExist", err)
	}
	if len(f.configs) != 0 {
		t.Error("Sync changed an interface it couldn't read")
	}
}

func TestSyncApplyFailureKeepsBefore(t *testing.T) {
	p := have(key(1), "10.8.0.2/32")
	p.ReceiveBytes = 42
	iface, f := newFake(p)
	f.failApply = fmt.Errorf("netlink: operation not permitted")

	res, err := iface.Sync([]agentapi.Peer{}) // remove everything
	if err == nil {
		t.Fatal("want the apply error")
	}
	if len(res.Before) != 1 || res.Before[0].ReceiveBytes != 42 {
		t.Errorf("Before = %+v, want the peer read before the failed apply", res.Before)
	}
}

func TestApplyEmptyMakesNoCall(t *testing.T) {
	iface, f := newFake()
	if err := iface.Apply(nil); err != nil {
		t.Fatal(err)
	}
	if len(f.configs) != 0 {
		t.Errorf("ConfigureDevice called %d times for no changes", len(f.configs))
	}
}

// TestKernel runs Sync against a real interface. It needs Linux, CAP_NET_ADMIN
// and a WireGuard interface with no peers you care about, e.g. in WSL2 or on
// the VPS:
//
//	sudo ip link add wgtest type wireguard
//	sudo WG_TEST_INTERFACE=wgtest go test ./internal/wg/ -run Kernel -count=1
//	sudo ip link del wgtest
func TestKernel(t *testing.T) {
	name := os.Getenv("WG_TEST_INTERFACE")
	if name == "" {
		t.Skip("WG_TEST_INTERFACE not set")
	}
	iface, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer iface.Close()
	t.Cleanup(func() { _, _ = iface.Sync([]agentapi.Peer{}) })

	k1, _ := wgtypes.GeneratePrivateKey()
	k2, _ := wgtypes.GeneratePrivateKey()
	a, b := k1.PublicKey(), k2.PublicKey()

	steps := []struct {
		name    string
		desired []agentapi.Peer
	}{
		{"add two", []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128"), want(b, "10.8.0.3/32")}},
		{"change one", []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128"), want(b, "10.8.0.7/32")}},
		{"remove one", []agentapi.Peer{want(a, "10.8.0.2/32", "fdcd:4e3c:591b:1::2/128")}},
		{"remove all", []agentapi.Peer{}},
	}
	for _, s := range steps {
		if _, err := iface.Sync(s.desired); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		// Reading back must give exactly the desired state.
		got, err := iface.Peers()
		if err != nil {
			t.Fatal(err)
		}
		if changes, _ := Plan(s.desired, got); len(changes) != 0 {
			t.Errorf("%s: kernel state differs from desired: %v", s.name, summarize(t, changes))
		}
	}
}
