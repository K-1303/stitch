package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/stitch-eng/stitch/internal/db"
)

type Handler struct {
	DB *sql.DB
}

type createWorkflowRequest struct {
	Name       string          `json:"name"`
	Input      json.RawMessage `json:"input"`
	TimeoutSec int             `json:"timeout_sec"`
	Tasks      []struct {
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"tasks"`
}

func (h *Handler) CreateWorkflow(w http.ResponseWriter, r *http.Request) {
	var req createWorkflowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}

	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 300 // default: 5 minutes
	}

	wf := &db.Workflow{
		ID:         newID("wf"),
		Name:       req.Name,
		Status:     "pending",
		Input:      string(req.Input),
		TimeoutSec: timeout,
	}
	if err := db.CreateWorkflow(h.DB, wf); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	for _, t := range req.Tasks {
		task := &db.Task{
			ID:          newID("task"),
			WorkflowID:  wf.ID,
			Name:        t.Name,
			Status:      "pending",
			MaxAttempts: 3,
			Input:       string(t.Input),
		}
		if err := db.CreateTask(h.DB, task); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(wf)
}

func (h *Handler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wf, err := db.GetWorkflowByID(h.DB, id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if wf == nil {
		http.Error(w, "not found", http.StatusNotFound)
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
