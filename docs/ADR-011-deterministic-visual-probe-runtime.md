---
status: accepted
audience: ai+dev
updated: 2026-11-08
project: orchestrAR
---

# ADR-011: Deterministic Visual Probe Runtime (`visual-probe` / `agent-lens`)

## Status

Accepted

## Context

En ecosistemas multi-agente donde agentes autónomos (L0/L1) ejecutan tareas de desarrollo, auditoría UX, refactorización y verificación E2E, la validación visual históricamente dependía de:
1. Inspección manual o logs ciegos, con alto riesgo de regresiones visuales no detectadas.
2. Agentes de visión multimodal (LLMs) consumiendo miles de tokens de contexto por cada captura o frame de video, introduciendo latencia prohibitiva, costos elevados y no-determinismo.
3. Entornos protegidos (como staging o preview environments detrás de Cloudflare Zero Trust) que bloquean la navegación automatizada estándar con desafíos interactivos de Cloudflare Access.

Se requería un runtime determinista, local-first y de cero tokens LLM (`0 tokens visual evidence`) capaz de:
- Ejecutar navegaciones interactivas reproducibles sobre entornos locales y staging (`staging.example.com`, `localhost`).
- Atravesar de forma transparente las políticas de Cloudflare Zero Trust mediante Service Tokens.
- Grabar secuencias completas de interacción en video (`.webm`) o capturas estáticas como evidencia determinista entregada directamente a los agentes o humanos en el ciclo.

## Decision

Adoptar un **Deterministic Visual Probe Runtime** implementado en un script autónomo de TypeScript (`scripts/visual-probe.ts`) operado sobre Playwright Headless/Headed con las siguientes definiciones:

1. **Inyección Determinista de Identidad & Cloudflare Access Bypass:**
   - Detección automática de variables de entorno de Service Tokens (`CF_ACCESS_CLIENT_ID`, `CF_ACCESS_CLIENT_SECRET` o `CF_CI_BYPASS_TOKEN`).
   - Inyección automática como cabeceras HTTP extra (`CF-Access-Client-Id`, `CF-Access-Client-Secret`) en el `BrowserContext` de Playwright, garantizando navegación ininterrumpida sin bloqueos WAF ni login interactivo en staging.

2. **Modos de Interacción Deterministas (`Dev Persona Modes`):**
   - Soporte nativo para `--mode <dev_dashboard|dev_onboarding>`, acoplándose a la arquitectura de testing y sesiones dev:
     - `dev_dashboard`: Carga `${target}/dashboard?mode=dev_dashboard`, interactúa con selectores temporales ('AHORA', 'HOY', 'SEMANA'), abre y cierra drawers/sheets de estado y modales de QR/flyer, y recorre el inventario visualmente.
     - `dev_onboarding`: Carga `${target}/onboarding?mode=dev_onboarding`, interactúa con inputs de formulario (nombre de puesto, WhatsApp) y valida las transiciones del wizard.

3. **Cero Tokens LLM para Evidencia Visual:**
   - La captura de evidencia es completamente mecanicista: grabación de video local (`--record-video <output_path>`) o captura de pantalla determinista (`visual-probe-output.png`).
   - Los agentes invocadores reciben la ruta absoluta del artefacto multimedia sin procesar imágenes con LLMs, reduciendo el costo a 0 tokens y permitiendo playback humano o archivado en CI.

4. **Límites de Complejidad y Modularidad:**
   - Script autocontenido ejecutable directamente con `npx tsx scripts/visual-probe.ts`.
   - Límite estricto de menos de 400 líneas de código para cumplir la directiva anti-god-file y asegurar mantenibilidad sin dependencias periféricas complejas.

## Consequences

- **Positivas:**
  - **Evidencia reproducible:** Cada ciclo de desarrollo o testing puede adjuntar un video o captura determinista como artefacto verificable.
  - **Eficiencia extrema de recursos:** Costo nulo en cuota de modelos multimodales durante auditorías visuales estándar.
  - **Acceso fluido a Staging/Dev:** Probes automatizados funcionan indistintamente en desarrollo local o entornos protegidos por Cloudflare Zero Trust sin degradar la postura de seguridad.
  - **Alineación con Dev Persona Architecture:** Valida directamente los flujos de activación y cockpit definidos en ADR-009 y el plan de sesiones dev.

- **Negativas / Mitigaciones:**
  - Requiere binarios locales de Chromium instalados vía Playwright (`playwright install chromium`), resuelto de forma estándar en el entorno de desarrollo y pipelines de CI.
