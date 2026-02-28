// Package main demonstrates go-batch-loader with pgx and a real PostgreSQL database.
//
// Prerequisites:
//
//	export DATABASE_URL="postgres://user:pass@localhost:5432/mydb"
//
// Schema assumed:
//
//	CREATE TABLE orders (id UUID PRIMARY KEY, ...);
//	CREATE TABLE service_charges (id UUID PRIMARY KEY, order_id UUID REFERENCES orders(id), amount NUMERIC);
//	CREATE TABLE payments (id UUID PRIMARY KEY, order_id UUID REFERENCES orders(id), method TEXT);
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	batchloader "github.com/egemen-dev/go-batch-loader"
)

type Order struct {
	ID uuid.UUID
}

type ServiceCharge struct {
	ID      uuid.UUID
	OrderID uuid.UUID
	Amount  float64
}

type Payment struct {
	ID      uuid.UUID
	OrderID uuid.UUID
	Method  string
}

type Repository struct {
	chargeLoader  *batchloader.Loader[uuid.UUID, ServiceCharge]
	paymentLoader *batchloader.Loader[uuid.UUID, Payment]
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	r := &Repository{}

	r.chargeLoader = batchloader.New(
		func(ctx context.Context, orderIDs []uuid.UUID) ([]ServiceCharge, error) {
			rows, err := pool.Query(ctx,
				`SELECT id, order_id, amount FROM service_charges WHERE order_id = ANY($1)`,
				orderIDs,
			)
			if err != nil {
				return nil, err
			}
			defer rows.Close()

			var charges []ServiceCharge
			for rows.Next() {
				var c ServiceCharge
				if err := rows.Scan(&c.ID, &c.OrderID, &c.Amount); err != nil {
					return nil, err
				}
				charges = append(charges, c)
			}
			return charges, rows.Err()
		},
		func(c ServiceCharge) uuid.UUID { return c.OrderID },
	)

	r.paymentLoader = batchloader.New(
		func(ctx context.Context, orderIDs []uuid.UUID) ([]Payment, error) {
			rows, err := pool.Query(ctx,
				`SELECT id, order_id, method FROM payments WHERE order_id = ANY($1)`,
				orderIDs,
			)
			if err != nil {
				return nil, err
			}
			defer rows.Close()

			var payments []Payment
			for rows.Next() {
				var p Payment
				if err := rows.Scan(&p.ID, &p.OrderID, &p.Method); err != nil {
					return nil, err
				}
				payments = append(payments, p)
			}
			return payments, rows.Err()
		},
		func(p Payment) uuid.UUID { return p.OrderID },
	)

	return r
}

type OrderRelations struct {
	Charges  map[uuid.UUID][]ServiceCharge
	Payments map[uuid.UUID][]Payment
}

func (r *Repository) LoadRelations(ctx context.Context, orderIDs []uuid.UUID) (*OrderRelations, error) {
	rel := &OrderRelations{}

	err := batchloader.RunAll(ctx,
		r.chargeLoader.Into(&rel.Charges, orderIDs),
		r.paymentLoader.Into(&rel.Payments, orderIDs),
	)
	if err != nil {
		return nil, err
	}

	return rel, nil
}

func main() {
	ctx := context.Background()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL environment variable is required")
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("failed to connect: %v", err)
	}
	defer pool.Close()

	repo := NewRepository(pool)

	// In a real application, orders would be fetched from the database.
	// Using uuid.New() here for illustration — these IDs won't exist in
	// the DB, so relations will be empty, but the loader pattern is correct.
	orders := []Order{
		{ID: uuid.New()},
		{ID: uuid.New()},
	}

	orderIDs := make([]uuid.UUID, len(orders))
	for i, o := range orders {
		orderIDs[i] = o.ID
	}

	relations, err := repo.LoadRelations(ctx, orderIDs)
	if err != nil {
		log.Fatalf("failed to load relations: %v", err)
	}

	for _, order := range orders {
		fmt.Printf("Order %s:\n", order.ID)
		fmt.Printf("  Charges (%d): %v\n", len(relations.Charges[order.ID]), relations.Charges[order.ID])
		fmt.Printf("  Payments (%d): %v\n", len(relations.Payments[order.ID]), relations.Payments[order.ID])
	}
}
