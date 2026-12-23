# Changelog

Todos los cambios notables de **CraftDeck** se documentan en este archivo.

## [4.2.0] - 2026-12-23

### Agregado
- **Perfiles estilo Netflix (`internal/store/profiles.go`, `profileGate.ts`)**: hasta 8 perfiles locales con tema, idioma, colores, macros, plantillas MOTD, sonido y servidores aislados, más pantalla de carga difuminada y transiciones suaves.
- **Cuenta CraftDeck (opcional · local-first) y Cloud Sync (`internal/account`)**: login vía Correo (OTP/contraseña/2FA), Google y Discord en `craftdeck.space`, almacenamiento cifrado con Windows DPAPI y Linux Keyring, vinculación de cuenta Minecraft y sincronización por lista blanca de preferencias.
- **Exportación/importación `.craftdeck` local y Google Drive multi-GB (`internal/craftdeckpkg`, `internal/gdrive`)**: asociación de doble clic en Windows, subidas/descargas reanudables en bloques de `16 MiB`, verificación previa de cuota y espacio en disco, y empaquetado sin recomprimir `.jar`/`.mca` hasta 64 GB.
- **Actualizador integrado (`internal/updater`, `updateModal.ts`)**: modal Markdown dentro de la app, barra de progreso, verificación estricta SHA-256, soporte Portable y Setup NSIS con reinicio automático limpio y canal `stable` / `beta`.
- **20 nuevos modelos visuales Nano Banana**: 10 fondos `1600×900` WebP y 10 logos/avatares `160×160` WebP (*Abismo Sculk, Islas del Cielo, Cueva Frondosa, Monumento Abisal, Caldera Volcánica, Aurora Boreal, Oasis Dorado, Ciudadela Vapor, Fortaleza Real, Horizonte Synth*); galería ampliada a 20 fondos y 36 iconos.
- **Conversor unificado de iconos (`internal/media`, `iconConverterModal.ts`)**: soporte `256×256` CraftDeck y `64×64` `server-icon.png` en Asistente, Configuración y Mundos, con **auto-enderezado EXIF automático** para JPEG y controles de rotación (`-90°/+90°`) y volteo (`H/V`).
- **Plantillas editables de MOTD (`motdEditor.ts`, `internal/model`, `internal/store`)**: crear, editar, aplicar, reordenar, eliminar y restablecer hasta 30 plantillas reutilizables con `{name}` dinámico y vista previa de colores Minecraft.
- **10 sonidos reales de consola (`ElevenLabs SFX`, `sounds.ts`)**: `ready`, `stop`, `crash`, `join`, `leave`, `chat`, `error`, `warn` (apagado por defecto), `lag` y `command`, con anti-spam, 12 s de gracia al arrancar, volumen `5–100 %`, botón rápido de silencio en Consola y vista previa `▶`.
- **Asistente IA potenciado**: cuotas JWT por cuenta/rol, contexto en vivo (CPU, RAM, jugadores, mods/plugins, Google Drive), optimización de servidor y exportación `.craftdeck`.
- **CraftDeck Connect (Próximamente)**: aislado detrás de *feature flag* (`CRAFTDECK_ENABLE_CONNECT=1`) con tarjeta informativa 3×2 en *Red y Auto*.
- **i18n**: `1,399` claves y placeholders sincronizados en `es`, `en`, `pt`, `fr` y `de`.

### Mejorado y Corregido
- **Modpacks grandes (+700 mods)**: resiliencia ante `HTTP 429` de CurseForge con backoff y concurrencia adaptativa.
- **UI**: barra segmentada en pestañas de servidor, **Configuración** reorganizada en 4 sub-pestañas, progreso visual en botones con carga, avatar de cabeza Minecraft sin recorte, encuadre circular/cuadrado corregido en perfiles y tarjeta de Google Drive alineada (corrigiendo `var(--radius-md)`, `discord-profile-head` y `discord-badges`).
- **Instalador Windows (`craftdeck.nsi`)**: `PRODUCT_WEB_SITE` actualizado a `https://craftdeck.space` y espera limpia antes de relanzar tras actualizar.

## [4.0.3] - 2026-12-15

### Agregado y Mejorado
- **Diagnósticos de consola y crashes (`internal/diagnostics`)**:
  - `geyser_floodgate_incompatible`: detecta fallos al inicializar GeyserMC / Floodgate (`startClientVerification cannot be null`, `ClassNotFoundException` / `NoSuchMethodError` / `NoSuchFieldError` en `org.geysermc.`) y recomienda usar una versión estable compatible (ej. `26.3` o `1.21.x`) o gestionar plugins.
  - `plugin_version_incompatible` y `mod_incompatible`: detecta errores de versión/API en plugins de terceros (sin duplicar Geyser/Floodgate) y conflictos de mods/Mixin.
  - `alpha_server_build`: advierte cuando el servidor corre un build alfa o experimental (`-alpha.jar`, `experimental build`).
- **Avisos en asistente, Mods/Plugins y Red VPN**:
  - Etiqueta `(Experimental)` en builds de canal no estable y alerta en el asistente de creación (`wizard.ts`) al elegir versiones `snapshot` o builds experimentales.
  - Banner preventivo en `addonsTab.ts` sobre el puerto UDP `19132`, Firewall en la pestaña Red y compatibilidad de GeyserMC/Floodgate con versiones estables.
  - Chip mejorado `Bedrock: <ip> · Puerto 19132` en tarjetas de **Tailscale** y **Radmin VPN** (`networkAutoTab.ts`) que copia la IP limpia e indica el campo de puerto, más sugerencia contextual para instalar Geyser cuando aplica; traducciones ES/EN actualizadas (`768` claves i18n sincronizadas).
- **Licencia y Reserva de Marca**: adopción de **GNU GPLv3** (`LICENSE`), atribuciones bajo Secciones 7(b)/7(e) (`NOTICE`) y política de reserva de marca, logotipos, iconos, wallpapers y material promocional (`TRADEMARK.md`).

### Seguridad
- **Validación HTTPS y anti-SSRF compartida (`internal/safenet`)**: validación estricta `https://`, allowlist de dominios oficiales, bloqueo de IPs privadas/loopback/link-local en resolución DNS y verificación de `CheckRedirect` en descargadores, Java portable, Modrinth, Mojang y playit.
- **Backups (`internal/backup`)**: `Restore` restringido exclusivamente a carpetas de mundo válidas (bloqueo de archivos raíz, JARs/ejecutables, `BACKUPS/` case-insensitive, symlinks y zip-bombs de 50,000 entradas / 512 MB / 4 GB); `Create` y `detectWorldDirs` omiten symlinks y validan `level-name` contra path traversal.
- **Red, túneles y Firewall (`internal/network`, `app.go`)**: firma SHA-256 oficial fijada para el host key SSH de Pinggy.io, tope de 64 conexiones simultáneas, deadline de inactividad y cierre bidireccional sin fugas; `playit.gg` fijado a `v2.1.0` con SHA-256 y verificación Authenticode en Windows (sin fallbacks sin firma); rutas absolutas bajo `%SystemRoot%\System32` para UAC (`powershell.exe`/`netsh.exe`), reglas `profile=private`, bloqueo de puertos privilegiados `< 1024`, acotación `program=` y limpieza automática de reglas al eliminar servidor.
- **Descargador de servidores y Java portable (`internal/downloader`, `internal/java`)**: verificación criptográfica fail-closed (`SHA-256`/`SHA-1`/`MD5`, sidecars Maven en Forge/NeoForge y hash SHA-256 obligatorio en Adoptium), límites de respuesta, caché, tamaño, etapas/pasos y descompresión acumulada, archivos temporales vía `os.CreateTemp`, validación estricta de nombres/identificadores y verificación de ancestros contra symlinks en `safeResolveInDir` y ZIPs.
- **Consola, diagnósticos y listas de jugadores (`internal/runner`, `internal/diagnostics`, `internal/serverfiles`, `app.go`)**: regexes ancladas contra spoofing desde chat en eventos de jugadores y niveles de log, límite de 256 jugadores y throttling de IPC, rechazo de saltos de línea en `SendCommand` y macros, `ResolveUUID` fail-closed en servidores `online-mode=true`, exclusión de chat en diagnósticos y lectura acotada a 6,000 bytes sin symlinks en `crash-reports/`.
- **Personalización, archivos, media, Modrinth y mundos (`internal/store`, `internal/files`, `internal/media`, `internal/modrinth`, `internal/worlds`)**: perfiles `craftdeck-theme` estrictamente cosméticos sin importar `GlobalMacros`; verificación de ancestros symlinks y `os.CreateTemp` en el explorador de archivos; validación previa `image.DecodeConfig` (`<= 8192x8192`, `<= 40M px`) y recorte seguro en imágenes/iconos/banners; validación estricta `.jar`, tope de 20 dependencias y hashes fail-closed en Modrinth; contención de `level-name` y omisión de symlinks en `CloneDirectory`.
- **Frontend (`addonsTab.ts`, `configTab.ts`, `main.ts`, `es.json`, `en.json`)**: validación de iconos `https://cdn.modrinth.com` con `referrerpolicy="no-referrer"`, bloqueo de guardado fail-closed en `server.properties` con defaults seguros (`online-mode`, `pvp`, `allow-nether` = `true`), y debounce de `1500 ms` en `refreshDiagnostics()`.

---

## [4.0.2] - 2026-12-14

### Agregado
- **MCJars API v2** con 11 motores soportados (`PaperMC`, `Purpur`, `Folia`, `Spigot`, `Fabric`, `Quilt`, `NeoForge`, `Forge`, `Arclight`, `Mohist`, `Vanilla`, MC `1.8` → `26.4`).
- **Arclight (Fabric)** como tarjeta dedicada y selector de sub-loader (`Fabric + Plugins`, `NeoForge + Plugins`, `Forge + Plugins`).
- **Tienda Modrinth Dual (`Mods | Plugins`)** con conteo en vivo y validación estricta de sub-loader para híbridos.
- **Túnel Pinggy.io en Go puro** (`golang.org/x/crypto/ssh`, 0 ejecutables externos, 0 alertas de Defender) + chip copiable de IP pública en la cabecera.
- **Panel integrado de Tailscale y Radmin VPN**: MagicDNS, lista de amigos online (Direct/Relay), botones Conectar/Desconectar/Abrir, instalación 1-clic vía `winget`, Firewall Windows 1-clic (TCP Java + UDP Bedrock) y botón "Copiar invitación" (WhatsApp/Discord).
- **Estudio de Personalización Pro**: 7 temas, 10 fondos HD integrados, 26 iconos de servidor/loader, acento libre o adaptativo al tema/fondo, logo dinámico, editor visual de MOTD, macros de consola editables y plantillas personalizadas de Discord Webhook.
- **Guardado seguro de `server.properties`**: flujo `SavePropertiesAndRestart` ("Detener, guardar y reiniciar") y campo `server-ip`.

### Modificado
- Reorganización de **Red y Auto** y **Configuración** en 3 sub-pestañas cada una con carga progresiva no bloqueante.
- Eliminación de `bore.exe` (`bore.pub`) en favor de Pinggy.io en Go puro.
- Detección automática del puerto real desde `server.properties` y puerto UDP desde `Geyser-Spigot/config.yml`.

### Corregido
- Eliminación universal de códigos ANSI (`▯[m▯[0m`) en consola y coloreado correcto de `WARN`/`ERROR` en Arclight/Paper/Purpur/Folia.
- Reparación de `playit.gg` v2.1.0 (CLI sin `--secret_path`, `playit.exe reset`, diagnóstico TLS, exclusión de `api.playit.gg`).
- Corrección de detección de Radmin VPN (`RvRvpnGui.exe` + Registro), manejo de `winget` `0x8a15002b`, filtrado de IPs APIPA `169.254.x.x` y estado `Stopped`/`NeedsLogin` de Tailscale.
- Corrección de visibilidad de plugins en servidores híbridos, limpieza de servidores fantasma, reseteo de color de acento al cambiar fondo y badges/bordes en la UI.

---

## [4.0.1] - 2026-12-13

### Agregado y Mejorado
- Reintentos automáticos con backoff para conexiones de internet inestables.
- Backups transaccionales verificables y restauración segura.
- Sistema de migraciones de configuración y endurecimiento contra doble envío.
- Optimización de memoria y consumo de batería.

---

## [4.0.0] - 2026-12-12

### Agregado
- Reescritura completa a aplicación nativa de escritorio en **Go + Wails v2 + TypeScript** en un solo ejecutable `.exe`.
- Soporte i18n completo (Español / Inglés), instalador portable de Java (Adoptium), integración con Modrinth y GeyserMC Bedrock Crossplay.
