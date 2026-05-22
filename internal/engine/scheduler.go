package engine

import (
	"context"
	"database/sql"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
	"github.com/stitch-eng/stitch/internal/db"
	slog "github.com/stitch-eng/stitch/internal/log"
)

// RunScheduler polls the DB every second, advancing workflow state.
// Stops when ctx is cancelled.
func RunScheduler(ctx context.Context, database *sql.DB) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	slog.Info("scheduler started")
	for {
		select {
		case <-ctx.Done():
			slog.Info("scheduler stopped")
			return
		case <-ticker.C:
			if err := tick(database); err != nil {
				slog.Error("scheduler tick failed", "error", err)
			}
		}
	}
}

func tick(database *sql.DB) error {
	running, err := db.GetWorkflowsByStatus(database, constants.StatusRunning)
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
			if err := db.UpdateWorkflowStatus(database, wf.ID, constants.StatusCompleted); err != nil {
				return err
			}
			slog.Info("workflow completed", "workflow_id", wf.ID, "name", wf.Name)
		} else if anyPermanentlyFailed(wfTasks) {
			if err := db.UpdateWorkflowStatus(database, wf.ID, constants.StatusFailed); err != nil {
				return err
			}
			slog.Warn("workflow failed", "workflow_id", wf.ID, "name", wf.Name)
		} else if wf.TimeoutSec > 0 && now-wf.CreatedAt >= wf.TimeoutSec {
			if err := db.UpdateWorkflowStatus(database, wf.ID, constants.StatusFailed); err != nil {
				return err
			}
			slog.Warn("workflow timed out", "workflow_id", wf.ID, "timeout_sec", wf.TimeoutSec)
		}
	}
	return nil
}

func allCompleted(tasks []*db.Task) bool {
	if len(tasks) == 0 {
		return false
	}
	for _, t := range tasks {
		if t.Status != constants.StatusCompleted {
			return false
		}
	}
	return true
}

func anyPermanentlyFailed(tasks []*db.Task) bool {
	for _, t := range tasks {
		if t.Status == constants.StatusFailed && t.Attempt >= t.MaxAttempts {
			return true
		}
	}
	return false
}
