# CraftDeck Connect — Informe de Pruebas y Runbooks Reproducibles

Fecha de antecedentes: **22 de diciembre de 2026** (primera entrega en `feature/craftdeck-connect`)  
Fecha de verificación tras correcciones A–E: **22 de diciembre de 2026**  
Entorno local: Windows 11 amd64 · Go 1.26.0 · Wails v2.17.2 · Python 3.14.7 (`psutil 7.2.2`, `cryptography 51.0.1`) · Java 25.0.4 · Paper 1.21.11 · Geyser 2.12.2-b1351 · Floodgate 2.2.5-SNAPSHOT (b143-822957f) · ViaVersion 5.13.3-SNAPSHOT  
*(Todas las IPs públicas y secretos están anonimizados).*

## 1. Antecedentes Fechados (22-dic-2026, pre-correcciones A–E)

- Prototipo Python (`CraftDeck-Connect.zip`): `23/23` pruebas en verde (`1.001s`).
- Suite Go `internal/connect` inicial: `12/12` grupos PASS (`8.570s`).
- Laboratorio `TestLivePaperGeyserLab` (`nethernet`, `25585/TCP`, `19152/TCP+UDP`): PASS (`88.18s`, SLP local `13 ms`, 0 jugadores).
- **Observación Defender:** en el equipo Windows 11 examinado, Windows Defender bloqueó `frp_0.72.1_windows_amd64.zip`. No se desactivó el antivirus; no se afirma que sea un falso positivo ni se garantiza inmunidad de compilaciones futuras.
- **Hallazgo corregido:** en esa versión existía la grafía errónea `-DgeyserWebRtcPort` (R mayúscula) en `crossplay.go`, `connect_test.go` y dos informes, además de un umbral fijo `26.3`, falta de DACL NTFS en Windows y ausencia de vinculación/invalidación de declaraciones manuales.

## 2. Verificación Actual tras Correcciones A–E

### 2.1 Comandos reproducibles ejecutados

```powershell
# 1. Regenerar bindings Wails
wails generate module

# 2. Análisis estático y tests Go
go vet ./...                                       # exit 0
go test -count=1 -v ./internal/connect/...         # 15 tests unitarios/integración (+2 LIVE skipped)
go test -count=1 ./...                             # todos los paquetes del repo PASS tras fix DACL test
go test -race -count=1 ./internal/connect/...      # exit 2: "go: -race requires cgo; enable cgo by setting CGO_ENABLED=1"

# 3. Laboratorio real Paper + Geyser modo BOTH con puerto WebRTC no predeterminado (19157/UDP)
$env:LIVE_PAPER_LAB="1"
go test -count=1 -v -timeout 6m -run TestLivePaperGeyserBothModeCustomPort ./internal/connect/...
Remove-Item Env:LIVE_PAPER_LAB                     # exit 0 (54.77s)

# 4. Frontend (desde frontend/)
npm run check:i18n                                 # 1131 keys, 1240 t() calls, exit 0
npm run typecheck                                  # exit 0
npm run build                                      # 2.40s, 0 warnings

# 5. Compilaciones limpias
wails build -clean                                 # CraftDeck.exe 18,083,840 B (8.008s)
go build -o build/bin/craftdeck-relay-windows-amd64.exe ./cmd/craftdeck-relay
.\build\bin\craftdeck-relay-windows-amd64.exe -h   # exit 0
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"
go build -o build/bin/craftdeck-relay-linux-amd64 ./cmd/craftdeck-relay
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
```

### 2.2 Evidencia clave de `TestLivePaperGeyserBothModeCustomPort` (REAL local)

- `InspectGeyserJar` sobre `Geyser-Spigot.jar`:
  - `Version: 2.12.2-SNAPSHOT`
  - `BuildVersion: 2.12.2-b1351 (git-master-58c6313)`
  - `TargetJavaMC: 26.3` (extraído dinámicamente, sin hardcodeo)
  - `HasWebrtcPortProp: true`, `HasWebRtcTypoProp: false` (comprobación case-sensitive en `GeyserImpl.class`)
- Arranque con `[-DgeyserTransport=both -DgeyserUdpPort=19152 -DgeyserWebrtcPort=19157]`:
  - `Port set from system property: 19152`
  - `Transport set from system property: both`
  - `NetherNet (WebRTC) port set from system property: 19157`
  - `Started Geyser on UDP port 19152`
  - `Built-in signaling started on http://0.0.0.0:19152, with NetherNet on UDP port 19157`
- `StunObserver` de Geyser en el socket real `udp/19157`:
  - Cloudflare y Google STUN observaron IPv6 preservando `19157` (`[ipv6-anon]:19157`) e IPv4 remapeando el puerto saliente (`190.6.•••.•••:33785 != 19157`). Esto documenta comportamiento **saliente** y no demuestra por sí solo fallo entrante ni CGNAT.
- `ProcessGuard` sobre PID `9344`: confirmó propiedad real de `25586/TCP` (`java`), `19152/TCP` (`bedrock_signal`), `19152/UDP` (`bedrock_raknet`) y **`19157/UDP` (`bedrock_webrtc`)**.

### 2.3 Evidencia clave de `TestWindowsDACLAndDPAPIProtection` (REAL Windows)

- Directorios `relay-acl`, `public-node`, `host-pc`: `SE_DACL_PROTECTED`, 2 ACEs ambas exclusivamente para el SID propietario actual (`mask=0x1f01ff` + heredable `0x10000000`).
- Archivos `relay.key`, `public-node/session.token`, `host-pc/session.token`, `host-pc/session.token.dpapi`: `SE_DACL_PROTECTED`, 1 ACE exclusiva del SID propietario (`mask=0x1f01ff`).
- `session.token.dpapi`: cifrado (distinto al texto plano) y descifrable por `ReadHostToken()` con el usuario actual.

### 2.4 Prototipo Python (apartado independiente)

- `python -m unittest -v` en `scratch/craftdeck-connect-proto/CraftDeck-Connect`: **23/23 OK en `1.003s`**.

## 3. Runbook Independiente — **CraftDeck Direct** (para pruebas WAN D-J, D-B, D-X)

1. Crear un servidor Paper temporal con copia de seguridad y `online-mode=true` + `whitelist` activa (no usar mundos personales).
2. En **CraftDeck → Red → CraftDeck Connect**, seleccionar modo **CraftDeck Direct** (NO **Automático**), elegir **Crossplay** (instala Geyser + Floodgate + ViaVersion si corresponde).
3. Pulsar **Compartir servidor**, revisar el aviso de exposición de IP y autorizar la publicación de los puertos predeterminados (`25565/TCP`, `19132/TCP`, `19132/UDP`; añadir `19133/UDP` si se prueba `both`).
4. Confirmar que **no** está activo ningún relay ni túnel heredado (`Pinggy`/`playit`).
5. Usar **Copiar IP** y conectar clientes oficiales desde **fuera de la LAN** (p. ej. otro hogar y datos móviles sin WiFi):
   - **D-J:** Java externo (entrada, chat, bloques, salida, reingreso).
   - **D-B:** Bedrock externo (señalización, entrada, movimiento, inventario, reingreso).
   - **D-X:** Java + Bedrock simultáneos **30 minutos continuos** (código aleatorio por chat, bloques, intercambio de objeto; registros en min 0, 5, 15 y 30; reingreso final).
6. Detener sesión desde CraftDeck y comprobar que no quedan reglas propias (`CD-<hex>`) en el router ni procesos Java huérfanos.

## 4. Runbook Independiente — **CraftDeck Relay nativo en Go** (para pruebas WAN R-J, R-B, R-X)

*(Sustituye el antiguo procedimiento de FRP para la prueba D. FRP queda en el anexo opcional §5).*

1. **Aprovisionamiento de credenciales:** en CraftDeck (o vía `ProvisionRelayProfiles`), generar el par `public-node/` y `host-pc/` apuntando a la IPv4 pública del nodo Linux propio. **Nunca** copiar `session.token.dpapi` de Windows al nodo Linux; transferir únicamente `public-node/{relay.crt,relay.key,session.token}` por canal cifrado (`scp`/`sftp`).
2. **Permisos en Linux (usuario de mínimos privilegios, nunca `root`):**
   ```sh
   sudo useradd --system --home /opt/craftdeck-relay --shell /usr/sbin/nologin cdrelay
   sudo install -d -o cdrelay -g cdrelay -m 0700 /opt/craftdeck-relay/public-node
   sudo install -o cdrelay -g cdrelay -m 0600 relay.crt relay.key session.token /opt/craftdeck-relay/public-node/
   sudo install -o root -g cdrelay -m 0750 craftdeck-relay-linux-amd64 /usr/local/bin/craftdeck-relay
   # Verificar lectura denegada desde otra cuenta ordinaria:
   sudo -u nobody test -r /opt/craftdeck-relay/public-node/session.token && echo "ERROR" || echo "OK: denegado"
   ```
3. **Firewall del nodo Linux (exponer solo puertos necesarios):**
   - `25565/TCP` (Java), `19132/TCP` y `19132/UDP` (Bedrock NetherNet), añadir `19133/UDP` solo si se prueba `both`.
   - `7000/TCP` (control TLS 1.3): restringir con firewall y `-control-cidr <IP_ANFITRION>/32` cuando sea viable.
   - **No** exponer RCON (`25575`), paneles ni archivos locales.
4. **Ayuda verificada del binario (`craftdeck-relay -h`):**
   - `-dir`, `-bind`, `-port` (default `7000`), `-allow` (default `25565,19132`), `-max-tcp` (default `128`), `-max-udp` (default `256`), `-control-cidr`, `-stats-interval` (default `1m0s`).
5. **Arranque controlado (como `cdrelay`):**
   ```sh
   sudo -u cdrelay /usr/local/bin/craftdeck-relay \
     -dir /opt/craftdeck-relay/public-node \
     -bind 0.0.0.0 -port 7000 -allow 25565,19132 \
     -max-tcp 128 -max-udp 256 -stats-interval 60s
   ```
   *(Para rotar token sin reiniciar: reemplazar `session.token` con modo `0600` y enviar `SIGHUP` al proceso).*
6. **Conexión desde anfitrión (sin Direct ni túneles heredados):** en **CraftDeck Connect**, seleccionar modo **CraftDeck Relay** (dejar ruta `frpc` **vacía** para usar el cliente Go nativo TLS 1.3) y pulsar **Compartir servidor**.
7. **Pruebas R-J, R-B y R-X (30 min continuos):** seguir los mismos pasos de §3 usando exclusivamente la IP del nodo Relay; guardar los contadores UTC impresos por `craftdeck-relay` (`tcp_accepted`, `tcp_in_B`, `tcp_out_B`, `udp_in`, `udp_out`, `tcp_limit`, `udp_limit`).
8. **Prueba de corte sin fallback silencioso:** detener `craftdeck-relay` con `SIGTERM` durante un ensayo autorizado, confirmar que el cliente pierde conexión y no conmuta silenciosamente a Direct/heredado; volver a arrancar y repetir el ingreso.

## 5. Anexo Opcional — FRP (`fatedier/frp`)

Solo si el operador decide probar `frpc`/`frps` oficialmente en Linux (independiente del Relay nativo): descargar con SHA-256 verificado y ejecutar `python smoke_frp.py --frpc <frpc> --frps <frps>`. Un resultado de FRP **no** acredita el Relay nativo en Go.

## 6. Matriz de Intentos (Laboratorio vs. WAN)

| ID e intento | Revisión y fecha UTC | Plataforma y versión | Ruta observada | Duración | Resultado | Evidencia anonimizada | Bloqueo o siguiente acción |
| --- | --- | --- | --- | --- | --- | --- | --- |
| LAB-PY-1 | `edc5d33` · 2026-12-22 | Win 11 · Python 3.14.7 | Prototipo aislado | 1.003s | APROBADO EN SIMULACIÓN | `23/23 OK` | Ninguna (referencia histórica) |
| LAB-GO-1 | `edc5d33`+local · 2026-12-22 | Win 11 · Go 1.26.0 | Loopback / mocks | ~16s | APROBADO EN LABORATORIO | `vet=0`; unitarios Direct/STUN/ACL/DPAPI/Relay TLS 1.3/rotación/multi-UDP PASS | Falta `gcc` para `-race` en Windows; correr en CI Linux |
| LAB-PAPER-N1 | `edc5d33` · 2026-12-22 | Win 11 · Paper 1.21.11 / Geyser 2.12.2-b1351 | Local (`nethernet`, `25585`/`19152`) | 88.18s | APROBADO EN LABORATORIO | SLP `13 ms` (0 jugadores), ProcessGuard 3 sockets | No acredita partida externa |
| LAB-PAPER-B1 | `edc5d33`+local · 2026-12-22 | Win 11 · Paper 1.21.11 / Geyser 2.12.2-b1351 | Local (`both`, `25586`/`19152`/`19157`) | 54.77s | APROBADO EN LABORATORIO | `HasWebrtcPortProp=true`, log `19157`, ProcessGuard PID `9344` (4 sockets) | No acredita partida externa |
| D-J (intento 1) | `edc5d33`+local · 2026-12-22 | Java externo (2.ª red) | Direct | — | BLOQUEADO | Sin cliente Java externo / 2.ª red | Operador: aportar cliente Java oficial en red externa |
| D-B (intento 1) | `edc5d33`+local · 2026-12-22 | Bedrock externo (Win/Android) | Direct | — | BLOQUEADO | Sin cliente Bedrock externo / 2.ª red | Operador: aportar cliente Bedrock oficial en red externa |
| D-X (intento 1) | `edc5d33`+local · 2026-12-22 | Java + Bedrock simultáneos | Direct | — | BLOQUEADO | Requiere D-J y D-B simultáneos 30 min | Operador: ejecutar protocolo §3 con 2 cuentas distintas |
| R-J (intento 1) | `edc5d33`+local · 2026-12-22 | Java externo + VPS Linux | Relay nativo Go | — | BLOQUEADO | Sin nodo Linux público ni cliente externo | Operador: aportar VPS Linux público y cliente Java externo |
| R-B (intento 1) | `edc5d33`+local · 2026-12-22 | Bedrock externo + VPS Linux | Relay nativo Go | — | BLOQUEADO | Sin nodo Linux público ni cliente externo | Operador: aportar VPS Linux público y cliente Bedrock externo |
| R-X (intento 1) | `edc5d33`+local · 2026-12-22 | Java + Bedrock + VPS Linux | Relay nativo Go | — | BLOQUEADO | Requiere R-J y R-B simultáneos 30 min | Operador: ejecutar protocolo §4 con 2 cuentas distintas |

## 7. Plan de ejecución con un solo operador (coste 0) y kit local reproducible

Fecha de diagnóstico en solo lectura: **2026-12-22T20:36:24Z**

### 7.1 Inventario real verificado de este equipo anfitrión

- **SO / CPU / RAM:** Windows 11 Home (Build `26300`, 64 bits) · Intel Core i7-8700K (6 cores) · `15.9 GB` RAM totales (**`1.9 GB` libres** en medición inicial).
- **Virtualización:** `Hyper-V=False` (no incluido en edición Home), `VirtualBox=False`, `VMware=False`, `QEMU=False`.
- **Motivo para NO montar VM local en este estado:** edición Home sin Hyper-V, sin hipervisor alternativo instalado y menos de `2 GB` de RAM libre. **Topología sin coste recomendada:** alojar CraftDeck/servidor en la **laptop Windows 10** propia (conectada al router de casa) y ejecutar **Minecraft Java** en la PC principal conectada al hotspot móvil del Android. *(Alternativa en 1 sola PC: cerrar aplicaciones para liberar `>= 6 GB` e instalar VirtualBox gratuito con adaptador en puente dedicado).*
- **Adaptadores de red:** 2 físicos (`Wi-Fi` activo en `172.16.0.12/24`, `Ethernet` desconectado). **3 VPNs activas a EXCLUIR:** `Hamachi`, `Radmin VPN` (`26.x`), `Tailscale` (en arranque).
- **Router y salida:** puerta de enlace `172.16.0.1`, **UPnP IGD (solo lectura): `False`**, prefijo IPv6 global: **`True`** (no demuestra alcance externo sin prueba real), STUN saliente efímero anonimizado: `190.6.xxx.xxx:8480 (remapped=True)`.
- **ADB:** `C:\Users\Monarca\AppData\Local\Android\Sdk\platform-tools\adb.exe` disponible · **0 teléfonos físicos conectados** (`emulator-5554` ignorado explícitamente).
- **Clientes oficiales Windows detectados:** Bedrock (`Microsoft.MinecraftUWP` `1.26.7101.0`), Launcher Java (`Microsoft.4297127D64EC6` `2.6.2.0`), `%APPDATA%\.minecraft` presente.
- **Binarios listos (`build/bin/`):** `CraftDeck.exe` (`18,083,840` B), `craftdeck-relay-windows-amd64.exe` (`10,610,176` B), `craftdeck-relay-linux-amd64` (`10,349,052` B).

### 7.2 Kit local creado y probado en `scripts/wan-test/`

| Script | Propósito | Resultado prueba local |
| --- | --- | --- |
| [`diagnose-env.ps1`](../../scripts/wan-test/diagnose-env.ps1) | Diagnóstico 100 % solo lectura (OS, RAM, hipervisores, VPNs, UPnP, STUN anonimizado, ADB físico, clientes) | `DIAG_EXIT=0` |
| [`android-adb-helper.ps1`](../../scripts/wan-test/android-adb-helper.ps1) | Control USB autorizado (rechaza `tcpip`/túneles); verifica Wi-Fi apagado y datos móviles (`CELLULAR`), captura pantalla y abre Minecraft | `ADB_EXIT=0` (0 físicos; `emulator-5554` ignorado) |
| [`JavaWindowAutomator.java`](../../scripts/wan-test/JavaWindowAutomator.java) | Automatización gráfica local con `java.awt.Robot` (JDK 25); verifica foco antes de cada acción y aborta si pierde foco | `JAVAC_EXIT=0` / `DRY_RUN_OK` (`1920x1080`) |
| [`collect-wan-evidence.ps1`](../../scripts/wan-test/collect-wan-evidence.ps1) | Anonimizador (oculta IPv4 públicas, IPv6 globales, tokens y usuarios; conserva RFC 1918), detector de IP externa y guía 0/5/15/30 min | `COLLECT_EXIT=0` (`DRY-RUN OK`) |
| [`oracle-free-relay-setup.sh`](../../scripts/wan-test/oracle-free-relay-setup.sh) | Despliegue idempotente de `craftdeck-relay-linux-amd64` en Oracle Cloud Always Free (`VM.Standard.E2.1.Micro`) u otro Linux propio a coste cero | Revisado (pendiente nodo Linux) |

| [`oracle-free-relay-setup.sh`](../../scripts/wan-test/oracle-free-relay-setup.sh) | Despliegue idempotente de `craftdeck-relay-linux-amd64` en Oracle Cloud Always Free (`VM.Standard.E2.1.Micro`) u otro Linux propio a coste cero (bloquea `session.token.dpapi`, crea usuario `cdrelay` `0700`/`0600` y unidad `systemd`) | Revisado (pendiente nodo Linux) |
| [`laptop-host-ipv6-probe.ps1`](../../scripts/wan-test/laptop-host-ipv6-probe.ps1) | Diagnóstico y sonda temporal IPv6 TCP+UDP para la laptop Win10 (excluye VPNs y `Teredo`/`ISATAP`/`6to4`) | Validado PS 5.1; ejecutado en laptop |
| [`client-ipv6-check.ps1`](../../scripts/wan-test/client-ipv6-check.ps1) | Verificación de cliente IPv6 externo desde PC Win11 en hotspot móvil (aborta si sigue en `172.16.0.1` o VPN) | Ejecutado en campo: `MOBILE_NO_IPV6` |
| [`lan-relay-lab.ps1`](../../scripts/wan-test/lan-relay-lab.ps1) | Laboratorio LAN de `craftdeck-relay` entre 2 PCs físicas (PC Win11 como nodo LAN + laptop Win10 anfitrión; **no** Internet) | Validado PS 5.1 y `-init-lan-lab-ip` |
| [`linux-codespaces-verify.sh`](../../scripts/wan-test/linux-codespaces-verify.sh) | Validación Linux real gratis (Codespaces/contenedor con Go+`gcc`): `go test -race`, `0700`/`0600` y recarga `SIGHUP` | Listo para ejecutar en Linux |

### 7.2.1 Hallazgos reales de campo (`2026-12-22`)

- **`D-IPV6-PROBE-1` (evidencia real en hotspot móvil `172.20.10.1`):**
  - La laptop Windows 10 en el Wi-Fi doméstico (`172.16.0.1`, panel bloqueado por ISP, UPnP apagado) obtuvo IPv6 global (`2800:620:xxxx::xxxx`).
  - Esta PC Windows 11 conectada al **hotspot móvil** (`172.20.10.1`) quedó confirmada fuera de la LAN doméstica, y `client-ipv6-check.ps1` devolvió **`MOBILE_NO_IPV6`**: el hotspot móvil **no asignó IPv6 global**.
  - Conclusión práctica: en la combinación real **router doméstico bloqueado + invitado móvil solo-IPv4**, **CraftDeck Direct** (ni IPv4 ni IPv6) puede conectar sin tocar el router; **CraftDeck Relay nativo (Go TLS 1.3 sobre IPv4)** es la única ruta viable sin VPNs en los invitados.
- **Límite coste `$0` en Google Cloud:** al intentar crear una cuenta de facturación para `e2-micro`, Google Cloud solicitó un **pago adelantado de `$30`**. El aprovisionamiento fue **detenido inmediatamente** por la regla de coste cero.
- **Bloqueo de tarjeta prepagada en DigitalOcean (`R-CLOUD-DO`):** al intentar usar un crédito promocional existente de `$5`, DigitalOcean rechazó la tarjeta prepagada Zinli en verificación. Detenido sin gasto. *(Fly.io tampoco aplica a coste `$0` porque IPv4 dedicada/UDP cuesta `$2/mes` y suele rechazar prepagadas).*
- **Observación IPv6 local en Win11:** en el adaptador físico `Wi-Fi` de la PC principal no apareció IPv6 global nativa en la segunda lectura (`fe80::` únicamente), mientras que `Teredo`, `Hamachi` y `Radmin VPN` sí tenían túneles IPv6 (excluidos ahora explícitamente en los scripts).

### 7.3 Primer paso ejecutable (`D-B`) — Android por datos móviles

1. En el router `172.16.0.1` (al no responder UPnP IGD), autorizar manualmente la redirección temporal de **`19132/TCP`** y **`19132/UDP`** hacia la IP local del servidor (o validar IPv6 global si el operador móvil soporta IPv6).
2. Conectar el teléfono Android por **cable USB** con depuración autorizada, desactivar Wi-Fi y anclaje USB, y ejecutar:
   ```powershell
   .\scripts\wan-test\android-adb-helper.ps1 -Action verify-mobile
   .\scripts\wan-test\android-adb-helper.ps1 -Action launch-minecraft
   ```
3. Ingresar manualmente a la cuenta del propietario, añadir la IP pública del anfitrión + puerto `19132`, probar entrada, movimiento, inventario, bloque y reconexión. Capturar con `-Action capture` y anonimizar logs con `collect-wan-evidence.ps1 -CaseId D-B -Attempt 1 -Route direct -ServerLogPath <latest.log>`.
4. Al terminar, retirar reglas temporales del router y revocar la depuración USB si ya no se necesita.

### 7.4 Tabla de intentos (11 columnas, formato §6 — un solo operador)

| ID del intento | Revisión | Versiones | Dispositivos | Ruta observada | Evidencia de red externa | Grado de automatización | Duración | Resultado | Evidencia anonimizada | Siguiente acción |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `LAB-KIT-1` | `edc5d33`+local | Win 11 Home · JDK 25.0.4 · PS 5.1 | PC anfitrión | local (solo lectura) | no (diagnóstico/dry-run) | automático | ~12s | laboratorio | `DIAG/ADB/JAVAC/DRYRUN/COLLECT=0` | Conectar Android físico por USB o usar laptop Win10 |
| `LAB-LAN-INIT` | `edc5d33`+local | `craftdeck-relay` (`-init-lan-lab-ip`) | PC anfitrión | loopback (solo perfil lab) | no | automático | < 1s | laboratorio | `INIT_LAB_EXIT=0`, `PS_PARSE_ERRORS=0`, `CONNECT_EXIT=0` | Ejecutar `lan-relay-lab.ps1 -StartRelay` para probar 2 clientes oficiales en LAN |
| `D-IPV6-PROBE-1` | `edc5d33`+local | Win 10 (hogar) + Win 11 (hotspot `172.20.10.1`) | Laptop Win10 + PC Win11 | direct (IPv6) | sí (hotspot `172.20.10.1` distinto a `172.16.0.1`) | asistido | < 1m | bloqueado | `2800:620:xxxx::xxxx` -> `MOBILE_NO_IPV6` | Usar ruta Relay nativo IPv4 (o red con IPv6 extremo a extremo) |
| `R-CLOUD-GCP` | `edc5d33`+local | Google Cloud Billing | — | relay | no | manual | — | bloqueado | Solicitud de pago de `$30` (detenido por regla coste `$0`) | Evaluar Oracle Always Free si acepta tarjeta sin cargo, o nodo Linux propio existente |
| `R-CLOUD-DO` | `edc5d33`+local | DigitalOcean Billing (`$5` crédito) | — | relay | no | manual | — | bloqueado | Tarjeta prepagada Zinli rechazada en verificación (sin gasto) | Probar en segunda red doméstica con router accesible (Direct o nodo Relay propio) |
| `D-B` (intento 1) | `edc5d33`+local | Paper 1.21.11 / Geyser 2.12.2-b1351 | PC hogar + Android | direct | pendiente (router `172.16.0.1` bloqueado, `UPnP=False`) | asistido | — | bloqueado | `UPnP=False`, panel bloqueado por ISP | Requiere red con UPnP/acceso al router o IPv6 en ambos extremos |
| `D-J` (intento 1) | `edc5d33`+local | Paper 1.21.11 + Launcher Java `2.6.2.0` | Laptop Win10 + PC (hotspot) | direct | pendiente (router `172.16.0.1` bloqueado) | asistido | — | bloqueado | `UPnP=False`, `MOBILE_NO_IPV6` | Requiere red con acceso al router o IPv6 en ambos extremos |
| `D-X` (intento 1) | `edc5d33`+local | Paper 1.21.11 + Geyser + Floodgate + ViaVersion | Laptop Win10 + PC + Android | direct | pendiente | asistido | — | bloqueado | Depende de `D-J` y `D-B` | Ejecutar en una segunda red con router accesible |
| `R-J` (intento 1) | `edc5d33`+local | `craftdeck-relay-linux-amd64` + Java | Laptop Win10 + nodo Linux + PC | relay | pendiente (sin nodo Linux `$0`) | asistido | — | bloqueado | `oracle-free-relay-setup.sh` listo | Probar en Oracle Always Free u otro nodo Linux propio `$0` |
| `R-B` (intento 1) | `edc5d33`+local | `craftdeck-relay-linux-amd64` + Bedrock | Laptop Win10 + nodo Linux + Android | relay | pendiente (sin nodo Linux `$0`) | asistido | — | bloqueado | `oracle-free-relay-setup.sh` listo | Validar TCP+UDP (`19132`) y contadores UTC en el nodo |
| `R-X` (intento 1) | `edc5d33`+local | `craftdeck-relay-linux-amd64` + Crossplay | Laptop Win10 + nodo Linux + PC + Android | relay | pendiente | asistido | — | bloqueado | Depende de `R-J` y `R-B` | Cronómetro 0/5/15/30 min + prueba `SIGTERM` sin fallback |

## 8. Resumen ejecutivo: qué tenemos verificado y qué falta por probar (`2026-12-22`)

### 8.1 Lo que SÍ está completado y verificado

- **Correcciones técnicas A–E en `feature/craftdeck-connect` (base `edc5d33`, sin commit ni push):**
  - **A:** `-DgeyserWebrtcPort` corregido (verificado case-sensitive en `GeyserImpl.class`), `InspectGeyserJar` dinámico (sin umbral fijo `26.3`), deduplicación de flags JVM antes de `-jar`/`@argsFile` en `runner.Manager`, y **`TestLivePaperGeyserBothModeCustomPort` PASS (`54.77s`)** con 4 sockets reales en PID `9344` (`25586/TCP`, `19152/TCP`, `19152/UDP`, `19157/UDP`).
  - **B:** STUN explícito (`ephemeral_outbound_only`), fallo/timeout de STUN no bloquea LAN ni marca CGNAT, filtrado estricto de IPs privadas/CGNAT/loopback en `-DgeyserAdvertiseAddresses`.
  - **C:** `NativeRelayServer` + `cmd/craftdeck-relay` endurecidos (TLS 1.3, rechazo de CA no confiable y SAN incorrecto, rotación de token `ReloadToken()` / `SIGHUP`, límites `-max-tcp` / `-max-udp`, `-control-cidr`, contadores UTC, aislamiento multi-cliente UDP, modo `both`, y corte inmediato sin fallback). Además, perfiles LAN aislados mediante `ProvisionRelayProfilesForLab` / `-init-lan-lab-ip` (con marcador `LAB_ONLY_NOT_FOR_INTERNET.txt`).
  - **D:** Protección Windows NTFS DACL exclusiva del SID propietario + copia `host-pc/session.token.dpapi` (DPAPI) verificada en `TestWindowsDACLAndDPAPIProtection` (**PASS `0.02s`**). Separación estricta de `public-node/` para Linux (`0700`/`0600`).
  - **E:** Declaraciones manuales vinculadas a `(sessionID, method, publicIP)`, etiquetadas como `manual_declaration`, invalidadas al detener/cambiar IP, y sin promover dos clics separados a Crossplay simultáneo.
- **Suites y compilaciones:** `go vet ./...` (`0`), `go test -count=1 ./internal/connect/...` (**PASS `16.873s`**), prototipo Python (`23/23` en `1.003s`), frontend (`1131` claves i18n, `typecheck` OK, `vite build` `0` warnings), `CraftDeck.exe` (`18,083,840` B), `craftdeck-relay-windows-amd64.exe` (`10,610,176` B), `craftdeck-relay-linux-amd64` (`10,349,052` B).
- **Kit local y evidencia de campo:** `scripts/wan-test/` creado y probado (`diagnose-env.ps1`, `android-adb-helper.ps1`, `JavaWindowAutomator.java`, `collect-wan-evidence.ps1`, `laptop-host-ipv6-probe.ps1`, `client-ipv6-check.ps1`, `lan-relay-lab.ps1`, `linux-codespaces-verify.sh`, `oracle-free-relay-setup.sh`). Prueba `D-IPV6-PROBE-1` completada en campo (`MOBILE_NO_IPV6` en hotspot `172.20.10.1` + router hogar `172.16.0.1` sin UPnP y panel bloqueado). Aprovisionamiento en Google Cloud detenido al solicitar pago de `$30` (regla coste `$0`).

### 8.2 Lo que falta en laboratorio a coste `$0`

1. **Java + Bedrock oficiales jugando juntos por Relay nativo en LAN (2 PCs):** ejecutar `scripts/wan-test/lan-relay-lab.ps1 -StartRelay` en la PC Win11 + Paper/Geyser en la laptop Win10 + clientes oficiales `Java 2.6.2.0` y `Bedrock Windows 1.26.7101.0`. *(Clasifica como `laboratorio`, no Internet).*
2. **Validación Linux real + `go test -race` + `SIGHUP`:** ejecutar `scripts/wan-test/linux-codespaces-verify.sh` en cualquier entorno Linux con Go y `gcc` (p. ej. GitHub Codespaces o Google Colab gratuitos).
   - *Nota técnica:* ni **GitHub Codespaces** (solo reenvía HTTP/HTTPS, sin UDP ni TCP crudo público) ni **Google Colab** (sin puertos entrantes ni IP pública; prohíbe proxies/relays) sirven como nodo público para pruebas WAN (`R-J`, `R-B`, `R-X`).
3. **Retrocompatibilidad Java local:** probar en Paper `1.21.11` clientes de versión anterior (p. ej. `1.20.4`) y posterior soportada con ViaVersion / ViaBackwards / ViaRewind.

### 8.3 Lo que falta por Internet (bloqueado por red/infraestructura externa)

1. **CraftDeck Direct (`D-J`, `D-B`, `D-X` — 30 min continuos):** requiere una red cuyo router permita UPnP/PCP/NAT-PMP o reglas manuales (o IPv6 extremo a extremo) y clientes externos con 2 cuentas distintas.
2. **CraftDeck Relay nativo por Internet (`R-J`, `R-B`, `R-X` — 30 min + corte `SIGTERM`):** requiere un **nodo Linux público con IPv4 y puertos TCP+UDP a coste `$0`** (p. ej. Oracle Cloud Always Free `VM.Standard.E2.1.Micro` u otro servidor Linux propio).
3. **Bedrock en Android físico por datos móviles** (desglosado aparte de Bedrock Windows).
4. **Anfitrión bajo CGNAT real (`100.64.0.0/10`)** rescatado por Relay nativo.
5. **Recompilación final de `CraftDeck.exe` (opcional):** `CraftDeck.exe` fue compilado a las `16:25` antes del helper `ProvisionRelayProfilesForLab` (exclusivo del CLI `craftdeck-relay -init-lan-lab-ip`); conviene recompilarlo antes del siguiente empaquetado de release.
6. **Limpieza en laptop Win10:** confirmar que `laptop-host-ipv6-probe.ps1` está detenido y que se borraron reglas temporales `CraftDeck-IPv6Test-*` si se crearon.

### 8.4 Fase posterior a WAN

- **Beta cerrada (10–20 hogares independientes)** → **piloto de 200 hogares** con tasas por ruta e intervalos de confianza de Wilson 95 % para evaluar la meta del 95 %.

### 8.5 Veredictos independientes actualizados (`2026-12-22`)

- **CraftDeck Direct:** **NO validado por Internet** (`D-J`, `D-B` y `D-X` permanecen `bloqueado`). En campo se confirmó que en una red doméstica con router bloqueado por el ISP (`UPnP=False`) + cliente móvil solo-IPv4 (`MOBILE_NO_IPV6`), Direct no es viable ni por IPv4 ni por IPv6.
- **CraftDeck Relay nativo en Go:** **NO validado por Internet** (`R-J`, `R-B` y `R-X` permanecen `bloqueado` por falta de nodo Linux público a coste `$0`). En laboratorio Windows aprobó TLS 1.3, validación de identidad/CA, rotación de token, límites TCP/UDP, aislamiento multi-UDP, DACL+DPAPI y corte limpio sin fallback. No se declara ningún porcentaje de cobertura poblacional.
