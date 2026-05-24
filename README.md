# Stitch

**A minimal, durable workflow execution engine.** Define tasks as Python functions, chain them into workflows, and let Stitch handle retries, persistence, and crash recovery.

## Install

```bash
pip install stitch-eng-sdk
```

## Quickstart

```python
import stitch
import threading

@stitch.task(max_attempts=5)
def charge_payment(order_id, amount):
    return {"txn_id": "txn_123"}

@stitch.workflow
def process_order(input):
    charge_payment(order_id=input["order_id"], amount=input["amount"])

client = stitch.Client()  # auto-starts the embedded engine
worker = stitch.Worker(client, tasks=[charge_payment])
threading.Thread(target=worker.start, daemon=True).start()

result = client.run(process_order, input={"order_id": "ORD-1", "amount": 100}).wait()
print(result.status)  # → "completed"
client.close()
```

## Features

- **Durable execution:** State persists to SQLite or PostgreSQL.
- **Automatic retries:** Failed tasks retry with exponential backoff.
- **O(1) Dependency tracking:** Lightning-fast polling using integer-based dependency counters.
- **Zero-config local dev:** Embedded Go server runs automatically.
- **Multi-tenant API auth:** SHA-256 hashed API keys and `tenant_id` isolation.

## Server & Authentication

Run the server explicitly for production:
```bash
STITCH_ADMIN_KEY=sk_mysecret STITCH_DB=postgres://user:pass@host/stitch stitch server start
```

Create API keys for tenants:
```bash
curl -H "Authorization: Bearer sk_mysecret" http://localhost:8080/v1/admin/api-keys \
     -X POST -d '{"tenant_id": "acme", "name": "prod"}'
```

Connect the SDK remotely:
```python
client = stitch.Client("https://stitch.myco.com", api_key="sk_abc123")
```