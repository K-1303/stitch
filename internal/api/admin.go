package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/stitch-eng/stitch/internal/db"
	slog "github.com/stitch-eng/stitch/internal/log"
)

type createAPIKeyRequest struct {
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
}

type createAPIKeyResponse struct {
	Key      string `json:"key"`
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
}

// CreateAPIKey handles POST /v1/admin/api-keys.
// It generates a new API key, stores only its SHA-256 hash, and returns
// the raw key exactly once.
func (h *Handler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req createAPIKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TenantID == "" {
		jsonError(w, "tenant_id is required", http.StatusBadRequest)
		return
	}

	// Generate raw key: sk_ + 32 random hex bytes.
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		slog.Error("failed to generate random bytes", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	rawKey := fmt.Sprintf("sk_%x", rawBytes)

	apiKey := &db.APIKey{
		ID:       newID("key"),
		KeyHash:  sha256Hex(rawKey),
		TenantID: req.TenantID,
		Name:     req.Name,
	}

	if err := db.CreateAPIKey(h.DB, apiKey); err != nil {
		slog.Error("failed to create api key", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	slog.Info("api key created", "id", apiKey.ID, "tenant_id", apiKey.TenantID, "name", apiKey.Name)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(createAPIKeyResponse{
		Key:      rawKey,
		ID:       apiKey.ID,
		TenantID: apiKey.TenantID,
		Name:     apiKey.Name,
	})
}
