---
id: epic-1-kernel-gobernanza-protocolos-flujos
title: "EPIC-1: Kernel de Gobernanza Determinista, Protocolos de Agentes y Flujos Inviolables"
status: pending
epic: orchestrAR
created_at: 2026-11-08
tags:
  - architecture
  - governance
  - deterministic-kernel
  - ast-invariants
  - sandboxing
  - fast-path
  - multi-agent
---

# EPIC-1: Kernel de Gobernanza Determinista, Protocolos de Agentes y Flujos Inviolables

## 1. Visión y Rumbo Estratégico

### 1.1 Problema del Status Quo: El Dolor Real
El desarrollo asistido por agentes de IA en 2026 está quebrado por el no-determinismo, la degradación progresiva de contexto y la falta de contención estructural:
- **No-Determinismo y Degradación de Contexto:** Agentes que entran en bucles de más de 10 rondas de chat interminables, disculpándose, olvidando directivas iniciales y acumulando ruido de tokens en la ventana de contexto.
- **Proliferación de "God Files" y Deuda Técnica:** Generación descontrolada de archivos monolíticos (>400 líneas) y métodos kilométricos (>25 líneas) que violan principios básicos de mantenibilidad y modularidad.
- **Tests Simulados y Falsos Positivos:** Agentes que dan por finalizada una tarea basándose en mocks vacíos o afirmando falsamente que los tests pasaron sin verificar el ciclo TDD real (falla inicial obligatoria / RED status).
- **Blast Radius Ilimitado y Terror a la Ejecución:** Comandos destructivos ejecutados directamente en host sin contención (`git reset --hard`, lectura o exfiltración de `.env`, ejecución de scripts sin sandbox).
- **The Blind Box Problem (Ansiedad ante la ejecución silenciosa):** Procesos multi-minuto en terminal que no informan qué subagente está activo, qué archivo está mutando ni cuánto tiempo lleva procesando.

### 1.2 Estado Deseado: One-Shot Gobernado
OrchestrAR establece un kernel de ejecución determinista e inviolable donde cada tarea se completa en **One-Shot gobernado**:
1. **Modo de Operación Híbrido Configurable:**
   - `--autonomous`: Ejecución directa one-shot sin pausas con barreras duras de contención y auto-sanación.
   - `--interactive`: Flujo con compuertas Human-In-The-Loop (HITL) de validación por etapa crítica.
2. **Fast-Path Heurístico Zero-Token (<5ms, $0):**
   - Interceptación y resolución inmediata de comandos directos, tareas deterministas e introspección de entorno en Python nativo sin tocar LLMs ni quemar presupuesto de tokens.
3. **Invariantes AST Duros en PreToolUse:**
   - Barreras no salteables a nivel parser de código: rechazo automático de archivos >400L, métodos >25L, `bare except` y bloqueo estricto de candado TDD (RED lock verificado antes de permitir código de producción).
4. **Ciclo de Auto-Sanación Acotado con Split Modular:**
   - 1 reintento asistido por feedback exacto del validador AST. Si reincide en violación, descarte automático del diff sucio y delegación forzada de split/refactor a un subagente especializado (`modular-coder`).
5. **Comunicación Inter-Agentes Tipada (Pydantic / Strict JSON Schema):**
   - Prohibido el texto libre no determinista entre subagentes. Toda interacción L0/L1 -> L2 y reporte de retorno se realiza mediante payloads validados por esquema.
6. **Visibilidad Dual In-Band / Out-of-Band:**
   - **In-Band:** Single-line interactive ticker en terminal CLI mostrando `[ETAPA] | [AGENTE ACTIVO] | [ARCHIVO OBJETIVO] | [TIEMPO TRANSCURRIDO]`.
   - **Out-of-Band:** Dashboard local web/TUI leyendo asíncronamente desde SQLite WAL sin quemar tokens ni degradar el throughput de ejecución.
7. **Model Tiering Asimétrico Inmediato:**
   - L0/L1 (Orquestación, Estrategia, Arquitectura) en modelos Frontier (Claude Opus / GPT-4o / Pro).
   - L2 (Workers efímeros: coders, testers, evaluadores) en modelos rápidos y eficientes (Flash-Lite / Haiku), con roadmap extensible a perfiles `ECO` vs `MAX_REASONING`.
8. **Funnel de Alineación Exhaustivo (Grill-Me) Nativo:**
   - Agente especializado `requirements-analyst` integrado al ciclo de vida para clarificar requerimientos ambiguos, casos de borde y non-goals antes de emitir una sola línea de código.
9. **Evaluaciones Continuas con Promptfoo en CI/CD:**
   - Runner nativo de CI/CD para detección de regresión en prompts con aserciones deterministas de esquema y regex sin consumo recurrente de tokens de juicio.

### 1.3 Non-Goals Explícitos
- **Non-Goal 1:** Permitir interacción en texto libre o chat desestructurado entre agentes L1 y L2 (toda comunicación interna es exclusivamente JSON tipado vía Pydantic).
- **Non-Goal 2:** Soporte a excepciones de estilo o bypassed AST manuales para archivos >400L o métodos >25L en código nuevo (el límite es inviolable en el pipeline).
- **Non-Goal 3:** Dashboard SaaS o infraestructura remota alojada en cloud multitenant para el plano de control (el dashboard y SQLite WAL operan 100% en localhost/edge).
- **Non-Goal 4:** Fine-tuning de pesos LLM locales dentro del contenedor efímero.

---

## 2. Casos de Uso y Jobs-To-Be-Done (JTBD)

### 2.1 Jobs-To-Be-Done (JTBD)

| Situación (When...) | Motivación / Necesidad (I want to...) | Resultado Esperado (So I can...) |
| :--- | :--- | :--- |
| **JTBD-1: Tarea Compleja o Refactor Radical** | Cuando necesito implementar una feature compleja o refactorizar dependencias críticas... | Quiero lanzar la tarea con `--autonomous` sabiendo que el kernel gobierna invariantes AST y TDD... | Obtener una solución modular verificada en One-Shot sin caer en 10 rondas de chat ni archivos monolíticos. |
| **JTBD-2: Tarea Ambigua o Épica Nueva** | Cuando planteo una nueva iniciativa con requerimientos abiertos o de negocio... | Quiero que el agente `requirements-analyst` ejecute el funnel Grill-Me de inmediato... | Alinear alcance, no-goals y criterios de aceptación antes de escribir código o planes de ejecución. |
| **JTBD-3: Introspección y Comandos Directos** | Cuando consulto el estado del sistema, dependencias o tareas pendientes... | Quiero que el gateway heurístico resuelva la consulta en <5ms en local... | Ahorrar tokens y dinero al no invocar LLMs para operaciones puramente deterministas. |
| **JTBD-4: Supervisión de Ejecución Larga** | Cuando un subagente ejecuta tareas de varios minutos... | Quiero observar el ticker single-line in-band y consultar el dashboard WAL out-of-band... | Tener certeza absoluta del progreso, tiempo y archivo en mutación sin ruido en la terminal. |
| **JTBD-5: Violación de Límite Modular (>400L)** | Cuando un subagente genera código excesivo o no divide responsabilidades... | Quiero que el gate AST rechace el commit y force un split con un subagente modular... | Mantener el repositorio limpio y sin God Files sin tener que refactorizar a mano después. |

### 2.2 Arquetipos de Usuario
- **El Dev Senior / Tech Lead:** Exige consistencia arquitectónica. No tolera God Files ni PRs con código inflado. Requiere contratos Pydantic y validación BDD en verde.
- **El Ingeniero Ágil (Zero-Chattiness):** Detesta las explicaciones condescendientes de los LLMs. Busca ejecución silenciosa, rápida, gobernada y con diffs verificables.
- **El Platform / SecOps Engineer:** Obliga a que toda ejecución se mantenga contenida, auditable en SQLite WAL y con revocación de tokens HMAC efímeros.

---

## 3. Arquitectura Técnica de 3 Niveles

### 3.1 Nivel Alto (Gobernanza, Roles y Orquestación)
- **REQ-HL-001 (Dual Execution Modes):** Flag CLI `--autonomous` (ejecución continua gobernada con gates automáticos) vs `--interactive` (pausa en compuertas HITL antes de mutaciones o merge).
- **REQ-HL-002 (Native Grill-Me Discovery Gate):** Integración del agente `requirements-analyst` como puerta obligatoria (Gate 1) ante cualquier tarea con inputs ambiguos o épicas nuevas.
- **REQ-HL-003 (Asymmetric Model Tiering):** Despacho estricto: modelos Frontier para L0/L1 (supervisión, planeamiento, análisis); modelos Flash-Lite / Haiku para L2 (implementación modular, redacción de tests, validación).
- **REQ-HL-004 (Dual Observability Pipeline):** Pipeline in-band (CLI single-line ticker) y out-of-band (local web/TUI dashboard leyendo SQLite WAL) desacoplados del loop de inferencia.

### 3.2 Nivel Medio (Gateways, Mediación y Auto-Sanación)
- **REQ-ML-001 (Zero-Token Heuristics Gateway):** Router determinista en Python (<5ms, $0) que clasifica comandos de shell, consultas de estado o inspección de archivos resolviéndolos sin llamadas a APIs LLM.
- **REQ-ML-002 (Inter-Agent Typed Contract Bridge):** Bus de mensajería RPC sobre Pydantic schemas. Todo mensaje inter-agente que falle la validación de esquema es rechazado en origen con error estructurado.
- **REQ-ML-003 (AST PreToolUse Validation Guard):** Interceptor de llamadas a herramientas de edición/escritura que ejecuta análisis estático de AST antes de tocar disco.
- **REQ-ML-004 (Bounded Self-Healing & Modular Split Protocol):**
  - Intento 1: Reintento del subagente original con reporte detallado de transgresión AST.
  - Intento 2: Si la violación persiste, se destruye el workspace efímero sucio y se invoca automáticamente a `modular-coder` para descomponer el módulo en artefactos desacoplados.
- **REQ-ML-005 (TDD RED-Lock Engine):** Verificación obligatoria de fallo de tests (RED status) antes de habilitar la herramienta de escritura de código de producción.

### 3.3 Nivel Bajo (Invariantes AST, Sandboxing e IPC)
- **REQ-LL-001 (AST Invariants Specification):**
  - Longitud máxima de archivo: `<= 400 líneas`.
  - Longitud máxima de función/método: `<= 25 líneas`.
  - Prohibición estricta de captura amplia de excepciones: rechazo inmediato de `except:` y `except Exception: pass`.
- **REQ-LL-002 (In-Band Terminal Ticker Spec):**
  - Ticker mono-línea interactivo vía ansi escape codes:
    `[PLANNING] | code-engineer | src/kernel/router.py | 00:14s`
- **REQ-LL-003 (Out-of-Band SQLite WAL Store):**
  - Base de datos local `~/.orchestrar/state.db` con modo WAL (`PRAGMA journal_mode=WAL;`). Tablas: `events`, `subagents`, `ast_violations`, `tool_metrics`.
- **REQ-LL-004 (Sandbox Execution Boundary):**
  - Confinamiento OCI / gVisor (`runsc`) / namespaces con `--read-only` rootfs, `--network=none` por defecto, cgroups v2 (`memory.max: 2048M`, `pids.max: 64`) y tokens efímeros HMAC con TTL de 300s.
- **REQ-LL-005 (Promptfoo CI/CD Regression Harness):**
  - Suite de evaluación de prompts en repositorio (`promptfooconfig.yaml`) con aserciones deterministas de esquema y expresiones regulares.

---

## 4. Criterios de Aceptación (BDD - Given / When / Then)

### 4.1 Escenario 1: Fast-Path Heurístico Zero-Token (<5ms)
```gherkin
Feature: Fast-Path Gateway sin consumo de tokens
  Scenario: Usuario ejecuta comando determinista de inspección
    Given el CLI de orchestrAR en ejecución
    When el usuario invoca "orchestrar status" o solicita listar tareas activas
    Then el Heuristics Gateway intercepta la orden en menos de 5 milisegundos
    And la respuesta es resuelta por introspección local en Python
    And el contador de tokens LLM consumidos para la operación es exactamente 0
```

### 4.2 Escenario 2: Interceptación y Auto-Sanación de Violación AST
```gherkin
Feature: Control de Invariantes AST y Auto-Sanación
  Scenario: Subagente genera archivo que supera las 400 líneas
    Given un subagente L2 "modular-coder" generando una implementación
    When intenta escribir un archivo de 450 líneas mediante la herramienta de edición
    Then el interceptor AST en PreToolUse bloquea la escritura en disco
    And devuelve feedback estructurado con la línea y regla violada (MAX_FILE_LINES=400)
    And el subagente cuenta con un reintento guiado para corregir la estructura
```

### 4.3 Escenario 3: Descarte y Delegación Forzada de Split Modular
```gherkin
Feature: Escalado a Modular Split tras Reincidencia AST
  Scenario: Subagente vuelve a fallar la validación AST en su segundo intento
    Given un subagente L2 que falló su primer intento de auto-sanación AST
    When genera nuevamente un archivo con métodos superiores a 25 líneas
    Then el kernel descarta inmediatamente el diff y revoca el workspace efímero
    And despacha un subagente especializado de refactorización modular con esquema estricto
    And la tarea se completa dividiendo la funcionalidad en submódulos conformes
```

### 4.4 Escenario 4: Candado TDD (RED-Lock Inviolable)
```gherkin
Feature: Gobernanza TDD Estricta
  Scenario: Intento de generación de código productivo sin test en rojo
    Given un requerimiento para añadir un nuevo endpoint o componente
    When el agente intenta invocar la herramienta de escritura de código de producción
    And no existe un test unitario/integración que haya ejecutado y fallado previamente (RED status)
    Then la llamada a la herramienta es rechazada deterministamente por el gatekeeper TDD
    And el agente es forzado a invocar a "test-builder" para formular el test fallido
```

### 4.5 Escenario 5: Ticker In-Band y Dashboard Out-of-Band
```gherkin
Feature: Visibilidad Dual sin Fuga de Tokens
  Scenario: Subagente L2 ejecuta tarea asíncrona de larga duración
    Given una tarea delegada en ejecución bajo el modo "--autonomous"
    When la tarea avanza por etapas de análisis, testing y síntesis
    Then la terminal actualiza una sola línea interactiva con etapa, subagente, archivo y tiempo
    And los eventos de ciclo de vida se persisten en SQLite WAL en menos de 2ms
    And el dashboard local web/TUI refleja el estado en tiempo real sin emitir prompts al LLM
```

---

## 5. Fases de Ejecución Técnica / Entregables Ordenados

| Fase | Entregable Clave | Alcance Técnico | Criterio de Éxito |
| :--- | :--- | :--- | :--- |
| **Fase 1** | **Fast-Path Gateway & Modo Dual CLI** | Heuristics Gateway en Python nativo (<5ms, $0) y flags `--autonomous` vs `--interactive`. | 100% de comandos locales resueltos con 0 tokens; flags operativas en CLI. |
| **Fase 2** | **AST Invariants Guard & TDD Red-Lock** | Interceptor PreToolUse con validación AST (<400L file, <25L func, no bare except) y candado RED TDD. | Bloqueo determinista de violaciones antes de tocar filesystem host/sandbox. |
| **Fase 3** | **Protocolo de Auto-Sanación & Modular Split** | Ciclo de 1 reintento asistido y descarte automático con delegación a `modular-coder`. | Auto-recuperación exitosa o refactor modular sin intervención humana en `--autonomous`. |
| **Fase 4** | **Contratos Tipados Pydantic & Sandboxing** | Schemas Pydantic inter-agentes y driver OCI/gVisor efímero con tokens HMAC (300s TTL). | Prohibición absoluta de texto libre entre subagentes; aislamiento de red y fs. |
| **Fase 5** | **Visibilidad Dual (Ticker + SQLite WAL)** | Single-line terminal ticker y datastore SQLite WAL local con demonio web/TUI out-of-band. | Latencia de ticker <50ms; dashboard sincronizado en tiempo real sin llamadas a LLM. |
| **Fase 6** | **Funnel Grill-Me & Evals Promptfoo** | Agente `requirements-analyst` nativo integrado y test runner Promptfoo para CI/CD determinista. | E2E suite de evaluación de prompts en verde sin costos recurrentes de token de juicio. |
