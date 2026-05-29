# Stitch — Architecture

- **Core Identity**: Lightweight, language-agnostic workflow engine.
- **Primary Purpose**: Orchestrate directed acyclic graphs (DAGs) of tasks with high reliability.
- **Key Capabilities**: Built-in retries, timeouts, dependency resolution, and state persistence.

## 1. System Architecture

### 1.1 Engine Backend (Go)
- **Role**: Maintains execution state and orchestrates the scheduler loop.
- **Location**: `cmd/stitch/main.go`, `internal/`
- **Sub-components**:
  - **API Layer (`internal/api`)**:
    - `POST /v1/workflows`: Ingests DAGs (Workflow + Tasks) transactionally.
    - `POST /v1/workers/poll`: Handles long-polling for workers to claim `pending` tasks.
    - `POST /v1/tasks/{id}/complete`: Records task success and output data.
    - `POST /v1/tasks/{id}/fail`: Records task failures and manages exponential backoff delays.
    - `POST /v1/admin/api-keys`: Generates new API keys securely.
    - `GET /v1/admin/api-keys`: Lists API keys for a given tenant.
    - `DELETE /v1/admin/api-keys/{id}`: Revokes an API key.
    - `AuthMiddleware`: Enforces `Authorization: Bearer <key>` using SHA-256 hashed database lookups.
  - **Scheduler Loop (`internal/engine`)**:
    - Background goroutine ticking every 1 second.
    - Checks `running` workflows to see if all tasks are `completed`.
    - Aggregates task outputs into a consolidated workflow JSON output.
    - Detects workflow timeouts or unrecoverable task failures, transitioning workflows to `failed`.
  - **Store Layer (`internal/store`)**:
    - Persistence layer supporting SQLite (for easy local embedding) and PostgreSQL (for production).
    - Abstracts SQL driver dialects (e.g., query string rebinding `?` vs `$1`).
    - Uses strict database transactions for workflow creation.

### 1.2 Python SDK (`sdk/python`)
- **Role**: Developer interface and worker runtime environment.
- **Sub-components**:
  - **Decorators (`@workflow`, `@task`)**:
    - Use metaprogramming to trace execution locally.
    - Do not execute tasks during workflow submission; instead, they record inputs and `TaskOutputRef` dependencies.
    - Generates the final DAG JSON payload submitted to the Engine API.
  - **Client (`Client`)**:
    - Connects to Stitch Cloud automatically when an `api_key` is provided (Production).
    - Or auto-starts an `EmbeddedServer` subprocess locally on a free port (Local Dev Mode).
  - **Worker (`Worker`)**:
    - Implements the long-polling loop against the Engine API.
    - Maps incoming task names to local registered Python functions.
    - Executes Python code and posts success or failure results back to the engine.
    - Supports graceful shutdown on `SIGINT`/`SIGTERM`.

## 2. Data Models

- **`workflows`**:
  - **Fields**: `id`, `name`, `tenant_id`, `input`, `output`, `status`, `error`, `timeout_sec`, `created_at`.
  - **Purpose**: Tracks top-level execution container and aggregated task outputs.
- **`tasks`**:
  - **Fields**: `id`, `workflow_id`, `name`, `tenant_id`, `status`, `attempt`, `max_attempts`, `input`, `output`, `depends_on`, `pending_deps`, `scheduled_at`.
  - **Purpose**: Tracks individual function steps, retry logic, and uses an O(1) integer counter (`pending_deps`) for lightning-fast inter-task dependency resolution.
- **`api_keys`**:
  - **Fields**: `id`, `key_hash`, `tenant_id`, `name`.
  - **Purpose**: Facilitates multi-tenant isolation via SHA-256 hashed keys.

## 3. State Machines

### 3.1 Workflow Status Lifecycle
- `pending`: DAG is saved, tasks have not started.
- `running`: Engine has begun processing tasks (at least one task claimed).
- `completed`: All tasks in the DAG finished successfully.
- `failed`: Task exhausted max retries, or workflow exceeded `timeout_sec`.

### 3.2 Task Status Lifecycle
- `pending`: Waiting for `pending_deps` counter to reach `0` (upstream tasks to complete).
- `running`: Claimed by a Python Worker via long-polling.
- `completed`: Worker reported success and returned output data.
- `failed`: Worker reported failure. Reverts to `pending` with a future `scheduled_at` timestamp if `attempt < max_attempts` (exponential backoff).

## 4. Multi-Tenancy & Authentication

- **Production Mode**: 
  - Engine started with `--admin-key` or `STITCH_ADMIN_KEY`.
  - All endpoints (except `/v1/health`) strictly enforce Bearer token authentication.
  - Workflows and tasks are heavily isolated via `tenant_id`.
- **Local Dev Mode**: 
  - Engine started without an admin key.
  - Authentication middleware bypassed entirely.
  - Automatically injects an empty `tenant_id` for friction-free local execution.
