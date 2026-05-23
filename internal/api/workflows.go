package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/stitch-eng/stitch/internal/constants"
	slog "github.com/stitch-eng/stitch/internal/log"
	"github.com/stitch-eng/stitch/internal/store"
)

type Handler struct {
	Store    *store.Store
	AdminKey string
}

// jsonError writes a JSON-formatted error response.
func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

type createWorkflowRequest struct {
	Name       string          `json:"name"`
	Input      json.RawMessage `json:"input"`
	TimeoutSec int64           `json:"timeout_sec"`
	Tasks      []struct {
		Name        string          `json:"name"`
		Input       json.RawMessage `json:"input"`
		MaxAttempts *int            `json:"max_attempts"`
		DependsOn   []string        `json:"depends_on"`
	} `json:"tasks"`
}

func (h *Handler) CreateWorkflow(w http.ResponseWriter, r *http.Request) {
	var req createWorkflowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Name == "" {
		jsonError(w, "name is required", http.StatusBadRequest)
		return
	}

	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 300
	}

	tx, err := h.Store.Begin(r.Context())
	if err != nil {
		slog.Error("failed to begin transaction", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	wf := &store.Workflow{
		ID:         newID("wf"),
		Name:       req.Name,
		Status:     constants.StatusPending,
		Input:      string(req.Input),
		TimeoutSec: timeout,
	}
	tenantID := TenantIDFromContext(r.Context())
	if err := h.Store.CreateWorkflowTx(r.Context(), tx, wf, tenantID); err != nil {
		slog.Error("failed to create workflow", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	for _, t := range req.Tasks {
		maxAttempts := 3
		if t.MaxAttempts != nil {
			maxAttempts = *t.MaxAttempts
		}
		task := &store.Task{
			ID:          newID("task"),
			WorkflowID:  wf.ID,
			Name:        t.Name,
			Status:      constants.StatusPending,
			MaxAttempts: maxAttempts,
			Input:       string(t.Input),
			DependsOn:   strings.Join(t.DependsOn, ","),
		}
		if err := h.Store.CreateTaskTx(r.Context(), tx, task, tenantID); err != nil {
			slog.Error("failed to create task", "workflow_id", wf.ID, "error", err)
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Error("failed to commit workflow", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	slog.Info("workflow created", "workflow_id", wf.ID, "name", wf.Name, "tasks", len(req.Tasks))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(wf)
}

func (h *Handler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wf, err := h.Store.GetWorkflowByID(r.Context(), id, TenantIDFromContext(r.Context()))
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	if wf == nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(wf)
}

func (h *Handler) ListWorkflows(w http.ResponseWriter, r *http.Request) {
	tenantID := TenantIDFromContext(r.Context())
	status := constants.Status(r.URL.Query().Get("status"))

	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}
	offset := 0
	if o := r.URL.Query().Get("offset"); o != "" {
		fmt.Sscanf(o, "%d", &offset)
	}

	wfs, err := h.Store.ListWorkflows(r.Context(), tenantID, status, limit, offset)
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if wfs == nil {
		wfs = []*store.Workflow{}
	}
	json.NewEncoder(w).Encode(wfs)
}

func (h *Handler) CancelWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tenantID := TenantIDFromContext(r.Context())

	err := h.Store.CancelWorkflow(r.Context(), id, tenantID)
	if err != nil {
		if err.Error() == "workflow not found or not cancellable" {
			jsonError(w, err.Error(), http.StatusConflict)
			return
		}
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func newID(prefix string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("%s_%x", prefix, b)
}
