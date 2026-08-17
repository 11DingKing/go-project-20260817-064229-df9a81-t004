package transport

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"euroautofund/internal/audit"
	"euroautofund/internal/auth"
	"euroautofund/internal/domain"
	"euroautofund/internal/service"
)

type contextKey string

const userKey contextKey = "user"

// Handler wires HTTP endpoints to the service layer.
type Handler struct {
	service *service.Service
	auth    *auth.AuthService
	audit   *audit.Service
}

// New creates a new Handler.
func New(svc *service.Service, a *auth.AuthService, au *audit.Service) *Handler {
	return &Handler{service: svc, auth: a, audit: au}
}

// Routes returns the HTTP handler with all routes registered.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", h.Login)

	mux.HandleFunc("POST /api/batches", h.requireRole(domain.RoleFundManager, h.CreateBatch))
	mux.HandleFunc("GET /api/batches", h.requireAuth(h.ListBatches))
	mux.HandleFunc("GET /api/batches/{id}", h.requireAuth(h.GetBatch))
	mux.HandleFunc("POST /api/batches/{id}/close", h.requireRole(domain.RoleFundManager, h.CloseBatch))
	mux.HandleFunc("POST /api/batches/{id}/rank", h.requireRole(domain.RoleFundManager, h.RankBatch))
	mux.HandleFunc("POST /api/batches/{id}/topup", h.requireRole(domain.RoleFundManager, h.TopUpBatch))

	mux.HandleFunc("POST /api/projects", h.requireRole(domain.RoleEnterprise, h.SubmitProject))
	mux.HandleFunc("GET /api/projects", h.requireAuth(h.ListProjects))
	mux.HandleFunc("GET /api/projects/{id}", h.requireAuth(h.GetProject))
	mux.HandleFunc("POST /api/projects/{id}/withdraw", h.requireRole(domain.RoleEnterprise, h.WithdrawProject))
	mux.HandleFunc("POST /api/projects/{id}/verify", h.requireRole(domain.RoleFundManager, h.VerifyProject))

	mux.HandleFunc("POST /api/projects/{id}/reviews", h.requireRole(domain.RoleExpert, h.SubmitReview))
	mux.HandleFunc("GET /api/projects/{id}/reviews", h.requireAuth(h.ListReviews))

	mux.HandleFunc("POST /api/projects/{id}/progress", h.requireRole(domain.RoleEnterprise, h.ReportProgress))

	mux.HandleFunc("GET /api/projects/{id}/disbursements", h.requireAuth(h.ListDisbursements))
	mux.HandleFunc("POST /api/projects/{id}/disbursements/{did}/verify", h.requireAuth(h.VerifyDisbursement))
	mux.HandleFunc("POST /api/projects/{id}/disbursements/{did}/pay", h.requireAuth(h.PayDisbursement))
	mux.HandleFunc("POST /api/projects/{id}/disbursements/{did}/retry", h.requireAuth(h.RetryDisbursement))
	mux.HandleFunc("POST /api/projects/{id}/disbursements/{did}/manual", h.requireRole(domain.RoleFundManager, h.ManualDisbursement))

	mux.HandleFunc("GET /api/audit", h.requireRole(domain.RoleFundManager, h.QueryAudit))
	mux.HandleFunc("GET /api/audit/summary", h.requireRole(domain.RoleFundManager, h.AuditSummary))

	return mux
}

func (h *Handler) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, err := h.auth.Authenticate(token)
		if err != nil {
			writeError(w, err)
			return
		}
		ctx := contextWithUser(r, user)
		next(w, r.WithContext(ctx))
	}
}

func (h *Handler) requireRole(role domain.Role, next http.HandlerFunc) http.HandlerFunc {
	return h.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r)
		if user.Role != role {
			writeError(w, domain.ErrForbidden)
			return
		}
		next(w, r)
	})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	token, user, err := h.auth.Login(req.UserID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token": token,
		"user":  user,
	})
}

func (h *Handler) CreateBatch(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		Name               string  `json:"name"`
		TotalQuota         int64   `json:"total_quota"`
		Deadline           string  `json:"deadline"`
		RegionalBalanceCap float64 `json:"regional_balance_cap"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	deadline, err := parseTime(req.Deadline)
	if err != nil {
		writeError(w, domain.NewError("INVALID_DEADLINE", "invalid deadline format, use RFC3339"))
		return
	}
	batch, err := h.service.CreateBatch(req.Name, req.TotalQuota, deadline, req.RegionalBalanceCap, user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

func (h *Handler) ListBatches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.service.ListBatches())
}

func (h *Handler) GetBatch(w http.ResponseWriter, r *http.Request) {
	batchID := r.PathValue("id")
	batch, err := h.service.GetBatch(batchID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (h *Handler) CloseBatch(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.CloseBatch(r.PathValue("id"), user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "closed"})
}

func (h *Handler) RankBatch(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.RankBatch(r.PathValue("id"), user); err != nil {
		writeError(w, err)
		return
	}
	funded, waitlisted, _ := h.service.GetRankingResult(r.PathValue("id"))
	if funded == nil {
		funded = []*domain.Project{}
	}
	if waitlisted == nil {
		waitlisted = []*domain.Project{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"funded":     funded,
		"waitlisted": waitlisted,
	})
}

func (h *Handler) TopUpBatch(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		Amount int64 `json:"amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	if err := h.service.TopUpBatch(r.PathValue("id"), req.Amount, user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "topped_up"})
}

func (h *Handler) SubmitProject(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		BatchID              string `json:"batch_id"`
		EnterpriseType       string `json:"enterprise_type"`
		Region               string `json:"region"`
		Name                 string `json:"name"`
		Description          string `json:"description"`
		RequestedAmount      int64  `json:"requested_amount"`
		EmploymentCommitment int    `json:"employment_commitment"`
		CapacityCommitment   int64  `json:"capacity_commitment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	project, err := h.service.SubmitProject(
		req.BatchID, user.EnterpriseID,
		domain.EnterpriseType(req.EnterpriseType),
		req.Region, req.Name, req.Description,
		req.RequestedAmount, req.EmploymentCommitment, req.CapacityCommitment,
		user,
	)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, project)
}

func (h *Handler) ListProjects(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	writeJSON(w, http.StatusOK, h.service.ListProjects(user))
}

func (h *Handler) GetProject(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	project, err := h.service.GetProject(r.PathValue("id"), user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (h *Handler) WithdrawProject(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.WithdrawProject(r.PathValue("id"), user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "withdrawn"})
}

func (h *Handler) VerifyProject(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		Passed bool `json:"passed"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := h.service.VerifyProject(r.PathValue("id"), req.Passed, user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "verified"})
}

func (h *Handler) SubmitReview(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		Score          float64 `json:"score"`
		Recommendation string  `json:"recommendation"`
		Comment        string  `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	review, err := h.service.SubmitReview(r.PathValue("id"), user.ID, req.Score, req.Recommendation, req.Comment, user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, review)
}

func (h *Handler) ListReviews(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.service.ListReviews(r.PathValue("id")))
}

func (h *Handler) ReportProgress(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		ProgressPct float64 `json:"progress_pct"`
		Employment  int     `json:"employment"`
		Capacity    int64   `json:"capacity"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	if err := h.service.ReportProgress(r.PathValue("id"), req.ProgressPct, req.Employment, req.Capacity, user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reported"})
}

func (h *Handler) ListDisbursements(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	disbs, err := h.service.ListDisbursements(r.PathValue("id"), user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, disbs)
}

func (h *Handler) VerifyDisbursement(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.VerifyDisbursement(r.PathValue("id"), r.PathValue("did"), user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "verified"})
}

func (h *Handler) PayDisbursement(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.PayDisbursement(r.PathValue("id"), r.PathValue("did"), user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "paid"})
}

func (h *Handler) RetryDisbursement(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	if err := h.service.RetryDisbursement(r.PathValue("id"), r.PathValue("did"), user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "retry_succeeded"})
}

func (h *Handler) ManualDisbursement(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, domain.NewError("INVALID_REQUEST", "invalid request body"))
		return
	}
	if err := h.service.ManualDisbursement(r.PathValue("id"), r.PathValue("did"), req.Action, user); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": req.Action})
}

func (h *Handler) QueryAudit(w http.ResponseWriter, r *http.Request) {
	f := audit.Filter{
		ActorID:      r.URL.Query().Get("actor_id"),
		Action:       r.URL.Query().Get("action"),
		ResourceType: r.URL.Query().Get("resource_type"),
		ResourceID:   r.URL.Query().Get("resource_id"),
	}
	logs := h.audit.Query(f)
	if logs == nil {
		logs = []*domain.AuditLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func (h *Handler) AuditSummary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.audit.Summary())
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var de *domain.Error
	if errors.As(err, &de) {
		switch de.Code {
		case "UNAUTHORIZED":
			status = http.StatusUnauthorized
		case "FORBIDDEN":
			status = http.StatusForbidden
		case "BATCH_NOT_FOUND", "PROJECT_NOT_FOUND", "DISBURSEMENT_NOT_FOUND":
			status = http.StatusNotFound
		case "INVALID_STATE", "INVALID_QUOTA", "INVALID_AMOUNT", "INVALID_PROGRESS",
			"DUPLICATE_SUBMISSION", "DUPLICATE_REVIEW", "ALREADY_EXISTS",
			"INVALID_NAME", "INVALID_REGION", "INVALID_SCORE", "INVALID_ENTERPRISE_TYPE",
			"INVALID_EMPLOYMENT", "INVALID_CAPACITY", "INVALID_REQUEST",
			"INVALID_DEADLINE", "INVALID_ACTION", "BATCH_NOT_OPEN",
			"DEADLINE_PASSED", "BATCH_NOT_RANKED":
			status = http.StatusBadRequest
		case "INSUFFICIENT_QUOTA":
			status = http.StatusConflict
		case "DISBURSEMENT_FAILED", "VERIFICATION_FAILED":
			status = http.StatusUnprocessableEntity
		case "MAX_RETRIES_EXCEEDED":
			status = http.StatusTooManyRequests
		}
		writeJSON(w, status, errorResponse{Error: de.Message, Code: de.Code})
		return
	}
	writeJSON(w, status, errorResponse{Error: err.Error()})
}

func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Now().Add(72 * time.Hour), nil
	}
	return time.Parse(time.RFC3339, s)
}
