---
id: epic-roadmap-modern-ai-project
title: "Roadmap de Épicas: Ciclo de Vida Integral para Proyectos Modernos de Inteligencia Artificial"
status: in_progress
created: 2026-11-08
type: roadmap
---

# Roadmap de Épicas: Ciclo de Vida Integral para Proyectos Modernos de IA

## 1. Resumen Ejecutivo

Este documento define el roadmap técnico y metodológico a nivel de **Épicas de Producto e Ingeniería** para gobernar el ciclo de vida completo de un sistema basado en agentes de IA modernos, transitando de forma robusta desde *greenfield* hasta operación en producción a escala.

El núcleo fundacional del sistema reside en el **Kernel de Gobernanza Determinista**: un motor que combina ejecución One-shot gobernada, validación estática de invariantes AST en pre-tool use, Fast-Path heurístico sin consumo de tokens (<5ms), Modos de Ejecución Dual (`--autonomous` / `--interactive`), Model Tiering asimétrico de costo/latencia, Visibilidad Dual (In-band Single-line Ticker + Dashboard reactivo SQLite WAL) y Alineación Nativa interactiva (*Grill-Me* funnel).

---

## 2. Topología y Dependencias entre Épicas

```mermaid
flowchart TD
    E1["EPIC-1: Kernel de Gobernanza Determinista,<br/>Contratos & Radical Visibility"] --> E2["EPIC-2: Tooling Determinista,<br/>DevEx & Package Mgmt"]
    E1 --> E6["EPIC-6: Docs-as-Code, SSoT<br/>& Governance"]
    E2 --> E3["EPIC-3: Testing, Evals Deterministas<br/>& Benchmarking"]
    E2 --> E4["EPIC-4: Arquitectura de Latencia,<br/>Fast-Path & Circuit Breakers"]
    E3 --> E5["EPIC-5: Observabilidad Integral,<br/>Telemetría & Linaje"]
    E4 --> E5
    E5 --> E7["EPIC-7: Ciclo de Vida de Datos,<br/>Contexto Dinámico & Memoria"]
    E6 --> E7

    classDef core fill:#2d3748,stroke:#4a5568,stroke-width:2px,color:#fff;
    classDef foundation fill:#1a365d,stroke:#2b6cb0,stroke-width:2px,color:#fff;
    classDef runtime fill:#22543d,stroke:#38a169,stroke-width:2px,color:#fff;
    classDef ops fill:#5f370e,stroke:#d69e2e,stroke-width:2px,color:#fff;

    class E1,E6 foundation;
    class E2,E4 core;
    class E3,E5 ops;
    class E7 runtime;
```

---

## 3. Detalle Exhaustivo de Épicas

### EPIC-1: Kernel de Gobernanza Determinista, Contratos & Radical Visibility — ✅ Completado
*Aislamiento estricto de agentes, contratos Pydantic deterministas, invariantes AST pre-tool use, fast-path de costo cero y visibilidad radical dual.*

- **Objetivo:** Establecer el motor de gobernanza que erradica el no-determinismo, el bucle descontrolado de tokens y la "caja ciega" (*The Blind Box Problem*). Garantiza ejecución one-shot predecible bajo contratos estrictos, barreras AST antes de mutar código, desvío heurístico sin LLM, model tiering asimétrico y observabilidad simultánea por CLI y dashboard local.
- **Arquitectura y Capacidades Clave:**
  - **Jerarquía Asimétrica de Roles (L0-L2):**
    - L0: Orquestador Raíz / Router de Políticas.
    - L1: Leads de Dominio (Arquitectura, Producto, Ingeniería).
    - L2: Workers Especialistas Efímeros (`modular-coder`, `test-builder`, `tech-researcher`, `requirements-analyst`, `schema-designer`).
  - **Modo Dual de Operación:**
    - `--autonomous`: Ejecución desatendida gobernada por hard-limits, budgets de tokens y fallbacks estrictos.
    - `--interactive`: Flujo colaborativo con compuertas humanas en bucle (HITL) para decisiones de arquitectura o refactor.
  - **Model Tiering Asimétrico:** Modelos Frontier para L0/L1; modelos Fast-Lite para L2 atómicos y formateo.
  - **Invariantes AST PreToolUse:** Inspección sintáctica inmediata previa a ejecución de herramientas de edición para bloquear código deficiente en origen.
  - **Zero-Token Fast-Path Gateway:** Clasificador regex/lógico local de latencia <5ms para tareas deterministas sin coste de LLM.
  - **Alineación Grill-Me Nativa:** Detección de ambigüedad con activación inmediata de entrevista socrática estructurada.
  - **Visibilidad Dual:** CLI In-band Ticker unilínea (<100ms) + SQLite WAL local event streaming para TUI/Web Dashboard.

#### Sprints Atómicos de Implementación ("Puntos de Ataque" de EPIC-1):

```mermaid
flowchart LR
    S1["Slice 1.1<br/>Zero-Token Heuristics Gateway"] --> S2["Slice 1.2<br/>Pydantic Contract Layer"]
    S2 --> S3["Slice 1.3<br/>PreToolUse AST Invariant Engine"]
    S2 --> S4["Slice 1.4<br/>Dual Visibility System"]
    S2 --> S5["Slice 1.5<br/>Native Grill-Me Step"]
    S3 & S4 & S5 --> S6["Slice 1.6<br/>Promptfoo CI Evals"]
```

1. **Slice 1.1: Zero-Token Heuristics Gateway & Fast-Path Classifier (<5ms, $0 token bypass)** — ✅ Completado
   - *Definición:* Interceptor síncrono en el punto de entrada que evalúa comandos e intenciones deterministas mediante reglas regex, AST y analizadores locales sin invocar ningún LLM.
   - *Aristas Técnicas:* Detección de comandos de tooling (`task --list`, `git status`, linters, queries estáticas de archivos); bypass de $0 y tiempo de despacho p99 <5ms; fallback transparente al router L0 sólo si requiere descomposición semántica.
   - *Entregables:* Módulo clasificador heurístico, suite de pruebas unitarias con benchmarks de latencia y suite de patrones reconocidos.

2. **Slice 1.2: Pydantic Contract Layer & Strict Leaf Schemas (comunicación inter-agentes tipada)** — ✅ Completado
   - *Definición:* Capa formal de validación de esquemas que prohíbe el texto libre desestructurado entre agentes L0, L1 y L2, forzando contratos JSON estrictos validados por Pydantic v2.
   - *Aristas Técnicas:* Modelos para mensajes de entrada/salida de subagentes, payload tipado de resultados de herramientas, serialización y validación estricta de esquemas sin markdown suelto; rechazo inmediato con código de error ante payload malformado.
   - *Entregables:* Paquete de schemas Pydantic para cada rol, middleware de validación de mensajes y tests de validación sintáctica.

3. **Slice 1.3: PreToolUse AST Invariant Engine (Hard-block >400L file, >25L func, bare except, RED lock)** — ✅ Completado
   - *Definición:* Hook de intercepción en tiempo de ejecución montado sobre `edit_file` / `write_file` que compila el código resultante en AST antes de persistirlo y bloquea la operación si transgrede invariantes de calidad.
   - *Aristas Técnicas:* Análisis sintáctico ultra-rápido en Python/Rust; rechazo automático ante archivos >400 líneas, funciones >25 líneas, captura ciega de excepciones (`bare except`), o edición de código productivo si el estado de pruebas no está bloqueado en RED verificado.
   - *Entregables:* Hook PreToolUse AST Engine, catálogo de invariantes estáticas, tests unitarios de intercepción preventiva.

4. **Slice 1.4: Dual Visibility System (CLI In-band Single-line Ticker + SQLite WAL Event Broadcaster)** — ✅ Completado
   - *Definición:* Sistema de telemetría de doble canal que informa en tiempo real las operaciones del agente en la terminal y transmite eventos a un bus local desacoplado.
   - *Aristas Técnicas:* Canal in-band con ticker unilínea ANSI no invasivo (etapa, herramienta activa, tiempo transcurrido, tokens parciales); canal out-of-band emitiendo eventos a base de datos SQLite en modo WAL para ser consumidos por un Dashboard local (TUI o Web ligera) sin degradar la latencia del agente principal.
   - *Entregables:* Módulo Ticker CLI, emisor de eventos SQLite WAL, schema transaccional de eventos y reproductor básico de eventos.

5. **Slice 1.5: Native Grill-Me Alignment Step (funnel automático para tareas ambiguas)** — ✅ Completado
   - *Definición:* Compuerta de alineación obligatoria de requerimientos ante solicitudes ambiguas, delegando en el subagente `requirements-analyst` para ejecutar entrevistas socráticas concisas antes de autorizar planes o código.
   - *Aristas Técnicas:* Detección de vacíos de requerimientos mediante umbral de completitud; bloqueo de transiciones de estado hasta resolver casos de borde, criterios de aceptación y non-goals; interfaz de preguntas compactas directa al usuario.
   - *Entregables:* Protocolo de activación de Grill-Me, plantilla estructurada de entrevista socrática y tests de integración del funnel.

6. **Slice 1.6: Promptfoo Evals Harness en CI/CD (validación determinista de prompts sin costo recurrente)** — ✅ Completado
   - *Definición:* Arnés automatizado de testing continuo en GitHub Actions/CI local para evaluar robustez de prompts y cumplimiento de esquemas sin incurrir en costos de inferencia masiva.
   - *Aristas Técnicas:* Pruebas de regresión sintáctica y de formato JSON con datasets estáticos; aserciones semánticas y de rechazo de inyecciones; ejecución de checks deterministas con presupuesto de tokens controlado y alertas de regresión >0%.
   - *Entregables:* Configuración `promptfoo.yaml`, suite de aserciones deterministas de prompts del sistema y job de CI/CD integrado.

- **Criterios de Éxito / DoD de EPIC-1:**
  - 100% de la comunicación entre agentes mediada por esquemas tipados Pydantic.
  - Zero-Token Gateway resolviendo peticiones deterministas en <5ms a $0.
  - PreToolUse bloqueando el 100% de violaciones AST antes de escribir en disco.
  - Telemetría dual activa: Ticker terminal en tiempo real y persistencia en SQLite WAL sin impacto perceptible en rendimiento.
  - Suite Promptfoo aprobada en CI de forma reproducible.

---

### EPIC-2: Tooling Determinista, DevEx y Package Management — ✅ Completado
*Flujos de desarrollo reproducibles en milisegundos con barreras estáticas invariantes.*

- **Objetivo:** Eliminar discrepancias entre entornos de desarrollo y CI, garantizando entornos aislados, reproducibles y validaciones estáticas de ultra-baja latencia (<15ms).
- **Componentes Clave:**
  - Task runner universal reproducible (`Taskfile.yml` / `Justfile`).
  - Gestor de paquetes ultrarrápido con locks deterministas (`uv` para Python, `pixi` / `bun` para tooling políglota).
  - AST static gates de latencia inferior a 15ms (analizadores basados en Rust como `ruff` y `oxlint`).
  - Hooks pre-commit e invariantes pre-tool con `rtk` (Rust Token Killer) para optimizar el token footprint antes de llegar al LLM.
- **Criterios de Éxito / DoD:**
  - Cold-start de dependencias de agentes <2 segundos mediante lockfile compilado.
  - Análisis estático local <15ms en pre-commit.
  - Comando único unificado (`task verify` / `just verify`) que ejecuta pruebas, contratos y linters deterministas.

---

### EPIC-3: Testing, Evals Deterministas & Benchmarking de Agentes — ✅ Completado
*Evaluación continua de calidad, robustez de prompts y cumplimiento de herramientas.*

- **Objetivo:** Prevenir regresiones en prompts, alucinaciones en RAG y degradación en el seguimiento de esquemas de llamadas a herramientas (*tool calling adherence*).
- **Componentes Clave:**
  - Sandboxed Agent Benchmarks con `Inspect AI` (framework de UK AISI) para evaluación de capacidades y seguridad.
  - Métricas RAG deterministas con `DeepEval` / `Ragas` (Groundedness, Faithfulness, Answer Relevance).
  - Validación de Tool Calling y recuperación de errores vía datasets `TAU-bench` y `BFCL` (Berkeley Function Calling Leaderboard).
- **Criterios de Éxito / DoD:**
  - Tasa de adhesión de esquema de herramientas >99% en suite de benchmark.
  - Cobertura de tests de seguridad (Prompt Injection, Jailbreak, Tool Hijacking) ejecutada en cada release candidata.

---

### EPIC-4: Arquitectura de Latencia, Fast-Path y Anti-Atascamiento — ✅ Completado
*Rendimiento en tiempo real, reducción drástica de costos y protección ante bucles infinitos.*

- **Objetivo:** Optimizar los tiempos de respuesta del sistema agente mediante enrutamiento local sin fricción, jerarquía asimétrica de modelos y circuit breakers semánticos contra estados cíclicos.
- **Componentes Clave:**
  - Circuit Breakers Semánticos: Detección de bucles lógicos (repetición de llamadas a herramientas, nula convergencia de estado) con aborto forzado tras $N$ iteraciones similares.
  - Prefix KV Context Caching: Estructuración canónica de prompts para maximizar el ratio de caché en proveedores que soportan prompt caching.
- **Criterios de Éxito / DoD:**
  - Cero bucles infinitos en producción (garantía de circuit breaker en máximo 3 intentos redundantes).
  - Ratio de cache-hit en prompts estáticos >75%.

---

### EPIC-5: Observabilidad Integral, Telemetría y Linaje de Agentes — ⏳ Pendiente
*Transparencia forense, auditoría de costos y reconstrucción determinista de ejecuciones.*

- **Objetivo:** Instrumentar cada paso de razonamiento, invocación de herramientas y consumo de tokens con trazabilidad distribuida e instantáneas de estado para auditoría completa.
- **Componentes Clave:**
  - Estándar OpenTelemetry (OTel) con convenciones semánticas de `OpenInference`.
  - Trazas distribuidas en grafos/DAGs integradas con `Langfuse` o `Arize Phoenix`.
  - Auditoría granular de tokens, costos por usuario/agente y latencias por nodo.
  - State Snapshots persistidos en SQLite en modo WAL para *time-travel debugging* y repetición exacta de ejecuciones pasadas.
- **Criterios de Éxito / DoD:**
  - Linaje 100% auditable desde el prompt de usuario hasta la última llamada a tool.
  - Capacidad de reproducir cualquier ejecución fallida a partir de su snapshot SQLite de estado.

---

### EPIC-6: Docs-as-Code, Single Source of Truth & Governance — ⏳ Pendiente (SSoT activo; ADRs pendientes)
*Gobernanza transparente, registros de decisión arquitectónica y control humano en bucle.*

- **Objetivo:** Mantener una única fuente de verdad documental sincronizada con el código fuente, integrando gates formales de aprobación humana para decisiones de alto impacto.
- **Componentes Clave:**
  - Flujo Taskmd integrado en `docs/plans/` (metadatos YAML, estados: `pending`, `in_progress`, `completed`).
  - Architecture Decision Records (ADRs) en `docs/adr/` para cada elección tecnológica.
  - Formal Human-in-the-Loop (HITL) gates para cambios mayores de infraestructura.
  - Auto-diagramado con Mermaid en la documentación viva.
- **Criterios de Éxito / DoD:**
  - 100% de los planes de implementación alojados exclusivamente en `docs/plans/` sin duplicados.
  - Todo cambio mayor de arquitectura respaldado por un ADR aprobado.

---

### EPIC-7: Ciclo de Vida de Datos, Contexto Dinámico & Memoria Persistente — ⏳ Pendiente
*Gestión duradera de estado, preservación de contexto y salvaguarda de privacidad.*

- **Objetivo:** Proporcionar a los agentes capacidades de memoria a largo plazo organizada jerárquicamente, con generación segura de datos sintéticos y filtrado estricto de información confidencial.
- **Componentes Clave:**
  - Arquitectura de memoria multi-capa: Memoria de trabajo (en contexto), Memoria episódica/semántica (Vectorial / Engram / sqlite-vec), Memoria declarativa (método PARA en Markdown).
  - Pipeline de sanitización de PII antes del almacenamiento o re-inyección en LLMs.
  - Generación de datos sintéticos controlada para validación y benchmarks de RAG.
  - Poda y compactación automática de contexto para retener lecciones aprendidas sin inflar ventanas de atención (evaluación de LLMLingua / LongLLMLingua para compresión de prompts y transcripts extensos).
- **Criterios de Éxito / DoD:**
  - Cero incidencias de PII sin enmascarar en la capa de memoria persistente.
  - Búsqueda y recuperación de contexto a largo plazo con latencia <150ms.

---

## 4. Estado de Implementación y Matriz de Priorización

| Épica / Slice | Estado | Módulos Implementados | Suites de Verificación |
| :--- | :---: | :--- | :--- |
| **EPIC-1 (1.1–1.6)** | ✅ Completado | `fast_path_gateway.py`, `orchestrar_cli.py`, `pydantic_contracts.py`, `ast_strict_checks.py`, `visibility_ticker.py`, `grill_me_gate.py`, `promptfoo_provider.py` | `test_epic1_*.py`, `test_promptfoo_provider.py` |
| **EPIC-2** | ✅ Completado | `Taskfile.yml`, `pyproject.toml`, `lefthook.yml`, `ci.yml`, `rtk_task_policy.py` | `test_taskfile_evals_contract.py`, `test_rtk_and_smart_task_policy.py` |
| **EPIC-3** | ✅ Completado | `evals_harness.py`, `security_evals.py` | `test_epic3_evals_harness.py`, `test_epic3_security_evals.py` |
| **EPIC-4** | ✅ Completado | `prefix_cache.py`, `semantic_circuit_breaker.py`, `epic4_lifecycle_bridge.py`, `telemetry_manager.py`, `benchmark_ab_runner.py` | `test_prefix_cache.py`, `test_semantic_circuit_breaker.py`, `test_epic4_lifecycle_and_routing.py`, `test_benchmark_ab_runner.py` |
| **EPIC-5** | ⏳ Pendiente | Exportador OTel/Phoenix base (`phoenix_exporter.py`); linaje completo pendiente | `test_phoenix_exporter.py` |
| **EPIC-6** | ⏳ Pendiente | SSoT en `docs/plans/` activo; `docs/adr/` pendientes | `test_oss_release_polish.py` |
| **EPIC-7** | ⏳ Pendiente | Memoria persistente multi-capa, PII masking y compactación pendientes | — |

### Matriz de Priorización y Secuencia de Abordaje

| Orden | Épica | Impacto | Complejidad | Dependencias Directas | Enfoque de Abordaje |
| :---: | :--- | :---: | :---: | :---: | :--- |
| **Fase 1** | **EPIC-1: Kernel de Gobernanza Determinista** | Crítico | Media-Alta | Ninguna | Slices 1.1 a 1.6: Contratos Pydantic, AST, Ticker/Dashboard, Grill-Me y Fast-path. |
| **Fase 1** | **EPIC-6: Docs-as-Code & Governance** | Alto | Baja | Ninguna | Definición de SSoT, Taskmd y flujos de decisión ADR. |
| **Fase 2** | **EPIC-2: Tooling Determinista & DevEx** | Alto | Baja | EPIC-1 | Entorno instantáneo `uv`/`just`, ruff AST gates e invariantes. |
| **Fase 3** | **EPIC-4: Arquitectura de Latencia & Fast-Path** | Alto | Media | EPIC-1, EPIC-2 | Tiering de modelos, prefix caching y circuit breakers semánticos. |
| **Fase 4** | **EPIC-3: Testing, Evals & Benchmarks** | Crítico | Alta | EPIC-1, EPIC-2 | CI con Promptfoo, Inspect AI y TAU-bench. |
| **Fase 5** | **EPIC-5: Observabilidad & Linaje** | Crítico | Media | EPIC-3, EPIC-4 | Telemetría OTel/OpenInference y snapshots SQLite WAL. |
| **Fase 6** | **EPIC-7: Memoria Persistente & Datos** | Medio-Alto | Alta | EPIC-5, EPIC-6 | Memoria multi-capa, PII masking y compactación. |

---

## 5. Non-Goals Explícitos

1. **No-Goal 1:** No se construirá un framework de agentes monolítico ni propietario; se adoptan estándares abiertos (MCP, OpenInference, OTel) y orquestaciones modulares sin vendor lock-in.
2. **No-Goal 2:** No se desplegarán modelos locales pesados (70B+) en hostings propios para tareas básicas cuando el tiering asimétrico con APIs gestionadas ofrezca mayor coste-eficiencia y menor latencia operativa en la fase MVP/Scale.
3. **No-Goal 3:** No se permitirá comunicación entre agentes en texto libre desestructurado; todo intercambio debe estar validado bajo contratos tipados Pydantic.
