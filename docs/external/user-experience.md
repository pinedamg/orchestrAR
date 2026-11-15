# Experiencia de Usuario y Control de Ejecución (UX)

Este documento define la arquitectura de interacción y experiencia de usuario (*UX*) de `orchestrAR`, resolviendo de forma determinista la opacidad de los sistemas multi-agente (*Blind Box Problem*) mediante observabilidad desacoplada y control dual de ejecución.

```mermaid
flowchart TD
    User([Operador Humano]) -->|Disparo CLI| Engine[Kernel orchestrAR]

    subgraph Observability ["Observabilidad Dual (Zero-Token Overhead)"]
        Engine -->|ANSI \r Stream| InBand["In-Band Terminal Ticker\n[ETAPA] | [AGENTE] | [HERRAMIENTA] | [TIEMPO] | [TOKENS]"]
        Engine -->|SQLite WAL Stream| OutBand["Out-of-Band Control Plane\n(Web / TUI Dashboard @ $0 Tokens)"]
    end

    subgraph ExecutionModes ["Modos de Ejecución"]
        Engine --> ModeCheck{Modo}
        ModeCheck -->|--autonomous| AutoExec["One-Shot Autónomo\n(Auto-Heal acotado + AST Split)"]
        ModeCheck -->|--interactive| HITLCheck{"Compuerta HITL\n(Contratos / Deploy)"}
        HITLCheck -->|Aprobado| AutoExec
        HITLCheck -->|Rechazado| Rollback["Rollback Determinista"]
    end

    InBand -.->|Visualización en vivo| User
    OutBand -.->|Telemetría profunda & DAG| User
```

---

## 1. Resolución al 'Blind Box Problem'

Los entornos multi-agente convencionales fallan por dos extremos: o saturan la terminal con transcripciones kilométricas de contexto, o silencian la salida transformando la ejecución en una "caja ciega". `orchestrAR` implementa un plano dividido de observabilidad:

### 1.1 In-Band Terminal UX: Ticker Interactivo Monolínea

En la consola principal, el sistema mantiene un ticker interactivo de una sola línea mediante retornos de carro (`\r`), eliminando el ruido visual y conservando el buffer limpio para artefactos finales:

$$\text{Formato: } \texttt{[ETAPA] | [AGENTE ACTIVO] | [ARCHIVO/HERRAMIENTA] | [TIEMPO] | [TOKENS]}$$

#### Ejemplos de Ciclo de Vida del Ticker:
- `[PLANNING]   | tech-architect  | docs/plans/auth-refactor.md | 00:12s | 1.4k tok`
- `[TDD_RED]    | test-builder    | tests/test_auth_service.py   | 00:07s | 680 tok`
- `[MODULAR_DEV]| modular-coder   | orchestrar/auth_service.py   | 00:19s | 2.1k tok`
- `[AUTO_HEAL]  | modular-coder   | check_god_files: split AST   | 00:04s | 410 tok`
- `[HITL_WAIT]  | orchestrar      | grant_approval_token         | 01:23s | 4.8k tok`

### 1.2 Out-of-Band Control Plane: Dashboard Local a $0 Tokens

Para inspección exhaustiva sin contaminar la ventana de contexto del LLM, `orchestrAR` expone un panel local (TUI o Web ligera en `http://localhost:4040`) alimentado por el archivo de base de datos `harness.db` en modo **SQLite WAL**:

- **Costo Cero ($0 Tokens)**: Lecturas no invasivas de telemetría directamente desde el disco local.
- **Topología DAG en Tiempo Real**: Jerarquía viva L0 $\rightarrow$ L1 $\rightarrow$ L2 con estado de locks concurrentes.
- **Spans y Trazabilidad Phoenix**: Cronología milimétrica de llamadas a herramientas, tokens consumidos y latencia.
- **Botón de Parada de Emergencia**: Capacidad de abortar subagentes desbocados o pausar flujos sin corromper el repositorio.

---

## 2. Modo Dual de Ejecución

`orchestrAR` adapta su rigor de supervisión según el contexto operativo del desarrollador:

```mermaid
stateDiagram-v2
    [*] --> Init
    Init --> AutonomousMode: Flag --autonomous
    Init --> InteractiveMode: Flag --interactive (Default)

    state AutonomousMode {
        AutoPlan --> AutoCode
        AutoCode --> AutoHealCheck: Fallo AST / God-File
        AutoHealCheck --> AutoCode: Intento <= 3 (AST Split)
        AutoHealCheck --> AutoAbort: Intento > 3 (Circuit Breaker)
        AutoCode --> AutoVerify: make test && make lint
    }

    state InteractiveMode {
        ContractDesign --> HumanReview: Plan & Schemas generados
        HumanReview --> CodeExec: Token HITL concedido
        HumanReview --> Abort: Rechazo de arquitectura
        CodeExec --> DeployReview: Intento de comando destructivo / infra
        DeployReview --> Complete: Token HITL concedido
    }

    AutoVerify --> [*]
    Complete --> [*]
    AutoAbort --> [*]
    Abort --> [*]
```

### 2.1 `--autonomous`: Flujo One-Shot sin Fricción
- **Diseñado para**: CI/CD pipelines, refactorizaciones nocturnas y tareas modulares bien acotadas.
- **Gobernanza**: Ejecución continua sin pausas para input humano.
- **Autorreparación Acotada**: Intercepta violaciones de límites de carpetas y god-files (<400L) aplicando reescrituras deterministas y división de AST (máximo 3 reintentos antes de trip de circuit breaker).
- **Garantía de Cierre**: Reversión automática a `HEAD` git si las pruebas no alcanzan cobertura y verificación verde hermética.

### 2.2 `--interactive`: Compuertas HITL de Máxima Garantía (Default)
- **Diseñado para**: Desarrollo interactivo diario, cambios arquitectónicos nucleares y despliegues.
- **Compuertas Criptográficas Obligatorias**:
  1. **Aprobación de Contratos**: Pausa tras diseño de esquemas DBML y planes PRD antes de emitir código fuente.
  2. **Comandos Destructivos**: Intercepción de `rm -rf`, `DROP TABLE` o migraciones críticas requiriendo token de un solo uso.
  3. **Despliegues y Mutaciones de Infra**: Revisión humana previa a cualquier acción de `sre-operator`.

---

## 3. Casos de Uso Canónicos en Producción

### 3.1 Refactors Masivos de God-Files Legacy
- **Problema**: Archivos monolíticos de más de 2,000 líneas que degradan la atención de los LLMs.
- **Solución UX**: En modo `--autonomous`, el motor detecta la infracción AST en `PreToolUse`, detiene la sobreescritura y genera una suite TDD hermética en `tests/` antes de fragmentar el archivo original en submódulos cohesivos de menos de 250 líneas.

### 3.2 Introspección Zero-Token de Arquitectura
- **Problema**: El desarrollador necesita entender el flujo de datos sin gastar saldo en tokens de análisis explicativo.
- **Solución UX**: Consulta el Dashboard Out-of-Band (`localhost:4040`), visualizando los grafos generados por `schema-designer` y la telemetría histórica de `harness.db` de forma instantánea y hermética.

### 3.3 Onboarding Seguro a Repositorios Críticos
- **Problema**: Riesgo de que un agente destruya configuraciones o altere código sensible sin conocimiento del dominio.
- **Solución UX**: `orchestrAR` aplica `folder-boundaries.md` de forma inviolable; cualquier intento de mutación fuera del scope del rol emite `E_BOUNDARY_VIOLATION`, alertando al operador en el ticker monolínea y preservando la integridad del repositorio.
