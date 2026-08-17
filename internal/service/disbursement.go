package service

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// createMilestonesAndDisbursements generates standard milestones (30% / 30% /
// 40%) and corresponding pending disbursement records for a newly funded
// project. Must be called within a Mutate callback.
func (s *Service) createMilestonesAndDisbursements(d *store.Data, project *domain.Project) {
	amt := project.AllocatedAmount
	milestones := []domain.Milestone{
		{ID: domain.NewID("ms"), Name: "启动拨付", Amount: amt * 30 / 100, ProgressRequired: 0, EmploymentPctReq: 0.5, CapacityPctReq: 0, Order: 1},
		{ID: domain.NewID("ms"), Name: "中期拨付", Amount: amt * 30 / 100, ProgressRequired: 0.5, EmploymentPctReq: 0.8, CapacityPctReq: 0.5, Order: 2},
		{ID: domain.NewID("ms"), Name: "竣工拨付", Amount: amt * 40 / 100, ProgressRequired: 1.0, EmploymentPctReq: 1.0, CapacityPctReq: 1.0, Order: 3},
	}
	for _, m := range milestones {
		mc := m
		d.Milestones[m.ID] = &mc
		disb := &domain.Disbursement{
			ID:          domain.NewID("disb"),
			ProjectID:   project.ID,
			MilestoneID: m.ID,
			Amount:      m.Amount,
			Status:      domain.DisbursementPending,
			MaxAttempts: 3,
			CreatedAt:   time.Now(),
		}
		d.Disbursements[disb.ID] = disb
	}
}

// ListDisbursements returns all disbursement records for a project.
func (s *Service) ListDisbursements(projectID string, actor *domain.User) ([]*domain.Disbursement, error) {
	var result []*domain.Disbursement
	err := s.store.View(func(d *store.Data) error {
		project, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		if !canAccessProject(actor, project) {
			return domain.ErrForbidden
		}
		for _, disb := range d.Disbursements {
			if disb.ProjectID == projectID {
				cloned := store.Clone(*disb)
				result = append(result, &cloned)
			}
		}
		slices.SortFunc(result, func(a, b *domain.Disbursement) int {
			ma := d.Milestones[a.MilestoneID]
			mb := d.Milestones[b.MilestoneID]
			oa, ob := 0, 0
			if ma != nil {
				oa = ma.Order
			}
			if mb != nil {
				ob = mb.Order
			}
			return cmp.Compare(oa, ob)
		})
		return nil
	})
	return result, err
}

// VerifyDisbursement checks the latest progress report against the milestone
// requirements. On success the disbursement is marked verified; on failure it
// is marked failed with an explanatory error.
func (s *Service) VerifyDisbursement(projectID, disbursementID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		disb, ok := d.Disbursements[disbursementID]
		if !ok || disb.ProjectID != projectID {
			return domain.ErrDisbursementNotFound
		}
		if disb.IsTerminal() {
			return domain.ErrInvalidState
		}
		milestone := d.Milestones[disb.MilestoneID]
		project := d.Projects[projectID]
		if milestone == nil || project == nil {
			return domain.ErrProjectNotFound
		}
		progress := d.Progress[projectID]
		if progress == nil {
			disb.Status = domain.DisbursementFailed
			disb.LastError = "no progress report submitted"
			disb.Attempts++
			s.audit(d, actor, "disbursement.verify_fail", "disbursement", disbursementID, "no progress report")
			return domain.NewError("VERIFICATION_FAILED", "no progress report submitted")
		}
		if progress.ProgressPct < milestone.ProgressRequired {
			disb.Status = domain.DisbursementFailed
			disb.LastError = fmt.Sprintf("progress %.0f%% < required %.0f%%", progress.ProgressPct*100, milestone.ProgressRequired*100)
			disb.Attempts++
			s.audit(d, actor, "disbursement.verify_fail", "disbursement", disbursementID, disb.LastError)
			return domain.NewError("VERIFICATION_FAILED", disb.LastError)
		}
		requiredEmployment := float64(project.EmploymentCommitment) * milestone.EmploymentPctReq
		if float64(progress.Employment) < requiredEmployment {
			disb.Status = domain.DisbursementFailed
			disb.LastError = fmt.Sprintf("employment %d < required %.0f", progress.Employment, requiredEmployment)
			disb.Attempts++
			s.audit(d, actor, "disbursement.verify_fail", "disbursement", disbursementID, disb.LastError)
			return domain.NewError("VERIFICATION_FAILED", disb.LastError)
		}
		requiredCapacity := float64(project.CapacityCommitment) * milestone.CapacityPctReq
		if float64(progress.Capacity) < requiredCapacity {
			disb.Status = domain.DisbursementFailed
			disb.LastError = fmt.Sprintf("capacity %d < required %.0f", progress.Capacity, requiredCapacity)
			disb.Attempts++
			s.audit(d, actor, "disbursement.verify_fail", "disbursement", disbursementID, disb.LastError)
			return domain.NewError("VERIFICATION_FAILED", disb.LastError)
		}
		disb.Status = domain.DisbursementVerified
		now := time.Now()
		disb.VerifiedAt = &now
		disb.LastError = ""
		s.audit(d, actor, "disbursement.verify_pass", "disbursement", disbursementID, "verified")
		return nil
	})
}

// PayDisbursement executes the payment for a verified disbursement.
func (s *Service) PayDisbursement(projectID, disbursementID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		disb, ok := d.Disbursements[disbursementID]
		if !ok || disb.ProjectID != projectID {
			return domain.ErrDisbursementNotFound
		}
		if disb.Status != domain.DisbursementVerified {
			return domain.ErrInvalidState
		}
		project := d.Projects[projectID]
		if project == nil {
			return domain.ErrProjectNotFound
		}
		if err := s.payment(disb.Amount, projectID, disb.MilestoneID); err != nil {
			disb.Status = domain.DisbursementFailed
			disb.Attempts++
			disb.LastError = err.Error()
			s.audit(d, actor, "disbursement.pay_failed", "disbursement", disbursementID, err.Error())
			return domain.ErrDisbursementFailed
		}
		disb.Status = domain.DisbursementDisbursed
		now := time.Now()
		disb.DisbursedAt = &now
		project.DisbursedAmount += disb.Amount
		s.audit(d, actor, "disbursement.pay", "disbursement", disbursementID,
			fmt.Sprintf("paid %d cents", disb.Amount))
		s.checkProjectCompletion(d, project)
		return nil
	})
}

// RetryDisbursement re-verifies and re-pays a failed disbursement, up to the
// maximum number of attempts.
func (s *Service) RetryDisbursement(projectID, disbursementID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		disb, ok := d.Disbursements[disbursementID]
		if !ok || disb.ProjectID != projectID {
			return domain.ErrDisbursementNotFound
		}
		if disb.Status != domain.DisbursementFailed {
			return domain.ErrInvalidState
		}
		if disb.Attempts >= disb.MaxAttempts {
			return domain.ErrMaxRetriesExceeded
		}
		milestone := d.Milestones[disb.MilestoneID]
		project := d.Projects[projectID]
		if milestone == nil || project == nil {
			return domain.ErrProjectNotFound
		}
		progress := d.Progress[projectID]
		verified := false
		if progress != nil &&
			progress.ProgressPct >= milestone.ProgressRequired &&
			float64(progress.Employment) >= float64(project.EmploymentCommitment)*milestone.EmploymentPctReq &&
			float64(progress.Capacity) >= float64(project.CapacityCommitment)*milestone.CapacityPctReq {
			verified = true
		}
		if !verified {
			disb.Attempts++
			disb.LastError = "verification still failing on retry"
			s.audit(d, actor, "disbursement.retry_failed", "disbursement", disbursementID, "verification failed")
			return domain.NewError("VERIFICATION_FAILED", "verification still failing on retry")
		}
		if err := s.payment(disb.Amount, projectID, disb.MilestoneID); err != nil {
			disb.Attempts++
			disb.LastError = err.Error()
			s.audit(d, actor, "disbursement.retry_failed", "disbursement", disbursementID, err.Error())
			return domain.ErrDisbursementFailed
		}
		disb.Status = domain.DisbursementDisbursed
		now := time.Now()
		disb.DisbursedAt = &now
		disb.LastError = ""
		project.DisbursedAmount += disb.Amount
		s.audit(d, actor, "disbursement.retry_success", "disbursement", disbursementID,
			fmt.Sprintf("paid %d cents on retry", disb.Amount))
		s.checkProjectCompletion(d, project)
		return nil
	})
}

// ManualDisbursement allows the fund manager to force-pay or cancel a
// disbursement, bypassing verification.
func (s *Service) ManualDisbursement(projectID, disbursementID, action string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		disb, ok := d.Disbursements[disbursementID]
		if !ok || disb.ProjectID != projectID {
			return domain.ErrDisbursementNotFound
		}
		if disb.IsTerminal() {
			return domain.ErrInvalidState
		}
		project := d.Projects[projectID]
		if project == nil {
			return domain.ErrProjectNotFound
		}
		switch action {
		case "force_pay":
			disb.Status = domain.DisbursementManual
			now := time.Now()
			disb.DisbursedAt = &now
			disb.LastError = ""
			project.DisbursedAmount += disb.Amount
			s.audit(d, actor, "disbursement.manual_pay", "disbursement", disbursementID,
				fmt.Sprintf("manually disbursed %d cents", disb.Amount))
			s.checkProjectCompletion(d, project)
		case "cancel":
			disb.Status = domain.DisbursementCancelled
			disb.LastError = "cancelled by fund manager"
			s.audit(d, actor, "disbursement.manual_cancel", "disbursement", disbursementID, "manually cancelled")
			s.checkProjectCompletion(d, project)
		default:
			return domain.ErrInvalidAction
		}
		return nil
	})
}

// checkProjectCompletion marks the project as completed when all
// disbursements are in a terminal state.
func (s *Service) checkProjectCompletion(d *store.Data, project *domain.Project) {
	for _, disb := range d.Disbursements {
		if disb.ProjectID == project.ID && !disb.IsTerminal() {
			return
		}
	}
	project.Status = domain.ProjectCompleted
}

// RetryFailedDisbursements scans for failed disbursements with remaining
// retries and attempts to process them using the system identity.
func (s *Service) RetryFailedDisbursements() {
	systemUser := &domain.User{ID: "system", Role: domain.RoleFundManager}
	var failedIDs []struct{ projectID, disbID string }
	s.store.View(func(d *store.Data) error {
		for _, disb := range d.Disbursements {
			if disb.Status == domain.DisbursementFailed && disb.Attempts < disb.MaxAttempts {
				failedIDs = append(failedIDs, struct{ projectID, disbID string }{disb.ProjectID, disb.ID})
			}
		}
		return nil
	})
	for _, item := range failedIDs {
		_ = s.RetryDisbursement(item.projectID, item.disbID, systemUser)
	}
}
