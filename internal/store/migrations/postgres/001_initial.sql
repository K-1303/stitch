-- Initial schema for Stitch workflow engine (PostgreSQL)
-- Uses BIGINT for all timestamp fields (64-bit) to avoid 2038 overflow.

CREATE TABLE IF NOT EXISTS workflows (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  tenant_id   TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL,
  input       TEXT,
  output      TEXT,
  error       TEXT,
  timeout_sec BIGINT NOT NULL DEFAULT 300,
  created_at  BIGINT NOT NULL,
  updated_at  BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
  id           TEXT PRIMARY KEY,
  workflow_id  TEXT NOT NULL REFERENCES workflows(id),
  tenant_id    TEXT NOT NULL DEFAULT '',
  name         TEXT NOT NULL,
  status       TEXT NOT NULL,
  attempt      INTEGER DEFAULT 0,
  max_attempts INTEGER DEFAULT 3,
  input        TEXT,
  output       TEXT,
  error        TEXT,
  depends_on   TEXT NOT NULL DEFAULT '',
  pending_deps BIGINT NOT NULL DEFAULT 0,
  scheduled_at BIGINT,
  created_at   BIGINT NOT NULL,
  updated_at   BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_keys (
  id         TEXT PRIMARY KEY,
  key_hash   TEXT NOT NULL UNIQUE,
  tenant_id  TEXT NOT NULL,
  name       TEXT,
  created_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workflows_status ON workflows(status);
CREATE INDEX IF NOT EXISTS idx_workflows_tenant ON workflows(tenant_id);
CREATE INDEX IF NOT EXISTS idx_workflows_tenant_status ON workflows(tenant_id, status);
CREATE INDEX IF NOT EXISTS idx_tasks_status_scheduled ON tasks(status, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_tasks_workflow_id ON tasks(workflow_id);
CREATE INDEX IF NOT EXISTS idx_tasks_tenant_status ON tasks(tenant_id, status, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys(key_hash);
CREATE INDEX IF NOT EXISTS idx_api_keys_tenant ON api_keys(tenant_id);
