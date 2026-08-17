package domain

import "fmt"

// Error is a domain-level error with a machine-readable code.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// NewError creates a new domain error.
func NewError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Predefined domain errors.
var (
	ErrBatchNotFound        = NewError("BATCH_NOT_FOUND", "batch not found")
	ErrBatchNotOpen         = NewError("BATCH_NOT_OPEN", "batch is not open for submissions")
	ErrBatchDeadlinePassed  = NewError("DEADLINE_PASSED", "batch submission deadline has passed")
	ErrBatchNotRanked       = NewError("BATCH_NOT_RANKED", "batch has not been ranked")
	ErrInvalidState         = NewError("INVALID_STATE", "invalid state transition")
	ErrProjectNotFound      = NewError("PROJECT_NOT_FOUND", "project not found")
	ErrInsufficientQuota    = NewError("INSUFFICIENT_QUOTA", "insufficient quota")
	ErrDuplicateSubmission  = NewError("DUPLICATE_SUBMISSION", "duplicate project submission")
	ErrDuplicateReview      = NewError("DUPLICATE_REVIEW", "duplicate review by same expert")
	ErrUnauthorized         = NewError("UNAUTHORIZED", "unauthorized")
	ErrForbidden            = NewError("FORBIDDEN", "forbidden")
	ErrDisbursementFailed   = NewError("DISBURSEMENT_FAILED", "disbursement failed")
	ErrMaxRetriesExceeded   = NewError("MAX_RETRIES_EXCEEDED", "max retries exceeded")
	ErrAlreadyExists        = NewError("ALREADY_EXISTS", "resource already exists")
	ErrDisbursementNotFound = NewError("DISBURSEMENT_NOT_FOUND", "disbursement not found")
	ErrInvalidAction        = NewError("INVALID_ACTION", "invalid action")
)
