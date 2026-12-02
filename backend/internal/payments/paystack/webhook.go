package paystack

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/devwils/baking-app/backend/internal/httpx"
	"github.com/devwils/baking-app/backend/internal/payments"
)

// WebhookOptions configures the webhook endpoint.
type WebhookOptions struct {
	// SigningSecret (whsec_…, optional) verifies the Paystack-Signature
	// header. Without it, a delivery carrying that header is refused.
	SigningSecret string
	// SecretKey (sk_test_…) verifies the legacy X-Paystack-Signature header.
	SecretKey string
	// AllowedIPs, when set, is an extra check on top of the signature.
	AllowedIPs []string
	// ProxyHops is how many proxies sit between Paystack and the API
	// (see httpx.ClientIP).
	ProxyHops int
	Now       func() time.Time
}

type webhookPayload struct {
	Event string `json:"event"`
	Data  struct {
		ID        json.Number `json:"id"`
		Reference string      `json:"reference"`
	} `json:"data"`
}

// WebhookHandler serves POST /api/v1/webhooks/paystack. The signature is
// checked before anything else reads the body (see verifyDelivery).
func WebhookHandler(svc *payments.Service, provider payments.Provider, opts WebhookOptions) http.Handler {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := httpx.Logger(r.Context())
		if len(opts.AllowedIPs) > 0 {
			ip := httpx.ClientIP(r, opts.ProxyHops)
			if !slices.Contains(opts.AllowedIPs, ip) {
				log.Warn("webhook from an address outside the allowlist", "ip", ip)
				httpx.WriteError(w, r, httpx.ErrForbidden)
				return
			}
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httpx.WriteError(w, r, httpx.E(http.StatusRequestEntityTooLarge, "payload_too_large", "The request body is too large."))
				return
			}
			httpx.WriteError(w, r, httpx.Invalid("The request body could not be read."))
			return
		}
		if header, err := verifyDelivery(r.Header, body, opts, now()); err != nil {
			log.Warn("webhook rejected", "header", header, "reason", err.Error())
			httpx.WriteError(w, r, httpx.E(http.StatusUnauthorized, "invalid_signature", "The webhook signature is not valid."))
			return
		}

		var p webhookPayload
		if err := json.Unmarshal(body, &p); err != nil || p.Event == "" {
			httpx.WriteError(w, r, httpx.Invalid("The webhook body is not a Paystack event."))
			return
		}
		if p.Data.Reference == "" {
			// Signed but not about a transaction (a transfer, say). Answer
			// 200 so Paystack does not keep retrying an event we ignore.
			log.Info("webhook without a transaction reference ignored", "event_type", p.Event)
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"received": true})
			return
		}
		outcome, err := svc.Process(r.Context(), log, provider, payments.Event{
			Type:            p.Event,
			Reference:       p.Data.Reference,
			ProviderEventID: p.Data.ID.String(),
			Payload:         body,
			Source:          payments.SourceWebhook,
		})
		if err != nil {
			// Not settled yet: a 500 makes Paystack retry the delivery.
			log.Error("webhook processing failed", "reference", p.Data.Reference, "event_type", p.Event, "error", err.Error())
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"received": true, "outcome": outcome})
	})
}

// verifyDelivery checks whichever signature the delivery carries and
// reports which header it checked.
//
// A Paystack-Signature header, when present, decides on its own: if it
// fails, the request is refused even when a valid X-Paystack-Signature
// comes with it, so the newer scheme's timestamp window cannot be dodged
// by adding the old header. Only a delivery without it is checked against
// X-Paystack-Signature, which has no timestamp. Replays of those are
// harmless: each event is processed once, and every payment is verified
// with Paystack's API before an order is marked paid.
func verifyDelivery(h http.Header, body []byte, opts WebhookOptions, now time.Time) (string, error) {
	if values, present := h[http.CanonicalHeaderKey(SignatureHeader)]; present {
		return SignatureHeader, VerifySignature(strings.Join(values, ","), body, opts.SigningSecret, now)
	}
	return LegacySignatureHeader, VerifyLegacySignature(h.Get(LegacySignatureHeader), body, opts.SecretKey)
}
