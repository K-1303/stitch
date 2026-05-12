# Stitch

**A minimal, durable workflow execution engine.** Define tasks as Python functions, chain them into workflows, and let Stitch handle retries, persistence, and crash recovery.

![Stitch Overview](stitch_overview.png)

## Why Stitch?

You're building a multi-step process — charge a card, create a shipment, send an email. What happens when step 2 fails? What if your server crashes between steps? Stitch solves this:

- **Durable execution** — every task's input/output is persisted to SQLite. Crash and restart? Picks up where it left off.
- **Automatic retries** — failed tasks are retried with exponential backoff (5s → 30s → fail).
- **Graceful shutdown** — SIGINT/SIGTERM drains in-flight tasks before exit, on both engine and workers.
- **Structured logging** — JSON logs with workflow/task IDs for every lifecycle event.
- **Simple API** — decorate Python functions with `@task` and `@workflow`. No YAML, no DSL, no infrastructure.

## Install

```bash
# Engine (Go)
go build -o stitch ./cmd/stitch

# SDK (Python)
pip install stitch-sdk
```

## Quickstart

### 1. Start the engine

```bash
./stitch server start
# → {"level":"INFO","msg":"stitch listening","addr":":8080"}
```

### 2. Write a workflow

```python
import stitch

@stitch.task
def charge_payment(order_id, amount):
    return {"txn_id": "txn_123"}

@stitch.task
def send_email(email, order_id):
    return {"sent": True}

@stitch.workflow
def process_order(input):
    charge_payment(order_id=input["order_id"], amount=input["amount"])
    send_email(email=input["email"], order_id=input["order_id"])
```

### 3. Run it

```python
client = stitch.Client("http://localhost:8080")
result = client.run(process_order, input={
    "order_id": "ORD-001",
    "amount": 9897,
    "email": "user@example.com",
}).wait()

print(result.status)  # → "completed"
```

### 4. Start a worker (separate process)

```python
worker = stitch.Worker(client, tasks=[charge_payment, send_email])
worker.start()  # blocks, polls for tasks, executes them
```

## CLI

```
stitch server start          Start the engine on :8080
stitch workflow list         List all workflows
stitch workflow get <id>     Show a workflow by ID
```

## How It Works

1. **You submit a workflow** — the SDK dry-runs your `@workflow` function to discover the task list, sends it to the engine
2. **Engine persists everything** — workflow + tasks stored in SQLite with status `pending`
3. **Workers claim tasks** — poll the engine, atomically claim a `pending` task, execute your Python function, report success/failure
4. **Engine handles failures** — retries with backoff, marks workflow `completed` or `failed`

## Examples

- [`sdk/python/example.py`](sdk/python/example.py) — 3-step order processing (payment → shipment → email)
- [`examples/ai_agent.py`](examples/ai_agent.py) — AI content pipeline with simulated LLM rate-limit retries

## Tech Stack

| Component | Choice |
|-----------|--------|
| Engine | Go, `net/http` (stdlib), zero external dependencies |
| Database | SQLite via `modernc.org/sqlite` (pure Go, WAL mode) |
| SDK | Python, `httpx` — `pip install stitch-sdk` |
| Workers | Pull-based (long-poll, no message broker) |
| Logging | Structured JSON via `log/slog` (stdlib) |

## Docs

- [Architecture](ARCHITECTURE.md) — data model, state machine, scheduler, SDK internals, design decisions