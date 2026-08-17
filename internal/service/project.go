package service

import (
	"fmt"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// SubmitProject creates a new project application in a batch.
func (s *Service) SubmitProject(
	batchID, enterpriseID string,
	entType domain.EnterpriseType,
	region, name, description string,
	requestedAmount int64,
	employmentCommitment int,
	capacityCommitment int64,
	actor *domain.User,
) (*domain.Project, error) {
	if err := domain.ValidateProjectSubmission(entType, region, name, requestedAmount, capacityCommitment, employmentCommitment); err != nil {
		return nil, err
	}
	project := &domain.Project{
		ID:                   domain.NewID("proj"),
		BatchID:              batchID,
		EnterpriseID:         enterpriseID,
		EnterpriseType:       entType,
		Region:               region,
		Name:                 name,
		Description:          description,
		RequestedAmount:      requestedAmount,
		EmploymentCommitment: employmentCommitment,
		CapacityCommitment:   capacityCommitment,
		Status:               domain.ProjectSubmitted,
		CreatedAt:            time.Now(),
		SubmittedAt:          time.Now(),
	}
	err := s.store.Mutate(func(d *store.Data) error {
		batch, ok := d.Batches[batchID]
		if !ok {
			return domain.ErrBatchNotFound
		}
		if !batch.CanSubmitProject() {
			return domain.ErrBatchNotOpen
		}
		if time.Now().After(batch.Deadline) {
			return domain.ErrBatchDeadlinePassed
		}
		for _, existing := range d.Projects {
			if existing.BatchID == batchID && existing.EnterpriseID == enterpriseID && existing.Name == name {
				return domain.ErrDuplicateSubmission
			}
		}
		d.Projects[project.ID] = project
		s.audit(d, actor, "project.submit", "project", project.ID,
			fmt.Sprintf("batch=%s, amount=%d, region=%s", batchID, requestedAmount, region))
		return nil
	})
	if err != nil {
		return nil, err
	}
	cloned := store.Clone(*project)
	return &cloned, nil
}

// GetProject retrieves a project, enforcing RBAC.
func (s *Service) GetProject(projectID string, actor *domain.User) (*domain.Project, error) {
	var result *domain.Project
	err := s.store.View(func(d *store.Data) error {
		p, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		if !canAccessProject(actor, p) {
			return domain.ErrForbidden
		}
		cloned := store.Clone(*p)
		result = &cloned
		return nil
	})
	return result, err
}

// ListProjects returns projects filtered by the actor's permissions.
func (s *Service) ListProjects(actor *domain.User) []*domain.Project {
	var result []*domain.Project
	s.store.View(func(d *store.Data) error {
		for _, p := range d.Projects {
			if !canAccessProject(actor, p) {
				continue
			}
			cloned := store.Clone(*p)
			result = append(result, &cloned)
		}
		return nil
	})
	return result
}

// ListProjectsByBatch returns all projects in a batch (no RBAC filter; caller
// should have fund manager or expert context).
func (s *Service) ListProjectsByBatch(batchID string) []*domain.Project {
	var result []*domain.Project
	s.store.View(func(d *store.Data) error {
		for _, p := range d.Projects {
			if p.BatchID == batchID {
				cloned := store.Clone(*p)
				result = append(result, &cloned)
			}
		}
		return nil
	})
	return result
}

// SubmitReview records an expert's review of a project.
func (s *Service) SubmitReview(projectID, expertID string, score float64, recommendation, comment string, actor *domain.User) (*domain.Review, error) {
	if score < 0 || score > 100 {
		return nil, domain.NewError("INVALID_SCORE", "score must be between 0 and 100")
	}
	review := &domain.Review{
		ID:             domain.NewID("review"),
		ProjectID:      projectID,
		ExpertID:       expertID,
		Score:          score,
		Recommendation: recommendation,
		Comment:        comment,
		CreatedAt:      time.Now(),
	}
	err := s.store.Mutate(func(d *store.Data) error {
		project, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		for _, r := range d.Reviews {
			if r.ProjectID == projectID && r.ExpertID == expertID {
				return domain.ErrDuplicateReview
			}
		}
		d.Reviews[review.ID] = review
		project.Status = domain.ProjectUnderReview
		project.ExpertRecommendation = recommendation
		s.audit(d, actor, "review.submit", "review", review.ID,
			fmt.Sprintf("project=%s, score=%.1f, rec=%s", projectID, score, recommendation))
		return nil
	})
	if err != nil {
		return nil, err
	}
	cloned := store.Clone(*review)
	return &cloned, nil
}

// ListReviews returns all reviews for a project.
func (s *Service) ListReviews(projectID string) []*domain.Review {
	var result []*domain.Review
	s.store.View(func(d *store.Data) error {
		for _, r := range d.Reviews {
			if r.ProjectID == projectID {
				cloned := store.Clone(*r)
				result = append(result, &cloned)
			}
		}
		return nil
	})
	return result
}

// WithdrawProject allows an enterprise to withdraw its project, releasing
// allocated quota and triggering waitlist cascade if needed.
func (s *Service) WithdrawProject(projectID string, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		project, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		if actor.Role == domain.RoleEnterprise && actor.EnterpriseID != project.EnterpriseID {
			return domain.ErrForbidden
		}
		if !project.CanWithdraw() {
			return domain.ErrInvalidState
		}
		batch := d.Batches[project.BatchID]
		now := time.Now()
		if project.Status == domain.ProjectFunded {
			batch.Allocated -= project.AllocatedAmount
			project.AllocatedAmount = 0
			s.audit(d, actor, "project.withdraw", "project", projectID, "released quota, triggering cascade")
			s.cascadeFromWaitlist(d, batch, actor)
		} else if project.Status == domain.ProjectWaitlisted {
			s.removeFromWaitlist(d, project.BatchID, projectID)
			s.audit(d, actor, "project.withdraw", "project", projectID, "removed from waitlist")
		}
		project.Status = domain.ProjectWithdrawn
		project.WithdrawnAt = &now
		return nil
	})
}

// VerifyProject is called by the fund manager to verify a funded project.
// If verification fails, quota is released and waitlist cascade is triggered.
func (s *Service) VerifyProject(projectID string, passed bool, actor *domain.User) error {
	return s.store.Mutate(func(d *store.Data) error {
		project, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		if project.Status != domain.ProjectFunded {
			return domain.ErrInvalidState
		}
		batch := d.Batches[project.BatchID]
		if passed {
			s.audit(d, actor, "project.verify_pass", "project", projectID, "verification passed")
			return nil
		}
		project.Status = domain.ProjectFailed
		batch.Allocated -= project.AllocatedAmount
		project.AllocatedAmount = 0
		s.audit(d, actor, "project.verify_fail", "project", projectID, "verification failed, quota released")
		s.cascadeFromWaitlist(d, batch, actor)
		return nil
	})
}

// ReportProgress records an enterprise's progress self-report for disbursement
// verification.
func (s *Service) ReportProgress(projectID string, progressPct float64, employment int, capacity int64, actor *domain.User) error {
	if progressPct < 0 || progressPct > 1 {
		return domain.NewError("INVALID_PROGRESS", "progress must be between 0 and 1")
	}
	return s.store.Mutate(func(d *store.Data) error {
		project, ok := d.Projects[projectID]
		if !ok {
			return domain.ErrProjectNotFound
		}
		if actor.Role == domain.RoleEnterprise && actor.EnterpriseID != project.EnterpriseID {
			return domain.ErrForbidden
		}
		if project.Status != domain.ProjectFunded {
			return domain.ErrInvalidState
		}
		d.Progress[projectID] = &domain.ProgressReport{
			ProjectID:   projectID,
			ProgressPct: progressPct,
			Employment:  employment,
			Capacity:    capacity,
			ReportedAt:  time.Now(),
			ReportedBy:  actor.ID,
		}
		s.audit(d, actor, "project.progress", "project", projectID,
			fmt.Sprintf("progress=%.0f%%, emp=%d, cap=%d", progressPct*100, employment, capacity))
		return nil
	})
}

// removeFromWaitlist removes a project from the batch waitlist.
func (s *Service) removeFromWaitlist(d *store.Data, batchID, projectID string) {
	wl := d.Waitlists[batchID]
	var newList []string
	for _, pid := range wl {
		if pid != projectID {
			newList = append(newList, pid)
		}
	}
	d.Waitlists[batchID] = newList
}

func canAccessProject(user *domain.User, project *domain.Project) bool {
	switch user.Role {
	case domain.RoleFundManager, domain.RoleExpert:
		return true
	case domain.RoleEnterprise:
		return user.EnterpriseID == project.EnterpriseID
	}
	return false
}
