package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
	"github.com/stitch-eng/stitch/internal/store"
)

func setupTestDB(t *testing.T) *store.Store {
	s, err := store.Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	return s
}

func TestScheduler_Tick(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()

	wf := &store.Workflow{
		ID:         "wf_1",
		Name:       "test",
		Status:     constants.StatusRunning,
		TimeoutSec: 60,
	}
	db.CreateWorkflow(ctx, wf, "tenant1")

	task1 := &store.Task{
		ID:          "task_1",
		WorkflowID:  "wf_1",
		Name:        "t1",
		Status:      constants.StatusPending,
	}
	db.CreateTask(ctx, task1, "tenant1")
	db.UpdateTask(ctx, "task_1", constants.StatusCompleted, `{"res": 1}`, "", 0)

	task2 := &store.Task{
		ID:          "task_2",
		WorkflowID:  "wf_1",
		Name:        "t2",
		Status:      constants.StatusPending,
	}
	db.CreateTask(ctx, task2, "tenant1")
	db.UpdateTask(ctx, "task_2", constants.StatusCompleted, `{"res": 2}`, "", 0)

	err := tick(ctx, db)
	if err != nil {
		t.Fatalf("tick failed: %v", err)
	}

	updatedWf, _ := db.GetWorkflowByID(ctx, "wf_1", "tenant1")
	if updatedWf.Status != constants.StatusCompleted {
		t.Errorf("Expected completed, got %v", updatedWf.Status)
	}

	var output map[string]interface{}
	if err := json.Unmarshal([]byte(updatedWf.Output), &output); err != nil {
		t.Fatalf("failed to decode output: %v", err)
	}
	
	if len(output) != 2 {
		t.Errorf("Expected 2 outputs, got %v", len(output))
	}
}

func TestScheduler_Timeout(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()

	// Workflow that should time out (timeout is 1 sec, createdAt is 2 secs ago)
	wf := &store.Workflow{
		ID:         "wf_2",
		Name:       "timeout_test",
		Status:     constants.StatusRunning,
		TimeoutSec: 1,
	}
	db.CreateWorkflow(ctx, wf, "tenant1")
	
	// manually backdate created_at to trigger timeout
	_, _ = db.DB().Exec("UPDATE workflows SET created_at = ? WHERE id = ?", time.Now().Unix()-5, "wf_2")

	err := tick(ctx, db)
	if err != nil {
		t.Fatalf("tick failed: %v", err)
	}

	updatedWf, _ := db.GetWorkflowByID(ctx, "wf_2", "tenant1")
	if updatedWf.Status != constants.StatusFailed {
		t.Errorf("Expected failed, got %v", updatedWf.Status)
	}
}
