package audit

import (
	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// Filter specifies criteria for querying audit logs.
type Filter struct {
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
}

// Service provides audit log querying and analysis.
type Service struct {
	store *store.Store
}

// New creates a new audit Service.
func New(s *store.Store) *Service {
	return &Service{store: s}
}

// Query returns audit logs matching the given filter.
func (s *Service) Query(f Filter) []*domain.AuditLog {
	var result []*domain.AuditLog
	s.store.View(func(d *store.Data) error {
		for _, log := range d.AuditLogs {
			if f.ActorID != "" && log.ActorID != f.ActorID {
				continue
			}
			if f.Action != "" && log.Action != f.Action {
				continue
			}
			if f.ResourceType != "" && log.ResourceType != f.ResourceType {
				continue
			}
			if f.ResourceID != "" && log.ResourceID != f.ResourceID {
				continue
			}
			cl := store.Clone(*log)
			result = append(result, &cl)
		}
		return nil
	})
	return result
}

// ResourceTrail returns the full audit trail for a specific resource, ordered
// chronologically.
func (s *Service) ResourceTrail(resourceType, resourceID string) []*domain.AuditLog {
	var result []*domain.AuditLog
	s.store.View(func(d *store.Data) error {
		for _, log := range d.AuditLogs {
			if log.ResourceType == resourceType && log.ResourceID == resourceID {
				cl := store.Clone(*log)
				result = append(result, &cl)
			}
		}
		return nil
	})
	return result
}

// Summary provides aggregate statistics about audit activity.
type Summary struct {
	TotalLogs      int            `json:"total_logs"`
	ByAction       map[string]int `json:"by_action"`
	ByResourceType map[string]int `json:"by_resource_type"`
	ByActor        map[string]int `json:"by_actor"`
}

// Summary computes aggregate statistics from the audit log.
func (s *Service) Summary() Summary {
	summary := Summary{
		ByAction:       make(map[string]int),
		ByResourceType: make(map[string]int),
		ByActor:        make(map[string]int),
	}
	s.store.View(func(d *store.Data) error {
		for _, log := range d.AuditLogs {
			summary.TotalLogs++
			summary.ByAction[log.Action]++
			summary.ByResourceType[log.ResourceType]++
			summary.ByActor[log.ActorID]++
		}
		return nil
	})
	return summary
}
