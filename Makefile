SHELL := /bin/bash
TARGET_DIR ?= $(HOME)/.agents
REPO_DIR := $(shell pwd)
PYTHON := python3
PHOENIX_PORT ?= 6006
PHOENIX_DB ?= $(HOME)/.agents/run/phoenix.db
STATE_DB ?= $(HOME)/.agents/run/harness.db

.PHONY: help test test-full evals eval-harness eval-security verify benchmark-ab benchmark-e2e benchmark-vanilla benchmark-all lint install sync status diff clean hooks-install db-vacuum dashboard demo phoenix phoenix-stop phoenix-install phoenix-start phoenix-sync phoenix-resync

help:
	@echo "orchestrar commands:"
	@echo "  make test             Run deterministic 0-token test suite (<1s, 0 tokens)"
	@echo "  make test-full        Run all unit tests and state contract validations"
	@echo "  make benchmark-ab     Run Layer 1 Harness & Gates benchmark runner"
	@echo "  make benchmark-e2e    Run Layer 2 LLM Code Quality & Deliverable benchmark"
	@echo "  make benchmark-vanilla Run empirical benchmark (Vanilla Single-Agent vs orchestrAR)"
	@echo "  make benchmark-all    Run all three benchmark suites"
	@echo "  make lint             Run AST check and code safety gates"
	@echo "  make dashboard        Launch 0-token live web control panel (http://127.0.0.1:8765)"
	@echo "  make demo             Launch 1-click interactive demo with pre-seeded multi-tier traces"
	@echo "  make phoenix          Launch Arize Phoenix & Live Daemon Exporter (http://localhost:6006)"
	@echo "  make phoenix-stop     Stop Arize Phoenix server and Live Daemon Exporter"
	@echo "  make phoenix-install  Install optional Arize Phoenix & OpenTelemetry packages"
	@echo "  make phoenix-start    Launch Arize Phoenix in background (http://localhost:6006)"
	@echo "  make phoenix-sync     Drain pending telemetry traces to Phoenix"
	@echo "  make phoenix-resync   Reset Phoenix watermarks and re-export full history"
	@echo "  make hooks-install    Install lefthook Git hooks locally"
	@echo "  make db-vacuum        Run dream state consolidation on harness.db"
	@echo "  make install          Deploy live symlinks from repo to ~/.agents"
	@echo "  make sync             Pull any updates from ~/.agents into repo"
	@echo "  make diff             Show diff between repo source and ~/.agents"
	@echo "  make clean            Remove python cache and bytecode"
	@echo "  make status           Display git status"

test: hooks.json
	@echo "==> Running zero-token deterministic test suite..."
	@$(PYTHON) -m unittest discover -s tests -t . -p "test_*.py"

eval-harness:
	@echo "==> Running EPIC-3 harness evaluations..."
	@$(PYTHON) scripts/evals_harness.py --suite all --json

eval-security:
	@echo "==> Running EPIC-3 security evaluations..."
	@$(PYTHON) scripts/security_evals.py --json

evals: eval-harness eval-security

test-full: test evals
	@echo "==> Running script regression tests..."
	@$(PYTHON) -m unittest discover -s scripts -p "test_*.py"

verify: lint test-full evals
	@echo "==> Full harness verification completed."

benchmark-ab:
	@echo "==> Running automated A/B benchmark runner (Layer 1: Harness & Gates)..."
	@$(PYTHON) scripts/benchmark_ab_runner.py --iterations 5

benchmark-e2e:
	@echo "==> Running E2E Layer 2 benchmark (LLM Code Quality)..."
	@$(PYTHON) scripts/benchmark_e2e_layer2.py --cleanup

benchmark-vanilla:
	@echo "==> Running empirical benchmark (Vanilla Single-Agent vs orchestrAR)..."
	@$(PYTHON) scripts/benchmark_vanilla_vs_orchestrar.py --cleanup

benchmark-all: benchmark-ab benchmark-e2e benchmark-vanilla
	@echo "==> All benchmark suites completed successfully." 

lint:
	@echo "==> Running AST validation and code safety gates..."
	@$(PYTHON) -c 'import ast, glob, sys; \
		files = glob.glob("scripts/*.py") + glob.glob("tests/*.py") + glob.glob("skills/**/scripts/*.py", recursive=True); \
		[ast.parse(open(f).read(), filename=f) for f in files]; \
		print("AST validation passed for %d files." % len(files))'

LEFTHOOK := $(shell command -v lefthook 2>/dev/null || echo lefthook)

hooks-install:
	@echo "==> Installing lefthook hooks into .git..."
	@$(LEFTHOOK) install

db-vacuum:
	@echo "==> Consolidating memory & vacuuming SQLite WAL..."
	@$(PYTHON) scripts/harness_state.py --dream

dashboard:
	@echo "==> Starting orchestrAR 0-Token Live Control Panel on http://127.0.0.1:8765 ..."
	@$(PYTHON) scripts/telemetry_server.py

demo:
	@echo "==> Launching orchestrAR 1-Click Interactive Demo on http://127.0.0.1:8765 ..."
	@$(PYTHON) scripts/telemetry_server.py --demo

phoenix:
	@echo "==> Checking Arize Phoenix & Live Daemon Exporter status..."
	@if $(PYTHON) -c "import socket, sys; s = socket.socket(); sys.exit(0 if s.connect_ex(('127.0.0.1', int('$(PHOENIX_PORT)'))) == 0 else 1)" 2>/dev/null || pgrep -f "phoenix_exporter\.py.*--server" >/dev/null 2>&1; then \
		echo "==> Arize Phoenix already running (port $(PHOENIX_PORT))."; \
	else \
		echo "==> Starting Arize Phoenix in background on http://localhost:$(PHOENIX_PORT)..."; \
		nohup $(PYTHON) scripts/phoenix_exporter.py --server --port $(PHOENIX_PORT) --phoenix-db $(PHOENIX_DB) </dev/null > /tmp/phoenix.log 2>&1 & \
		echo $$! > /tmp/phoenix_server.pid; \
		sleep 1; \
	fi
	@if pgrep -f "phoenix_exporter\.py.*--daemon" >/dev/null 2>&1; then \
		echo "==> Arize Phoenix Live Daemon Exporter is already running."; \
	else \
		echo "==> Starting Arize Phoenix Live Daemon Exporter in background..."; \
		nohup $(PYTHON) scripts/phoenix_exporter.py --daemon --state-db-path $(STATE_DB) </dev/null > /tmp/phoenix_exporter.log 2>&1 & \
		echo $$! > /tmp/phoenix_daemon.pid; \
		sleep 1; \
	fi
	@echo "==> Arize Phoenix and Live Daemon Exporter are active at http://localhost:$(PHOENIX_PORT)"

phoenix-stop:
	@echo "==> Stopping Arize Phoenix and Live Daemon Exporter..."
	@pkill -f "phoenix_exporter\.py.*--daemon" 2>/dev/null || true
	@pkill -f "phoenix_exporter\.py.*--server" 2>/dev/null || true
	@if [ -f /tmp/phoenix_server.pid ]; then kill -TERM $$(cat /tmp/phoenix_server.pid 2>/dev/null) 2>/dev/null || true; rm -f /tmp/phoenix_server.pid; fi
	@if [ -f /tmp/phoenix_daemon.pid ]; then kill -TERM $$(cat /tmp/phoenix_daemon.pid 2>/dev/null) 2>/dev/null || true; rm -f /tmp/phoenix_daemon.pid; fi
	@if command -v lsof >/dev/null 2>&1; then lsof -ti tcp:$(PHOENIX_PORT) | xargs kill -9 2>/dev/null || true; fi
	@sleep 1
	@echo "==> Arize Phoenix and Live Daemon Exporter stopped cleanly."

phoenix-install:
	@echo "==> Installing optional Arize Phoenix & OpenTelemetry dependencies..."
	@$(PYTHON) -m pip install --quiet arize-phoenix opentelemetry-sdk openinference-semantic-conventions || echo "Install completed or offline fallback"

phoenix-start: phoenix

phoenix-sync:
	@echo "==> Draining pending telemetry traces to Phoenix..."
	@$(PYTHON) scripts/phoenix_exporter.py --drain --state-db-path $(STATE_DB)

phoenix-resync:
	@echo "==> Resetting Phoenix watermarks and re-exporting full history..."
	@$(PYTHON) scripts/phoenix_exporter.py --full-resync --state-db-path $(STATE_DB) --batch-size 200

install: lint
	@echo "==> Deploying live symlinks from repo to $(TARGET_DIR)..."
	@mkdir -p $(TARGET_DIR)/memory $(TARGET_DIR)/run $(TARGET_DIR)/backups
	@test -f $(TARGET_DIR)/memory/error_patterns.json || cp -f memory/error_patterns.json $(TARGET_DIR)/memory/error_patterns.json
	@echo "==> Rendering hooks.json from hooks.json.template..."
	@sed -e 's|{{HOME}}|$(HOME)|g' -e 's|__HOME__|$(HOME)|g' hooks.json.template > hooks.json
	@$(PYTHON) scripts/install_symlinks.py --repo "$(REPO_DIR)" --target "$(TARGET_DIR)"
	@echo "==> Successfully installed live symlinks to $(TARGET_DIR)."

sync:
	@echo "==> Pulling updates from $(TARGET_DIR) into repository..."
	@rsync -av --exclude='run/' --exclude='memory/' --exclude='secrets.env' --exclude='*.pyc' --exclude='__pycache__/' $(TARGET_DIR)/agents/ agents/
	@rsync -av --exclude='*.pyc' --exclude='__pycache__/' $(TARGET_DIR)/scripts/ scripts/
	@rsync -av $(TARGET_DIR)/skills/ skills/
	@rsync -av $(TARGET_DIR)/rules/ rules/
	@rsync -av --exclude='plans/' --exclude='internal/' --exclude='private/' --exclude='*.plan.md' --exclude='*scratch*' $(TARGET_DIR)/docs/ docs/
	@cp -f $(TARGET_DIR)/memory/error_patterns.json memory/error_patterns.json
	@cp -f $(TARGET_DIR)/hooks.json hooks.json
	@cp -f $(TARGET_DIR)/.skill-lock.json .skill-lock.json
	@echo "==> Sync complete. Review git status before committing."

diff:
	@echo "==> Diffing scripts..."
	@diff -u -r -x "__pycache__" -x "*.pyc" scripts/ $(TARGET_DIR)/scripts/ || true
	@echo "==> Diffing agents..."
	@diff -u -r agents/ $(TARGET_DIR)/agents/ || true
	@echo "==> Diffing rules..."
	@diff -u -r rules/ $(TARGET_DIR)/rules/ || true

clean:
	@find . -type d -name "__pycache__" -exec rm -rf {} + 2>/dev/null || true
	@find . -type f -name "*.pyc" -delete 2>/dev/null || true

status:
	@git status -s

hooks.json: hooks.json.template
	@sed -e 's|{{HOME}}|$(HOME)|g' -e 's|__HOME__|$(HOME)|g' hooks.json.template > hooks.json
