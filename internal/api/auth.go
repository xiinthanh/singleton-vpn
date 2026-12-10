package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/xiinthanh/singleton-vpn/internal/db"
)

// bearerToken returns the token from "Authorization: Bearer <token>".
func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	return h[len(prefix):], true
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "unauthorized")
}

// requireAdmin lets a request through only with the admin token (D-016).
func (s *Server) requireAdmin(next http.Handler) http.Handler {
	want := hashToken(s.adminToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := bearerToken(r)
		if !ok || subtle.ConstantTimeCompare(hashToken(got), want) != 1 {
			unauthorized(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey int

const nodeKey ctxKey = 0

// requireAgent finds the node that owns the bearer token and stores it in the
// request context. The node's identity comes only from its token (D-016).
func (s *Server) requireAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			unauthorized(w)
			return
		}
		node, err := s.q.GetNodeByTokenHash(r.Context(), hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			unauthorized(w)
			return
		}
		if err != nil {
			serverError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), nodeKey, node)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// nodeFrom returns the node stored by requireAgent. Only call it in agent handlers.
func nodeFrom(ctx context.Context) db.Node {
	return ctx.Value(nodeKey).(db.Node)
}
