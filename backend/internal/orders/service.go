package orders

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/db"
)

type Service struct {
	store *db.Store
	// settler and settleGate are set by SetSettler (verify-on-read).
	settler    Settler
	settleGate *attemptGate
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

const expireBatch = 100

// ExpireDue expires every pending order whose payment window has closed
// and releases its stock, in batches. It returns how many orders expired.
func (s *Service) ExpireDue(ctx context.Context, now time.Time) (int, error) {
	total := 0
	for {
		var n int
		err := s.store.InTx(ctx, func(q *db.Queries) error {
			ids, err := q.ExpireDueOrders(ctx, db.ExpireDueOrdersParams{Now: now, BatchSize: expireBatch})
			if err != nil || len(ids) == 0 {
				return err
			}
			n = len(ids)
			return q.ReleaseStockForOrders(ctx, ids)
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < expireBatch {
			return total, nil
		}
	}
}

// ExpireNow expires one pending order straight away and releases its
// stock. It is used when a payment could not even be started. It reports
// whether the order was still pending.
func (s *Service) ExpireNow(ctx context.Context, id uuid.UUID) (bool, error) {
	var expired bool
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.ExpireOrder(ctx, id)
		if err != nil || n == 0 {
			return err
		}
		expired = true
		return q.ReleaseStockForOrders(ctx, []uuid.UUID{id})
	})
	return expired, err
}

// ItemDTO is one line of an order.
type ItemDTO struct {
	ProductID      int64  `json:"productId"`
	Name           string `json:"name"`
	UnitPriceMinor int64  `json:"unitPriceMinor"`
	Quantity       int32  `json:"quantity"`
	LineTotalMinor int64  `json:"lineTotalMinor"`
}

// PaymentDTO tells the browser how to open the payment window for an
// order that is still waiting for payment.
type PaymentDTO struct {
	Provider         string `json:"provider"`
	Reference        string `json:"reference"`
	AccessCode       string `json:"accessCode,omitempty"`
	AuthorizationURL string `json:"authorizationUrl,omitempty"`
}

// OrderDTO is how an order appears in API responses.
type OrderDTO struct {
	ID         uuid.UUID   `json:"id"`
	Status     string      `json:"status"`
	PickupDate string      `json:"pickupDate"`
	TotalMinor int64       `json:"totalMinor"`
	Currency   string      `json:"currency"`
	Reference  string      `json:"reference"`
	CreatedAt  time.Time   `json:"createdAt"`
	ExpiresAt  time.Time   `json:"expiresAt"`
	PaidAt     *time.Time  `json:"paidAt"`
	Items      []ItemDTO   `json:"items"`
	Payment    *PaymentDTO `json:"payment,omitempty"`
}

// ToDTO converts an order and its items. Payment details are included only
// while the order is waiting for payment.
func ToDTO(o db.Order, items []db.OrderItem) OrderDTO {
	dto := OrderDTO{
		ID: o.ID, Status: o.Status, PickupDate: bakery.FormatDate(o.PickupDate), TotalMinor: o.TotalMinor,
		Currency: o.Currency, Reference: o.ProviderReference, CreatedAt: o.CreatedAt, ExpiresAt: o.ExpiresAt,
		PaidAt: o.PaidAt, Items: make([]ItemDTO, 0, len(items)),
	}
	for _, it := range items {
		dto.Items = append(dto.Items, ItemDTO{
			ProductID: it.ProductID, Name: it.ProductName, UnitPriceMinor: it.UnitPriceMinor,
			Quantity: it.Quantity, LineTotalMinor: it.UnitPriceMinor * int64(it.Quantity),
		})
	}
	if o.Status == StatusPendingPayment {
		p := &PaymentDTO{Provider: o.Provider, Reference: o.ProviderReference}
		if o.PaymentAccessCode != nil {
			p.AccessCode = *o.PaymentAccessCode
		}
		if o.PaymentUrl != nil {
			p.AuthorizationURL = *o.PaymentUrl
		}
		dto.Payment = p
	}
	return dto
}

// itemsByOrder loads the items of several orders in one query.
func (s *Service) itemsByOrder(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]db.OrderItem, error) {
	out := make(map[uuid.UUID][]db.OrderItem, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	items, err := s.store.ListOrderItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		out[it.OrderID] = append(out[it.OrderID], it)
	}
	return out, nil
}
