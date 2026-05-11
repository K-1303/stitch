package api

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/stitch-eng/stitch/internal/db"
)

// backoffDelays maps attempt number (1-indexed, the attempt that just failed)
// to the number of seconds to wait before the next retry.
// Attempt >= len(backoffDelays)+1 means no retries remain.
var backoffDelays = []int64{5, 30} // attempt 1 → +5s, attempt 2 → +30s

type pollRequest struct {
	Queue      string `json:"queue"`
	TimeoutSec int    `json:"timeout_sec"`
}

type pollResponse struct {
	TaskID  string `json:"task_id"`
	Name    string `json:"name"`
	Input   string `json:"input"`
	Attempt int    `json:"attempt"`
}

// PollTask atomically claims the next eligible pending task for the calling worker.
// Uses UPDATE...RETURNING under the hood, so concurrent workers never get the same task.
// Returns 200 + task payload if claimed, 204 if no task is available within the timeout.
func (h *Handler) PollTask(w http.ResponseWriter, r *http.Request) {
	var req pollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TimeoutSec <= 0 {
		req.TimeoutSec = 30
	}

	deadline := time.Now().Add(time.Duration(req.TimeoutSec) * time.Second)
	for {
		now := time.Now().Unix()
		task, err := db.ClaimPendingTask(h.DB, now)
		if err != nil {
			log.Printf("poll: claim error: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if task != nil {
			// Promote parent workflow pending → running on first task claim.
			wf, err := db.GetWorkflowByID(h.DB, task.WorkflowID)
			if err == nil && wf != nil && wf.Status == "pending" {
				_ = db.UpdateWorkflowStatus(h.DB, wf.ID, "running")
			}

			log.Printf("task %s (%s) claimed (attempt %d)", task.ID, task.Name, task.Attempt)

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
		time.Sleep(100 * time.Millisecond)
	}
}

type completeRequest struct {
	Output json.RawMessage `json:"output"`
}

// CompleteTask marks a running task as completed and stores its output.
// The scheduler sweep will detect all tasks done and mark the workflow completed.
func (h *Handler) CompleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	task, err := db.GetTaskByID(h.DB, id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if task == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if task.Status != "running" {
		http.Error(w, "task is not running", http.StatusConflict)
		return
	}

	var req completeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if err := db.UpdateTask(h.DB, id, "completed", string(req.Output), "", task.ScheduledAt); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	log.Printf("task %s (%s) completed", task.ID, task.Name)

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}"))
}

type failRequest struct {
	Error string `json:"error"`
}

// FailTask handles a worker reporting task failure.
// If attempts remain, requeues the task as pending with exponential backoff.
// If all attempts are exhausted, marks the task permanently failed.
// The scheduler sweep detects permanent failure and marks the workflow failed.
func (h *Handler) FailTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	task, err := db.GetTaskByID(h.DB, id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if task == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if task.Status != "running" {
		http.Error(w, "task is not running", http.StatusConflict)
		return
	}

	var req failRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	// attempt is 1-indexed: attempt=1 means this was the first try.
	// backoffDelays is 0-indexed by (attempt-1).
	attemptIdx := task.Attempt - 1
	if task.Attempt < task.MaxAttempts && attemptIdx < len(backoffDelays) {
		// Retries remain — requeue as pending with backoff.
		delay := backoffDelays[attemptIdx]
		scheduledAt := time.Now().Unix() + delay
		if err := db.UpdateTask(h.DB, id, "pending", "", req.Error, scheduledAt); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		log.Printf("task %s (%s) failed (attempt %d/%d), retrying in %ds: %s", task.ID, task.Name, task.Attempt, task.MaxAttempts, delay, req.Error)
	} else {
		// No retries left — mark permanently failed.
		if err := db.UpdateTask(h.DB, id, "failed", "", req.Error, task.ScheduledAt); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		log.Printf("task %s (%s) permanently failed (attempt %d/%d): %s", task.ID, task.Name, task.Attempt, task.MaxAttempts, req.Error)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}"))
}
