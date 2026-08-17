package auth

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"euroautofund/internal/domain"
	"euroautofund/internal/store"
)

// AuthService handles user authentication, session management, and RBAC.
type AuthService struct {
	store *store.Store
}

// New creates a new AuthService backed by the given store.
func New(s *store.Store) *AuthService {
	return &AuthService{store: s}
}

// SeedUsers populates the store with default users for each role.
func (a *AuthService) SeedUsers() error {
	return a.store.Mutate(func(d *store.Data) error {
		users := []*domain.User{
			{ID: "fm-1", Role: domain.RoleFundManager, Name: "Fund Manager One"},
			{ID: "ent-oem-1", Role: domain.RoleEnterprise, EnterpriseID: "ent-oem-1", Name: "OEM Enterprise"},
			{ID: "ent-parts-1", Role: domain.RoleEnterprise, EnterpriseID: "ent-parts-1", Name: "Parts Enterprise"},
			{ID: "ent-batt-1", Role: domain.RoleEnterprise, EnterpriseID: "ent-batt-1", Name: "Battery Enterprise"},
			{ID: "exp-1", Role: domain.RoleExpert, Name: "Expert One"},
			{ID: "exp-2", Role: domain.RoleExpert, Name: "Expert Two"},
			{ID: "exp-3", Role: domain.RoleExpert, Name: "Expert Three"},
		}
		for _, u := range users {
			if _, exists := d.Users[u.ID]; !exists {
				d.Users[u.ID] = u
			}
		}
		return nil
	})
}

// Login creates a session for the given user ID and returns a token.
func (a *AuthService) Login(userID string) (string, *domain.User, error) {
	var token string
	var user *domain.User
	err := a.store.Mutate(func(d *store.Data) error {
		u, ok := d.Users[userID]
		if !ok {
			return domain.ErrUnauthorized
		}
		token = generateToken()
		d.Sessions[token] = &domain.Session{
			Token:     token,
			UserID:    userID,
			ExpiresAt: time.Now().Add(24 * time.Hour),
		}
		user = u
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return token, user, nil
}

// Authenticate validates a session token and returns the associated user.
func (a *AuthService) Authenticate(token string) (*domain.User, error) {
	var user *domain.User
	err := a.store.View(func(d *store.Data) error {
		sess, ok := d.Sessions[token]
		if !ok {
			return domain.ErrUnauthorized
		}
		if time.Now().After(sess.ExpiresAt) {
			return domain.ErrUnauthorized
		}
		user = d.Users[sess.UserID]
		if user == nil {
			return domain.ErrUnauthorized
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// CanAccessProject checks whether a user may access a specific project.
func CanAccessProject(user *domain.User, project *domain.Project) bool {
	switch user.Role {
	case domain.RoleFundManager, domain.RoleExpert:
		return true
	case domain.RoleEnterprise:
		return user.EnterpriseID == project.EnterpriseID
	}
	return false
}

// CanManageBatch returns true if the user can create and manage batches.
func CanManageBatch(user *domain.User) bool {
	return user.Role == domain.RoleFundManager
}

// CanSubmitProject returns true if the user can submit projects.
func CanSubmitProject(user *domain.User) bool {
	return user.Role == domain.RoleEnterprise
}

// CanReview returns true if the user can review projects.
func CanReview(user *domain.User) bool {
	return user.Role == domain.RoleExpert
}

func generateToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}
