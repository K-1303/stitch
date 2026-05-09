# Stitch

**A minimal, durable workflow execution engine.** Define tasks as Python functions, chain them into workflows, and let Stitch handle retries, persistence, and crash recovery.

![Stitch Overview](stitch_overview.png)

## Why Stitch?

You're building a multi-step process — charge a card, create a shipment, send an email. What happens when step 2 fails? What if your server crashes between steps? Stitch solves this:

- **Durable execution** — every task's input/output is persisted to SQLite. Crash and restart? Picks up where it left off.
- **Automatic retries** — failed tasks are retried with exponential backoff (5s → 30s → fail).
- **Simple API** — decorate Python functions with `@task` and `@workflow`. No YAML, no DSL, no infrastructure.

## Quickstart

### 1. Start the engine

```bash
go build -o stitch ./cmd/stitch
./stitch
# → stitch listening on :8080
```

### 2. Write a workflow

```python
import stitch

@stitch.task
def charge_payment(order_id, amount):
    # call Stripe, return transaction ID
    return {"txn_id": "txn_123"}

@stitch.task
def send_email(email, order_id):
    # call SendGrid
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

## How It Works

1. **You submit a workflow** — the SDK dry-runs your `@workflow` function to discover the task list, sends it to the engine
2. **Engine persists everything** — workflow + tasks stored in SQLite with status `pending`
3. **Scheduler activates tasks** — every 1s, moves eligible tasks from `pending` → `running`
4. **Workers execute** — poll the engine for tasks, run your Python functions, report success/failure
5. **Engine handles failures** — retries with backoff, marks workflow `completed` or `failed`

## Project Structure

```
cmd/stitch/main.go         # server entrypoint
internal/
  db/                       # SQLite schema + queries (raw SQL, no ORM)
  api/                      # REST handlers (workflows, workers, tasks)
  engine/                   # scheduler loop
sdk/python/stitch/          # Python SDK (~200 lines)
```

## API

```
POST   /v1/workflows              Create workflow + tasks
GET    /v1/workflows/:id          Get status
POST   /v1/workers/poll           Claim next task (long-poll)
POST   /v1/tasks/:id/complete     Report success
POST   /v1/tasks/:id/fail         Report failure
GET    /v1/health                 Health check
```

## Tech Stack

| Component | Choice |
|-----------|--------|
| Engine | Go, `net/http` (stdlib) |
| Database | SQLite via `modernc.org/sqlite` (pure Go, WAL mode) |
| SDK | Python, `httpx` |
| Workers | Pull-based (long-poll, no message broker) |

## Docs

- [Architecture](ARCHITECTURE.md) — data model, scheduler internals, SDK design