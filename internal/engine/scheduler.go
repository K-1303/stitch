package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
	slog "github.com/stitch-eng/stitch/internal/log"
	"github.com/stitch-eng/stitch/internal/store"
)

func RunScheduler(ctx context.Context, s *store.Store) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	slog.Info("scheduler started")
	for {
		select {
		case <-ctx.Done():
			slog.Info("scheduler stopped")
			return
		case <-ticker.C:
			if err := tick(ctx, s); err != nil {
				slog.Error("scheduler tick failed", "error", err)
			}
		}
	}
}

func tick(ctx context.Context, s *store.Store) error {
	running, err := s.GetWorkflowsByStatus(ctx, constants.StatusRunning)
	if err != nil {
		return err
	}
	if len(running) == 0 {
		return nil
	}

	allTasks, err := s.GetTasksForRunningWorkflows(ctx)
	if err != nil {
		return err
	}

	tasksByWf := make(map[string][]*store.Task)
	for _, t := range allTasks {
		tasksByWf[t.WorkflowID] = append(tasksByWf[t.WorkflowID], t)
	}

	now := time.Now().Unix()
	for _, wf := range running {
		wfTasks := tasksByWf[wf.ID]
		if allCompleted(wfTasks) {
			outputs := make(map[string]any)
			for _, t := range wfTasks {
				if t.Output != "" {
					outputs[t.Name] = json.RawMessage(t.Output)
				}
			}
			outputBytes, _ := json.Marshal(outputs)

			if err := s.UpdateWorkflowStatusAndOutput(ctx, wf.ID, constants.StatusCompleted, string(outputBytes)); err != nil {
				return err
			}
			slog.Info("workflow completed", "workflow_id", wf.ID, "name", wf.Name)
		} else if anyPermanentlyFailed(wfTasks) {
			if err := s.UpdateWorkflowStatus(ctx, wf.ID, constants.StatusFailed); err != nil {
				return err
			}
			slog.Warn("workflow failed", "workflow_id", wf.ID, "name", wf.Name)
		} else if wf.TimeoutSec > 0 && now-wf.CreatedAt >= wf.TimeoutSec {
			if err := s.UpdateWorkflowStatus(ctx, wf.ID, constants.StatusFailed); err != nil {
				return err
			}
			slog.Warn("workflow timed out", "workflow_id", wf.ID, "timeout_sec", wf.TimeoutSec)
		}
	}
	return nil
}

func allCompleted(tasks []*store.Task) bool {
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

func anyPermanentlyFailed(tasks []*store.Task) bool {
	for _, t := range tasks {
		if t.Status == constants.StatusFailed && t.Attempt >= t.MaxAttempts {
			return true
		}
	}
	return false
}
