package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
	"github.com/xiinthanh/singleton-vpn/internal/wg"
)

// controlPlane is the part of *apiClient the loop uses.
type controlPlane interface {
	FetchPeers(ctx context.Context) ([]agentapi.Peer, error)
	ReportUsage(ctx context.Context, req agentapi.UsageRequest) error
}

// peerSyncer is the part of *wg.Interface the loop uses.
type peerSyncer interface {
	Sync(desired []agentapi.Peer) (wg.SyncResult, error)
}

type agent struct {
	api       controlPlane
	iface     peerSyncer
	statePath string
	log       *slog.Logger
	now       func() time.Time

	last     []agentapi.Peer // last list from the API or the state file; nil until there is one
	saved    []agentapi.Peer // what this process last wrote to statePath; nil until then
	apiDown  bool            // for logging only when the API goes down or comes back
	lastSync error           // same, for the interface
}

// tick runs one round of the loop (IMPLEMENTATION.md, Step 5):
//  1. fetch the desired peers; save them, or fall back to the saved ones;
//     2–3. read the interface and apply only the differences;
//  4. report usage from the counters read in step 2.
func (a *agent) tick(ctx context.Context) {
	desired, fresh := a.desired(ctx)
	if desired == nil {
		return // no API and nothing saved: leave the interface alone
	}

	res, err := a.iface.Sync(desired)
	a.logSync(res, err)
	if res.Before == nil && err != nil {
		return // couldn't read the interface, so there are no counters either
	}

	// Usage only goes out when the API just answered: with the API down it
	// would fail too, and the counters are cumulative, so the next report
	// covers the gap.
	if fresh {
		if err := a.api.ReportUsage(ctx, usageFrom(res)); err != nil {
			a.log.Warn("report usage", "err", err)
		}
	}
}

// desired returns the peer list to apply and whether it came from the API
// just now. It returns nil when there is nothing safe to apply.
func (a *agent) desired(ctx context.Context) ([]agentapi.Peer, bool) {
	peers, err := a.api.FetchPeers(ctx)
	if err == nil {
		if a.apiDown {
			a.log.Info("api reachable again")
			a.apiDown = false
		}
		if a.saved == nil || !slices.EqualFunc(peers, a.saved, samePeer) {
			if err := saveState(a.statePath, savedState{SavedAt: a.now().UTC(), Peers: peers}); err != nil {
				// Keep going: the interface can still be updated, and the
				// in-memory copy covers an API outage until the agent
				// restarts. The save is retried on the next tick.
				a.log.Error("save state", "path", a.statePath, "err", err)
			} else {
				a.saved = peers
			}
		}
		a.last = peers
		return peers, true
	}

	if !a.apiDown {
		level := slog.LevelWarn
		var se *statusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			level = slog.LevelError // a wrong token never fixes itself
		}
		a.log.Log(ctx, level, "api unreachable, using last known peers", "err", err)
		a.apiDown = true
	}

	if a.last != nil {
		return a.last, false
	}
	s, err := loadState(a.statePath)
	if err != nil {
		if !errors.Is(err, errNoState) {
			a.log.Error("no usable peer list, leaving interface unchanged", "err", err)
		} else {
			a.log.Warn("no saved state yet, leaving interface unchanged")
		}
		return nil, false
	}
	a.log.Info("loaded saved state", "peers", len(s.Peers), "saved_at", s.SavedAt)
	a.last = s.Peers
	return s.Peers, false
}

func (a *agent) logSync(res wg.SyncResult, err error) {
	if len(res.Invalid) > 0 {
		a.log.Error("skipped peers with invalid public keys", "keys", res.Invalid)
	}
	if err != nil {
		// Log once per distinct error, not every 30 seconds while wg0 is down.
		if a.lastSync == nil || a.lastSync.Error() != err.Error() {
			a.log.Error("sync peers", "err", err)
		}
		a.lastSync = err
		return
	}
	if a.lastSync != nil {
		a.log.Info("sync peers working again")
		a.lastSync = nil
	}
	if len(res.Changes) > 0 {
		var added, updated, removed int
		existing := make(map[string]bool, len(res.Before))
		for _, p := range res.Before {
			existing[p.PublicKey.String()] = true
		}
		for _, c := range res.Changes {
			switch {
			case c.Remove:
				removed++
			case existing[c.PublicKey.String()]:
				updated++
			default:
				added++
			}
		}
		a.log.Info("peers changed", "added", added, "updated", updated, "removed", removed)
	}
}

func usageFrom(res wg.SyncResult) agentapi.UsageRequest {
	req := agentapi.UsageRequest{Peers: make([]agentapi.PeerUsage, 0, len(res.Before))}
	for _, p := range res.Before {
		req.Peers = append(req.Peers, agentapi.PeerUsage{
			PublicKey: p.PublicKey.String(),
			RxBytes:   p.ReceiveBytes,
			TxBytes:   p.TransmitBytes,
		})
	}
	return req
}

func samePeer(a, b agentapi.Peer) bool {
	return a.PublicKey == b.PublicKey && slices.Equal(a.AllowedIPs, b.AllowedIPs)
}
