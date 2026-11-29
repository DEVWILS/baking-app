// Command api runs the Crumb & Hearth API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the bakery's time zone must resolve in a bare container

	"github.com/devwils/baking-app/backend/internal/app"
	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/config"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/payments"
	"github.com/devwils/baking-app/backend/internal/payments/fake"
	"github.com/devwils/baking-app/backend/internal/payments/paystack"
	"github.com/devwils/baking-app/backend/internal/seed"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err.Error())
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Wait for the database first, then migrate under an advisory lock.
	pool, err := db.Connect(ctx, cfg.DatabaseURL, 30*time.Second)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, cfg.DatabaseURL, log); err != nil {
		return err
	}
	store := db.NewStore(pool)

	if cfg.DemoMode {
		if err := seed.Run(ctx, store, []seed.Account{
			{Email: cfg.DemoCustomerEmail, Password: cfg.DemoCustomerPassword, Name: "Demo Customer", Role: auth.RoleCustomer},
			{Email: cfg.DemoAdminEmail, Password: cfg.DemoAdminPassword, Name: "Demo Admin", Role: auth.RoleAdmin},
		}); err != nil {
			return err
		}
		log.Info("demo data seeded")
	}

	var provider payments.Provider
	switch cfg.PaymentProvider {
	case config.ProviderPaystack:
		provider = paystack.NewClient(cfg.PaystackSecretKey, cfg.PaystackBaseURL)
	default:
		provider = fake.New()
		log.Warn("using the fake payment provider; no real payment service is involved")
	}

	a := app.New(app.Deps{Config: cfg, Store: store, Provider: provider, Logger: log})

	sweepDone := make(chan struct{})
	go func() {
		defer close(sweepDone)
		a.Sweeper.Run(ctx)
	}()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           a.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	serveErr := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", srv.Addr, "env", cfg.Env, "payment_provider", provider.Name())
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "error", err.Error())
	}
	stop()
	<-sweepDone
	log.Info("stopped")
	return nil
}
