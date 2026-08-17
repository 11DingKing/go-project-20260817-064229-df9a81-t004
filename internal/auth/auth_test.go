package auth

import (
	"testing"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

func TestAuthLoginAndAuthenticate(t *testing.T) {
	s := store.New("")
	a := New(s)
	if err := a.SeedUsers(); err != nil {
		t.Fatalf("SeedUsers: %v", err)
	}
	token, user, err := a.Login("fm-1")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if token == "" {
		t.Error("expected non-empty token")
	}
	if user.ID != "fm-1" {
		t.Errorf("expected fm-1, got %s", user.ID)
	}
	if user.Role != domain.RoleFundManager {
		t.Errorf("expected fund_manager role, got %s", user.Role)
	}
	authed, err := a.Authenticate(token)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if authed.ID != "fm-1" {
		t.Errorf("expected fm-1, got %s", authed.ID)
	}
}

func TestAuthInvalidLogin(t *testing.T) {
	s := store.New("")
	a := New(s)
	a.SeedUsers()
	_, _, err := a.Login("nonexistent")
	if err != domain.ErrUnauthorized {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
	_, err = a.Authenticate("invalid-token")
	if err != domain.ErrUnauthorized {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
}

func TestAuthSessionExpiry(t *testing.T) {
	s := store.New("")
	a := New(s)
	a.SeedUsers()
	token, _, _ := a.Login("exp-1")
	s.Mutate(func(d *store.Data) error {
		d.Sessions[token].ExpiresAt = time.Now().Add(-time.Hour)
		return nil
	})
	_, err := a.Authenticate(token)
	if err != domain.ErrUnauthorized {
		t.Errorf("expected ErrUnauthorized for expired session, got %v", err)
	}
}

func TestAuthRBAC(t *testing.T) {
	fm := &domain.User{ID: "fm-1", Role: domain.RoleFundManager}
	ent := &domain.User{ID: "ent-1", Role: domain.RoleEnterprise, EnterpriseID: "ent-1"}
	entOther := &domain.User{ID: "ent-2", Role: domain.RoleEnterprise, EnterpriseID: "ent-2"}
	exp := &domain.User{ID: "exp-1", Role: domain.RoleExpert}
	proj := &domain.Project{ID: "p-1", EnterpriseID: "ent-1"}

	if !CanManageBatch(fm) {
		t.Error("fund manager should manage batches")
	}
	if CanManageBatch(ent) {
		t.Error("enterprise should not manage batches")
	}
	if !CanSubmitProject(ent) {
		t.Error("enterprise should submit projects")
	}
	if !CanReview(exp) {
		t.Error("expert should review")
	}
	if CanReview(ent) {
		t.Error("enterprise should not review")
	}
	if !CanAccessProject(ent, proj) {
		t.Error("enterprise should access own project")
	}
	if CanAccessProject(entOther, proj) {
		t.Error("enterprise should not access other's project")
	}
	if !CanAccessProject(fm, proj) {
		t.Error("fund manager should access all projects")
	}
	if !CanAccessProject(exp, proj) {
		t.Error("expert should access all projects")
	}
}
