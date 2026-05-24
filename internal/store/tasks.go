package store

import (
	"context"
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
	DependsOn   string           `json:"depends_on"`
	PendingDeps int              `json:"pending_deps"`
	ScheduledAt int64            `json:"scheduled_at"`
	CreatedAt   int64            `json:"created_at"`
	UpdatedAt   int64            `json:"updated_at"`
}

const taskColumns = `id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, output, error, depends_on, pending_deps, scheduled_at, created_at, updated_at`

func scanTask(scanner interface{ Scan(dest ...any) error }) (*Task, error) {
	t := &Task{}
	var input, output, taskErr, dependsOn sql.NullString
	var scheduledAt sql.NullInt64
	if err := scanner.Scan(
		&t.ID, &t.WorkflowID, &t.TenantID, &t.Name, &t.Status,
		&t.Attempt, &t.MaxAttempts,
		&input, &output, &taskErr, &dependsOn, &t.PendingDeps,
		&scheduledAt, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, err
	}
	t.Input = input.String
	t.Output = output.String
	t.Error = taskErr.String
	t.DependsOn = dependsOn.String
	t.ScheduledAt = scheduledAt.Int64
	return t, nil
}

func scanTasks(rows *sql.Rows) ([]*Task, error) {
	var tasks []*Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func (s *Store) createTask(ctx context.Context, q Querier, task *Task, tenantID string) error {
	task.TenantID = tenantID
	now := time.Now().Unix()
	task.CreatedAt = now
	task.UpdatedAt = now
	_, err := q.ExecContext(ctx,
		s.rebind(`INSERT INTO tasks (id, workflow_id, tenant_id, name, status, attempt, max_attempts, input, depends_on, pending_deps, scheduled_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		task.ID, task.WorkflowID, task.TenantID, task.Name, task.Status,
		task.Attempt, task.MaxAttempts, task.Input, task.DependsOn, task.PendingDeps,
		task.ScheduledAt, task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create task: %w", err)
	}
	return nil
}

func (s *Store) CreateTask(ctx context.Context, task *Task, tenantID string) error {
	return s.createTask(ctx, s.db, task, tenantID)
}

func (s *Store) CreateTaskTx(ctx context.Context, tx *sql.Tx, task *Task, tenantID string) error {
	return s.createTask(ctx, tx, task, tenantID)
}

func (s *Store) ClaimPendingTask(ctx context.Context, tenantID string, now int64) (*Task, error) {
	if s.driver == DriverPostgres {
		return s.claimPendingTaskPG(ctx, tenantID, now)
	}
	return s.claimPendingTaskSQLite(ctx, tenantID, now)
}

func (s *Store) claimPendingTaskSQLite(ctx context.Context, tenantID string, now int64) (*Task, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM tasks t 
		 WHERE t.status = 'pending' AND t.tenant_id = ? AND t.scheduled_at <= ?
		 AND t.pending_deps = 0
		 ORDER BY t.scheduled_at ASC LIMIT 1`,
		tenantID, now,
	)
	t, err := scanTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select pending task: %w", err)
	}

	t.Attempt++
	t.Status = constants.StatusRunning
	_, err = s.db.ExecContext(ctx,
		`UPDATE tasks SET status = 'running', attempt = ?, updated_at = ? WHERE id = ? AND status = 'pending'`,
		t.Attempt, now, t.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("claim task: %w", err)
	}

	return t, nil
}

func (s *Store) claimPendingTaskPG(ctx context.Context, tenantID string, now int64) (*Task, error) {
	row := s.db.QueryRowContext(ctx,
		 `UPDATE tasks
		 SET status = 'running', attempt = attempt + 1, updated_at = $1
		 WHERE id = (
		     SELECT t.id FROM tasks t
		     WHERE t.status = 'pending' AND t.tenant_id = $2 AND t.scheduled_at <= $3
			 AND t.pending_deps = 0
		     ORDER BY t.scheduled_at ASC
		     LIMIT 1
		     FOR UPDATE SKIP LOCKED
		 )
		 RETURNING `+taskColumns,
		now, tenantID, now,
	)
	t, err := scanTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim pending task: %w", err)
	}
	return t, nil
}

func (s *Store) GetTasksByWorkflowID(ctx context.Context, workflowID string) ([]*Task, error) {
	rows, err := s.db.QueryContext(ctx,
		s.rebind(`SELECT `+taskColumns+` FROM tasks WHERE workflow_id = ?`),
		workflowID,
	)
	if err != nil {
		return nil, fmt.Errorf("get tasks by workflow: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}

func (s *Store) GetTaskByID(ctx context.Context, id, tenantID string) (*Task, error) {
	row := s.db.QueryRowContext(ctx,
		s.rebind(`SELECT `+taskColumns+` FROM tasks WHERE id = ? AND tenant_id = ?`),
		id, tenantID,
	)
	t, err := scanTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}
	return t, nil
}

func (s *Store) UpdateTask(ctx context.Context, id string, status constants.Status, output, taskErr string, scheduledAt int64) error {
	_, err := s.db.ExecContext(ctx,
		s.rebind(`UPDATE tasks SET status = ?, output = ?, error = ?, scheduled_at = ?, updated_at = ? WHERE id = ?`),
		status, output, taskErr, scheduledAt, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	return nil
}

func (s *Store) DecrementPendingDeps(ctx context.Context, workflowID, completedTaskName string) error {
	_, err := s.db.ExecContext(ctx,
		s.rebind(`UPDATE tasks SET pending_deps = pending_deps - 1 WHERE workflow_id = ? AND pending_deps > 0 AND ',' || depends_on || ',' LIKE '%,' || ? || ',%'`),
		workflowID, completedTaskName,
	)
	if err != nil {
		return fmt.Errorf("decrement pending deps: %w", err)
	}
	return nil
}

func (s *Store) GetTasksForRunningWorkflows(ctx context.Context) ([]*Task, error) {
	rows, err := s.db.QueryContext(ctx,
		s.rebind(`SELECT `+taskColumns+` FROM tasks WHERE workflow_id IN (SELECT id FROM workflows WHERE status = ?)`),
		constants.StatusRunning,
	)
	if err != nil {
		return nil, fmt.Errorf("get tasks for running workflows: %w", err)
	}
	defer rows.Close()
	return scanTasks(rows)
}
