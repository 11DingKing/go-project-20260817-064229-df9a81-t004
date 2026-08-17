package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"euroautofund/internal/domain"
)

func TestStoreCreateAndGetBatch(t *testing.T) {
	s := New("")
	batch := &domain.Batch{
		ID:         "batch-1",
		Name:       "Test Batch",
		TotalQuota: 1_000_000,
		Status:     domain.BatchOpen,
		Deadline:   time.Now().Add(time.Hour),
	}
	if err := s.Mutate(func(d *Data) error {
		d.Batches[batch.ID] = batch
		return nil
	}); err != nil {
		t.Fatalf("Mutate failed: %v", err)
	}
	var got *domain.Batch
	if err := s.View(func(d *Data) error {
		got = d.Batches["batch-1"]
		return nil
	}); err != nil {
		t.Fatalf("View failed: %v", err)
	}
	if got.Name != "Test Batch" {
		t.Errorf("expected name 'Test Batch', got %q", got.Name)
	}
	if got.TotalQuota != 1_000_000 {
		t.Errorf("expected quota 1000000, got %d", got.TotalQuota)
	}
}

func TestStoreConcurrency(t *testing.T) {
	s := New("")
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			s.Mutate(func(d *Data) error {
				d.Projects[domain.NewID("proj")] = &domain.Project{
					ID:           domain.NewID("proj"),
					Name:         "concurrent project",
					BatchID:      "batch-1",
					EnterpriseID: "ent-1",
				}
				return nil
			})
		}(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.View(func(d *Data) error {
				_ = len(d.Projects)
				return nil
			})
		}()
	}
	wg.Wait()
	count := 0
	s.View(func(d *Data) error {
		count = len(d.Projects)
		return nil
	})
	if count != 100 {
		t.Errorf("expected 100 projects, got %d", count)
	}
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.json")
	s1 := New(path)
	s1.Mutate(func(d *Data) error {
		d.Batches["batch-p"] = &domain.Batch{
			ID:         "batch-p",
			Name:       "Persisted",
			TotalQuota: 500_000,
		}
		return nil
	})
	s2 := New(path)
	var got *domain.Batch
	s2.View(func(d *Data) error {
		got = d.Batches["batch-p"]
		return nil
	})
	if got == nil {
		t.Fatal("batch not persisted")
	}
	if got.Name != "Persisted" {
		t.Errorf("expected 'Persisted', got %q", got.Name)
	}
	if got.TotalQuota != 500_000 {
		t.Errorf("expected 500000, got %d", got.TotalQuota)
	}
}

func TestStoreViewErrorPropagation(t *testing.T) {
	s := New("")
	err := s.View(func(d *Data) error {
		return domain.ErrBatchNotFound
	})
	if err != domain.ErrBatchNotFound {
		t.Errorf("expected ErrBatchNotFound, got %v", err)
	}
}

func TestStoreCloneDeepCopy(t *testing.T) {
	original := domain.Batch{
		ID:         "batch-c",
		Name:       "Clone Test",
		TotalQuota: 100,
	}
	cloned := Clone(original)
	cloned.TotalQuota = 999
	if original.TotalQuota != 100 {
		t.Error("Clone did not deep-copy; original was mutated")
	}
}
