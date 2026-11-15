---
id: opencode-dual-stack-support
title: Soporte Dual-Stack Antigravity y OpenCode con Verificación Determinista
status: pending
created: 2026-11-10
---

# Plan de Soporte Dual-Stack Antigravity y OpenCode

## 1. Visión y Objetivos
Habilitar orquestación dual-stack en `orchestrAR`, permitiendo ejecución nativa tanto en Google Antigravity como en OpenCode sin bifurcar lógica de gobernanza ni degradar compatibilidad existente.
- **Single Source of Truth**: Mantener contratos y reglas en Python (`scripts/subagent_contracts.py`, `scripts/gate_runner.py`).
- **Zero-Token Hermetic Testing**: Batería de pruebas unitarias/integración offline ejecutables en CI sin consumo de tokens LLM.
- **Blast Radius Cero**: Todo desarrollo y prueba inicial se ejecuta en git worktree aislado.

## 2. Non-Goals (No-Objetivos Explícitos)
- **Non-Goal 1**: Reimplementar el kernel de gobernanza de Python en TypeScript/Node.js. El plugin de OpenCode actúa puramente como puente liviano stdin/stdout hacia los gates existentes.
- **Non-Goal 2**: Modificar o romper la especificación nativa de Antigravity (`AGENTS.md`, hooks de Antigravity CLI).
- **Non-Goal 3**: Ejecutar llamadas reales a APIs de LLM externas durante las pruebas de validación dual-stack.

## 3. Referencias y Documentación Oficial OpenCode
- [OpenCode Agents Documentation](https://opencode.ai/docs/agents/): Definición en Markdown, YAML frontmatter (`description`, `mode: subagent`), system prompts por archivo.
- [OpenCode Permissions Reference](https://opencode.ai/docs/permissions/): Reglas nativas declarativas de permisos acción/recurso/efecto (`shell`, `edit`, `read` con efectos `allow`, `ask`, `deny`).
- [OpenCode Tools & Delegation Guide](https://opencode.ai/docs/tools/): Mecanismo de subagentes en foreground y background (`run_in_background`), delegación nativa y control de tools disponibles.
- [OpenCode Plugin Architecture V2](https://opencode.ai/docs/build/plugins/) y [Server Plugins](https://opencode.ai/docs/build/plugins/server/): SDK `@opencode/plugin`, hook `setup(ctx)` y listeners del ciclo de vida (`tool.execute.before`, `tool.execute.after`).
- [OpenCode Configuration Schema](https://opencode.ai/docs/config/): Especificación de `opencode.json` y estructura de directorios de proyecto (`.opencode/agents/`, `.opencode/plugins/`).

## 4. Hallazgos de Research y Recomendaciones de Implementación
1. **Descarga Declarativa de Seguridad**: Aprovechar el motor nativo de permisos de OpenCode (`opencode.json` con `deny`/`ask` en `shell` y `edit`) como primera barrera perimetral antes de invocar `scripts/command_safety_gate.py`.
2. **Puente Stdin/Stdout Minimalista con Plugins V2**: Implementar el plugin `@opencode/plugin` estrictamente como despachador de procesos hijos (invocando los gates de Python vía `child_process.spawnSync`), sin duplicar reglas o validaciones en TypeScript.
3. **Sincronización Determinista Maestro-Esclavo**: Establecer `scripts/subagent_contracts.py` como Single Source of Truth que compila automáticamente las definiciones `.opencode/agents/*.md`. Cualquier desfase se detecta en pre-commit / pre-tool en `<10ms`.
4. **Normalización de Firmas de Herramientas**: El adapter traduce de forma transparente llamadas nativas de OpenCode (`bash`, `edit`, `read`) hacia la semántica interna esperada por `gate_runner.py` (`run_command`, `edit_file`, `read_file`).

## 5. Arquitectura Técnica Dual-Stack

### 5.1 Generador de Agentes OpenCode (`scripts/generate_opencode_agents.py`)
- Lee metadata de roles, jerarquías (`ALLOWED_SPAWNS`) y esquemas (`LEAF_SCHEMAS`, `L1_SCHEMAS`) desde `scripts/subagent_contracts.py`.
- Genera archivos Markdown estándar para OpenCode en `.opencode/agents/<role>.md` con frontmatter (`description`, `mode`, `tools`, model routing).
- Validación bidireccional determinista: script de CI verifica sincronización automática entre `subagent_contracts.py` y `.opencode/agents/*.md`.

### 5.2 Adaptador Plugin V2 OpenCode (`.opencode/plugins/orchestrar.ts`)
- Implementa hooks de ciclo de vida de OpenCode:
  - `tool.execute.before`: Invoca `scripts/gate_runner.py --pre` y `scripts/command_safety_gate.py`.
  - `tool.execute.after`: Invoca `scripts/gate_runner.py --post`.
  - `subagent.spawn` / `message.send`: Invoca `scripts/subagent_lifecycle_gate.py`.
- Normaliza nombres de tools de OpenCode hacia equivalentes Antigravity (`bash` -> `run_command`, `edit` -> `edit_file`).

### 5.3 Persistencia y Sincronización en `harness.db`
- Mapeo unificado de identidades de sesión y subagentes en SQLite WAL (`~/.agents/run/harness.db`).
- Tablas `subagent_locks` y `tool_invocations` registran metadato de runtime (`runtime: 'antigravity' | 'opencode'`).
- Concurrencia segura entre ejecuciones simultáneas mediante transacciones WAL inmediatas.

## 6. Estrategia de Aislamiento por Git Worktree
1. **Creación de Worktree**:
   ```bash
   git branch feature/opencode-dual-stack
   git worktree add ../orchestrAR-opencode feature/opencode-dual-stack
   ```
2. **Aislamiento de Estado**:
   - Configurar `HARNESS_STATE_DB=../orchestrAR-opencode/.test_harness.db` en el worktree para no afectar el entorno local activo.
3. **Validación Pre-Merge**:
   - Ejecutar suite determinista completa antes de reconciliar cambios hacia la rama principal.

## 7. Tareas de Implementación (Fases)

### Fase 1: Setup de Aislamiento y Worktree
- [ ] Tarea 1.1: Crear rama `feature/opencode-dual-stack` y provisionar git worktree `../orchestrAR-opencode`.
- [ ] Tarea 1.2: Configurar variables de entorno y aislamiento de base de datos de prueba en worktree.

### Fase 2: Generador Declarativo de Especificaciones OpenCode
- [ ] Tarea 2.1: Implementar `scripts/generate_opencode_agents.py` (<250 líneas) para compilar roles desde `subagent_contracts.py`.
- [ ] Tarea 2.2: Generar `.opencode/agents/` para roles L0 (`orchestrar`), L1 (`tech-architect`, etc.) y L2 (`modular-coder`, etc.).
- [ ] Tarea 2.3: Agregar chequeo de deriva en `scripts/gate_runner.py` para asegurar sincronía de agentes.

### Fase 3: Puente Plugin V2 (`.opencode/plugins/orchestrar.ts`)
- [ ] Tarea 3.1: Crear adaptador TypeScript de bajo overhead (<250 líneas) puenteando hooks de OpenCode a scripts Python.
- [ ] Tarea 3.2: Implementar capa de mapeo de herramientas (normalización de `bash`, `read`, `edit`, subagentes).
- [ ] Tarea 3.3: Integrar reporte de telemetría y circuit breaker hacia `harness.db`.

### Fase 4: Batería de Pruebas Herméticas Dual-Stack
- [ ] Tarea 4.1: Implementar `tests/test_opencode_dual_stack.py` con fixtures mockeados de payloads Antigravity y OpenCode.
- [ ] Tarea 4.2: Validar leyes 1-8 en ambos runtimes (anti-god files, sanitización de protocolo, jerarquía de subagentes).
- [ ] Tarea 4.3: Medir latencia de gates deterministas (<100ms por chequeo) sin consumo de tokens.

### Fase 5: Integración y Documentación
- [ ] Tarea 5.1: Actualizar `AGENTS.md` documentando soporte dual-stack y tabla de equivalencia de hooks.
- [ ] Tarea 5.2: Ejecutar suite completa `python3 -m unittest discover -s tests`.
- [ ] Tarea 5.3: Limpieza y consolidación de worktree tras verificación verde.

## 8. Criterios de Aceptación y Medición Determinista
- **Zero Token Gate**: 100% de tests unitarios pasan offline con `EXTERNAL_AGENT_MANAGED=0`.
- **Paridad Funcional**: Mismo árbol jerárquico L0->L1->L2 y bloqueo de violación de leyes en Antigravity y OpenCode.
- **Rendimiento**: Ejecución de hooks de puente en <50ms por llamada.
- **Integridad de Código**: Cero archivos nuevos superando límites de tamaño (código <400L, specs <250L).
