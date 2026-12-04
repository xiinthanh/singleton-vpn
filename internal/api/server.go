package api

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xiinthanh/singleton-vpn/internal/agentapi"
	"github.com/xiinthanh/singleton-vpn/internal/db"
	"github.com/xiinthanh/singleton-vpn/internal/subscriptions"
)

type Server struct {
	pool       *pgxpool.Pool // for transactions: s.pool.Begin(ctx)
	q          *db.Queries   // for single queries outside a transaction
	subs       subscriptions.Service
	adminToken string
}

func New(pool *pgxpool.Pool, subs subscriptions.Service, adminToken string) *Server {
	return &Server{pool: pool, q: db.New(pool), subs: subs, adminToken: adminToken}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)

	// vpnctl. Part 4 wraps these in admin-token auth.
	mux.HandleFunc("POST /v1/admin/users", notImplemented)
	mux.HandleFunc("POST /v1/admin/nodes", notImplemented)
	mux.HandleFunc("POST /v1/admin/devices", notImplemented)
	mux.HandleFunc("GET /v1/admin/devices", notImplemented)
	mux.HandleFunc("DELETE /v1/admin/devices/{id}", notImplemented)

	// Node agent. Part 4 wraps these in agent-token auth.
	mux.HandleFunc("GET "+agentapi.PeersPath, notImplemented)
	mux.HandleFunc("POST "+agentapi.UsagePath, notImplemented)

	return mux
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.pool.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}
