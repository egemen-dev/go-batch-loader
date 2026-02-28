package batchloader_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	batchloader "github.com/egemen-dev/go-batch-loader"
)

// --- helpers ---

type testRecord struct {
	ID       string
	ParentID int
}

func intLoader(records []testRecord) *batchloader.Loader[int, testRecord] {
	return batchloader.New(
		func(_ context.Context, ids []int) ([]testRecord, error) {
			idSet := make(map[int]struct{}, len(ids))
			for _, id := range ids {
				idSet[id] = struct{}{}
			}
			var result []testRecord
			for _, r := range records {
				if _, ok := idSet[r.ParentID]; ok {
					result = append(result, r)
				}
			}
			return result, nil
		},
		func(r testRecord) int { return r.ParentID },
	)
}

// --- Load tests ---

func TestLoad_GroupsByKey(t *testing.T) {
	records := []testRecord{
		{ID: "a", ParentID: 1},
		{ID: "b", ParentID: 1},
		{ID: "c", ParentID: 2},
	}
	loader := intLoader(records)

	result, err := loader.Load(context.Background(), []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(result[1]) != 2 {
		t.Errorf("expected 2 records for parent 1, got %d", len(result[1]))
	}
	if len(result[2]) != 1 {
		t.Errorf("expected 1 record for parent 2, got %d", len(result[2]))
	}
}

func TestLoad_EmptyIDs(t *testing.T) {
	var called bool
	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]testRecord, error) {
			called = true
			return nil, nil
		},
		func(r testRecord) int { return r.ParentID },
	)

	result, err := loader.Load(context.Background(), []int{})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("fetch should not be called with empty ids")
	}
	if result == nil {
		t.Error("result should be non-nil empty map")
	}
	if len(result) != 0 {
		t.Errorf("expected empty map, got %d entries", len(result))
	}
}

func TestLoad_NilIDs(t *testing.T) {
	var called bool
	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]testRecord, error) {
			called = true
			return nil, nil
		},
		func(r testRecord) int { return r.ParentID },
	)

	result, err := loader.Load(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("fetch should not be called with nil ids")
	}
	if result == nil {
		t.Error("result should be non-nil empty map")
	}
}

func TestLoad_FetchError(t *testing.T) {
	fetchErr := errors.New("db error")
	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]testRecord, error) {
			return nil, fetchErr
		},
		func(r testRecord) int { return r.ParentID },
	)

	_, err := loader.Load(context.Background(), []int{1})
	if !errors.Is(err, fetchErr) {
		t.Errorf("expected fetch error, got %v", err)
	}
}

func TestLoad_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	loader := batchloader.New(
		func(ctx context.Context, ids []int) ([]testRecord, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
				return nil, nil
			}
		},
		func(r testRecord) int { return r.ParentID },
	)

	_, err := loader.Load(ctx, []int{1})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

// --- RunAll tests ---

func TestRunAll_Parallel(t *testing.T) {
	records1 := []testRecord{{ID: "a", ParentID: 1}}
	records2 := []testRecord{{ID: "b", ParentID: 2}}

	var result1 map[int][]testRecord
	var result2 map[int][]testRecord

	err := batchloader.RunAll(context.Background(),
		intLoader(records1).Into(&result1, []int{1}),
		intLoader(records2).Into(&result2, []int{2}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result1[1]) != 1 {
		t.Errorf("expected 1 record in result1[1], got %d", len(result1[1]))
	}
	if len(result2[2]) != 1 {
		t.Errorf("expected 1 record in result2[2], got %d", len(result2[2]))
	}
}

func TestRunAll_CancelsOnError(t *testing.T) {
	fetchErr := errors.New("loader2 failed")
	var loader1Calls atomic.Int32

	loader1 := batchloader.New(
		func(ctx context.Context, ids []int) ([]testRecord, error) {
			loader1Calls.Add(1)
			<-ctx.Done()
			return nil, ctx.Err()
		},
		func(r testRecord) int { return r.ParentID },
	)

	loader2 := batchloader.New(
		func(_ context.Context, ids []int) ([]testRecord, error) {
			return nil, fetchErr
		},
		func(r testRecord) int { return r.ParentID },
	)

	var r1, r2 map[int][]testRecord
	err := batchloader.RunAll(context.Background(),
		loader1.Into(&r1, []int{1}),
		loader2.Into(&r2, []int{2}),
	)

	if err == nil {
		t.Fatal("expected error from RunAll")
	}
	// loader1 must have been started and then unblocked by context cancellation.
	if loader1Calls.Load() != 1 {
		t.Errorf("expected loader1 to be called exactly once, got %d", loader1Calls.Load())
	}
}

func TestRunAll_NoJobs(t *testing.T) {
	err := batchloader.RunAll(context.Background())
	if err != nil {
		t.Errorf("expected nil error with no jobs, got %v", err)
	}
}

// --- Race tests ---

func TestLoad_Race(t *testing.T) {
	t.Parallel()

	records := []testRecord{
		{ID: "x", ParentID: 10},
		{ID: "y", ParentID: 20},
	}
	loader := intLoader(records)

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = loader.Load(context.Background(), []int{10, 20})
		}()
	}
	wg.Wait()
}

func TestRunAll_Race(t *testing.T) {
	t.Parallel()

	records := []testRecord{
		{ID: "a", ParentID: 1},
		{ID: "b", ParentID: 2},
	}

	for range 5 {
		var r1, r2 map[int][]testRecord
		err := batchloader.RunAll(context.Background(),
			intLoader(records).Into(&r1, []int{1}),
			intLoader(records).Into(&r2, []int{2}),
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}
