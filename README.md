# go-batch-loader

[![Go Reference](https://pkg.go.dev/badge/github.com/egemen-dev/go-batch-loader.svg)](https://pkg.go.dev/github.com/egemen-dev/go-batch-loader)
[![Go Report Card](https://goreportcard.com/badge/github.com/egemen-dev/go-batch-loader)](https://goreportcard.com/report/github.com/egemen-dev/go-batch-loader)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

**go-batch-loader** eliminates the boilerplate of loading related records in Go APIs. Run your batch queries in parallel and group results by parent key — with a clean, generic API and zero database dependencies.

---

## The Problem

When building APIs that return parent records with related children, you already know to batch your queries — fetch all charges for a list of order IDs in one query, not one query per order. That part is up to you and your database driver.

The repetitive part is everything around it:

1. Collect parent IDs
2. Fire each batch query in parallel with `errgroup`
3. Group results into `map[ParentID][]Child`
4. Sometimes deduplicate

This is 50-80 lines of repetitive boilerplate **per endpoint**. Here is what it typically looks like:

```go
// Without go-batch-loader — repeated in every handler
var charges []ServiceCharge
var payments []Payment
var items []OrderItem

g, gCtx := errgroup.WithContext(ctx)

g.Go(func() error {
    rows, err := db.QueryContext(gCtx, "SELECT ... FROM service_charges WHERE order_id = ANY($1)", orderIDs)
    // scan rows...
    return err
})
g.Go(func() error {
    rows, err := db.QueryContext(gCtx, "SELECT ... FROM payments WHERE order_id = ANY($1)", orderIDs)
    // scan rows...
    return err
})
// ...and so on for every relation

if err := g.Wait(); err != nil { return err }

// Group results manually
chargesByOrder := make(map[uuid.UUID][]ServiceCharge)
for _, c := range charges {
    chargesByOrder[c.OrderID] = append(chargesByOrder[c.OrderID], c)
}
// ...repeat for every relation
```

**go-batch-loader** reduces this to:

```go
err := batchloader.RunAll(ctx,
    chargeLoader.Into(&chargesByOrder, orderIDs),
    paymentLoader.Into(&paymentsByOrder, orderIDs),
    itemLoader.Into(&itemsByOrder, orderIDs),
)
```

---

## How It Works

```mermaid
flowchart TD
    A["`**Handler**
    GET /orders`"] --> B[Fetch parent records\nfrom DB]
    B --> C[Extract IDs\norderIDs]
    C --> D["`**RunAll**`"]

    D -->|goroutine 1| E["`**chargeLoader**.fetch
    SELECT ... WHERE order_id = ANY($1)`"]
    D -->|goroutine 2| F["`**paymentLoader**.fetch
    SELECT ... WHERE order_id = ANY($1)`"]
    D -->|goroutine 3| G["`**itemLoader**.fetch
    SELECT ... WHERE order_id = ANY($1)`"]

    E --> H["`group by **OrderID**
    map[uuid][]Charge`"]
    F --> I["`group by **OrderID**
    map[uuid][]Payment`"]
    G --> J["`group by **OrderID**
    map[uuid][]Item`"]

    H --> K[Assemble Response]
    I --> K
    J --> K
```

Each `Loader` wraps two functions:
- **`fetch`**: Your query logic — database, HTTP, cache, anything
- **`keyFn`**: Tells the loader which parent each record belongs to

`RunAll` executes all loaders concurrently using `errgroup` and cancels all goroutines if any one fails.

---

## Installation

```bash
go get github.com/egemen-dev/go-batch-loader
```

Requires **Go 1.22+**. The only external dependency is `golang.org/x/sync`.

---

## Quick Start

### 1. Define your loader

```go
import "github.com/egemen-dev/go-batch-loader"

chargeLoader := batchloader.New(
    // fetch: runs your query
    func(ctx context.Context, orderIDs []uuid.UUID) ([]ServiceCharge, error) {
        return db.GetChargesByOrderIDs(ctx, orderIDs)
    },
    // keyFn: which order does this charge belong to?
    func(c ServiceCharge) uuid.UUID { return c.OrderID },
)
```

### 2. Load a single relation

```go
chargesByOrder, err := chargeLoader.Load(ctx, orderIDs)
if err != nil {
    return err
}
// chargesByOrder: map[uuid.UUID][]ServiceCharge
```

### 3. Load multiple relations in parallel

```go
var (
    chargesByOrder  map[uuid.UUID][]ServiceCharge
    paymentsByOrder map[uuid.UUID][]Payment
    itemsByOrder    map[uuid.UUID][]OrderItem
)

err := batchloader.RunAll(ctx,
    chargeLoader.Into(&chargesByOrder, orderIDs),
    paymentLoader.Into(&paymentsByOrder, orderIDs),
    itemLoader.Into(&itemsByOrder, orderIDs),
)
if err != nil {
    return err
}
```

---

## Real-World Example

A complete API handler loading an order with all its relations:

```go
type OrderRelations struct {
    Charges  map[uuid.UUID][]ServiceCharge
    Payments map[uuid.UUID][]Payment
    Items    map[uuid.UUID][]OrderItem
}

func (r *OrderRepository) LoadRelations(ctx context.Context, orderIDs []uuid.UUID) (*OrderRelations, error) {
    rel := &OrderRelations{}

    err := batchloader.RunAll(ctx,
        r.chargeLoader.Into(&rel.Charges, orderIDs),
        r.paymentLoader.Into(&rel.Payments, orderIDs),
        r.itemLoader.Into(&rel.Items, orderIDs),
    )
    if err != nil {
        return nil, err
    }

    return rel, nil
}
```

Then in your handler:

```go
orders, _ := r.FindAll(ctx, filters)
orderIDs := extractIDs(orders)

relations, err := r.LoadRelations(ctx, orderIDs)
if err != nil {
    return err
}

// Assemble response
for _, order := range orders {
    response := OrderResponse{
        ID:       order.ID,
        Charges:  relations.Charges[order.ID],
        Payments: relations.Payments[order.ID],
        Items:    relations.Items[order.ID],
    }
}
```

---

## Deduplication

When your query returns duplicate records (e.g. due to JOINs), use `WithDedup`:

```go
sizeOptionLoader := batchloader.New(
    func(ctx context.Context, itemIDs []uuid.UUID) ([]SizeOption, error) {
        // JOIN query that may return duplicates
        return db.GetSizeOptionsWithTranslations(ctx, itemIDs)
    },
    func(s SizeOption) uuid.UUID { return s.MenuItemID },
).WithDedup(func(s SizeOption) string {
    return s.ID.String() // deduplicate by SizeOption ID
})
```

```mermaid
flowchart LR
    subgraph without["Without WithDedup"]
        direction TB
        A1["JOIN query result"] --> B1["SizeOption{id:a, lang:tr}"]
        A1 --> B2["SizeOption{id:b, lang:en}"]
        A1 --> B3["SizeOption{id:a, lang:tr} ⚠️ duplicate"]
        B1 & B2 & B3 --> C1["map[menuItemID] → 3 records"]
    end

    subgraph with["With .WithDedup(func(s) string { return s.ID })"]
        direction TB
        A2["JOIN query result"] --> B4["SizeOption{id:a, lang:tr}"]
        A2 --> B5["SizeOption{id:b, lang:en}"]
        A2 --> B6["SizeOption{id:a, lang:tr} — skipped"]
        B4 & B5 --> C2["map[menuItemID] → 2 records"]
    end
```

---

## Empty ID Safety

Passing an empty slice to `Load` or `Into` is safe — it returns an empty map without executing the fetch function:

```go
result, err := loader.Load(ctx, []uuid.UUID{})
// result == map[uuid.UUID][]T{}
// err == nil
// fetch was never called
```

No need for `if len(ids) == 0` guards in your code.

---

## Error Handling

If any loader fails, `RunAll` cancels all other loaders and returns the first error. All goroutines receive a cancelled context and can clean up gracefully.

```mermaid
sequenceDiagram
    participant R as RunAll
    participant L1 as chargeLoader
    participant L2 as paymentLoader
    participant L3 as itemLoader

    R->>L1: goroutine
    R->>L2: goroutine
    R->>L3: goroutine

    Note over L2: DB timeout
    L2-->>R: error

    R->>L1: cancel context
    R->>L3: cancel context

    L1-->>R: ctx.Err()
    L3-->>R: ctx.Err()

    R-->>caller: first error
```

---

## Zero Dependencies on Your Stack

`go-batch-loader` does not know about your database driver, HTTP framework, or APM tool. The `fetch` function is yours — use anything:

```go
// pgx
batchloader.New(
    func(ctx context.Context, ids []uuid.UUID) ([]Item, error) {
        var items []Item
        return items, pgxscan.Select(ctx, pool, &items, sql, ids)
    },
    func(i Item) uuid.UUID { return i.OrderID },
)

// GORM
batchloader.New(
    func(ctx context.Context, ids []int) ([]Item, error) {
        var items []Item
        return items, db.WithContext(ctx).Where("order_id IN ?", ids).Find(&items).Error
    },
    func(i Item) int { return i.OrderID },
)

// HTTP
batchloader.New(
    func(ctx context.Context, ids []string) ([]User, error) {
        return client.GetUsersByTeamIDs(ctx, ids)
    },
    func(u User) string { return u.TeamID },
)
```

---

## API Reference

### `New`

```go
func New[K comparable, V any](
    fetch func(ctx context.Context, ids []K) ([]V, error),
    keyFn func(V) K,
) *Loader[K, V]
```

Creates a new `Loader`. `K` is the parent key type (e.g. `uuid.UUID`, `int`, `string`). `V` is the child record type.

### `Load`

```go
func (l *Loader[K, V]) Load(ctx context.Context, ids []K) (map[K][]V, error)
```

Executes the fetch function and groups results by key. Safe with empty `ids`.

### `Into`

```go
func (l *Loader[K, V]) Into(dest *map[K][]V, ids []K) Job
```

Creates a `Job` for use with `RunAll`. Loads results into `dest`.

### `RunAll`

```go
func RunAll(ctx context.Context, jobs ...Job) error
```

Executes all jobs in parallel using `errgroup`. Cancels all goroutines on first error.

### `WithDedup`

```go
func (l *Loader[K, V]) WithDedup(keyFn func(V) string) *Loader[K, V]
```

Method that configures deduplication using a string key derived from each record. Returns the loader for chaining.

---

## Testing Your Code

Since `fetch` is a plain function, testing is straightforward:

```go
func TestLoadRelations(t *testing.T) {
    loader := batchloader.New(
        // mock fetch — no DB needed
        func(ctx context.Context, ids []uuid.UUID) ([]ServiceCharge, error) {
            return []ServiceCharge{
                {ID: uuid.New(), OrderID: ids[0], Amount: 10.0},
                {ID: uuid.New(), OrderID: ids[0], Amount: 5.0},
            }, nil
        },
        func(c ServiceCharge) uuid.UUID { return c.OrderID },
    )

    orderID := uuid.New()
    result, err := loader.Load(context.Background(), []uuid.UUID{orderID})

    assert.NoError(t, err)
    assert.Len(t, result[orderID], 2)
}
```

---

## License

[MIT](LICENSE)
