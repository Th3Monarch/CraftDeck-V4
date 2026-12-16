# 🚀 CraftDeck v4.0.2 — Patch Log

La actualización más grande de **CraftDeck**: 11 motores oficiales mediante **MCJars API v2**, soporte completo para **Arclight Fabric** y tienda dual **Mods + Plugins**, túnel público **Pinggy.io en Go puro (0 virus)**, panel integrado de **Tailscale y Radmin VPN con Firewall 1-clic**, **Estudio de Personalización Pro**, consola libre de códigos ANSI y guardado seguro de `server.properties`.

---

## ✨ Novedades (Agregado)

### 🧩 Motores y Híbridos (MCJars API v2)
- **Integración con MCJars API v2** como fuente principal segura con fallback automático a APIs oficiales: soporte para **11 motores** (`PaperMC`, `Purpur`, `Folia`, `Spigot`, `Fabric`, `Quilt`, `NeoForge`, `Forge`, `Arclight`, `Mohist` y `Vanilla`) desde **MC 1.8 hasta 26.4**.
- **Tarjeta dedicada `Arclight (Fabric)`** en el asistente de creación y selector rápido `Fabric + Plugins | NeoForge + Plugins | Forge + Plugins` en los pasos 1 y 2.
- **Tienda Modrinth Dual (`Mods | Plugins`)** para servidores híbridos (`Arclight` y `Mohist`) con conteo en vivo, filtrado exacto por sub-loader (`fabric`, `neoforge`, `forge`) y verificación SHA-512.

### 🌐 Conexión Online, VPN Privada y Túneles
- **Túnel público `Pinggy.io` en Go puro** (`golang.org/x/crypto/ssh`): conecta en ~3 segundos sin descargar ejecutables externos y con **cero falsos positivos de Windows Defender**, mostrando el estado de conexión en tiempo real y un **chip copiable con la IP pública** en la cabecera del servidor.
- **Panel integrado de Tailscale y Radmin VPN** (ideal para **Java + Bedrock Crossplay**):
  - Detección automática de estado, IP virtual, **MagicDNS** y lista de **amigos en línea** (Directo vs Relay) en Tailscale.
  - Botones directos de **Conectar / Desconectar Tailscale** y **Abrir Radmin VPN**.
  - Instalación oficial en 1 clic mediante `winget` (`Tailscale.Tailscale` y `Famatech.RadminVPN`).
  - **Firewall de Windows en 1 clic** (abre TCP Java + UDP Bedrock automáticamente vía PowerShell elevado) y comprobación de puertos locales.
  - **Botón "Copiar invitación"** listo para pegar en WhatsApp o Discord con IP, puerto y pasos de conexión.

### 🎨 Estudio de Personalización Pro
- **7 temas completos** (incluyendo OLED Negro y Modo Claro), **10 fondos HD integrados** (`emerald`, `amethyst`, `crimson`, `diamond`, `netherite`, `ender`, `daylight`, `cyberpunk`, `sakura`, `topo`) adaptables al tamaño de ventana + subida de fondo propio.
- **Color de acento libre o adaptativo al tema/fondo**, selector de color integrado al estilo de la app, **logo dinámico** que se adapta a todos los colores/temas, **26 iconos de servidor/loader**, banners personalizados, densidad compacta, estilos de bordes y exportación/importación de perfiles JSON.
- **Editor visual de MOTD** con colores y estilos de Minecraft (`§`), **macros de comandos rápidos editables** en consola y **webhooks de Discord** con nombre de bot, avatar y plantillas personalizables.

### ⚙️ Guardado Seguro de `server.properties`
- Nuevo flujo **`SavePropertiesAndRestart`**: cuando el servidor está encendido, ofrece el botón **Detener, guardar y reiniciar** para evitar que Minecraft sobrescriba tus cambios al cerrarse.
- Nuevo campo `server-ip` en el editor de `server.properties` y escritura resistente en Windows con reintentos seguros.

---

## 🛠️ Modificado y Optimizado

- **Interfaz reorganizada en sub-pestañas rápidas**:
  - **Red y Auto** dividido en 3 sub-pestañas: `Red Local y VPN` | `Túnel público` | `Automatización y Discord`, con carga progresiva en segundo plano (sin bloqueos al abrir la pestaña).
  - **Configuración** dividido en 3 sub-pestañas: `Mundo (server.properties)` | `Motor, RAM y Java` | `Apariencia`.
- **Resolución automática de puertos reales**: los túneles y reglas de Firewall leen el `server-port` real desde `server.properties` y el puerto UDP de Bedrock desde `plugins/Geyser-Spigot/config.yml`.
- **Reemplazo de `bore.exe`**: eliminado `bore.pub` por bloqueos de antivirus y caídas DNS `SERVFAIL`, reemplazado por `Pinggy.io` en Go puro.
- **i18n completo (ES / EN)**: 762 claves sincronizadas y verificadas automáticamente en español e inglés.

---

## 🐛 Corregido

- **Consola limpia en todos los loaders**: eliminación universal de secuencias ANSI (`▯[m▯[0m`) mediante `CleanConsoleLine` + `NO_COLOR=1` / `TERM=dumb`, y detección correcta de niveles `WARN` y `ERROR` en Arclight, Paper, Purpur y Folia.
- **Servidores híbridos (`Arclight` / `Mohist`)**: corregido el fallo que ocultaba los plugins compatibles y solo mostraba mods; ahora cambia automáticamente a Plugins tras instalar GeyserMC o cuando corresponde.
- **`playit.gg` v2.1.0 reparado**: eliminada la bandera obsoleta `--secret_path`, añadido botón de reinicio (`playit.exe reset`), filtrado de `api.playit.gg` en la detección de IP pública, diagnóstico automático de errores TLS (`InvalidCertificate`) y aviso transparente sobre soporte Java TCP / Bedrock.
- **Detección e instalación de Radmin VPN y Tailscale**: corregida la detección de `RvRvpnGui.exe` (+ Registro de Windows), manejo limpio del código `0x8a15002b` de `winget` cuando ya está instalado, filtrado de IPs APIPA desconectadas (`169.254.x.x`) y lectura de `tailscale status --json` cuando Tailscale está detenido o pendiente de inicio de sesión.
- **Servidores fantasma**: limpieza automática en interfaz si se intenta eliminar o abrir un servidor que ya no existe en disco.
- **Color de acento "Usar color del tema"**: corregido el fallo donde al cambiar de wallpaper conservaba el acento anterior.
- **Estilos de bordes y badges del asistente**: corregida la alineación de botones de bordes y el salto de línea en los badges de `Arclight (Fabric)`.

---

## 🛡️ Endurecimiento de Seguridad (Patch Log — 2026-12-15)

Se corrigieron las **30 vulnerabilidades confirmadas** y las **6 primitivas relacionadas** detectadas en la auditoría de seguridad completa de CraftDeck:

- **Descargas verificadas y anti-SSRF (`internal/safenet`, `downloader`, `java`, `modrinth`)**: verificación criptográfica fail-closed (`SHA-256` / `SHA-1` / `SHA-512` / `MD5`) en servidores, instaladores Maven de Forge/NeoForge, Java portable y complementos de Modrinth/Geyser; conexiones restringidas a `https://` y dominios oficiales verificados, con límites de tamaño, caché y descompresión.
- **Túneles y Firewall de Windows (`Pinggy`, `playit.gg`, `Firewall`)**: clave SSH oficial de Pinggy verificada por firma SHA-256, tope de 64 conexiones y cierre bidireccional limpio sin fugas; `playit.gg` fijado a `v2.1.0` con verificación SHA-256 + firma Authenticode en Windows; reglas de Firewall limitadas a red privada (`profile=private`), puertos `>= 1024`, binario `java.exe`, rutas absolutas de `System32` en UAC y limpieza automática al borrar el servidor.
- **Backups y Mundos (`backup`, `worlds`, `files`)**: restauración restringida estrictamente a carpetas de mundo válidas (bloqueando JARs/ejecutables, archivos raíz, colisiones de `BACKUPS/` y zip-bombs), omisión de enlaces simbólicos en backups/clonaciones/diagnósticos y resolución segura de rutas y archivos temporales.
- **Consola, Jugadores y Personalización (`runner`, `diagnostics`, `lists`, `store`, `media`, UI)**: anclaje estricto contra spoofing desde el chat de jugadores en eventos de conexión, niveles de log y alertas de diagnóstico (con debounce en consola); `ResolveUUID` fail-closed en servidores `online-mode=true`; rechazo de saltos de línea en comandos; perfiles de tema estrictamente cosméticos sin macros ejecutables; validación previa de dimensiones en imágenes contra bombas de píxeles; validación de iconos CDN de Modrinth y guardado seguro fail-closed de `server.properties`.

---

## 🔔 Avisos de Compatibilidad, Bedrock VPN y Licencia GNU GPLv3 (Patch Log — 2026-12-15)

- **Diagnóstico inteligente en consola (`internal/diagnostics`)**:
  - Detección automática de incompatibilidad de **GeyserMC / Floodgate** (`geyser_floodgate_incompatible`) en versiones alfa o recién salidas (ej. Paper `26.4-alpha`), indicando la recomendación de usar una versión estable compatible (`26.3` o `1.21.x`).
  - Detección de fallos de API/carga en **plugins de terceros** (`plugin_version_incompatible`, sin duplicar Geyser/Floodgate), errores de **mods / Mixin** (`mod_incompatible`) y aviso específico al ejecutar un **build alfa / experimental** (`alpha_server_build`).
- **Avisos preventivos en UI y guía Bedrock VPN**:
  - Etiqueta `(Experimental)` y alerta en el asistente de creación (`wizard.ts`) al seleccionar versiones snapshot o builds experimentales.
  - Aviso de **Bedrock Crossplay** en Mods/Plugins (`addonsTab.ts`) recordando el puerto UDP `19132`, Firewall y compatibilidad de versiones estables.
  - Chip copiable `Bedrock: <ip> · Puerto 19132` en **Tailscale** y **Radmin VPN** (`networkAutoTab.ts`) que copia la IP limpia para Bedrock y muestra sugerencia contextual de Geyser, con **768 claves i18n (`ES` / `EN`)** sincronizadas.
- **Licencia GNU GPLv3 y Marca Reservada (`LICENSE`, `NOTICE`, `TRADEMARK.md`)**: código fuente licenciado bajo **GNU GPLv3** con reserva expresa del nombre CraftDeck, logotipos, iconos, wallpapers y material promocional.

---

## 📦 Descarga y Verificación

1. Descarga **`CraftDeck V4.0.2.exe`** desde los *Assets* de este release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**.
3. Web oficial: **https://craftdeck-minecraft.vercel.app/**
