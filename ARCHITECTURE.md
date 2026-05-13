# Stitch — Architecture

Detailed internals for contributors. For a high-level overview, see [README.md](README.md).

---

## Data Model

Three SQLite tables. Schema auto-migrated on startup.

```sql
CREATE TABLE workflows (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  status      TEXT NOT NULL,        -- pending | running | completed | failed
  input       TEXT,                 -- JSON
  output      TEXT,                 -- JSON
  error       TEXT,
  timeout_sec INTEGER NOT NULL DEFAULT 300,
  created_at  INTEGER NOT NULL,     -- unix timestamp
  updated_at  INTEGER NOT NULL
);

CREATE TABLE tasks (
  id           TEXT PRIMARY KEY,
  workflow_id  TEXT NOT NULL REFERENCES workflows(id),
  name         TEXT NOT NULL,
  status       TEXT NOT NULL,       -- pending | running | completed | failed
  attempt      INTEGER DEFAULT 0,
  max_attempts INTEGER DEFAULT 3,
  input        TEXT,                -- JSON
  output       TEXT,                -- JSON
  error        TEXT,
  scheduled_at INTEGER,             -- unix timestamp, controls retry backoff
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
);

CREATE TABLE events (
  id          TEXT PRIMARY KEY,
  workflow_id TEXT NOT NULL REFERENCES workflows(id),
  type        TEXT NOT NULL,
  payload     TEXT,
  created_at  INTEGER NOT NULL
);
```

IDs are generated as `<prefix>_<16 hex chars>` (e.g. `wf_a3b8c9d1e2f34567`).

---

## State Machine

```
Workflow:  pending ──→ running ──→ completed
                          │
                          └──→ failed (task permanently fails OR timeout_sec exceeded)

Task:     pending ──→ running ──→ completed
              ↑          │
              └──────────┘  (retry: back to pending with scheduled_at in future)
                         │
                         └──→ failed (attempt >= max_attempts)
```

---

## Scheduler (`internal/engine/scheduler.go`)

Runs as a goroutine, ticks every 1 second. Accepts `context.Context` — stops on cancellation for graceful shutdown. Only sweeps running workflows (task claiming is handled by the poll endpoint).

```sql
SELECT * FROM workflows WHERE status = 'running'
```
For each: load all tasks → if all `completed` → mark workflow `completed`. If any task has `status = 'failed' AND attempt >= max_attempts` → mark workflow `failed`. If `updated_at + timeout_sec < now` → mark workflow `failed` (timeout).

---

## API Endpoints (`internal/api/`)

### `POST /v1/workflows` — CreateWorkflow
Receives `{ name, input, tasks: [{name, input}] }`. Inserts one `workflows` row (status=`pending`) + one `tasks` row per task (status=`pending`, max_attempts=3). Returns 201 + workflow JSON.

### `GET /v1/workflows` — ListWorkflows
Returns all workflows ordered by creation time (newest first).

### `GET /v1/workflows/{id}` — GetWorkflow
SELECT by ID. Returns 404 if not found.

### `POST /v1/workers/poll` — PollTask
Atomically claims the next eligible `pending` task (SELECT + UPDATE, serialised via single DB connection). Promotes parent workflow `pending → running`. Long-polls every 100ms up to `timeout_sec` (default 30s). Returns task payload on 200, 204 No Content on timeout, or 503 if the server is shutting down. Concurrent workers are safe — no double-assignment.

### `POST /v1/tasks/{id}/complete` — CompleteTask
Validates task exists and is `running` (409 otherwise). Updates `status = 'completed'`, stores output. Scheduler sweep handles workflow completion.

### `POST /v1/tasks/{id}/fail` — FailTask
Validates task is `running`. Applies retry logic:
- **Retries remain** (`attempt < max_attempts`): set `status = 'pending'`, `scheduled_at = now + backoff`
- **Exhausted**: set `status = 'failed'`. Scheduler marks workflow `failed`.

Backoff schedule:
```
Attempt 1 fails → +5s
Attempt 2 fails → +30s
Attempt 3 fails → permanent failure
```

### `GET /v1/health`
Returns 200 `ok`.

---

## CLI (`cmd/stitch/main.go`)

The binary serves dual purpose — server and client. Subcommands:

- `stitch server start [--port PORT] [--db PATH]` — opens DB, registers routes, starts scheduler goroutine, serves on the given port (default :8080) with graceful shutdown. `--db` sets the SQLite path (default `stitch.db`).
- `stitch workflow list` — HTTP client that hits `GET /v1/workflows`, prints tabular output
- `stitch workflow get <id>` — HTTP client that hits `GET /v1/workflows/{id}`, prints pretty JSON

---

## Python SDK (`sdk/python/stitch/`)

Packaged as `stitch-sdk` on PyPI (`pip install stitch-sdk`).

### Workflow Dry-Run (Recording)

The SDK needs to extract a task list from a Python function without executing the tasks. It does this via a **recording context** using `threading.local()`:

```
Normal mode:     @task fn called  →  executes fn(**input)
Recording mode:  @task fn called  →  appends {name, input} to list, returns input as stub
```

`@workflow` attaches a `_collect_tasks(input)` method that:
1. Enables recording (sets `_recording._tasks = []`)
2. Runs the workflow function (task calls record instead of execute)
3. Returns the recorded task list
4. Disables recording (sets `_recording._tasks = None`)

### Client

Wraps `httpx.Client`. Key method:
- `run(workflow_fn, input)` → dry-runs to collect tasks → `POST /v1/workflows` → returns `WorkflowRun`
- `WorkflowRun.wait()` → polls `GET /v1/workflows/:id` every 1s until `completed` or `failed`

### Worker

Builds a `{name → handler}` dispatch table from `@task`-decorated functions. Installs SIGINT/SIGTERM handlers when running on the main thread — finishes in-flight task before stopping.

```
Loop:
  POST /v1/workers/poll → get {task_id, name, input}
  Look up handler by name
  Call handler(input)
  POST /tasks/:id/complete {output}  OR  /tasks/:id/fail {error}
```

### Embedded Server (`stitch/_server.py`)

The SDK bundles pre-compiled Go server binaries for each platform (`stitch/_bin/`). When `Client()` is instantiated without a `base_url`, the `EmbeddedServer` class:

1. Detects the current platform and locates the matching binary
2. Picks a random free port, creates a temporary SQLite database
3. Launches the server as a subprocess: `stitch server start --port <random> --db /tmp/stitch_<pid>.db`
4. Polls `GET /v1/health` until the server is ready (up to 10s)
5. Returns the URL to the Client
6. Cleans up on `Client.close()`, `with` block exit, or `atexit`

Two modes of operation:

| Mode | Code | When |
|------|------|------|
| **Embedded** (default) | `Client()` | Dev, single-machine, simple deployments |
| **Remote** | `Client("https://stitch.myco.com")` | Multi-worker, production at scale |

---

## Repo Map

```
cmd/stitch/main.go                 # CLI: server start (--port, --db), workflow list/get

internal/constants/
  status.go                        # Status type: StatusPending, StatusRunning, StatusCompleted, StatusFailed

internal/db/
  schema.go                        # Open() — SQLite in WAL mode, foreign keys on, auto-migrate, MaxOpenConns(1), indexes
  workflows.go                     # CreateWorkflow, GetWorkflowByID, ListWorkflows, UpdateWorkflowStatus, GetWorkflowsByStatus
  tasks.go                         # CreateTask, ClaimPendingTask, UpdateTask, GetTaskByID, GetTasksByWorkflowID

internal/api/
  workflows.go                     # Handler struct, CreateWorkflow, ListWorkflows, GetWorkflow, newID()
  workers.go                       # PollTask (shutdown-aware), CompleteTask, FailTask, backoff schedule

internal/engine/
  scheduler.go                     # RunScheduler (context-driven), tick, allCompleted, anyPermanentlyFailed

internal/log/
  log.go                           # Structured JSON logging via log/slog

sdk/python/
  pyproject.toml                   # Package config for pip install stitch-sdk
  README.md                        # PyPI package description
  stitch/__init__.py               # Exports: Client, Worker, EmbeddedServer, task, workflow, __version__
  stitch/client.py                 # Workflow, WorkflowRun, Client (auto-start), @task, @workflow, Worker
  stitch/_server.py                # EmbeddedServer: subprocess management, health check, cleanup
  stitch/_bin/                     # Pre-compiled Go binaries (per platform, not in git)
  example.py                       # E2E demo: 3-step order processing with retries

scripts/
  build_sdk.sh                     # Cross-compile Go binary for all platforms into sdk/python/stitch/_bin/

examples/
  ai_agent.py                      # AI content pipeline: LLM calls with rate-limit retries
```

---

## Design Decisions

| Decision | Choice | Why |
|----------|--------|-----|
| ORM | Raw SQL | Fewer abstractions, clearer state transitions |
| HTTP framework | `net/http` (stdlib) | Zero dependencies |
| SQLite driver | `modernc.org/sqlite` | Pure Go, no CGO, WAL support |
| Worker model | Pull (long-poll) | No message broker needed, workers are stateless |
| Task isolation | Process boundary | Engine never imports task code, SDK handles dispatch |
| Workflow definition | Python functions | No YAML/DSL, workflows are just code |
| State storage | All in SQLite | No in-memory state, restart-safe |
| Logging | `log/slog` (JSON) | Structured, stdlib, zero dependencies |
| Shutdown | `context.Context` + `os.Signal` | Drains in-flight work before exit |
| SDK packaging | `pyproject.toml` + setuptools | Modern Python standard, pip installable |
