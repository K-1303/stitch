package store

import (
	"context"
	"testing"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
)

func TestStore_CreateAndGetWorkflow(t *testing.T) {
	s, err := Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	wf := &Workflow{
		ID:         "wf_123",
		Name:       "test",
		Status:     constants.StatusPending,
		TimeoutSec: 60,
	}

	err = s.CreateWorkflow(ctx, wf, "tenant1")
	if err != nil {
		t.Fatalf("CreateWorkflow failed: %v", err)
	}

	got, err := s.GetWorkflowByID(ctx, "wf_123", "tenant1")
	if err != nil {
		t.Fatalf("GetWorkflowByID failed: %v", err)
	}
	if got == nil {
		t.Fatalf("Workflow not found")
	}
	if got.Name != "test" {
		t.Errorf("got name %q, want %q", got.Name, "test")
	}

	// Test isolation
	got, err = s.GetWorkflowByID(ctx, "wf_123", "tenant2")
	if err != nil {
		t.Fatalf("GetWorkflowByID failed: %v", err)
	}
	if got != nil {
		t.Errorf("Expected nil when querying with wrong tenantID, got %+v", got)
	}
}

func TestStore_TasksClaiming(t *testing.T) {
	s, err := Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	task := &Task{
		ID:          "task_1",
		WorkflowID:  "wf_1",
		Name:        "t1",
		Status:      constants.StatusPending,
		MaxAttempts: 3,
		ScheduledAt: time.Now().Unix(),
	}

	err = s.CreateTask(ctx, task, "tenant1")
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}

	now := time.Now().Unix() + 10
	claimed, err := s.ClaimPendingTask(ctx, "tenant1", now)
	if err != nil {
		t.Fatalf("ClaimPendingTask failed: %v", err)
	}
	if claimed == nil {
		t.Fatalf("Expected to claim task, got nil")
	}
	if claimed.Status != constants.StatusRunning {
		t.Errorf("Expected status %v, got %v", constants.StatusRunning, claimed.Status)
	}
	if claimed.Attempt != 1 {
		t.Errorf("Expected attempt 1, got %d", claimed.Attempt)
	}

	// Try claiming again, should get nothing
	claimed2, err := s.ClaimPendingTask(ctx, "tenant1", now)
	if err != nil {
		t.Fatalf("ClaimPendingTask failed: %v", err)
	}
	if claimed2 != nil {
		t.Errorf("Expected no tasks, got %+v", claimed2)
	}
}
