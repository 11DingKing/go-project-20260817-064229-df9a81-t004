package service

import (
	"context"
	"time"
)

// BackgroundProcessor runs periodic maintenance tasks.
type BackgroundProcessor struct {
	service *Service
	tick    time.Duration
}

// NewBackgroundProcessor creates a processor that checks every tick interval.
func NewBackgroundProcessor(s *Service) *BackgroundProcessor {
	return &BackgroundProcessor{
		service: s,
		tick:    30 * time.Second,
	}
}

// Start runs the background processor until the context is cancelled.
func (bp *BackgroundProcessor) Start(ctx context.Context) {
	ticker := time.NewTicker(bp.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			bp.service.CloseExpiredBatches()
			bp.service.RetryFailedDisbursements()
		}
	}
}
