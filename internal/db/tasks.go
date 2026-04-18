package db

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
