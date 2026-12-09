# 5 Patrones de Ingeniería de Quirebook Adaptados a Bindu Sovereign AI Fabric (`v0.52.520`)

Este documento destila los **5 patrones de diseño más valiosos** observados en [`bitnash-labs/quirebook`](https://github.com/bitnash-labs/quirebook) y los traduce en **patrones reutilizables de primer nivel** para cualquier solución Multi-Agente (MAS) bajo `~/solutions`.

---

## Patrón 1 — Schema Drift Sentinel (`format_health` + Zero-Leak Fixture Anonymizer)

**Problema real en Bindu:** Los plugins BPR y REST Reactors ingieren APIs externas, logs de sensores o formatos de terceros no documentados que cambian sin aviso. Si un parser falla silenciosamente o lanza excepciones por línea, pierdes telemetría crítica sin enterarte.

**Cómo lo resuelve Quirebook y cómo adoptarlo en Bindu:**
1. **Nunca abortar por un tipo desconocido o línea rota**: El plugin BPR (`bindu-quirebook-plugin/main.go`) cuenta `fmt_records`, `fmt_unknown_count`, `fmt_broken_count` y `fmt_unknown_types_csv` en cada barrido.
2. **Alarma declarativa en CEL**: Un reactor ligero (`quirebook-format-drift-watcher`) dispara `FormatDriftAlert@1.0.0` (`warning` si aparecen tipos desconocidos; `critical` si hay líneas rotas o > 15 % de deriva) visible en un dashboard de consola (`quirebook-format-health`).
3. **Regresión con Zero-Leak Anonymizer**: `AnonymizeSessionJSONL` en `bindu-quirebook-plugin/main.go` reemplaza todos los valores sensibles preservando la estructura JSON exacta y **rechaza escribir el fixture si sobrevive cualquier cadena original de ≥ 6 caracteres**.

**Dónde reutilizarlo en `/solutions`:** En `bindu-jobscout-plugin` (cambios de esquema en Greenhouse/Ashby/Rippling), `smartlife-mas-solution` (payloads Tuya/SmartThings) y `RFID-mas-solution` (frames de lectores).

---

## Patrón 2 — Simulador Contrafactual de Ahorro por Handoff (`handoff_bench`)

**Problema real en Bindu:** Cuando equipos de ingeniería construyen soluciones complejas (`MAS-Sentinel`, `MAS-JobScout`, `MASair-mas-solution`) con coding agents, las sesiones largas superan los 200k tokens. Al retomar tras una pausa, la caché de prompt caduca y se reescribe el contexto entero.

**Cómo adoptarlo en Bindu:**
- En lugar de promesas teóricas, `SimulateHandoff` (en `bindu-quirebook-plugin/main.go`) re-tarifa cada turno real pasado el umbral (`200k` tokens): descuenta los tokens antiguos primero de `cache_read` y luego de `cache_write`, suma el coste del resumen y la escritura inicial de caché de la nueva sesión, y calcula:
  - **`estimated_handoff_savings_usd`** (puede ser negativo si cortas justo antes de terminar).
  - **`reread_breakeven_tokens`**: cuántos tokens puede re-leer la sesión nueva antes de comerse el ahorro.
- El reactor `quirebook-handoff-advisor` convierte esa métrica en un `HandoffRecommendation@1.0.0` determinista y auditable en el dashboard `quirebook-finops-by-project`.

---

## Patrón 3 — Retículo de Gobernanza *"Stricter for Me, Never Looser"* en Google CEL

**Problema real en Bindu:** En una malla federada multi-planta o multi-equipo, el grupo define una política base (`team_share_policy`: `off | review | auto`), pero cada nodo Edge u operador local debe poder restringir su salida sin poder nunca relajar la política del equipo.

**Fórmula canónica reutilizable en cualquier CEL Reactor de Bindu:**
```cel
(has(payload.is_private) && bool(payload.is_private)) ? 'off' :
  cel.bind(tp, team_policy,
    cel.bind(lp, local_override,
      (tp == 'off' || lp == 'off') ? 'off' :
        ((tp == 'review' || lp == 'review') ? 'review' : 'auto')))
```

| `team_share_policy` | `local_policy_override` | Política efectiva |
| :--- | :--- | :--- |
| `auto` | `follow` | `auto` (`published`) |
| `auto` | `review` | `review` (`pending_review`) |
| `auto` | `off` | `off` (descartado) |
| `review` | `follow` / `auto` | `review` (nunca más laxo que el equipo) |
| `off` | cualquiera | `off` (inviolable) |

Implementado en producción en `quirebook-session-twin-materializer` y aplicado por `quirebook-knowledge-card-gate` + `quirebook-card-publisher`.

---

## Patrón 4 — Frontera Dura: Payload Transitorio (`persist: false`) vs. Proyección Federada

**Problema real en Bindu:** Datos crudos (CVs en PDF, transcripciones de sesiones, imágenes térmicas, volcados de logs) contienen secretos, PII o rutas locales que jamás deben persistirse en el ledger ni replicarse en la malla.

**Arquitectura estándar (consolidando `MAS-JobScout` + `MAS-Quirebook`):**
1. **Entrada transitoria (`persist: false`, `routing: ["local"]`)**: `SessionTranscriptExtractRequest` y `RawSessionTranscriptDigest` jamás tocan SQLite ni salen del nodo local.
2. **Redacción determinista previa en Go (antes de la IA)**: `ScrubSecrets` reemplaza claves privadas PEM, `sk-...`, tokens GitHub `ghp_`/`github_pat_`, AWS `AKIA`/`ASIA`, Google `AIza...`, Slack `xox...`, JWTs y asignaciones `password=/secret=/token=` por `[redacted]` y reporta `redactions_count`.
3. **Inferencia agnóstica de modelo (Ollama local, Google Gemini o cualquier endpoint OpenAI-compatible)**: El `Semantic AI Reactor` solo ve el digest redactado y emite un veredicto local (`SessionSummaryVerdict`, `routing: ["local"]`). Cambiar de modelo (Ollama, `gemini-3.5-flash-lite`, vLLM, OpenAI, etc.) consiste únicamente en especificar `api_endpoint`, `api_key_secret` (`secret:<CLAVE>`) y `model_id`.
4. **Proyección federada (`SanitizedKnowledgeCard`, `routing: ["local", "parent"]`)**: Solo los campos tipados, sin rutas absolutas, con `cost_usd_visible = -1.0` cuando `show_costs == false`, y bloqueados en `pending_review` hasta un `HandoffDecisionEvent` humano.

---

## Patrón 5 — Auditoría del "Impuesto Fijo de Contexto" en `~/solutions`

Cada turno de un coding agent reenvía los archivos de instrucciones fijos (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`). Quirebook fija un umbral sano en **`<= 2.500 tokens`** (~8.750 bytes a ~3.5 chars/token).

### Auditoría real ejecutada sobre `~/solutions` (2026-12-09)

Ejecuta en cualquier momento:
```bash
./MAS-Quirebook/scripts/audit_solutions_context.sh ~/solutions
```

| Repositorio | Bytes totales | Tokens est. / turno | Estado | Archivos detectados |
| :--- | ---: | ---: | :--- | :--- |
| `smartlife-mas-solution` | 14.223 B | **~4.063 tok** | **HEAVY!** | `AGENTS.md` (13.166 B), `CLAUDE.md` (458 B), `GEMINI.md` (599 B) |
| `MAS-JobScout` | 3.116 B | ~890 tok | OK | `AGENTS.md` (3.116 B) |
| `MAS-Sentinel` | 3.151 B | ~900 tok | OK | `AGENTS.md` (2.088 B), `CLAUDE.md` (527 B), `GEMINI.md` (536 B) |
| `Perk-MAS-Solution` | 1.836 B | ~524 tok | OK | `AGENTS.md` (612 B), `CLAUDE.md` (612 B), `GEMINI.md` (612 B) |
| `MAS-Quirebook` | 1.550 B | ~442 tok | OK | `AGENTS.md` (1.550 B, ultra-lean adapter) |
| `Phone-Tester-mas-solution` | 1.515 B | ~432 tok | OK | `AGENTS.md` (458 B), `CLAUDE.md` (458 B), `GEMINI.md` (599 B) |
| `my-first-mas-solution` | 1.515 B | ~432 tok | OK | `AGENTS.md` (458 B), `CLAUDE.md` (458 B), `GEMINI.md` (599 B) |
| `HH-mas-solution` | 1.374 B | ~392 tok | OK | `AGENTS.md` (458 B), `CLAUDE.md` (458 B), `GEMINI.md` (458 B) |
| `MAD-Daterium` / `Magnific-mas-solutions` / `MASair-mas-solution` / `RFID-mas-solution` | 0 B | 0 tok | NONE | Sin adaptador de contexto fijo |

> **Acción concreta recomendada:** En `smartlife-mas-solution`, mover los detalles largos de `AGENTS.md` (13 KB) a `docs/ENGINEERING_HANDBOOK.md` y dejar en `AGENTS.md` solo un adaptador de guardrails de ~2 KB (como en `MAS-JobScout` y `MAS-Quirebook`) ahorra **~3.200 tokens fijos en cada turno**.
