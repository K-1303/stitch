package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
)

type Workflow struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	TenantID   string           `json:"tenant_id"`
	Status     constants.Status `json:"status"`
	Input      string           `json:"input"`
	Output     string           `json:"output"`
	Error      string           `json:"error"`
	TimeoutSec int64            `json:"timeout_sec"`
	CreatedAt  int64            `json:"created_at"`
	UpdatedAt  int64            `json:"updated_at"`
}

const workflowColumns = `id, name, tenant_id, status, input, output, error, timeout_sec, created_at, updated_at`

func scanWorkflow(scanner interface{ Scan(dest ...any) error }) (*Workflow, error) {
	wf := &Workflow{}
	var input, output, wfErr sql.NullString
	if err := scanner.Scan(
		&wf.ID, &wf.Name, &wf.TenantID, &wf.Status,
		&input, &output, &wfErr,
		&wf.TimeoutSec, &wf.CreatedAt, &wf.UpdatedAt,
	); err != nil {
		return nil, err
	}
	wf.Input = input.String
	wf.Output = output.String
	wf.Error = wfErr.String
	return wf, nil
}

func (s *Store) createWorkflow(ctx context.Context, q Querier, wf *Workflow, tenantID string) error {
	wf.TenantID = tenantID
	now := time.Now().Unix()
	wf.CreatedAt = now
	wf.UpdatedAt = now
	_, err := q.ExecContext(ctx,
		s.rebind(`INSERT INTO workflows (id, name, tenant_id, status, input, timeout_sec, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		wf.ID, wf.Name, wf.TenantID, wf.Status, wf.Input, wf.TimeoutSec, wf.CreatedAt, wf.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create workflow: %w", err)
	}
	return nil
}

func (s *Store) CreateWorkflow(ctx context.Context, wf *Workflow, tenantID string) error {
	return s.createWorkflow(ctx, s.db, wf, tenantID)
}

func (s *Store) CreateWorkflowTx(ctx context.Context, tx *sql.Tx, wf *Workflow, tenantID string) error {
	return s.createWorkflow(ctx, tx, wf, tenantID)
}

func (s *Store) UpdateWorkflowStatus(ctx context.Context, id string, status constants.Status) error {
	_, err := s.db.ExecContext(ctx,
		s.rebind(`UPDATE workflows SET status = ?, updated_at = ? WHERE id = ?`),
		status, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update workflow status: %w", err)
	}
	return nil
}

func (s *Store) UpdateWorkflowStatusAndOutput(ctx context.Context, id string, status constants.Status, output string) error {
	_, err := s.db.ExecContext(ctx,
		s.rebind(`UPDATE workflows SET status = ?, output = ?, updated_at = ? WHERE id = ?`),
		status, output, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update workflow status and output: %w", err)
	}
	return nil
}

func (s *Store) GetWorkflowsByStatus(ctx context.Context, status constants.Status) ([]*Workflow, error) {
	rows, err := s.db.QueryContext(ctx,
		s.rebind(`SELECT `+workflowColumns+` FROM workflows WHERE status = ?`),
		status,
	)
	if err != nil {
		return nil, fmt.Errorf("get workflows by status: %w", err)
	}
	defer rows.Close()

	var workflows []*Workflow
	for rows.Next() {
		wf, err := scanWorkflow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan workflow: %w", err)
		}
		workflows = append(workflows, wf)
	}
	return workflows, rows.Err()
}

func (s *Store) GetWorkflowByID(ctx context.Context, id, tenantID string) (*Workflow, error) {
	row := s.db.QueryRowContext(ctx,
		s.rebind(`SELECT `+workflowColumns+` FROM workflows WHERE id = ? AND tenant_id = ?`),
		id, tenantID,
	)
	wf, err := scanWorkflow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get workflow: %w", err)
	}
	return wf, nil
}

func (s *Store) ListWorkflows(ctx context.Context, tenantID string, status constants.Status, limit, offset int) ([]*Workflow, error) {
	query := `SELECT ` + workflowColumns + ` FROM workflows WHERE tenant_id = ?`
	args := []interface{}{tenantID}

	if string(status) != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}

	query += ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := s.db.QueryContext(ctx, s.rebind(query), args...)
	if err != nil {
		return nil, fmt.Errorf("list workflows: %w", err)
	}
	defer rows.Close()

	var workflows []*Workflow
	for rows.Next() {
		wf, err := scanWorkflow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan workflow: %w", err)
		}
		workflows = append(workflows, wf)
	}
	return workflows, rows.Err()
}

func (s *Store) CancelWorkflow(ctx context.Context, id, tenantID string) error {
	res, err := s.db.ExecContext(ctx,
		s.rebind(`UPDATE workflows SET status = ?, error = ?, updated_at = ? WHERE id = ? AND tenant_id = ? AND status IN (?, ?)`),
		constants.StatusFailed, "cancelled", time.Now().Unix(), id, tenantID, constants.StatusPending, constants.StatusRunning,
	)
	if err != nil {
		return fmt.Errorf("cancel workflow: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("workflow not found or not cancellable")
	}
	return nil
}
