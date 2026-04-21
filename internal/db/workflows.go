package db

import (
	"database/sql"
	"fmt"
	"time"
)

type Workflow struct {
	ID        string
	Name      string
	Status    string // pending | running | completed | failed
	Input     string // JSON
	Output    string // JSON
	Error     string
	CreatedAt int64
	UpdatedAt int64
}

func CreateWorkflow(database *sql.DB, wf *Workflow) error {
	now := time.Now().Unix()
	wf.CreatedAt = now
	wf.UpdatedAt = now
	_, err := database.Exec(
		`INSERT INTO workflows (id, name, status, input, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		wf.ID, wf.Name, wf.Status, wf.Input, wf.CreatedAt, wf.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create workflow: %w", err)
	}
	return nil
}

func GetWorkflowByID(database *sql.DB, id string) (*Workflow, error) {
	row := database.QueryRow(
		`SELECT id, name, status, input, output, error, created_at, updated_at FROM workflows WHERE id = ?`,
		id,
	)
	wf := &Workflow{}
	var input, output, wfErr sql.NullString
	err := row.Scan(&wf.ID, &wf.Name, &wf.Status, &input, &output, &wfErr, &wf.CreatedAt, &wf.UpdatedAt)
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
