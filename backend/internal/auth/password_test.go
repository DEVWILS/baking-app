package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestPasswordHashing(t *testing.T) {
	h1, err := HashPassword("open sesame 123")
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := HashPassword("open sesame 123")
	if h1 == h2 {
		t.Fatal("two hashes of one password should differ by salt")
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected encoding: %s", h1)
	}
	if ok, err := VerifyPassword("open sesame 123", h1); err != nil || !ok {
		t.Fatalf("correct password rejected: %v", err)
	}
	if ok, _ := VerifyPassword("open sesame 124", h1); ok {
		t.Fatal("wrong password accepted")
	}
	if _, err := VerifyPassword("x", "$argon2id$garbage"); err == nil {
		t.Fatal("malformed hash accepted")
	}
}

func TestNormaliseEmail(t *testing.T) {
	good := map[string]string{
		" Ada@Example.COM ": "ada@example.com",
		"a.b+tag@bake.ng":   "a.b+tag@bake.ng",
	}
	for in, want := range good {
		got, err := normaliseEmail(in)
		if err != nil || got != want {
			t.Errorf("normaliseEmail(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ada", "ada@", "Ada <ada@example.com>", "ada@localhost"} {
		if _, err := normaliseEmail(in); err == nil {
			t.Errorf("normaliseEmail(%q) should fail", in)
		}
	}
}

// Sign-up refuses addresses no payment provider will accept.
func TestSignUpEmailRefusesReservedEndings(t *testing.T) {
	cases := []struct {
		in   string
		want string // "" means refused
	}{
		{"customer@demo.shop.test", ""},
		{"ada@example", ""},
		{"ada@site.example", ""},
		{"ada@nowhere.invalid", ""},
		{"ada@dev.localhost", ""},
		{"ada@printer.local", ""},
		{"ada@corp.internal", ""},
		{"  Ada@Shop.TEST  ", ""},
		{"ADA@CORP.INTERNAL", ""},
		{"ada@shop.test.", ""},
		{"ada@example.com", "ada@example.com"},
		{"ada@gmail.com", "ada@gmail.com"},
		{"  Ada@Example.COM ", "ada@example.com"},
		{" ADA@GMAIL.COM", "ada@gmail.com"},
		{"ada@test.com", "ada@test.com"},
		{"ada@local.ng", "ada@local.ng"},
	}
	for _, tc := range cases {
		got, err := signUpEmail(tc.in)
		if tc.want == "" {
			if !errors.Is(err, errInvalidEmail) {
				t.Errorf("signUpEmail(%q) = %q, %v; want the invalid-email error", tc.in, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("signUpEmail(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}
