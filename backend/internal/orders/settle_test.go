package orders

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/devwils/baking-app/backend/internal/db"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestAttemptGateAllowsOnePerInterval(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newAttemptGate(10*time.Second, 100, clock.now)
	a, b := uuid.New(), uuid.New()

	if !g.allow(a) {
		t.Fatal("first attempt refused")
	}
	if g.allow(a) {
		t.Fatal("second attempt at once allowed")
	}
	if !g.allow(b) {
		t.Fatal("another order was held back")
	}
	clock.advance(9 * time.Second)
	if g.allow(a) {
		t.Fatal("attempt after 9s allowed")
	}
	clock.advance(time.Second)
	if !g.allow(a) {
		t.Fatal("attempt after 10s refused")
	}
	if g.allow(a) {
		t.Fatal("the new attempt did not restart the interval")
	}
}

func TestAttemptGateStaysBounded(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}
	g := newAttemptGate(10*time.Second, 2, clock.now)
	a, b, c := uuid.New(), uuid.New(), uuid.New()

	if !g.allow(a) || !g.allow(b) {
		t.Fatal("attempts refused before the gate was full")
	}
	// Full of recent attempts: a new order waits rather than growing the map.
	if g.allow(c) {
		t.Fatal("new order allowed while the gate is full of recent attempts")
	}
	if len(g.last) != 2 {
		t.Fatalf("gate remembers %d orders, want 2", len(g.last))
	}
	// Once those attempts are old, they are forgotten to make room.
	clock.advance(10 * time.Second)
	if !g.allow(c) {
		t.Fatal("new order refused after old entries expired")
	}
	if len(g.last) != 1 {
		t.Fatalf("gate remembers %d orders after evicting, want 1", len(g.last))
	}
}

func TestAttemptGateUnderConcurrentRequests(t *testing.T) {
	g := newAttemptGate(10*time.Second, 100, nil)
	id := uuid.New()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		allowed int
	)
	for range 50 {
		wg.Go(func() {
			if g.allow(id) {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if allowed != 1 {
		t.Fatalf("%d concurrent attempts allowed, want 1", allowed)
	}
}

func TestNewestPending(t *testing.T) {
	ids := make([]uuid.UUID, 6)
	for i := range ids {
		ids[i] = uuid.New()
	}
	// Newest first, as ListOrdersForUser returns them.
	rows := []db.Order{
		{ID: ids[0], Status: StatusPaid},
		{ID: ids[1], Status: StatusPendingPayment},
		{ID: ids[2], Status: StatusExpired},
		{ID: ids[3], Status: StatusPendingPayment},
		{ID: ids[4], Status: StatusPendingPayment},
		{ID: ids[5], Status: StatusPendingPayment},
	}
	got := newestPending(rows, 3)
	if len(got) != 3 || got[0].ID != ids[1] || got[1].ID != ids[3] || got[2].ID != ids[4] {
		t.Fatalf("newestPending picked %v", got)
	}
	if len(newestPending(rows[:3], 3)) != 1 {
		t.Fatal("expected only the one pending order")
	}
}
