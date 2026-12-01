// Package config reads the API's settings from environment variables.
// Secrets live only in the environment; nothing here is ever sent to the
// browser.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	EnvDevelopment = "development"
	EnvTest        = "test"
	EnvProduction  = "production"

	ProviderPaystack = "paystack"
	ProviderFake     = "fake"
)

// DefaultPaystackIPs are the addresses Paystack publishes for webhook
// delivery. They are only enforced when PAYSTACK_WEBHOOK_IP_ALLOWLIST is on.
var DefaultPaystackIPs = []string{"52.31.139.75", "52.49.173.169", "52.214.14.220"}

type Config struct {
	Env      string
	Port     string
	LogLevel slog.Level

	DatabaseURL string

	// AllowedOrigins are the browser origins allowed to make state-changing
	// requests. An entry may hold one "*" wildcard, e.g.
	// https://crumb-and-hearth-*.vercel.app for preview deployments.
	AllowedOrigins []string
	// AppBaseURL is the public URL of the web app, used for payment
	// callback links.
	AppBaseURL   string
	CookieSecure bool
	// ProxyHops is how many proxies in front of the API append to
	// X-Forwarded-For (TRUST_PROXY): 2 behind Vercel's rewrite to Render,
	// 1 on Render alone, 0 to use the TCP peer. Rate limits key on the
	// address it selects.
	ProxyHops int

	BakeryLocation   *time.Location
	Currency         string
	PickupWindowDays int
	PaymentWindow    time.Duration
	SweepInterval    time.Duration

	PaymentProvider   string
	PaystackSecretKey string
	// PaystackWebhookSecret is optional: the whsec_ signing secret for the
	// Paystack-Signature header. Without it, webhooks are verified with
	// the X-Paystack-Signature header and PaystackSecretKey.
	PaystackWebhookSecret string
	PaystackBaseURL       string
	PaystackIPAllowlist   bool
	PaystackIPs           []string

	DemoMode             bool
	DemoCustomerEmail    string
	DemoCustomerPassword string
	DemoAdminEmail       string
	DemoAdminPassword    string
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return FromLookup(os.LookupEnv)
}

// FromLookup reads configuration through lookup, which makes it testable.
func FromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, fallback string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	var errs []error
	getBool := func(key string, fallback bool) bool {
		raw := get(key, "")
		if raw == "" {
			return fallback
		}
		v, err := strconv.ParseBool(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not a boolean", key, raw))
			return fallback
		}
		return v
	}
	getDuration := func(key string, fallback time.Duration) time.Duration {
		raw := get(key, "")
		if raw == "" {
			return fallback
		}
		v, err := time.ParseDuration(raw)
		if err != nil || v <= 0 {
			errs = append(errs, fmt.Errorf("%s: %q is not a positive duration", key, raw))
			return fallback
		}
		return v
	}

	cfg := Config{
		Env:         get("APP_ENV", EnvDevelopment),
		Port:        get("PORT", "8080"),
		DatabaseURL: get("DATABASE_URL", ""),
		AppBaseURL:  strings.TrimRight(get("APP_BASE_URL", "http://localhost:5173"), "/"),
		Currency:    strings.ToUpper(get("CURRENCY", "NGN")),

		PaystackSecretKey:     get("PAYSTACK_SECRET_KEY", ""),
		PaystackWebhookSecret: get("PAYSTACK_WEBHOOK_SECRET", ""),
		PaystackBaseURL:       strings.TrimRight(get("PAYSTACK_BASE_URL", "https://api.paystack.co"), "/"),
		PaystackIPs:           splitList(get("PAYSTACK_WEBHOOK_IPS", strings.Join(DefaultPaystackIPs, ","))),

		DemoCustomerEmail:    get("DEMO_CUSTOMER_EMAIL", "customer@demo.crumbandhearth.test"),
		DemoCustomerPassword: get("DEMO_CUSTOMER_PASSWORD", "demo-customer-pass"),
		DemoAdminEmail:       get("DEMO_ADMIN_EMAIL", "admin@demo.crumbandhearth.test"),
		DemoAdminPassword:    get("DEMO_ADMIN_PASSWORD", "demo-admin-pass"),
	}

	switch cfg.Env {
	case EnvDevelopment, EnvTest, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV: %q must be development, test or production", cfg.Env))
	}
	prod := cfg.Env == EnvProduction

	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
	}
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	cfg.AllowedOrigins = splitList(get("ALLOWED_ORIGINS", "http://localhost:5173"))
	cfg.CookieSecure = getBool("COOKIE_SECURE", prod)
	if raw := get("TRUST_PROXY", "0"); raw != "" {
		// A count of proxies, or a boolean for the common one-proxy case.
		hops, err := strconv.Atoi(raw)
		if err != nil {
			var on bool
			if on, err = strconv.ParseBool(raw); on {
				hops = 1
			}
		}
		if err != nil || hops < 0 || hops > 5 {
			errs = append(errs, fmt.Errorf("TRUST_PROXY: %q must be the number of proxies in front of the API (0 to 5), or true for one", raw))
			hops = 0
		}
		cfg.ProxyHops = hops
	}
	cfg.DemoMode = getBool("DEMO_MODE", false)
	cfg.PaystackIPAllowlist = getBool("PAYSTACK_WEBHOOK_IP_ALLOWLIST", false)
	cfg.PaymentWindow = getDuration("ORDER_PAYMENT_WINDOW", 30*time.Minute)
	cfg.SweepInterval = getDuration("SWEEP_INTERVAL", time.Minute)

	tz := get("BAKERY_TIMEZONE", "Africa/Lagos")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		errs = append(errs, fmt.Errorf("BAKERY_TIMEZONE: %w", err))
		loc = time.UTC
	}
	cfg.BakeryLocation = loc

	window, err := strconv.Atoi(get("PICKUP_WINDOW_DAYS", "7"))
	if err != nil || window < 1 || window > 60 {
		errs = append(errs, errors.New("PICKUP_WINDOW_DAYS must be a whole number from 1 to 60"))
		window = 7
	}
	cfg.PickupWindowDays = window

	if len(cfg.Currency) != 3 {
		errs = append(errs, fmt.Errorf("CURRENCY: %q is not a three-letter code", cfg.Currency))
	}

	// Without Paystack keys, development falls back to the fake provider so
	// the stack runs with no accounts at all.
	defaultProvider := ProviderPaystack
	if !prod && cfg.PaystackSecretKey == "" {
		defaultProvider = ProviderFake
	}
	cfg.PaymentProvider = strings.ToLower(get("PAYMENT_PROVIDER", defaultProvider))
	switch cfg.PaymentProvider {
	case ProviderFake:
		if prod {
			errs = append(errs, errors.New("PAYMENT_PROVIDER=fake is not allowed in production"))
		}
	case ProviderPaystack:
		if !strings.HasPrefix(cfg.PaystackSecretKey, "sk_test_") {
			// This project only ever holds test keys; a live key is refused
			// outright rather than trusted to be configured carefully.
			errs = append(errs, errors.New("PAYSTACK_SECRET_KEY must be a Paystack test key (sk_test_...)"))
		}
		if cfg.PaystackWebhookSecret != "" && !strings.HasPrefix(cfg.PaystackWebhookSecret, "whsec_") {
			errs = append(errs, errors.New("PAYSTACK_WEBHOOK_SECRET, when set, must be the webhook signing secret (whsec_...); leave it unset if your Paystack dashboard has none"))
		}
	default:
		errs = append(errs, fmt.Errorf("PAYMENT_PROVIDER: %q must be paystack or fake", cfg.PaymentProvider))
	}

	if prod && !cfg.CookieSecure {
		errs = append(errs, errors.New("COOKIE_SECURE cannot be false in production"))
	}
	return cfg, errors.Join(errs...)
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
