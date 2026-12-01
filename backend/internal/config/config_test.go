package config

import (
	"strings"
	"testing"
)

func lookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func TestDevelopmentDefaults(t *testing.T) {
	cfg, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PaymentProvider != ProviderFake || cfg.CookieSecure || cfg.Currency != "NGN" || cfg.PickupWindowDays != 7 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.BakeryLocation.String() != "Africa/Lagos" || cfg.PaymentWindow.Minutes() != 30 {
		t.Fatalf("unexpected defaults: %v %v", cfg.BakeryLocation, cfg.PaymentWindow)
	}
}

func TestProductionGuards(t *testing.T) {
	base := map[string]string{
		"APP_ENV":                 "production",
		"DATABASE_URL":            "postgres://x",
		"PAYSTACK_SECRET_KEY":     "sk_test_123",
		"PAYSTACK_WEBHOOK_SECRET": "whsec_123",
	}
	cfg, err := FromLookup(lookup(base))
	if err != nil {
		t.Fatalf("valid production config refused: %v", err)
	}
	if !cfg.CookieSecure || cfg.PaymentProvider != ProviderPaystack {
		t.Fatalf("production defaults: %+v", cfg)
	}

	cases := map[string]map[string]string{
		"live key":                      {"PAYSTACK_SECRET_KEY": "sk_live_123"},
		"no secret key":                 {"PAYSTACK_SECRET_KEY": ""},
		"signing secret without whsec_": {"PAYSTACK_WEBHOOK_SECRET": "sk_test_123"},
		"fake provider":                 {"PAYMENT_PROVIDER": "fake"},
		"insecure cookie":               {"COOKIE_SECURE": "false"},
		"no database":                   {"DATABASE_URL": ""},
		"bad env":                       {"APP_ENV": "staging"},
		"bad timezone":                  {"BAKERY_TIMEZONE": "Mars/Olympus"},
	}
	for name, override := range cases {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range base {
				env[k] = v
			}
			for k, v := range override {
				env[k] = v
			}
			if _, err := FromLookup(lookup(env)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestListParsing(t *testing.T) {
	cfg, err := FromLookup(lookup(map[string]string{
		"DATABASE_URL":    "postgres://x",
		"ALLOWED_ORIGINS": " https://a.example , ,https://b.example",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.AllowedOrigins, "|") != "https://a.example|https://b.example" {
		t.Fatalf("origins: %v", cfg.AllowedOrigins)
	}
}

func TestTrustProxy(t *testing.T) {
	cases := map[string]int{"": 0, "false": 0, "0": 0, "true": 1, "1": 1, "2": 2, " 2 ": 2}
	for raw, want := range cases {
		cfg, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x", "TRUST_PROXY": raw}))
		if err != nil {
			t.Fatalf("TRUST_PROXY=%q refused: %v", raw, err)
		}
		if cfg.ProxyHops != want {
			t.Errorf("TRUST_PROXY=%q: ProxyHops = %d, want %d", raw, cfg.ProxyHops, want)
		}
	}
	for _, raw := range []string{"-1", "6", "maybe"} {
		if _, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x", "TRUST_PROXY": raw})); err == nil {
			t.Errorf("TRUST_PROXY=%q accepted", raw)
		}
	}
}

// Paystack accounts without a webhook signing secret are verified with the
// old X-Paystack-Signature header, so production must start with only the
// secret key; a signing secret is used when one is set.
func TestProductionWebhookSecretIsOptional(t *testing.T) {
	cases := map[string]string{"without a signing secret": "", "with a signing secret": "whsec_123"}
	for name, secret := range cases {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{
				"APP_ENV":             "production",
				"DATABASE_URL":        "postgres://x",
				"PAYSTACK_SECRET_KEY": "sk_test_123",
			}
			if secret != "" {
				env["PAYSTACK_WEBHOOK_SECRET"] = secret
			}
			cfg, err := FromLookup(lookup(env))
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if cfg.PaymentProvider != ProviderPaystack || cfg.PaystackSecretKey != "sk_test_123" || cfg.PaystackWebhookSecret != secret {
				t.Fatalf("config: provider=%s webhook secret=%q", cfg.PaymentProvider, cfg.PaystackWebhookSecret)
			}
		})
	}
}
