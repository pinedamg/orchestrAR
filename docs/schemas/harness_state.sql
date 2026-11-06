-- Deterministic SQLite DDL compiled from docs/schemas/harness_state.dbml
-- Harness State Architecture (SQLite WAL Engine)

PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS sessions (
  session_id TEXT PRIMARY KEY NOT NULL,
  created_at REAL NOT NULL,
  status TEXT NOT NULL DEFAULT 'active',
  metadata_json TEXT
);

CREATE TABLE IF NOT EXISTS checkpoints (
  checkpoint_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  step_index INTEGER NOT NULL,
  agent_role TEXT NOT NULL,
  state_json TEXT NOT NULL,
  created_at REAL NOT NULL,
  FOREIGN KEY (session_id) REFERENCES sessions (session_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_checkpoints_session
  ON checkpoints (session_id, step_index);

CREATE TABLE IF NOT EXISTS subagent_locks (
  conversation_id TEXT PRIMARY KEY NOT NULL,
  role TEXT NOT NULL,
  parent_id TEXT,
  status TEXT NOT NULL DEFAULT 'pending',
  timestamp REAL NOT NULL,
  expires_at REAL NOT NULL,
  metadata_json TEXT
);

CREATE INDEX IF NOT EXISTS idx_locks_expiry
  ON subagent_locks (expires_at);

CREATE TABLE IF NOT EXISTS tool_invocations (
  invocation_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT,
  tool_name TEXT NOT NULL,
  args_hash TEXT,
  risk_tier TEXT NOT NULL,
  decision TEXT NOT NULL,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tool_inv_session
  ON tool_invocations (session_id, tool_name, created_at);

CREATE INDEX IF NOT EXISTS idx_tool_inv_breaker
  ON tool_invocations (session_id, tool_name, args_hash, created_at);

CREATE TABLE IF NOT EXISTS hitl_approvals (
  token TEXT PRIMARY KEY NOT NULL,
  command_hash TEXT NOT NULL,
  approved_by TEXT NOT NULL DEFAULT 'user',
  approver TEXT NOT NULL DEFAULT 'operator-hitl',
  created_at REAL NOT NULL,
  expires_at REAL NOT NULL DEFAULT 0.0,
  consumed_at REAL
);

CREATE INDEX IF NOT EXISTS idx_hitl_approvals_lookup
  ON hitl_approvals (command_hash, consumed_at);

CREATE TABLE IF NOT EXISTS agent_spans (
  span_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT,
  parent_role TEXT,
  agent_role TEXT,
  status TEXT DEFAULT 'running',
  prompt_preview TEXT,
  response_preview TEXT,
  est_tokens INTEGER DEFAULT 0,
  duration_ms REAL DEFAULT 0.0,
  started_at REAL NOT NULL,
  updated_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_spans_session
  ON agent_spans (session_id, started_at);

CREATE TABLE IF NOT EXISTS error_patterns (
  id TEXT PRIMARY KEY NOT NULL,
  signature TEXT NOT NULL,
  project TEXT DEFAULT 'global',
  root_cause TEXT,
  resolution TEXT,
  verified INTEGER DEFAULT 0,
  last_seen TEXT,
  pinned INTEGER DEFAULT 0
);
