# Antigravity CLI `1.6.2` — Verificación de Contratos de Hooks (Fase 0)

Fecha: `2026-12-24`
Versión CLI instalada: `agy --version` -> **`1.6.2`**
Fuente oficial local: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/hooks.md`

## Resultados Verificados

| Evento / Capacidad | Estado en CLI `1.6.2` | Impacto en `orchestrAR v2.x` |
| :--- | :--- | :--- |
| **`PostToolUse` (`result` / `exit_code`)** | **No expuesto en `stdin`.** Solo envía `toolCall`, `stepIdx`, `error` (vacío cuando `run_command` termina con `exit_code != 0`) y campos comunes. `stdout` acepta solo `{}` o `overwriteResult`. | **Kill/Pivot Trigger #2 NO se activa.** Se mantiene `internal/adapters/harnesses/tdd_transcript.go` (lectura de cola + resolución diferida vía `PendingStepIdx` sobre `transcript.jsonl`). |
| **`PreToolUse` (metadatos de agente/perfil)** | **No expuestos.** No emite `agent_name`, `callerRole`, `profile` ni `tool_profile` (Spec 1.1.0). | En Fase 5, el adaptador `agentplugins` queda detrás de `--format agentplugins` (conservando el adaptador nativo con `force_ask` como default). En Fase 6, el prefiltro Nivel 0 omite matching por perfil de agente. |
| **`Stop`** | **Soportado nativamente.** `stdin` incluye `executionNum`, `terminationReason` (`NO_TOOL_CALL`, `MAX_INVOCATIONS`, `ERROR`, `USER_CANCELED`, etc.), `error`, `fullyIdle` y `continuationActive` (bool). `stdout` acepta `{"decision":"continue","reason":"..."}`. | Fase 4 se implementa sobre el contrato nativo real usando `continuationActive` + contador persistido por conversación/sesión para respetar `stop.max_retries`. |
| **Manejo de errores en hooks de usuario/workspace** | `PreToolUse`, `PostToolUse` y `Stop` son síncronos y **fail-open** ante errores, timeouts o exit code distinto de `0`. | Los controles críticos de seguridad (`shell_safety`, `anti_cheat_guard`, errores de config/pánico en `hook --pre`) deben capturar el error, salir con código **`0`** y emitir `{"decision":"deny","reason":"..."}` en `stdout`. |

## Notas de Diagnóstico
- No se modificó `~/.gemini/config/hooks.json` ni `~/.gemini/config/plugins/orchestrar/` durante esta verificación.
- El comportamiento real de `PostToolUse` ya había sido comprobado en vivo contra `transcript.jsonl` (`step_index: 447`, `status: "DONE"`, `exit_code: 1`, `error: ""`).
