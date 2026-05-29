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

type apiKeyListItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TenantID  string `json:"tenant_id"`
	CreatedAt int64  `json:"created_at"`
}

func (h *Handler) ListAPIKeys(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		jsonError(w, "tenant_id query parameter is required", http.StatusBadRequest)
		return
	}

	keys, err := h.Store.ListAPIKeysByTenant(r.Context(), tenantID)
	if err != nil {
		slog.Error("failed to list api keys", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	items := make([]apiKeyListItem, len(keys))
	for i, k := range keys {
		items[i] = apiKeyListItem{
			ID:        k.ID,
			Name:      k.Name,
			TenantID:  k.TenantID,
			CreatedAt: k.CreatedAt,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"keys": items})
}

type deleteAPIKeyRequest struct {
	TenantID string `json:"tenant_id"`
}

func (h *Handler) DeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	keyID := r.PathValue("id")

	var req deleteAPIKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TenantID == "" {
		jsonError(w, "tenant_id is required", http.StatusBadRequest)
		return
	}

	if err := h.Store.DeleteAPIKeyByID(r.Context(), keyID, req.TenantID); err != nil {
		if err.Error() == "api key not found" {
			jsonError(w, "api key not found", http.StatusNotFound)
			return
		}
		slog.Error("failed to delete api key", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	slog.Info("api key deleted", "id", keyID, "tenant_id", req.TenantID)
	w.WriteHeader(http.StatusNoContent)
}

