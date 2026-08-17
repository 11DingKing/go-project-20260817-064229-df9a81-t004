package domain

import (
	"fmt"
	"sync/atomic"
	"time"
)

// Role represents a user role in the subsidy fund management system.
type Role string

const (
	RoleFundManager Role = "fund_manager"
	RoleEnterprise  Role = "enterprise"
	RoleExpert      Role = "expert"
)

// EnterpriseType categorizes applying enterprises in the automotive supply chain.
type EnterpriseType string

const (
	EnterpriseOEM     EnterpriseType = "oem"
	EnterpriseParts   EnterpriseType = "parts"
	EnterpriseBattery EnterpriseType = "battery"
)

// BatchStatus represents the lifecycle state of an application batch.
type BatchStatus string

const (
	BatchOpen       BatchStatus = "open"
	BatchClosed     BatchStatus = "closed"
	BatchRanked     BatchStatus = "ranked"
	BatchDisbursing BatchStatus = "disbursing"
	BatchCompleted  BatchStatus = "completed"
)

// ProjectStatus represents the lifecycle state of a project application.
type ProjectStatus string

const (
	ProjectSubmitted   ProjectStatus = "submitted"
	ProjectUnderReview ProjectStatus = "under_review"
	ProjectApproved    ProjectStatus = "approved"
	ProjectRejected    ProjectStatus = "rejected"
	ProjectFunded      ProjectStatus = "funded"
	ProjectWaitlisted  ProjectStatus = "waitlisted"
	ProjectWithdrawn   ProjectStatus = "withdrawn"
	ProjectFailed      ProjectStatus = "verification_failed"
	ProjectCompleted   ProjectStatus = "completed"
)

// DisbursementStatus represents the state of a milestone disbursement.
type DisbursementStatus string

const (
	DisbursementPending   DisbursementStatus = "pending"
	DisbursementVerified  DisbursementStatus = "verified"
	DisbursementDisbursed DisbursementStatus = "disbursed"
	DisbursementFailed    DisbursementStatus = "failed"
	DisbursementManual    DisbursementStatus = "manual_override"
	DisbursementCancelled DisbursementStatus = "cancelled"
)

var idCounter atomic.Int64

// NewID generates a unique identifier with the given prefix.
func NewID(prefix string) string {
	n := idCounter.Add(1)
	return fmt.Sprintf("%s-%d", prefix, n)
}

// User represents an authenticated user in the system.
type User struct {
	ID           string `json:"id"`
	Role         Role   `json:"role"`
	EnterpriseID string `json:"enterprise_id,omitempty"`
	Name         string `json:"name"`
}

// Session represents an authenticated session.
type Session struct {
	Token     string    `json:"token"`
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Batch represents an application batch with a total fund quota.
type Batch struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	TotalQuota         int64       `json:"total_quota"`
	Allocated          int64       `json:"allocated"`
	Status             BatchStatus `json:"status"`
	Deadline           time.Time   `json:"deadline"`
	RegionalBalanceCap float64     `json:"regional_balance_cap"`
	CreatedAt          time.Time   `json:"created_at"`
	CreatedBy          string      `json:"created_by"`
}

// Project represents a transformation project submitted by an enterprise.
type Project struct {
	ID                   string         `json:"id"`
	BatchID              string         `json:"batch_id"`
	EnterpriseID         string         `json:"enterprise_id"`
	EnterpriseType       EnterpriseType `json:"enterprise_type"`
	Region               string         `json:"region"`
	Name                 string         `json:"name"`
	Description          string         `json:"description"`
	RequestedAmount      int64          `json:"requested_amount"`
	EmploymentCommitment int            `json:"employment_commitment"`
	CapacityCommitment   int64          `json:"capacity_commitment"`
	Status               ProjectStatus  `json:"status"`
	Score                float64        `json:"score"`
	ExpertRecommendation string         `json:"expert_recommendation,omitempty"`
	Rank                 int            `json:"rank"`
	AllocatedAmount      int64          `json:"allocated_amount"`
	DisbursedAmount      int64          `json:"disbursed_amount"`
	CreatedAt            time.Time      `json:"created_at"`
	SubmittedAt          time.Time      `json:"submitted_at"`
	FundedAt             *time.Time     `json:"funded_at,omitempty"`
	WithdrawnAt          *time.Time     `json:"withdrawn_at,omitempty"`
}

// Review represents an expert review of a project.
type Review struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	ExpertID       string    `json:"expert_id"`
	Score          float64   `json:"score"`
	Recommendation string    `json:"recommendation"`
	Comment        string    `json:"comment,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Milestone defines a project milestone with funding amount and achievement targets.
type Milestone struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Amount           int64   `json:"amount"`
	ProgressRequired float64 `json:"progress_required"`
	EmploymentPctReq float64 `json:"employment_pct_required"`
	CapacityPctReq   float64 `json:"capacity_pct_required"`
	Order            int     `json:"order"`
}

// Disbursement represents a milestone-based fund disbursement record.
type Disbursement struct {
	ID          string             `json:"id"`
	ProjectID   string             `json:"project_id"`
	MilestoneID string             `json:"milestone_id"`
	Amount      int64              `json:"amount"`
	Status      DisbursementStatus `json:"status"`
	Attempts    int                `json:"attempts"`
	MaxAttempts int                `json:"max_attempts"`
	LastError   string             `json:"last_error,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
	VerifiedAt  *time.Time         `json:"verified_at,omitempty"`
	DisbursedAt *time.Time         `json:"disbursed_at,omitempty"`
}

// ProgressReport represents an enterprise's progress self-report.
type ProgressReport struct {
	ProjectID   string    `json:"project_id"`
	ProgressPct float64   `json:"progress_pct"`
	Employment  int       `json:"employment"`
	Capacity    int64     `json:"capacity"`
	ReportedAt  time.Time `json:"reported_at"`
	ReportedBy  string    `json:"reported_by"`
}

// AuditLog represents a traceable system action record.
type AuditLog struct {
	ID           string    `json:"id"`
	ActorID      string    `json:"actor_id"`
	ActorRole    Role      `json:"actor_role"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	Details      string    `json:"details,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
}

// CanSubmitProject checks if a batch is open for project submissions.
func (b *Batch) CanSubmitProject() bool {
	return b.Status == BatchOpen
}

// AvailableQuota returns the remaining unallocated quota.
func (b *Batch) AvailableQuota() int64 {
	return b.TotalQuota - b.Allocated
}

// CanWithdraw checks if a project can be withdrawn.
func (p *Project) CanWithdraw() bool {
	return p.Status == ProjectFunded || p.Status == ProjectWaitlisted
}

// IsTerminal returns true if the disbursement is in a terminal state.
func (d *Disbursement) IsTerminal() bool {
	switch d.Status {
	case DisbursementDisbursed, DisbursementManual, DisbursementCancelled:
		return true
	default:
		return false
	}
}

// ValidateProjectSubmission checks required fields for a project submission.
func ValidateProjectSubmission(entType EnterpriseType, region, name string, amount, capacity int64, employment int) error {
	if region == "" {
		return NewError("INVALID_REGION", "region is required")
	}
	if name == "" {
		return NewError("INVALID_NAME", "project name is required")
	}
	if amount <= 0 {
		return NewError("INVALID_AMOUNT", "requested amount must be positive")
	}
	if employment < 0 {
		return NewError("INVALID_EMPLOYMENT", "employment commitment cannot be negative")
	}
	if capacity < 0 {
		return NewError("INVALID_CAPACITY", "capacity commitment cannot be negative")
	}
	switch entType {
	case EnterpriseOEM, EnterpriseParts, EnterpriseBattery:
	default:
		return NewError("INVALID_ENTERPRISE_TYPE", "enterprise type must be oem, parts, or battery")
	}
	return nil
}
