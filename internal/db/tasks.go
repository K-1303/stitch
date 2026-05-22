package db

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
)

type Task struct {
	ID          string           `json:"id"`
	WorkflowID  string           `json:"workflow_id"`
	TenantID    string           `json:"tenant_id"`
	Name        string           `json:"name"`
	Status      constants.Status `json:"status"`
	Attempt     int              `json:"attempt"`
	MaxAttempts int              `json:"max_attempts"`
	Input       string           `json:"input"`
	Output      string           `json:"output"`
	Error       string           `json:"error"`
	ScheduledAt int64            `json:"scheduled_at"`
	CreatedAt   int64            `json:"created_at"`
	UpdatedAt   int64            `json:"updated_at"`
}

func CreateTask(database *sql.DB, task *Task, tenantID string) error {
	task.TenantID = tenantID
	now := time.Now().Unix()
	task.CreatedAt = now
	task.UpdatedAt = now
	_, err := database.Exec(
		`INSERT INTO tasks (id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, scheduled_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.WorkflowID, task.TenantID, task.Name, task.Status,
		task.Attempt, task.MaxAttempts, task.Input,
		task.ScheduledAt, task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create task: %w", err)
	}
	return nil
}

// CreateTaskTx inserts a task within an existing transaction.
func CreateTaskTx(tx *sql.Tx, task *Task, tenantID string) error {
	task.TenantID = tenantID
	now := time.Now().Unix()
	task.CreatedAt = now
	task.UpdatedAt = now
	_, err := tx.Exec(
		`INSERT INTO tasks (id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, scheduled_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.WorkflowID, task.TenantID, task.Name, task.Status,
		task.Attempt, task.MaxAttempts, task.Input,
		task.ScheduledAt, task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create task: %w", err)
	}
	return nil
}

// ClaimPendingTask atomically claims the next eligible pending task by setting its
// status to 'running' and incrementing its attempt counter. With MaxOpenConns(1),
// all DB access is serialised through a single connection, so SELECT + UPDATE
// cannot be interleaved by another goroutine. Returns nil if no eligible task exists.
func ClaimPendingTask(database *sql.DB, tenantID string, now int64) (*Task, error) {
	row := database.QueryRow(
		`SELECT id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE status = 'pending' AND tenant_id = ? AND scheduled_at <= ?
		 ORDER BY scheduled_at ASC LIMIT 1`,
		tenantID, now,
	)
	var t Task
	var output, taskErr sql.NullString
	err := row.Scan(&t.ID, &t.WorkflowID, &t.TenantID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
		&t.Input, &output, &taskErr, &t.ScheduledAt, &t.CreatedAt, &t.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select pending task: %w", err)
	}

	// Claim it: pending → running, increment attempt.
	t.Attempt++
	t.Status = constants.StatusRunning
	_, err = database.Exec(
		`UPDATE tasks SET status = 'running', attempt = ?, updated_at = ? WHERE id = ? AND status = 'pending'`,
		t.Attempt, now, t.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("claim task: %w", err)
	}

	t.Output = output.String
	t.Error = taskErr.String
	return &t, nil
}

// GetTasksByWorkflowID returns all tasks belonging to a workflow.
func GetTasksByWorkflowID(database *sql.DB, workflowID string) ([]*Task, error) {
	rows, err := database.Query(
		`SELECT id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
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
func GetTaskByID(database *sql.DB, id, tenantID string) (*Task, error) {
	row := database.QueryRow(
		`SELECT id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, output, error, scheduled_at, created_at, updated_at
		 FROM tasks WHERE id = ? AND tenant_id = ?`,
		id, tenantID,
	)
	var t Task
	var output, taskErr sql.NullString
	err := row.Scan(&t.ID, &t.WorkflowID, &t.TenantID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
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

// UpdateTask updates a task's status, output/error, and scheduled_at (for retries).
func UpdateTask(database *sql.DB, id string, status constants.Status, output, taskErr string, scheduledAt int64) error {
	_, err := database.Exec(
		`UPDATE tasks SET status = ?, output = ?, error = ?, scheduled_at = ?, updated_at = ? WHERE id = ?`,
		status, output, taskErr, scheduledAt, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	return nil
}

func scanTasks(rows *sql.Rows) ([]*Task, error) {
	var tasks []*Task
	for rows.Next() {
		var t Task
		var output, taskErr sql.NullString
		err := rows.Scan(&t.ID, &t.WorkflowID, &t.TenantID, &t.Name, &t.Status, &t.Attempt, &t.MaxAttempts,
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
