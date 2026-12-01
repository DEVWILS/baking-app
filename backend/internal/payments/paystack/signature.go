package paystack

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// SignatureHeader carries Paystack's timestamped webhook signature:
//
//	Paystack-Signature: t=1760270400,v1=whk_3f9a1c2e:9d1b…e47a
//
// The signature is the hex HMAC-SHA512 of "<t>.<raw body>", keyed with the
// webhook signing secret (whsec_…) exactly as Paystack shows it. While a
// secret is being rotated, Paystack sends one v1 entry per live secret.
const SignatureHeader = "Paystack-Signature"

// LegacySignatureHeader carries Paystack's original webhook signature: the
// hex HMAC-SHA512 of the raw body alone, keyed with the account's secret
// key (sk_test_…). It has no timestamp. Paystack has deprecated it, but
// accounts whose dashboard offers no signing secret still receive only
// this header.
const LegacySignatureHeader = "X-Paystack-Signature"

// Tolerance is how far the signed timestamp may be from our clock, in
// either direction.
const Tolerance = 300 * time.Second

const maxSignatures = 8

var (
	ErrMissingSignature   = errors.New("missing webhook signature header")
	ErrMalformedSignature = errors.New("malformed webhook signature header")
	ErrStaleSignature     = errors.New("webhook timestamp outside the tolerance window")
	ErrBadSignature       = errors.New("webhook signature does not match")
	// ErrNoSecret means the key for this signature scheme is not
	// configured. An HMAC keyed with an empty string is something anyone
	// can compute, so nothing ever verifies against it.
	ErrNoSecret = errors.New("no key is configured for this webhook signature scheme")
)

// VerifySignature checks a Paystack-Signature header against the raw body.
func VerifySignature(header string, body []byte, secret string, now time.Time) error {
	if secret == "" {
		return ErrNoSecret
	}
	if strings.TrimSpace(header) == "" {
		return ErrMissingSignature
	}
	var timestamp string
	var candidates [][]byte
	for _, part := range strings.Split(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "t":
			if timestamp != "" {
				return ErrMalformedSignature
			}
			timestamp = strings.TrimSpace(value)
		case "v1":
			// The value may carry a key id before the last colon.
			value = strings.TrimSpace(value)
			if i := strings.LastIndexByte(value, ':'); i >= 0 {
				value = value[i+1:]
			}
			sig, err := hex.DecodeString(strings.ToLower(value))
			if err != nil || len(sig) != sha512.Size {
				continue
			}
			candidates = append(candidates, sig)
		}
	}
	if timestamp == "" || len(candidates) == 0 || len(candidates) > maxSignatures {
		return ErrMalformedSignature
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || ts <= 0 {
		return ErrMalformedSignature
	}
	if skew := now.Sub(time.Unix(ts, 0)); skew > Tolerance || skew < -Tolerance {
		return ErrStaleSignature
	}
	expected := Sign(timestamp, body, secret)
	for _, c := range candidates {
		if hmac.Equal(c, expected) {
			return nil
		}
	}
	return ErrBadSignature
}

// Sign computes the raw signature bytes for a timestamp and body.
func Sign(timestamp string, body []byte, secret string) []byte {
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return mac.Sum(nil)
}

// SignatureHeaderValue builds a header value the way Paystack does. Tests
// use it to sign their own deliveries.
func SignatureHeaderValue(at time.Time, body []byte, secret string) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return "t=" + ts + ",v1=whk_test:" + hex.EncodeToString(Sign(ts, body, secret))
}

// VerifyLegacySignature checks an X-Paystack-Signature header against the
// raw body, comparing in constant time.
func VerifyLegacySignature(header string, body []byte, secretKey string) error {
	if secretKey == "" {
		return ErrNoSecret
	}
	value := strings.TrimSpace(header)
	if value == "" {
		return ErrMissingSignature
	}
	sig, err := hex.DecodeString(strings.ToLower(value))
	if err != nil || len(sig) != sha512.Size {
		return ErrMalformedSignature
	}
	if !hmac.Equal(sig, SignLegacy(body, secretKey)) {
		return ErrBadSignature
	}
	return nil
}

// SignLegacy computes the raw X-Paystack-Signature bytes for a body.
func SignLegacy(body []byte, secretKey string) []byte {
	mac := hmac.New(sha512.New, []byte(secretKey))
	mac.Write(body)
	return mac.Sum(nil)
}

// LegacySignatureHeaderValue builds an X-Paystack-Signature value the way
// Paystack does. Tests use it to sign their own deliveries.
func LegacySignatureHeaderValue(body []byte, secretKey string) string {
	return hex.EncodeToString(SignLegacy(body, secretKey))
}
