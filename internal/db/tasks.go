package db

import (
	"database/sql"
	"fmt"
	"time"
)

type Task struct {
	ID          string
	WorkflowID  string
	Name        string
	Status      string // pending | running | completed | failed
	Attempt     int
	MaxAttempts int
	Input       string // JSON
	Output      string // JSON
	Error       string
	ScheduledAt int64
	CreatedAt   int64
	UpdatedAt   int64
}

func CreateTask(database *sql.DB, task *Task) error {
	now := time.Now().Unix()
	task.CreatedAt = now
	task.UpdatedAt = now
	_, err := database.Exec(
		`INSERT INTO tasks (id, workflow_id, name, status, attempt, max_attempts, input, scheduled_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.WorkflowID, task.Name, task.Status,
		task.Attempt, task.MaxAttempts, task.Input,
		task.ScheduledAt, task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create task: %w", err)
	}
	return nil
}
