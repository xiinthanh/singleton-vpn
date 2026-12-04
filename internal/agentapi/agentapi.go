package agentapi

import "net/netip"

// Paths of the agent routes, shared by the API and the agent.
const (
	PeersPath = "/v1/agent/peers"
	UsagePath = "/v1/agent/usage"
)

// PeersResponse is the body of GET PeersPath: every peer the calling node should have.
// An empty list means "remove all peers"; a failed request means "keep the last
// saved state" (IMPLEMENTATION.md, Step 5).
type PeersResponse struct {
	Peers []Peer `json:"peers"`
}

type Peer struct {
	PublicKey  string         `json:"public_key"`
	AllowedIPs []netip.Prefix `json:"allowed_ips"` // 10.8.0.2/32, fdcd:4e3c:591b:1::2/128
}

// UsageRequest is the body of POST UsagePath: raw cumulative counters (D-017).
type UsageRequest struct {
	Peers []PeerUsage `json:"peers"`
}

type PeerUsage struct {
	PublicKey string `json:"public_key"`
	RxBytes   int64  `json:"rx_bytes"` // server received = device upload
	TxBytes   int64  `json:"tx_bytes"` // server sent = device download
}
