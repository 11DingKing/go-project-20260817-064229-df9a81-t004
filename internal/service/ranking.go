package service

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// RankBatch scores all reviewed projects, ranks them, and allocates funds
// subject to the total quota and regional balance cap. Projects that cannot
// be funded are placed on a waitlist in score order.
func (s *Service) RankBatch(batchID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		batch, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		if batch.Status != domain.BatchOpen && batch.Status != domain.BatchClosed {
			return domain.ErrInvalidState
		}

		var candidates []*domain.Project
		for _, p := range d.Projects {
			if p.BatchID != batchID {
				continue
			}
			if p.Status == domain.ProjectSubmitted || p.Status == domain.ProjectUnderReview {
				candidates = append(candidates, p)
			}
		}

		var approved []*domain.Project
		for _, p := range candidates {
			var total float64
			var count int
			for _, r := range d.Reviews {
				if r.ProjectID == p.ID {
					total += r.Score
					count++
				}
			}
			if count == 0 {
				p.Status = domain.ProjectRejected
				continue
			}
			p.Score = total / float64(count)
			p.Status = domain.ProjectApproved
			approved = append(approved, p)
		}

		slices.SortFunc(approved, func(a, b *domain.Project) int {
			if c := cmp.Compare(b.Score, a.Score); c != 0 {
				return c
			}
			return cmp.Compare(b.RequestedAmount, a.RequestedAmount)
		})

		regionalAllocation := make(map[string]int64)
		regionalCap := int64(float64(batch.TotalQuota) * batch.RegionalBalanceCap)

		var funded, waitlisted []*domain.Project
		for _, p := range approved {
			fitsTotal := batch.Allocated+p.RequestedAmount <= batch.TotalQuota
			fitsRegional := regionalAllocation[p.Region]+p.RequestedAmount <= regionalCap
			if fitsTotal && fitsRegional {
				p.Status = domain.ProjectFunded
				p.AllocatedAmount = p.RequestedAmount
				p.Rank = len(funded) + 1
				now := time.Now()
				p.FundedAt = &now
				batch.Allocated += p.RequestedAmount
				regionalAllocation[p.Region] += p.RequestedAmount
				funded = append(funded, p)
				s.createMilestonesAndDisbursements(d, p)
			} else {
				p.Status = domain.ProjectWaitlisted
				waitlisted = append(waitlisted, p)
			}
		}

		var waitlistIDs []string
		for _, p := range waitlisted {
			waitlistIDs = append(waitlistIDs, p.ID)
		}
		d.Waitlists[batchID] = waitlistIDs

		if len(funded) > 0 {
			batch.Status = domain.BatchRanked
		} else {
			batch.Status = domain.BatchRanked
		}

		s.audit(d, actor, "batch.rank", "batch", batchID,
			fmt.Sprintf("funded=%d, waitlisted=%d, allocated=%d", len(funded), len(waitlisted), batch.Allocated))
		return nil
	})
}

// GetRankingResult returns funded and waitlisted projects for a batch.
func (s *Service) GetRankingResult(batchID string) (funded []*domain.Project, waitlisted []*domain.Project, err error) {
	err = s.store.View(func(d *store.Data) error {
		batch, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		if batch.Status != domain.BatchRanked && batch.Status != domain.BatchDisbursing {
			return domain.ErrBatchNotRanked
		}
		for _, p := range d.Projects {
			if p.BatchID != batchID {
				continue
			}
			cloned := store.Clone(*p)
			if p.Status == domain.ProjectFunded {
				funded = append(funded, &cloned)
			} else if p.Status == domain.ProjectWaitlisted {
				waitlisted = append(waitlisted, &cloned)
			}
		}
		slices.SortFunc(funded, func(a, b *domain.Project) int {
			return cmp.Compare(a.Rank, b.Rank)
		})
		slices.SortFunc(waitlisted, func(a, b *domain.Project) int {
			return cmp.Compare(b.Score, a.Score)
		})
		return nil
	})
	return funded, waitlisted, err
}

// cascadeFromWaitlist promotes waitlisted projects into freed quota.
// Must be called within a Mutate callback.
func (s *Service) cascadeFromWaitlist(d *store.Data, batch *domain.Batch, actor *domain.User) {
	waitlist := d.Waitlists[batch.ID]
	if len(waitlist) == 0 {
		return
	}
	regionalAllocation := s.computeRegionalAllocation(d, batch.ID)
	regionalCap := int64(float64(batch.TotalQuota) * batch.RegionalBalanceCap)

	var newWaitlist []string
	promoted := 0
	for _, pid := range waitlist {
		wp, ok := d.Projects[pid]
		if !ok || wp.Status != domain.ProjectWaitlisted {
			continue
		}
		fitsTotal := batch.Allocated+wp.RequestedAmount <= batch.TotalQuota
		fitsRegional := regionalAllocation[wp.Region]+wp.RequestedAmount <= regionalCap
		if fitsTotal && fitsRegional {
			wp.Status = domain.ProjectFunded
			wp.AllocatedAmount = wp.RequestedAmount
			now := time.Now()
			wp.FundedAt = &now
			batch.Allocated += wp.RequestedAmount
			regionalAllocation[wp.Region] += wp.RequestedAmount
			s.createMilestonesAndDisbursements(d, wp)
			s.audit(d, actor, "project.cascade_funded", "project", wp.ID,
				fmt.Sprintf("promoted from waitlist, amount=%d", wp.RequestedAmount))
			promoted++
		} else {
			newWaitlist = append(newWaitlist, pid)
		}
	}
	d.Waitlists[batch.ID] = newWaitlist
	if promoted > 0 {
		s.audit(d, actor, "batch.cascade", "batch", batch.ID,
			fmt.Sprintf("promoted %d projects from waitlist", promoted))
	}
}
