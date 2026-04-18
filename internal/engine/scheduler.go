package engine

// Scheduler polls for pending tasks and advances workflow state.
// Runs as a goroutine alongside the API server.
