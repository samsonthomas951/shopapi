package gateway

import (
	"net/http"
	"time"

	"github.com/samsonthomas951/shopapi/internal/auth"
)

// demoUsers is a hardcoded user store for the tutorial. **Replace with a
// real user table + password hashing (bcrypt/argon2) before production.**
var demoUsers = map[string]string{
	"alice": "alice",
	"bob":   "bob",
}

const userTokenTTL = 1 * time.Hour

type loginRequest struct {
	CustomerID string `json:"customer_id"`
	Password   string `json:"password"`
}

type loginResponse struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expires_in"`
}

func login(userJWTSecret []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in loginRequest
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		want, ok := demoUsers[in.CustomerID]
		if !ok || want != in.Password {
			writeError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		tok, err := auth.SignUser(userJWTSecret, in.CustomerID, []string{"customer"}, userTokenTTL)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "issue token")
			return
		}
		writeJSON(w, http.StatusOK, loginResponse{
			Token:     tok,
			ExpiresIn: int(userTokenTTL.Seconds()),
		})
	}
}
