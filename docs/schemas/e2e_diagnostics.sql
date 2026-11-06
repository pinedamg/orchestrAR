-- DDL generated deterministically from docs/schemas/e2e_diagnostics.dbml

CREATE TYPE verdict_status AS ENUM (
  'PASS',
  'WARN',
  'FAIL',
  'BLOCKED'
);

CREATE TYPE verdict_severity AS ENUM (
  'NONE',
  'LOW',
  'MEDIUM',
  'HIGH',
  'CRITICAL'
);

CREATE TYPE circuit_state AS ENUM (
  'CLOSED',
  'HALF_OPEN',
  'OPEN',
  'FORCED_OPEN'
);

CREATE TYPE hypothesis_status AS ENUM (
  'PENDING',
  'APPLIED',
  'VERIFIED_SUCCESS',
  'FAILED'
);

CREATE TYPE escalation_status AS ENUM (
  'NONE',
  'PENDING_HUMAN_APPROVAL',
  'ESCALATED_TO_HUMAN',
  'RESOLVED',
  'ABORTED'
);

CREATE TABLE auto_heal_cycles (
  id VARCHAR(36) PRIMARY KEY,
  session_id VARCHAR(128) NOT NULL,
  circuit_state circuit_state NOT NULL DEFAULT 'CLOSED',
  current_attempt INT NOT NULL DEFAULT 0,
  max_attempts INT NOT NULL DEFAULT 3,
  current_turn INT NOT NULL DEFAULT 0,
  max_turns INT NOT NULL DEFAULT 10,
  is_escalated BOOLEAN NOT NULL DEFAULT FALSE,
  escalation_status escalation_status NOT NULL DEFAULT 'NONE',
  escalation_reason TEXT,
  escalated_at TIMESTAMP,
  created_at TIMESTAMP NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE diagnostic_runs (
  id VARCHAR(36) PRIMARY KEY,
  session_id VARCHAR(128) NOT NULL,
  cycle_id VARCHAR(36) REFERENCES auto_heal_cycles (id) ON DELETE SET NULL,
  target_url TEXT NOT NULL,
  status verdict_status NOT NULL,
  severity verdict_severity NOT NULL,
  summary TEXT NOT NULL,
  primary_root_cause TEXT,
  recommended_action TEXT,
  preflight_status_code INT NOT NULL,
  preflight_reachable BOOLEAN NOT NULL DEFAULT TRUE,
  preflight_dns_ms DOUBLE PRECISION DEFAULT 0,
  preflight_ssl_valid BOOLEAN DEFAULT TRUE,
  visual_screenshot_path TEXT,
  visual_layout_shift BOOLEAN DEFAULT FALSE,
  network_total_requests INT DEFAULT 0,
  network_duration_ms DOUBLE PRECISION DEFAULT 0,
  created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE network_issues (
  id BIGSERIAL PRIMARY KEY,
  diagnostic_run_id VARCHAR(36) NOT NULL REFERENCES diagnostic_runs (id) ON DELETE CASCADE,
  issue_type VARCHAR(32) NOT NULL,
  url TEXT NOT NULL,
  method VARCHAR(16),
  status_code INT,
  error_message TEXT,
  created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE console_logs (
  id BIGSERIAL PRIMARY KEY,
  diagnostic_run_id VARCHAR(36) NOT NULL REFERENCES diagnostic_runs (id) ON DELETE CASCADE,
  level VARCHAR(16) NOT NULL,
  text TEXT NOT NULL,
  source_url TEXT,
  line_number INT,
  stack_trace TEXT,
  emitted_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE hypotheses (
  id BIGSERIAL PRIMARY KEY,
  cycle_id VARCHAR(36) NOT NULL REFERENCES auto_heal_cycles (id) ON DELETE CASCADE,
  attempt_number INT NOT NULL,
  hypothesis_text TEXT NOT NULL,
  root_cause_category VARCHAR(64),
  proposed_fix TEXT NOT NULL,
  status hypothesis_status NOT NULL DEFAULT 'PENDING',
  diagnostics_run_id VARCHAR(36) REFERENCES diagnostic_runs (id) ON DELETE SET NULL,
  failure_reason TEXT,
  tested_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_diag_runs_session ON diagnostic_runs (session_id);
CREATE INDEX idx_diag_runs_cycle ON diagnostic_runs (cycle_id);
CREATE INDEX idx_diag_runs_created ON diagnostic_runs (created_at);
CREATE INDEX idx_net_issues_diag_run ON network_issues (diagnostic_run_id);
CREATE INDEX idx_console_logs_diag_run_lvl ON console_logs (diagnostic_run_id, level);
CREATE INDEX idx_auto_heal_session_state ON auto_heal_cycles (session_id, circuit_state);
CREATE INDEX idx_hypotheses_cycle_attempt ON hypotheses (cycle_id, attempt_number);
