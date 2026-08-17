package audit

import (
	"testing"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

func seedAuditLogs(t *testing.T, s *store.Store) {
	logs := []*domain.AuditLog{
		{ID: "a1", ActorID: "fm-1", ActorRole: domain.RoleFundManager, Action: "batch.create", ResourceType: "batch", ResourceID: "b1"},
		{ID: "a2", ActorID: "fm-1", ActorRole: domain.RoleFundManager, Action: "batch.close", ResourceType: "batch", ResourceID: "b1"},
		{ID: "a3", ActorID: "ent-1", ActorRole: domain.RoleEnterprise, Action: "project.submit", ResourceType: "project", ResourceID: "p1"},
		{ID: "a4", ActorID: "exp-1", ActorRole: domain.RoleExpert, Action: "review.submit", ResourceType: "review", ResourceID: "r1"},
	}
	s.Mutate(func(d *store.Data) error {
		d.AuditLogs = append(d.AuditLogs, logs...)
		return nil
	})
}

func TestAuditQuery(t *testing.T) {
	s := store.New("")
	seedAuditLogs(t, s)
	svc := New(s)

	all := svc.Query(Filter{})
	if len(all) != 4 {
		t.Errorf("expected 4 logs, got %d", len(all))
	}

	fmLogs := svc.Query(Filter{ActorID: "fm-1"})
	if len(fmLogs) != 2 {
		t.Errorf("expected 2 fm-1 logs, got %d", len(fmLogs))
	}

	batchLogs := svc.Query(Filter{ResourceType: "batch"})
	if len(batchLogs) != 2 {
		t.Errorf("expected 2 batch logs, got %d", len(batchLogs))
	}

	createLogs := svc.Query(Filter{Action: "batch.create"})
	if len(createLogs) != 1 {
		t.Errorf("expected 1 create log, got %d", len(createLogs))
	}
}

func TestAuditResourceTrail(t *testing.T) {
	s := store.New("")
	seedAuditLogs(t, s)
	svc := New(s)

	trail := svc.ResourceTrail("batch", "b1")
	if len(trail) != 2 {
		t.Errorf("expected 2 trail entries for batch b1, got %d", len(trail))
	}
	for _, log := range trail {
		if log.ResourceType != "batch" || log.ResourceID != "b1" {
			t.Error("trail contains unrelated entry")
		}
	}
}

func TestAuditSummary(t *testing.T) {
	s := store.New("")
	seedAuditLogs(t, s)
	svc := New(s)

	summary := svc.Summary()
	if summary.TotalLogs != 4 {
		t.Errorf("expected 4 total logs, got %d", summary.TotalLogs)
	}
	if summary.ByAction["batch.create"] != 1 {
		t.Errorf("expected 1 batch.create, got %d", summary.ByAction["batch.create"])
	}
	if summary.ByResourceType["batch"] != 2 {
		t.Errorf("expected 2 batch resources, got %d", summary.ByResourceType["batch"])
	}
	if summary.ByActor["fm-1"] != 2 {
		t.Errorf("expected 2 fm-1 actions, got %d", summary.ByActor["fm-1"])
	}
}
