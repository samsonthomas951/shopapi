package auth

import (
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
)

func TestVerifyRoundTrip(t *testing.T) {
	secret := []byte("test-secret")
	tok, err := Sign(secret, "orders")
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	got, err := Verify(secret, tok)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got != "orders" {
		t.Fatalf("got %q, want %q", got, "orders")
	}
}

func TestVerifyRejectsUserAudienceToken(t *testing.T) {
	// Same secret on both surfaces — the audience check is the only
	// thing standing between a leaked user token and a service-only
	// RPC. This test pins that contract.
	secret := []byte("test-secret")
	userTok, err := SignUser(secret, "customer-1", []string{"user"}, time.Minute)
	if err != nil {
		t.Fatalf("SignUser: %v", err)
	}
	_, err = Verify(secret, userTok)
	if err == nil {
		t.Fatal("Verify accepted a user-audience token, want rejection")
	}
	if !strings.Contains(err.Error(), "user-audience") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestVerifyRejectsWrongSigningMethod(t *testing.T) {
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
		Service: "attacker",
	})
	raw, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none: %v", err)
	}
	if _, err := Verify([]byte("test-secret"), raw); err == nil {
		t.Fatal("Verify accepted alg=none token, want rejection")
	}
}
