package orders

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/samsonthomas951/shopapi/internal/orders/db"
)

var ErrNotFound = errors.New("order not found")

type Store struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: db.New(pool)}
}

func (s *Store) CreateOrder(ctx context.Context, customerID string, productID int64, qty int32, totalCents int64) (db.Order, error) {
	return s.q.CreateOrder(ctx, db.CreateOrderParams{
		CustomerID: customerID,
		ProductID:  productID,
		Quantity:   qty,
		TotalCents: totalCents,
	})
}

func (s *Store) GetOrder(ctx context.Context, id int64) (db.Order, error) {
	o, err := s.q.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Order{}, ErrNotFound
	}
	return o, err
}

func (s *Store) UpdateStatus(ctx context.Context, id int64, status string) (db.Order, error) {
	o, err := s.q.UpdateOrderStatus(ctx, db.UpdateOrderStatusParams{
		ID:     id,
		Status: status,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Order{}, ErrNotFound
	}
	return o, err
}

func (s *Store) ListOrders(ctx context.Context, customerID string, limit int32, after int64) ([]db.Order, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var (
		rows []db.Order
		err  error
	)
	if customerID != "" {
		rows, err = s.q.ListOrdersByCustomer(ctx, db.ListOrdersByCustomerParams{
			CustomerID: customerID,
			ID:         after,
			Limit:      limit,
		})
	} else {
		rows, err = s.q.ListAllOrders(ctx, db.ListAllOrdersParams{
			ID:    after,
			Limit: limit,
		})
	}
	if err != nil {
		return nil, 0, err
	}
	var next int64
	if int32(len(rows)) == limit {
		next = rows[len(rows)-1].ID
	}
	return rows, next, nil
}
