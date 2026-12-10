package api

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/netip"
	"strings"

	"github.com/xiinthanh/singleton-vpn/internal/db"
	"github.com/xiinthanh/singleton-vpn/internal/ipam"
)

type createNodeRequest struct {
	Name        string       `json:"name"`
	Region      string       `json:"region"`
	PublicIP4   netip.Addr   `json:"public_ip4"`
	PublicIP6   *netip.Addr  `json:"public_ip6"` // optional
	WGPort      int32        `json:"wg_port"`    // optional, default 443
	WGPublicKey string       `json:"wg_public_key"`
	IPv4CIDR    netip.Prefix `json:"ipv4_cidr"`
	IPv6CIDR    netip.Prefix `json:"ipv6_cidr"`
}

type createNodeResponse struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	AgentToken string `json:"agent_token"` // shown once; only its hash is stored
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	var req createNodeRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := req.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	token := rand.Text() // 128 random bits as 26 base32 characters (Go 1.24+)
	node, err := s.q.CreateNode(r.Context(), db.CreateNodeParams{
		Name:           req.Name,
		Region:         req.Region,
		PublicIp4:      req.PublicIP4,
		PublicIp6:      req.PublicIP6,
		WgPort:         req.WGPort,
		WgPublicKey:    req.WGPublicKey,
		Ipv4Cidr:       req.IPv4CIDR,
		Ipv6Cidr:       req.IPv6CIDR,
		AgentTokenHash: hashToken(token),
	})
	if err != nil {
		switch _, constraint := pgViolation(err); constraint {
		case "nodes_name_key":
			writeError(w, http.StatusConflict, "a node with this name already exists")
		case "nodes_wg_public_key_key":
			writeError(w, http.StatusConflict, "a node with this WireGuard key already exists")
		case "nodes_ipv4_cidr_excl", "nodes_ipv6_cidr_excl":
			writeError(w, http.StatusConflict, "address range overlaps another node")
		default:
			serverError(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, createNodeResponse{
		ID:         node.ID,
		Name:       node.Name,
		AgentToken: token,
	})
}

// validate checks the request and fills in defaults. It returns "" if the request is valid.
func (req *createNodeRequest) validate() string {
	req.Name = strings.TrimSpace(req.Name)
	req.Region = strings.TrimSpace(req.Region)
	if req.WGPort == 0 {
		req.WGPort = 443 // D-016: configs use 443
	}
	switch {
	case req.Name == "" || req.Region == "":
		return "name and region are required"
	case !req.PublicIP4.Is4():
		return "public_ip4 must be an IPv4 address"
	case req.PublicIP6 != nil && (!req.PublicIP6.Is6() || req.PublicIP6.Is4In6()):
		return "public_ip6 must be an IPv6 address"
	case req.WGPort < 1 || req.WGPort > 65535:
		return "wg_port must be 1-65535"
	case !validWGKey(req.WGPublicKey):
		return "wg_public_key must be a base64 WireGuard key"
	case !req.IPv4CIDR.Addr().Is4() || req.IPv4CIDR != req.IPv4CIDR.Masked() || req.IPv4CIDR.Bits() != 22 || !ipam.Fleet4.Contains(req.IPv4CIDR.Addr()):
		return "ipv4_cidr must be a /22 inside " + ipam.Fleet4.String()
	case !req.IPv6CIDR.Addr().Is6() || req.IPv6CIDR != req.IPv6CIDR.Masked() || req.IPv6CIDR.Bits() != 64 || !ipam.Fleet6.Contains(req.IPv6CIDR.Addr()):
		return "ipv6_cidr must be a /64 inside " + ipam.Fleet6.String()
	}
	return ""
}

// validWGKey reports whether k is 32 bytes in canonical base64, the same
// rule as the CHECK constraint in migrations/00001_init.sql.
func validWGKey(k string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(k)
	return err == nil && len(b) == 32
}
