# Spike Fase 6 — Prefiltro Rápido Nivel 0 + Clasificador Sidecar Local

Fecha: `2026-12-24`
Baseline verificado en `main` (`orchestrar report` + benchmark Phase 2A):
- Latencia in-process hook actual: `p50=0.232ms`, `p95=4.349ms`, `max=7.528ms`.
- Latencia E2E subproceso (`write_file .go` + `gofmt`): `med=6.80ms`.
- Tasa de `cache hit` de sesión: `86.6%` (`35,901,383 / 41,469,695` tokens de entrada).

## Diseño Evaluado
- **Nivel 0 (`internal/adapters/classifier/prefilter.go`):** decisión determinista `SI` / `NO` / `EVALUAR_CON_MODELO` basada en herramienta (omitiendo herramientas de solo lectura), extensión de archivo (omitiendo assets no-código), rutas críticas de arquitectura (`/domain/`, `/ports/`, `/entities/`, `/usecases/`) y palabras clave. Omite `agent_name`/`profile` porque Antigravity CLI `1.6.2` no los emite (ver `agy-1.6.2-hook-contracts.md`).
- **Nivel 1 (`internal/adapters/classifier/sidecar.go`):** proceso externo opcional ejecutado únicamente ante `EVALUAR_CON_MODELO` cuando `classifier.enabled = true` y `mode = "sidecar"` (mantiene `CGO_ENABLED=0` en el binario principal y degrada a `NO` ante error/timeout).

## Benchmark Local Nivel 0
- `BenchmarkPrefilter-8` (`Intel(R) Core(TM) i7-3770K CPU @ 3.50GHz`, `linux/amd64`): **`1463 ns/op` (`0.00146 ms/op`), `288 B/op`, `6 allocs/op`** (`975,844` iteraciones).
- Comparado con el baseline actual (`0.232 ms` in-process / `6.80 ms` E2E), el prefiltro Nivel 0 agrega ~`0.6%` del tiempo in-process (`0.02%` E2E).

## Regla de Decisión y Estado
- **`classifier.enabled` permanece `false` (`mode = "off"`) por defecto.**
- Motivo: el Nivel 0 ya opera en nanosegundos sin riesgo de invalidar *prompt caching*, pero inyectar reglas dinámicas en cada turno sin una medición A/B multi-sesión del impacto sobre el `86.6%` de `cache hit` puede introducir sobrecosto (consistente con el estudio de ETH Zurich citado en `Ecosistema y Estrategia de Harnesses`).
- Próximo paso para promoverlo: ejecutar una sesión A/B de dogfooding comparando `cache_hit_pct` y `deny` por regla con `mode = "prefilter"` vs. reglas estáticas bajo demanda (`spec-tdd-workflow` skill).
