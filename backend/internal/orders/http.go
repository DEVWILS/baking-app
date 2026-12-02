package orders

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
)

// List serves GET /api/v1/orders: the signed-in customer's own orders.
// Up to three of the newest pending ones are first checked with the
// payment provider (see SetSettler).
func (s *Service) List(w http.ResponseWriter, r *http.Request) {
	user, err := auth.UserFrom(r.Context())
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrUnauthenticated)
		return
	}
	rows, err := s.store.ListOrdersForUser(r.Context(), user.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.settle(r.Context(), newestPending(rows, settleListLimit)) {
		rows, err = s.store.ListOrdersForUser(r.Context(), user.ID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	ids := make([]uuid.UUID, len(rows))
	for i, o := range rows {
		ids[i] = o.ID
	}
	items, err := s.itemsByOrder(r.Context(), ids)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]OrderDTO, len(rows))
	for i, o := range rows {
		out[i] = ToDTO(o, items[o.ID])
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": out})
}

// Get serves GET /api/v1/orders/{id}. Another customer's order, or an id
// that is not a UUID, is a plain 404: the response never reveals whether
// the order exists. A pending order is first checked with the payment
// provider (see SetSettler).
func (s *Service) Get(w http.ResponseWriter, r *http.Request) {
	user, err := auth.UserFrom(r.Context())
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrUnauthenticated)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	params := db.GetOrderForUserParams{ID: id, UserID: user.ID}
	o, err := s.store.GetOrderForUser(r.Context(), params)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if s.settle(r.Context(), []db.Order{o}) {
		if o, err = s.store.GetOrderForUser(r.Context(), params); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	items, err := s.itemsByOrder(r.Context(), []uuid.UUID{o.ID})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": ToDTO(o, items[o.ID])})
}

// AdminOrderDTO is an order as the staff board shows it.
type AdminOrderDTO struct {
	OrderDTO
	Customer       Customer `json:"customer"`
	RefundRequired bool     `json:"refundRequired"`
	NextStatus     *string  `json:"nextStatus"`
}

type Customer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// AdminList serves GET /api/v1/admin/orders?date=&status=.
func (s *Service) AdminList(w http.ResponseWriter, r *http.Request) {
	var params db.ListOrdersForAdminParams
	if raw := r.URL.Query().Get("date"); raw != "" {
		day, err := bakery.ParseDate(raw)
		if err != nil {
			httpx.WriteError(w, r, httpx.E(http.StatusBadRequest, "invalid_date", "Dates must look like 2026-11-28."))
			return
		}
		params.PickupDate = &day
	}
	if raw := r.URL.Query().Get("status"); raw != "" {
		if !IsKnown(raw) {
			httpx.WriteError(w, r, httpx.Invalid("Unknown order status."))
			return
		}
		params.Status = &raw
	}
	rows, err := s.store.ListOrdersForAdmin(r.Context(), params)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.Order.ID
	}
	items, err := s.itemsByOrder(r.Context(), ids)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]AdminOrderDTO, len(rows))
	for i, row := range rows {
		out[i] = adminDTO(row.Order, items[row.Order.ID], row.CustomerName, row.CustomerEmail, row.RefundRequired)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"orders": out})
}

func adminDTO(o db.Order, items []db.OrderItem, name, email string, refund bool) AdminOrderDTO {
	dto := AdminOrderDTO{
		OrderDTO:       ToDTO(o, items),
		Customer:       Customer{Name: name, Email: email},
		RefundRequired: refund,
	}
	// Staff never need the payment access code.
	dto.Payment = nil
	if next, ok := NextStaffStatus(o.Status); ok {
		dto.NextStatus = &next
	}
	return dto
}

// StatusInput is the body of PATCH /admin/orders/{id}/status.
type StatusInput struct {
	Status string `json:"status"`
}

// AdminSetStatus serves PATCH /api/v1/admin/orders/{id}/status. The move
// must be exactly one step forward, and the update is guarded by the
// status the order had when it was checked, so two staff clicking at once
// cannot skip a step.
func (s *Service) AdminSetStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	var in StatusInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !IsKnown(in.Status) {
		httpx.WriteError(w, r, httpx.Invalid("Unknown order status."))
		return
	}
	current, err := s.store.GetOrder(r.Context(), id)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !CanStaffMove(current.Status, in.Status) {
		msg := "An order that is " + current.Status + " can't be moved to " + in.Status + "."
		if next, ok := NextStaffStatus(current.Status); ok {
			msg += " Its next step is " + next + "."
		}
		httpx.WriteError(w, r, httpx.E(http.StatusConflict, "illegal_transition", msg))
		return
	}
	updated, err := s.store.TransitionOrderStatus(r.Context(), db.TransitionOrderStatusParams{
		ID: id, FromStatus: current.Status, ToStatus: in.Status,
	})
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.E(http.StatusConflict, "conflict", "Someone else just changed this order. Refresh and try again."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Logger(r.Context()).Info("order status changed", "order_id", id, "from", current.Status, "to", updated.Status)

	items, err := s.itemsByOrder(r.Context(), []uuid.UUID{id})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	owner, err := s.store.GetUserByID(r.Context(), updated.UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"order": adminDTO(updated, items[id], owner.Name, owner.Email, false)})
}
