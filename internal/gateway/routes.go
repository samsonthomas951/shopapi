package gateway

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	ordersv1 "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

func MountRoutes(r chi.Router, c *Clients, userJWTSecret []byte) {
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", login(userJWTSecret))

		r.Group(func(r chi.Router) {
			r.Use(RequireUser(userJWTSecret))
			r.Route("/orders", func(r chi.Router) {
				r.Post("/", createOrder(c))
				r.Get("/", listOrders(c))
				r.Get("/{id}", getOrder(c))
			})
		})
	})
}

type createOrderRequest struct {
	CustomerID string `json:"customer_id"`
	ProductID  int64  `json:"product_id"`
	Quantity   int32  `json:"quantity"`
}

type orderResponse struct {
	ID         int64  `json:"id"`
	CustomerID string `json:"customer_id"`
	ProductID  int64  `json:"product_id"`
	Quantity   int32  `json:"quantity"`
	TotalCents int64  `json:"total_cents"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
}

func toOrderResp(o *ordersv1.Order) orderResponse {
	return orderResponse{
		ID:         o.GetId(),
		CustomerID: o.GetCustomerId(),
		ProductID:  o.GetProductId(),
		Quantity:   o.GetQuantity(),
		TotalCents: o.GetTotalCents(),
		Status:     o.GetStatus(),
		CreatedAt:  o.GetCreatedAt(),
	}
}

func createOrder(c *Clients) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := userFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing user context")
			return
		}
		var in createOrderRequest
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		// Reject any client-supplied customer_id that disagrees with the
		// authenticated subject — closes a tenant-mixing hole. Empty is
		// fine; we always derive from the token.
		if in.CustomerID != "" && in.CustomerID != user.Subject {
			writeError(w, http.StatusForbidden, "customer_id does not match authenticated user")
			return
		}
		if in.ProductID <= 0 {
			writeError(w, http.StatusBadRequest, "product_id must be positive")
			return
		}
		if in.Quantity <= 0 {
			writeError(w, http.StatusBadRequest, "quantity must be positive")
			return
		}

		resp, err := c.Orders.CreateOrder(r.Context(), &ordersv1.CreateOrderRequest{
			CustomerId: user.Subject,
			ProductId:  in.ProductID,
			Quantity:   in.Quantity,
		})
		if err != nil {
			writeGRPCError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, toOrderResp(resp))
	}
}

func getOrder(c *Clients) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := userFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing user context")
			return
		}
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "id must be a positive integer")
			return
		}
		resp, err := c.Orders.GetOrder(r.Context(), &ordersv1.GetOrderRequest{Id: id})
		if err != nil {
			writeGRPCError(w, err)
			return
		}
		// Tenant isolation: never reveal another user's order. Return 404
		// rather than 403 so the response is indistinguishable from a
		// non-existent id (avoids an existence oracle).
		if resp.GetCustomerId() != user.Subject {
			writeError(w, http.StatusNotFound, "order not found")
			return
		}
		writeJSON(w, http.StatusOK, toOrderResp(resp))
	}
}

func listOrders(c *Clients) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := userFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing user context")
			return
		}
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		cursor, _ := strconv.ParseInt(q.Get("cursor"), 10, 64)

		resp, err := c.Orders.ListOrders(r.Context(), &ordersv1.ListOrdersRequest{
			// Always derive the filter from the token — ignore any
			// client-supplied customer_id query param.
			CustomerId: user.Subject,
			Limit:      int32(limit),
			Cursor:     cursor,
		})
		if err != nil {
			writeGRPCError(w, err)
			return
		}
		out := make([]orderResponse, len(resp.GetOrders()))
		for i, o := range resp.GetOrders() {
			out[i] = toOrderResp(o)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data":        out,
			"next_cursor": resp.GetNextCursor(),
		})
	}
}
