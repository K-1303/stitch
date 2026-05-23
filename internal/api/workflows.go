package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/stitch-eng/stitch/internal/constants"
	"github.com/stitch-eng/stitch/internal/db"
	slog "github.com/stitch-eng/stitch/internal/log"
)

type Handler struct {
	DB       *sql.DB
	AdminKey string // When set, AuthMiddleware enforces API key auth.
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
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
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

	// Wrap workflow + task creation in a transaction so a partial task
	// insertion failure rolls back everything cleanly.
	tx, err := h.DB.Begin()
	if err != nil {
		slog.Error("failed to begin transaction", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	wf := &db.Workflow{
		ID:         newID("wf"),
		Name:       req.Name,
		Status:     constants.StatusPending,
		Input:      string(req.Input),
		TimeoutSec: timeout,
	}
	tenantID := TenantIDFromContext(r.Context())
	if err := db.CreateWorkflowTx(tx, wf, tenantID); err != nil {
		slog.Error("failed to create workflow", "error", err)
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	for _, t := range req.Tasks {
		task := &db.Task{
			ID:          newID("task"),
			WorkflowID:  wf.ID,
			Name:        t.Name,
			Status:      constants.StatusPending,
			MaxAttempts: 3,
			Input:       string(t.Input),
		}
		if err := db.CreateTaskTx(tx, task, tenantID); err != nil {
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
	wf, err := db.GetWorkflowByID(h.DB, id, TenantIDFromContext(r.Context()))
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

func newID(prefix string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("%s_%x", prefix, b)
}

