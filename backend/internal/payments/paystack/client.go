// Package paystack is the Paystack adapter for payments.Provider, plus the
// webhook endpoint Paystack calls.
package paystack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/devwils/baking-app/backend/internal/payments"
)

const Name = "paystack"

// Client talks to the Paystack API with a secret key.
type Client struct {
	secretKey string
	baseURL   string
	http      *http.Client
}

func NewClient(secretKey, baseURL string) *Client {
	return &Client{
		secretKey: secretKey,
		baseURL:   baseURL,
		http:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) Name() string { return Name }

// envelope is the wrapper every Paystack API response uses.
type envelope[T any] struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

type initData struct {
	AuthorizationURL string `json:"authorization_url"`
	AccessCode       string `json:"access_code"`
	Reference        string `json:"reference"`
}

// Initialize calls POST /transaction/initialize. Amounts are in the
// currency's smallest unit (kobo), as Paystack expects.
func (c *Client) Initialize(ctx context.Context, req payments.InitRequest) (payments.InitResult, error) {
	body := map[string]any{
		"email":     req.Email,
		"amount":    req.AmountMinor,
		"currency":  req.Currency,
		"reference": req.Reference,
	}
	if req.CallbackURL != "" {
		body["callback_url"] = req.CallbackURL
	}
	if len(req.Metadata) > 0 {
		body["metadata"] = req.Metadata
	}
	var out envelope[initData]
	if err := c.do(ctx, http.MethodPost, "/transaction/initialize", body, &out); err != nil {
		return payments.InitResult{}, err
	}
	if out.Data.AccessCode == "" {
		return payments.InitResult{}, fmt.Errorf("paystack initialize: no access code returned")
	}
	return payments.InitResult{AccessCode: out.Data.AccessCode, AuthorizationURL: out.Data.AuthorizationURL}, nil
}

type verifyData struct {
	Status    string `json:"status"`
	Reference string `json:"reference"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	PaidAt    string `json:"paid_at"`
}

// Verify calls GET /transaction/verify/:reference.
func (c *Client) Verify(ctx context.Context, reference string) (payments.Transaction, error) {
	var out envelope[verifyData]
	if err := c.do(ctx, http.MethodGet, "/transaction/verify/"+url.PathEscape(reference), nil, &out); err != nil {
		return payments.Transaction{}, err
	}
	tx := payments.Transaction{
		Reference:   out.Data.Reference,
		Status:      out.Data.Status,
		AmountMinor: out.Data.Amount,
		Currency:    out.Data.Currency,
	}
	if t, err := time.Parse(time.RFC3339, out.Data.PaidAt); err == nil {
		tx.PaidAt = &t
	}
	return tx, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.secretKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("paystack %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("paystack %s %s: read body: %w", method, path, err)
	}
	var head envelope[json.RawMessage]
	if err := json.Unmarshal(raw, &head); err != nil {
		return fmt.Errorf("paystack %s %s: status %d, unreadable body", method, path, resp.StatusCode)
	}
	if resp.StatusCode >= 300 || !head.Status {
		return fmt.Errorf("paystack %s %s: status %d: %s", method, path, resp.StatusCode, head.Message)
	}
	return json.Unmarshal(raw, out)
}
