# Stitch — Build Summary

## What Exists

### Go Engine (`/internal`, `/cmd`)

**`internal/db/schema.go`**  
`Open(path string) (*sql.DB, error)` — opens SQLite in WAL mode with foreign keys on, runs `CREATE TABLE IF NOT EXISTS` for all 3 tables on startup.  
Driver: `modernc.org/sqlite` (pure Go, no CGO required).

**`internal/db/workflows.go`**  
`Workflow` struct with fields: `ID`, `Name`, `Status`, `Input`, `Output`, `Error`, `CreatedAt`, `UpdatedAt`.  
Status values: `pending | running | completed | failed`  
- `CreateWorkflow(db, wf)` — INSERT, sets `CreatedAt`/`UpdatedAt` to `time.Now().Unix()`
- `GetWorkflowByID(db, id)` — SELECT by primary key, returns `nil` on not found, handles NULL columns via `sql.NullString`
- `UpdateWorkflowStatus(db, id, status)` — UPDATE `status` and `updated_at`
- `GetWorkflowsByStatus(db, status)` — SELECT all workflows with a given status

**`internal/db/tasks.go`**  
`Task` struct with fields: `ID`, `WorkflowID`, `Name`, `Status`, `Attempt`, `MaxAttempts`, `Input`, `Output`, `Error`, `ScheduledAt`, `CreatedAt`, `UpdatedAt`.  
Status values: `pending | running | completed | failed`  
- `CreateTask(db, task)` — INSERT, sets `CreatedAt`/`UpdatedAt` to `time.Now().Unix()`
- `GetPendingTasks(db, now)` — SELECT tasks where `status='pending' AND scheduled_at <= now`
- `GetRunningTask(db)` — SELECT first task where `status='running' LIMIT 1` (used by PollTask long-poll)
- `GetTasksByWorkflowID(db, workflowID)` — SELECT all tasks for a workflow
- `GetTaskByID(db, id)` — SELECT single task by primary key, returns `nil` on not found
- `MarkTaskRunning(db, id, attempt)` — UPDATE `status='running'`, sets `attempt` and `updated_at`
- `UpdateTask(db, id, status, output, error, scheduledAt)` — general update for complete/fail transitions

**`internal/api/workflows.go`**  
`Handler` struct holding `*sql.DB` — all route handlers are methods on it.  
`newID(prefix)` — generates IDs like `wf_<8 random bytes hex>` / `task_<8 random bytes hex>`.

- `CreateWorkflow` — `POST /v1/workflows`  
  Decodes `{ name, input, tasks: [{name, input}] }`. Inserts workflow (`pending`) then inserts each task (`pending`, `max_attempts=3`). Returns `201` with workflow JSON.
- `GetWorkflow` — `GET /v1/workflows/{id}`  
  Fetches by path param. Returns `404` if not found, `200` + workflow JSON if found.

**`internal/api/workers.go`**  
All three worker endpoints are fully implemented:

- `PollTask` — `POST /v1/workers/poll`  
  Accepts `{ queue, timeout_sec }` (default timeout 30s). Long-polls the DB every 100ms for a `running` task. Returns `200` + `{ task_id, name, input, attempt }` when a task is found, or `204 No Content` if timeout elapses.

- `CompleteTask` — `POST /v1/tasks/{id}/complete`  
  Accepts `{ output: {...} }`. Validates task exists and is `running` (409 otherwise). Calls `UpdateTask(..., "completed", output, ...)`. Scheduler sweep handles workflow completion automatically. Returns `200 {}`.

- `FailTask` — `POST /v1/tasks/{id}/fail`  
  Accepts `{ error: "..." }`. Validates task exists and is `running`. Applies retry logic:
  - **Retries remain** (`attempt < max_attempts`): requeues task as `pending` with exponential backoff via `scheduled_at`.
  - **Exhausted**: marks task `failed`; scheduler marks workflow `failed`.
  - Returns `200 {}`.

**Backoff schedule:**
| Attempt that failed | Next delay |
|---------------------|-----------|
| 1 | +5 seconds |
| 2 | +30 seconds |
| 3 (= MaxAttempts) | permanent fail |

**`internal/engine/scheduler.go`**  
`RunScheduler(db)` — goroutine entry point, ticks every 1s.  
Each tick:
1. Fetches `pending` tasks with `scheduled_at <= now` → marks `running`, increments `attempt`, promotes parent workflow from `pending` → `running`
2. Sweeps `running` workflows: marks `completed` if all tasks completed; marks `failed` if any task has `status=failed` and `attempt >= max_attempts`

**`cmd/stitch/main.go`**  
Binary entrypoint. Opens DB (runs schema migration), instantiates `api.Handler{DB: database}`, registers all routes on `http.ServeMux`, launches `engine.RunScheduler` as a goroutine, starts server on `:8080`.  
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
| Scheduler loop | Done |
| Worker poll (long-poll) | Done |
| CompleteTask endpoint | Done |
| FailTask + retry backoff | Done |
| Python SDK implementation | Not started |
| CLI | Not started |

---

## Running the Server

From `E:\Codes\stitch`:

```bash
go run ./cmd/stitch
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

## Example: Full end-to-end workflow via curl

```bash
# 1. Create workflow with 2 tasks
curl -s -X POST http://localhost:8080/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"name":"onboard_user","input":{"user_id":"u_123"},"tasks":[{"name":"fetch_user","input":{"user_id":"u_123"}},{"name":"send_email","input":{"user_id":"u_123"}}]}'
# → {"ID":"wf_...","Status":"pending",...}

# 2. Wait ~1s for scheduler to mark tasks running, then poll
curl -s -X POST http://localhost:8080/v1/workers/poll \
  -H "Content-Type: application/json" \
  -d '{"timeout_sec":10}'
# → {"task_id":"task_...","name":"fetch_user","input":{"user_id":"u_123"},"attempt":1}

# 3. Complete the task
curl -s -X POST http://localhost:8080/v1/tasks/<task_id>/complete \
  -H "Content-Type: application/json" \
  -d '{"output":{"user":"Alice"}}'
# → {}

# 4. Poll + complete the second task similarly...

# 5. Check workflow status (scheduler marks completed after all tasks done)
curl -s http://localhost:8080/v1/workflows/<wf_id>
# → {"Status":"completed",...}
```

### Simulating a retry

```bash
# Fail a task — it will be requeued with +5s backoff
curl -s -X POST http://localhost:8080/v1/tasks/<task_id>/fail \
  -H "Content-Type: application/json" \
  -d '{"error":"connection timeout"}'
# → {}
# After 5s the scheduler picks it up again (attempt 2)
```

---

## Week 1 Exit Criteria — ✅ Complete

> Can create a workflow with 2 tasks via curl, run a manual worker that polls + completes them, see workflow marked complete.

All engine-side Week 1 items are done. Next: Python SDK (Week 2).

---

## Next Step

Implement the Python SDK (`sdk/python/stitch/client.py`):
- `Client` — `create_workflow()`, `get_workflow()`, `run().wait()`
- `@task` — decorator that registers handler, serializes input/output as JSON
- `@workflow` — decorator that builds task list and submits to engine
- `Worker` — poll loop calling `/v1/workers/poll`, dispatches to handler, reports complete/fail
