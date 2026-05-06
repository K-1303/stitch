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
`Workflow` dataclass — `id`, `name`, `status`, `input`, `output`, `error`. `_from(data)` maps Go PascalCase JSON keys.  
`WorkflowRun` — handle returned by `Client.run()`:  
- `status()` — single poll, returns `Workflow`  
- `wait(timeout=300, poll=1.0)` — blocks until `completed` or `failed`; raises `RuntimeError`/`TimeoutError`  

`Client` — wraps `httpx.Client`, supports context manager:  
- `create_workflow(name, input, tasks)` — `POST /v1/workflows`, returns `Workflow`  
- `get_workflow(wf_id)` — `GET /v1/workflows/:id`, raises `KeyError` on 404  
- `run(name, input, tasks)` — creates workflow + returns `WorkflowRun`  

`@task` decorator — sets `_stitch_task=True`, `_stitch_name`. During workflow dry-run, records `{name, input}` instead of executing. Outside recording, unpacks dict as `**kwargs`.

`@workflow` decorator — sets `_stitch_workflow=True`, `_stitch_name`. Attaches `_collect_tasks(input)` which dry-runs the function body with recording enabled, returns list of `{name, input}` dicts. Thread-safe via `threading.local()`.

`Client.run()` — now accepts a `@workflow`-decorated function directly (auto-collects tasks) or a plain name string.

`Worker(client, tasks=[...])` — builds `{name → handler}` dispatch table from `@task`-decorated functions. `start(poll_timeout=30)` blocks, long-polls `/v1/workers/poll`, dispatches to handler, reports `/v1/tasks/:id/complete` or `/fail`. `stop()` sets `_running=False` for graceful exit.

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
| Python SDK — `Client` class | Done |
| Python SDK — `@task` decorator | Done |
| Python SDK — `@workflow` decorator | Done |
| Python SDK — `Worker` class | Done |
| Error propagation (retry e2e) | Done |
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

## Week 2 Exit Criteria — ✅ Complete

> Full end-to-end Python example works. 3-task workflow, one task fails twice then succeeds, result returned to caller.

Verified with `sdk/python/test_retry.py`: `flaky_task` fails on attempts 1 and 2 (engine retries with +5s and +30s backoff), succeeds on attempt 3, workflow completes. `stable_task` completes on first try.

---

## Next Step

Week 3 — Hardening:
- Concurrent workers (no double-assignment)
- Workflow timeout
- Graceful shutdown
- Structured logging
- `GET /health` + readiness
