package auth

import (
	"errors"
	"fmt"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
)

// userTokenAudience separates user-issued tokens from the inter-service
// tokens minted by Sign(). A user token must never validate as a service
// token and vice versa — even if an operator accidentally reuses the
// same secret, the audience mismatch will trip Verify[User].
const (
	UserTokenAudience    = "shopapi.user"
	ServiceTokenAudience = "shopapi.service"
)

// UserClaims are the JWT claims for end-user tokens issued at the gateway.
type UserClaims struct {
	jwt.RegisteredClaims
	Roles []string `json:"roles,omitempty"`
}

// SignUser issues an end-user JWT. `subject` is the customer id; `ttl`
// caps token lifetime (gateway typically picks 15min–1h).
func SignUser(secret []byte, subject string, roles []string, ttl time.Duration) (string, error) {
	if subject == "" {
		return "", errors.New("subject is required")
	}
	now := time.Now()
	claims := UserClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			Audience:  jwt.ClaimStrings{UserTokenAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
		},
		Roles: roles,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(secret)
}

// VerifyUser validates a user token and returns the subject and roles.
// The audience claim must equal UserTokenAudience — service tokens are
// rejected even if the secret happens to match.
func VerifyUser(secret []byte, raw string) (subject string, roles []string, err error) {
	parsed, err := jwt.ParseWithClaims(raw, &UserClaims{},
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
			}
			return secret, nil
		},
	)
	if err != nil {
		return "", nil, fmt.Errorf("parse token: %w", err)
	}
	claims, ok := parsed.Claims.(*UserClaims)
	if !ok || !parsed.Valid {
		return "", nil, errors.New("invalid token")
	}
	if claims.Subject == "" {
		return "", nil, errors.New("missing sub claim")
	}
	if !hasAudience(claims.Audience, UserTokenAudience) {
		return "", nil, errors.New("wrong token audience")
	}
	return claims.Subject, claims.Roles, nil
}

func hasAudience(aud jwt.ClaimStrings, want string) bool {
	for _, a := range aud {
		if a == want {
			return true
		}
	}
	return false
}
