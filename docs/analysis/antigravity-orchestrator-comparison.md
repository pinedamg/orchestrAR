# Evaluación de Valor Neto de Ingeniería: `orchestrAR` vs. Google Antigravity Nativo

> **Nota histórica:** Auditoría del legacy Python v1 (archivado en `archive/kernel-v1`) que fundamentó la arquitectura Go de `orchestrAR v2`.

**Fórmula de evaluación:**
`Valor Neto = (Problema real y verificado resuelto) − (TCO de mantenimiento + Fragilidad de acoplamiento al host + Fricción UX) − (Costo de oportunidad de una alternativa nativa 80/20)`

---

## 1. Resumen Ejecutivo

- **Escenario A (uso exclusivo en Antigravity CLI): `RECORTAR`.** Mantener un kernel propio de 12.217 LOC de Python, 14 agentes y una máquina de estados L0→L1→L2 sobre Antigravity `1.6.1` arroja valor neto **negativo** frente al stack nativo más un puñado de hooks mínimos.
- **Escenario B (kernel agnóstico multi-CLI): `PIVOTAR / ADAPTAR`** *(o `ARCHIVAR` si se insiste en mantenerlo como runtime de orquestación multi-agente)*. Hoy existen **0 adaptadores reales** para Claude Code u OpenCode; el único espacio viable es pivotar a una capa delgada y declarativa de *policy gates* (`orchestrar.yaml`).
- **Hallazgo clave:** El "moat" narrativo de `orchestrAR` (`-73.6%` / `-83.1%` de tokens, gates `<15ms`, suite `<1s` y control rígido L0→L1→L2) descansa en **benchmarks sintéticos con constantes hardcodeadas** y **campos de payload no emitidos por Antigravity** (`callerRole`, `sourceMetadata`, `PostToolUse.result`). Mientras tanto, el host ya absorbió la orquestación (`Orchestrator`, `invoke_subagent` con worktrees, `/swarm`, `/boost`, `/teamwork`, `run_workflow` con validación JSON Schema y `with_budget`). El valor real residual vive casi exclusivamente en los **gates deterministas de AST/calidad pre-escritura, TDD RED-Lock, circuit breaker semántico y el exportador OpenInference/Phoenix**.

---

## 2. Matriz de Valor y Paridad

| Capacidad | orchestrAR (código real + archivo) | Antigravity Nativo | Alternativa 80/20 (hooks mínimos) | Clasificación (Moat / Comoditizable / Redundante / Fricción) |
| :--- | :--- | :--- | :--- | :--- |
| **Orquestación dual-model (Planner/Executor)** | No existe pairing nativo. `MODEL_ROUTING_CONFIG` en `scripts/subagent_contracts.py` lista modelos pero nunca reescribe `Model` en `invoke_subagent`. Solo enruta vía prompts en `agents/orchestrar/agent.md`. | `Orchestrator` empareja Planner (Gemini 4 Neon/Carbon) + Executor (Gemini 4 Hydrogen/Helium) con handoff dinámico dentro de la misma sesión (`https://antigravity.google/docs/models.md`). | N/A (el mecanismo nativo es estrictamente superior). | **Redundante** |
| **Multi-agente, worktrees y paralelismo** | 14 archivos `agents/*/agent.md` + `scripts/subagent_lifecycle_gate.py` + `scripts/compile_agents.py`. Sin soporte real de worktrees en el gate. | `invoke_subagent` (`inherit`/`branch`/`share`), `/swarm`, `/boost`, `/teamwork` y `run_workflow` (`parallel`/`pipeline`) (`features.md`, skill integrado `run-workflow/SKILL.md`). | Reglas concisas en `AGENTS.md` + `run_workflow`. | **Redundante** |
| **Contratos JSON de salida y presupuestos de tokens** | `scripts/subagent_contracts.py`, `scripts/agent_sanitizer.py` y `scripts/pydantic_contracts.py` sobre `send_message`. Sin corte duro por tokens en runtime. | En `run_workflow`: `agent(..., schema=...)` valida JSON Schema vía `finish`, y `with_budget(max_tokens, max_agents, max_seconds)` + `tokens_used()` acotan gasto (`run-workflow/SKILL.md`). | Usar `run_workflow` nativo; ~20 LOC de hook en `send_message` solo si se usa `invoke_subagent`. | **Redundante** |
| **Seguridad de comandos shell y sandbox** | `scripts/command_safety_gate.py` (regex para `rm -rf`, `curl\|sh`, dev servers en foreground, `sleep &&`, `sudo -A`) + `rtk rewrite` en `scripts/rtk_task_policy.py`. | OS Terminal Sandbox (FS restringido y sin red por defecto), precedencia `Deny > Ask > Allow`, reglas `command(...)` (`permissions.md`, `sandbox.md`). | Hook `PreToolUse` de ~50 LOC para bloquear dev servers foreground, `sudo` sin `-A` y reescritura `rtk`. | **Comoditizable** |
| **Aprobaciones HITL y tokens single-use** | `scripts/harness_state.py` (`hitl_approvals` en `harness.db`) + `scripts/hitl_approval_manager.py` (escribe en `harness_telemetry.db`: **split-brain de 2 DBs**). `scripts/hitl_state.py` + `scripts/tool_telemetry_gate.py` leen `payload["result"]`, ausente en `PostToolUse` oficial. | `decision: "force_ask"` / `"ask"` en `PreToolUse` (`hooks.md`) + `Deny > Ask > Allow` (`permissions.md`). | ~15 LOC en `PreToolUse` devolviendo `{"decision": "force_ask"}` en comandos irreversibles (`git push main`, `prisma migrate`, `coolify`). | **Comoditizable / Fricción** |
| **Anti-God-Files (`<400L`) y AST estricto pre-escritura** | `scripts/gate_runner.py`, `scripts/check_god_files.py`, `scripts/ast_strict_checks.py`, `scripts/code_quality_gate.py`, `scripts/code_quality_rules.py` (`<=25L`/función, catch-alls multi-lenguaje, delta `+30L` legacy, ROP, magic literals). | No nativo (solo instrucciones probabilísticas en `AGENTS.md` y la API `PreToolUse` para construirlo). | ~30 LOC para conteo simple `<400L`; **no cubre** AST multi-lenguaje, delta legacy ni reglas ROP/catch-all. | **Moat** (AST/reglas) / **Comoditizable** (solo conteo de líneas) |
| **TDD RED-Lock stateful** | `scripts/ast_strict_checks.py` (`check_tdd_red_lock`) + `scripts/subagent_lifecycle_helpers.py` (`verify_recent_test_execution`) persistidos en SQLite WAL (`harness.db`). | No nativo. | ~60 LOC con archivo temporal de timestamp del último `pytest`/`unittest`; frágil sin aislamiento por sesión. | **Moat** |
| **Circuit breaker semántico y anti-polling** | `scripts/semantic_circuit_breaker.py` (Jaccard k-shingles `>=0.80` + `state_digest`) + `scripts/rtk_task_policy.py` (breaker sobre `manage_task`). | Solo límites gruesos: `MAX_INVOCATIONS`, `MAX_TOKEN_BUDGET_EXCEEDED`, `with_budget` (`hooks.md`, `run-workflow/SKILL.md`). | No trivial en 50 LOC para similitud semántica; el anti-polling estricto de `manage_task` genera falsos positivos. | **Moat** (semántico) / **Fricción** (anti-polling estricto) |
| **Observabilidad DAG y OpenInference / Phoenix** | `scripts/harness_state.py`, `scripts/telemetry_manager.py`, `scripts/phoenix_exporter.py` (OTLP/OpenInference), `scripts/telemetry_server.py` (SSE `<15MB`), `scripts/visibility_ticker.py`. | Local: `transcript.jsonl`, `/agents`, `agy agentview`, `--hub`. Sin exportador OTLP/OpenInference nativo. | Logs JSONL planos en `PostToolUse` (sin jerarquía OTLP ni UI Phoenix). | **Moat** (solo si se requiere OTLP/Phoenix) |
| **Validación sintáctica y auto-fix post-escritura** | `scripts/validate_syntax.py`, `scripts/agnostic_autofix.py`, `scripts/auto_heal.py` vía `scripts/gate_runner.py --post` (**bug**: emite `{"decision":"block"}` y `exit 1`, inválido en `PostToolUse`). | `PostToolUse` solo acepta `{}` u `overwriteResult` (`hooks.md`). | ~20 LOC en `PostToolUse` invocando `ruff`/`prettier`/`py_compile` o git hooks (`lefthook.yml`). | **Comoditizable** |
| **Topología DAG, write-whitelists por rol y `grill_me_gate`** | `scripts/subagent_lifecycle_gate.py`, `scripts/gate_runner.py` (`_check_role_write_policy`), `scripts/grill_me_gate.py`, `scripts/ui_gate.py`. | Reglas `write_file(...)` en permisos; `/grill-me` como slash command interactivo nativo. | N/A; los gates de rol dependen de `callerRole`/`sourceMetadata` no emitidos por `hooks.md` y `ui_gate`/`grill_me` añaden bloqueo espurio. | **Fricción** |
| **Fast-path CLI, Prefix Cache y evals offline** | `scripts/orchestrar_cli.py`, `scripts/fast_path_gateway.py`, `orchestrar/core/heuristics_gateway.py`, `scripts/prefix_cache.py` (solo loggea hashes), `scripts/evals_harness.py`, `scripts/security_evals.py`. | `agy` CLI (`--print`, `--json-schema`, `conversations`, `usage`) y caché nativa (`cache_read_tokens` en `run_workflow`). | Targets en `Makefile` / `Taskfile.yml`. | **Redundante / Fricción** |

### Verificación de hipótesis iniciales sobre Antigravity `1.6.1`
- **Confirmado — `Orchestrator`:** Es emparejamiento dual-model (Planner + Executor) dentro de una única sesión, no un runtime multi-agente.
- **Confirmado — Modos multi-agente nativos:** Existen `invoke_subagent` (asíncrono con `inherit`/`branch`/`share`), `/boost`, `/swarm`, `/teamwork` y `run_workflow` (scripts Python con `agent`, `parallel`, `pipeline`, `schema=` y `with_budget`).
- **Corregido — Redacción en hooks y seguridad de fallo:** Según el contrato oficial `hooks.md` (confirmado en la copia integrada de `agy 1.6.1`), `PostToolUse` **no recibe el resultado original** del tool en `stdin`: `overwriteResult` solo puede reemplazar el resultado completo, no editar/redactar subcadenas in-place. Además, los hooks de usuario y workspace son **síncronos** (`type: "command"` únicamente) y **fallan abiertos (*fail-open*)** ante errores, timeouts o claves JSON desconocidas. Solo los hooks organizacionales, rechazos del sandbox y políticas MCP/SDK son *fail-closed*.

---

## 3. Auditoría de Evidencia y Benchmarks

### 3.1 Benchmarks sintéticos vs. afirmaciones "empíricas" del `README.md`
- **`scripts/benchmark_vanilla_vs_orchestrar.py` (`make benchmark-vanilla`):** No ejecuta ningún LLM ni sesión real de Antigravity. Escribe strings estáticos pre-redactados (`CODE_AGY_DEFAULT` y `CODE_ORCHESTRAR` en `scripts/benchmark_cache_impl.py`, y `TESTS_*` en `scripts/benchmark_cache_test.py`) y **hardcodea directamente** `"context_window_tokens": 14200` vs. `2400` (`-83.1%`) y `"guardrail_validations": 0` vs. `6`. La cifra de `-73.6%` tokens acumulados (`31.900` vs. `8.400`) en `README.md` es aritmética ilustrativa, no telemetría facturada.
- **`scripts/benchmark_e2e_layer2.py` (`make benchmark-e2e`):** Repite el patrón usando plantillas estáticas (`IMPL_BASELINE` vs. `IMPL_ORCHESTRAR` en `scripts/benchmark_templates_impl.py`) y hardcodea `"tool_calls": 8`.
- **`scripts/benchmark_ab_runner.py` (`make benchmark-ab`):** Invoca funciones Python **in-process** (omitiendo el arranque de CPython que sí paga cada hook real) y hardcodea `tokens_saved` (`450`, `100`, `200`, `300`).

### 3.2 Latencia real de hooks (`<15ms` refutado)
Medición local real por subproceso (5 corridas por script con JSON vía `stdin`, replicando la invocación síncrona de `hooks.json`):

| Hook ejecutado como subproceso | Mínimo | Mediana | Máximo |
| :--- | ---: | ---: | ---: |
| `scripts/command_safety_gate.py` | `87.0ms` | **`98.8ms`** | `145.8ms` |
| `scripts/gate_runner.py --pre` | `84.1ms` | **`98.2ms`** | `109.0ms` |
| `scripts/subagent_lifecycle_gate.py --pre-tool-check` | `80.4ms` | **`89.6ms`** | `131.8ms` |

En un solo `write_file`, `hooks.json.template` dispara 4 hooks síncronos (`gate_runner --pre`, `subagent_lifecycle_gate --pre-tool-check`, `gate_runner --post`, `tool_telemetry_gate`) más `PostInvocation` por turno: **~350–450ms de latencia síncrona por escritura**. El propio `docs/rfcs/2026-11-06-pluggable-governance-and-shims.md` ya reconoce `25ms–45ms` solo de cold-start de CPython.

### 3.3 Suite de pruebas offline (`make test` / `unittest`)
- Comando ejecutado: `python3 -m unittest discover -s tests -t . -p "test_*.py"` (100% offline, `$0` tokens).
- Resultado real: **`Ran 378 tests in 70.917s — FAILED (failures=1)`**.
- **Duración:** `70.9s` reales frente al `<1s` declarado en `README.md` y `AGENTS.md` (71× más lenta).
- **Fallo detectado:** `tests/test_skills_integrity.py:161` (`test_core_skills_registered_in_skill_lock`) falla con `AssertionError: 17 != 16` por la presencia de `skills/sentry-cli/` en el working tree. Evidencia fragilidad de tests acoplados a conteos rígidos.

### 3.4 Brecha entre specs/RFCs y código real cableado
- **RFC 2026-11-06** (`docs/rfcs/2026-11-06-pluggable-governance-and-shims.md`): `orchestrar.yaml` y `scripts/shim_dispatcher.py` **no existen**.
- **Plan Dual-Stack OpenCode** (`docs/plans/2026-11-10-opencode-dual-stack-support.md`): `status: pending`; `scripts/generate_opencode_agents.py` y `.opencode/plugins/orchestrar.ts` **no existen**.
- **CLI Spec** (`docs/external/cli-specification.md`): `orchestrar run`, `--budget-tokens`, `interview`, `dashboard` y los exit codes `0–3` **no existen** en `scripts/orchestrar_cli.py`, que nunca invoca un LLM.
- **Desajustes silenciosos con el contrato protojson real de Antigravity `1.6.1`:**
  1. `subagent_lifecycle_gate.py`, `gate_runner.py` y `command_safety_gate.py` dependen de `callerRole`, `subagentRole` y `sourceMetadata.parentConversationId`, campos **no documentados** en `hooks.md` (solo inyectados en tests unitarios sintéticos).
  2. `gate_runner.py --post` imprime `{"decision": "block", ...}` y sale con `exit 1`; en Antigravity, `PostToolUse` solo admite `{}` u `overwriteResult` y **falla abierto** ante errores o claves inválidas.
  3. `tool_telemetry_gate.py` inspecciona `payload.get("result")` en `PostToolUse` de `ask_question`, pero `hooks.md` aclara que el resultado del tool no se envía en `stdin`.
  4. `grill_me_gate.py` busca `prompt`/`Prompt`, mientras Antigravity envía `lastUserInput`; en escrituras reales, `_is_gated_target()` devuelve `False`.
  5. **Split-brain HITL:** `HITLApprovalManager` (`scripts/hitl_approval_manager.py`) guarda tokens en `harness_telemetry.db`, mientras `command_safety_gate.py` consulta `harness.db` (`HarnessStateManager`).
  6. `MODEL_ROUTING_CONFIG` (`scripts/subagent_contracts.py`) conserva identificadores obsoletos (`gemini-3.8-flash-lite`, `claude-3-7-sonnet`) y no emite `overwrite` sobre `invoke_subagent`.
  7. `PrefixCacheManager` (`scripts/prefix_cache.py`) solo calcula y guarda hashes en SQLite; no altera prompts reales enviados al modelo.
  8. **Deriva constitucional:** `AGENTS.md` define "8 Leyes" (Ley 2 = Anti-God-Files), mientras `README.md`, `rules/agentic-orchestration-laws.md` y `agents/orchestrar/agent.md` definen "7 Leyes" con numeración distinta (Ley 2 = Yield & Reactive Wakeup).
  9. **Fricción observada en vivo:** durante esta misma auditoría, el plugin instalado (`orchestrar-hooks 1.0.0`) denegó una llamada `manage_task(status)` a los 55s mediante `rtk_task_policy.py` sobre una tarea legítima.

---

## 4. Dos Veredictos Separados

### Escenario A — Uso exclusivo en Antigravity CLI
**Veredicto: `RECORTAR`**

- **Diferencial real:** Solo ~20–25% de la base de código resuelve problemas que Antigravity nativo (o un hook de ~50 LOC) no cubre: gates AST/calidad pre-escritura (`check_god_files.py`, `ast_strict_checks.py`, `code_quality_gate.py`, `code_quality_rules.py`), TDD RED-Lock, circuit breaker semántico y exportación OpenInference/Phoenix.
- **TCO para mantenedor único:** Desproporcionado. Son 60 scripts + 4 módulos `orchestrar/core` (**12.217 LOC**), 47 tests (**10.567 LOC**), 14 agentes, 17 skills, 2 bases SQLite WAL paralelas y una suite de `70.9s`. Perseguir paridad con `agy 1.6.1` quema horas en código duplicado.
- **Riesgo de acoplamiento y fragilidad:** Muy alto. `hooks.json.template` se ata a `PostInvocation`, `overwrite`, `terminationBehavior`, nombres de tools Antigravity y `BRAIN_DIR` (`~/.gemini/antigravity-cli/brain`). Ya hay 5+ rupturas silenciosas contra el contrato actual de `hooks.md` y los hooks de usuario son *fail-open*.
- **Riesgo de *Sherlocking*:** **Muy alto** en orquestación, subagentes, permisos, presupuestos y UI (ya materializado en `Orchestrator`, `/swarm`, `/teamwork`, `/boost`, `run_workflow` y OS Sandbox). **Bajo-medio** a corto plazo en reglas AST específicas de repositorio (ROP, `<25L`/función, TDD RED-Lock) y exportación OTLP/Phoenix.

### Escenario B — Kernel agnóstico multi-CLI (Claude Code, OpenCode, Antigravity, etc.)
**Veredicto: `PIVOTAR / ADAPTAR`** *(Si el objetivo sigue siendo un kernel de orquestación multi-agente, el veredicto pasa a `ARCHIVAR`.)*

- **Diferencial real:** Ningún CLI líder ofrece de fábrica un motor portable y declarativo de invariantes pre-escritura (`<400L`, AST estricto, TDD RED-Lock, políticas shell por repo, circuit breaker semántico) ni trazabilidad OTLP común entre CLIs. Como *runtime multi-agente*, en cambio, el diferencial es negativo porque cada CLI impone su propio ciclo de vida.
- **TCO para mantenedor único:** Como kernel multi-agente agnóstico, el TCO explota (mantener N adaptadores de subagentes, prompts y esquemas). Como librería/CLI fina de *policy gates* declarativos (`orchestrar.yaml`, ~1.500–2.500 LOC) con adaptadores *thin* de `<100 LOC` por CLI, sí es sostenible por una persona.
- **Riesgo de acoplamiento y fragilidad:** Hoy es **crítico** porque no existe portabilidad real (0 adaptadores para Claude Code u OpenCode). Pivotar exige un contrato interno normalizado (`stdin JSON -> PolicyDecision`) desacoplado de Antigravity.
- **Riesgo de *Sherlocking*:** **Alto** en empaquetado y orquestación (convergencia hacia formatos portables ya visible en `agy plugin install` importando plugins de Claude Code y Gemini CLI). **Medio** en linters/AST (competencia directa de `ast-grep`, `ruff` y `lefthook`).

---

## 5. Plan de Acción y Valor de Rescate

### 5.1 Keep / Drop / Refactor
- **KEEP (núcleo de alto valor):**
  - `scripts/check_god_files.py`, `scripts/ast_strict_checks.py`, `scripts/code_quality_gate.py`, `scripts/code_quality_rules.py`
  - `scripts/command_safety_gate.py` (solo reglas `classify_and_check_command`)
  - `scripts/semantic_circuit_breaker.py`
  - `scripts/phoenix_exporter.py` (+ `phoenix_span_mappers.py`, `phoenix_state_source.py`, `phoenix_transport.py`, `phoenix_watermark.py`, únicamente si se usa Arize Phoenix)
- **DROP (redundante, roto o fricción neta):**
  - Capa de orquestación duplicada: `scripts/subagent_lifecycle_gate.py`, `scripts/subagent_lifecycle_helpers.py`, `scripts/subagent_contracts.py`, `scripts/epic4_lifecycle_bridge.py`, `scripts/compile_agents.py`, `scripts/agent_installer.py` y los 14 `agents/*/agent.md`
  - Gates/utilidades con bajo ROI o sin cableado real: `scripts/prefix_cache.py`, `scripts/grill_me_gate.py`, `scripts/ui_gate.py`, `scripts/fast_path_gateway.py`, `scripts/orchestrar_cli.py`, `orchestrar/core/heuristics_*.py`, `scripts/hitl_approval_manager.py`, `scripts/evals_harness.py`
  - Benchmarks sintéticos: `scripts/benchmark_vanilla_vs_orchestrar.py`, `scripts/benchmark_e2e_layer2.py`, `scripts/benchmark_cache_*.py`, `scripts/benchmark_templates_*.py`
- **REFACTOR:**
  - Podar `scripts/gate_runner.py` quitando `grill_me_gate`, `ui_gate` y `_check_role_write_policy`; corregir `--post` para respetar `PostToolUse` (o mover sintaxis/autofix a `lefthook.yml`/CI).
  - Simplificar `scripts/command_safety_gate.py`: devolver `{"decision": "force_ask"}` nativo en lugar de tokens HITL en SQLite y desactivar el breaker agresivo de `manage_task` en `scripts/rtk_task_policy.py`.
  - Empaquetar como plugin nativo (`plugin.json` + `hooks.json` en raíz + `rules/AGENTS.md` unificado), usando `PLUGIN_ROOT` / `PLUGIN_DATA` en vez de `scripts/install_symlinks.py` y sustitución `{{HOME}}`.

### 5.2 Opción de Inversión (*Inversion Option*)
Invertir la arquitectura: dejar que **Antigravity nativo** sea el orquestador (`Orchestrator`, `run_workflow`, `/swarm`, `/teamwork`, permisos y sandbox) y reducir `orchestrAR` a un **plugin fino, configurable y declarativo de gobernanza determinista** guiado por `orchestrar.yaml` (propuesto en `docs/rfcs/2026-11-06-pluggable-governance-and-shims.md`).
- **Por qué maximiza el Valor Neto:** baja el codebase de `12.217 LOC` a `~1.500–2.000 LOC` (`~-85%` TCO), reduce el overhead por escritura de 4–5 procesos Python (`~400ms`) a 1 proceso rápido (o shim Rust/`ast-grep` en `<10ms`), elimina la fragilidad de estado de subagentes y preserva el verdadero diferencial (AST estricto, límites modulares, TDD RED-Lock opcional y circuit breaker semántico).

### 5.3 Valor de Rescate (*Salvage Value*)
Si se decide archivar el proyecto, estos módulos atómicos valen la pena como utilidades standalone (incluyendo en `lefthook`/CI sin ningún agente):
1. `scripts/check_god_files.py` + `scripts/ast_strict_checks.py` + `scripts/code_quality_gate.py` + `scripts/code_quality_rules.py` — linter pre-commit/PreToolUse sin dependencias.
2. `scripts/command_safety_gate.py` (`classify_and_check_command`) — catálogo reutilizable de regex de seguridad shell y detección de dev servers foreground.
3. `scripts/validate_syntax.py` + `scripts/agnostic_autofix.py` — validador/auto-formateador políglota para git hooks.
4. `scripts/semantic_circuit_breaker.py` — detector puro Python de no-convergencia semántica por k-shingles.
5. `scripts/phoenix_exporter.py` + `scripts/telemetry_server.py` — puente SQLite→OpenInference/OTLP y dashboard SSE stdlib.
6. `scripts/service_ready.py` — helper determinista de readiness para servidores locales.

### 5.4 Próximos Pasos (ordenados, alcance mínimo)
1. **Sincerar métricas y quitar fricción hoy:** eliminar o etiquetar explícitamente como simulaciones los números `-73.6%`/`-83.1%`/`<15ms`/`<1s` en `README.md`, unificar la numeración de leyes (7 vs. 8) y deshabilitar `subagent-lifecycle-gate` en `hooks.json` para ahorrar `~200ms`/tool y eliminar bloqueos espurios.
2. **Aislar un plugin nativo delgado:** crear `plugin.json` + `hooks.json` con solo `gate_runner.py --pre` podado y `command_safety_gate.py` usando `force_ask` nativo.
3. **Añadir `orchestrar.yaml` mínimo y benchmark real:** permitir configurar límites de líneas, AST estricto y TDD RED-Lock por repositorio sin editar Python; reemplazar los benchmarks sintéticos por medición real de latencia de subproceso.
4. **Podar ~75% del código redundante:** mover los 14 agentes, lifecycle state machine, dual HITL DB, `prefix_cache`, `orchestrar_cli`, `ui_gate` y `grill_me_gate` a una rama `archive/kernel-v1`, bajando la suite de `70.9s` a `<5s`.
5. *(Solo si se elige Escenario B)* **Construir un primer adaptador thin real** (`.opencode/plugins/orchestrar.ts` o hook de Claude Code en `<80 LOC`) antes de invertir en nuevas features.

### 5.5 Disparadores de Retiro / Pivote (*Kill / Pivot Triggers*)
1. **Si Antigravity incorpora reglas AST/calidad o validación de contenido de archivos en políticas nativas (`permissions.json` / policies)** → retirar `gate_runner.py` y archivar el repo para Escenario A.
2. **Si el ecosistema converge en hooks *fail-closed* de usuario y un estándar cross-CLI oficial de `PreToolUse` (Antigravity + Claude Code + OpenCode)** → migrar los módulos rescatados a ese estándar y eliminar adaptadores propios.
3. **Si tras 60 días usando el plugin delgado los falsos positivos o bypasses (`SKIP_TDD_RED_LOCK=1`) superan a los defectos reales bloqueados** → archivar el plugin y ejecutar `check_god_files.py`/`code_quality_gate.py` únicamente en `lefthook.yml` (pre-commit).

---

## 6. Fuentes

- **CLI local inspeccionado:**
  - `agy --version` → `1.6.1`
  - `agy --help` (flags y subcomandos: `acp`, `agent`, `agentview`, `conversations`, `plugin`, `remote-control`, `server`, `usage`)
  - `agy plugins list` (confirmó `orchestrar-hooks 1.0.0` habilitado con 3 hooks)
  - *Nota de verificación:* `agy models` y `agy agents` fallaron dentro del sandbox por FS de solo lectura en `~/.gemini/antigravity-cli/installation_id` (`[No verificado]` por salida CLI directa; contrastado contra docs oficiales).
- **Documentación oficial de Google Antigravity:**
  - `https://antigravity.google/docs/models.md`
  - `https://antigravity.google/docs/hooks.md` (y espejo integrado en `agy 1.6.1`: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/hooks.md`)
  - `https://antigravity.google/docs/plugins.md` (y espejo integrado: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/plugins.md`)
  - `https://antigravity.google/docs/permissions.md`
  - `https://antigravity.google/docs/sandbox.md`
  - `https://antigravity.google/docs/features.md`
  - `https://antigravity.google/docs/cli/reference.md`
  - Skills integrados de `agy 1.6.1`: `run-workflow/SKILL.md`, `antigravity_guide/SKILL.md`, `antigravity_guide/references/cli.md`
- **Archivos clave del repositorio inspeccionados:**
  - Constitución, docs y config: `README.md`, `AGENTS.md`, `Makefile`, `Taskfile.yml`, `pyproject.toml`, `lefthook.yml`, `hooks.json.template`, `hooks.json`, `agents/orchestrar/agent.md`, `agents/code-engineer/agent.md`, `rules/agentic-orchestration-laws.md`, `rules/handoff_protocol.md`, `rules/anti_god_files.md`, `rules/antigravity-rtk-rules.md`
  - RFCs y planes: `docs/rfcs/2026-11-06-pluggable-governance-and-shims.md`, `docs/plans/2026-11-10-opencode-dual-stack-support.md`, `docs/external/cli-specification.md`, `docs/contracts/epic1_kernel_completion_spec.md`
  - Código fuente: `scripts/gate_runner.py`, `scripts/command_safety_gate.py`, `scripts/subagent_lifecycle_gate.py`, `scripts/subagent_lifecycle_helpers.py`, `scripts/subagent_contracts.py`, `scripts/check_god_files.py`, `scripts/ast_strict_checks.py`, `scripts/code_quality_gate.py`, `scripts/code_quality_rules.py`, `scripts/tool_telemetry_gate.py`, `scripts/epic4_lifecycle_bridge.py`, `scripts/grill_me_gate.py`, `scripts/ui_gate.py`, `scripts/rtk_task_policy.py`, `scripts/semantic_circuit_breaker.py`, `scripts/harness_state.py`, `scripts/hitl_state.py`, `scripts/hitl_approval_manager.py`, `scripts/telemetry_manager.py`, `scripts/telemetry_server.py`, `scripts/phoenix_exporter.py`, `scripts/validate_syntax.py`, `scripts/agnostic_autofix.py`, `scripts/auto_heal.py`, `scripts/prefix_cache.py`, `scripts/orchestrar_cli.py`, `scripts/fast_path_gateway.py`, `orchestrar/core/heuristics_gateway.py`, `scripts/install_symlinks.py`, `scripts/compile_agents.py`, `scripts/agent_installer.py`, `scripts/payload_utils.py`, `scripts/agent_observability.py`, `scripts/agent_sanitizer.py`, `scripts/promptfoo_provider.py`, `scripts/visibility_ticker.py`, `scripts/evals_harness.py`, `scripts/security_evals.py`
  - Benchmarks: `scripts/benchmark_vanilla_vs_orchestrar.py`, `scripts/benchmark_cache_impl.py`, `scripts/benchmark_e2e_layer2.py`, `scripts/benchmark_ab_runner.py`
