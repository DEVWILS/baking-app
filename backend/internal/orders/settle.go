package orders

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/devwils/baking-app/backend/internal/db"
)

// Settler confirms a pending order's payment directly with the payment
// provider. It is a safety net for a webhook that is late or never comes,
// and it follows the same rule as the webhook: the order becomes paid only
// if the provider's verify endpoint agrees on status, amount and currency.
// The app package implements it with the payments module, which orders
// cannot import.
type Settler interface {
	// SettlePending checks one pending order. Failures are logged, not
	// returned: the order is simply left as it was.
	SettlePending(ctx context.Context, order db.Order)
}

const (
	// settleEvery is the shortest time between two attempts for one order.
	settleEvery = 10 * time.Second
	// settleListLimit is how many pending orders, newest first, one list
	// request may check.
	settleListLimit = 3
	// settleMemory is how many orders the throttle remembers at once.
	settleMemory = 10_000
)

// SetSettler turns on verify-on-read: before answering with a customer's
// own pending orders, the service asks st to confirm them. now is the
// throttle's clock. Call it before the service handles requests.
func (s *Service) SetSettler(st Settler, now func() time.Time) {
	s.settler = st
	s.settleGate = newAttemptGate(settleEvery, settleMemory, now)
}

// settle asks the settler about each pending order the throttle lets
// through and reports whether it asked about any. The checks run at the
// same time, so a slow provider delays the response by one timeout, not
// one per order.
func (s *Service) settle(ctx context.Context, candidates []db.Order) bool {
	if s.settler == nil {
		return false
	}
	var wg sync.WaitGroup
	asked := false
	for _, o := range candidates {
		if o.Status != StatusPendingPayment || !s.settleGate.allow(o.ID) {
			continue
		}
		asked = true
		wg.Go(func() { s.settler.SettlePending(ctx, o) })
	}
	wg.Wait()
	return asked
}

// newestPending returns up to n pending orders from rows, which are sorted
// newest first.
func newestPending(rows []db.Order, n int) []db.Order {
	var out []db.Order
	for _, o := range rows {
		if len(out) == n {
			break
		}
		if o.Status == StatusPendingPayment {
			out = append(out, o)
		}
	}
	return out
}

// attemptGate allows one attempt per order per interval, safely across
// concurrent requests. It remembers at most max orders: when full, it
// forgets those whose interval has passed and, if it is still full,
// refuses new orders until some do, so memory stays bounded and the
// provider is asked about at most max orders per interval.
type attemptGate struct {
	mu    sync.Mutex
	every time.Duration
	max   int
	now   func() time.Time
	last  map[uuid.UUID]time.Time
}

func newAttemptGate(every time.Duration, max int, now func() time.Time) *attemptGate {
	if now == nil {
		now = time.Now
	}
	return &attemptGate{every: every, max: max, now: now, last: make(map[uuid.UUID]time.Time)}
}

// allow reports whether an attempt for id may run now and, if so, records
// it.
func (g *attemptGate) allow(id uuid.UUID) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	last, seen := g.last[id]
	if seen && now.Sub(last) < g.every {
		return false
	}
	if !seen && len(g.last) >= g.max {
		for k, t := range g.last {
			if now.Sub(t) >= g.every {
				delete(g.last, k)
			}
		}
		if len(g.last) >= g.max {
			return false
		}
	}
	g.last[id] = now
	return true
}
