# Stitch — Build Summary

## What Exists

### Go Engine (`/internal`, `/cmd`)

**`internal/db/schema.go`**  
`Open(path string) (*sql.DB, error)` — opens SQLite in WAL mode with foreign keys on, runs `CREATE TABLE IF NOT EXISTS` for all 3 tables on startup.  
Driver: `modernc.org/sqlite` (pure Go, no CGO required).

**`internal/db/workflows.go`**  
`Workflow` struct with fields: `ID`, `Name`, `Status`, `Input`, `Output`, `Error`, `CreatedAt`, `UpdatedAt`.  
Status values: `pending | running | completed | failed`

**`internal/db/tasks.go`**  
`Task` struct with fields: `ID`, `WorkflowID`, `Name`, `Status`, `Attempt`, `MaxAttempts`, `Input`, `Output`, `Error`, `ScheduledAt`, `CreatedAt`, `UpdatedAt`.  
Status values: `pending | running | completed | failed`

**`internal/api/workflows.go`**  
Handler stubs (return `501 Not Implemented`):
- `CreateWorkflow` — `POST /v1/workflows`
- `GetWorkflow` — `GET /v1/workflows/{id}`

**`internal/api/workers.go`**  
Handler stubs (return `501 Not Implemented`):
- `PollTask` — `POST /v1/workers/poll`
- `CompleteTask` — `POST /v1/tasks/{id}/complete`
- `FailTask` — `POST /v1/tasks/{id}/fail`

**`internal/engine/scheduler.go`**  
Stub for the scheduler goroutine — polls pending tasks, advances workflow state.

**`cmd/stitch/main.go`**  
Binary entrypoint. Opens DB (runs schema migration), registers all routes on `http.ServeMux`, starts server on `:8080`.  
`GET /v1/health` returns `ok`.

---

### Python SDK (`/sdk/python/stitch`)

**`client.py`**  
Four stubs:
- `Client` — talks to the REST API
- `Worker` — polls `/v1/workers/poll`, dispatches to task handlers
- `@task` — decorator marking a function as a Stitch task
- `@workflow` — decorator marking a function as a Stitch workflow

**`__init__.py`**  
Exports `Client`, `Worker`, `task`, `workflow`.

---

### Module Setup

- `go.mod` initialized as `github.com/stitch-eng/stitch`
- Dependency: `modernc.org/sqlite` (pure Go SQLite, WAL mode)
- `go build ./...` passes clean

---

## What's Not Built Yet

| Component | Status |
|-----------|--------|
| Route handler logic | Not started |
| Scheduler loop | Not started |
| Worker poll (long-poll) | Not started |
| Retry backoff logic | Not started |
| Python SDK implementation | Not started |
| CLI | Not started |

---

## Running the Server

From `E:\Codes\stitch`:

```bash
# Run directly
go run ./cmd/stitch

# Or build then run
go build -o stitch ./cmd/stitch
./stitch
```

Server starts on `:8080`. Verify with:

```bash
curl http://localhost:8080/v1/health
# → ok
```

On startup you should see:
```
db ready
stitch listening on :8080
```

A `stitch.db` file is created in the working directory with the full schema applied.

---

## Next Step

Implement route handler logic — `POST /v1/workflows` and `GET /v1/workflows/{id}`.
