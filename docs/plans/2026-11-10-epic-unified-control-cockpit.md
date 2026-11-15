---
id: epic-unified-control-cockpit
title: "EPIC: orchestrAR Unified Control Cockpit & Interactive Workspace"
status: pending
date: "2026-11-10"
author: orchestrAR Core Team
type: epic
tags: [cockpit, tui, workspace, hitl, observability, zero-babysitting]
---

# EPIC: orchestrAR Unified Control Cockpit & Interactive Workspace

## 1. Visión y Objetivo Central

**"Autonomía con control determinista — Zero Babysitting."**
Eliminar la necesidad de microgestión manual sin perder gobernanza. Agentes ejecutan tareas en DAG de forma autónoma bajo leyes matemáticas; el usuario supervisa visualmente desde un cockpit centralizado, interviniendo únicamente en bifurcaciones arquitectónicas o acciones de riesgo (HITL).

---

## 2. Contexto Arquitectónico y Hallazgos Previos (Notas de Color)

> [!NOTE]
> Esta sección documenta el estado preexistente del repositorio para evitar re-análisis futuros. No constituye restricciones rígidas de diseño, sino contexto base para apalancar esfuerzos.

* **Fundación de Telemetría Existente**:
  * `scripts/telemetry_server.py` y `ui/index.html` (`make dashboard` / `make demo`) ya proveen un servidor SSE nativo en Python (`:8765`, `<15MB` RAM) con barra multi-sesión, visualización de DAG (L0 -> L1 -> L2), log de decisiones de gates y métricas de tokens en tiempo real.
  * *Limitación actual*: Es interfaz Web externa y opera en modo pasivo (solo lectura).
* **Alineación Constitucional**:
  * `AGENTS.md` (Ley 1: *Single TUI Owner*) establece que solo L0 interactúa con el usuario y las hojas comunican estado estructurado. El cockpit formaliza esta ley como interfaz única de control.
* **Iniciativas Paralelas**:
  * `docs/rfcs/2026-11-06-pluggable-governance-and-shims.md` resuelve la velocidad de los gates a bajo nivel (shimming POSIX en `<2ms`). Este EPIC resuelve la capa superior de interacción y experiencia de desarrollo.

---

## 3. Capacidades Clave del EPIC

### Capacidad 1: Terminal Workspace & Session Inspector (TUI)
* Visualización en terminal del árbol DAG activo (L0 -> L1 -> L2).
* Navegación fluida entre sesiones y subagentes en ejecución con estados claros (`idle`, `running`, `waiting_hitl`, `failed`).

### Capacidad 2: Bidirectional HITL Relay
* Recepción e interacción directa con prompts humanos (`ask_question`).
* Aprobación o rechazo explícito de comandos destructivos (`command_safety_gate`) mediante tokens de un solo uso sin abandonar la interfaz.

### Capacidad 3: Workspace Changes & Live Diff Auditor
* Visualización integrada de diffs de archivos modificados antes de autorizar escritura a disco o cierre de turno.
* Detección temprana de modificaciones que violen el límite de tamaño (<400 líneas).

### Capacidad 4: Token Economics & Budget Guard
* Medidor en tiempo real de consumo acumulado de tokens y costo monetario por subagente.
* Contador de tokens ahorrados por interceptores locales ($0 Tier 0).

---

## 4. Spikes de Investigación (Arquetipos Técnicos)

Los spikes evaluarán estrategias conceptuales sin atarse de forma excluyente a ninguna herramienta. En cada spike es obligatorio investigar y buscar alternativas emergentes en el ecosistema open source durante la fase de research:

### SPIKE-01: Arquetipo Multiplexor de Procesos Externo
* **Objetivo**: Evaluar si conviene delegar la gestión de paneles y sesiones a un multiplexor terminal desacoplado.
* **Criterios**: Persistencia en background, captura de señales de bloqueo (HITL) y sobrecarga de IPC.
* **Referencias iniciales y exploración abierta**: `herdr`, `zellij`, wrappers `tmux`/`pty` y prospección activa de nuevas herramientas de multiplexación orientadas a agentes.

### SPIKE-02: Arquetipo TUI Embebida en Kernel (In-Process)
* **Objetivo**: Evaluar la construcción de un cockpit TUI nativo dentro del entorno Python del kernel.
* **Criterios**: Cero serialización IPC (acceso directo a `harness.db`), portabilidad terminal y costo de desarrollo de widgets (diffs/árboles).
* **Referencias iniciales y exploración abierta**: `textual`, `rich`, `ratatui` (vía FFI/bindings) y búsqueda de frameworks TUI modernos ligeros.

### SPIKE-03: Arquetipo Shell / Harness Extensible de Comunidad
* **Objetivo**: Evaluar si orquestar sobre un harness de agente existente que ya posea primitives de TUI y diffs.
* **Criterios**: Nivel de acoplamiento, capacidad de inyectar nuestras 8 leyes de gobernanza y riesgo de lock-in.
* **Referencias iniciales y exploración abierta**: `pi` (`@earendil-works/pi-tui`), `gentle-shell`, `Goose`, `OpenCode` y benchmarking continuo de harnesses CLI comunitarios.

### SPIKE-04: Arquetipo Desacoplado Headless Bus (Client/Server)
* **Objetivo**: Evaluar mantener el kernel puramente headless emitiendo a un socket/bus local y permitir múltiples clientes livianos (CLI, TUI o Web).
* **Criterios**: Sincronización bidireccional de eventos y aislamiento de fallos (si la UI muere, el agente continúa).
* **Referencias iniciales y exploración abierta**: WebSockets locales, Unix Domain Sockets, protocolo JSON-RPC y alternativas IPC de baja latencia.

---

## 5. Criterios de Aceptación Globales

1. **Zero-Token UI**: La interfaz y su sincronización de estado deben consumir $0 tokens de LLM.
2. **Aislamiento de Fallo**: El crash o cierre de la UI no debe corromper el estado de los agentes ni la base de datos `harness.db`.
3. **Agilidad HITL**: Resolver un prompt de usuario no debe requerir más de 2 pulsaciones de teclas o comandos complejos.
4. **Independencia de Kernel**: El motor de gobernanza debe poder funcionar con o sin la UI activa.
