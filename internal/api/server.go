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
	admin := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.requireAdmin(h)) }
	agent := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.requireAgent(h)) }

	mux.HandleFunc("GET /healthz", s.healthz) // no auth: Docker healthcheck

	admin("POST /v1/admin/users", notImplemented)
	admin("POST /v1/admin/nodes", s.createNode)
	admin("POST /v1/admin/devices", notImplemented)
	admin("GET /v1/admin/devices", notImplemented)
	admin("DELETE /v1/admin/devices/{id}", notImplemented)

	agent("GET "+agentapi.PeersPath, notImplemented)
	agent("POST "+agentapi.UsagePath, notImplemented)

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
