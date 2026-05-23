package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stitch-eng/stitch/internal/constants"
	"github.com/stitch-eng/stitch/internal/crypto"
	"github.com/stitch-eng/stitch/internal/store"
)

func setupTestDB(t *testing.T) *store.Store {
	s, err := store.Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	return s
}

func TestAPI_CreateWorkflow(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	h := &Handler{Store: db}
	
	reqBody := `{"name": "test_wf", "tasks": [{"name": "t1", "input": {"a": 1}}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/workflows", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	
	ctx := context.WithValue(req.Context(), tenantIDKey, "tenant1")
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	h.CreateWorkflow(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var wf store.Workflow
	if err := json.Unmarshal(w.Body.Bytes(), &wf); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if wf.Name != "test_wf" {
		t.Errorf("expected name test_wf, got %s", wf.Name)
	}
	if wf.Status != constants.StatusPending {
		t.Errorf("expected pending status, got %s", wf.Status)
	}
}

func TestAPI_AuthMiddleware(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	h := &Handler{Store: db, AdminKey: "admin123"}
	
	// Create API Key
	hash := crypto.SHA256Hex("admin123")
	db.CreateAPIKey(context.Background(), &store.APIKey{
		ID: "key_1",
		KeyHash: hash,
		TenantID: "tenant1",
	})

	var gotTenantID string
	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenantID = TenantIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	middleware := h.AuthMiddleware(testHandler)

	// No Auth Header
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	middleware.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 without auth, got %d", w.Code)
	}

	// Valid Auth Header
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer admin123")
	w = httptest.NewRecorder()
	middleware.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 with auth, got %d", w.Code)
	}
	if gotTenantID != "tenant1" {
		t.Errorf("expected tenant1, got %s", gotTenantID)
	}
}
