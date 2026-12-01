package paystack

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

const secret = "whsec_unit_test_secret"

func TestVerifySignature(t *testing.T) {
	now := time.Unix(1_760_270_400, 0)
	body := []byte(`{"event":"charge.success","data":{"reference":"ch-1"}}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := hex.EncodeToString(Sign(ts, body, secret))
	other := hex.EncodeToString(Sign(ts, body, "whsec_old_secret"))

	cases := []struct {
		name   string
		header string
		body   []byte
		now    time.Time
		want   error
	}{
		{"valid", "t=" + ts + ",v1=whk_3f9a1c2e:" + good, body, now, nil},
		{"valid without key id", "t=" + ts + ",v1=" + good, body, now, nil},
		{"valid uppercase hex and spaces", " t=" + ts + " , v1=whk_a:" + strings.ToUpper(good), body, now, nil},
		{"rotation: second entry matches", "t=" + ts + ",v1=whk_old:" + other + ",v1=whk_new:" + good, body, now, nil},
		{"299s late is fine", "t=" + ts + ",v1=" + good, body, now.Add(299 * time.Second), nil},
		{"301s late", "t=" + ts + ",v1=" + good, body, now.Add(301 * time.Second), ErrStaleSignature},
		{"301s early", "t=" + ts + ",v1=" + good, body, now.Add(-301 * time.Second), ErrStaleSignature},
		{"wrong secret", "t=" + ts + ",v1=" + other, body, now, ErrBadSignature},
		{"tampered body", "t=" + ts + ",v1=" + good, append([]byte{' '}, body...), now, ErrBadSignature},
		{"signature for another timestamp", "t=" + strconv.FormatInt(now.Unix()+1, 10) + ",v1=" + good, body, now, ErrBadSignature},
		{"missing header", "", body, now, ErrMissingSignature},
		{"no timestamp", "v1=" + good, body, now, ErrMalformedSignature},
		{"no signature", "t=" + ts, body, now, ErrMalformedSignature},
		{"duplicate timestamp", "t=" + ts + ",t=" + ts + ",v1=" + good, body, now, ErrMalformedSignature},
		{"non-numeric timestamp", "t=soon,v1=" + good, body, now, ErrMalformedSignature},
		{"short signature", "t=" + ts + ",v1=abcd", body, now, ErrMalformedSignature},
		{"legacy x-paystack-signature value", hex.EncodeToString(Sign("", body, secret)), body, now, ErrMalformedSignature},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifySignature(tc.header, tc.body, secret, tc.now)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSignatureHeaderValueRoundTrips(t *testing.T) {
	now := time.Now()
	body := []byte(`{"ok":true}`)
	if err := VerifySignature(SignatureHeaderValue(now, body, secret), body, secret, now); err != nil {
		t.Fatal(err)
	}
}

func TestTooManySignaturesRejected(t *testing.T) {
	now := time.Now()
	body := []byte(`{}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := hex.EncodeToString(Sign(ts, body, secret))
	parts := []string{"t=" + ts}
	for i := 0; i < 9; i++ {
		parts = append(parts, "v1="+good)
	}
	if err := VerifySignature(strings.Join(parts, ","), body, secret, now); !errors.Is(err, ErrMalformedSignature) {
		t.Fatalf("got %v", err)
	}
}

func TestVerifyLegacySignature(t *testing.T) {
	const key = "sk_test_unit_test_key"
	body := []byte(`{"event":"charge.success","data":{"reference":"ch-1"}}`)
	good := hex.EncodeToString(SignLegacy(body, key))
	sha256Sized := good[:64] // what a mistaken HMAC-SHA256 would produce

	cases := []struct {
		name   string
		header string
		body   []byte
		want   error
	}{
		{"valid", good, body, nil},
		{"valid uppercase hex and spaces", " " + strings.ToUpper(good) + " ", body, nil},
		{"wrong key", hex.EncodeToString(SignLegacy(body, "sk_test_someone_else")), body, ErrBadSignature},
		{"tampered body", good, append([]byte{' '}, body...), ErrBadSignature},
		{"missing header", "", body, ErrMissingSignature},
		{"not hex", strings.Repeat("z", 128), body, ErrMalformedSignature},
		{"sha256-sized digest", sha256Sized, body, ErrMalformedSignature},
		{"new-style header value", SignatureHeaderValue(time.Now(), body, key), body, ErrMalformedSignature},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := VerifyLegacySignature(tc.header, tc.body, key); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

// An unset secret must never verify anything: HMAC with an empty key is
// easy for anyone to compute.
func TestEmptySecretsNeverVerify(t *testing.T) {
	now := time.Now()
	body := []byte(`{"event":"charge.success"}`)
	if err := VerifySignature(SignatureHeaderValue(now, body, ""), body, "", now); !errors.Is(err, ErrNoSecret) {
		t.Errorf("Paystack-Signature with no signing secret: got %v, want ErrNoSecret", err)
	}
	if err := VerifyLegacySignature(LegacySignatureHeaderValue(body, ""), body, ""); !errors.Is(err, ErrNoSecret) {
		t.Errorf("X-Paystack-Signature with no secret key: got %v, want ErrNoSecret", err)
	}
}
