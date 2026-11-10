-- Deterministic SQLite DDL compiled from docs/contracts/hitl_skip_schema.dbml
-- Single Source of Truth: Antigravity Subagent HITL Skip Handling & Telemetry
-- Storage: SQLite 3 with Write-Ahead Logging (WAL)

PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;
PRAGMA foreign_keys = ON;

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

CREATE INDEX IF NOT EXISTS idx_locks_status_role
  ON subagent_locks (status, role);

CREATE INDEX IF NOT EXISTS idx_locks_parent
  ON subagent_locks (parent_id);

CREATE TABLE IF NOT EXISTS hitl_questions (
  question_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  conversation_id TEXT NOT NULL,
  caller_role TEXT NOT NULL DEFAULT 'orchestrar',
  target_subagent_id TEXT,
  question_text TEXT NOT NULL,
  options_json TEXT,
  status TEXT NOT NULL DEFAULT 'pending',
  answer_text TEXT,
  skip_reason TEXT,
  created_at REAL NOT NULL,
  resolved_at REAL,
  FOREIGN KEY (conversation_id) REFERENCES subagent_locks (conversation_id) ON DELETE CASCADE,
  FOREIGN KEY (target_subagent_id) REFERENCES subagent_locks (conversation_id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_hitl_questions_session_status
  ON hitl_questions (session_id, status);

CREATE INDEX IF NOT EXISTS idx_hitl_questions_conv_time
  ON hitl_questions (conversation_id, created_at);

CREATE INDEX IF NOT EXISTS idx_hitl_questions_target
  ON hitl_questions (target_subagent_id, status);

CREATE TABLE IF NOT EXISTS agent_spans (
  span_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT,
  parent_role TEXT,
  agent_role TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'running',
  prompt_preview TEXT,
  response_preview TEXT,
  est_tokens INTEGER NOT NULL DEFAULT 0,
  duration_ms REAL NOT NULL DEFAULT 0.0,
  started_at REAL NOT NULL,
  updated_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_spans_session
  ON agent_spans (session_id, started_at);

CREATE INDEX IF NOT EXISTS idx_spans_status
  ON agent_spans (status, updated_at);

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
