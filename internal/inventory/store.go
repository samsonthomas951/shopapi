package inventory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/samsonthomas951/shopapi/internal/inventory/db"
)

var (
	ErrNotFound          = errors.New("product not found")
	ErrInsufficientStock = errors.New("insufficient stock")
)

type Store struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: db.New(pool)}
}

func (s *Store) GetProduct(ctx context.Context, id int64) (db.Product, error) {
	p, err := s.q.GetProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Product{}, ErrNotFound
	}
	return p, err
}

func (s *Store) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	if _, err := s.q.GetProduct(ctx, productID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	remaining, err := s.q.ReserveStock(ctx, db.ReserveStockParams{
		ID:    productID,
		Stock: qty,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInsufficientStock
	}
	if err != nil {
		return 0, err
	}
	return remaining, nil
}

// Release atomically increments stock. Returns ErrNotFound if the
// product does not exist.
func (s *Store) Release(ctx context.Context, productID int64, qty int32) (int32, error) {
	remaining, err := s.q.ReleaseStock(ctx, db.ReleaseStockParams{
		ID:    productID,
		Stock: qty,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return remaining, nil
}
