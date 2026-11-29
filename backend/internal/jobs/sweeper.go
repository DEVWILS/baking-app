// Package jobs runs the API's periodic housekeeping in one goroutine.
package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/menu"
	"github.com/devwils/baking-app/backend/internal/orders"
)

// Sweeper expires unpaid orders (releasing their stock), prunes expired
// sessions, and keeps the pickup window's bake days open for sale.
type Sweeper struct {
	store    *db.Store
	orders   *orders.Service
	menu     *menu.Service
	interval time.Duration
	log      *slog.Logger
	now      func() time.Time
}

func NewSweeper(store *db.Store, ord *orders.Service, m *menu.Service, interval time.Duration, log *slog.Logger, now func() time.Time) *Sweeper {
	if now == nil {
		now = time.Now
	}
	return &Sweeper{store: store, orders: ord, menu: m, interval: interval, log: log.With("component", "sweeper"), now: now}
}

// Run sweeps once straight away and then every interval until ctx ends.
func (s *Sweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		s.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce does one sweep. A failing step is logged and the rest still run.
func (s *Sweeper) RunOnce(ctx context.Context) {
	if n, err := s.orders.ExpireDue(ctx, s.now()); err != nil {
		s.log.Error("expiring orders failed", "error", err.Error())
	} else if n > 0 {
		s.log.Info("expired unpaid orders and released their stock", "count", n)
	}
	if n, err := s.store.DeleteExpiredSessions(ctx); err != nil {
		s.log.Error("pruning sessions failed", "error", err.Error())
	} else if n > 0 {
		s.log.Info("pruned expired sessions", "count", n)
	}
	if err := s.menu.OpenBakeDays(ctx); err != nil {
		s.log.Error("opening bake days failed", "error", err.Error())
	}
}
