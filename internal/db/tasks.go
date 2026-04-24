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

// GetPendingTasks returns tasks that are pending and eligible to run (scheduled_at <= now).
func GetPendingTasks(database *sql.DB, now int64) ([]*Task, error) {
	rows, err := database.Query(
		`SELECT id, workflow_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE status = 'pending' AND scheduled_at <= ?`,
		now,
	)
	if err != nil {
		return nil, fmt.Errorf("get pending tasks: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// GetTasksByWorkflowID returns all tasks belonging to a workflow.
func GetTasksByWorkflowID(database *sql.DB, workflowID string) ([]*Task, error) {
	rows, err := database.Query(
		`SELECT id, workflow_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE workflow_id = ?`,
		workflowID,
	)
	if err != nil {
		return nil, fmt.Errorf("get tasks by workflow: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

// GetTaskByID returns a single task by ID, or nil if not found.
func GetTaskByID(database *sql.DB, id string) (*Task, error) {
	row := database.QueryRow(
		`SELECT id, workflow_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE id = ?`,
		id,
	)
	var t Task
	var output, taskErr sql.NullString
	err := row.Scan(&t.ID, &t.WorkflowID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
		&t.Input, &output, &taskErr, &t.ScheduledAt, &t.CreatedAt, &t.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}
	t.Output = output.String
	t.Error = taskErr.String
	return &t, nil
}

// MarkTaskRunning atomically moves a task from pending → running and increments attempt.
func MarkTaskRunning(database *sql.DB, id string, attempt int) error {
	_, err := database.Exec(
		`UPDATE tasks SET status = 'running', attempt = ?, updated_at = ? WHERE id = ?`,
		attempt, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("mark task running: %w", err)
	}
	return nil
}

// UpdateTask updates a task's status, output/error, and scheduled_at (for retries).
func UpdateTask(database *sql.DB, id, status, output, taskErr string, scheduledAt int64) error {
	_, err := database.Exec(
		`UPDATE tasks SET status = ?, output = ?, error = ?, scheduled_at = ?, updated_at = ? WHERE id = ?`,
		status, output, taskErr, scheduledAt, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	return nil
}

// GetRunningTask returns the first task with status='running', or nil if none exists.
func GetRunningTask(database *sql.DB) (*Task, error) {
	row := database.QueryRow(
		`SELECT id, workflow_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE status = 'running' LIMIT 1`,
	)
	var t Task
	var output, taskErr sql.NullString
	err := row.Scan(&t.ID, &t.WorkflowID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
		&t.Input, &output, &taskErr, &t.ScheduledAt, &t.CreatedAt, &t.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get running task: %w", err)
	}
	t.Output = output.String
	t.Error = taskErr.String
	return &t, nil
}

func scanTasks(rows *sql.Rows) ([]*Task, error) {
	var tasks []*Task
	for rows.Next() {
		var t Task
		var output, taskErr sql.NullString
		err := rows.Scan(&t.ID, &t.WorkflowID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
			&t.Input, &output, &taskErr, &t.ScheduledAt, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		t.Output = output.String
		t.Error = taskErr.String
		tasks = append(tasks, &t)
	}
	return tasks, rows.Err()
}
