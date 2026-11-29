package orders

import "testing"

func TestCanStaffMove(t *testing.T) {
	all := []string{StatusPendingPayment, StatusPaid, StatusPreparing, StatusReady, StatusPickedUp, StatusExpired}
	allowed := map[[2]string]bool{
		{StatusPaid, StatusPreparing}:  true,
		{StatusPreparing, StatusReady}: true,
		{StatusReady, StatusPickedUp}:  true,
	}
	for _, from := range all {
		for _, to := range all {
			if got := CanStaffMove(from, to); got != allowed[[2]string{from, to}] {
				t.Errorf("CanStaffMove(%s, %s) = %v", from, to, got)
			}
		}
	}
	if _, ok := NextStaffStatus(StatusPendingPayment); ok {
		t.Error("staff must not be able to mark an order paid")
	}
	if _, ok := NextStaffStatus(StatusPickedUp); ok {
		t.Error("picked_up is final")
	}
	if IsKnown("refunded") {
		t.Error("unknown status accepted")
	}
}
