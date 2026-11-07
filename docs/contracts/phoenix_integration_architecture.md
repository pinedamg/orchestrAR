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
1. **Drain Mode (`--drain`)**: Processes pending telemetry and lifecycle events and exits (exit code 0).
2. **Daemon Mode (`--daemon --interval 5`)**: Runs a continuous loop, sleeping $N$ seconds between sync passes.
3. **Span Reconciliation (300s Cycle)**: In daemon mode, triggers a span reconciliation check every 300 seconds (`RECONCILE_INTERVAL_SECONDS = 300.0`, configurable via `--reconcile-interval`). Reconciles stale open spans exceeding `STALE_MAX_AGE_HOURS = 6.0` by marking them `abandoned`, stamping their final durations, and backfilling missing durations for terminal spans in `harness.db`.
4. **Full Historical Resync (`--full-resync`)**: Resets all watermarks to zero and replays complete telemetry and agent span history into Phoenix idempotently.
5. **Transaction Handling**: Each successfully exported batch updates watermark tracking records in `telemetry_sync_state` within SQLite to prevent duplicate spans.
6. **OTel Idempotency**: `trace_id` and `span_id` are derived deterministically from unique execution and session identifiers.

---

## 3. Persistent Database Architecture

Arize Phoenix is backed by a local, persistent SQLite database located at:
`~/.agents/run/phoenix.db`

Configured via the environment variable:
`PHOENIX_SQL_DATABASE_URL="sqlite:///$HOME/.agents/run/phoenix.db"`

This ensures that:
- Traces and evaluation spans survive daemon and server restarts.
- Data sovereignty is maintained with 100% offline, local persistence.
- Zero token costs or cloud dependencies are incurred for trace storage.

---

## 4. Makefile Target Specification

To orchestrate the Arize Phoenix lifecycle, trace synchronization, and resync operations, the following targets are defined in the repository Makefile:

```makefile
PHOENIX_PORT ?= 6006
PHOENIX_DB ?= $(HOME)/.agents/run/phoenix.db
STATE_DB ?= $(HOME)/.agents/run/harness.db

.PHONY: phoenix phoenix-stop phoenix-install phoenix-start phoenix-sync phoenix-resync

phoenix:
	@echo "==> Starting Arize Phoenix and Live Daemon Exporter..."
	@nohup $(PYTHON) scripts/phoenix_exporter.py --server --port $(PHOENIX_PORT) --phoenix-db $(PHOENIX_DB) ...
	@nohup $(PYTHON) scripts/phoenix_exporter.py --daemon --state-db-path $(STATE_DB) ...

phoenix-sync:
	@echo "==> Draining pending telemetry traces to Phoenix..."
	@$(PYTHON) scripts/phoenix_exporter.py --drain --state-db-path $(STATE_DB)

phoenix-resync:
	@echo "==> Resetting Phoenix watermarks and re-exporting full history..."
	@$(PYTHON) scripts/phoenix_exporter.py --full-resync --state-db-path $(STATE_DB) --batch-size 200

phoenix-stop:
	@echo "==> Stopping Arize Phoenix and Live Daemon Exporter..."
	@pkill -f "phoenix_exporter\.py.*--daemon" || true
	@pkill -f "phoenix_exporter\.py.*--server" || true
```

---

## 5. Disconnection Resilience Strategy

If the Phoenix server is not running or port 6006 is unreachable:
1. Local hooks **suffer no impact** or latency degradation (<15ms critical path).
2. Events continue to accumulate safely in `harness_telemetry.db` and `harness.db`.
3. `phoenix_exporter.py` detects connection failures (`URLError` / `ConnectionRefusedError`), records warnings in telemetry, and pauses watermark advancement.
4. When Phoenix starts (`make phoenix`), the exporter drains the backlog in transactional batches.
5. In case of state divergence or corrupted watermarks, `make phoenix-resync` can be executed at any time to replay the entire trace timeline idempotently.
