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

// Release atomically increments stock and is idempotent on releaseID.
// The first call for a given releaseID credits stock; subsequent calls
// return the current stock without mutating it. Returns ErrNotFound if
// the product does not exist.
func (s *Store) Release(ctx context.Context, releaseID string, productID int64, qty int32) (int32, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	rows, err := q.MarkReleaseProcessed(ctx, db.MarkReleaseProcessedParams{
		ReleaseID: releaseID,
		ProductID: productID,
		Quantity:  qty,
	})
	if err != nil {
		return 0, err
	}
	if rows == 0 {
		// Already processed — return current stock without mutating.
		p, err := q.GetProduct(ctx, productID)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, err
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, err
		}
		return p.Stock, nil
	}

	remaining, err := q.ReleaseStock(ctx, db.ReleaseStockParams{
		ID:    productID,
		Stock: qty,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return remaining, nil
}
