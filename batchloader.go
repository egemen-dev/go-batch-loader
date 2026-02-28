// Package batchloader eliminates the boilerplate of loading related records in Go APIs.
// Run your batch queries in parallel and group results by parent key
// with a clean, generic API and zero database dependencies.
package batchloader

import (
	"context"

	"golang.org/x/sync/errgroup"
)

// Loader fetches a batch of child records and groups them by parent key.
// K is the parent key type (e.g. uuid.UUID, int, string).
// V is the child record type.
type Loader[K comparable, V any] struct {
	fetch func(ctx context.Context, ids []K) ([]V, error)
	keyFn func(V) K
	dedup func(V) string
}

// New creates a new Loader.
//
//   - fetch: executes your query, HTTP call, or any data source
//   - keyFn: returns the parent key for a given child record
//
// Use method chaining to configure options:
//
//	loader := batchloader.New(fetch, keyFn).
//	    WithDedup(func(v T) string { return v.ID.String() })
func New[K comparable, V any](
	fetch func(ctx context.Context, ids []K) ([]V, error),
	keyFn func(V) K,
) *Loader[K, V] {
	return &Loader[K, V]{
		fetch: fetch,
		keyFn: keyFn,
	}
}

// Load executes the fetch function and groups results by parent key.
// Safe with nil or empty ids — returns an empty map without calling fetch.
func (l *Loader[K, V]) Load(ctx context.Context, ids []K) (map[K][]V, error) {
	if len(ids) == 0 {
		return map[K][]V{}, nil
	}

	records, err := l.fetch(ctx, ids)
	if err != nil {
		return nil, err
	}

	return l.group(records), nil
}

// Into creates a Job that loads results into dest.
// Use with RunAll to execute multiple loaders in parallel.
//
// dest must be a non-nil pointer to a map variable.
func (l *Loader[K, V]) Into(dest *map[K][]V, ids []K) Job {
	return func(ctx context.Context) error {
		result, err := l.Load(ctx, ids)
		if err != nil {
			return err
		}
		*dest = result
		return nil
	}
}

// WithDedup configures the loader to deduplicate records using a string key
// derived from each record. Use this when your fetch function may return
// duplicate records, for example due to SQL JOINs for translations or tags.
//
// Example:
//
//	loader := batchloader.New(fetchFn, parentKeyFn).
//	    WithDedup(func(s SizeOption) string { return s.ID.String() })
func (l *Loader[K, V]) WithDedup(keyFn func(V) string) *Loader[K, V] {
	l.dedup = keyFn
	return l
}

// group groups records by parent key, applying dedup if configured.
func (l *Loader[K, V]) group(records []V) map[K][]V {
	result := make(map[K][]V)

	if l.dedup == nil {
		for _, r := range records {
			k := l.keyFn(r)
			result[k] = append(result[k], r)
		}
		return result
	}

	seen := make(map[K]map[string]struct{})
	for _, r := range records {
		k := l.keyFn(r)
		dk := l.dedup(r)

		if seen[k] == nil {
			seen[k] = make(map[string]struct{})
		}
		if _, exists := seen[k][dk]; exists {
			continue
		}
		seen[k][dk] = struct{}{}
		result[k] = append(result[k], r)
	}

	return result
}

// Job is a function that executes a single loader within RunAll.
// Implementations must respect ctx cancellation — when ctx is done,
// the job should return promptly so RunAll can propagate the error.
type Job func(ctx context.Context) error

// RunAll executes all jobs in parallel using errgroup.
// On the first error, the shared context is cancelled so all remaining
// jobs can stop early. Returns the first non-nil error.
func RunAll(ctx context.Context, jobs ...Job) error {
	g, gCtx := errgroup.WithContext(ctx)

	for _, job := range jobs {
		g.Go(func() error {
			return job(gCtx)
		})
	}

	return g.Wait()
}
