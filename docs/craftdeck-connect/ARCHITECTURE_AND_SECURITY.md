# CraftDeck Connect — Arquitectura y Seguridad

Fecha de auditoría inicial: **22 de diciembre de 2026** (antecedente)  
Fecha de revisión y endurecimiento (A–E): **22 de diciembre de 2026**  
Rama: `feature/craftdeck-connect` (base: `edc5d33`, cambios locales `v4.2.0` preservados)

## 1. Decisión Arquitectónica: Motor nativo en Go vs. sidecar Python

Tras auditar `CraftDeck-Connect.zip` (`connect.py`, `router.py`, `relay.py`, `pilot.py`, `smoke_frp.py`, `test_connect.py`, `requirements.txt`) y evaluar `libplum`, `node-portmapping`, `MiniUPnP` y `frp`, se implementó **CraftDeck Connect en Go puro (`internal/connect/`)**:

| Criterio | Sidecar Python empaquetado | `libplum` / `MiniUPnP` (C/CGO) | `node-portmapping` | Motor nativo Go (`internal/connect`) |
| --- | --- | --- | --- | --- |
| Tamaño añadido al binario | +40 a +55 MB (estimado) | +1 a +4 MB (estimado) | +30 MB (estimado) | **`+0.516 MiB` medido** (`+541,184` B totales tras endurecimiento) |
| RAM en reposo / sesión | +35 a +50 MB (estimado) | ~2 MB (estimado) | +25 MB (estimado) | **< 2 MB** (estimado; sin goroutines en reposo) |
| Cross-build Linux `CGO_ENABLED=0` | Requiere empaquetado aparte | Rompe `CGO_ENABLED=0` | Requiere Node | **Sí (nativo)** |
| Dependencias externas del usuario | Python + wheels | Librerías C | Node.js | **Ninguna** |
| Inspección PID/sockets | `psutil` externo | No incluida | No incluida | **`gopsutil/v4` ya en `go.mod`** |
| TLS / ECDSA / XML | `cryptography` externo | OpenSSL/C | Node `crypto` | **Go stdlib** |

El prototipo Python original **se conserva intacto en entorno aislado** (`23/23` pruebas en verde en `1.003s`).

## 2. Arquitectura Modular (`internal/connect/`)

- `types.go`: constantes, contratos de eventos (`INSPECTED`, `PLAN`, `MAPPED_UNVERIFIED`, `PROFILES_ONLY`, `FRP_CONFIG_VALID`, `REVIEW_CLEANUP`, `CLOSED`, `ERROR`, `JAVA_VERIFIED`, `BEDROCK_VERIFIED`, `CROSSPLAY_VERIFIED`, `RELAY_STARTED`, `RELAY_STOPPED`, `IP_CHANGED`), sanitización y enmascarado de IP.
- `detect.go`, `gateway_windows.go`, `gateway_linux.go`, `gateway_other.go`: enumeración IPv4/IPv6 (global vs link-local/ULA/virtual), gateway de menor métrica sin shell (`route print` / `/proc/net/route`), clasificación conservadora WAN (`PUBLIC_CANDIDATE`, `SHARED_POSSIBLE_CGNAT`, `PRIVATE_UPSTREAM_NAT`, `OTHER_NONPUBLIC`, `UNKNOWN`). Un prefijo IPv6 global nunca se declara accesible desde Internet sin verificación externa real y reglas de firewall.
- `upnp.go`: cliente UPnP IGD endurecido con validación de URL local (`http://gateway`), rechazo XXE (`<!DOCTYPE`, `<!ENTITY`, NUL, >256 KB), y `MappingSession` con etiqueta única `CD-<hex>`, rollback ante fallo parcial, verificación de plazo `300–600s` y protección de reglas ajenas.
- `natpmp_pcp.go`: clientes y adaptadores `PortMapper` RFC 6886 (NAT-PMP) y RFC 6887 (PCP v2) en UDP `5351`, con detección explícita de remapeo de puerto externo (`assignedPort != requestedPort`).
- `sockets.go`: `ProcessGuard` con verificación de `(PID, createTime, nombre java/javaw, sockets TCP LISTEN y UDP)` y detección de conflictos de puertos.
- `crossplay.go`:
  - Cálculo de puertos (`25565/TCP`, `19132/TCP`, `19132/UDP`, y puerto WebRTC adicional en modo `both`, p. ej. `19133/UDP` o puerto personalizado explícito vía `RequiredPortsWithWebRTC`).
  - Propiedades JVM verificadas contra `Geyser-Spigot.jar` (`2.12.2-b1351`): **`-DgeyserWebrtcPort=<puerto>`** (segunda «r» minúscula — se corrigió la grafía errónea `-DgeyserWebRtcPort`). Se validó de forma sensible a mayúsculas/minúsculas dentro de `org/geysermc/geyser/GeyserImpl.class` (`HasWebrtcPortProp=true`, `HasWebRtcTypoProp=false`) y en ejecución real sobre puerto no predeterminado `19157/UDP`.
  - Filtrado estricto de `-DgeyserAdvertiseAddresses`: solo se anuncian direcciones IPv4 `PUBLIC_CANDIDATE` e IPv6 globales (cuando `!preferIPv4Only`). Nunca se anuncian IPs privadas, CGNAT ni loopback.
  - `runner.BuildJVMArgsWithExtra`: deduplica propiedades `-D<clave>=...` (última gana) y garantiza que todos los argumentos JVM queden estrictamente antes de `-jar` y `@argsFile`.
  - `InspectGeyserJar` + `CompareMCVersion` + `NeedsViaVersionForGeyser`: compara dinámicamente la versión de **Minecraft Java Edition** objetivo del JAR de Geyser (distinta de la versión del **JDK** 21/25 que ejecuta Paper) frente a `inst.MCVersion`. Se eliminó el umbral fijo `26.3` en `crossplay.go` y en `internal/modrinth/client.go`.
- `stun.go`: sonda **STUN RFC 8489** en Go puro (`stun.cloudflare.com:3478`, `stun.l.google.com:19302`) marcada explícitamente con `STUNSocketScope = "ephemeral_outbound_only"` (socket UDP efímero separado del socket del juego). Una falla o timeout de STUN **no bloquea LAN ni rutas comprobadas** y **no clasifica la red como CGNAT**.
- `relay.go` + `secure_windows.go` + `secure_other.go`:
  - Generador de perfiles privados con CA ECDSA P-256 (120d), certificado hoja (90d, SAN IP) y token aleatorio de 48 bytes.
  - **`ProvisionRelayProfilesForLab` (`-init-lan-lab-ip` / `-init-lan-lab-out` en `cmd/craftdeck-relay`):** estrictamente separado de `ProvisionRelayProfiles` de producción; solo acepta `127.0.0.1` o IPv4 privada RFC 1918 (rechaza IPs públicas) y escribe `LAB_ONLY_NOT_FOR_INTERNET.txt` para pruebas de laboratorio LAN entre dos máquinas físicas.
  - **En Windows (`secure_windows.go`):** el modo `0600` de Go no aísla usuarios en NTFS. Se aplica una **DACL protegida exclusiva del SID del usuario actual** (`SetNamedSecurityInfo` + `PROTECTED_DACL_SECURITY_INFORMATION`) sobre directorios y archivos secretos (`relay.key`, `session.token`, `session.token.dpapi`), y se guarda una copia cifrada con **Windows DPAPI** (`CryptProtectData` / `CRYPTPROTECT_UI_FORBIDDEN`) en `host-pc/session.token.dpapi` preferida por `NativeRelayClient`.
  - **Separación Linux:** `public-node/` mantiene `relay.key` y `session.token` sin cifrar con DPAPI de Windows para poder transferirlos de forma independiente a un nodo Linux con cuenta de servicio y permisos `0700`/`0600`.
- `native_relay.go` + `cmd/craftdeck-relay/main.go`:
  - **CraftDeck Relay nativo en Go puro** sobre **TLS 1.3** con verificación estricta de CA y SAN IP, autenticación de token en tiempo constante (`subtle.ConstantTimeCompare`), multiplexado TCP y reenvío UDP con aislamiento por cliente.
  - Límites configurables: `-max-tcp` (default `128`), `-max-udp` (default `256`), restricción opcional de plano de control `-control-cidr`, limpieza periódica de sesiones UDP inactivas, y contadores anonimizados por canal (`-stats-interval`).
  - Rotación y revocación en vivo: `ReloadToken()` (conectado a `SIGHUP` en Unix vía `reload_unix.go`), rechazando inmediatamente tokens antiguos tras rotar.
- `verify.go`: ping real Minecraft Java SLP en loopback (`127.0.0.1`) — nunca certifica alcance externo por Internet.
- `pilot.go`: análisis CSV reproducible con intervalos de confianza de Wilson 95 %.
- `service.go`: orquestador con `sessionID` por sesión, `sync.Once` para limpieza idempotente y **vinculación estricta de declaraciones manuales** a `(sessionID, method, publicIP)` con invalidación automática al detener la sesión, salir Java o cambiar la IP pública. Dos clics separados (`java` + `bedrock`) **nunca** se promueven a Crossplay simultáneo.

## 3. Modelo de Amenazas y Controles de Seguridad

| Amenaza | Control implementado |
| --- | --- |
| SSRF / respuesta SSDP maliciosa | Solo acepta paquetes cuyo origen IP == `gateway`; rechaza redirecciones HTTP, userinfo, fragmentos, HTTPS o hosts distintos al gateway. |
| XXE / XML bomb en UPnP | Límite 256 KB, rechazo de NUL, `<!DOCTYPE` y `<!ENTITY` antes de parsear. |
| Sobrescritura o borrado de reglas ajenas | Comprobación previa antes de escribir; borrado exclusivo si coinciden `InternalClient`, `InternalPort` y etiqueta `CD-<hex>`. |
| Publicación de otro servicio local | `ProcessGuard` exige mismo PID, `createTime`, ejecutable Java reconocido y sockets en ese proceso. |
| Exposición involuntaria de IP pública | IP enmascarada por defecto en UI (`X.Y.•••.•••`) + diálogo explícito de consentimiento + filtrado de IPs privadas en `-DgeyserAdvertiseAddresses`. |
| Exposición de RCON / paneles | Solo se autorizan puertos de juego (`25565/TCP`, `19132/TCP+UDP`, y puerto WebRTC adicional cuando `both` está activo). |
| Acceso entre usuarios locales (Windows) | DACL NTFS protegida solo para el SID propietario en `public-node/` y `host-pc/` + copia `session.token.dpapi` cifrada con DPAPI de usuario (verificado en `TestWindowsDACLAndDPAPIProtection`). |
| Acceso entre usuarios locales (Linux) | Directorios `0700` y archivos `0600` bajo cuenta de servicio dedicada (pendiente verificación con dos cuentas en nodo Linux real). |
| Abuso / agotamiento de recursos Relay | Límites `-max-tcp` / `-max-udp`, TTL de inactividad UDP (60s), y recarga de token `ReloadToken()`. |
| Observación antivirus en `frp` | En el equipo Windows 11 examinado el 22-dic-2026, Windows Defender bloqueó `frp_0.72.1_windows_amd64.zip`. No se desactivó ni alteró Defender, y no se afirma que sea un falso positivo ni se garantiza que compilaciones futuras de ningún binario no disparen alertas. `craftdeck-relay` nativo en Go evita depender de binarios `frp` externos para el flujo predeterminado. |
| XSS en frontend | Todo el DOM de `connectSection.ts` usa `el()` / `textContent`. |

## 4. Limitación de Campo Verificada y Compatibilidad

- **Router doméstico bloqueado + invitado móvil solo-IPv4 (`D-IPV6-PROBE-1`, 22-dic-2026):** en una red donde el ISP bloquea el panel del router (`172.16.0.1`, `UPnP=False`) y el invitado en hotspot móvil (`172.20.10.1`) no recibe IPv6 global (`MOBILE_NO_IPV6`), **CraftDeck Direct** no puede conectar ni por IPv4 ni por IPv6. **CraftDeck Relay nativo (Go TLS 1.3 sobre IPv4)** resuelve este escenario mediante conexión saliente del anfitrión, sin VPNs ni herramientas extra en los invitados. *(Los entornos gratuitos como GitHub Codespaces o Google Colab sirven para laboratorio Linux `-race`, no como nodos Relay públicos TCP+UDP).*
- `Pinggy.io`, `playit.gg`, `Tailscale` y `Radmin VPN` permanecen intactos y aislados bajo la configuración `settings.showLegacyTunnels` (`SettingsSchemaVersion = 7`), excluidos de todas las pruebas de CraftDeck Connect.

## 5. Procedimiento de Reversión

Para revertir la integración preservando datos y cambios locales:
1. Revisar cambios pendientes: `git status` y `git diff --stat`.
2. Guardar cambios sin perder trabajo (si se requiere): `git stash push -u -m "backup-connect"`.
3. Volver a la rama base: `git checkout main` (sin borrar `feature/craftdeck-connect` salvo autorización expresa).
4. Ningún mundo personal, credencial ni `instances.json` de usuario es modificado por las pruebas (todas usan `t.TempDir()`).
