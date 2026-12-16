# 🚀 CraftDeck v4.0.3 — Patch Log

Actualización enfocada en **avisos de compatibilidad y Crossplay Bedrock**, **endurecimiento integral de seguridad (30 hallazgos remediados)** y **licenciamiento formal bajo GNU GPLv3 con reserva de marca**.

---

## 🔔 Avisos de Compatibilidad y Crossplay Bedrock

- **Diagnóstico inteligente en consola y crash-reports (`internal/diagnostics`)**:
  - `geyser_floodgate_incompatible`: detecta errores de inicialización de **GeyserMC / Floodgate** en builds alfa o versiones recién lanzadas (como Paper `26.4-alpha`) y recomienda cambiar a una versión estable compatible (`26.3` o `1.21.x`) o gestionar plugins.
  - `plugin_version_incompatible` y `mod_incompatible`: detecta fallos de versión/API en plugins de terceros (sin duplicar Geyser/Floodgate) y conflictos de carga/Mixin en mods.
  - `alpha_server_build`: advierte cuando el servidor se ejecuta sobre un build alfa o experimental.
- **Avisos preventivos en UI y guía Bedrock VPN**:
  - Etiqueta `(Experimental)` en builds de canal no estable y alerta en el asistente de creación al seleccionar versiones `snapshot` o builds experimentales.
  - Banner preventivo en **Mods / Plugins** recordando el uso del **puerto UDP `19132`**, el Firewall en la pestaña Red y el soporte en versiones estables para GeyserMC y Floodgate.
  - Chip mejorado `Bedrock: <ip> · Puerto 19132` en **Tailscale** y **Radmin VPN** (copia la IP limpia e indica el campo de puerto en Minecraft) + sugerencia contextual cuando aún no se ha instalado Crossplay (`768` claves i18n ES/EN sincronizadas).

---

## 🛡️ Endurecimiento de Seguridad (30 hallazgos + 6 primitivas relacionadas)

- **Descargas verificadas y anti-SSRF (`internal/safenet`, `downloader`, `java`, `modrinth`)**: verificación criptográfica fail-closed (`SHA-256` / `SHA-1` / `SHA-512` / `MD5`), conexión HTTPS estricta con allowlist de dominios oficiales, bloqueo de IPs privadas/loopback y verificación de redirecciones; límites de tamaño, caché y descompresión.
- **Túneles y Firewall de Windows (`Pinggy`, `playit.gg`, `Firewall`)**: clave SSH oficial de Pinggy fijada por firma SHA-256, tope de 64 conexiones y cierre bidireccional limpio; `playit.gg` fijado a `v2.1.0` con SHA-256 + firma Authenticode; reglas Firewall acotadas a red privada (`profile=private`), puertos `>= 1024`, `java.exe`, rutas absolutas de `System32` en UAC y limpieza automática al borrar servidor.
- **Backups, Mundos y Archivos (`backup`, `worlds`, `files`)**: restauración restringida exclusivamente a carpetas de mundo válidas (anti-zip-bomb, sin JARs/ejecutables ni archivos raíz), omisión de symlinks en backups/clonaciones/diagnósticos y resolución segura de rutas.
- **Consola, Jugadores y Personalización (`runner`, `diagnostics`, `lists`, `store`, `media`, UI)**: protección contra spoofing desde chat en eventos/niveles/diagnósticos (con debounce en consola), `ResolveUUID` fail-closed en `online-mode=true`, rechazo de saltos de línea en comandos, perfiles de tema estrictamente cosméticos, validación de dimensiones en imágenes, iconos de Modrinth verificados y guardado fail-closed de `server.properties`.

---

## ⚖️ Licencia GNU GPLv3 y Reserva de Marca

- Código fuente licenciado bajo **GNU GPLv3 (`GPL-3.0-or-later`)** ([`LICENSE`](LICENSE)): cualquier *fork* o integración en software externo debe mantener la atribución original (`Manuel Guia — Th3Monarch`) y liberar su código completo bajo **GNU GPLv3**.
- Nombre comercial **"CraftDeck"**, logotipos, iconos personalizados, wallpapers y material promocional **excluidos de GPLv3** con **todos los derechos reservados** (ver [`NOTICE`](NOTICE) y [`TRADEMARK.md`](TRADEMARK.md)).

---

## 📦 Descarga y Verificación

1. Descarga **`CraftDeck V4.0.3.exe`** desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck V4.0.3.exe" -Algorithm SHA256
   ```
3. Web oficial: **https://craftdeck-minecraft.vercel.app/**
4. Discord oficial: **https://discord.gg/Mw46Dmacma**
