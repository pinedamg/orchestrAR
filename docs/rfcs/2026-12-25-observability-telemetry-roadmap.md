# Roadmap & RFC 2026-12-25: Telemetría Industrial, Eficacia Verificable y Visualización 2026

- **Estado:** Implementado (Fases 1–3 publicadas en v2.0.0; MCP read-only omitido para evitar inflación de contexto; Backlog B1–B3 pendiente)
- **Fecha:** `2026-12-25`
- **Host objetivo:** Google Antigravity CLI `1.6.2+` (binario estático Go, `CGO_ENABLED=0`)
- **Base de evidencia:**
  - Telemetría real medida en producción local: `2,217` eventos en `6` repositorios (`allow=2122`, `deny=56`, `force_ask=13`, `warn=26`, latencia mediana `0.112ms`).
  - Contratos verificados: [`docs/analysis/agy-1.6.2-hook-contracts.md`](../analysis/agy-1.6.2-hook-contracts.md).
  - Contratos oficiales del CLI instalado: `hooks.md` y `plugins.md` de `agy 1.6.2`.

---

## 1. Diagnóstico Actual y Principios No Negociables

### 3 puntos ciegos actuales en el código

1. **`ports.TelemetryEntry` (`internal/core/ports/ports.go`) solo guarda la decisión ganadora.** En el `95.7%` de los casos (`allow`), escribe `rule="-"` y descarta `toolCall.id`, `modelName`, `hook_kind`, `tool_name`, `target`, `harnesses_evaluated` y micro-latencias por harness. Imposible saber qué evaluó un `allow` ni cuál harness es el más lento.
2. **`stopgate.EvaluateStop` (`internal/adapters/stopgate/runner.go`) y los comandos administrativos no emiten telemetría.** Ni `stop_gate`, ni `orchestrar unlock`, ni `orchestrar mode`, ni `orchestrar check` registran eventos en `events.jsonl`.
3. **Solo existen snapshots manuales (pull-only).** `orchestrar metrics` y `orchestrar report --html` exigen ejecución manual y no miden eficacia real (autocorrección vs. fricción ni costo de tokens de remediación).

### Hard Budgets de Performance (Innegociables)

| Métrica | Presupuesto Máximo | Razón |
| :--- | :--- | :--- |
| Overhead de telemetría en `hook --pre` | **`<= 0.15 ms` p50** (`<= 1 KB/op`, `<= 8 allocs/op` en `BenchmarkTelemetrySink`) | El hook corre de forma síncrona antes de cada tool call |
| Latencia total in-process de `hook --pre` | **`p50 < 0.5 ms`** (cold-start del binario intacto, `CGO_ENABLED=0`) | Evitar degradación perceptible en sesiones largas |
| Contención entre subagentes (`/swarm`) | **`0` bloqueos cruzados** (sin `flock` bloqueante) | Múltiples workers escriben simultáneamente |
| Sobrecosto de contexto LLM | **`0` tokens extra** inyectados por telemetría | No contaminar la ventana de contexto del modelo |

**Principio rector — Separación estricta CQRS (Hot Path vs. Cold Path):**
- **Hot Path (hooks síncronos):** únicamente serializa sobre un buffer pre-alocado y ejecuta un `write(2)` atómico con `O_APPEND` (`O(1)`).
- **Cold Path (out-of-band):** toda indexación incremental, cruce con `transcript.jsonl`, cálculo de eficacia, compactación `.gz` y visualización ocurren fuera del camino crítico.

---

## 2. Arquitectura General

```mermaid
flowchart LR
    subgraph HOT["Hot Path (<0.5ms, 0 tokens, O(1) append)"]
        SS["SessionStart"] --> POOL["Buffer Pool\n(sync.Pool, <4KB)"]
        PRE["PreToolUse"] --> POOL
        POST["PostToolUse"] --> POOL
        STOP["Stop"] --> POOL
        CLI["CLI check/unlock/mode"] --> POOL
        POOL --> LOG[("events.jsonl\nSchema v2, OTel-aligned\nredacted")]
    end

    subgraph COLD["Cold Path (Out-of-Band, Cursor Incremental)"]
        LOG --> IDX["Incremental Indexer\n& Efficacy Engine\n(inode + byte_offset)"]
        TR[("Antigravity\ntranscript.jsonl")] --> IDX
        ST[("$PLUGIN_DATA/state/")] --> IDX
        IDX --> AGY["Antigravity Native\n(user_markdown 0-tok,\n/artifact, MCP opt-in)"]
        IDX --> TUI["TUI: orchestrar watch\n(Bubble Tea v2 + Lip Gloss v2)"]
        IDX --> WEB["Web: orchestrar ui\n(net/http + go:embed +\nSSE/Datastar + uPlot)"]
        IDX --> OTLP["OTLP Exporter\n(Backlog opt-in)"]
    end
```

---

## 3. FASE 1 — Telemetría Nivel Industrial y Motor de Eficacia (Prioridad #1)

### 1.1 Cobertura Completa de Ciclo de Vida (sin penalizar invocaciones del modelo)

| Evento / Fuente | Modo | Qué captura |
| :--- | :--- | :--- |
| **`SessionStart`** (`hook --session-start`) | 1 vez por sesión | `conversationId`, `modelName`, `workspacePaths`, `transcriptPath`, `artifactDirectoryPath`, hash `sha256` de `orchestrar.toml`, preset arquitectónico, harnesses habilitados y herramientas detectadas. |
| **`PreToolUse`** (`hook --pre`) | Síncrono | `toolCall.id`, `modelName`, `tool_name`, `target` normalizado, lista completa **`harnesses_evaluated`** (`name`, `decision`, `lat_us`), `merged_decision` y `bypass_kind` (`SKIP_TDD_RED_LOCK`, `ORCHESTRAR_SKIP_SPEC`, `unlock_lease`, `mode=fix`). Opt-in `[telemetry] trace_all_tools = false` (matcher `*`) para auditoría total. |
| **`PostToolUse`** (`hook --post-test` / `--post`) | Síncrono | Correlación por **`toolCall.id`** + `stepIdx`, presencia de `error`, transición TDD (`IDLE → RED → GREEN`) y resultado diferido sobre `transcript.jsonl`. |
| **`Stop`** (`hook --stop`) | Síncrono | Instrumenta `stopgate.EvaluateStop`: `terminationReason` (`NO_TOOL_CALL`, `MAX_INVOCATIONS`, `MAX_TOKEN_BUDGET_EXCEEDED`, `ERROR`, etc.), `executionNum`, `continuationActive`, `check_level` (`none`/`light`/`medium`), `changed_files`, `retry_attempt`, `verify_ms` y `decision` (`allow_stop`/`continue`/`retries_exhausted`). |
| **CLI Audit** (`check`, `unlock`, `mode`) | Invocación manual / CI | Capturas del backstop *fail-closed* `lefthook`/CI (`mode="check"`) y overrides humanos (`mode="cli"`). |

> **Decisión explícita:** **NO** enganchar `PreInvocation` por defecto. Ese evento se dispara antes de *cada* llamada al LLM (`N+1` veces por turno), añadiendo latencia innecesaria. Los tokens y modelos por turno ya se obtienen gratis *out-of-band* desde `transcript.jsonl`.

### 1.2 Esquema `TelemetryEntry v2`, Alineación OpenTelemetry GenAI (2026) y Privacidad

- **Retrocompatibilidad:** campo `"v": 2` en cada línea JSONL; el lector migra entradas v1 al vuelo en memoria sin reescribir logs históricos.
- **Alineación OpenTelemetry GenAI Semantic Conventions:** campos mapeables 1:1 para permitir exportación futura (`orchestrar telemetry export --otlp`) sin incrustar el SDK pesado de OTel en el hot path:
  - `gen_ai.conversation.id` ← `conversation_id`
  - `gen_ai.request.model` ← `model`
  - `gen_ai.tool.name` ← `tool_name`
  - `gen_ai.tool.call.id` ← `tool_call_id`
  - Atributos propios `orchestrar.*`: `hook_kind`, `target_key`, `harnesses_evaluated[]`, `bypass_kind`, `tdd_transition`, `stop_check_level`.
- **Ejemplo compacto (JSONL v2):**

```json
{"v":2,"ts":"2026-12-25T21:30:00.123Z","hook":"pre_write","repo":"/repo","conv":"abc-123","step":42,"tc_id":"toolu_01","model":"auto","tool":"edit_file","target":"internal/core/app/dispatcher.go","dec":"allow","lat_us":184,"eval":[{"h":"line_budget","d":"allow","us":21},{"h":"anti_cheat_guard","d":"allow","us":44},{"h":"arch_layers","d":"allow","us":63}]}
```

- **Privacidad y Redacción Determinista (`content_mode = "redacted"` por defecto):**
  - Jamás persistir contenido crudo de archivos ni secretos en comandos (`TOKEN=`, `KEY=`, `PASSWORD=`, `Bearer`, credenciales embebidas en URLs).
  - Para comandos shell: registrar firma sanitizada (`bin + subcmd + flags`).
  - Para archivos: registrar ruta relativa normalizada, `sha256` corto y delta de líneas (`+N/-M`).

### 1.3 Ingeniería de Escritura, Rotación e Indexación Incremental

- **Append atómico lock-free:** serialización en buffer reutilizado vía `sync.Pool` (`<4KB`) y un único `write(2)` con `O_APPEND` (sin `flock` bloqueante).
- **Rotación y compactación:** rotación por tamaño/mes; compresión `.jsonl.gz` fuera del camino crítico vía `orchestrar telemetry compact`.
- **Cursor incremental:** `$PLUGIN_DATA/index.cache.json` persistiendo `inode` + `byte_offset` para que `metrics`, `efficacy`, `watch` y `ui` lean solo el delta nuevo en **`<10ms`**.

### 1.4 Motor Determinista de Eficacia (`orchestrar efficacy`)

| Métrica | Fórmula / Definición Exacta | Qué Demuestra |
| :--- | :--- | :--- |
| **Harness Liveness Matrix** | Por cada harness y lenguaje habilitado: `ACTIVE` \| `GUARDING` \| `SILENT` \| `DEGRADED` \| `DISABLED` (`eval_count`, `hit_count`, `p50_us`, `last_seen`). | Qué corre realmente vs. qué está mudo o degradado. |
| **Self-Correction (Recovery Rate %)** | `%` de `deny` sobre `(conv_id, rule, target_key)` seguidos por `allow` en `<= 3` pasos sin override humano. | Si el remediation prompt logra que el agente se autocorrija. |
| **Loop / Friction Rate %** | `%` de rachas con `>= 2` `deny` consecutivos sobre el mismo `(rule, target_key)`. | Reglas ambiguas o remediation prompts deficientes. |
| **Override / False-Positive Proxy %** | `(env_bypasses + unlock_leases + mode_switches) / intervenciones_totales` desagregado por regla. | Fricción excesiva o falsos positivos percibidos por el humano. |
| **Hard Saves vs. Hygiene Nits** | Clasificación ponderada: **`P0`** (Seguridad AST / Anti-Cheat), **`P1`** (Arquitectura / TDD RED-Lock / StopGate), **`P2`** (Modularidad / Formato). | Valor real de protección vs. ruido estético. |
| **Remediation Token Tax** | Cruce exacto `(conversation_id, step_idx)` contra `transcript.jsonl`: tokens consumidos en los turnos posteriores a un `deny` vs. baseline de turnos `allow`. | Costo real en tokens de cada bloqueo. |

### Gate de Salida — Fase 1

1. `BenchmarkTelemetrySink` dentro de presupuesto (`<= 0.15ms` p50, `<= 1 KB/op`, `<= 8 allocs/op`).
2. `0` puntos ciegos en `SessionStart`, `PreToolUse`, `PostToolUse`, `Stop` y CLI (`check`, `unlock`, `mode`).
3. `orchestrar efficacy [--json]` validado contra datos reales de `events.jsonl` + `transcript.jsonl`.

### Requisitos Transversales (Fase 1, Fase 2 y Fase 3)

1. **Filtrado y Categorización Multi-Eje (`repo`, `folder`, `session`):**
   - Schema v2 persiste `repo` (raíz normalizada), `folder` (subcarpeta relativa dentro del repo, ej. `internal/core/app` o `.`), y `conversation_id` (`session`).
   - Todas las superficies (`orchestrar events`, `orchestrar efficacy`, Fase 2 `orchestrar watch` TUI, y Fase 3 `orchestrar ui` Web) permiten filtrar y agrupar por `--repo`, `--folder` (prefijo jerárquico) y `--session` (prefijo de ID).
2. **Narrativa Human-Readable Determinista (CLI, TUI y Web):**
   - Capa centralizada (`internal/core/app/narrative.go`) que traduce cada evento (incluyendo eventos históricos v1) a lenguaje humano claro: **Acción** (*qué hizo el agente/usuario, en qué carpeta/archivo y delta de líneas o comando sanitizado*) + **Resultado** (*qué guardrails evaluó, decisión y motivo/remediación legible*).

---

## 4. FASE 2 — Visualización Nativa en Antigravity + TUI Reactivo 2026

### 2.1 Integración Nativa Antigravity (`1.6.2+`) — Exprimir `0` tokens

Según `plugins.md` y `hooks.md`, Antigravity no ofrece paneles UI persistentes custom para plugins, pero habilita **3 canales nativos de alto valor**:

1. **Tarjetas Inline Zero-Token (`metadata.user_markdown`):** en `SessionStart` (opt-in `[ui] session_banner = true`), devolver `injectSteps` con `systemMessage: ""` y `metadata.user_markdown` con un resumen compacto de gobernanza activa visible solo para el humano (**`0` tokens** consumidos por el modelo).
2. **Live Artifacts (`artifactDirectoryPath`):** `orchestrar report --artifact` escribe un artefacto Markdown + Mermaid dentro del directorio de artefactos de la sesión, inspeccionable al instante con `/artifact`.
3. **MCP Server Read-Only opcional (`mcp_config.json`):** expone tools/resources lazy (`orchestrar_efficacy`, `orchestrar_live_state`) para consultas conversacionales bajo demanda sin ensuciar el contexto base.

### 2.2 TUI en Tiempo Real 2026 (`orchestrar watch`)

- **Stack Go 2026:**
  - **Bubble Tea v2** (`charm.land/bubbletea/v2`) — renderer cell-based de alto rendimiento y `tea.WithAltScreen()`.
  - **Lip Gloss v2** (`charm.land/lipgloss/v2`) — layout declarativo y detección light/dark automática.
  - **Bubbles v2** + **`fsnotify`** — componentes virtualizados y tail reactivo sin polling agresivo.
  - 100% pure Go, `CGO_ENABLED=0`.
- **Regla de aislamiento de performance:** validar con `task bench-hook` que sumar dependencias TUI no añada `> 0.3ms` al cold-start de `hook --pre`. Si excede el presupuesto, compilar el TUI como binario hermano `orchestrar-watch` invocado transparentemente por `orchestrar watch`.
- **Layout de 3 paneles (pensado para un pane lateral en `herdr`):**
  1. **Barra superior de KPIs:** eventos/min, `p50`/`p95`, Hard Saves, Recovery Rate %, estado `TDD RED/GREEN` y Lease TTL restante.
  2. **Matriz de Liveness:** harnesses y adaptadores de lenguaje con estado (`ACTIVE` / `GUARDING` / `SILENT` / `DEGRADED`) y micro-latencia `p50`.
  3. **Stream virtualizado en vivo:** filtros instantáneos (`/` texto, `d` solo deny/ask, `r` repo actual) y drill-down (`Enter`) mostrando evaluación por harness y mensaje de remediación.

---

## 5. FASE 3 — Web Dashboard 2026 (`orchestrar ui` — Command-Center Single Binary)

### 3.1 Stack de Entrega (Zero-Node, Remoto/SSH-Friendly)

- **Backend embebido:** `net/http` + `//go:embed` escuchando en `127.0.0.1:4319` (sin `node_modules`, sin build JS complejo; listo para port-forwarding SSH).
- **Tiempo real:** **SSE (`Server-Sent Events`) + Datastar** (~15KB hypermedia reactivo por fragmentos HTML y signals enviados desde Go).
- **Gráficas de alta frecuencia:** **uPlot** (~45KB HTML5 Canvas) para series de tiempo de latencia, bloqueos y consumo de tokens a 60fps sin saturar el DOM.

### 3.2 Diseño y Estándares Web 2026

- **Bento Command-Center Minimalista:** CSS Grid + `subgrid` + **CSS Container Queries (`@container`)**.
- **Color perceptual `OKLCH`:** tema dark-first de baja fatiga visual, contraste APCA/WCAG AA y cifras alineadas con `font-variant-numeric: tabular-nums`.
- **APIs modernas de plataforma (Baseline 2026):**
  - **View Transitions API** entre vistas (*Live Feed*, *Efficacy & ROI*, *Session Timeline*, *Harness Matrix*).
  - **`<dialog>` + Popover API + CSS Anchor Positioning** para inspección de trazas completas `Pre → Post → Stop`.
  - **`@starting-style`** para animaciones limpias al arribo de eventos SSE.
  - **`content-visibility: auto`** para tablas de eventos extensas.
- **Protocolo obligatorio antes de implementar UI:** consultar primero la skill `modern-web-guidance` y verificar visualmente/a11y con `chrome-devtools` y `a11y-debugging`.

---

## 6. Backlog Posterior (Ítems Derivados — No Fases)

- **Ítem B1 — Auto-Healing Acotado con `herdr` (`orchestrar heal`):**
  - Se desbloquea *después* de que la Fase 1 revele con datos qué fallos reales se repiten.
  - Ante `stop_gate` con reintentos agotados o loops recurrentes de `deny`, genera un **Incident Bundle** determinista (`$PLUGIN_DATA/incidents/<id>.json`).
  - Ejecuta una sesión aislada vía `herdr-ctl.sh spawn tab <worktree>` sobre un **git worktree** (`heal/<id>`) con **`orchestrar mode fix`** activo (tests inmutables), cooldown por `(repo, fingerprint)`, sin auto-push ni merge a `main`, registrando `healed`/`escalated` en `events.jsonl` para medir *Auto-Heal Success Rate*.
- **Ítem B2 — Exportador OTLP / OpenInference (`orchestrar telemetry export`):**
  - Envío opcional *out-of-band* del JSONL v2 hacia Grafana Tempo, Arize Phoenix o coleccionistas OpenTelemetry corporativos.
- **Ítem B3 — Sugerencias Deterministas de Tuning (`orchestrar tune`):**
  - Detecta reglas con alto `Friction Rate` o `Bypass Rate` y propone ajustes concretos en `orchestrar.toml` o mejoras a remediation prompts.
