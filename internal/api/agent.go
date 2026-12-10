package api

import (
	"net/http"
	"net/netip"

	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
	"github.com/xiinthanh/singleton-vpn/internal/db"
)

// agentPeers returns the desired peer set for the calling node: only devices
// that aren't revoked and whose subscription is usable right now.
func (s *Server) agentPeers(w http.ResponseWriter, r *http.Request) {
	node := nodeFrom(r.Context())
	rows, err := s.q.ListDesiredPeersForNode(r.Context(), node.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	resp := agentapi.PeersResponse{Peers: make([]agentapi.Peer, 0, len(rows))} // never null
	for _, p := range rows {
		resp.Peers = append(resp.Peers, agentapi.Peer{
			PublicKey:  p.PublicKey,
			AllowedIPs: []netip.Prefix{netip.PrefixFrom(p.Ipv4, 32), netip.PrefixFrom(p.Ipv6, 128)},
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// agentUsage stores the raw counters the node reports (D-017) and marks the node as seen.
func (s *Server) agentUsage(w http.ResponseWriter, r *http.Request) {
	node := nodeFrom(r.Context())
	var req agentapi.UsageRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	keys := make([]string, 0, len(req.Peers))
	for _, p := range req.Peers {
		if p.RxBytes < 0 || p.TxBytes < 0 {
			writeError(w, http.StatusBadRequest, "counters must not be negative")
			return
		}
		keys = append(keys, p.PublicKey)
	}

	ctx := r.Context()
	devices, err := s.q.GetDevicesByPublicKeys(ctx, keys)
	if err != nil {
		serverError(w, r, err)
		return
	}
	idByKey := make(map[string]int64, len(devices))
	for _, d := range devices {
		idByKey[d.PublicKey] = d.ID
	}
	samples := make([]db.InsertUsageSamplesParams, 0, len(req.Peers))
	for _, p := range req.Peers {
		id, ok := idByKey[p.PublicKey]
		if !ok {
			continue // a peer the API doesn't know, e.g. one added by hand with `wg set`
		}
		samples = append(samples, db.InsertUsageSamplesParams{DeviceID: id, NodeID: node.ID, RxBytes: p.RxBytes, TxBytes: p.TxBytes})
	}

	err = s.inTx(ctx, func(q *db.Queries) error {
		if len(samples) > 0 {
			if _, err := q.InsertUsageSamples(ctx, samples); err != nil {
				return err
			}
		}
		return q.TouchNodeLastSeen(ctx, node.ID)
	})
	if err != nil {
		serverError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
