# Stitch — Architecture

Detailed internals for contributors. For a high-level overview, see [README.md](README.md).

---

## Data Model

Four tables. Supported on both SQLite and PostgreSQL backends. Schema auto-migrated on startup using `embed.FS`.

```sql
CREATE TABLE workflows (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  tenant_id   TEXT NOT NULL DEFAULT '',  -- multi-tenancy isolation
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
  tenant_id    TEXT NOT NULL DEFAULT '',  -- denormalized from workflow for query perf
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

CREATE TABLE api_keys (
  id         TEXT PRIMARY KEY,
  key_hash   TEXT NOT NULL UNIQUE,  -- SHA-256 of the raw API key
  tenant_id  TEXT NOT NULL,
  name       TEXT,                  -- human label
  created_at INTEGER NOT NULL
);
```

Indexes include tenant-scoped composites (`idx_workflows_tenant_status`, `idx_tasks_tenant_status`) for efficient per-tenant queries.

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
For each: load all tasks → if all `completed` → mark workflow `completed`. If any task has `status = 'failed' AND attempt >= max_attempts` → mark workflow `failed`. If `created_at + timeout_sec < now` → mark workflow `failed` (timeout).

---

## Authentication (`internal/api/auth.go`)

API key auth middleware that runs before every `/v1/` handler (except health):

1. Read `Authorization: Bearer <key>` header
2. SHA-256 hash the raw key
3. Look up `tenant_id` via `db.LookupTenantByKeyHash()`
4. Inject `tenant_id` into request context
5. Return 401 JSON error if key is missing or invalid

**Local mode bypass:** When no admin key is configured (`h.AdminKey == ""`), the middleware skips authentication entirely and injects `tenant_id = ""`. This keeps local dev zero-config — just `pip install` and go.

---

## API Endpoints (`internal/api/`)

All `/v1/` endpoints except `/v1/health` require a valid `Authorization: Bearer <key>` header when auth is enabled. The `tenant_id` is extracted from context (set by `AuthMiddleware`) for every DB call.

### `POST /v1/workflows` — CreateWorkflow
Receives `{ name, input, tasks: [{name, input}] }`. Inserts one `workflows` row (status=`pending`, `tenant_id` from context) + one `tasks` row per task (status=`pending`, max_attempts=3, inherits `tenant_id`). Returns 201 + workflow JSON.

### `GET /v1/workflows/{id}` — GetWorkflow
SELECT by ID scoped to caller's `tenant_id`. Returns 404 if not found or belongs to another tenant.

### `POST /v1/workers/poll` — PollTask
Atomically claims the next eligible `pending` task scoped to the caller's `tenant_id` (SELECT + UPDATE, serialised via single DB connection). Promotes parent workflow `pending → running`. Long-polls every 100ms up to `timeout_sec` (default 30s). Returns task payload on 200, 204 No Content on timeout, or 503 if the server is shutting down. Concurrent workers are safe — no double-assignment.

### `POST /v1/tasks/{id}/complete` — CompleteTask
Validates task exists, belongs to caller's tenant, and is `running` (409 otherwise). Updates `status = 'completed'`, stores output. Scheduler sweep handles workflow completion.

### `POST /v1/tasks/{id}/fail` — FailTask
Validates task is `running` and belongs to caller's tenant. Applies retry logic:
- **Retries remain** (`attempt < max_attempts`): set `status = 'pending'`, `scheduled_at = now + backoff`
- **Exhausted**: set `status = 'failed'`. Scheduler marks workflow `failed`.

Backoff schedule:
```
Attempt 1 fails → +5s
Attempt 2 fails → +30s
Attempt 3 fails → permanent failure
```

### `POST /v1/admin/api-keys` — CreateAPIKey
Receives `{ tenant_id, name }`. Generates a raw key (`sk_` + 32 random hex bytes), SHA-256 hashes it, stores the hash via `db.CreateAPIKey()`. Returns 201 + `{ key, id, tenant_id, name }`. The raw key is returned **only once** — only the hash is persisted.

### `GET /v1/health`
Returns 200 `{"status": "ok"}`. **Unauthenticated** — always accessible for load balancer health checks.

---

### Server Binary (`cmd/stitch/main.go`)

Single command: `stitch server start [--port PORT] [--db PATH] [--admin-key KEY]`

Opens the database via `store.Open()` (SQLite or PostgreSQL), registers API routes, starts the scheduler goroutine, and serves HTTP on the given port (default :8080) with graceful shutdown. Users never run this directly — the Python SDK auto-launches it.

The `--db` flag accepts either a local path (for SQLite) or a PostgreSQL connection string (`postgres://...`). Defaults to `stitch.db`.

### Admin Key Bootstrap

The `--admin-key` flag (or `STITCH_ADMIN_KEY` env var) seeds the first API key on startup:
- SHA-256 hashes the provided key
- Checks if it already exists in the DB (idempotent — safe to restart)
- If new, inserts it as `tenant_id = "admin"`, `name = "bootstrap"`
- All `/v1/` routes (except health) are wrapped by `AuthMiddleware`

When no admin key is set, auth is disabled entirely (local dev mode).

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

Wraps `httpx.Client`. Accepts optional `api_key` for authenticated remote servers.

```python
# Local embedded mode — no auth needed
client = stitch.Client()

# Remote mode with auth
client = stitch.Client("https://stitch.myco.com", api_key="sk_abc123")
```

When `api_key` is provided with a `base_url`, the `Authorization: Bearer <key>` header is set on all HTTP requests. In embedded mode (no `base_url`), auth is skipped.

Key methods:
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

The SDK bundles a pre-compiled Go server binary (`stitch/_bin/`), committed to the repo and included in the pip wheel. When `Client()` is instantiated without a `base_url`, the `EmbeddedServer` class:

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
| **Remote** | `Client("https://stitch.myco.com", api_key="sk_...")` | Multi-worker, production at scale |

---

## Repo Map

```
cmd/stitch/main.go                 # Server: stitch server start (--port, --db, --admin-key)

internal/constants/
  status.go                        # Status type: StatusPending, StatusRunning, StatusCompleted, StatusFailed

internal/crypto/
  hash.go                          # SHA256Hex shared utility

internal/store/
  store.go                         # Unified Store struct, Querier interface, rebind logic
  open.go                          # DSN parsing (sqlite vs postgres), connection tuning
  migrate.go                       # embed.FS SQL migration runner
  workflows.go                     # Workflow model, Store methods
  tasks.go                         # Task model, driver-specific ClaimPendingTask, Store methods
  api_keys.go                      # APIKey model, Store methods
  migrations/                      # Versioned .sql files for postgres and sqlite

internal/api/
  auth.go                          # AuthMiddleware, TenantIDFromContext, local-mode bypass
  admin.go                         # CreateAPIKey handler (POST /v1/admin/api-keys)
  workflows.go                     # Handler struct, CreateWorkflow, GetWorkflow, newID()
  workers.go                       # PollTask (shutdown-aware), CompleteTask, FailTask, backoff schedule

internal/engine/
  scheduler.go                     # RunScheduler (context-driven), tick, allCompleted, anyPermanentlyFailed

internal/log/
  log.go                           # Structured JSON logging via log/slog

sdk/python/
  pyproject.toml                   # Package config for pip install stitch-sdk
  README.md                        # PyPI package description
  stitch/__init__.py               # Exports: Client, Worker, EmbeddedServer, task, workflow, __version__
  stitch/client.py                 # Workflow, WorkflowRun, Client (auto-start, api_key auth), @task, @workflow, Worker
  stitch/_server.py                # EmbeddedServer: subprocess management, health check, cleanup
  stitch/_bin/                     # Pre-compiled Go binary (committed to repo, bundled in wheel)

examples/
  ai_agent.py                      # AI content pipeline: LLM calls with rate-limit retries
```

---

## Design Decisions

| Decision | Choice | Why |
|----------|--------|-----|
| ORM | Raw SQL | Fewer abstractions, clearer state transitions |
| HTTP framework | `net/http` (stdlib) | Zero dependencies |
| Database Drivers | `modernc.org/sqlite` & `lib/pq` | SQLite for zero-config local dev, PostgreSQL for production |
| Worker model | Pull (long-poll) | No message broker needed, workers are stateless |
| Task isolation | Process boundary | Engine never imports task code, SDK handles dispatch |
| Workflow definition | Python functions | No YAML/DSL, workflows are just code |
| State storage | Database only | No in-memory state, restart-safe |
| Logging | `log/slog` (JSON) | Structured, stdlib, zero dependencies |
| Shutdown | `context.Context` + `os.Signal` | Drains in-flight work before exit |
| SDK packaging | `pyproject.toml` + setuptools | Modern Python standard, pip installable |
| Server distribution | Embedded binary in pip wheel | User runs `pip install` only, no Go needed |
| Tenant isolation | `tenant_id` on every row + query filter | No JOINs needed, scheduler stays global |
