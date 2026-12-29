# RFC 2026-12-20: `orchestrAR v2` — Plugin Nativo de Gobernanza Determinista para Google Antigravity

- **Estado:** Implementado en v2.0.0 (documento histórico de diseño)
- **Fecha:** 2026-12-20
- **Host objetivo:** Google Antigravity CLI `1.6.1+` (exclusivo)
- **Base de evidencia:** [`docs/analysis/antigravity-orchestrator-comparison.md`](../analysis/antigravity-orchestrator-comparison.md) y [`docs/rfcs/2026-11-06-pluggable-governance-and-shims.md`](2026-11-06-pluggable-governance-and-shims.md)

---

## 1. Resumen y Principios de Diseño

### Visión
`orchestrAR v2` deja de ser un runtime multi-agente para convertirse en un **plugin nativo, delgado y declarativo de gobernanza determinista para Google Antigravity CLI `1.6.1+`**. Toda la orquestación, emparejamiento de modelos, subagentes/worktrees, sandbox OS y entrevistas socráticas se delegan a Antigravity nativo (`Orchestrator`, `invoke_subagent`, `/swarm`, `/boost`, `/teamwork`, `run_workflow` con `schema=` y `with_budget`, `/grill-me`, OS Sandbox y `force_ask`).

El plugin conserva únicamente el núcleo con valor neto verificado:
1. Gates deterministas pre-escritura de modularidad, AST y calidad.
2. TDD RED-Lock stateful + compuerta opcional de artefacto de especificación (Use Cases / User Journeys).
3. Seguridad shell ergonómica (complemento del OS Sandbox, usando `force_ask` nativo).
4. Circuit breaker semántico de no-convergencia.
5. Observabilidad legible por humanos basada en datos nativos reales (y exportador OpenInference/Phoenix opcional).

### Presupuestos Objetivos (Hard Targets)
| Dimensión | `orchestrAR v1` (medido) | `orchestrAR v2` (objetivo) |
| :--- | :--- | :--- |
| **Código core** | `12.217 LOC` (60 scripts + 4 módulos) | **`1.500–2.500 LOC`** (`-80%`) |
| **Suite offline (`0` tokens)** | `70.9s` (`378` tests, `1` fallo) | **`<5s`** |
| **Latencia `PreToolUse` por escritura** | `~350–450ms` (4–5 hooks Python) | **`<=110ms` (Fase 1 Python)** / **`<=30ms` (Fase 2+ Go)** |
| **Contratos de payload** | Depende de campos inexistentes (`callerRole`, `sourceMetadata`, `PostToolUse.result`) | **100% compatible** con `hooks.md` y `plugins.md` de `agy 1.6.1` |
| **Benchmarks** | Sintéticos con constantes hardcodeadas | **Solo mediciones reales** de subproceso y `transcript.jsonl` |

### Mitigación de hooks *fail-open* (Defensa en Profundidad en 2 capas)
Según `hooks.md` oficial de Antigravity `1.6.1`, los hooks de usuario y workspace son síncronos y **fallan abiertos (*fail-open*)** ante excepciones, timeouts, binarios faltantes o JSON inválido. En consecuencia, un hook local **nunca** debe ser la única barrera de integridad:

- **Capa 1 — Feedback rápido en `PreToolUse` (Antigravity):** intercepta escrituras y comandos antes de tocar disco para evitar iteraciones y consumo inútil de tokens. El dispatcher envuelve toda ejecución en un `try/except` explícito que siempre emite JSON válido en `stdout` y valida la instalación mediante `agy plugin validate . --strict --json`.
- **Capa 2 — Backstop *fail-closed* (`lefthook` pre-commit + CI):** ejecuta las **mismas reglas** declaradas en `orchestrar.yaml` (`ruff`, `ast-grep`, linters de arquitectura, `line_budget`). En git hooks y CI cualquier error, timeout o herramienta ausente falla con exit code distinto de cero y bloquea el commit o PR. Adicionalmente, `PreToolUse` bloquea `git commit --no-verify` y `git push --no-verify` para impedir que el agente esquive el backstop.

---

## 2. Investigación de Mercado y Stack Recomendado (No Reinventar la Rueda)

Principio rector: delegar parsing AST, estilo, complejidad ciclomática, arquitectura entre módulos y mutation testing a herramientas probadas del ecosistema (MIT/Apache/BSD), manteniendo código propio únicamente para la lógica específica de gobernanza agéntica que ningún linter cubre.

| Necesidad | Módulo actual `orchestrAR` | Herramienta externa evaluada | Licencia | Overhead / Runtime | Decisión |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **AST / Calidad Python (`C901`, `BLE001`, `S110`, `PLR2004`)** | `scripts/code_quality_gate.py`, `scripts/code_quality_rules.py` | [`ruff`](https://github.com/astral-sh/ruff) (Rust) | MIT | **`7.5ms` mediana** medido localmente (`ruff 0.15.17 --stdin-filename`) | **Adoptar / Envolver** (`code_quality_*.py` Python: **Descartar**) |
| **AST estructural multi-lenguaje (TS/JS, Go, PHP, Ruby)** | Regexes frágiles en `scripts/code_quality_gate.py` | [`ast-grep`](https://github.com/ast-grep/ast-grep) (Rust + Tree-sitter Rust) | MIT | `~10–25ms` CLI (`[No verificado]` local: no instalado; `/usr/bin/sg` es `newgrp`) | **Adoptar / Envolver** |
| **SAST / AST general** | N/A | [`semgrep`](https://github.com/semgrep/semgrep) | LGPL-2.1 (engine) / Pro comercial | `~1–3s` cold start | **Descartar** (en hooks; opcional solo en CI de seguridad) |
| **Lint/formato rápido TS/JS** | Regexes en `code_quality_gate.py` | [`Biome`](https://github.com/biomejs/biome) / [`oxlint`](https://github.com/oxc-project/oxc) | MIT/Apache-2.0 / MIT | `~10–30ms` CLI Rust | **Adoptar** (repos TS/JS) |
| **Arquitectura Python (cross-file)** | No implementado | [`import-linter`](https://github.com/import-linter/import-linter) | BSD-2-Clause | `~0.5–2s` (pre-commit / CI) | **Adoptar** |
| **Arquitectura TS/JS (cross-file)** | No implementado | [`dependency-cruiser`](https://github.com/sverweij/dependency-cruiser) | MIT | `~0.5–3s` (pre-commit / CI) | **Adoptar** |
| **Arquitectura Go (`depguard`, `gocyclo`, `funlen`)** | No implementado | [`golangci-lint`](https://github.com/golangci/golangci-lint) | GPL-3.0 | `~0.5–3s` (pre-commit / CI) | **Adoptar** |
| **Arquitectura PHP (cross-file)** | No implementado | [`deptrac`](https://github.com/deptrac/deptrac) | MIT | `~0.5–2s` (pre-commit / CI) | **Adoptar** |
| **Arquitectura y lint Ruby** | Regexes en `code_quality_gate.py` | [`packwerk`](https://github.com/Shopify/packwerk) + [`rubocop`](https://github.com/rubocop/rubocop) | MIT / MIT | `~1–4s` (pre-commit / CI) | **Adoptar** |
| **Backstop git hooks *fail-closed*** | `lefthook.yml` parcial | [`lefthook`](https://github.com/evilmartians/lefthook) (Go) | MIT | `<15ms` overhead propio | **Adoptar** |
| **Mutation testing Python** | No implementado | [`mutmut`](https://github.com/boxed/mutmut) | MIT | Segundos–minutos (CI / `Verify`) | **Adoptar (opcional)** |
| **Mutation testing TS/JS** | No implementado | [`stryker-js`](https://github.com/stryker-mutator/stryker-js) | Apache-2.0 | Segundos–minutos (CI / `Verify`) | **Adoptar (opcional)** |
| **Mutation testing Go** | No implementado | [`gremlins`](https://github.com/go-gremlins/gremlins) (preferido sobre `go-mutesting`, MIT) | Apache-2.0 | Segundos–minutos (CI / `Verify`) | **Adoptar (opcional)** |
| **Mutation testing PHP** | No implementado | [`infection`](https://github.com/infection/infection) | BSD-3-Clause | Segundos–minutos (CI / `Verify`) | **Adoptar (opcional)** |
| **Mutation testing Ruby** | No implementado | [`mutant`](https://github.com/mbj/mutant) | Dual/Freemium (gratis OSS, pago comercial) | Segundos–minutos (CI / `Verify`) | **Adoptar (opcional; revisar licencia comercial)** |
| **Límites de líneas + delta legacy (`+30L` vs `HEAD`)** | `scripts/check_god_files.py` | Ningún linter estándar cubre delta legacy vs. `git HEAD` | N/A | `<2ms` in-process | **Mantener propio** (podado a `<150 LOC`) |
| **TDD RED-Lock + Spec Artifact Gate** | `scripts/ast_strict_checks.py` (`check_tdd_red_lock`) | No existe nativamente en Antigravity ni en linters | N/A | `<3ms` in-process | **Mantener propio** (evolucionado) |
| **Seguridad shell + `force_ask` + `--no-verify`** | `scripts/command_safety_gate.py` | Complementa OS Sandbox nativo | N/A | `<2ms` in-process | **Mantener propio** (simplificado) |
| **Circuit breaker semántico** | `scripts/semantic_circuit_breaker.py` | Antigravity solo tiene límites gruesos (`MAX_INVOCATIONS`, `with_budget`) | N/A | `<5ms` in-process | **Mantener propio** (estado en `$PLUGIN_DATA`) |
| **Exportador OpenInference / Phoenix** | `scripts/phoenix_exporter.py` | [`Arize Phoenix`](https://github.com/Arize-ai/phoenix) | ELv2 | Out-of-band (`0ms` en hooks) | **Mantener propio (estrictamente opcional)** |
| **Orquestación v1, 14 personas, prefix cache, CLI paralelo, benchmarks sintéticos, `ui_gate`, `grill_me_gate`** | `subagent_lifecycle_gate.py`, `agents/*`, `prefix_cache.py`, `orchestrar_cli.py`, `benchmark_*.py`, etc. | Antigravity nativo (`Orchestrator`, `/swarm`, `/teamwork`, `/boost`, `run_workflow`, `/grill-me`) | N/A | `~200ms`/tool de fricción | **Descartar** |

---

## 3. Separación Determinista vs. Semántica (Pipeline de Calidad)

Regla de arquitectura: **no forzar reglas subjetivas con hacks de regex o AST.** Todo requisito de ingeniería se asigna explícitamente a la capa donde es confiable.

| Área / Regla | Capa Determinista (`PreToolUse` / `lefthook` / CI, `$0`) | Capa Semántica (`run_workflow` / `/grill-me` / `@verifier`, LLM) |
| :--- | :--- | :--- |
| **Planning / Discovery (Use Cases & User Journeys)** | `spec_gate` opcional en `PreToolUse`: verifica existencia de `docs/specs/<slug>.md` o `docs/plans/*.md` con encabezados `## Use Cases` o `## Acceptance Criteria` antes de crear código productivo nuevo (bypass explícito: `ORCHESTRAR_SKIP_SPEC=1`). | `/grill-me` nativo + Planner generan el spec con User Journeys, Use Cases, invariantes de dominio y casos borde antes de escribir código. |
| **TDD con sentido (no solo "existe un test")** | (1) **RED-Lock real:** registra fallos de test en `PostToolUse(run_command)` aprovechando el campo nativo `error` de `hooks.md` (no basta con correr un test que ya pasaba); exige un RED reciente antes de editar código productivo. (2) `ast-grep`/`ruff` bloquea tests vacíos o sin assertions reales (`assert True`, funciones sin `assert`/`expect`/`t.Fatal`). | En `run_workflow` fase `Verify`, un revisor con `schema={"tautological": bool, "missing_use_cases": [...]}` evalúa si los tests prueban realmente los Use Cases. Opcional en modo `red-lock+mutation` (CI): mutation testing (`mutmut`, `stryker-js`, `gremlins`, `infection`) sobre el diff. |
| **God files y modularidad** | `<400L` código (`450L` TSX/UI), `<=25–30L`/función (`ruff`/AST), delta legacy `<=+30L` vs. `HEAD` (`line_budget.py`), complejidad ciclomática `C901 <= 10` (`ruff` / `gocyclo` / `biome`). | Cohesión real de módulos, naming de dominio y decisión de dónde trazar cortes entre responsabilidades. |
| **SOLID / DRY / KISS y *Code as Recipe*** | Solo proxies objetivos: profundidad de anidamiento (`<=3`, incentivando *early returns*), máximo de parámetros por función (`<=5`), y límite de clases/exports principales por archivo. Prohibido intentar "medir SRP o DRY" con regex. | Revisión de legibilidad arriba-abajo (*Code as Recipe*), sobre-abstracción prematura, duplicación accidental vs. acoplamiento y adherencia real a SOLID vía revisor en `run_workflow`. |
| **Arquitectura configurable (Hexagonal, Clean, Custom)** | `PreToolUse` (single-file, rápido): `ast-grep` bloquea imports prohibidos por ruta (ej. `domain/` importando `infrastructure/`). `lefthook`/CI/fase `Verify`: `import-linter`, `dependency-cruiser`, `depguard`, `deptrac` o `packwerk` validan el grafo completo y ciclos. | Diseño de puertos/adaptadores, límites de agregados y contratos entre capas. |
| **Magic strings / numbers y excepciones silenciosas (`catch-all`)** | 100% determinista: `ruff` (`PLR2004`, `BLE001`, `S110`) en Python; `ast-grep` + `biome`/`golangci-lint`/`rubocop` en TS/Go/PHP/Ruby (excluyendo tests, constantes y códigos HTTP en controladores). | Decidir si un literal merece ser enum, value object, constante de dominio o variable de entorno. |
| **Seguridad shell y circuit breaker semántico** | `deny` para destructivos (`rm -rf`, `git reset --hard`, `curl\|sh`, `--no-verify`, dev servers foreground, `sudo` sin `-A`). `{"decision": "force_ask"}` nativo para irreversibles (`git push main`, `prisma migrate`, `coolify`, `wrangler deploy`). Breaker por k-shingles Jaccard `>=0.80` + hash de `git status --porcelain` en `$PLUGIN_DATA/state.jsonl`. | Diagnóstico de causa raíz y replanteo de estrategia cuando el breaker corta un bucle (manejado por el Planner nativo de `Orchestrator`). |

---

## 4. Arquitectura del Plugin y Latencia

### Layout del plugin nativo Antigravity (`plugins.md` + `hooks.md`)
`plugins.md` exige que `hooks.json` resida en la **raíz del plugin** (`<plugin_dir>/hooks.json`) y solo auto-descubre `plugin.json`, `hooks.json`, `rules/`, `skills/` y `mcp_config.json`. Por ello, el script de `run_workflow` se referencia desde `SKILL.md` usando `PLUGIN_ROOT`.

```text
plugins/orchestrar/
├── plugin.json                      # Manifiesto nativo (name, version, author, repository)
├── hooks.json                       # Raíz obligatoria (plugins.md); single-dispatcher
├── rules/
│   └── AGENTS.md                    # Reglas concisas (<120L): Spec -> TDD -> Recipe
├── skills/
│   └── spec-tdd-workflow/
│       └── SKILL.md                 # Progressive disclosure; invoca workflows/spec_tdd_loop.py
├── workflows/
│   └── spec_tdd_loop.py             # Script run_workflow nativo (invocado vía ScriptPath)
└── dispatcher/
    ├── orchestrar_hook.py           # Entrypoint único (Fase 1; luego bin/orchestrar-hook en Go si aplica)
    ├── config.py                    # Cargador orchestrar.yaml + defaults zero-config
    ├── checks/
    │   ├── line_budget.py           # Límites de archivo/función + delta legacy vs. HEAD
    │   ├── tdd_lock.py              # Spec gate + RED-Lock real + estado en $PLUGIN_DATA
    │   ├── shell_safety.py          # Reglas shell + force_ask nativo + bloqueo --no-verify
    │   ├── external_runner.py       # Wrappers ruff / ast-grep / linters de stack
    │   └── breaker.py               # SemanticCircuitBreaker (k-shingles + git digest)
    └── report.py                    # CLI Markdown/HTML desde transcript.jsonl + events.jsonl
```

### Configuración mínima de `hooks.json` (Single-Dispatcher)
- **`PreToolUse`** (`matcher`: `write_file|edit_file|write_to_file|replace_file_content|run_command`): ejecuta **1 único comando** `python3 ./dispatcher/orchestrar_hook.py --pre`. Cero hooks en `read_file`, `search_web` o herramientas de lectura.
- **`PostToolUse`** (`matcher`: `run_command`): ejecuta `python3 ./dispatcher/orchestrar_hook.py --post-test` **únicamente** para registrar el resultado RED/GREEN de test runners usando el campo `error` nativo de `PostToolUse` (sin leer `result`, que no existe en `hooks.md`).
- **Cero** hooks `PostToolUse` en escrituras de archivos. **Cero** hooks `PostInvocation`.

### Presupuesto real de latencia por `write_file`
| Implementación | Desglose por llamada | Latencia end-to-end |
| :--- | :--- | :--- |
| **`orchestrAR v1` (actual)** | 4–5 subprocesos Python (`gate_runner --pre`, `subagent_lifecycle_gate --pre-tool-check`, `gate_runner --post`, `tool_telemetry_gate`, `PostInvocation`) | **`~350–450ms`** |
| **`v2` Fase 1 (Python single-dispatcher)** | 1 cold-start CPython (`~85–90ms`) + checks in-process (`~3–5ms`) + `ruff --stdin` (`~7.5ms` medido) o `ast-grep` (`~10–25ms`) | **`~95–120ms`** (**3.5–4× más rápido**) |
| **`v2` Fase 2+ (Go thin binary, diferido)** | 1 cold-start Go (`~2–4ms`) + checks in-process (`<1ms`) + `ruff` (`~7.5ms`) o `ast-grep` (`~10–25ms`) | **`~11–30ms`** |

### Integración con `run_workflow` (sin máquina de estados L0→L1→L2)
`workflows/spec_tdd_loop.py` delega la ejecución a las primitivas nativas documentadas en `run-workflow/SKILL.md`:

```python
async def run_feature(scope):
    phase("Spec")
    spec = await agent(
        f"Redactar Use Cases y User Journeys para: {args['task']}",
        schema={"type": "object", "required": ["spec_path", "use_cases"], "properties": {"spec_path": {"type": "string"}, "use_cases": {"type": "array", "items": {"type": "string"}}}},
        role="Spec Author",
    )
    phase("TDD-RED")
    red = await agent(
        f"Escribir tests que fallen contra {spec['spec_path']} (prohibido tocar código productivo).",
        schema={"type": "object", "required": ["test_cmd", "red_verified"], "properties": {"test_cmd": {"type": "string"}, "red_verified": {"type": "boolean"}}},
        role="Test Author",
    )
    phase("Implement")
    await agent(
        f"Implementar lo mínimo para poner en verde `{red['test_cmd']}` siguiendo Code as Recipe.",
        schema={"type": "string"},
        role="Implementer",
    )
    phase("Verify")
    review = await agent(
        f"Auditar si los tests cubren {spec['use_cases']} (sin tautologías) y revisar SOLID/DRY/KISS/Recipe.",
        schema={"type": "object", "required": ["tautological", "missing_use_cases", "recipe_notes"], "properties": {"tautological": {"type": "boolean"}, "missing_use_cases": {"type": "array", "items": {"type": "string"}}, "recipe_notes": {"type": "string"}}},
        role="Quality Reviewer",
    )
    log("tokens:", tokens_used(scope))
    return review

result = await with_budget(run_feature, max_tokens=200_000, max_agents=4, max_seconds=600)
```

---

## 5. ADR — Lenguaje del Dispatcher (Python vs. Go vs. Rust)

**Contexto:** Antigravity ejecuta hooks síncronos como subprocesos (`type: "command"`). Debemos elegir el lenguaje del entrypoint único (`dispatcher/`) optimizando latencia **end-to-end**, facilidad de empaquetado dentro de `PLUGIN_ROOT`, esfuerzo de migración y TCO para un mantenedor único.

| Criterio | Opción A: Python consolidado | Opción B: Go thin binary | Opción C1: Rust thin binary | Opción C2: Rust + `ast-grep-core` / `tree-sitter` embebido |
| :--- | :--- | :--- | :--- | :--- |
| **Cold-start propio** | `~85–90ms` (medido en v1) | `~2–4ms` | `~1–3ms` | `~1–3ms` |
| **Latencia end-to-end (con `ruff` `7.5ms` / `ast-grep` `~15ms`)** | **`~95–120ms`** | **`~11–30ms`** | **`~10–28ms`** | **`~5–10ms`** (solo single-file; NO evita linters cross-file) |
| **Empaquetado en `PLUGIN_ROOT`** | Trivial: 1 carpeta de scripts portables (cualquier OS con Python 3.10+). | Matriz precompilada `linux/darwin/windows × amd64/arm64` en `PLUGIN_ROOT/bin/`; cross-compilación trivial sin CGO. | Matriz precompilada multi-OS; requiere toolchain/cross o CI matrix. | Matriz compleja + binarios pesados (~15–30MB por gramáticas `tree-sitter-*`). |
| **Esfuerzo de migración desde v1** | **Bajo** (1–2 días): podar y consolidar módulos ya probados. | **Medio** (1–2 semanas): reescribir lógica JSON/YAML/line-delta/breaker/TDD-lock. | **Alto** (2–3 semanas): reescritura completa. | **Muy alto** (4+ semanas): reescritura + mantenimiento de gramáticas y reglas en Rust. |
| **TCO mantenedor único** | **Muy bajo** | **Bajo** | **Medio** | **Alto** (updates de crates `tree-sitter-*`, FFI/version skew, compilación lenta) |

### Decisión y Timing
1. **Fase 1 (default inmediato): Opción A — Python single-dispatcher.** Reduce ~75% la latencia actual (`~400ms` → `~100ms`), reutiliza los módulos verificados de v1 y evita complejidad de distribución multi-plataforma mientras validamos el diseño de `orchestrar.yaml` y la ergonomía real del plugin.
2. **Reescritura diferida (Fase 2+, condicional): Opción B — Go thin static binary.** Activar **únicamente** si tras 60 días de uso real los logs de `$PLUGIN_DATA/events.jsonl` muestran que la latencia de `~100ms` degrada la experiencia (ej. swarms con docenas de escrituras/min o p95 `>150ms`). Go supera a C1 por cross-compilación sin CGO y menor TCO.
3. **Descartar Opción C2 (Rust con `ast-grep-core`/`tree-sitter` embebido).** Aunque `ast-grep-core` (MIT) ofrece excelente throughput en Rust puro, el ahorro marginal de `~10–20ms` sobre invocar `ast-grep`/`ruff` por CLI no justifica mantener gramáticas para 5 lenguajes en un plugin personal ni elimina la necesidad de correr `import-linter`, `dependency-cruiser`, `golangci-lint`, `deptrac` o `packwerk` en CI.

---

## 6. Configuración Declarativa (`orchestrar.yaml`)

### Ejemplo completo y realista
```yaml
version: 2

enforcement:
  pre_tool_use: true
  backstop: lefthook               # lefthook | ci | none
  fail_behavior_note: "PreToolUse en Antigravity es fail-open; lefthook/CI es fail-closed."

spec_gate:
  enabled: false                   # Activar por proyecto cuando se requiera Spec -> TDD
  paths: ["docs/specs/", "docs/plans/"]
  required_sections: ["Use Cases", "Acceptance Criteria"]
  skip_env: ORCHESTRAR_SKIP_SPEC

tdd:
  mode: red-lock                   # off | red-lock | red-lock+mutation
  red_window_seconds: 600
  require_real_failure: true       # Exige exit != 0 previo en PostToolUse(run_command)
  block_empty_tests: true
  skip_env: SKIP_TDD_RED_LOCK
  mutation:
    min_score: 70
    run_on: ci                     # ci | verify (nunca en PreToolUse)

limits:
  max_file_lines: 400
  max_tsx_lines: 450
  max_function_lines: 25
  max_cyclomatic_complexity: 10
  max_nesting_depth: 3
  max_params: 5
  legacy_max_delta_lines: 30

quality:
  forbid_catch_all: true
  forbid_magic_literals: true
  ignore_paths:
    - "**/tests/**"
    - "**/migrations/**"
    - "**/*.generated.*"
    - "**/*.d.ts"

architecture:
  preset: hexagonal                # hexagonal | clean | custom
  layers:
    domain:
      paths: ["src/domain/**", "internal/domain/**"]
      forbidden_imports: ["infrastructure", "application", "adapters", "http", "sql"]
    application:
      paths: ["src/application/**", "internal/app/**"]
      forbidden_imports: ["infrastructure", "adapters"]
    infrastructure:
      paths: ["src/infrastructure/**", "internal/infra/**"]
      allowed_imports: ["domain", "application"]

safety:
  block_no_verify: true
  block_foreground_dev_servers: true
  require_sudo_askpass: true
  rtk_rewrite: auto                # auto | off
  deny_patterns:
    - "rm -rf /"
    - "git reset --hard"
    - "curl .* \\| (ba|z)?sh"
  force_ask_patterns:
    - "git push .* (main|master)"
    - "prisma migrate"
    - "rails db:(migrate|rollback|reset|drop)"
    - "coolify"
    - "wrangler (deploy|delete)"

circuit_breaker:
  enabled: true
  similarity_threshold: 0.80
  max_stagnant_turns: 3

stacks:
  python:
    detect: ["pyproject.toml", "setup.py"]
    pre_write: ["ruff check --no-cache --select C901,BLE001,S110,PLR2004 --stdin-filename {file} -"]
    arch_ci: ["lint-imports"]
    mutation: ["mutmut run --paths-to-mutate {changed}"]
  go:
    detect: ["go.mod"]
    pre_write: ["ast-grep scan --rule .orchestrar/rules/go.yml {file}"]
    arch_ci: ["golangci-lint run"]
    mutation: ["gremlins unleash {changed_pkg}"]
  typescript:
    detect: ["package.json", "tsconfig.json"]
    pre_write: ["biome check --stdin-file-path={file}"]
    arch_ci: ["npx depcruise src --config .dependency-cruiser.cjs"]
    mutation: ["npx stryker run"]
  php:
    detect: ["composer.json"]
    pre_write: ["ast-grep scan --rule .orchestrar/rules/php.yml {file}"]
    arch_ci: ["vendor/bin/deptrac analyse"]
    mutation: ["vendor/bin/infection --min-msi=70"]
  ruby:
    detect: ["Gemfile"]
    pre_write: ["rubocop --stdin {file} --format quiet"]
    arch_ci: ["bundle exec packwerk check"]
    mutation: ["bundle exec mutant run"]

observability:
  events_log: "${PLUGIN_DATA}/events.jsonl"
  max_events_mb: 10
  cost_rates_usd_per_1m: {}        # Opcional; si está vacío muestra tokens sin USD inventado
  phoenix:
    enabled: false
    endpoint: "http://localhost:6006/v1/traces"
```

### Defaults Zero-Config (repos sin `orchestrar.yaml`)
- **Autodetección de stack** por archivos raíz (`pyproject.toml`, `go.mod`, `package.json`, `composer.json`, `Gemfile`).
- **`spec_gate`:** `false` (evita fricción en repos exploratorios o fixes rápidos).
- **`tdd.mode`:** `red-lock` activo únicamente cuando se escribe código productivo bajo `src/`, `app/`, `lib/` o `internal/` (exento en repos sin tests).
- **`limits`:** `400L` código / `450L` TSX / `+30L` legacy / `25L` función.
- **`safety`:** `block_no_verify`, `block_foreground_dev_servers`, `require_sudo_askpass` y `force_ask_patterns` activos siempre.
- **Degradación limpia:** si un binario externo (`ruff`, `ast-grep`, `biome`, etc.) no existe en `PATH`, `PreToolUse` registra `status: skipped_missing_tool` en `events.jsonl` y continúa sin bloquear; `orchestrar doctor` reporta qué binarios faltan. En `lefthook`/CI sí falla explícitamente.

---

## 7. Observabilidad Human-Readable y Gasto de Tokens

`orchestrAR v2` **no mantiene una base SQLite `harness_telemetry.db` paralela** por defecto ni estima tokens con fórmulas sintéticas. Usa exclusivamente las fuentes reales de Antigravity `1.6.1`:

1. **`transcript.jsonl`** (entregado en cada hook vía `stdin.transcriptPath`): verificado localmente en esta sesión que cada entrada `PLANNER_RESPONSE` contiene campos reales `step_index`, `model`, `input_tokens`, `cache_read_tokens`, `output_tokens`, `created_at` y `tool_calls`.
2. **`agy usage --json`:** cuota real de cuenta (5h/semanal o Team/Workspace).
3. **`run_workflow` `tokens_used(scope)` / `with_budget(...)`:** gasto exacto por workflow.
4. **`$PLUGIN_DATA/events.jsonl`** (append-only, rotación a `10MB`): único log propio, exclusivamente para eventos que Antigravity no persiste: `{ts, conversation_id, step_idx, rule, decision, reason, latency_ms, tool_missing}`.

### Comparativa de superficies de reporte
| Superficie | Uso | Pros | Contras | Decisión |
| :--- | :--- | :--- | :--- | :--- |
| **`orchestrar report` (CLI Markdown/tabla)** | Resumen post-sesión o por `--conversation <id>` | `0` daemons, `0` dependencias, legible en terminal y pegable en PRs: pasos, tokens reales (`input`, `cache_read` + `% hit`, `output`), bloqueos por regla, disparos del breaker y p50/p95 real de latencia de hooks. | No interactivo. | **Default (Fase 3)** |
| **`orchestrar report --html`** | Archivo HTML estático single-file bajo demanda | Reemplaza el daemon `telemetry_server.py` (SSE) sin dejar puertos abiertos ni procesos vivos. | Snapshot estático al momento de generar. | **Secundario (Fase 3)** |
| **`phoenix_exporter.py` (OTLP / OpenInference)** | Equipos con Arize Phoenix activo | Trazas jerárquicas en UI profesional (`http://localhost:6006`), `0ms` en hooks (lee `transcript.jsonl` + `events.jsonl` out-of-band). | Requiere dependencias opcionales (`arize-phoenix`, `opentelemetry-sdk`) y licencia ELv2 para self-host. | **Opcional (opt-in)** |

---

## 8. Plan de Migración por Fases

### Fase 0 — Congelación y Poda (`archive/kernel-v1`)
- **Acciones:** crear tag/rama `archive/kernel-v1` para preservar historial completo. Eliminar los ~45 scripts redundantes (`subagent_lifecycle_gate.py`, `subagent_lifecycle_helpers.py`, `subagent_contracts.py`, `epic4_lifecycle_bridge.py`, `compile_agents.py`, `agent_installer.py`, `prefix_cache.py`, `grill_me_gate.py`, `ui_gate.py`, `fast_path_gateway.py`, `orchestrar_cli.py`, `hitl_approval_manager.py`, `evals_harness.py`, `benchmark_*.py`), los 14 `agents/*/agent.md` y tests acoplados. Corregir `README.md` y unificar constitución en `<120L`.
- **Riesgo:** bajo (todo queda recuperable en `archive/kernel-v1`).
- **Verificación:** `git diff --stat` + `wc -l` core `<2.500` + `python3 -m unittest discover -s tests` en `<5s`.

### Fase 1 — Plugin Nativo v2 + Single Dispatcher + `orchestrar.yaml`
- **Archivos nuevos/consolidados:** `plugins/orchestrar/plugin.json`, `plugins/orchestrar/hooks.json`, `plugins/orchestrar/rules/AGENTS.md`, `dispatcher/orchestrar_hook.py`, `dispatcher/config.py`, `dispatcher/checks/{line_budget.py,tdd_lock.py,shell_safety.py,breaker.py}` y actualización de `lefthook.yml` para paridad *fail-closed*.
- **Riesgo:** medio (ajuste exacto de claves protojson en `hooks.json`).
- **Verificación:** `agy plugin validate plugins/orchestrar --strict --json`, suite unitaria `<5s`, y benchmark real de subproceso (`mediana <=110ms`).

### Fase 2 — Wrappers Externos + `run_workflow`
- **Archivos nuevos:** `dispatcher/checks/external_runner.py` (`ruff`, `ast-grep`, `biome`, `golangci-lint`, `rubocop`, linters de arquitectura y runners de mutation testing), `skills/spec-tdd-workflow/SKILL.md`, `workflows/spec_tdd_loop.py`.
- **Riesgo:** medio (variabilidad de binarios instalados en cada máquina).
- **Verificación:** tests de integración sobre fixtures mínimos (Python + stacks priorizados) y corrida real de `run_workflow` sobre una tarea pequeña verificando `Spec -> RED -> Implement -> Verify`.

### Fase 3 — Observabilidad Human-Readable + Revisión ADR Go
- **Archivos nuevos:** `dispatcher/report.py` (`orchestrar report` CLI y `--html`), adaptación opcional de `scripts/phoenix_exporter.py` para leer `transcript.jsonl` + `events.jsonl`.
- **Riesgo:** bajo (cambios de esquema de `transcript.jsonl` entre versiones de `agy`).
- **Verificación:** ejecutar `orchestrar report` contra un `transcript.jsonl` real comprobando cuadre exacto de `input_tokens`, `cache_read_tokens` y `output_tokens`. Tras 60 días, revisar p95 de `events.jsonl` para decidir si ejecutar la Opción B (Go).

---

## 9. Tradeoffs, Riesgos y Preguntas Abiertas

### Tradeoffs deliberados
- **Sin portabilidad multi-CLI:** nos acoplamos limpiamente a Antigravity `1.6.1+` a cambio de eliminar una capa abstracta de adaptadores que nadie mantiene.
- **Sin RBAC / write-whitelists por rol de subagente:** mientras `hooks.md` no exponga `callerRole`, simularlo es teatro de seguridad.
- **Sin mutation testing síncrono en `PreToolUse`:** solo en CI o fase `Verify` (es demasiado lento para bloquear por archivo).
- **Sin daemon SSE permanente por defecto:** preferimos reporte CLI/HTML bajo demanda.

### Riesgos y mitigaciones
- **Deriva de esquema en `transcript.jsonl`:** aislar el parser en un único módulo con fallback defensivo si cambian nombres de campos.
- **Herramientas externas ausentes en `PATH` (`ast-grep`, `ruff`, etc.):** degradación limpia + advertencia en `orchestrar doctor` en `PreToolUse`, y fallo duro en `lefthook`/CI.
- **Fatiga por falsos positivos (`spec_gate`, `PLR2004`):** mantener `spec_gate: false` por defecto y excluir tests/constantes/códigos HTTP en reglas de magic literals.

### Decisiones abiertas (requieren aprobación antes de Fase 0)
1. **Lenguaje del dispatcher:** ¿Confirmar **Opción A (Python single-dispatcher)** en Fase 1 y diferir Go (Opción B) a los 60 días según p95 real, o invertir en Go desde el día 1?
2. **Defaults de `spec_gate` y `tdd.mode`:** ¿Dejar `spec_gate` en `off` (opt-in vía `orchestrar.yaml`) y `tdd.mode: red-lock` activo por defecto bajo `src/`, o ambos opt-in?
3. **Ubicación de `phoenix_exporter.py`:** ¿Conservarlo dentro de este repositorio como extra opcional o extraerlo a un repo/paquete independiente?
4. **Priorización de stacks en Fase 2:** ¿Empezar con **Python + TypeScript** (o **Python + Go**) con fixtures completos y añadir PHP/Ruby después?

---

## 10. Fuentes

### Documentación oficial y CLI local de Google Antigravity
- `agy --version` → `1.6.1`, `agy plugin --help`, `agy usage --help`
- `https://antigravity.google/docs/models.md`
- `https://antigravity.google/docs/hooks.md` (espejo local: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/hooks.md`)
- `https://antigravity.google/docs/plugins.md` (espejo local: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/agy-customizations/docs/plugins.md`)
- `https://antigravity.google/docs/permissions.md` y `https://antigravity.google/docs/sandbox.md`
- `https://antigravity.google/docs/features.md` y `https://antigravity.google/docs/cli/reference.md`
- Skill integrado `agy 1.6.1`: `/home/mpineda/.gemini/antigravity-cli/builtin/skills/run-workflow/SKILL.md`
- Medición local real en este entorno: `ruff 0.15.17` (`7.5ms` mediana vía `--stdin-filename`) y estructura de `transcript.jsonl` (`input_tokens`, `cache_read_tokens`, `output_tokens`).

### Herramientas y librerías externas verificadas
- `ruff` (MIT): `https://github.com/astral-sh/ruff`
- `ast-grep` / `ast-grep-core` (MIT): `https://github.com/ast-grep/ast-grep`
- `semgrep` (LGPL-2.1 / comercial Pro): `https://github.com/semgrep/semgrep`
- `Biome` (MIT/Apache-2.0): `https://github.com/biomejs/biome`
- `oxc` / `oxlint` (MIT): `https://github.com/oxc-project/oxc`
- `import-linter` (BSD-2-Clause): `https://github.com/import-linter/import-linter`
- `dependency-cruiser` (MIT): `https://github.com/sverweij/dependency-cruiser`
- `golangci-lint` (GPL-3.0): `https://github.com/golangci/golangci-lint`
- `deptrac` (MIT): `https://github.com/deptrac/deptrac`
- `packwerk` (MIT): `https://github.com/Shopify/packwerk`
- `rubocop` (MIT): `https://github.com/rubocop/rubocop`
- `lefthook` (MIT): `https://github.com/evilmartians/lefthook`
- `mutmut` (MIT): `https://github.com/boxed/mutmut`
- `stryker-js` (Apache-2.0): `https://github.com/stryker-mutator/stryker-js`
- `gremlins` (Apache-2.0): `https://github.com/go-gremlins/gremlins`
- `infection` (BSD-3-Clause): `https://github.com/infection/infection`
- `mutant` (Dual/Freemium): `https://github.com/mbj/mutant`
- `Arize Phoenix` (ELv2): `https://github.com/Arize-ai/phoenix`

### Documentos internos del repositorio
- `docs/analysis/antigravity-orchestrator-comparison.md`
- `docs/rfcs/2026-11-06-pluggable-governance-and-shims.md`
