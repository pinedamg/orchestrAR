-- Deterministic SQLite DDL compiled from docs/schemas/agent_observability.dbml
-- Antigravity Orchestrator Telemetry Bus (harness_telemetry.db)

PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS tool_executions (
  execution_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  tool_name TEXT NOT NULL,
  args_hash TEXT NOT NULL,
  args_preview TEXT,
  status TEXT NOT NULL,
  exit_code INTEGER,
  duration_ms REAL NOT NULL DEFAULT 0.0,
  error_type TEXT,
  error_message TEXT,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tool_exec_session
  ON tool_executions (session_id, created_at);

CREATE INDEX IF NOT EXISTS idx_tool_exec_dedup
  ON tool_executions (session_id, tool_name, args_hash, created_at);

CREATE TABLE IF NOT EXISTS agent_messages (
  message_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  sender_role TEXT NOT NULL,
  recipient_id TEXT NOT NULL,
  raw_size_bytes INTEGER NOT NULL,
  sanitized_size_bytes INTEGER NOT NULL,
  emoji_count INTEGER NOT NULL DEFAULT 0,
  validation_status TEXT NOT NULL,
  error_details TEXT,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_msg_sender
  ON agent_messages (session_id, sender_role, created_at);

CREATE INDEX IF NOT EXISTS idx_agent_msg_status
  ON agent_messages (session_id, validation_status);

CREATE TABLE IF NOT EXISTS hitl_escalations (
  escalation_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  subagent_role TEXT NOT NULL,
  question TEXT NOT NULL,
  options_json TEXT NOT NULL,
  target_command_hash TEXT,
  status TEXT NOT NULL DEFAULT 'pending',
  created_at REAL NOT NULL,
  resolved_at REAL,
  latency_seconds REAL
);

CREATE INDEX IF NOT EXISTS idx_hitl_session_status
  ON hitl_escalations (session_id, status);

CREATE INDEX IF NOT EXISTS idx_hitl_target_cmd
  ON hitl_escalations (target_command_hash);

CREATE TABLE IF NOT EXISTS circuit_breaker_events (
  event_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  breaker_type TEXT NOT NULL,
  signature TEXT NOT NULL,
  trigger_count INTEGER NOT NULL DEFAULT 1,
  window_seconds REAL NOT NULL,
  action_taken TEXT NOT NULL,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_circuit_breaker_trip
  ON circuit_breaker_events (session_id, breaker_type, signature, created_at);

CREATE TABLE IF NOT EXISTS dead_letter_spans (
  span_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  failure_code TEXT NOT NULL,
  details_json TEXT NOT NULL,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dead_letter_lookup
  ON dead_letter_spans (session_id, failure_code, created_at);
