package batchloader_test

import (
	"context"
	"testing"

	batchloader "github.com/egemen-dev/go-batch-loader"
)

func TestWithDedup_RemovesDuplicates(t *testing.T) {
	type Item struct {
		ID       string
		ParentID int
		Lang     string
	}

	records := []Item{
		{ID: "a", ParentID: 1, Lang: "tr"},
		{ID: "a", ParentID: 1, Lang: "tr"}, // duplicate
		{ID: "b", ParentID: 1, Lang: "en"},
	}

	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]Item, error) {
			return records, nil
		},
		func(i Item) int { return i.ParentID },
	).WithDedup(func(i Item) string { return i.ID })

	result, err := loader.Load(context.Background(), []int{1})
	if err != nil {
		t.Fatal(err)
	}

	if len(result[1]) != 2 {
		t.Errorf("expected 2 unique items, got %d", len(result[1]))
	}
}

func TestWithDedup_MultipleParents(t *testing.T) {
	type Item struct {
		ID       string
		ParentID int
	}

	records := []Item{
		{ID: "a", ParentID: 1},
		{ID: "a", ParentID: 1}, // dup for parent 1
		{ID: "b", ParentID: 2},
		{ID: "b", ParentID: 2}, // dup for parent 2
		{ID: "c", ParentID: 2},
	}

	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]Item, error) {
			return records, nil
		},
		func(i Item) int { return i.ParentID },
	).WithDedup(func(i Item) string { return i.ID })

	result, err := loader.Load(context.Background(), []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}

	if len(result[1]) != 1 {
		t.Errorf("expected 1 unique item for parent 1, got %d", len(result[1]))
	}
	if len(result[2]) != 2 {
		t.Errorf("expected 2 unique items for parent 2, got %d", len(result[2]))
	}
}

func TestWithDedup_NoDuplicates(t *testing.T) {
	type Item struct {
		ID       string
		ParentID int
	}

	records := []Item{
		{ID: "a", ParentID: 1},
		{ID: "b", ParentID: 1},
	}

	loader := batchloader.New(
		func(_ context.Context, ids []int) ([]Item, error) {
			return records, nil
		},
		func(i Item) int { return i.ParentID },
	).WithDedup(func(i Item) string { return i.ID })

	result, err := loader.Load(context.Background(), []int{1})
	if err != nil {
		t.Fatal(err)
	}

	if len(result[1]) != 2 {
		t.Errorf("expected 2 items (no dedup needed), got %d", len(result[1]))
	}
}
