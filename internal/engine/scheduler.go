package engine

import (
	"database/sql"
	"log"
	"time"

	"github.com/stitch-eng/stitch/internal/db"
)

// RunScheduler polls the DB every second, advancing task and workflow state.
// Intended to run as a goroutine alongside the API server.
func RunScheduler(database *sql.DB) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if err := tick(database); err != nil {
			log.Printf("scheduler: %v", err)
		}
	}
}

func tick(database *sql.DB) error {
	// Sweep running workflows to detect completion or permanent failure.
	// Task claiming is handled atomically by the poll endpoint (ClaimPendingTask).
	running, err := db.GetWorkflowsByStatus(database, "running")
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, wf := range running {
		wfTasks, err := db.GetTasksByWorkflowID(database, wf.ID)
		if err != nil {
			return err
		}
		if allCompleted(wfTasks) {
			if err := db.UpdateWorkflowStatus(database, wf.ID, "completed"); err != nil {
				return err
			}
			log.Printf("scheduler: workflow %s completed", wf.ID)
		} else if anyPermanentlyFailed(wfTasks) {
			if err := db.UpdateWorkflowStatus(database, wf.ID, "failed"); err != nil {
				return err
			}
			log.Printf("scheduler: workflow %s failed", wf.ID)
		} else if wf.TimeoutSec > 0 && now-wf.UpdatedAt >= int64(wf.TimeoutSec) {
			if err := db.UpdateWorkflowStatus(database, wf.ID, "failed"); err != nil {
				return err
			}
			log.Printf("scheduler: workflow %s timed out (running > %ds)", wf.ID, wf.TimeoutSec)
		}
	}

	return nil
}

func allCompleted(tasks []*db.Task) bool {
	if len(tasks) == 0 {
		return false
	}
	for _, t := range tasks {
		if t.Status != "completed" {
			return false
		}
	}
	return true
}

// A task is permanently failed when it has exhausted all attempts and is still failed.
func anyPermanentlyFailed(tasks []*db.Task) bool {
	for _, t := range tasks {
		if t.Status == "failed" && t.Attempt >= t.MaxAttempts {
			return true
		}
	}
	return false
}
