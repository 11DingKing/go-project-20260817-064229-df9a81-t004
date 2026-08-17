package transport

import (
	"context"
	"net/http"

	"euroautofund/internal/domain"
)

func contextWithUser(r *http.Request, user *domain.User) context.Context {
	return context.WithValue(r.Context(), userKey, user)
}

func userFromContext(r *http.Request) *domain.User {
	u, _ := r.Context().Value(userKey).(*domain.User)
	return u
}
