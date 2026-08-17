package service

import (
	"fmt"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// PaymentExecutor simulates a payment gateway. Returns nil on success.
type PaymentExecutor func(amount int64, projectID, milestoneID string) error

// Service orchestrates all business logic for the subsidy fund system.
type Service struct {
	store   *store.Store
	payment PaymentExecutor
}

// New creates a Service backed by the given store with a no-op payment executor.
func New(s *store.Store) *Service {
	return &Service{
		store:   s,
		payment: func(int64, string, string) error { return nil },
	}
}

// WithPaymentExecutor replaces the payment executor (for testing).
func (s *Service) WithPaymentExecutor(fn PaymentExecutor) *Service {
	s.payment = fn
	return s
}

// audit appends an audit log entry. Must be called within a Mutate callback.
func (s *Service) audit(d *store.Data, actor *domain.User, action, rType, rID, details string) {
	d.AuditLogs = append(d.AuditLogs, &domain.AuditLog{
		ID:           domain.NewID("audit"),
		ActorID:      actor.ID,
		ActorRole:    actor.Role,
		Action:       action,
		ResourceType: rType,
		ResourceID:   rID,
		Details:      details,
		Timestamp:    time.Now(),
	})
}

// CreateBatch creates a new application batch with a total fund quota.
func (s *Service) CreateBatch(name string, totalQuota int64, deadline time.Time, regionalCap float64, actor *domain.User) (*domain.Batch, error) {
	if name == "" {
		return nil, domain.NewError("INVALID_NAME", "batch name is required")
	}
	if totalQuota <= 0 {
		return nil, domain.NewError("INVALID_QUOTA", "total quota must be positive")
	}
	if regionalCap <= 0 || regionalCap > 1 {
		regionalCap = 0.4
	}
	batch := &domain.Batch{
		ID:                 domain.NewID("batch"),
		Name:               name,
		TotalQuota:         totalQuota,
		Status:             domain.BatchOpen,
		Deadline:           deadline,
		RegionalBalanceCap: regionalCap,
		CreatedAt:          time.Now(),
		CreatedBy:          actor.ID,
	}
	err := s.store.Mutate(func(d *store.Data) error {
		d.Batches[batch.ID] = batch
		s.audit(d, actor, "batch.create", "batch", batch.ID, fmt.Sprintf("name=%s, quota=%d", name, totalQuota))
		return nil
	})
	if err != nil {
		return nil, err
	}
	cloned := store.Clone(*batch)
	return &cloned, nil
}

// CloseBatch closes a batch for new submissions.
func (s *Service) CloseBatch(batchID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		batch, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		if batch.Status != domain.BatchOpen {
			return domain.ErrInvalidState
		}
		batch.Status = domain.BatchClosed
		s.audit(d, actor, "batch.close", "batch", batchID, "closed for submissions")
		return nil
	})
}

// TopUpBatch adds funds to an existing batch and attempts to promote waitlisted projects.
func (s *Service) TopUpBatch(batchID string, amount int64, actor *domain.User) error {
	if amount <= 0 {
		return domain.NewError("INVALID_AMOUNT", "top-up amount must be positive")
	}
	return s.store.Mutate(func(d *store.Data) error {
		batch, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		batch.TotalQuota += amount
		s.audit(d, actor, "batch.topup", "batch", batchID, fmt.Sprintf("added %d cents", amount))
		if batch.Status == domain.BatchRanked || batch.Status == domain.BatchDisbursing {
			s.cascadeFromWaitlist(d, batch, actor)
		}
		return nil
	})
}

// GetBatch retrieves a batch by ID.
func (s *Service) GetBatch(batchID string) (*domain.Batch, error) {
	var result *domain.Batch
	err := s.store.View(func(d *store.Data) error {
		b, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		cloned := store.Clone(*b)
		result = &cloned
		return nil
	})
	return result, err
}

// ListBatches returns all batches.
func (s *Service) ListBatches() []*domain.Batch {
	var result []*domain.Batch
	s.store.View(func(d *store.Data) error {
		for _, b := range d.Batches {
			cloned := store.Clone(*b)
			result = append(result, &cloned)
		}
		return nil
	})
	return result
}

// CloseExpiredBatches closes any open batch whose deadline has passed.
func (s *Service) CloseExpiredBatches() {
	now := time.Now()
	s.store.Mutate(func(d *store.Data) error {
		for _, batch := range d.Batches {
			if batch.Status == domain.BatchOpen && now.After(batch.Deadline) {
				batch.Status = domain.BatchClosed
				d.AuditLogs = append(d.AuditLogs, &domain.AuditLog{
					ID:           domain.NewID("audit"),
					ActorID:      "system",
					Action:       "batch.auto_close",
					ResourceType: "batch",
					ResourceID:   batch.ID,
					Details:      "auto-closed: deadline passed",
					Timestamp:    now,
				})
			}
		}
		return nil
	})
}

// computeRegionalAllocation calculates how much has been allocated per region
// for funded projects in a batch.
func (s *Service) computeRegionalAllocation(d *store.Data, batchID string) map[string]int64 {
	result := make(map[string]int64)
	for _, p := range d.Projects {
		if p.BatchID == batchID && p.Status == domain.ProjectFunded {
			result[p.Region] += p.AllocatedAmount
		}
	}
	return result
}
