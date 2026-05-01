package gateway

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// MountRoutes wires the gateway's REST endpoints to backend gRPC clients.
// Real handlers come in commit 8.
func MountRoutes(r chi.Router, c *Clients) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/_stub", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("routes not implemented yet"))
		})
	})
}
