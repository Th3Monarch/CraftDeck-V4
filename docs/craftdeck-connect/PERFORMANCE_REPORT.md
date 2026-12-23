# CraftDeck Connect — Informe de Rendimiento

Fecha de medición base: **22 de diciembre de 2026** (antecedente pre-endurecimiento)  
Fecha de medición actual (tras correcciones A–E): **22 de diciembre de 2026**  
Entorno real: Windows 11 amd64 · Go 1.26.0 · Wails v2.17.2 · Vite 6.4.6 · Java 25 (Eclipse Adoptium 25.0.4)

## 1. Reconciliación de Discrepancias Históricas (`0,417` vs `0,475` MiB y JS `595,58` vs `643,04` kB)

| Medición | `CraftDeck.exe` (bytes) | Delta vs base (`17,542,656` B) | Motivo exacto |
| --- | ---: | ---: | --- |
| Línea base pre-Connect | `17,542,656` | `0` B | Compilación Wails antes de `internal/connect/` |
| Antecedente v1 (sin `native_relay.go` ni `stun.go`) | `17,979,392` | **`+436,736` B (`+0.417 MiB`)** | Citado por error en la primera versión del documento de arquitectura/rendimiento |
| Antecedente v2 (con `native_relay.go` + `stun.go`) | `18,040,832` | **`+498,176` B (`+0.475 MiB`)** | Diferencia real tras añadir relay nativo TLS 1.3 y STUN RFC 8489 |
| **Actual (tras correcciones A–E: DACL/DPAPI, inspección JAR, límites/rotación Relay, UI honesta)** | **`18,083,840`** | **`+541,184` B (`+0.516 MiB`)** | `+43,008` B respecto a `18,040,832` B |

Reconciliación del **bundle JavaScript de frontend (`dist/assets/`)**:

| Versión | Chunks JS | Total sin comprimir | Gzip total | Advertencias Vite |
| --- | --- | ---: | ---: | --- |
| Línea base pre-Connect | 1 chunk | `595.58 kB` | No registrado | 1 (`> 500 kB`) |
| Antecedente v2 (`manualChunks`) | `index` `314.36` + `locales` `276.41` + `vendor` `52.27` | `643.04 kB` | No registrado | `0` |
| **Actual (correcciones A–E)** | `index` `316.46` + `locales` `280.39` + `vendor` `52.27` | **`649.12 kB`** | **`196.02 kB`** (`81.96` + `97.23` + `16.83`) | **`0`** |

*(Además: `dist/index.html` `0.57 kB` / `0.33 kB` gzip y `dist/assets/index-DmZgx123.css` `67.15 kB` / `12.40 kB` gzip).*

## 2. Tabla Actual de Métricas Medidas vs. Datos Ausentes

| Métrica | Valor medido | Clasificación |
| --- | --- | --- |
| `CraftDeck.exe` (`wails build -clean`) | `18,083,840` bytes (`17.25 MiB`), `8.008s` | **Medido** |
| `craftdeck-relay-windows-amd64.exe` | `10,610,176` bytes (`10.12 MiB`) *(anterior pre-`-init-lan-lab-ip`: `10,372,096` B)* | **Medido** |
| `craftdeck-relay-linux-amd64` (`CGO_ENABLED=0`) | `10,349,052` bytes (`9.87 MiB`) *(anterior pre-`-init-lan-lab-ip`: `10,132,720` B)* | **Medido** |
| `vite build` | `2.40s`, `0` warnings | **Medido** |
| Claves i18n (5 idiomas) | `1131` claves, `1240` llamadas `t()` (`check:i18n` exit `0`) | **Medido** |
| `go vet ./...` | Exit `0` | **Medido** |
| `go test -count=1 ./internal/connect/...` (incluye DACL/DPAPI) | PASS (ver detalle en `TEST_REPORT_AND_RUNBOOK.md`) | **Medido** |
| Ping SLP local loopback (Paper 1.21.11, 0 jugadores, 22-dic-2026) | `13 ms` (RAM JVM: `1993.2 MB`) | **Medido (local, NO WAN)** |
| Lab Paper 1.21.11 + Geyser `both` (`19152` + `19157`) | `54.77s`, 4 sockets confirmados en PID `9344` | **Medido (local)** |
| CPU/RAM del nodo `craftdeck-relay` en Linux con tráfico real | *Sin nodo Linux público disponible* | **Dato ausente (BLOQUEADO)** |
| Latencia de juego real WAN (Direct y Relay) | *Sin clientes externos en 2.ª red* | **Dato ausente (BLOQUEADO)** |
| TPS / RAM / CPU con 2 jugadores reales (30 min D-X y R-X) | *Sin sesión real de 30 min* | **Dato ausente (BLOQUEADO)** |

## 3. Regresiones y Estado

- Sin regresiones en `wails build -clean`, compilación cruzada Linux (`CGO_ENABLED=0`), `go vet ./...`, ni `vite build` (`0` warnings).
- El detector de carreras `go test -race` en este host Windows devolvió: `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` (no hay `gcc` instalado). Debe ejecutarse en un runner Linux/CI con CGO (o mediante `scripts/wan-test/linux-codespaces-verify.sh` en GitHub Codespaces o Google Colab).

## 4. Qué mediciones tenemos y cuáles faltan (2026-12-22)

- **Ya medidas (local):**
  - Tamaños de producción exactos (`CraftDeck.exe`, `craftdeck-relay-windows-amd64.exe`, `craftdeck-relay-linux-amd64`).
  - Tamaños de frontend (`dist/assets/`, descomprimido y gzip, 0 warnings Vite) y cobertura de claves i18n (`1131` claves / `1240` llamadas `t()`).
  - Tiempos de compilación y suites unitarias/integración Go (`internal/connect` PASS) y Python (`23/23` PASS).
  - Ping SLP local loopback en Paper `1.21.11` con `0` jugadores (`13 ms`, RAM JVM `1993.2 MB`).
  - Verificación real de 4 sockets en Paper `1.21.11` + Geyser `2.12.2-b1351` modo `both` (`25586/TCP`, `19152/TCP`, `19152/UDP`, `19157/UDP`).
- **Pendientes / ausentes (requieren entorno Linux o pruebas WAN):**
  - Resultado de `go test -race ./...` en Linux con `gcc`.
  - CPU/RAM real del nodo `craftdeck-relay-linux-amd64` en VPS Linux bajo tráfico de juego.
  - Latencia real de juego por Internet (Direct y Relay) con clientes en redes externas.
  - TPS, RAM, CPU y estabilidad con **2 jugadores reales simultáneos durante 30 minutos** (`D-X` y `R-X`).
  - Tasas de éxito por ruta e intervalos de confianza de Wilson 95 % sobre hogares reales (beta 10–20 → piloto 200).
