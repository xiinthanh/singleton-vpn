package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/xiinthanh/singleton-vpn/internal/db"
	"github.com/xiinthanh/singleton-vpn/internal/ipam"
)

type createDeviceRequest struct {
	Email     string `json:"email"`
	Name      string `json:"name"`
	PublicKey string `json:"public_key"` // vpnctl generates the key pair; only this half is sent (D-016)
}

// deviceConfig is everything vpnctl needs to write the WireGuard .conf.
type deviceConfig struct {
	DeviceID        int64          `json:"device_id"`
	Name            string         `json:"name"`
	Addresses       []netip.Prefix `json:"addresses"` // [Interface] Address
	DNS             []netip.Addr   `json:"dns"`       // [Interface] DNS
	Endpoint        string         `json:"endpoint"`  // [Peer] Endpoint, host:port
	ServerPublicKey string         `json:"server_public_key"`
}

const maxAllocAttempts = 3

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	var req createDeviceRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Name = strings.TrimSpace(req.Name)
	switch {
	case req.Email == "" || req.Name == "":
		writeError(w, http.StatusBadRequest, "email and name are required")
		return
	case len(req.Name) > 64:
		writeError(w, http.StatusBadRequest, "name must be at most 64 characters")
		return
	case !validWGKey(req.PublicKey):
		writeError(w, http.StatusBadRequest, "public_key must be a base64 WireGuard key")
		return
	}

	var cfg deviceConfig
	var err error
	for range maxAllocAttempts {
		cfg, err = s.addDevice(r.Context(), req)
		// Another request on the same node took the same address between our
		// read and our insert. The transaction was rolled back; try again.
		if _, c := pgViolation(err); c != "peer_assignments_node_id_ipv4_key" {
			break
		}
	}
	if err != nil {
		respondErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, cfg)
}

func (s *Server) addDevice(ctx context.Context, req createDeviceRequest) (deviceConfig, error) {
	var cfg deviceConfig
	err := s.inTx(ctx, func(q *db.Queries) error {
		user, err := q.GetUserByEmail(ctx, req.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			return errStatus(http.StatusNotFound, "no user with this email")
		}
		if err != nil {
			return err
		}

		// Locks the subscription row until commit: a second "add device" for
		// the same user waits here, so both can't pass the limit check.
		sub, err := q.LockUsableSubscription(ctx, user.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errStatus(http.StatusForbidden, "user has no active subscription")
		}
		if err != nil {
			return err
		}

		n, err := q.CountActiveDevicesForUser(ctx, user.ID)
		if err != nil {
			return err
		}
		if n >= int64(sub.MaxDevices) {
			return errStatus(http.StatusConflict, fmt.Sprintf("device limit reached (%d)", sub.MaxDevices))
		}

		// Locks the node until commit: concurrent adds on this node take turns, so
		// they can't pick the same address. The retry in createDevice stays as a backstop.
		node, err := q.PickNode(ctx, sub.AllowedRegions) // nil regions = any node
		if errors.Is(err, pgx.ErrNoRows) {
			return errStatus(http.StatusServiceUnavailable, "no node available for this plan")
		}
		if err != nil {
			return err
		}

		dev, err := q.CreateDevice(ctx, db.CreateDeviceParams{UserID: user.ID, Name: req.Name, PublicKey: req.PublicKey})
		if err != nil {
			switch _, c := pgViolation(err); c {
			case "devices_user_name_active":
				return errStatus(http.StatusConflict, "this user already has a device with this name")
			case "devices_public_key_key":
				return errStatus(http.StatusConflict, "this public key is already registered")
			}
			return err
		}

		used, err := q.ListUsedIPv4ForNode(ctx, node.ID)
		if err != nil {
			return err
		}
		ip4, ip6, err := ipam.Next(node.Ipv4Cidr, node.Ipv6Cidr, used)
		if errors.Is(err, ipam.ErrPoolExhausted) {
			return errStatus(http.StatusServiceUnavailable, "node "+node.Name+" has no free addresses")
		}
		if err != nil {
			return err
		}
		err = q.InsertPeerAssignment(ctx, db.InsertPeerAssignmentParams{DeviceID: dev.ID, NodeID: node.ID, Ipv4: ip4, Ipv6: ip6})
		if err != nil {
			return err
		}

		cfg = deviceConfig{
			DeviceID:        dev.ID,
			Name:            dev.Name,
			Addresses:       []netip.Prefix{netip.PrefixFrom(ip4, 32), netip.PrefixFrom(ip6, 128)},
			DNS:             []netip.Addr{node.Ipv4Cidr.Addr().Next(), node.Ipv6Cidr.Addr().Next()}, // the server's .1 / ::1
			Endpoint:        netip.AddrPortFrom(node.PublicIp4, uint16(node.WgPort)).String(),
			ServerPublicKey: node.WgPublicKey,
		}
		return nil
	})
	return cfg, err
}

type deviceInfo struct {
	ID        int64       `json:"id"`
	Email     string      `json:"email"`
	Name      string      `json:"name"`
	PublicKey string      `json:"public_key"`
	CreatedAt time.Time   `json:"created_at"`
	RevokedAt *time.Time  `json:"revoked_at,omitempty"`
	NodeID    *int64      `json:"node_id,omitempty"`
	IPv4      *netip.Addr `json:"ipv4,omitempty"`
	IPv6      *netip.Addr `json:"ipv6,omitempty"`
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListDevices(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	out := make([]deviceInfo, 0, len(rows)) // [] rather than null when there are none
	for _, d := range rows {
		info := deviceInfo{
			ID: d.ID, Email: d.Email, Name: d.Name, PublicKey: d.PublicKey,
			CreatedAt: d.CreatedAt.Time, IPv4: d.Ipv4, IPv6: d.Ipv6,
		}
		if d.RevokedAt.Valid {
			info.RevokedAt = &d.RevokedAt.Time
		}
		if d.NodeID.Valid {
			info.NodeID = &d.NodeID.Int64
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id must be a positive integer")
		return
	}
	ctx := r.Context()
	err = s.inTx(ctx, func(q *db.Queries) error {
		n, err := q.RevokeDevice(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return errStatus(http.StatusNotFound, "no active device with this id")
		}
		// Frees the address right away (D-017); the device row and its usage stay.
		return q.DeletePeerAssignmentsForDevice(ctx, id)
	})
	if err != nil {
		respondErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
