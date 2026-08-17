package transport

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"euroautofund/internal/audit"
	"euroautofund/internal/auth"
	"euroautofund/internal/service"
	"euroautofund/internal/store"
)

func setupTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	st := store.New("")
	authSvc := auth.New(st)
	authSvc.SeedUsers()
	svc := service.New(st)
	auditSvc := audit.New(st)
	h := New(svc, authSvc, auditSvc)
	return httptest.NewServer(h.Routes()), svc
}

func login(t *testing.T, server *httptest.Server, userID string) string {
	t.Helper()
	body := `{"user_id":"` + userID + `"}`
	resp, err := http.Post(server.URL+"/api/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	var result struct {
		Token string `json:"token"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Token == "" {
		t.Fatal("empty token")
	}
	return result.Token
}

func doRequest(t *testing.T, server, method, path, token string, body interface{}) *http.Response {
	t.Helper()
	var reqBody *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		reqBody = bytes.NewBuffer(b)
	} else {
		reqBody = bytes.NewBuffer(nil)
	}
	req, _ := http.NewRequest(method, server+path, reqBody)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, path, err)
	}
	return resp
}

func TestAPIBatchCreation(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()
	token := login(t, server, "fm-1")

	resp := doRequest(t, server.URL, "POST", "/api/batches", token, map[string]interface{}{
		"name":                 "API Test Batch",
		"total_quota":          500000000,
		"deadline":             "2027-12-31T23:59:59Z",
		"regional_balance_cap": 0.4,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("expected 201, got %d", resp.StatusCode)
	}
	var batch map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&batch)
	resp.Body.Close()
	if batch["name"] != "API Test Batch" {
		t.Errorf("expected name, got %v", batch["name"])
	}
}

func TestAPIProjectSubmission(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()
	fmToken := login(t, server, "fm-1")
	entToken := login(t, server, "ent-oem-1")

	resp := doRequest(t, server.URL, "POST", "/api/batches", fmToken, map[string]interface{}{
		"name":        "proj test",
		"total_quota": 1000000000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for batch, got %d", resp.StatusCode)
	}
	var batch map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&batch)
	resp.Body.Close()
	batchID := batch["id"].(string)

	resp = doRequest(t, server.URL, "POST", "/api/projects", entToken, map[string]interface{}{
		"batch_id":              batchID,
		"enterprise_type":       "oem",
		"region":                "Germany",
		"name":                  "EV Transform",
		"description":           "desc",
		"requested_amount":      50000000,
		"employment_commitment": 500,
		"capacity_commitment":   100000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("expected 201 for project, got %d", resp.StatusCode)
	}
	var proj map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&proj)
	resp.Body.Close()
	if proj["enterprise_id"] != "ent-oem-1" {
		t.Errorf("expected ent-oem-1, got %v", proj["enterprise_id"])
	}
}

func TestAPIRBAC(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	entToken := login(t, server, "ent-oem-1")

	resp := doRequest(t, server.URL, "POST", "/api/batches", entToken, map[string]interface{}{
		"name":        "rbac test",
		"total_quota": 1000000,
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 for enterprise creating batch, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doRequest(t, server.URL, "GET", "/api/batches", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401 without token, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPIFullRankingFlow(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()
	fmToken := login(t, server, "fm-1")
	ent1Token := login(t, server, "ent-oem-1")
	ent2Token := login(t, server, "ent-parts-1")
	expToken := login(t, server, "exp-1")

	resp := doRequest(t, server.URL, "POST", "/api/batches", fmToken, map[string]interface{}{
		"name":                 "ranking flow",
		"total_quota":          50000000,
		"regional_balance_cap": 1.0,
	})
	var batch map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&batch)
	resp.Body.Close()
	batchID := batch["id"].(string)

	for _, tk := range []string{ent1Token, ent2Token} {
		resp := doRequest(t, server.URL, "POST", "/api/projects", tk, map[string]interface{}{
			"batch_id":              batchID,
			"enterprise_type":       "oem",
			"region":                "Germany",
			"name":                  "proj-" + tk,
			"requested_amount":      30000000,
			"employment_commitment": 100,
			"capacity_commitment":   10000,
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 for project, got %d", resp.StatusCode)
		}
		resp.Body.Close()
	}

	resp = doRequest(t, server.URL, "GET", "/api/projects", fmToken, nil)
	var projects []map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&projects)
	resp.Body.Close()
	for _, p := range projects {
		doRequest(t, server.URL, "POST", "/api/projects/"+p["id"].(string)+"/reviews", expToken, map[string]interface{}{
			"score":          85.0,
			"recommendation": "approve",
			"comment":        "good",
		}).Body.Close()
	}

	doRequest(t, server.URL, "POST", "/api/batches/"+batchID+"/close", fmToken, nil).Body.Close()

	resp = doRequest(t, server.URL, "POST", "/api/batches/"+batchID+"/rank", fmToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for rank, got %d", resp.StatusCode)
	}
	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()

	funded := result["funded"].([]interface{})
	waitlisted := result["waitlisted"].([]interface{})
	if len(funded) != 1 {
		t.Errorf("expected 1 funded, got %d", len(funded))
	}
	if len(waitlisted) != 1 {
		t.Errorf("expected 1 waitlisted, got %d", len(waitlisted))
	}
}

func TestAPIAuditQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()
	fmToken := login(t, server, "fm-1")

	doRequest(t, server.URL, "POST", "/api/batches", fmToken, map[string]interface{}{
		"name":        "audit test",
		"total_quota": 1000000,
	}).Body.Close()

	resp := doRequest(t, server.URL, "GET", "/api/audit?action=batch.create", fmToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var logs []map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&logs)
	resp.Body.Close()
	if len(logs) == 0 {
		t.Error("expected at least 1 audit log")
	}

	resp = doRequest(t, server.URL, "GET", "/api/audit/summary", fmToken, nil)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for summary, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}
