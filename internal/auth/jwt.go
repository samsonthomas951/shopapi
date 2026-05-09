// Package auth issues and verifies the short-lived JWTs that services
// pass between each other.
//
// Every gRPC client interceptor signs a token claiming "I am service X,
// issued at T". Every gRPC server interceptor verifies that token.
//
// Tokens are short-lived (5 minutes) so leaks have a tiny blast radius.
package auth

import (
	"errors"
	"fmt"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
)

const (
	tokenLifetime = 5 * time.Minute
)

// Claims are the JWT claims we put in inter-service tokens.
type Claims struct {
	jwt.RegisteredClaims
	Service string `json:"svc"` // issuing service name
}

// Sign creates a token saying "I am `service`, valid for the next 5 minutes".
func Sign(secret []byte, service string) (string, error) {
	now := time.Now()
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    service,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(tokenLifetime)),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)), // small clock skew
		},
		Service: service,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(secret)
}

// Verify parses and validates a token. Returns the issuing service name.
func Verify(secret []byte, raw string) (string, error) {
	parsed, err := jwt.ParseWithClaims(raw, &Claims{},
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
			}
			return secret, nil
		},
	)
	if err != nil {
		return "", fmt.Errorf("parse token: %w", err)
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || !parsed.Valid {
		return "", errors.New("invalid token")
	}
	// Service tokens must NOT carry the user audience. Check this first
	// so the diagnostic doesn't get masked by the missing-svc check
	// below — a leaked user token would otherwise look like a malformed
	// service token. Blocks the confused-deputy case where a future
	// endpoint accidentally wires the service interceptor onto a path
	// reachable by a user token (shared JWT secret across surfaces).
	if hasAudience(claims.Audience, UserTokenAudience) {
		return "", errors.New("user-audience token rejected on service path")
	}
	if claims.Service == "" {
		return "", errors.New("missing svc claim")
	}
	return claims.Service, nil
}
