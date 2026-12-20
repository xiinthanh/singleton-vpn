package main

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
	"github.com/xiinthanh/singleton-vpn/internal/wg"
)

type fakeAPI struct {
	peers    []agentapi.Peer
	fetchErr error
	usage    []agentapi.UsageRequest
}

func (f *fakeAPI) FetchPeers(context.Context) ([]agentapi.Peer, error) {
	return f.peers, f.fetchErr
}

func (f *fakeAPI) ReportUsage(_ context.Context, req agentapi.UsageRequest) error {
	f.usage = append(f.usage, req)
	return nil
}

type fakeSyncer struct {
	calls [][]agentapi.Peer // desired list of every Sync call
	res   wg.SyncResult
	err   error
}

func (f *fakeSyncer) Sync(desired []agentapi.Peer) (wg.SyncResult, error) {
	f.calls = append(f.calls, desired)
	return f.res, f.err
}

func newTestAgent(t *testing.T) (*agent, *fakeAPI, *fakeSyncer) {
	t.Helper()
	api, sync := &fakeAPI{}, &fakeSyncer{}
	return &agent{
		api:       api,
		iface:     sync,
		statePath: filepath.Join(t.TempDir(), "state.json"),
		log:       slog.New(slog.NewTextHandler(t.Output(), nil)),
		now:       func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) },
	}, api, sync
}

func peer(key, ip4 string) agentapi.Peer {
	return agentapi.Peer{PublicKey: key, AllowedIPs: []netip.Prefix{netip.MustParsePrefix(ip4)}}
}

func lastCall(t *testing.T, s *fakeSyncer) []agentapi.Peer {
	t.Helper()
	if len(s.calls) == 0 {
		t.Fatal("Sync was never called")
	}
	return s.calls[len(s.calls)-1]
}

func samePeers(a, b []agentapi.Peer) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !samePeer(a[i], b[i]) {
			return false
		}
	}
	return true
}

func TestTickAppliesSavesAndReports(t *testing.T) {
	a, api, sync := newTestAgent(t)
	api.peers = []agentapi.Peer{peer("A", "10.8.0.2/32")}
	k := wgtypes.Key{1}
	sync.res = wg.SyncResult{Before: []wgtypes.Peer{{PublicKey: k, ReceiveBytes: 10, TransmitBytes: 20}}}

	a.tick(context.Background())

	if !samePeers(lastCall(t, sync), api.peers) {
		t.Errorf("synced %v, want %v", lastCall(t, sync), api.peers)
	}
	s, err := loadState(a.statePath)
	if err != nil || !samePeers(s.Peers, api.peers) {
		t.Errorf("saved state = %+v, err = %v", s, err)
	}
	want := agentapi.PeerUsage{PublicKey: k.String(), RxBytes: 10, TxBytes: 20}
	if len(api.usage) != 1 || len(api.usage[0].Peers) != 1 || api.usage[0].Peers[0] != want {
		t.Errorf("usage = %+v, want one report with %+v", api.usage, want)
	}
}

// The API answering with no peers is a real instruction: remove them all.
func TestTickEmptyListFromAPIIsApplied(t *testing.T) {
	a, api, sync := newTestAgent(t)
	api.peers = []agentapi.Peer{}

	a.tick(context.Background())

	if got := lastCall(t, sync); got == nil || len(got) != 0 {
		t.Errorf("synced %#v, want an empty list", got)
	}
	if len(api.usage) != 1 {
		t.Errorf("usage reports = %d, want 1 (also the node's heartbeat)", len(api.usage))
	}
}

func TestTickAPIDownKeepsLastList(t *testing.T) {
	a, api, sync := newTestAgent(t)
	api.peers = []agentapi.Peer{peer("A", "10.8.0.2/32")}
	a.tick(context.Background())

	api.peers, api.fetchErr = nil, errors.New("connection refused")
	a.tick(context.Background())

	if !samePeers(lastCall(t, sync), []agentapi.Peer{peer("A", "10.8.0.2/32")}) {
		t.Errorf("synced %v, want the last list from the API", lastCall(t, sync))
	}
	if len(api.usage) != 1 {
		t.Errorf("usage reports = %d, want only the one from before the outage", len(api.usage))
	}
}

// After a restart with the API down, the saved file is what keeps the peers.
func TestTickAPIDownAfterRestartUsesStateFile(t *testing.T) {
	a, api, sync := newTestAgent(t)
	saved := []agentapi.Peer{peer("A", "10.8.0.2/32"), peer("B", "10.8.0.3/32")}
	if err := saveState(a.statePath, savedState{Peers: saved}); err != nil {
		t.Fatal(err)
	}
	api.fetchErr = &statusError{Code: 502}

	a.tick(context.Background())

	if !samePeers(lastCall(t, sync), saved) {
		t.Errorf("synced %v, want the saved list", lastCall(t, sync))
	}
}

func TestTickNothingToApply(t *testing.T) {
	for name, state := range map[string]string{"no state file": "", "corrupt state file": `{"peers":`} {
		t.Run(name, func(t *testing.T) {
			a, api, sync := newTestAgent(t)
			if state != "" {
				os.WriteFile(a.statePath, []byte(state), 0o600)
			}
			api.fetchErr = errors.New("connection refused")

			a.tick(context.Background())

			if len(sync.calls) != 0 {
				t.Errorf("Sync called with %v; with no known list the interface must be left alone", sync.calls)
			}
		})
	}
}

func TestTickReadFailureSkipsUsage(t *testing.T) {
	a, api, sync := newTestAgent(t)
	api.peers = []agentapi.Peer{}
	sync.err = os.ErrNotExist // wg0 missing: no Before

	a.tick(context.Background())

	if len(api.usage) != 0 {
		t.Errorf("usage = %+v, want none without counters", api.usage)
	}
}

func TestTickApplyFailureStillReportsUsage(t *testing.T) {
	a, api, sync := newTestAgent(t)
	api.peers = []agentapi.Peer{}
	sync.res = wg.SyncResult{Before: []wgtypes.Peer{{PublicKey: wgtypes.Key{1}, ReceiveBytes: 5}}}
	sync.err = errors.New("configure wg0: operation not permitted")

	a.tick(context.Background())

	if len(api.usage) != 1 || len(api.usage[0].Peers) != 1 {
		t.Errorf("usage = %+v, want the counters read before the failed apply", api.usage)
	}
}

func TestTickSavesOnlyWhenListChanges(t *testing.T) {
	a, api, _ := newTestAgent(t)
	api.peers = []agentapi.Peer{peer("A", "10.8.0.2/32")}
	a.tick(context.Background())

	// Same list: the file is not written again.
	os.Remove(a.statePath)
	a.tick(context.Background())
	if _, err := os.Stat(a.statePath); !os.IsNotExist(err) {
		t.Error("state rewritten although the list didn't change")
	}

	// Changed list: written.
	api.peers = []agentapi.Peer{peer("A", "10.8.0.2/32"), peer("B", "10.8.0.3/32")}
	a.tick(context.Background())
	if s, err := loadState(a.statePath); err != nil || len(s.Peers) != 2 {
		t.Errorf("state = %+v, err = %v; want the new list", s, err)
	}
}

func TestTickRetriesFailedSave(t *testing.T) {
	a, api, sync := newTestAgent(t)
	dir := filepath.Join(t.TempDir(), "later")
	a.statePath = filepath.Join(dir, "state.json")
	api.peers = []agentapi.Peer{peer("A", "10.8.0.2/32")}

	a.tick(context.Background()) // directory missing: save fails, sync still happens
	if len(sync.calls) != 1 {
		t.Fatal("a failed save must not stop the sync")
	}

	os.Mkdir(dir, 0o700)
	a.tick(context.Background()) // same list, but never saved: retried
	if _, err := loadState(a.statePath); err != nil {
		t.Errorf("state not saved on retry: %v", err)
	}
}
