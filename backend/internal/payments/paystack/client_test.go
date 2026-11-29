package paystack

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/devwils/baking-app/backend/internal/payments"
)

func TestClientInitializeAndVerify(t *testing.T) {
	var gotInit map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /transaction/initialize", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk_test_abc" {
			t.Errorf("authorization header = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&gotInit)
		_, _ = w.Write([]byte(`{"status":true,"message":"Authorization URL created","data":{"authorization_url":"https://checkout.paystack.com/x","access_code":"acc_x","reference":"ch-1"}}`))
	})
	mux.HandleFunc("GET /transaction/verify/{ref}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":true,"message":"Verification successful","data":{"status":"success","reference":"` + r.PathValue("ref") + `","amount":450000,"currency":"NGN","paid_at":"2026-11-28T10:00:00.000Z"}}`))
	})
	mux.HandleFunc("GET /transaction/verify/missing", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status":false,"message":"Transaction reference not found"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient("sk_test_abc", srv.URL)
	res, err := c.Initialize(context.Background(), payments.InitRequest{
		Reference: "ch-1", Email: "a@example.com", AmountMinor: 450000, Currency: "NGN",
		CallbackURL: "https://app.example/orders/1", Metadata: map[string]string{"order_id": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.AccessCode != "acc_x" || res.AuthorizationURL != "https://checkout.paystack.com/x" {
		t.Fatalf("init result: %+v", res)
	}
	// Amounts go to Paystack as integers in kobo.
	if gotInit["amount"] != float64(450000) || gotInit["currency"] != "NGN" || gotInit["reference"] != "ch-1" {
		t.Fatalf("init body: %v", gotInit)
	}

	tx, err := c.Verify(context.Background(), "ch-1")
	if err != nil {
		t.Fatal(err)
	}
	if tx.Status != payments.TxSuccess || tx.AmountMinor != 450000 || tx.Currency != "NGN" || tx.PaidAt == nil {
		t.Fatalf("verify: %+v", tx)
	}
	if _, err := c.Verify(context.Background(), "missing"); err == nil {
		t.Fatal("expected an error for an unknown reference")
	}
}
