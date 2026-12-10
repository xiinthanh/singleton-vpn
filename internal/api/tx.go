package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/xiinthanh/singleton-vpn/internal/db"
)

// inTx runs fn in one transaction. It commits if fn returns nil and rolls
// back otherwise, so a failed request leaves no half-written rows.
func (s *Server) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(s.q.WithTx(tx))
	})
}

// httpError is an error that already knows its HTTP status, so code deep
// inside a transaction can say "404" without writing the response itself.
type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

func errStatus(status int, msg string) error { return &httpError{status, msg} }

// respondErr sends err with its own status if it is an httpError, else a 500.
func respondErr(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, he.status, he.msg)
		return
	}
	serverError(w, r, err)
}
