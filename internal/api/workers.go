package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
	slog "github.com/stitch-eng/stitch/internal/log"
)

var backoffDelays = []int64{5, 30}

type pollRequest struct {
	TimeoutSec int64 `json:"timeout_sec"`
}

type pollResponse struct {
	TaskID  string `json:"task_id"`
	Name    string `json:"name"`
	Input   string `json:"input"`
	Attempt int    `json:"attempt"`
}

func (h *Handler) PollTask(w http.ResponseWriter, r *http.Request) {
	var req pollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = 30
	}

	deadline := time.Now().Add(time.Duration(req.TimeoutSec) * time.Second)
	for {
		if r.Context().Err() != nil {
			jsonError(w, "server shutting down", http.StatusServiceUnavailable)
			return
		}

		tenantID := TenantIDFromContext(r.Context())
		now := time.Now().Unix()
		task, err := h.Store.ClaimPendingTask(r.Context(), tenantID, now)
		if err != nil {
			slog.Error("poll: claim error", "error", err)
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		if task != nil {
			wf, err := h.Store.GetWorkflowByID(r.Context(), task.WorkflowID, tenantID)
			if err == nil && wf != nil && wf.Status == constants.StatusPending {
				_ = h.Store.UpdateWorkflowStatus(r.Context(), wf.ID, constants.StatusRunning)
			}

			slog.Info("task claimed",
				"task_id", task.ID, "task_name", task.Name,
				"workflow_id", task.WorkflowID, "attempt", task.Attempt,
			)

			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(pollResponse{
				TaskID:  task.ID,
				Name:    task.Name,
				Input:   task.Input,
				Attempt: task.Attempt,
			})
			return
		}
		if time.Now().After(deadline) {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		select {
		case <-r.Context().Done():
			jsonError(w, "server shutting down", http.StatusServiceUnavailable)
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

type completeRequest struct {
	Output json.RawMessage `json:"output"`
}

func (h *Handler) CompleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	task, err := h.Store.GetTaskByID(r.Context(), id, TenantIDFromContext(r.Context()))
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	if task == nil {
		jsonError(w, "task not found", http.StatusNotFound)
		return
	}
	if task.Status != constants.StatusRunning {
		jsonError(w, "task is not running", http.StatusConflict)
		return
	}

	var req completeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if err := h.Store.UpdateTask(r.Context(), id, constants.StatusCompleted, string(req.Output), "", task.ScheduledAt); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	if err := h.Store.DecrementPendingDeps(r.Context(), task.WorkflowID, task.Name); err != nil {
		slog.Error("failed to decrement pending deps", "error", err, "task_id", task.ID)
	}

	slog.Info("task completed", "task_id", task.ID, "task_name", task.Name, "workflow_id", task.WorkflowID)

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}"))
}

type failRequest struct {
	Error string `json:"error"`
}

func (h *Handler) FailTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	task, err := h.Store.GetTaskByID(r.Context(), id, TenantIDFromContext(r.Context()))
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}
	if task == nil {
		jsonError(w, "task not found", http.StatusNotFound)
		return
	}
	if task.Status != constants.StatusRunning {
		jsonError(w, "task is not running", http.StatusConflict)
		return
	}

	var req failRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	attemptIdx := task.Attempt - 1
	if task.Attempt < task.MaxAttempts && attemptIdx < len(backoffDelays) {
		delay := backoffDelays[attemptIdx]
		scheduledAt := time.Now().Unix() + delay
		if err := h.Store.UpdateTask(r.Context(), id, constants.StatusPending, "", req.Error, scheduledAt); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		slog.Warn("task failed, retrying",
			"task_id", task.ID, "task_name", task.Name, "workflow_id", task.WorkflowID,
			"attempt", task.Attempt, "max_attempts", task.MaxAttempts, "retry_in", delay,
			"error", req.Error,
		)
	} else {
		if err := h.Store.UpdateTask(r.Context(), id, constants.StatusFailed, "", req.Error, task.ScheduledAt); err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		slog.Error("task permanently failed",
			"task_id", task.ID, "task_name", task.Name, "workflow_id", task.WorkflowID,
			"attempt", task.Attempt, "max_attempts", task.MaxAttempts,
			"error", req.Error,
		)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}"))
}
