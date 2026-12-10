// Package subscriptions is the only code that changes subscription state: the
// billing boundary from D-012. Stripe or Paddle webhooks will call it later.
package subscriptions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/xiinthanh/singleton-vpn/internal/db"
)

type Status string

const (
	Active   Status = "active"
	PastDue  Status = "past_due"
	Canceled Status = "canceled"
	Expired  Status = "expired"
)

var (
	ErrUnknownPlan = errors.New("subscriptions: unknown plan")
	ErrNotFound    = errors.New("subscriptions: not found")
)

// Service changes subscription state. Methods take q so they can run inside the
// caller's transaction (pass q.WithTx(tx)).
type Service interface {
	Create(ctx context.Context, q *db.Queries, userID int64, plan string, expiresAt *time.Time) (db.Subscription, error)
	SetStatus(ctx context.Context, q *db.Queries, id int64, status Status) error
}

// Postgres is the Phase 0 Service: an admin sets state by hand through vpnctl.
type Postgres struct{}

func (Postgres) Create(ctx context.Context, q *db.Queries, userID int64, plan string, expiresAt *time.Time) (db.Subscription, error) {
	p, err := q.GetPlanByName(ctx, plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Subscription{}, ErrUnknownPlan
	}
	if err != nil {
		return db.Subscription{}, err
	}
	var exp pgtype.Timestamptz // invalid (NULL) = no end date
	if expiresAt != nil {
		exp = pgtype.Timestamptz{Time: *expiresAt, Valid: true}
	}
	return q.CreateSubscription(ctx, db.CreateSubscriptionParams{UserID: userID, PlanID: p.ID, ExpiresAt: exp})
}

func (Postgres) SetStatus(ctx context.Context, q *db.Queries, id int64, status Status) error {
	switch status {
	case Active, PastDue, Canceled, Expired:
	default:
		return fmt.Errorf("subscriptions: invalid status %q", status)
	}
	n, err := q.SetSubscriptionStatus(ctx, db.SetSubscriptionStatusParams{ID: id, Status: string(status)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
