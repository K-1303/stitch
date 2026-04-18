# Stitch: AI Agent Orchestration Engine

## One-Liner
Single-binary, open-source orchestration for durable AI agent workflows—no distributed system required.

## The Problem
**Temporal is too heavy for AI teams:**
- Requires 3+ services + config before writing logic
- Strict determinism conflicts with LLM calls, random IDs, system time
- Large mental model (Workflows, Activities, Workers, Task Queues, Signals, Queries, Schedules)
- Alternatives (Prefect, Airflow, LangGraph) don't solve for durable execution + agent messaging + human-in-the-loop

## Vision
What Temporal would look like if designed for AI agent workflows instead of microservice orchestration.

**Non-negotiables:**
- Zero external dependencies (one binary, embedded SQLite, <5 min setup)
- No determinism tax (agents call LLMs, generate IDs, read time—engine records outputs)
- Human-in-the-loop as a first-class primitive (one line of code, not custom webhooks)

## Five Core Primitives (v1)
| Primitive | Purpose |
|-----------|---------|
| **Task** | Atomic unit, retried until success/policy, input/output persisted |
| **Workflow** | Durable sequence/graph of Tasks, survives restarts, parallel branches |
| **Event** | Webhooks, cron, cross-workflow signals (no external broker) |
| **Channel** | Named mailbox—messages, request-reply, state reads between agents |
| **Gate** | Human approval point; auto-generates callback URL, timeout, audit log |

## Architecture
- **Engine:** Go, stateless (state in persistence store)
- **Persistence:** SQLite (dev), PostgreSQL (prod) — 3 tables: workflows, tasks, events
- **SDKs:** Python, Go (v1); others post-launch
- **Interface:** REST API + single-file Web UI

## Roadmap (16 weeks)
| Phase | Weeks | Deliverables |
|-------|-------|--------------|
| 0 | 1–4 | Engine core, Tasks, sequential Workflows, Python SDK, CLI |
| 1 | 5–8 | Channels, Events, webhooks, Go SDK, Web UI |
| 2 | 9–12 | Gate, PostgreSQL, cron triggers, Prometheus metrics |
| 3 | 13–16 | Worker scaling, multi-node, auth, WebSocket UI, public alpha |

## Explicit Non-Features (v1)
- Multi-language SDKs (Python + Go only; community post-v1)
- Workflow versioning (output-recording model eliminates the problem)
- Visual workflow builder (workflows are code)
- Secret management (use env vars + external manager)
- ML/data lineage (Dagster/ZenML own this)

## Success Metrics
✓ First workflow in <10 min from cold start  
✓ Zero external services for dev  
✓ Engine <5K lines of Go  
✓ 1K+ GitHub stars in 6 months  
✓ 20+ production teams by Phase 3  

## License
Apache 2.0. No cloud-only features, usage gates, or telemetry. Managed hosting only if commercial path pursued.
