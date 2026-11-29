// Package checkout turns a cart into a pending order and starts its
// payment. The browser sends only product ids, quantities and a pickup
// date; every price comes from the database.
package checkout

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
	"github.com/devwils/baking-app/backend/internal/orders"
	"github.com/devwils/baking-app/backend/internal/payments"
)

const (
	MaxLines        = 20
	MaxQtyPerLine   = 24
	referencePrefix = "ch-"
)

var (
	ErrPaymentUnavailable = httpx.E(http.StatusBadGateway, "payment_unavailable",
		"We couldn't start the payment just now, so nothing was charged and your items were released. Please try again.")
	errProductUnavailable = httpx.E(http.StatusConflict, "product_unavailable",
		"Something in your basket is no longer on the menu. Please review your basket.")
)

// soldOut says which product ran out.
func soldOut(name, day string) error {
	return httpx.E(http.StatusConflict, "sold_out",
		fmt.Sprintf("Sorry, there isn't enough %s left for %s. Please lower the quantity or pick another day.", name, day))
}

type Config struct {
	Currency      string
	PaymentWindow time.Duration
	AppBaseURL    string
	Now           func() time.Time
}

type Service struct {
	store    *db.Store
	orders   *orders.Service
	provider payments.Provider
	calendar bakery.Calendar
	cfg      Config
	now      func() time.Time
}

func NewService(store *db.Store, ord *orders.Service, provider payments.Provider, cal bakery.Calendar, cfg Config) *Service {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, orders: ord, provider: provider, calendar: cal, cfg: cfg, now: now}
}

// ItemInput is one cart line.
type ItemInput struct {
	ProductID int64 `json:"productId"`
	Quantity  int32 `json:"quantity"`
}

// Input is the body of POST /api/v1/checkout.
type Input struct {
	Items      []ItemInput `json:"items"`
	PickupDate string      `json:"pickupDate"`
}

type line struct {
	productID int64
	qty       int32
}

// normalise validates the cart, merges repeated products and sorts lines
// by product id. The fixed order means concurrent checkouts always lock
// inventory rows in the same sequence and cannot deadlock.
func (s *Service) normalise(in Input) ([]line, time.Time, error) {
	day, err := bakery.ParseDate(in.PickupDate)
	if err != nil {
		return nil, time.Time{}, httpx.E(http.StatusBadRequest, "invalid_pickup_date", "Choose a pickup date.")
	}
	if !s.calendar.InWindow(day) {
		return nil, time.Time{}, httpx.E(http.StatusBadRequest, "invalid_pickup_date", "That pickup date isn't open for orders.")
	}
	if len(in.Items) == 0 {
		return nil, time.Time{}, httpx.Invalid("Your basket is empty.")
	}
	merged := map[int64]int32{}
	for _, it := range in.Items {
		if it.ProductID <= 0 {
			return nil, time.Time{}, httpx.Invalid("Every item needs a product id.")
		}
		if it.Quantity < 1 || it.Quantity > MaxQtyPerLine {
			return nil, time.Time{}, httpx.Invalid(fmt.Sprintf("Quantities must be from 1 to %d.", MaxQtyPerLine))
		}
		merged[it.ProductID] += it.Quantity
		if merged[it.ProductID] > MaxQtyPerLine {
			return nil, time.Time{}, httpx.Invalid(fmt.Sprintf("You can order at most %d of one item.", MaxQtyPerLine))
		}
	}
	if len(merged) > MaxLines {
		return nil, time.Time{}, httpx.Invalid(fmt.Sprintf("A basket can hold at most %d different items.", MaxLines))
	}
	lines := make([]line, 0, len(merged))
	for id, q := range merged {
		lines = append(lines, line{productID: id, qty: q})
	}
	slices.SortFunc(lines, func(a, b line) int { return cmp.Compare(a.productID, b.productID) })
	return lines, day, nil
}

// Checkout prices the cart, reserves stock and creates a pending order in
// one transaction, then starts the payment outside it. If the payment
// cannot start, the order is expired at once and its stock released.
func (s *Service) Checkout(ctx context.Context, user db.User, in Input) (orders.OrderDTO, error) {
	lines, day, err := s.normalise(in)
	if err != nil {
		return orders.OrderDTO{}, err
	}
	reference, err := newReference()
	if err != nil {
		return orders.OrderDTO{}, err
	}

	var order db.Order
	var items []db.OrderItem
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		ids := make([]int64, len(lines))
		for i, l := range lines {
			ids[i] = l.productID
		}
		products, err := q.GetProductsByIDs(ctx, ids)
		if err != nil {
			return err
		}
		byID := make(map[int64]db.Product, len(products))
		for _, p := range products {
			byID[p.ID] = p
		}

		var total int64
		for _, l := range lines {
			p, ok := byID[l.productID]
			if !ok {
				return errProductUnavailable
			}
			// The guarded UPDATE: it matches no row when the day is sold
			// out or was never opened for this product.
			_, err := q.ReserveStock(ctx, db.ReserveStockParams{Qty: l.qty, ProductID: l.productID, BakeDate: day})
			if db.IsNoRows(err) {
				return soldOut(p.Name, bakery.FormatDate(day))
			}
			if err != nil {
				return err
			}
			total += p.PriceMinor * int64(l.qty)
		}

		order, err = q.CreateOrder(ctx, db.CreateOrderParams{
			UserID:            user.ID,
			PickupDate:        day,
			TotalMinor:        total,
			Currency:          s.cfg.Currency,
			Provider:          s.provider.Name(),
			ProviderReference: reference,
			ExpiresAt:         s.now().Add(s.cfg.PaymentWindow),
		})
		if err != nil {
			return err
		}
		for _, l := range lines {
			p := byID[l.productID]
			item, err := q.CreateOrderItem(ctx, db.CreateOrderItemParams{
				OrderID: order.ID, ProductID: p.ID, ProductName: p.Name, UnitPriceMinor: p.PriceMinor, Quantity: l.qty,
			})
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		return nil
	})
	if err != nil {
		return orders.OrderDTO{}, err
	}

	log := httpx.Logger(ctx).With("order_id", order.ID, "reference", reference)
	log.Info("order created", "total_minor", order.TotalMinor, "pickup_date", bakery.FormatDate(day))

	init, err := s.provider.Initialize(ctx, payments.InitRequest{
		Reference:   reference,
		Email:       user.Email,
		AmountMinor: order.TotalMinor,
		Currency:    order.Currency,
		CallbackURL: s.cfg.AppBaseURL + "/orders/" + order.ID.String(),
		Metadata:    map[string]string{"order_id": order.ID.String()},
	})
	if err != nil {
		log.Error("payment initialize failed; releasing the order", "error", err.Error())
		// A fresh context: the release must happen even if the client hung up.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, expErr := s.orders.ExpireNow(releaseCtx, order.ID); expErr != nil {
			// The sweeper will release it when the payment window closes.
			log.Error("releasing the order failed", "error", expErr.Error())
		}
		return orders.OrderDTO{}, ErrPaymentUnavailable
	}
	if err := s.store.SetOrderPaymentSession(ctx, db.SetOrderPaymentSessionParams{
		ID: order.ID, AccessCode: &init.AccessCode, PaymentUrl: nonEmpty(init.AuthorizationURL),
	}); err != nil {
		return orders.OrderDTO{}, err
	}
	order.PaymentAccessCode = &init.AccessCode
	order.PaymentUrl = nonEmpty(init.AuthorizationURL)
	return orders.ToDTO(order, items), nil
}

// Handle serves POST /api/v1/checkout.
func (s *Service) Handle(w http.ResponseWriter, r *http.Request) {
	user, err := auth.UserFrom(r.Context())
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrUnauthenticated)
		return
	}
	var in Input
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dto, err := s.Checkout(r.Context(), user, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"order": dto})
}

func newReference() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return referencePrefix + hex.EncodeToString(b), nil
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
