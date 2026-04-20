# Stitch — Minimal Build Design

**Scope:** Task + Workflow execution engine. Nothing else.  
**Target:** Working end-to-end in 4 weeks. One binary, one SQLite file, Python SDK.

---

## What We're Building (v0)

Two primitives only:

| Primitive | What it does |
|-----------|-------------|
| **Task** | Atomic function. Retried on failure. Input/output persisted. |
| **Workflow** | Ordered sequence of Tasks. Survives process restarts. |

Cut from v0: Channels, Events, Gate, Web UI, Go SDK, PostgreSQL, cron, auth, metrics.

---

## Data Model

Three tables. Schema is the contract — design it once.

```sql
CREATE TABLE workflows (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  status      TEXT NOT NULL,  -- pending | running | completed | failed
  input       TEXT,           -- JSON
  output      TEXT,           -- JSON
  error       TEXT,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

CREATE TABLE tasks (
  id           TEXT PRIMARY KEY,
  workflow_id  TEXT NOT NULL REFERENCES workflows(id),
  name         TEXT NOT NULL,
  status       TEXT NOT NULL,  -- pending | running | completed | failed
  attempt      INTEGER DEFAULT 0,
  max_attempts INTEGER DEFAULT 3,
  input        TEXT,           -- JSON
  output       TEXT,           -- JSON
  error        TEXT,
  scheduled_at INTEGER,        -- for retry backoff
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

---

## Engine Architecture

```
┌─────────────────────────────────┐
│  REST API (net/http)            │
│  /workflows  /tasks  /workers   │
└────────────┬────────────────────┘
             │
┌────────────▼────────────────────┐
│  Scheduler Loop (goroutine)     │
│  - Poll pending tasks           │
│  - Enforce retry backoff        │
│  - Mark workflows complete/fail │
└────────────┬────────────────────┘
             │
┌────────────▼────────────────────┐
│  SQLite (modernc.org/sqlite)    │
│  WAL mode, single writer        │
└─────────────────────────────────┘
```

**Scheduler loop:** runs every 1s, picks `pending` tasks past `scheduled_at`, marks them `running`, waits for worker to report back.

**No in-memory state.** Engine is stateless — all state lives in SQLite. Restart = no data loss.

---

## REST API

```
POST   /v1/workflows                  Create + enqueue workflow
GET    /v1/workflows/:id              Poll status + output
POST   /v1/workers/poll               Worker claims a pending task
POST   /v1/tasks/:id/complete         Worker reports success
POST   /v1/tasks/:id/fail             Worker reports failure (triggers retry logic)
GET    /v1/health                     Liveness check
```

### Worker Protocol (long-poll)

```
Worker → POST /v1/workers/poll  { "queue": "default", "timeout_sec": 30 }
Engine → 200  { "task_id": "...", "name": "send_email", "input": {...} }
        204  (no tasks available — worker re-polls immediately)

Worker → POST /v1/tasks/:id/complete  { "output": {...} }
Worker → POST /v1/tasks/:id/fail      { "error": "timeout" }
```

---

## Python SDK

Thin wrapper. No magic — just HTTP + decorators.

```python
# Define
@stitch.task
def fetch_user(user_id: str) -> dict:
    return db.get_user(user_id)

@stitch.workflow
def onboard_user(input: dict):
    user   = fetch_user(input["user_id"])
    result = send_welcome_email(user["email"])
    return result

# Run
client = stitch.Client("http://localhost:8080")
run    = client.run(onboard_user, input={"user_id": "u_123"})
result = run.wait()

# Worker (separate process)
worker = stitch.Worker(client, tasks=[fetch_user, send_welcome_email])
worker.start()  # blocks, polls /workers/poll in loop
```

SDK is ~200 lines. One file. No dependencies beyond `httpx`.

---

## Retry Logic

Exponential backoff, engine-side. No config in v0 — fix it later if needed.

```
attempt 1 → immediate
attempt 2 → 5s delay
attempt 3 → 30s delay
attempt 4 → fail workflow
```

`scheduled_at` column controls when a task becomes eligible again.

---

## File Structure

```
stitch/
├── cmd/
│   └── stitch/main.go          # binary entrypoint, starts API + scheduler
├── internal/
│   ├── db/                     # SQLite queries (raw sql, no ORM)
│   │   ├── schema.go
│   │   ├── workflows.go
│   │   └── tasks.go
│   ├── api/                    # Gin route handlers
│   │   ├── workflows.go
│   │   └── workers.go
│   └── engine/
│       └── scheduler.go        # the polling loop
├── sdk/
│   └── python/
│       ├── stitch/__init__.py
│       └── stitch/client.py
├── go.mod
└── README.md
```

Target: engine under 1500 lines of Go. SDK under 300 lines of Python.

---

## Timeline (4 weeks)

### Week 1 — Engine core
- [ ] Repo init, Go module, net/http wired up
- [ ] SQLite schema + migration on startup
- [ ] `POST /workflows`, `GET /workflows/:id`
- [ ] Scheduler loop: picks pending tasks, marks running
- [ ] `POST /workers/poll`, `POST /tasks/:id/complete`, `POST /tasks/:id/fail`
- [ ] Retry logic (backoff via `scheduled_at`)

**Exit criteria:** Can create a workflow with 2 tasks via curl, run a manual worker that polls + completes them, see workflow marked complete.

### Week 2 — Python SDK
- [ ] `Client` class (create workflow, poll status, wait)
- [ ] `@task` decorator (registers handler, serializes input/output)
- [ ] `@workflow` decorator (builds task sequence, submits to engine)
- [ ] `Worker` class (poll loop, dispatch to handler, report result)
- [ ] Error propagation (task fails → worker reports → engine retries)

**Exit criteria:** Full end-to-end Python example works. 3-task workflow, one task fails twice then succeeds, result returned to caller.

### Week 3 — Hardening
- [ ] Concurrent workers (multiple pollers, no double-assignment — use `UPDATE ... WHERE status='pending' RETURNING`)
- [ ] Workflow timeout (engine marks failed if running > N minutes)
- [ ] Graceful shutdown (worker drains in-flight tasks)
- [ ] Basic logging (structured, task lifecycle events)
- [ ] `GET /health` + readiness

**Exit criteria:** Two workers running simultaneously, no task executed twice.

### Week 4 — Usability
- [ ] CLI: `stitch server start`, `stitch workflow list`, `stitch workflow get <id>`
- [ ] README with quickstart (server up + first workflow in <10 min)
- [ ] `pip install stitch-sdk` packaging
- [ ] Example: AI agent workflow (LLM call as a task, retry on rate limit)

**Exit criteria:** Someone with no context can follow README and run a workflow.

---

## Key Decisions

| Decision | Choice | Reason |
|----------|--------|--------|
| ORM | None — raw SQL | Fewer abstractions, easier to reason about state transitions |
| HTTP framework | `net/http` | Standard library, no dependencies |                                                                  
| SQLite driver | `modernc.org/sqlite` | Pure Go, no CGO, WAL support | 
| Worker model | Pull (long-poll) | No message broker needed; workers are stateless |
| Task isolation | Process boundary | Engine doesn't import task code; SDK handles dispatch |
| Workflow definition | Code (Python) | No YAML/DSL; workflows are just functions |

---

## What v1 Adds (after v0 ships)

In priority order, based on what real users hit first:

1. **Gate** — `workflow.wait_for_approval()`, one-liner human-in-the-loop
2. **Events** — webhook triggers, cron schedules
3. **Channels** — inter-workflow messaging
4. **PostgreSQL** — swap SQLite for prod scale
5. **Web UI** — single-file, read-only workflow inspector

Don't build these until v0 has users.
