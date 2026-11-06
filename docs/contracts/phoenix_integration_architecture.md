# Architecture Contract: Arize Phoenix Integration and Observability

Technical specification of the Arize Phoenix integration as an industrial-grade observability platform for traces, errors, and auto-healing of orchestrAR subagents.

```mermaid
sequenceDiagram
    autonumber
    participant Sub as Subagent / Worker
    participant Hook as Pre/Post Tool Hook (<15ms)
    participant DB as SQLite WAL (harness_telemetry.db)
    participant Sync as Background Syncer (phoenix_exporter.py)
    participant Phoenix as Arize Phoenix (localhost:6006)
    participant User as Operator / Phoenix UI

    Sub->>Hook: Tool / Message invocation
    Hook->>DB: INSERT tool_executions / agent_messages
    Hook-->>Sub: Immediate return (<15ms, $0 tokens)
    
    opt Auto-Healing Triggered (L1/L2)
        Sub->>DB: INSERT auto_heal_events (tier, signature, status)
    end

    loop Asynchronous Sync (Cron / Daemon / Make)
        Sync->>DB: SELECT unexported rows (watermark checkpoint)
        Sync->>Sync: Map to OpenInference (AGENT, TOOL, CHAIN)
        Sync->>Phoenix: POST /v1/traces (OTLP HTTP protobuf/json)
        Phoenix-->>Sync: 200 OK (Spans ingested)
        Sync->>DB: UPDATE telemetry_sync_state (watermark updated)
    end

    User->>Phoenix: View traces and filter by healing.tier in the UI
```

---

## 1. Requirements and Package Dependencies

The solution runs locally (self-hosted), guaranteeing data sovereignty and zero token cost ($0).

| Package | Minimum Version | Role in the Architecture |
| :--- | :--- | :--- |
| `arize-phoenix` | `>= 4.0.0` | Observability server and interactive UI at `localhost:6006` |
| `openinference-semantic-conventions` | `>= 0.1.12` | Canonical attribute definitions for AI spans (AGENT, TOOL, CHAIN) |
| `opentelemetry-api` | `>= 1.26.0` | Abstract OpenTelemetry instrumentation interfaces |
| `opentelemetry-sdk` | `>= 1.26.0` | OpenTelemetry SDK for span assembly and processing |
| `opentelemetry-exporter-otlp-proto-http` | `>= 1.26.0` | OTLP exporter over HTTP to the `/v1/traces` |

### Installation in a Virtual Environment
```bash
pip install "arize-phoenix>=4.0.0" \
            "openinference-semantic-conventions>=0.1.12" \
            "opentelemetry-api>=1.26.0" \
            "opentelemetry-sdk>=1.26.0" \
            "opentelemetry-exporter-otlp-proto-http>=1.26.0"
```

---

## 2. Decoupled Export Architecture

To preserve the strict performance rule:
- **Synchronous Critical Path (<15ms, $0 tokens)**: Local hooks (`tool_telemetry_gate.py`, `subagent_lifecycle_gate.py`, `auto_heal.py`) ONLY write to SQLite in WAL mode (`PRAGMA synchronous=NORMAL;`). They never perform network calls or blocking OTel processing.
- **Decoupled Asynchronous Path**: The `scripts/phoenix_exporter.py` script reads increments from `harness_telemetry.db`, using the `telemetry_sync_state` table as the watermark control.

### Syncer Specification (`scripts/phoenix_exporter.py`)
1. **One-Shot Mode (`--once`)**: Processes pending events and exits (exit code 0).
2. **Daemon Mode (`--daemon --interval 5`)**: Runs a continuous loop, sleeping $N$ seconds between syncs.
3. **Transaction Handling**: Each successfully exported batch updates `last_synced_rowid` and `total_exported_count` within a single SQLite transaction to avoid duplicate spans.
4. **OTel Idempotency**: `trace_id` and `span_id` are derived deterministically from the unique identifiers (`execution_id`, `event_id`, `message_id`).

---

## 3. Makefile Target Specification

To orchestrate the Arize Phoenix lifecycle and trace synchronization, the following standard targets are defined in the repository Makefile:

```makefile
PHOENIX_PORT ?= 6006
PHOENIX_LOG := $(HOME)/.agents/run/phoenix.log
PHOENIX_PID := $(HOME)/.agents/run/phoenix.pid
SYNC_PID := $(HOME)/.agents/run/phoenix_sync.pid

.PHONY: phoenix-start phoenix-stop phoenix-status phoenix-sync phoenix-daemon

phoenix-start:
	@echo "==> Starting Arize Phoenix at http://localhost:$(PHOENIX_PORT) ..."
	@mkdir -p $(HOME)/.agents/run
	@if lsof -Pi :$(PHOENIX_PORT) -sTCP:LISTEN -t >/dev/null ; then \
		echo "Arize Phoenix is already running on port $(PHOENIX_PORT)."; \
	else \
		nohup $(PYTHON) -m phoenix.server.main serve --port $(PHOENIX_PORT) > $(PHOENIX_LOG) 2>&1 & \
		echo $$! > $(PHOENIX_PID); \
		echo "Phoenix started with PID $$(cat $(PHOENIX_PID)). UI available at http://localhost:$(PHOENIX_PORT)"; \
	fi

phoenix-stop:
	@echo "==> Stopping Arize Phoenix and background syncers..."
	@if [ -f $(PHOENIX_PID) ]; then \
		kill -15 $$(cat $(PHOENIX_PID)) 2>/dev/null || true; \
		rm -f $(PHOENIX_PID); \
		echo "Phoenix server stopped."; \
	fi
	@if [ -f $(SYNC_PID) ]; then \
		kill -15 $$(cat $(SYNC_PID)) 2>/dev/null || true; \
		rm -f $(SYNC_PID); \
		echo "Sync daemon stopped."; \
	fi

phoenix-status:
	@echo "==> Arize Phoenix and Telemetry status:"
	@curl -s -o /dev/null -w "Phoenix HTTP Status: %{http_code}\n" http://localhost:$(PHOENIX_PORT)/ || echo "Phoenix is not responding at localhost:$(PHOENIX_PORT)"
	@if [ -f $(PHOENIX_PID) ] && ps -p $$(cat $(PHOENIX_PID)) > /dev/null; then \
		echo "Phoenix Daemon: ACTIVE (PID $$(cat $(PHOENIX_PID)))"; \
	else \
		echo "Phoenix Daemon: INACTIVE"; \
	fi
	@if [ -f $(SYNC_PID) ] && ps -p $$(cat $(SYNC_PID)) > /dev/null; then \
		echo "Sync Exporter: ACTIVE (PID $$(cat $(SYNC_PID)))"; \
	else \
		echo "Sync Exporter: INACTIVE"; \
	fi

phoenix-sync:
	@echo "==> Running incremental sync to Phoenix..."
	@$(PYTHON) scripts/phoenix_exporter.py --once

phoenix-daemon:
	@echo "==> Starting asynchronous sync daemon..."
	@mkdir -p $(HOME)/.agents/run
	@nohup $(PYTHON) scripts/phoenix_exporter.py --daemon --interval 3 > $(HOME)/.agents/run/phoenix_sync.log 2>&1 & \
		echo $$! > $(SYNC_PID); \
		echo "Sync exporter running with PID $$(cat $(SYNC_PID))."
```

---

## 4. Disconnection Resilience Strategy

If the Phoenix server is not running or port 6006 is unreachable:
1. Local hooks **suffer no impact** or latency degradation.
2. Events continue to accumulate safely in `harness_telemetry.db`.
3. `phoenix_exporter.py` detects the connection failure (`ConnectionRefusedError`), records the warning in `telemetry_sync_state.last_error`, and retries with exponential backoff without losing events or advancing the watermark.
4. When Phoenix starts (`make phoenix-start`), the exporter drains the accumulated backlog in transactional batches of 100 records.
