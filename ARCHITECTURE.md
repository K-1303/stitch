# Stitch — Architecture

## Data Model
- **`workflows`**: Tracks overall execution (`id`, `status`, `input`, `output`, `tenant_id`).
- **`tasks`**: Tracks individual function steps (`workflow_id`, `status`, `attempt`, `max_attempts`, `tenant_id`).
- **`api_keys`**: Stores SHA-256 `key_hash` for authentication.

Supports SQLite (embedded) and PostgreSQL. Schema auto-migrated via `embed.FS`.

## State Machine
- **Workflow**: `pending` → `running` → `completed` or `failed` (timeout/permanent task failure).
- **Task**: `pending` → `running` → `completed` or `failed` (exhausts `max_attempts`).

## Components
### 1. Engine (`cmd/stitch`)
Go-based HTTP server managing the database and execution loop.
- **API (`internal/api`)**: Handles `POST /v1/workflows` (creation) and `/v1/workers/poll` (task claiming via long-polling).
- **Scheduler (`internal/engine`)**: Background goroutine that checks running workflows and aggregates completed task outputs, or marks them failed on timeout.
- **Auth**: Middleware injects `tenant_id` from `Authorization: Bearer` headers. Bypassed in local mode.

### 2. Python SDK (`sdk/python`)
- **Client**: Submits workflows and polls for completion. Can auto-launch an embedded engine subprocess for zero-config local development.
- **Recording Context**: `@workflow` intercepts `@task` calls during submission to build a DAG of tasks without executing them.
- **Worker**: Long-polls the engine for `pending` tasks, executes the mapped Python function, and posts the result back.
