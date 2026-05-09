package gateway

import (
	"context"
	"net/http"
	"strings"

	"github.com/samsonthomas951/shopapi/internal/auth"
)

type userCtxKey struct{}

type userInfo struct {
	Subject string
	Roles   []string
}

// RequireUser verifies an Authorization: Bearer <user-jwt> header against
// the user-token secret and stores the subject/roles in request context.
// Missing or invalid tokens get 401.
func RequireUser(secret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Header.Get("Authorization")
			if !strings.HasPrefix(raw, "Bearer ") {
				writeError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}
			subject, roles, err := auth.VerifyUser(secret, strings.TrimPrefix(raw, "Bearer "))
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid token")
				return
			}
			ctx := context.WithValue(r.Context(), userCtxKey{}, userInfo{Subject: subject, Roles: roles})
			// Make the subject visible to the gRPC client interceptor so
			// it can forward it as x-user-subject metadata to backends.
			ctx = auth.WithUserSubject(ctx, subject)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func userFromContext(ctx context.Context) (userInfo, bool) {
	u, ok := ctx.Value(userCtxKey{}).(userInfo)
	return u, ok
}
