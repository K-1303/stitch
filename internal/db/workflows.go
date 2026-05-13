package db

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/stitch-eng/stitch/internal/constants"
)

type Workflow struct {
	ID         string
	Name       string
	Status     constants.Status
	Input      string // JSON
	Output     string // JSON
	Error      string
	TimeoutSec int64 // fail workflow if running longer than this (default 300)
	CreatedAt  int64
	UpdatedAt  int64
}

func CreateWorkflow(database *sql.DB, wf *Workflow) error {
	now := time.Now().Unix()
	wf.CreatedAt = now
	wf.UpdatedAt = now
	_, err := database.Exec(
		`INSERT INTO workflows (id, name, status, input, timeout_sec, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		wf.ID, wf.Name, wf.Status, wf.Input, wf.TimeoutSec, wf.CreatedAt, wf.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create workflow: %w", err)
	}
	return nil
}

// UpdateWorkflowStatus sets the status (and updated_at) of a workflow.
func UpdateWorkflowStatus(database *sql.DB, id string, status constants.Status) error {
	_, err := database.Exec(
		`UPDATE workflows SET status = ?, updated_at = ? WHERE id = ?`,
		status, time.Now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("update workflow status: %w", err)
	}
	return nil
}

// GetWorkflowsByStatus returns all workflows with the given status.
func GetWorkflowsByStatus(database *sql.DB, status constants.Status) ([]*Workflow, error) {
	rows, err := database.Query(
		`SELECT id, name, status, input, output, error, timeout_sec, created_at, updated_at FROM workflows WHERE status = ?`,
		status,
	)
	if err != nil {
		return nil, fmt.Errorf("get workflows by status: %w", err)
	}
	defer rows.Close()
	var workflows []*Workflow
	for rows.Next() {
		wf := &Workflow{}
		var input, output, wfErr sql.NullString
		if err := rows.Scan(&wf.ID, &wf.Name, &wf.Status, &input, &output, &wfErr, &wf.TimeoutSec, &wf.CreatedAt, &wf.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan workflow: %w", err)
		}
		wf.Input = input.String
		wf.Output = output.String
		wf.Error = wfErr.String
		workflows = append(workflows, wf)
	}
	return workflows, rows.Err()
}

func GetWorkflowByID(database *sql.DB, id string) (*Workflow, error) {
	row := database.QueryRow(
		`SELECT id, name, status, input, output, error, timeout_sec, created_at, updated_at FROM workflows WHERE id = ?`,
		id,
	)
	wf := &Workflow{}
	var input, output, wfErr sql.NullString
	err := row.Scan(&wf.ID, &wf.Name, &wf.Status, &input, &output, &wfErr, &wf.TimeoutSec, &wf.CreatedAt, &wf.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get workflow: %w", err)
	}
	wf.Input = input.String
	wf.Output = output.String
	wf.Error = wfErr.String
	return wf, nil
}

func ListWorkflows(database *sql.DB) ([]*Workflow, error) {
	rows, err := database.Query(
		`SELECT id, name, status, input, output, error, timeout_sec, created_at, updated_at FROM workflows ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list workflows: %w", err)
	}
	defer rows.Close()
	var workflows []*Workflow
	for rows.Next() {
		wf := &Workflow{}
		var input, output, wfErr sql.NullString
		if err := rows.Scan(&wf.ID, &wf.Name, &wf.Status, &input, &output, &wfErr, &wf.TimeoutSec, &wf.CreatedAt, &wf.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan workflow: %w", err)
		}
		wf.Input = input.String
		wf.Output = output.String
		wf.Error = wfErr.String
		workflows = append(workflows, wf)
	}
	return workflows, rows.Err()
}
