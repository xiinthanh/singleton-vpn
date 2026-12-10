package api_test

import (
	"context"
	"testing"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
)

func TestAgentUsage(t *testing.T) {
	a := newTestAPI(t)
	agentToken := a.addNode()
	a.addUser(me)
	key := newKey()
	a.addDevice(me, "phone", key)

	report := agentapi.UsageRequest{Peers: []agentapi.PeerUsage{
		{PublicKey: key, RxBytes: 1000, TxBytes: 5000},
		{PublicKey: newKey(), RxBytes: 1, TxBytes: 1}, // unknown to the API: skipped
	}}
	a.mustCall(204, "POST", agentapi.UsagePath, agentToken, report, nil)

	ctx := context.Background()
	var n, rx, tx int64
	err := a.pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(rx_bytes), 0), coalesce(sum(tx_bytes), 0) FROM usage_samples`).Scan(&n, &rx, &tx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || rx != 1000 || tx != 5000 {
		t.Errorf("usage_samples: %d rows, rx=%d tx=%d; want 1 row, rx=1000 tx=5000", n, rx, tx)
	}
	var seen bool
	if err := a.pool.QueryRow(ctx, `SELECT last_seen_at IS NOT NULL FROM nodes WHERE id = 1`).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if !seen {
		t.Error("last_seen_at was not set")
	}

	bad := agentapi.UsageRequest{Peers: []agentapi.PeerUsage{{PublicKey: key, RxBytes: -1}}}
	a.mustCall(400, "POST", agentapi.UsagePath, agentToken, bad, nil)
	a.mustCall(204, "POST", agentapi.UsagePath, agentToken, agentapi.UsageRequest{}, nil) // empty report: still "seen"
}
