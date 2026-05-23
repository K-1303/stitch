# Stitch

**A minimal, durable workflow execution engine.** Define tasks as Python functions, chain them into workflows, and let Stitch handle retries, persistence, and crash recovery.

![Stitch Overview](stitch_overview.png)

## Why Stitch?

You're building a multi-step process — charge a card, create a shipment, send an email. What happens when step 2 fails? What if your server crashes between steps? Stitch solves this:

- **Durable execution** — every task's input/output is persisted to SQLite or PostgreSQL. Crash and restart? Picks up where it left off.
- **Automatic retries** — failed tasks are retried with exponential backoff (5s → 30s → fail).
- **API key authentication** — SHA-256 hashed API keys with `Authorization: Bearer` headers. Enable with `--admin-key` or `STITCH_ADMIN_KEY`.
- **Multi-tenant ready** — `tenant_id` isolation on every table. Share one server across teams; each sees only their own workflows.
- **Graceful shutdown** — SIGINT/SIGTERM drains in-flight tasks before exit, on both engine and workers.
- **Structured logging** — JSON logs with workflow/task IDs for every lifecycle event.
- **Simple API** — decorate Python functions with `@task` and `@workflow`. No YAML, no DSL, no infrastructure.

## Install

```bash
pip install stitch-sdk
```

## Quickstart

### 1. Write a workflow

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

### 2. Run it

```python
import threading

client = stitch.Client()  # auto-starts the engine
worker = stitch.Worker(client, tasks=[charge_payment, send_email])
threading.Thread(target=worker.start, daemon=True).start()

result = client.run(process_order, input={
    "order_id": "ORD-001",
    "amount": 9897,
    "email": "user@example.com",
}).wait()

print(result.status)  # → "completed"
client.close()
```

No server to manage. No infrastructure to set up. Just `pip install` and go.

## Authentication

Stitch supports API key authentication for shared/production deployments. Auth is **opt-in** — local dev mode needs zero configuration.

### Database Backend

By default, Stitch creates a local SQLite database (`stitch.db`). To scale to production, use PostgreSQL:

```bash
stitch server start --db postgres://user:pass@host/stitch
```

### Enable auth

Start the server with an admin key:

```bash
stitch server start --admin-key sk_mysecretkey
# or via environment variable:
STITCH_ADMIN_KEY=sk_mysecretkey stitch server start
```

The admin key is automatically bootstrapped into the database on first startup.

### Create API keys for tenants

```bash
curl -H "Authorization: Bearer sk_mysecretkey" \
     http://localhost:8080/v1/admin/api-keys \
     -X POST -d '{"tenant_id": "acme", "name": "production"}'
# {"key": "sk_...", "id": "key_...", "tenant_id": "acme", "name": "production"}
```

The raw key is returned **once**. Only the SHA-256 hash is stored.

### Connect with auth from the SDK

```python
# Remote server with auth
client = stitch.Client("https://stitch.myco.com", api_key="sk_abc123")

# Local embedded mode — no auth needed
client = stitch.Client()
```

## How It Works

1. **You submit a workflow** — the SDK dry-runs your `@workflow` function to discover the task list, sends it to the engine
2. **Engine atomically persists everything** — workflow + tasks stored in a single transaction with status `pending`
3. **Workers claim tasks** — poll the engine, atomically claim a `pending` task, execute your Python function, report success/failure
4. **Engine handles failures** — retries with backoff, marks workflow `completed` or `failed`

## Examples

- [`examples/ai_agent.py`](examples/ai_agent.py) — AI content pipeline with simulated LLM rate-limit retries

## Tech Stack

| Component | Choice |
|-----------|--------|
| Engine | Go, `net/http` (stdlib), zero external dependencies |
| Database | SQLite (default) or PostgreSQL (`lib/pq`) |
| SDK | Python, `httpx` — `pip install stitch-sdk` |
| Workers | Pull-based (long-poll, no message broker) |
| Logging | Structured JSON via `log/slog` (stdlib) |

## Docs

- [Architecture](ARCHITECTURE.md) — data model, state machine, scheduler, auth middleware, SDK internals, design decisions
- [Roadmap](ROADMAP.md) — multi-tenancy implementation plan and phase-level breakdown