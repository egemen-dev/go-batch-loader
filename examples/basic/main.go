// Package main demonstrates basic usage of go-batch-loader.
package main

import (
	"context"
	"fmt"
	"log"

	batchloader "github.com/egemen-dev/go-batch-loader"
)

type Order struct {
	ID int
}

type ServiceCharge struct {
	ID      int
	OrderID int
	Amount  float64
}

type Payment struct {
	ID      int
	OrderID int
	Method  string
}

// Simulated database functions.
func fetchCharges(_ context.Context, orderIDs []int) ([]ServiceCharge, error) {
	all := []ServiceCharge{
		{ID: 1, OrderID: 101, Amount: 5.0},
		{ID: 2, OrderID: 101, Amount: 10.0},
		{ID: 3, OrderID: 102, Amount: 7.5},
	}

	idSet := make(map[int]struct{}, len(orderIDs))
	for _, id := range orderIDs {
		idSet[id] = struct{}{}
	}

	var result []ServiceCharge
	for _, c := range all {
		if _, ok := idSet[c.OrderID]; ok {
			result = append(result, c)
		}
	}
	return result, nil
}

func fetchPayments(_ context.Context, orderIDs []int) ([]Payment, error) {
	all := []Payment{
		{ID: 1, OrderID: 101, Method: "cash"},
		{ID: 2, OrderID: 102, Method: "card"},
		{ID: 3, OrderID: 102, Method: "wallet"},
	}

	idSet := make(map[int]struct{}, len(orderIDs))
	for _, id := range orderIDs {
		idSet[id] = struct{}{}
	}

	var result []Payment
	for _, p := range all {
		if _, ok := idSet[p.OrderID]; ok {
			result = append(result, p)
		}
	}
	return result, nil
}

func main() {
	ctx := context.Background()

	orders := []Order{{ID: 101}, {ID: 102}}
	orderIDs := []int{101, 102}

	// Define loaders once (typically at repository construction time).
	chargeLoader := batchloader.New(fetchCharges, func(c ServiceCharge) int { return c.OrderID })
	paymentLoader := batchloader.New(fetchPayments, func(p Payment) int { return p.OrderID })

	// Load all relations in parallel.
	var chargesByOrder map[int][]ServiceCharge
	var paymentsByOrder map[int][]Payment

	err := batchloader.RunAll(ctx,
		chargeLoader.Into(&chargesByOrder, orderIDs),
		paymentLoader.Into(&paymentsByOrder, orderIDs),
	)
	if err != nil {
		log.Fatal(err)
	}

	// Assemble response.
	for _, order := range orders {
		fmt.Printf("Order %d:\n", order.ID)
		fmt.Printf("  Charges: %v\n", chargesByOrder[order.ID])
		fmt.Printf("  Payments: %v\n", paymentsByOrder[order.ID])
	}
}
