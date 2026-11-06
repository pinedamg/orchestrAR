-- Deterministic SQLite DDL compiled from docs/schemas/phoenix_observability.dbml
-- Arize Phoenix Bridge & Auto-Healing Telemetry Bus (harness_telemetry.db)

PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS auto_heal_events (
  event_id TEXT PRIMARY KEY NOT NULL,
  session_id TEXT NOT NULL,
  tool_execution_id TEXT,
  tier TEXT NOT NULL,
  tool_name TEXT NOT NULL,
  error_type TEXT NOT NULL,
  error_signature TEXT NOT NULL,
  pattern_id TEXT,
  hypothesis_text TEXT,
  action_applied TEXT NOT NULL,
  status TEXT NOT NULL,
  retry_count INTEGER NOT NULL DEFAULT 1,
  duration_ms REAL NOT NULL DEFAULT 0.0,
  created_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_auto_heal_session
  ON auto_heal_events (session_id, created_at);

CREATE INDEX IF NOT EXISTS idx_auto_heal_tier_status
  ON auto_heal_events (tier, status);

CREATE INDEX IF NOT EXISTS idx_auto_heal_signature
  ON auto_heal_events (error_signature);

CREATE TABLE IF NOT EXISTS telemetry_sync_state (
  source_table TEXT PRIMARY KEY NOT NULL,
  last_synced_rowid INTEGER NOT NULL DEFAULT 0,
  last_synced_at REAL NOT NULL,
  total_exported_count INTEGER NOT NULL DEFAULT 0,
  export_status TEXT NOT NULL DEFAULT 'idle',
  last_error TEXT
);

CREATE INDEX IF NOT EXISTS idx_sync_source
  ON telemetry_sync_state (source_table);

CREATE TABLE IF NOT EXISTS phoenix_span_mappings (
  span_id TEXT PRIMARY KEY NOT NULL,
  trace_id TEXT NOT NULL,
  parent_span_id TEXT,
  entity_type TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  span_kind TEXT NOT NULL,
  synced_at REAL NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_span_mapping_trace
  ON phoenix_span_mappings (trace_id, span_id);

CREATE INDEX IF NOT EXISTS idx_span_mapping_entity
  ON phoenix_span_mappings (entity_type, entity_id);
