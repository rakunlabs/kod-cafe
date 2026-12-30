package ticket

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSign(t *testing.T) {
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}

	signer, err := New(key)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(1000, 0)
	ticket, err := signer.Sign(Claims{Subject: "7", Room: "x", Role: "guest"}, now)
	if err != nil {
		t.Fatal(err)
	}

	signed, signature, _ := cutLast(ticket)
	raw, err := encoding.DecodeString(signature)
	if err != nil {
		t.Fatal(err)
	}

	public, err := encoding.DecodeString(signer.Public())
	if err != nil {
		t.Fatal(err)
	}

	if !ed25519.Verify(public, []byte(signed), raw) {
		t.Fatal("the signature is wrong")
	}

	_, body, _ := strings.Cut(signed, ".")
	decoded, err := encoding.DecodeString(body)
	if err != nil {
		t.Fatal(err)
	}

	var claims map[string]any
	if err := json.Unmarshal(decoded, &claims); err != nil {
		t.Fatal(err)
	}

	if claims["exp"] != float64(1060) || claims["sub"] != "7" {
		t.Fatalf("claims: %v", claims)
	}

	// Guests never have it.
	if _, ok := claims["anyone"]; ok {
		t.Fatal("anyone is set")
	}
}

func TestNewRefusesOtherKeys(t *testing.T) {
	for _, key := range []string{"", "x", "a secret that is not one"} {
		_, err := New(key)
		if err == nil {
			t.Fatalf("%q was taken", key)
		}

		if key != "" && key != "x" && strings.Contains(err.Error(), key) {
			t.Fatal("the error has the key in it")
		}
	}
}

func cutLast(s string) (string, string, bool) {
	at := strings.LastIndexByte(s, '.')

	return s[:at], s[at+1:], at >= 0
}
