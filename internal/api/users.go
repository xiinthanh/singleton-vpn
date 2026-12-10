package api

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/xiinthanh/singleton-vpn/internal/db"
	"github.com/xiinthanh/singleton-vpn/internal/subscriptions"
)

type createUserRequest struct {
	Email     string     `json:"email"`
	Plan      string     `json:"plan"`
	ExpiresAt *time.Time `json:"expires_at"` // optional, RFC 3339: "2027-12-31T00:00:00Z"
}

type createUserResponse struct {
	ID             int64      `json:"id"`
	Email          string     `json:"email"`
	SubscriptionID int64      `json:"subscription_id"`
	Plan           string     `json:"plan"`
	ExpiresAt      *time.Time `json:"expires_at"`
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email)) // the DB requires lower case
	req.Plan = strings.TrimSpace(req.Plan)
	if a, err := mail.ParseAddress(req.Email); err != nil || a.Address != req.Email {
		writeError(w, http.StatusBadRequest, "email is not a valid address")
		return
	}
	if req.Plan == "" {
		writeError(w, http.StatusBadRequest, "plan is required")
		return
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		writeError(w, http.StatusBadRequest, "expires_at must be in the future")
		return
	}

	ctx := r.Context()
	var resp createUserResponse
	err := s.inTx(ctx, func(q *db.Queries) error {
		u, err := q.CreateUser(ctx, req.Email)
		if err != nil {
			if _, c := pgViolation(err); c == "users_email_key" {
				return errStatus(http.StatusConflict, "a user with this email already exists")
			}
			return err
		}
		sub, err := s.subs.Create(ctx, q, u.ID, req.Plan, req.ExpiresAt)
		if errors.Is(err, subscriptions.ErrUnknownPlan) {
			return errStatus(http.StatusBadRequest, "unknown plan "+strconv.Quote(req.Plan))
		}
		if err != nil {
			return err
		}
		resp = createUserResponse{ID: u.ID, Email: u.Email, SubscriptionID: sub.ID, Plan: req.Plan, ExpiresAt: req.ExpiresAt}
		return nil
	})

	if err != nil {
		respondErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}
