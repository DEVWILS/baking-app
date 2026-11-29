// Package orders owns the order lifecycle:
//
//	pending_payment → paid → preparing → ready → picked_up
//	pending_payment → expired
//
// Only a verified payment moves an order to paid and only the sweeper
// expires one; staff can move a paid order one step forward at a time.
package orders

const (
	StatusPendingPayment = "pending_payment"
	StatusPaid           = "paid"
	StatusPreparing      = "preparing"
	StatusReady          = "ready"
	StatusPickedUp       = "picked_up"
	StatusExpired        = "expired"
)

// staffNext maps each status staff may advance to the one step after it.
var staffNext = map[string]string{
	StatusPaid:      StatusPreparing,
	StatusPreparing: StatusReady,
	StatusReady:     StatusPickedUp,
}

// NextStaffStatus returns the status staff may move an order to next, if
// any.
func NextStaffStatus(from string) (string, bool) {
	to, ok := staffNext[from]
	return to, ok
}

// CanStaffMove reports whether staff may move an order from one status to
// another. Only a single step forward is allowed.
func CanStaffMove(from, to string) bool {
	next, ok := staffNext[from]
	return ok && next == to
}

// IsKnown reports whether s is a status in the lifecycle.
func IsKnown(s string) bool {
	switch s {
	case StatusPendingPayment, StatusPaid, StatusPreparing, StatusReady, StatusPickedUp, StatusExpired:
		return true
	}
	return false
}
