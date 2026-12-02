// Package app wires the modules into one HTTP handler.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/checkout"
	"github.com/devwils/baking-app/backend/internal/config"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
	"github.com/devwils/baking-app/backend/internal/jobs"
	"github.com/devwils/baking-app/backend/internal/menu"
	"github.com/devwils/baking-app/backend/internal/orders"
	"github.com/devwils/baking-app/backend/internal/payments"
	"github.com/devwils/baking-app/backend/internal/payments/fake"
	"github.com/devwils/baking-app/backend/internal/payments/paystack"
)

// RateLimits sets the per-IP limits. Each allows Burst requests at once,
// then one per Every.
type RateLimits struct {
	AuthEvery     time.Duration
	AuthBurst     int
	CheckoutEvery time.Duration
	CheckoutBurst int
}

var DefaultRateLimits = RateLimits{
	AuthEvery: 6 * time.Second, AuthBurst: 10,
	CheckoutEvery: 6 * time.Second, CheckoutBurst: 10,
}

type Deps struct {
	Config     config.Config
	Store      *db.Store
	Provider   payments.Provider
	Logger     *slog.Logger
	RateLimits *RateLimits
	// Now replaces the clock, for tests.
	Now func() time.Time
}

// App exposes the handler and the services behind it, which tests and the
// main function both use.
type App struct {
	Handler  http.Handler
	Auth     *auth.Service
	Menu     *menu.Service
	Orders   *orders.Service
	Checkout *checkout.Service
	Payments *payments.Service
	Sweeper  *jobs.Sweeper
	Calendar bakery.Calendar
}

func New(d Deps) *App {
	cfg := d.Config
	now := d.Now
	if now == nil {
		now = time.Now
	}
	limits := DefaultRateLimits
	if d.RateLimits != nil {
		limits = *d.RateLimits
	}
	cal := bakery.Calendar{Location: cfg.BakeryLocation, WindowDays: cfg.PickupWindowDays, Now: now}

	authSvc := auth.NewService(d.Store)
	authHandlers := auth.NewHandlers(authSvc, cfg.CookieSecure)
	menuSvc := menu.NewService(d.Store, cal, cfg.Currency)
	orderSvc := orders.NewService(d.Store)
	paymentSvc := payments.NewService(d.Store)
	checkoutSvc := checkout.NewService(d.Store, orderSvc, d.Provider, cal, checkout.Config{
		Currency: cfg.Currency, PaymentWindow: cfg.PaymentWindow, AppBaseURL: cfg.AppBaseURL, Now: now,
	})
	sweeper := jobs.NewSweeper(d.Store, orderSvc, menuSvc, cfg.SweepInterval, d.Logger, now)
	orderSvc.SetSettler(verifyOnRead{provider: d.Provider, payments: paymentSvc}, now)

	authLimit := httpx.Limit(httpx.NewRateLimiter(limits.AuthEvery, limits.AuthBurst), cfg.ProxyHops)
	checkoutLimit := httpx.Limit(httpx.NewRateLimiter(limits.CheckoutEvery, limits.CheckoutBurst), cfg.ProxyHops)
	user := authSvc.RequireUser
	admin := authSvc.RequireAdmin
	fn := func(f http.HandlerFunc) http.Handler { return f }

	mux := http.NewServeMux()

	// Health
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Store.Pool.Ping(ctx); err != nil {
			httpx.Logger(r.Context()).Warn("readiness check failed", "error", err.Error())
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	// Menu
	mux.HandleFunc("GET /api/v1/products", menuSvc.ListProducts)
	mux.HandleFunc("GET /api/v1/products/{slug}", menuSvc.GetProduct)

	// Auth
	mux.Handle("POST /api/v1/auth/register", authLimit(fn(authHandlers.Register)))
	mux.Handle("POST /api/v1/auth/login", authLimit(fn(authHandlers.Login)))
	mux.HandleFunc("POST /api/v1/auth/logout", authHandlers.Logout)
	mux.Handle("GET /api/v1/auth/me", user(fn(authHandlers.Me)))

	// Checkout and orders
	mux.Handle("POST /api/v1/checkout", checkoutLimit(user(fn(checkoutSvc.Handle))))
	mux.Handle("GET /api/v1/orders", user(fn(orderSvc.List)))
	mux.Handle("GET /api/v1/orders/{id}", user(fn(orderSvc.Get)))

	// Admin
	mux.Handle("GET /api/v1/admin/orders", admin(fn(orderSvc.AdminList)))
	mux.Handle("PATCH /api/v1/admin/orders/{id}/status", admin(fn(orderSvc.AdminSetStatus)))
	mux.Handle("GET /api/v1/admin/products", admin(fn(menuSvc.AdminListProducts)))
	mux.Handle("POST /api/v1/admin/products", admin(fn(menuSvc.AdminCreateProduct)))
	mux.Handle("PATCH /api/v1/admin/products/{id}", admin(fn(menuSvc.AdminUpdateProduct)))
	mux.Handle("PUT /api/v1/admin/inventory", admin(fn(menuSvc.AdminPutInventory)))

	// Payments
	switch p := d.Provider.(type) {
	case *fake.Provider:
		mux.Handle("POST /api/v1/dev/fake-payments/{id}/pay", user(fake.PayHandler(p, paymentSvc, d.Store)))
	default:
		if d.Provider.Name() == paystack.Name {
			var ips []string
			if cfg.PaystackIPAllowlist {
				ips = cfg.PaystackIPs
			}
			// Paystack calls the API's own host, not the Vercel rewrite that
			// browsers go through, so at most the host's proxy is in front.
			mux.Handle("POST /api/v1/webhooks/paystack", paystack.WebhookHandler(paymentSvc, d.Provider, paystack.WebhookOptions{
				SigningSecret: cfg.PaystackWebhookSecret, SecretKey: cfg.PaystackSecretKey,
				AllowedIPs: ips, ProxyHops: min(cfg.ProxyHops, 1), Now: now,
			}))
		}
	}

	handler := httpx.Chain(httpx.JSONMux(mux),
		httpx.RequestID(d.Logger),
		httpx.AccessLog(cfg.ProxyHops),
		httpx.Recover,
		httpx.SecurityHeaders,
		httpx.LimitBody,
		httpx.CheckOrigin(cfg.AllowedOrigins, "/api/v1/webhooks/"),
	)

	return &App{
		Handler: handler, Auth: authSvc, Menu: menuSvc, Orders: orderSvc,
		Checkout: checkoutSvc, Payments: paymentSvc, Sweeper: sweeper, Calendar: cal,
	}
}

// verifyOnReadTimeout bounds the provider call, and then the database work,
// that a customer's page view waits on.
const verifyOnReadTimeout = 5 * time.Second

// verifyOnRead implements orders.Settler: the safety net for a webhook that
// is late or never arrives. It asks the provider about the order's payment
// once and does nothing else unless the provider reports a success for this
// reference. Only then does it hand a charge.success event to
// payments.Service, which applies the same checks a webhook gets (amount,
// currency, row locks, once per event). A webhook for the same payment that
// comes later is answered as a duplicate.
type verifyOnRead struct {
	provider payments.Provider
	payments *payments.Service
}

func (v verifyOnRead) SettlePending(ctx context.Context, o db.Order) {
	if o.Provider != v.provider.Name() {
		return
	}
	log := httpx.Logger(ctx).With("order_id", o.ID)
	// A customer closing the tab must not cut a confirmation off halfway,
	// so this work outlives the request (with its own timeouts).
	ctx = context.WithoutCancel(ctx)

	verifyCtx, cancel := context.WithTimeout(ctx, verifyOnReadTimeout)
	tx, err := v.provider.Verify(verifyCtx, o.ProviderReference)
	cancel()
	if err != nil {
		log.Warn("verify-on-read: could not check the payment with the provider",
			"reference", o.ProviderReference, "error", err.Error())
		return
	}
	if tx.Status != payments.TxSuccess || tx.Reference != o.ProviderReference {
		// The usual answer while the customer has not paid yet.
		log.Info("verify-on-read: payment not confirmed by the provider",
			"reference", o.ProviderReference, "verify_status", tx.Status)
		return
	}

	payload, _ := json.Marshal(map[string]any{
		"source":    payments.SourceVerifyOnRead,
		"note":      "built from this API's own call to the provider's verify endpoint, not a webhook",
		"reference": tx.Reference,
		"status":    tx.Status,
		"amount":    tx.AmountMinor,
		"currency":  tx.Currency,
	})
	processCtx, cancel := context.WithTimeout(ctx, verifyOnReadTimeout)
	defer cancel()
	if _, err := v.payments.ProcessVerified(processCtx, log, v.provider, payments.Event{
		Type:      payments.EventChargeSuccess,
		Reference: o.ProviderReference,
		Payload:   payload,
		Source:    payments.SourceVerifyOnRead,
	}, tx); err != nil {
		log.Warn("verify-on-read: could not apply the confirmed payment",
			"reference", o.ProviderReference, "error", err.Error())
	}
}
