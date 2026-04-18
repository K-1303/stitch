package db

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
