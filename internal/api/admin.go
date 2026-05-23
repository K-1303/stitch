package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/stitch-eng/stitch/internal/crypto"
	slog "github.com/stitch-eng/stitch/internal/log"
	"github.com/stitch-eng/stitch/internal/store"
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

	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		slog.Error("failed to generate random bytes", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	rawKey := fmt.Sprintf("sk_%x", rawBytes)

	apiKey := &store.APIKey{
		ID:       newID("key"),
		KeyHash:  crypto.SHA256Hex(rawKey),
		TenantID: req.TenantID,
		Name:     req.Name,
	}

	if err := h.Store.CreateAPIKey(r.Context(), apiKey); err != nil {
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
