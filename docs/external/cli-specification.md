# Especificación Formal de CLI de orchestrAR

Este documento define la especificación canónica de la interfaz de línea de comandos (CLI) de `orchestrAR`, detallando sintaxis de comandos, contratos de I/O, códigos de salida POSIX, modelos de datos y el flujo de validación mediante compuertas deterministas.

---

## 1. Comandos Principales

### 1.1 `orchestrar run`
Ejecuta un objetivo de desarrollo o refactorización gobernado por el kernel multi-agente.
```bash
orchestrar run "<goal>" [--autonomous | --interactive] [--budget-tokens N] [--json]
```
- `<goal>`: Cadena descriptiva del objetivo técnico a resolver.
- `--autonomous`: Ejecución continua sin pausas HITL; auto-reparación determinista y reversión si fallan compuertas.
- `--interactive` *(por defecto)*: Pausas para aprobación humana en contratos y operaciones destructivas.
- `--budget-tokens <N>`: Límite duro acumulado de tokens de LLM (ej. `50000`). Corta la ejecución si se sobrepasa.
- `--json`: Emite el payload estructurado final en formato JSON por `stdout`.

### 1.2 `orchestrar status`
Inspecciona el estado de tareas activas y el árbol jerárquico de subagentes (L0 $\rightarrow$ L1 $\rightarrow$ L2).
```bash
orchestrar status [--json]
```
Lee directamente de `harness.db` en modo **SQLite WAL** ($0 tokens) reportando agentes activos, locks concurrentes y presupuesto consumido.

### 1.3 `orchestrar interview` / `grill-me`
Inicia un funnel socrático interactivo de clarificación con el subagente `requirements-analyst`.
```bash
orchestrar interview "<topic>"
# Alias canónico:
orchestrar grill-me "<topic>"
```
Sondea requisitos ambiguos, detecta contradicciones de alcance y genera un PRD modular en `docs/`.

### 1.4 `orchestrar doctor`
Auditoría integral de salud del entorno de ejecución local.
```bash
orchestrar doctor
```
Verifica versión de Python `>=3.10`, presencia de utilitarios (`uv`, `ruff`, `make`), integridad de tablas SQLite WAL y ejecución hermética de compuertas (`scripts/gate_runner.py`).

### 1.5 `orchestrar dashboard`
Inicia el control plane out-of-band ligero para observabilidad en tiempo real.
```bash
orchestrar dashboard [--port 4040]
```
Expone una interfaz reactiva web/TUI en `http://localhost:4040` conectada al flujo de spans sin costo de tokens.

---

## 2. Contratos I/O y Códigos de Salida POSIX

| Canal | Contrato de Comportamiento |
| :--- | :--- |
| **`stdin`** | Captura de tokens HITL y respuestas interactivas. Modo no interactivo ignora `stdin`. |
| **`stdout`** | Ticker in-band monolínea (`\r`); emite payload final `CLIRunResult` en `--json` o resumen legible. |
| **`stderr`** | Alertas de compuertas de seguridad (`[GATE_DENIED]`), errores del kernel y mensajes de circuito. Sanitizado (sin stack traces ni secretos). |

### Códigos de Salida (POSIX Exit Codes)
- **`0` (SUCCESS)**: Ejecución completada exitosamente; todas las compuertas y pruebas en verde.
- **`1` (GATE_ERROR)**: Violación de compuerta de seguridad, fallo sintáctico AST o límite de líneas excedido.
- **`2` (HITL_ABORT)**: Rechazo expreso del operador humano o timeout en solicitud de aprobación.
- **`3` (CIRCUIT_BREAKER)**: Breaker disparado por 3 fallos consecutivos idénticos o límite de auto-heal agotado.

---

## 3. Modelos de Datos

### 3.1 `CLICommandPayload`
Representación tipada de entrada para la invocación del CLI:
```json
{
  "command": "run",
  "goal": "Refactorizar autenticación con JWT",
  "mode": "interactive",
  "budget_tokens": 60000,
  "options": {
    "json": true,
    "port": 4040
  }
}
```

### 3.2 `CLIRunResult`
Payload estructurado entregado en `stdout` al concluir la ejecución:
```json
{
  "run_id": "run-8f3b2a19-32cf-4b41-9452-f72b64d1a011",
  "goal": "Refactorizar autenticación con JWT",
  "status": "success",
  "exit_code": 0,
  "tokens_consumed": 14280,
  "duration_ms": 12450,
  "subagents_spawned": ["tech-architect", "schema-designer", "modular-coder"],
  "artifacts_created": [
    "docs/contracts/auth.md",
    "tests/test_auth_service.py"
  ],
  "error": null
}
```

---

<a id="cli-execution-sequence"></a>
## 4. Secuencia de Ejecución del CLI {#cli-execution-sequence}

```mermaid
sequenceDiagram
    autonumber
    actor User as Operador / CI
    participant CLI as CLI orchestrAR
    participant Kernel as Kernel & Gates (L0)
    participant Lead as Domain Lead (L1)
    participant Worker as Leaf Worker (L2)
    participant WAL as SQLite WAL (harness.db)

    User->>CLI: orchestrar run "<goal>" --interactive
    CLI->>Kernel: Validar flags, entorno y budget
    Kernel->>WAL: Registrar Run & Span L0

    Kernel->>Lead: Spawner: delegar tarea (ej. tech-architect)
    Lead->>Worker: Spawner: subagente leaf (ej. schema-designer)
    Worker->>Kernel: PreToolUse: write_file(contract.md)
    Kernel->>Kernel: Validar límites (<400L, seguridad)
    Kernel-->>Worker: Gate ALLOW
    Worker-->>Lead: send_message(pure_leaf_schema_payload)
    Worker->>Worker: Self-terminate

    alt Compuerta HITL requerida
        Kernel->>User: Solicitud de aprobación interactiva
        User-->>Kernel: Grant token de aprobación
    end

    Lead-->>Kernel: send_message(L1_result)
    Kernel->>WAL: Finalizar spans y telemetría
    Kernel-->>CLI: CLIRunResult (exit_code: 0)
    CLI-->>User: Output estructurado JSON / Resumen final
```
