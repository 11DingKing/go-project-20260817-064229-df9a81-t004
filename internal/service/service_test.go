package service

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

func fmUser() *domain.User {
	return &domain.User{ID: "fm-1", Role: domain.RoleFundManager}
}

func entUser(id string) *domain.User {
	return &domain.User{ID: id, Role: domain.RoleEnterprise, EnterpriseID: id}
}

func expUser(id string) *domain.User {
	return &domain.User{ID: id, Role: domain.RoleExpert}
}

func setupService() *Service {
	return New(store.New(""))
}

func TestBatchLifecycle(t *testing.T) {
	svc := setupService()
	batch, err := svc.CreateBatch("2026 EV Fund", 1_000_000_00, time.Now().Add(time.Hour), 0.4, fmUser())
	if err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	if batch.Status != domain.BatchOpen {
		t.Errorf("expected open, got %s", batch.Status)
	}
	if batch.TotalQuota != 1_000_000_00 {
		t.Errorf("expected 100000000, got %d", batch.TotalQuota)
	}
	if err := svc.CloseBatch(batch.ID, fmUser()); err != nil {
		t.Fatalf("CloseBatch: %v", err)
	}
	got, _ := svc.GetBatch(batch.ID)
	if got.Status != domain.BatchClosed {
		t.Errorf("expected closed, got %s", got.Status)
	}
	if err := svc.CloseBatch(batch.ID, fmUser()); err == nil {
		t.Error("expected error closing already-closed batch")
	}
	if _, err := svc.CreateBatch("", 100, time.Now(), 0.4, fmUser()); err == nil {
		t.Error("expected error for empty name")
	}
	if _, err := svc.CreateBatch("test", 0, time.Now(), 0.4, fmUser()); err == nil {
		t.Error("expected error for zero quota")
	}
}

func TestProjectSubmissionAndReview(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("test", 10_000_000, time.Now().Add(time.Hour), 0.4, fmUser())

	proj, err := svc.SubmitProject(batch.ID, "ent-oem-1", domain.EnterpriseOEM,
		"Germany", "EV Platform", "desc", 5_000_000, 500, 100000, entUser("ent-oem-1"))
	if err != nil {
		t.Fatalf("SubmitProject: %v", err)
	}
	if proj.Status != domain.ProjectSubmitted {
		t.Errorf("expected submitted, got %s", proj.Status)
	}

	_, err = svc.SubmitProject(batch.ID, "ent-oem-1", domain.EnterpriseOEM,
		"Germany", "EV Platform", "desc", 5_000_000, 500, 100000, entUser("ent-oem-1"))
	if err != domain.ErrDuplicateSubmission {
		t.Errorf("expected duplicate submission error, got %v", err)
	}

	review, err := svc.SubmitReview(proj.ID, "exp-1", 85.0, "approve", "strong project", expUser("exp-1"))
	if err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}
	if review.Score != 85.0 {
		t.Errorf("expected score 85, got %f", review.Score)
	}

	_, err = svc.SubmitReview(proj.ID, "exp-1", 90.0, "approve", "", expUser("exp-1"))
	if err != domain.ErrDuplicateReview {
		t.Errorf("expected duplicate review error, got %v", err)
	}

	_, err = svc.SubmitReview(proj.ID, "exp-2", 150.0, "approve", "", expUser("exp-2"))
	if err == nil {
		t.Error("expected error for invalid score")
	}

	got, _ := svc.GetProject(proj.ID, entUser("ent-oem-1"))
	if got.Status != domain.ProjectUnderReview {
		t.Errorf("expected under_review, got %s", got.Status)
	}

	_, err = svc.GetProject(proj.ID, entUser("ent-other"))
	if err != domain.ErrForbidden {
		t.Errorf("expected forbidden, got %v", err)
	}
}

func TestRankingAndAllocation(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("rank test", 10_000_000, time.Now().Add(time.Hour), 0.4, fmUser())

	projs := make([]string, 5)
	regions := []string{"Germany", "Germany", "France", "France", "Italy"}
	scores := []float64{90, 80, 85, 70, 75}
	for i := 0; i < 5; i++ {
		entID := fmt.Sprintf("ent-%d", i)
		p, _ := svc.SubmitProject(batch.ID, entID, domain.EnterpriseOEM,
			regions[i], fmt.Sprintf("proj-%d", i), "", 3_000_000, 100, 10000, entUser(entID))
		projs[i] = p.ID
		svc.SubmitReview(p.ID, "exp-1", scores[i], "approve", "", expUser("exp-1"))
	}

	svc.CloseBatch(batch.ID, fmUser())
	if err := svc.RankBatch(batch.ID, fmUser()); err != nil {
		t.Fatalf("RankBatch: %v", err)
	}

	got, _ := svc.GetBatch(batch.ID)
	if got.Allocated > got.TotalQuota {
		t.Errorf("allocated %d exceeds total %d", got.Allocated, got.TotalQuota)
	}

	funded, waitlisted, err := svc.GetRankingResult(batch.ID)
	if err != nil {
		t.Fatalf("GetRankingResult: %v", err)
	}
	if len(funded) != 3 {
		t.Errorf("expected 3 funded (quota=10M, each=3M), got %d", len(funded))
	}
	if len(waitlisted) != 2 {
		t.Errorf("expected 2 waitlisted, got %d", len(waitlisted))
	}
	if funded[0].Score != 90 {
		t.Errorf("expected highest score 90 first, got %f", funded[0].Score)
	}

	germanyAlloc := int64(0)
	for _, p := range funded {
		if p.Region == "Germany" {
			germanyAlloc += p.AllocatedAmount
		}
	}
	cap := int64(float64(batch.TotalQuota) * 0.4)
	if germanyAlloc > cap {
		t.Errorf("Germany allocation %d exceeds cap %d", germanyAlloc, cap)
	}
}

func TestWaitlistCascade(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("cascade test", 6_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	p1, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 3_000_000, 100, 10000, entUser("ent-1"))
	p2, _ := svc.SubmitProject(batch.ID, "ent-2", domain.EnterpriseOEM, "France", "p2", "", 3_000_000, 100, 10000, entUser("ent-2"))
	p3, _ := svc.SubmitProject(batch.ID, "ent-3", domain.EnterpriseOEM, "Italy", "p3", "", 3_000_000, 100, 10000, entUser("ent-3"))

	svc.SubmitReview(p1.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p2.ID, "exp-1", 80, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p3.ID, "exp-1", 70, "approve", "", expUser("exp-1"))

	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	funded, waitlisted, _ := svc.GetRankingResult(batch.ID)
	if len(funded) != 2 {
		t.Fatalf("expected 2 funded, got %d", len(funded))
	}
	if len(waitlisted) != 1 {
		t.Fatalf("expected 1 waitlisted, got %d", len(waitlisted))
	}
	withdrawnID := funded[0].ID

	if err := svc.WithdrawProject(withdrawnID, entUser(funded[0].EnterpriseID)); err != nil {
		t.Fatalf("WithdrawProject: %v", err)
	}

	funded2, waitlisted2, _ := svc.GetRankingResult(batch.ID)
	if len(funded2) != 2 {
		t.Errorf("expected 2 funded after cascade, got %d", len(funded2))
	}
	if len(waitlisted2) != 0 {
		t.Errorf("expected 0 waitlisted after cascade, got %d", len(waitlisted2))
	}

	withdrawnProj, _ := svc.GetProject(withdrawnID, fmUser())
	if withdrawnProj.Status != domain.ProjectWithdrawn {
		t.Errorf("expected withdrawn status, got %s", withdrawnProj.Status)
	}

	batch2, _ := svc.GetBatch(batch.ID)
	if batch2.Allocated != 6_000_000 {
		t.Errorf("expected allocated 6000000 after cascade, got %d", batch2.Allocated)
	}
}

func TestVerifyProjectFailureReleasesQuota(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("verify test", 6_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	p1, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 3_000_000, 100, 10000, entUser("ent-1"))
	p2, _ := svc.SubmitProject(batch.ID, "ent-2", domain.EnterpriseOEM, "France", "p2", "", 3_000_000, 100, 10000, entUser("ent-2"))
	p3, _ := svc.SubmitProject(batch.ID, "ent-3", domain.EnterpriseOEM, "Italy", "p3", "", 3_000_000, 100, 10000, entUser("ent-3"))

	svc.SubmitReview(p1.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p2.ID, "exp-1", 80, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p3.ID, "exp-1", 70, "approve", "", expUser("exp-1"))

	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	funded, _, _ := svc.GetRankingResult(batch.ID)
	failedID := funded[0].ID

	if err := svc.VerifyProject(failedID, false, fmUser()); err != nil {
		t.Fatalf("VerifyProject: %v", err)
	}

	proj, _ := svc.GetProject(failedID, fmUser())
	if proj.Status != domain.ProjectFailed {
		t.Errorf("expected verification_failed, got %s", proj.Status)
	}

	funded2, waitlisted2, _ := svc.GetRankingResult(batch.ID)
	if len(funded2) != 2 {
		t.Errorf("expected 2 funded after verify-fail cascade, got %d", len(funded2))
	}
	if len(waitlisted2) != 0 {
		t.Errorf("expected 0 waitlisted after cascade, got %d", len(waitlisted2))
	}
}

func TestDisbursementFlow(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("disb test", 10_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	p, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 10_000_000, 100, 10000, entUser("ent-1"))
	svc.SubmitReview(p.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	disbs, err := svc.ListDisbursements(p.ID, fmUser())
	if err != nil {
		t.Fatalf("ListDisbursements: %v", err)
	}
	if len(disbs) != 3 {
		t.Fatalf("expected 3 disbursements, got %d", len(disbs))
	}
	if disbs[0].Status != domain.DisbursementPending {
		t.Errorf("expected pending, got %s", disbs[0].Status)
	}

	if err := svc.ReportProgress(p.ID, 0.0, 50, 0, entUser("ent-1")); err != nil {
		t.Fatalf("ReportProgress: %v", err)
	}

	if err := svc.VerifyDisbursement(p.ID, disbs[0].ID, fmUser()); err != nil {
		t.Fatalf("VerifyDisbursement: %v", err)
	}

	if err := svc.PayDisbursement(p.ID, disbs[0].ID, fmUser()); err != nil {
		t.Fatalf("PayDisbursement: %v", err)
	}

	got, _ := svc.ListDisbursements(p.ID, fmUser())
	if got[0].Status != domain.DisbursementDisbursed {
		t.Errorf("expected disbursed, got %s", got[0].Status)
	}
	proj, _ := svc.GetProject(p.ID, fmUser())
	if proj.DisbursedAmount != 3_000_000 {
		t.Errorf("expected disbursed 3000000, got %d", proj.DisbursedAmount)
	}

	if err := svc.VerifyDisbursement(p.ID, disbs[0].ID, fmUser()); err == nil {
		t.Error("expected error re-verifying disbursed payment")
	}
}

func TestDisbursementVerificationFailure(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("verify-fail test", 10_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	p, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 10_000_000, 100, 10000, entUser("ent-1"))
	svc.SubmitReview(p.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	disbs, _ := svc.ListDisbursements(p.ID, fmUser())

	svc.ReportProgress(p.ID, 0.3, 30, 3000, entUser("ent-1"))

	err := svc.VerifyDisbursement(p.ID, disbs[1].ID, fmUser())
	if err == nil {
		t.Error("expected verification failure for milestone 2")
	}

	got, _ := svc.ListDisbursements(p.ID, fmUser())
	if got[1].Status != domain.DisbursementFailed {
		t.Errorf("expected failed, got %s", got[1].Status)
	}
}

func TestDisbursementRetry(t *testing.T) {
	var failCount int
	failingSvc := New(store.New("")).WithPaymentExecutor(func(amt int64, pid, mid string) error {
		failCount++
		if failCount <= 1 {
			return errors.New("payment gateway unavailable")
		}
		return nil
	})

	batch, _ := failingSvc.CreateBatch("retry test", 10_000_000, time.Now().Add(time.Hour), 1.0, fmUser())
	p, _ := failingSvc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 10_000_000, 100, 10000, entUser("ent-1"))
	failingSvc.SubmitReview(p.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	failingSvc.CloseBatch(batch.ID, fmUser())
	failingSvc.RankBatch(batch.ID, fmUser())

	disbs, _ := failingSvc.ListDisbursements(p.ID, fmUser())
	failingSvc.ReportProgress(p.ID, 0.0, 50, 0, entUser("ent-1"))

	failingSvc.VerifyDisbursement(p.ID, disbs[0].ID, fmUser())
	err := failingSvc.PayDisbursement(p.ID, disbs[0].ID, fmUser())
	if err == nil {
		t.Fatal("expected payment failure on first attempt")
	}

	got, _ := failingSvc.ListDisbursements(p.ID, fmUser())
	if got[0].Status != domain.DisbursementFailed {
		t.Errorf("expected failed after pay error, got %s", got[0].Status)
	}

	if err := failingSvc.RetryDisbursement(p.ID, disbs[0].ID, fmUser()); err != nil {
		t.Fatalf("RetryDisbursement: %v", err)
	}

	got2, _ := failingSvc.ListDisbursements(p.ID, fmUser())
	if got2[0].Status != domain.DisbursementDisbursed {
		t.Errorf("expected disbursed after retry, got %s", got2[0].Status)
	}
}

func TestDisbursementMaxRetries(t *testing.T) {
	svc := setupService()
	svc = svc.WithPaymentExecutor(func(amt int64, pid, mid string) error {
		return errors.New("permanent gateway failure")
	})

	batch, _ := svc.CreateBatch("max retry test", 10_000_000, time.Now().Add(time.Hour), 1.0, fmUser())
	p, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 10_000_000, 100, 10000, entUser("ent-1"))
	svc.SubmitReview(p.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	disbs, _ := svc.ListDisbursements(p.ID, fmUser())
	svc.ReportProgress(p.ID, 0.0, 50, 0, entUser("ent-1"))

	svc.VerifyDisbursement(p.ID, disbs[0].ID, fmUser())
	svc.PayDisbursement(p.ID, disbs[0].ID, fmUser())
	svc.RetryDisbursement(p.ID, disbs[0].ID, fmUser())
	svc.RetryDisbursement(p.ID, disbs[0].ID, fmUser())

	err := svc.RetryDisbursement(p.ID, disbs[0].ID, fmUser())
	if err != domain.ErrMaxRetriesExceeded {
		t.Errorf("expected max retries exceeded, got %v", err)
	}
}

func TestManualDisbursement(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("manual test", 10_000_000, time.Now().Add(time.Hour), 1.0, fmUser())
	p, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 10_000_000, 100, 10000, entUser("ent-1"))
	svc.SubmitReview(p.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	disbs, _ := svc.ListDisbursements(p.ID, fmUser())

	if err := svc.ManualDisbursement(p.ID, disbs[0].ID, "force_pay", fmUser()); err != nil {
		t.Fatalf("ManualDisbursement force_pay: %v", err)
	}
	got, _ := svc.ListDisbursements(p.ID, fmUser())
	if got[0].Status != domain.DisbursementManual {
		t.Errorf("expected manual_override, got %s", got[0].Status)
	}

	if err := svc.ManualDisbursement(p.ID, disbs[1].ID, "cancel", fmUser()); err != nil {
		t.Fatalf("ManualDisbursement cancel: %v", err)
	}

	if err := svc.ManualDisbursement(p.ID, disbs[2].ID, "cancel", fmUser()); err != nil {
		t.Fatalf("ManualDisbursement cancel: %v", err)
	}

	proj, _ := svc.GetProject(p.ID, fmUser())
	if proj.Status != domain.ProjectCompleted {
		t.Errorf("expected completed after all disbursements resolved, got %s", proj.Status)
	}
}

func TestConcurrentProjectSubmission(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("concurrent test", 100_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	var wg sync.WaitGroup
	numProjects := 50
	for i := 0; i < numProjects; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			entID := fmt.Sprintf("ent-%d", idx)
			_, err := svc.SubmitProject(batch.ID, entID, domain.EnterpriseOEM,
				"Germany", fmt.Sprintf("proj-%d", idx), "", 1_000_000, 100, 10000, entUser(entID))
			if err != nil {
				t.Errorf("SubmitProject %d: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	projs := svc.ListProjectsByBatch(batch.ID)
	if len(projs) != numProjects {
		t.Errorf("expected %d projects, got %d", numProjects, len(projs))
	}
}

func TestTopUpTriggersCascade(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("topup test", 6_000_000, time.Now().Add(time.Hour), 1.0, fmUser())

	p1, _ := svc.SubmitProject(batch.ID, "ent-1", domain.EnterpriseOEM, "Germany", "p1", "", 3_000_000, 100, 10000, entUser("ent-1"))
	p2, _ := svc.SubmitProject(batch.ID, "ent-2", domain.EnterpriseOEM, "France", "p2", "", 3_000_000, 100, 10000, entUser("ent-2"))
	p3, _ := svc.SubmitProject(batch.ID, "ent-3", domain.EnterpriseOEM, "Italy", "p3", "", 3_000_000, 100, 10000, entUser("ent-3"))

	svc.SubmitReview(p1.ID, "exp-1", 90, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p2.ID, "exp-1", 80, "approve", "", expUser("exp-1"))
	svc.SubmitReview(p3.ID, "exp-1", 70, "approve", "", expUser("exp-1"))

	svc.CloseBatch(batch.ID, fmUser())
	svc.RankBatch(batch.ID, fmUser())

	_, waitlisted, _ := svc.GetRankingResult(batch.ID)
	if len(waitlisted) != 1 {
		t.Fatalf("expected 1 waitlisted, got %d", len(waitlisted))
	}

	if err := svc.TopUpBatch(batch.ID, 3_000_000, fmUser()); err != nil {
		t.Fatalf("TopUpBatch: %v", err)
	}

	funded, waitlisted2, _ := svc.GetRankingResult(batch.ID)
	if len(funded) != 3 {
		t.Errorf("expected 3 funded after topup, got %d", len(funded))
	}
	if len(waitlisted2) != 0 {
		t.Errorf("expected 0 waitlisted after topup, got %d", len(waitlisted2))
	}

	got, _ := svc.GetBatch(batch.ID)
	if got.TotalQuota != 9_000_000 {
		t.Errorf("expected total 9000000, got %d", got.TotalQuota)
	}
}

func TestCloseExpiredBatches(t *testing.T) {
	svc := setupService()
	batch, _ := svc.CreateBatch("expired test", 10_000_000, time.Now().Add(-time.Hour), 0.4, fmUser())

	svc.CloseExpiredBatches()

	got, _ := svc.GetBatch(batch.ID)
	if got.Status != domain.BatchClosed {
		t.Errorf("expected closed after deadline, got %s", got.Status)
	}
}
